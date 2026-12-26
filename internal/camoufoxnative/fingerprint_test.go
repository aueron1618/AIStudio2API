package camoufoxnative

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAccountFingerprintPersistsWithoutBrowser(t *testing.T) {
	for _, locale := range []string{"en-US", "zh-CN", "ja-JP", "fr-FR"} {
		t.Run(locale, func(t *testing.T) {
			options := Options{StorageStatePath: filepath.Join(t.TempDir(), "storage-state.json"), Locale: locale, Timezone: "UTC"}
			first, err := AccountFingerprint(options)
			if err != nil {
				t.Fatal(err)
			}
			before, err := json.Marshal(first)
			if err != nil {
				t.Fatal(err)
			}
			second, err := AccountFingerprint(options)
			if err != nil {
				t.Fatal(err)
			}
			after, err := json.Marshal(second)
			if err != nil || string(before) != string(after) {
				t.Fatalf("account fingerprint changed on reuse: %v", err)
			}
			if !windowsFonts(first["fonts"], locale) {
				t.Fatal("fingerprint did not use Windows/locale fonts")
			}
			for _, key := range []string{"canvas:seed", "audio:seed", "fonts:spacing_seed", "screen.availTop", "screen.availLeft"} {
				if _, found := first[key]; found {
					t.Fatalf("removed Firefox 158 setting retained: %s", key)
				}
			}
			for _, raw := range second["voices"].([]any) {
				voice := raw.(map[string]any)
				if voice["isDefault"] != false || voice["voiceUri"] != "urn:moz-tts:sapi:"+voice["name"].(string)+"?"+voice["lang"].(string) {
					t.Fatalf("invalid Firefox 158 voice: %+v", voice)
				}
			}
		})
	}
}

func windowsFonts(value any, locale string) bool {
	fonts := fontList(value)
	if len(fonts) == 0 {
		return false
	}
	profile := windowsProfile()
	for _, font := range fonts {
		if slices.Contains(profile.Fonts, font) || slices.Contains(localeFonts(locale), font) {
			continue
		}
		optional := false
		for _, pack := range profile.OptionalFontPacks {
			optional = optional || slices.Contains(pack.Fonts, font)
		}
		if !optional {
			return false
		}
	}
	return true
}

func TestPersistedWindowGeometryStaysWithinWorkArea(t *testing.T) {
	config := map[string]any{
		"screen.width": 1280, "screen.height": 720,
		"window.outerWidth": 2000, "window.outerHeight": 1000,
		"window.innerWidth": 2100, "window.innerHeight": 1100,
		"window.screenX": 1500, "window.screenY": -100,
	}
	clampWindowDimensions(config)
	clampWindowPosition(config)
	border := windowBorder(config)
	for axis, key := range map[string]string{"Width": "window.screenX", "Height": "window.screenY"} {
		screen, _ := integer(config, "screen."+strings.ToLower(axis))
		outer, _ := integer(config, "window.outer"+axis)
		inner, _ := integer(config, "window.inner"+axis)
		position, _ := integer(config, key)
		if axis == "Height" {
			screen -= windowsTaskbarMin
		}
		if inner <= 0 || inner > outer || outer > screen+2*border || position < -border || position+outer > screen+border {
			t.Fatalf("invalid persisted %s geometry: %+v", axis, config)
		}
	}
}

func TestHardwareDistributionsKeepCoherentWindowsGeometry(t *testing.T) {
	for range 100 {
		config, _, err := buildCamoufoxConfigAndProfile(camoufoxFirefoxMajor, "en-US", "UTC")
		if err != nil {
			t.Fatal(err)
		}
		width, _ := integer(config, "screen.width")
		height, _ := integer(config, "screen.height")
		availHeight, _ := integer(config, "screen.availHeight")
		if width <= 0 || height <= 0 || availHeight != height-firefoxTaskbar {
			t.Fatalf("invalid Firefox display: %+v", config)
		}
		for axis, position := range map[string]string{"Width": "window.screenX", "Height": "window.screenY"} {
			inner, _ := integer(config, "window.inner"+axis)
			outer, _ := integer(config, "window.outer"+axis)
			screen, _ := integer(config, "screen."+strings.ToLower(axis))
			at, _ := integer(config, position)
			border := windowBorder(config)
			if inner <= 0 || inner > outer || outer > screen+2*border || at < -border || at+outer > screen+border {
				t.Fatalf("incoherent %s geometry: %+v", axis, config)
			}
		}
		threads, _ := integer(config, "navigator.hardwareConcurrency")
		if !slices.Contains([]int{2, 4, 6, 8, 12, 16, 20, 22, 24, 32}, threads) {
			t.Fatal("CPU outside the upstream distribution")
		}
		if !strings.HasSuffix(config["webGl:renderer"].(string), ", or similar") {
			t.Fatal("WebGL renderer lost Firefox 158 normalization")
		}
	}
}
