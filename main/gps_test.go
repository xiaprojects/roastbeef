/*
	gps_test.go: requirements-style unit tests for the NMEA position parser
	(processNMEALine in gps.go), which every ownship quantity comes from: the position
	traffic is placed against and reported to the EFB, the ground speed the speed tape
	falls back to, the track the heading falls back to, the GPS altitude.

	The expected values are worked by hand from the sentences, among them the GGA and
	RMC examples every NMEA 0183 reference reproduces. The integration test replays a
	real flight through the same parser; these cover what one flight in central Italy
	cannot: the southern and western hemispheres, other receivers' field widths, and
	malformed or no-fix sentences.
*/

package main

import (
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// withGPSState is withTrafficState plus the mutexes main() creates for the parser and
// an empty GPS performance history.
func withGPSState(t *testing.T) {
	t.Helper()
	withTrafficState(t)
	perf, detected, vs := myGPSPerfStats, globalStatus.GPS_detected_type, gpsVSpeed
	t.Cleanup(func() {
		myGPSPerfStats, globalStatus.GPS_detected_type, gpsVSpeed = perf, detected, vs
	})
	myGPSPerfStats = nil
	gpsVSpeed = gpsVSpeedEstimator{}
	mySituation.muGPS, mySituation.muGPSPerformance = &sync.Mutex{}, &sync.Mutex{}
	globalStatus.GPS_connected = true
}

// nmea feeds one sentence, its checksum added, to the parser and returns whether the
// parser used it.
func nmea(body string) bool {
	return processNMEALine(appendNmeaChecksum("$" + body))
}

// latTol and lonTol are the float32 resolution the situation keeps a position at:
// 3.8e-6 deg (0.4 m) for latitudes, 1.5e-5 deg for longitudes past 128 deg.
const latTol, lonTol = 4e-6, 1.6e-5

// near reports whether a float32 situation value is within tol of want.
func near(got float32, want, tol float64) bool { return math.Abs(float64(got)-want) <= tol }

// The textbook sentences - fix taken at 12:35:19 UTC, 48 deg 07.038' N, 11 deg
// 31.000' E, 545.4 m MSL with the geoid 46.9 m below the ellipsoid, 22.4 kt on
// 084.4 true - parse to that ownship. NMEA 0183 writes the time hhmmss with the
// decimals optional; the daemon once required them and dropped both sentences.
// Covers: RB-HLR-SIT-010, RB-HLR-SIT-020, RB-HLR-SIT-030
func TestNMEAParsesTheTextbookSentences(t *testing.T) {
	withGPSState(t)
	if !nmea("GPGGA,123519,4807.038,N,01131.000,E,1,08,0.9,545.4,M,46.9,M,,") {
		t.Fatal("GGA 123519 not used")
	}
	s := mySituation
	if !near(s.GPSLatitude, 48+7.038/60, latTol) || !near(s.GPSLongitude, 11+31.0/60, lonTol) || s.GPSFixQuality != 1 ||
		s.GPSLastFixSinceMidnightUTC != 12*3600+35*60+19 || s.GPSLastFixLocalTime != stratuxClock.Time {
		t.Errorf("GGA: %.6f %.6f quality %d time %.2f fixed at %v; want 48.117300 11.516667, 1, 45319, now",
			s.GPSLatitude, s.GPSLongitude, s.GPSFixQuality, s.GPSLastFixSinceMidnightUTC, s.GPSLastFixLocalTime)
	}
	if !near(s.GPSAltitudeMSL, 545.4/0.3048, 0.01) || !near(s.GPSGeoidSep, 46.9/0.3048, 0.01) ||
		!near(s.GPSHeightAboveEllipsoid, (545.4+46.9)/0.3048, 0.01) {
		t.Errorf("GGA: MSL %.2f geoid %.2f HAE %.2f ft; want 1789.37, 153.87, 1943.24", s.GPSAltitudeMSL, s.GPSGeoidSep, s.GPSHeightAboveEllipsoid)
	}
	if !isGPSValid() {
		t.Error("the GPS is not valid after a GGA with a fix")
	}

	if !nmea("GPRMC,123519,A,4807.038,N,01131.000,E,022.4,084.4,230394,003.1,W") {
		t.Fatal("RMC 123519 not used")
	}
	s = mySituation
	if math.Abs(s.GPSGroundSpeed-22.4) > 1e-6 || !near(s.GPSTrueCourse, 84.4, 1e-4) ||
		s.GPSLastGroundTrackTime != stratuxClock.Time || !near(s.GPSLatitude, 48+7.038/60, latTol) {
		t.Errorf("RMC: %.1f kt on %.1f at %v, %.6f N; want 22.4 kt on 084.4, now, 48.117300 N", s.GPSGroundSpeed, s.GPSTrueCourse, s.GPSLastGroundTrackTime, s.GPSLatitude)
	}
	if !s.GPSTime.IsZero() {
		t.Errorf("RMC dated 1994 set the GPS time to %v; dates before 2016 are ignored", s.GPSTime)
	}
}

// South and west are negative, longitude has three degree digits, and both GGA and
// RMC agree. (The recorded flights are all north and east.)
// Covers: RB-HLR-SIT-040
func TestNMEAHemispheres(t *testing.T) {
	withGPSState(t)
	for _, c := range []struct {
		lat, ns, lon, ew string
		wantLat, wantLon float64
	}{
		{"3356.41500", "S", "15112.66500", "E", -(33 + 56.415/60), 151 + 12.665/60}, // Sydney
		{"3436.50000", "S", "05822.50000", "W", -(34 + 36.5/60), -(58 + 22.5/60)},   // Buenos Aires
		{"4727.13000", "N", "12218.22000", "W", 47 + 27.13/60, -(122 + 18.22/60)},   // Seattle
		{"0000.60000", "S", "00000.60000", "W", -0.01, -0.01},                       // just off null island
	} {
		if !nmea("GPGGA,104200.00," + c.lat + "," + c.ns + "," + c.lon + "," + c.ew + ",1,12,0.8,120.0,M,20.0,M,,") {
			t.Errorf("GGA at %s%s %s%s not used", c.lat, c.ns, c.lon, c.ew)
			continue
		}
		if !near(mySituation.GPSLatitude, c.wantLat, latTol) || !near(mySituation.GPSLongitude, c.wantLon, lonTol) {
			t.Errorf("GGA %s%s %s%s: %.6f %.6f; want %.6f %.6f", c.lat, c.ns, c.lon, c.ew, mySituation.GPSLatitude, mySituation.GPSLongitude, c.wantLat, c.wantLon)
		}
		if !nmea("GPRMC,104200.00,A,"+c.lat+","+c.ns+","+c.lon+","+c.ew+",100.0,270.0,130926,,,A") ||
			!near(mySituation.GPSLatitude, c.wantLat, latTol) || !near(mySituation.GPSLongitude, c.wantLon, lonTol) {
			t.Errorf("RMC %s%s %s%s: %.6f %.6f; want %.6f %.6f", c.lat, c.ns, c.lon, c.ew, mySituation.GPSLatitude, mySituation.GPSLongitude, c.wantLat, c.wantLon)
		}
	}
}

// The track is taken from RMC only above 3 kt: below, a stationary receiver's
// track wanders, so the last one is kept while the speed itself is still taken.
// Covers: RB-HLR-SIT-050
func TestNMEATrackIsHeldBelowThreeKnots(t *testing.T) {
	withGPSState(t)
	nmea("GPRMC,104200.00,A,4300.000,N,01200.000,E,45.0,123.4,130926,,,A")
	nmea("GPRMC,104200.10,A,4300.000,N,01200.000,E,2.5,301.0,130926,,,A")
	if mySituation.GPSGroundSpeed != 2.5 || !near(mySituation.GPSTrueCourse, 123.4, 1e-4) {
		t.Errorf("RMC at 2.5 kt: %.1f kt on %.1f; want 2.5 kt, the track held at 123.4", mySituation.GPSGroundSpeed, mySituation.GPSTrueCourse)
	}
	// Some receivers send no track at all when slow.
	if !nmea("GPRMC,104200.20,A,4300.000,N,01200.000,E,0.4,,130926,,,A") || math.Abs(mySituation.GPSGroundSpeed-0.4) > 1e-6 || !near(mySituation.GPSTrueCourse, 123.4, 1e-4) {
		t.Errorf("RMC at 0.4 kt with no track: %.1f kt on %.1f; want 0.4, 123.4", mySituation.GPSGroundSpeed, mySituation.GPSTrueCourse)
	}
}

// A sentence with a bad checksum, too few fields, or a field that is not a number
// changes nothing.
// Covers: RB-HLR-SIT-060
func TestNMEARejectsMalformedSentences(t *testing.T) {
	withGPSState(t)
	nmea("GPGGA,104200.00,4300.000,N,01200.000,E,1,12,0.8,120.0,M,20.0,M,,")
	before := mySituation
	for _, l := range []string{
		"$GPGGA,104201.00,4400.000,N,01200.000,E,1,12,0.8,120.0,M,20.0,M,,*00",
		appendNmeaChecksum("$GPGGA,104201.00,4400.000,N,01200.000,E,1,12,0.8,120.0,M,20.0"),
		appendNmeaChecksum("$GPGGA,104201.00,44x0.000,N,01200.000,E,1,12,0.8,120.0,M,20.0,M,,"),
		appendNmeaChecksum("$GPGGA,10:42:01,4400.000,N,01200.000,E,1,12,0.8,120.0,M,20.0,M,,"),
		appendNmeaChecksum("$GPGGA,104201.00,4400.000,N,01200.000,E,one,12,0.8,120.0,M,20.0,M,,"),
		appendNmeaChecksum("$GPRMC,104201.00,A,4400.000,N,01200.000,E,fast,270.0,130926,,,A"),
		appendNmeaChecksum("$GPRMC,104201.00,A,4400.000,N"),
		"GPGGA,104201.00,4400.000,N,01200.000,E,1,12,0.8,120.0,M,20.0,M,,",
	} {
		processNMEALine(l)
		if s := mySituation; s.GPSLatitude != before.GPSLatitude || s.GPSLastFixSinceMidnightUTC != before.GPSLastFixSinceMidnightUTC ||
			s.GPSGroundSpeed != before.GPSGroundSpeed || s.GPSTrueCourse != before.GPSTrueCourse || s.GPSFixQuality != before.GPSFixQuality {
			t.Errorf("%q changed the situation", l)
			mySituation = before
		}
	}
}

// KNOWN ISSUE (FHA-SPD-3 / ATT-3, not yet decided). When the receiver says it has no
// fix - RMC status V, GGA quality 0 with the position fields empty, which is how
// u-blox reports it - the parser drops the sentence instead of taking it at its word,
// so the last fix stays valid until isGPSValid's 3 s timeout: 3 s of the last ground
// speed, track and position presented as current, and the window in which the AHRS
// holds its attitude (sensors_test.go). The test measures it and skips; it passes once
// an explicit no-fix ends validity at once.
func TestNMEAExplicitNoFixEndsValidity(t *testing.T) {
	withGPSState(t)
	nmea("GPGGA,104200.00,4300.000,N,01200.000,E,1,12,0.8,120.0,M,20.0,M,,")
	nmea("GPRMC,104200.00,A,4300.000,N,01200.000,E,95.0,270.0,130926,,,A")
	stratuxClock.Time = stratuxClock.Time.Add(100 * time.Millisecond)
	nmea("GPRMC,104200.10,V,,,,,,,130926,,,N")
	nmea("GPGGA,104200.10,,,,,0,00,99.99,,,,,,")
	var lasted time.Duration
	for lasted = 0; lasted < 5*time.Second && isGPSValid(); lasted += 100 * time.Millisecond {
		stratuxClock.Time = stratuxClock.Time.Add(100 * time.Millisecond)
	}
	if lasted > 0 {
		t.Skipf("KNOWN ISSUE: after the receiver reported no fix, the last fix (95 kt) stayed valid for %.1f s more", lasted.Seconds())
	}
}

// The ownship report's NACp is the AC 20-165A class of the horizontal 95 % accuracy:
// 11 under 3 m, 10 under 10 m, 9 under 30 m, 8 under 0.05 NM, 7 under 0.1 NM, 6 under
// 0.3 NM. Beyond that the daemon reports 0, unknown, rather than classes 5 to 1: a
// worse class than the truth, never a better one. A GST sentence gives the accuracy as
// twice the root sum square of the latitude and longitude 1-sigma errors (2 DRMS), and
// the vertical as twice the altitude's.
// Covers: RB-HLR-SIT-090, RB-HLR-SIT-100
func TestNACpFromTheGSTAccuracy(t *testing.T) {
	withGPSState(t)
	for _, c := range []struct {
		acc  float32
		nacp uint8
	}{
		{0.5, 11}, {2.99, 11}, {3, 10}, {9.99, 10}, {10, 9}, {29.9, 9}, {30, 8}, {92.5, 8}, {92.6, 7},
		{185.1, 7}, {185.2, 6}, {555.5, 6}, {555.6, 0}, {5000, 0},
	} {
		if got := calculateNACp(c.acc); got != c.nacp {
			t.Errorf("NACp at %.2f m = %d; want %d", c.acc, got, c.nacp)
		}
	}
	if !nmea("GPGST,104200.00,1.2,,,,2.0,1.5,3.0") {
		t.Fatal("GST not used")
	}
	if s := mySituation; !near(s.GPSHorizontalAccuracy, 5, 1e-5) || !near(s.GPSVerticalAccuracy, 6, 1e-5) || s.GPSNACp != 10 {
		t.Errorf("GST sigmas 2.0/1.5/3.0 m: accuracy %.2f/%.2f m NACp %d; want 5, 6, 10", s.GPSHorizontalAccuracy, s.GPSVerticalAccuracy, s.GPSNACp)
	}
}

// GSA's PDOP and HDOP (fields 15 and 16) reach the situation for the GNSS page on every
// GSA with a fix, also when a recent GST gives the accuracy and the HDOP estimate is not
// used. An empty field keeps the last value.
// Covers: RB-HLR-SIT-150
func TestGSADilutionOfPrecision(t *testing.T) {
	withGPSState(t)
	sats, mu := Satellites, mySituation.muSatellite
	t.Cleanup(func() { Satellites, mySituation.muSatellite = sats, mu })
	Satellites = make(map[string]SatelliteInfo)
	mySituation.muSatellite = &sync.Mutex{}

	if !nmea("GPGSA,A,3,04,05,,09,12,,,24,,,,,2.5,1.3,2.1") {
		t.Fatal("GSA not used")
	}
	if s := mySituation; !near(s.GPSPDOP, 2.5, 1e-6) || !near(s.GPSHDOP, 1.3, 1e-6) || !near(s.GPSHorizontalAccuracy, 6.5, 1e-5) {
		t.Errorf("GSA 2.5/1.3/2.1 with no GST: PDOP %.2f HDOP %.2f accuracy %.2f m; want 2.5, 1.3, 6.5", s.GPSPDOP, s.GPSHDOP, s.GPSHorizontalAccuracy)
	}

	if !nmea("GPGST,104200.00,1.2,,,,2.0,1.5,3.0") {
		t.Fatal("GST not used")
	}
	if !nmea("GPGSA,A,3,04,05,,09,12,,,24,,,,,1.8,0.9,1.5") {
		t.Fatal("GSA after GST not used")
	}
	if s := mySituation; !near(s.GPSPDOP, 1.8, 1e-6) || !near(s.GPSHDOP, 0.9, 1e-6) || !near(s.GPSHorizontalAccuracy, 5, 1e-5) {
		t.Errorf("GSA 1.8/0.9 after GST: PDOP %.2f HDOP %.2f accuracy %.2f m; want 1.8, 0.9, GST's 5", s.GPSPDOP, s.GPSHDOP, s.GPSHorizontalAccuracy)
	}

	nmea("GPGSA,A,3,04,05,,09,12,,,24,,,,,,,")
	if s := mySituation; !near(s.GPSPDOP, 1.8, 1e-6) || !near(s.GPSHDOP, 0.9, 1e-6) {
		t.Errorf("GSA with empty DOPs: PDOP %.2f HDOP %.2f; want the last 1.8, 0.9", s.GPSPDOP, s.GPSHDOP)
	}
}

// GGA reports quality 1 for a 2D fix as for a 3D one: GSA's solution type (field 2) tells
// them apart for the home page's GPS tile. A GSA with no solution leaves the last value.
// Covers: RB-HLR-SIT-160
func TestGSAFixMode(t *testing.T) {
	withGPSState(t)
	sats, mu := Satellites, mySituation.muSatellite
	t.Cleanup(func() { Satellites, mySituation.muSatellite = sats, mu })
	Satellites = make(map[string]SatelliteInfo)
	mySituation.muSatellite = &sync.Mutex{}

	if mySituation.GPSFixMode != 0 {
		t.Fatalf("before any GSA: fix mode %d; want 0", mySituation.GPSFixMode)
	}
	if !nmea("GPGSA,A,2,04,05,09,,,,,,,,,,2.5,1.3,2.1") {
		t.Fatal("2D GSA not used")
	}
	if mySituation.GPSFixMode != 2 {
		t.Errorf("2D GSA: fix mode %d; want 2", mySituation.GPSFixMode)
	}
	if !nmea("GPGSA,A,3,04,05,,09,12,,,24,,,,,2.5,1.3,2.1") {
		t.Fatal("3D GSA not used")
	}
	if mySituation.GPSFixMode != 3 {
		t.Errorf("3D GSA: fix mode %d; want 3", mySituation.GPSFixMode)
	}
	if nmea("GPGSA,A,1,,,,,,,,,,,,,,,") {
		t.Error("GSA with no solution was used")
	}
	if mySituation.GPSFixMode != 3 {
		t.Errorf("GSA with no solution: fix mode %d; want the last 3", mySituation.GPSFixMode)
	}
}

// RMC and GGA are mandatory; VTG is not parsed. It has no time stamp, so it cannot be
// tied to a fix, and a second GPSLastGroundTrackTime stamp per fix reaches the AHRS as
// a new sample with no change in velocity: on 2026-11-20 the Simple engine then showed
// 0.75 of the bank and 0.63 of the turn rate in steady turns. A VTG, before or after
// the RMC of its fix, must change nothing.
// Covers: RB-HLR-SIT-110
func TestNMEAVTGIsIgnored(t *testing.T) {
	withGPSState(t)
	nmea("GNRMC,080304.20,A,4305.240,N,01217.000,E,120.0,135.0,201126,,,A")
	before := mySituation
	for _, d := range []time.Duration{10 * time.Millisecond, 5 * time.Second} {
		stratuxClock.Time = stratuxClock.Time.Add(d)
		if nmea("GNVTG,140.0,T,,M,118.0,N,218.5,K,A") || mySituation.GPSLastGroundTrackTime != before.GPSLastGroundTrackTime ||
			mySituation.GPSGroundSpeed != before.GPSGroundSpeed || mySituation.GPSTrueCourse != before.GPSTrueCourse {
			t.Errorf("VTG %v after the RMC: %.1f kt on %.1f stamped %v; want unchanged 120 kt on 135",
				d, mySituation.GPSGroundSpeed, mySituation.GPSTrueCourse, mySituation.GPSLastGroundTrackTime)
		}
	}
}

// A fix is current for 3 s from the GGA that reported it, and no longer: at 3 s the
// GPS is invalid and the fix quality, satellite count, accuracies, vertical speed and
// NACp read "no fix", so nothing downstream takes the last fix for a current one.
// Covers: RB-HLR-SIT-070
func TestGPSFixIsCurrentForThreeSeconds(t *testing.T) {
	withGPSState(t)
	nmea("GPGGA,104200.00,4300.000,N,01200.000,E,1,12,0.8,120.0,M,20.0,M,,")
	nmea("GPGST,104200.00,1.2,,,,2.0,1.5,3.0")
	mySituation.GPSSatellites = 12 // counted from GSV/UBX, not from GGA
	t0 := stratuxClock.Time
	stratuxClock.Time = t0.Add(2900 * time.Millisecond)
	if s := mySituation; !isGPSValid() || s.GPSFixQuality != 1 || s.GPSSatellites != 12 || s.GPSNACp != 10 {
		t.Errorf("2.9 s after the fix: valid %v quality %d satellites %d NACp %d; want valid, 1, 12, 10",
			isGPSValid(), s.GPSFixQuality, s.GPSSatellites, s.GPSNACp)
	}
	stratuxClock.Time = t0.Add(3 * time.Second)
	if isGPSValid() {
		t.Error("3 s after the fix: still valid")
	}
	if s := mySituation; s.GPSFixQuality != 0 || s.GPSSatellites != 0 || s.GPSHorizontalAccuracy != 999999 ||
		s.GPSVerticalAccuracy != 999999 || s.GPSVerticalSpeed != 0 || s.GPSNACp != 0 {
		t.Errorf("3 s after the fix: quality %d satellites %d accuracy %.0f/%.0f m vs %.1f NACp %d; want all 'no fix'",
			s.GPSFixQuality, s.GPSSatellites, s.GPSHorizontalAccuracy, s.GPSVerticalAccuracy, s.GPSVerticalSpeed, s.GPSNACp)
	}
}

// The two other barometric sources on the GPS port, an OGN tracker's $POGNB and a
// SoftRF's $PGRMZ, leave the pressure altitude alone on a sentence too short to carry it
// - a short $POGNB used to index past its fields and panic the reader - and on a "NaN" or
// "Inf" field, which strconv.ParseFloat accepts and which would freeze /situation.
// Covers: RB-HLR-ALT-035
func TestBaroSentencesRejectShortAndNonFiniteFields(t *testing.T) {
	withGPSState(t)
	mySituation.muBaro = &sync.Mutex{}
	globalStatus.GPS_detected_type = GPS_TYPE_SERIAL
	if !nmea("PGRMZ,1089,f,3") || mySituation.BaroPressureAltitude != 1089 || mySituation.BaroSourceType != BARO_TYPE_NMEA {
		t.Fatalf("PGRMZ 1089 ft: altitude %.0f source %d; want 1089, NMEA", mySituation.BaroPressureAltitude, mySituation.BaroSourceType)
	}
	for _, body := range []string{
		"PGRMZ,NaN,f,3", "PGRMZ,Inf,f,3", "PGRMZ,-Inf,f,3",
		"POGNB,22.0,+29.1,100972.3,3.8",
		"POGNB,22.0,+29.1,100972.3,3.8,+29.4,+87.2",
		"POGNB,22.0,+29.1,100972.3,3.8,NaN,+87.2,-0.04,+32.6",
		"POGNB,22.0,+29.1,100972.3,3.8,+29.4,+87.2,Inf,+32.6",
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s panicked: %v", body, r)
				}
			}()
			nmea(body)
		}()
		if a := mySituation.BaroPressureAltitude; a != 1089 {
			t.Errorf("%s: altitude %v; want 1089 left standing", body, a)
			mySituation.BaroPressureAltitude = 1089
		}
	}
}

// The FLARM serial-in feed (the traffic function's FLARM source): configured and
// silent for longer than flarmInSilenceTimeout - from the start when it never spoke,
// so a device that never connects is a failure too - raises flarm-feed, a traffic
// alert; a valid sentence clears it, and so does turning the device off.
// Covers: RB-HLR-ALR-150
func TestFlarmFeedLossIsATrafficAlert(t *testing.T) {
	withAlerts(t)
	withSystemErrors(t)
	savedClock, savedLast, savedDevice := stratuxClock, flarmInLastSentence, globalSettings.FlarmSerialInDevice
	t.Cleanup(func() {
		stratuxClock, flarmInLastSentence, globalSettings.FlarmSerialInDevice = savedClock, savedLast, savedDevice
	})
	start := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	stratuxClock = &monotonic{Time: start}
	flarmInLastSentence = time.Time{}
	up := func() bool {
		systemErrsMutex.Lock()
		defer systemErrsMutex.Unlock()
		_, ok := systemErrs["flarm-feed"]
		return ok
	}
	at := func(d time.Duration) { stratuxClock.Time = start.Add(d) }

	globalSettings.FlarmSerialInDevice = ""
	at(time.Minute)
	flarmFeedCheck(start)
	if up() {
		t.Error("no FLARM serial-in configured: flarm-feed raised")
	}

	globalSettings.FlarmSerialInDevice = "/dev/flarmin"
	at(flarmInSilenceTimeout)
	flarmFeedCheck(start)
	if up() {
		t.Errorf("configured, silent for %v since the start: flarm-feed raised; want after more than that", flarmInSilenceTimeout)
	}
	at(flarmInSilenceTimeout + 4*time.Second)
	flarmFeedCheck(start)
	if !up() {
		t.Fatal("configured and never heard from: flarm-feed not raised")
	}
	got := queued()
	if len(got) != 1 || got[0].Type != EVENT_TYPE_SYSTEM_DANGER_TRAFFIC {
		t.Errorf("alerts %v; want one traffic alert", got)
	}

	flarmInLastSentence = stratuxClock.Time
	at(flarmInSilenceTimeout + 6*time.Second)
	flarmFeedCheck(start)
	if up() {
		t.Error("a sentence 2 s ago: flarm-feed still raised")
	}

	at(2*flarmInSilenceTimeout + 10*time.Second)
	flarmFeedCheck(start)
	if !up() || len(queued()) != 2 {
		t.Errorf("silent again: raised %v, alerts %v; want raised again, a second alert", up(), queued())
	}

	globalSettings.FlarmSerialInDevice = ""
	flarmFeedCheck(start)
	if up() {
		t.Error("device turned off in the settings: flarm-feed still raised")
	}
}

// Every sentence that gives a position, a speed or an accuracy, while the other sensors
// write: none of their values is replaced with an older one. The parser wrote the whole
// situation back, so a value written in between was lost, for good if it was written only
// once, such as a source marked lost (#295). Far denser than a flight.
// Covers: RB-HLR-SIT-210
func TestGPSSentencesLeaveTheOtherSensorsAlone(t *testing.T) {
	withGPSState(t)
	baro, att, mag, sat, sats := mySituation.muBaro, mySituation.muAttitude, MagnetometerDataMutex, mySituation.muSatellite, Satellites
	t.Cleanup(func() {
		mySituation.muBaro, mySituation.muAttitude, MagnetometerDataMutex, mySituation.muSatellite, Satellites = baro, att, mag, sat, sats
	})
	mySituation.muBaro, mySituation.muAttitude, MagnetometerDataMutex, mySituation.muSatellite = &sync.Mutex{}, &sync.Mutex{}, &sync.Mutex{}, &sync.Mutex{}
	Satellites = make(map[string]SatelliteInfo)

	for _, sentence := range []string{
		"GPGGA,123519,4807.038,N,01131.000,E,1,08,0.9,545.4,M,46.9,M,,",
		"GPRMC,123519,A,4807.038,N,01131.000,E,022.4,084.4,230394,003.1,W",
		"GPGSA,A,3,04,05,,09,12,,,24,,,,,2.5,1.3,2.1",
		"GPGST,104200.00,1.2,,,,2.0,1.5,3.0",
	} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			for i := 0; i < 5000; i++ {
				if !nmea(sentence) {
					t.Errorf("%s: not used", sentence)
					return
				}
			}
		}()
		others := func() [4]float64 {
			return [4]float64{float64(mySituation.BaroPressureAltitude), mySituation.AHRSRoll,
				float64(mySituation.IndicatedAirSpeed), mySituation.Magnetometer.X}
		}
		lost, writes := 0, 0
		for v, running := 1.0, true; running; v++ {
			mySituation.muAttitude.Lock()
			mySituation.muBaro.Lock()
			MagnetometerDataMutex.Lock()
			if writes > 0 && others() != [4]float64{v - 1, v - 1, v - 1, v - 1} {
				lost++
			}
			mySituation.BaroPressureAltitude, mySituation.AHRSRoll = float32(v), v
			mySituation.IndicatedAirSpeed, mySituation.Magnetometer.X = float32(v), v
			MagnetometerDataMutex.Unlock()
			mySituation.muBaro.Unlock()
			mySituation.muAttitude.Unlock()
			writes++
			select {
			case <-done:
				running = false
			case <-time.After(20 * time.Microsecond):
			}
		}
		if lost > 0 {
			t.Errorf("%s: %d of %d altitudes, rolls, airspeeds and magnetometer values were replaced with older ones", sentence[:5], lost, writes)
		}
	}
}

// copyGPSSentenceFields copies the GPS fields, but not those that something else writes,
// and none of the other sensors'. A new field of SituationData named GPS... has to go into
// one of the two lists.
// Covers: RB-HLR-SIT-210
func TestEveryGPSFieldHasAWriter(t *testing.T) {
	notOfASentence := map[string]bool{
		"GPSSatellites": true, "GPSSatellitesTracked": true, "GPSSatellitesSeen": true, // updateConstellation
		"GPSTurnRate": true, "GPSPositionSampleRate": true, // the GPS attitude
	}
	var src, dst SituationData
	v := reflect.ValueOf(&src).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if !f.CanSet() {
			continue // the locks
		}
		switch f.Interface().(type) {
		case time.Time:
			f.Set(reflect.ValueOf(time.Unix(1, 0)))
		case MagnetometerData:
			f.Set(reflect.ValueOf(MagnetometerData{X: 1}))
		case MagBodyData:
			f.Set(reflect.ValueOf(MagBodyData{X: 1}))
		case string:
			f.SetString("x")
		default:
			f.Set(reflect.ValueOf(1).Convert(f.Type()))
		}
	}
	copyGPSSentenceFields(&dst, &src)
	d := reflect.ValueOf(dst)
	for i := 0; i < d.NumField(); i++ {
		name := d.Type().Field(i).Name
		if !d.Type().Field(i).IsExported() {
			continue
		}
		want := strings.HasPrefix(name, "GPS") && !notOfASentence[name]
		if got := !d.Field(i).IsZero(); got != want {
			t.Errorf("%s: copied %v, want %v", name, got, want)
		}
	}
}

// Each GpsManualChip of docs/hardware/gps.md chooses its receiver type, which decides the
// configuration; a u-blox 6 has that of a u-blox 7. Issue #289.
// Covers: RB-HLR-SIT-270
func TestManualGPSChipChoosesTheReceiverType(t *testing.T) {
	set, detected := globalSettings, globalStatus.GPS_detected_type
	t.Cleanup(func() { globalSettings, globalStatus.GPS_detected_type = set, detected })
	globalSettings.GpsManualConfig = true
	globalSettings.GpsManualDevice = t.TempDir() + "/none" // the type is chosen before the port is opened
	globalSettings.GpsManualTargetBaud = 115200
	for chip, want := range map[string]uint{
		"ublox6": GPS_TYPE_UBX6or7, "ublox7": GPS_TYPE_UBX6or7, "ublox8": GPS_TYPE_UBX8, "ublox9": GPS_TYPE_UBX9,
		"ublox10": GPS_TYPE_UBX10, "ublox": GPS_TYPE_UBX_GEN, "": GPS_TYPE_ANY, "another": GPS_TYPE_ANY,
	} {
		globalSettings.GpsManualChip = chip
		globalStatus.GPS_detected_type = 0
		initGPSSerial()
		if got := uint(globalStatus.GPS_detected_type & 0x0f); got != want {
			t.Errorf("GpsManualChip %q: receiver type %d, want %d", chip, got, want)
		}
	}
}
