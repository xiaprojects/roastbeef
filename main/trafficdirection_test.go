package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Traffic without a direction (issue #404): a source that sends no track must not make a target that flies north.
// A track of 0 that was sent is north, and stays so.

func onlyTarget(t *testing.T) TrafficInfo {
	t.Helper()
	if len(traffic) != 1 {
		t.Fatalf("%d targets; want 1", len(traffic))
	}
	for _, ti := range traffic {
		return ti
	}
	return TrafficInfo{}
}

// $PFLAA: the track and the ground speed can each be empty.
// Covers: RB-HLR-TRF-370, RB-HLR-TRF-371
func TestFlarmTargetWithoutATrackOrASpeed(t *testing.T) {
	for _, c := range []struct {
		track, speed     string
		known, speedSent bool
	}{{"270", "51", true, true}, {"0", "51", true, true}, {"", "51", false, true}, {"270", "", true, false}, {"", "", false, false}, {"0", "0", true, true}} {
		withTrafficState(t)
		ownshipAt(43, 12, 3000)
		flarmIn(t, "PFLAA,0,1732,-1000,61,1,4B1A2C!HBXYZ,"+c.track+",,"+c.speed+",2.5,8")
		ti := onlyTarget(t)
		if ti.Track_valid != c.known || ti.Speed_valid != c.speedSent || ti.Last_speed.IsZero() == c.speedSent {
			t.Errorf("track %q speed %q: track valid %v, speed valid %v at %v; want %v, %v", c.track, c.speed, ti.Track_valid, ti.Speed_valid, ti.Last_speed, c.known, c.speedSent)
		}
	}
	// a target that stops sending its direction
	withTrafficState(t)
	ownshipAt(43, 12, 3000)
	flarmIn(t, "PFLAA,0,1732,-1000,61,1,4B1A2C!HBXYZ,270,,51,2.5,8")
	flarmIn(t, "PFLAU,1,1,2,1,0,-30,2,61,2000,4B1A2C") // has none by design: it comes with the PFLAA of the same second
	if ti := onlyTarget(t); !ti.Track_valid || ti.Track != 270 {
		t.Errorf("after PFLAU: %v %.0f; want still 270", ti.Track_valid, ti.Track)
	}
	flarmIn(t, "PFLAA,0,1732,-1000,61,1,4B1A2C!HBXYZ,,,51,2.5,8")
	if ti := onlyTarget(t); ti.Track_valid {
		t.Errorf("the track is no longer sent: still valid at %.0f", ti.Track)
	}
}

// Covers: RB-HLR-TRF-370
func TestPFLAUAloneHasNoDirection(t *testing.T) {
	withTrafficState(t)
	ownshipAt(43, 12, 3000)
	flarmIn(t, "PFLAU,1,1,2,1,0,-30,2,61,2000,4B1A2C")
	if ti := onlyTarget(t); ti.Track_valid || !ti.Position_valid {
		t.Errorf("track valid %v, position %v; want a position without a direction", ti.Track_valid, ti.Position_valid)
	}
}

// Covers: RB-HLR-TRF-370
func TestCotOgnAndAisWithoutADirection(t *testing.T) {
	withTrafficState(t)
	ownshipAt(43, 12, 3000)
	for _, c := range []struct {
		track string
		known bool
	}{{`<track speed="50" course="90"/>`, true}, {`<track speed="50"/>`, false}, {`<track speed="50" course="0"/>`, true}, {``, false}, {`<track speed="50" course="NaN"/>`, false}} {
		processCotMessage(`<event uid="X"><point lat="43.1" lon="12.1" hae="900"/><detail>` + c.track + `</detail></event>`)
		if ti := onlyTarget(t); ti.Track_valid != c.known {
			t.Errorf("CoT %q: valid %v; want %v", c.track, ti.Track_valid, c.known)
		}
	}
	withTrafficState(t)
	ownshipAt(43, 12, 3000)
	for _, c := range []struct {
		track string
		known bool
	}{{`,"track_deg":90.0`, true}, {``, false}, {`,"track_deg":0.0`, true}} {
		parseOgnMessage(`{"sys":"OGN","addr":"4B1A2D","addr_type":1,"acft_type":"1","lat_deg":43.01,"lon_deg":12.0,"alt_msl_m":1143,"speed_mps":30`+c.track+`}`, true)
		if ti := onlyTarget(t); ti.Track_valid != c.known {
			t.Errorf("OGN %q: valid %v; want %v", c.track, ti.Track_valid, c.known)
		}
	}
	withTrafficState(t)
	ownshipAt(43, 12, 3000)
	parseAprsMessage("FLRDD8F12>APRS,qAS,TEST:/120000h4312.34N/01156.78E'090/060/A=003000 !W00! id06DD8F12", true)
	if ti := onlyTarget(t); !ti.Track_valid || ti.Track != 90 {
		t.Errorf("APRS 090/060: valid %v %.0f", ti.Track_valid, ti.Track)
	}
}

// 1090: the direction comes in the velocity messages only.
// Covers: RB-HLR-TRF-370
func TestES1090Direction(t *testing.T) {
	withTrafficState(t)
	ownshipAt(43, 12, 3000)
	es := func(rest string) TrafficInfo {
		parseDump1090Message(`{"Icao_addr":3957933,"DF":17,"CA":5,` + rest + `,"Timestamp":"2026-09-13T10:12:06.742Z"}`)
		return onlyTarget(t)
	}
	position := `"TypeCode":11,"SubtypeCode":0,"Alt":20550,"Speed_valid":false,"Lat":43.063473,"Lng":12.082868,"Position_valid":true`
	if ti := es(position); ti.Track_valid || !ti.Position_valid {
		t.Errorf("a position alone: track valid %v", ti.Track_valid)
	}
	for _, c := range []struct {
		velocity string
		known    bool
	}{{`"Speed_valid":true,"Speed":457,"Track":171`, true}, {`"Speed_valid":true,"Speed":457`, false}, {`"Speed_valid":true,"Speed":457,"Track":0`, true}, {`"Speed_valid":false`, false}} {
		if ti := es(`"TypeCode":19,"SubtypeCode":1,` + c.velocity); ti.Track_valid != c.known {
			t.Errorf("velocity %s: track valid %v; want %v", c.velocity, ti.Track_valid, c.known)
		}
		if ti := es(position); ti.Track_valid != c.known {
			t.Errorf("a position after %s: track valid %v; want %v", c.velocity, ti.Track_valid, c.known)
		}
	}
}

// UAT: in flight the two velocities, both 0 is no direction; on the ground the field says itself if it has one.
// Covers: RB-HLR-TRF-370
func TestUATDirection(t *testing.T) {
	for _, tt := range []byte{0, 1, 2, 3} {
		withTrafficState(t)
		parseInput(withUATByte(uatGround, 13, func(b byte) byte { return b&0xFC | tt }))
		if ti := onlyTarget(t); ti.Track_valid != (tt != 0) {
			t.Errorf("ground, type %d: track valid %v; want %v", tt, ti.Track_valid, tt != 0)
		}
	}
	velocity := func(ns, ew int) TrafficInfo { // the fields as sent: 0 not known, else speed + 1
		withTrafficState(t)
		line := withUATByte(uatGround, 12, func(byte) byte { return byte(ns >> 6) })
		line = withUATByte(line, 13, func(byte) byte { return byte(ns<<2) | byte(ew>>9) })
		line = withUATByte(line, 14, func(byte) byte { return byte(ew >> 1) })
		parseInput(withUATByte(line, 15, func(b byte) byte { return b&0x7F | byte(ew&1)<<7 }))
		return onlyTarget(t)
	}
	for _, c := range []struct {
		ns, ew int
		known  bool
	}{{101, 1, true}, {1, 101, true}, {1, 1, false}, {0, 101, false}, {101, 0, false}} {
		if ti := velocity(c.ns, c.ew); ti.OnGround || ti.Track_valid != c.known {
			t.Errorf("north %d east %d: track valid %v, on ground %v; want %v", c.ns, c.ew, ti.Track_valid, ti.OnGround, c.known)
		}
	}
	if ti := velocity(101, 1); ti.Track != 0 {
		t.Errorf("due north: %.0f", ti.Track)
	}
}

// What leaves the daemon: a GDL90 report says that its track is not valid, a $PFLAA leaves it empty.
// Covers: RB-HLR-TRF-372
func TestOutputsSayThatTheDirectionIsNotKnown(t *testing.T) {
	withTrafficState(t)
	ownshipAt(43, 12, 3000)
	for _, known := range []bool{true, false} {
		ti := TrafficInfo{Icao_addr: 0x4B1A2C, Position_valid: true, Lat: 43.01, Lng: 12, Alt: 3000, Speed: 100, Speed_valid: true, Track_valid: known}
		p := gdl90Payload(t, makeTrafficReportMsg(ti))
		if (p[12]&0x03 == 1) != known || p[17] != 0 {
			t.Errorf("GDL90, known %v: type %d, track %d", known, p[12]&0x03, p[17])
		}
		want := map[bool]string{true: "0", false: ""}[known]
		if f := nmeaFields(t, first(makeFlarmPFLAAString(ti))); f[7] != want || f[9] != "51" {
			t.Errorf("PFLAA, known %v: track %q speed %q; want %q, 51", known, f[7], f[9], want)
		}
	}
	for _, ti := range calculateModeSFakeTargets(TrafficInfo{Track: 90, Track_valid: true, Speed_valid: true}) {
		if ti.Track_valid {
			t.Fatal("a place on the circle of a target without a bearing has a direction")
		}
	}
}

// A target that moves in a direction nobody knows stays where it was heard; one that does not move goes on as before.
// Covers: RB-HLR-TRF-373
func TestNoDeadReckoningWithoutADirection(t *testing.T) {
	for _, c := range []struct {
		speed        uint16
		known, moved bool
	}{{120, true, true}, {120, false, false}, {0, false, true}} {
		withTrafficState(t)
		traffic[1] = TrafficInfo{Position_valid: true, Lat: 45, Lng: 9, Speed: c.speed, Speed_valid: true, Track_valid: c.known, Last_seen: trafficT0.Add(-10 * time.Second)}
		extrapolateStaleTraffic()
		if ti := traffic[1]; ti.ExtrapolatedPosition != c.moved || (!c.known && ti.Lat != 45) {
			t.Errorf("%d kt, direction known %v: extrapolated %v to %.4f", c.speed, c.known, ti.ExtrapolatedPosition, ti.Lat)
		}
	}
}

// AIS sentences are made here, as ITU-R M.1371 lays out a position report.
func aisReport(sog, cog, heading int) string {
	bits := ""
	put := func(v, n int) { bits += fmt.Sprintf("%0*b", n, v&(1<<n-1)) }
	put(1, 6) // position report
	put(0, 2)
	put(247000001, 30) // MMSI
	put(0, 4)
	put(0, 8)
	put(sog, 10)
	put(0, 1)
	put(12*600000, 28)
	put(43*600000, 27)
	put(cog, 12)
	put(heading, 9)
	put(0, 6+2+3+1+19)
	var b strings.Builder
	for i := 0; i < len(bits); i += 6 {
		v := 0
		fmt.Sscanf(bits[i:i+6], "%b", &v)
		if v > 39 {
			v += 8
		}
		b.WriteByte(byte(v + 48))
	}
	return "!" + strings.TrimPrefix(appendNmeaChecksum("$AIVDM,1,1,,A,"+b.String()+",0"), "$")
}

// Covers: RB-HLR-TRF-370
func TestAISDirection(t *testing.T) {
	for _, c := range []struct {
		what              string
		sog, cog, heading int
		known             bool
		track             float32
	}{
		{"under way", 100, 900, 511, true, 90}, {"under way due north", 100, 0, 511, true, 0},
		{"under way, course not available", 100, 3600, 511, false, 0},
		{"at anchor with a heading", 0, 3600, 45, true, 45}, {"at anchor without one", 0, 3600, 511, false, 0},
	} {
		withTrafficState(t)
		ownshipAt(43, 12, 0)
		parseAisMessage(aisReport(c.sog, c.cog, c.heading))
		if ti := onlyTarget(t); ti.Track_valid != c.known || (c.known && ti.Track != c.track) {
			t.Errorf("%s: valid %v %.0f; want %v %.0f", c.what, ti.Track_valid, ti.Track, c.known, c.track)
		}
	}
}

// Ping: heading 0 is north only when the receiver flags the heading as valid (MAVLink ADSB_VEHICLE, flag 4).
// Covers: RB-HLR-TRF-370
func TestPingDirection(t *testing.T) {
	for _, c := range []struct {
		heading, flags uint16
		known          bool
		track          float32
	}{{9000, 0, true, 90}, {9000, 4, true, 90}, {0, 4, true, 0}, {0, 0, false, 0}} {
		withTrafficState(t)
		x := make([]byte, 6+38+2)
		x[1], x[5] = 38, 246
		le := func(at int, v uint32, n int) {
			for i := 0; i < n; i++ {
				x[6+at+i] = byte(v >> (8 * i))
			}
		}
		le(0, 0x4B1A2C, 4)
		le(4, 430100000, 4)
		le(8, 120000000, 4)
		le(12, 1000000, 4)
		le(16, uint32(c.heading), 2)
		le(18, 5000, 2)
		le(22, uint32(c.flags), 2)
		mavLinkFormat(x)
		if ti := onlyTarget(t); ti.Track_valid != c.known || (c.known && ti.Track != c.track) {
			t.Errorf("heading %d flags %d: valid %v %.0f; want %v %.0f", c.heading, c.flags, ti.Track_valid, ti.Track, c.known, c.track)
		}
	}
}
