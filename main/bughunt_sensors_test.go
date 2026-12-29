package main

import (
	"net/http/httptest"
	"sync"
	"testing"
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
