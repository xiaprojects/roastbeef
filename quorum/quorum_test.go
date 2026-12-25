package quorum

import (
	"math"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

func at(sec float64) time.Time { return t0.Add(time.Duration(sec * float64(time.Second))) }

// steady feeds constant values (with a small alternating wobble so the frozen detector
// stays quiet) to one function at 5 Hz from `from` to `to` seconds, and returns the last
// result. values[i] is NaN for an absent source.
func steady(v *Voter, f Function, from, to float64, values []float64) Result {
	var r Result
	k := 0
	for sec := from; sec <= to+1e-9; sec += 0.2 {
		var in [MaxSources]Sample
		w := 0.1
		if k%2 == 1 {
			w = -0.1
		}
		k++
		for i, x := range values {
			if math.IsNaN(x) {
				continue
			}
			s := Sample{Valid: true, Time: at(sec)}
			if f == Horizon {
				s.Roll, s.Pitch = x+w, w
			} else {
				s.Value = x + w
			}
			in[i] = s
		}
		r = v.StepFunction(f, at(sec), &in, Context{})
	}
	return r
}

func TestDefaults(t *testing.T) {
	d := Config{}.WithDefaults()
	want := Config{PitchDeg: 5, RollDeg: 6, HeadingDeg: 6, AltitudeFt: 200, AirspeedKt: 10,
		AirspeedMinKt: 35, SetSec: 2, ClearSec: 5, ReturnSec: 10, SettleSec: 30, GapSec: 5, FrozenSec: 5}
	if d != want {
		t.Fatalf("defaults %+v, want %+v", d, want)
	}
	p := Config{AltitudeFt: 300, PitchDeg: -1, HeadingDeg: math.NaN(), InhibitHeadingInBank: true}.WithDefaults()
	if p.AltitudeFt != 300 || p.PitchDeg != 5 || p.HeadingDeg != 6 || !p.InhibitHeadingInBank {
		t.Fatalf("partial config %+v", p)
	}
	if Defaults().InhibitHeadingInBank || Defaults().InhibitHeadingOnGround || Defaults().InhibitHorizonHighLoad {
		t.Fatal("flight-regime inhibits must default off (open point T2)")
	}
}

func TestHeadingDiff(t *testing.T) {
	cases := []struct{ a, b, want float64 }{
		{359, 1, 2}, {1, 359, 2}, {0, 180, 180}, {90, 270, 180}, {10, 20, 10}, {-10, 350, 0}, {720, 0, 0},
	}
	for _, c := range cases {
		if got := HeadingDiffDeg(c.a, c.b); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("HeadingDiffDeg(%v,%v)=%v want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestDownAngle(t *testing.T) {
	cases := []struct {
		name                 string
		r1, p1, r2, p2, want float64
		tol                  float64
	}{
		{"same", 10, 5, 10, 5, 0, 1e-9},
		{"roll only", 0, 0, 6, 0, 6, 1e-9},
		{"pitch only", 0, 0, 0, 5, 5, 1e-9},
		{"vertical, roll irrelevant", 0, 90, 170, 90, 0, 1e-6},
		{"near vertical", 0, 89, 90, 89, 1.414, 0.01},
		{"inverted wrap", 178, 0, -178, 0, 4, 1e-9},
		{"inverted equal", 180, 0, -180, 0, 0, 1e-9},
		{"upright vs inverted", 0, 0, 180, 0, 180, 1e-9},
		{"equivalent Euler over the top", 0, 80, 180, 100, 0, 1e-6},
	}
	for _, c := range cases {
		if got := DownAngleDeg(c.r1, c.p1, c.r2, c.p2); math.Abs(got-c.want) > c.tol {
			t.Errorf("%s: DownAngleDeg=%v want %v", c.name, got, c.want)
		}
	}
}

func TestThresholdLatency(t *testing.T) {
	if got := Threshold(6, 90, 0.5); got != 51 {
		t.Fatalf("Threshold(6, 90 deg/s, 0.5 s)=%v want 51", got)
	}
	if got := Threshold(6, -90, -0.5); got != 51 {
		t.Fatalf("negative rate and dt: %v", got)
	}
	// In a 90 deg/s roll, a source 0.1 s older is 9 deg behind: not a disagreement.
	v := NewVoter(Config{SettleSec: 0.001})
	var r Result
	for k := 0; k < 50; k++ {
		sec := float64(k) * 0.2
		roll := 90 * sec
		in := [MaxSources]Sample{
			{Valid: true, Time: at(sec), Roll: wrap180(roll), Pitch: 0.01 * float64(k%2)},
			{Valid: true, Time: at(sec - 0.1), Roll: wrap180(roll - 9), Pitch: 0.02 * float64(k%2)},
		}
		r = v.StepFunction(Horizon, at(sec), &in, Context{})
		if k > 2 && r.MaxRatio > 1 {
			t.Fatalf("step %d: ratio %v in a steady roll with 0.1 s latency", k, r.MaxRatio)
		}
	}
	if r.State != OK {
		t.Fatalf("state %v", r.State)
	}
}

func TestNoCompare(t *testing.T) {
	v := NewVoter(Config{})
	r := steady(v, Baro, 0, 60, []float64{3000})
	if r.State != NoComp || r.Voting != 1 {
		t.Fatalf("one source: %v voting %d", r.State, r.Voting)
	}
	r = steady(v, Baro, 60, 61, []float64{math.NaN()})
	if r.State != NoComp || r.Voting != 0 {
		t.Fatalf("no source: %v voting %d", r.State, r.Voting)
	}
}

func TestSettle(t *testing.T) {
	v := NewVoter(Config{})
	r := steady(v, Baro, 0, 29.8, []float64{3000, 3000})
	if r.State != NoComp || !r.Settling[0] || !r.Settling[1] {
		t.Fatalf("before 30 s: %v settling %v", r.State, r.Settling[:2])
	}
	r = steady(v, Baro, 30, 30.2, []float64{3000, 3000})
	if r.State != OK || r.Voting != 2 {
		t.Fatalf("after 30 s: %v voting %d", r.State, r.Voting)
	}
}

// Two sources: miscompare after SetSec (not before), clear only after ClearSec, never an
// isolation (owner decision 2).
func TestTwoSourcesDebounce(t *testing.T) {
	v := NewVoter(Config{})
	steady(v, Baro, 0, 40, []float64{3000, 3050})
	r := steady(v, Baro, 40.2, 42.0, []float64{3000, 3300}) // 1.8 s of disagreement
	if r.State != OK {
		t.Fatalf("1.8 s: %v", r.State)
	}
	r = steady(v, Baro, 42.2, 42.4, []float64{3000, 3300}) // 2.0, 2.2 s
	if r.State != Miscompare {
		t.Fatalf("2.2 s: %v", r.State)
	}
	if r.Isolated[0] || r.Isolated[1] {
		t.Fatal("two sources must never isolate")
	}
	r = steady(v, Baro, 42.6, 47.4, []float64{3000, 3050}) // 4.8 s of agreement
	if r.State != Miscompare {
		t.Fatalf("4.8 s agreement: %v", r.State)
	}
	r = steady(v, Baro, 47.6, 47.8, []float64{3000, 3050})
	if r.State != OK {
		t.Fatalf("5.2 s agreement: %v", r.State)
	}
}

func TestOutlierEachPosition(t *testing.T) {
	for bad := 0; bad < 3; bad++ {
		v := NewVoter(Config{})
		vals := []float64{100, 102, 98}
		steady(v, Heading, 0, 40, vals)
		vals[bad] += 30
		r := steady(v, Heading, 40.2, 41.8, vals)
		if r.State != OK || !r.Outlier[bad] || r.Isolated[bad] {
			t.Fatalf("bad %d at 1.8 s: %v outlier %v isolated %v", bad, r.State, r.Outlier[bad], r.Isolated[bad])
		}
		r = steady(v, Heading, 42.0, 42.2, vals)
		if r.State != Isolated || !r.Isolated[bad] {
			t.Fatalf("bad %d at 2.2 s: %v isolated %v", bad, r.State, r.Isolated[:3])
		}
		for i := 0; i < 3; i++ {
			if i != bad && r.Isolated[i] {
				t.Fatalf("good source %d isolated", i)
			}
		}
		if !r.MidValid || r.MidSlot == bad {
			t.Fatalf("mid value from %d (bad %d)", r.MidSlot, bad)
		}
	}
}

func TestReturnAfterAgreement(t *testing.T) {
	v := NewVoter(Config{})
	steady(v, Airspeed, 0, 40, []float64{100, 101, 99})
	r := steady(v, Airspeed, 40.2, 43, []float64{100, 101, 130})
	if !r.Isolated[2] {
		t.Fatal("not isolated")
	}
	r = steady(v, Airspeed, 43.2, 52.8, []float64{100, 101, 99}) // 9.8 s agreeing
	if !r.Isolated[2] {
		t.Fatal("returned before 10 s")
	}
	r = steady(v, Airspeed, 53.0, 53.4, []float64{100, 101, 99})
	if r.Isolated[2] || r.State != OK {
		t.Fatalf("not returned after 10 s: %v", r.State)
	}
}

func TestNoMajority(t *testing.T) {
	// Three sources all apart.
	v := NewVoter(Config{})
	steady(v, Baro, 0, 40, []float64{3000, 3000, 3000})
	r := steady(v, Baro, 40.2, 43, []float64{3000, 3500, 4000})
	if r.State != Miscompare {
		t.Fatalf("3 apart: %v", r.State)
	}
	for i := 0; i < 3; i++ {
		if r.Isolated[i] {
			t.Fatalf("source %d isolated without a majority", i)
		}
	}
	// Four sources, 2 against 2.
	v = NewVoter(Config{})
	steady(v, Baro, 0, 40, []float64{3000, 3000, 3000, 3000})
	r = steady(v, Baro, 40.2, 43, []float64{3000, 3010, 3500, 3510})
	if r.State != Miscompare {
		t.Fatalf("2 vs 2: %v", r.State)
	}
	for i := 0; i < 4; i++ {
		if r.Isolated[i] {
			t.Fatalf("source %d isolated in a 2 vs 2", i)
		}
	}
}

// A source half-way through a drift agrees with one good source and not the other: pending,
// neither a miscompare nor an isolation.
func TestPendingNotMiscompare(t *testing.T) {
	v := NewVoter(Config{})
	steady(v, Heading, 0, 40, []float64{100, 103, 106})
	r := steady(v, Heading, 40, 60, []float64{100, 103, 107})
	if r.State != OK || r.Outlier[2] || r.Outlier[0] {
		t.Fatalf("chain 100/103/107: %v outliers %v", r.State, r.Outlier[:3])
	}
}

// 3 sources with one outlier, then one drops out (2 left, isolated one among them), then
// it comes back.
func TestDropoutDuringIsolation(t *testing.T) {
	v := NewVoter(Config{})
	steady(v, Baro, 0, 40, []float64{3000, 3000, 3000})
	r := steady(v, Baro, 40.2, 43, []float64{3000, 3000, 3600})
	if r.State != Isolated || !r.Isolated[2] {
		t.Fatalf("isolation: %v", r.State)
	}
	// Source 1 drops out: 0 and the isolated 2 disagree, two sources: miscompare.
	r = steady(v, Baro, 43.2, 46, []float64{3000, math.NaN(), 3600})
	if r.State != Miscompare || r.Voting != 2 {
		t.Fatalf("after dropout: %v voting %d", r.State, r.Voting)
	}
	// Source 1 returns after 3 s (< GapSec): it votes at once, 3 voters again, the
	// miscompare clears after ClearSec.
	r = steady(v, Baro, 46.2, 46.2, []float64{3000, 3000, 3600})
	if r.Settling[1] || r.Voting != 3 {
		t.Fatalf("source 1 back after a short gap: settling %v voting %d", r.Settling[1], r.Voting)
	}
	r = steady(v, Baro, 46.4, 53, []float64{3000, 3000, 3600})
	if r.State != Isolated || !r.Isolated[2] || r.Isolated[0] || r.Isolated[1] {
		t.Fatalf("back to 3: %v isolated %v", r.State, r.Isolated[:3])
	}
}

func TestAirspeedBelowMinimum(t *testing.T) {
	v := NewVoter(Config{})
	r := steady(v, Airspeed, 0, 45, []float64{0, 30})
	if r.State != OK {
		t.Fatalf("both below 35 kt: %v", r.State)
	}
	r = steady(v, Airspeed, 45.2, 48, []float64{40, 20})
	if r.State != Miscompare {
		t.Fatalf("one above 35 kt: %v", r.State)
	}
}

func TestFrozen(t *testing.T) {
	v := NewVoter(Config{})
	var r Result
	for k := 0; k <= 300; k++ { // 60 s at 5 Hz
		sec := float64(k) * 0.2
		roll := 20 * math.Sin(sec/3) // moving
		var in [MaxSources]Sample
		for i := 0; i < 3; i++ {
			in[i] = Sample{Valid: true, Time: at(sec), Roll: roll + 0.3*float64(i), Pitch: 2}
		}
		if sec >= 40 {
			in[2].Roll = 20 * math.Sin(40.0/3)
		}
		r = v.StepFunction(Horizon, at(sec), &in, Context{})
		if sec < 40 && r.Frozen[2] {
			t.Fatalf("frozen at %v s while moving", sec)
		}
	}
	if !r.Frozen[2] || !r.Isolated[2] || r.Frozen[0] || r.Frozen[1] || r.State != Isolated {
		t.Fatalf("frozen %v isolated %v state %v", r.Frozen[:3], r.Isolated[:3], r.State)
	}
	// It moves again and agrees: back after ReturnSec, not before.
	var back float64
	for k := 301; k <= 400; k++ {
		sec := float64(k) * 0.2
		roll := 20 * math.Sin(sec/3)
		var in [MaxSources]Sample
		for i := 0; i < 3; i++ {
			in[i] = Sample{Valid: true, Time: at(sec), Roll: roll + 0.3*float64(i), Pitch: 2}
		}
		r = v.StepFunction(Horizon, at(sec), &in, Context{})
		if back == 0 && !r.Isolated[2] {
			back = sec
		}
	}
	if back < 60+10 || back > 60+11 || r.Frozen[2] {
		t.Fatalf("returned at %v s (moved again at 60.2 s), frozen %v", back, r.Frozen[2])
	}
}

func TestInhibits(t *testing.T) {
	cfg := Config{InhibitHeadingInBank: true}
	v := NewVoter(cfg)
	bank := Context{BankDeg: 45, BankValid: true}
	var in [MaxSources]Sample
	var r Result
	for k := 0; k <= 250; k++ {
		sec := float64(k) * 0.2
		w := 0.1 * float64(k%2)
		in[0] = Sample{Valid: true, Time: at(sec), Value: 100 + w}
		in[1] = Sample{Valid: true, Time: at(sec), Value: 100 + w}
		if sec > 40 {
			in[1].Value = 130 + w
		}
		ctx := Context{}
		if sec > 40 {
			ctx = bank
		}
		r = v.StepFunction(Heading, at(sec), &in, ctx)
	}
	if !r.Inhibited || r.State != OK {
		t.Fatalf("inhibited in bank: %v inhibited %v", r.State, r.Inhibited)
	}
	// Default config: no inhibit, the same input miscompares.
	v = NewVoter(Config{})
	for k := 0; k <= 250; k++ {
		sec := float64(k) * 0.2
		w := 0.1 * float64(k%2)
		in[0] = Sample{Valid: true, Time: at(sec), Value: 100 + w}
		in[1] = Sample{Valid: true, Time: at(sec), Value: 100 + w}
		if sec > 40 {
			in[1].Value = 130 + w
		}
		r = v.StepFunction(Heading, at(sec), &in, bank)
	}
	if r.Inhibited || r.State != Miscompare {
		t.Fatalf("default config: %v inhibited %v", r.State, r.Inhibited)
	}
	// Unknown bank never inhibits.
	if NewVoter(cfg).inhibited(Heading, Context{BankDeg: 90}) {
		t.Fatal("inhibit on invalid bank")
	}
	h := NewVoter(Config{InhibitHorizonHighLoad: true, InhibitHeadingOnGround: true})
	if !h.inhibited(Horizon, Context{LoadG: 3.5, LoadValid: true}) || !h.inhibited(Horizon, Context{LoadG: -0.5, LoadValid: true}) ||
		h.inhibited(Horizon, Context{LoadG: 1, LoadValid: true}) {
		t.Fatal("load inhibit")
	}
	if !h.inhibited(Heading, Context{GroundSpeedKt: 10, GSValid: true}) || h.inhibited(Heading, Context{GroundSpeedKt: 60, GSValid: true}) {
		t.Fatal("ground inhibit")
	}
}

func TestResetSource(t *testing.T) {
	v := NewVoter(Config{})
	steady(v, Baro, 0, 40, []float64{3000, 3000, 3000})
	r := steady(v, Baro, 40.2, 43, []float64{3000, 3000, 3600})
	if !r.Isolated[2] {
		t.Fatal("not isolated")
	}
	v.ResetSource(2)
	r = steady(v, Baro, 43.2, 44, []float64{3000, 3000, 3600})
	if r.Isolated[2] || !r.Settling[2] || r.State != OK {
		t.Fatalf("after reset: %v isolated %v settling %v", r.State, r.Isolated[2], r.Settling[2])
	}
}

func TestStepNoAllocation(t *testing.T) {
	v := NewVoter(Config{})
	var in Input
	sec := 0.0
	allocs := testing.AllocsPerRun(200, func() {
		sec += 0.2
		for f := range in {
			for i := 0; i < 4; i++ {
				in[f][i] = Sample{Valid: true, Time: at(sec), Roll: float64(i), Pitch: 1, Value: 100 + float64(i)}
			}
		}
		v.Step(at(sec), &in, Context{})
	})
	if allocs != 0 {
		t.Fatalf("Step allocates %v times", allocs)
	}
}

// A short gap (2 s < GapSec) keeps the settle: a source that comes back 20 deg wrong is
// isolated within SetSec, not after 30 s (12-12 replay finding). A long gap settles again.
func TestShortGapKeepsSettle(t *testing.T) {
	v := NewVoter(Config{})
	steady(v, Horizon, 0, 40, []float64{0, 0, 0})
	steady(v, Horizon, 40.2, 42, []float64{0, 0, math.NaN()}) // 2 s gap
	r := steady(v, Horizon, 42.2, 42.2, []float64{0, 0, 20})
	if r.Settling[2] || r.Voting != 3 {
		t.Fatalf("back after 2 s: settling %v voting %d", r.Settling[2], r.Voting)
	}
	r = steady(v, Horizon, 42.4, 44.4, []float64{0, 0, 20}) // 2.2 s after return
	if !r.Isolated[2] || r.State != Isolated {
		t.Fatalf("2.2 s after a 2 s gap: %v isolated %v", r.State, r.Isolated[2])
	}

	v = NewVoter(Config{})
	steady(v, Horizon, 0, 40, []float64{0, 0, 0})
	steady(v, Horizon, 40.2, 46, []float64{0, 0, math.NaN()}) // 6 s gap
	r = steady(v, Horizon, 46.2, 48.4, []float64{0, 0, 20})
	if !r.Settling[2] || r.Isolated[2] || r.State != OK {
		t.Fatalf("back after 6 s: settling %v isolated %v %v", r.Settling[2], r.Isolated[2], r.State)
	}
}

// Installation offsets: a source reading 5.5 deg nose-low, 250 ft high or 8 deg off in
// heading agrees once its configured offset is applied; a further real error still shows.
func TestOffsets(t *testing.T) {
	v := NewVoter(Config{})
	r := steady(v, Baro, 0, 40, []float64{3000, 3250})
	if r.State != Miscompare {
		t.Fatalf("no offset: %v", r.State)
	}
	cfg := Config{}
	cfg.Offsets[1] = Offset{Pitch: -5.5, AltitudeFt: 250, Heading: 8}
	v = NewVoter(cfg)
	r = steady(v, Baro, 0, 40, []float64{3000, 3250})
	if r.State != OK {
		t.Fatalf("baro with offset: %v", r.State)
	}
	r = steady(v, Heading, 0, 40, []float64{355, 3}) // 3 - 8 = 355
	if r.State != OK || r.MaxDiff > 0.5 {
		t.Fatalf("heading with offset: %v diff %v", r.State, r.MaxDiff)
	}
	var in [MaxSources]Sample
	for k := 0; k <= 250; k++ {
		sec := float64(k) * 0.2
		w := 0.1 * float64(k%2)
		pitch1 := -5.5 + w
		if sec > 45 {
			pitch1 = -12 + w // a real error on top of the offset
		}
		in[0] = Sample{Valid: true, Time: at(sec), Roll: w, Pitch: w}
		in[1] = Sample{Valid: true, Time: at(sec), Roll: w, Pitch: pitch1}
		r = v.StepFunction(Horizon, at(sec), &in, Context{})
		if sec > 31 && sec < 45 && r.State != OK {
			t.Fatalf("pitch with offset at %v s: %v ratio %v", sec, r.State, r.MaxRatio)
		}
	}
	if r.State != Miscompare {
		t.Fatalf("real error over the offset: %v", r.State)
	}
	// The caller's samples are not modified.
	if in[1].Pitch > -11 {
		t.Fatalf("input modified: %v", in[1].Pitch)
	}
}

// The power-up self-test passes on the comparator as built, quickly enough to run at start.
func TestSelfTest(t *testing.T) {
	start := time.Now()
	if !SelfTest() {
		t.Fatal("SelfTest failed")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("SelfTest took %v", d)
	}
}

// Nearest tells the wrong source from the good ones: far from everyone, against close to one.
func TestNearest(t *testing.T) {
	v := NewVoter(Config{SettleSec: 0.001})
	r := steady(v, Baro, 0, 1, []float64{3000, 3050, 3900})
	if math.Abs(r.Nearest[0]-50) > 1e-6 || math.Abs(r.Nearest[1]-50) > 1e-6 || math.Abs(r.Nearest[2]-850) > 1e-6 {
		t.Errorf("nearest %v; want 50, 50, 850", r.Nearest[:3])
	}
	if r.NearestRatio[0] > 1 || r.NearestRatio[2] <= 1 {
		t.Errorf("nearest ratio %v; want only the third above 1", r.NearestRatio[:3])
	}
}

// A held source does not vote, and votes at once when the hold goes, without settling again.
func TestHold(t *testing.T) {
	v := NewVoter(Config{})
	step := func(from, to float64, hold bool) (r Result) {
		for sec := from; sec < to; sec += 0.2 {
			in := [MaxSources]Sample{
				{Valid: true, Time: at(sec), Value: 90},
				{Valid: true, Time: at(sec), Value: 120, Hold: hold},
			}
			r = v.StepFunction(Heading, at(sec), &in, Context{})
		}
		return r
	}
	if r := step(0, 60, true); r.State != NoComp || r.Voting != 1 || r.Votes[1] || r.Settling[1] {
		t.Fatalf("held: %v voting %d votes %v settling %v", r.State, r.Voting, r.Votes[:2], r.Settling[:2])
	}
	if r := step(60, 60.1, false); r.Voting != 2 {
		t.Errorf("hold gone: %d voting; want 2 at once", r.Voting)
	}
	if r := step(60.2, 63, false); r.State != Miscompare {
		t.Errorf("hold gone for 3 s, 30 deg apart: %v; want a miscompare", r.State)
	}
}
