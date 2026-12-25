package common

import (
	"math"
	"math/rand"
	"sort"
	"strings"
	"testing"
)

// magMovement is a list of heading, pitch, roll as somebody holding the unit makes them.
func magCircle(bank, pitch, turn float64) (a [][3]float64) {
	for h := 0.0; h < turn; h += 0.6 { // 12 deg/s at 20 Hz
		a = append(a, [3]float64{h, pitch + 2*math.Sin(h/9), bank + 3*math.Sin(h/23)})
	}
	return a
}

func magTumble() (a [][3]float64) {
	for i := 0.0; i < 1200; i++ {
		a = append(a, [3]float64{i * 1.1, 70 * math.Sin(i/55), 170 * math.Sin(i/91)})
	}
	return a
}

// magUnit is one simulated installation: gain and soft iron of the chip, hard iron, noise.
type magUnit struct {
	soft  [3][3]float64
	iron  [3]float64
	noise float64
}

func newMagUnit(r *rand.Rand, gain, soft, noise float64) (u magUnit) {
	for i := range u.soft {
		u.soft[i][i] = 50 * (1 + gain*(2*r.Float64()-1))
		u.iron[i] = 40 * r.NormFloat64()
		for j := 0; j < i; j++ {
			u.soft[i][j] = 50 * soft * r.NormFloat64() / 2.4
			u.soft[j][i] = u.soft[i][j]
		}
	}
	u.noise = 50 * noise
	return u
}

func (u magUnit) read(a [3]float64, dip float64, r *rand.Rand) (p [3]float64) {
	b := swingRaw(MagCalibration{Semi: [3]float64{1, 1, 1}}, [3][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, a[0], a[1], a[2], dip)
	for i := range p {
		p[i] = u.iron[i]
		for j := range b {
			p[i] += u.soft[i][j] * b[j]
		}
		if r != nil {
			p[i] += u.noise * r.NormFloat64()
		}
	}
	return p
}

// worst is the largest heading error of the calibration at a bank, over all headings.
func (u magUnit) worst(cal MagCalibration, dip, bank float64) (worst float64) {
	e := cal.Envelope()
	for h := 0.0; h < 360; h += 10 {
		p := u.read([3]float64{h, 0, bank}, dip, nil)
		got := HeadingFromMagQ(0, bank, p[0], p[1], p[2], e[0], e[1], e[2], e[3], e[4], e[5], 0, [4]float64{1}, false, 1, 0)
		worst = math.Max(worst, math.Abs(HeadingDiffDeg(got, h)))
	}
	return worst
}

// A calibration is stored for a level circle and one banked to each side, or for turning every way,
// and then the heading is right. Never for a flat turn or a single circle, and hardly ever for
// two circles of the same bank right and left: many ellipsoids fit those, with no error to see.
// Covers: RB-HLR-HDG-100
func TestMagCollector(t *testing.T) {
	circles := func(banks ...float64) (a [][3]float64) {
		for _, b := range banks {
			a = append(a, magCircle(b, 0, 360)...)
		}
		return a
	}
	var exact [][3]float64 // the two circles of a turntable
	for h := 0.0; h < 360; h++ {
		exact = append(exact, [3]float64{h, 0, 40}, [3]float64{h, 0, -40})
	}
	rest := make([][3]float64, 400)
	for _, c := range []struct {
		name  string
		moves [][3]float64
		least int     // accepted, of 200 units
		most  int     //
		level float64 // the heading error 95 % of the accepted ones stay under, wings level
		bank  float64 // and banked 30 deg
	}{
		{"at rest", rest, 0, 0, 0, 0},
		{"flat turn", circles(0), 0, 0, 0, 0},
		{"one circle at 30", circles(30), 0, 0, 0, 0},
		{"one circle at 60", circles(60), 0, 0, 0, 0},
		{"two exact circles", exact, 0, 4, 9, 15}, // 2 of 200
		{"level, and 45 each side", circles(0, 45, -45), 190, 200, 5, 7},
		{"rest, level, and 45 each side", append(append([][3]float64{}, rest...), circles(0, 45, -45)...), 190, 200, 5, 7},
		{"every way", magTumble(), 195, 200, 5, 5},
	} {
		r := rand.New(rand.NewSource(1))
		var levels, banks []float64
		refused := ""
		for n := 0; n < 200; n++ {
			u := newMagUnit(r, 0.25, 0.02*float64(n%3), 0.003+0.005*float64(n%2))
			var col MagCollector
			for _, a := range c.moves {
				col.Add(u.read(a, 59, r))
			}
			cal, _, why := col.Fit()
			if why != "" {
				refused = why
				continue
			}
			levels, banks = append(levels, u.worst(cal, 59, 0)), append(banks, u.worst(cal, 59, 30))
		}
		accepted, level, bank := len(levels), 0.0, 0.0
		if accepted > 0 {
			sort.Float64s(levels)
			sort.Float64s(banks)
			level, bank = levels[accepted*95/100], banks[accepted*95/100]
		}
		t.Logf("%-30s accepted %3d of 200, 95%% within %.1f level, %.1f banked 30; %s", c.name, accepted, level, bank, refused)
		if accepted < c.least || accepted > c.most || level > c.level || bank > c.bank {
			t.Errorf("%s: want %d to %d accepted, errors up to %v and %v deg", c.name, c.least, c.most, c.level, c.bank)
		}
	}
}

// Each fault has its own reason, and the unit of the driver does not matter.
// Covers: RB-HLR-HDG-100
func TestMagCollectorReasons(t *testing.T) {
	good := append(append(magCircle(0, 0, 360), magCircle(45, 0, 360)...), magCircle(-45, 0, 360)...)
	var fast [][3]float64
	for i := 0; i < len(good); i += 60 {
		fast = append(fast, good[i])
	}
	clean := magUnit{soft: [3][3]float64{{50, 0, 0}, {0, 45, 0}, {0, 0, 55}}, iron: [3]float64{30, -60, 20}, noise: 0.2}
	weak, bent, dead := clean, clean, clean
	weak.soft[2][2] = 20
	bent.soft[0][1], bent.soft[1][0] = 8, 8
	dead.soft[1] = [3]float64{}
	for _, c := range []struct {
		name  string
		u     magUnit
		moves [][3]float64
		want  string
	}{
		{"good", clean, good, ""},
		{"nothing", clean, nil, "hardly moved"},
		{"at rest", clean, make([][3]float64, 400), "hardly moved"},
		{"turned too fast", clean, fast, "too few"},
		{"flat", clean, magCircle(0, 0, 360), "one banked 45 deg"},
		{"dead axis", dead, good, "axis Y has hardly moved"},
		{"one circle", clean, magCircle(30, 0, 360), "every axis"},
		{"weak axis", weak, good, "axis Z"},
		{"bent field", bent, good, "do not agree"},
	} {
		for _, unit := range []float64{0.01, 1, 150} {
			r := rand.New(rand.NewSource(2))
			var col MagCollector
			for _, a := range c.moves {
				p := c.u.read(a, 59, r)
				col.Add([3]float64{p[0] * unit, p[1] * unit, p[2] * unit})
			}
			if _, _, why := col.Fit(); (why == "") != (c.want == "") || !strings.Contains(why, c.want) {
				t.Errorf("%s, unit %v: %q; want %q", c.name, unit, why, c.want)
			}
		}
	}

	var frozen MagCollector
	for n := 0; n < 2*magFitCapacity; n++ {
		frozen.Add([3]float64{1, 2, 3})
	}
	if _, _, why := frozen.Fit(); len(frozen.samples) != 1 || !strings.Contains(why, "hardly moved") {
		t.Errorf("the same reading: %d samples, %q", len(frozen.samples), why)
	}

	// Hours of collecting do not grow it, and the early part stays in the fit.
	r := rand.New(rand.NewSource(3))
	var col MagCollector
	for n := 0; n < 40; n++ {
		for _, a := range good {
			col.Add(clean.read(a, 59, r))
		}
	}
	if cal, _, why := col.Fit(); why != "" || len(col.samples) >= magFitCapacity || clean.worst(cal, 59, 0) > 2 {
		t.Errorf("40 times the circles: %d samples, %q, %+v", len(col.samples), why, cal)
	}
}
