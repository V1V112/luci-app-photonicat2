package main

import (
	"os"
	"slices"
	"strconv"
)

// LuCI stores these optional settings in UCI. procd passes them at startup,
// so the LCD's existing JSON layout, themes and custom settings stay intact.
func applyManagedDisplaySettings(cfg *Config) {
	if brightness, err := strconv.Atoi(os.Getenv("PCAT2_MIN_BRIGHTNESS")); err == nil && brightness >= 0 && brightness <= 100 {
		cfg.ScreenMinBrightness = brightness
	}
	if brightness, err := strconv.Atoi(os.Getenv("PCAT2_MAX_BRIGHTNESS")); err == nil && brightness >= 0 && brightness <= 100 {
		cfg.ScreenMaxBrightness = brightness
	}
	cfg.ScreenMinBrightness = min(cfg.ScreenMinBrightness, cfg.ScreenMaxBrightness)
	if showSMS, err := strconv.ParseBool(os.Getenv("PCAT2_SHOW_SMS")); err == nil {
		cfg.ShowSms = showSMS
	}
	if seconds, err := strconv.ParseInt(os.Getenv("PCAT2_DIMMER_TIME_ON_BATTERY"), 10, 32); err == nil && seconds > 0 {
		cfg.ScreenDimmerTimeOnBatterySeconds = int(seconds)
	}
	if seconds, err := strconv.ParseInt(os.Getenv("PCAT2_DIMMER_TIME_ON_DC"), 10, 32); err == nil && seconds > 0 {
		cfg.ScreenDimmerTimeOnDCSeconds = int(seconds)
	}

	if limit, err := strconv.Atoi(os.Getenv("PCAT2_SMS_LIMIT")); err == nil && limit >= 1 && limit <= 100 {
		cfg.SmsLimitForScreen = limit
	}
	if site := os.Getenv("PCAT2_PING_SITE0"); site != "" {
		cfg.PingSite0 = site
	}
	if site := os.Getenv("PCAT2_PING_SITE1"); site != "" {
		cfg.PingSite1 = site
	}
	if mode := os.Getenv("PCAT2_PING_TYPE0"); mode != "" {
		cfg.PingType0 = normalizePingType(mode)
	}
	if mode := os.Getenv("PCAT2_PING_TYPE1"); mode != "" {
		cfg.PingType1 = normalizePingType(mode)
	}
	applyManagedColorTheme(cfg, os.Getenv("PCAT2_COLOR_THEME"))
}

// Decode into an initialized config so absent or null show_sms inherits the
// embedded default while an explicitly configured false remains false.
func loadManagedUserConfig(path string, defaultShowSMS bool) (Config, error) {
	defaults := Config{ShowSms: defaultShowSMS}
	data, err := os.ReadFile(path)
	if err != nil {
		return defaults, err
	}
	settings := defaults
	if err := secureUnmarshal(data, &settings); err != nil {
		return defaults, err
	}
	return settings, nil
}

type displayPalette [4][3]int

// Primary values, accent labels, informational text, and subtle text.
var managedColorThemes = map[string]displayPalette{
	"mono_classic": {{255, 229, 0}, {255, 229, 0}, {255, 229, 255}, {255, 255, 255}},
	"neon_cyber":   {{0, 229, 255}, {255, 64, 160}, {225, 242, 255}, {160, 190, 215}},
	"aurora":       {{70, 235, 145}, {80, 170, 255}, {215, 255, 235}, {150, 210, 185}},
	"sunset_synth": {{255, 160, 40}, {185, 115, 255}, {255, 235, 215}, {225, 195, 165}},
}

func applyManagedColorTheme(cfg *Config, name string) {
	target, ok := managedColorThemes[name]
	if !ok {
		return
	}
	source, ok := managedColorThemes[cfg.ColorTheme]
	if !ok {
		source = managedColorThemes["mono_classic"]
	}
	classic := managedColorThemes["mono_classic"]
	for _, page := range cfg.DisplayTemplate.Elements {
		for i := range page {
			element := &page[i]
			if element.Type != "text" && element.Type != "fixed_text" && element.Type != "vtext" {
				continue
			}
			if role, ok := managedColorRole(element, source, classic); ok {
				element.Color = slices.Clone(target[role][:])
			}
		}
	}
	cfg.ColorTheme = name
}

func managedColorRole(element *DisplayElement, source, classic displayPalette) (int, bool) {
	roles := [...]int{2, 3, 0, 1}
	if element.Type != "text" {
		roles = [...]int{2, 3, 1, 0}
	}
	for _, role := range roles {
		if slices.Equal(element.Color, source[role][:]) || slices.Equal(element.Color, classic[role][:]) {
			return role, true
		}
	}
	// Legacy upstream theme files only contain display_template.
	for _, role := range roles {
		for _, palette := range managedColorThemes {
			if slices.Equal(element.Color, palette[role][:]) {
				return role, true
			}
		}
	}
	return 0, false
}
