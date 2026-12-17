/*
	callouts_test.go: the callout probes of main/callouts.go (docs/tech-debt/voice-alerts.md
	step 4) and the BANK, OVERSPEED, LOWSPEED and ALTSEL rules that raise their alerts.
	The rules live in rbvoice; CI fetches them from rbvoice main, so the tests carry their
	own copy, with the placeholder limits of the plan, and load the committed alert mapping.
*/

package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// calloutRules are the four rules of voice-alerts.md step 4, placeholder limits.
func calloutRules() []EMSRule {
	return []EMSRule{
		{Name: "BANK", Algorithm: "max", ProbeNames: []string{PROBE_ATTITUDE_BANK}, Colors: []EMSRuleColor{
			{"green", 0, 45}, {"yellow", 45, 60}, {"red", 60, 181}}, Hysteresis: 5, RepeatSeconds: 30},
		{Name: "OVERSPEED", Algorithm: "max", ProbeNames: []string{PROBE_SPEED_KT}, Colors: []EMSRuleColor{
			{"green", 0, 130}, {"yellow", 130, 160}, {"red", 160, 999}}, Hysteresis: 3, RepeatSeconds: 30},
		{Name: "LOWSPEED", Algorithm: "min", ProbeNames: []string{PROBE_SPEED_LOW_KT}, Colors: []EMSRuleColor{
			{"red", 0, 55}, {"green", 55, 999}}, Hysteresis: 3, RepeatSeconds: 30},
		{Name: "ALTSEL", Algorithm: "max", ProbeNames: []string{PROBE_ALTITUDE_SELECTED_DEV_FT}, Colors: []EMSRuleColor{
			{"green", 0, 200}, {"yellow", 200, 99999}}, Hysteresis: 50, RepeatSeconds: 30},
	}
}

// withCallouts is withEMS with the callout rules, the committed alert mapping and a fresh
// callout state.
func withCallouts(t *testing.T) {
	t.Helper()
	withEMS(t)
	savedLangs, savedCallouts := EventLanguages, callouts
	t.Cleanup(func() { EventLanguages, callouts = savedLangs, savedCallouts })
	raw, err := os.ReadFile("../web/settings/" + ALERT_MAPPING_JSON_NAME)
	if err != nil {
		t.Fatal(err)
	}
	EventLanguages = nil
	if err := json.Unmarshal(raw, &EventLanguages); err != nil {
		t.Fatal(err)
	}
	ems.rules = calloutRules()
	callouts = calloutState{}
}

// flying is an input in flight with every source valid: level at 3000 ft, wings level,
// 100 kt IAS and 110 kt ground speed, 2000 ft above the ground, no selected altitude.
func flying() calloutInput {
	return calloutInput{enabled: true, airborne: true, bankOK: true, iasKt: 100, iasOK: true,
		gsKt: 110, gsOK: true, speedSource: CALLOUTS_SPEED_SOURCE_IAS, aglFt: 2000, aglOK: true,
		altitudeFt: 3000, altitudeOK: true}
}

// Off, or on the ground, nothing is published; in flight the bank and the speed are, whole.
func TestTheCalloutProbesOnlyInFlightAndSwitchedOn(t *testing.T) {
	st := calloutState{}
	now := time.Now()
	in := flying()
	in.bankDeg = -47.6
	in.iasKt = 99.5
	got := st.compute(in, now)
	if got[PROBE_ATTITUDE_BANK] != 48 || got[PROBE_SPEED_KT] != 100 || got[PROBE_SPEED_LOW_KT] != 100 {
		t.Errorf("in flight: %v, want bank 48, speed 100 and low speed 100", got)
	}
	if _, ok := got[PROBE_ALTITUDE_SELECTED_DEV_FT]; ok {
		t.Errorf("no selected altitude, but %v", got)
	}
	for name, change := range map[string]func(*calloutInput){
		"switched off":  func(in *calloutInput) { in.enabled = false },
		"on the ground": func(in *calloutInput) { in.airborne = false },
	} {
		in := flying()
		change(&in)
		if got := st.compute(in, now); len(got) != 0 {
			t.Errorf("%s: %v, want nothing", name, got)
		}
	}
	in = flying()
	in.bankOK = false
	if _, ok := st.compute(in, now)[PROBE_ATTITUDE_BANK]; ok {
		t.Error("an invalid attitude publishes a bank")
	}
}

// The speed comes from the pilot's source, and an unknown setting reads as IAS.
func TestTheCalloutSpeedFollowsTheSource(t *testing.T) {
	for _, c := range []struct {
		source        string
		iasOK, gsOK   bool
		want          float32
		wantPublished bool
	}{
		{CALLOUTS_SPEED_SOURCE_IAS, true, true, 100, true},
		{CALLOUTS_SPEED_SOURCE_IAS, false, true, 0, false},
		{CALLOUTS_SPEED_SOURCE_IAS_GPS, true, true, 100, true},
		{CALLOUTS_SPEED_SOURCE_IAS_GPS, false, true, 110, true},
		{CALLOUTS_SPEED_SOURCE_IAS_GPS, false, false, 0, false},
		{CALLOUTS_SPEED_SOURCE_GPS, true, true, 110, true},
		{CALLOUTS_SPEED_SOURCE_GPS, true, false, 0, false},
		{"KMH", true, true, 100, true},
		{"", false, true, 0, false},
	} {
		in := flying()
		in.speedSource, in.iasOK, in.gsOK = c.source, c.iasOK, c.gsOK
		st := calloutState{}
		v, ok := st.compute(in, time.Now())[PROBE_SPEED_KT]
		if ok != c.wantPublished || v != c.want {
			t.Errorf("%q IAS %v GPS %v: %v (%v), want %v (%v)", c.source, c.iasOK, c.gsOK, v, ok, c.want, c.wantPublished)
		}
	}
	for _, s := range []string{"IAS", "IAS_GPS", "GPS"} {
		if !calloutSpeedSourceValid(s) {
			t.Errorf("%s refused", s)
		}
	}
	if calloutSpeedSourceValid("ias") || calloutSpeedSourceValid("") {
		t.Error("a value that is not IAS, IAS_GPS or GPS accepted")
	}
}

// Low speed only from 300 ft above the ground, with a valid height: take-off and landing
// never say "low speed".
func TestLowSpeedOnlyAboveThreeHundredFeet(t *testing.T) {
	st := calloutState{}
	for _, c := range []struct {
		agl  int
		ok   bool
		want bool
	}{{299, true, false}, {300, true, true}, {2000, false, false}} {
		in := flying()
		in.aglFt, in.aglOK = c.agl, c.ok
		if _, got := st.compute(in, time.Now())[PROBE_SPEED_LOW_KT]; got != c.want {
			t.Errorf("AGL %d valid %v: low speed published %v, want %v", c.agl, c.ok, got, c.want)
		}
	}
}

// The selected altitude deviation is silent until the altitude is captured, 10 s within
// 200 ft; then it follows the altitude. A new selected altitude, or none, starts over.
func TestTheSelectedAltitudeSpeaksOnlyAfterCapture(t *testing.T) {
	st := calloutState{}
	start := time.Now()
	at := func(seconds int, altitude, selected float64) (float32, bool) {
		in := flying()
		in.altitudeFt, in.selectedFt = altitude, selected
		v, ok := st.compute(in, start.Add(time.Duration(seconds)*time.Second))[PROBE_ALTITUDE_SELECTED_DEV_FT]
		return v, ok
	}
	// Set 3000 ft above: nothing, however far
	if _, ok := at(0, 3000, 6000); ok {
		t.Fatal("published before capture")
	}
	// Climbing through 5800 and leaving the window again does not capture
	at(10, 5850, 6000)
	at(15, 5500, 6000)
	if _, ok := at(20, 5900, 6000); ok {
		t.Fatal("published before 10 s within 200 ft")
	}
	if _, ok := at(29, 5950, 6000); ok {
		t.Fatal("captured after 9 s")
	}
	if v, ok := at(30, 6010, 6000); !ok || v != 10 {
		t.Fatalf("after 10 s within 200 ft: %v (%v), want 10", v, ok)
	}
	if v, ok := at(60, 6300, 6000); !ok || v != 300 {
		t.Fatalf("captured, 300 ft high: %v (%v), want 300", v, ok)
	}
	// A new altitude: silent again until it is captured in turn
	if _, ok := at(61, 6300, 8000); ok {
		t.Fatal("published right after a change")
	}
	// Off
	if _, ok := at(62, 6300, 0); ok {
		t.Fatal("published with no selected altitude")
	}
	// Captured on the ground is kept for the flight, but published only in flight
	at(100, 1000, 1000)
	at(111, 1000, 1000)
	in := flying()
	in.airborne, in.altitudeFt, in.selectedFt = false, 1000, 1000
	if got := st.compute(in, start.Add(112*time.Second)); len(got) != 0 {
		t.Fatalf("on the ground: %v", got)
	}
	if !st.captured {
		t.Fatal("capture lost on the ground")
	}
}

// The callout probes never reach the flight log's EMS table; the engine probes still do.
func TestTheCalloutProbesAreNotLoggedInTheEMSTable(t *testing.T) {
	for _, p := range calloutProbes {
		if emsProbeLogged(p) {
			t.Errorf("%s logged", p)
		}
	}
	for _, p := range []string{"oiltemperature", PROBE_ICING_CARB, PROBE_AIRQUALITY_AQI} {
		if !emsProbeLogged(p) {
			t.Errorf("%s not logged", p)
		}
	}
}

// Each rule raises its own row: a 50° bank "Bank angle", 65° "Bank angle, bank angle",
// both in the AUDIO_STATUS_UNUSUALATTITUDE group, once on entering; on the ground the probe is
// withdrawn and the alert closes.
func TestTheCalloutRulesRaiseTheirOwnRows(t *testing.T) {
	withCallouts(t)
	in := flying()
	in.bankDeg = 50
	callouts.publish(callouts.compute(in, time.Now()))
	got := queued()
	if len(got) != 1 || got[0].Type != alertTypeByName("EVENT_TYPE_BANK_YELLOW") || !got[0].Active {
		t.Fatalf("50° bank: %+v, want one active EVENT_TYPE_BANK_YELLOW", got)
	}
	// Holding it raises nothing new
	in.bankDeg = 52
	callouts.publish(callouts.compute(in, time.Now()))
	if got := queued(); len(got) != 1 {
		t.Fatalf("holding the bank: %+v", got)
	}
	in.bankDeg = 65
	callouts.publish(callouts.compute(in, time.Now()))
	got = queued()
	if len(got) != 2 || got[0].Active || got[1].Type != alertTypeByName("EVENT_TYPE_BANK_RED") || !got[1].Active {
		t.Fatalf("65° bank: %+v, want the yellow closed and a red one", got)
	}
	in.airborne = false
	callouts.publish(callouts.compute(in, time.Now()))
	if got := queued(); got[1].Active {
		t.Fatalf("on the ground the bank alert is still active: %+v", got)
	}
	if _, ok := ems.emsData[PROBE_ATTITUDE_BANK]; ok {
		t.Error("the bank probe is still in the EMS data on the ground")
	}
	for _, name := range []string{"EVENT_TYPE_BANK_YELLOW", "EVENT_TYPE_BANK_RED", "EVENT_TYPE_OVERSPEED_YELLOW",
		"EVENT_TYPE_OVERSPEED_RED", "EVENT_TYPE_LOWSPEED_RED", "EVENT_TYPE_ALTSEL_YELLOW"} {
		if alertTypeByName(name) < 0 {
			t.Errorf("%s has no row", name)
		}
	}
	for _, rule := range calloutRules() {
		for _, band := range rule.Colors {
			if typ := rule.alertTypeFor(band.Color); band.Color != "green" && (typ == EVENT_TYPE_EMS_RULE_RED || typ == EVENT_TYPE_EMS_RULE_YELLOW) {
				t.Errorf("%s %s falls back to the engine row", rule.Name, band.Color)
			}
		}
	}
}

// A callout rule in alarm is not an engine rule in alarm: a sender that stops while the
// aircraft banks does not raise "EMS data lost".
func TestACalloutInAlarmDoesNotRaiseEMSDataLost(t *testing.T) {
	withCallouts(t)
	in := flying()
	in.bankDeg = 50
	callouts.publish(callouts.compute(in, time.Now()))
	ems.lastFrame = time.Now().Add(-2 * EMS_FEED_TIMEOUT)
	ems.checkFeed()
	if ems.feedLost {
		t.Fatal("EMS data lost raised by a bank callout")
	}
	ems.ruleColors["OILAVG"] = "red"
	ems.checkFeed()
	if !ems.feedLost {
		t.Fatal("an engine rule in red with the sender silent raised nothing")
	}
}
