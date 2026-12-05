package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

type openWrtWiFiDevice struct {
	Name string
	Mode string
	SSID string
}

func openWrtWiFiDevices(raw string) []openWrtWiFiDevice {
	var devices []openWrtWiFiDevice
	var device *openWrtWiFiDevice
	for _, line := range strings.Split(raw, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			continue
		}
		switch key {
		case "Interface":
			devices = append(devices, openWrtWiFiDevice{Name: value})
			device = &devices[len(devices)-1]
		case "type":
			if device != nil {
				device.Mode = value
			}
		case "ssid":
			if device != nil {
				device.SSID = value
			}
		}
	}
	return devices
}

func collectOpenWrtWiFi() {
	raw, err := secureExecCommand("iw", "dev")
	if err != nil {
		return
	}
	count, allCounts := 0, true
	ssids := map[string]string{"SSID": "N/A", "SSID2": "N/A"}
	for _, device := range openWrtWiFiDevices(string(raw)) {
		if device.Mode != "AP" {
			continue
		}
		n, ok := openWrtAPClientCount(device.Name)
		count += n
		allCounts = allCounts && ok
		// Netifd's wifi-iface order changes with hotplug. Use the radio's
		// hardware bus to distinguish the built-in USB and PCIe radios.
		path := filepath.Join(pmuCovSysClassNetPath, device.Name, "phy80211", "device", "subsystem")
		bus, err := os.Readlink(path)
		if err != nil || device.SSID == "" {
			continue
		}
		switch filepath.Base(bus) {
		case "usb":
			if ssids["SSID"] == "N/A" {
				ssids["SSID"] = device.SSID
			}
		case "pci":
			if ssids["SSID2"] == "N/A" {
				ssids["SSID2"] = device.SSID
			}
		}
	}
	if allCounts {
		globalData.Store("WiFiClientsCount", count)
	}
	for key, ssid := range ssids {
		globalData.Store(key, ssid)
	}
}

// Fall back to hostapd's association list when a driver lacks station dump.
func openWrtAPClientCount(dev string) (int, bool) {
	if raw, err := secureExecCommand("iw", "dev", dev, "station", "dump"); err == nil {
		count := 0
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "Station ") {
				count++
			}
		}
		return count, true
	}
	raw, err := secureExecCommand("ubus", "call", "hostapd."+dev, "get_clients")
	if err != nil {
		return 0, false
	}
	var status struct {
		Clients map[string]struct {
			Associated bool `json:"assoc"`
		} `json:"clients"`
	}
	if err := json.Unmarshal(raw, &status); err != nil || status.Clients == nil {
		return 0, false
	}
	count := 0
	for _, client := range status.Clients {
		if client.Associated {
			count++
		}
	}
	return count, true
}
