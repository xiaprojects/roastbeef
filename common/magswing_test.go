package common

import (
	"encoding/json"
	"math"
	"math/rand"
	"os"
	"testing"
)

const swingDeg = math.Pi / 180

var swingCal = MagCalibration{Centre: [3]float64{12, -30, 5}, Semi: [3]float64{44, 52, 38}}

// swingRaw is what a magnetometer whose chip is turned by m (chip to body, goflying's frame)
// reads at a heading and attitude, in a field of dip dipDeg.
func swingRaw(cal MagCalibration, m [3][3]float64, heading, pitch, roll, dipDeg float64) (raw [3]float64) {
	n, e, d := math.Cos(dipDeg*swingDeg)*math.Cos(heading*swingDeg), -math.Cos(dipDeg*swingDeg)*math.Sin(heading*swingDeg), math.Sin(dipDeg*swingDeg)
	sp, cp := math.Sincos(pitch * swingDeg)
	sr, cr := math.Sincos(roll * swingDeg)
	x, z := n*cp-d*sp, n*sp+d*cp
	b := [3]float64{x, -(e*cr + z*sr), e*sr - z*cr} // X nose, Y left, Z up
	for c := range raw {
		raw[c] = cal.Centre[c] + cal.Semi[c]*(m[0][c]*b[0]+m[1][c]*b[1]+m[2][c]*b[2])
	}
	return raw
}

// swingPoints is a swing with a warm gyro (4 deg of drift a point), pointing aim deg off and
// standing at pitch. noise is on the attitude, deg, and on the raw values.
func swingPoints(rnd *rand.Rand, noise float64, m [3][3]float64, aim [4]float64, pitch, dipDeg float64, n int) (p [4]MagSwingPoint) {
	for k := 0; k < n; k++ {
		h, pk, rk := 90*float64(k)+aim[k], pitch+1-0.5*float64(k), -2+1.5*float64(k)
		raw := swingRaw(swingCal, m, h, pk, rk, dipDeg)
		for c := range raw {
			raw[c] += noise * rnd.NormFloat64()
		}
		p[k] = MagSwingPoint{Raw: raw, Pitch: pk + noise*rnd.NormFloat64(), Roll: rk + noise*rnd.NormFloat64(), Yaw: h - 170 + 4*float64(k), Taken: true}
	}
	return p
}

// swingHeading is RB-01's heading with a mapping found, as the daemon composes it.
func swingHeading(sensor [4]float64, rows [3][3]float64, raw [3]float64, pitch, roll float64) float64 {
	q, _ := MagAxisMappingToQuaternion(rows[0], rows[1], rows[2])
	e := swingCal.Envelope()
	return HeadingFromMagQ(pitch, roll, raw[0], raw[1], raw[2], e[0], e[1], e[2], e[3], e[4], e[5], 0,
		QuaternionProduct(sensor, q), true, 1, AHRSInvalid)
}

// Every right-angle position of the chip, each fitted at an angle too, on a board mounted flat
// facing the tail, on its side and at a tilt; level, and on a tailwheel; north and south of the
// equator; four points and two. The mapping found is a rotation, and gives the right heading all
// round, in a 30 deg bank and a climb as well: a mapping right on the ground only would not.
// Covers: RB-HLR-HDG-120
func TestMagSwingFindsEveryOrientation(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	boards := map[string][4]float64{
		"flat, facing back": {0, 0, 0, 1},
		"on its side":       {math.Sqrt2 / 2, math.Sqrt2 / 2, 0, 0},
		"tilted":            QuaternionUnit([4]float64{0.9, 0.1, -0.25, 0.3}),
	}
	list := magSwingOrientations(false)
	if len(list) != 24 {
		t.Fatalf("%d orientations; want 24", len(list))
	}
	for noise, limit := range map[float64]float64{0: 0.1, 0.2: 5} {
		worst := 0.0
		for name, sensor := range boards {
			s := QuaternionToRotationMatrix(sensor)
			for i, axes := range list {
				for _, skew := range []float64{0, 20, -20, 44, -44} {
					for _, c := range []struct {
						pitch, dip float64
						n          int
					}{{0, 59, 4}, {11, 59, 4}, {0, -59, 4}, {11, 59, 2}} {
						m := mul3(turnRight3(skew), mul3(s, axes))
						points := swingPoints(rnd, noise, m, [4]float64{}, c.pitch, c.dip, c.n)
						r, fault := MagSwing(swingCal, sensor, points, math.Copysign(1, c.dip))
						if fault != MagSwingOK || !IsRotationMatrix(r.Rows) || math.Abs(r.DipDeg-c.dip) > 1.5 || r.ErrDeg > 3 {
							t.Fatalf("%s, orientation %d, skew %v, %+v: fault %d, %+v", name, i, skew, c, fault, r)
						}
						for h := 0.0; h < 360; h += 45 {
							for _, a := range [][2]float64{{0, 0}, {0, 30}, {10, -30}} {
								raw := swingRaw(swingCal, m, h, a[0], a[1], c.dip)
								worst = math.Max(worst, math.Abs(HeadingDiffDeg(swingHeading(sensor, r.Rows, raw, a[0], a[1]), h)))
							}
						}
					}
				}
			}
		}
		t.Logf("noise %v: worst heading with the mapping found %.2f deg off", noise, worst)
		if worst > limit {
			t.Errorf("noise %v: heading %.2f deg off with the mapping found; want %v at most", noise, worst, limit)
		}
	}
}

// The deviation is the reading minus the point; a mean error of the pointing goes to the skew.
// Covers: RB-HLR-HDG-120
func TestMagSwingDeviation(t *testing.T) {
	rnd := rand.New(rand.NewSource(2))
	m := magSwingOrientations(false)[7]
	r, fault := MagSwing(swingCal, [4]float64{1}, swingPoints(rnd, 0.2, m, [4]float64{8, 2, -4, 2}, 0, 59, 4), 59)
	if fault != MagSwingOK {
		t.Fatalf("fault %d", fault)
	}
	for k, want := range [4]float64{6, 0, -6, 0} {
		if math.Abs(r.Deviation[k]-want) > 1 {
			t.Errorf("deviation %v; want 6, 0, -6, 0", r.Deviation)
			break
		}
	}
	if math.Abs(math.Abs(r.SkewDeg)-2) > 1 {
		t.Errorf("skew %.1f; want the 2 deg of mean pointing error", r.SkewDeg)
	}
}

// What must not give a mapping.
// Covers: RB-HLR-HDG-130
func TestMagSwingRefuses(t *testing.T) {
	rnd := rand.New(rand.NewSource(3))
	upright := [4]float64{1}
	good := func() [4]MagSwingPoint {
		return swingPoints(rnd, 0.2, magSwingOrientations(false)[3], [4]float64{}, 0, 59, 4)
	}
	change := func(f func(p *[4]MagSwingPoint)) [4]MagSwingPoint { p := good(); f(&p); return p }
	noZ := swingCal
	noZ.Semi[2] = 0
	left := func(p *[4]MagSwingPoint) { // turned left: east and west swapped, which a mirror image reads perfectly
		p[1].Raw, p[3].Raw = p[3].Raw, p[1].Raw
		p[1].Pitch, p[3].Pitch, p[1].Roll, p[3].Roll = p[3].Pitch, p[1].Pitch, p[3].Roll, p[1].Roll
		for k := range p {
			p[k].Yaw = -90 * float64(k)
		}
	}
	for _, c := range []struct {
		name   string
		cal    MagCalibration
		sensor [4]float64
		points [4]MagSwingPoint
		dip    float64
		want   MagSwingFault
	}{
		{"good", swingCal, upright, good(), 59, MagSwingOK},
		{"good, dip unknown", swingCal, upright, good(), 0, MagSwingOK},
		{"nothing taken", swingCal, upright, [4]MagSwingPoint{}, 59, MagSwingFew},
		{"north and south only", swingCal, upright, change(func(p *[4]MagSwingPoint) { p[1], p[3] = MagSwingPoint{}, MagSwingPoint{} }), 59, MagSwingFew},
		{"turned left", swingCal, upright, change(left), 59, MagSwingWrongOrder},
		{"an eighth of a turn", swingCal, upright, change(func(p *[4]MagSwingPoint) { p[1].Yaw = p[0].Yaw + 40 }), 59, MagSwingWrongOrder},
		{"banked 15", swingCal, upright, change(func(p *[4]MagSwingPoint) { p[2].Roll = 15 }), 59, MagSwingNotLevel},
		{"no cage", swingCal, [4]float64{}, good(), 59, MagSwingNoAlignment},
		{"no range on Z", noZ, upright, good(), 59, MagSwingNoAlignment},
		{"metal at the east point", swingCal, upright, change(func(p *[4]MagSwingPoint) { p[1].Raw[0] += 60; p[1].Raw[1] -= 40 }), 59, MagSwingMismatch},
		{"mirrored chip", swingCal, upright, swingPoints(rnd, 0.2, magSwingOrientations(true)[3], [4]float64{}, 0, 59, 4), 59, MagSwingMirrored},
	} {
		if r, got := MagSwing(c.cal, c.sensor, c.points, c.dip); got != c.want {
			t.Errorf("%s: fault %d, %+v; want %d", c.name, got, r, c.want)
		}
	}
}

// Points from anywhere, as by a careless installer or in a disturbed place: a mapping is only
// ever accepted if it reads every point within the limit and is a rotation.
// Covers: RB-HLR-HDG-130
func TestMagSwingNeverAcceptsABadFit(t *testing.T) {
	rnd := rand.New(rand.NewSource(4))
	count := map[MagSwingFault]int{}
	for i := 0; i < 3000; i++ {
		m := magSwingOrientations(false)[rnd.Intn(24)]
		var aim [4]float64
		for k := range aim {
			aim[k] = 40 * rnd.NormFloat64()
		}
		points := swingPoints(rnd, 0.2, m, aim, 0, 59, 2+rnd.Intn(3))
		for k := range points { // the gyro does not notice
			points[k].Yaw = 90 * float64(k)
		}
		r, fault := MagSwing(swingCal, [4]float64{1}, points, 59)
		count[fault]++
		if fault == MagSwingOK && (r.ErrDeg >= MagSwingMaxErrDeg || !IsRotationMatrix(r.Rows)) {
			t.Fatalf("accepted %+v", r)
		}
	}
	t.Logf("faults: %v", count)
	if count[MagSwingMismatch] == 0 || count[MagSwingOK] == 0 {
		t.Errorf("faults %v; want both accepted and refused ones", count)
	}
}

// The port against the RB-11 firmware (testdata/magswing_vectors.c): the same orientation, dip,
// error and verdict for every mounting it knows. Within 0.5 deg: the firmware refines the skew
// three times only, the port until it stands still.
// Covers: RB-HLR-HDG-120, RB-HLR-HDG-130
func TestMagSwingAgainstTheFirmware(t *testing.T) {
	b, err := os.ReadFile("testdata/magswing_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Fault    string
		Dip, Err float64
		Mirrored bool
		Mount    [3][3]float64 // chip to X forward, Y right, Z down
		Points   [4]MagSwingPoint
		Skew     float64
	}
	if err := json.Unmarshal(b, &vectors); err != nil || len(vectors) != 27 {
		t.Fatalf("%d vectors, %v; want 27", len(vectors), err)
	}
	ok := 0
	for i, v := range vectors {
		r, fault := MagSwing(swingCal, [4]float64{1}, v.Points, 60)
		want := map[string]MagSwingFault{"OK": MagSwingOK, "TURN RIGHT: N E S W": MagSwingWrongOrder, "POINTS DISAGREE": MagSwingMismatch}[v.Fault]
		if v.Mirrored {
			want = MagSwingMirrored // the firmware takes a mirrored chip
		}
		if fault != want {
			t.Errorf("vector %d: fault %d; the firmware says %s, mirrored %v", i, fault, v.Fault, v.Mirrored)
			continue
		}
		if fault != MagSwingOK {
			continue
		}
		ok++
		for c := 0; c < 3; c++ {
			x, y, z := BodyFLUToFRD(r.Rows[0][c], r.Rows[1][c], r.Rows[2][c])
			for a, got := range [3]float64{x, y, z} {
				if math.Abs(got-v.Mount[a][c]) > 0.5*swingDeg {
					t.Fatalf("vector %d: rows %v; the firmware has %v", i, r.Rows, v.Mount)
				}
			}
		}
		if math.Abs(r.DipDeg-v.Dip) > 0.5 || math.Abs(r.ErrDeg-v.Err) > 0.5 {
			t.Errorf("vector %d: dip %.2f err %.2f; the firmware has %.2f %.2f", i, r.DipDeg, r.ErrDeg, v.Dip, v.Err)
		}
	}
	if ok != 24 {
		t.Errorf("%d of 24 mountings compared", ok)
	}
}
