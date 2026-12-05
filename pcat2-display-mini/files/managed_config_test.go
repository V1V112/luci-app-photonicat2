package main

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestManagedUserConfigSMSDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "user.json")
	for _, test := range []struct {
		name, raw      string
		fallback, want bool
	}{
		{"openwrt empty", "{}", true, true},
		{"debian empty", "{}", false, false},
		{"absent with overrides", `{"screen_min_brightness":4}`, true, true},
		{"explicit false", `{"show_sms":false}`, true, false},
		{"explicit true", `{"show_sms":true}`, false, true},
		{"null", `{"show_sms":null}`, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(test.raw), 0o600); err != nil {
				t.Fatal(err)
			}
			settings, err := loadManagedUserConfig(path, test.fallback)
			if err != nil || settings.ShowSms != test.want {
				t.Fatalf("show_sms = %v, err = %v, want %v", settings.ShowSms, err, test.want)
			}
		})
	}
	settings, err := loadManagedUserConfig(path+".missing", true)
	if err == nil || !settings.ShowSms {
		t.Fatalf("loading a missing file = %v, %v, want inherited true and an error", settings.ShowSms, err)
	}
}

func TestManagedAdvancedDisplaySettings(t *testing.T) {
	t.Setenv("PCAT2_MIN_BRIGHTNESS", "70")
	t.Setenv("PCAT2_MAX_BRIGHTNESS", "65")
	t.Setenv("PCAT2_SMS_LIMIT", "12")
	t.Setenv("PCAT2_PING_SITE0", "example.test:8443")
	t.Setenv("PCAT2_PING_TYPE0", "tcp")
	t.Setenv("PCAT2_PING_SITE1", "https://example.test/generate_204")
	t.Setenv("PCAT2_PING_TYPE1", "https")
	t.Setenv("PCAT2_COLOR_THEME", "aurora")
	original := []DisplayElement{
		{Type: "text", Label: "Data", DataKey: "custom", Position: Position{X: 42, Y: 18}, Color: []int{0, 229, 255}},
		{Type: "fixed_text", Label: "Label", Color: []int{255, 229, 0}},
		{Type: "text", Label: "Custom color", Color: []int{12, 34, 56}},
		{Type: "icon", IconPath: "assets/svg/up_trig.svg", Color: []int{255, 229, 0}},
	}
	settings := Config{
		ScreenMaxBrightness: 100,
		DisplayTemplate: DisplayTemplate{
			BgColor:  []int{4, 5, 6},
			Elements: map[string][]DisplayElement{"page0": slices.Clone(original), "page1": {}},
		},
	}
	applyManagedDisplaySettings(&settings)
	if settings.ScreenMinBrightness != 65 || settings.ScreenMaxBrightness != 65 || settings.SmsLimitForScreen != 12 {
		t.Fatalf("unexpected brightness and SMS limits: %+v", settings)
	}
	if settings.PingSite0 != "example.test:8443" || settings.PingType0 != "tcp" ||
		settings.PingSite1 != "https://example.test/generate_204" || settings.PingType1 != "https" {
		t.Fatal("two ping settings did not apply independently")
	}
	expected := slices.Clone(original)
	expected[0].Color = []int{70, 235, 145}
	expected[1].Color = []int{80, 170, 255}
	if !reflect.DeepEqual(settings.DisplayTemplate.Elements["page0"], expected) ||
		len(settings.DisplayTemplate.Elements) != 2 || len(settings.DisplayTemplate.Elements["page1"]) != 0 ||
		!slices.Equal(settings.DisplayTemplate.BgColor, []int{4, 5, 6}) {
		t.Fatalf("applying the palette changed the original layout: %+v", settings.DisplayTemplate)
	}
	applyManagedColorTheme(&settings, "sunset_synth")
	expected[0].Color = []int{255, 160, 40}
	expected[1].Color = []int{185, 115, 255}
	if !reflect.DeepEqual(settings.DisplayTemplate.Elements["page0"], expected) || settings.ColorTheme != "sunset_synth" {
		t.Fatal("switching themes failed to recolor the existing layout")
	}
}

func TestManagedFreshPreview(t *testing.T) {
	httpCovStashWebFrameState(t)
	webSnapMu.Lock()
	savedAt := webSnapshotAt
	webSnapshot = httpCovOpaqueImage(PCAT2_LCD_WIDTH, PCAT2_LCD_HEIGHT, color.RGBA{1, 2, 3, 255})
	webSnapshotAt = time.Now().Add(-time.Minute)
	webSnapMu.Unlock()
	t.Cleanup(func() {
		webSnapMu.Lock()
		webSnapshotAt = savedAt
		webSnapMu.Unlock()
	})
	webFrameDemandMu.Lock()
	webFrameDemandUntil = time.Time{}
	webFrameDemandMu.Unlock()

	want := color.RGBA{9, 8, 7, 255}
	done := make(chan struct{})
	go func() {
		defer close(done)
		deadline := time.Now().Add(400 * time.Millisecond)
		for !webFrameDemanded() && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		frame := httpCovOpaqueImage(PCAT2_LCD_WIDTH, PCAT2_LCD_HEIGHT, want)
		webSnapMu.Lock()
		webSnapshot, webSnapshotAt = frame, time.Now()
		webSnapMu.Unlock()
	}()
	reply := httpCovGet(t, serveFrame, "?fresh=1")
	<-done
	defer reply.Body.Close()
	frame, err := png.Decode(reply.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := color.RGBAModel.Convert(frame.At(0, 0)); got != want {
		t.Fatalf("preview returned the cached frame: %v, want %v", got, want)
	}
}
