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

	magcal.go: magnetometer calibration from recorded samples.

	The min/max envelope collected during a flat turn on the ground is a poor
	calibration: the Z axis never sweeps its range, the field on the apron is
	not the field in flight, and the smoothed extremes clip. Fitting an
	axis-aligned ellipsoid to samples recorded in flight - where the aircraft
	banks and pitches through the field - gives the hard-iron centre and the
	per-axis scale directly, and the fit quality (the spread of |m|) says how
	much soft iron is left over.
*/

package common

import (
	"fmt"
	"math"
)

// MagCalibration is a hard-iron centre and per-axis semi-range, the same
// model CalibrateFromMag applies: (m - Centre) / Semi.
type MagCalibration struct {
	Centre [3]float64
	Semi   [3]float64
}

// Envelope returns the calibration as the min/max pairs MagnetometerData
// stores: minX, maxX, minY, maxY, minZ, maxZ.
func (c MagCalibration) Envelope() [6]float64 {
	return [6]float64{
		c.Centre[0] - c.Semi[0], c.Centre[0] + c.Semi[0],
		c.Centre[1] - c.Semi[1], c.Centre[1] + c.Semi[1],
		c.Centre[2] - c.Semi[2], c.Centre[2] + c.Semi[2],
	}
}

// Magnitude returns |m| after applying the calibration; 1 for a perfect fit.
func (c MagCalibration) Magnitude(x, y, z float64) float64 {
	cx, cy, cz := CalibrateFromMag(x, y, z,
		c.Centre[0]-c.Semi[0], c.Centre[0]+c.Semi[0],
		c.Centre[1]-c.Semi[1], c.Centre[1]+c.Semi[1],
		c.Centre[2]-c.Semi[2], c.Centre[2]+c.Semi[2], false)
	return math.Sqrt(cx*cx + cy*cy + cz*cz)
}

// MinSweep is the fraction of an axis's fitted diameter the samples must
// actually span for that axis to count as determined. An ellipsoid fit to an
// arc is not identifiable: centre and radius trade off along the unswept
// direction, and the residual stays small - a flight that banked little can
// return |m| = 1.000 +/- 0.007 around a Z centre hundreds of counts and a
// radius three times off. Only a real sweep pins them down.
const MinSweep = 0.55

// Sweep returns, per axis, how much of the fitted diameter the samples span.
// Values below MinSweep mean that axis is guesswork, however good the residual.
func Sweep(samples [][3]float64, cal MagCalibration) (s [3]float64) {
	if len(samples) == 0 {
		return
	}
	var lo, hi [3]float64
	for i := 0; i < 3; i++ {
		lo[i], hi[i] = samples[0][i], samples[0][i]
	}
	for _, p := range samples {
		for i := 0; i < 3; i++ {
			lo[i] = math.Min(lo[i], p[i])
			hi[i] = math.Max(hi[i], p[i])
		}
	}
	for i := 0; i < 3; i++ {
		if cal.Semi[i] > 0 {
			s[i] = (hi[i] - lo[i]) / (2 * cal.Semi[i])
		}
	}
	return
}

// WellSwept reports whether every axis meets MinSweep.
func WellSwept(samples [][3]float64, cal MagCalibration) bool {
	s := Sweep(samples, cal)
	return s[0] >= MinSweep && s[1] >= MinSweep && s[2] >= MinSweep
}

// FitMagEllipsoid fits an axis-aligned ellipsoid to raw magnetometer samples
// by linear least squares on a x^2 + b y^2 + c z^2 + d x + e y + f z = 1.
//
// ok is false when the samples do not constrain all three axes (typically Z,
// when the aircraft never banked or pitched) or the fit is not an ellipsoid.
// Samples are centred and scaled before solving so the normal equations stay
// well conditioned for raw counts in the thousands.
//
// A small residual is NOT enough to trust the result: check Sweep/WellSwept.
func FitMagEllipsoid(samples [][3]float64) (cal MagCalibration, ok bool) {
	if len(samples) < 12 {
		return cal, false
	}
	var mean [3]float64
	for _, s := range samples {
		for i := range mean {
			mean[i] += s[i]
		}
	}
	for i := range mean {
		mean[i] /= float64(len(samples))
	}
	// To the size of the data, whatever the unit of the driver: uT, milligauss or counts.
	scale := 0.0
	for _, s := range samples {
		for i := range mean {
			scale += (s[i] - mean[i]) * (s[i] - mean[i])
		}
	}
	if scale = math.Sqrt(scale / float64(len(samples))); !(scale > 0) {
		return cal, false
	}

	var ata [6][6]float64
	var atb [6]float64
	for _, s := range samples {
		x := (s[0] - mean[0]) / scale
		y := (s[1] - mean[1]) / scale
		z := (s[2] - mean[2]) / scale
		v := [6]float64{x * x, y * y, z * z, x, y, z}
		for i := 0; i < 6; i++ {
			atb[i] += v[i]
			for j := 0; j < 6; j++ {
				ata[i][j] += v[i] * v[j]
			}
		}
	}
	p, solved := solve6(ata, atb)
	if !solved || p[0] <= 0 || p[1] <= 0 || p[2] <= 0 {
		return cal, false
	}
	a, b, c, d, e, f := p[0], p[1], p[2], p[3], p[4], p[5]
	cx, cy, cz := -d/(2*a), -e/(2*b), -f/(2*c)
	k := 1 + a*cx*cx + b*cy*cy + c*cz*cz
	if k <= 0 {
		return cal, false
	}
	cal.Centre = [3]float64{cx*scale + mean[0], cy*scale + mean[1], cz*scale + mean[2]}
	cal.Semi = [3]float64{math.Sqrt(k/a) * scale, math.Sqrt(k/b) * scale, math.Sqrt(k/c) * scale}
	return cal, true
}

// solve6 solves the 6x6 system A x = b by Gaussian elimination with partial
// pivoting. ok is false if the system is singular.
func solve6(a [6][6]float64, b [6]float64) (x [6]float64, ok bool) {
	var m [6][7]float64
	for i := 0; i < 6; i++ {
		for j := 0; j < 6; j++ {
			m[i][j] = a[i][j]
		}
		m[i][6] = b[i]
	}
	for col := 0; col < 6; col++ {
		piv := col
		for r := col + 1; r < 6; r++ {
			if math.Abs(m[r][col]) > math.Abs(m[piv][col]) {
				piv = r
			}
		}
		if math.Abs(m[piv][col]) < 1e-12 {
			return x, false
		}
		m[col], m[piv] = m[piv], m[col]
		for r := 0; r < 6; r++ {
			if r == col {
				continue
			}
			f := m[r][col] / m[col][col]
			for k := col; k < 7; k++ {
				m[r][k] -= f * m[col][k]
			}
		}
	}
	for i := 0; i < 6; i++ {
		x[i] = m[i][6] / m[i][i]
	}
	return x, true
}

// The limits of MagCollector.Fit, from a simulation with unequal gains, soft iron and noise, and
// from 25 recorded flights (docs/tech-debt/magnetometer-setup.md, section 7).
const (
	magFitCapacity   = 600  // samples kept
	magFitStep       = 0.03 // of the largest half range: the distance between two samples kept
	magFitMinSamples = 50
	// The readings against the distance of their centre from zero. A sensor that was not turned
	// at all collects noise around the field.
	magFitMinCentre = 0.1
	magFitMinAxis   = 0.05 // the range of an axis against the largest: under it, it did not move
	// The spread of the calibrated field across its thinnest direction, 1 = the field. One circle
	// lies in a plane, whatever its bank, and any centre along the axis of that plane fits it.
	// Under 0.15 the centre came out up to 40 % of the field off on the recorded flights.
	magFitMinSpread = 0.15
	// How much an error of the readings grows in the direction of the calibrated field, as the
	// dilution of precision of GPS. Two circles of the same bank right and left have spread, but
	// a whole family of ellipsoids passes through both. At a dip of 59 deg they give 60 to 100, with
	// a level circle added about 40, turning every way under 10.
	magFitMaxDilution = 55.0
	magFitMaxError    = 0.04 // of the field, RMS: that of the RB-02 and RB-11 firmware
	magFitMaxAxes     = 2.0  // the largest half range against the smallest
)

// MagCollector keeps the readings of a calibration, spread over the movement: resting in one
// place adds next to nothing. The zero value is empty and ready.
type MagCollector struct {
	samples [][3]float64
	lo, hi  [3]float64
	step    float64
}

// Add takes one reading, in the driver's unit.
func (c *MagCollector) Add(p [3]float64) {
	n := len(c.samples)
	if n == 0 {
		c.lo, c.hi = p, p
	}
	for i := range p {
		c.lo[i], c.hi[i] = math.Min(c.lo[i], p[i]), math.Max(c.hi[i], p[i])
	}
	if n > 0 {
		// The same reading again is dropped whatever the step, which is 0 until something moves.
		if d := magDistance(p, c.samples[n-1]); d == 0 || d < math.Max(c.step, magFitStep*c.halfRange()) {
			return
		}
	}
	c.samples = append(c.samples, p)
	for len(c.samples) >= magFitCapacity {
		c.step = math.Max(1.5*c.step, magFitStep*c.halfRange())
		c.samples = magThin(c.samples, c.step)
	}
}

// halfRange is half the range of the axis that moved most.
func (c *MagCollector) halfRange() float64 {
	return math.Max(c.hi[0]-c.lo[0], math.Max(c.hi[1]-c.lo[1], c.hi[2]-c.lo[2])) / 2
}

func magDistance(a, b [3]float64) float64 {
	return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
}

// magThin drops the samples closer than step to any one kept, so that every part of the movement
// counts the same, however long it took or how often it was repeated.
func magThin(samples [][3]float64, step float64) [][3]float64 {
	kept := samples[:0:0]
next:
	for _, p := range samples {
		for _, k := range kept {
			if magDistance(p, k) < step {
				continue next
			}
		}
		kept = append(kept, p)
	}
	return kept
}

const magCircles = "make one full circle level, one banked 45 deg to the right and one to the left"

// Fit returns the calibration of the readings and its error, the RMS of |m| - 1. why is the reason
// for the installer when it must not be used, else "".
func (c *MagCollector) Fit() (cal MagCalibration, err float64, why string) {
	half := c.halfRange()
	centre := magDistance([3]float64{(c.lo[0] + c.hi[0]) / 2, (c.lo[1] + c.hi[1]) / 2, (c.lo[2] + c.hi[2]) / 2}, [3]float64{})
	if len(c.samples) == 0 || half < magFitMinCentre*centre {
		return cal, 0, "the unit has hardly moved: " + magCircles
	}
	// Those of the start, when the range was still small, are too close to each other.
	s := magThin(c.samples, magFitStep*half)
	if len(s) < magFitMinSamples {
		return cal, 0, "too few readings: " + magCircles + ", slowly"
	}
	for i := range c.lo {
		if (c.hi[i]-c.lo[i])/2 < magFitMinAxis*half {
			return cal, 0, fmt.Sprintf("axis %c has hardly moved: %s", "XYZ"[i], magCircles)
		}
	}
	cal, ok := FitMagEllipsoid(s)
	if !ok {
		return cal, 0, "the movement was too flat: " + magCircles
	}

	v := make([][3]float64, len(s))
	for k, p := range s {
		for i := range p {
			v[k][i] = (p[i] - cal.Centre[i]) / cal.Semi[i]
		}
		d := magDistance(v[k], [3]float64{}) - 1
		err += d * d / float64(len(s))
	}
	err = math.Sqrt(err)
	if err > magFitMaxError {
		return cal, err, fmt.Sprintf("the readings do not agree (%.0f%%, at most %.0f%%): metal, a magnet or a current nearby, or turned too fast",
			100*err, 100*magFitMaxError)
	}
	if magSpread(v) < magFitMinSpread || !(magDilution(v) < magFitMaxDilution) {
		return cal, err, "the movement does not show every axis: " + magCircles
	}
	least, most := 0, 0
	for i := range cal.Semi {
		if cal.Semi[i] < cal.Semi[least] {
			least = i
		}
		if cal.Semi[i] > cal.Semi[most] {
			most = i
		}
	}
	if r := cal.Semi[most] / cal.Semi[least]; r > magFitMaxAxes {
		return cal, err, fmt.Sprintf("axis %c reads %.1f times axis %c: metal nearby, or a bad chip", "XYZ"[most], r, "XYZ"[least])
	}
	return cal, err, ""
}

// magSpread is the standard deviation of the calibrated field v in its thinnest direction.
func magSpread(v [][3]float64) float64 {
	var mean [3]float64
	for _, p := range v {
		for i := range mean {
			mean[i] += p[i] / float64(len(v))
		}
	}
	var minus [3][3]float64 // of the covariance: its largest eigenvalue is minus the smallest
	for _, p := range v {
		for i := range minus {
			for j := range minus {
				minus[i][j] -= (p[i] - mean[i]) * (p[j] - mean[j]) / float64(len(v))
			}
		}
	}
	return math.Sqrt(math.Max(0, -largestEigenvalue(minus)))
}

// magDilution is the error of the direction of the calibrated field, the largest over the samples
// v, in units of the error of |m| over the root of their number. Infinite when the samples
// leave the fit open.
func magDilution(v [][3]float64) float64 {
	// What a change of the centre and of the logarithm of the half ranges does to |m|.
	var n [6][6]float64
	for _, p := range v {
		row := [6]float64{p[0], p[1], p[2], p[0] * p[0], p[1] * p[1], p[2] * p[2]}
		for i := range n {
			for j := range n {
				n[i][j] += row[i] * row[j] / float64(len(v))
			}
		}
	}
	var c [6][6]float64 // its inverse, the covariance
	for i := range c {
		var unit [6]float64
		unit[i] = 1
		x, ok := solve6(n, unit)
		if !ok || !(x[i] > 0) {
			return math.Inf(1)
		}
		c[i] = x
	}
	worst := 0.0
	for _, p := range v {
		m := magDistance(p, [3]float64{})
		var u [3]float64
		for i := range u {
			u[i] = p[i] / m
		}
		// The covariance of the field in this direction, and of it the part across the field.
		var d, q, a [3][3]float64
		for i := range d {
			for j := range d {
				d[i][j] = c[i][j] + u[j]*c[i][j+3] + u[i]*c[i+3][j] + u[i]*u[j]*c[i+3][j+3]
				q[i][j] = -u[i] * u[j]
			}
			q[i][i]++
		}
		for i := range a {
			for j := range a {
				for k := range d {
					for l := range d {
						a[i][j] += q[i][k] * d[k][l] * q[l][j]
					}
				}
			}
		}
		worst = math.Max(worst, largestEigenvalue(a))
	}
	return math.Sqrt(worst)
}

// largestEigenvalue of a symmetric matrix, in closed form.
func largestEigenvalue(a [3][3]float64) float64 {
	q := (a[0][0] + a[1][1] + a[2][2]) / 3
	off := a[0][1]*a[0][1] + a[0][2]*a[0][2] + a[1][2]*a[1][2]
	p := math.Sqrt(((a[0][0]-q)*(a[0][0]-q) + (a[1][1]-q)*(a[1][1]-q) + (a[2][2]-q)*(a[2][2]-q) + 2*off) / 6)
	if p == 0 {
		return q
	}
	for i := range a {
		a[i][i] -= q
	}
	det := a[0][0]*(a[1][1]*a[2][2]-a[1][2]*a[2][1]) - a[0][1]*(a[1][0]*a[2][2]-a[1][2]*a[2][0]) + a[0][2]*(a[1][0]*a[2][1]-a[1][1]*a[2][0])
	return q + 2*p*math.Cos(math.Acos(math.Max(-1, math.Min(1, det/(2*p*p*p))))/3)
}
