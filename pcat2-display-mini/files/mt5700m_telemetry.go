package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func useMT5700M() bool {
	return os.Getenv("PCAT2_MODEM_SOURCE") == "mt5700m" || os.Getenv("PCAT2_SMS_SOURCE") == "mt5700m"
}

// The existing gateway arbitrates AT transactions. Only this slow collector
// may request a full status refresh. The live signal collector is cache-only.
func collectMT5700MStatus() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/mt5700m-read", "status")
	cmd.WaitDelay = 2 * time.Second
	if raw, err := cmd.Output(); err == nil {
		publishMT5700MStatus(parseMT5700MFields(raw))
	}
}

func parseMT5700MFields(raw []byte) map[string]string {
	fields := make(map[string]string)
	for _, line := range strings.Split(string(raw), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && fields[key] == "" {
			// A cached signal sample also has sysmode. Prefer the first value
			// from the modem registration query in a full status response.
			fields[key] = strings.TrimSpace(value)
		}
	}
	return fields
}

func mt5700mRadioMode(status map[string]string) string {
	if status["dc_active"] == "1" && strings.HasPrefix(status["ca_mode"], "EN-DC") {
		return "5G NSA"
	}
	for _, radio := range []string{status["sysmode_detail"], status["sysmode"]} {
		switch strings.ToUpper(radio) {
		case "NR-5GC", "NR SA", "5G SA":
			return "5G SA"
		case "NR NSA", "5G NSA", "EN-DC":
			return "5G NSA"
		case "NR", "5G":
			return "5G"
		case "LTE", "LTE+", "LTE-A", "LTE-M", "NB-IOT", "4G":
			return "4G"
		case "WCDMA", "UMTS", "UTRAN", "HSDPA", "HSUPA", "HSDPA/HSUPA", "3G":
			return "3G"
		case "GSM", "GSM EDGE", "EDGE", "GPRS", "2G":
			return "2G"
		}
	}
	return ""
}

func mt5700mBands(status map[string]string) string {
	count, _ := strconv.Atoi(status["carrier_count"])
	var bands []string
	seen := make(map[string]bool)
	for i := 1; i <= min(count, len(status)); i++ {
		fields := strings.SplitN(status[fmt.Sprintf("carrier_%d", i)], "|", 3)
		if len(fields) < 2 || fields[1] == "" || seen[fields[1]] {
			continue
		}
		seen[fields[1]] = true
		bands = append(bands, fields[1])
	}
	return strings.Join(bands, "+")
}

func publishMT5700MStatus(status map[string]string) {
	switch status["connected"] {
	case "0":
		globalData.Store("ModemValid", false)
		for _, key := range []string{"ModemModel", "ModemFirmwareVer", "ISPName", "CellCarrierInfo", "SimNumber", "SimState", "ModemNetworkInfo", "CellGeneration", "MT5700MMode"} {
			globalData.Delete(key)
		}
		return
	case "1":
		globalData.Store("ModemValid", true)
	default:
		return
	}
	model := status["model"]
	if model == "" {
		model = status["product_name"]
	}
	mode := mt5700mRadioMode(status)
	generation, _, _ := strings.Cut(mode, " ")
	bands := mt5700mBands(status)
	globalData.Store("MT5700MMode", mode)
	globalData.Store("CellGeneration", cellGeneration(generation, ""))
	globalData.Store("ModemNetworkInfo", strings.TrimSpace(mode+" "+bands))
	for key, field := range map[string]string{
		"ModemModel": model, "ModemFirmwareVer": status["revision"],
		"ISPName": status["operator"], "CellCarrierInfo": status["operator"],
	} {
		if field != "" {
			globalData.Store(key, field)
		}
	}
	if number := status["phone_number"]; number != "" {
		globalData.Store("SimNumber", number)
	} else if status["phone_number_state"] == "not_stored" {
		globalData.Delete("SimNumber")
	}
	switch strings.ToUpper(status["sim"]) {
	case "READY":
		globalData.Store("SimState", "Yes")
	case "SIM PIN", "SIM PUK", "SIM PIN2", "SIM PUK2", "NOT INSERTED", "SIM NOT INSERTED", "NOT READY", "SIM NOT READY", "ABSENT", "SIM ABSENT", "SIM FAILURE":
		globalData.Store("SimState", "No")
		globalData.Delete("SimNumber")
		globalData.Delete("ISPName")
		globalData.Delete("CellCarrierInfo")
	}
}

func collectMT5700MSignal() {
	raw, err := secureExecCommand("/usr/sbin/mt5700m-read", "signal")
	rsrp, parseErr := strconv.Atoi(parseMT5700MFields(raw)["rsrp"])
	// mt5700m-at reports HCSQ measurements in the range -141 to -44 dBm.
	if err != nil || parseErr != nil || rsrp < -141 || rsrp > -44 {
		globalData.Delete("ModemSignalStrength")
		return
	}
	// Same RSRP scale as the MT5700M LuCI overview.
	strength := min(100, max(0, (rsrp+120)*5/2))
	globalData.Store("ModemSignalStrength", strength)
}

func mt5700mWANLabel(dev string) (string, bool) {
	iface, _ := globalData.Load("MT5700MNetdev")
	ifname, _ := iface.(string)
	if dev == "" || dev != ifname {
		return "", false
	}
	mode, _ := globalData.Load("MT5700MMode")
	if label, ok := mode.(string); ok && label != "" {
		return label, true
	}
	return "Cell", true
}

// The MT5700M export uses the same JSON shape as vnstat, with byte counters.
// Combine its tracked interfaces, as the LuCI overview does. This keeps
// cellular history across a netdev rename or a switch to Ethernet/Wi-Fi.
func mt5700mUsage(raw []byte, now time.Time) (today, month float64, ok bool) {
	var data vnstatFallbackJSON
	if err := json.Unmarshal(raw, &data); err != nil {
		return 0, 0, false
	}
	for _, entry := range data.Interfaces {
		if entry.Name == "" {
			continue
		}
		ok = true
		for _, day := range entry.Traffic.Day {
			if day.Date.Year == now.Year() && day.Date.Month == int(now.Month()) && day.Date.Day == now.Day() {
				today += (float64(day.Rx) + float64(day.Tx)) / (1 << 30)
				break
			}
		}
		for _, item := range entry.Traffic.Month {
			if item.Date.Year == now.Year() && item.Date.Month == int(now.Month()) {
				month += (float64(item.Rx) + float64(item.Tx)) / (1 << 30)
				break
			}
		}
	}
	return today, month, ok
}

func collectMT5700MLocalData() {
	if raw, err := secureExecCommand("ubus", "call", "mt5700m", "status"); err == nil {
		var state struct {
			Network string `json:"network"`
		}
		if err := json.Unmarshal(raw, &state); err == nil {
			globalData.Store("MT5700MNetdev", state.Network)
		}
	}
	if raw, err := secureExecCommand("ubus", "call", "mt5700m-traffic", "summary"); err == nil {
		now, _ := displayNow()
		if today, month, ok := mt5700mUsage(raw, now); ok {
			globalData.Store("DailyDataUsage", fmt.Sprintf("%.2f", today))
			globalData.Store("MonthlyDataUsage", fmt.Sprintf("%.2f", month))
		}
	}
	collectMT5700MSignal()
	collectLinuxFallbackData()
	collectOpenWrtWiFi()
}
