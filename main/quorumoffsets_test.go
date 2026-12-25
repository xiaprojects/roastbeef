package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// offsetsLog writes a flight log with the daemon's own tables: taxi, a climb and turns where
// the sources differ wildly, and calm seconds of level flight where they differ by their offset
// and a little noise. drift is added to the RB-02's altitude over the level flight, ft.
func offsetsLog(t *testing.T, path string, calm int, drift float64) {
	t.Helper()
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	makeTable(StratuxTimestamp{}, "timestamp", db)
	makeTable(mySituation, "mySituation", db)
	makeTable(quorumSourceRow{}, "quorum_source", db)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...interface{}) {
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	id := 0
	row := func(gs, vs, roll, extra, driftFt float64) {
		noise := []float64{-0.3, 0, 0.3}[id/10%3]
		exec("INSERT INTO mySituation (GPSFixQuality, GPSGroundSpeed, GPSVerticalSpeed, AHRSRoll, timestamp_id) VALUES (1, ?, ?, ?, ?)", gs, vs, roll, id)
		src := func(function, source, status string, roll, pitch, value float64) {
			exec("INSERT INTO quorum_source (Function, Source, Status, Isolated, Frozen, Roll, Pitch, Value, timestamp_id) VALUES (?, ?, ?, 1, 0, ?, ?, ?, ?)",
				function, source, status, roll, pitch, value, id+1)
		}
		src("Horizon", "NETWORK", "VOTING", roll, 1, 0)
		src("Horizon", "INTERNAL", "VOTING", roll+0.1+noise+extra, 1-3.8+noise+extra, 0)
		src("Horizon", "SERIAL:/dev/ttyACM2", "VOTING", roll-1.1+noise, 1-4.8+noise, 0)
		src("Horizon", "SERIAL:/dev/ttyACM9", "SETTLING", 50, 50, 0) // never voted: no offset
		src("Heading", "NETWORK", "NOT COMPARED", 0, 0, 90)
		src("Heading", "INTERNAL", "VOTING", 0, 0, 100)
		src("Baro", "NETWORK", "VOTING", 0, 0, 3000)
		src("Baro", "INTERNAL", "VOTING", 0, 0, 3000+69.6+10*noise+20*extra)
		src("Baro", "SERIAL:/dev/ttyACM2", "VOTING", 0, 0, 3000+39+driftFt)
		id += 10
	}
	for i := 0; i < 300; i++ {
		row(5, 0, 0, 8, 0)     // taxi
		row(90, 15, 0, 8, 0)   // climb
		row(100, 0, 30, -9, 0) // turn
	}
	for i := 0; i < calm; i++ {
		row(110, 1, 2, 0, drift*float64(i)/float64(calm))
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// The offsets proposed are the sources' differences from the reference in level flight only,
// under the names the priority list uses, from the newest log that has them; what is not
// steady is refused with its reason, and nothing is changed.
// Covers: RB-HLR-QRM-100
func TestQuorumOffsetsFromAFlightLog(t *testing.T) {
	if !inChild(t) {
		return
	}
	dir := t.TempDir()
	globalSettings.ReplayLogPath = dir
	globalSettings.AttitudeSourcePriority = []string{"INTERNAL", "RB-SERIAL", "NETWORK"}
	globalSettings.AttitudeSerialInDevice = "/dev/ttyACM2"
	applyQuorumDefaults()
	get := func(query string) (int, quorumMeasurement, string) {
		w := httptest.NewRecorder()
		handleQuorumOffsetsGet(w, httptest.NewRequest("GET", "/quorum/offsets"+query, nil))
		var m quorumMeasurement
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code, m, w.Body.String()
	}
	show := func(m quorumMeasurement) (out []string) {
		v := func(p *float64) string {
			if p == nil {
				return "-"
			}
			return fmt.Sprint(*p)
		}
		for _, s := range m.Sources {
			out = append(out, strings.Join([]string{s.Source, v(s.Pitch), v(s.Roll), v(s.Heading), v(s.AltitudeFt), v(s.AirspeedKt), fmt.Sprint(s.Samples)}, " "))
		}
		return out
	}
	if code, _, _ := get("?reference=NETWORK"); code != http.StatusNotFound {
		t.Errorf("no log at all: %d; want 404", code)
	}
	for _, q := range []string{"", "?reference=nobody"} {
		if code, _, _ := get(q); code != http.StatusBadRequest {
			t.Errorf("GET /quorum/offsets%s: %d; want 400", q, code)
		}
	}

	good := filepath.Join(dir, "flightlog-20261224100000.0001.sqlite")
	offsetsLog(t, good, 200, 0)
	// Newer, but nothing to measure in them: a short hop, a log from before the quorum, no database.
	offsetsLog(t, filepath.Join(dir, "flightlog-20261224110000.0001.sqlite"), 20, 0)
	db, _ := sql.Open("sqlite3", filepath.Join(dir, "flightlog-20261224120000.0001.sqlite"))
	makeTable(mySituation, "mySituation", db)
	db.Close()
	os.WriteFile(filepath.Join(dir, "flightlog-20261224130000.0001.sqlite"), []byte("not a database"), 0644)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(good, old, old)

	code, m, body := get("?reference=network")
	want := "[INTERNAL -3.8 0.1 - 70 - 200 RB-SERIAL -4.8 -1.1 - 39 - 200]"
	if got := fmt.Sprint(show(m)); code != http.StatusOK || got != want || m.Log != filepath.Base(good) || m.Reference != "NETWORK" || len(m.Refused) != 0 {
		t.Errorf("%d %s\n got %s\nwant %s", code, body, got, want)
	}
	if len(globalSettings.Quorum_Offsets) != 0 {
		t.Error("measuring set the offsets")
	}
	// The same from the other side.
	if _, m, _ := get("?reference=RB-SERIAL"); fmt.Sprint(show(m)) != "[INTERNAL 1 1.2 - 31 - 200 NETWORK 4.8 1.1 - -39 - 200]" {
		t.Errorf("against the RB-02: %v", show(m))
	}

	drifting := filepath.Join(dir, "flightlog-20261224140000.0001.sqlite")
	offsetsLog(t, drifting, 200, 900)
	_, m, _ = get("?reference=NETWORK")
	if m.Log != filepath.Base(drifting) || len(m.Refused) != 1 || !strings.HasPrefix(m.Refused[0], "RB-SERIAL altitude: not steady") ||
		len(m.Sources) != 2 || m.Sources[1].AltitudeFt != nil || m.Sources[1].Pitch == nil {
		t.Errorf("a drifting altitude: %v, refused %q; want it refused and the rest kept", show(m), m.Refused)
	}
}
