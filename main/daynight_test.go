package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Day or night belongs to one screen, not to the aircraft: the daemon publishes no such flag
// (#247, docs/tech-debt/day-night-mode.md).
func TestNoDayNightFlagIsPublished(t *testing.T) {
	for name, v := range map[string]interface{}{"settings": settings{}, "status": status{}} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, field := range []string{"DarkMode", "NightMode"} {
			if strings.Contains(string(b), `"`+field+`"`) {
				t.Errorf("%s has %s", name, field)
			}
		}
	}
}

// Aircraft in the field have DarkMode in stratux.conf, and a settings backup posted back to
// /setSettings has it too: the key is ignored, whatever its type, the other settings are
// applied, and the next save drops it.
func TestAnOldDarkModeKeyIsIgnored(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState()
	os.WriteFile(configLocation, []byte(`{"DarkMode": true, "PPM": 7, "OwnshipModeS": "ABC123"}`), 0644)
	readSettings()
	if globalSettings.PPM != 7 || globalSettings.OwnshipModeS != "ABC123" {
		t.Errorf("old file: PPM %d OwnshipModeS %q; want 7 and ABC123", globalSettings.PPM, globalSettings.OwnshipModeS)
	}

	for _, body := range []string{`{"DarkMode": false, "ES_Enabled": true}`, `{"DarkMode": "yes", "ES_Enabled": true}`} {
		globalSettings.ES_Enabled = false
		w := httptest.NewRecorder()
		handleSettingsSetRequest(w, httptest.NewRequest("POST", "/setSettings", strings.NewReader(body)))
		if !globalSettings.ES_Enabled {
			t.Errorf("%s: ES_Enabled not applied", body)
		}
		if strings.Contains(w.Body.String(), "DarkMode") {
			t.Errorf("%s: the answer has DarkMode", body)
		}
	}

	saveSettings()
	b, err := os.ReadFile(configLocation)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "DarkMode") || !strings.Contains(string(b), `"ABC123"`) {
		t.Errorf("saved file: %s", b)
	}
}
