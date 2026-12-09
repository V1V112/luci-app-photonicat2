package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManagedDisplaySettings(t *testing.T) {
	settings := Config{ScreenMinBrightness: 20, ScreenMaxBrightness: 80, ShowSms: true}
	t.Setenv("PCAT2_MAX_BRIGHTNESS", "")
	t.Setenv("PCAT2_SHOW_SMS", "")
	applyManagedDisplaySettings(&settings)
	if settings.ScreenMaxBrightness != 80 || !settings.ShowSms {
		t.Fatal("empty overrides changed the user configuration")
	}
	t.Setenv("PCAT2_MAX_BRIGHTNESS", "10")
	t.Setenv("PCAT2_SHOW_SMS", "0")
	applyManagedDisplaySettings(&settings)
	if settings.ScreenMaxBrightness != 10 || settings.ScreenMinBrightness != 10 || settings.ShowSms {
		t.Fatal("brightness cap and disabled SMS override did not apply")
	}
}

func TestManagedDisplayDimmerTimes(t *testing.T) {
	settings := Config{ScreenDimmerTimeOnBatterySeconds: 60, ScreenDimmerTimeOnDCSeconds: 86400}
	t.Setenv("PCAT2_DIMMER_TIME_ON_BATTERY", "")
	t.Setenv("PCAT2_DIMMER_TIME_ON_DC", "")
	applyManagedDisplaySettings(&settings)
	if settings.ScreenDimmerTimeOnBatterySeconds != 60 || settings.ScreenDimmerTimeOnDCSeconds != 86400 {
		t.Fatal("empty overrides changed the existing dimmer times")
	}

	t.Setenv("PCAT2_DIMMER_TIME_ON_BATTERY", "30")
	t.Setenv("PCAT2_DIMMER_TIME_ON_DC", "180")
	applyManagedDisplaySettings(&settings)
	if settings.ScreenDimmerTimeOnBatterySeconds != 30 || settings.ScreenDimmerTimeOnDCSeconds != 180 {
		t.Fatal("dimmer times were not applied independently")
	}

	t.Setenv("PCAT2_DIMMER_TIME_ON_BATTERY", "0")
	t.Setenv("PCAT2_DIMMER_TIME_ON_DC", "2147483648")
	applyManagedDisplaySettings(&settings)
	if settings.ScreenDimmerTimeOnBatterySeconds != 30 || settings.ScreenDimmerTimeOnDCSeconds != 180 {
		t.Fatal("invalid dimmer times overwrote the existing configuration")
	}
}

func TestManagedDisplayBacklightScale(t *testing.T) {
	path := utilCovSetBacklightFile(t, "100")
	utilCovSaveBacklightState(t)
	utilCovSaveCfg(t)
	lastLogical, offTimer = -1, nil
	cfg.ScreenMinBrightness = 0
	cfg.ScreenMaxBrightness = 100
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "max_brightness"), []byte("1666\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := getBacklight(); got != 6 {
		t.Errorf("read of raw brightness 100 = %d%%, want 6%%", got)
	}
	for _, sample := range []struct {
		percent int
		raw     string
	}{
		// Logical 0 keeps the PWM enabled at its lowest step: a raw 0
		// disables the PWM and this board's inverted backlight turns on.
		{100, "1666"}, {75, "1250"}, {50, "833"}, {25, "417"}, {10, "167"}, {0, "1"},
	} {
		setBacklight(sample.percent)
		if got := utilCovReadFile(t, path); got != sample.raw {
			t.Errorf("%d%% wrote %q, want %q", sample.percent, got, sample.raw)
		}
		if got := getBacklight(); got != sample.percent {
			t.Errorf("%s read back as %d%%, want %d%%", sample.raw, got, sample.percent)
		}
	}
	cfg.ScreenMaxBrightness = 50
	setBacklight(100)
	if got := utilCovReadFile(t, path); got != "833" {
		t.Errorf("50%% brightness cap wrote %q, want 833", got)
	}
}
