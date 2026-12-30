/*
	as396b_test.go: our attitude against the limits of SAE AS396B, the standard of FAA TSO-C4c and
	ETSO-C4c (bank and pitch instruments), where a simulation can tell. The simulated flight and
	board are those of sensors_test.go, with perfect sensors: a limit missed here is missed in the
	aircraft too, a limit met here is still to be shown with the real unit.
	The whole comparison: docs/certification/attitude-as396b.md.
*/

package main

import (
	"math"
	"testing"

	"github.com/xiaprojects/goflying/ahrs"
)

// standardTurn is the turn of AS396B 4.5: straight and level at 156 kt, then 180 deg at 3 deg/s,
// coordinated, dir 1 right and -1 left, and straight on. It rolls in and out at 10 deg/s.
func standardTurn(start, dir float64) (path flight, bankDeg, end float64) {
	const v = 156.0 // kt
	rate := 3 * ahrs.Deg
	bank := math.Atan(v * rate / ahrs.G)
	k := 10 * ahrs.Deg
	ramp := bank / k
	inRamp := ahrs.G / v * -math.Log(math.Cos(bank)) / k // heading gained rolling in, and rolling out
	hold := (math.Pi - 2*inRamp) / rate
	end = start + 2*ramp + hold
	return func(t float64) (roll, pitch, heading, gs, track, climb float64, g gpsState) {
		var r, h float64
		switch tt := t - start; {
		case tt <= 0:
		case tt < ramp:
			r = k * tt
			h = ahrs.G / v * -math.Log(math.Cos(r)) / k
		case tt < ramp+hold:
			r = bank
			h = inRamp + rate*(tt-ramp)
		case tt < 2*ramp+hold:
			r = bank - k*(tt-ramp-hold)
			h = math.Pi - ahrs.G/v*-math.Log(math.Cos(r))/k
		default:
			h = math.Pi
		}
		h = math.Mod(dir*h/ahrs.Deg+360, 360)
		return dir * r / ahrs.Deg, 0, h, v, h, 0, gpsGood
	}, bank / ahrs.Deg, end
}

// onTheTable is the unit on a table that turns it, without moving.
func onTheTable(attitude func(t float64) (roll, pitch, heading float64), gps gpsState) flight {
	return func(t float64) (roll, pitch, heading, gs, track, climb float64, g gpsState) {
		roll, pitch, heading = attitude(t)
		return roll, pitch, heading, 0, 0, 0, gps
	}
}

// worstError is the largest error in bank or pitch, deg, from t0 to t1.
func worstError(rows []flown, t0, t1 float64) (worst float64) {
	for _, r := range rows {
		if r.t >= t0 && r.t <= t1 {
			worst = math.Max(worst, math.Max(math.Abs(angleDiffSigned(r.estRoll, r.roll)), math.Abs(r.estPitch-r.pitch)))
		}
	}
	return
}

func as396bFly(t *testing.T, path flight, secs float64) []flown {
	t.Helper()
	cage := levelCage(t, testAircraftMount)
	s := ahrs.NewSimpleAHRS()
	s.SetSensorQuaternion(&cage)
	return flyEngine(t, s, testAircraftMount, path, secs, 1, [3]float64{})
}

// 4.5, turn error: at most 3 deg in bank or pitch from a coordinated turn of 180 deg in a minute at
// 156 kt, in it and after it. Measured, with a GPS fix: 0.7 deg rolling in and out, 0.2 in the turn.
// Without a fix the horizon levels in the turn: TestAttitudeThroughAGPSOutage (RB-HLR-ATT-350).
// Covers: RB-SYS-ATT-030
func TestAS396BTurnError(t *testing.T) {
	withAttitudeSettings(t)
	for _, dir := range []float64{1, -1} {
		path, bank, end := standardTurn(60, dir)
		rows := as396bFly(t, path, end+60)
		got := worstError(rows, 50, end+60)
		t.Logf("dir %+.0f, %.1f deg of bank: worst %.2f deg, steady in the turn %.2f", dir, bank, got, worstError(rows, 66, end-3))
		if got > 3 {
			t.Errorf("dir %+.0f: bank or pitch off by up to %.1f deg, the limit is 3", dir, got)
		}
	}
}

// 4.1, operating range: operable after 360 deg in bank and 360 deg in pitch. The standard gives no
// time; here within the 3 deg of the turn from 30 s after the figure on. Measured: 0.9 deg from 10 s
// after a roll; after a loop, 49 deg in it, 27 in the 5 s after it, 3.5 from 10 s on, 0.1 from 30 s on.
// Covers: RB-SYS-ATT-030
func TestAS396BAfterManoeuvres(t *testing.T) {
	withAttitudeSettings(t)
	const start = 60.0
	for _, m := range []struct {
		name string
		path flight
		secs float64
	}{
		{"roll right", aileronRoll(start, 4, 1), 4}, {"roll left", aileronRoll(start, 4, -1), 4},
		{"slow roll", aileronRoll(start, 12, 1), 12}, {"loop", loop(start), 14},
	} {
		var in, after5, after10, after30 float64
		for _, r := range as396bFly(t, m.path, start+m.secs+60) {
			since := r.t - start - m.secs
			if math.IsNaN(r.tilt) || since > 0 && !r.valid {
				t.Fatalf("%s: no attitude %.1f s after it", m.name, since)
			}
			switch {
			case since <= 0:
				in = math.Max(in, r.tilt)
			case since <= 5:
				after5 = math.Max(after5, r.tilt)
			case since >= 30:
				after30 = math.Max(after30, r.tilt)
			case since >= 10:
				after10 = math.Max(after10, r.tilt)
			}
		}
		t.Logf("%-10s in it %.1f deg, 5 s after it %.1f, from 10 s on %.1f, from 30 s on %.1f", m.name, in, after5, after10, after30)
		if after30 > 3 {
			t.Errorf("%s: vertical off by %.1f deg 30 s after it", m.name, after30)
		}
	}
}

// 4.3.1, range: at least 25 deg of pitch and 100 deg of bank, either way. 6.2, settling: on a table
// that swings 7.5 deg about each axis 6 times a minute for 30 minutes, then level: within 1 deg.
// 6.3, verticality: 180 deg of azimuth in 10 s on a level table: less than 1 deg. On a table the unit
// does not move; with and without a GPS fix.
// Covers: RB-SYS-ATT-030
func TestAS396BOnTheTable(t *testing.T) {
	withAttitudeSettings(t)
	for name, gps := range map[string]gpsState{"GPS fix": gpsGood, "no GPS": gpsLost} {
		for _, a := range [][2]float64{{100, 0}, {-100, 0}, {0, 25}, {0, -25}, {100, 25}, {-100, -25}} {
			rows := as396bFly(t, onTheTable(func(tt float64) (roll, pitch, heading float64) {
				// 0.001: the simulator takes bank with no pitch at all for a turn in flight
				return rampedAngle(a[0], 5, tt-30), rampedAngle(a[1], 5, tt-30) + 0.001, 0
			}, gps), 90)
			if e := worstError(rows, 60, 90); e > 1 || !rows[len(rows)-1].valid {
				t.Errorf("%s: at %.0f deg of bank and %.0f of pitch the attitude is off by %.1f deg", name, a[0], a[1], e)
			}
		}

		rows := as396bFly(t, onTheTable(func(tt float64) (roll, pitch, heading float64) {
			if tt < 60 || tt > 1860 {
				return 0, 0, 0
			}
			a := 7.5 * math.Sin(2*math.Pi*(tt-60)/10)
			return a, a, math.Mod(a+360, 360)
		}, gps), 1920)
		settling := worstError(rows, 1860, 1920)

		rows = as396bFly(t, onTheTable(func(tt float64) (roll, pitch, heading float64) {
			return 0, 0, rampedAngle(180, 10, tt-60)
		}, gps), 120)
		verticality := worstError(rows, 60, 120)
		t.Logf("%s: settling error %.2f deg, verticality %.2f", name, settling, verticality)
		if settling > 1 || verticality >= 1 {
			t.Errorf("%s: settling error %.1f deg, verticality %.1f; the limit is 1", name, settling, verticality)
		}
	}
}
