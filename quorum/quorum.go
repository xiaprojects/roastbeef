// Package quorum compares up to MaxSources sources of the same function (horizon, heading,
// barometric altitude, airspeed), raises a miscompare when they disagree and, with three or
// more, isolates the one that is wrong.
//
// Design: docs/tech-debt/sensor-quorum.md §3. The package has no globals and does not read
// the clock: the caller passes the time of each step and the samples, so the same code runs
// in the daemon, in the replay tool and in the tests. A step allocates nothing.
//
// The voter never chooses what is displayed. It reports, per function, which sources are
// isolated; the caller's priority selection treats them as unhealthy (§3.1).
package quorum

import (
	"math"
	"time"
)

// MaxSources is the number of source slots per function. The caller assigns each source a
// fixed slot and keeps it while the source exists.
const MaxSources = 8

// Function is a compared quantity.
type Function int

const (
	Horizon  Function = iota // roll and pitch
	Heading                  // magnetic heading, deg
	Baro                     // pressure altitude, ft
	Airspeed                 // indicated airspeed, kt
	NumFunctions
)

func (f Function) String() string {
	switch f {
	case Horizon:
		return "Horizon"
	case Heading:
		return "Heading"
	case Baro:
		return "Baro"
	case Airspeed:
		return "Airspeed"
	}
	return "Unknown"
}

// State of one function. The numbers are the ones `/status` carries (§6.2).
type State int

const (
	NoComp     State = 0 // fewer than two sources to compare
	OK         State = 1 // the sources agree
	Isolated   State = 2 // a source was isolated, the others agree
	Miscompare State = 3 // the sources disagree and the vote cannot say which is wrong
)

func (s State) String() string {
	switch s {
	case NoComp:
		return "NO COMP"
	case OK:
		return "OK"
	case Isolated:
		return "ISOLATED"
	case Miscompare:
		return "MISCOMPARE"
	}
	return "UNKNOWN"
}

// Fixed limits that are not settings.
const (
	// InhibitHeadingBankDeg: with InhibitHeadingInBank, no heading compare above this bank.
	InhibitHeadingBankDeg = 30.0
	// InhibitHeadingGroundKt: with InhibitHeadingOnGround, no heading compare below this GS.
	InhibitHeadingGroundKt = 30.0
	// InhibitHorizonMaxG, InhibitHorizonMinG: with InhibitHorizonHighLoad, no horizon
	// compare outside this load factor.
	InhibitHorizonMaxG = 3.0
	InhibitHorizonMinG = 0.0
	// maxRateGap: two samples further apart than this give no rate.
	maxRateGap = time.Second
)

// Config holds the thresholds. A zero or negative field means its default (Defaults()).
// The first eight are the settings of §3.3 (Quorum_*).
type Config struct {
	PitchDeg      float64 // Quorum_PitchDeg, default 5
	RollDeg       float64 // Quorum_RollDeg, default 6: limit on the down-vector angle
	HeadingDeg    float64 // Quorum_HeadingDeg, default 6
	AltitudeFt    float64 // Quorum_AltitudeFt, default 200
	AirspeedKt    float64 // Quorum_AirspeedKt, default 10
	AirspeedMinKt float64 // Quorum_AirspeedMinKt, default 35: below it on both, no compare
	SetSec        float64 // Quorum_SetSec, default 2: continuous disagreement before acting
	ClearSec      float64 // Quorum_ClearSec, default 5: continuous agreement before a miscompare clears

	ReturnSec float64 // default 10: an isolated source agrees this long before it returns
	SettleSec float64 // default 30: a source votes only this long after it starts
	// GapSec, default 5: a source back after a gap shorter than this keeps its settle and
	// votes at once; after a longer gap, or when new, it settles again for SettleSec.
	GapSec    float64
	FrozenSec float64 // default 5: window of the frozen-value detector

	// Offsets, by slot: each source's constant installation error, subtracted from its
	// readings before any comparison. Default 0. Set from configuration only; the voter never
	// learns them, since that would hide a real drift.
	Offsets [MaxSources]Offset

	// Flight-regime inhibits, open point T2: off by default.
	InhibitHeadingInBank   bool // no heading compare above InhibitHeadingBankDeg
	InhibitHeadingOnGround bool // no heading compare below InhibitHeadingGroundKt GS
	InhibitHorizonHighLoad bool // no horizon compare outside InhibitHorizonMinG..MaxG
}

// Offset is what a source reads above the truth, in its installation: corrected reading =
// raw reading - offset. E.g. an AHRS that reads 4 deg nose-low in level flight has Pitch -4.
type Offset struct {
	Roll, Pitch float64 // deg, Horizon
	Heading     float64 // deg, Heading (the corrected heading wraps to 0..360)
	AltitudeFt  float64 // ft, Baro
	AirspeedKt  float64 // kt, Airspeed
}

// Defaults returns the Garmin-derived values of §1.3 and the timers of §3.
func Defaults() Config {
	return Config{
		PitchDeg:      5,
		RollDeg:       6,
		HeadingDeg:    6,
		AltitudeFt:    200,
		AirspeedKt:    10,
		AirspeedMinKt: 35,
		SetSec:        2,
		ClearSec:      5,
		ReturnSec:     10,
		SettleSec:     30,
		GapSec:        5,
		FrozenSec:     5,
	}
}

// WithDefaults returns c with every zero, negative or NaN field replaced by its default.
func (c Config) WithDefaults() Config {
	d := Defaults()
	fix := func(v *float64, def float64) {
		if !(*v > 0) || math.IsInf(*v, 0) {
			*v = def
		}
	}
	fix(&c.PitchDeg, d.PitchDeg)
	fix(&c.RollDeg, d.RollDeg)
	fix(&c.HeadingDeg, d.HeadingDeg)
	fix(&c.AltitudeFt, d.AltitudeFt)
	fix(&c.AirspeedKt, d.AirspeedKt)
	fix(&c.AirspeedMinKt, d.AirspeedMinKt)
	fix(&c.SetSec, d.SetSec)
	fix(&c.ClearSec, d.ClearSec)
	fix(&c.ReturnSec, d.ReturnSec)
	fix(&c.SettleSec, d.SettleSec)
	fix(&c.GapSec, d.GapSec)
	fix(&c.FrozenSec, d.FrozenSec)
	return c
}

// Sample is the latest reading of one source for one function.
type Sample struct {
	// Valid: the caller's checks of §3.2 passed (fresh, in range, present, not flagged by the
	// source itself). An invalid sample does not vote.
	Valid bool
	// Hold: the source is alive, but this reading must not be compared now (a heading made
	// with another source's tilt, in a bank, §3.5). It does not vote and keeps its settle,
	// so it votes again as soon as Hold goes.
	Hold bool
	// Time the reading belongs to (measurement or receipt; the same rule for every source).
	Time time.Time
	// Roll and Pitch, deg, for Horizon. Roll positive right wing down, pitch positive up.
	Roll, Pitch float64
	// Value for the scalar functions: heading deg magnetic, pressure altitude ft, IAS kt.
	Value float64
}

// Input is one step's samples, by function and slot.
type Input [NumFunctions][MaxSources]Sample

// Context is the flight regime, for the optional inhibits. Fields with a false *Valid are
// ignored, so an inhibit never fires on unknown data.
type Context struct {
	BankDeg       float64
	BankValid     bool
	GroundSpeedKt float64
	GSValid       bool
	LoadG         float64
	LoadValid     bool
}

// Result of one function after a step.
type Result struct {
	State     State
	Voting    int  // sources that voted: valid and settled (isolated and frozen ones included)
	Inhibited bool // a flight-regime inhibit held the vote this step

	Isolated [MaxSources]bool // not to be used for this function
	Frozen   [MaxSources]bool // isolated because it did not move while the others did
	Settling [MaxSources]bool // excluded: started (or back after GapSec or more) less than SettleSec ago
	Outlier  [MaxSources]bool // agrees with no member of the majority now (isolated after SetSec)
	Votes    [MaxSources]bool // voted this step

	// Nearest is each voting source's difference to the voting source closest to it, in the
	// unit of MaxDiff, and NearestRatio the same divided by the threshold. With three or more
	// it tells who is off: the wrong source is far from everyone, a good one is not.
	Nearest, NearestRatio [MaxSources]float64

	// MaxDiff is the largest pairwise difference among the voting sources, in the
	// function's unit (Horizon: the larger of the down-vector angle and the pitch
	// difference, deg). MaxRatio is the same divided by its threshold: > 1 is a disagreement.
	MaxDiff, MaxRatio float64

	// Mid value of the voting sources (medoid), for logging only; valid with 3 or more.
	MidValid          bool
	MidSlot           int
	MidRoll, MidPitch float64 // Horizon
	MidValue          float64 // scalar functions
}

// slot is the voter's memory of one source for one function.
type slot struct {
	present   bool
	startedAt time.Time
	lastSeen  time.Time // last step with a valid sample

	haveLast     bool
	lastTime     time.Time
	lastA, lastB float64
	rateA, rateB float64 // per second: roll and pitch for Horizon, else Value and 0

	anchorA, anchorB       float64 // frozen detector: small movement
	movedAt                time.Time
	bigAnchorA, bigAnchorB float64 // frozen detector: large movement of the others
	bigMovedAt             time.Time

	outlierSince time.Time
	agreeSince   time.Time
	isolated     bool
	frozen       bool // isolated as frozen; cleared when the source moves again
}

type funcState struct {
	slots      [MaxSources]slot
	misSince   time.Time
	okSince    time.Time
	miscompare bool
}

// Voter runs the quorum for every function. Not safe for concurrent use.
type Voter struct {
	cfg     Config
	fn      [NumFunctions]funcState
	Results [NumFunctions]Result // after the last Step
}

// NewVoter returns a voter with cfg (zero fields take their defaults).
func NewVoter(cfg Config) *Voter {
	return &Voter{cfg: cfg.WithDefaults()}
}

// SetConfig changes the thresholds; state is kept.
func (v *Voter) SetConfig(cfg Config) { v.cfg = cfg.WithDefaults() }

// Config returns the thresholds in use.
func (v *Voter) Config() Config { return v.cfg }

// ResetSource forgets a slot in every function, e.g. when its device is removed from the
// settings: an isolation is cleared and the source settles again when it comes back.
func (v *Voter) ResetSource(s int) {
	if s < 0 || s >= MaxSources {
		return
	}
	for f := range v.fn {
		v.fn[f].slots[s] = slot{}
	}
}

// Step runs one vote of every function at time now and returns the results (also in
// v.Results). It allocates nothing.
func (v *Voter) Step(now time.Time, in *Input, ctx Context) *[NumFunctions]Result {
	for f := Function(0); f < NumFunctions; f++ {
		v.Results[f] = v.StepFunction(f, now, &in[f], ctx)
	}
	return &v.Results
}

// StepFunction runs one vote of function f.
func (v *Voter) StepFunction(f Function, now time.Time, in *[MaxSources]Sample, ctx Context) Result {
	var r Result
	if f < 0 || f >= NumFunctions {
		return r
	}
	c := &v.cfg
	fs := &v.fn[f]

	// 0. Installation offsets, on a copy of the samples.
	corr := *in
	for i := range corr {
		applyOffset(&corr[i], f, &c.Offsets[i])
	}
	in = &corr

	// 1. Per-source bookkeeping: presence, settle, rate, frozen anchors.
	var voting [MaxSources]bool
	for i := range in {
		s := &in[i]
		st := &fs.slots[i]
		if !s.Valid || s.Time.IsZero() || !finite(s, f) {
			st.present = false
			st.haveLast = false
			st.outlierSince = time.Time{}
			st.agreeSince = time.Time{}
			continue
		}
		a, b := components(s, f)
		if !st.present {
			st.present = true
			// New, or away longer than GapSec: settle again. A short gap keeps the settle,
			// so a source that comes back wrong is checked at once.
			if st.lastSeen.IsZero() || seconds(now.Sub(st.lastSeen)) >= c.GapSec {
				st.startedAt = now
			}
			st.anchorA, st.anchorB, st.movedAt = a, b, now
			st.bigAnchorA, st.bigAnchorB, st.bigMovedAt = a, b, time.Time{}
		}
		st.lastSeen = now
		v.updateRate(st, s.Time, a, b, f)
		eps, big := moveLimits(f)
		if absDiff(f, a, st.anchorA) > eps || math.Abs(b-st.anchorB) > eps {
			st.anchorA, st.anchorB, st.movedAt = a, b, now
			if st.frozen {
				st.frozen = false // it moves again: it returns as any isolated source
			}
		}
		if absDiff(f, a, st.bigAnchorA) > big || math.Abs(b-st.bigAnchorB) > big {
			st.bigAnchorA, st.bigAnchorB, st.bigMovedAt = a, b, now
		}
		if seconds(now.Sub(st.startedAt)) < c.SettleSec {
			r.Settling[i] = true
			continue
		}
		if s.Hold {
			continue
		}
		voting[i] = true
	}
	n := 0
	for i := range voting {
		if voting[i] {
			n++
		}
	}
	r.Voting, r.Votes = n, voting
	for i := range fs.slots {
		r.Isolated[i], r.Frozen[i] = fs.slots[i].isolated, fs.slots[i].frozen
	}

	// 2. Fewer than two: nothing to compare. A miscompare cannot stand without two sources.
	if n < 2 {
		fs.miscompare = false
		fs.misSince, fs.okSince = time.Time{}, time.Time{}
		for i := range fs.slots {
			fs.slots[i].outlierSince = time.Time{}
			fs.slots[i].agreeSince = time.Time{}
		}
		r.State = NoComp
		return r
	}

	// 3. Pairwise comparison.
	var exceed [MaxSources][MaxSources]bool
	var compared [MaxSources]bool
	for i := 0; i < MaxSources; i++ {
		if !voting[i] {
			continue
		}
		for j := i + 1; j < MaxSources; j++ {
			if !voting[j] {
				continue
			}
			d, ratio := v.compare(f, &in[i], &in[j], &fs.slots[i], &fs.slots[j])
			if d > r.MaxDiff {
				r.MaxDiff = d
			}
			if ratio > r.MaxRatio {
				r.MaxRatio = ratio
			}
			for _, k := range [2]int{i, j} {
				if !compared[k] || ratio < r.NearestRatio[k] {
					r.Nearest[k], r.NearestRatio[k], compared[k] = d, ratio, true
				}
			}
			e := ratio > 1
			exceed[i][j], exceed[j][i] = e, e
		}
	}
	// Frozen: settled, has not moved for FrozenSec while every other voting source moved a
	// lot in that window, at least two did, and they agree with each other: real motion, not
	// a fault step in the others, which must not make a steady good source look frozen. With
	// two sources this never fires. A frozen source is isolated at once (the window is the
	// debounce) and keeps voting, so it returns the normal way: it moves again, then agrees
	// for ReturnSec.
	for i := range in {
		if !voting[i] {
			continue
		}
		st := &fs.slots[i]
		if st.frozen || seconds(now.Sub(st.movedAt)) < c.FrozenSec {
			continue
		}
		others, moved, together := 0, 0, true
		for j := range in {
			if j == i || !voting[j] {
				continue
			}
			for k := j + 1; k < MaxSources; k++ {
				if k != i && voting[k] && exceed[j][k] {
					together = false
				}
			}
			others++
			bm := fs.slots[j].bigMovedAt
			if !bm.IsZero() && seconds(now.Sub(bm)) < c.FrozenSec && bm.After(st.movedAt) {
				moved++
			}
		}
		if together && moved >= 2 && moved == others {
			st.frozen, st.isolated = true, true
			st.outlierSince, st.agreeSince = time.Time{}, time.Time{}
		}
	}
	for i := range fs.slots {
		r.Isolated[i], r.Frozen[i] = fs.slots[i].isolated, fs.slots[i].frozen
	}
	v.mid(f, in, &voting, &r)

	// 4. Inhibits hold everything: no timer runs, no flag changes.
	if v.inhibited(f, ctx) {
		r.Inhibited = true
		for i := range fs.slots {
			fs.slots[i].outlierSince = time.Time{}
			fs.slots[i].agreeSince = time.Time{}
		}
		fs.misSince, fs.okSince = time.Time{}, time.Time{}
		r.State = v.state(fs)
		return r
	}

	// 5. Instant analysis: the majority is the largest group of sources that all agree
	// with each other, when it has more than half of the voting sources and no other group
	// of that size exists. A source outside it that agrees with none of its members is an
	// outlier. A source outside it that agrees with some is pending (neither). Without a
	// majority the function miscompares: with two sources, any disagreement.
	var agree [MaxSources]uint16 // bit j: i agrees with j (i agrees with itself)
	var voteMask uint16
	for i := 0; i < MaxSources; i++ {
		if !voting[i] {
			continue
		}
		voteMask |= 1 << i
		for j := 0; j < MaxSources; j++ {
			if voting[j] && !exceed[i][j] {
				agree[i] |= 1 << j
			}
		}
	}
	majority, bestSize, bestCount := uint16(0), 0, 0
	// Enumerate the subsets of voteMask (at most 255).
	for m := voteMask; m != 0; m = (m - 1) & voteMask {
		size := bits16(m)
		if size < bestSize {
			continue
		}
		clique := true
		for i := 0; i < MaxSources; i++ {
			if m&(1<<i) != 0 && m&^agree[i] != 0 {
				clique = false
				break
			}
		}
		if !clique {
			continue
		}
		if size > bestSize {
			majority, bestSize, bestCount = m, size, 1
		} else {
			bestCount++
		}
	}
	noMajority := false
	if !(2*bestSize > n && bestCount == 1) {
		majority = 0
		// An ambiguous split where every source still agrees with another (a source halfway
		// through a drift) is pending, not a miscompare. A miscompare needs a source that
		// agrees with nobody, or two sources that disagree.
		// An even split (two sources that disagree, 2 against 2) is a miscompare too.
		noMajority = 2*bestSize == n || !everyoneHasAPartner(agree, voteMask)
	}
	for i := 0; i < MaxSources; i++ {
		if majority != 0 && voting[i] && majority&(1<<i) == 0 && agree[i]&majority == 0 {
			r.Outlier[i] = true
		}
	}

	// 6. Isolation, debounced by SetSec; return after ReturnSec inside the majority.
	for i := 0; i < MaxSources; i++ {
		st := &fs.slots[i]
		if !voting[i] {
			st.outlierSince = time.Time{}
			st.agreeSince = time.Time{}
			continue
		}
		if r.Outlier[i] {
			st.agreeSince = time.Time{}
			if st.isolated {
				continue
			}
			if st.outlierSince.IsZero() {
				st.outlierSince = now
			}
			if seconds(now.Sub(st.outlierSince)) >= c.SetSec {
				st.isolated = true
				st.outlierSince = time.Time{}
			}
			continue
		}
		st.outlierSince = time.Time{}
		if !st.isolated {
			continue
		}
		if st.frozen || majority&(1<<i) == 0 {
			st.agreeSince = time.Time{}
			continue
		}
		if st.agreeSince.IsZero() {
			st.agreeSince = now
		}
		if seconds(now.Sub(st.agreeSince)) >= c.ReturnSec {
			st.isolated = false
			st.agreeSince = time.Time{}
		}
	}
	for i := range fs.slots {
		r.Isolated[i] = fs.slots[i].isolated
	}

	// 7. Miscompare, debounced by SetSec / ClearSec. A disagreement that is only the
	// (pending or done) isolation of outliers is not a miscompare.
	if noMajority {
		fs.okSince = time.Time{}
		if fs.misSince.IsZero() {
			fs.misSince = now
		}
		if seconds(now.Sub(fs.misSince)) >= c.SetSec {
			fs.miscompare = true
		}
	} else {
		fs.misSince = time.Time{}
		if fs.miscompare {
			if fs.okSince.IsZero() {
				fs.okSince = now
			}
			if seconds(now.Sub(fs.okSince)) >= c.ClearSec {
				fs.miscompare = false
				fs.okSince = time.Time{}
			}
		}
	}
	r.State = v.state(fs)
	return r
}

func (v *Voter) state(fs *funcState) State {
	if fs.miscompare {
		return Miscompare
	}
	for i := range fs.slots {
		if fs.slots[i].isolated {
			return Isolated
		}
	}
	return OK
}

func (v *Voter) inhibited(f Function, ctx Context) bool {
	c := &v.cfg
	switch f {
	case Heading:
		if c.InhibitHeadingInBank && ctx.BankValid && math.Abs(ctx.BankDeg) > InhibitHeadingBankDeg {
			return true
		}
		if c.InhibitHeadingOnGround && ctx.GSValid && ctx.GroundSpeedKt < InhibitHeadingGroundKt {
			return true
		}
	case Horizon:
		if c.InhibitHorizonHighLoad && ctx.LoadValid &&
			(ctx.LoadG > InhibitHorizonMaxG || ctx.LoadG < InhibitHorizonMinG) {
			return true
		}
	}
	return false
}

// compare returns the difference of two sources in the function's unit and its ratio to
// the threshold (with the latency term). For Horizon the ratio is the larger of the
// down-vector and pitch ratios.
func (v *Voter) compare(f Function, a, b *Sample, sa, sb *slot) (diff, ratio float64) {
	c := &v.cfg
	dt := math.Abs(seconds(a.Time.Sub(b.Time)))
	switch f {
	case Horizon:
		rate := math.Max(math.Max(math.Abs(sa.rateA), math.Abs(sb.rateA)),
			math.Max(math.Abs(sa.rateB), math.Abs(sb.rateB)))
		down := DownAngleDeg(a.Roll, a.Pitch, b.Roll, b.Pitch)
		pitch := math.Abs(a.Pitch - b.Pitch)
		pitchRate := math.Max(math.Abs(sa.rateB), math.Abs(sb.rateB))
		r1 := down / Threshold(c.RollDeg, rate, dt)
		r2 := pitch / Threshold(c.PitchDeg, pitchRate, dt)
		return math.Max(down, pitch), math.Max(r1, r2)
	case Heading:
		d := HeadingDiffDeg(a.Value, b.Value)
		rate := math.Max(math.Abs(sa.rateA), math.Abs(sb.rateA))
		return d, d / Threshold(c.HeadingDeg, rate, dt)
	case Baro:
		d := math.Abs(a.Value - b.Value)
		rate := math.Max(math.Abs(sa.rateA), math.Abs(sb.rateA))
		return d, d / Threshold(c.AltitudeFt, rate, dt)
	case Airspeed:
		d := math.Abs(a.Value - b.Value)
		if a.Value < c.AirspeedMinKt && b.Value < c.AirspeedMinKt {
			return d, 0
		}
		rate := math.Max(math.Abs(sa.rateA), math.Abs(sb.rateA))
		return d, d / Threshold(c.AirspeedKt, rate, dt)
	}
	return 0, 0
}

// mid fills the medoid of the voting sources (3 or more), for logging only.
func (v *Voter) mid(f Function, in *[MaxSources]Sample, voting *[MaxSources]bool, r *Result) {
	if r.Voting < 3 {
		return
	}
	best, bestSum := -1, math.Inf(1)
	for i := 0; i < MaxSources; i++ {
		if !voting[i] {
			continue
		}
		sum := 0.0
		for j := 0; j < MaxSources; j++ {
			if j == i || !voting[j] {
				continue
			}
			switch f {
			case Horizon:
				sum += DownAngleDeg(in[i].Roll, in[i].Pitch, in[j].Roll, in[j].Pitch) +
					math.Abs(in[i].Pitch-in[j].Pitch)
			case Heading:
				sum += HeadingDiffDeg(in[i].Value, in[j].Value)
			default:
				sum += math.Abs(in[i].Value - in[j].Value)
			}
		}
		if sum < bestSum {
			best, bestSum = i, sum
		}
	}
	if best < 0 {
		return
	}
	r.MidValid, r.MidSlot = true, best
	r.MidRoll, r.MidPitch, r.MidValue = in[best].Roll, in[best].Pitch, in[best].Value
}

func (v *Voter) updateRate(st *slot, t time.Time, a, b float64, f Function) {
	if st.haveLast && t.After(st.lastTime) {
		dt := seconds(t.Sub(st.lastTime))
		if t.Sub(st.lastTime) <= maxRateGap {
			st.rateA = signedDiff(f, a, st.lastA) / dt
			st.rateB = (b - st.lastB) / dt
		} else {
			st.rateA, st.rateB = 0, 0
		}
	} else if !st.haveLast {
		st.rateA, st.rateB = 0, 0
	}
	if !st.haveLast || t.After(st.lastTime) {
		st.haveLast = true
		st.lastTime, st.lastA, st.lastB = t, a, b
	}
}

// applyOffset subtracts a source's installation offset from a sample of function f.
func applyOffset(s *Sample, f Function, o *Offset) {
	switch f {
	case Horizon:
		s.Roll = wrap180(s.Roll - o.Roll)
		s.Pitch -= o.Pitch
	case Heading:
		s.Value = math.Mod(s.Value-o.Heading+720, 360)
	case Baro:
		s.Value -= o.AltitudeFt
	case Airspeed:
		s.Value -= o.AirspeedKt
	}
}

// bits16 counts the set bits.
func bits16(m uint16) int {
	n := 0
	for ; m != 0; m &= m - 1 {
		n++
	}
	return n
}

// everyoneHasAPartner: every voting source agrees with at least one other.
func everyoneHasAPartner(agree [MaxSources]uint16, voteMask uint16) bool {
	for i := 0; i < MaxSources; i++ {
		if voteMask&(1<<i) != 0 && agree[i]&^(1<<i) == 0 {
			return false
		}
	}
	return true
}

// components returns the compared numbers of a sample: roll and pitch for Horizon, the
// value and 0 otherwise.
func components(s *Sample, f Function) (float64, float64) {
	if f == Horizon {
		return s.Roll, s.Pitch
	}
	return s.Value, 0
}

func finite(s *Sample, f Function) bool {
	a, b := components(s, f)
	return !math.IsNaN(a) && !math.IsInf(a, 0) && !math.IsNaN(b) && !math.IsInf(b, 0)
}

// moveLimits: the frozen detector's "moved" (eps) and "moved a lot" (big) in the
// function's unit.
func moveLimits(f Function) (eps, big float64) {
	switch f {
	case Baro:
		return 1, 20
	case Airspeed:
		return 0.2, 2
	}
	return 0.05, 2
}

// signedDiff is a - b, wrapped to ±180 for the angles that wrap (roll, heading).
func signedDiff(f Function, a, b float64) float64 {
	if f == Horizon || f == Heading {
		return wrap180(a - b)
	}
	return a - b
}

func absDiff(f Function, a, b float64) float64 { return math.Abs(signedDiff(f, a, b)) }

func seconds(d time.Duration) float64 { return d.Seconds() }

// wrap180 maps an angle to (-180, 180].
func wrap180(d float64) float64 {
	d = math.Mod(d, 360)
	if d > 180 {
		d -= 360
	} else if d <= -180 {
		d += 360
	}
	return d
}

// HeadingDiffDeg is the shortest angle between two headings, 0..180.
func HeadingDiffDeg(a, b float64) float64 { return math.Abs(wrap180(a - b)) }

// downVector is the direction of gravity in the body frame for a roll and pitch (deg).
func downVector(rollDeg, pitchDeg float64) (x, y, z float64) {
	r := rollDeg * math.Pi / 180
	p := pitchDeg * math.Pi / 180
	cp := math.Cos(p)
	return -math.Sin(p), math.Sin(r) * cp, math.Cos(r) * cp
}

// DownAngleDeg is the angle between the body-frame gravity directions of two attitudes,
// 0..180. It has no singularity: at ±90° pitch the roll does not matter, and inverted
// attitudes compare like upright ones.
func DownAngleDeg(roll1, pitch1, roll2, pitch2 float64) float64 {
	x1, y1, z1 := downVector(roll1, pitch1)
	x2, y2, z2 := downVector(roll2, pitch2)
	// atan2 of |cross| and dot is accurate at small angles, where acos is not.
	cx := y1*z2 - z1*y2
	cy := z1*x2 - x1*z2
	cz := x1*y2 - y1*x2
	dot := x1*x2 + y1*y2 + z1*z2
	return math.Atan2(math.Sqrt(cx*cx+cy*cy+cz*cz), dot) * 180 / math.Pi
}

// PitchDiffDeg is the absolute pitch difference.
func PitchDiffDeg(p1, p2 float64) float64 { return math.Abs(p1 - p2) }

// ScalarDiff is the absolute difference of two values.
func ScalarDiff(a, b float64) float64 { return math.Abs(a - b) }

// Threshold is base + |rate| × |dt|: the limit widened by how far the quantity moves in the
// time between two samples (§3.3 latency term).
func Threshold(base, rate, dtSec float64) float64 {
	return base + math.Abs(rate)*math.Abs(dtSec)
}
