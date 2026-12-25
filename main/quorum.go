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

	quorum.go: runs the sensor quorum (package quorum) on the live sources: collects one
	sample per source and function, hands the isolated sources to the source selection
	(attitudesource.go, barosource.go, remotesensor.go), and publishes the result in /status,
	GET /quorum, the alerts and the flight log.
	Design: docs/tech-debt/sensor-quorum.md sections 3 and 6 (phase 4).
*/

package main

import (
	"encoding/json"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/quorum"
)

const (
	// A sample older than this does not vote (section 3.2).
	quorumHorizonMaxAge  = 500 * time.Millisecond
	quorumHeadingMaxAge  = time.Second
	quorumBaroMaxAge     = 2 * time.Second
	quorumAirspeedMaxAge = 2 * time.Second
	// quorumNetworkMaxAge is the limit of every NETWORK sample: mag-can-bridge posts at 1 Hz.
	quorumNetworkMaxAge = 2 * time.Second
	// quorumTiltHoldBankDeg: above this bank a heading tilted with another source's attitude
	// does not vote (section 3.5).
	quorumTiltHoldBankDeg = 10.0
	// quorumSingleLogPeriod is the period of the flight log rows of a function with fewer
	// than two sources to compare; with two or more they are written every second.
	quorumSingleLogPeriod = time.Minute
	// quorumAlertHold: a fault that comes and goes within this is one alert.
	quorumAlertHold = time.Minute

	bridgeKeyAhrsTick = "ahrs_time_ms" // the EFIS attitude frame's counter: changes with every frame
	bridgeKeyIAS      = "ias_mps"
)

// The words of quorumSourceRow.Status.
const (
	QUORUM_SRC_VOTING      = "VOTING"
	QUORUM_SRC_SETTLING    = "SETTLING"     // started, or back after 5 s or more, less than 30 s ago
	QUORUM_SRC_HELD        = "HELD"         // alive, its reading not comparable now
	QUORUM_SRC_NO_DATA     = "NO DATA"      // no valid reading recent enough
	QUORUM_SRC_NOT_COMPARE = "NOT COMPARED" // never compared for this function
)

// The names of the functions in the annunciations (section 1.5).
var quorumLabels = [quorum.NumFunctions]string{"ATT", "HDG", "ALT", "IAS"}

// quorumRow is one function after a step: a row of the flight log table "quorum" and an entry
// of GET /quorum. Differences: deg for Horizon and Heading, ft for Baro, kt for Airspeed.
type quorumRow struct {
	Function   string // Horizon, Heading, Baro, Airspeed
	State      int    // quorum.State: 0 no compare, 1 OK, 2 a source isolated, 3 miscompare
	StateText  string
	Paired     int     // sources configured for the function and able to supply it
	Voting     int     // of those, how many voted
	Source     string  // the source shown, "" for none
	Isolated   string  // the sources isolated, separated by a space
	MaxDiff    float64 // largest difference between two voting sources in this step
	MaxRatio   float64 // the same over its threshold: above 1 is a disagreement
	PeakDiff   float64 // the largest MaxDiff and MaxRatio since the last row written
	PeakRatio  float64
	Mid        string // the source nearest to all the others, with three or more voting
	SelfTest   int    // the comparator's power-up test: 0 not run, 1 passed, 2 failed
	Steps      int64  // votes since start, 5 a second: it stands still if the quorum stops
	StepMicros int64  // the slowest step since the last row written
}

// quorumSourceRow is one source of one function after a step: a row of the flight log table
// "quorum_source" and an entry of GET /quorum. Roll, Pitch and Value are as read, before the
// installation offset, and stay at the last reading while Status is NO DATA.
type quorumSourceRow struct {
	Function     string
	Source       string // INTERNAL, NETWORK, SERIAL:<device>
	Status       string // QUORUM_SRC_*
	InUse        bool   // the function's shown source
	Isolated     bool   // outvoted: not used for the function
	Frozen       bool   // isolated because it did not move while the others did
	Outlier      bool   // disagrees with the majority now
	AgeMs        int64  // of the reading, -1 never
	Roll, Pitch  float64
	Value        float64 // heading deg magnetic, pressure altitude ft, IAS kt
	Nearest      float64 // the difference to the voting source closest to it
	NearestRatio float64
}

// QuorumFunctionStatus is one function in /status.
type QuorumFunctionStatus struct {
	State    int
	Paired   int
	Voting   int
	Source   string
	Isolated string
}

// QuorumStatus is the summary in /status, once a second.
type QuorumStatus struct {
	Horizon, Heading, Baro, Airspeed QuorumFunctionStatus
	SelfTest                         int
}

// quorumSample is one source's reading for one function as collected.
type quorumSample struct {
	paired      bool // configured, and not known to lack the function
	notCompared bool
	quorum.Sample
}

// quorumCollected is what a step works on, by function and slot.
type quorumCollected [quorum.NumFunctions][quorum.MaxSources]quorumSample

// quorumRun is the running quorum. mu is a leaf lock: it may be taken while holding
// mySituation.muAttitude or muBaro, and no other lock is taken while holding it.
type quorumRun struct {
	mu       sync.Mutex
	voter    *quorum.Voter
	slots    [quorum.MaxSources]string // the source of each slot; slot 0 is INTERNAL
	isolated [quorum.NumFunctions]map[string]bool
	rows     [quorum.NumFunctions]quorumRow
	sources  [quorum.NumFunctions][]quorumSourceRow
	selfTest int
	steps    int64
	loggedAt [quorum.NumFunctions]time.Time
	logged   [quorum.NumFunctions]quorumRow
}

var quorumLive quorumRun

// quorumSourceKey is a source by one name: RB-SERIAL is SERIAL:<the device it stands for>.
func quorumSourceKey(name string) string {
	if dev, ok := serialSourceDevice(name); ok {
		return serialSourceName(dev)
	}
	return name
}

// quorumIsolated: the vote took name out of use for f. Requirement: RB-HLR-QRM-040
func quorumIsolated(f quorum.Function, name string) bool {
	key := quorumSourceKey(name)
	quorumLive.mu.Lock()
	defer quorumLive.mu.Unlock()
	return quorumLive.isolated[f][key]
}

// withoutIsolated is healthy with the sources isolated for f marked unhealthy. A new map:
// the caller may still need the health as it was.
func withoutIsolated(f quorum.Function, healthy map[string]bool) map[string]bool {
	out := make(map[string]bool, len(healthy))
	for name, ok := range healthy {
		out[name] = ok && !quorumIsolated(f, name)
	}
	return out
}

// lostOrDisagrees is why the selection left name, for the backup alerts.
func lostOrDisagrees(f quorum.Function, name string) string {
	if quorumIsolated(f, name) {
		return "disagrees with the others"
	}
	return "lost"
}

// ---- samples -------------------------------------------------------------------------

func quorumFresh(t, now time.Time, limit time.Duration) bool {
	return !t.IsZero() && now.Sub(t) < limit
}

// quorumCollect reads one sample of every source of slots. Only the sources the selection
// may choose from vote: those of AttitudeSourcePriority, plus INTERNAL for the barometer and
// the airspeed, whose lists always hold it. So the source that takes over from an isolated
// one is always among the majority that outvoted it. NETWORK is no source of heading or
// airspeed for the selection:
//   - its heading is not compared: on an installation with mag-can-bridge it is RB-01's own
//     magnetometer sent back, so the two would outvote an independent third;
//   - its airspeed votes, being the EFIS's own pitot.
func quorumCollect(slots *[quorum.MaxSources]string, now time.Time) (c quorumCollected) {
	has := func(list []string) map[string]bool {
		m := make(map[string]bool, len(list))
		for _, name := range list {
			m[quorumSourceKey(name)] = true
		}
		return m
	}
	attitude := has(effectiveAttitudePriority(globalSettings.AttitudeSourcePriority))
	for i, name := range slots {
		dev, serial := serialSourceDevice(name)
		switch {
		case name == ATT_SRC_INTERNAL:
			quorumInternal(&c, i, attitude[name], now)
		case name == ATT_SRC_NETWORK:
			quorumNetwork(&c, i, now)
		case serial:
			quorumSerial(&c, i, dev, now)
		}
	}
	return c
}

func quorumInternal(c *quorumCollected, i int, listed bool, now time.Time) {
	imuOK := attitudeSourceHealth([]string{ATT_SRC_INTERNAL}, now)[ATT_SRC_INTERNAL]
	baroOK := baroSourceHealth([]string{ATT_SRC_INTERNAL}, now)[ATT_SRC_INTERNAL]
	imu := listed && globalSettings.IMU_Sensor_Enabled

	mySituation.muAttitude.Lock()
	c[quorum.Horizon][i] = quorumSample{paired: imu, Sample: quorum.Sample{Time: internalAttitudeTime,
		Roll: internalRoll, Pitch: internalPitch,
		Valid: imu && imuOK && quorumFresh(internalAttitudeTime, now, quorumHorizonMaxAge)}}
	// The heading's list always starts with the internal magnetometer.
	c[quorum.Heading][i] = quorumSample{
		// An IMU that never gave a calibrated heading has no magnetometer to compare.
		paired: globalSettings.IMU_Sensor_Enabled && internalMagSeen,
		Sample: quorum.Sample{Time: internalMagHeadingTime, Value: internalMagHeading,
			Valid: quorumFresh(internalMagHeadingTime, now, quorumHeadingMaxAge) && !isAHRSInvalidValue(internalMagHeading)}}
	mySituation.muAttitude.Unlock()

	mySituation.muBaro.Lock()
	c[quorum.Baro][i] = quorumSample{paired: globalSettings.BMP_Sensor_Enabled, Sample: quorum.Sample{
		Time: internalBaroTime, Value: internalBaroAltitude,
		Valid: baroOK && quorumFresh(internalBaroTime, now, quorumBaroMaxAge)}}
	mySituation.muBaro.Unlock()

	remoteMu.Lock()
	c[quorum.Airspeed][i] = quorumSample{paired: globalSettings.MS4525DO_Enabled, Sample: quorum.Sample{
		Time: internalAirspeedTime, Value: internalAirspeed,
		Valid: globalSettings.MS4525DO_Enabled && globalStatus.AirspeedConnected &&
			quorumFresh(internalAirspeedTime, now, quorumAirspeedMaxAge)}}
	remoteMu.Unlock()
}

// quorumNetwork takes the EFIS values of the bridge. Unlike the selection, which has no
// freshness check for the attitude (networkAttitudeNow), the vote needs one: each frame's
// counter must have changed less than quorumNetworkMaxAge ago, and that is the sample's time.
func quorumNetwork(c *quorumCollected, i int, now time.Time) {
	c[quorum.Horizon][i].paired, c[quorum.Baro][i].paired = true, true
	if addonsBridge.bridgeDataMutex == nil {
		return
	}
	addonsBridge.bridgeDataMutex.Lock()
	ahrsTick := addonsBridge.bridgeFloatChanged[bridgeKeyAhrsTick]
	airTick := addonsBridge.bridgeFloatChanged[bridgeKeyAirdataTick]
	ias, hasIAS := addonsBridge.bridgeFloatData[bridgeKeyIAS]
	addonsBridge.bridgeDataMutex.Unlock()

	if a, ok := networkAttitudeNow(); ok {
		fresh := quorumFresh(ahrsTick, now, quorumNetworkMaxAge)
		c[quorum.Horizon][i].Sample = quorum.Sample{Time: ahrsTick, Roll: a.roll, Pitch: a.pitch, Valid: fresh}
		if !isAHRSInvalidValue(a.heading) {
			c[quorum.Heading][i] = quorumSample{notCompared: true, Sample: quorum.Sample{Time: ahrsTick, Value: a.heading}}
		}
	}
	if alt, _, ok := networkBaroNow(now); ok {
		c[quorum.Baro][i].Sample = quorum.Sample{Time: airTick, Value: alt, Valid: quorumFresh(airTick, now, quorumNetworkMaxAge)}
	}
	if kt := float64(ias) * 1.94384; hasIAS && kt >= 0 && kt*1.852 <= remoteIASMaxKmh {
		c[quorum.Airspeed][i] = quorumSample{paired: true, Sample: quorum.Sample{
			Time: airTick, Value: kt, Valid: quorumFresh(airTick, now, quorumNetworkMaxAge)}}
	}
}

func quorumSerial(c *quorumCollected, i int, dev string, now time.Time) {
	r, _ := remoteSnapshot(dev)
	c[quorum.Horizon][i] = quorumSample{paired: r.ever&capHorizon != 0, Sample: quorum.Sample{Time: r.tiltTime,
		Roll: r.att.roll, Pitch: r.att.pitch, Valid: !r.att.noTilt && quorumFresh(r.tiltTime, now, quorumHorizonMaxAge)}}
	c[quorum.Baro][i] = quorumSample{paired: r.ever&capBaro != 0, Sample: quorum.Sample{Time: r.airTime,
		Value: r.air.altFt, Valid: quorumFresh(r.airTime, now, quorumBaroMaxAge)}}
	c[quorum.Airspeed][i] = quorumSample{paired: r.ever&capAirspeed != 0, Sample: quorum.Sample{Time: r.iasTime,
		Value: r.iasKt, Valid: quorumFresh(r.iasTime, now, quorumAirspeedMaxAge)}}

	h := quorumSample{paired: r.ever&capHeading != 0}
	h.Time = r.attTime
	if r.att.hasMag || r.att.hasCompass {
		h.Value, h.Valid, h.Hold = quorumSerialHeading(dev, &r.att, now)
		h.Valid = h.Valid && quorumFresh(r.attTime, now, quorumHeadingMaxAge)
	}
	c[quorum.Heading][i] = h
}

// quorumSerialHeading is the heading a device votes with: made with its own roll and pitch
// when it has them, so independent of the others. A magnetometer on its own is tilted with
// the attitude in use, as the heading shown is (serialHeadingLocked), and is held above
// quorumTiltHoldBankDeg of bank: there it repeats that attitude's error.
func quorumSerialHeading(dev string, s *rbattSample, now time.Time) (heading float64, valid, hold bool) {
	if !s.noTilt {
		if s.hasMag {
			return MagneticHeadingDeg(s.pitch, s.roll, s.mag[0], s.mag[1], s.mag[2]), true, false
		}
		return s.compass, s.hasCompass, false
	}
	mySituation.muAttitude.Lock()
	defer mySituation.muAttitude.Unlock()
	heading, valid = serialHeadingLocked(dev, now)
	roll := mySituation.AHRSRoll
	return heading, valid, !isAHRSInvalidValue(roll) && math.Abs(roll) > quorumTiltHoldBankDeg
}

// ---- step ----------------------------------------------------------------------------

// quorumConfig is the settings as the voter takes them.
func quorumConfig(slots *[quorum.MaxSources]string) quorum.Config {
	c := quorum.Config{
		PitchDeg: globalSettings.Quorum_PitchDeg, RollDeg: globalSettings.Quorum_RollDeg,
		HeadingDeg: globalSettings.Quorum_HeadingDeg, AltitudeFt: globalSettings.Quorum_AltitudeFt,
		AirspeedKt: globalSettings.Quorum_AirspeedKt, AirspeedMinKt: globalSettings.Quorum_AirspeedMinKt,
		SetSec: globalSettings.Quorum_SetSec, ClearSec: globalSettings.Quorum_ClearSec,
	}
	for _, o := range globalSettings.Quorum_Offsets {
		key := quorumSourceKey(o.Source)
		for i, name := range slots {
			if name != "" && name == key {
				c.Offsets[i] = quorum.Offset{Roll: o.Roll, Pitch: o.Pitch, Heading: o.Heading,
					AltitudeFt: o.AltitudeFt, AirspeedKt: o.AirspeedKt}
			}
		}
	}
	return c
}

// quorumAssign gives each listed source a slot and keeps it: a slot whose source left the
// list is freed and its votes forgotten. INTERNAL is always slot 0. A ninth source has none
// and is not compared. The caller holds q.mu.
func (q *quorumRun) assign(want []string) {
	if q.voter == nil {
		q.voter = quorum.NewVoter(quorum.Config{})
	}
	q.slots[0] = ATT_SRC_INTERNAL
	listed := make(map[string]bool, len(want))
	for _, key := range want {
		listed[key] = true
	}
	for i := 1; i < len(q.slots); i++ {
		if q.slots[i] != "" && !listed[q.slots[i]] {
			q.slots[i] = ""
			q.voter.ResetSource(i)
		}
	}
	for _, key := range want {
		free, have := -1, false
		for i, name := range q.slots {
			if name == key {
				have = true
			} else if name == "" && free < 0 {
				free = i
			}
		}
		if !have && free > 0 {
			q.slots[free] = key
		}
	}
}

// quorumStep is one vote, at 5 Hz from attitudeSourceManager. It changes no source itself:
// the isolated sources are unhealthy for the selection, which moves off them by its own rules.
//
// Requirement: RB-HLR-QRM-030, RB-HLR-QRM-040, RB-HLR-QRM-050, RB-HLR-QRM-060
func quorumStep(now time.Time) {
	began := time.Now()
	q := &quorumLive
	var want []string
	for _, name := range effectiveAttitudePriority(globalSettings.AttitudeSourcePriority) {
		if key := quorumSourceKey(name); key != ATT_SRC_INTERNAL && key != ATT_SRC_SERIAL_PREFIX {
			want = append(want, key)
		}
	}
	q.mu.Lock()
	q.assign(want)
	slots := q.slots
	q.mu.Unlock()

	c := quorumCollect(&slots, now)
	var in quorum.Input
	for f := range c {
		for i := range c[f] {
			in[f][i] = c[f][i].Sample
		}
	}
	mySituation.muAttitude.Lock()
	inUse := [quorum.NumFunctions]string{quorum.Horizon: activeAttitudeSource, quorum.Heading: activeHeadingSource}
	ctx := quorum.Context{BankDeg: mySituation.AHRSRoll, BankValid: !isAHRSInvalidValue(mySituation.AHRSRoll),
		LoadG: mySituation.AHRSGLoad, LoadValid: !isAHRSInvalidValue(mySituation.AHRSGLoad)}
	mySituation.muAttitude.Unlock()
	mySituation.muBaro.Lock()
	inUse[quorum.Baro] = activeBaroSource
	mySituation.muBaro.Unlock()
	inUse[quorum.Airspeed] = activeAirspeedSourceNow()
	if inUse[quorum.Airspeed] == ATT_SRC_NONE && !globalStatus.AirspeedConnected {
		for i, name := range slots {
			if name == ATT_SRC_NETWORK && c[quorum.Airspeed][i].Valid {
				inUse[quorum.Airspeed] = name // the bridge's ias_mps writes the airspeed itself
			}
		}
	}
	for f := range inUse {
		inUse[f] = quorumSourceKey(inUse[f])
	}
	cfg := quorumConfig(&slots)

	q.mu.Lock()
	defer q.mu.Unlock()
	q.voter.SetConfig(cfg)
	results := q.voter.Step(now, &in, ctx)
	q.steps++
	for f := range results {
		q.publish(quorum.Function(f), &results[f], &c[f], inUse[f], now)
	}
	micros := time.Since(began).Microseconds()
	for f := range q.rows {
		q.rows[f].StepMicros = max(q.rows[f].StepMicros, micros)
	}
}

// publish turns one function's result into its rows and its isolated set, and logs what
// changed. The caller holds q.mu.
func (q *quorumRun) publish(f quorum.Function, r *quorum.Result, c *[quorum.MaxSources]quorumSample, inUse string, now time.Time) {
	prev := q.rows[f]
	row := quorumRow{Function: f.String(), State: int(r.State), StateText: r.State.String(), Voting: r.Voting, Source: inUse,
		MaxDiff: r.MaxDiff, MaxRatio: r.MaxRatio, PeakDiff: max(prev.PeakDiff, r.MaxDiff), PeakRatio: max(prev.PeakRatio, r.MaxRatio),
		SelfTest: q.selfTest, Steps: q.steps, StepMicros: prev.StepMicros}
	if r.MidValid {
		row.Mid = q.slots[r.MidSlot]
	}
	isolated := map[string]bool{}
	var names []string
	sources := make([]quorumSourceRow, 0, len(q.slots))
	for i, name := range q.slots {
		s := &c[i]
		if name == "" || !s.paired && !s.notCompared {
			continue
		}
		if s.paired {
			row.Paired++
		}
		if r.Isolated[i] {
			isolated[name] = true
			names = append(names, name)
		}
		src := quorumSourceRow{Function: row.Function, Source: name, InUse: name == inUse, Isolated: r.Isolated[i], Frozen: r.Frozen[i],
			Outlier: r.Outlier[i], AgeMs: -1, Roll: s.Roll, Pitch: s.Pitch, Value: s.Value, Nearest: r.Nearest[i], NearestRatio: r.NearestRatio[i]}
		if !s.Time.IsZero() {
			src.AgeMs = now.Sub(s.Time).Milliseconds()
		}
		switch {
		case s.notCompared:
			src.Status = QUORUM_SRC_NOT_COMPARE
		case r.Votes[i]:
			src.Status = QUORUM_SRC_VOTING
		case r.Settling[i]:
			src.Status = QUORUM_SRC_SETTLING
		case s.Valid && s.Hold:
			src.Status = QUORUM_SRC_HELD
		default:
			src.Status = QUORUM_SRC_NO_DATA
		}
		for _, v := range []*float64{&src.Roll, &src.Pitch, &src.Value} {
			if math.IsNaN(*v) || math.IsInf(*v, 0) {
				*v = ahrs.Invalid // it did not vote, and JSON has no NaN
			}
		}
		sources = append(sources, src)
	}
	row.Isolated = strings.Join(names, " ")
	if prev.Function != "" && (row.State != prev.State || row.Isolated != prev.Isolated) {
		log.Printf("Quorum Info: %s %s -> %s, isolated [%s], %d voting, largest difference %.1f (%.1f x the limit)\n",
			row.Function, prev.StateText, row.StateText, row.Isolated, row.Voting, row.MaxDiff, row.MaxRatio)
	}
	q.rows[f], q.sources[f], q.isolated[f] = row, sources, isolated
}

// quorumSelfTest is the comparator's power-up test, with an injected difference.
//
// Requirement: RB-HLR-QRM-080
func quorumSelfTest() {
	result := 1
	if !quorum.SelfTest() {
		result = 2
		log.Printf("Quorum Error: the comparator failed its power-up test\n")
	}
	quorumLive.mu.Lock()
	quorumLive.selfTest = result
	quorumLive.mu.Unlock()
}

// ---- output --------------------------------------------------------------------------

// snapshot is a copy of the rows for a reader. The source slices are replaced, never
// changed, by a step.
func (q *quorumRun) snapshot() ([quorum.NumFunctions]quorumRow, [quorum.NumFunctions][]quorumSourceRow) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.rows, q.sources
}

// publishQuorum copies the summary into globalStatus. Called once a second by updateStatus.
func publishQuorum() {
	rows, _ := quorumLive.snapshot()
	st := func(f quorum.Function) QuorumFunctionStatus {
		r := &rows[f]
		return QuorumFunctionStatus{State: r.State, Paired: r.Paired, Voting: r.Voting, Source: r.Source, Isolated: r.Isolated}
	}
	globalStatus.Quorum = QuorumStatus{Horizon: st(quorum.Horizon), Heading: st(quorum.Heading), Baro: st(quorum.Baro),
		Airspeed: st(quorum.Airspeed), SelfTest: rows[0].SelfTest}
}

// logQuorum writes the flight log tables "quorum", "quorum_source" and "remote_sensor".
// Called once a second, not from the voting goroutine: a slow database must not hold the
// attitude selection. A function with fewer than two sources to compare is written once a
// minute and when its state changes, enough to show that the quorum ran.
//
// Requirement: RB-HLR-QRM-090
func logQuorum(now time.Time) {
	if !globalSettings.ReplayLog || !isDataLogReady() {
		return
	}
	for _, d := range globalStatus.RemoteSensors {
		logRemoteSensor(d)
	}
	q := &quorumLive
	q.mu.Lock()
	var rows []quorumRow
	var sources []quorumSourceRow
	for f := range q.rows {
		row, last := q.rows[f], &q.logged[f]
		if row.Function == "" { // no step yet
			continue
		}
		if row.Paired < 2 && row.State == last.State && row.Paired == last.Paired && row.Voting == last.Voting &&
			!q.loggedAt[f].IsZero() && now.Sub(q.loggedAt[f]) < quorumSingleLogPeriod {
			continue
		}
		*last, q.loggedAt[f] = row, now
		q.rows[f].PeakDiff, q.rows[f].PeakRatio, q.rows[f].StepMicros = 0, 0, 0
		rows = append(rows, row)
		sources = append(sources, q.sources[f]...)
	}
	q.mu.Unlock()
	for _, r := range rows {
		logQuorumRow(r)
	}
	for _, s := range sources {
		logQuorumSource(s)
	}
}

// quorumAlerts is the alerts raised since start, by title.
var quorumAlerts = map[string]*silentAlert{}

// checkQuorumAlerts raises a silent alert for a miscompare, an isolated source and a failed
// self-test: listed and written to the flight log, with no sound. Silent until the owner has
// reviewed the flights (sensor-quorum.md sections 5.5 and 7). Called once a second.
//
// Requirement: RB-HLR-QRM-030, RB-HLR-QRM-040, RB-HLR-QRM-080, RB-HLR-QRM-090
func checkQuorumAlerts(now time.Time) {
	if !alerts.started() {
		return
	}
	rows, sources := quorumLive.snapshot()
	present := map[string]bool{}
	for f, row := range rows {
		if row.State == int(quorum.Miscompare) {
			present[quorumLabels[f]+" MISCOMP"] = true
		}
		for _, s := range sources[f] {
			if s.Isolated {
				present[strings.TrimPrefix(s.Source, ATT_SRC_SERIAL_PREFIX)+" "+quorumLabels[f]+" DISAGREES - NOT USED"] = true
			}
		}
	}
	if rows[0].SelfTest == 2 {
		present["COMP FAIL"] = true
	}
	for title := range present {
		if quorumAlerts[title] == nil {
			quorumAlerts[title] = &silentAlert{}
		}
	}
	for title, a := range quorumAlerts {
		a.update(present[title], title, quorumAlertHold, now)
	}
}

// QuorumFunctionDetail is one function of GET /quorum.
type QuorumFunctionDetail struct {
	quorumRow
	Sources []quorumSourceRow
}

// handleQuorumGet answers GET /quorum: every function with its sources, as of the last vote.
// Only the sensors addon asks, once a second while it is open.
func handleQuorumGet(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	rows, sources := quorumLive.snapshot()
	out := struct{ Functions []QuorumFunctionDetail }{Functions: []QuorumFunctionDetail{}}
	for f, row := range rows {
		if row.Function == "" {
			continue // no vote yet
		}
		out.Functions = append(out.Functions, QuorumFunctionDetail{row, sources[f]})
	}
	js, err := json.Marshal(&out)
	if err != nil {
		log.Printf("GET /quorum: %s\n", err.Error())
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Write(js)
}

// The last reading of the internal sensors, whichever source is shown: the vote compares
// them while a backup is in use. internalRoll, internalPitch (deg) and internalMagSeen (a
// calibrated heading has been read since start) are guarded by mySituation.muAttitude,
// internalBaroAltitude (ft) by muBaro, internalAirspeed (kt) by remoteMu. Their times are
// internalAttitudeTime, internalMagHeadingTime, internalBaroTime and internalAirspeedTime.
var (
	internalRoll, internalPitch float64 = ahrs.Invalid, ahrs.Invalid
	internalMagSeen             bool
	internalBaroAltitude        float64
	internalAirspeed            float64
)
