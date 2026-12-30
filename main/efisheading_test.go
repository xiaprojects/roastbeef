package main

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xiaprojects/roastbeef/earthfield"
)

// flyEFIS runs the source manager for n seconds at 10 Hz with the EFIS as the only source, and
// gives the published heading at the end of each second.
type flyEFIS struct {
	t    *testing.T
	hold attitudeHold
	now  time.Time
	fix  uint8
}

func newFlyEFIS(t *testing.T) *flyEFIS {
	attitudeChildState(ATT_SRC_NETWORK)
	efisHeading = efisHeadingTrust{}
	mySituation.GPSLatitude, mySituation.GPSLongitude = 43, 12
	return &flyEFIS{t, make(attitudeHold), time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), 1}
}

func (f *flyEFIS) fly(seconds int, heading, roll, track, speed float64) bool {
	postBridge(map[string]float32{"roll_deg": float32(roll), "pitch_deg": 2, "heading_deg": float32(heading), "turn_rate_dps": 1})
	for i := 0; i < seconds*10; i++ {
		f.now = f.now.Add(100 * time.Millisecond)
		mySituation.GPSTrueCourse, mySituation.GPSGroundSpeed = float32(track), speed
		// each time: the reports sent take the fix away, whose clock stands still here
		mySituation.GPSFixQuality, mySituation.GPSHorizontalAccuracy = f.fix, 5
		if f.fix > 0 {
			mySituation.GPSLastGroundTrackTime = f.now
		}
		attitudeSourceStep(f.hold, f.now)
	}
	mySituation.muAttitude.Lock()
	defer mySituation.muAttitude.Unlock()
	if mySituation.AHRSRoll != float64(float32(roll)) || mySituation.AHRSPitch != 2 || mySituation.AHRSTurnRate != 1 {
		f.t.Fatalf("roll %v pitch %v turn %v: the rest of the EFIS must stay in use", mySituation.AHRSRoll, mySituation.AHRSPitch, mySituation.AHRSTurnRate)
	}
	if isAHRSInvalidValue(mySituation.AHRSGyroHeading) {
		return false
	}
	if mySituation.AHRSGyroHeading != float64(float32(heading)) {
		f.t.Fatalf("heading %v published as %v", heading, mySituation.AHRSGyroHeading)
	}
	return true
}

// Covers: RB-HLR-ATT-580
func TestEFISHeadingAgreesWithTheTrack(t *testing.T) {
	if !inChild(t) {
		return
	}
	field, err := earthfield.Default.Near(43, 12, 0, time.Now())
	if err != nil || field.Declination() < 2 {
		t.Fatal("no variation at the test position", err)
	}
	variation := field.Declination()
	want := func(what string, got, want bool) {
		t.Helper()
		if got != want {
			t.Errorf("%s: heading published %v; want %v", what, got, want)
		}
	}
	f := newFlyEFIS(t)
	want("on the ground", f.fly(60, 90, 0, 90, 5), false)
	want("the first 9 s of level flight", f.fly(9, 90, 0, 90, 100), false)
	want("after 11 s", f.fly(2, 90, 0, 90, 100), true)

	// drift: 35 kt across at 60 kt is 36 deg
	want("36 deg of drift for a minute", f.fly(60, 90, 0, 126, 60), true)
	want("50 deg off for 4 s", f.fly(4, 90, 0, 140+variation, 100), true)
	want("again near", f.fly(1, 90, 0, 90, 100), true)
	want("50 deg off for 4 s more", f.fly(4, 90, 0, 140+variation, 100), true)
	want("and for 6 s", f.fly(2, 90, 0, 140+variation, 100), false)
	want("40 deg: not enough to come back", f.fly(60, 90, 0, 130+variation, 100), false)
	want("within 30 for 9 s", f.fly(9, 90, 0, 115+variation, 100), false)
	want("for 11 s", f.fly(2, 90, 0, 115+variation, 100), true)

	// the limits are about the magnetic track
	want("44 deg from the magnetic track", f.fly(20, 90, 0, 134+variation, 100), true)
	want("46 deg", f.fly(20, 90, 0, 136+variation, 100), false)
	want("through north", f.fly(20, 350, 0, 10+variation, 100), true)
	want("the other side", f.fly(20, 10, 0, 310+variation, 100), false)
	f.fly(20, 90, 0, 90, 100)

	// no conclusion in a turn, when slow, without a GPS track
	want("a turn, 180 deg off", f.fly(60, 270, 20, 90, 100), true)
	want("4 s level", f.fly(4, 270, 0, 90, 100), true)
	want("a turn between", f.fly(2, 270, -20, 90, 100), true)
	want("4 s level again", f.fly(4, 270, 0, 90, 100), true)
	want("taxiing backwards", f.fly(60, 270, 0, 90, 10), true)
	f.fix = 0
	want("no fix", f.fly(60, 270, 0, 90, 100), true)
	f.fix = 1
	want("a fix, 6 s", f.fly(6, 270, 0, 90, 100), false)
	f.fix = 0
	want("no fix: does not come back", f.fly(60, 90, 0, 90, 100), false)
	f.fix = 1
	want("GPS back", f.fly(11, 90, 0, 90, 100), true)

	// what the compass bridge says
	postBridge(map[string]float32{"mag_tx_valid": 1})
	want("a compass", f.fly(1, 90, 0, 90, 100), true)
	postBridge(map[string]float32{"mag_tx_valid": 0})
	f.now = f.now.Add(-900 * time.Millisecond)
	want("no compass", f.fly(1, 90, 0, 90, 100), false)
	want("and it agrees by chance", f.fly(60, 90, 0, 90, 100), false)
	postBridge(map[string]float32{"mag_tx_valid": 1})
	want("a compass again, 9 s", f.fly(9, 90, 0, 90, 100), false)
	want("11 s", f.fly(2, 90, 0, 90, 100), true)
}

// A leg is seconds of heading (magnetic), bank, GPS track (true) and ground speed.
type efisLeg struct {
	name string
	good bool // the heading is right
	at   func(second int) (heading, roll, track, speed float64)
}

// Invented legs, computed here and not copied from a flight: turns, a take-off, wind, a heading that is off
// by a steady amount and one that drifts.
func madeUpLegs() []efisLeg {
	const seconds = 900
	path := func(s int) (roll, track, speed float64) { // 40 s to take off, then 100 s level and 20 s of turn
		speed = math.Min(100, float64(s)*2)
		turns := (s + 20) / 120
		track = 70 + 60*float64(turns)
		if in := (s + 20) % 120; s > 100 && in >= 100 {
			roll = 25
			track += 3 * float64(in-100)
		}
		return roll, math.Mod(track, 360), speed
	}
	leg := func(name string, good bool, off func(s int) float64) efisLeg {
		return efisLeg{name, good, func(s int) (float64, float64, float64, float64) {
			roll, track, speed := path(s)
			return math.Round(math.Mod(track+off(s)+720, 360)), roll, math.Round(track), speed
		}}
	}
	return []efisLeg{
		leg("right, 20 deg of wind and variation", true, func(s int) float64 { return 20 * math.Sin(float64(s)/60) }),
		leg("a steady 120 deg off", false, func(int) float64 { return 120 }),
		leg("55 to 145 deg off, drifting", false, func(s int) float64 { return 55 + 90*float64(s)/seconds }),
	}
}

// flyLeg gives the seconds with the heading in use, and how often it came or went.
func flyLeg(t *testing.T, leg efisLeg, seconds int) (used, changes int) {
	f, was := newFlyEFIS(t), false
	for s := 0; s < seconds; s++ {
		heading, roll, track, speed := leg.at(s)
		is := f.fly(1, heading, roll, track, speed)
		if is {
			used++
		}
		if is != was {
			changes++
		}
		was = is
	}
	return
}

// The right heading is used once, after the start, and stays; a wrong one never is.
// Covers: RB-HLR-ATT-580
func TestEFISHeadingOnWholeLegs(t *testing.T) {
	if !inChild(t) {
		return
	}
	for _, leg := range madeUpLegs() {
		used, changes := flyLeg(t, leg, 900)
		if leg.good && (changes != 1 || used < 800) || !leg.good && changes != 0 {
			t.Errorf("%s: heading used for %d s, changes %d", leg.name, used, changes)
		}
	}
}

// The same on recordings, which are not in the repository: RB_EFIS_LEGS is a file with leg, heading,
// bank, track, speed for each second. Leg 1 has a right heading.
func TestEFISHeadingOnRecordings(t *testing.T) {
	name := os.Getenv("RB_EFIS_LEGS")
	if name == "" {
		t.Skip("RB_EFIS_LEGS is not set")
	}
	if !inChild(t) {
		return
	}
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	legs := map[int][][4]float64{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var n int
		var v [4]float64
		if strings.HasPrefix(line, "#") {
			continue
		}
		if _, err := fmt.Sscanf(line, "%d,%g,%g,%g,%g", &n, &v[0], &v[1], &v[2], &v[3]); err != nil {
			t.Fatal(line, err)
		}
		legs[n] = append(legs[n], v)
	}
	for n, rows := range legs {
		used, changes := flyLeg(t, efisLeg{at: func(s int) (float64, float64, float64, float64) {
			return rows[s][0], rows[s][1], rows[s][2], rows[s][3]
		}}, len(rows))
		if n == 1 && changes != 1 || n != 1 && changes != 0 {
			t.Errorf("leg %d of %d s: heading used for %d s, changes %d", n, len(rows), used, changes)
		}
		t.Logf("leg %d: %d of %d s", n, used, len(rows))
	}
}
