/*
	slavenmeadisplay_test.go: requirements-style unit tests for the Slave NMEA
	Display plugin (slavenmeadisplay.go): the $RBATT and $RBAIR sentences, the
	loop that sends them, and its setting.

	The expected sentences are golden: written out with their checksums, computed
	apart from appendNmeaChecksum, in the layout rb-esp main/RB/RB09_Slave.c parses.
*/

package main

import (
	"math"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
)

// slaveNMEADisplayState sets up a fresh daemon state with the mutexes and the
// addons bridge the two sentences read.
func slaveNMEADisplayState(t *testing.T) {
	t.Helper()
	withTrafficState(t)
	mu, data := addonsBridge.bridgeDataMutex, addonsBridge.bridgeFloatData
	t.Cleanup(func() { addonsBridge.bridgeDataMutex, addonsBridge.bridgeFloatData = mu, data })
	addonsBridge.bridgeDataMutex = &sync.Mutex{}
	mySituation.muAttitude, mySituation.muBaro = &sync.Mutex{}, &sync.Mutex{}
	saved, magMu := activeAttitudeSource, MagnetometerDataMutex
	t.Cleanup(func() { activeAttitudeSource, MagnetometerDataMutex = saved, magMu })
	MagnetometerDataMutex = &sync.Mutex{} // created in main()
}

// slaveNMEADisplayAttitude gives ownship a current IMU attitude: roll -12.34,
// pitch 5.67, heading 271.5, slip 1.2 (ball left) and 1.234 g, and no magnetometer.
func slaveNMEADisplayAttitude() {
	attitudeAt(-12.34, 5.67, 271.5)
	mySituation.AHRSMagHeading, mySituation.MagBody = ahrs.Invalid, MagBodyData{}
	globalSettings.IMU_Sensor_Enabled, globalStatus.IMUConnected = true, true
	activeAttitudeSource = ATT_SRC_INTERNAL
}

// slaveNMEADisplayAir gives ownship current air data: 3000 ft pressure altitude
// from the board's baro, +500 ft/min, 100 kt, QNH 1013.25 hPa.
func slaveNMEADisplayAir() {
	ownshipAt(43, 12, 3000)
	mySituation.BaroSourceType = BARO_TYPE_BMP280
	mySituation.BaroVerticalSpeed = 500
	mySituation.IndicatedAirSpeed = 100
	addonsBridge.bridgeFloatData = map[string]float32{"qnh": 1013.25, "autoqnh": 0}
}

// checkSentence compares what make returned with the golden want, "" for nothing.
func checkSentence(t *testing.T, what, want string, make func() (string, bool)) {
	t.Helper()
	got, ok := make()
	switch {
	case want == "" && ok:
		t.Errorf("%s: %q; want nothing", what, got)
	case want != "" && (!ok || got != want+"\r\n"):
		t.Errorf("%s: %q, %v; want %q", what, got, ok, want+"\r\n")
	}
}

// $RBATT carries roll, pitch, minus the gyro heading, and the load factor at the
// ball angle. The display shows INOP when it stops, so there is none while the
// attitude is more than 1 s old, without a GPS fix or without the IMU, or while
// roll, pitch, slip or load factor is Invalid: those fields have no unavailable
// encoding. The heading has one, the sentinel itself, which goes out as it is
// (the Simple AHRS below taxi speed).
// Covers: RB-HLR-ATT-200, RB-HLR-ATT-210, RB-HLR-ATT-220, RB-HLR-ATT-230
func TestSlaveNMEADisplayAttitude(t *testing.T) {
	slaveNMEADisplayState(t)
	check := func(what, want string) {
		t.Helper()
		checkSentence(t, what, want, slaveNMEADisplay.makeRBATTString)
	}

	slaveNMEADisplayAttitude()
	check("current attitude", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,3.04*57")

	slaveNMEADisplayAttitude()
	mySituation.AHRSSlipSkid = -1.2
	check("ball right", "$RBATT,-12.34,5.67,-271.50,1.234,-0.026,0.000,0.00,0.00,0.00,,,,,,,,,3.04*7A")

	slaveNMEADisplayAttitude()
	mySituation.AHRSSlipSkid, mySituation.AHRSGLoad = 30, 12
	check("ball and load factor past full scale", "$RBATT,-12.34,5.67,-271.50,9.388,3.417,0.000,0.00,0.00,0.00,,,,,,,,,3.04*5C")

	slaveNMEADisplayAttitude()
	mySituation.AHRSGyroHeading = ahrs.Invalid
	check("heading Invalid", "$RBATT,-12.34,5.67,3276.70,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,3.04*4C")

	// Field 18 is the rate of the yaw, minus AHRSTurnRate: attitudeAt's -3.04 (turning
	// left) goes out as +3.04; a right turn goes out negative. Unknown, or past the
	// field's 2048 deg/s, it is empty and the rest of the sentence still goes out.
	slaveNMEADisplayAttitude()
	mySituation.AHRSTurnRate = 3
	check("turning right", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,-3.00*7E")
	slaveNMEADisplayAttitude()
	mySituation.AHRSTurnRate = ahrs.Invalid
	check("turn rate Invalid", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,*4E")
	slaveNMEADisplayAttitude()
	mySituation.AHRSTurnRate = 2048.5
	check("turn rate out of range", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,*4E")

	for _, f := range []struct {
		name  string
		field *float64
	}{{"roll", &mySituation.AHRSRoll}, {"pitch", &mySituation.AHRSPitch},
		{"slip", &mySituation.AHRSSlipSkid}, {"load factor", &mySituation.AHRSGLoad}} {
		slaveNMEADisplayAttitude()
		*f.field = ahrs.Invalid
		check(f.name+" Invalid", "")
	}

	slaveNMEADisplayAttitude()
	mySituation.AHRSLastAttitudeTime = stratuxClock.Time.Add(-1001 * time.Millisecond)
	check("attitude 1 s old", "")

	slaveNMEADisplayAttitude()
	globalStatus.GPS_connected = false
	check("no GPS", "")

	slaveNMEADisplayAttitude()
	globalStatus.IMUConnected = false
	activeAttitudeSource = ATT_SRC_NONE // what the attitude source manager makes of it
	check("IMU disconnected, no source", "")

	slaveNMEADisplayAttitude()
	globalSettings.IMU_Sensor_Enabled = false
	activeAttitudeSource = ATT_SRC_NONE
	check("IMU disabled, no source: the attitude is GPS-derived", "")
}

// Fields 13-15 carry the calibrated magnetometer vector (MagBody, uT, body frame)
// and field 16 the magnetic heading (AHRSMagHeading, 0 to 360), each empty, never 0,
// while unknown: a 0 heading would read as north. The attitude goes out either way.
// Covers: RB-HLR-ATT-220
func TestSlaveNMEADisplayMagnetometer(t *testing.T) {
	slaveNMEADisplayState(t)
	check := func(what, want string) {
		t.Helper()
		checkSentence(t, what, want, slaveNMEADisplay.makeRBATTString)
	}
	withMag := func(heading float64, body MagBodyData) {
		slaveNMEADisplayAttitude()
		mySituation.AHRSMagHeading, mySituation.MagBody = heading, body
	}
	good := MagBodyData{X: 21.5, Y: -1.25, Z: 40.75, Valid: true}

	withMag(268.4, good)
	check("vector and heading", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,21.50,-1.25,40.75,268.40,,3.04*74")
	withMag(ahrs.Invalid, good)
	check("heading Invalid", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,21.50,-1.25,40.75,,,3.04*62")
	withMag(268.4, MagBodyData{X: 21.5, Y: -1.25, Z: 40.75})
	check("vector not Valid", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,268.40,,3.04*41")
	withMag(0, good)
	check("heading north", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,21.50,-1.25,40.75,0.00,,3.04*7C")
	withMag(-0.5, good)
	check("heading below 0 wraps", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,21.50,-1.25,40.75,359.50,,3.04*76")
	withMag(math.NaN(), MagBodyData{X: math.Inf(1), Y: -1.25, Z: 40.75, Valid: true})
	check("NaN and Inf", "$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,3.04*57")

	// The magnetometer fields never hold the attitude back.
	withMag(268.4, good)
	mySituation.AHRSRoll = ahrs.Invalid
	check("roll Invalid with a compass", "")
}

// $RBAIR carries the static pressure behind the pressure altitude and the QNH the
// HMI posted to the bridge, both in inHg, the baro vertical speed and the
// indicated airspeed in km/h; the temperature and the wind stay empty, and so
// does the airspeed without a source. There is none without a pressure altitude
// of our own (stale, none, or estimated from ADS-B traffic, as for $PGRMZ) or
// without a QNH RB-09 accepts, 850 to 1100 hPa.
func TestSlaveNMEADisplayAirData(t *testing.T) {
	slaveNMEADisplayState(t)
	check := func(what, want string) {
		t.Helper()
		checkSentence(t, what, want, slaveNMEADisplay.makeRBAIRString)
	}

	slaveNMEADisplayAir()
	check("current air data", "$RBAIR,26.8154,29.92124,,500,185.2,,*48")

	slaveNMEADisplayAir()
	mySituation.IndicatedAirSpeed = 0
	check("no airspeed source", "$RBAIR,26.8154,29.92124,,500,,,*68")

	slaveNMEADisplayAir()
	addonsBridge.bridgeFloatData["qnh"] = 1015
	check("QNH set in hPa", "$RBAIR,26.8154,29.97292,,500,185.2,,*43")

	for _, source := range []uint8{BARO_TYPE_OGNTRACKER, BARO_TYPE_NMEA} {
		slaveNMEADisplayAir()
		mySituation.BaroSourceType = source
		check("external baro", "$RBAIR,26.8154,29.92124,,500,185.2,,*48")
	}

	slaveNMEADisplayAir()
	delete(addonsBridge.bridgeFloatData, "qnh")
	check("no QNH", "")
	for _, qnh := range []float32{0, 849.9, 1100.1} {
		slaveNMEADisplayAir()
		addonsBridge.bridgeFloatData["qnh"] = qnh
		check("QNH out of range", "")
	}

	for _, source := range []uint8{BARO_TYPE_NONE, BARO_TYPE_ADSBESTIMATE} {
		slaveNMEADisplayAir()
		mySituation.BaroSourceType = source
		check("no baro of our own", "")
	}

	slaveNMEADisplayAir()
	mySituation.BaroLastMeasurementTime = stratuxClock.Time.Add(-15 * time.Second)
	check("baro 15 s old", "")
}

// The plugin's loop sends $RBATT and $RBAIR together, then sleeps
// SlaveNMEADisplay_SleepMs, so the two go out at the same rate; at 0 it sends
// neither, and ShutdownFunc stops it.
//
// The loop paces itself on real sleeps, so it runs in a child process (inChild),
// about 3 s. The clock is frozen, so the data stays current throughout.
func TestSlaveNMEADisplayLoop(t *testing.T) {
	if !inChild(t) {
		return
	}
	slaveNMEADisplayState(t)
	sent := captureFlarmOutput(t)
	// A reduced 9600 baud port next to it: it gets neither sentence
	reduced := &capConn{captureConn{q: NewMessageQueue(1024)}, NETWORK_FLARM_NMEA_9600}
	clientConnections["reduced"] = reduced
	slaveNMEADisplayAttitude()
	slaveNMEADisplayAir()
	count := func() (rbatt, rbair, other int) {
		for _, s := range sent() {
			switch {
			case strings.HasPrefix(s, "$RBATT,"):
				rbatt++
			case strings.HasPrefix(s, "$RBAIR,"):
				rbair++
			default:
				other++
			}
		}
		return
	}

	globalSettings.SlaveNMEADisplay_SleepMs = 50
	done := make(chan struct{})
	slaveNMEADisplay.enabled = true
	go func() {
		slaveNMEADisplay.ListenerFunc()
		close(done)
	}()
	time.Sleep(time.Second)
	// Off: the last 50 ms sleep ends, then the loop waits a second at a time
	globalSettings.SlaveNMEADisplay_SleepMs = 0
	time.Sleep(200 * time.Millisecond)
	if rbatt, rbair, other := count(); rbatt != rbair || rbatt < 12 || rbatt > 21 || other != 0 {
		t.Errorf("in 1 s at 50 ms: %d $RBATT, %d $RBAIR, %d other; want the same number of each, about 20", rbatt, rbair, other)
	}
	if n := len(reduced.q.GetQueueDump(false)); n != 0 {
		t.Errorf("FLARM NMEA 9600 port: %d sentences; want none", n)
	}

	time.Sleep(1500 * time.Millisecond)
	if rbatt, rbair, other := count(); rbatt+rbair+other != 0 {
		t.Errorf("at 0: sent %d $RBATT, %d $RBAIR, %d other; want nothing", rbatt, rbair, other)
	}

	slaveNMEADisplay.ShutdownFunc()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the loop still runs 3 s after ShutdownFunc")
	}
}

// SlaveNMEADisplay_SleepMs defaults to 1000 ms, 1 Hz, also for a stratux.conf
// written before the setting existed; a stored value, 0 included, is kept.
func TestSlaveNMEADisplaySetting(t *testing.T) {
	if !inChild(t) {
		return
	}
	for _, c := range []struct {
		conf string
		want int
	}{
		{`{"RadarRange": 5}`, 1000},
		{`{"SlaveNMEADisplay_SleepMs": 0}`, 0},
		{`{"SlaveNMEADisplay_SleepMs": 100}`, 100},
	} {
		if err := os.WriteFile(configLocation, []byte(c.conf), 0644); err != nil {
			t.Fatal(err)
		}
		readSettings()
		if got := globalSettings.SlaveNMEADisplay_SleepMs; got != c.want {
			t.Errorf("stratux.conf %s: SlaveNMEADisplay_SleepMs %d; want %d", c.conf, got, c.want)
		}
	}
}
