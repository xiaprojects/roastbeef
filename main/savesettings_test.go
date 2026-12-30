/*
	savesettings_test.go: a save of the settings that is cut short leaves the previous file (#241).
*/

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// settingsOnDisk points the daemon at files of the test and gives, for each way settings are saved, the file and a save.
func settingsOnDisk(t *testing.T) map[string]struct {
	file string
	save func(value int)
} {
	t.Helper()
	www, loc, set := STRATUX_WWW_DIR, configLocation, globalSettings
	errsMu, errs, status := systemErrsMutex, systemErrs, globalStatus.Errors
	t.Cleanup(func() {
		STRATUX_WWW_DIR, configLocation, globalSettings = www, loc, set
		systemErrsMutex, systemErrs, globalStatus.Errors = errsMu, errs, status
	})
	dir := t.TempDir()
	STRATUX_WWW_DIR, configLocation = dir+"/", filepath.Join(dir, "stratux.conf")
	systemErrsMutex, systemErrs, globalStatus.Errors = &sync.Mutex{}, make(map[string]string), nil
	if err := os.Mkdir(filepath.Join(dir, "settings"), 0755); err != nil {
		t.Fatal(err)
	}
	type way = struct {
		file string
		save func(value int)
	}
	ways := map[string]way{
		"stratux.conf": {configLocation, func(v int) { globalSettings.RadarRange = v; saveSettings() }},
		"flight log": {filepath.Join(dir, "hobbsmeter.json"), func(v int) {
			m := &HobbsMeterStratuxPlugin{filePath: filepath.Join(dir, "hobbsmeter.json"), entries: []HobbsEntry{{HobbsTimeMinutes: v}}}
			m.save()
		}},
	}
	for _, name := range []string{"aircraft.json", "ems.json", "navigation.json", "keypad.json"} {
		ways[name] = way{filepath.Join(dir, "settings", name), func(v int) { postSettingsFile(name, v) }}
	}
	return ways
}

func postSettingsFile(name string, value int) int {
	w := httptest.NewRecorder()
	handleSettingsFileRest(w, httptest.NewRequest("POST", "/settings/"+name, strings.NewReader(fmt.Sprintf(`{"value": %d}`, value))))
	return w.Code
}

// The new file is complete before it takes the place of the old one: who has the old one open still reads all of it,
// and a save that cannot write leaves it as it was, with an error.
// Covers: RB-HLR-SYS-020
func TestSettingsSaveReplacesAWholeFile(t *testing.T) {
	for name, way := range settingsOnDisk(t) {
		t.Run(name, func(t *testing.T) {
			way.save(1)
			first, err := os.ReadFile(way.file)
			if err != nil || !json.Valid(first) {
				t.Fatalf("first save: %q, %v", first, err)
			}
			old, err := os.Open(way.file)
			if err != nil {
				t.Fatal(err)
			}
			defer old.Close()

			way.save(2)
			second, _ := os.ReadFile(way.file)
			if !json.Valid(second) || string(second) == string(first) {
				t.Errorf("second save: %q", second)
			}
			if still, _ := io.ReadAll(old); string(still) != string(first) {
				t.Errorf("the save wrote over the file in use: %d bytes of it are left, of %d", len(still), len(first))
			}

			// a save that cannot write, here because the place of its temporary file is taken
			if err := os.Mkdir(way.file+".tmp", 0755); err != nil {
				t.Fatal(err)
			}
			systemErrs, globalStatus.Errors = make(map[string]string), nil
			way.save(3)
			if after, _ := os.ReadFile(way.file); string(after) != string(second) {
				t.Errorf("a failed save changed the file: %q", after)
			}
			if len(globalStatus.Errors) != 1 {
				t.Errorf("a failed save gives the errors %v", globalStatus.Errors)
			}
			if err := os.Remove(way.file + ".tmp"); err != nil {
				t.Errorf("after a failed save: %v", err)
			}
		})
	}
}

// The answer to the display says that the save failed; many saves at once leave one whole file and nothing else; and a
// file that is a link stays one.
// Covers: RB-HLR-SYS-020
func TestSettingsSaveTogetherAndThroughALink(t *testing.T) {
	file := settingsOnDisk(t)["navigation.json"].file
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if code := postSettingsFile("navigation.json", i); code != http.StatusOK {
				t.Errorf("save %d: HTTP %d", i, code)
			}
		}(i)
	}
	wg.Wait()
	if data, err := os.ReadFile(file); err != nil || !json.Valid(data) {
		t.Errorf("after 20 saves at once: %q, %v", data, err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(file)); len(entries) != 1 {
		t.Errorf("files left: %v", entries)
	}

	target := filepath.Join(t.TempDir(), "navigation.json")
	if err := os.Rename(file, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, file); err != nil {
		t.Fatal(err)
	}
	postSettingsFile("navigation.json", 99)
	if info, err := os.Lstat(file); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v, %v", info, err)
	}
	if data, _ := os.ReadFile(target); !strings.Contains(string(data), "99") {
		t.Errorf("the file behind the link has %q", data)
	}

	if err := os.Mkdir(target+".tmp", 0755); err != nil {
		t.Fatal(err)
	}
	if code := postSettingsFile("navigation.json", 100); code != http.StatusInternalServerError {
		t.Errorf("a failed save answers HTTP %d", code)
	}
}
