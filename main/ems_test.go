/*
	ems_test.go: unit tests for the engine rules evaluated on every EMS update
	(main/ems.go): the rule algorithms, the color bands, the alert raised when a rule
	changes color, how that alert follows the condition, and the alert raised when
	the EMS frames stop.
*/

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func testRule(algorithm string, probes ...string) EMSRule {
	return EMSRule{Name: "T", Algorithm: algorithm, ProbeNames: probes, Colors: []EMSRuleColor{
		{"green", 500, 699}, {"yellow", 700, 749}, {"red", 749, 9999},
	}}
}

func TestRuleAlgorithms(t *testing.T) {
	data := map[string]float32{"a": 600, "b": 700, "c": 800}
	received := map[string]bool{"a": true, "b": true, "c": true}
	for algorithm, want := range map[string]float32{"average": 700, "max": 800, "min": 600, "averageDiff": 100} {
		if got, ok := ruleValue(testRule(algorithm, "a", "b", "c"), data, received); !ok || got != want {
			t.Errorf("%s = %v (%v), want %v", algorithm, got, ok, want)
		}
	}
	if got, ok := ruleValue(testRule("average", "a", "x"), data, received); !ok || got != 600 {
		t.Errorf("a missing probe must be skipped, got %v (%v)", got, ok)
	}
	if _, ok := ruleValue(testRule("average", "x"), data, received); ok {
		t.Error("a rule with no received probe must be skipped")
	}
}

// emsData starts with a zero for every known sensor. A probe no sender has posted yet must
// not count as 0: with the engine already running when the daemon starts, the EGT that
// reports last turned the spread red (flight logs of 2026-11-14 and 2026-11-20).
func TestAPreFilledZeroIsNotAReading(t *testing.T) {
	data := map[string]float32{"a": 600, "b": 640, "c": 0}
	received := map[string]bool{"a": true, "b": true}
	if got, ok := ruleValue(testRule("averageDiff", "a", "b", "c"), data, received); !ok || got != 20 {
		t.Errorf("averageDiff = %v (%v), want 20 from a and b only", got, ok)
	}
	if _, ok := ruleValue(testRule("max", "c"), data, received); ok {
		t.Error("a rule whose only probe was never posted must be skipped")
	}
}

// Only a POST to /setEMS makes a probe count for the rules.
func TestAPostedProbeCountsForTheRules(t *testing.T) {
	withEMS(t)
	ems.emsData["c"] = 0
	ems.rules = []EMSRule{testRule("averageDiff", "a", "c")}
	ems.rules[0].Colors = []EMSRuleColor{{"green", 0, 50}, {"red", 50, 9999}}
	emsFrame()
	if got := queued(); len(got) != 0 {
		t.Fatalf("the pre-filled zero of c raised %v", got)
	}
	postEMS(t, `{"c":0}`)
	if got := queued(); len(got) != 1 || got[0].Type != EVENT_TYPE_EMS_RULE_RED {
		t.Errorf("c posted at 0 against a at 600, want one red alert: %+v", got)
	}
}

// A rule with "alert": false raises nothing: it only answers rbvoice, next to the max rule
// that already alerts on the same probes.
func TestARuleWithAlertFalseRaisesNothing(t *testing.T) {
	withEMS(t)
	off := false
	ems.rules[0].Alert = &off
	emsFrame(800)
	if got := queued(); len(got) != 0 {
		t.Errorf("a rule with alert false raised %v", got)
	}
	if ems.ruleInAlarm() {
		t.Error("a rule with alert false counts as in alarm")
	}
}

func TestRuleColorBands(t *testing.T) {
	rule := testRule("max", "a")
	for value, want := range map[float32]string{499: "", 500: "green", 710: "yellow", 749: "red", 800: "red", 20000: ""} {
		if got := ruleColor(rule, value); got != want {
			t.Errorf("value %v is %q, want %q", value, got, want)
		}
	}
}

func TestARuleColorChangeRaisesAnAlertOnce(t *testing.T) {
	withAlerts(t)
	saved := ems
	t.Cleanup(func() { ems = saved })
	ems = EMSStratuxPlugin{
		emsDataMutex:   &sync.Mutex{},
		emsData:        map[string]float32{"a": 600},
		emsReceived:    map[string]bool{"a": true},
		ruleColors:     map[string]string{},
		ruleAlertTimes: map[string]time.Time{},
		ruleAlertIds:   map[string]int{},
		rules:          []EMSRule{testRule("max", "a")},
	}
	step := func(value float32, wantAlerts int, wantType int) {
		t.Helper()
		ems.emsData["a"] = value
		ems.validateRules()
		got := queued()
		if len(got) != wantAlerts {
			t.Fatalf("value %v: %d alerts, want %d", value, len(got), wantAlerts)
		}
		if wantType >= 0 && got[len(got)-1].Type != wantType {
			t.Errorf("value %v: alert type %d, want %d", value, got[len(got)-1].Type, wantType)
		}
	}
	step(600, 0, -1)
	step(720, 1, EVENT_TYPE_EMS_RULE_YELLOW)
	step(730, 1, -1)
	step(800, 2, EVENT_TYPE_EMS_RULE_RED)
	step(600, 2, -1)
	// Yellow again within 5 minutes is not announced again
	step(720, 2, -1)
	step(600, 2, -1)
	ems.ruleAlertTimes["ems-T-yellow"] = time.Now().Add(-EMS_RULE_ALERT_INTERVAL)
	step(720, 3, EVENT_TYPE_EMS_RULE_YELLOW)
}

// withEMS gives the test the EMS function with rule T on probe a and rule U on probe b,
// both green, the alert function ready behind it, and puts the shared state back.
func withEMS(t *testing.T) {
	withAlerts(t)
	saved := ems
	t.Cleanup(func() { ems = saved })
	other := testRule("max", "b")
	other.Name = "U"
	ems = EMSStratuxPlugin{
		emsDataMutex:   &sync.Mutex{},
		emsData:        map[string]float32{"a": 600, "b": 600},
		emsReceived:    map[string]bool{"a": true, "b": true},
		emsDataMin:     map[string]float32{},
		emsDataMax:     map[string]float32{},
		ruleColors:     map[string]string{},
		ruleAlertTimes: map[string]time.Time{},
		ruleAlertIds:   map[string]int{},
		rules:          []EMSRule{testRule("max", "a"), other},
	}
	emsFrame()
}

// emsFrame is one EMS frame carrying the given value of probe a, or no change.
func emsFrame(value ...float32) {
	if len(value) > 0 {
		ems.emsData["a"] = value[0]
	}
	ems.validateRules()
}

// A rule still in the same color moves the end of its alert, under the same identifier
// and with no new alert: nothing on the list and nothing on the socket, so no sound. An
// alert of another rule stays as it is.
// Covers: RB-HLR-ALR-280, RB-HLR-ALR-290
func TestARuleStayingInItsColorMovesTheEndOfItsAlert(t *testing.T) {
	withEMS(t)
	ems.emsData["b"] = 720
	emsFrame(720)
	ems.emsData["b"] = 600
	emsFrame()
	first := queued()
	if len(first) != 2 {
		t.Fatalf("%d alerts, want one per rule", len(first))
	}
	sent(t)

	time.Sleep(20 * time.Millisecond)
	emsFrame(730)

	got := queued()
	if len(got) != 2 {
		t.Fatalf("the rule staying yellow changed the list to %d alerts", len(got))
	}
	if got[0].Id != first[0].Id || !got[0].TimestampEnd.After(first[0].TimestampEnd) {
		t.Errorf("end did not move: was %+v, is %+v", first[0], got[0])
	}
	if !got[0].Active || got[0].ActiveSeconds < 0.015 {
		t.Errorf("active state: %+v", got[0])
	}
	if got[1] != first[1] {
		t.Errorf("the alert of the other rule changed: was %+v, is %+v", first[1], got[1])
	}
	if msgs := sent(t); len(msgs) != 0 {
		t.Errorf("the display was told again: %v", msgs)
	}
}

// Leaving the color closes the alert at once, and yellow to red leaves one active alert.
// Covers: RB-HLR-ALR-300
func TestLeavingAColorClosesItsAlert(t *testing.T) {
	withEMS(t)
	emsFrame(720)
	if got := queued(); len(got) != 1 || !got[0].Active {
		t.Fatalf("after yellow: %v", got)
	}
	emsFrame(800)
	got := queued()
	if len(got) != 2 || got[0].Active || !got[1].Active || got[1].Type != EVENT_TYPE_EMS_RULE_RED {
		t.Fatalf("after red, want yellow closed and red active: %+v", got)
	}
	emsFrame(600)
	for _, a := range queued() {
		if a.Active {
			t.Errorf("active after green: %+v", a)
		}
	}
}

// Back in the color within the interval is the same alert: same identifier, active
// again, nothing raised or sent, and the display decides if to replay the alarm. The
// span counts the gap and the time in the condition does not. After the interval it is
// a new alert.
// Covers: RB-HLR-ALR-280, RB-HLR-ALR-300
func TestAColorComingBackReopensItsAlert(t *testing.T) {
	withEMS(t)
	emsFrame(720)
	time.Sleep(5 * time.Millisecond)
	emsFrame(725)
	emsFrame(600)
	raised := queued()[0]
	sent(t)

	const gap = 60 * time.Millisecond
	time.Sleep(gap)
	emsFrame(720)
	time.Sleep(5 * time.Millisecond)
	emsFrame(725)

	got := queued()
	if len(got) != 1 {
		t.Fatalf("%d alerts, want the same one reopened", len(got))
	}
	a := got[0]
	if a.Id != raised.Id || !a.Active {
		t.Errorf("not reopened: was %+v, is %+v", raised, a)
	}
	span := a.TimestampEnd.Sub(a.Timestamp)
	if span < gap {
		t.Errorf("span %v does not count the gap of %v", span, gap)
	}
	if inCondition := time.Duration(a.ActiveSeconds * float64(time.Second)); inCondition >= span-gap/2 {
		t.Errorf("time in the condition %v counts the gap, span %v", inCondition, span)
	}
	if msgs := sent(t); len(msgs) != 0 {
		t.Errorf("the display was told again: %v", msgs)
	}

	emsFrame(600)
	ems.ruleAlertTimes["ems-T-yellow"] = time.Now().Add(-EMS_RULE_ALERT_INTERVAL)
	emsFrame(720)
	got = queued()
	if len(got) != 2 || got[1].Id == a.Id || got[0].Active || !got[1].Active {
		t.Errorf("after the interval, want the old alert closed and a new one active: %+v", got)
	}
}

// A value outside every band says nothing about the condition.
// Covers: RB-HLR-ALR-300
func TestAValueOutsideEveryBandNeitherConfirmsNorClears(t *testing.T) {
	withEMS(t)
	emsFrame(720)
	before := queued()[0]
	time.Sleep(5 * time.Millisecond)
	emsFrame(20000)
	if after := queued()[0]; after != before {
		t.Errorf("was %+v, is %+v", before, after)
	}
}

// bankRule is a rule shaped like the BANK callout of voice-alerts.md: green to 45, yellow
// 45 to 60, red from 60, with a hysteresis of 5 and a repeat of 30 s
func bankRule() EMSRule {
	return EMSRule{Name: "T", Algorithm: "max", ProbeNames: []string{"a"}, Colors: []EMSRuleColor{
		{"green", 0, 45}, {"yellow", 45, 60}, {"red", 60, 181},
	}, Hysteresis: 5, RepeatSeconds: 30}
}

// With a hysteresis, a value back inside a less severe band keeps the colour until it is
// past the edge by the hysteresis: 45 to 44 stays yellow, 39 closes. A more severe colour
// is taken at its edge. Without it the colour follows the bands, as for the engine rules.
// voice-alerts.md step 4, rank 2 C3
func TestARuleHysteresisHoldsTheColourNearTheEdge(t *testing.T) {
	withEMS(t)
	ems.rules = []EMSRule{bankRule()}
	want := func(value float32, color string, alerts int, active bool) {
		t.Helper()
		emsFrame(value)
		got := queued()
		if ems.ruleColors["T"] != color || len(got) != alerts || got[len(got)-1].Active != active {
			t.Fatalf("value %v: colour %q, alerts %+v; want %q, %d alerts, last active %v", value, ems.ruleColors["T"], got, color, alerts, active)
		}
	}
	emsFrame(30)
	want(45, "yellow", 1, true)
	want(44, "yellow", 1, true)
	want(40, "yellow", 1, true)
	want(39, "green", 1, false)
	// Into red at its edge, out of it only below 55
	ems.ruleAlertTimes = map[string]time.Time{}
	want(60, "red", 2, true)
	want(56, "red", 2, true)
	want(54, "yellow", 3, true)

	// No hysteresis: the edge decides both ways
	noHysteresis := bankRule()
	noHysteresis.Hysteresis = 0
	for _, c := range []struct {
		rule      EMSRule
		value     float32
		old, want string
	}{
		{noHysteresis, 44, "yellow", "green"}, {noHysteresis, 59, "red", "yellow"}, {noHysteresis, 60, "yellow", "red"},
		{testRule("max", "a"), 698, "yellow", "green"}, {testRule("max", "a"), 700, "red", "yellow"},
		{testRule("max", "a"), 749, "yellow", "red"},
	} {
		if got := ruleColorHeld(c.rule, c.value, c.old); got != c.want {
			t.Errorf("no hysteresis, %v from %s: %q, want %q", c.value, c.old, got, c.want)
		}
	}
}

// repeatSeconds replaces the 5 minutes before the same rule and colour raises a new
// alert; a rule without it keeps the 5 minutes. voice-alerts.md step 4, rank 2 C3
func TestARuleRepeatSecondsReplacesTheFiveMinutes(t *testing.T) {
	if got := testRule("max", "a").repeatInterval(); got != 5*time.Minute {
		t.Errorf("a rule without repeatSeconds waits %v, want 5 minutes", got)
	}
	if got := bankRule().repeatInterval(); got != 30*time.Second {
		t.Errorf("repeatSeconds 30 waits %v, want 30 s", got)
	}
	withEMS(t)
	ems.rules = []EMSRule{bankRule()}
	emsFrame(30)
	emsFrame(50)
	emsFrame(30)
	// Back in yellow within 30 s: the same alert reopened
	emsFrame(50)
	if got := queued(); len(got) != 1 || !got[0].Active {
		t.Fatalf("back in yellow within 30 s: %+v, want the alert reopened", got)
	}
	emsFrame(30)
	// 30 s later, a new alert: with the engine rules' 5 minutes it would still be reopened
	ems.ruleAlertTimes["ems-T-yellow"] = time.Now().Add(-30 * time.Second)
	emsFrame(50)
	if got := queued(); len(got) != 2 || got[0].Active || !got[1].Active {
		t.Fatalf("back in yellow after 30 s: %+v, want a new alert", got)
	}
}

// postEMS is one POST /setEMS, through the real handler.
func postEMS(t *testing.T, body string) {
	t.Helper()
	w := httptest.NewRecorder()
	handleEMSSetRequest(w, httptest.NewRequest(http.MethodPost, "/setEMS", strings.NewReader(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("POST /setEMS %s: %d", body, w.Code)
	}
}

// A steady reading is still a reading: a frame that changes nothing confirms the rule.
// Covers: RB-HLR-ALR-290
func TestAFrameWithNoChangeStillMovesTheEnd(t *testing.T) {
	withEMS(t)
	postEMS(t, `{"a":720}`)
	before := queued()[0]
	time.Sleep(5 * time.Millisecond)
	postEMS(t, `{"a":720}`)
	got := queued()
	if len(got) != 1 || !got[0].TimestampEnd.After(before.TimestampEnd) {
		t.Errorf("was %+v, is %+v", before, got)
	}
}

// When the frames stop with a rule in alarm the alarm is not cleared: it stays active
// with its end at the last frame. One alert says the data is lost, and closes when the
// frames return.
// Covers: RB-HLR-ALR-300, RB-HLR-ALR-320
func TestEMSDataLostDuringAnAlarm(t *testing.T) {
	withEMS(t)
	emsFrame(720)
	alarm := queued()[0]
	sent(t)

	ems.lastFrame = time.Now().Add(-EMS_FEED_TIMEOUT)
	ems.checkFeed()
	time.Sleep(5 * time.Millisecond)
	ems.checkFeed()

	got := queued()
	if len(got) != 2 {
		t.Fatalf("%d alerts, want the alarm and one for the data lost", len(got))
	}
	if got[0] != alarm {
		t.Errorf("silence changed the alarm: was %+v, is %+v", alarm, got[0])
	}
	lost := got[1]
	if lost.Type != EVENT_TYPE_EMS_GENERIC_FAILURE || lost.Title != "EMS data lost" || !lost.Active {
		t.Errorf("the data lost alert: %+v", lost)
	}
	if !lost.TimestampEnd.After(lost.Timestamp) {
		t.Errorf("the data lost alert does not follow the silence: %+v", lost)
	}
	if msgs := sent(t); len(msgs) != 1 {
		t.Errorf("sent %d frames, want the data lost once", len(msgs))
	}

	emsFrame(720)
	ems.checkFeed()
	got = queued()
	if got[1].Active {
		t.Errorf("the data lost alert stayed active with the frames back: %+v", got[1])
	}
	if !got[0].Active || !got[0].TimestampEnd.After(alarm.TimestampEnd) {
		t.Errorf("the alarm did not resume: %+v", got[0])
	}
}

// There is nothing to report when no EMS ever spoke, or when every rule is green.
// Covers: RB-HLR-ALR-320
func TestEMSDataLostIsQuietWithNoAlarm(t *testing.T) {
	withEMS(t)
	ems.lastFrame = time.Time{}
	ems.ruleColors["T"] = "yellow"
	ems.checkFeed()
	if got := queued(); len(got) != 0 {
		t.Errorf("before the first frame: %v", got)
	}

	ems.ruleColors["T"] = "green"
	ems.lastFrame = time.Now().Add(-EMS_FEED_TIMEOUT)
	ems.checkFeed()
	if got := queued(); len(got) != 0 {
		t.Errorf("with every rule green: %v", got)
	}
}

// The $RBEMS field order is what an RB-04 parses (rb-esp RB04_NMEA_Parser.c): the
// battery voltage goes last, with one decimal, so an RB-04 that reads nine fields still
// finds every field where it expects it (#139).
func TestRBEMSFieldOrder(t *testing.T) {
	withEMS(t)
	ems.postFrame(map[string]float32{
		"enginerpm": 2450, "manifoldpressure": 28, "oiltemperature": 85, "oilpressure": 62,
		"coolanttemperature": 90, "outsidetemperature": -15, "fuelpressure": 3,
		"fuel1": 45, "fuel2": 44, "batteryvoltage": 12.64,
	})
	got := ems.makeRBEMSString()
	want := appendNmeaChecksum("$RBEMS,2450,28,85,62,90,-15,3,45,44,12.6") + "\r\n"
	if got != want {
		t.Errorf("makeRBEMSString() = %q, want %q", got, want)
	}
}

// $RBEMS and $RBCYL read back into the EMS keys they were written from, field by field:
// RB-01's own sentences give every key, at the precision they carry.
func TestRBEMSAndRBCYLRoundTrip(t *testing.T) {
	withEMS(t)
	ems.postFrame(map[string]float32{
		"enginerpm": 2450, "manifoldpressure": 28, "oiltemperature": 85, "oilpressure": 62,
		"coolanttemperature": 90, "outsidetemperature": -15, "fuelpressure": 3,
		"fuel1": 45, "fuel2": 44, "batteryvoltage": 12.6,
		"cht1": 145, "cht2": 134, "cht3": 0, "cht4": 137, "egt1": 538, "egt2": 549, "egt3": 546, "egt4": 0,
	})
	for _, c := range []struct {
		line  string
		parse func([]string) (map[string]float32, bool)
		keys  []string
	}{{ems.makeRBEMSString(), parseRBEMS, rbemsKeys}, {ems.makeRBCYLString(), parseRBCYL, rbcylKeys}} {
		body, ok := validateNMEAChecksum(strings.TrimSpace(c.line))
		if !ok {
			t.Fatalf("%q: bad checksum", c.line)
		}
		got, ok := c.parse(strings.Split(body, ","))
		if !ok || len(got) != len(c.keys) {
			t.Fatalf("%q: %v (%v), want all %d keys", c.line, got, ok, len(c.keys))
		}
		for _, key := range c.keys {
			if got[key] != ems.emsData[key] {
				t.Errorf("%q: %s = %v, want %v", c.line, key, got[key], ems.emsData[key])
			}
		}
	}
}

// A value nobody sent, or not in the last 5 s, is an empty field with the others in their
// place; a true 0 is a 0. What is left reads back into the same keys.
// Covers: RB-HLR-CMD-160
func TestRBEMSMissingValuesAreEmpty(t *testing.T) {
	withEMS(t)
	line := func(body string) string { return appendNmeaChecksum(body) + "\r\n" }
	check := func(when, rbems, rbcyl string) {
		t.Helper()
		if got := ems.makeRBEMSString(); got != rbems {
			t.Errorf("%s: %q, want %q", when, got, rbems)
		}
		if got := ems.makeRBCYLString(); got != rbcyl {
			t.Errorf("%s: %q, want %q", when, got, rbcyl)
		}
	}
	old := func(key string, age time.Duration) { ems.emsReceivedAt[key] = time.Now().Add(-age) }

	for _, key := range append(append([]string{}, rbemsKeys...), rbcylKeys...) {
		ems.emsData[key] = 0 // as InitFunc does
	}
	check("nothing sent", "", "")

	ems.postFrame(map[string]float32{"enginerpm": 0, "outsidetemperature": 0, "batteryvoltage": 0, "cht2": 134, "egt4": 0})
	rbems, rbcyl := line("$RBEMS,0,,,,,0,,,,0.0"), line("$RBCYL,,134,,,,,,0")
	check("some sent", rbems, rbcyl)
	body, _ := validateNMEAChecksum(strings.TrimSpace(ems.makeRBEMSString()))
	if got, ok := parseRBEMS(strings.Split(body, ",")); !ok || len(got) != 3 {
		t.Errorf("%q reads back as %v (%v), want the 3 keys sent", body, got, ok)
	}

	old("enginerpm", 4*time.Second)
	old("cht2", 4*time.Second)
	check("4 s old", rbems, rbcyl)
	old("enginerpm", 6*time.Second)
	old("cht2", 6*time.Second)
	check("6 s old", line("$RBEMS,,,,,,0,,,,0.0"), line("$RBCYL,,,,,,,,0"))

	ems.postFrame(map[string]float32{"enginerpm": 0, "cht2": 134}) // unchanged, and it counts
	check("sent again with the same value", rbems, rbcyl)

	for _, key := range []string{"enginerpm", "outsidetemperature", "batteryvoltage", "cht2", "egt4"} {
		old(key, 6*time.Second)
	}
	check("all old", "", "")
}

// An empty field is no reading: an RB-11 EMS node leaves an open or missing probe empty
// and sends only the OAT in $RBEMS. The battery voltage, the tenth $RBEMS field, may be
// missing. Too few fields, a field that is not a finite number, or nothing to read
// rejects the sentence.
func TestParseRBEMSAndRBCYL(t *testing.T) {
	split := func(body string) []string { return strings.Split(body, ",") }
	if got, ok := parseRBEMS(split("RBEMS,,,,,,-3,,,,")); !ok || len(got) != 1 || got["outsidetemperature"] != -3 {
		t.Errorf("RB-11 OAT only: %v (%v), want outsidetemperature -3 alone", got, ok)
	}
	if got, ok := parseRBCYL(split("RBCYL,145,,138,140,612,,640,655")); !ok || len(got) != 6 ||
		got["cht1"] != 145 || got["egt4"] != 655 {
		t.Errorf("RB-11 cylinders with two open probes: %v (%v)", got, ok)
	} else if _, has := got["cht2"]; has {
		t.Errorf("an empty field gave cht2 = %v", got["cht2"])
	}
	if got, ok := parseRBEMS(split("RBEMS,2450,28,85,62,90,-15,3,45,44")); !ok || len(got) != 9 {
		t.Errorf("nine fields, no battery: %v (%v), want nine keys", got, ok)
	} else if _, has := got["batteryvoltage"]; has {
		t.Errorf("battery from a nine-field sentence: %v", got["batteryvoltage"])
	}
	for _, body := range []string{
		"RBEMS,2450,28,85,62,90,-15,3,45", // eight fields
		"RBCYL,145,134,0,137,538,549,546", // seven
		"RBEMS,,,,,,,,,,",                 // nothing to read
		"RBCYL,,,,,,,,",
		"RBEMS,,,,,,x,,,,",
		"RBEMS,,,,,,NaN,,,,",
		"RBCYL,145,134,Inf,137,538,549,546,0",
		"RBCYL,145,134,1e40,137,538,549,546,0", // past float32
		"RBATT,145,134,0,137,538,549,546,0,1",
	} {
		_, okE := parseRBEMS(split(body))
		_, okC := parseRBCYL(split(body))
		if okE || okC {
			t.Errorf("%q accepted", body)
		}
	}
}

// A $RBEMS or $RBCYL on the RB-SERIAL input is an EMS frame as POST /setEMS is: the keys it
// carries become received readings, the others stay as they were, the feed counts as alive,
// and the rules read them. A sentence with a bad checksum is dropped.
func TestSerialEMSFeedsTheEMSData(t *testing.T) {
	withEMS(t)
	ems.rules = []EMSRule{testRule("max", "egt1", "egt2", "egt3", "egt4")}
	ems.emsData["cht2"] = 0
	ems.lastFrame = time.Time{}
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	cyl := appendNmeaChecksum("$RBCYL,145,,138,140,612,,640,655")
	handleAttitudeSerialLine(strings.Replace(cyl, "612", "613", 1), now) // checksum no longer matches
	if ems.emsReceived["egt1"] || !ems.lastFrame.IsZero() {
		t.Fatalf("a bad checksum was taken: egt1 received %v, lastFrame %v", ems.emsReceived["egt1"], ems.lastFrame)
	}

	handleAttitudeSerialLine("I (1234) rb11: tick"+cyl+"\r\n", now) // ESP log text in front
	if v, ok := ems.senderValue("egt4"); !ok || v != 655 {
		t.Errorf("egt4 = %v (%v), want a live 655", v, ok)
	}
	if ems.emsReceived["cht2"] || ems.emsData["cht2"] != 0 {
		t.Errorf("an empty field touched cht2: %v, received %v", ems.emsData["cht2"], ems.emsReceived["cht2"])
	}
	if ems.emsDataMax["egt1"] != 612 || ems.emsDataMin["egt1"] != 612 {
		t.Errorf("egt1 min/max %v/%v, want 612/612", ems.emsDataMin["egt1"], ems.emsDataMax["egt1"])
	}
	if ems.ruleColors["T"] != "green" {
		t.Errorf("rule on the EGTs: %q, want green from 655", ems.ruleColors["T"])
	}

	handleAttitudeSerialLine(appendNmeaChecksum("$RBEMS,,,,,,-3,,,,")+appendNmeaChecksum("$RBCYL,145,,138,140,612,,640,760"), now)
	if v, ok := ems.senderValue("outsidetemperature"); !ok || v != -3 {
		t.Errorf("OAT = %v (%v), want a live -3", v, ok)
	}
	if ems.ruleColors["T"] != "red" || len(queued()) != 1 {
		t.Errorf("EGT4 760: rule %q, %d alerts; want red and one alert", ems.ruleColors["T"], len(queued()))
	}
	if ems.emsData["a"] != 600 || ems.emsData["egt1"] != 612 {
		t.Errorf("keys not in the sentence changed: a %v, egt1 %v", ems.emsData["a"], ems.emsData["egt1"])
	}
}
