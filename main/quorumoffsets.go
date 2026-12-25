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

	quorumoffsets.go: measures the installation offsets of the sources (Quorum_Offsets) from a
	flight log, for the settings page: GET /quorum/offsets?reference=NETWORK

	The offset of a source is the median of its reading minus the reference's, over the calm
	part of the flight: both voting, flying, wings level, no climb. It only proposes; the pilot
	checks the numbers and saves them. The unit never sets them itself, and a difference that
	is not steady is refused: an offset must not hide a source that is wrong.
*/

package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"path/filepath"
	"sort"
	"sync"

	"github.com/xiaprojects/roastbeef/quorum"
)

const (
	quorumOffsetMinSamples = 60  // log rows, one a second
	quorumOffsetMinGSKt    = 40  // flying
	quorumOffsetMaxVSFtS   = 5   // 300 ft/min
	quorumOffsetMaxBankDeg = 10  // of the reference's own horizon, else of the one shown
	quorumOffsetMaxLogs    = 10  // newest logs searched
	quorumOffsetMaxIDGap   = 30  // timestamps are at least 0.1 s apart: a situation row older than that is not used
	quorumOffsetSpread     = 0.8 // the central part of the differences that must fit in twice the threshold
)

// quorumMeasured is what was measured of one source; nil where there was nothing to measure.
type quorumMeasured struct {
	Source     string // as in AttitudeSourcePriority
	Roll       *float64
	Pitch      *float64
	Heading    *float64
	AltitudeFt *float64
	AirspeedKt *float64
	Samples    int // the largest number of seconds behind one of them
}

type quorumMeasurement struct {
	Log       string // the flight log used
	Reference string
	Sources   []quorumMeasured
	Refused   []string // what was not proposed and why
}

var (
	errNoQuorumRows    = errors.New("no flight log has a minute of level flight with this reference and another source")
	quorumMeasureMutex sync.Mutex // one at a time: it reads whole tables
)

// quorumOffsetFields are the values of the log rows, with the limit of the setting
// (validQuorumOffsets) and the comparison threshold.
var quorumOffsetFields = []struct {
	name, function, column string
	limit, round           float64
	threshold              func() float64
	field                  func(*quorumMeasured) **float64
}{
	{"pitch", quorum.Horizon.String(), "pitch", 30, 0.1, func() float64 { return globalSettings.Quorum_PitchDeg }, func(m *quorumMeasured) **float64 { return &m.Pitch }},
	{"roll", quorum.Horizon.String(), "roll", 30, 0.1, func() float64 { return globalSettings.Quorum_RollDeg }, func(m *quorumMeasured) **float64 { return &m.Roll }},
	{"heading", quorum.Heading.String(), "value", 180, 0.1, func() float64 { return globalSettings.Quorum_HeadingDeg }, func(m *quorumMeasured) **float64 { return &m.Heading }},
	{"altitude", quorum.Baro.String(), "value", 2000, 1, func() float64 { return globalSettings.Quorum_AltitudeFt }, func(m *quorumMeasured) **float64 { return &m.AltitudeFt }},
	{"airspeed", quorum.Airspeed.String(), "value", 50, 0.1, func() float64 { return globalSettings.Quorum_AirspeedKt }, func(m *quorumMeasured) **float64 { return &m.AirspeedKt }},
}

// calmFlight tells, for a timestamp id, whether the aircraft flew level then. Ask with
// rising ids.
func calmFlight(db *sql.DB, reference string) (func(id int64) bool, error) {
	type state struct {
		id   int64
		calm bool
	}
	load := func(query string, args ...interface{}) (out []state, err error) {
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var s state
			if err := rows.Scan(&s.id, &s.calm); err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, rows.Err()
	}
	// The horizon of the reference when it has one: the one shown may be the wrong one.
	level, err := load(`SELECT timestamp_id, ABS(Roll) < ? FROM quorum_source
		WHERE Function = 'Horizon' AND Source = ? AND Status = ? ORDER BY timestamp_id`,
		quorumOffsetMaxBankDeg, reference, QUORUM_SRC_VOTING)
	if err != nil {
		return nil, err
	}
	bank := quorumOffsetMaxBankDeg
	if len(level) > 0 {
		bank = 360
	}
	flying, err := load(`SELECT timestamp_id, GPSFixQuality > 0 AND GPSGroundSpeed >= ? AND ABS(GPSVerticalSpeed) < ?
		AND ABS(AHRSRoll) < ? FROM mySituation ORDER BY timestamp_id`, quorumOffsetMinGSKt, quorumOffsetMaxVSFtS, bank)
	if err != nil {
		return nil, err
	}
	at := func(list []state) func(int64) bool {
		i := -1
		return func(id int64) bool {
			for i+1 < len(list) && list[i+1].id <= id {
				i++
			}
			return i >= 0 && id-list[i].id <= quorumOffsetMaxIDGap && list[i].calm
		}
	}
	isFlying, isLevel := at(flying), at(level)
	return func(id int64) bool {
		f, l := isFlying(id), isLevel(id)
		return f && (l || len(level) == 0)
	}, nil
}

// measureQuorumOffsets reads one flight log. reference is a source as the log names it.
func measureQuorumOffsets(path, reference string) (m quorumMeasurement, err error) {
	db, err := sql.Open("sqlite3", dataLogReadOnlyDSN(path))
	if err != nil {
		return m, err
	}
	defer db.Close()
	m = quorumMeasurement{Log: filepath.Base(path), Reference: reference, Sources: []quorumMeasured{}, Refused: []string{}}
	bySource := map[string]*quorumMeasured{}
	diffs := map[string][][]float64{} // by source, then by quorumOffsetFields
	for _, function := range []string{"Horizon", "Heading", "Baro", "Airspeed"} {
		calm, err := calmFlight(db, reference)
		if err != nil {
			return m, err
		}
		rows, err := db.Query(`SELECT s.timestamp_id, s.Source, s.Pitch - r.Pitch, s.Roll - r.Roll, s.Value - r.Value
			FROM (SELECT * FROM quorum_source WHERE Function = ?1 AND Status = ?2 AND Frozen = 0 AND Source <> ?3) s
			JOIN (SELECT * FROM quorum_source WHERE Function = ?1 AND Status = ?2 AND Frozen = 0 AND Source = ?3) r
			ON r.timestamp_id = s.timestamp_id ORDER BY s.timestamp_id`, function, QUORUM_SRC_VOTING, reference)
		if err != nil {
			return m, err
		}
		for rows.Next() {
			var id int64
			var source string
			var pitch, roll, value float64
			if err := rows.Scan(&id, &source, &pitch, &roll, &value); err != nil {
				rows.Close()
				return m, err
			}
			if !calm(id) {
				continue
			}
			if diffs[source] == nil {
				diffs[source] = make([][]float64, len(quorumOffsetFields))
			}
			for i, f := range quorumOffsetFields {
				if f.function != function {
					continue
				}
				d := map[string]float64{"pitch": pitch, "roll": roll, "value": value}[f.column]
				if f.name == "roll" || f.name == "heading" {
					d = math.Mod(d+540, 360) - 180
				}
				diffs[source][i] = append(diffs[source][i], d)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return m, err
		}
	}
	for source, fields := range diffs {
		for i, f := range quorumOffsetFields {
			d := fields[i]
			if len(d) < quorumOffsetMinSamples {
				continue
			}
			sort.Float64s(d)
			cut := int(float64(len(d)) * (1 - quorumOffsetSpread) / 2)
			spread := d[len(d)-1-cut] - d[cut]
			median := math.Round(d[len(d)/2]/f.round) * f.round
			name := configuredSourceName(source)
			switch {
			case spread > 2*f.threshold():
				m.Refused = append(m.Refused, fmt.Sprintf("%s %s: not steady, it varies by %.0f", name, f.name, spread))
				continue
			case math.Abs(median) > f.limit:
				m.Refused = append(m.Refused, fmt.Sprintf("%s %s: %.0f is beyond the limit of %.0f", name, f.name, median, f.limit))
				continue
			}
			if bySource[source] == nil {
				bySource[source] = &quorumMeasured{Source: name}
			}
			median = math.Round(median*10) / 10 // 0.30000000000000004
			*f.field(bySource[source]) = &median
			if len(d) > bySource[source].Samples {
				bySource[source].Samples = len(d)
			}
		}
	}
	for _, s := range bySource {
		m.Sources = append(m.Sources, *s)
	}
	sort.Slice(m.Sources, func(i, j int) bool { return m.Sources[i].Source < m.Sources[j].Source })
	sort.Strings(m.Refused)
	return m, nil
}

// configuredSourceName is a log's source as AttitudeSourcePriority names it: the RB-02
// device is SERIAL:<device> in the log and may be listed as RB-SERIAL.
func configuredSourceName(key string) string {
	for _, name := range globalSettings.AttitudeSourcePriority {
		if quorumSourceKey(name) == key {
			return name
		}
	}
	return key
}

// newestQuorumOffsets measures on the newest flight log of dir that has something to say.
func newestQuorumOffsets(dir, reference string) (quorumMeasurement, error) {
	key := quorumSourceKey(reference)
	paths, _ := filepath.Glob(filepath.Join(dir, lastPositionLogPattern))
	sort.Slice(paths, func(i, j int) bool { return dataLogWrittenTime(paths[i]).After(dataLogWrittenTime(paths[j])) })
	if len(paths) > quorumOffsetMaxLogs {
		paths = paths[:quorumOffsetMaxLogs]
	}
	for _, path := range paths {
		m, err := measureQuorumOffsets(path, key)
		if err != nil { // a log from before the quorum, or a broken one
			log.Printf("quorum offsets: %s: %s\n", path, err.Error())
			continue
		}
		if len(m.Sources) > 0 || len(m.Refused) > 0 {
			m.Reference = reference
			return m, nil
		}
	}
	return quorumMeasurement{}, errNoQuorumRows
}

// handleQuorumOffsetsGet: GET /quorum/offsets?reference=NETWORK. It changes nothing.
func handleQuorumOffsetsGet(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	reference := canonicalAttitudeSource(r.FormValue("reference"))
	if reference == "" {
		http.Error(w, "reference must be a source: INTERNAL, NETWORK, RB-SERIAL or SERIAL:<device>", http.StatusBadRequest)
		return
	}
	if !quorumMeasureMutex.TryLock() {
		http.Error(w, "already measuring", http.StatusConflict)
		return
	}
	defer quorumMeasureMutex.Unlock()
	m, err := newestQuorumOffsets(resolvePath(globalSettings.ReplayLogPath), reference)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(&m)
}
