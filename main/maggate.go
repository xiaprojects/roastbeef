/*
	This file is part of RB.
	Copyright (C) 2026 XIAPROJECTS SRL
	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.
	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.
	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.
	maggate.go: decides whether a magnetometer sample is a magnetic field
	(RB-HLR-ATT-310, -312, -314). It replaces a per-axis 5 uT deadband, which
	threw away healthy samples whenever an axis lay across the horizontal field.
*/

package main

import (
	"fmt"
	"math"

	"github.com/xiaprojects/roastbeef/common"
)

const (
	// magStuckReads new samples in a row with one axis unchanged while the
	// sample changed (3 s at 20 Hz): that axis is dead or saturated.
	magStuckReads = 60
	// magFrozenReads reads in a row of the identical sample (2 s at 20 Hz):
	// the chip has stopped measuring. The slowest driver (BMX160, 12.5 Hz)
	// repeats a sample twice at most.
	magFrozenReads = 40
	// The accepted band of the field magnitude around its running mean.
	magSpikeLow  = 0.5
	magSpikeHigh = 1.5
	// magMeanWarmup samples are averaged before the band applies (1 s).
	magMeanWarmup = 20
	// magMeanAlpha: exponential mean with a 30 s time constant at 20 Hz.
	magMeanAlpha = 1.0 / 600
	// magReseedReads samples in a row outside the band (10 s): the field has
	// changed for good, not spiked, so the mean restarts from it.
	magReseedReads = 200
)

// magGate holds the history the checks need. The zero value is ready; reset
// it when the IMU is (re)connected.
type magGate struct {
	last           [3]float64
	haveLast       bool
	lastOK         bool
	lastWhy        string
	same           [3]int // new samples with this axis unchanged
	frozen         int    // reads of the identical sample
	mean           float64
	n              int
	calibrated     bool // the magnitudes in mean are of the calibrated field
	outOfBand      int
	rejectedSpikes int // for the log
}

// check reports whether raw is a usable magnetometer sample, and why not.
// norm is the field magnitude for the spike test: of the calibrated field when
// calibrated is true, else of raw (see magGateNorm).
func (g *magGate) check(raw [3]float64, norm float64, calibrated bool) (bool, string) {
	for _, v := range raw {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false, "magnetometer sample is not a number"
		}
	}
	if raw == [3]float64{} {
		return false, "magnetometer reads an all-zero field"
	}

	// The same sample again: the driver had nothing new. It keeps the verdict
	// of the first time, until it has lasted too long.
	if g.haveLast && raw == g.last {
		if g.frozen++; g.frozen >= magFrozenReads {
			return g.verdict(false, fmt.Sprintf("magnetometer has given the same sample for %d reads", g.frozen))
		}
		return g.lastOK, g.lastWhy
	}
	g.frozen = 0
	for i := range raw {
		if g.haveLast && raw[i] == g.last[i] {
			g.same[i]++
		} else {
			g.same[i] = 0
		}
	}
	g.last, g.haveLast = raw, true
	for i, n := range g.same {
		if n >= magStuckReads {
			return g.verdict(false, fmt.Sprintf("magnetometer axis %c has not changed for %d samples", "XYZ"[i], n))
		}
	}

	if math.IsNaN(norm) || math.IsInf(norm, 0) || norm <= 0 {
		return g.verdict(false, "magnetometer field magnitude is not usable")
	}
	if calibrated != g.calibrated {
		// Raw and calibrated magnitudes are on different scales.
		g.mean, g.n, g.outOfBand, g.calibrated = 0, 0, 0, calibrated
	}
	if g.n < magMeanWarmup {
		g.mean = (g.mean*float64(g.n) + norm) / float64(g.n+1)
		g.n++
		return g.verdict(true, "")
	}
	if r := norm / g.mean; r < magSpikeLow || r > magSpikeHigh {
		g.rejectedSpikes++
		if g.outOfBand++; g.outOfBand >= magReseedReads {
			g.mean, g.n, g.outOfBand = norm, 1, 0
		}
		return g.verdict(false, fmt.Sprintf("magnetometer field magnitude %.2f times its recent mean", r))
	}
	g.outOfBand = 0
	g.mean += magMeanAlpha * (norm - g.mean)
	return g.verdict(true, "")
}

func (g *magGate) verdict(ok bool, why string) (bool, string) {
	g.lastOK, g.lastWhy = ok, why
	return ok, why
}

// magGateNorm returns the magnitude the spike test uses: of the sample put
// through the stored envelope calibration (not normalised: about 1 for the
// local field) while one exists and is not being taken, since a hard-iron
// offset makes the raw magnitude swing with attitude; else of the raw sample.
func magGateNorm(m1, m2, m3 float64) (norm float64, calibrated bool) {
	MagnetometerDataMutex.Lock()
	md := mySituation.Magnetometer
	MagnetometerDataMutex.Unlock()
	if !md.Calibrating && md.MagMaxX > md.MagMinX && md.MagMaxY > md.MagMinY && md.MagMaxZ > md.MagMinZ {
		x, y, z := common.CalibrateFromMag(m1, m2, m3,
			md.MagMinX, md.MagMaxX, md.MagMinY, md.MagMaxY, md.MagMinZ, md.MagMaxZ, false)
		return math.Sqrt(x*x + y*y + z*z), true
	}
	return math.Sqrt(m1*m1 + m2*m2 + m3*m3), false
}
