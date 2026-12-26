package main

import (
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Symptom: G-meter reset pressed while no source gives the load factor (IMU lost or not up
// yet): the maximum reads 3276.7 g, and stays there once the load factor is back.
// Cause: main/sensors.go ResetAHRSGLoad copies AHRSGLoad without looking for ahrs.Invalid,
// and updateGLoadExtremesLocked (main/attitudesource.go) only ever raises the maximum.
// Authority: RB-HLR-ATT-190 (reset to the current load factor), RB-HLR-ATT-380 (not
// available, not a value); resetGLoadExtremesLocked shows the intended empty state.
// Issue: #287
func TestBugSensorsGMeterResetWithoutLoad(t *testing.T) {
	sit := mySituation
	t.Cleanup(func() { mySituation = sit })
	mySituation.muAttitude = &sync.Mutex{}

	mySituation.muAttitude.Lock()
	blankLoadLocked()
	resetGLoadExtremesLocked()
	mySituation.muAttitude.Unlock()
	handleResetGMeter(httptest.NewRecorder(), httptest.NewRequest("POST", "/resetGMeter", nil))
	mySituation.muAttitude.Lock()
	for _, g := range []float64{1.0, 1.3, 0.9} { // the load factor is back
		mySituation.AHRSGLoad = g
		updateGLoadExtremesLocked(g)
	}
	mySituation.muAttitude.Unlock()
	if mySituation.AHRSGLoadMin != 0.9 || mySituation.AHRSGLoadMax != 1.3 {
		t.Errorf("g min/max %.1f/%.1f after loads of 1.0, 1.3, 0.9; want 0.9/1.3", mySituation.AHRSGLoadMin, mySituation.AHRSGLoadMax)
	}
}

// Symptom: with the IMU turned off in the settings, MagBody keeps its last vector with
// Valid true for good (GY-85, BMI270, BMI088 and the other polled IMUs, which still give a
// sample after Close; the MPU, ICM-20948 and BMX160 give an error, which clears it): an EFIS fed from it shows a frozen heading as a working compass.
// Cause: main/managementinterface.go "IMU_Sensor_Enabled" and the inner loop of
// sensorAttitudeSender (main/sensors.go) end the reading without invalidateIMUOutputs.
// Authority: the comment of invalidateIMUOutputs ("used when there is no IMU to read") and
// the hazard of RB-HLR-ATT-380, found on the 2026-11-28 flight.
// Issue: #286
func TestBugSensorsMagBodyAfterIMUOff(t *testing.T) {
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
	mySituation.Magnetometer = MagnetometerData{MagMinX: -50, MagMaxX: 50, MagMinY: -50, MagMaxY: 50, MagMinZ: -50, MagMaxZ: 50}
	imu := &loopIMU{f: fakeIMU{g: globalSettings.D, a: [3]float64{0, 0, 1}, m: [3]float64{20, -15, 40}}}
	myIMUReader = imu
	globalStatus.IMUConnected = true
	go attitudeSourceManager()
	go sensorAttitudeSender()
	valid := func() bool {
		MagnetometerDataMutex.Lock()
		defer MagnetometerDataMutex.Unlock()
		return mySituation.MagBody.Valid
	}
	imu.wait(t, 20)
	if !valid() {
		t.Fatal("no MagBody with a running IMU")
	}
	handleSettingsSetRequest(httptest.NewRecorder(),
		httptest.NewRequest("POST", "/setSettings", strings.NewReader(`{"IMU_Sensor_Enabled":false}`)))
	time.Sleep(3 * time.Second)
	if globalStatus.IMUConnected || !imu.closed {
		t.Fatal("the IMU was not turned off")
	}
	if valid() {
		t.Errorf("MagBody %+v still valid 3 s after the IMU was turned off", mySituation.MagBody)
	}
}

// Symptom: a GPS sentence parsed while the barometer or the IMU writes puts their previous
// values back, so an update is lost - for a one-off write, such as a source marked lost,
// for good.
// Cause: main/gps.go processNMEALine copies the whole of mySituation and writes the whole
// of it back holding muGPS alone; the barometer fields belong to muBaro, the attitude to
// muAttitude. RMC, GGA, GSA and GST all do it.
// Authority: the locks of SituationData (main/gps.go): muBaro guards the Baro fields.
// Issue: #295
func TestBugSensorsNMEAOverwritesBaro(t *testing.T) {
	withGPSState(t)
	mu := mySituation.muBaro
	t.Cleanup(func() { mySituation.muBaro = mu })
	muBaro := &sync.Mutex{}
	mySituation.muBaro = muBaro

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 20000; i++ {
			nmea("GPGGA,123519,4807.038,N,01131.000,E,1,08,0.9,545.4,M,46.9,M,,")
		}
	}()
	lost, writes := 0, 0
	for alt := float32(1); ; alt++ {
		muBaro.Lock()
		if writes > 0 && mySituation.BaroPressureAltitude != alt-1 {
			lost++
		}
		mySituation.BaroPressureAltitude = alt
		muBaro.Unlock()
		writes++
		select {
		case <-done:
			if lost > 0 {
				t.Errorf("%d of %d pressure altitudes, written holding muBaro, were overwritten with an older one", lost, writes)
			}
			return
		case <-time.After(20 * time.Microsecond):
		}
	}
}

// Symptom: GpsManualChip "ublox6" is accepted but the receiver is never configured: it
// stays at its 1 Hz default, with none of the messages and the baud rate asked for.
// Cause: main/gps.go initGPSSerial: `case "ublox6":` is empty, and Go does not fall through
// to `case "ublox7":`, so GPS_detected_type stays 0.
// Authority: docs/hardware/gps.md and docs/settings-reference.md list ublox6; the code
// logs "ublox 6 or 7", and /dev/ublox6 is configured as GPS_TYPE_UBX6or7.
// Issue: #289
func TestBugSensorsManualUblox6(t *testing.T) {
	set, detected := globalSettings, globalStatus.GPS_detected_type
	t.Cleanup(func() { globalSettings, globalStatus.GPS_detected_type = set, detected })
	globalSettings.GpsManualConfig = true
	globalSettings.GpsManualDevice = t.TempDir() + "/none" // the type is chosen before the port is opened
	globalSettings.GpsManualTargetBaud = 115200
	for _, chip := range []string{"ublox7", "ublox6"} {
		globalSettings.GpsManualChip = chip
		globalStatus.GPS_detected_type = 0
		initGPSSerial()
		if got := globalStatus.GPS_detected_type & 0x0f; got != GPS_TYPE_UBX6or7 {
			t.Errorf("GpsManualChip %q: receiver type %d; want %d, u-blox 6 or 7", chip, got, GPS_TYPE_UBX6or7)
		}
	}
}
