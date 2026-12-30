package main

import (
	"math"
	"os"
	"strconv"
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
	return &flyEFIS{t, make(attitudeHold), time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC), 1}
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

// The three legs of a flight, one with a right heading and two with the EFIS without a compass:
// the right one is trusted once and stays, the others never are.
// Covers: RB-HLR-ATT-580
func TestEFISHeadingOnRecordedLegs(t *testing.T) {
	if !inChild(t) {
		return
	}
	raw, err := os.ReadFile("testdata/efis-heading.csv")
	if err != nil {
		t.Fatal(err)
	}
	used, changes, rows := [4]int{}, [4]int{}, [4]int{}
	leg, was := 0, false
	var f *flyEFIS
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		var v [5]float64
		for i, s := range strings.Split(line, ",") {
			if v[i], err = strconv.ParseFloat(s, 64); err != nil {
				t.Fatal(line, err)
			}
		}
		if int(v[0]) != leg {
			leg, was, f = int(v[0]), false, newFlyEFIS(t)
		}
		is := f.fly(1, v[1], v[2], v[3], v[4])
		rows[leg]++
		if is {
			used[leg]++
			if off := math.Abs(math.Remainder(v[1]-v[3], 360)); leg != 1 && off > 45 {
				t.Errorf("leg %d: a heading %.0f deg off is used", leg, off)
			}
		}
		if is != was {
			changes[leg]++
		}
		was = is
	}
	if changes != [4]int{0, 1, 0, 0} || used[1] < 1000 || rows[2] < 400 || rows[3] < 700 {
		t.Errorf("seconds %v, heading used %v, changes %v; want leg 1 used but for its start, the others never", rows, used, changes)
	}

}
