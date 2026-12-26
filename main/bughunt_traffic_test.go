package main

import (
	"math"
	"strings"
	"testing"
	"time"
)

// Symptom: with APRS enabled, internet traffic south of the equator or west of Greenwich
// is placed up to two degrees away, or dropped by the 50 km plausibility check.
// Cause: main/ogn-aprs.go:196 and :211 negate the whole degrees only, then :241-242 add
// the minutes with a positive sign: 1 deg 30' W becomes -0.5 instead of -1.5.
// Authority: APRS 1.0.1 ch. 6 (ddmm.mmN/S, dddmm.mmE/W); FHA-TRF-1/2.
// Issue: #278
func TestBugTrafficAPRSSouthAndWest(t *testing.T) {
	for _, c := range []struct {
		pos      string
		lat, lng float64
	}{
		{"4730.00N/00130.00E", 47.5, 1.5},
		{"4730.00N/00130.00W", 47.5, -1.5}, // Nantes, France
		{"5130.00N/00030.00W", 51.5, -0.5}, // west of London
		{"3330.00S/01830.00E", -33.5, 18.5},
	} {
		withTrafficState(t)
		parseAprsMessage("FLRDD8F12>APRS,qAS,TEST:/120000h"+c.pos+"'090/060/A=003000 !W00! id06DD8F12", true)
		ti, ok := traffic[1<<24|0xDD8F12]
		if !ok {
			t.Fatalf("%s: no target", c.pos)
		}
		if math.Abs(float64(ti.Lat)-c.lat) > 1e-4 || math.Abs(float64(ti.Lng)-c.lng) > 1e-4 {
			t.Errorf("%s: target at %.4f %.4f; want %.4f %.4f", c.pos, ti.Lat, ti.Lng, c.lat, c.lng)
		}
	}
}

// Symptom: an aircraft with a Mode S transponder (no ADS-B position) and a FLARM using its
// ICAO address stays bearingless for as long as its transponder is heard, although the
// FLARM connected to RB-01 gives its position every second.
// Cause: main/flarm-nmea.go:649 (PFLAA) and :569 (PFLAU) discard the FLARM report when the
// target was heard on 1090 under 5 s ago, without checking that 1090 gave a position.
// Authority: the comment at the site ("1090ES has much less delay, so we prefer that")
// presumes a 1090 position to prefer; RB-HLR-TRF-060/070; FHA-TRF-1.
// Issue: #272
func TestBugTrafficFlarmPositionLostToModeS(t *testing.T) {
	for _, in := range []string{
		"PFLAA,0,1732,-1000,61,1,4B1A2C,270,,51,2.5,8",
		"PFLAU,1,1,2,1,2,30,2,61,2000,4B1A2C",
	} {
		run := trafficCycleAt(t)
		parseDump1090Message(`{"Icao_addr":4921900,"DF":4,"SignalLevel":0.001,"Alt":3200,"Position_valid":false,"Speed_valid":false}`)
		run()
		if ti, ok := traffic[0x4B1A2C]; !ok || ti.Position_valid {
			t.Fatalf("setup: %v %+v; want a Mode S target without position", ok, ti)
		}
		flarmIn(t, in)
		if ti := traffic[0x4B1A2C]; !ti.Position_valid {
			t.Errorf("%s: target still has no position; want the FLARM position", in)
		}
	}
}

// Symptom: until the first GPS fix, on a unit with no stored last position and a pressure
// altitude under 500 ft, every second a PFLAU reports a level 3 collision alarm at 0 m
// from aircraft 000000, with no traffic at all.
// Cause: main/flarm-nmea.go:55: the empty "no alarm" target (0N 0E, 0 ft) that
// sendTrafficUpdates passes (traffic.go:442) is measured against ownship, also 0N 0E.
// Authority: FLARM data port ICD, AlarmLevel 0 = no alarm; TestPFLAUReportsTheMost-
// ThreateningTarget states the no-alarm form; FHA-TRF-2 (ghost target).
// Issue: #279
func TestBugTrafficPFLAUAlarmWithoutTraffic(t *testing.T) {
	withTrafficState(t)
	run := captureTrafficOutputs(t)
	mySituation.BaroPressureAltitude = 100
	mySituation.BaroLastMeasurementTime = stratuxClock.Time
	for _, s := range run().flarm {
		if f := nmeaFields(t, s); f[0] == "PFLAU" && f[5] != "0" {
			t.Errorf("no traffic, no GPS: sent %q; want alarm level 0", strings.TrimSpace(s))
		}
	}
}

// Symptom: a Mode S aircraft that is no longer received stays on the FLARM display (and on
// the EstimateBearinglessDist ring) at its last distance and altitude for up to 60 s.
// Cause: main/traffic.go:358 selects the nearest bearingless target without isCurrent,
// which every other output of the cycle checks; only the 60 s table expiry ends it.
// Authority: RB-SYS-SYS-020 (stale data not shown as current), and the 6 s and 25 s
// currency limits of RB-HLR-TRF-150/160. The target below is older than both.
// Issue: #273
func TestBugTrafficStaleBearinglessTarget(t *testing.T) {
	run := trafficCycleAt(t)
	heardModeS(0x3003E3, 50*time.Second, 3000, 3200)
	if s := run().pflaa("3003E3"); s != "" {
		t.Errorf("target last heard 50 s ago sent as current: %q", strings.TrimSpace(s))
	}
}

// Symptom: while RB has an attitude but no heading, a Levil AHRS client (XCSoar) is told a
// tenth of the ground track: 27 degrees when flying west. The turn rate substitute has
// the same error.
// Cause: main/flarm-nmea.go:438 and :440: the GPS substitutes are not multiplied by 10 as
// the AHRS values at :449 and :455 are.
// Authority: $RPYL carries tenths of a degree, stated and pinned by
// TestLevilAHRSReportCarriesAChecksum. (That a GPS track is only a substitute is a known
// TODO at the site; its scale is not.)
// Issue: #284
func TestBugTrafficRPYLFallbackScale(t *testing.T) {
	withTrafficState(t)
	send := captureFlarmOutput(t)
	ownshipAt(43, 12, 3000)
	globalStatus.IMUConnected = true
	withAttitudeSource(t, ATT_SRC_INTERNAL)
	publishAttitudeLocked(0, 0, 3276.7, stratuxClock.Time) // heading not available
	mySituation.AHRSTurnRate = 3276.7
	mySituation.GPSTrueCourse, mySituation.GPSTurnRate = 270, 3
	if !isAHRSInvalidValue(mySituation.AHRSGyroHeading) {
		t.Fatal("setup: heading should be the invalid value")
	}
	makeAHRSLevilReport()
	sent := send()
	if len(sent) != 1 {
		t.Fatalf("sent %q; want one RPYL", sent)
	}
	if f := nmeaFields(t, sent[0]); f[3] != "2700" || f[5] != "30" {
		t.Errorf("RPYL heading %s turn rate %s; want 2700 and 30 tenths (track 270, 3 deg/s)", f[3], f[5])
	}
}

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
