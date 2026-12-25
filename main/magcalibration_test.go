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

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/common"
)

// fullEnvelope is a finished calibration: hard iron 10, -5, 3 uT, a 47 uT field.
var fullEnvelope = MagnetometerData{MagMinX: -37, MagMaxX: 57, MagMinY: -52, MagMaxY: 42, MagMinZ: -44, MagMaxZ: 50}

// What may be stored: a sensor turned every way, also with axes of unequal gain. Not
// one that was not turned, turned flat, or banked 30 deg only.
// Covers: RB-HLR-HDG-100
func TestMagSweepProblem(t *testing.T) {
	// swept is the envelope of a sensor turned through every heading at banks and
	// pitches up to tilt degrees, dip 59.
	swept := func(tilt float64) MagnetometerData {
		p := MagnetometerData{MagMinX: 1e9, MagMinY: 1e9, MagMinZ: 1e9, MagMaxX: -1e9, MagMaxY: -1e9, MagMaxZ: -1e9}
		for h := 0.0; h < 360; h += 5 {
			for _, a := range [][2]float64{{0, 0}, {tilt, 0}, {-tilt, 0}, {0, tilt}, {0, -tilt}} {
				b := bodyField(h, a[0], a[1])
				p.MagMinX, p.MagMaxX = math.Min(p.MagMinX, b[0]), math.Max(p.MagMaxX, b[0])
				p.MagMinY, p.MagMaxY = math.Min(p.MagMinY, b[1]), math.Max(p.MagMaxY, b[1])
				p.MagMinZ, p.MagMaxZ = math.Min(p.MagMinZ, b[2]), math.Max(p.MagMaxZ, b[2])
			}
		}
		return p
	}
	unequal := fullEnvelope
	unequal.MagMinZ, unequal.MagMaxZ = -20, 27 // half the gain of the others
	still := MagnetometerData{MagMinX: 23.7, MagMaxX: 24.3, MagMinY: -0.3, MagMaxY: 0.3, MagMinZ: 39.7, MagMaxZ: 40.3}
	for _, c := range []struct {
		name string
		p    MagnetometerData
		want string // part of the reason, "" to be stored
	}{
		{"turned every way", fullEnvelope, ""},
		{"axes of unequal gain", unequal, ""},
		{"tilted 80 deg", swept(80), ""},
		{"nothing collected", MagnetometerData{}, "nothing collected"},
		{"not turned", still, "hardly moved"},
		{"turned flat", swept(1), "axis Z"},
		{"banked 30 deg", swept(30), "axis Z"},
	} {
		if got := c.p.sweepProblem(); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q; want %q", c.name, got, c.want)
		}
	}
}

// Settings of an older release: Calibrating with an envelope was AUTOCAL ON, without one
// the default of a new unit. A finished calibration is taken as it is.
// Covers: RB-HLR-HDG-090, RB-HLR-HDG-100
func TestMagCalibrationAtStart(t *testing.T) {
	old := fullEnvelope
	old.Calibrating = true
	if p := magCalibrationAtStart(old); !p.calibrated() || !p.AutoCal {
		t.Errorf("AUTOCAL ON of an older release: %+v; want calibrated, AutoCal", p)
	}
	fresh := MagnetometerData{MagMaxX: -99999, MagMaxY: -99999, MagMaxZ: -99999, MagMinX: 99999, MagMinY: 99999, MagMinZ: 99999, Calibrating: true}
	if p := magCalibrationAtStart(fresh); p.calibrated() || p.Calibrating || p.AutoCal {
		t.Errorf("a new unit: %+v; want no calibration and none in progress", p)
	}
	if p := magCalibrationAtStart(fullEnvelope); p != fullEnvelope {
		t.Errorf("a finished calibration changed at start: %+v", p)
	}
}

// withMagCalibration gives the test a live and stored calibration and a settings file.
func withMagCalibration(t *testing.T, p MagnetometerData) {
	set, sit, mu, att, loc := globalSettings, mySituation, MagnetometerDataMutex, mySituation.muAttitude, configLocation
	prev, hdg, hdgTime, clock := magCalPrevious, internalMagHeading, internalMagHeadingTime, stratuxClock
	t.Cleanup(func() {
		globalSettings, mySituation, MagnetometerDataMutex, configLocation = set, sit, mu, loc
		mySituation.muAttitude = att
		magCalPrevious, internalMagHeading, internalMagHeadingTime, stratuxClock = prev, hdg, hdgTime, clock
	})
	MagnetometerDataMutex, mySituation.muAttitude = &sync.Mutex{}, &sync.Mutex{}
	stratuxClock = NewMonotonic() // stamps the calibration
	configLocation = t.TempDir() + "/stratux.conf"
	globalSettings.MagCalibration, mySituation.Magnetometer = p, p
	globalSettings.MagCalibrated = CalibrationRecord{}
}

func magRequest(action string) (int, string) {
	w := httptest.NewRecorder()
	handleMagnetometerCalibrate(w, httptest.NewRequest("POST", "/magnetometer/calibrate", strings.NewReader(`{"Action":"`+action+`"}`)))
	return w.Code, w.Body.String()
}

// CALIBRATE with AUTOCAL on starts from nothing, with AUTOCAL off, and leaves the stored
// calibration alone; a bad sweep is refused with the reason and goes on collecting; a good
// one replaces the stored one, in the settings file too; CANCEL brings the old one back.
// Covers: RB-HLR-HDG-090, RB-HLR-HDG-100
func TestMagCalibrationActions(t *testing.T) {
	old := fullEnvelope
	old.AutoCal, old.Offset = true, 7
	withMagCalibration(t, old)
	live := &mySituation.Magnetometer
	internalMagHeading, internalMagHeadingTime = 90, time.Unix(1, 0)

	for _, a := range []string{"store", "cancel"} {
		if code, _ := magRequest(a); code != 409 || *live != old {
			t.Errorf("%s with none in progress: %d, %+v; want 409 and no change", a, code, *live)
		}
	}
	if code, _ := magRequest("start"); code != 200 || !live.Calibrating || live.AutoCal || live.hasEnvelope() || live.Offset != 7 {
		t.Errorf("start: %d, %+v; want collecting, empty, AUTOCAL off, the offset kept", code, *live)
	}
	if globalSettings.MagCalibration != old {
		t.Errorf("start changed the stored calibration: %+v", globalSettings.MagCalibration)
	}
	if internalMagHeading != ahrs.Invalid {
		t.Errorf("heading %v right after start; want none", internalMagHeading)
	}
	if code, _ := magRequest("autocal-on"); code != 409 || live.AutoCal {
		t.Errorf("AUTOCAL while collecting: %d; want 409", code)
	}
	live.MagMinX, live.MagMaxX, live.MagMinY, live.MagMaxY, live.MagMinZ, live.MagMaxZ = -25, 25, -25, 25, 39, 41
	if code, why := magRequest("store"); code != 409 || !strings.Contains(why, "axis Z") || !live.Calibrating || globalSettings.MagCalibration != old {
		t.Errorf("store after a flat turn: %d %q, collecting %v; want 409 with the axis, still collecting, nothing stored", code, why, live.Calibrating)
	}
	live.X = 12
	if code, _ := magRequest("start"); code != 200 || live.hasEnvelope() { // again, from nothing
		t.Errorf("start again: %d %+v", code, *live)
	}
	// The offset of the CONFIG panel, sent with the live envelope: it is stored, the
	// half-collected envelope is not.
	half := *live
	half.MagMinX, half.MagMaxX, half.MagMinY, half.MagMaxY, half.MagMinZ, half.MagMaxZ, half.Offset = 1, 2, 1, 2, 1, 2, 9
	body, _ := json.Marshal(half)
	handleMagnetometerPut(httptest.NewRecorder(), httptest.NewRequest("PUT", "/magnetometer", strings.NewReader(string(body))))
	old.Offset = 9
	if globalSettings.MagCalibration != old {
		t.Errorf("offset stored while collecting: %+v; want %+v", globalSettings.MagCalibration, old)
	}
	if code, _ := magRequest("cancel"); code != 200 || !live.calibrated() || !live.AutoCal || live.MagMaxX != 57 || live.X != 12 || live.Offset != 9 {
		t.Errorf("cancel: %d, %+v; want the calibration before the first start", code, *live)
	}

	magRequest("start")
	live.MagMinX, live.MagMaxX, live.MagMinY, live.MagMaxY, live.MagMinZ, live.MagMaxZ = -45, 45, -46, 46, -44, 48
	if code, why := magRequest("store"); code != 200 || !live.calibrated() || live.AutoCal {
		t.Errorf("store after a full sweep: %d %q %+v", code, why, *live)
	}
	var file settings
	if b, err := os.ReadFile(configLocation); err != nil || json.Unmarshal(b, &file) != nil {
		t.Fatalf("settings file: %v", err)
	}
	if c := file.MagCalibration; c.MagMaxX != 45 || c.Calibrating || c.Offset != 9 || file.MagCalibrated.Time.IsZero() {
		t.Errorf("settings file: %+v, stamped %v; want the new calibration", c, file.MagCalibrated.Time)
	}
	if code, _ := magRequest("autocal-on"); code != 200 || !live.AutoCal || !live.calibrated() || !globalSettings.MagCalibration.AutoCal {
		t.Errorf("AUTOCAL on a calibration: %d %+v", code, *live)
	}

	handleMagnetometerDelete(httptest.NewRecorder(), nil)
	if live.hasEnvelope() || live.Calibrating || live.AutoCal {
		t.Errorf("RESET: %+v; want no calibration, none in progress", *live)
	}
	if code, _ := magRequest("autocal-on"); code != 409 {
		t.Errorf("AUTOCAL with no calibration: %d; want 409", code)
	}
	if code, _ := magRequest("bogus"); code != 400 {
		t.Errorf("unknown action: %d; want 400", code)
	}
}

// The attitude loop on a fake IMU with a good magnetometer: no heading while there is no
// calibration, also with a source selected; none while one is being collected; the right
// one once stored. The attitude does not care, and the magnetometer is not called failed.
//
// As TestAttitudeLoop, in a child process (inChild), about 6 s.
// Covers: RB-HLR-HDG-090
func TestNoMagneticHeadingWithoutACalibration(t *testing.T) {
	if !inChild(t) {
		return
	}
	netMutex, avoidLoopBackMutex, avoidLoopBackMap = &sync.Mutex{}, &sync.Mutex{}, make(map[string]time.Time)
	clientConnections = map[string]connection{}
	globalSettings = settings{IMU_Sensor_Enabled: true, AHRSEngine: "simple", IMUMapping: [2]int{-1, 0}}
	globalSettings.SensorQuaternion = levelCage(t, axisMount(-1, -2))
	globalSettings.MagSensorQuaternion = makeMagOrientationQuaternion()
	globalSettings.D = [3]float64{2, -1.5, 1}
	globalSettings.C = accelCorrect([3]float64{0, 0, 1})
	mySituation.Magnetometer.CalibrationReset()
	mySituation.Magnetometer.X = 8000 // left by the units of an older driver
	imu := &loopIMU{f: fakeIMU{g: globalSettings.D, a: [3]float64{0, 0, 1}, m: [3]float64{20, -15, 40}}}
	myIMUReader = imu
	globalStatus.IMUConnected = true
	go attitudeSourceManager()
	go sensorAttitudeSender()

	state := func() (hdg, roll float64, body bool, m MagnetometerData) {
		mySituation.muAttitude.Lock()
		MagnetometerDataMutex.Lock()
		defer mySituation.muAttitude.Unlock()
		defer MagnetometerDataMutex.Unlock()
		return mySituation.AHRSMagHeading, mySituation.AHRSRoll, mySituation.MagBody.Valid, mySituation.Magnetometer
	}
	// The sample changes a little on every read, as a real one: a repeated one is frozen.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				imu.mu.Lock()
				d := 0.01 * float64(i%7)
				imu.f.m = [3]float64{20 + d, -15 + d, 40 - d}
				imu.mu.Unlock()
			}
		}
	}()
	none := func(when string) {
		t.Helper()
		for i := 0; i < 15; i++ {
			imu.wait(t, 1)
			if hdg, _, body, m := state(); hdg != ahrs.Invalid || body || m.Heading != ahrs.Invalid && m.Heading != 0 {
				t.Fatalf("%s: heading %v, MagBody valid %v, Magnetometer.Heading %v; want none", when, hdg, body, m.Heading)
			}
		}
	}
	imu.wait(t, 3)
	none("no calibration")
	if _, roll, _, m := state(); math.Abs(roll) > 0.5 || math.Abs(m.X-20) > 1 {
		t.Errorf("roll %v, magnetometer X %v; want a level attitude and the sensor's own 20", roll, m.X)
	}
	if err := magCalibrationAction("start"); err != nil {
		t.Fatal(err)
	}
	none("collecting")
	if _, _, _, m := state(); !m.hasEnvelope() || m.MagMaxX > 21 {
		t.Errorf("collected %+v; want an envelope of this sensor", m)
	}

	mySituation.muAttitude.Lock()
	MagnetometerDataMutex.Lock()
	m := &mySituation.Magnetometer
	m.MagMinX, m.MagMaxX, m.MagMinY, m.MagMaxY, m.MagMinZ, m.MagMaxZ = -47, 47, -47, 47, -47, 47
	MagnetometerDataMutex.Unlock()
	mySituation.muAttitude.Unlock()
	if err := magCalibrationAction("store"); err != nil {
		t.Fatal(err)
	}
	imu.wait(t, 10)
	want := common.HeadingFromMagQ(0, 0, 20, -15, 40, -47, 47, -47, 47, -47, 47, 0, globalSettings.MagSensorQuaternion, true, 1, ahrs.Invalid)
	if hdg, _, body, _ := state(); !body || math.Abs(common.HeadingDiffDeg(hdg, want)) > 1 {
		t.Errorf("calibrated: heading %v, MagBody valid %v; want %.1f", hdg, body, want)
	}
	if up, _ := raised("mag-sensor-read"); up {
		t.Error("mag-sensor-read raised for a magnetometer that only had no calibration")
	}
}
