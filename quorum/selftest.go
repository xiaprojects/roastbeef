package quorum

import "time"

// SelfTest is the power-up test of the comparator (QRM-080): with the default thresholds and
// a simulated clock, every function must report agreement when three sources agree, isolate
// the one an injected difference makes wrong and no other, and miscompare when two sources
// disagree. It touches no running Voter and takes a few milliseconds.
func SelfTest() bool {
	const step = 200 * time.Millisecond
	for f := Function(0); f < NumFunctions; f++ {
		for bad := 0; bad < 3; bad++ {
			v := NewVoter(Config{})
			now := time.Unix(0, 0)
			// run feeds n sources for d, source bad off by diff, and returns the last result.
			run := func(d time.Duration, n int, diff float64) (r Result) {
				for end := now.Add(d); now.Before(end); now = now.Add(step) {
					var in [MaxSources]Sample
					// Every source moves a little, together: none is frozen.
					base := 100 + float64(now.UnixMilli()/200%2)
					for i := 0; i < n; i++ {
						s := Sample{Valid: true, Time: now, Roll: base - 100, Value: base}
						if i == bad {
							s.Roll += diff
							s.Value += diff
						}
						in[i] = s
					}
					r = v.StepFunction(f, now, &in, Context{})
				}
				return r
			}
			inject := 3 * []float64{v.cfg.RollDeg, v.cfg.HeadingDeg, v.cfg.AltitudeFt, v.cfg.AirspeedKt}[f]
			if r := run(40*time.Second, 3, 0); r.State != OK || r.Voting != 3 {
				return false
			}
			r := run(5*time.Second, 3, inject)
			if r.State != Isolated {
				return false
			}
			for i := range r.Isolated {
				if r.Isolated[i] != (i == bad) {
					return false
				}
			}
			if bad < 2 {
				v.ResetSource(0)
				v.ResetSource(1)
				v.ResetSource(2)
				run(40*time.Second, 2, 0)
				if r := run(5*time.Second, 2, inject); r.State != Miscompare {
					return false
				}
			}
		}
	}
	return true
}
