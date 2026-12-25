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

	quorumsettings.go: the settings of the sensor quorum: thresholds and installation offsets
	(docs/tech-debt/sensor-quorum.md section 3.3, owner decision 3 of 2026-12-23).
	quorum.go hands them to the vote.
*/

package main

import (
	"encoding/json"
	"math"
)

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

// QuorumOffset is one source's constant installation error: what it reads above the truth.
// The vote subtracts it before comparing; the value shown is not changed. Set by hand, never
// learned: that would hide a real drift (sensor-quorum.md section 3.3).
type QuorumOffset struct {
	Source      string  // INTERNAL, NETWORK, RB-SERIAL or SERIAL:<device>
	Roll, Pitch float64 // deg, within +-30
	Heading     float64 // deg, within +-180
	AltitudeFt  float64 // within +-2000
	AirspeedKt  float64 // within +-50
}

// validQuorumOffsets is the list cleaned: known sources only, each once, and no entry with a
// value that is not a number or beyond its limit (a typo must not hide a wrong source).
func validQuorumOffsets(in []QuorumOffset) []QuorumOffset {
	out := make([]QuorumOffset, 0, len(in))
	seen := map[string]bool{}
	within := func(v, limit float64) bool { return math.Abs(v) <= limit } // false for NaN
	for _, o := range in {
		o.Source = canonicalAttitudeSource(o.Source)
		if o.Source == "" || seen[o.Source] || !within(o.Roll, 30) || !within(o.Pitch, 30) ||
			!within(o.Heading, 180) || !within(o.AltitudeFt, 2000) || !within(o.AirspeedKt, 50) {
			continue
		}
		seen[o.Source] = true
		out = append(out, o)
	}
	return out
}

// setQuorumOffsets takes the list from /setSettings. It is refused whole when an entry is
// not valid.
func setQuorumOffsets(val interface{}) bool {
	var list []QuorumOffset
	js, err := json.Marshal(val)
	if err != nil || json.Unmarshal(js, &list) != nil {
		return false
	}
	valid := validQuorumOffsets(list)
	if len(valid) != len(list) {
		return false
	}
	globalSettings.Quorum_Offsets = valid
	return true
}
