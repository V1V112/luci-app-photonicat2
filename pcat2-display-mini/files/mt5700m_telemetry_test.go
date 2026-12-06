package main

import (
	"bytes"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func checkDisplayValue(t *testing.T, key string, want any) {
	t.Helper()
	if value, _ := globalData.Load(key); value != want {
		t.Errorf("%s = %v, want %v", key, value, want)
	}
}

func restoreDisplayValues(t *testing.T) {
	t.Helper()
	before := make(map[any]any)
	globalData.Range(func(key, value any) bool { before[key] = value; return true })
	t.Cleanup(func() {
		globalData.Clear()
		for key, value := range before {
			globalData.Store(key, value)
		}
	})
}

func TestMT5700MStatusAndWAN(t *testing.T) {
	t.Setenv("PCAT2_MODEM_SOURCE", "mt5700m")
	restoreDisplayValues(t)
	status := parseMT5700MFields([]byte(`connected=1
model=MT5700M-CN
operator=CHN-UNiCOM
sim=READY
sysmode=NR
sysmode=LTE
ca_mode=EN-DC + CA
dc_active=1
`))
	status["carrier_count"] = "3"
	status["carrier_1"] = "LTE|B3|100"
	status["carrier_2"] = "NR|n78|200"
	status["carrier_3"] = "NR|n78|300"
	if got := status["sysmode"]; got != "NR" {
		t.Fatalf("registration sysmode was overwritten: %s", got)
	}
	publishMT5700MStatus(status)
	for key, value := range map[string]any{
		"ModemValid": true, "ModemModel": "MT5700M-CN", "ISPName": "CHN-UNiCOM",
		"SimState": "Yes", "CellGeneration": "5", "ModemNetworkInfo": "5G NSA B3+n78",
	} {
		checkDisplayValue(t, key, value)
	}
	globalData.Store("MT5700MNetdev", "eth2")
	if egress, _, mode := classifyEgress("eth2"); egress != "mobile" || mode != "5G NSA" {
		t.Errorf("MT5700M default route got %q / %q", egress, mode)
	}
	if egress, _, mode := classifyEgress("phy1-sta0"); egress != "wifi" || mode != "WiFi" {
		t.Errorf("Wi-Fi default route got %q / %q", egress, mode)
	}
	status["sim"] = "SIM PIN"
	publishMT5700MStatus(status)
	checkDisplayValue(t, "SimState", "No")
	checkDisplayValue(t, "ISPName", nil)
	publishMT5700MStatus(map[string]string{"connected": "0"})
	checkDisplayValue(t, "ModemValid", false)
	checkDisplayValue(t, "ModemModel", nil)
}

func TestMT5700MTopBarSignal(t *testing.T) {
	t.Setenv("PCAT2_MODEM_SOURCE", "mt5700m")
	drawCovSetup(t)
	drawCovSaveSendState(t)
	restoreDisplayValues(t)
	globalData.Store("ActiveEgress", "mobile")
	oldLoc := displayLoc.Load()
	displayLoc.Store(nil) // Keep the clock text fixed between frames.
	t.Cleanup(func() { displayLoc.Store(oldLoc) })

	cases := []struct {
		name       string
		status     map[string]string
		generation string
	}{
		{"LTE", map[string]string{"connected": "1", "sysmode": "LTE"}, "4"},
		{"5G SA", map[string]string{"connected": "1", "sysmode": "NR-5GC"}, "5"},
		{"5G NSA", map[string]string{"connected": "1", "sysmode": "LTE", "dc_active": "1", "ca_mode": "EN-DC"}, "5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			publishMT5700MStatus(tc.status)
			checkDisplayValue(t, "CellGeneration", tc.generation)

			bounds := image.Rect(0, 0, PCAT2_LCD_WIDTH, PCAT2_TOP_BAR_HEIGHT)
			weak, unavailable := image.NewRGBA(bounds), image.NewRGBA(bounds)
			recovered, strong := image.NewRGBA(bounds), image.NewRGBA(bounds)
			var sample string
			pmuCovSwap(t, &pdCovExecOutput, func(_ string, _ ...string) ([]byte, error) {
				return []byte(sample), nil
			})
			cacheTopBarStr = ""
			sample = "rsrp=-141\n"
			collectMT5700MSignal()
			checkDisplayValue(t, "ModemSignalStrength", 0)
			if !renderTopBar(weak) {
				t.Fatal("failed to render the top bar")
			}
			sample = "sysmode=LTE\n"
			collectMT5700MSignal()
			checkDisplayValue(t, "ModemSignalStrength", nil)
			checkDisplayValue(t, "CellGeneration", tc.generation)
			if !renderTopBar(unavailable) || bytes.Equal(weak.Pix, unavailable.Pix) {
				t.Fatal("unavailable signal should look different from a valid zero-bar reading")
			}
			sample = "rsrp=-141\n"
			collectMT5700MSignal()
			if !renderTopBar(recovered) || !bytes.Equal(weak.Pix, recovered.Pix) {
				t.Fatal("the original signal bars should return when the reading recovers")
			}
			sample = "rsrp=-80\n"
			collectMT5700MSignal()
			checkDisplayValue(t, "ModemSignalStrength", 100)
			if !renderTopBar(strong) || bytes.Equal(weak.Pix, strong.Pix) {
				t.Fatal("the top bar did not draw the change in cellular signal strength")
			}
		})
	}
}

func TestMT5700MTrafficCalendar(t *testing.T) {
	const raw = `{"interfaces":[{"name":"wwan0","traffic":{
	 "day":[{"date":{"year":2026,"month":12,"day":5},"rx":1073741824,"tx":536870912},
	        {"date":{"year":2026,"month":12,"day":4},"rx":1073741824,"tx":0}],
	 "month":[{"date":{"year":2026,"month":12},"rx":2147483648,"tx":1073741824},
	          {"date":{"year":2026,"month":11},"rx":1073741824,"tx":0}]}},
	 {"name":"eth2","traffic":{"day":[{"date":{"year":2026,"month":12,"day":5},"rx":0,"tx":536870912}],
	 "month":[{"date":{"year":2026,"month":12},"rx":0,"tx":1073741824}]}}]}`
	now := time.Date(2026, 12, 4, 16, 5, 0, 0, time.UTC).In(time.FixedZone("CST", 8*3600))
	if day, month, ok := mt5700mUsage([]byte(raw), now); !ok || day != 2 || month != 4 {
		t.Errorf("local-calendar traffic = %.2f / %.2f (%v), want 2 / 4", day, month, ok)
	}
	if day, month, ok := mt5700mUsage([]byte(raw), now.AddDate(0, 1, 0)); !ok || day != 0 || month != 0 {
		t.Errorf("new month traffic = %.2f / %.2f (%v), want 0 / 0", day, month, ok)
	}
	if _, _, ok := mt5700mUsage([]byte(`{"interfaces":[]}`), now); ok {
		t.Error("an unavailable history was reported as zero traffic")
	}
}

func TestMT5700MLiveWiFi(t *testing.T) {
	restoreDisplayValues(t)
	net := t.TempDir()
	pmuCovSwap(t, &pmuCovSysClassNetPath, net)
	for name, bus := range map[string]string{"phy1-ap0": "pci", "phy0-ap0": "usb"} {
		parent := filepath.Join(net, name, "phy80211", "device")
		if err := os.MkdirAll(parent, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/sys/bus/"+bus, filepath.Join(parent, "subsystem")); err != nil {
			t.Fatal(err)
		}
	}
	fixture := "phy#1\n\tInterface phy1-ap0\n\t\tssid Test PCIe\n\t\ttype AP\n" +
		"phy#0\n\tInterface phy0-ap0\n\t\tssid Test Onboard\n\t\ttype AP\n\tInterface phy0-sta0\n\t\ttype managed\n"
	pmuCovSwap(t, &pdCovExecOutput, func(name string, args ...string) ([]byte, error) {
		switch name + " " + strings.Join(args, " ") {
		case "iw dev":
			return []byte(fixture), nil
		case "iw dev phy1-ap0 station dump":
			return []byte("Station 02:00:00:00:00:01 (on phy1-ap0)\n"), nil
		case "ubus call hostapd.phy0-ap0 get_clients":
			return []byte(`{"clients":{"02:00:00:00:00:02":{"assoc":true},"02:00:00:00:00:03":{"assoc":false}}}`), nil
		default:
			return nil, errors.New("driver command unsupported")
		}
	})
	collectOpenWrtWiFi()
	checkDisplayValue(t, "WiFiClientsCount", 2)
	checkDisplayValue(t, "SSID", "Test Onboard")
	checkDisplayValue(t, "SSID2", "Test PCIe")
	fixture = "phy#0\n\tInterface phy0-sta0\n\t\ttype managed\n"
	collectOpenWrtWiFi()
	checkDisplayValue(t, "WiFiClientsCount", 0)
	checkDisplayValue(t, "SSID2", "N/A")
}
