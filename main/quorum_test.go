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

	quorum_test.go: the sensor quorum on the live sources (quorum.go): what votes, what an
	isolation does to each function's source, the silent alerts, GET /quorum and the flight
	log tables. The vote itself is tested in package quorum.
*/

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaprojects/roastbeef/quorum"
)

const (
	qDevA, qDevB, qDevC = "/dev/ttyACM2", "/dev/ttyACM3", "/dev/ttyACM4"
	qA, qB, qC          = "SERIAL:" + qDevA, "SERIAL:" + qDevB, "SERIAL:" + qDevC
)

// qNode is what one simulated RB-11 reads.
type qNode struct{ roll, pitch, heading, altFt, iasKt float64 }

// lines is the node's $RBATT and $RBAIR, joined as one read. w moves every value a little,
// together: a real sensor is never still.
func (n qNode) lines(w float64) string {
	hPa := 1013.25 * math.Pow(1-(n.altFt+w)/145366.45, 1/0.190284)
	att := fmt.Sprintf("$RBATT,%.2f,%.2f,0,1,0,0,0,0,0,,,,,,,%.2f,,0.5", n.roll+w, n.pitch+w, n.heading+w)
	return appendNmeaChecksum(att) + appendNmeaChecksum(fmt.Sprintf("$RBAIR,%.4f,,,0,%.2f,,", hPa/33.8639, (n.iasKt+w)*1.852))
}

// quorumChild is remoteChild with the vote running at 5 Hz. The returned run feeds the nodes
// for a time; a node missing from the map is silent.
func quorumChild(t *testing.T, priority ...string) (run func(d time.Duration, nodes map[string]qNode), now func() time.Time) {
	step, now := remoteChild(t, priority...)
	quorumLive = quorumRun{}
	quorumAlerts = map[string]*silentAlert{}
	applyQuorumDefaults()
	globalSettings.RemoteSensorDevices = []RemoteSensorDevice{{Device: qDevA}, {Device: qDevB}, {Device: qDevC}}
	tick := 0
	return func(d time.Duration, nodes map[string]qNode) {
		for ; d > 0; d -= 100 * time.Millisecond {
			tick++
			w := []float64{0, 0.1, 0.2, 0.1}[tick/2%4]
			for dev, n := range nodes {
				for _, line := range strings.Split(strings.TrimSpace(n.lines(w)), "\n") {
					handleSerialLine(dev, line, now().Add(100*time.Millisecond))
				}
			}
			if tick%2 == 0 {
				quorumStep(now())
			}
			step(nil)
		}
	}, now
}

func qRow(f quorum.Function) quorumRow { rows, _ := quorumLive.snapshot(); return rows[f] }

func qSource(t *testing.T, f quorum.Function, name string) quorumSourceRow {
	t.Helper()
	_, sources := quorumLive.snapshot()
	for _, s := range sources[f] {
		if s.Source == name {
			return s
		}
	}
	t.Fatalf("%s: no row for %s in %+v", f, name, sources[f])
	return quorumSourceRow{}
}

var qGood = qNode{roll: 2, pitch: 3, heading: 90, altFt: 3000, iasKt: 100}

// With three sources that agree every function votes and shows the first of the list. When
// the shown one goes wrong in one function it is isolated for that function alone: the
// display moves to the next source, the others stay. It returns after 10 s of agreement
// plus the selection's own 10 s.
// Covers: RB-HLR-QRM-040, RB-HLR-QRM-050, RB-HLR-QRM-070
func TestQuorumIsolatesTheWrongSourcePerFunction(t *testing.T) {
	if !inChild(t) {
		return
	}
	set := map[quorum.Function]func(n *qNode){
		quorum.Horizon:  func(n *qNode) { n.roll += 20 },
		quorum.Heading:  func(n *qNode) { n.heading += 40 },
		quorum.Baro:     func(n *qNode) { n.altFt += 600 },
		quorum.Airspeed: func(n *qNode) { n.iasKt += 40 },
	}
	shown := func() [quorum.NumFunctions]string {
		return [quorum.NumFunctions]string{activeAttitudeSource, activeHeadingSource, activeBaroSource, activeAirspeedSourceNow()}
	}
	for bad := quorum.Function(0); bad < quorum.NumFunctions; bad++ {
		run, _ := quorumChild(t, qA, qB, qC)
		good := map[string]qNode{qDevA: qGood, qDevB: qGood, qDevC: qGood}
		run(35*time.Second, good)
		for f := quorum.Function(0); f < quorum.NumFunctions; f++ {
			if r := qRow(f); r.State != int(quorum.OK) || r.Voting != 3 || r.Paired != 3 || r.Source != qA {
				t.Fatalf("three that agree, %s: %+v", f, r)
			}
		}
		wrong := qGood
		set[bad](&wrong)
		faulty := map[string]qNode{qDevA: wrong, qDevB: qGood, qDevC: qGood}
		run(1500*time.Millisecond, faulty)
		if shown() != [quorum.NumFunctions]string{qA, qA, qA, qA} {
			t.Errorf("%s wrong for 1.5 s: shown %v; want no change before 2 s", bad, shown())
		}
		run(1500*time.Millisecond, faulty)
		want := [quorum.NumFunctions]string{qA, qA, qA, qA}
		want[bad] = qB
		if shown() != want {
			t.Errorf("%s wrong for 3 s: shown %v; want %v", bad, shown(), want)
		}
		if r := qRow(bad); r.State != int(quorum.Isolated) || r.Isolated != qA {
			t.Errorf("%s wrong for 3 s: %+v", bad, r)
		}
		if s, o := qSource(t, bad, qA), qSource(t, bad, qB); !s.Isolated || s.NearestRatio <= 1 || o.Isolated || o.NearestRatio > 1 {
			t.Errorf("%s: sources %+v and %+v", bad, s, o)
		}
		run(15*time.Second, good) // agrees 10 s: no longer isolated, still waiting for the selection's 10 s
		if quorumIsolated(bad, qA) || shown()[bad] != qB {
			t.Errorf("%s agrees for 15 s: isolated %v, shown %s; want false, %s", bad, quorumIsolated(bad, qA), shown()[bad], qB)
		}
		run(8*time.Second, good)
		if shown()[bad] != qA {
			t.Errorf("%s agrees for 23 s: shown %s; want %s back", bad, shown()[bad], qA)
		}
	}
}

// Two sources that disagree miscompare and nothing is switched. The alert is silent and
// one per episode; an isolation has its own, naming the device.
// Covers: RB-HLR-QRM-030, RB-HLR-QRM-040
func TestQuorumTwoSourcesOnlyMiscompare(t *testing.T) {
	if !inChild(t) {
		return
	}
	run, _ := quorumChild(t, qA, qB)
	run(35*time.Second, map[string]qNode{qDevA: qGood, qDevB: qGood})
	queued() // the switch at the start is not under test
	before := len(queued())
	wrong := qGood
	wrong.altFt += 400
	run(3*time.Second, map[string]qNode{qDevA: wrong, qDevB: qGood})
	if r := qRow(quorum.Baro); r.State != int(quorum.Miscompare) || r.Isolated != "" || activeBaroSource != qA {
		t.Errorf("two apart: %+v, shown %s; want a miscompare, still %s", r, activeBaroSource, qA)
	}
	clock := time.Now()
	checkQuorumAlerts(clock)
	checkQuorumAlerts(clock.Add(time.Second))
	got := queued()[before:]
	if len(got) != 1 || got[0].Title != "ALT MISCOMP" || !got[0].Active || got[0].Tts != "" {
		t.Fatalf("alerts %+v; want one silent ALT MISCOMP", got)
	}
	if s := sent(t); len(s) != 0 {
		t.Errorf("the display was sent %+v", s)
	}

	run, _ = quorumChild(t, qA, qB, qC)
	run(35*time.Second, map[string]qNode{qDevA: qGood, qDevB: qGood, qDevC: qGood})
	run(3*time.Second, map[string]qNode{qDevA: qGood, qDevB: qGood, qDevC: wrong})
	before = len(queued())
	checkQuorumAlerts(clock)
	if got := queued()[before:]; len(got) != 1 || got[0].Title != "/dev/ttyACM4 ALT DISAGREES - NOT USED" {
		t.Errorf("alerts %+v; want the isolated device", got)
	}
}

// The isolated source stays out when the others stop: the last one standing is the one
// proven wrong, and showing nothing is better.
// Covers: RB-HLR-QRM-050
func TestQuorumIsolatedSourceIsNotTheLastResort(t *testing.T) {
	if !inChild(t) {
		return
	}
	run, _ := quorumChild(t, qA, qB, qC)
	run(35*time.Second, map[string]qNode{qDevA: qGood, qDevB: qGood, qDevC: qGood})
	wrong := qGood
	wrong.roll += 30
	run(3*time.Second, map[string]qNode{qDevA: wrong, qDevB: qGood, qDevC: qGood})
	run(5*time.Second, map[string]qNode{qDevA: wrong})
	if r := qRow(quorum.Horizon); activeAttitudeSource != ATT_SRC_NONE || r.State != int(quorum.NoComp) || r.Isolated != qA {
		t.Errorf("shown %q, %+v; want no attitude, no compare, %s isolated", activeAttitudeSource, r, qA)
	}
	if !isAHRSInvalidValue(mySituation.AHRSRoll) {
		t.Errorf("roll %v; want invalid", mySituation.AHRSRoll)
	}
}

// The unit's own sensors, isolated: the display leaves them, and their loops, which go on
// reading, do not write over the source that took over nor bring the value back.
// Covers: RB-HLR-QRM-040
func TestQuorumIsolatesTheInternalSensors(t *testing.T) {
	if !inChild(t) {
		return
	}
	run, now := quorumChild(t, ATT_SRC_INTERNAL, qA, qB)
	globalStatus.IMUConnected, globalStatus.BMPConnected, globalStatus.AirspeedConnected = true, true, true
	globalSettings.BMP_Sensor_Enabled, globalSettings.MS4525DO_Enabled = true, true
	n := 0
	internal := func(d time.Duration, v qNode) {
		for ; d > 0; d -= 100 * time.Millisecond {
			n++
			w := []float64{0, 0.1, 0.2, 0.1}[n/2%4]
			stamp := now().Add(100 * time.Millisecond)
			mySituation.muAttitude.Lock()
			internalAttitudeTime, internalRoll, internalPitch = stamp, v.roll+w, v.pitch+w
			setInternalHeadingLocked(v.heading+w, true, stamp)
			mySituation.muAttitude.Unlock()
			mySituation.muBaro.Lock()
			internalBaroTime, internalBaroAltitude = stamp, v.altFt+w
			mySituation.muBaro.Unlock()
			remoteMu.Lock()
			internalAirspeed, internalAirspeedTime = v.iasKt+w, stamp
			remoteMu.Unlock()
			run(100*time.Millisecond, map[string]qNode{qDevA: qGood, qDevB: qGood})
		}
	}
	internal(35*time.Second, qGood)
	for f := quorum.Function(0); f < quorum.NumFunctions; f++ {
		if r := qRow(f); r.State != int(quorum.OK) || r.Voting != 3 || r.Source != ATT_SRC_INTERNAL {
			t.Fatalf("agreeing, %s: %+v", f, r)
		}
	}
	internal(4*time.Second, qNode{roll: -30, pitch: 3, heading: 200, altFt: 4000, iasKt: 30})
	if activeAttitudeSource != qA || activeHeadingSource != qA || activeBaroSource != qA || activeAirspeedSourceNow() != qA {
		t.Errorf("shown %s %s %s %s; want %s", activeAttitudeSource, activeHeadingSource, activeBaroSource, activeAirspeedSourceNow(), qA)
	}
	if math.Abs(mySituation.AHRSMagHeading-90) > 1 {
		t.Errorf("heading %v; want the backup's 90", mySituation.AHRSMagHeading)
	}
	if msg := systemErrs["attitude-source"]; !strings.Contains(msg, "INTERNAL disagrees with the others, attitude from "+qA) {
		t.Errorf("attitude-source %q", msg)
	}
	// Both backups stop: the isolated sensors do not come back.
	for i := 0; i < 50; i++ {
		stamp := now().Add(100 * time.Millisecond)
		mySituation.muAttitude.Lock()
		internalAttitudeTime, internalRoll = stamp, -30
		setInternalHeadingLocked(200, true, stamp)
		mySituation.muAttitude.Unlock()
		run(100*time.Millisecond, nil)
	}
	if activeHeadingSource != ATT_SRC_NONE || !isAHRSInvalidValue(mySituation.AHRSMagHeading) || !remoteAirspeedActive(true) {
		t.Errorf("backups gone: heading %v from %q, the pitot may write: %v; want none", mySituation.AHRSMagHeading,
			activeHeadingSource, !remoteAirspeedActive(true))
	}
}

// NETWORK votes only while the EFIS frame counters move, and its heading, which can be
// RB-01's own magnetometer sent back, is listed but never compared. A magnetometer-only node
// is held above 10 deg of bank and votes again at once below it.
// Covers: RB-HLR-QRM-030, RB-HLR-QRM-060
func TestQuorumWhatVotes(t *testing.T) {
	if !inChild(t) {
		return
	}
	run, _ := quorumChild(t, ATT_SRC_NETWORK, qA)
	addonsBridge.bridgeFloatChanged = map[string]time.Time{}
	tick := float32(0)
	efis := func(seconds int, moving bool, nodes map[string]qNode) {
		for i := 0; i < seconds; i++ {
			if moving {
				tick += 1000
			}
			addonsBridge.setFloats(map[string]float32{"ahrs_time_ms": tick, "airdata_counter_ms": tick, "roll_deg": 2, "pitch_deg": 3,
				"heading_deg": 250, "press_alt_m": 914.4, "baro_vs_mps": 0, "ias_mps": 51.44})
			run(time.Second, nodes)
		}
	}
	efis(35, true, map[string]qNode{qDevA: qGood})
	for _, f := range []quorum.Function{quorum.Horizon, quorum.Baro, quorum.Airspeed} {
		if r := qRow(f); r.State != int(quorum.OK) || r.Voting != 2 {
			t.Errorf("EFIS and node, %s: %+v; want two agreeing", f, r)
		}
	}
	if r, s := qRow(quorum.Heading), qSource(t, quorum.Heading, ATT_SRC_NETWORK); r.State != int(quorum.NoComp) || r.Paired != 1 ||
		s.Status != QUORUM_SRC_NOT_COMPARE || s.Value != 250 {
		t.Errorf("EFIS heading: %+v %+v; want listed, not compared", r, s)
	}
	efis(4, false, map[string]qNode{qDevA: qGood})
	if r, s := qRow(quorum.Horizon), qSource(t, quorum.Horizon, ATT_SRC_NETWORK); r.State != int(quorum.NoComp) || r.Paired != 2 ||
		s.Status != QUORUM_SRC_NO_DATA || s.AgeMs < 3000 {
		t.Errorf("EFIS counters stopped: %+v %+v; want no compare", r, s)
	}

	// A magnetometer on its own next to a full node.
	run, now := quorumChild(t, qA, qB)
	mag := func(d time.Duration, roll float64) {
		for ; d > 0; d -= 100 * time.Millisecond {
			v := bodyField(90, roll, 3)
			handleSerialLine(qDevB, appendNmeaChecksum(fmt.Sprintf("$RBATT,,,,,,,,,,,,,%.3f,%.3f,%.3f,,,", v[0], v[1], v[2])), now().Add(100*time.Millisecond))
			n := qGood
			n.roll = roll
			run(100*time.Millisecond, map[string]qNode{qDevA: n})
		}
	}
	mag(35*time.Second, 0)
	if r := qRow(quorum.Heading); r.State != int(quorum.OK) || r.Voting != 2 {
		t.Errorf("magnetometer node, wings level: %+v; want two agreeing", r)
	}
	mag(20*time.Second, 30)
	if s := qSource(t, quorum.Heading, qB); s.Status != QUORUM_SRC_HELD {
		t.Errorf("magnetometer node in a 30 deg bank: %+v; want held", s)
	}
	mag(time.Second, 0)
	if r := qRow(quorum.Heading); r.Voting != 2 {
		t.Errorf("wings level again for 1 s: %+v; want it voting", r)
	}
}

// A source's installation offset is taken off before comparing, and only there: the value
// shown stays the source's. Wrong entries are refused.
// Covers: RB-HLR-QRM-090
func TestQuorumOffsets(t *testing.T) {
	if !inChild(t) {
		return
	}
	run, _ := quorumChild(t, qA, qB)
	low := qGood
	low.pitch -= 8
	both := map[string]qNode{qDevA: low, qDevB: qGood}
	run(35*time.Second, both)
	if r := qRow(quorum.Horizon); r.State != int(quorum.Miscompare) {
		t.Fatalf("8 deg nose-low: %+v; want a miscompare", r)
	}
	req := httptest.NewRequest("POST", "/setSettings", strings.NewReader(`{"Quorum_Offsets": [{"Source": "`+qA+`", "Pitch": -8}]}`))
	handleSettingsSetRequest(httptest.NewRecorder(), req)
	run(8*time.Second, both)
	if r := qRow(quorum.Horizon); r.State != int(quorum.OK) || r.MaxDiff > 0.5 {
		t.Errorf("offset -8: %+v; want agreement", r)
	}
	if math.Abs(mySituation.AHRSPitch+5) > 0.3 {
		t.Errorf("shown pitch %v; want the source's own -5", mySituation.AHRSPitch)
	}
	for _, body := range []string{`[{"Source": "nobody"}]`, `[{"Source": "INTERNAL", "Pitch": 31}]`, `"x"`,
		`[{"Source": "INTERNAL"}, {"Source": "internal"}]`} {
		var v interface{}
		json.Unmarshal([]byte(body), &v)
		if setQuorumOffsets(v) {
			t.Errorf("%s accepted", body)
		}
	}
	if len(globalSettings.Quorum_Offsets) != 1 {
		t.Errorf("a refused list changed the setting: %+v", globalSettings.Quorum_Offsets)
	}
}

// The power-up test's result is in /status and the log, and a failed one raises COMP FAIL.
// Covers: RB-HLR-QRM-080
func TestQuorumSelfTestIsReported(t *testing.T) {
	if !inChild(t) {
		return
	}
	run, _ := quorumChild(t, qA)
	quorumSelfTest()
	run(time.Second, map[string]qNode{qDevA: qGood})
	publishQuorum()
	if globalStatus.Quorum.SelfTest != 1 || qRow(quorum.Horizon).SelfTest != 1 {
		t.Fatalf("self-test %d, row %d; want 1", globalStatus.Quorum.SelfTest, qRow(quorum.Horizon).SelfTest)
	}
	before := len(queued())
	checkQuorumAlerts(time.Now())
	if got := queued()[before:]; len(got) != 0 {
		t.Errorf("passed: alerts %+v", got)
	}
	quorumLive.selfTest = 2
	run(time.Second, map[string]qNode{qDevA: qGood})
	checkQuorumAlerts(time.Now())
	if got := queued()[before:]; len(got) != 1 || got[0].Title != "COMP FAIL" {
		t.Errorf("failed: alerts %+v; want COMP FAIL", got)
	}
}

// The flight log holds what a review needs: a row per function and per source every second
// while two or more are compared, with the peak between rows, once a minute for a single
// source, and each device's sentence counters. GET /quorum gives the same rows.
// Covers: RB-HLR-QRM-090
func TestQuorumFlightLog(t *testing.T) {
	if !inChild(t) {
		return
	}
	ch := withFlightLog(t, true)
	count := func() map[string]int {
		n := map[string]int{}
		for len(ch) > 0 {
			r := <-ch
			switch m := r.data.(type) {
			case quorumRow:
				n[m.Function]++
			case quorumSourceRow:
				n[m.Function+" "+m.Source]++
			case RemoteSensorStatus:
				n[m.Device]++
			}
		}
		return n
	}
	run, now := quorumChild(t, qA)
	globalSettings.ReplayLog = true
	one := map[string]qNode{qDevA: qGood}
	run(2*time.Second, one)
	total := map[string]int{}
	for i := 0; i < 120; i++ {
		run(time.Second, one)
		logQuorum(now())
		for k, n := range count() {
			total[k] += n
		}
	}
	if n := total["Horizon"]; n < 2 || n > 5 {
		t.Errorf("one source for 2 min: %d horizon rows; want one a minute and the changes", n)
	}

	run, now = quorumChild(t, qA, qB, qC)
	globalSettings.ReplayLog = true
	three := map[string]qNode{qDevA: qGood, qDevB: qGood, qDevC: qGood}
	run(35*time.Second, three)
	handleSerialLine(qDevC, "$RBATT,1,2,3*00", now())
	globalStatus.RemoteSensors = []RemoteSensorStatus{{Device: qDevC, Source: qC, Opened: true, Offers: "HLTMBA", Sentences: 700, Rejected: 1}}
	if r, _ := remoteSnapshot(qDevC); r.sentences != 700 || r.rejected != 1 {
		t.Errorf("counted %d good and %d bad sentences; want 700, 1", r.sentences, r.rejected)
	}
	logQuorum(now())
	count()
	// A spike of 0.4 s between two rows: gone when the row is written, kept as the peak.
	wrong := qGood
	wrong.altFt += 900
	run(400*time.Millisecond, map[string]qNode{qDevA: qGood, qDevB: qGood, qDevC: wrong})
	run(600*time.Millisecond, three)
	if r := qRow(quorum.Baro); r.MaxDiff > 5 || r.PeakDiff < 800 || r.PeakRatio < 4 {
		t.Errorf("after a spike: %+v; want it in PeakDiff only", r)
	}

	// Through the real tables.
	savedTs, savedCur, savedIns, savedBatch := dataLogTimestamps, dataLogCurTimestamp, insertString, insertBatchIfs
	t.Cleanup(func() {
		dataLogTimestamps, dataLogCurTimestamp, insertString, insertBatchIfs = savedTs, savedCur, savedIns, savedBatch
	})
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "flightlog-test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	makeTable(StratuxTimestamp{}, "timestamp", db)
	makeTable(quorumRow{}, "quorum", db)
	makeTable(quorumSourceRow{}, "quorum_source", db)
	makeTable(RemoteSensorStatus{}, "remote_sensor", db)
	insertString, insertBatchIfs = make(map[string]string), make(map[string][][]interface{})
	dataLogTimestamps, dataLogCurTimestamp = []StratuxTimestamp{{PreferredTime_value: time.Now()}}, 0
	logQuorum(now())
	for len(ch) > 0 {
		r := <-ch
		insertData(r.data, r.tbl, db, 0)
	}
	for tbl, want := range map[string]int{"quorum": 4, "quorum_source": 12, "remote_sensor": 1} {
		if _, err := bulkInsert(tbl, db); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + tbl).Scan(&n); err != nil || n != want {
			t.Errorf("%s: %d rows, %v; want %d", tbl, n, err, want)
		}
	}
	var state, voting, inUse int
	var peak, alt float64
	if err := db.QueryRow(`SELECT q.State, q.Voting, q.PeakDiff, s.InUse, s.Value FROM quorum q JOIN quorum_source s
		ON s.timestamp_id = q.timestamp_id AND s.Function = q.Function WHERE q.Function = 'Baro' AND s.Source = ?`, qA).
		Scan(&state, &voting, &peak, &inUse, &alt); err != nil {
		t.Fatal(err)
	}
	if state != 1 || voting != 3 || peak < 800 || inUse != 1 || math.Abs(alt-3000) > 2 {
		t.Errorf("logged state %d voting %d peak %v inUse %d alt %v", state, voting, peak, inUse, alt)
	}
	if r := qRow(quorum.Baro); r.PeakDiff != 0 {
		t.Errorf("the peak is not reset by a row: %v", r.PeakDiff)
	}

	w := httptest.NewRecorder()
	handleQuorumGet(w, httptest.NewRequest("GET", "/quorum", nil))
	var got struct{ Functions []QuorumFunctionDetail }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Functions) != 4 ||
		got.Functions[2].Function != "Baro" || len(got.Functions[2].Sources) != 3 {
		t.Errorf("GET /quorum: %v %s", err, w.Body.String())
	}
}

// One whole step on three full nodes, samples collected and rows built included. In a child
// process, as it takes over the daemon's state.
func TestQuorumStepCost(t *testing.T) {
	if !inChild(t) {
		return
	}
	run, _ := quorumChild(t, qA, qB, qC)
	good := map[string]qNode{qDevA: qGood, qDevB: qGood, qDevC: qGood}
	run(35*time.Second, good)
	at := stratuxClock.Time
	r := testing.Benchmark(func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			quorumStep(at)
		}
	})
	t.Logf("%s %s", r, r.MemString())
	// Far above the real cost, not to fail on a busy machine: it catches a step gone wild.
	if d := time.Duration(r.NsPerOp()); d > 5*time.Millisecond {
		t.Errorf("a step takes %v", d)
	}
}
