package main

import (
	"os"
	"strconv"
	"time"
)

const managedIdleRefreshMin = 1
const managedIdleRefreshMax = 3600

// managedIdleRefreshInterval returns the configured minimum-brightness refresh
// interval. Zero means "not configured" and leaves the upstream cadence alone.
func managedIdleRefreshInterval() time.Duration {
	raw := os.Getenv("PCAT2_IDLE_REFRESH_SECONDS")
	if raw == "" {
		return 0
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < managedIdleRefreshMin || seconds > managedIdleRefreshMax {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// managedIdleVisible reports whether the screen is idle but still lit at a
// non-zero minimum brightness. With a zero minimum brightness the backlight is
// off and the upstream dark-screen freeze must stay in force.
func managedIdleVisible() bool {
	if idleState != STATE_IDLE {
		return false
	}
	configMutex.RLock()
	minimum := cfg.ScreenMinBrightness
	configMutex.RUnlock()
	return minimum > 0
}

// managedIdleInterval returns the configured refresh cadence for a visible
// page while the screen sits at its minimum brightness. fallback is the
// upstream idle interval used when the option is unset or the page is not the
// one on screen.
func managedIdleInterval(visible bool, fallback time.Duration) time.Duration {
	if visible && managedIdleVisible() {
		if interval := managedIdleRefreshInterval(); interval > 0 {
			return interval
		}
	}
	return fallback
}
