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

	magswing.go: the axis discovery of the magnetometer, GET and POST /magnetometer/swing
	localfield.go: the strength and dip of the earth's magnetic field at a position
	(RB-HLR-HDG-160).
*/

package main

import (
	"time"

	"github.com/xiaprojects/roastbeef/earthfield"
)

// localMagField returns the strength, uT, and the dip, deg positive down, of the earth's field
// at a position in degrees, from the World Magnetic Model. ok is false when that is no position.
//
// At sea level: 3 km up the field is 0.1 % weaker. The date is the computer's, which the GPS
// sets; the model takes a clock that was never set as its first year.
func localMagField(lat, lng float32) (fieldUT, dipDeg float64, ok bool) {
	f, err := earthfield.Default.Near(float64(lat), float64(lng), 0, time.Now())
	if err != nil {
		return 0, 0, false
	}
	return f.Total(), f.Inclination(), true
}
