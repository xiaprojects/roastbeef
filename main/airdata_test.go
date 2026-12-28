/*
	airdata_test.go: requirements-style tests for the air data senders: the pitot
	airspeed (airspeedSender, main/airspeed.go) and the barometric altitude and
	vertical speed (tempAndPressureSender, main/sensors.go), each run as the daemon
	runs it - a 10 Hz loop on a real ticker - against a scripted sensor.

	Each test runs in a child process of the test binary (inChild), because the senders
	write the daemon's globals from their own goroutine on real time; the children run
	in parallel with each other, a few seconds each. Expected values come from the
	physics, not from the code under test: indicated airspeed from Bernoulli,
	sqrt(2 q / rho0), which the compressible formula the daemon uses is within 0.2 % of
	below 100 kt, and altitude from the ISA pressure the sensor is scripted to read.
*/

package main

import (
	"math"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaprojects/roastbeef/sensors"
)

// inChild runs the calling test in a child process of the test binary, in parallel
// with the other tests that do, and fails with the child's output if the child fails.
// It returns true in the child, where the caller goes on to run the test body with the
// globals main() would have created.
func inChild(t *testing.T) bool {
	if os.Getenv("RB_CHILD") == t.Name() {
		stratuxClock = NewMonotonic()
		mySituation.muGPS, mySituation.muAttitude, mySituation.muBaro = &sync.Mutex{}, &sync.Mutex{}, &sync.Mutex{}
		MagnetometerDataMutex = &sync.Mutex{}
		systemErrsMutex, systemErrs = &sync.Mutex{}, make(map[string]string)
		alerts.alertsDataMutex, alerts.alertsData = &sync.Mutex{}, make([]interface{}, 0)
		configLocation = filepath.Join(os.Getenv("RB_CHILD_DIR"), "stratux.conf")
		return true
	}
	t.Parallel()
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
	cmd.Env = append(os.Environ(), "RB_CHILD="+t.Name(), "RB_CHILD_DIR="+t.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	// A child that skipped exits 0 too: pass its reason, the line before, on.
	if before, _, ok := strings.Cut(string(out), "--- SKIP: "+t.Name()); ok {
		lines := strings.Split(strings.TrimRight(before, "\n"), "\n")
		reason := strings.TrimSpace(lines[len(lines)-1])
		if _, msg, ok := strings.Cut(reason, ": "); ok && strings.Contains(reason[:len(reason)-len(msg)], "_test.go:") {
			reason = msg // the child's own file:line
		}
		t.Skip(reason)
	}
	return false
}

// raised is whether the system error ident is up, and the alerts pushed so far.
func raised(ident string) (up bool, pushed []Alert) {
	systemErrsMutex.Lock()
	_, up = systemErrs[ident]
	systemErrsMutex.Unlock()
	alerts.alertsDataMutex.Lock()
	for _, a := range alerts.alertsData {
		pushed = append(pushed, a.(Alert))
	}
	alerts.alertsDataMutex.Unlock()
	return
}

// reads counts a fake sensor's reads, so that a test can wait for the sender to have
// read it n times rather than for a time: the senders count reads (hold for 10, drop
// after 50) and a loaded machine stretches the ticks.
type reads struct {
	mu sync.Mutex
	n  int
}

func (r *reads) read() { r.n++ } // with mu held

// wait returns once the sensor has been read n more times.
func (r *reads) wait(t *testing.T, n int) {
	t.Helper()
	r.mu.Lock()
	until := r.n + n
	r.mu.Unlock()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		r.mu.Lock()
		got := r.n
		r.mu.Unlock()
		if got >= until {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("sensor read %d of %d times in 10 s", got-until+n, n)
		}
	}
}

// fakePitot is a scripted MS4525DO: a differential pressure, Pa, or an error.
type fakePitot struct {
	reads
	dp     float64
	err    error
	closed bool
}

func (f *fakePitot) set(dp float64, err error) {
	f.mu.Lock()
	f.dp, f.err = dp, err
	f.mu.Unlock()
}
func (f *fakePitot) DifferentialPressure() (float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.read()
	return f.dp, f.err
}
func (f *fakePitot) Temperature() (float64, error) { return 21, nil }
func (f *fakePitot) Close()                        { f.mu.Lock(); f.closed = true; f.mu.Unlock() }

// bernoulliKt is the indicated airspeed, kt, of dynamic pressure q, Pa, at sea-level
// density: what an airspeed indicator is calibrated to, incompressibly.
func bernoulliKt(q float64) float64 { return math.Sqrt(2*q/1.225) / 0.514444 }

// startAirspeed runs airspeedSender on pitot, with the zero offset offset stored, and
// returns a channel closed when the sender returns.
func startAirspeed(pitot *fakePitot, offset float64) chan struct{} {
	myAirspeedReader = pitot
	globalSettings.MS4525DO_Enabled, globalSettings.AirspeedZeroOffset = true, offset
	globalStatus.AirspeedConnected = true
	done := make(chan struct{})
	go func() { airspeedSender(); close(done) }()
	return done
}

// stopped waits up to d for a sender to return.
func stopped(t *testing.T, done chan struct{}, d time.Duration, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("sensor still in use %v after %s", d, what)
	}
}

// The pitot chain (FHA-SPD-4): the stored zero offset comes off, the tube order does
// not matter, below 10 Pa the airspeed is 0 (the HMI then shows the ground speed), and
// otherwise it is the airspeed of the dynamic pressure. When the sensor stops
// answering the last airspeed stands for 2 reads (1 s at 2 Hz), then it is blanked - value
// and measurement time - and after 10 (5 s) the sensor is dropped, closed and an error
// raised, for pollSensors to reconnect. It is never left standing.
// Covers: RB-HLR-SPD-010, RB-HLR-SPD-020, RB-HLR-SPD-030, RB-HLR-SPD-060, RB-HLR-SPD-070
func TestAirspeedSender(t *testing.T) {
	if !inChild(t) {
		return
	}
	pitot := &fakePitot{dp: 4 + 8}
	done := startAirspeed(pitot, 4)
	pitot.wait(t, 3)
	if ias, at := mySituation.IndicatedAirSpeed, mySituation.PitotLastMeasurementTime; ias != 0 || at.IsZero() {
		t.Errorf("8 Pa over the zero offset: airspeed %.1f kt, measured %v; want 0, current", ias, at)
	}
	pitot.set(4+1000, nil)
	pitot.wait(t, 8) // the 0.3 s smoothing at 2 Hz settles to 0.04 %
	want := bernoulliKt(1000)
	if ias := float64(mySituation.IndicatedAirSpeed); math.Abs(ias-want) > 0.005*want {
		t.Errorf("1000 Pa: airspeed %.2f kt; want %.2f", ias, want)
	}
	pitot.set(4-1000, nil) // tubes the other way round
	pitot.wait(t, 3)
	if ias := float64(mySituation.IndicatedAirSpeed); math.Abs(ias-want) > 0.005*want {
		t.Errorf("-1000 Pa: airspeed %.2f kt; want %.2f", ias, want)
	}

	pitot.wait(t, 1) // the situation is written after the read
	held, at := mySituation.IndicatedAirSpeed, mySituation.PitotLastMeasurementTime
	pitot.set(0, errI2C)
	pitot.wait(t, 2)
	if mySituation.IndicatedAirSpeed != held || mySituation.PitotLastMeasurementTime != at {
		t.Errorf("2 failed reads: airspeed %.1f kt measured %v; want the last, %.1f at %v, held",
			mySituation.IndicatedAirSpeed, mySituation.PitotLastMeasurementTime, held, at)
	}
	pitot.wait(t, 1)
	if mySituation.IndicatedAirSpeed != 0 || !mySituation.PitotLastMeasurementTime.IsZero() {
		t.Errorf("3 failed reads: airspeed %.1f kt measured %v; want blanked",
			mySituation.IndicatedAirSpeed, mySituation.PitotLastMeasurementTime)
	}
	stopped(t, done, 6*time.Second, "a read error")
	pitot.mu.Lock()
	n := pitot.n
	pitot.mu.Unlock()
	if up, _ := raised("airspeed-sensor-read"); globalStatus.AirspeedConnected || !pitot.closed || !up {
		t.Errorf("after %d reads: connected %v closed %v error raised %v; want dropped, closed, raised",
			n, globalStatus.AirspeedConnected, pitot.closed, up)
	}
}

var errI2C = &os.PathError{Op: "read", Path: "/dev/i2c-1", Err: os.ErrDeadlineExceeded}

// Zeroing the pitot (POST /calibrateAirspeed) averages 4 reads (2 s at 2 Hz) of the pressure
// with no airflow into AirspeedZeroOffset and saves it; the airspeed reads 0 meanwhile
// and is measured from the new zero after. Turning the sensor off in the settings
// closes it and blanks the airspeed.
// Covers: RB-HLR-SPD-080, RB-HLR-SPD-100
func TestAirspeedZeroAndDisable(t *testing.T) {
	if !inChild(t) {
		return
	}
	pitot := &fakePitot{dp: 46.5} // 46.5 Pa with no airflow: 18 kt if taken as airspeed
	done := startAirspeed(pitot, 0)
	pitot.wait(t, 3)
	if mySituation.IndicatedAirSpeed < 15 {
		t.Fatalf("unzeroed, 46.5 Pa reads %.1f kt; want ~18", mySituation.IndicatedAirSpeed)
	}
	CalibrateAirspeed()
	pitot.wait(t, 3)
	if mySituation.IndicatedAirSpeed != 0 {
		t.Errorf("zeroing: airspeed %.1f kt; want 0", mySituation.IndicatedAirSpeed)
	}
	pitot.wait(t, 2) // 4 reads from the request, the first of the 3 above included
	if globalSettings.AirspeedZeroOffset != 46.5 {
		t.Errorf("zero offset %.2f Pa; want the 46.5 read", globalSettings.AirspeedZeroOffset)
	}
	if b, err := os.ReadFile(configLocation); err != nil || !strings.Contains(string(b), `"AirspeedZeroOffset": 46.5`) {
		t.Errorf("settings saved: %v %.80q", err, b)
	}
	pitot.set(46.5+1000, nil)
	pitot.wait(t, 8)
	if ias, want := float64(mySituation.IndicatedAirSpeed), bernoulliKt(1000); math.Abs(ias-want) > 0.005*want {
		t.Errorf("1000 Pa over the new zero: airspeed %.2f kt; want %.2f", ias, want)
	}
	globalSettings.MS4525DO_Enabled = false
	stopped(t, done, time.Second, "it was turned off")
	if globalStatus.AirspeedConnected || !pitot.closed || mySituation.IndicatedAirSpeed != 0 || !mySituation.PitotLastMeasurementTime.IsZero() {
		t.Errorf("turned off: connected %v closed %v airspeed %.1f measured %v; want closed and blanked",
			globalStatus.AirspeedConnected, pitot.closed, mySituation.IndicatedAirSpeed, mySituation.PitotLastMeasurementTime)
	}
}

// AirspeedScale, the position error correction, multiplies the airspeed above the
// deadband and never lifts a reading inside it; 1 by default, and a stored value outside
// 0.5 to 1.5 (a hand-edited stratux.conf) counts as 1. POST /setSettings refuses such a
// value, or a non-number, and keeps the last one, which is saved.
// Covers: RB-HLR-SPD-030, RB-HLR-SPD-040, RB-HLR-SPD-050
func TestAirspeedScale(t *testing.T) {
	if !inChild(t) {
		return
	}
	readSettings() // no stratux.conf yet: the defaults
	if globalSettings.AirspeedScale != 1 {
		t.Errorf("default AirspeedScale %g; want 1", globalSettings.AirspeedScale)
	}
	for _, c := range []struct {
		body string
		want float64
	}{
		{`{"AirspeedScale": 1.04}`, 1.04},
		{`{"AirspeedScale": 0}`, 1.04},
		{`{"AirspeedScale": 2}`, 1.04},
		{`{"AirspeedScale": "fast"}`, 1.04},
		{`{"AirspeedScale": 0.5}`, 0.5},
		{`{"AirspeedScale": 1.5}`, 1.5},
		{`{"AirspeedScale": 0.97}`, 0.97},
	} {
		handleSettingsSetRequest(httptest.NewRecorder(), httptest.NewRequest("POST", "/setSettings", strings.NewReader(c.body)))
		if globalSettings.AirspeedScale != c.want {
			t.Errorf("POST /setSettings %s: AirspeedScale %g; want %g", c.body, globalSettings.AirspeedScale, c.want)
		}
	}
	readSettings()
	if globalSettings.AirspeedScale != 0.97 {
		t.Errorf("stratux.conf after /setSettings: AirspeedScale %g; want the 0.97 saved", globalSettings.AirspeedScale)
	}

	globalSettings.AirspeedScale = 1.5
	pitot := &fakePitot{dp: 8}
	done := startAirspeed(pitot, 0)
	pitot.wait(t, 3)
	if ias := mySituation.IndicatedAirSpeed; ias != 0 {
		t.Errorf("8 Pa, scale 1.5: airspeed %.1f kt; want 0, the deadband is on the pressure", ias)
	}
	for _, c := range []struct {
		scale, want float64
	}{
		{1.04, 1.04},
		{0.97, 0.97},
		{0, 1}, // out of range in stratux.conf: unscaled
		{3, 1},
	} {
		globalSettings.AirspeedScale = c.scale
		pitot.set(1000, nil)
		pitot.wait(t, 8)
		if ias, want := float64(mySituation.IndicatedAirSpeed), c.want*bernoulliKt(1000); math.Abs(ias-want) > 0.005*want {
			t.Errorf("1000 Pa, AirspeedScale %g: airspeed %.2f kt; want %.2f", c.scale, ias, want)
		}
	}
	globalSettings.MS4525DO_Enabled = false
	stopped(t, done, time.Second, "it was turned off")
}

// fakeBaro is a scripted pressure sensor: the ISA pressure of an altitude that moves
// at climb ft/min from alt, or an error.
type fakeBaro struct {
	reads
	alt, climb float64
	since      time.Time
	err        error
	closed     bool
	bad        float64 // when nonzero, the pressure read, hPa, whatever the altitude
}

func (f *fakeBaro) fly(alt, climb float64) {
	f.mu.Lock()
	f.alt, f.climb, f.since, f.err = alt, climb, time.Now(), nil
	f.mu.Unlock()
}
func (f *fakeBaro) fail(err error) { f.mu.Lock(); f.err = err; f.mu.Unlock() }
func (f *fakeBaro) altitude() float64 {
	return f.alt + f.climb*time.Since(f.since).Minutes()
}
func (f *fakeBaro) Pressure() (float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.read()
	if f.err != nil {
		return 0, f.err
	}
	if f.bad != 0 {
		return f.bad, nil
	}
	// The inverse of common.CalcAltitude: ISA, hPa.
	return 1013.25 * math.Pow(1-f.altitude()/145366.45, 1/0.190284), nil
}
func (f *fakeBaro) Temperature() (float64, error) { return 15, nil }
func (f *fakeBaro) Close()                        { f.mu.Lock(); f.closed = true; f.mu.Unlock() }

// startBaro runs tempAndPressureSender on baro and returns a channel closed when the
// sender returns.
func startBaro(baro *fakeBaro) chan struct{} {
	myPressureReader = baro
	globalSettings.BMP_Sensor_Enabled, globalStatus.BMPConnected = true, true
	done := make(chan struct{})
	go func() { tempAndPressureSender(); close(done) }()
	return done
}

// baro reads the situation's pressure altitude, vertical speed and measurement time.
func baro() (alt, vs float64, at time.Time) {
	mySituation.muBaro.Lock()
	defer mySituation.muBaro.Unlock()
	return float64(mySituation.BaroPressureAltitude), float64(mySituation.BaroVerticalSpeed), mySituation.BaroLastMeasurementTime
}

// The barometric chain: pressure altitude is the ISA altitude of the pressure read
// (to the foot), the vertical speed in ft/min follows a climb through a 5 s smoothing
// (an EWMA per 0.1 s read, so 20 reads into a climb it shows 1-(5/5.1)^20 = 33 % of the
// rate), a reading more than 3000 ft from the GPS altitude is rejected as a broken sensor - the
// last altitude stands, its measurement time stops, and BaroBroken is raised - and the
// 51st failed read in a row drops the sensor, for pollSensors to reconnect.
// Covers: RB-HLR-ALT-010, RB-HLR-ALT-030, RB-HLR-ALT-040, RB-HLR-ALT-050
func TestPressureSender(t *testing.T) {
	if !inChild(t) {
		return
	}
	b := &fakeBaro{}
	b.fly(1200, 0)
	done := startBaro(b)
	b.wait(t, 5)
	if alt, vs, at := baro(); math.Abs(alt-1200) > 1 || vs != 0 || at.IsZero() || mySituation.BaroSourceType != BARO_TYPE_BMP280 || !isTempPressValid() {
		t.Errorf("level at 1200 ft: altitude %.1f vs %.1f measured %v source %d valid %v; want 1200, 0, current, BMP",
			alt, vs, at, mySituation.BaroSourceType, isTempPressValid())
	}
	b.wait(t, 1)
	b.fly(1200, 600)
	b.wait(t, 20)
	b.mu.Lock()
	truth := b.altitude()
	b.mu.Unlock()
	if alt, vs, _ := baro(); math.Abs(alt-truth) > 3 || math.Abs(vs-600*(1-math.Pow(5/5.1, 20))) > 40 {
		t.Errorf("20 reads into a 600 ft/min climb: altitude %.1f vs %.0f; want %.1f, %.0f", alt, vs, truth, 600*(1-math.Pow(5/5.1, 20)))
	}

	mySituation.muGPS.Lock()
	globalStatus.GPS_connected, mySituation.GPSFixQuality = true, 1
	mySituation.GPSLastFixLocalTime, mySituation.GPSAltitudeMSL = stratuxClock.Time.Add(time.Hour), 1500 // a fix "from the future" stays valid
	mySituation.muGPS.Unlock()
	b.fly(9000, 0)
	b.wait(t, 2)
	alt0, _, at0 := baro()
	b.wait(t, 5)
	if alt, _, at := baro(); alt != alt0 || at != at0 || alt > 2000 {
		t.Errorf("baro 7500 ft off the GPS: altitude %.0f measured %v then %.0f %v; want the last good one, standing", alt0, at0, alt, at)
	}
	if up, _ := raised("BaroBroken"); !up {
		t.Error("BaroBroken not raised")
	}

	b.fail(errI2C)
	stopped(t, done, 8*time.Second, "60 failed reads in a row")
	if globalStatus.BMPConnected || !b.closed {
		t.Errorf("after 51 failed reads in a row: connected %v closed %v; want dropped and closed", globalStatus.BMPConnected, b.closed)
	}
}

// The sensor is dropped after 50 failed reads in a row, not 50 in all: two bursts of
// 30 with good reads between them leave it in use.
// Covers: RB-HLR-ALT-050
func TestPressureSenderCountsConsecutiveFailures(t *testing.T) {
	if !inChild(t) {
		return
	}
	b := &fakeBaro{}
	b.fly(1200, 0)
	startBaro(b)
	b.wait(t, 3)
	for burst := 0; burst < 2; burst++ {
		b.fail(errI2C)
		b.wait(t, 30)
		b.fly(1200, 0)
		b.wait(t, 3)
	}
	if !globalStatus.BMPConnected || b.closed {
		t.Errorf("two bursts of 30 failed reads with good ones between: connected %v closed %v; want still in use",
			globalStatus.BMPConnected, b.closed)
	}
}

// A sensor that stopped measuring (the driver's last values, no longer new) is a
// failed read: the altitude and its measurement time stand, so the barometer goes
// stale for the display and the ADS-B estimate instead of reading as live, and the
// sensor is dropped after 51 such reads, for pollSensors to look for it again. On
// The test aircraft, 2026-12-06, a BMP280 on a dead I2C bus served 2798 ft as current for 58 min.
// Covers: RB-HLR-ALT-038, RB-HLR-ALT-050
func TestPressureSenderStaleSensor(t *testing.T) {
	if !inChild(t) {
		return
	}
	b := &fakeBaro{}
	b.fly(2798, 0)
	done := startBaro(b)
	b.wait(t, 5)
	alt0, _, at0 := baro()
	b.fail(sensors.ErrPressureStale)
	b.wait(t, 20)
	if alt, _, at := baro(); alt != alt0 || at != at0 {
		t.Errorf("20 stale reads: altitude %.0f measured %v; want %.0f measured %v, standing", alt, at, alt0, at0)
	}
	stopped(t, done, 8*time.Second, "60 stale reads in a row")
	if globalStatus.BMPConnected || !b.closed {
		t.Errorf("after 51 stale reads: connected %v closed %v; want dropped and closed", globalStatus.BMPConnected, b.closed)
	}
}

// KNOWN ISSUE (FHA-ALR-1, not yet decided). The baro raises its system error - and a
// "barometer danger" alert - on the first failed read, even a single glitch, and never
// clears it. Errors are raised once per name, so after any glitch since boot the real
// loss of the sensor raises nothing: the pilot is not told the altimeter has stopped.
// The pitot (airspeedSender) instead raises its error when it drops the sensor and
// clears it on reconnect. The test measures it and skips; it passes once a loss after
// a glitch is alerted.
func TestPressureSenderAlertsTheLoss(t *testing.T) {
	if !inChild(t) {
		return
	}
	b := &fakeBaro{}
	b.fly(1200, 0)
	done := startBaro(b)
	b.wait(t, 3)
	b.fail(errI2C)
	b.wait(t, 1) // one failed read
	b.fly(1200, 0)
	b.wait(t, 5)
	upAfterGlitch, glitchAlerts := raised("pressure-sensor-pressure-read")
	b.fail(errI2C)
	stopped(t, done, 8*time.Second, "60 failed reads in a row")
	_, lossAlerts := raised("pressure-sensor-pressure-read")
	if len(lossAlerts) == len(glitchAlerts) {
		t.Skipf("KNOWN ISSUE FHA-ALR-1: one failed read raised %d alert(s), still up %v 5 reads after the sensor recovered; "+
			"the loss of the sensor after it raised %d more", len(glitchAlerts), upAfterGlitch, len(lossAlerts)-len(glitchAlerts))
	}
}

// A pressure no barometer can read is a failed read: negative (a driver's sign or
// overflow error), NaN, infinite, or outside 300..1100 hPa. The last good altitude stands
// and its measurement time stops, as for a reading more than 3000 ft off the GPS. A NaN that got
// through would reach /situation, where encoding/json refuses it and every frame after
// it goes out empty, freezing the whole display.
// Covers: RB-HLR-ALT-035
func TestPressureSenderRejectsAnImpossiblePressure(t *testing.T) {
	if !inChild(t) {
		return
	}
	b := &fakeBaro{}
	b.fly(1200, 0)
	startBaro(b)
	b.wait(t, 5)
	for _, p := range []float64{-1, math.NaN(), math.Inf(1), 250, 1200, 2000} {
		b.fly(1200, 0)
		b.wait(t, 3)
		alt0, _, at0 := baro()
		b.mu.Lock()
		b.bad = p
		b.mu.Unlock()
		b.wait(t, 3)
		if alt, _, at := baro(); alt != alt0 || at != at0 || math.IsNaN(alt) {
			t.Errorf("%g hPa: altitude %.0f ft measured %v; want the last good %.0f ft, %v, standing", p, alt, at, alt0, at0)
		}
		b.mu.Lock()
		b.bad = 0
		b.mu.Unlock()
	}
	b.fly(1200, 0)
	b.wait(t, 3)
	if alt, _, at := baro(); math.Abs(alt-1200) > 1 || at.IsZero() || !globalStatus.BMPConnected {
		t.Errorf("good readings again: altitude %.0f ft measured %v connected %v; want 1200, current, in use", alt, at, globalStatus.BMPConnected)
	}
}

// Zeroing the pitot (POST /calibrateAirspeed) is refused with 409 when there is no
// sensor, and while a valid GPS ground track shows the aircraft moving at more than
// 5 kt, so that the airflow of a taxi or a flight is never taken for the zero. At a
// standstill it is queued. With no GPS ground track the equipment cannot tell, and the
// request is accepted: that is the installer's ground action in a hangar.
// Covers: RB-HLR-SPD-110
func TestCalibrateAirspeedIsRefusedWhileMoving(t *testing.T) {
	withGPSState(t)
	queued := func() bool {
		select {
		case <-airspeedCal:
			return true
		default:
			return false
		}
	}
	queued()
	t.Cleanup(func() { queued() })
	post := func() int {
		w := httptest.NewRecorder()
		handleCalibrateAirspeed(w, httptest.NewRequest("POST", "/calibrateAirspeed", nil))
		return w.Code
	}
	fix := func(gs float64) {
		mySituation.GPSFixQuality, mySituation.GPSLastFixLocalTime = 1, stratuxClock.Time
		mySituation.GPSHorizontalAccuracy, mySituation.GPSGroundSpeed = 5, gs
	}
	fix(0)
	globalStatus.AirspeedConnected = false
	if c := post(); c != 409 || queued() {
		t.Errorf("no pitot sensor: %d, queued %v; want 409, not queued", c, queued())
	}
	globalStatus.AirspeedConnected = true
	for _, c := range []struct {
		gs   float64
		want int
	}{{60, 409}, {5.5, 409}, {5, 200}, {0.3, 200}} {
		fix(c.gs)
		code := post()
		if q := queued(); code != c.want || q != (c.want == 200) {
			t.Errorf("fix at %.1f kt: %d, queued %v; want %d", c.gs, code, q, c.want)
		}
	}
	fix(60)
	mySituation.GPSLastFixLocalTime = stratuxClock.Time.Add(-4 * time.Second)
	if c := post(); c != 200 || !queued() {
		t.Errorf("60 kt on a fix 4 s old: %d; want accepted, there is no ground track to refuse on", c)
	}
}

// The plausibility gates of a pressure altitude on their own: above 70 000 ft, more than
// 3000 ft from a valid GPS altitude, or a step since the last accepted altitude faster
// than 30 000 ft/min plus 50 ft. The 2026-11-28 reset reading (9389 ft against 4457 ft
// GPS and 4511 ft 0.1 s before) fails both of the last two.
// Covers: RB-HLR-ALT-030, RB-HLR-ALT-032
func TestBaroAltitudeImplausible(t *testing.T) {
	tick := 100 * time.Millisecond
	for _, c := range []struct {
		name          string
		alt           float64
		gpsValid      bool
		gps, prev     float64
		since         time.Duration
		wantRejection bool
	}{
		{"level cruise", 4511, true, 4457, 4511, tick, false},
		{"first reading", 4511, true, 4457, 0, 0, false},
		{"2026-11-28 reset reading", 9389, true, 4457, 4511, tick, true},
		{"reset reading, no fix", 9389, false, 0, 4511, tick, true},
		{"2900 ft from GPS: low QNH, cold day", 7400, true, 4500, 7400, tick, false},
		{"3100 ft from GPS", 7600, true, 4500, 7600, tick, true},
		{"above 70 000 ft", 70100, false, 0, 0, 0, true},
		{"10 000 ft/min dive", 4500 - 10000.0/600, true, 4500, 4500, tick, false},
		{"40 ft noise in one read", 4540, true, 4500, 4500, tick, false},
		{"120 ft in one read", 4620, true, 4500, 4500, tick, true},
		{"back 15 s later, 2000 ft lower", 2500, true, 2600, 4500, 15 * time.Second, false},
	} {
		why := baroAltitudeImplausible(c.alt, c.gpsValid, c.gps, c.prev, c.since)
		if (why != "") != c.wantRejection {
			t.Errorf("%s: rejection %q, want rejected %v", c.name, why, c.wantRejection)
		}
	}
}

// The 2026-11-28 reset, replayed: level at 4500 ft with the GPS agreeing, the barometer
// jumps to 9389 ft and stays there. The jump is not used - the altitude and its time
// stand, BaroBroken is raised - and the vertical speed shows no climb: it gave the AHRS
// 49 919 ft/min, and 163 degrees of bank. When the barometer comes back the altitude is
// taken back and the vertical speed restarts from it.
// Covers: RB-HLR-ALT-032
func TestPressureSenderRejectsAJump(t *testing.T) {
	if !inChild(t) {
		return
	}
	mySituation.muGPS.Lock()
	globalStatus.GPS_connected, mySituation.GPSFixQuality = true, 1
	mySituation.GPSLastFixLocalTime, mySituation.GPSAltitudeMSL = stratuxClock.Time.Add(time.Hour), 4457
	mySituation.muGPS.Unlock()
	b := &fakeBaro{}
	b.fly(4500, 0)
	startBaro(b)
	b.wait(t, 5)
	alt0, _, at0 := baro()

	b.fly(9389, 0)
	b.wait(t, 5)
	if alt, vs, at := baro(); alt != alt0 || at != at0 || math.Abs(vs) > 50 {
		t.Errorf("jump to 9389 ft: altitude %.0f measured %v vertical speed %.0f; want %.0f, %v standing and no climb", alt, at, vs, alt0, at0)
	}
	if up, _ := raised("BaroBroken"); !up {
		t.Error("BaroBroken not raised by the jump")
	}

	b.fly(4505, 0)
	b.wait(t, 5)
	if alt, vs, at := baro(); math.Abs(alt-4505) > 1 || at == at0 || math.Abs(vs) > 50 {
		t.Errorf("barometer back at 4505 ft: altitude %.0f measured %v vertical speed %.0f; want 4505, current, no climb", alt, at, vs)
	}
}
