package main

import (
	"testing"
	"time"
)

// Symptom: with no pressure sensor (or a failed one), traffic from an external FLARM or
// from OGN is shown at the wrong relative height by the geoid separation, about 150 ft
// too low in Italy; the alarm level uses the same number.
// Cause: main/flarm-nmea.go:492 and main/ogn.go:290-291 store an MSL altitude with
// AltIsGNSS set, and computeRelativeVertical (flarm-nmea.go:105) subtracts ownship's
// height above the ellipsoid from it.
// Authority: arithmetic: a FLARM target 61 m above must be sent on as 61 m above.
// Issue: #283
func TestBugTrafficRelativeHeightWithoutBaro(t *testing.T) {
	noBaro := func() {
		withTrafficState(t)
		ownshipAt(43, 12, 3000)
		mySituation.BaroLastMeasurementTime = time.Time{}
		mySituation.GPSGeoidSep = 150
		mySituation.GPSHeightAboveEllipsoid = 3150
	}
	noBaro()
	flarmIn(t, "PFLAA,0,1732,-1000,61,1,4B1A2C,270,,51,2.5,8")
	if got := computeRelativeVertical(traffic[0x4B1A2C]); got < 60 || got > 62 {
		t.Errorf("FLARM target 61 m above ownship: relative vertical %d m", got)
	}
	noBaro()
	// 3200 ft MSL = 975.36 m
	parseOgnMessage(`{"sys":"OGN","addr":"4B1A2D","addr_type":1,"acft_type":"1","lat_deg":43.01,"lon_deg":12.0,"alt_msl_m":975.36}`, true)
	if got := computeRelativeVertical(traffic[0x4B1A2D]); got < 60 || got > 62 {
		t.Errorf("OGN target 61 m above ownship: relative vertical %d m", got)
	}
}
