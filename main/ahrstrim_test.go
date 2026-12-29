package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaprojects/roastbeef/common"
)

// shownAt is the roll and pitch, deg, that cage q makes of an aircraft standing still, from
// the gravity vector its accelerometer reads: the inverse of makeOrientationQuaternion's up.
func shownAt(q [4]float64, reading [3]float64) (roll, pitch float64) {
	x, y, z := common.QuaternionRotateVector(q, reading[0], reading[1], reading[2])
	return math.Atan2(y, z) * 180 / math.Pi, math.Asin(x) * 180 / math.Pi
}

// A trim step adds exactly itself to the pitch or the roll shown, for any mounting, at the
// ground attitude of a tailwheel aircraft too, and leaves the other axis alone. The steps have
// no limit on their total: a hundred of 0.1 are 10 deg.
// Covers: RB-HLR-ATT-560
func TestTrimmedQuaternion(t *testing.T) {
	withAttitudeSettings(t)
	for name, mount := range map[string][4]float64{"test aircraft": testAircraftMount, "flat, facing back": axisMount(-1, -2)} {
		for _, stand := range []float64{0, 11} {
			q := levelCage(t, mount)
			reading := atRestReading(mount, 0, stand)
			roll0, pitch0 := shownAt(q, reading)
			for i := 0; i < 100; i++ {
				q = trimmedQuaternion(q, 0.1, 0)
			}
			roll, pitch := shownAt(q, reading)
			if math.Abs(pitch-pitch0-10) > 0.01 || math.Abs(roll-roll0) > 0.05 {
				t.Errorf("%s at %.0f deg: 100 steps of pitch +0.1 moved pitch %.3f roll %.3f; want 10, 0", name, stand, pitch-pitch0, roll-roll0)
			}
			q = trimmedQuaternion(q, 0, -0.1)
			if r, p := shownAt(q, reading); math.Abs(r-roll+0.1) > 1e-3 || math.Abs(p-pitch) > 1e-3 {
				t.Errorf("%s at %.0f deg: roll -0.1 moved roll %.4f pitch %.4f; want -0.1, 0", name, stand, r-roll, p-pitch)
			}
			if n := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3]); math.Abs(n-1) > 1e-12 {
				t.Errorf("%s: length %v after the steps; want 1", name, n)
			}
		}
	}
}

// Refused while anything says the aircraft may be flying. In a child process: it sets the situation.
// Covers: RB-HLR-ATT-570
func TestTrimOnTheGroundOnly(t *testing.T) {
	if !inChild(t) {
		return
	}
	for stratuxClock.Time.IsZero() { // its first tick
		time.Sleep(10 * time.Millisecond)
	}
	now := stratuxClock.Time
	old := now.Add(-time.Minute)
	for _, c := range []struct {
		name  string
		fix   time.Time
		gs    float64
		ias   float32
		pitot time.Time
		ok    bool
	}{
		{"hangar, no fix since the start", time.Time{}, 0, 0, time.Time{}, true},
		{"parked", now, 1.2, 0, time.Time{}, true},
		{"parked, the fix lost", old, 1.2, 0, time.Time{}, true},
		{"flying", now, 95, 0, time.Time{}, false},
		{"flying, the fix lost", old, 95, 0, time.Time{}, false},
		{"unknown speed", now, math.NaN(), 0, time.Time{}, false},
		{"slow over the ground, flying on the airspeed", now, 3, 50, now, false},
		{"no fix, an EFIS airspeed", time.Time{}, 0, 90, time.Now(), false},
		{"parked in a breeze", now, 0, 15, now, true},
		{"an old airspeed", now, 0, 90, now.Add(-time.Minute), true},
	} {
		globalStatus.GPS_connected = true
		mySituation.GPSFixQuality = 1
		mySituation.GPSLastFixLocalTime, mySituation.GPSGroundSpeed = c.fix, c.gs
		mySituation.IndicatedAirSpeed, mySituation.PitotLastMeasurementTime = c.ias, c.pitot
		if why := notOnGround(); (why == "") != c.ok {
			t.Errorf("%s: refused %q; want on the ground %v", c.name, why, c.ok)
		}
	}
}

// POST /trimAHRS on the daemon's own attitude loop with a fake IMU, in a child process, about
// 15 s: a tailwheel aircraft parked at 10 deg; the attitude shown moves by the steps without
// falling back to level, the total adds up and is answered, the
// magnetometer follows the new cage, and a refused request changes nothing. A cage clears it.
// Covers: RB-HLR-ATT-280, RB-HLR-ATT-560, RB-HLR-ATT-570
func TestTrimAHRSRequest(t *testing.T) {
	if !inChild(t) {
		return
	}
	netMutex, avoidLoopBackMutex, avoidLoopBackMap = &sync.Mutex{}, &sync.Mutex{}, make(map[string]time.Time)
	clientConnections = map[string]connection{}
	globalSettings = settings{IMU_Sensor_Enabled: true, AHRSEngine: "simple", IMUMapping: [2]int{-1, 0}}
	globalSettings.D = [3]float64{2, -1.5, 1}
	globalSettings.C = accelCorrect([3]float64{0, 0, 1})
	mount := axisMount(-1, -2)
	parked := atRestReading(mount, 0, 10) // a tailwheel aircraft
	imu := &loopIMU{f: fakeIMU{g: globalSettings.D, a: parked, m: [3]float64{20, -15, 40}}}
	myIMUReader = imu
	globalStatus.IMUConnected = true

	post := func(query string) (int, string) {
		w := httptest.NewRecorder()
		handleTrimAHRS(w, httptest.NewRequest("POST", "/trimAHRS"+query, nil))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if code, body := post("?pitch=0.1"); code != http.StatusConflict || !strings.Contains(body, "not caged") {
		t.Errorf("trim before the first cage: %d %q; want 409", code, body)
	}
	globalSettings.SensorQuaternion = levelCage(t, mount)
	globalSettings.MagSensorQuaternion = makeMagOrientationQuaternion()
	go attitudeSourceManager() // INTERNAL becomes the source: only the source writes the attitude
	go sensorAttitudeSender()
	shown := func() (roll, pitch float64) {
		mySituation.muAttitude.Lock()
		defer mySituation.muAttitude.Unlock()
		return mySituation.AHRSRoll, mySituation.AHRSPitch
	}
	roll, pitch := 0.0, 0.0
	for start := time.Now(); time.Since(start) < 30*time.Second && math.Abs(pitch-10) > 0.2; roll, pitch = shown() {
		imu.wait(t, 1)
	}

	for _, q := range []string{"", "?pitch=0", "?pitch=x", "?pitch=NaN", "?roll=1.1", "?pitch=10"} {
		if code, _ := post(q); code != http.StatusBadRequest {
			t.Errorf("POST /trimAHRS%s: %d; want 400", q, code)
		}
	}
	var total struct{ Pitch, Roll float64 }
	for i := 0; i < 20; i++ {
		code, body := post("?pitch=0.1")
		if code != http.StatusOK || json.Unmarshal([]byte(body), &total) != nil {
			t.Fatalf("step %d: %d %q", i, code, body)
		}
	}
	if code, body := post("?roll=-0.5"); code != http.StatusOK || json.Unmarshal([]byte(body), &total) != nil {
		t.Fatalf("roll: %d %q", code, body)
	}
	if total.Pitch != 2 || total.Roll != -0.5 || globalSettings.AHRSTrim != [2]float64{2, -0.5} {
		t.Errorf("total answered %+v, stored %v; want 2, -0.5", total, globalSettings.AHRSTrim)
	}
	t.Logf("trimmed at pitch %.2f roll %.2f", pitch, roll)
	start, low := time.Now(), pitch
	for time.Since(start) < 20*time.Second && (math.Abs(pitch-12) > 0.1 || math.Abs(roll+0.5) > 0.05) {
		imu.wait(t, 1)
		roll, pitch = shown()
		low = math.Min(low, pitch)
	}
	t.Logf("shows the 2 deg %.1f s after the last step", time.Since(start).Seconds())
	if math.Abs(pitch-12) > 0.1 || math.Abs(roll+0.5) > 0.05 {
		t.Errorf("shown pitch %.2f roll %.2f after 20 s; want 12, -0.5", pitch, roll)
	}
	if low < 9.7 {
		t.Errorf("the horizon dropped to pitch %.2f while trimming up from 10", low)
	}
	if globalSettings.MagSensorQuaternion != makeMagOrientationQuaternion() {
		t.Error("the magnetometer alignment did not follow the trim")
	}

	before := globalSettings.SensorQuaternion
	mySituation.muGPS.Lock()
	globalStatus.GPS_connected = true
	mySituation.GPSFixQuality, mySituation.GPSGroundSpeed = 1, 95
	mySituation.GPSLastFixLocalTime = stratuxClock.Time
	mySituation.muGPS.Unlock()
	if code, body := post("?pitch=0.1"); code != http.StatusConflict || !strings.Contains(body, "95 kt") {
		t.Errorf("trim at 95 kt: %d %q; want 409", code, body)
	}
	if globalSettings.SensorQuaternion != before || globalSettings.AHRSTrim != [2]float64{2, -0.5} {
		t.Error("a refused trim changed the alignment")
	}

	CageAHRS()
	for end := time.Now().Add(12 * time.Second); globalSettings.AHRSTrim != [2]float64{} && time.Now().Before(end); {
		time.Sleep(100 * time.Millisecond)
	}
	if globalSettings.AHRSTrim != [2]float64{} {
		t.Errorf("trim %v after a cage; want none", globalSettings.AHRSTrim)
	}
}
