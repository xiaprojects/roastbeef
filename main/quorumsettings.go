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

	quorumsettings.go: the thresholds of the sensor quorum, as settings
	(docs/tech-debt/sensor-quorum.md section 3.3, owner decision 3 of 2026-12-23).
	Stored and served only: the vote that uses them is not built yet.
*/

package main

// quorumSetting is one threshold: its stratux.conf key, its default (the Garmin G1000
// comparator values, sensor-quorum.md section 1.3) and its largest accepted value.
type quorumSetting struct {
	key      string
	def, max float64
	field    func(*settings) *float64
}

var quorumSettings = []quorumSetting{
	{"Quorum_PitchDeg", 5, 90, func(s *settings) *float64 { return &s.Quorum_PitchDeg }},
	{"Quorum_RollDeg", 6, 90, func(s *settings) *float64 { return &s.Quorum_RollDeg }},
	{"Quorum_HeadingDeg", 6, 180, func(s *settings) *float64 { return &s.Quorum_HeadingDeg }},
	{"Quorum_AltitudeFt", 200, 5000, func(s *settings) *float64 { return &s.Quorum_AltitudeFt }},
	{"Quorum_AirspeedKt", 10, 100, func(s *settings) *float64 { return &s.Quorum_AirspeedKt }},
	{"Quorum_AirspeedMinKt", 35, 200, func(s *settings) *float64 { return &s.Quorum_AirspeedMinKt }},
	{"Quorum_SetSec", 2, 60, func(s *settings) *float64 { return &s.Quorum_SetSec }},
	{"Quorum_ClearSec", 5, 60, func(s *settings) *float64 { return &s.Quorum_ClearSec }},
}

// applyQuorumDefaults puts the default in every threshold that is missing, zero, negative
// or beyond its largest value: "a missing or zero value means the default".
func applyQuorumDefaults() {
	for _, q := range quorumSettings {
		if v := q.field(&globalSettings); !(*v > 0 && *v <= q.max) {
			*v = q.def
		}
	}
}

// setQuorumSetting takes one value from /setSettings. It reports whether key is a
// threshold; a value that is not a number in (0, max] is refused, 0 restores the default.
func setQuorumSetting(key string, val interface{}) (known, accepted bool) {
	for _, q := range quorumSettings {
		if q.key != key {
			continue
		}
		f, ok := val.(float64)
		if !ok || f < 0 || f > q.max {
			return true, false
		}
		if f == 0 {
			f = q.def
		}
		*q.field(&globalSettings) = f
		return true, true
	}
	return false, false
}
