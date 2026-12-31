/*
	trafficvvel_test.go: requirements-style unit tests for how long a vertical speed of a
	target is kept (traffic.go, #422).
*/

package main

import (
	"math"
	"strings"
	"testing"
	"time"
)

const (
	vvelTarget   = 0x4B1A2C
	vvelDescent  = `{"Icao_addr":4921900,"DF":17,"CA":5,"TypeCode":19,"SubtypeCode":1,"SignalLevel":0.001,"Position_valid":false,"Speed_valid":true,"Speed":99,"Track":270,"Vvel":-1024}`
	vvelLevel    = `{"Icao_addr":4921900,"DF":17,"CA":5,"TypeCode":19,"SubtypeCode":1,"SignalLevel":0.001,"Position_valid":false,"Speed_valid":true,"Speed":99,"Track":270,"Vvel":0}`
	vvelNoRate   = `{"Icao_addr":4921900,"DF":17,"CA":5,"TypeCode":19,"SubtypeCode":1,"SignalLevel":0.001,"Position_valid":false,"Speed_valid":true,"Speed":99,"Track":270}`
	vvelNoSpeed  = `{"Icao_addr":4921900,"DF":17,"CA":5,"TypeCode":19,"SubtypeCode":1,"SignalLevel":0.001,"Position_valid":false,"Speed_valid":false}`
	vvelReply    = `{"Icao_addr":4921900,"DF":21,"SignalLevel":0.001,"Position_valid":false,"Speed_valid":true,"Speed":99,"Track":270}`
	vvelPosition = `{"Icao_addr":4921900,"DF":17,"CA":5,"TypeCode":11,"SignalLevel":0.001,"Alt":3300,"Lat":43.05,"Lng":12.05,"Position_valid":true,"Speed_valid":false}`
)

func vvelIs(t *testing.T, what string, fpm int16, valid bool) {
	t.Helper()
	if ti := traffic[vvelTarget]; ti.Vvel != fpm || ti.Vvel_valid != valid {
		t.Errorf("%s: vertical speed %d valid %v; want %d, %v", what, ti.Vvel, ti.Vvel_valid, fpm, valid)
	}
}

func vvelWait(d time.Duration) {
	stratuxClock.Time = stratuxClock.Time.Add(d)
	ownshipAt(43, 12, 3000)
}

// Covers: RB-HLR-TRF-380
func TestVerticalSpeedIsKeptOnlyForAMessageWithoutOne(t *testing.T) {
	trafficCycleAt(t)
	for _, c := range []struct {
		name, first, then string
		fpm               int16
		valid             bool
	}{
		{"a reply without a rate", vvelDescent, vvelReply, -1024, true},
		{"a position", vvelDescent, vvelPosition, -1024, true},
		{"a PFLAA without a rate", vvelDescent, "PFLAA,0,1732,-1000,61,1,4B1A2C!HBXYZ,270,,51,,8", -1024, true},
		{"level flight, then a reply without a rate", vvelLevel, vvelReply, 0, true},
		{"an ADS-B velocity without a rate", vvelDescent, vvelNoRate, 0, false},
		{"an ADS-B velocity without a rate and a speed", vvelDescent, vvelNoSpeed, 0, false},
		{"a new rate of 0", vvelDescent, vvelLevel, 0, true},
	} {
		delete(traffic, vvelTarget)
		parseDump1090Message(c.first)
		vvelWait(time.Second)
		if strings.HasPrefix(c.then, "{") {
			parseDump1090Message(c.then)
		} else {
			flarmIn(t, c.then)
		}
		vvelIs(t, c.name, c.fpm, c.valid)
	}
}

// The limit counts from the last report of a rate, whatever else is heard, and holds for what
// is sent out.
// Covers: RB-HLR-TRF-381
func TestVerticalSpeedEndsAfterSixSeconds(t *testing.T) {
	run := trafficCycleAt(t)
	parseDump1090Message(vvelPosition)
	parseDump1090Message(vvelDescent)
	for s := 1; s <= 8; s++ {
		vvelWait(time.Second)
		parseDump1090Message(vvelReply)
		parseDump1090Message(vvelPosition)
		c := run()
		if s < 6 {
			vvelIs(t, "before the limit", -1024, true)
		} else {
			vvelIs(t, "from the limit on", 0, false)
		}
		field := strings.Split(c.pflaa("4B1A2C"), ",")
		if want := map[bool]string{true: "-5.2", false: "0.0"}[s < 6]; len(field) < 11 || field[10] != want {
			t.Errorf("%d s: PFLAA %q; want the climb rate %s", s, field, want)
		}
	}

	// With nothing else heard
	parseDump1090Message(vvelDescent)
	vvelWait(5900 * time.Millisecond)
	run()
	vvelIs(t, "5.9 s, silent", -1024, true)
	vvelWait(100 * time.Millisecond)
	run()
	vvelIs(t, "6 s, silent", 0, false)
}

// Covers: RB-HLR-TRF-381
func TestDeadReckoningStopsTheClimbWithTheRate(t *testing.T) {
	trafficCycleAt(t)
	parseDump1090Message(vvelPosition)
	parseDump1090Message(vvelDescent)
	vvelWait(time.Second)
	parseDump1090Message(vvelReply)
	for s := 2; s <= 12; s++ {
		vvelWait(time.Second)
		extrapolateStaleTraffic()
		want := 3300 - 1024*math.Min(float64(s), 5)/60
		if ti := traffic[vvelTarget]; !ti.ExtrapolatedPosition || math.Abs(float64(ti.Alt)-want) > 6 { // whole feet at each step
			t.Errorf("%d s: extrapolated %v, altitude %d; want %.0f", s, ti.ExtrapolatedPosition, ti.Alt, want)
		}
	}
}

// Each source that gives a rate says when: a new one counts again from there.
// Covers: RB-HLR-TRF-381
func TestEachSourceSaysWhenTheVerticalSpeedWasReceived(t *testing.T) {
	run := trafficCycleAt(t)
	parseDump1090Message(vvelDescent)
	vvelWait(5 * time.Second)
	flarmIn(t, "PFLAA,0,1732,-1000,61,1,4B1A2C!HBXYZ,270,,51,2.5,8")
	vvelWait(5 * time.Second)
	run()
	vvelIs(t, "FLARM 5 s ago, 1090 10 s ago", 492, true)
	vvelWait(time.Second)
	run()
	vvelIs(t, "FLARM 6 s ago", 0, false)

	for name, hear := range map[string]func(){
		"UAT": func() { parseInput(uatBasic) },
		"OGN": func() {
			parseOgnMessage(`{"sys":"OGN","addr":"4B1A2D","addr_type":1,"acft_type":"1","lat_deg":43.01,"lon_deg":12.0,"alt_msl_m":1143,"speed_mps":30,"climb_mps":2}`, true)
		},
	} {
		clear(traffic)
		hear()
		vvelWait(4900 * time.Millisecond) // an OGN report is up to 1 s old when it comes
		run()
		for _, ti := range traffic {
			if !ti.Vvel_valid || ti.Vvel == 0 {
				t.Errorf("%s 4.9 s ago: %d valid %v; want the rate", name, ti.Vvel, ti.Vvel_valid)
			}
		}
		vvelWait(1100 * time.Millisecond)
		run()
		for _, ti := range traffic {
			if ti.Vvel_valid || ti.Vvel != 0 {
				t.Errorf("%s 6 s ago: %d valid %v; want 0, not valid", name, ti.Vvel, ti.Vvel_valid)
			}
		}
		if len(traffic) != 1 {
			t.Errorf("%s: %d targets; want one", name, len(traffic))
		}
	}
}
