package main

import (
	"encoding/json"
	"math"
	"math/rand"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/common"
)

// turntableIMU is a unit standing nose up on a turntable: a board with its accelerometer chip
// at board, a magnetometer chip turned by mag against it (chip to chip), and a gyro that warmed
// up since its calibration. to() turns it.
type turntableIMU struct {
	mu          sync.Mutex
	board       [4]float64 // accelerometer chip to body
	magToBody   [4]float64
	pitch       float64
	zero        [3]float64
	yaw, target float64 // deg, right positive
	last        time.Time
	rnd         *rand.Rand
}

func (u *turntableIMU) Read() (int64, float64, float64, float64, float64, float64, float64, float64, float64, float64, error, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	now := time.Now()
	rate := 0.0
	if dt := now.Sub(u.last).Seconds(); !u.last.IsZero() && dt > 0 {
		step := math.Copysign(math.Min(math.Abs(u.target-u.yaw), 90*dt), u.target-u.yaw)
		u.yaw += step
		rate = step / dt
	}
	u.last = now
	up := atRestReading(u.board, 0, u.pitch)
	b := bodyField(u.yaw, u.pitch, 0)
	q := common.QuaternionConjugate(u.magToBody)
	var g, m [3]float64
	m[0], m[1], m[2] = common.QuaternionRotateVector(q, b[0], -b[1], -b[2]) // from X nose, Y right, Z down
	hard := [3]float64{10, -5, 3}                                           // of fullEnvelope
	for i := range g {
		g[i] = -rate*up[i] + u.zero[i] + 0.05*u.rnd.NormFloat64()
		m[i] += hard[i] + 0.1*u.rnd.NormFloat64()
	}
	return 0, g[0], g[1], g[2], up[0], up[1], up[2], m[0], m[1], m[2], nil, nil
}
func (u *turntableIMU) ReadOne() (int64, float64, float64, float64, float64, float64, float64, float64, float64, float64, error, error) {
	return u.Read()
}
func (u *turntableIMU) Close() {}

func (u *turntableIMU) to(yaw float64) {
	u.mu.Lock()
	u.target = yaw
	wait := math.Abs(yaw-u.yaw) / 90
	u.mu.Unlock()
	time.Sleep(time.Duration((wait + 0.3) * float64(time.Second)))
}

type swingAnswer struct {
	Active, Holding bool
	Next, Reason    string
	Turned          float64
	Points          [4]struct {
		Taken       bool
		Pitch, Turn float64
	}
	Result *struct {
		Rows           [3][3]float64
		DipDeg, ErrDeg float64
	}
}

func swingRequest(t *testing.T, action string) (int, string, swingAnswer) {
	t.Helper()
	w := httptest.NewRecorder()
	if action == "" {
		handleMagnetometerSwing(w, httptest.NewRequest("GET", "/magnetometer/swing", nil))
	} else {
		handleMagnetometerSwing(w, httptest.NewRequest("POST", "/magnetometer/swing", strings.NewReader(`{"Action":"`+action+`"}`)))
	}
	var a swingAnswer
	if w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
			t.Fatalf("%s: %v in %s", action, err, w.Body)
		}
	}
	return w.Code, strings.TrimSpace(w.Body.String()), a
}

// The discovery through the daemon's own attitude loop and its HTTP actions, on a turntable: a
// tailwheel attitude, a board facing back, a magnetometer chip turned to no right angle, a gyro
// that drifted 0.8 deg/s since its calibration. The refusals come with a reason and change
// nothing; a point is not taken while turning, nor after a left turn, and can be marked again;
// nothing is stored before apply; then the heading is right all round, in the settings file
// after a new cage too. A calibration, or a new cage, ends a discovery in progress.
//
// In a child process (inChild), about 30 s.
// Covers: RB-HLR-HDG-120, RB-HLR-HDG-130
func TestMagAxisDiscovery(t *testing.T) {
	if !inChild(t) {
		return
	}
	netMutex, avoidLoopBackMutex, avoidLoopBackMap = &sync.Mutex{}, &sync.Mutex{}, make(map[string]time.Time)
	clientConnections = map[string]connection{}
	globalSettings = settings{IMU_Sensor_Enabled: true, AHRSEngine: "simple", IMUMapping: [2]int{-1, 0}}
	mount := axisMount(-1, -2)
	globalSettings.SensorQuaternion = levelCage(t, mount)
	globalSettings.MagAxisMappingX, globalSettings.MagAxisMappingY, globalSettings.MagAxisMappingZ = [3]float64{1, 0, 0}, [3]float64{0, 1, 0}, [3]float64{0, 0, 1}
	globalSettings.MagSensorQuaternion = makeMagOrientationQuaternion()
	globalSettings.D = [3]float64{2, -1.5, 1}
	globalSettings.C = accelCorrect([3]float64{0, 0, 1})
	// The chip stands on its edge, and is turned 25 deg on the airframe.
	turn := [4]float64{math.Cos(12.5 * math.Pi / 180), 0, 0, -math.Sin(12.5 * math.Pi / 180)}
	chip := common.QuaternionUnit([4]float64{1, 1, 1, 1})
	unit := &turntableIMU{board: mount, magToBody: common.QuaternionProduct(turn, common.QuaternionProduct(mount, chip)),
		pitch: 11, zero: [3]float64{2.8, -0.7, 0.2}, rnd: rand.New(rand.NewSource(1))}
	myIMUReader = unit
	globalStatus.IMUConnected = true
	refused := func(action, why string) {
		t.Helper()
		if code, body, _ := swingRequest(t, action); code != 409 || !strings.Contains(body, why) {
			t.Errorf("%s: %d %q; want 409 with %q", action, code, body, why)
		}
	}
	good := func(action string) swingAnswer {
		t.Helper()
		code, body, a := swingRequest(t, action)
		if code != 200 {
			t.Fatalf("%s: %d %q", action, code, body)
		}
		return a
	}
	for stratuxClock.Time.IsZero() {
		time.Sleep(10 * time.Millisecond)
	}
	for _, a := range []string{"mark", "finish", "apply", "cancel"} {
		refused(a, "start it first")
	}
	refused("start", "position is not known")
	mySituation.GPSLatitude, mySituation.GPSLongitude = 42, 12
	mySituation.GPSLastFixLocalTime = stratuxClock.Time
	refused("start", "calibrate the magnetometer")
	mySituation.Magnetometer = fullEnvelope
	mySituation.Magnetometer.AutoCal = true
	refused("start", "AUTOCAL")
	mySituation.Magnetometer.AutoCal = false
	mySituation.Magnetometer.Offset = 33
	globalSettings.MagCalibration = mySituation.Magnetometer
	mySituation.GPSGroundSpeed = 95
	refused("start", "95 kt")
	mySituation.GPSGroundSpeed = 0
	if code, _, _ := swingRequest(t, "bogus"); code != 400 {
		t.Errorf("unknown action: %d; want 400", code)
	}

	go attitudeSourceManager()
	go sensorAttitudeSender()
	time.Sleep(1500 * time.Millisecond)
	rows := func() [3][3]float64 {
		return [3][3]float64{globalSettings.MagAxisMappingX, globalSettings.MagAxisMappingY, globalSettings.MagAxisMappingZ}
	}
	before := rows()

	if a := good("start"); !a.Active || a.Next != "north" {
		t.Errorf("start: %+v", a)
	}
	if a := good("mark"); a.Next != "east" || !a.Points[0].Taken || math.Abs(a.Points[0].Pitch-11) > 0.5 {
		t.Errorf("north: %+v", a)
	}
	refused("finish", "at least two points")
	unit.to(-90)
	if a := good(""); math.Abs(a.Turned+90) > 25 {
		t.Errorf("turned left by 90: %+v; want Turned -90", a)
	}
	refused("mark", "to the left")
	go unit.to(90)
	time.Sleep(200 * time.Millisecond)
	refused("mark", "moved")
	if _, _, a := swingRequest(t, ""); !a.Active || a.Next != "east" || !strings.Contains(a.Reason, "moved") {
		t.Errorf("after two refused marks: %+v; want still active, east next, with the reason", a)
	}
	unit.to(90)
	if a := good("mark"); math.Abs(a.Points[1].Turn-90) > 25 {
		t.Errorf("east: %+v; want a turn of 90", a)
	}
	for _, y := range []float64{180, 270} {
		unit.to(y)
		if a := good("mark"); math.Abs(a.Points[int(y)/90].Turn-90) > 5 {
			t.Errorf("at %v: %+v; want a turn of 90", y, a)
		}
	}
	refused("mark", "all four")
	refused("apply", "finish first")
	a := good("finish")
	if a.Result == nil || a.Result.ErrDeg > 3 || math.Abs(a.Result.DipDeg-60) > 2 {
		t.Fatalf("finish: %+v", a)
	}
	if rows() != before || globalSettings.MagCalibration.Offset != 33 {
		t.Error("finish changed the settings before apply")
	}
	if a := good("apply"); a.Active || rows() != globalRows(t) {
		t.Errorf("apply: %+v, rows %v, in the file %v", a, rows(), globalRows(t))
	}
	if globalSettings.MagAxisMappingSource != "discovered" {
		t.Errorf("source %q after apply", globalSettings.MagAxisMappingSource)
	}
	if mySituation.Magnetometer.Offset != 0 || globalSettings.MagCalibration.Offset != 0 {
		t.Error("the heading offset was kept")
	}
	// The mapping, with the unit's true attitude: the AHRS, on a gyro 0.8 deg/s off and with no
	// GPS speed, is some degrees off itself just after a turn.
	e := fullEnvelope
	for _, y := range []float64{270, 325, 40, 160} {
		unit.to(y)
		_, _, _, _, _, _, _, m1, m2, m3, _, _ := unit.Read()
		hdg := common.HeadingFromMagQ(unit.pitch, 0, m1, m2, m3, e.MagMinX, e.MagMaxX, e.MagMinY, e.MagMaxY, e.MagMinZ, e.MagMaxZ,
			0, globalSettings.MagSensorQuaternion, true, 1, ahrs.Invalid)
		if math.Abs(common.HeadingDiffDeg(hdg, y)) > 2 {
			t.Errorf("pointing %v the mapping gives %.1f", y, hdg)
		}
	}
	// The heading of the daemon, once the gyro is calibrated and the attitude has settled.
	unit.mu.Lock()
	unit.zero = globalSettings.D
	unit.mu.Unlock()
	hdg := ahrs.Invalid
	for end := time.Now().Add(20 * time.Second); math.Abs(common.HeadingDiffDeg(hdg, 160)) > 2 && time.Now().Before(end); {
		time.Sleep(100 * time.Millisecond)
		mySituation.muAttitude.Lock()
		hdg = mySituation.AHRSMagHeading
		mySituation.muAttitude.Unlock()
	}
	if math.Abs(common.HeadingDiffDeg(hdg, 160)) > 2 {
		t.Errorf("pointing 160 the daemon's heading is %.1f", hdg)
	}

	good("start")
	if err := magCalibrationAction("start"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	refused("mark", "start it first")
	if _, _, a := swingRequest(t, ""); a.Active {
		t.Errorf("a calibration did not end the discovery: %+v", a)
	}
	_ = magCalibrationAction("cancel")
	good("start")
	done := make(chan struct{})
	go func() { refused("mark", "cage or the trim"); close(done) }()
	time.Sleep(300 * time.Millisecond)
	if _, _, a := swingRequest(t, ""); !a.Holding {
		t.Errorf("while a point is taken: %+v; want Holding", a)
	}
	refused("mark", "being taken")
	if _, err := trimAHRS(0.5, 0); err != nil {
		t.Fatal(err)
	}
	<-done
	good("start")
	if a := good("cancel"); a.Active || a.Reason != "cancelled" {
		t.Errorf("cancel: %+v", a)
	}
}

// globalRows is the mapping in the settings file.
func globalRows(t *testing.T) (r [3][3]float64) {
	t.Helper()
	var s settings
	b, err := os.ReadFile(configLocation)
	if err != nil || json.Unmarshal(b, &s) != nil {
		t.Fatalf("settings file: %v", err)
	}
	return [3][3]float64{s.MagAxisMappingX, s.MagAxisMappingY, s.MagAxisMappingZ}
}

// The mapping by hand, POST /setSettings: three rows of any order in the body take effect as one,
// are stored as "manual" and realign the compass; a set that is not a rotation is refused as a
// whole, an unusable row too, and so is one good row that leaves an axis twice.
// Covers: RB-HLR-HDG-150
func TestMagAxisMappingByHand(t *testing.T) {
	if !inChild(t) {
		return
	}
	globalSettings.SensorQuaternion = axisMount(-1, -2)
	identity := [3][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
	if err := setMagAxisMapping(identity, magAxesDiscovered); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, body string
		want       [3][3]float64
		source     string
	}{
		{"an axis twice", `{"MagAxisMappingX":[1,0,0],"MagAxisMappingY":[1,0,0],"MagAxisMappingZ":[0,0,1]}`, identity, "discovered"},
		{"a mirror image", `{"MagAxisMappingX":[0,1,0],"MagAxisMappingY":[1,0,0],"MagAxisMappingZ":[0,0,1]}`, identity, "discovered"},
		{"one row of a turn", `{"MagAxisMappingX":[0,1,0]}`, identity, "discovered"},
		{"not numbers", `{"MagAxisMappingX":[0,1,0],"MagAxisMappingY":[-1,0,0],"MagAxisMappingZ":"up"}`, identity, "discovered"},
		{"another setting", `{"PPM":1}`, identity, "discovered"},
		{"the GY-85", `{"MagAxisMappingX":[0,1,0],"MagAxisMappingY":[-1,0,0],"MagAxisMappingZ":[0,0,1]}`, [3][3]float64{{0, 1, 0}, {-1, 0, 0}, {0, 0, 1}}, "manual"},
		{"unset", `{"MagAxisMappingX":[0,0,0],"MagAxisMappingY":[0,0,0],"MagAxisMappingZ":[0,0,0]}`, [3][3]float64{}, "manual"},
	} {
		for i := 0; i < 20; i++ { // the keys come in any order
			internalMagHeading = 90
			handleSettingsSetRequest(httptest.NewRecorder(), httptest.NewRequest("POST", "/setSettings", strings.NewReader(c.body)))
			got := [3][3]float64{globalSettings.MagAxisMappingX, globalSettings.MagAxisMappingY, globalSettings.MagAxisMappingZ}
			if got != c.want || globalSettings.MagAxisMappingSource != c.source || globalRows(t) != c.want {
				t.Fatalf("%s: %v %q, stored %v; want %v %q", c.name, got, globalSettings.MagAxisMappingSource, globalRows(t), c.want, c.source)
			}
			if globalSettings.MagSensorQuaternion != makeMagOrientationQuaternion() {
				t.Fatalf("%s: the compass was not realigned", c.name)
			}
		}
	}
}
