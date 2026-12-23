package quorum

// Property and fault-injection tests (docs/tech-debt/sensor-quorum.md §5.2): several
// sources sample one true flight at their own rates, with seeded noise; faults are injected
// into one or two of them.

import (
	"fmt"
	"math"
	"testing"
	"time"
)

// truth is the true state at time t (seconds) of a 300 s profile, repeated: level, a
// rate-one turn, level, a loop, level, an aileron roll, gentle S-turns.
type truth struct {
	roll, pitch, heading, alt, ias float64
}

func trueState(t float64) truth {
	p := math.Mod(t, 300)
	lap := math.Floor(t / 300)
	s := truth{pitch: 2, alt: 3000 + 20*math.Sin(t/7), ias: 100 + 3*math.Sin(t/5)}
	heading := 90.0 + lap*180
	// Turn 60-120 s: bank 30 with 5 s ramps, 3 deg/s.
	switch {
	case p >= 60 && p < 120:
		ramp := math.Min(1, math.Min(p-60, 120-p)/5)
		s.roll = 30 * ramp
		heading += 3 * (p - 60)
		s.ias = 95
	case p >= 120:
		heading += 180
	}
	if p >= 150 && p < 170 { // loop: body pitch angle 0..360 in 20 s
		th := 360 * (p - 150) / 20
		s.ias = 105 + 35*math.Cos(th*math.Pi/180)
		s.alt += 500 * math.Sin(th*math.Pi/360)
		if th > 90 && th < 270 { // over the top: canonical Euler flips
			s.pitch = 180 - th
			s.roll = 180
			heading += 180
		} else if th >= 270 {
			s.pitch = th - 360
		} else {
			s.pitch = th
		}
	}
	if p >= 182 && p < 186 { // aileron roll, 90 deg/s
		s.roll = wrap180(90 * (p - 182))
		s.pitch = 0
	}
	if p >= 190 {
		s.roll = 15 * math.Sin((p-190)/8)
		heading += 10 * math.Sin((p-190)/16)
	}
	s.heading = math.Mod(heading+720, 360)
	return s
}

type faultKind int

const (
	fNone faultKind = iota
	fBias
	fDrift
	fFrozen
	fNoiseBurst
	fSignFlip
	fAxisSwap
	fLatency
	fDropout
	fSpikes
)

type fault struct {
	kind       faultKind
	f          Function
	start, end float64 // seconds; end 0 = forever
	mag        float64
}

type simSource struct {
	hz, phase, noiseDeg, noiseFt, noiseKt float64
	seed                                  uint64
	faults                                []fault
}

func splitmix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// noise is uniform in [-a, a], a pure function of its keys so a held sample reads the same.
func noise(a float64, seed uint64, idx int64, ch uint64) float64 {
	u := splitmix(seed ^ uint64(idx)*0x100000001b3 ^ ch<<56)
	return a * (2*float64(u>>11)/float64(1<<53) - 1)
}

func (fl fault) active(t float64) bool { return t >= fl.start && (fl.end == 0 || t < fl.end) }

// sample returns the source's latest sample of function f at step time t.
func (s *simSource) sample(f Function, t float64) Sample {
	idx := int64(math.Floor((t - s.phase) * s.hz))
	ts := float64(idx)/s.hz + s.phase
	src := ts
	for _, fl := range s.faults {
		if fl.f != f || !fl.active(ts) {
			continue
		}
		switch fl.kind {
		case fDropout:
			return Sample{}
		case fLatency:
			src = ts - fl.mag
		case fFrozen:
			src = fl.start
			idx = int64(math.Floor((fl.start - s.phase) * s.hz))
		}
	}
	tr := trueState(src)
	smp := Sample{Valid: true, Time: at(ts)}
	switch f {
	case Horizon:
		smp.Roll = wrap180(tr.roll + noise(s.noiseDeg, s.seed, idx, 1))
		smp.Pitch = tr.pitch + noise(s.noiseDeg, s.seed, idx, 2)
	case Heading:
		smp.Value = math.Mod(tr.heading+noise(s.noiseDeg*1.5, s.seed, idx, 3)+360, 360)
	case Baro:
		smp.Value = tr.alt + noise(s.noiseFt, s.seed, idx, 4)
	case Airspeed:
		smp.Value = tr.ias + noise(s.noiseKt, s.seed, idx, 5)
	}
	for _, fl := range s.faults {
		if fl.f != f || !fl.active(ts) {
			continue
		}
		el := ts - fl.start
		switch fl.kind {
		case fBias:
			if f == Horizon {
				smp.Pitch += fl.mag
			} else {
				smp.Value += fl.mag
			}
		case fDrift:
			if f == Horizon {
				smp.Roll = wrap180(smp.Roll + fl.mag*el)
			} else {
				smp.Value += fl.mag * el
			}
		case fNoiseBurst:
			n := noise(fl.mag, s.seed, idx, 9)
			if f == Horizon {
				smp.Roll = wrap180(smp.Roll + n)
				smp.Pitch += noise(fl.mag, s.seed, idx, 10)
			} else {
				smp.Value += n
			}
		case fSignFlip:
			smp.Roll = -smp.Roll
		case fAxisSwap:
			smp.Roll, smp.Pitch = smp.Pitch, smp.Roll
		case fSpikes:
			if idx%int64(s.hz*4) == 0 { // one sample every 4 s
				if f == Horizon {
					smp.Roll = wrap180(smp.Roll + fl.mag)
				} else {
					smp.Value += fl.mag
				}
			}
		}
	}
	if f == Heading {
		smp.Value = math.Mod(smp.Value+720, 360)
	}
	return smp
}

// baseSources: internal 20 Hz, two RB-11 at 10 Hz, an EFIS on CAN at 5 Hz.
func baseSources(seed uint64, n int) []simSource {
	all := []simSource{
		{hz: 20, phase: 0.013, noiseDeg: 1.0, noiseFt: 40, noiseKt: 2},
		{hz: 10, phase: 0.041, noiseDeg: 1.2, noiseFt: 40, noiseKt: 2},
		{hz: 10, phase: 0.077, noiseDeg: 1.2, noiseFt: 40, noiseKt: 2},
		{hz: 5, phase: 0.11, noiseDeg: 1.0, noiseFt: 40, noiseKt: 2},
	}
	for i := range all {
		all[i].seed = splitmix(seed*131 + uint64(i))
	}
	return all[:n]
}

type simLog struct {
	firstIsolated [NumFunctions][MaxSources]float64 // seconds, 0 = never
	miscompareSec [NumFunctions]float64             // seconds spent in Miscompare
	frozenSeen    [NumFunctions][MaxSources]bool
	last          [NumFunctions]Result
}

// run steps a voter at 5 Hz over dur seconds; ctx follows the truth (bank, GS, load).
func run(srcs []simSource, cfg Config, dur float64) simLog {
	v := NewVoter(cfg)
	var lg simLog
	var in Input
	for k := 0; ; k++ {
		t := float64(k) * 0.2
		if t > dur {
			break
		}
		for f := Function(0); f < NumFunctions; f++ {
			for i := range srcs {
				in[f][i] = srcs[i].sample(f, t)
			}
		}
		tr := trueState(t)
		ctx := Context{BankDeg: tr.roll, BankValid: true, GroundSpeedKt: tr.ias, GSValid: true,
			LoadG: 1 / math.Max(0.2, math.Cos(tr.roll*math.Pi/180)), LoadValid: math.Abs(tr.roll) < 80}
		res := v.Step(at(t), &in, ctx)
		for f := range res {
			r := &res[f]
			if r.State == Miscompare {
				lg.miscompareSec[f] += 0.2
			}
			for i := 0; i < len(srcs); i++ {
				if r.Isolated[i] && lg.firstIsolated[f][i] == 0 {
					lg.firstIsolated[f][i] = t
				}
				if r.Frozen[i] {
					lg.frozenSeen[f][i] = true
				}
			}
			lg.last[f] = *r
		}
	}
	return lg
}

// Noise within the thresholds, through turns, a loop and a 90 deg/s roll: no miscompare,
// no isolation, no frozen source, ever, on 20 seeds of 10 minutes.
func TestPropertyCleanFlightNoAlert(t *testing.T) {
	for seed := uint64(1); seed <= 20; seed++ {
		for _, n := range []int{2, 3, 4} {
			lg := run(baseSources(seed, n), Config{}, 600)
			for f := Function(0); f < NumFunctions; f++ {
				if lg.miscompareSec[f] > 0 {
					t.Errorf("seed %d, %d sources, %v: %.1f s of miscompare", seed, n, f, lg.miscompareSec[f])
				}
				for i := 0; i < n; i++ {
					if lg.firstIsolated[f][i] > 0 {
						t.Errorf("seed %d, %d sources, %v: source %d isolated at %.1f s", seed, n, f, i, lg.firstIsolated[f][i])
					}
					if lg.frozenSeen[f][i] {
						t.Errorf("seed %d, %d sources, %v: source %d seen frozen", seed, n, f, i)
					}
				}
			}
		}
	}
}

// One faulty source among three: the good ones are never isolated; a fault above the
// threshold is isolated within `within` seconds of its onset (or of when it exceeds).
func TestFaultInjectionSingleSource(t *testing.T) {
	cases := []struct {
		name    string
		fl      fault
		isolate bool    // must be isolated
		by      float64 // at the latest, seconds
		frozen  bool    // must be seen frozen instead
	}{
		{"bias step pitch 10", fault{kind: fBias, f: Horizon, start: 40, mag: 10}, true, 40 + 2.4, false},
		{"bias step heading 20", fault{kind: fBias, f: Heading, start: 40, mag: 20}, true, 40 + 2.4, false},
		{"bias step baro 500", fault{kind: fBias, f: Baro, start: 40, mag: 500}, true, 40 + 2.4, false},
		{"bias step IAS 25", fault{kind: fBias, f: Airspeed, start: 40, mag: 25}, true, 40 + 2.4, false},
		// 0.1 deg/s: crosses 6 + noise after about 60-85 s, then 2 s debounce.
		{"drift roll 0.1 deg/s", fault{kind: fDrift, f: Horizon, start: 40, mag: 0.1}, true, 40 + 100, false},
		{"drift baro 5 ft/s", fault{kind: fDrift, f: Baro, start: 40, mag: 5}, true, 40 + 60, false},
		{"frozen horizon at the turn", fault{kind: fFrozen, f: Horizon, start: 58}, false, 0, true},
		{"noise burst 1 s, 20 deg", fault{kind: fNoiseBurst, f: Horizon, start: 45, end: 46, mag: 20}, false, 0, false},
		{"spikes 50 deg one sample in 4 s", fault{kind: fSpikes, f: Horizon, start: 40, mag: 50}, false, 0, false},
		{"sign flip roll", fault{kind: fSignFlip, f: Horizon, start: 40}, true, 60 + 6, false},
		{"axis swap", fault{kind: fAxisSwap, f: Horizon, start: 40}, true, 60 + 6, false},
		{"dropout 3 s", fault{kind: fDropout, f: Horizon, start: 45, end: 48}, false, 0, false},
		// 0.5 s late, stamped as current: unseen in level flight and gentle turns; the roll at
		// 90 deg/s is 45 deg apart for 4 s, so the late source is isolated there and only there.
		{"latency 0.5 s", fault{kind: fLatency, f: Horizon, start: 40, mag: 0.5}, true, 186 + 1, false},
	}
	for _, c := range cases {
		for seed := uint64(1); seed <= 5; seed++ {
			name := fmt.Sprintf("%s/seed%d", c.name, seed)
			srcs := baseSources(seed, 3)
			srcs[2].faults = []fault{c.fl}
			lg := run(srcs, Config{}, 250)
			f := c.fl.f
			for i := 0; i < 2; i++ {
				for g := Function(0); g < NumFunctions; g++ {
					if lg.firstIsolated[g][i] > 0 {
						t.Errorf("%s: good source %d isolated for %v at %.1f s", name, i, g, lg.firstIsolated[g][i])
					}
				}
			}
			got := lg.firstIsolated[f][2]
			switch {
			case c.isolate && (got == 0 || got > c.by):
				t.Errorf("%s: isolated at %.1f s, want by %.1f s", name, got, c.by)
			case c.isolate && got < c.fl.start:
				t.Errorf("%s: isolated at %.1f s, before the fault", name, got)
			case !c.isolate && !c.frozen && got > 0:
				t.Errorf("%s: isolated at %.1f s, want never", name, got)
			}
			// Frozen 2 s before the turn: isolated as an outlier or as frozen, whichever comes
			// first, within 6 s of the turn (60 s).
			if c.frozen && !(got > 0 && got <= 66) {
				t.Errorf("%s: frozen source isolated at %.1f s, want by 66 s", name, got)
			}
			if lg.miscompareSec[f] > 0 && c.isolate {
				// A clean isolation does not pass through a miscompare.
				t.Errorf("%s: %.1f s of miscompare on the way to isolation", name, lg.miscompareSec[f])
			}
		}
	}
}

// Two faulty sources with different errors: no good source is isolated, the function
// miscompares. (Two sources with the same error outvote a good one: no vote can help.)
func TestFaultInjectionTwoSources(t *testing.T) {
	for seed := uint64(1); seed <= 5; seed++ {
		srcs := baseSources(seed, 3)
		srcs[1].faults = []fault{{kind: fBias, f: Baro, start: 40, mag: 600}}
		srcs[2].faults = []fault{{kind: fBias, f: Baro, start: 40, mag: -600}}
		lg := run(srcs, Config{}, 120)
		for i := 0; i < 3; i++ {
			if lg.firstIsolated[Baro][i] > 0 {
				t.Errorf("seed %d: source %d isolated at %.1f s", seed, i, lg.firstIsolated[Baro][i])
			}
		}
		if lg.last[Baro].State != Miscompare {
			t.Errorf("seed %d: state %v, want MISCOMPARE", seed, lg.last[Baro].State)
		}
	}
}

// Two sources (architecture B): a fault is only a miscompare, never an isolation.
func TestFaultInjectionDual(t *testing.T) {
	srcs := baseSources(7, 2)
	srcs[1].faults = []fault{{kind: fBias, f: Heading, start: 40, mag: 20}}
	lg := run(srcs, Config{}, 80)
	if lg.firstIsolated[Heading][0] > 0 || lg.firstIsolated[Heading][1] > 0 {
		t.Fatal("dual: isolation")
	}
	if lg.last[Heading].State != Miscompare {
		t.Fatalf("dual: %v", lg.last[Heading].State)
	}
}

// One 5 Hz step, 4 functions x 4 sources. Target < 50 us on a Pi 5.
func BenchmarkStep4x4(b *testing.B) {
	srcs := baseSources(1, 4)
	v := NewVoter(Config{})
	// Pre-build 300 s of inputs so the benchmark measures the voter only.
	const steps = 1500
	ins := make([]Input, steps)
	for k := range ins {
		tt := float64(k) * 0.2
		for f := Function(0); f < NumFunctions; f++ {
			for i := range srcs {
				ins[k][f][i] = srcs[i].sample(f, tt)
			}
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		k := n % steps
		lap := time.Duration(n/steps) * 300 * time.Second
		v.Step(at(float64(k)*0.2).Add(lap), &ins[k], Context{})
	}
}
