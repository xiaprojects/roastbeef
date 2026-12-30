package main

import (
	"testing"
)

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
