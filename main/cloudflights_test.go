package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMarkNewFlightLogFollowsTheSetting(t *testing.T) {
	saved := globalSettings.CloudUpload_Auto
	defer func() { globalSettings.CloudUpload_Auto = saved }()
	dir := t.TempDir()
	path := filepath.Join(dir, "flightlog-20261223101500.0042.sqlite")

	globalSettings.CloudUpload_Auto = true
	markNewFlightLog(path)
	if _, err := os.Stat(path + flightLogNoUploadSuffix); !os.IsNotExist(err) {
		t.Errorf("auto on: marker created")
	}
	globalSettings.CloudUpload_Auto = false
	markNewFlightLog(path)
	if _, err := os.Stat(path + flightLogNoUploadSuffix); err != nil {
		t.Errorf("auto off: no marker: %v", err)
	}
}

func TestListCloudFlightsNewestFirstWithMarkers(t *testing.T) {
	dir := t.TempDir()
	old := "flightlog-20261201090000.0001.sqlite"
	cur := "flightlog-20261223101500.0042.sqlite"
	writeFiles(t, dir, old, old+"-wal", old+flightLogNoUploadSuffix, cur, "stratux.log")
	past := time.Now().Add(-48 * time.Hour)
	os.Chtimes(filepath.Join(dir, old), past, past)

	got := listCloudFlights(dir, cur)
	if len(got) != 2 || got[0].Name != cur || got[1].Name != old {
		t.Fatalf("list: %+v", got)
	}
	if !got[0].Upload || !got[0].InUse || got[1].Upload || got[1].InUse {
		t.Errorf("flags: %+v", got)
	}
}

func TestCloudFlightsHandlerTogglesTheMarker(t *testing.T) {
	saved := globalSettings.ReplayLogPath
	defer func() { globalSettings.ReplayLogPath = saved }()
	dir := t.TempDir()
	globalSettings.ReplayLogPath = dir
	name := "flightlog-20261223101500.0042.sqlite"
	writeFiles(t, dir, name)

	post := func(body string) (int, CloudFlights) {
		rec := httptest.NewRecorder()
		handleCloudFlights(rec, httptest.NewRequest(http.MethodPost, "/cloud/flights", strings.NewReader(body)))
		var res CloudFlights
		json.Unmarshal(rec.Body.Bytes(), &res)
		return rec.Code, res
	}
	if code, res := post(`{"name":"` + name + `","upload":false}`); code != 200 || len(res.Flights) != 1 || res.Flights[0].Upload {
		t.Errorf("upload false: %d %+v", code, res)
	}
	if _, err := os.Stat(filepath.Join(dir, name+flightLogNoUploadSuffix)); err != nil {
		t.Errorf("no marker: %v", err)
	}
	if code, res := post(`{"name":"` + name + `","upload":true}`); code != 200 || !res.Flights[0].Upload {
		t.Errorf("upload true: %d %+v", code, res)
	}
	if _, err := os.Stat(filepath.Join(dir, name+flightLogNoUploadSuffix)); !os.IsNotExist(err) {
		t.Errorf("marker left")
	}
	for _, bad := range []string{
		`{"name":"../etc/passwd.sqlite","upload":false}`,
		`{"name":"stratux.log","upload":false}`,
		`{"name":"` + name + `"}`,
	} {
		if code, _ := post(bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
	if code, _ := post(`{"name":"flightlog-missing.sqlite","upload":false}`); code != http.StatusNotFound {
		t.Errorf("missing: %d, want 404", code)
	}
}

func TestCleanFlightLogsTakesTheMarkers(t *testing.T) {
	dir := t.TempDir()
	old := "flightlog-20261201090000.0001.sqlite"
	cur := "flightlog-20261223101500.0042.sqlite"
	writeFiles(t, dir, old, old+flightLogNoUploadSuffix, cur, cur+flightLogNoUploadSuffix)
	res := cleanFolder([]string{dir}, isFlightLog, cur)
	if res.Deleted != 2 || len(res.Skipped) != 2 {
		t.Errorf("clean: %+v", res)
	}
}
