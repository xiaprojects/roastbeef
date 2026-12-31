/*
	ota_test.go: the OTA requests to RB-Cloud, against a fake server.

	RB-Cloud keeps the packages of each product model apart, and the model is part of
	the URL: docs/tech-debt/ota-model-url.md, issue #305.
*/

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// otaServer answers the model URLs as RB-Cloud does, for RB-01 only, and records the requests
func otaServer(t *testing.T) (*httptest.Server, *[]string) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.RequestURI())
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		switch {
		case r.URL.Query().Get("Authorization") != "TOKEN":
			http.Error(w, `{"error":"Invalid or expired token"}`, http.StatusUnauthorized)
		case len(parts) != 4:
			http.Error(w, `{"success":false,"error":"No model field"}`, http.StatusBadRequest)
		case parts[3] != "RB-01":
			w.Write([]byte("[]"))
		default:
			w.Write([]byte(`[{"version":3,"component":"cloud","file":"cloud-3-20261112","md5sum":"2c2e","size":4396}]`))
		}
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

func withOTAConfig(t *testing.T, config map[string]string) {
	js, _ := json.Marshal(config)
	saved := otaConfigPath
	t.Cleanup(func() { otaConfigPath = saved })
	otaConfigPath = writeCloudConfig(t, string(js))
}

// An rb-cloud.json without a model, as every unit in the field has, is an RB-01.
func TestOTAListWithoutAModelIsRB01(t *testing.T) {
	server, requests := otaServer(t)
	for name, config := range map[string]map[string]string{
		"missing": {},
		"empty":   {"model": ""},
		"blank":   {"model": "  "},
	} {
		*requests = nil
		config["device_id"], config["base_url"], config["authorization"] = "I-TEST", server.URL+"/api", "TOKEN"
		withOTAConfig(t, config)
		updates, err := ota.FetchAvailableUpdates("")
		if err != nil || len(updates) != 1 || updates[0].File != "cloud-3-20261112" || updates[0].Version != 3 {
			t.Errorf("%s: %+v, %v", name, updates, err)
		}
		if want := "/api/updates/I-TEST/RB-01?Authorization=TOKEN"; len(*requests) != 1 || (*requests)[0] != want {
			t.Errorf("%s: requested %v, want %s", name, *requests, want)
		}
	}
}

// Another product asks for its own packages: none on the server is an empty list, not an error.
func TestOTAListSendsTheConfiguredModel(t *testing.T) {
	server, requests := otaServer(t)
	withOTAConfig(t, map[string]string{"device_id": "I-TEST", "base_url": server.URL + "/api", "authorization": "TOKEN", "model": "RB-03"})
	updates, err := ota.FetchAvailableUpdates("")
	if err != nil || len(updates) != 0 {
		t.Errorf("%+v, %v", updates, err)
	}
	if want := "/api/updates/I-TEST/RB-03?Authorization=TOKEN"; len(*requests) != 1 || (*requests)[0] != want {
		t.Errorf("requested %v, want %s", *requests, want)
	}
}

// The download is under the same model as the list. ApplyUpdate itself starts a
// background install, so only its URL is checked.
func TestOTADownloadURLHasTheModel(t *testing.T) {
	withOTAConfig(t, map[string]string{"device_id": "I-TEST", "base_url": "https://cloud.test/api", "authorization": "TOKEN"})
	config, err := ota.loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	want := "https://cloud.test/api/updates/I-TEST/RB-01/cloud-3-20261112/download?Authorization=TOKEN"
	if got := config.updatesDownloadURL("cloud-3-20261112"); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A model the server would refuse, or that could change the URL or the shell command of the
// install, never leaves the unit: no request, no install.
func TestOTARefusesAnInvalidModel(t *testing.T) {
	server, requests := otaServer(t)
	for _, model := range []string{"RB 01", "RB/01", "../RB-01", "RB-01?x=", `RB-01";id;"`, "$(id)", "RB-01'", "RB-01\nX", strings.Repeat("R", 33)} {
		withOTAConfig(t, map[string]string{"device_id": "I-TEST", "base_url": server.URL + "/api", "authorization": "TOKEN", "model": model})
		if _, err := ota.FetchAvailableUpdates(""); err == nil || !strings.Contains(err.Error(), "invalid model") {
			t.Errorf("%q: list: %v", model, err)
		}
		if err := ota.ApplyUpdate(UpdateInfo{Component: "test", File: "test-1-20260101"}); err == nil || !strings.Contains(err.Error(), "invalid model") {
			t.Errorf("%q: install: %v", model, err)
		}
	}
	if len(*requests) != 0 {
		t.Errorf("requests with an invalid model: %v", *requests)
	}
	withOTAConfig(t, map[string]string{"device_id": "I-TEST", "base_url": server.URL + "/api", "authorization": "TOKEN", "model": strings.Repeat("R", 32)})
	if _, err := ota.FetchAvailableUpdates(""); err != nil {
		t.Errorf("32 characters: %v", err)
	}
}

// A refused token, no server or no file: the OTA page gets an empty list.
func TestOTAErrorsGiveAnEmptyPage(t *testing.T) {
	server, _ := otaServer(t)
	page := func() string {
		recorder := httptest.NewRecorder()
		handleUpdatesAvailableGetRequest(recorder, httptest.NewRequest("GET", "/updates/available", nil))
		return strings.TrimSpace(recorder.Body.String())
	}
	config := map[string]string{"device_id": "I-TEST", "base_url": server.URL + "/api", "authorization": "DEMO"}
	withOTAConfig(t, config)
	if got := page(); got != "[]" {
		t.Errorf("DEMO token: %s", got)
	}
	config["authorization"] = "TOKEN"
	withOTAConfig(t, config)
	if got := page(); !strings.Contains(got, `"file":"cloud-3-20261112"`) {
		t.Errorf("good token: %s", got)
	}
	server.Close()
	if got := page(); got != "[]" {
		t.Errorf("no server: %s", got)
	}
	otaConfigPath += ".missing"
	if got := page(); got != "[]" {
		t.Errorf("no file: %s", got)
	}
}

// The settings page writes the aircraft and the token: the model stays.
func TestCloudConfigKeepsTheModel(t *testing.T) {
	withOTAConfig(t, map[string]string{"device_id": "I-OLD", "base_url": "https://cloud.test/api", "authorization": "DEMO", "model": "RB-03"})
	if err := saveCloudConfig(otaConfigPath, CloudConfigUpdate{DeviceID: "I-NEW"}, cloudNow); err != nil {
		t.Fatal(err)
	}
	config, err := ota.loadConfig()
	if err != nil || config.DeviceID != "I-NEW" || config.Model != "RB-03" {
		t.Errorf("%+v, %v", config, err)
	}
}

// GET /updates/remote?model=RB-11 lists the packages of a device connected to this unit; without
// a model, those of the unit. The unit's own list and install do not change.
func TestOTARemoteListOfAnotherModel(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.RequestURI())
		if strings.HasSuffix(r.URL.Path, "/RB-11") {
			w.Write([]byte(`[{"version":7,"component":"firmware","file":"firmware-7-20261220","md5sum":"ab","size":1700000}]`))
		} else {
			w.Write([]byte(`[{"version":3,"component":"cloud","file":"cloud-3-20261112","md5sum":"2c2e","size":4396}]`))
		}
	}))
	defer server.Close()
	withOTAConfig(t, map[string]string{"device_id": "I-TEST", "base_url": server.URL + "/api", "authorization": "TOKEN"})
	get := func(handler http.HandlerFunc, target string) string {
		recorder := httptest.NewRecorder()
		handler(recorder, httptest.NewRequest("GET", target, nil))
		return strings.TrimSpace(recorder.Body.String())
	}
	for _, c := range []struct {
		handler             http.HandlerFunc
		target, model, file string
	}{
		{handleUpdatesRemoteGetRequest, "/updates/remote?model=RB-11", "RB-11", "firmware-7-20261220"},
		{handleUpdatesRemoteGetRequest, "/updates/remote", "RB-01", "cloud-3-20261112"},
		{handleUpdatesAvailableGetRequest, "/updates/available", "RB-01", "cloud-3-20261112"},
	} {
		requests = nil
		if got := get(c.handler, c.target); !strings.Contains(got, `"file":"`+c.file+`"`) {
			t.Errorf("%s: %s", c.target, got)
		}
		if want := "/api/updates/I-TEST/" + c.model + "?Authorization=TOKEN"; len(requests) != 1 || requests[0] != want {
			t.Errorf("%s: requested %v, want %s", c.target, requests, want)
		}
	}
	requests = nil
	for _, model := range []string{"..%2FRB-11", "RB%2011", "RB-11%3Fx=", strings.Repeat("R", 33)} {
		if got := get(handleUpdatesRemoteGetRequest, "/updates/remote?model="+model); got != "[]" {
			t.Errorf("%s: %s", model, got)
		}
	}
	if len(requests) != 0 {
		t.Errorf("requests with an invalid model: %v", requests)
	}
}

// otaScript puts a script in the place of update_script.sh that writes the arguments it got, one
// per line, and returns them. nil: it was not started
func otaScript(t *testing.T) func(wait time.Duration) []string {
	dir := t.TempDir()
	saved, savedLog := otaUpdateScript, otaLogDir
	t.Cleanup(func() { otaUpdateScript, otaLogDir = saved, savedLog })
	otaUpdateScript, otaLogDir = filepath.Join(dir, "update_script.sh"), dir
	if err := os.WriteFile(otaUpdateScript, []byte("#!/bin/bash\nread -a stat < /proc/$$/stat\n[ ${stat[5]} = $$ ] && echo own session\nprintf '%s\\n' \"$@\" > \"$(dirname \"$0\")/new\"\nmv \"$(dirname \"$0\")/new\" \"$(dirname \"$0\")/args\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	return func(wait time.Duration) []string {
		var args []byte
		waitFor(wait, func() bool {
			args, _ = os.ReadFile(filepath.Join(dir, "args"))
			return args != nil
		})
		if args == nil {
			return nil
		}
		return strings.Split(strings.TrimRight(string(args), "\n"), "\n")
	}
}

const otaTestMD5 = "2c2e22c2eb82e64517bdc62aeebf114c"

// The packages RB-Cloud has today start the script with its four arguments, in a session of its own
// and with a log of its own.
func TestOTAInstallStartsTheScript(t *testing.T) {
	withOTAConfig(t, map[string]string{"device_id": "I-TEST", "base_url": "https://cloud.test/api", "authorization": "aa-_.bb.cc=="})
	for component, file := range map[string]string{"avionics": "avionics-3-20260511", "cloud": "cloud-2-20260511",
		"ems": "ems-3-20260511", "voiceia": "voiceia-1-20260512", "rb-vor": "rb-vor-10-20261201", "a_b.c": "a_b.c-1-20260512.tgz"} {
		started := otaScript(t)
		if err := ota.ApplyUpdate(UpdateInfo{Component: component, File: file, MD5Sum: otaTestMD5}); err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		want := []string{"https://cloud.test/api/updates/I-TEST/RB-01/" + file + "/download?Authorization=aa-_.bb.cc==",
			"systemctl stop stratux", "systemctl start stratux", otaTestMD5}
		if got := started(5 * time.Second); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: arguments %q, want %q", file, got, want)
		}
		if out, err := os.ReadFile(filepath.Join(otaLogDir, "update-"+component+".log")); err != nil || !strings.Contains(string(out), "own session") {
			t.Errorf("%s: log %q, %v", component, out, err)
		}
	}
}

// Another name, checksum or setting is refused with the reason, and nothing is started.
// Covers: RB-HLR-SYS-040
func TestOTARefusesOtherNames(t *testing.T) {
	good := map[string]string{"device_id": "I-TEST", "base_url": "https://cloud.test/api", "authorization": "TOKEN"}
	var none []func()
	refused := func(reason, value string, update UpdateInfo, config map[string]string) {
		t.Helper()
		started := otaScript(t)
		withOTAConfig(t, config)
		recorder := httptest.NewRecorder()
		js, _ := json.Marshal(update)
		handleUpdatesInstallPostRequest(recorder, httptest.NewRequest("POST", "/updates/install", strings.NewReader(string(js))))
		if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "invalid "+reason) {
			t.Errorf("%s %q: answer %d %q", reason, value, recorder.Code, recorder.Body)
		}
		none = append(none, func() {
			if args := started(0); args != nil {
				t.Errorf("%s %q: started with %q", reason, value, args)
			}
		})
	}
	for _, name := range []string{"", ".", "..", ".cloud", "-cloud", "a b", "a/b", "a;b", "a'b", `a"b`, "a$b", "a`b", "a&b", "a\nb", "cloud\n", "a?b", "a#b", "a%20b", "é", strings.Repeat("a", 129)} {
		refused("file", name, UpdateInfo{Component: "cloud", File: name, MD5Sum: otaTestMD5}, good)
		refused("component", name, UpdateInfo{Component: name, File: "cloud-2-20260511", MD5Sum: otaTestMD5}, good)
	}
	for _, sum := range []string{"", "2c2e", otaTestMD5 + "0", otaTestMD5[1:] + "g", otaTestMD5[1:] + " ", otaTestMD5 + "\n"} {
		refused("checksum", sum, UpdateInfo{Component: "cloud", File: "cloud-2-20260511", MD5Sum: sum}, good)
	}
	for _, c := range [][2]string{{"device_id", ""}, {"device_id", "a b"}, {"device_id", "../x"}, {"device_id", "a'b"},
		{"base_url", ""}, {"base_url", "-o/x"}, {"base_url", "file:///x"}, {"base_url", "https://"}, {"base_url", "https://cloud.test/a b"},
		{"base_url", "https://cloud.test/a'b"}, {"base_url", "https://cloud.test/api?x="}, {"base_url", "https://cloud.test/{a,b}"},
		{"authorization", ""}, {"authorization", "a b"}, {"authorization", "a'b"}, {"authorization", "a&b=c"}} {
		config := map[string]string{c[0]: c[1]}
		for key, value := range good {
			if key != c[0] {
				config[key] = value
			}
		}
		refused(c[0], c[1], UpdateInfo{Component: "cloud", File: "cloud-2-20260511", MD5Sum: otaTestMD5}, config)
	}
	time.Sleep(time.Second) // the time for a script to run
	for _, check := range none {
		check()
	}
}

// Without the script there is an error, not a silent success.
func TestOTAInstallWithoutTheScript(t *testing.T) {
	otaScript(t)
	otaUpdateScript += ".missing"
	withOTAConfig(t, map[string]string{"device_id": "I-TEST", "base_url": "http://192.168.1.5:8080/api", "authorization": "DEMO"})
	if err := ota.ApplyUpdate(UpdateInfo{Component: "cloud", File: "cloud-2-20260511", MD5Sum: otaTestMD5}); err == nil {
		t.Error("no error")
	}
}
