/*
	barosource_test.go: the barometer source priority (main/barosource.go): the list,
	the $RBAIR parser, the EFIS freshness, the manager and the writers that yield to it.

	Tests that touch the daemon's globals run in a child process (inChild).
*/

package main

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The barometer's list is AttitudeSourcePriority as the attitude reads it, with INTERNAL
// added last when it is not listed: the attitude list never switches off the unit's own
// barometer.
// Covers: RB-HLR-ALT-240
func TestBaroSourcePriority(t *testing.T) {
	const I, N, R = ATT_SRC_INTERNAL, ATT_SRC_NETWORK, ATT_SRC_RBSERIAL
	for _, c := range []struct{ in, want []string }{
		{nil, []string{I}},
		{[]string{"x"}, []string{I}},
		{[]string{I, R, N}, []string{I, R, N}},
		{[]string{"rb-serial", I}, []string{R, I}},
		{[]string{R}, []string{R, I}},
		{[]string{N, R, N}, []string{N, R, I}},
	} {
		if got := baroSourcePriority(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("baroSourcePriority(%q) = %q; want %q", c.in, got, c.want)
		}
	}
}

// $RBAIR as an RB-02 sends it (RB09_Slave_FormatAir: static pressure inHg, QNH, empty
// OAT, vertical speed ft/min, empty airspeed and wind) gives the ISA pressure altitude of
// the static pressure, with no AltitudeOffset, and the vertical speed. A sentence with no
// pressure or no vertical speed, or one out of range, is no sample; extra fields are
// ignored.
// Covers: RB-HLR-ALT-260
func TestParseRBAIR(t *testing.T) {
	split := func(s string) []string {
		body, ok := validateNMEAChecksum(appendNmeaChecksum(s))
		if !ok {
			t.Fatalf("%s: checksum", s)
		}
		return strings.Split(body, ",")
	}
	globalSettings.AltitudeOffset = 300 // the unit's own sensor's, not applied here
	t.Cleanup(func() { globalSettings.AltitudeOffset = 0 })

	// 1013.25 hPa: 0 ft. 26.8154 inHg = 908.08 hPa: 3000 ft (the RB-01 test vector).
	for _, c := range []struct {
		line       string
		altFt, vsF float64
	}{
		{"$RBAIR,29.9212,29.91386,,500,,,", 0, 500},
		{"$RBAIR,26.8154,29.92124,,-750,,,", 3000, -750},
		{"$RBAIR,26.8154,29.92124,15.0,0,120,20,270,1234,abc", 3000, 0},
	} {
		s, ok := parseRBAIR(split(c.line))
		if !ok || math.Abs(s.altFt-c.altFt) > 2 || s.vsFpm != c.vsF {
			t.Errorf("%s: %+v %v; want %.0f ft %.0f ft/min", c.line, s, ok, c.altFt, c.vsF)
		}
	}
	for _, line := range []string{
		"$RBAIR,,29.92,,500,,,",       // no pressure
		"$RBAIR,29.92,29.92,,,,,",     // no vertical speed
		"$RBAIR,29.92,29.92",          // too short
		"$RBAIR,NaN,29.92,,0,,,",      // not a number
		"$RBAIR,29.92,29.92,,NaN,,,",  // not a number
		"$RBAIR,8.0,29.92,,0,,,",      // 271 hPa: no plausible pressure
		"$RBAIR,35.0,29.92,,0,,,",     // 1185 hPa
		"$RBAIR,29.92,29.92,,25000,,", // a rate no aircraft climbs at
		"$RBATT,29.92,29.92,,0,,,",    // another sentence
	} {
		if s, ok := parseRBAIR(split(line)); ok {
			t.Errorf("%s: taken as %+v", line, s)
		}
	}
}

// The EFIS pressure altitude counts only while the air-data counter keeps changing:
// mag-can-bridge sends a key only when its value changes, so a steady press_alt_m is
// level flight, and a frozen counter is a dead bridge or a silent EFIS.
// Covers: RB-HLR-ALT-250
func TestNetworkBaroFreshness(t *testing.T) {
	savedBridge, savedClock := addonsBridge, stratuxClock
	t.Cleanup(func() { addonsBridge, stratuxClock = savedBridge, savedClock })
	addonsBridge = BridgeStratuxPlugin{}
	addonsBridge.InitFunc()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	stratuxClock = &monotonic{Time: now}
	broadcaster := bridgeFloatUpdate
	t.Cleanup(func() { bridgeFloatUpdate = broadcaster })
	bridgeFloatUpdate = NewUIBroadcaster()

	if _, _, ok := networkBaroNow(now); ok {
		t.Error("empty bridge: a pressure altitude")
	}
	addonsBridge.setFloats(map[string]float32{bridgeKeyAirdataTick: 1000, bridgeKeyPressAlt: 914.4, bridgeKeyBaroVs: 2.54})
	alt, vs, ok := networkBaroNow(now)
	if !ok || math.Abs(alt-3000) > 0.1 || math.Abs(vs-500) > 0.1 {
		t.Errorf("fresh: %.1f ft %.1f ft/min %v; want 3000, 500", alt, vs, ok)
	}
	// Level for 5 s: the altitude is not resent, the counter is.
	for i := 1; i <= 5; i++ {
		stratuxClock.Time = now.Add(time.Duration(i) * time.Second)
		addonsBridge.setFloats(map[string]float32{bridgeKeyAirdataTick: float32(1000 + 1000*i), bridgeKeyPressAlt: 914.4})
	}
	if _, _, ok := networkBaroNow(stratuxClock.Time.Add(2 * time.Second)); !ok {
		t.Error("steady altitude, counter moving: not healthy")
	}
	// The counter stops; repeating it does not count as a change.
	addonsBridge.setFloats(map[string]float32{bridgeKeyAirdataTick: 6000})
	if _, _, ok := networkBaroNow(stratuxClock.Time.Add(baroNetworkTimeout)); ok {
		t.Error("counter frozen 3 s: still healthy")
	}
	// No vertical speed, or an altitude out of range: no sample.
	stratuxClock.Time = now.Add(10 * time.Second)
	addonsBridge.setFloats(map[string]float32{bridgeKeyAirdataTick: 9000, bridgeKeyPressAlt: 20000})
	if _, _, ok := networkBaroNow(stratuxClock.Time); ok {
		t.Error("65 600 ft: taken")
	}
	delete(addonsBridge.bridgeFloatData, bridgeKeyBaroVs)
	addonsBridge.setFloats(map[string]float32{bridgeKeyAirdataTick: 9001, bridgeKeyPressAlt: 900})
	if _, _, ok := networkBaroNow(stratuxClock.Time); ok {
		t.Error("no baro_vs_mps: taken")
	}
}

// The barometer follows the attitude list with the attitude's rules: the first healthy
// source, a failed one left within a tick, back up the list after 10 s of health, a
// baro-source barometer alert while a backup is in use. The backup's values reach the
// situation with their own BaroSourceType; the internal sensor and the $PGRMZ writer do
// not overwrite them. With nothing healthy the legacy sources write again.
//
// A child process (inChild).
// Covers: RB-HLR-ALT-240, RB-HLR-ALT-250, RB-HLR-ALT-260, RB-HLR-ALT-270
func TestBaroSourceManager(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState(ATT_SRC_INTERNAL, ATT_SRC_RBSERIAL, ATT_SRC_NETWORK)
	addonsBridge.bridgeFloatChanged = make(map[string]time.Time)
	globalSettings.BMP_Sensor_Enabled = true
	globalStatus.BMPConnected = true
	activeBaroSource, internalBaroTime, baroSerialTime = ATT_SRC_NONE, time.Time{}, time.Time{}
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	stratuxClock = &monotonic{Time: now}
	since := map[string]time.Time{}
	step := func(d time.Duration) {
		now = now.Add(d)
		stratuxClock.Time = now
		baroSourceStep(since, now)
	}
	state := func() (src string, alt, vs float32, typ uint8, at time.Time) {
		mySituation.muBaro.Lock()
		defer mySituation.muBaro.Unlock()
		return activeBaroSource, mySituation.BaroPressureAltitude, mySituation.BaroVerticalSpeed,
			mySituation.BaroSourceType, mySituation.BaroLastMeasurementTime
	}
	rbair := func(inHg string, vs string) {
		handleAttitudeSerialLine(appendNmeaChecksum("$RBAIR,"+inHg+",29.92124,,"+vs+",,,"), now)
	}
	bmpAlive := func(alt float32) { // what tempAndPressureSender does with a good reading
		mySituation.muBaro.Lock()
		internalBaroTime = now
		if !baroBackupActiveLocked() {
			mySituation.BaroPressureAltitude, mySituation.BaroSourceType = alt, BARO_TYPE_BMP280
			mySituation.BaroLastMeasurementTime = now
		}
		mySituation.muBaro.Unlock()
	}

	// Nothing healthy: no source, no alert.
	step(100 * time.Millisecond)
	if src, _, _, typ, _ := state(); src != ATT_SRC_NONE || typ != BARO_TYPE_NONE {
		t.Errorf("nothing healthy: source %q type %d", src, typ)
	}

	// The RB-02 $RBAIR (a $RBATT on the same line too): RB-SERIAL on the next tick.
	handleAttitudeSerialLine(appendNmeaChecksum("$RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14,0,0,0,0,0,0,0,0.96"), now)
	rbair("26.8154", "500")
	step(100 * time.Millisecond)
	src, alt, vs, typ, at := state()
	if src != ATT_SRC_RBSERIAL || typ != BARO_TYPE_RBSERIAL || math.Abs(float64(alt)-3000) > 2 || vs != 500 || !at.Equal(now.Add(-100*time.Millisecond)) {
		t.Errorf("RB-SERIAL: source %q type %d %.0f ft %.0f ft/min at %v", src, typ, alt, vs, at)
	}
	if up, pushed := raised("baro-source"); !up || !alerted(pushed, EVENT_TYPE_SYSTEM_DANGER_BAROMETER) {
		t.Errorf("a backup in use: baro-source raised %v, alerts %v; want a barometer alert", up, pushed)
	}
	rbair("26.8154", "-200")
	if _, _, vs, _, at := state(); vs != -200 || !at.Equal(now) {
		t.Errorf("next $RBAIR: %.0f ft/min at %v; want -200 now", vs, at)
	}
	// A $PGRMZ on the GPS port does not take over from the backup.
	globalStatus.GPS_detected_type = GPS_TYPE_SERIAL
	nmea("PGRMZ,1089,f,3")
	if _, alt, _, typ, _ := state(); typ != BARO_TYPE_RBSERIAL || alt == 1089 {
		t.Errorf("$PGRMZ with RB-SERIAL in use: type %d %.0f ft", typ, alt)
	}

	// The internal sensor comes back: 10 s of health before it is the source again; until
	// then it does not write the altitude.
	for i := 0; i < 100; i++ {
		bmpAlive(1234)
		step(100 * time.Millisecond)
		rbair("26.8154", "0")
		if src, alt, _, _, _ := state(); src != ATT_SRC_RBSERIAL || alt == 1234 {
			t.Fatalf("BMP healthy %v: source %q %.0f ft; want RB-SERIAL until 10 s", time.Duration(i+1)*100*time.Millisecond, src, alt)
		}
	}
	bmpAlive(1234)
	step(100 * time.Millisecond)
	bmpAlive(1234)
	if src, alt, _, typ, _ := state(); src != ATT_SRC_INTERNAL || typ != BARO_TYPE_BMP280 || alt != 1234 {
		t.Errorf("BMP healthy 10 s: source %q type %d %.0f ft; want INTERNAL", src, typ, alt)
	}
	if up, _ := raised("baro-source"); up {
		t.Error("baro-source still raised with the first source back")
	}
	rbair("20.0", "0")
	if _, alt, _, _, _ := state(); alt != 1234 {
		t.Errorf("RB-SERIAL wrote %.0f ft while INTERNAL is the source", alt)
	}

	// The BMP stops: RB-SERIAL within the second.
	for i := 0; i < 11; i++ {
		step(100 * time.Millisecond)
		rbair("26.8154", "0")
	}
	if src, _, _, typ, _ := state(); src != ATT_SRC_RBSERIAL || typ != BARO_TYPE_RBSERIAL {
		t.Errorf("BMP silent 1.1 s: source %q type %d; want RB-SERIAL", src, typ)
	}

	// RB-SERIAL stops; the EFIS air data is on the bridge: NETWORK after 2 s.
	for i := 0; i < 21; i++ {
		addonsBridge.setFloats(map[string]float32{bridgeKeyAirdataTick: float32(1000 * i), bridgeKeyPressAlt: 1219.2, bridgeKeyBaroVs: -5.08})
		step(100 * time.Millisecond)
	}
	src, alt, vs, typ, at = state()
	if src != ATT_SRC_NETWORK || typ != BARO_TYPE_NETWORK || math.Abs(float64(alt)-4000) > 0.1 || math.Abs(float64(vs)+1000) > 0.1 || !at.Equal(now) {
		t.Errorf("NETWORK: source %q type %d %.1f ft %.1f ft/min at %v; want 4000, -1000 now", src, typ, alt, vs, at)
	}
	if up, _ := raised("baro-source"); !up {
		t.Error("baro-source not raised on NETWORK")
	}

	// The EFIS counter freezes: 3 s later there is no source, and the legacy $PGRMZ
	// writes again once the last value is older than isTempPressValid allows.
	for i := 0; i < 30; i++ {
		step(100 * time.Millisecond)
	}
	if src, _, _, _, _ := state(); src != ATT_SRC_NONE {
		t.Errorf("counter frozen 3 s: source %q; want none", src)
	}
	if up, _ := raised("baro-source"); up {
		t.Error("baro-source raised with no source at all")
	}
	step(15 * time.Second)
	nmea("PGRMZ,1089,f,3")
	if _, alt, _, typ, _ := state(); typ != BARO_TYPE_NMEA || alt != 1089 {
		t.Errorf("$PGRMZ with no backup: type %d %.0f ft; want NMEA 1089", typ, alt)
	}
}

// The internal sensor loop keeps reading, and stamps its health, while a backup is the
// barometer source, but writes none of the situation's barometric fields; with INTERNAL
// (or no source) it writes them, as before. The real tempAndPressureSender on a fake BMP.
//
// A child process (inChild), about 1 s.
// Covers: RB-HLR-ALT-240
func TestPressureSenderYieldsToTheBackup(t *testing.T) {
	if !inChild(t) {
		return
	}
	mySituation.muBaro.Lock()
	activeBaroSource = ATT_SRC_RBSERIAL
	writeBaroLocked(3000, -200, BARO_TYPE_RBSERIAL, stratuxClock.Time)
	mySituation.muBaro.Unlock()
	b := &fakeBaro{}
	b.fly(1200, 0)
	startBaro(b)
	b.wait(t, 5)
	mySituation.muBaro.Lock()
	alt, vs, typ, stamp := mySituation.BaroPressureAltitude, mySituation.BaroVerticalSpeed, mySituation.BaroSourceType, internalBaroTime
	mySituation.muBaro.Unlock()
	if alt != 3000 || vs != -200 || typ != BARO_TYPE_RBSERIAL || stamp.IsZero() {
		t.Errorf("RB-SERIAL in use: %.0f ft %.0f ft/min type %d, BMP health %v; want 3000, -200, RB-SERIAL, stamped", alt, vs, typ, stamp)
	}

	mySituation.muBaro.Lock()
	activeBaroSource = ATT_SRC_INTERNAL
	mySituation.muBaro.Unlock()
	b.wait(t, 3)
	mySituation.muBaro.Lock()
	alt, typ = mySituation.BaroPressureAltitude, mySituation.BaroSourceType
	mySituation.muBaro.Unlock()
	if math.Abs(float64(alt)-1200) > 1 || typ != BARO_TYPE_BMP280 {
		t.Errorf("INTERNAL in use: %.0f ft type %d; want 1200, BMP", alt, typ)
	}
}
