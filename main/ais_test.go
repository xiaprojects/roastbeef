/*
	ais_test.go: the position reports of ships, as whole AIS sentences.
*/

package main

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/xiaprojects/roastbeef/common"
)

const testShip = 247123456

// aisPosition is a message 1 of testShip, 20 kt on a course and heading of 090. The bits are put
// together here and not by the library, so that the test sees how it reads them.
func aisPosition(rot int, lat, lng float64) string {
	bits := ""
	field := func(value, width int) { bits += fmt.Sprintf("%0*b", width, value&(1<<width-1)) }
	for _, f := range [][2]int{{1, 6}, {0, 2}, {testShip, 30}, {0, 4}, {rot, 8}, {200, 10}, {0, 1},
		{int(math.Round(lng * 600000)), 28}, {int(math.Round(lat * 600000)), 27}, {900, 12}, {90, 9}, {60, 6}, {0, 2}, {0, 3}, {0, 1}, {0, 19}} {
		field(f[0], f[1])
	}
	body := "AIVDM,1,1,,A,"
	for i := 0; i < len(bits); i += 6 {
		var v byte
		fmt.Sscanf(bits[i:i+6], "%b", &v)
		if v += 48; v > 87 {
			v += 8
		}
		body += string(rune(v))
	}
	body += ",0"
	sum := byte(0)
	for _, c := range []byte(body) {
		sum ^= c
	}
	return fmt.Sprintf("!%s*%02X", body, sum)
}

// ITU-R M.1371: ROT = 4.733 x the root of the turn in degrees per minute, right positive. The
// traffic has degrees per second. -128 is "not available", 127 and -127 only "more than 5 degrees
// in 30 s": no number, and none is made up. Issue #436.
// Covers: RB-HLR-TRF-420
func TestAISTurnRate(t *testing.T) {
	withTrafficState(t)
	ownshipAt(43.3, 13.6, 1000)
	for _, c := range []struct {
		rot  int
		want float64 // degrees per second
	}{
		{0, 0},
		{37, 1.0185}, // 61.1 degrees per minute
		{-37, -1.0185},
		{1, 0.000744},
		{-13, -0.12574}, // 7.54 degrees per minute
		{126, 11.8118},  // 708.7 degrees per minute, the most it can say
		{-126, -11.8118},
		{-128, 0},
		{127, 0},
		{-127, 0},
	} {
		// After a turn: a report that says nothing must not keep the last one
		traffic[testShip] = TrafficInfo{TurnRate: 5}
		parseAisMessage(aisPosition(c.rot, 43.35, 13.6))
		ti := traffic[testShip]
		if ti.Speed != 20 || ti.Track != 90 || math.Abs(float64(ti.Lat)-43.35) > 1e-5 {
			t.Fatalf("ROT %d: the sentence is read as %+v", c.rot, ti)
		}
		if got := float64(ti.TurnRate); math.Abs(got-c.want) > 0.0001 {
			t.Errorf("ROT %d: %.4f deg/s; want %.4f", c.rot, got, c.want)
		}
	}
}

// A ship at 20 kt (10.29 m/s) that turns at 61.1 degrees per minute, 10 s after its report, by
// hand: radius 10.29 / 0.01778 = 579 m, turned by 10.2 degrees, so 579 x sin 10.2 = 102 m ahead
// and 579 x (1 - cos 10.2) = 9 m to the side of the turn.
// Covers: RB-HLR-TRF-200, RB-HLR-TRF-420
func TestAISTurningShipExtrapolated(t *testing.T) {
	for _, c := range []struct {
		rot          int
		right, track float64
	}{{37, 9.1, 100.2}, {-37, -9.1, 79.8}, {0, 0, 90}, {-128, 0, 90}, {127, 0, 90}, {-127, 0, 90}} {
		withTrafficState(t)
		ownshipAt(43.3, 13.6, 1000)
		parseAisMessage(aisPosition(c.rot, 43.35, 13.6))
		from := traffic[testShip]
		for i := 1; i <= 10; i++ { // each second, as the daemon does
			stratuxClock.Time = trafficT0.Add(time.Duration(i) * time.Second)
			extrapolateStaleTraffic()
		}
		ti := traffic[testShip]
		dist, bearing := common.Distance(float64(from.Lat), float64(from.Lng), float64(ti.Lat), float64(ti.Lng))
		ahead, right := dist*math.Sin(common.Radians(bearing)), -dist*math.Cos(common.Radians(bearing))
		if math.Abs(ahead-102) > 3 || math.Abs(right-c.right) > 2.5 || math.Abs(float64(ti.Track)-c.track) > 0.3 {
			t.Errorf("ROT %d: %.1f m ahead, %.1f m right, track %.1f; want 102, %.1f, %.1f", c.rot, ahead, right, ti.Track, c.right, c.track)
		}
	}
}
