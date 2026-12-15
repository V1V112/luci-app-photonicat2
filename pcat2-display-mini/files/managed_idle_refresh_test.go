package main

import (
	"testing"
	"time"
)

func TestManagedIdleRefreshInterval(t *testing.T) {
	t.Setenv("PCAT2_IDLE_REFRESH_SECONDS", "")
	if got := managedIdleRefreshInterval(); got != 0 {
		t.Fatalf("unset interval = %v, want 0", got)
	}
	for _, test := range []struct {
		value string
		want  time.Duration
	}{
		{"1", time.Second},
		{"7", 7 * time.Second},
		{"3600", time.Hour},
		{"0", 0},
		{"3601", 0},
		{"-1", 0},
		{"1.5", 0},
		{"words", 0},
	} {
		t.Setenv("PCAT2_IDLE_REFRESH_SECONDS", test.value)
		if got := managedIdleRefreshInterval(); got != test.want {
			t.Errorf("interval %q = %v, want %v", test.value, got, test.want)
		}
	}
}

func TestManagedIdleRefreshRequiresVisibleMinimum(t *testing.T) {
	utilCovSaveCfg(t)
	savedState, savedPage := idleState, currPageIdx
	t.Cleanup(func() {
		idleState, currPageIdx = savedState, savedPage
	})
	t.Setenv("PCAT2_IDLE_REFRESH_SECONDS", "7")

	configMutex.Lock()
	cfg.ScreenMinBrightness = 0
	cfg.ScreenMaxBrightness = 100
	configMutex.Unlock()
	idleState, currPageIdx = STATE_IDLE, 0
	if managedIdleVisible() {
		t.Fatal("a zero minimum brightness must keep the dark-screen pause")
	}
	if got := managedIdleInterval(true, time.Minute); got != time.Minute {
		t.Errorf("dark idle interval = %v, want the upstream minute", got)
	}
	if got := currentPage0Interval(); got != INTERVAL_PAGE0_IDLE {
		t.Errorf("dark idle page 0 interval = %v, want %v", got, INTERVAL_PAGE0_IDLE)
	}
	if got := currentLinkInterval(); got != INTERVAL_LINK_IDLE {
		t.Errorf("dark idle link interval = %v, want %v", got, INTERVAL_LINK_IDLE)
	}

	configMutex.Lock()
	cfg.ScreenMinBrightness = 5
	configMutex.Unlock()
	if !managedIdleVisible() {
		t.Fatal("a non-zero minimum brightness must keep the screen refresh alive")
	}
	if got := managedIdleInterval(true, time.Minute); got != 7*time.Second {
		t.Errorf("visible idle interval = %v, want 7s", got)
	}
	if got := managedIdleInterval(false, time.Minute); got != time.Minute {
		t.Errorf("hidden page interval = %v, want the upstream minute", got)
	}
	if got := currentPage0Interval(); got != 7*time.Second {
		t.Errorf("visible idle page 0 interval = %v, want 7s", got)
	}
	if got := currentLinkInterval(); got != 7*time.Second {
		t.Errorf("visible idle link interval = %v, want 7s", got)
	}

	idleState = STATE_ACTIVE
	if got := currentPage0Interval(); got != INTERVAL_PAGE0_ACTIVE {
		t.Errorf("active page 0 interval = %v, want %v", got, INTERVAL_PAGE0_ACTIVE)
	}
	if got := currentLinkInterval(); got != INTERVAL_LINK_ACTIVE {
		t.Errorf("active link interval = %v, want %v", got, INTERVAL_LINK_ACTIVE)
	}
}

func TestManagedIdleRefreshPageCadence(t *testing.T) {
	utilCovSaveCfg(t)
	savedState, savedPage, savedNum := idleState, currPageIdx, cfgNumPages
	savedGPS, savedGPSPage := gpsPageShown, gpsBaseCfgPages
	savedQR := wifiQrPageNum
	t.Cleanup(func() {
		idleState, currPageIdx, cfgNumPages = savedState, savedPage, savedNum
		gpsPageShown, gpsBaseCfgPages = savedGPS, savedGPSPage
		wifiQrPageNum = savedQR
	})
	t.Setenv("PCAT2_IDLE_REFRESH_SECONDS", "9")
	cfgNumPages = 3
	wifiQrPageNum = 0
	cfg.DisplayTemplate.Elements = map[string][]DisplayElement{
		"page0": {{Type: "text", DataKey: "WanUP"}},
		"page1": {{Type: "text", DataKey: "Ping0"}},
		"page2": {{Type: "cpu_bars", DataKey: "CpuUsages"}},
	}
	configMutex.Lock()
	cfg.ScreenMinBrightness = 5
	configMutex.Unlock()
	idleState = STATE_IDLE

	currPageIdx = 1
	if got := currentPingInterval(); got != 9*time.Second {
		t.Errorf("idle ping page interval = %v, want 9s", got)
	}
	if got := currentLinuxInterval(); got != INTERVAL_LINUX_IDLE {
		t.Errorf("idle ping page CPU interval = %v, want %v", got, INTERVAL_LINUX_IDLE)
	}
	currPageIdx = 2
	if got := currentLinuxInterval(); got != 9*time.Second {
		t.Errorf("idle CPU page interval = %v, want 9s", got)
	}
	if got := currentPingInterval(); got != INTERVAL_PING_IDLE {
		t.Errorf("idle CPU page ping interval = %v, want %v", got, INTERVAL_PING_IDLE)
	}

	currPageIdx = 2
	configMutex.Lock()
	cfg.ScreenMinBrightness = 0
	configMutex.Unlock()
	if got := currentLinuxInterval(); got != INTERVAL_LINUX_IDLE {
		t.Errorf("dark idle CPU page interval = %v, want %v", got, INTERVAL_LINUX_IDLE)
	}

	// The GPS page follows the same visible-idle cadence and keeps its 30s
	// fallback while the backlight is dark.
	gpsPageShown, gpsBaseCfgPages = true, 3
	configMutex.Lock()
	cfg.ScreenMinBrightness = 5
	configMutex.Unlock()
	if got := currentGpsInterval(); got != 9*time.Second {
		t.Errorf("visible idle GPS page interval = %v, want 9s", got)
	}
	configMutex.Lock()
	cfg.ScreenMinBrightness = 0
	configMutex.Unlock()
	if got := currentGpsInterval(); got != 30*time.Second {
		t.Errorf("dark idle GPS page interval = %v, want 30s", got)
	}
}
