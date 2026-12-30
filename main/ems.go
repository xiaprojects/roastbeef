/*
	This file is part of RB.

	Copyright (C) 2023 XIAPROJECTS SRL

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.

	This source is part of the project RB:
	01 -> Display with Synthetic vision, Autopilot and ADSB
	02 -> Display with SixPack
	03 -> Display with Autopilot, ADSB, Radio, Flight Computer
	04 -> Display with EMS: Engine monitoring system
	05 -> Display with Stratux BLE Traffic
	06 -> Display with Android 6.25" 7" 8" 10" 10.2"

	Community edition will be free for all builders and personal use as defined by the licensing model
	Dual licensing for commercial agreement is available
	Please join Discord community

	ems.go: Engine Management System Interface
*/

package main

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

type EMSStratuxPlugin struct {
	StratuxPlugin
	emsData map[string]float32
	// Keys an EMS sender has really posted. emsData is pre-filled with zeros for the NMEA
	// sentences and the pages, and a rule must not read a zero no sensor sent.
	emsReceived map[string]bool
	// When each of them last came, changed or not
	emsReceivedAt map[string]time.Time
	// Added Max
	emsDataMax       map[string]float32
	emsDataMin       map[string]float32
	emsDataMutex     *sync.Mutex
	emsIsSendingData bool
	// Engine rules, shared with rbvoice
	rules      []EMSRule
	ruleColors map[string]string
	// Last alert time per rule and color, to not repeat the same alert within EMS_RULE_ALERT_INTERVAL
	ruleAlertTimes map[string]time.Time
	// Id of the latest alert per rule and color, to update it while the rule stays in that color
	ruleAlertIds map[string]int
	// Last EMS frame received, and the alert raised when the frames stop with a rule in alarm
	lastFrame   time.Time
	feedLost    bool
	feedAlertId int
}

const EMS_RULES_JSON_NAME = "rbvoice-aircraft-rules.json"
const EMS_RULE_ALERT_INTERVAL = 5 * time.Minute
const EMS_FEED_TIMEOUT = 5 * time.Second

// Engine Rules definition, same file used by rbvoice
type EMSRuleColor struct {
	Color string  `json:"color"`
	Min   float32 `json:"min"`
	Max   float32 `json:"max"`
}

type EMSRule struct {
	Name       string         `json:"name"`
	Algorithm  string         `json:"algorithm"`
	ProbeNames []string       `json:"probeNames"`
	Colors     []EMSRuleColor `json:"colors"`
	// Alert false keeps the rule for rbvoice answers only, for a rule that would repeat
	// the alert of another (an average next to the max of the same probes). Missing is true.
	Alert *bool `json:"alert,omitempty"`
	// Hysteresis: a rule leaves a colour for a less severe one only once the value is past
	// that colour's band by this much; a more severe colour is still taken at its edge.
	// Missing or 0 is no hysteresis, as for the engine rules (voice-alerts.md step 4).
	Hysteresis float32 `json:"hysteresis,omitempty"`
	// RepeatSeconds: the time before the same rule and colour may raise a new alert after
	// leaving it. Missing or 0 is EMS_RULE_ALERT_INTERVAL (voice-alerts.md step 4).
	RepeatSeconds float64 `json:"repeatSeconds,omitempty"`
}

// repeatInterval is the time before the rule raises a new alert of a colour it left:
// repeatSeconds, or EMS_RULE_ALERT_INTERVAL without it
func (rule EMSRule) repeatInterval() time.Duration {
	if rule.RepeatSeconds > 0 {
		return time.Duration(rule.RepeatSeconds * float64(time.Second))
	}
	return EMS_RULE_ALERT_INTERVAL
}

// ruleSeverity orders the colours, green the least severe
func ruleSeverity(color string) int {
	switch color {
	case "red":
		return 3
	case "yellow":
		return 2
	case "green":
		return 1
	}
	return 0
}

// ruleColorHeld is the colour of value for a rule that was old: ruleColor(), except that a
// move to a less severe colour waits until value is past every band of old by the rule's
// hysteresis. Without hysteresis it is ruleColor().
func ruleColorHeld(rule EMSRule, value float32, old string) string {
	color := ruleColor(rule, value)
	if rule.Hysteresis <= 0 || color == "" || ruleSeverity(color) >= ruleSeverity(old) {
		return color
	}
	for _, band := range rule.Colors {
		if band.Color == old && value >= band.Min-rule.Hysteresis && value <= band.Max+rule.Hysteresis {
			return old
		}
	}
	return color
}

// alertTypeFor is the event type the rule raises in color, yellow or red: the
// alertsMapping.json row with Id EVENT_TYPE_<rule name>_<COLOR> (EVENT_TYPE_ICINGCARB_RED)
// when the mapping has one, else the engine rule type. Renaming a rule changes its alert.
func (rule EMSRule) alertTypeFor(color string) int {
	if t := alertTypeByName("EVENT_TYPE_" + rule.Name + "_" + strings.ToUpper(color)); t >= 0 {
		return t
	}
	if color == "red" {
		return EVENT_TYPE_EMS_RULE_RED
	}
	return EVENT_TYPE_EMS_RULE_YELLOW
}

// raisesAlerts tells if the rule raises alerts: every rule does, unless "alert" is false.
func (rule EMSRule) raisesAlerts() bool {
	return rule.Alert == nil || *rule.Alert
}

type EMSRules struct {
	Rules []EMSRule `json:"rules"`
}

// Data Logger
type EMSDataLogger struct {
	Clock       time.Time
	SensorName  string
	SensorValue float32
}

var ems = EMSStratuxPlugin{}

func (emsInstance *EMSStratuxPlugin) InitFunc() bool {
	log.Println("Entered EMS init() ...")
	emsInstance.Name = "Unix Socket"
	log.Println("EMS Driver: ", emsInstance.Name)
	emsInstance.emsDataMutex = &sync.Mutex{}
	emsInstance.emsData = make(map[string]float32)
	emsInstance.emsReceived = make(map[string]bool)
	emsInstance.emsDataMin = make(map[string]float32)
	emsInstance.emsDataMax = make(map[string]float32)

	// Pre-fill with default values
	defaultEMSSensors := []string{"Egt1", "Egt2", "Egt3", "Egt4", "Cht1", "Cht2", "Cht3", "Cht4", "Fuel1", "Fuel2", "Fuel", "Oilpressure", "Oiltemperature", "BatteryVoltage", "AlternatorOut", "ManifoldPressure", "EngineRpm", "Fuelpressure", "Amps", "Fuelremaining", "OutsideTemperature"}
	for _, key := range defaultEMSSensors {
		emsInstance.emsData[strings.ToLower(key)] = 0
	}
	emsInstance.emsData["coolanttemperature"] = 0.0
	emsInstance.ruleColors = make(map[string]string)
	emsInstance.ruleAlertTimes = make(map[string]time.Time)
	emsInstance.ruleAlertIds = make(map[string]int)
	emsInstance.loadRules(STRATUX_WWW_DIR + "settings/" + EMS_RULES_JSON_NAME)
	emsInstance.emsIsSendingData = true
	go emsInstance.ListenerFunc()
	go emsInstance.calloutsLoop()
	return true
}

// makeRBEMSString is the $RBEMS sentence an RB-04 reads (rb-esp RB04_NMEA_Parser.c),
// fields in this order. The battery voltage is the last field, volts with one decimal,
// added with #139: an RB-04 from before it reads the first nine and ignores the rest.
func (emsInstance *EMSStratuxPlugin) makeRBEMSString() string {
	return emsInstance.makeEMSString("$RBEMS", rbemsKeys)
}

func (emsInstance *EMSStratuxPlugin) makeRBCYLString() string {
	return emsInstance.makeEMSString("$RBCYL", rbcylKeys)
}

// makeEMSString writes the keys as fields. A value nobody sent in the last EMS_FEED_TIMEOUT
// is an empty field: a 0, or the last value for ever, would look like a reading. Without any
// value it is "", so that the display shows its warning. Call it with emsDataMutex held.
//
// Requirement: RB-HLR-CMD-160
func (emsInstance *EMSStratuxPlugin) makeEMSString(name string, keys []string) string {
	msg, any := name, false
	for _, key := range keys {
		msg += ","
		at, received := emsInstance.emsReceivedAt[key]
		if !received || time.Since(at) >= EMS_FEED_TIMEOUT {
			continue
		}
		decimals := 0
		if key == "batteryvoltage" {
			decimals = 1
		}
		msg += strconv.FormatFloat(float64(emsInstance.emsData[key]), 'f', decimals, 32)
		any = true
	}
	if !any {
		return ""
	}
	return appendNmeaChecksum(msg) + "\r\n"
}

// rbemsKeys and rbcylKeys are the EMS keys of the $RBEMS and $RBCYL fields, in the order
// makeRBEMSString and makeRBCYLString write them: field n is keys[n-1].
var (
	rbemsKeys = []string{"enginerpm", "manifoldpressure", "oiltemperature", "oilpressure", "coolanttemperature",
		"outsidetemperature", "fuelpressure", "fuel1", "fuel2", "batteryvoltage"}
	rbcylKeys = []string{"cht1", "cht2", "cht3", "cht4", "egt1", "egt2", "egt3", "egt4"}
)

// parseRBEMS reads the fields of a checked $RBEMS (fields[0] == "RBEMS") into EMS keys.
// Nine data fields at least: the battery voltage, the tenth, came later (#139). An empty
// field is no reading and gives no key, as an RB-11 sends an open or missing probe
// (rb-remote-sensor docs/protocol.md). A field that is not a finite number rejects the
// whole sentence, and so does a sentence with no value at all.
func parseRBEMS(fields []string) (map[string]float32, bool) {
	return parseEMSFields(fields, "RBEMS", rbemsKeys, 9)
}

// parseRBCYL is parseRBEMS for $RBCYL: CHT 1-4 then EGT 1-4, all eight fields needed.
func parseRBCYL(fields []string) (map[string]float32, bool) {
	return parseEMSFields(fields, "RBCYL", rbcylKeys, 8)
}

func parseEMSFields(fields []string, name string, keys []string, minFields int) (map[string]float32, bool) {
	if len(fields) < minFields+1 || fields[0] != name {
		return nil, false
	}
	values := make(map[string]float32, len(keys))
	for i, key := range keys {
		if i+1 >= len(fields) {
			break
		}
		field := strings.TrimSpace(fields[i+1])
		if field == "" {
			continue
		}
		v, err := strconv.ParseFloat(field, 32)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, false
		}
		values[key] = float32(v)
	}
	return values, len(values) > 0
}

// postFrame takes one EMS frame, from POST /setEMS or from a $RBEMS / $RBCYL on the
// RB-SERIAL input (handleAttitudeSerialLine): every key counts as received, a change is
// logged, moves Min/Max and goes out on the EMS websocket, and every frame, changed or
// not, re-evaluates the rules and stamps the feed alive (validateRules).
func (emsInstance *EMSStratuxPlugin) postFrame(msg map[string]float32) {
	if emsInstance.emsDataMutex == nil {
		return // EMS not started
	}
	emsInstance.emsDataMutex.Lock()
	changed := false
	for key, ival := range msg {
		emsInstance.markReceived(key)
		prevValue, hasExistingValue := emsInstance.emsData[key]
		if hasExistingValue && prevValue == ival {
			continue
		}
		emsInstance.emsData[key] = ival
		changed = true
		logEMS(EMSDataLogger{time.Now(), key, ival}) // a change, a first reading, or the replay starts without it
		if !hasExistingValue {
			emsInstance.emsDataMax[key] = ival
			emsInstance.emsDataMin[key] = ival
			continue
		}
		if emsInstance.emsDataMax[key] < ival {
			emsInstance.emsDataMax[key] = ival
		}
		if emsInstance.emsDataMin[key] > ival {
			emsInstance.emsDataMin[key] = ival
		}
	}
	if changed && emsUpdate != nil {
		emsUpdate.SendJSON(emsInstance.emsData)
	}
	emsInstance.emsDataMutex.Unlock()
	// Every frame, changed or not: it is what says that a rule is still in the same color
	emsInstance.validateRules()
}

func (emsInstance *EMSStratuxPlugin) ListenerFunc() bool {
	time.Sleep(1 * time.Second)
	timerForTemperatures := 10
	for emsInstance.emsIsSendingData == true {
		emsInstance.emsDataMutex.Lock()
		nmeaRBEMS := emsInstance.makeRBEMSString()
		nmeaRBCYL := emsInstance.makeRBCYLString()
		emsInstance.emsDataMutex.Unlock()
		// 5 Hz: too much for a 9600 port, so full FLARM NMEA outputs only.
		// Expires with the 200 ms period, so a backlog never holds stale copies,
		// and priority 4 (like $RBATT/$RBAIR) lets throttling shed it before position and traffic.
		if nmeaRBEMS != "" {
			sendNetFLARMFull(nmeaRBEMS, 200*time.Millisecond, 4)
		}
		if timerForTemperatures < 1 {
			if nmeaRBCYL != "" {
				sendNetFLARMFull(nmeaRBCYL, time.Second, 0)
			}
			timerForTemperatures = 10
		}
		timerForTemperatures = timerForTemperatures - 1
		emsInstance.checkFeed()
		time.Sleep(200 * time.Millisecond)
	}
	return true
}

func (emsInstance *EMSStratuxPlugin) ShutdownFunc() bool {
	log.Println("Entered EMS shutdown() ...")
	return true
}

// loadRules reads the engine rules definition. A missing or invalid file disables the rules.
func (emsInstance *EMSStratuxPlugin) loadRules(path string) bool {
	raw, err := ioutil.ReadFile(path)
	if err != nil {
		log.Printf("EMS rules not loaded: %s\n", err.Error())
		return false
	}
	var parsed EMSRules
	if err := json.Unmarshal(raw, &parsed); err != nil {
		log.Printf("EMS rules not valid: %s\n", err.Error())
		return false
	}
	emsInstance.rules = parsed.Rules
	return true
}

// markReceived records that an EMS sender posted key. Call it with emsDataMutex held.
func (emsInstance *EMSStratuxPlugin) markReceived(key string) {
	if emsInstance.emsReceived == nil {
		emsInstance.emsReceived = make(map[string]bool)
	}
	emsInstance.emsReceived[key] = true
	if emsInstance.emsReceivedAt == nil {
		emsInstance.emsReceivedAt = make(map[string]time.Time)
	}
	emsInstance.emsReceivedAt[key] = time.Now()
}

// ruleValue applies the rule algorithm to the probes of data that a sender posted.
// ok is false when none of the probes has been received.
func ruleValue(rule EMSRule, data map[string]float32, received map[string]bool) (value float32, ok bool) {
	var values []float32
	for _, probe := range rule.ProbeNames {
		if v, found := data[probe]; found && received[probe] {
			values = append(values, v)
		}
	}
	if len(values) == 0 {
		return 0, false
	}
	var sum float32
	minimum, maximum := values[0], values[0]
	for _, v := range values {
		sum += v
		minimum = float32(math.Min(float64(minimum), float64(v)))
		maximum = float32(math.Max(float64(maximum), float64(v)))
	}
	average := sum / float32(len(values))
	switch rule.Algorithm {
	case "average":
		return average, true
	case "max":
		return maximum, true
	case "min":
		return minimum, true
	case "averageDiff":
		// Largest deviation of a probe from the average
		return float32(math.Max(float64(maximum-average), float64(average-minimum))), true
	}
	return 0, false
}

// ruleColor returns the band containing value, or "" when no band matches.
// Bands overlap on their bounds, so the most severe one wins.
func ruleColor(rule EMSRule, value float32) string {
	for _, color := range []string{"red", "yellow", "green"} {
		for _, band := range rule.Colors {
			if band.Color == color && value >= band.Min && value <= band.Max {
				return color
			}
		}
	}
	return ""
}

// validateRules evaluates every engine rule against the current EMS data, on every EMS frame.
// A rule entering yellow or red raises an alert, and while it stays in that color the alert is
// updated, which moves its end. Leaving the color closes the alert, and green raises nothing.
// A value outside every band neither confirms nor clears.
// A rule with "alert": false is left to rbvoice and skipped here.
// The same alert is not raised again within the rule's repeatSeconds (EMS_RULE_ALERT_INTERVAL
// without it): it is reopened with the same Id, nothing is sent to the display and the display
// decides if to replay the alarm from Active. A rule's hysteresis holds a colour, see ruleColorHeld().
// It takes emsDataMutex itself, do not call it with the mutex held. The alerts are pushed with the
// mutex held, so that an Id is stored before the next frame reads it. alerts never takes it.
func (emsInstance *EMSStratuxPlugin) validateRules() {
	emsInstance.emsDataMutex.Lock()
	defer emsInstance.emsDataMutex.Unlock()
	emsInstance.lastFrame = time.Now()
	emsInstance.evaluateRules(nil)
}

// evaluateRules is validateRules' body: every rule when only is nil, else only the rules
// reading one of the probes in only. Call it with emsDataMutex held.
func (emsInstance *EMSStratuxPlugin) evaluateRules(only map[string]bool) {
	for _, rule := range emsInstance.rules {
		if !rule.raisesAlerts() || (only != nil && !ruleReadsAny(rule, only)) {
			continue
		}
		value, ok := ruleValue(rule, emsInstance.emsData, emsInstance.emsReceived)
		if !ok {
			continue
		}
		old := emsInstance.ruleColors[rule.Name]
		color := ruleColorHeld(rule, value, old)
		if color == "" {
			continue
		}
		emsInstance.ruleColors[rule.Name] = color
		// The old color first: a rule never shows two active alerts
		if color != old && (old == "yellow" || old == "red") {
			alerts.pushEvent(Alert{Id: emsInstance.ruleAlertIds["ems-"+rule.Name+"-"+old], Active: false})
		}
		if color == "green" {
			continue
		}
		ident := "ems-" + rule.Name + "-" + color
		if color != old && time.Since(emsInstance.ruleAlertTimes[ident]) >= rule.repeatInterval() {
			emsInstance.ruleAlertTimes[ident] = time.Now()
			alertType := rule.alertTypeFor(color)
			emsInstance.ruleAlertIds[ident] = alerts.pushEventByIdent(ident, Alert{Type: alertType, Title: fmt.Sprintf("%s %s %.0f", rule.Name, color, value), Timestamp: time.Now(), Active: true})
		} else {
			alerts.pushEvent(Alert{Id: emsInstance.ruleAlertIds[ident], Active: true})
		}
	}
}

// checkFeed raises one alert when the EMS frames stop with a rule in alarm, and closes it when they
// return. Silence does not clear an alarm: it stays active with its end at the last frame, and this
// alert is how the pilot tells that from an alarm that has gone.
// It stays quiet before the first frame, so an aircraft without EMS never sees it.
func (emsInstance *EMSStratuxPlugin) checkFeed() {
	emsInstance.emsDataMutex.Lock()
	defer emsInstance.emsDataMutex.Unlock()
	silent := !emsInstance.lastFrame.IsZero() && time.Since(emsInstance.lastFrame) >= EMS_FEED_TIMEOUT
	if silent && emsInstance.feedLost {
		alerts.pushEvent(Alert{Id: emsInstance.feedAlertId, Active: true})
	} else if silent && emsInstance.ruleInAlarm() {
		emsInstance.feedLost = true
		emsInstance.feedAlertId = alerts.pushEventByIdent("ems-feed", Alert{Title: "EMS data lost", Timestamp: time.Now(), Active: true})
	} else if !silent && emsInstance.feedLost {
		emsInstance.feedLost = false
		alerts.pushEvent(Alert{Id: emsInstance.feedAlertId, Active: false})
	}
}

// ruleInAlarm tells if any rule is yellow or red, the callout rules left out: a bank angle
// says nothing of the engine data. Call it with emsDataMutex held.
func (emsInstance *EMSStratuxPlugin) ruleInAlarm() bool {
	callout := make(map[string]bool)
	for _, rule := range emsInstance.rules {
		callout[rule.Name] = ruleReadsOnlyCallouts(rule)
	}
	for name, color := range emsInstance.ruleColors {
		if (color == "yellow" || color == "red") && !callout[name] {
			return true
		}
	}
	return false
}

// ruleReadsAny tells if the rule reads one of probes.
func ruleReadsAny(rule EMSRule, probes map[string]bool) bool {
	for _, p := range rule.ProbeNames {
		if probes[p] {
			return true
		}
	}
	return false
}

// Probes the daemon publishes itself, from its own I2C sensors (main/airquality.go) and
// the icing loop (main/icing.go), next to the ones the EMS senders post to /setEMS, so that
// rbvoice-aircraft-rules.json, rbvoice (GET /getEMS) and the flight log treat them alike.
const (
	PROBE_AIRQUALITY_AQI  = "airquality_aqi"
	PROBE_AIRQUALITY_ECO2 = "airquality_eco2"
	PROBE_AIRQUALITY_TVOC = "airquality_tvoc"
	PROBE_DEW_POINT       = "dew_point"
	PROBE_OUTSIDE_HUM     = "outside_humidity"
	PROBE_ICING_CARB      = "icing_carb"
	PROBE_ICING_AIRFRAME  = "icing_airframe"
)

// senderValue is the reading of a probe that an EMS sender posts to /setEMS, ok only if
// a sender posted it and the feed is alive: a probe sent on change only says nothing of
// its own age, and the EMS pre-fills 0 for keys nobody sent.
func (emsInstance *EMSStratuxPlugin) senderValue(key string) (value float32, ok bool) {
	if emsInstance.emsDataMutex == nil {
		return 0, false // EMS not started
	}
	emsInstance.emsDataMutex.Lock()
	defer emsInstance.emsDataMutex.Unlock()
	value, ok = emsInstance.emsData[key]
	ok = ok && emsInstance.emsReceived[key] &&
		!emsInstance.lastFrame.IsZero() && time.Since(emsInstance.lastFrame) < EMS_FEED_TIMEOUT
	return value, ok
}

// publishInternal stores readings of the daemon's own sensors as EMS probes, as /setEMS
// does for a sender (logged on change, Min/Max, the EMS websocket), and evaluates the rules
// that read them. It does not stamp lastFrame: these probes say nothing about the EMS
// senders, and the engine rules are not re-confirmed by them.
func (emsInstance *EMSStratuxPlugin) publishInternal(values map[string]float32) {
	if emsInstance.emsDataMutex == nil {
		return // EMS not started
	}
	emsInstance.emsDataMutex.Lock()
	defer emsInstance.emsDataMutex.Unlock()
	changed := false
	only := make(map[string]bool, len(values))
	for key, v := range values {
		only[key] = true
		prev, had := emsInstance.emsData[key]
		wasReceived := emsInstance.emsReceived[key]
		emsInstance.markReceived(key)
		if had && wasReceived && prev == v {
			continue
		}
		emsInstance.emsData[key] = v
		changed = true
		if emsProbeLogged(key) {
			logEMS(EMSDataLogger{time.Now(), key, v})
		}
		if !had || !wasReceived || emsInstance.emsDataMax[key] < v {
			emsInstance.emsDataMax[key] = v
		}
		if !had || !wasReceived || emsInstance.emsDataMin[key] > v {
			emsInstance.emsDataMin[key] = v
		}
	}
	if changed && emsUpdate != nil {
		emsUpdate.SendJSON(emsInstance.emsData)
	}
	emsInstance.evaluateRules(only)
}

// withdrawInternal takes probes of the daemon's own sensors out of the EMS data: the sensor
// is gone, warming up or invalid. Unlike an engine rule left in alarm by a silent sender,
// a rule that has nothing left to read closes its alert: a missing cabin sensor is not
// cabin air in alarm, and "EMS data lost" is not raised for it.
func (emsInstance *EMSStratuxPlugin) withdrawInternal(keys ...string) {
	if emsInstance.emsDataMutex == nil {
		return
	}
	emsInstance.emsDataMutex.Lock()
	defer emsInstance.emsDataMutex.Unlock()
	gone := make(map[string]bool, len(keys))
	changed := false
	for _, key := range keys {
		gone[key] = true
		if _, had := emsInstance.emsData[key]; had {
			delete(emsInstance.emsData, key)
			changed = true
		}
		delete(emsInstance.emsReceived, key)
	}
	for _, rule := range emsInstance.rules {
		if !ruleReadsAny(rule, gone) {
			continue
		}
		if _, ok := ruleValue(rule, emsInstance.emsData, emsInstance.emsReceived); ok {
			continue // another of its probes still reads
		}
		old := emsInstance.ruleColors[rule.Name]
		delete(emsInstance.ruleColors, rule.Name)
		if old == "yellow" || old == "red" {
			alerts.pushEvent(Alert{Id: emsInstance.ruleAlertIds["ems-"+rule.Name+"-"+old], Active: false})
		}
	}
	if changed && emsUpdate != nil {
		emsUpdate.SendJSON(emsInstance.emsData)
	}
}
