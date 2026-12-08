package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	mt5700mStatusInterval = 2 * time.Minute
	mt5700mRadioInterval  = 15 * time.Second
	mt5700mRadioMaxAge    = 3 * mt5700mRadioInterval
)

// Serialize radio state published by the full-status and live-radio collectors.
var mt5700mRadioMu sync.Mutex

type mt5700mCarrierReading struct {
	bands     string
	mode      string
	active    bool
	sampledAt time.Time
	maxAge    time.Duration
}

func useMT5700M() bool {
	return os.Getenv("PCAT2_MODEM_SOURCE") == "mt5700m" || os.Getenv("PCAT2_SMS_SOURCE") == "mt5700m"
}

// The existing gateway arbitrates AT transactions. Identity and SIM details
// come from the slow collector. The radio endpoint shares the LuCI radio cache.
func collectMT5700MStatus() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/mt5700m-read", "status")
	cmd.WaitDelay = 2 * time.Second
	if raw, err := cmd.Output(); err == nil {
		publishMT5700MStatus(parseMT5700MFields(raw))
	}
}

func collectMT5700MRadio() {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/mt5700m-read", "radio-status")
	cmd.WaitDelay = time.Second
	raw, err := cmd.Output()

	mt5700mRadioMu.Lock()
	defer mt5700mRadioMu.Unlock()
	if connected, _ := globalData.Load("ModemValid"); connected == false {
		return
	}
	if err != nil {
		raw = nil
	}
	publishMT5700MRadio(parseMT5700MFields(raw), mt5700mRadioMaxAge, time.Now())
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

func mt5700mReports5GA(status map[string]string) bool {
	for _, field := range []string{"sysmode_detail", "sysmode"} {
		switch strings.ToUpper(status[field]) {
		case "5GA", "5G-A", "5G ADVANCED", "5G-ADVANCED":
			return true
		}
	}
	return false
}

func parseMT5700MCarriers(status map[string]string) (mt5700mCarrierReading, bool) {
	count, err := strconv.Atoi(status["carrier_count"])
	if err != nil || count < 1 || count > len(status) {
		return mt5700mCarrierReading{}, false
	}
	var bands []string
	for i := 1; i <= count; i++ {
		fields := strings.SplitN(status[fmt.Sprintf("carrier_%d", i)], "|", 3)
		if len(fields) < 3 || len(fields[1]) < 2 {
			return mt5700mCarrierReading{}, false
		}
		prefix := fields[1][:1]
		if (fields[0] != "LTE" || prefix != "B") && (fields[0] != "NR" || prefix != "n") {
			return mt5700mCarrierReading{}, false
		}
		if _, err := strconv.ParseUint(fields[1][1:], 10, 16); err != nil {
			return mt5700mCarrierReading{}, false
		}
		bands = append(bands, fields[1])
	}
	return mt5700mCarrierReading{
		bands: strings.Join(bands, "+"), mode: status["ca_mode"],
		active: count > 1 && status["ca_active"] == "1",
	}, true
}

func publishMT5700MRadio(status map[string]string, maxAge time.Duration, now time.Time) {
	value, _ := globalData.Load("MT5700MCarriers")
	carriers, exists := value.(mt5700mCarrierReading)
	if age := now.Sub(carriers.sampledAt); exists && (age < 0 || age > carriers.maxAge) {
		globalData.Delete("MT5700MCarriers")
		carriers = mt5700mCarrierReading{}
	}
	// A busy gateway can replay a cached snapshot. Its original timestamp
	// governs both freshness and ordering against the other collector.
	if reading, ok := parseMT5700MCarriers(status); ok {
		reading.maxAge = maxAge
		reading.sampledAt = now
		if stamp, present := status["snapshot_at"]; present {
			if seconds, err := strconv.ParseInt(stamp, 10, 64); err == nil {
				reading.sampledAt = time.Unix(seconds, 0)
			} else {
				reading.sampledAt = time.Time{}
			}
		}
		age := now.Sub(reading.sampledAt)
		if age >= 0 && age <= maxAge && (reading.sampledAt.After(carriers.sampledAt) ||
			(reading.sampledAt.Equal(carriers.sampledAt) && maxAge <= carriers.maxAge)) {
			carriers = reading
			globalData.Store("MT5700MCarriers", carriers)
		}
	}
	base, _ := globalData.Load("MT5700MRegistrationMode")
	mode, _ := base.(string)
	switch carriers.mode {
	case "EN-DC", "EN-DC + CA":
		mode = "5G NSA"
	case "LTE", "LTE-CA":
		mode = "4G"
	case "NR", "NR-CA":
		if mode != "5G SA" {
			mode = "5G"
		}
	}
	generation, _, _ := strings.Cut(mode, " ")
	digit := cellGeneration(generation, "")
	label := digit
	switch digit {
	case "4":
		label = "4G"
		if carriers.active {
			label = "4G+"
		}
	case "5":
		label = "5G"
		if advanced, _ := globalData.Load("MT5700M5GAdvanced"); advanced == true {
			label = "5GA"
		}
	}
	globalData.Store("MT5700MMode", mode)
	globalData.Store("CellGeneration", digit)
	globalData.Store("MT5700MCellLabel", label)
	globalData.Store("ModemNetworkInfo", strings.TrimSpace(mode+" "+carriers.bands))
}

func publishMT5700MStatus(status map[string]string) {
	mt5700mRadioMu.Lock()
	defer mt5700mRadioMu.Unlock()
	switch status["connected"] {
	case "0":
		globalData.Store("ModemValid", false)
		for _, key := range []string{"ModemModel", "ModemFirmwareVer", "ISPName", "CellCarrierInfo", "SimNumber",
			"SimState", "ModemNetworkInfo", "CellGeneration", "MT5700MMode", "MT5700MRegistrationMode",
			"MT5700MCellLabel", "MT5700MCarriers", "MT5700M5GAdvanced"} {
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
	advanced := mt5700mReports5GA(status)
	if advanced && mode != "5G SA" && mode != "5G NSA" {
		mode = "5G"
	}
	globalData.Store("MT5700MRegistrationMode", mode)
	globalData.Store("MT5700M5GAdvanced", advanced)
	publishMT5700MRadio(status, mt5700mStatusInterval+mt5700mRadioMaxAge, time.Now())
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
