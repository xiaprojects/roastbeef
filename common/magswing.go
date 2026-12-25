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

	magswing.go: how the magnetometer chip is turned, from four headings.

	With a calibration, the unit is held level on magnetic north, east, south and west. Every
	orientation the chip can have turns the four samples into four headings: only the right one
	reads them a quarter turn apart, the right way round, with the same dip. The port of
	RB02_Compass_Swing() of the RB-02 and RB-11 firmware, which RB-11 has as MAGSWING.

	Not ported: the firmware also moves the calibration's horizontal centre to where the points
	put it. Here the calibration stays as it is, and a wrong centre shows as deviation.

	Design: docs/tech-debt/magnetometer-setup.md
*/

package common

import "math"

// Limits of a swing, the firmware's.
const (
	MagSwingMaxErrDeg       = 15.0 // a point read further off: not this orientation
	MagSwingMaxDipSpreadDeg = 10.0 // the dip at each point, from their mean
	MagSwingTurnTolDeg      = 45.0 // the gyro's turn between points: 90 within this
	MagSwingMaxRollDeg      = 10.0
	MagSwingMinPitchDeg     = -10.0
	MagSwingMaxPitchDeg     = 20.0 // a tailwheel aircraft stands 10 to 15 deg nose up
	magSwingMaxSkewDeg      = 50.0 // of the four a quarter turn apart, the one under 45 names it
)

// MagSwingPoint is the mean of a still second or two, pointing at 0, 90, 180 or 270 deg
// magnetic.
type MagSwingPoint struct {
	Raw         [3]float64 // chip frame, the driver's units
	Pitch, Roll float64    // deg, nose up and right wing down positive
	Yaw         float64    // deg, right positive, any origin: only its change from point to point counts
	Taken       bool
}

// MagSwingResult is the orientation found or, with a fault, the closest one.
type MagSwingResult struct {
	Rows      [3][3]float64 // MagAxisMappingX/Y/Z: magnetometer chip to accelerometer chip, the skew included
	SkewDeg   float64       // the turn about the vertical left after the right angles, clockwise seen from above
	DipDeg    float64       // measured, down positive
	Deviation [4]float64    // reading - point, deg; 0 where not taken
	ErrDeg    float64       // the largest of them
}

// MagSwingFault says why there is no result.
type MagSwingFault int

const (
	MagSwingOK          MagSwingFault = iota
	MagSwingFew                       // fewer than two points next to each other
	MagSwingWrongOrder                // the gyro saw no quarter turn right from one point to the next
	MagSwingNotLevel                  // a point outside the attitude limits
	MagSwingNoAlignment               // no usable calibration, or no cage
	MagSwingMismatch                  // no orientation reads the points where they were
	MagSwingUnclear                   // two different ones do
	MagSwingMirrored                  // only a mirror image does: a wrong sign in the driver
)

// MagSwingLevel reports whether a point may be taken at this attitude.
func MagSwingLevel(pitchDeg, rollDeg float64) bool {
	return math.Abs(rollDeg) <= MagSwingMaxRollDeg && pitchDeg >= MagSwingMinPitchDeg && pitchDeg <= MagSwingMaxPitchDeg
}

// MagSwingQuarterTurn reports whether the gyro's turn between two points is a quarter turn right.
func MagSwingQuarterTurn(turnDeg float64) bool {
	return math.Abs(HeadingDiffDeg(turnDeg, 90)) < MagSwingTurnTolDeg
}

// magSwingOrientations returns the 24 right-angle rotations, or their 24 mirror images: the
// signed axis permutations with that determinant.
func magSwingOrientations(mirrored bool) (list [][3][3]float64) {
	for _, p := range [6][3]int{{0, 1, 2}, {1, 2, 0}, {2, 0, 1}, {0, 2, 1}, {2, 1, 0}, {1, 0, 2}} {
		for signs := 0; signs < 8; signs++ {
			var r [3][3]float64
			for i := range p {
				r[i][p[i]] = float64(1 - 2*(signs>>i&1))
			}
			if (det3(r) < 0) == mirrored {
				list = append(list, r)
			}
		}
	}
	return list
}

func det3(r [3][3]float64) float64 {
	return r[0][0]*(r[1][1]*r[2][2]-r[1][2]*r[2][1]) -
		r[0][1]*(r[1][0]*r[2][2]-r[1][2]*r[2][0]) +
		r[0][2]*(r[1][0]*r[2][1]-r[1][1]*r[2][0])
}

func mul3(a, b [3][3]float64) (r [3][3]float64) {
	for i := range r {
		for j := range r[i] {
			r[i][j] = a[i][0]*b[0][j] + a[i][1]*b[1][j] + a[i][2]*b[2][j]
		}
	}
	return r
}

// turnRight3 turns the body frame of goflying (X nose, Y left, Z up) by deg clockwise seen
// from above.
func turnRight3(deg float64) [3][3]float64 {
	s, c := math.Sincos(deg * math.Pi / 180)
	return [3][3]float64{{c, s, 0}, {-s, c, 0}, {0, 0, 1}}
}

// magSwingRead reads the points with the orientation m (chip to body): r's deviation, dip and
// error, the mean of heading - point, and how far the dips are from their mean.
func magSwingRead(field [4][3]float64, points [4]MagSwingPoint, m [3][3]float64) (r MagSwingResult, mean, dipSpread float64) {
	const d = math.Pi / 180
	var off, dip [4]float64
	var sx, sy, n float64
	for k, p := range points {
		if !p.Taken {
			continue
		}
		c := field[k]
		x, y, z := BodyFLUToFRD(
			m[0][0]*c[0]+m[0][1]*c[1]+m[0][2]*c[2],
			m[1][0]*c[0]+m[1][1]*c[1]+m[1][2]*c[2],
			m[2][0]*c[0]+m[2][1]*c[1]+m[2][2]*c[2])
		off[k] = HeadingDiffDeg(MagneticHeadingDeg(p.Pitch, p.Roll, x, y, z), 90*float64(k))
		sinP, cosP := math.Sincos(p.Pitch * d)
		sinR, cosR := math.Sincos(p.Roll * d)
		down := -sinP*x + sinR*cosP*y + cosR*cosP*z
		dip[k] = math.Asin(math.Max(-1, math.Min(1, down))) / d // the field is a unit vector
		sx += math.Cos(off[k] * d)
		sy += math.Sin(off[k] * d)
		r.DipDeg += dip[k]
		n++
	}
	mean = math.Atan2(sy, sx) / d
	r.DipDeg /= n
	for k, p := range points {
		if p.Taken {
			r.Deviation[k] = HeadingDiffDeg(off[k], mean)
			r.ErrDeg = math.Max(r.ErrDeg, math.Abs(r.Deviation[k]))
			dipSpread = math.Max(dipSpread, math.Abs(dip[k]-r.DipDeg))
		}
	}
	return r, mean, dipSpread
}

// magSwingMatch tries the right-angle orientations, or their mirror images, each with the
// skew that fits it best. found are the ones that read the points; closest is the best of all.
func magSwingMatch(field [4][3]float64, points [4]MagSwingPoint, sensor [3][3]float64, dipDeg float64, mirrored bool) (found []MagSwingResult, closest MagSwingResult) {
	closestScore := math.Inf(1)
	for _, axes := range magSwingOrientations(mirrored) {
		var r MagSwingResult
		var skew, mean, dipSpread float64
		m := mul3(sensor, axes)
		// The points are a little tilted: the skew found is used for the tilt, and found again.
		// The firmware does it three times, which leaves 0.7 deg at a skew of 44 on a tailwheel.
		for i := 0; i < 12; i++ {
			r, mean, dipSpread = magSwingRead(field, points, mul3(turnRight3(skew), m))
			skew = HeadingDiffDeg(skew+mean, 0)
			if math.Abs(mean) < 0.01 {
				break
			}
		}
		if math.Abs(skew) > magSwingMaxSkewDeg || dipDeg != 0 && r.DipDeg*dipDeg <= 0 {
			continue
		}
		r.SkewDeg = skew
		r.Rows = mul3(transpose3(sensor), mul3(turnRight3(skew), m))
		if score := r.ErrDeg + dipSpread; score < closestScore {
			closest, closestScore = r, score
		}
		if r.ErrDeg < MagSwingMaxErrDeg && dipSpread < MagSwingMaxDipSpreadDeg {
			found = append(found, r)
		}
	}
	return found, closest
}

func transpose3(r [3][3]float64) (t [3][3]float64) {
	for i := range r {
		for j := range r[i] {
			t[j][i] = r[i][j]
		}
	}
	return t
}

// MagSwing finds how the magnetometer chip is turned against the accelerometer chip. sensor is
// SensorQuaternion (accelerometer chip to body); points[k] was taken pointing at 90 k deg
// magnetic, and the unit was turned right from one to the next. dipDeg is the dip expected at
// the place: only its sign is used, and 0 leaves it out - a mirrored chip is then not noticed.
//
// The gyro is needed because a unit turned left by mistake makes the mirrored orientation read
// the points perfectly.
//
// Requirement: RB-HLR-HDG-120, RB-HLR-HDG-130
func MagSwing(cal MagCalibration, sensor [4]float64, points [4]MagSwingPoint, dipDeg float64) (MagSwingResult, MagSwingFault) {
	var none MagSwingResult
	// North and south alone do not tell which way the heading turns.
	quarter := false
	for k := range points {
		quarter = quarter || points[k].Taken && points[(k+1)%4].Taken
	}
	if !quarter {
		return none, MagSwingFew
	}
	for k, p := range points {
		if p.Taken && !MagSwingLevel(p.Pitch, p.Roll) {
			return none, MagSwingNotLevel
		}
		if k > 0 && p.Taken && points[k-1].Taken && !MagSwingQuarterTurn(p.Yaw-points[k-1].Yaw) {
			return none, MagSwingWrongOrder
		}
	}
	if !QuaternionIsSet(sensor) || !(cal.Semi[0] > 0 && cal.Semi[1] > 0 && cal.Semi[2] > 0) {
		return none, MagSwingNoAlignment
	}

	var field [4][3]float64
	e := cal.Envelope()
	for k, p := range points {
		field[k][0], field[k][1], field[k][2] = CalibrateFromMag(p.Raw[0], p.Raw[1], p.Raw[2], e[0], e[1], e[2], e[3], e[4], e[5], true)
	}
	s := QuaternionToRotationMatrix(QuaternionUnit(sensor))
	found, closest := magSwingMatch(field, points, s, dipDeg, false)
	if len(found) == 0 {
		if mirror, _ := magSwingMatch(field, points, s, dipDeg, true); len(mirror) > 0 {
			return mirror[0], MagSwingMirrored
		}
		return closest, MagSwingMismatch
	}
	best := found[0]
	for _, r := range found {
		if math.Abs(r.SkewDeg) < math.Abs(best.SkewDeg) {
			best = r
		}
	}
	// Two that read them a quarter turn apart with their skew are the same one.
	for _, r := range found {
		for i := range r.Rows {
			for j := range r.Rows[i] {
				if math.Abs(r.Rows[i][j]-best.Rows[i][j]) > 0.2 {
					return best, MagSwingUnclear
				}
			}
		}
	}
	return best, MagSwingOK
}
