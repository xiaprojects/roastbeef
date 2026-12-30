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

	firmwarematch.go: which firmware packages of RB-Cloud fit a device connected by USB, from

	projection.go: Projection_Minutes, how far ahead the 2D map draws the projected path of the
	own aircraft (RBP-017). The display draws it: web/RB-01/js/projection.js.
*/

package main

import (
	"encoding/json"
	"log"
	"math"
)

const (
	projectionMinutesDefault = 1
	projectionMinutesMax     = 20
)

// projectionMinutes is a whole number from 0 (no path) to projectionMinutesMax.
type projectionMinutes int

// validProjectionMinutes takes a number of a JSON message.
//
// Requirement: RB-HLR-SIT-255
func validProjectionMinutes(v interface{}) (projectionMinutes, bool) {
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) || f < 0 || f > projectionMinutesMax {
		return 0, false
	}
	return projectionMinutes(f), true
}

// UnmarshalJSON reads stratux.conf. Another value becomes the default and is no error: that would
// stop the reading of the other settings.
//
// Requirement: RB-HLR-SIT-255
func (m *projectionMinutes) UnmarshalJSON(b []byte) error {
	var v interface{}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	valid, ok := validProjectionMinutes(v)
	if !ok {
		log.Printf("Settings: Projection_Minutes %s is not a whole number from 0 to %d, %d is used\n", b, projectionMinutesMax, projectionMinutesDefault)
		valid = projectionMinutesDefault
	}
	*m = valid
	return nil
}
