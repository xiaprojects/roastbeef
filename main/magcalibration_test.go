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
// magTurned puts the readings of a sensor turned through one circle at each bank into the
// collection in progress: a 47 uT field, the hard iron of fullEnvelope.
func magTurned(banks ...float64) {
	MagnetometerDataMutex.Lock()
	defer MagnetometerDataMutex.Unlock()
	for _, bank := range banks {
		for h := 0.0; h < 360; h++ {
			b := bodyField(h, 0, bank)
			magCalReadings.Add([3]float64{b[0] + 10, b[1] - 5, b[2] + 3})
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
	magTurned(0)
	if code, why := magRequest("store"); code != 409 || !strings.Contains(why, "axis Z has hardly moved") || !live.Calibrating || globalSettings.MagCalibration != old {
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
	if code, why := magRequest("store"); code != 409 || !strings.Contains(why, "hardly moved") {
		t.Errorf("store right after a new start: %d %q; want nothing left of the collection before", code, why)
	}
	magTurned(40)
	if code, why := magRequest("store"); code != 409 || !strings.Contains(why, "to the left") || globalSettings.MagCalibration != old {
		t.Errorf("store after one circle: %d %q; want 409 and nothing stored", code, why)
	}
	magTurned(-40, 0) // the collection went on
	if code, why := magRequest("store"); code != 200 || !live.calibrated() || live.AutoCal {
		t.Errorf("store after a level circle and one to each side: %d %q %+v", code, why, *live)
	}
	var file settings
	if b, err := os.ReadFile(configLocation); err != nil || json.Unmarshal(b, &file) != nil {
		t.Fatalf("settings file: %v", err)
	}
	if c := file.MagCalibration; math.Abs(c.MagMaxX-57) > 0.5 || math.Abs(c.MagMinY+52) > 0.5 || math.Abs(c.MagMinZ+44) > 0.5 || c.Calibrating || c.Offset != 9 || file.MagCalibrated.Time.IsZero() {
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

	if err := magCalibrationAction("store"); err == nil {
		t.Fatal("stored a sensor that never moved")
	}
	MagnetometerDataMutex.Lock()
	seen := magCalReadings
	magCalReadings = common.MagCollector{} // the few readings at rest are not of this field
	MagnetometerDataMutex.Unlock()
	if _, _, why := seen.Fit(); !strings.Contains(why, "hardly moved") || strings.Contains(why, "nothing") {
		t.Errorf("the loop collected %q; want its own readings, at rest", why)
	}
	magTurned(0, 40, -40)
	if err := magCalibrationAction("store"); err != nil {
		t.Fatal(err)
	}
	imu.wait(t, 10)
	want := common.HeadingFromMagQ(0, 0, 20, -15, 40, -37, 57, -52, 42, -44, 50, 0, globalSettings.MagSensorQuaternion, true, 1, ahrs.Invalid)
	if hdg, _, body, _ := state(); !body || math.Abs(common.HeadingDiffDeg(hdg, want)) > 1 {
		t.Errorf("calibrated: heading %v, MagBody valid %v; want %.1f", hdg, body, want)
	}
	if up, _ := raised("mag-sensor-read"); up {
		t.Error("mag-sensor-read raised for a magnetometer that only had no calibration")
	}
}

// A new installation, with the settings of the SD card image: the axis rows are identity,
// the compass is aligned with the board, and there is no magnetic heading until a
// calibration is stored. The image had the axes of an older GY-91 driver and the
// calibration of one unit, so every new unit started with a wrong heading that looked
// right (#253).
//
// The daemon's own settings loading and attitude loop, in a child process, about 5 s.
// Covers: RB-HLR-HDG-090
func TestImageSettingsHaveNoCompassCalibration(t *testing.T) {
	if !inChild(t) {
		return
	}
	image, err := os.ReadFile("../image_build_rb/root/home/pi/stratux.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configLocation, image, 0644); err != nil { // the loop saves the settings
		t.Fatal(err)
	}
	attitudeChildState(ATT_SRC_INTERNAL)
	readSettings() // as main() does
	globalSettings.MagCalibration = magCalibrationAtStart(globalSettings.MagCalibration)
	mySituation.Magnetometer = globalSettings.MagCalibration

	if !globalSettings.IMU_Sensor_Enabled || !common.QuaternionIsSet(globalSettings.SensorQuaternion) {
		t.Fatal("the image's settings were not read")
	}
	if x, y, z := globalSettings.MagAxisMappingX, globalSettings.MagAxisMappingY, globalSettings.MagAxisMappingZ; x != [3]float64{1, 0, 0} || y != [3]float64{0, 1, 0} || z != [3]float64{0, 0, 1} {
		t.Errorf("axis rows %v %v %v; want identity", x, y, z)
	}
	if common.QuaternionIsSet(globalSettings.MagSensorQuaternion) {
		t.Errorf("MagSensorQuaternion %v; want unset, so that it is derived from the rows", globalSettings.MagSensorQuaternion)
	}
	if c := globalSettings.MagCalibration; c.calibrated() || c.Calibrating || c.AutoCal || c.Offset != 0 || globalSettings.MagCalibrated != (CalibrationRecord{}) {
		t.Errorf("calibration %+v of %+v; want none", c, globalSettings.MagCalibrated)
	}

	imu := &loopIMU{f: fakeIMU{g: globalSettings.D, a: globalSettings.C, m: [3]float64{20, -15, 40}}}
	myIMUReader = imu
	globalStatus.IMUConnected = true
	go attitudeSourceManager()
	go sensorAttitudeSender()
	go func() { // a repeated sample is a frozen sensor
		for i := 0; ; i++ {
			time.Sleep(20 * time.Millisecond)
			imu.mu.Lock()
			d := 0.01 * float64(i%7)
			imu.f.m = [3]float64{20 + d, -15 + d, 40 - d}
			imu.mu.Unlock()
		}
	}()
	state := func() (hdg, roll, pitch float64, body bool) {
		mySituation.muAttitude.Lock()
		MagnetometerDataMutex.Lock()
		defer mySituation.muAttitude.Unlock()
		defer MagnetometerDataMutex.Unlock()
		return mySituation.AHRSMagHeading, mySituation.AHRSRoll, mySituation.AHRSPitch, mySituation.MagBody.Valid
	}
	imu.wait(t, 3)
	for i := 0; i < 15; i++ {
		imu.wait(t, 1)
		if hdg, _, _, body := state(); hdg != ahrs.Invalid || body {
			t.Fatalf("not calibrated: heading %v, MagBody valid %v; want none", hdg, body)
		}
	}

	if err := magCalibrationAction("start"); err != nil {
		t.Fatal(err)
	}
	magTurned(0, 40, -40)
	if err := magCalibrationAction("store"); err != nil {
		t.Fatal(err)
	}
	imu.wait(t, 10)
	hdg, roll, pitch, body := state()
	want := common.HeadingFromMagQ(pitch, roll, 20, -15, 40, -37, 57, -52, 42, -44, 50, 0, globalSettings.SensorQuaternion, true, 1, ahrs.Invalid)
	if !body || math.Abs(common.HeadingDiffDeg(hdg, want)) > 1 {
		t.Errorf("calibrated: heading %v, MagBody valid %v; want %.1f, the field on the board's own axes", hdg, body, want)
	}
}
