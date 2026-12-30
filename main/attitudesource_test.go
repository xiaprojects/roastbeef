/*
	attitudesource_test.go: the attitude source priority (main/attitudesource.go,
	docs/tech-debt/attitude-source-priority.md): the pure selection, the $RBATT parser,
	the three writers, the gate on the internal sensor loop, the settings.

	Tests that touch the daemon's globals run in a child process (inChild).
*/

package main

import (
	"fmt"
	"math"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
)

// withAttitudeSource makes src the active attitude source for the test, with the lock
// that guards it in place.
func withAttitudeSource(t *testing.T, src string) {
	t.Helper()
	if mySituation.muAttitude == nil {
		mySituation.muAttitude = &sync.Mutex{}
	}
	att, load, turn, heading := activeAttitudeSource, activeLoadSource, activeTurnSource, activeHeadingSource
	t.Cleanup(func() {
		activeAttitudeSource, activeLoadSource, activeTurnSource, activeHeadingSource = att, load, turn, heading
	})
	setAttitudeSources(src)
}

// setAttitudeSources makes src the source of every function.
func setAttitudeSources(src string) {
	activeAttitudeSource, activeLoadSource, activeTurnSource, activeHeadingSource = src, src, src, src
}

// attitudeChildState is the daemon state the writers and the manager need, for a test
// running in a child process.
func attitudeChildState(priority ...string) {
	netMutex, avoidLoopBackMutex, avoidLoopBackMap = &sync.Mutex{}, &sync.Mutex{}, make(map[string]time.Time)
	clientConnections = map[string]connection{}
	addonsBridge.bridgeDataMutex = &sync.Mutex{}
	addonsBridge.bridgeFloatData = make(map[string]float32)
	globalSettings = settings{AttitudeSourcePriority: priority, IMU_Sensor_Enabled: true, AHRSEngine: "simple", IMUMapping: [2]int{-1, 0}}
	setAttitudeSources(ATT_SRC_NONE)
	internalAttitudeTime = time.Time{}
	resetRemoteSensors()
	invalidateAttitudeLocked()
}

// resetRemoteSensors forgets every serial device and the airspeed source.
func resetRemoteSensors() {
	remoteMu.Lock()
	remoteSensors = map[string]*remoteSensor{}
	activeAirspeedSource, internalAirspeedTime = ATT_SRC_NONE, time.Time{}
	remoteMu.Unlock()
}

// serialTiltTime is when the device RB-SERIAL stands for last gave roll and pitch.
func serialTiltTime() time.Time {
	r, _ := remoteSnapshot(aliasSerialDevice())
	return r.tiltTime
}

func postBridge(kv map[string]float32) {
	addonsBridge.bridgeDataMutex.Lock()
	for k, v := range kv {
		addonsBridge.bridgeFloatData[k] = v
	}
	addonsBridge.bridgeDataMutex.Unlock()
}

// The source is the first healthy one in the list, and with INTERNAL alone, the default,
// it is INTERNAL while it is healthy and none while it is not. A source that fails is left
// at once; going back up the list needs 10 s of continuous health, so a flapping source
// cannot move the horizon several times a second. Nothing healthy gives none. Names that
// are not sources are ignored, and an empty or all-unknown list is the default.
// Covers: RB-HLR-ATT-390, RB-HLR-ATT-400, RB-HLR-ATT-410, RB-HLR-ATT-420
func TestSelectAttitudeSource(t *testing.T) {
	const I, N, R = ATT_SRC_INTERNAL, ATT_SRC_NETWORK, ATT_SRC_RBSERIAL
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	h := func(names ...string) map[string]bool {
		m := map[string]bool{}
		for _, n := range names {
			m[n] = true
		}
		return m
	}
	since := func(ago time.Duration, names ...string) map[string]time.Time {
		m := map[string]time.Time{}
		for _, n := range names {
			m[n] = t0.Add(-ago)
		}
		return m
	}

	// The default list.
	for _, list := range [][]string{nil, {}, {I}, {"GPS"}, {"", "x"}} {
		if got := selectAttitudeSource(list, h(I), ATT_SRC_NONE, nil, t0); got != I {
			t.Errorf("list %q, INTERNAL healthy: %q; want INTERNAL", list, got)
		}
		if got := selectAttitudeSource(list, h(N, R), I, nil, t0); got != ATT_SRC_NONE {
			t.Errorf("list %q, only unlisted sources healthy: %q; want none", list, got)
		}
	}

	// Every ordering, all healthy from the start: the first of the list.
	perms := [][]string{{I, N, R}, {I, R, N}, {N, I, R}, {N, R, I}, {R, I, N}, {R, N, I}}
	for _, p := range perms {
		if got := selectAttitudeSource(p, h(I, N, R), ATT_SRC_NONE, nil, t0); got != p[0] {
			t.Errorf("order %v, all healthy: %q; want %q", p, got, p[0])
		}
		// The first one fails: the second at once, the third when both are gone.
		if got := selectAttitudeSource(p, h(p[1], p[2]), p[0], nil, t0); got != p[1] {
			t.Errorf("order %v, first lost: %q; want %q", p, got, p[1])
		}
		if got := selectAttitudeSource(p, h(p[2]), p[1], nil, t0); got != p[2] {
			t.Errorf("order %v, first two lost: %q; want %q", p, got, p[2])
		}
		if got := selectAttitudeSource(p, h(), p[2], nil, t0); got != ATT_SRC_NONE {
			t.Errorf("order %v, none healthy: %q; want none", p, got)
		}
		// A source not in the list is never used, healthy or not.
		if got := selectAttitudeSource(p[:2], h(p[2]), ATT_SRC_NONE, nil, t0); got != ATT_SRC_NONE {
			t.Errorf("list %v with %s healthy: %q; want none", p[:2], p[2], got)
		}
	}

	// Going back up: the higher source waits for 10 s of continuous health.
	list := []string{I, R, N}
	for _, c := range []struct {
		ago  time.Duration
		want string
	}{{0, R}, {9900 * time.Millisecond, R}, {10 * time.Second, I}, {time.Minute, I}} {
		if got := selectAttitudeSource(list, h(I, R, N), R, since(c.ago, I, R, N), t0); got != c.want {
			t.Errorf("INTERNAL healthy for %v while RB-SERIAL is in use: %q; want %q", c.ago, got, c.want)
		}
	}
	// On NETWORK, a higher source that has held 10 s takes over, one that has not does not,
	// and when both have, the first of the list.
	hold := since(11*time.Second, R)
	hold[I] = t0.Add(-3 * time.Second)
	if got := selectAttitudeSource(list, h(I, R, N), N, hold, t0); got != R {
		t.Errorf("RB-SERIAL held 11 s, INTERNAL 3 s, on NETWORK: %q; want RB-SERIAL", got)
	}
	if got := selectAttitudeSource(list, h(I, R, N), N, since(11*time.Second, I, R), t0); got != I {
		t.Errorf("both held 11 s, on NETWORK: %q; want INTERNAL", got)
	}
	// A source that is not healthy is not taken, however long its record.
	if got := selectAttitudeSource(list, h(R, N), R, since(time.Minute, I), t0); got != R {
		t.Errorf("INTERNAL unhealthy with an old record: %q; want RB-SERIAL kept", got)
	}
	// A flapping INTERNAL: each break forgets the record (the manager deletes it), so
	// the answer stays on the backup however often it comes back.
	cur := R
	for i := 0; i < 50; i++ {
		now := t0.Add(time.Duration(i) * 200 * time.Millisecond)
		got := selectAttitudeSource(list, h(I, R), cur, map[string]time.Time{I: now.Add(-100 * time.Millisecond)}, now)
		if got != R {
			t.Fatalf("flapping INTERNAL at %v: %q; want RB-SERIAL", now.Sub(t0), got)
		}
	}
	// The source in use is no longer listed (the settings changed): the first healthy one.
	if got := selectAttitudeSource([]string{N}, h(R, N), R, nil, t0); got != N {
		t.Errorf("RB-SERIAL in use, removed from the list: %q; want NETWORK", got)
	}
}

// $RBATT: the owner's two lines (the first from the RB-02 lying level, roll 0.39, pitch
// -11.69; the bench line of 2026-12-07, nose up, pitch +8.19) parse as sent, and the
// round trip of the sentence RB-01 itself makes gives back roll, pitch, slip and G. A bad
// checksum, a short sentence, a field out of range or not a number reject the whole sentence;
// a log line glued in front of a sentence does not hide it.
// Covers: RB-HLR-ATT-430
func TestParseRBATT(t *testing.T) {
	parse := func(line string) (rbattSample, bool) {
		body, ok := validateNMEAChecksum(line)
		if !ok {
			return rbattSample{}, false
		}
		return parseRBATT(strings.Split(body, ","))
	}
	for _, c := range []struct {
		line                         string
		roll, pitch, yaw, ax, ay, az float64
	}{
		{"$RBATT,0.39,-11.69,-127.96,1.01,-0.01,-0.21,0.01,0.04,-0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96*78", 0.39, -11.69, -127.96, 1.01, -0.01, -0.21},
		{"$RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96*62", 1.35, 8.19, 119.03, 1.02, -0.02, 0.15},
	} {
		s, ok := parse(c.line)
		if !ok || s != (rbattSample{roll: c.roll, pitch: c.pitch, yaw: c.yaw, ax: c.ax, ay: c.ay, az: c.az}) {
			t.Errorf("%s: %+v, %v", c.line, s, ok)
		}
	}

	// RB-01's own sentence, the test vectors of docs/integration/slave-nmea-display-format.md.
	slaveNMEADisplayState(t)
	for _, want := range []string{
		"$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,3.04*57",
		"$RBATT,-12.34,5.67,3276.70,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,3.04*4C",
		"$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,*62", // before field 18
	} {
		s, ok := parse(want)
		if !ok {
			t.Fatalf("RB-01's own %s did not parse", want)
		}
		slip := math.Atan2(s.ay, s.ax) * 180 / math.Pi
		if s.roll != -12.34 || s.pitch != 5.67 || math.Abs(slip-1.2) > 0.01 || math.Abs(s.ax-1.234) > 0.001 {
			t.Errorf("%s: roll %v pitch %v slip %.3f G %v; want -12.34, 5.67, 1.2, 1.234", want, s.roll, s.pitch, slip, s.ax)
		}
	}
	slaveNMEADisplayAttitude()
	made, ok := slaveNMEADisplay.makeRBATTString()
	if s, parsed := parse(strings.TrimSpace(made)); !ok || !parsed || s.roll != -12.34 || s.pitch != 5.67 ||
		!s.hasTurnRate || s.turnRate != 3.04 {
		t.Errorf("round trip of makeRBATTString %q: %+v, %v", made, s, parsed)
	}

	// Field 18, the turn rate: the rb-esp example (-3.00, a right turn) is present; a
	// 17-field sentence, an empty, non-numeric, NaN or out-of-range field 18 parse with
	// the turn rate absent; fields after the 18th are ignored.
	cs := func(body string) string { return appendNmeaChecksum("$" + body) }
	const head = "RBATT,-12.50,3.25,87.10,0.98,-0.21,0.05,0.10,-1.20,4.80,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.04"
	for _, c := range []struct {
		what, line string
		present    bool
		rate       float64
	}{
		{"rb-esp example", "$" + head + ",-3.00*53", true, -3},
		{"17 fields", cs(head), false, 0},
		{"empty", cs(head + ","), false, 0},
		{"not a number", cs(head + ",x"), false, 0},
		{"NaN", cs(head + ",NaN"), false, 0},
		{"out of range", cs(head + ",2048.01"), false, 0},
		{"the limit", cs(head + ",-2048"), true, -2048},
		{"a 19th field", cs(head + ",1.5,42,future"), true, 1.5},
	} {
		s, ok := parse(c.line)
		if !ok || s.roll != -12.5 || s.az != 0.05 || s.hasTurnRate != c.present || s.turnRate != c.rate {
			t.Errorf("%s: %q gives %+v, %v; want turn rate %v present %v", c.what, c.line, s, ok, c.rate, c.present)
		}
	}

	// Fields 13-16, magnetometer and compass. The RB-02's 0.00 placeholder in all four
	// (the owner's lines above) gives neither; a 0 compass with a real or an empty vector
	// is north. Each is optional: missing, empty, out of range or not a number, it is
	// absent and the rest of the sentence still counts.
	const att = "RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,"
	for _, c := range []struct {
		what, line         string
		hasMag, hasCompass bool
		mag                [3]float64
		compass            float64
	}{
		{"RB-01 vector and heading", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,21.50,-1.25,40.75,268.40,,3.04*74", true, true, [3]float64{21.5, -1.25, 40.75}, 268.4},
		{"RB-01 heading Invalid", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,21.50,-1.25,40.75,,,3.04*62", true, false, [3]float64{21.5, -1.25, 40.75}, 0},
		{"RB-01 vector not valid", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,268.40,,3.04*41", false, true, [3]float64{}, 268.4},
		{"placeholder zeros", cs(att + "0.00,0.00,0.00,0.00,0.96,-3.00"), false, false, [3]float64{}, 0},
		{"north with a vector", cs(att + "21.50,0.00,40.75,0.00,,3.04"), true, true, [3]float64{21.5, 0, 40.75}, 0},
		{"north without a vector", cs(att + ",,,0.00,,3.04"), false, true, [3]float64{}, 0},
		{"zero vector, real heading", cs(att + "0,0,0,90,,3.04"), false, true, [3]float64{}, 90},
		{"360 reads 0", cs(att + ",,,360,,3.04"), false, true, [3]float64{}, 0},
		{"compass negative", cs(att + ",,,-0.5,,3.04"), false, false, [3]float64{}, 0},
		{"compass past 360", cs(att + ",,,360.01,,3.04"), false, false, [3]float64{}, 0},
		{"compass not a number", cs(att + ",,,NaN,,3.04"), false, false, [3]float64{}, 0},
		{"one axis empty", cs(att + "21.5,,40.75,268.4,,3.04"), false, true, [3]float64{}, 268.4},
		{"one axis Inf", cs(att + "21.5,Inf,40.75,,,3.04"), false, false, [3]float64{}, 0},
		{"one axis past 7 digits", cs(att + "21.5,10000000,40.75,,,3.04"), false, false, [3]float64{}, 0},
		{"sentence ends at 15", cs(att + "21.5,-1.25,40.75"), true, false, [3]float64{21.5, -1.25, 40.75}, 0},
		{"sentence ends at 9", cs("RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00"), false, false, [3]float64{}, 0},
	} {
		s, ok := parse(c.line)
		if !ok || s.roll != -12.34 || s.hasMag != c.hasMag || s.mag != c.mag || s.hasCompass != c.hasCompass || s.compass != c.compass {
			t.Errorf("%s: %q gives %+v, %v; want mag %v %v, compass %v %v", c.what, c.line, s, ok, c.hasMag, c.mag, c.hasCompass, c.compass)
		}
	}
	slaveNMEADisplayAttitude()
	mySituation.AHRSMagHeading, mySituation.MagBody = 268.4, MagBodyData{X: 21.5, Y: -1.25, Z: 40.75, Valid: true}
	made, ok = slaveNMEADisplay.makeRBATTString()
	if s, parsed := parse(strings.TrimSpace(made)); !ok || !parsed || !s.hasCompass || s.compass != 268.4 ||
		!s.hasMag || s.mag != [3]float64{21.5, -1.25, 40.75} {
		t.Errorf("round trip of makeRBATTString with a compass %q: %+v, %v", made, s, parsed)
	}

	// Rejected.
	for _, c := range []struct{ what, line string }{
		{"bad checksum", "$RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96*63"},
		{"no checksum", "$RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14"},
		{"too short", cs("RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14")},
		{"roll out of range", cs("RBATT,180.5,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14")},
		{"pitch out of range", cs("RBATT,1,-90.1,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14")},
		{"ax out of range", cs("RBATT,1,2,3,16.1,0,0,0,0,0")},
		{"ay out of range", cs("RBATT,1,2,3,1,-17,0,0,0,0")},
		{"az out of range", cs("RBATT,1,2,3,1,0,99,0,0,0")},
		{"pitch alone empty", cs("RBATT,1,,3,1,0,0,0,0,0")},
		{"roll alone empty", cs("RBATT,,2,3,1,0,0,0,0,0")},
		{"nothing at all", cs("RBATT,,,,,,,,,,,,,,,,,,")},
		{"compass alone", cs("RBATT,,,,,,,,,,,,,,,90,,")},
		{"vector, one acceleration missing", cs("RBATT,,,3,1,,0,,,,,,,21.5,-1.25,40.75,,,")},
		{"roll and pitch without accelerations", cs("RBATT,1,2,,,,,,,,,,,21.5,-1.25,40.75,,,")},
		{"no roll and pitch, yaw empty", cs("RBATT,,,,1,0,0,0,0,0")},
		{"no roll and pitch, ax empty", cs("RBATT,,,3,,0,0,0,0,0")},
		{"not a number", cs("RBATT,1,2,3,1,x,0,0,0,0")},
		{"NaN", cs("RBATT,NaN,2,3,1,0,0,0,0,0")},
		{"another sentence", cs("RBAIR,1,2,3,1,0,0,0,0,0")},
	} {
		if s, ok := parse(c.line); ok {
			t.Errorf("%s: %q accepted as %+v", c.what, c.line, s)
		}
	}
	// RB-11 without GNSS: roll and pitch both empty, everything else as sent.
	if s, ok := parse(cs("RBATT,,,-171.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,21.50,-1.25,40.75,268.40,,3.04")); !ok || !s.noTilt ||
		s.yaw != -171.5 || s.ax != 1.234 || s.ay != 0.026 || s.compass != 268.4 || !s.hasMag || s.turnRate != 3.04 {
		t.Errorf("no roll and pitch: %+v, %v", s, ok)
	}
	// A magnetometer on its own.
	if s, ok := parse(cs("RBATT,,,,,,,,,,,,,21.50,-1.25,40.75,,,")); !ok || !s.noTilt || !s.noAccel || !s.hasMag || s.hasTurnRate {
		t.Errorf("vector alone: %+v, %v", s, ok)
	}
	// The limits themselves are in.
	if _, ok := parse(cs("RBATT,-180,90,0,16,-16,16,0,0,0")); !ok {
		t.Error("roll -180, pitch 90, 16 g rejected")
	}
}

// The reader takes what a read gives it: several sentences in a line, and ESP log text
// glued in front of one. Anything without a valid checksum is dropped silently. Only
// while RB-SERIAL is the source do the sentences write the attitude: roll and pitch as
// sent (pitch + nose up), G = ax, slip = atan2(ay, ax), magnetic heading from the vector
// and Invalid without it (the yaw is never a heading), turn rate minus field 18 (the yaw grows turning
// left), Invalid from a 17-field sentence; otherwise they only prove the source alive.
// Covers: RB-HLR-ATT-390, RB-HLR-ATT-430
func TestAttitudeSerialLine(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState(ATT_SRC_INTERNAL, ATT_SRC_RBSERIAL)
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	stratuxClock = &monotonic{Time: t0}
	bench := "$RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96*62"
	first := "$RBATT,0.39,-11.69,-127.96,1.01,-0.01,-0.21,0.01,0.04,-0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96*78"

	handleAttitudeSerialLine(bench, t0)
	if !serialTiltTime().Equal(t0) || mySituation.AHRSPitch == 8.19 {
		t.Errorf("not the source: stamped %v, pitch %v; want it stamped and the attitude untouched", serialTiltTime(), mySituation.AHRSPitch)
	}

	setAttitudeSources(ATT_SRC_RBSERIAL)
	t1 := t0.Add(time.Second)
	handleAttitudeSerialLine("I (1234) rb02: tick"+bench+"\n garbage*00"+first[:40], t1) // a log line in front, a truncated one behind
	mySituation.muAttitude.Lock()
	roll, pitch, hdg, turn, g, slip, last := mySituation.AHRSRoll, mySituation.AHRSPitch, mySituation.AHRSGyroHeading,
		mySituation.AHRSTurnRate, mySituation.AHRSGLoad, mySituation.AHRSSlipSkid, mySituation.AHRSLastAttitudeTime
	mySituation.muAttitude.Unlock()
	if roll != 1.35 || pitch != 8.19 || g != 1.02 || math.Abs(slip-math.Atan2(-0.02, 1.02)*180/math.Pi) > 1e-9 {
		t.Errorf("bench line: roll %v pitch %v G %v slip %v; want 1.35, +8.19, 1.02, -1.12", roll, pitch, g, slip)
	}
	if hdg != ahrs.Invalid || turn != ahrs.Invalid {
		t.Errorf("heading %v, turn rate %v; want Invalid, the RB-02 yaw is not a reference", hdg, turn)
	}
	if !last.Equal(t1) {
		t.Errorf("attitude time %v; want %v", last, t1)
	}

	// Two sentences in one read: the last wins.
	handleAttitudeSerialLine(bench+first, t1)
	if mySituation.AHRSPitch != -11.69 {
		t.Errorf("two sentences in a line: pitch %v; want the second, -11.69", mySituation.AHRSPitch)
	}
	// A rejected sentence changes nothing, and does not count as alive.
	stamp := serialTiltTime()
	handleAttitudeSerialLine("$RBATT,181,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14*00", t1.Add(time.Second))
	handleAttitudeSerialLine(strings.Replace(bench, "8.19", "9.19", 1), t1.Add(time.Second))
	if mySituation.AHRSPitch != -11.69 || !serialTiltTime().Equal(stamp) {
		t.Errorf("bad sentences: pitch %v, stamp %v; want the last good ones", mySituation.AHRSPitch, serialTiltTime())
	}

	// 18 fields: the RB-02's -3.00 (yaw falling, a right turn) is AHRSTurnRate +3; an
	// 17-field sentence after it puts the turn rate back to Invalid, not 0 nor the last one.
	handleAttitudeSerialLine("$RBATT,-12.50,3.25,87.10,0.98,-0.21,0.05,0.10,-1.20,4.80,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.04,-3.00*53", t1)
	if mySituation.AHRSTurnRate != 3 || mySituation.AHRSRoll != -12.5 || mySituation.AHRSGyroHeading != ahrs.Invalid {
		t.Errorf("18 fields: turn rate %v, roll %v, heading %v; want +3, -12.5, Invalid",
			mySituation.AHRSTurnRate, mySituation.AHRSRoll, mySituation.AHRSGyroHeading)
	}
	handleAttitudeSerialLine(bench, t1)
	if mySituation.AHRSTurnRate != ahrs.Invalid {
		t.Errorf("17 fields after 18: turn rate %v; want Invalid", mySituation.AHRSTurnRate)
	}

	// The vector of fields 13-15 with the roll and pitch in use is the magnetic heading;
	// without one it is field 16, and Invalid without either, not the last one. None of it
	// is the gyro heading, which is true. The vector does not touch MagBody.
	MagnetometerDataMutex.Lock()
	body := mySituation.MagBody
	MagnetometerDataMutex.Unlock()
	const att = "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,"
	want := MagneticHeadingDeg(5.67, -12.34, 21.5, -1.25, 40.75)
	handleAttitudeSerialLine(appendNmeaChecksum(att+"21.50,-1.25,40.75,268.40,,3.04"), t1)
	if math.Abs(mySituation.AHRSMagHeading-want) > 1e-9 || mySituation.AHRSGyroHeading != ahrs.Invalid || mySituation.AHRSRoll != -12.34 {
		t.Errorf("vector: heading %v gyro %v roll %v; want %v, Invalid, -12.34",
			mySituation.AHRSMagHeading, mySituation.AHRSGyroHeading, mySituation.AHRSRoll, want)
	}
	MagnetometerDataMutex.Lock()
	if mySituation.MagBody != body {
		t.Errorf("MagBody %+v; want the internal sensor's %+v untouched", mySituation.MagBody, body)
	}
	MagnetometerDataMutex.Unlock()
	handleAttitudeSerialLine(appendNmeaChecksum(att+",,,268.40,,3.04"), t1)
	if mySituation.AHRSMagHeading != 268.4 {
		t.Errorf("compass alone: heading %v; want 268.4", mySituation.AHRSMagHeading)
	}
	handleAttitudeSerialLine(appendNmeaChecksum(att+",,,,,3.04"), t1)
	if mySituation.AHRSMagHeading != ahrs.Invalid {
		t.Errorf("neither: heading %v; want Invalid", mySituation.AHRSMagHeading)
	}
}

// The writers and the manager, through a whole sequence with the list INTERNAL,
// RB-SERIAL, NETWORK on a daemon with no IMU of its own at first. The source is the
// first healthy one; AHRSSource and the log say which; a backup in use raises
// attitude-source, an attitude alert, and the first of the list coming back clears it,
// after 10 s of continuous health. NETWORK takes roll, pitch, heading and turn rate from
// the bridge (an absent heading is Invalid; slip and load factor are Invalid, see
// docs/tech-debt/attitude-source-priority.md); no source leaves nothing standing. The
// load-factor extremes carry across every change.
// Covers: RB-HLR-ATT-390, RB-HLR-ATT-400, RB-HLR-ATT-410, RB-HLR-ATT-420, RB-HLR-ATT-440, RB-HLR-ATT-450, RB-HLR-ATT-460
func TestAttitudeSourceManager(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState(ATT_SRC_INTERNAL, ATT_SRC_RBSERIAL, ATT_SRC_NETWORK)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	stratuxClock = &monotonic{Time: now}
	since := attitudeHold{}
	step := func(d time.Duration) {
		now = now.Add(d)
		stratuxClock.Time = now
		attitudeSourceStep(since, now)
	}
	state := func() (src, published string, roll, pitch, hdg, turn, slip, g, gmin, gmax float64) {
		mySituation.muAttitude.Lock()
		defer mySituation.muAttitude.Unlock()
		return activeAttitudeSource, mySituation.AHRSSource, mySituation.AHRSRoll, mySituation.AHRSPitch,
			mySituation.AHRSGyroHeading, mySituation.AHRSTurnRate, mySituation.AHRSSlipSkid, mySituation.AHRSGLoad,
			mySituation.AHRSGLoadMin, mySituation.AHRSGLoadMax
	}
	bench := func(ax string) string {
		return appendNmeaChecksum("$RBATT,1.35,8.19,119.03," + ax + ",-0.02,0.15,0.06,0.14,-0.14,0,0,0,0,0,0,0,0.96")
	}
	imuAlive := func() { // what sensorAttitudeSender stamps on each valid sample
		mySituation.muAttitude.Lock()
		internalAttitudeTime = now
		mySituation.muAttitude.Unlock()
	}

	// Nothing healthy: no source, nothing standing, and no alert.
	step(100 * time.Millisecond)
	if src, pub, roll, _, _, _, _, g, _, _ := state(); src != ATT_SRC_NONE || pub != "" || !isAHRSInvalidValue(g) && g != 0 || roll != ahrs.Invalid && roll != 0 {
		t.Errorf("nothing healthy: source %q, AHRSSource %q, roll %v, G %v", src, pub, roll, g)
	}

	// RB-SERIAL: healthy from its first sentence, picked up on the next tick.
	handleAttitudeSerialLine(bench("1.02"), now)
	step(100 * time.Millisecond)
	handleAttitudeSerialLine(bench("1.02"), now)
	src, pub, roll, pitch, hdg, turn, slip, g, gmin, gmax := state()
	if src != ATT_SRC_RBSERIAL || pub != ATT_SRC_RBSERIAL || roll != 1.35 || pitch != 8.19 || g != 1.02 || gmin != 1.02 || gmax != 1.02 {
		t.Errorf("RB-SERIAL: source %q/%q roll %v pitch %v G %v (%v..%v)", src, pub, roll, pitch, g, gmin, gmax)
	}
	if hdg != ahrs.Invalid || turn != ahrs.Invalid || math.Abs(slip+1.12) > 0.01 {
		t.Errorf("RB-SERIAL: heading %v turn %v slip %v; want Invalid, Invalid, -1.12", hdg, turn, slip)
	}
	if up, pushed := raised("attitude-source"); !up || !alerted(pushed, EVENT_TYPE_SYSTEM_DANGER_ATTITUDE) {
		t.Errorf("a backup in use: attitude-source raised %v, alerts %v; want an attitude alert", up, pushed)
	}
	handleAttitudeSerialLine(bench("1.6"), now) // a pull-up: the extremes move
	if _, _, _, _, _, _, _, _, gmin, gmax := state(); gmin != 1.02 || gmax != 1.6 {
		t.Errorf("G extremes %v..%v; want 1.02..1.6", gmin, gmax)
	}

	// INTERNAL comes up: 10 s of health before the horizon goes back to it. RB-SERIAL
	// keeps sending at 10 Hz meanwhile.
	for i := 0; i < 100; i++ {
		imuAlive()
		globalStatus.IMUConnected = true
		step(100 * time.Millisecond)
		handleAttitudeSerialLine(bench("1.02"), now)
		if src, _, _, _, _, _, _, _, _, _ := state(); src != ATT_SRC_RBSERIAL {
			t.Fatalf("INTERNAL healthy for %v: source %q; want RB-SERIAL until 10 s", time.Duration(i+1)*100*time.Millisecond, src)
		}
	}
	imuAlive()
	step(100 * time.Millisecond)
	if src, pub, _, _, _, _, _, _, gmin, gmax := state(); src != ATT_SRC_INTERNAL || pub != ATT_SRC_INTERNAL || gmin != 1.02 || gmax != 1.6 {
		t.Errorf("INTERNAL healthy for 10 s: source %q/%q, G extremes %v..%v; want INTERNAL, extremes kept", src, pub, gmin, gmax)
	}
	if up, _ := raised("attitude-source"); up {
		t.Error("attitude-source still raised with the first source back")
	}
	// The RB-SERIAL sentences no longer write.
	handleAttitudeSerialLine(appendNmeaChecksum("$RBATT,-40,8.19,119.03,1.02,-0.02,0.15,0,0,0,0,0,0,0,0,0,0,0.96"), now)
	if _, _, roll, _, _, _, _, _, _, _ := state(); roll == -40 {
		t.Error("RB-SERIAL wrote the attitude while INTERNAL is the source")
	}

	// INTERNAL stops (no sample for a second): at once to RB-SERIAL, which is still alive.
	for i := 0; i < 11; i++ {
		step(100 * time.Millisecond)
		handleAttitudeSerialLine(bench("1.02"), now)
	}
	if src, _, _, _, _, _, _, _, _, _ := state(); src != ATT_SRC_RBSERIAL {
		t.Errorf("INTERNAL silent for 1.1 s: source %q; want RB-SERIAL", src)
	}
	if up, _ := raised("attitude-source"); !up {
		t.Error("attitude-source not raised on the fail-over")
	}

	// RB-SERIAL stops too; the bridge holds an attitude: NETWORK. Its heading has agreed with the GPS track.
	efisHeading.trusted = true
	postBridge(map[string]float32{"roll_deg": 33.5, "pitch_deg": -12.25, "heading_deg": 271.5, "turn_rate_dps": -3.25})
	for i := 0; i < 12; i++ {
		step(100 * time.Millisecond)
	}
	src, pub, roll, pitch, hdg, turn, slip, g, gmin, gmax = state()
	if src != ATT_SRC_NETWORK || pub != ATT_SRC_NETWORK || roll != 33.5 || pitch != -12.25 || hdg != 271.5 || turn != -3.25 {
		t.Errorf("NETWORK: source %q/%q roll %v pitch %v heading %v turn %v; want the bridge's", src, pub, roll, pitch, hdg, turn)
	}
	if slip != ahrs.Invalid || g != ahrs.Invalid || gmin != 1.02 || gmax != 1.6 {
		t.Errorf("NETWORK: slip %v G %v extremes %v..%v; want Invalid, Invalid, 1.02..1.6 kept", slip, g, gmin, gmax)
	}
	mySituation.muAttitude.Lock()
	stamped := mySituation.AHRSLastAttitudeTime
	mySituation.muAttitude.Unlock()
	if !stamped.Equal(now) {
		t.Errorf("attitude time %v; want %v", stamped, now)
	}
	if up, _ := raised("attitude-source"); !up {
		t.Error("attitude-source not raised on NETWORK")
	}

	// No heading in the bridge: the heading is Invalid, the rest stands.
	addonsBridge.bridgeDataMutex.Lock()
	delete(addonsBridge.bridgeFloatData, "heading_deg")
	addonsBridge.bridgeDataMutex.Unlock()
	step(100 * time.Millisecond)
	if _, _, roll, _, hdg, _, _, _, _, _ := state(); hdg != ahrs.Invalid || roll != 33.5 {
		t.Errorf("no heading_deg: heading %v roll %v; want Invalid, 33.5", hdg, roll)
	}
	// A roll the aircraft cannot have is no attitude.
	postBridge(map[string]float32{"roll_deg": 181})
	step(100 * time.Millisecond)
	if src, pub, roll, pitch, _, _, _, _, _, _ := state(); src != ATT_SRC_NONE || pub != "" || roll != ahrs.Invalid || pitch != ahrs.Invalid {
		t.Errorf("roll 181: source %q/%q roll %v pitch %v; want none, everything Invalid", src, pub, roll, pitch)
	}
	if up, _ := raised("attitude-source"); up {
		t.Error("attitude-source raised with no source at all; the failed source's own alert speaks")
	}
}

// With a backup in use the internal sensor loop writes none of the attitude fields, and
// an IMU given up on does not blank them; with INTERNAL in use it does both, as before.
// The loop is sensorAttitudeSender on a fake IMU, the backup NETWORK (first in the list).
//
// A child process (inChild), about 6 s.
// Covers: RB-HLR-ATT-390, RB-HLR-ATT-380
func TestInternalWriterYieldsToTheActiveSource(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState(ATT_SRC_NETWORK, ATT_SRC_INTERNAL)
	postBridge(map[string]float32{"roll_deg": 33.5, "pitch_deg": -12.25})
	mount := axisMount(-1, -2)
	globalSettings.SensorQuaternion = levelCage(t, mount)
	globalSettings.MagSensorQuaternion = makeMagOrientationQuaternion()
	globalSettings.D = [3]float64{2, -1.5, 1}
	globalSettings.C = accelCorrect([3]float64{0, 0, 1})
	imu := &loopIMU{f: fakeIMU{g: globalSettings.D, a: [3]float64{0, 0, 1}, m: [3]float64{20, -15, 40}}}
	myIMUReader = imu
	mySituation.Magnetometer = fullEnvelope // no heading without a calibration (RB-HLR-HDG-090)
	globalStatus.IMUConnected = true
	go attitudeSourceManager()
	go sensorAttitudeSender()

	imu.wait(t, 25)
	mySituation.muAttitude.Lock()
	src, roll, pitch := activeAttitudeSource, mySituation.AHRSRoll, mySituation.AHRSPitch
	magHdg := mySituation.AHRSMagHeading
	mySituation.muAttitude.Unlock()
	if src != ATT_SRC_NETWORK || roll != 33.5 || pitch != -12.25 {
		t.Errorf("IMU level, NETWORK first: source %q roll %v pitch %v; want NETWORK's 33.5, -12.25 and not the IMU's 0", src, roll, pitch)
	}
	if isAHRSInvalidValue(magHdg) {
		t.Error("the magnetic heading is the internal sensor's and stays valid with a backup in use")
	}

	imu.mu.Lock()
	imu.f.err = errTest("i2c: no answer")
	imu.mu.Unlock()
	for deadline := time.Now().Add(8 * time.Second); globalStatus.IMUConnected; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("IMU still connected after 8 s of failed reads")
		}
	}
	time.Sleep(300 * time.Millisecond) // a manager tick or two
	mySituation.muAttitude.Lock()
	src, roll, pitch, magHdg = activeAttitudeSource, mySituation.AHRSRoll, mySituation.AHRSPitch, mySituation.AHRSMagHeading
	mySituation.muAttitude.Unlock()
	if src != ATT_SRC_NETWORK || roll != 33.5 || pitch != -12.25 {
		t.Errorf("IMU given up: source %q roll %v pitch %v; want NETWORK's attitude not blanked", src, roll, pitch)
	}
	if !isAHRSInvalidValue(magHdg) {
		t.Errorf("IMU given up: magnetic heading %v; want Invalid, it is the IMU's", magHdg)
	}
	MagnetometerDataMutex.Lock()
	if mySituation.MagBody.Valid {
		t.Error("IMU given up: MagBody still valid")
	}
	MagnetometerDataMutex.Unlock()
}

type errTest string

func (e errTest) Error() string { return string(e) }

// The outputs that asked whether the IMU is connected now ask whether there is an
// attitude source: with a backup in use, and no IMU, the slave display gets its $RBATT
// and the Levil $RPYL goes out; with none, neither.
// Covers: RB-HLR-ATT-390
func TestOutputsFollowTheAttitudeSource(t *testing.T) {
	slaveNMEADisplayState(t)
	send := captureFlarmOutput(t)
	slaveNMEADisplayAttitude()
	globalSettings.IMU_Sensor_Enabled, globalStatus.IMUConnected = false, false
	for _, src := range []string{ATT_SRC_NETWORK, ATT_SRC_RBSERIAL} {
		activeAttitudeSource = src
		if _, ok := slaveNMEADisplay.makeRBATTString(); !ok {
			t.Errorf("%s in use, no IMU: no $RBATT", src)
		}
		send()
		if makeAHRSLevilReport(); len(send()) != 1 {
			t.Errorf("%s in use, no IMU: no $RPYL", src)
		}
	}
	activeAttitudeSource = ATT_SRC_NONE
	globalSettings.IMU_Sensor_Enabled, globalStatus.IMUConnected = true, true
	if s, ok := slaveNMEADisplay.makeRBATTString(); ok {
		t.Errorf("no source, IMU connected: %q; want nothing", s)
	}
	if makeAHRSLevilReport(); len(send()) != 0 {
		t.Error("no source, IMU connected: $RPYL sent")
	}
}

// The settings: the default list is INTERNAL alone; names that are not sources and
// repeated ones are dropped, the order kept; an empty or all-unknown list reads as the
// default, in a stratux.conf and through POST /setSettings; a list that is not names is
// refused and the last one kept. The device and the baud (default 115200) are kept and
// saved.
// Covers: RB-HLR-ATT-390
func TestAttitudeSourceSettings(t *testing.T) {
	if !inChild(t) {
		return
	}
	for _, c := range []struct{ in, want []string }{
		{nil, []string{"INTERNAL"}},
		{[]string{}, []string{"INTERNAL"}},
		{[]string{"GPS", ""}, []string{"INTERNAL"}},
		{[]string{"NETWORK", "INTERNAL", "RB-SERIAL"}, []string{"NETWORK", "INTERNAL", "RB-SERIAL"}},
		{[]string{"RB-SERIAL", "RB-SERIAL", "x", "network", "RB-SERIAL"}, []string{"RB-SERIAL", "NETWORK"}},
	} {
		if got := normalizeAttitudePriority(c.in); strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("normalize(%q) = %q; want %q", c.in, got, c.want)
		}
	}
	readSettings() // no stratux.conf yet: the defaults
	if got := strings.Join(globalSettings.AttitudeSourcePriority, ","); got != "INTERNAL" ||
		globalSettings.AttitudeSerialInDevice != "" || globalSettings.AttitudeSerialInBaud != 115200 {
		t.Errorf("defaults: %q, device %q, baud %d; want INTERNAL, none, 115200", got,
			globalSettings.AttitudeSerialInDevice, globalSettings.AttitudeSerialInBaud)
	}
	post := func(body string) {
		t.Helper()
		handleSettingsSetRequest(httptest.NewRecorder(), httptest.NewRequest("POST", "/setSettings", strings.NewReader(body)))
	}
	post(`{"AttitudeSourcePriority": ["RB-SERIAL", "INTERNAL", "RB-SERIAL", "BOGUS", "NETWORK"], "AttitudeSerialInDevice": " /dev/ttyACM2 ", "AttitudeSerialInBaud": 9600}`)
	if got := strings.Join(globalSettings.AttitudeSourcePriority, ","); got != "RB-SERIAL,INTERNAL,NETWORK" ||
		globalSettings.AttitudeSerialInDevice != "/dev/ttyACM2" || globalSettings.AttitudeSerialInBaud != 9600 {
		t.Errorf("after the POST: %q, %q, %d", got, globalSettings.AttitudeSerialInDevice, globalSettings.AttitudeSerialInBaud)
	}
	post(`{"AttitudeSourcePriority": "NETWORK", "AttitudeSerialInDevice": 5, "AttitudeSerialInBaud": 12}`)
	post(`{"AttitudeSourcePriority": [1, 2]}`)
	if got := strings.Join(globalSettings.AttitudeSourcePriority, ","); got != "RB-SERIAL,INTERNAL,NETWORK" ||
		globalSettings.AttitudeSerialInDevice != "/dev/ttyACM2" || globalSettings.AttitudeSerialInBaud != 9600 {
		t.Errorf("after refused values: %q, %q, %d; want the last good ones", got, globalSettings.AttitudeSerialInDevice, globalSettings.AttitudeSerialInBaud)
	}
	post(`{"AttitudeSourcePriority": []}`)
	if got := strings.Join(globalSettings.AttitudeSourcePriority, ","); got != "INTERNAL" {
		t.Errorf("an empty list: %q; want INTERNAL", got)
	}
	post(`{"AttitudeSourcePriority": ["NETWORK"]}`)
	globalSettings.AttitudeSourcePriority = nil
	readSettings()
	if got := strings.Join(globalSettings.AttitudeSourcePriority, ","); got != "NETWORK" || globalSettings.AttitudeSerialInDevice != "/dev/ttyACM2" {
		t.Errorf("stratux.conf after /setSettings: %q, %q; want NETWORK, /dev/ttyACM2 saved", got, globalSettings.AttitudeSerialInDevice)
	}
	// A hand-edited stratux.conf.
	globalSettings.AttitudeSourcePriority = []string{"NETWORK", "NETWORK", "x"}
	saveSettings()
	readSettings()
	if got := strings.Join(globalSettings.AttitudeSourcePriority, ","); got != "NETWORK" {
		t.Errorf("a stratux.conf with a duplicate and an unknown name: %q; want NETWORK", got)
	}
}

// RB-SERIAL fed through a serial output port (InputProtocol 1, $RBATT) with no
// AttitudeSerialInDevice: the port is an input of RB-SERIAL, so the feed alert watches it
// and names it, a valid $RBATT clears it, and setting the port back to no input protocol
// (POST SerialOutput) leaves RB-SERIAL with no input and lowers the alert. The device and
// the port are both named when both are set, the same path once.
// Covers: RB-HLR-ALR-150
func TestAttitudeSerialFeedFromASerialOutput(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState(ATT_SRC_INTERNAL, ATT_SRC_RBSERIAL)
	withAlerts(t)
	withSystemErrors(t)
	start := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	stratuxClock = &monotonic{Time: start}
	alert := func() (string, bool) {
		systemErrsMutex.Lock()
		defer systemErrsMutex.Unlock()
		msg, ok := systemErrs["attitude-serial-feed"]
		return msg, ok
	}
	globalSettings.SerialOutputs = map[string]serialConnection{
		"/dev/serialout_nmea0": {DeviceString: "/dev/serialout_nmea0", Baud: 115200, InputProtocol: SERIAL_INPUT_RBATT},
		"/dev/serialout_nmea1": {DeviceString: "/dev/serialout_nmea1", Baud: 38400},
	}
	refreshAttitudeSerialOutputs()
	if got := strings.Join(attitudeSerialInputs(), ","); got != "/dev/serialout_nmea0" {
		t.Fatalf("inputs %q; want the $RBATT port only", got)
	}

	attitudeSerialFeedCheck(start, start.Add(attitudeSerialFeedTimeout+time.Second))
	msg, up := alert()
	if !up || !strings.Contains(msg, "/dev/serialout_nmea0") {
		t.Fatalf("silent $RBATT port: alert %v %q; want raised, naming the port", up, msg)
	}

	now := start.Add(attitudeSerialFeedTimeout + 2*time.Second)
	handleAttitudeSerialLine(appendNmeaChecksum("$RBATT,1.35,8.19,119.03,0.98,-0.02,0.15,0.06,0.14,-0.14,0,0,0,0,0,0,0,0.96"), now)
	attitudeSerialFeedCheck(start, now.Add(time.Second))
	if _, up := alert(); up {
		t.Error("a valid $RBATT from the port 1 s ago: alert still raised")
	}

	globalSettings.AttitudeSerialInDevice = "/dev/serialout_nmea0"
	if got := strings.Join(attitudeSerialInputs(), ","); got != "/dev/serialout_nmea0" {
		t.Errorf("device = the port: inputs %q; want it once", got)
	}
	globalSettings.AttitudeSerialInDevice = "/dev/ttyACM2"
	if got := strings.Join(attitudeSerialInputs(), ","); got != "/dev/ttyACM2,/dev/serialout_nmea0" {
		t.Errorf("device and port: inputs %q; want the device, then the port", got)
	}
	globalSettings.AttitudeSerialInDevice = ""

	attitudeSerialFeedCheck(start, now.Add(time.Minute))
	if _, up := alert(); !up {
		t.Fatal("silent again: alert not raised")
	}
	handleSettingsSetRequest(httptest.NewRecorder(), httptest.NewRequest("POST", "/setSettings",
		strings.NewReader(`{"SerialOutput": {"DeviceString": "/dev/serialout_nmea0", "Baud": 115200, "Capability": 0, "InputProtocol": 0}}`)))
	if got := attitudeSerialInputs(); len(got) != 0 {
		t.Errorf("port set to no input protocol: inputs %q; want none", got)
	}
	attitudeSerialFeedCheck(start, now.Add(2*time.Minute))
	if _, up := alert(); up {
		t.Error("RB-SERIAL with no input: alert still raised")
	}
}

// rb11Child is a child process with the list given, RB-SERIAL fed by line, and a clock the
// returned step moves by 100 ms: one sentence ("" for none), then one tick of the manager.
func rb11Child(t *testing.T, priority ...string) (step func(line string), clock func() time.Time) {
	attitudeChildState(priority...)
	withAlerts(t)
	withSystemErrors(t)
	globalSettings.AttitudeSerialInDevice = "/dev/ttyACM2"
	start := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	now := start
	stratuxClock = &monotonic{Time: now}
	hold := attitudeHold{}
	return func(line string) {
		now = now.Add(100 * time.Millisecond)
		stratuxClock.Time = now
		if line != "" {
			handleAttitudeSerialLine(line, now)
		}
		attitudeSourceStep(hold, now)
		attitudeSerialFeedCheck(start, now)
	}, func() time.Time { return now }
}

// An RB-11 without a GNSS fix sends $RBATT with roll and pitch empty. That is never a
// horizon: it does not make RB-SERIAL healthy and ends its health on the next tick rather
// than after the timeout. Its load factor, slip and turn rate are used while the source of
// the horizon does not supply them: with no horizon, without a gap, and with NETWORK, which
// has no load factor; they go 1 s after the last sentence, and the internal loop does not
// blank them. INTERNAL takes them back after 10 s of health. Nothing is used while
// RB-SERIAL is not listed. attitude-serial-tilt is up only while no source has an attitude;
// the feed is not silent.
// Covers: RB-HLR-ATT-470, RB-HLR-ATT-430, RB-HLR-ALR-150
func TestRBATTWithoutRollAndPitch(t *testing.T) {
	if !inChild(t) {
		return
	}
	step, clock := rb11Child(t, ATT_SRC_INTERNAL, ATT_SRC_RBSERIAL, ATT_SRC_NETWORK)
	full := appendNmeaChecksum("$RBATT,-12.34,5.67,-171.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,3.04")
	partial := appendNmeaChecksum("$RBATT,,,-171.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,3.04")
	slip := math.Atan2(0.026, 1.234) * 180 / math.Pi
	inertial := func(what string) {
		t.Helper()
		if mySituation.AHRSGLoad != 1.234 || math.Abs(mySituation.AHRSSlipSkid-slip) > 1e-9 || mySituation.AHRSTurnRate != -3.04 {
			t.Errorf("%s: G %v slip %v turn %v; want 1.234, %v, -3.04", what, mySituation.AHRSGLoad, mySituation.AHRSSlipSkid, mySituation.AHRSTurnRate, slip)
		}
	}

	step(full)
	step(full)
	if activeAttitudeSource != ATT_SRC_RBSERIAL || mySituation.AHRSRoll != -12.34 {
		t.Fatalf("with roll and pitch: source %q, roll %v", activeAttitudeSource, mySituation.AHRSRoll)
	}
	step(partial) // the fix is lost
	if activeAttitudeSource != ATT_SRC_NONE || mySituation.AHRSSource != ATT_SRC_NONE || mySituation.AHRSRoll != ahrs.Invalid ||
		mySituation.AHRSPitch != ahrs.Invalid || !mySituation.AHRSLastAttitudeTime.IsZero() {
		t.Fatalf("roll and pitch gone: source %q, roll %v pitch %v; want no horizon on the next tick",
			activeAttitudeSource, mySituation.AHRSRoll, mySituation.AHRSPitch)
	}
	inertial("no horizon")
	invalidateIMUOutputs() // the internal loop, starting or giving up
	inertial("after the internal loop gave up")

	if up, _ := raised("attitude-serial-tilt"); up {
		t.Error("attitude-serial-tilt raised before 3 s")
	}
	for i := 0; i < 31; i++ {
		step(partial)
	}
	if up, pushed := raised("attitude-serial-tilt"); !up || !alerted(pushed, EVENT_TYPE_SYSTEM_DANGER_ATTITUDE) {
		t.Errorf("3 s without roll and pitch: attitude-serial-tilt %v, alerts %v; want an attitude alert", up, pushed)
	}
	if up, _ := raised("attitude-serial-feed"); up {
		t.Error("attitude-serial-feed raised while the sentences arrive")
	}

	// NETWORK has the horizon and the turn rate, RB-SERIAL still the load.
	postBridge(map[string]float32{"roll_deg": 33.5, "pitch_deg": -12.25, "turn_rate_dps": -7})
	for i := 0; i < 101; i++ {
		step(partial)
	}
	if activeAttitudeSource != ATT_SRC_NETWORK || mySituation.AHRSRoll != 33.5 || mySituation.AHRSGLoad != 1.234 || mySituation.AHRSTurnRate != -7 {
		t.Errorf("NETWORK: source %q roll %v G %v turn %v; want its horizon and turn rate, RB-SERIAL's G",
			activeAttitudeSource, mySituation.AHRSRoll, mySituation.AHRSGLoad, mySituation.AHRSTurnRate)
	}
	if up, _ := raised("attitude-serial-tilt"); up {
		t.Error("attitude-serial-tilt raised with a horizon from NETWORK")
	}

	// The sentences stop: the load goes after 1 s.
	for i := 0; i < 9; i++ {
		step("")
	}
	if mySituation.AHRSGLoad != 1.234 {
		t.Errorf("0.9 s of silence: G %v; want it still there", mySituation.AHRSGLoad)
	}
	step("")
	if mySituation.AHRSGLoad != ahrs.Invalid || mySituation.AHRSSlipSkid != ahrs.Invalid || activeLoadSource != ATT_SRC_NONE {
		t.Errorf("1 s of silence: G %v slip %v from %q; want none", mySituation.AHRSGLoad, mySituation.AHRSSlipSkid, activeLoadSource)
	}

	// INTERNAL comes up: the load is its own after 10 s of health.
	step(partial)
	globalStatus.IMUConnected = true
	for i := 0; i < 100; i++ {
		internalAttitudeTime = clock().Add(100 * time.Millisecond)
		step(partial)
		if activeLoadSource != ATT_SRC_RBSERIAL {
			t.Fatalf("INTERNAL healthy for %d ticks: load from %q; want RB-SERIAL until 10 s", i+1, activeLoadSource)
		}
	}
	internalAttitudeTime = clock().Add(100 * time.Millisecond)
	step(partial)
	if activeAttitudeSource != ATT_SRC_INTERNAL || activeLoadSource != ATT_SRC_INTERNAL || activeTurnSource != ATT_SRC_INTERNAL {
		t.Errorf("INTERNAL healthy for 10 s: horizon %q load %q turn %q", activeAttitudeSource, activeLoadSource, activeTurnSource)
	}
	mySituation.AHRSGLoad = 1
	if step(partial); mySituation.AHRSGLoad != 1 {
		t.Errorf("RB-SERIAL wrote G %v with INTERNAL the source", mySituation.AHRSGLoad)
	}

	// Not in the list: not used.
	globalSettings.AttitudeSourcePriority = []string{ATT_SRC_INTERNAL}
	for i := 0; i < 12; i++ {
		step(partial)
	}
	for _, v := range []float64{mySituation.AHRSRoll, mySituation.AHRSGLoad, mySituation.AHRSSlipSkid, mySituation.AHRSTurnRate, mySituation.AHRSMagHeading} {
		if v != ahrs.Invalid {
			t.Errorf("RB-SERIAL not listed and INTERNAL silent: %v stands", v)
		}
	}
}

// bodyField is the earth's field, 47 uT dipping 60 deg, in the body frame (X forward, Y
// right wing, Z down) of an aircraft at that magnetic heading, pitch and roll.
func bodyField(heading, pitch, roll float64) [3]float64 {
	const d = math.Pi / 180
	n, down := 47*math.Cos(60*d), 47*math.Sin(60*d)
	x, y := n*math.Cos(heading*d), -n*math.Sin(heading*d) // yaw
	x, z := x*math.Cos(pitch*d)-down*math.Sin(pitch*d), x*math.Sin(pitch*d)+down*math.Cos(pitch*d)
	return [3]float64{x, y*math.Cos(roll*d) + z*math.Sin(roll*d), -y*math.Sin(roll*d) + z*math.Cos(roll*d)}
}

// The magnetometer of an RB-11 backs up the internal one. INTERNAL is the heading while it
// gives one from a calibrated sample; 1 s after the last the remote vector takes over,
// tilt-compensated with the roll and pitch in use, so it is right in a turn where the
// sender's own compass (field 16) is not. A magnetometer-only sentence is enough. INTERNAL
// takes the heading back after 10 s. With no roll and pitch from anyone, field 16 counts
// only after 3 s of wings level, and a turn ends it at once.
// Covers: RB-HLR-ATT-480, RB-HLR-ATT-430
func TestRemoteMagnetometerHeading(t *testing.T) {
	if !inChild(t) {
		return
	}
	step, clock := rb11Child(t, ATT_SRC_INTERNAL, ATT_SRC_RBSERIAL)
	globalStatus.IMUConnected = true
	internal := func(heading bool) { // what the sensor loop does, banked 30, nose 10 up
		now := clock().Add(100 * time.Millisecond)
		mySituation.muAttitude.Lock()
		internalAttitudeTime = now
		if activeAttitudeSource == ATT_SRC_INTERNAL {
			mySituation.AHRSRoll, mySituation.AHRSPitch = 30, 10
		}
		if heading {
			setInternalHeadingLocked(45, true, now)
		}
		mySituation.muAttitude.Unlock()
	}
	v := bodyField(90, 10, 30)
	magOnly := appendNmeaChecksum(fmt.Sprintf("$RBATT,,,,,,,,,,,,,%.2f,%.2f,%.2f,,,", v[0], v[1], v[2]))

	for i := 0; i < 5; i++ {
		internal(true)
		step(magOnly)
	}
	if activeHeadingSource != ATT_SRC_INTERNAL || mySituation.AHRSMagHeading != 45 {
		t.Fatalf("internal magnetometer working: heading %v from %q; want its 45", mySituation.AHRSMagHeading, activeHeadingSource)
	}
	for i := 0; i < 12; i++ { // it stops; the internal attitude does not
		internal(false)
		step(magOnly)
	}
	if activeHeadingSource != ATT_SRC_RBSERIAL || activeAttitudeSource != ATT_SRC_INTERNAL || activeLoadSource != ATT_SRC_INTERNAL ||
		math.Abs(mySituation.AHRSMagHeading-90) > 0.1 {
		t.Errorf("internal magnetometer lost: heading %v from %q, horizon %q, load %q; want 90 from RB-SERIAL, the rest INTERNAL",
			mySituation.AHRSMagHeading, activeHeadingSource, activeAttitudeSource, activeLoadSource)
	}
	invalidateIMUOutputs() // the IMU switched off: the heading of the backup stays
	if math.Abs(mySituation.AHRSMagHeading-90) > 0.1 {
		t.Errorf("the backup's heading was replaced with %v", mySituation.AHRSMagHeading)
	}
	for i := 0; i < 100; i++ {
		internal(true)
		step(magOnly)
		if activeHeadingSource != ATT_SRC_RBSERIAL || math.Abs(mySituation.AHRSMagHeading-90) > 0.1 {
			t.Fatalf("internal back for %d ticks: heading %v from %q; want RB-SERIAL until 10 s", i+1, mySituation.AHRSMagHeading, activeHeadingSource)
		}
	}
	internal(true)
	step(magOnly)
	internal(true)
	if activeHeadingSource != ATT_SRC_INTERNAL || mySituation.AHRSMagHeading != 45 {
		t.Errorf("internal back for 10 s: heading %v from %q; want 45 from INTERNAL", mySituation.AHRSMagHeading, activeHeadingSource)
	}

	// The IMU dies, the magnetometer with it: no roll and pitch from anyone.
	globalStatus.IMUConnected = false
	invalidateIMUOutputs()
	sentence := func(turn string) string {
		return appendNmeaChecksum(fmt.Sprintf("$RBATT,,,12,1,0,0,0,0,0,,,,%.2f,%.2f,%.2f,87.50,,%s", v[0], v[1], v[2], turn))
	}
	for i := 0; i < 30; i++ {
		step(sentence("0.40"))
		if mySituation.AHRSMagHeading != ahrs.Invalid {
			t.Fatalf("wings level for %d ms: heading %v; want none before 3 s", i*100, mySituation.AHRSMagHeading)
		}
	}
	step(sentence("0.40"))
	step(sentence("0.40"))
	if mySituation.AHRSMagHeading != 87.5 {
		t.Errorf("wings level for 3 s: heading %v; want the sender's compass 87.5", mySituation.AHRSMagHeading)
	}
	if step(sentence("-3.00")); mySituation.AHRSMagHeading != ahrs.Invalid {
		t.Errorf("turning: heading %v; want none", mySituation.AHRSMagHeading)
	}
	for i := 0; i < 40; i++ {
		step(sentence(""))
	}
	if mySituation.AHRSMagHeading != ahrs.Invalid {
		t.Errorf("turn rate unknown: heading %v; want none", mySituation.AHRSMagHeading)
	}
}
