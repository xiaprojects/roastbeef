/*
	This file is part of RB.

	Copyright (C) 2026 XIAPROJECTS SRL

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.

	firmwarematch.go: which firmware packages of RB-Cloud fit a device connected by USB, from

	projection_test.go: the setting Projection_Minutes in stratux.conf and in /setSettings.
*/

package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Covers: RB-HLR-SIT-255
func TestProjectionMinutes(t *testing.T) {
	if !inChild(t) {
		return
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)

	for _, c := range []struct {
		value string // "" = missing
		file  projectionMinutes
		post  projectionMinutes // after 7
		bad   bool
	}{
		{"", 1, 7, false},
		{"0", 0, 0, false},
		{"1", 1, 1, false},
		{"20", 20, 20, false},
		{"21", 1, 7, true},
		{"-1", 1, 7, true},
		{"1.5", 1, 7, true},
		{`"3"`, 1, 7, true},
		{"null", 1, 7, true},
	} {
		body := `{"RadarRange": 13}`
		if c.value != "" {
			body = `{"Projection_Minutes": ` + c.value + `, "RadarRange": 13}`
		}
		if err := os.WriteFile(configLocation, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		logged.Reset()
		readSettings()
		if globalSettings.Projection_Minutes != c.file || globalSettings.RadarRange != 13 {
			t.Errorf("stratux.conf %s: %d, RadarRange %d; want %d and 13", body, globalSettings.Projection_Minutes, globalSettings.RadarRange, c.file)
		}
		if got := strings.Contains(logged.String(), "Projection_Minutes"); got != c.bad {
			t.Errorf("stratux.conf %s: logged %v, want %v: %s", body, got, c.bad, logged.String())
		}

		globalSettings.Projection_Minutes = 7
		logged.Reset()
		handleSettingsSetRequest(httptest.NewRecorder(), httptest.NewRequest("POST", "/setSettings", strings.NewReader(body)))
		if globalSettings.Projection_Minutes != c.post {
			t.Errorf("POST %s: %d, want %d", body, globalSettings.Projection_Minutes, c.post)
		}
		if got := strings.Contains(logged.String(), "Projection_Minutes"+" ") && strings.Contains(logged.String(), "refused"); got != c.bad {
			t.Errorf("POST %s: refused in the log %v, want %v: %s", body, got, c.bad, logged.String())
		}
	}
	globalSettings.Projection_Minutes = 10
	js, err := json.Marshal(&globalSettings)
	if err != nil || !strings.Contains(string(js), `"Projection_Minutes":10,`) {
		t.Errorf("/getSettings: %v, want the number 10 in it", err)
	}
}
