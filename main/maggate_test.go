package main

import (
	"math"
	"math/rand"
	"sync"
	"testing"
)

// field returns a level-flight field of 47 uT dipping 59 deg, seen by a sensor
// whose X axis points heading deg east of magnetic north, with noise of
// about 0.3 uT on each axis.
func field(r *rand.Rand, heading float64) [3]float64 {
	h := 47 * math.Cos(59*math.Pi/180)
	v := 47 * math.Sin(59*math.Pi/180)
	a := heading * math.Pi / 180
	return [3]float64{h*math.Cos(a) + r.NormFloat64()*0.3, -h*math.Sin(a) + r.NormFloat64()*0.3, v + r.NormFloat64()*0.3}
}

func norm(m [3]float64) float64 { return math.Sqrt(m[0]*m[0] + m[1]*m[1] + m[2]*m[2]) }

// feed runs n samples of a level turn through g and returns how many it took.
func feed(g *magGate, r *rand.Rand, n int, startHeading, degPerSample float64) int {
	ok := 0
	for i := 0; i < n; i++ {
		m := field(r, startHeading+float64(i)*degPerSample)
		if good, _ := g.check(m, norm(m), false); good {
			ok++
		}
	}
	return ok
}

// A full circle at 3 deg/s takes every sample: the per-axis 5 uT deadband this
// replaces threw away the headings where an axis lies across the horizontal
// field, about a quarter of them. A sample that is not a field is rejected: not
// a number, infinite, or all zero.
// Covers: RB-HLR-ATT-310
func TestMagSampleNotAFieldIsRejected(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	var g magGate
	if n := feed(&g, r, 2400, 0, 0.15); n != 2400 {
		t.Errorf("a level 360: %d of 2400 samples taken; want all", n)
	}
	// An axis exactly across the field, read as almost nothing, is a field.
	m := [3]float64{0.2, 24.2, 40.3}
	if ok, why := g.check(m, norm(m), false); !ok {
		t.Errorf("a sample with a near-zero axis rejected: %s", why)
	}
	for _, bad := range [][3]float64{{math.NaN(), 20, 40}, {20, math.Inf(1), 40}, {0, 0, 0}} {
		if ok, _ := g.check(bad, norm(bad), false); ok {
			t.Errorf("%v taken as a field", bad)
		}
	}
}

// An axis that repeats its value for magStuckReads new samples while the other
// two move is dead, and so is a sample that repeats whole for magFrozenReads
// reads; both come back when the sensor moves again. A sample repeated a few
// times, as slow drivers do between measurements, keeps its verdict.
// Covers: RB-HLR-ATT-312
func TestMagStuckOrFrozenIsRejected(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	var g magGate
	feed(&g, r, 100, 0, 0.15)

	var ok bool
	// The first sample sets the value; magStuckReads repeats of it follow.
	for i := 0; i <= magStuckReads; i++ {
		m := field(r, 15)
		m[2] = 40.5
		ok, _ = g.check(m, norm(m), false)
		if i < magStuckReads && !ok {
			t.Fatalf("stuck Z rejected after only %d samples", i+1)
		}
	}
	if ok {
		t.Errorf("Z unchanged for %d samples still taken", magStuckReads)
	}
	if feed(&g, r, 1, 15, 0) != 1 {
		t.Error("Z moving again: sample still rejected")
	}

	m := field(r, 16)
	for i := 0; i < 3; i++ {
		if ok, _ := g.check(m, norm(m), false); !ok {
			t.Fatalf("repeat %d of a good sample rejected", i+1)
		}
	}
	for i := 3; i <= magFrozenReads; i++ {
		ok, _ = g.check(m, norm(m), false)
	}
	if ok {
		t.Errorf("the same sample %d times in a row still taken", magFrozenReads+1)
	}
	if feed(&g, r, 1, 16, 0) != 1 {
		t.Error("a new sample after the frozen run rejected")
	}
}

// A sample whose magnitude leaves 0.5..1.5 times the running mean is a spike
// (the bus-corrupted readings of the 2026-11-28 flight); the mean is not moved
// by it. A field that stays at the new level for magReseedReads samples is
// taken from then on. The test runs on the calibrated magnitude when there is
// a calibration, and switching between the two starts the mean again.
// Covers: RB-HLR-ATT-314
func TestMagSpikeIsRejected(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	var g magGate
	feed(&g, r, 100, 0, 0.15)

	for _, scale := range []float64{4, 0.2, 1.6, 0.45} {
		m := field(r, 15)
		for i := range m {
			m[i] *= scale
		}
		if ok, _ := g.check(m, norm(m), false); ok {
			t.Errorf("a spike of %.2f times the field taken", scale)
		}
	}
	if feed(&g, r, 20, 15, 0.15) != 20 {
		t.Error("the field after the spikes not taken")
	}

	// The field doubles for good (a new installation, a calibration change).
	taken := 0
	for i := 0; i < magReseedReads+20; i++ {
		m := field(r, 18)
		for j := range m {
			m[j] *= 2
		}
		if ok, _ := g.check(m, norm(m), false); ok {
			taken++
		}
	}
	if taken != 20 {
		t.Errorf("doubled field: %d samples taken; want the 20 after the %d it takes to restart", taken, magReseedReads)
	}

	// The calibrated magnitude is about 1: switching to it is not a spike.
	g = magGate{}
	feed(&g, r, 50, 0, 0.15)
	for i := 0; i < 30; i++ {
		m := field(r, 20)
		if ok, why := g.check(m, 1+r.NormFloat64()*0.01, true); !ok {
			t.Fatalf("calibrated sample %d rejected: %s", i, why)
		}
	}
}

// magGateNorm uses the stored envelope, not normalised, while one exists and
// no calibration is running; the raw magnitude otherwise.
func TestMagGateNorm(t *testing.T) {
	md, mu := mySituation.Magnetometer, MagnetometerDataMutex
	t.Cleanup(func() { mySituation.Magnetometer, MagnetometerDataMutex = md, mu })
	MagnetometerDataMutex = &sync.Mutex{} // created in main()

	mySituation.Magnetometer = MagnetometerData{MagMinX: -10, MagMaxX: 30, MagMinY: -20, MagMaxY: 20, MagMinZ: 0, MagMaxZ: 40}
	if n, cal := magGateNorm(30, 0, 20); !cal || math.Abs(n-1) > 1e-9 {
		t.Errorf("calibrated: %v, %v; want 1, true", n, cal)
	}
	mySituation.Magnetometer.Calibrating = true
	if n, cal := magGateNorm(3, 4, 0); cal || n != 5 {
		t.Errorf("while calibrating: %v, %v; want the raw 5, false", n, cal)
	}
}
