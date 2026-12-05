package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestManagedDimmerUsesPowerInput(t *testing.T) {
	pdCovSaveBatteryGlobals(t)
	utilCovSaveCfg(t)
	pdCovBatteryFixture(t, map[string]string{"status": "Not charging\n"})
	t.Setenv("PCAT2_DIMMER_TIME_ON_BATTERY", "8")
	t.Setenv("PCAT2_DIMMER_TIME_ON_DC", "25")
	applyManagedDisplaySettings(&cfg)

	dir := t.TempDir()
	online := filepath.Join(dir, "online")
	pdCovSetStr(t, &pdCovChargerVoltagePath, pdCovWriteFile(t, dir, "voltage_now", "12000000\n"))
	lastActivityMu.Lock()
	savedPower := managedDimmerPower
	managedDimmerPower = dimmerPowerUnknown
	lastActivityMu.Unlock()
	t.Cleanup(func() {
		lastActivityMu.Lock()
		managedDimmerPower = savedPower
		lastActivityMu.Unlock()
	})

	setOnline := func(value string) {
		t.Helper()
		if err := os.WriteFile(online, []byte(value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(now time.Time, wantPower dimmerPowerSource, wantSeconds int) {
		t.Helper()
		refreshManagedDimmer(now)
		power, seconds := managedDimmerStatus()
		if power != wantPower || seconds != wantSeconds {
			t.Fatalf("dimmer = %q, %ds, want %q, %ds", power, seconds, wantPower, wantSeconds)
		}
	}
	now := time.Now()
	setOnline("1")
	check(now, dimmerPowerExternal, 25)
	charging, err := getBatteryCharging()
	if err != nil || charging {
		t.Fatalf("battery must independently report Not charging: %v, %v", charging, err)
	}

	setOnline("0")
	unplugged := now.Add(time.Second)
	check(unplugged, dimmerPowerBattery, 8)
	lastActivityMu.Lock()
	last := lastActivity
	lastActivityMu.Unlock()
	if !last.Equal(unplugged) {
		t.Fatalf("timer did not restart on unplug: %v", last)
	}
	check(unplugged.Add(time.Second), dimmerPowerBattery, 8)
	lastActivityMu.Lock()
	last = lastActivity
	lastActivityMu.Unlock()
	if !last.Equal(unplugged) {
		t.Fatal("a repeated sample restarted the brightness timer")
	}

	if err := os.Remove(online); err != nil {
		t.Fatal(err)
	}
	check(unplugged.Add(2*time.Second), dimmerPowerExternal, 25)
	if err := os.Remove(pdCovChargerVoltagePath); err != nil {
		t.Fatal(err)
	}
	check(unplugged.Add(3*time.Second), dimmerPowerExternal, 25)

	active := weAreRunning()
	setWeAreRunning(true)
	t.Cleanup(func() { setWeAreRunning(active) })
	for _, test := range []struct {
		idle time.Duration
		want int
	}{
		{24 * time.Second, STATE_ACTIVE},
		{25 * time.Second, STATE_FADE_OUT},
		{25*time.Second + fadeDuration, STATE_IDLE},
	} {
		if state := utilCovIdleStateFor(test.idle); state != test.want {
			t.Fatalf("after %s idle, got %s, want %s", test.idle, stateName(state), stateName(test.want))
		}
	}

	res := httpCovGet(t, getStatus, "")
	defer res.Body.Close()
	var status struct {
		Dimmer struct {
			Power          string
			ActiveSeconds  int
			BatterySeconds int
			DCSeconds      int
		}
	}
	if err := json.NewDecoder(res.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if status.Dimmer.Power != "dc" || status.Dimmer.ActiveSeconds != 25 ||
		status.Dimmer.BatterySeconds != 8 || status.Dimmer.DCSeconds != 25 {
		t.Fatalf("unexpected effective dimmer status: %+v", status)
	}
}
