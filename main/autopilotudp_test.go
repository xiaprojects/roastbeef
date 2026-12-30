/*
	autopilotudp_test.go: the Autopilot UDP listener reads each datagram on its own.
*/

package main

import (
	"math"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A short datagram after a longer one: the listener parses only the bytes it received,
// not the tail of the earlier datagram still in its buffer. Before the fix the old
// $GPRMB in that tail was parsed again, after the new one, and won.
func TestAutopilotUdpParsesOnlyTheReceivedDatagram(t *testing.T) {
	settingsBefore, mutexBefore, dataBefore, statusBefore := globalSettings, autopilot.waypointsDataMutex, autopilot.waypointsData, autopilot.status
	netBefore, loopMutexBefore, loopMapBefore, connsBefore := netMutex, avoidLoopBackMutex, avoidLoopBackMap, clientConnections
	instance := &AutopilotUDPStratuxPlugin{}
	t.Cleanup(func() {
		instance.requestToExit = true
		time.Sleep(2500 * time.Millisecond) // the read deadline is 2 s
		globalSettings, autopilot.waypointsDataMutex, autopilot.waypointsData, autopilot.status = settingsBefore, mutexBefore, dataBefore, statusBefore
		netMutex, avoidLoopBackMutex, avoidLoopBackMap, clientConnections = netBefore, loopMutexBefore, loopMapBefore, connsBefore
	})
	netMutex, avoidLoopBackMutex, avoidLoopBackMap = &sync.Mutex{}, &sync.Mutex{}, make(map[string]time.Time)
	clientConnections = map[string]connection{}
	autopilot.waypointsDataMutex = &sync.Mutex{}

	// A free port for the listener
	probe, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	port := probe.LocalAddr().(*net.UDPAddr).Port
	probe.Close()
	globalSettings.AutopilotUdp_Enabled = true
	globalSettings.AutopilotUdp_Port = port
	go instance.udpListener()
	time.Sleep(200 * time.Millisecond)

	sender, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()

	gprmb := func(dest string) string {
		return "$GPRMB,A,0.10,L,FROM," + dest + ",4530.000,N,00930.000,E,10.0,090.0,100.0,V*00\n"
	}
	dest := func() string {
		autopilot.waypointsDataMutex.Lock()
		defer autopilot.waypointsDataMutex.Unlock()
		return autopilot.status.GPRMB.WaypointDest
	}
	waitFor := func(want string) string {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if dest() == want {
				return want
			}
			time.Sleep(20 * time.Millisecond)
		}
		return dest()
	}

	// Long: filler first, so the old $GPRMB sits past the end of the short datagram
	long := "$PFILL," + strings.Repeat("X", 200) + "\n" + gprmb("OLD")
	if _, err := sender.Write([]byte(long)); err != nil {
		t.Fatal(err)
	}
	if got := waitFor("OLD"); got != "OLD" {
		t.Fatalf("first datagram not parsed: destination %q", got)
	}

	if _, err := sender.Write([]byte(gprmb("NEW"))); err != nil {
		t.Fatal(err)
	}
	waitFor("NEW")
	time.Sleep(200 * time.Millisecond) // let a re-parsed old tail land, if any
	if got := dest(); got != "NEW" {
		t.Errorf("after the short datagram the destination is %q, want NEW: the old datagram's tail was parsed again", got)
	}
}

// The EasyVFR sample (file header of autopilotudp.go): 8.77 NM, steer L, 88.5 NM at 336.1
// true; its $GPAPB gives the leg as 342. The course is derived from $GPRMB alone.
func TestLegCourseFromGPRMB(t *testing.T) {
	if got := legCourseFromGPRMB(8.77, "L", 88.5, 336.1); math.Abs(got-341.8) > 0.2 {
		t.Errorf("EasyVFR sample: leg course %.2f, want 341.8 (its $GPAPB says 342)", got)
	}
	if got := legCourseFromGPRMB(8.77, "R", 88.5, 336.1); math.Abs(got-330.4) > 0.2 {
		t.Errorf("mirror, steer R: leg course %.2f, want 330.4", got)
	}
	if got := legCourseFromGPRMB(0, "L", 12, 33); math.Abs(got-33) > 1e-9 {
		t.Errorf("on the line: leg course %.2f, want the bearing 33", got)
	}
	if got := legCourseFromGPRMB(2, "R", 0, 5); got != 5 {
		t.Errorf("at the waypoint: leg course %.2f, want the bearing 5", got)
	}
	if got := legCourseFromGPRMB(0.5, "R", 12, 2); math.Abs(got-359.6) > 0.1 {
		t.Errorf("across north: leg course %.2f, want 359.6", got)
	}
}

// An external $GPRMB engages the autopilot for the HSI (Active, External, a leg course),
// with no heading and whatever the attitude source; the internal autopilot writes no
// sentence of its own while it is live, and after 3 s of silence takes over its
// destination when enabled, or disengages when not, and says which in an alert.
func TestExternalGPRMBEngagesTheHSI(t *testing.T) {
	if !inChild(t) {
		return
	}
	netMutex, avoidLoopBackMutex, avoidLoopBackMap = &sync.Mutex{}, &sync.Mutex{}, make(map[string]time.Time)
	clientConnections = map[string]connection{}
	autopilot.waypointsDataMutex = &sync.Mutex{}
	autopilotUpdate = NewUIBroadcaster()
	globalStatus.GPS_connected = true
	mySituation.GPSFixQuality, mySituation.GPSLastFixLocalTime = 1, stratuxClock.Time.Add(time.Hour)
	mySituation.GPSLatitude, mySituation.GPSLongitude, mySituation.GPSAltitudeMSL = 43.1853, 12.1367, 3500
	mySituation.AHRSMagHeading = 3276.7 // invalid: RB-02 publishes no heading
	globalSettings.Autopilot_Enabled = true

	internalSent := func() bool {
		avoidLoopBackMutex.Lock()
		defer avoidLoopBackMutex.Unlock()
		for k := range avoidLoopBackMap {
			if strings.Contains(k, "GPRMB") {
				return true
			}
		}
		return false
	}
	sentContains := func(part string) bool {
		avoidLoopBackMutex.Lock()
		defer avoidLoopBackMutex.Unlock()
		for k := range avoidLoopBackMap {
			if strings.Contains(k, "GPRMB") && strings.Contains(k, part) {
				return true
			}
		}
		return false
	}
	lostAlerts := func() (titles []string) {
		alerts.alertsDataMutex.Lock()
		defer alerts.alertsDataMutex.Unlock()
		for _, a := range alerts.alertsData {
			if a.(Alert).Type == EVENT_TYPE_AUTOPILOT_EXTERNAL_LOST {
				titles = append(titles, a.(Alert).Title)
			}
		}
		return
	}
	snapshot := func() AutopilotStatus {
		autopilot.waypointsDataMutex.Lock()
		defer autopilot.waypointsDataMutex.Unlock()
		return autopilot.status
	}

	parseAndManageGPRMB("$GPRMB,A,8.77,L,LIQQ,LIPE,4431.8501,N,01117.8167,E,88.5,336.1,1.0,V*18")
	s := snapshot()
	if !s.Active || !s.External || s.GPRMB.Status != "A" || math.Abs(s.GPRMB.LegCourse-341.8) > 0.2 || s.To.Cmt != "LIPE" {
		t.Fatalf("after an external $GPRMB: Active %t External %t Status %q LegCourse %.1f To %q; want true true A 341.8 LIPE",
			s.Active, s.External, s.GPRMB.Status, s.GPRMB.LegCourse, s.To.Cmt)
	}

	autopilot.autopilotStep(time.Now().Add(2 * time.Second))
	if s = snapshot(); !s.External || s.GPRMB.WaypointDest != "LIPE" || internalSent() {
		t.Fatalf("external live 2 s on: External %t dest %q internal sentences written %t; want true LIPE false",
			s.External, s.GPRMB.WaypointDest, internalSent())
	}
	if got := lostAlerts(); len(got) != 0 {
		t.Fatalf("external live: lost alerts %q, want none", got)
	}

	// Silent past the timeout, internal autopilot enabled: it takes over the destination
	autopilot.autopilotStep(time.Now().Add(4 * time.Second))
	if s = snapshot(); s.External || !s.Active || s.GPRMB.WaypointDest != "LIPE" || s.GPRMB.WaypointStart != "LIQQ" || s.To.Cmt != "LIPE" || !internalSent() {
		t.Fatalf("external silent 4 s, internal enabled: External %t Active %t dest %q start %q To %q written %t; want false true LIPE LIQQ LIPE true",
			s.External, s.Active, s.GPRMB.WaypointDest, s.GPRMB.WaypointStart, s.To.Cmt, internalSent())
	}
	// RB's own sentences name the waypoint as the external device did, not 002
	if !sentContains("$GPRMB,A,") || !sentContains(",LIQQ,LIPE,") || sentContains(",001,002,") {
		t.Fatalf("after the take-over RB's $GPRMB does not name LIQQ -> LIPE")
	}
	autopilot.autopilotStep(time.Now().Add(5 * time.Second))
	if got := lostAlerts(); len(got) != 1 || got[0] != "External nav lost: RB direct to LIPE" {
		t.Fatalf("external silent, internal enabled: lost alerts %q, want one, \"External nav lost: RB direct to LIPE\"", got)
	}

	// Silent past the timeout, internal autopilot disabled: disengaged, the HSI parks
	globalSettings.Autopilot_Enabled = false
	parseAndManageGPRMB("$GPRMB,A,8.77,L,LIQQ,LIPE,4431.8501,N,01117.8167,E,88.5,336.1,1.0,V*18")
	autopilot.autopilotStep(time.Now().Add(time.Second))
	if s = snapshot(); !s.Active || !s.External {
		t.Fatalf("external live, internal disabled: Active %t External %t; want true true", s.Active, s.External)
	}
	autopilot.autopilotStep(time.Now().Add(4 * time.Second))
	if s = snapshot(); s.Active || s.External {
		t.Errorf("external silent 4 s, internal disabled: Active %t External %t; want false false", s.Active, s.External)
	}
	if got := lostAlerts(); len(got) != 2 || got[1] != "External nav lost: autopilot off" {
		t.Errorf("external silent, internal disabled: lost alerts %q, want a second, \"External nav lost: autopilot off\"", got)
	}
}

// After a take-over the waypoints carry the external device's IDs; a name that cannot go in
// an NMEA field (a pilot's GPX comment with a comma) keeps the number.
func TestNmeaWaypointId(t *testing.T) {
	w := []Waypoint{{Cmt: "FIX"}, {Cmt: "SANSEPOLCRO"}, {Cmt: "LIQQ Serristori, 866ft"}, {Cmt: "  "}, {Cmt: "LIRP*"}, {Cmt: "Città"}, {Cmt: " LIPE "}}
	want := []string{"FIX", "SANSEPOLCRO", "002", "002", "002", "002", "LIPE"}
	for i, wt := range want {
		if got := nmeaWaypointId(w, i, "002"); got != wt {
			t.Errorf("waypoint %d %q: id %q, want %q", i, w[i].Cmt, got, wt)
		}
	}
	if got := nmeaWaypointId(w, -1, "000"); got != "000" {
		t.Errorf("no origin: id %q, want the fallback 000", got)
	}
	if got := nmeaWaypointId(w, 7, "008"); got != "008" {
		t.Errorf("past the list: id %q, want the fallback 008", got)
	}
}

// A route the pilot sends replaces the external one, and its names (which may hold commas)
// go back to numbers.
func TestAutopilotPostClearsExternalNames(t *testing.T) {
	mutexBefore, dataBefore, namesBefore := autopilot.waypointsDataMutex, autopilot.waypointsData, autopilot.namesFromExternal
	t.Cleanup(func() {
		autopilot.waypointsDataMutex, autopilot.waypointsData, autopilot.namesFromExternal = mutexBefore, dataBefore, namesBefore
	})
	autopilot.waypointsDataMutex = &sync.Mutex{}
	autopilot.namesFromExternal = true
	body := `[{"Lat":43.33,"Lon":11.86,"Ele":0,"Status":0,"Cmt":"LIQQ Serristori, 866ft"}]`
	handleAutopilotPost(httptest.NewRecorder(), httptest.NewRequest("POST", "/autopilot", strings.NewReader(body)))
	if autopilot.namesFromExternal || len(autopilot.waypointsData) != 1 {
		t.Errorf("after POST /autopilot: namesFromExternal %t, %d waypoints; want false, 1", autopilot.namesFromExternal, len(autopilot.waypointsData))
	}
}

// On the leg's origin, where every take-over starts, the cross-track is -0: the unsigned
// fields must read 0.00, never -0.00.
func TestCrossTrackNeverNegativeZero(t *testing.T) {
	g := GPRMBData{Status: GPRMB_STATUS_OK, XTRKDistance: math.Copysign(0, -1), Steer: GPRMB_STEER_LEFT,
		WaypointStart: "FIX", WaypointDest: "SANSEPOLCRO", Lat: 43.575, Lon: 12.14, Distance: 23.4, TrueBearing: 0.3, Arrived: GPRMB_ARRIVED_NOT_YET}
	for _, msg := range []string{makeGPRMBString(g), makeGPAPBString(g), makeGPXTEString(g)} {
		if strings.Contains(msg, "-0.00") {
			t.Errorf("cross-track -0 sent as -0.00: %q", strings.TrimSpace(msg))
		}
	}
	if xtk := crossTrackNM(43.18, 12.13, 43.18, 12.13, 43.57, 12.14); !(xtk == 0) {
		t.Fatalf("on the origin: cross-track %v, want 0 (the case above)", xtk)
	}
}

const gprmbNoRoute = "$GPRMB,V,,,,,,,,,,,,V"

// A $GPRMB with status V, or without a readable position, is not flown (#267): the pilot's
// route stays, and RB never steers to 0N 0E in its place.
func TestUnusableGPRMBIsNotFlown(t *testing.T) {
	if !inChild(t) {
		return
	}
	bugFlightAutopilot()
	for _, s := range []string{
		gprmbNoRoute,
		"$GPRMB,V,8.77,L,LIQQ,LIPE,4431.8501,N,01117.8167,E,88.5,336.1,1.0,V",
		"$GPRMB,,8.77,L,LIQQ,LIPE,4431.8501,N,01117.8167,E,88.5,336.1,1.0,V",
		"$GPRMB,A,8.77,L,LIQQ,LIPE,,,,,88.5,336.1,1.0,V",
		"$GPRMB,A,8.77,L,LIQQ,LIPE,4431.8501,N,,,88.5,336.1,1.0,V",
		"$GPRMB,A,8.77,L,LIQQ,LIPE,4431.8501,,01117.8167,E,88.5,336.1,1.0,V",
		"$GPRMB,A,8.77,L,LIQQ,LIPE,44xx.8501,N,01117.8167,E,88.5,336.1,1.0,V",
		"$GPRMB,A,8.77,L,LIQQ,LIPE,44NaN,N,01117.8167,E,88.5,336.1,1.0,V",
		"$GPRMB,A,8.77,L,LIQQ,LIPE,4431.8501,N,99917.8167,E,88.5,336.1,1.0,V",
	} {
		// Without a route nothing is engaged
		autopilot.waypointsData, autopilot.status = nil, AutopilotStatus{}
		parseAndManageGPRMB(appendNmeaChecksum(s))
		if autopilot.status.Active || autopilot.status.External || len(autopilot.waypointsData) != 0 {
			t.Errorf("%s: engaged, %+v", s, autopilot.status)
		}
		// With one, it goes on being flown
		autopilot.waypointsData = []Waypoint{{Lat: 43.0, Lon: 12.0, Status: WAYPOINT_STATUS_PAST, Cmt: "FROM"},
			{Lat: 43.9, Lon: 12.1, Status: WAYPOINT_STATUS_TARGET, Cmt: "LIPE"}}
		autopilot.start()
		parseAndManageGPRMB(appendNmeaChecksum(s))
		if autopilot.status.External || len(autopilot.waypointsData) != 2 || autopilot.waypointsData[1].Cmt != "LIPE" {
			t.Errorf("%s: replaced the pilot's route with %+v", s, autopilot.waypointsData)
		}
		autopilot.autopilotStep(time.Now().Add(4 * time.Second)) // silent past the timeout
		if g := autopilot.status.GPRMB; g.Status != GPRMB_STATUS_OK || math.Abs(float64(g.Lat)-43.9) > 0.001 {
			t.Errorf("%s: RB steers to %.3f %.3f status %s, want LIPE at 43.9", s, g.Lat, g.Lon, g.Status)
		}
	}
}

// A live external source that turns to V counts as silent: its last valid solution stands
// until the timeout, then the internal autopilot takes over its destination (#267).
func TestExternalGPRMBTurnsToWarning(t *testing.T) {
	if !inChild(t) {
		return
	}
	bugFlightAutopilot()
	parseAndManageGPRMB("$GPRMB,A,8.77,L,LIQQ,LIPE,4431.8501,N,01117.8167,E,88.5,336.1,1.0,V*18")
	last := autopilot.externalAt
	parseAndManageGPRMB(appendNmeaChecksum(gprmbNoRoute))
	autopilot.autopilotStep(last.Add(2 * time.Second))
	if s := autopilot.status; !s.External || s.GPRMB.WaypointDest != "LIPE" {
		t.Fatalf("2 s after the last A: External %t dest %q, want true LIPE", s.External, s.GPRMB.WaypointDest)
	}
	if externalSentenceBlocked(gprmbNoRoute) {
		t.Error("the external source still steers, but its warning is kept from the outputs")
	}
	autopilot.autopilotStep(last.Add(AUTOPILOT_EXTERNAL_TIMEOUT + time.Millisecond))
	if s := autopilot.status; s.External || !s.Active || s.GPRMB.WaypointDest != "LIPE" || s.GPRMB.Status != GPRMB_STATUS_OK {
		t.Errorf("past the timeout: %+v, want RB direct to LIPE", s)
	}
}

// While RB steers, the guidance of a navigator in warning is not forwarded: a coupled
// autopilot would get V and A in turn (#267). Through the BLE input, which forwards like UDP.
func TestWarningsAreNotMixedWithInternalGuidance(t *testing.T) {
	if !inChild(t) {
		return
	}
	const (
		apb = "$GPAPB,V,V,,,,,,,,,,,,"
		vtg = "$GPVTG,1.0,T,1.0,M,100.0,N,185.2,K,A"
	)
	setup := func(active bool) {
		bugFlightAutopilot()
		autopilot.status, autopilot.externalWarningAt = AutopilotStatus{Active: active}, time.Time{}
	}
	forwarded := func(s string) bool {
		s = appendNmeaChecksum(s)
		bleRemoteWriteCommand(0, 0, []byte(s))
		return isNmeaLoopBack(s, time.Now()) // sendNetFLARM remembers what it sends
	}

	setup(true)
	if !forwarded(apb) {
		t.Error("no $GPRMB in warning yet: $GPAPB must pass as before")
	}
	setup(true)
	if forwarded(gprmbNoRoute) || forwarded(apb) {
		t.Error("RB steers: the external warnings were forwarded among its own sentences")
	}
	if !forwarded(vtg) {
		t.Error("$GPVTG is not guidance, it must pass")
	}
	if !forwarded("$GPRMB,A,8.77,L,LIQQ,LIPE,4431.8501,N,01117.8167,E,88.5,336.1,1.0,V") || !autopilot.status.External {
		t.Error("the navigator is valid again: it must be forwarded and engage")
	}
	setup(false)
	if !forwarded(gprmbNoRoute) {
		t.Error("RB does not steer: the warning must pass as before")
	}
	globalSettings.Autopilot_Enabled = false
	autopilot.status.Active = true
	if externalSentenceBlocked(gprmbNoRoute) {
		t.Error("internal autopilot disabled: nothing to mix with, the warning must pass")
	}
}

// A frequency tuned from an EFB does not keep the name of the station before it; the same
// frequency sent again keeps its name, and the other frequency of the radio is not touched.
// Issue #285.
func TestCompactRadioCommandStationName(t *testing.T) {
	now := RadioStatus{FrequencyActive: "125.600", LabelActive: "Perugia", FrequencyStandby: "119.100", LabelStandby: "Valdera"}
	for _, c := range []struct{ sentence, active, activeName, standby, standbyName string }{
		{"$PMRRC00G4N29", "119.100", "", "119.100", "Valdera"},
		{"$PMRRC01G4N29", "125.600", "Perugia", "119.100", "Valdera"},
		{"$PGRMC00G4N1", "119.105", "", "119.100", "Valdera"},
		{"$PGRMC01G4N1", "125.600", "Perugia", "119.105", ""},
		{"$PGRMC01G4N0", "125.600", "Perugia", "119.100", "Valdera"},
	} {
		got, err := ParsePMRRCCompact(c.sentence, now)
		if err != nil {
			t.Fatalf("%s: %v", c.sentence, err)
		}
		if got.FrequencyActive != c.active || got.LabelActive != c.activeName || got.FrequencyStandby != c.standby || got.LabelStandby != c.standbyName {
			t.Errorf("%s gives %s %q / %s %q; want %s %q / %s %q", c.sentence,
				got.FrequencyActive, got.LabelActive, got.FrequencyStandby, got.LabelStandby, c.active, c.activeName, c.standby, c.standbyName)
		}
	}
}
