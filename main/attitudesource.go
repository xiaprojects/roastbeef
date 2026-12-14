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

	attitudesource.go: attitude source priority (INTERNAL, NETWORK, RB-SERIAL).
	Design and owner decisions: docs/tech-debt/attitude-source-priority.md
*/

package main

import (
	"bufio"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/serial"
)

// The attitude sources, in the names of AttitudeSourcePriority and AHRSSource.
const (
	ATT_SRC_NONE     = ""
	ATT_SRC_INTERNAL = "INTERNAL"
	ATT_SRC_NETWORK  = "NETWORK"
	ATT_SRC_RBSERIAL = "RB-SERIAL"
)

const (
	// attitudeSourceTick is the period of the manager.
	attitudeSourceTick = 100 * time.Millisecond
	// attitudeInternalTimeout: the internal AHRS is healthy while its engine gave a valid
	// attitude less than this ago.
	attitudeInternalTimeout = time.Second
	// attitudeSerialTimeout: RB-SERIAL is healthy while the last valid $RBATT is younger
	// than this (the RB-02 sends at 10 Hz).
	attitudeSerialTimeout = time.Second
	// attitudeReturnHold is how long a source higher in the list must be continuously
	// healthy before the attitude goes back to it.
	attitudeReturnHold = 10 * time.Second
	// attitudeSerialFeedTimeout: no valid $RBATT for this long raises attitude-serial-feed.
	attitudeSerialFeedTimeout = 3 * time.Second
	// attitudeSerialReconnect is the period between tries to open a missing device.
	attitudeSerialReconnect = 4 * time.Second
)

// activeAttitudeSource is the source whose values are in mySituation.AHRS*, or
// ATT_SRC_NONE. Guarded by mySituation.muAttitude, the lock every writer of those fields
// holds, so the check and the write cannot race.
var activeAttitudeSource string

// internalAttitudeTime is the stratux clock of the last valid attitude of the internal
// AHRS engine, stamped by sensorAttitudeSender whichever source is active. Guarded by
// mySituation.muAttitude.
var internalAttitudeTime time.Time

// attitudeSerialTime is the stratux clock of the last $RBATT that passed the parser.
// Guarded by mySituation.muAttitude.
var attitudeSerialTime time.Time

// attitudeSourceIs reports whether src is the active source. The caller holds
// mySituation.muAttitude.
func attitudeSourceIs(src string) bool {
	return activeAttitudeSource == src
}

// attitudeSourceNow is the active source, for a caller that does not hold the lock.
func attitudeSourceNow() string {
	mySituation.muAttitude.Lock()
	defer mySituation.muAttitude.Unlock()
	return activeAttitudeSource
}

// internalOwnsAttitudeLocked is whether the internal sensor loop may blank the attitude
// fields: INTERNAL is the source, or there is none (then they are already invalid, and
// the loop's own start must leave them so rather than at the zero values of a level
// aircraft, RB-HLR-ATT-380). With a backup in use it must not. The caller holds
// mySituation.muAttitude.
func internalOwnsAttitudeLocked() bool {
	return activeAttitudeSource == ATT_SRC_INTERNAL || activeAttitudeSource == ATT_SRC_NONE
}

func knownAttitudeSource(name string) bool {
	return name == ATT_SRC_INTERNAL || name == ATT_SRC_NETWORK || name == ATT_SRC_RBSERIAL
}

// normalizeAttitudePriority is the list as the daemon uses it: unknown names and
// duplicates dropped, order kept. Empty, missing or all-unknown reads as the default,
// INTERNAL alone, today's behaviour.
func normalizeAttitudePriority(in []string) []string {
	out := make([]string, 0, 3)
	for _, name := range in {
		name = strings.ToUpper(strings.TrimSpace(name))
		if !knownAttitudeSource(name) {
			continue
		}
		dup := false
		for _, have := range out {
			if have == name {
				dup = true
			}
		}
		if !dup {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return []string{ATT_SRC_INTERNAL}
	}
	return out
}

// attitudeSourceListed is whether src is in the priority list of the settings.
func attitudeSourceListed(src string) bool {
	for _, name := range normalizeAttitudePriority(globalSettings.AttitudeSourcePriority) {
		if name == src {
			return true
		}
	}
	return false
}

// selectAttitudeSource is the source that should supply the attitude. priority is the
// list of the settings (normalised here), healthy says which sources are healthy now,
// current is the one in use and healthySince when each healthy source became so, without
// a break. A pure function.
//
//   - When current is healthy it is kept, unless a source above it in the list has been
//     healthy for attitudeReturnHold: then the first such source takes over. A flapping
//     source therefore cannot move the horizon several times a second.
//   - When current is not healthy (or no longer listed, or none), the first healthy
//     source in the list takes over at once.
//   - When none is healthy the answer is ATT_SRC_NONE.
//
// Requirement: RB-HLR-ATT-390, RB-HLR-ATT-400, RB-HLR-ATT-410, RB-HLR-ATT-420
func selectAttitudeSource(priority []string, healthy map[string]bool, current string,
	healthySince map[string]time.Time, now time.Time) string {
	priority = normalizeAttitudePriority(priority)
	pos := -1
	for i, name := range priority {
		if name == current {
			pos = i
			break
		}
	}
	if current != ATT_SRC_NONE && pos >= 0 && healthy[current] {
		for _, name := range priority[:pos] {
			if since, ok := healthySince[name]; healthy[name] && ok && now.Sub(since) >= attitudeReturnHold {
				return name
			}
		}
		return current
	}
	for _, name := range priority {
		if healthy[name] {
			return name
		}
	}
	return ATT_SRC_NONE
}

// updateGLoadExtremesLocked folds g into the load-factor extremes. They are the
// aircraft's and carry across a change of source (owner, 2026-12-07). The caller holds
// mySituation.muAttitude.
func updateGLoadExtremesLocked(g float64) {
	if g < mySituation.AHRSGLoadMin || mySituation.AHRSGLoadMin == 0 {
		mySituation.AHRSGLoadMin = g
	}
	if g > mySituation.AHRSGLoadMax {
		mySituation.AHRSGLoadMax = g
	}
}

// publishAttitudeLocked writes an attitude from a backup source into mySituation. The
// internal sensor loop writes its own fields, as it always has. Magnetometer heading and
// MagBody are the internal sensor's and stay out of it. The caller holds
// mySituation.muAttitude and sends the reports after releasing it.
func publishAttitudeLocked(roll, pitch, heading, slip, turn, g float64, now time.Time) {
	mySituation.AHRSRoll = roll
	mySituation.AHRSPitch = pitch
	mySituation.AHRSGyroHeading = heading
	mySituation.AHRSSlipSkid = slip
	mySituation.AHRSTurnRate = turn
	mySituation.AHRSGLoad = g
	if !isAHRSInvalidValue(g) {
		updateGLoadExtremesLocked(g)
	}
	mySituation.AHRSLastAttitudeTime = now
}

func sendAttitudeReports() {
	makeAHRSGDL90Report()
	makeAHRSSimReport()
	makeAHRSLevilReport()
}

// ---- NETWORK -------------------------------------------------------------------------

// networkAttitude is the attitude the EFIS ADAHRS posts to /bridge/float through the
// CAN wrapper (mag-can-bridge).
type networkAttitude struct {
	roll, pitch, heading, turnRate float64
}

// networkAttitudeNow is the bridge's attitude, and whether it is healthy: roll_deg and
// pitch_deg present, |roll| <= 180 and |pitch| <= 90. Heading and turn rate are Invalid
// when missing or out of range.
//
// There is NO freshness check, a known limitation and not an oversight (owner,
// 2026-12-07). mag-can-bridge posts at 1 Hz, only the keys whose value changed plus a
// full resend every 60 s, and main/bridge.go keeps no receive time, so a frozen EFIS or
// a dead bridge cannot be told from a steady attitude. Tracked in
// ../mag-can-bridge/docs/tech-debt/bridge-float-freshness.md. ahrs_flags and
// ahrs_quality_pct are not used either (the CAN technical-debt request).
//
// Requirement: RB-HLR-ATT-440
func networkAttitudeNow() (networkAttitude, bool) {
	if addonsBridge.bridgeDataMutex == nil {
		return networkAttitude{}, false
	}
	addonsBridge.bridgeDataMutex.Lock()
	roll, hasRoll := addonsBridge.bridgeFloatData["roll_deg"]
	pitch, hasPitch := addonsBridge.bridgeFloatData["pitch_deg"]
	hdg, hasHdg := addonsBridge.bridgeFloatData["heading_deg"]
	turn, hasTurn := addonsBridge.bridgeFloatData["turn_rate_dps"]
	addonsBridge.bridgeDataMutex.Unlock()

	r, p := float64(roll), float64(pitch)
	if !hasRoll || !hasPitch || !(math.Abs(r) <= 180) || !(math.Abs(p) <= 90) {
		return networkAttitude{}, false
	}
	a := networkAttitude{roll: r, pitch: p, heading: ahrs.Invalid, turnRate: ahrs.Invalid}
	if h := float64(hdg); hasHdg && h >= 0 && h <= 360 {
		a.heading = h
	}
	if t := float64(turn); hasTurn && !math.IsNaN(t) && !math.IsInf(t, 0) {
		a.turnRate = t
	}
	return a, true
}

// writeNetworkAttitude publishes the bridge's attitude, if NETWORK is the active source.
// Slip and load factor are Invalid: the meaning and sign of accel_lat/vert/norm_mps2 are
// not established. Fitted on 2026-12-07 against RB's own AHRSSlipSkid and AHRSGLoad in
// test-data (20261017, 20261206), no clean fit came out: see
// docs/tech-debt/attitude-source-priority.md section 4. An invalid field is better than a
// wrong one.
//
// Requirement: RB-HLR-ATT-390
func writeNetworkAttitude(now time.Time) {
	a, ok := networkAttitudeNow()
	if !ok {
		return
	}
	mySituation.muAttitude.Lock()
	active := attitudeSourceIs(ATT_SRC_NETWORK)
	if active {
		publishAttitudeLocked(a.roll, a.pitch, a.heading, ahrs.Invalid, a.turnRate, ahrs.Invalid, now)
	}
	mySituation.muAttitude.Unlock()
	if active {
		sendAttitudeReports()
	}
}

// ---- RB-SERIAL -----------------------------------------------------------------------
//
// An RB-02 with NMEA output on prints $RBATT at 10 Hz on its USB serial port:
//
//	$RBATT,roll,pitch,yaw,ax,ay,az,...,beta,turnrate*hh
//
// attitudeSerialManager and attitudeSerialReader are modelled on flarmSerialManager and
// flarmSerialReader (gps.go).
//
// LOOPBACK: RB-01 sends its own $RBATT on its NMEA outputs for a slave display
// (slavenmeadisplay.go). The RB-02 build ignores the loopback of its own sentences, so an
// RB-02 on a port that is also an RB-01 output is fine. The loopback happens when an
// RB-09 is on the line: RB-01 would read its own attitude back as RB-SERIAL. Do not set
// AttitudeSerialInDevice to the port of an RB-09.

// rbattSample is one $RBATT that passed the parser: roll and pitch in degrees (pitch +
// nose up, roll + right wing down), the yaw in degrees, the acceleration in g. turnRate
// is field 18, the rate of change of the yaw in deg/s (so negative turning right), and
// hasTurnRate says whether the sender gave one: older senders stop at 17 fields. mag is
// fields 13-15, the magnetometer in uT in the body frame (X forward, Y right wing, Z
// down), compass is field 16, the magnetic heading in degrees [0, 360); hasMag and
// hasCompass say whether the sender gave them.
type rbattSample struct {
	roll, pitch, yaw, ax, ay, az float64
	turnRate                     float64
	hasTurnRate                  bool
	mag                          [3]float64
	hasMag                       bool
	compass                      float64
	hasCompass                   bool
}

// rbattMagLimit is the largest magnetometer value the fields may carry, uT: the format's
// 7 integer digits (rb-esp RB09_RBATT_RANGE).
const rbattMagLimit = 9999999

// rbattTurnRateLimit is the largest turn rate the field may carry, deg/s (rb-esp: the
// range of the gyro fields).
const rbattTurnRateLimit = 2048

// rbattLimit is the largest acceleration an RB-09 accepts, g (rb-esp RB09_RBATT_RANGE).
const rbattLimit = 16

// parseRBATT parses the comma-split fields of a sentence with its $ and checksum already
// taken off (fields[0] is "RBATT"). A pure function. The sentence needs at least 9 data
// fields (RB-01's own has 18 with 8 empty, the RB-02 sends 18 filled, older senders 17);
// the first six, roll, pitch, yaw, ax, ay, az, must be numbers; |roll| <= 180, |pitch| <= 90
// and the three accelerations within 16 g. Any of those out of range rejects the whole
// sentence. Field 18, the turn rate, is optional: missing, empty, not a number or beyond
// +-2048 deg/s it is absent, and the rest of the sentence still counts. Fields after the
// 18th are ignored, so a sender can add more.
//
// Fields 13-16 are optional in the same way. The vector is present only with all three
// numbers within +-9999999 uT and not all 0; the compass only as a number from 0 to 360
// (360 reads 0). RB-02 firmware before the compass port sends 0.00 in all four: that
// block is a placeholder, not a heading north, so a compass of 0 is absent when fields
// 13-15 are all 0, and north when they are empty or a real vector.
//
// Requirement: RB-HLR-ATT-430
func parseRBATT(fields []string) (rbattSample, bool) {
	if len(fields) < 10 || fields[0] != "RBATT" {
		return rbattSample{}, false
	}
	var v [6]float64
	for i := range v {
		f, err := strconv.ParseFloat(strings.TrimSpace(fields[i+1]), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return rbattSample{}, false
		}
		v[i] = f
	}
	s := rbattSample{roll: v[0], pitch: v[1], yaw: v[2], ax: v[3], ay: v[4], az: v[5]}
	if math.Abs(s.roll) > 180 || math.Abs(s.pitch) > 90 ||
		math.Abs(s.ax) > rbattLimit || math.Abs(s.ay) > rbattLimit || math.Abs(s.az) > rbattLimit {
		return rbattSample{}, false
	}
	if len(fields) > 18 {
		f, err := strconv.ParseFloat(strings.TrimSpace(fields[18]), 64)
		if err == nil && math.Abs(f) <= rbattTurnRateLimit { // NaN fails the comparison
			s.turnRate, s.hasTurnRate = f, true
		}
	}
	num := func(i int) (float64, bool) {
		if len(fields) <= i {
			return 0, false
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(fields[i]), 64)
		return f, err == nil && math.Abs(f) <= rbattMagLimit // NaN and Inf fail the comparison
	}
	mx, okx := num(13)
	my, oky := num(14)
	mz, okz := num(15)
	zeros := okx && oky && okz && mx == 0 && my == 0 && mz == 0
	if okx && oky && okz && !zeros {
		s.mag, s.hasMag = [3]float64{mx, my, mz}, true
	}
	if c, ok := num(16); ok && c >= 0 && c <= 360 && !(c == 0 && zeros) {
		s.compass, s.hasCompass = math.Mod(c, 360), true
	}
	return s, true
}

// applyRBATT takes one parsed sample. It always counts as the source being alive; the
// attitude fields are written only while RB-SERIAL is the active source: roll and pitch
// with no sign change (bench, 2026-12-07: pitch + nose up), G = ax (the normal axis, as
// RB-01 encodes it), slip = atan2(ay, ax) (the inverse of makeRBATTString, ay = G sin
// slip, slip + ball left). The heading is the compass, field 16, the sender's magnetic
// heading, and Invalid without one. The yaw, field 3, is never the heading: the RB-02 yaw
// comes from a 6-axis filter with no magnetometer or GPS reference, so it drifts
// (../rb-esp/docs/tech-debt/rb02-rbatt-yaw-reference.md). The magnetometer vector is not
// published: MagBody stays the internal sensor's. The turn rate is field 18
// negated: it is the rate of the yaw, which grows turning left, and AHRSTurnRate is +
// turning right. A rate is good even though the yaw drifts. Without field 18 (older
// senders) the turn rate stays Invalid, as before.
//
// Requirement: RB-HLR-ATT-390
func applyRBATT(s rbattSample, now time.Time) {
	slip := math.Atan2(s.ay, s.ax) * 180 / math.Pi
	turn := float64(ahrs.Invalid)
	if s.hasTurnRate {
		turn = -s.turnRate
	}
	heading := float64(ahrs.Invalid)
	if s.hasCompass {
		heading = s.compass
	}
	mySituation.muAttitude.Lock()
	attitudeSerialTime = now
	active := attitudeSourceIs(ATT_SRC_RBSERIAL)
	if active {
		publishAttitudeLocked(s.roll, s.pitch, heading, slip, turn, s.ax, now)
	}
	mySituation.muAttitude.Unlock()
	if active {
		sendAttitudeReports()
	}
}

// handleAttitudeSerialLine takes one line of the device: $RBATT feeds the attitude,
// $RBAIR the barometer (RB-HLR-ALT-260). A read may hold several
// sentences, and the RB-02 console can put ESP log text in front of one: split on '$' as
// the FLARM reader does. Whatever has no valid checksum is dropped silently.
func handleAttitudeSerialLine(line string, now time.Time) {
	for _, msg := range strings.Split(line, "$") {
		if len(msg) == 0 {
			continue
		}
		body, ok := validateNMEAChecksum("$" + msg)
		if !ok {
			continue
		}
		fields := strings.Split(body, ",")
		if s, ok := parseRBATT(fields); ok {
			applyRBATT(s, now)
		} else if a, ok := parseRBAIR(fields); ok {
			applyRBAIR(a, now) // the RB-02 barometer, barosource.go
		}
	}
}

// attitudeSerialOutputs is the serial output ports set to parse $RBATT (InputProtocol
// SERIAL_INPUT_RBATT, network.go), sorted: the other way to feed RB-SERIAL, without
// AttitudeSerialInDevice. globalSettings.SerialOutputs is written by the settings handler
// and the port scanner with no lock, so the manager reads this copy, which whoever writes
// an InputProtocol refreshes (refreshAttitudeSerialOutputs).
var (
	attitudeSerialOutputsMu sync.Mutex
	attitudeSerialOutputs   []string
)

// refreshAttitudeSerialOutputs copies the $RBATT ports out of globalSettings.SerialOutputs.
// Call it from the goroutine that has just written the map.
func refreshAttitudeSerialOutputs() {
	var ports []string
	for dev, out := range globalSettings.SerialOutputs {
		if validSerialInputProtocol(out.InputProtocol) == SERIAL_INPUT_RBATT {
			ports = append(ports, dev)
		}
	}
	sort.Strings(ports)
	attitudeSerialOutputsMu.Lock()
	attitudeSerialOutputs = ports
	attitudeSerialOutputsMu.Unlock()
}

// attitudeSerialInputs is every configured input of RB-SERIAL: AttitudeSerialInDevice if
// set, then the $RBATT serial output ports, each once. Empty means RB-SERIAL has no input.
func attitudeSerialInputs() []string {
	var inputs []string
	device := globalSettings.AttitudeSerialInDevice
	if device != "" {
		inputs = append(inputs, device)
	}
	attitudeSerialOutputsMu.Lock()
	defer attitudeSerialOutputsMu.Unlock()
	for _, port := range attitudeSerialOutputs {
		if port != device {
			inputs = append(inputs, port)
		}
	}
	return inputs
}

var attitudeSerialPort *serial.Port

// attitudeSerialDevice is what attitudeSerialPort was opened on.
var attitudeSerialDevice string

func initAttitudeSerial() bool {
	device := globalSettings.AttitudeSerialInDevice
	if device == "" {
		return false
	}
	baud := globalSettings.AttitudeSerialInBaud
	if baud <= 0 {
		baud = 115200
	}
	p, err := serial.OpenPort(&serial.Config{Name: device, Baud: baud, ReadTimeout: time.Millisecond * 2500})
	if err != nil {
		log.Printf("Attitude serial-in: cannot open %s @ %d: %s\n", device, baud, err.Error())
		return false
	}
	logInf("Attitude serial-in: connected on %s @ %d", device, baud)
	attitudeSerialPort = p
	attitudeSerialDevice = device
	return true
}

// attitudeSerialReader reads the RB-02 device until it fails or the setting is emptied.
func attitudeSerialReader(port *serial.Port) {
	defer func() {
		port.Close()
		globalStatus.AttitudeSerialIn_connected = false
		globalStatus.AttitudeSerialIn_receiving = false
	}()
	scanner := bufio.NewScanner(port)
	for scanner.Scan() && globalSettings.AttitudeSerialInDevice != "" {
		handleAttitudeSerialLine(scanner.Text(), stratuxClock.Time)
	}
	if err := scanner.Err(); err != nil {
		log.Printf("Attitude serial-in: read error: %s\n", err.Error())
	}
}

// attitudeSerialFeedCheck raises attitude-serial-feed when RB-SERIAL has an input (the
// device or a $RBATT serial output port, attitudeSerialInputs), is in the priority list
// and no valid $RBATT has come for attitudeSerialFeedTimeout - counted from watchFrom, the
// manager's start, when none has come at all - and clears it when one has (RB-HLR-ALR-150,
// RB-HLR-ALR-160).
func attitudeSerialFeedCheck(watchFrom, now time.Time) {
	inputs := attitudeSerialInputs()
	if len(inputs) == 0 || !attitudeSourceListed(ATT_SRC_RBSERIAL) {
		removeSingleSystemError("attitude-serial-feed")
		return
	}
	mySituation.muAttitude.Lock()
	last := attitudeSerialTime
	mySituation.muAttitude.Unlock()
	if last.Before(watchFrom) {
		last = watchFrom
	}
	if now.Sub(last) > attitudeSerialFeedTimeout {
		addSingleSystemErrorf("attitude-serial-feed", "AHRS Error: no $RBATT from %s for %.0f s, RB-02 attitude lost",
			strings.Join(inputs, ", "), attitudeSerialFeedTimeout.Seconds())
	} else {
		removeSingleSystemError("attitude-serial-feed")
	}
}

// attitudeSerialManager (re)opens the RB-02 device whenever it is configured but not
// open, every attitudeSerialReconnect, and lets go of it when the setting is emptied or
// changed. It also keeps the status flags and the feed alert.
func attitudeSerialManager() {
	timer := time.NewTicker(time.Second)
	watchFrom := stratuxClock.Time
	lastTry := time.Time{}
	for {
		<-timer.C
		now := stratuxClock.Time
		mySituation.muAttitude.Lock()
		last := attitudeSerialTime
		mySituation.muAttitude.Unlock()
		globalStatus.AttitudeSerialIn_receiving = len(attitudeSerialInputs()) > 0 &&
			!last.IsZero() && now.Sub(last) < attitudeSerialTimeout
		attitudeSerialFeedCheck(watchFrom, now)
		if globalStatus.AttitudeSerialIn_connected && attitudeSerialPort != nil &&
			attitudeSerialDevice != globalSettings.AttitudeSerialInDevice {
			attitudeSerialPort.Close() // the reader sees the error and ends
		}
		if globalSettings.AttitudeSerialInDevice != "" && !globalStatus.AttitudeSerialIn_connected &&
			(lastTry.IsZero() || now.Sub(lastTry) >= attitudeSerialReconnect) {
			lastTry = now
			if initAttitudeSerial() {
				globalStatus.AttitudeSerialIn_connected = true
				go attitudeSerialReader(attitudeSerialPort)
			}
		}
	}
}

// ---- manager -------------------------------------------------------------------------

// attitudeSourceHealth says which of the listed sources are healthy at now. Only the
// listed ones are looked at.
func attitudeSourceHealth(priority []string, now time.Time) map[string]bool {
	healthy := make(map[string]bool, 3)
	for _, name := range priority {
		switch name {
		case ATT_SRC_INTERNAL:
			// The IMU is used, not calibrating, and its engine gave a valid attitude
			// less than attitudeInternalTimeout ago.
			if globalSettings.IMU_Sensor_Enabled && globalStatus.IMUConnected && !ahrsCalibrating {
				mySituation.muAttitude.Lock()
				t := internalAttitudeTime
				mySituation.muAttitude.Unlock()
				healthy[name] = !t.IsZero() && now.Sub(t) < attitudeInternalTimeout
			}
		case ATT_SRC_NETWORK:
			_, healthy[name] = networkAttitudeNow()
		case ATT_SRC_RBSERIAL:
			mySituation.muAttitude.Lock()
			t := attitudeSerialTime
			mySituation.muAttitude.Unlock()
			healthy[name] = !t.IsZero() && now.Sub(t) < attitudeSerialTimeout
		}
	}
	return healthy
}

func attitudeSourceLabel(src string) string {
	if src == ATT_SRC_NONE {
		return "none"
	}
	return src
}

// attitudeSourceStep is one tick of the manager. healthySince is the manager's own
// memory, see selectAttitudeSource.
//
// On a change it publishes the source (AHRSSource), blanks every attitude field when
// there is none (RB-HLR-ATT-380), and raises attitude-source while a backup, any source
// other than the first of the list, is in use, clearing it when the first is back or when
// there is none (the failed source's own alert, imu-read or attitude-serial-feed, then
// speaks). The load-factor extremes are not reset (RB-HLR-ATT-460).
//
// Requirement: RB-HLR-ATT-390, RB-HLR-ATT-400, RB-HLR-ATT-420, RB-HLR-ATT-450, RB-HLR-ATT-460
func attitudeSourceStep(healthySince map[string]time.Time, now time.Time) {
	priority := normalizeAttitudePriority(globalSettings.AttitudeSourcePriority)
	healthy := attitudeSourceHealth(priority, now)
	for _, name := range priority {
		if !healthy[name] {
			delete(healthySince, name)
		} else if _, ok := healthySince[name]; !ok {
			healthySince[name] = now
		}
	}

	mySituation.muAttitude.Lock()
	prev := activeAttitudeSource
	next := selectAttitudeSource(priority, healthy, prev, healthySince, now)
	if next != prev {
		activeAttitudeSource = next
		mySituation.AHRSSource = next
		if next == ATT_SRC_NONE {
			invalidateAttitudeLocked()
		}
	}
	mySituation.muAttitude.Unlock()

	if next != prev {
		log.Printf("AHRS Info: attitude source %s -> %s\n", attitudeSourceLabel(prev), attitudeSourceLabel(next))
		removeSingleSystemError("attitude-source")
		if next != ATT_SRC_NONE && next != priority[0] {
			addSingleSystemErrorf("attitude-source", "AHRS: %s lost, attitude from %s", priority[0], next)
		}
	}
	if next == ATT_SRC_NETWORK {
		writeNetworkAttitude(now)
	}
}

// attitudeSourceManager runs attitudeSourceStep at 10 Hz.
func attitudeSourceManager() {
	timer := time.NewTicker(attitudeSourceTick)
	healthySince := make(map[string]time.Time)
	for {
		<-timer.C
		attitudeSourceStep(healthySince, stratuxClock.Time)
	}
}
