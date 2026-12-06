package main

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	mt5700mSignalInterval = 15 * time.Second
	mt5700mSignalMaxAge   = 2 * mt5700mSignalInterval
	mt5700mBarMarginDB    = 2
)

type mt5700mSignalReading struct {
	Source string `json:"source"`
	RSRP   int    `json:"rsrp"`
	Held   bool   `json:"held,omitempty"`

	measuredAt time.Time
	holdUntil  time.Time
	bars       int
}

type mt5700mSignalState struct {
	mode    string
	reading mt5700mSignalReading
	lte     mt5700mSignalReading
}

var mt5700mSignalNow = time.Now

var readMT5700MSecondaryCells = func() ([]byte, error) {
	// The modem gateway uses the configured transport and shared action lock.
	// Its generic command action invalidates the status and session snapshots,
	// so isolate those paths for this read-only query.
	cacheDir, err := os.MkdirTemp("", "pcat2-mt5700m-read-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(cacheDir)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/mt5700m-at", "command", "AT^MONSSC")
	cmd.Env = append(cmd.Environ(), "MT5700M_READ_CACHE_DIR="+cacheDir)
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// AT^MONSSC reports each NR serving cell's ARFCN, PCI and RSRP in modem order.
// Use the first available measurement. The modem reports -1256 when unavailable.
func mt5700mSecondaryRSRP(raw []byte) (int, bool) {
	for _, line := range strings.Split(string(raw), "\n") {
		reply, ok := strings.CutPrefix(strings.TrimSpace(line), "^MONSSC:")
		if !ok {
			continue
		}
		fields := strings.SplitN(reply, ",", 5)
		if len(fields) < 4 || strings.Trim(strings.TrimSpace(fields[0]), `"`) != "NR" {
			continue
		}
		rsrp, err := strconv.Atoi(strings.TrimSpace(fields[3]))
		if err == nil && rsrp >= -156 && rsrp <= -31 {
			return rsrp, true
		}
	}
	return 0, false
}

func cachedMT5700MSignal() mt5700mSignalReading {
	raw, err := secureExecCommand("/usr/sbin/mt5700m-read", "signal")
	sample := parseMT5700MFields(raw)
	rsrp, parseErr := strconv.Atoi(sample["rsrp"])
	// The cached HCSQ sample uses the -141 to -44 dBm range.
	source := strings.ToLower(sample["sysmode"])
	if err != nil || parseErr != nil || rsrp < -141 || rsrp > -44 || (source != "lte" && source != "nr") {
		return mt5700mSignalReading{}
	}
	measuredAt := mt5700mSignalNow()
	if stamp, ok := sample["sampled_at"]; ok {
		seconds, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil {
			return mt5700mSignalReading{}
		}
		measuredAt = time.Unix(seconds, 0)
	}
	return mt5700mSignalReading{Source: source, RSRP: rsrp, measuredAt: measuredAt}
}

func (reading mt5700mSignalReading) fresh(now time.Time) bool {
	age := now.Sub(reading.measuredAt)
	return reading.Source != "" && age >= 0 && age <= mt5700mSignalMaxAge &&
		(!reading.Held || now.Before(reading.holdUntil))
}

func mt5700mSignalStrength(rsrp int) int {
	// Same RSRP scale as the MT5700M LuCI overview.
	return min(100, max(0, (rsrp+120)*5/2))
}

func mt5700mSignalBars(rsrp int) int {
	return (mt5700mSignalStrength(rsrp) + 24) / 25
}

func mt5700mStableBars(rsrp, previous int) int {
	bars := mt5700mSignalBars(rsrp)
	switch {
	case bars > previous:
		return max(previous, mt5700mSignalBars(rsrp-mt5700mBarMarginDB))
	case bars < previous:
		return min(previous, mt5700mSignalBars(rsrp+mt5700mBarMarginDB))
	default:
		return bars
	}
}

func mt5700mNSASignal(sample, lte, previous mt5700mSignalReading) mt5700mSignalReading {
	if sample.Source == "nr" {
		return sample
	}
	cells, err := readMT5700MSecondaryCells()
	now := mt5700mSignalNow()
	if err == nil {
		if rsrp, ok := mt5700mSecondaryRSRP(cells); ok {
			return mt5700mSignalReading{Source: "nr", RSRP: rsrp, measuredAt: now}
		}
	} else if previous.Source == "nr" && !previous.Held && previous.fresh(now) {
		previous.Held = true
		previous.holdUntil = now.Add(mt5700mSignalInterval)
		return previous
	}
	if lte.Source != "" {
		lte.Source = "lte_anchor"
	}
	return lte
}

func collectMT5700MSignal() {
	modeValue, _ := globalData.Load("MT5700MMode")
	mode, _ := modeValue.(string)
	last, _ := globalData.Load("MT5700MSignal")
	previous, _ := last.(mt5700mSignalState)
	if previous.mode != mode {
		previous = mt5700mSignalState{}
	}
	sample := cachedMT5700MSignal()
	now := mt5700mSignalNow()
	if !sample.fresh(now) {
		sample = mt5700mSignalReading{}
	}
	state := mt5700mSignalState{mode: mode, reading: sample}
	if sample.Source == "lte" {
		state.lte = sample
		state.lte.bars = mt5700mSignalBars(sample.RSRP)
	}
	if mode == "5G NSA" {
		state.reading = mt5700mNSASignal(sample, state.lte, previous.reading)
	} else if (mode == "4G" && sample.Source != "lte") || (mode == "5G SA" && sample.Source != "nr") {
		state.reading = mt5700mSignalReading{}
	}
	if state.reading.Source == "" {
		globalData.Delete("ModemSignalStrength")
	} else {
		state.reading.bars = mt5700mSignalBars(state.reading.RSRP)
		if mode == "5G NSA" && state.reading.Source == previous.reading.Source && previous.reading.fresh(now) {
			state.reading.bars = mt5700mStableBars(state.reading.RSRP, previous.reading.bars)
		}
		globalData.Store("ModemSignalStrength", mt5700mSignalStrength(state.reading.RSRP))
	}
	globalData.Store("MT5700MSignal", state)
}

func currentMT5700MSignal() *mt5700mSignalReading {
	value, _ := globalData.Load("MT5700MSignal")
	state, ok := value.(mt5700mSignalState)
	connected, _ := globalData.Load("ModemValid")
	if !ok || connected == false {
		return nil
	}
	modeValue, _ := globalData.Load("MT5700MMode")
	mode, _ := modeValue.(string)
	now := mt5700mSignalNow()
	if state.mode == mode && state.reading.fresh(now) {
		return &state.reading
	}
	if state.lte.fresh(now) {
		switch mode {
		case "4G":
			return &state.lte
		case "5G NSA":
			state.lte.Source = "lte_anchor"
			return &state.lte
		}
	}
	return nil
}

func mt5700mSignalForStatus() *mt5700mSignalReading {
	egress, _ := globalData.Load("ActiveEgress")
	gateway, _ := globalData.Load("GatewayDevice")
	switch egress {
	case "wifi", "wan", "lan":
		return nil
	}
	if useMT5700M() && (egress == "mobile" || gateway == "mobile") {
		return currentMT5700MSignal()
	}
	return nil
}
