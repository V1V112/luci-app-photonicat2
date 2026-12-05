package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

type dimmerPowerSource string

const (
	dimmerPowerUnknown  dimmerPowerSource = ""
	dimmerPowerBattery  dimmerPowerSource = "battery"
	dimmerPowerExternal dimmerPowerSource = "dc"
)

// Protected by lastActivityMu together with idleTimeout.
var managedDimmerPower dimmerPowerSource

func readDimmerPowerSource() dimmerPowerSource {
	onlinePath := filepath.Join(filepath.Dir(pdCovChargerVoltagePath), "online")
	if raw, err := os.ReadFile(onlinePath); err == nil {
		switch strings.TrimSpace(string(raw)) {
		case "0":
			return dimmerPowerBattery
		case "1":
			return dimmerPowerExternal
		}
	}

	// The charger voltage is available on firmware without the online attribute.
	if voltage, err := getDCVoltageUV(); err == nil {
		if voltage > 0 {
			return dimmerPowerExternal
		}
		return dimmerPowerBattery
	}

	return dimmerPowerUnknown
}

func refreshManagedDimmer(now time.Time) {
	power := readDimmerPowerSource()

	configMutex.RLock()
	batterySeconds := cfg.ScreenDimmerTimeOnBatterySeconds
	dcSeconds := cfg.ScreenDimmerTimeOnDCSeconds
	configMutex.RUnlock()

	lastActivityMu.Lock()
	defer lastActivityMu.Unlock()
	if power != dimmerPowerUnknown && power != managedDimmerPower {
		if managedDimmerPower != dimmerPowerUnknown && now.After(lastActivity) {
			lastActivity = now
		}
		managedDimmerPower = power
	}
	seconds := batterySeconds
	if managedDimmerPower == dimmerPowerExternal {
		seconds = dcSeconds
	}
	idleTimeout = time.Duration(seconds) * time.Second
}

func managedDimmerStatus() (dimmerPowerSource, int) {
	lastActivityMu.Lock()
	defer lastActivityMu.Unlock()
	return managedDimmerPower, int(idleTimeout / time.Second)
}
