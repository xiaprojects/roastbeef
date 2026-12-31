package main

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaprojects/roastbeef/common"
)

// The golden vectors from docs/integration/pgrmh-format.md section 5. They are
// the specification's own worked outputs, checksums included, so a change in
// rounding, saturation, null handling or field order shows up here rather than
// on a panel.

func ptr(v float64) *float64 { return &v }

func TestMakePGRMHStringGoldenVectors(t *testing.T) {
	cases := []struct {
		name string
		in   PGRMHData
		want string
	}{
		{"T1 VNAV active, last leg", PGRMHData{
			Valid: true, VertSpeedFpm: ptr(-500), VnavErrorFt: ptr(559.4),
			VsToTargetFpm: ptr(-686.1), VsToWptFpm: ptr(-514.6), DtkTrue: ptr(232.1)},
			"$PGRMH,A,-500,559,-686,-515,,232,*1A\r\n"},

		{"T2 lateral only, VNAV inactive", PGRMHData{
			Valid: true, VertSpeedFpm: ptr(-500), DtkTrue: ptr(232.1)},
			"$PGRMH,A,-500,,,,,232,*2A\r\n"},

		{"T3 unusable, GPS invalid", PGRMHData{Valid: false},
			"$PGRMH,V,,,,,,,*16\r\n"},

		{"T4 above profile saturates to +999", PGRMHData{
			Valid: true, VertSpeedFpm: ptr(-300), VnavErrorFt: ptr(1450),
			VsToTargetFpm: ptr(-1210.6), VsToWptFpm: ptr(-905.2), DtkTrue: ptr(232.1)},
			"$PGRMH,A,-300,999,-1211,-905,,232,*2A\r\n"},

		{"T5 below profile saturates to -999", PGRMHData{
			Valid: true, VertSpeedFpm: ptr(0), VnavErrorFt: ptr(-1200),
			VsToTargetFpm: ptr(-120), VsToWptFpm: ptr(-90), DtkTrue: ptr(232.1)},
			"$PGRMH,A,0,-999,-120,-90,,232,*2C\r\n"},

		{"T6 intermediate waypoint with next leg, no baro", PGRMHData{
			Valid: true, DtkTrue: ptr(95.4), NextLegTrue: ptr(148.0)},
			"$PGRMH,A,,,,,,95,148*30\r\n"},

		{"T7 DTK 359.6 rounds to 0 and VS -0.4 is 0, never -0", PGRMHData{
			Valid: true, VertSpeedFpm: ptr(-0.4), DtkTrue: ptr(359.6), NextLegTrue: ptr(90)},
			"$PGRMH,A,0,,,,,0,90*08\r\n"},

		{"T8 negative course normalised, 12.5 rounds away from zero", PGRMHData{
			Valid: true, VertSpeedFpm: ptr(12.5), DtkTrue: ptr(-10)},
			"$PGRMH,A,13,,,,,350,*35\r\n"},

		{"T9 height above terrain 1349 rounds down to 1300", PGRMHData{
			Valid: true, VertSpeedFpm: ptr(150), HatFt: ptr(1349), DtkTrue: ptr(341)},
			"$PGRMH,A,150,,,,1300,341,*01\r\n"},

		{"T10 vertical speed saturates", PGRMHData{
			Valid: true, VertSpeedFpm: ptr(-12000), DtkTrue: ptr(10)},
			"$PGRMH,A,-9999,,,,,10,*2D\r\n"},

		{"T11 worst-case length", PGRMHData{
			Valid: true, VertSpeedFpm: ptr(-9999), VnavErrorFt: ptr(-999),
			VsToTargetFpm: ptr(-9999), VsToWptFpm: ptr(-9999), HatFt: ptr(99900),
			DtkTrue: ptr(359), NextLegTrue: ptr(359)},
			"$PGRMH,A,-9999,-999,-9999,-9999,99900,359,359*01\r\n"},
	}

	for _, c := range cases {
		if got := makePGRMHString(c.in); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// Section 1: at most 82 characters including the framing, and section 5 says
// this encoding's worst case is 50.
func TestMakePGRMHStringLength(t *testing.T) {
	worst := makePGRMHString(PGRMHData{
		Valid: true, VertSpeedFpm: ptr(-9999), VnavErrorFt: ptr(-999),
		VsToTargetFpm: ptr(-9999), VsToWptFpm: ptr(-9999), HatFt: ptr(99900),
		DtkTrue: ptr(359), NextLegTrue: ptr(359)})
	if len(worst) != 50 {
		t.Errorf("worst case is %d characters, the specification says 50: %q", len(worst), worst)
	}
	if len(worst) > 82 {
		t.Errorf("sentence exceeds the NMEA 0183 limit of 82: %d", len(worst))
	}
}

// Section 3: a null field is empty but keeps its comma, so the sentence always
// carries exactly eight commas after the address whatever is populated.
func TestMakePGRMHStringAlwaysEightFields(t *testing.T) {
	for _, d := range []PGRMHData{
		{Valid: false},
		{Valid: true, DtkTrue: ptr(0)},
		{Valid: true, VertSpeedFpm: ptr(1), VnavErrorFt: ptr(2), VsToTargetFpm: ptr(3),
			VsToWptFpm: ptr(4), HatFt: ptr(500), DtkTrue: ptr(6), NextLegTrue: ptr(7)},
	} {
		s := makePGRMHString(d)
		body := s[:len(s)-2] // drop \r\n
		body = body[:strIndex(body, '*')]
		if n := countComma(body); n != 8 {
			t.Errorf("got %d commas, want 8: %q", n, s)
		}
	}
}

// Section 2.1: the encoder must never emit "-0" for a value that rounds to zero
// from below, which is what %.0f on a float would do.
func TestMakePGRMHStringNeverNegativeZero(t *testing.T) {
	for _, v := range []float64{-0.4, -0.0001, -0.49999} {
		s := makePGRMHString(PGRMHData{Valid: true, VertSpeedFpm: ptr(v), DtkTrue: ptr(0)})
		if contains(s, ",-0,") {
			t.Errorf("negative zero emitted for %v: %q", v, s)
		}
	}
}

// Section 2.2: courses normalise into [0, 360), so 360 is never sent.
func TestPgrmhDegNormalises(t *testing.T) {
	cases := map[float64]string{359.6: "0", -10: "350", 360: "0", 720.4: "0", 0: "0", 359.4: "359"}
	for in, want := range cases {
		if got := pgrmhDeg(&in); got != want {
			t.Errorf("pgrmhDeg(%v) = %q, want %q", in, got, want)
		}
	}
	if got := pgrmhDeg(nil); got != "" {
		t.Errorf("pgrmhDeg(nil) = %q, want empty", got)
	}
}

// Section 2.3: height above terrain truncates down to the next lowest 100 ft,
// and a negative height clamps to zero rather than going negative.
func TestPgrmhHatRoundsDown(t *testing.T) {
	cases := map[float64]string{1349: "1300", 1300: "1300", 99: "0", 0: "0", -50: "0", 99999: "99900"}
	for in, want := range cases {
		if got := pgrmhHat(&in); got != want {
			t.Errorf("pgrmhHat(%v) = %q, want %q", in, got, want)
		}
	}
}

// The checksum is the XOR of everything between $ and *, which the golden
// vectors already pin; this re-derives it independently so a change to
// appendNmeaChecksum cannot quietly agree with a wrong expectation.
func TestMakePGRMHStringChecksum(t *testing.T) {
	s := makePGRMHString(PGRMHData{Valid: true, VertSpeedFpm: ptr(-500), DtkTrue: ptr(232.1)})
	star := strIndex(s, '*')
	var sum byte
	for i := 1; i < star; i++ {
		sum ^= s[i]
	}
	want := "0123456789ABCDEF"[sum>>4:sum>>4+1] + "0123456789ABCDEF"[sum&0xF:sum&0xF+1]
	if got := s[star+1 : star+3]; got != want {
		t.Errorf("checksum %q, recomputed %q, in %q", got, want, s)
	}
}

// The external navigator in the autopilotudp.go header encodes "no profile" as
// a pegged -999 and zeros rather than nulls. Section 3 says RB-01 passes such
// sentences through untouched, and section 7 says -999 is a real pegged value,
// not a no-data marker - so this is a decoding expectation, not an encoding one.
func TestExternalSenderVectorIsWellFormed(t *testing.T) {
	const external = "$PGRMH,A,0,-999,0,0,1300,341,0*21"
	star := strIndex(external, '*')
	var sum byte
	for i := 1; i < star; i++ {
		sum ^= external[i]
	}
	if got := int(sum); got != 0x21 {
		t.Errorf("external vector checksum is %02X, the captured sentence says 21", got)
	}
	if n := countComma(external[:star]); n != 8 {
		t.Errorf("external vector has %d commas, want 8", n)
	}
}

func vnavExample() vnavInputs {
	// docs/integration/nmea-navigation-output.md section 6.4: 8.0 NM before
	// LIRJ at 3500 ft, closing 100 kt, last waypoint Ele 30 ft, 3 degrees.
	return vnavInputs{AltitudeFt: 3500, DistNM: 8.0, ClosingKt: 100, AltitudeKnown: true,
		TargetFt: 30, EndFt: 30, VerticalAccuracyM: 5, AngleDeg: 3.0}
}

func TestVnavWorkedExample(t *testing.T) {
	v := vnavSolution(vnavExample())
	if !v.Active {
		t.Fatalf("the worked example is past top of descent and must be active: %+v", v)
	}
	for _, c := range []struct {
		name string
		got  *float64
		want float64
	}{
		{"field 3 VNAV error", v.ErrorFt, 923},
		{"field 4 VS to target", v.VsToTargetFpm, -723},
		{"field 5 VS to waypoint", v.VsToWptFpm, -723},
	} {
		if c.got == nil {
			t.Errorf("%s is null, want %v", c.name, c.want)
			continue
		}
		if math.Abs(math.Round(*c.got)-c.want) > 0 {
			t.Errorf("%s = %.2f, want %v", c.name, *c.got, c.want)
		}
	}
	got := makePGRMHString(PGRMHData{
		Valid: true, VertSpeedFpm: ptr(-500), VnavErrorFt: v.ErrorFt,
		VsToTargetFpm: v.VsToTargetFpm, VsToWptFpm: v.VsToWptFpm, DtkTrue: ptr(232.1)})
	if want := "$PGRMH,A,-500,923,-723,-723,,232,*"; !strings.HasPrefix(got, want) {
		t.Errorf("worked example\n got %q\nwant %q", got, want)
	}
}

// The owner's rule (2026-12-28): one 3 degree path to the destination itself, 1000 ft
// above it at 3.14 NM and down to 0 ft.
// Covers: RB-HLR-NAV-010
func TestVnavPathReachesTheDestination(t *testing.T) {
	for _, c := range []struct{ nm, aboveFt float64 }{{3.14, 1000}, {2, 637}, {0.64, 204}, {0.27, 86}, {0.05, 16}} {
		in := vnavExample()
		in.ClosingKt, in.DistNM, in.AltitudeFt = 80, c.nm, 30+c.aboveFt
		v := vnavSolution(in)
		if !v.Active || math.Abs(*v.ErrorFt) > 1 {
			t.Errorf("%.2f NM out, %.0f ft above: %+v, want active and on the path", c.nm, c.aboveFt, v)
		}
	}
}

// Covers: RB-HLR-NAV-030
func TestVnavInactiveCases(t *testing.T) {
	cases := []struct {
		name  string
		patch func(*vnavInputs)
	}{
		{"no altitude known", func(i *vnavInputs) { i.AltitudeKnown = false }},
		// Section 6.3 item 2: descent only, never a climb profile.
		{"below the end", func(i *vnavInputs) { i.AltitudeFt = 20 }},
		{"at the end", func(i *vnavInputs) { i.AltitudeFt = 30 }},
		// Section 6.3 item 3: more than a minute before top of descent.
		{"far before top of descent", func(i *vnavInputs) { i.DistNM = 40 }},
		{"on the waypoint", func(i *vnavInputs) { i.DistNM = 0 }},
		// Section 6.3 item 4.
		{"too slow", func(i *vnavInputs) { i.ClosingKt = 20 }},
		{"vertical accuracy too poor", func(i *vnavInputs) { i.VerticalAccuracyM = 40 }},
	}
	for _, c := range cases {
		in := vnavExample()
		c.patch(&in)
		v := vnavSolution(in)
		if v.Active || v.ErrorFt != nil || v.VsToTargetFpm != nil {
			t.Errorf("%s: want inactive with null fields 3 and 4, got %+v", c.name, v)
		}
	}
}

// Just before a waypoint in the middle of a descent the aircraft can be below that
// waypoint's altitude: the cue stays, says below, and never asks for a climb.
// Covers: RB-HLR-NAV-040
func TestVnavKeepsTheCueThroughAWaypoint(t *testing.T) {
	in := vnavExample()
	in.TargetFt, in.EndFt, in.DistNM, in.AltitudeFt = 600, 30, 0.3, 580
	v := vnavSolution(in)
	if !v.Active || *v.ErrorFt >= 0 || *v.VsToTargetFpm != 0 || *v.VsToWptFpm != 0 {
		t.Errorf("below the path before a middle waypoint: %+v, want active, negative error, rates 0", v)
	}
}

// Section 6.3: field 5 needs only a known altitude and the closing-speed check,
// so it survives cases that switch fields 3 and 4 off.
func TestVnavFieldFiveIndependentOfProfile(t *testing.T) {
	in := vnavExample()
	in.DistNM = 40
	v := vnavSolution(in)
	if v.Active {
		t.Fatalf("40 NM out is before top of descent, fields 3 and 4 must be off")
	}
	if v.VsToWptFpm == nil {
		t.Fatalf("field 5 must still be available")
	}
	if want := (30.0 - 3500.0) / (40.0 / 100.0 * 60.0); math.Abs(*v.VsToWptFpm-want) > 0.01 {
		t.Errorf("field 5 = %.2f, want %.2f", *v.VsToWptFpm, want)
	}
}

// Covers: RB-HLR-NAV-010, RB-HLR-NAV-020
func TestVnavRouteTarget(t *testing.T) {
	// 0.05 degrees of latitude is 3.0 NM: 956 ft at 3 degrees
	w := func(lat float32, ele int32) Waypoint { return Waypoint{Lat: lat, Lon: 12, Ele: ele} }
	for _, c := range []struct {
		name        string
		route       []Waypoint
		target, end float64
		known       bool
	}{
		{"the destination itself", []Waypoint{w(43, 700)}, 700, 700, true},
		{"no altitude at all", []Waypoint{w(43, 0), w(43.05, 0)}, 0, 0, false},
		{"none here, from the next that has one", []Waypoint{w(43, 0), w(43.05, 700)}, 1656, 700, true},
		{"its own counts, the descent goes on", []Waypoint{w(43, 1500), w(43.05, 0), w(43.1, 700)}, 1500, 700, true},
		{"a climb after it ends the descent", []Waypoint{w(43, 1500), w(43.05, 3000), w(43.1, 700)}, 1500, 1500, true},
		{"below sea level is an altitude", []Waypoint{w(43, -7)}, -7, -7, true},
	} {
		target, end, known := vnavRouteTarget(c.route, 0, 3)
		if math.Abs(target-c.target) > 3 || math.Abs(end-c.end) > 3 || known != c.known {
			t.Errorf("%s: %.0f, %.0f, %t; want %.0f, %.0f, %t", c.name, target, end, known, c.target, c.end, c.known)
		}
	}
}

// The three points of a circuit, base, final and threshold, on an east-west runway,
// flown by the real routine: each leg in turn, the vertical cue on every one, and on
// the last one down to the threshold.
// Covers: RB-HLR-NAV-010
func TestAutopilotCircuitDownToTheThreshold(t *testing.T) {
	if !inChild(t) {
		return
	}
	autopilotInFlight()
	const lat, lon, eleFt = 43.0, 12.0, 700.0
	k := VNAV_FEET_PER_NM * math.Tan(common.Radians(3))
	at := func(x, y float64) (float32, float32) { // NM before the threshold (landing east), NM to the left
		return float32(lat + y/60), float32(lon - x/60/math.Cos(common.Radians(lat)))
	}
	wp := func(x, y, leftNM float64, status int32, cmt string) Waypoint {
		la, lo := at(x, y)
		return Waypoint{Lat: la, Lon: lo, Ele: int32(math.Round(eleFt + leftNM*k)), Status: status, Cmt: cmt}
	}
	autopilot.waypointsData = []Waypoint{wp(-0.3, 0.7, 3.14, WAYPOINT_STATUS_PAST, "HERE"),
		wp(1.22, 0.7, 1.92, WAYPOINT_STATUS_TARGET, "BASE"), wp(1.22, 0, 1.22, 0, "FINAL"), wp(0, 0, 0, 0, "THR")}
	autopilot.status = AutopilotStatus{Active: true}
	legs := []struct{ x0, y0, x1, y1, course, left0 float64 }{
		{0.0, 0.7, 1.22, 0.7, 270, 3.14}, {1.22, 0.7, 1.22, 0, 180, 1.92}, {1.22, 0, -0.1, 0, 90, 1.22}}
	names, last := []string{}, 9999.0
	for _, leg := range legs {
		length := math.Hypot(leg.x1-leg.x0, leg.y1-leg.y0)
		for s := 0.0; s < length; s += 80.0 / 3600 {
			r := s / length
			la, lo := at(leg.x0+r*(leg.x1-leg.x0), leg.y0+r*(leg.y1-leg.y0))
			aboveFt := (leg.left0 - s) * k
			mySituation.GPSLatitude, mySituation.GPSLongitude = la, lo
			mySituation.GPSAltitudeMSL, mySituation.GPSGroundSpeed = float32(eleFt+aboveFt), 80
			mySituation.GPSTrueCourse = float32(leg.course)
			autopilot.autopilotStep(time.Now())
			_, status := autopilotSnapshot()
			if status.GPRMB.Status != GPRMB_STATUS_OK {
				continue
			}
			if n := len(names); n == 0 || names[n-1] != status.To.Cmt {
				names = append(names, status.To.Cmt)
			}
			if status.To.Cmt == "THR" && leg.course == 90 && aboveFt > 0 {
				if !status.GPRMB.Vnav.Active || math.Abs(*status.GPRMB.Vnav.ErrorFt) > 5 {
					t.Fatalf("on final, %.0f ft above: %+v, want on the path", aboveFt, status.GPRMB.Vnav)
				}
				last = aboveFt
			}
		}
	}
	if strings.Join(names, " ") != "BASE FINAL THR" {
		t.Errorf("targets %v, want BASE FINAL THR", names)
	}
	if last > 10 {
		t.Errorf("last vertical cue %.0f ft above the threshold, want it down to 0", last)
	}
	if route, status := autopilotSnapshot(); route[3].Status != WAYPOINT_STATUS_PAST || status.GPRMB.Status != GPRMB_STATUS_WARNING {
		t.Errorf("past the threshold: %+v, $GPRMB %s; want it past, V", route[3], status.GPRMB.Status)
	}
}

// The builder is the glue between the navigation solution and the sentence:
// it decides which fields are null. The encoder tests above cover formatting,
// these cover sourcing.
func TestPgrmhFromSolution(t *testing.T) {
	saved, clock := mySituation, stratuxClock
	defer func() { mySituation, stratuxClock = saved, clock }()
	// stratuxClock is created in main(), which a test never runs; isTempPressValid
	// reads it, so give the package one - stopped, and past zero, since a reading
	// stamped with the zero time is taken for no reading at all.
	stratuxClock = &monotonic{Time: time.Time{}.Add(time.Hour)}

	// A valid solution on the worked-example leg, baro fresh so field 2 is
	// present, and a following leg so field 8 is too.
	mySituation.BaroVerticalSpeed = -500
	mySituation.BaroLastMeasurementTime = stratuxClock.Time
	sol := GPRMBData{
		Status: GPRMB_STATUS_OK, LegCourse: 232.1,
		NextLegTrue: 148.0, HasNextLeg: true,
		Vnav: vnavResult{Active: true, ErrorFt: ptr(559.4),
			VsToTargetFpm: ptr(-686.1), VsToWptFpm: ptr(-514.6)},
	}
	got := makePGRMHString(pgrmhFromSolution(sol))
	if want := "$PGRMH,A,-500,559,-686,-515,,232,148*27\r\n"; got != want {
		t.Errorf("populated solution\n got %q\nwant %q", got, want)
	}

	// Status V must blank everything, whatever the solution carries.
	bad := sol
	bad.Status = GPRMB_STATUS_WARNING
	if got := makePGRMHString(pgrmhFromSolution(bad)); got != "$PGRMH,V,,,,,,,*16\r\n" {
		t.Errorf("invalid solution = %q", got)
	}

	// A stale baro makes field 2 null rather than reporting a frozen value.
	mySituation.BaroLastMeasurementTime = stratuxClock.Time.Add(-60 * time.Second)
	d := pgrmhFromSolution(sol)
	if d.VertSpeedFpm != nil {
		t.Errorf("stale baro must null field 2, got %v", *d.VertSpeedFpm)
	}

	// Field 6 is always null: there is no terrain model in the daemon.
	if d.HatFt != nil {
		t.Errorf("field 6 must always be null, got %v", *d.HatFt)
	}

	// No following leg means field 8 is null, not zero (zero is north).
	mySituation.BaroLastMeasurementTime = stratuxClock.Time
	last := sol
	last.HasNextLeg = false
	if d := pgrmhFromSolution(last); d.NextLegTrue != nil {
		t.Errorf("last leg must null field 8, got %v", *d.NextLegTrue)
	}

	// Field 7 must agree with $GPBOD field 1 of the same burst (format section 3.5):
	// both read LegCourse.
	bod := makeGPBODString(sol)
	if d := pgrmhFromSolution(sol); d.DtkTrue == nil || *d.DtkTrue != sol.LegCourse {
		t.Errorf("field 7 must be LegCourse, the same value $GPBOD sends: %q", bod)
	}
}

// The glide profile now lives in the aircraft file rather than stratux.conf.
// These cover the fallbacks, because a bad edit must degrade to a standard 3
// degree path rather than produce a wrong descent or none at all.
func TestReadGlideProfile(t *testing.T) {
	dir := t.TempDir() + "/"
	savedDir := STRATUX_WWW_DIR
	STRATUX_WWW_DIR = dir
	defer func() { STRATUX_WWW_DIR = savedDir }()
	if err := os.MkdirAll(dir+"settings", 0755); err != nil {
		t.Fatal(err)
	}
	path := dir + aircraftFileName

	write := func(body string) {
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		// The cache keys on the timestamp, so move it on for each case.
		glideCacheMutex.Lock()
		glideCacheStamp = time.Time{}
		glideCacheMutex.Unlock()
	}

	d := glideDefaults()

	// No aircraft file at all.
	if got := readGlideProfile(); got != d {
		t.Errorf("missing file = %+v, want the defaults %+v", got, d)
	}

	// A file with no glide block, which is every aircraft.json written before
	// this feature existed.
	write(`{"name":"X-ABCD","units":{}}`)
	if got := readGlideProfile(); got != d {
		t.Errorf("no glide block = %+v, want the defaults %+v", got, d)
	}

	// The angle is taken as written. The arrival height and distance of an older file
	// are ignored: the path ends on the destination.
	write(`{"glide":{"descentAngleDeg":4.5,"arrivalAglFt":1500,"arrivalOffsetNM":3}}`)
	if got := readGlideProfile(); got != (glideProfile{4.5}) {
		t.Errorf("full block = %+v, want 4.5 degrees", got)
	}

	// Out-of-range values fall back per field: a 45 degree "descent" is a typo,
	// not a flight path.
	write(`{"glide":{"descentAngleDeg":45}}`)
	if got := readGlideProfile(); got != d {
		t.Errorf("out of range = %+v, want the defaults %+v", got, d)
	}

	// Malformed JSON, e.g. a hand edit gone wrong mid-flight.
	write(`{"glide":{`)
	if got := readGlideProfile(); got != d {
		t.Errorf("bad JSON = %+v, want the defaults %+v", got, d)
	}

	// The repo's own aircraft.json must parse and carry the shipped profile.
	shipped, err := os.ReadFile(savedDir + aircraftFileName)
	if err == nil {
		write(string(shipped))
		if got := readGlideProfile(); got.DescentAngleDeg != 3.0 {
			t.Errorf("shipped aircraft.json gives %+v, want a 3 degree path", got)
		}
	}
}

// The cache must not pin a stale profile: an edit through the Aircraft plate
// has to reach the next sentence without a restart.
func TestReadGlideProfilePicksUpEdits(t *testing.T) {
	dir := t.TempDir() + "/"
	savedDir := STRATUX_WWW_DIR
	STRATUX_WWW_DIR = dir
	defer func() { STRATUX_WWW_DIR = savedDir }()
	if err := os.MkdirAll(dir+"settings", 0755); err != nil {
		t.Fatal(err)
	}
	path := dir + aircraftFileName
	glideCacheMutex.Lock()
	glideCacheStamp = time.Time{}
	glideCacheMutex.Unlock()

	os.WriteFile(path, []byte(`{"glide":{"descentAngleDeg":3}}`), 0644)
	if got := readGlideProfile(); got.DescentAngleDeg != 3 {
		t.Fatalf("first read = %+v", got)
	}
	os.WriteFile(path, []byte(`{"glide":{"descentAngleDeg":6}}`), 0644)
	// Timestamps can share a second, so make the change visible the way the
	// filesystem would after a real edit.
	os.Chtimes(path, time.Now().Add(2*time.Second), time.Now().Add(2*time.Second))
	if got := readGlideProfile(); got.DescentAngleDeg != 6 {
		t.Errorf("after the edit = %+v, want 6 degrees", got)
	}
}

// -- the route replaced while the autopilot works on it ----------------------

// autopilotInFlight sets up the autopilot loop with no output attached: a valid fix 190 m
// from the waypoint OLD of autopilotOldRoute, at 100 kt northbound. The broadcasts stay in
// autopilotUpdate.messages, no writer takes them. For a child process (inChild) only.
func autopilotInFlight() {
	netMutex, avoidLoopBackMutex, avoidLoopBackMap = &sync.Mutex{}, &sync.Mutex{}, make(map[string]time.Time)
	clientConnections = map[string]connection{}
	autopilot.waypointsDataMutex = &sync.Mutex{}
	autopilotUpdate = &uibroadcaster{messages: make(chan []byte, 1024)}
	globalSettings.Autopilot_Enabled = true
	globalStatus.GPS_connected = true
	mySituation.GPSFixQuality, mySituation.GPSLastFixLocalTime = 1, stratuxClock.Time.Add(time.Hour)
	mySituation.GPSLatitude, mySituation.GPSLongitude, mySituation.GPSAltitudeMSL = 43.1853, 12.1367, 3500
	mySituation.GPSGroundSpeed, mySituation.GPSTrueCourse = 100, 0
	mySituation.GPSVerticalAccuracy = 5
}

// Target last, so that any shorter route leaves its index out of range, and inside the
// arrival radius, so that the pass also marks it as past.
func autopilotOldRoute() []Waypoint {
	return []Waypoint{{Lat: 43.0, Lon: 12.0, Status: WAYPOINT_STATUS_PAST, Cmt: "A"},
		{Lat: 43.1, Lon: 12.1, Status: WAYPOINT_STATUS_PAST, Cmt: "B"},
		{Lat: 43.187, Lon: 12.1368, Status: WAYPOINT_STATUS_TARGET, Cmt: "OLD"}}
}

func autopilotPostRoute(body string) {
	handleAutopilotPost(httptest.NewRecorder(), httptest.NewRequest("POST", "/autopilot", strings.NewReader(body)))
}

// The state the loop, the REST handlers and the $GPRMB receivers share.
func autopilotSnapshot() (route []Waypoint, status AutopilotStatus) {
	autopilot.waypointsDataMutex.Lock()
	defer autopilot.waypointsDataMutex.Unlock()
	return append([]Waypoint(nil), autopilot.waypointsData...), autopilot.status
}

// Every way a route is replaced while a pass works on the old one, with the solution the
// next pass must give: the destination, "" for none.
var autopilotReplacements = []struct {
	name    string
	replace func()
	want    []Waypoint
	next    string
}{
	{"shorter", func() { autopilotPostRoute(`[{"Lat":44.5,"Lon":11.3,"Cmt":"LIPE"}]`) },
		[]Waypoint{{Lat: 44.5, Lon: 11.3, Cmt: "LIPE"}}, "001"},
	{"same length", func() {
		autopilotPostRoute(`[{"Lat":44.5,"Lon":11.3,"Cmt":"X"},{"Lat":44.6,"Lon":11.4,"Cmt":"Y"},{"Lat":44.7,"Lon":11.5,"Cmt":"Z"}]`)
	}, []Waypoint{{Lat: 44.5, Lon: 11.3, Cmt: "X"}, {Lat: 44.6, Lon: 11.4, Cmt: "Y"}, {Lat: 44.7, Lon: 11.5, Cmt: "Z"}}, "001"},
	{"empty", func() { autopilotPostRoute(`[]`) }, nil, ""},
	{"cleared", func() { autopilotPostRoute(`null`) }, nil, ""},
	{"external $GPRMB", func() {
		parseAndManageGPRMB("$GPRMB,A,8.77,L,LIQQ,LIPE,4431.8501,N,01117.8167,E,88.5,336.1,1.0,V*18")
	}, []Waypoint{{Lat: 43.1853, Lon: 12.1367, Ele: 3500, Status: WAYPOINT_STATUS_PAST, Cmt: "LIQQ"},
		{Lat: 44.530834, Lon: 11.296945, Ele: 0, Status: WAYPOINT_STATUS_TARGET, Cmt: "LIPE"}}, "LIPE"},
}

func autopilotSameRoute(got, want []Waypoint) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// A route that arrives after the pass has read the old one, before it steers: the pass
// neither panics nor touches anything of the new route. Before the fix a shorter list gave
// index out of range, which ends the daemon.
func TestAutopilotRouteReplacedBeforeRoutine(t *testing.T) {
	if !inChild(t) {
		return
	}
	for _, c := range autopilotReplacements {
		t.Run(c.name, func(t *testing.T) {
			autopilotInFlight()
			old := autopilotOldRoute()
			autopilot.waypointsData, autopilot.status = old, AutopilotStatus{Active: true}
			copied, _ := autopilotSnapshot()
			c.replace()
			_, before := autopilotSnapshot()
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("the pass panics, which ends the daemon: %v", r)
					}
				}()
				autopilot.autopilotRoutine(old, copied)
			}()
			route, status := autopilotSnapshot()
			if !autopilotSameRoute(route, c.want) {
				t.Errorf("the pass on the old route left the new one %+v, want %+v", route, c.want)
			}
			if status.To != before.To {
				t.Errorf("the pass on the old route set To to %+v, want %+v", status.To, before.To)
			}
		})
	}
}

// autopilotStepReplaced runs one pass and calls replace in the middle of it: the pass has
// set To and waits for the alert list, which the test holds, to announce it.
func autopilotStepReplaced(t *testing.T, replace func()) {
	alerts.alertsDataMutex.Lock()
	done := make(chan interface{}, 1)
	go func() {
		defer func() { done <- recover() }()
		autopilot.autopilotStep(time.Now())
	}()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, status := autopilotSnapshot(); status.To.Cmt == "OLD" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("setup: the pass never steers to OLD")
		}
	}
	replace()
	alerts.alertsDataMutex.Unlock()
	select {
	case r := <-done:
		if r != nil {
			t.Fatalf("the pass panics, which ends the daemon: %v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the pass never ends: deadlock")
	}
}

// The statuses broadcast so far, and whether a $GPRMB of RB's own was sent.
func autopilotPublished(t *testing.T) (statuses []AutopilotStatus, gprmbSent bool) {
	for len(autopilotUpdate.messages) > 0 {
		var s AutopilotStatus
		if err := json.Unmarshal(<-autopilotUpdate.messages, &s); err != nil {
			t.Fatal(err)
		}
		statuses = append(statuses, s)
	}
	avoidLoopBackMutex.Lock()
	defer avoidLoopBackMutex.Unlock()
	for k := range avoidLoopBackMap {
		gprmbSent = gprmbSent || strings.Contains(k, "GPRMB")
	}
	return
}

// A route that arrives in the middle of a pass: the solution of the old one is not
// published, no waypoint of the new one is marked, and the next pass flies the new one.
func TestAutopilotRouteReplacedDuringPass(t *testing.T) {
	if !inChild(t) {
		return
	}
	for _, c := range autopilotReplacements {
		t.Run(c.name, func(t *testing.T) {
			autopilotInFlight()
			autopilot.waypointsData, autopilot.status = autopilotOldRoute(), AutopilotStatus{Active: true}
			autopilot.legOriginValid = false
			var before AutopilotStatus
			autopilotStepReplaced(t, func() {
				c.replace()
				_, before = autopilotSnapshot()
			})
			route, status := autopilotSnapshot()
			if !autopilotSameRoute(route, c.want) {
				t.Errorf("the pass on the old route left the new one %+v, want %+v", route, c.want)
			}
			if status != before {
				t.Errorf("the pass on the old route changed the status\n got %+v\nwant %+v", status, before)
			}
			if autopilot.legOriginValid {
				t.Errorf("the pass on the old route set the origin of the new leg")
			}
			statuses, sent := autopilotPublished(t)
			if sent {
				t.Errorf("$GPRMB sent for the old route")
			}
			// An external solution is current and goes out, an internal one waits for the next pass
			for _, s := range statuses {
				if !s.External || s.To.Cmt != "LIPE" {
					t.Errorf("broadcast after the replacement: %+v", s)
				}
			}

			autopilot.autopilotStep(time.Now().Add(time.Second))
			statuses, _ = autopilotPublished(t)
			if len(statuses) != 1 || statuses[0].GPRMB.WaypointDest != c.next {
				t.Errorf("next pass broadcast %+v, want one status to %q", statuses, c.next)
			}
			if len(c.want) > 0 && len(statuses) == 1 && statuses[0].To.Cmt != "LIPE" && statuses[0].To.Cmt != "X" {
				t.Errorf("next pass steers to %q, want the new route", statuses[0].To.Cmt)
			}
		})
	}
}

// DELETE /autopilot in the middle of a pass: no more sentences, and the broadcast says
// disengaged, so the HSI parks.
func TestAutopilotDisengagedDuringPass(t *testing.T) {
	if !inChild(t) {
		return
	}
	autopilotInFlight()
	autopilot.waypointsData, autopilot.status = autopilotOldRoute(), AutopilotStatus{Active: true}
	stopped := make(chan bool, 1)
	autopilotStepReplaced(t, func() {
		go func() { stopped <- autopilot.stop() }() // its alert waits for the list as well
		for _, s := autopilotSnapshot(); s.Active; _, s = autopilotSnapshot() {
			time.Sleep(time.Millisecond)
		}
	})
	if <-stopped {
		t.Errorf("stop() says the autopilot is still active")
	}
	statuses, sent := autopilotPublished(t)
	if sent || len(statuses) != 1 || statuses[0].Active {
		t.Errorf("disengaged during a pass: $GPRMB sent %t, broadcast %+v; want false and one inactive status", sent, statuses)
	}
}

// The unchanged case: the pass marks the live waypoint it reached, steers, and publishes.
func TestAutopilotPassSequencesTheLiveRoute(t *testing.T) {
	if !inChild(t) {
		return
	}
	autopilotInFlight()
	next := []Waypoint{{Lat: 43.5, Lon: 12.2, Cmt: "C"}, {Lat: 43.6, Lon: 12.3, Cmt: "D"}}
	autopilot.waypointsData = append(autopilotOldRoute(), next...)
	autopilot.status = AutopilotStatus{Active: true}
	autopilot.autopilotStep(time.Now())
	route, status := autopilotSnapshot()
	if route[2].Status != WAYPOINT_STATUS_PAST || route[3].Status != WAYPOINT_STATUS_TARGET || route[4].Status != WAYPOINT_STATUS_PATH {
		t.Errorf("after arriving at the third of five: route %+v, want it past and the fourth the target", route)
	}
	if status.To.Cmt != "OLD" || status.GPRMB.WaypointDest != "003" || status.GPRMB.Arrived != GPRMB_ARRIVED_YES {
		t.Errorf("arrival: status %+v, want To OLD, 003, arrived", status)
	}
	if statuses, sent := autopilotPublished(t); !sent || len(statuses) != 1 {
		t.Errorf("$GPRMB sent %t, %d broadcasts; want true, 1", sent, len(statuses))
	}
	autopilot.autopilotStep(time.Now())
	if _, status = autopilotSnapshot(); status.To.Cmt != "C" || status.GPRMB.WaypointDest != "004" {
		t.Errorf("next pass: To %q, dest %q; want C, 004", status.To.Cmt, status.GPRMB.WaypointDest)
	}
}

// Routes posted, external $GPRMB, engage, disengage and GET while passes run, for go test
// -race. The FAR waypoints are 100 km away: one marked as past was marked by a pass that
// worked on another route.
func TestAutopilotConcurrentRoutes(t *testing.T) {
	if !inChild(t) {
		return
	}
	autopilotInFlight()
	autopilotUpdate = NewUIBroadcaster()
	autopilot.start()
	near, _ := json.Marshal(autopilotOldRoute())
	routes := []string{string(near), `[{"Lat":44.5,"Lon":11.3,"Cmt":"FAR"}]`, string(near), `[]`, string(near),
		`[{"Lat":44.5,"Lon":11.3,"Cmt":"FAR"},{"Lat":44.6,"Lon":11.4,"Cmt":"FAR"},{"Lat":44.7,"Lon":11.5,"Cmt":"FAR"}]`}
	stop := make(chan bool)
	var wg sync.WaitGroup
	loop := func(f func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
					f(i)
					time.Sleep(50 * time.Microsecond)
				}
			}
		}()
	}
	loop(func(i int) { autopilotPostRoute(routes[i%len(routes)]) })
	loop(func(i int) {
		route, _ := autopilotSnapshot()
		for _, w := range route {
			if w.Cmt == "FAR" && w.Status == WAYPOINT_STATUS_PAST {
				t.Errorf("a waypoint 100 km away is marked as past: %+v", route)
				return
			}
		}
		handleAutopilotGet(httptest.NewRecorder(), httptest.NewRequest("GET", "/autopilot", nil))
	})
	loop(func(i int) {
		if i%20 == 0 {
			parseAndManageGPRMB("$GPRMB,A,8.77,L,LIQQ,LIPE,4431.8501,N,01117.8167,E,88.5,336.1,1.0,V*18")
		}
		if i%50 == 25 {
			autopilot.stop()
		}
		autopilot.start()
	})
	for end := time.Now().Add(400 * time.Millisecond); time.Now().Before(end); {
		autopilot.autopilotStep(time.Now().Add(4 * time.Second)) // an external source is silent by then
	}
	close(stop)
	wg.Wait()

	autopilotPostRoute(routes[1])
	autopilot.start()
	autopilot.autopilotStep(time.Now().Add(4 * time.Second))
	if _, status := autopilotSnapshot(); !status.Active || status.To.Cmt != "FAR" || status.GPRMB.WaypointDest != "001" {
		t.Errorf("afterwards, with a new route: status %+v, want Active to FAR, 001", status)
	}
}

// -- small helpers, kept local so the test file has no extra imports ---------

func strIndex(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func countComma(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			n++
		}
	}
	return n
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
