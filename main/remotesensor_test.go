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

	remotesensor_test.go: one source per serial device, capabilities, remote airspeed,
	the quorum thresholds as settings.
*/

package main

import (
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
)

// The names of the list: SERIAL:<absolute path> is kept with the path as written, in any
// case of the prefix; a relative or empty path is not a source. RB-SERIAL stands for
// AttitudeSerialInDevice, else the first $RBATT serial output, else the first remote
// device; listed next to SERIAL:<that device> it is the same source, kept once.
// Covers: RB-HLR-QRM-010
func TestSerialSourceNames(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState()
	got := normalizeAttitudePriority([]string{"internal", "serial:/dev/ttyACM2", "SERIAL:dev/x", "SERIAL:", " SERIAL:/dev/RB11 ", "rb-serial"})
	want := []string{ATT_SRC_INTERNAL, "SERIAL:/dev/ttyACM2", "SERIAL:/dev/RB11", ATT_SRC_RBSERIAL}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("normalised %q; want %q", got, want)
	}

	alias := func() string { return aliasSerialDevice() }
	if d := alias(); d != "" {
		t.Errorf("nothing configured: RB-SERIAL is %q; want none", d)
	}
	globalSettings.RemoteSensorDevices = []RemoteSensorDevice{{Device: "/dev/ttyACM4"}}
	if d := alias(); d != "/dev/ttyACM4" {
		t.Errorf("a remote device only: RB-SERIAL is %q", d)
	}
	globalSettings.SerialOutputs = map[string]serialConnection{
		"/dev/serialout_nmea1": {DeviceString: "/dev/serialout_nmea1", InputProtocol: SERIAL_INPUT_RBATT},
	}
	refreshAttitudeSerialOutputs()
	if d := alias(); d != "/dev/serialout_nmea1" {
		t.Errorf("a $RBATT serial output: RB-SERIAL is %q", d)
	}
	globalSettings.AttitudeSerialInDevice = "/dev/ttyACM2"
	if d := alias(); d != "/dev/ttyACM2" {
		t.Errorf("the device set: RB-SERIAL is %q", d)
	}
	if got := strings.Join(attitudeSerialInputs(), ","); got != "/dev/ttyACM2,/dev/serialout_nmea1,/dev/ttyACM4" {
		t.Errorf("inputs %q; want the device, the output, the remote device", got)
	}
	eff := effectiveAttitudePriority([]string{ATT_SRC_RBSERIAL, ATT_SRC_INTERNAL, "SERIAL:/dev/ttyACM2", "SERIAL:/dev/ttyACM4"})
	if want := []string{ATT_SRC_RBSERIAL, ATT_SRC_INTERNAL, "SERIAL:/dev/ttyACM4"}; !reflect.DeepEqual(eff, want) {
		t.Errorf("effective %q; want %q (RB-SERIAL is /dev/ttyACM2)", eff, want)
	}
	if want := map[string]int{"/dev/ttyACM2": 115200, "/dev/ttyACM4": 115200}; !reflect.DeepEqual(remoteReadDevices(), want) {
		t.Errorf("opened %v; want %v (the output is its writer's)", remoteReadDevices(), want)
	}
}

// A stratux.conf written before the per-device sources loads unchanged: the same list,
// no remote devices, every quorum threshold at its default. One written with them keeps
// them, with a relative path and a duplicate dropped and a bad baud back to the default.
// Covers: RB-HLR-QRM-010
func TestRemoteSensorSettingsLoad(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState()
	os.WriteFile(configLocation, []byte(`{"AttitudeSourcePriority": ["INTERNAL", "RB-SERIAL", "NETWORK"],
		"AttitudeSerialInDevice": "/dev/ttyACM2", "AttitudeSerialInBaud": 115200}`), 0644)
	readSettings()
	if want := []string{ATT_SRC_INTERNAL, ATT_SRC_RBSERIAL, ATT_SRC_NETWORK}; !reflect.DeepEqual(globalSettings.AttitudeSourcePriority, want) ||
		globalSettings.AttitudeSerialInDevice != "/dev/ttyACM2" || len(globalSettings.RemoteSensorDevices) != 0 {
		t.Errorf("old file: %q device %q remote %v", globalSettings.AttitudeSourcePriority, globalSettings.AttitudeSerialInDevice,
			globalSettings.RemoteSensorDevices)
	}
	if globalSettings.Quorum_PitchDeg != 5 || globalSettings.Quorum_RollDeg != 6 || globalSettings.Quorum_HeadingDeg != 6 ||
		globalSettings.Quorum_AltitudeFt != 200 || globalSettings.Quorum_AirspeedKt != 10 || globalSettings.Quorum_AirspeedMinKt != 35 ||
		globalSettings.Quorum_SetSec != 2 || globalSettings.Quorum_ClearSec != 5 {
		t.Errorf("old file: quorum %+v; want the defaults", globalSettings)
	}

	os.WriteFile(configLocation, []byte(`{"AttitudeSourcePriority": ["SERIAL:/dev/ttyACM3", "INTERNAL"],
		"RemoteSensorDevices": [{"Device": "/dev/ttyACM3", "Baud": 9600}, {"Device": "ttyACM5"}, {"Device": "/dev/ttyACM3"},
		{"Device": "/dev/ttyACM6", "Baud": 12}], "Quorum_HeadingDeg": 8, "Quorum_SetSec": 0}`), 0644)
	readSettings()
	if want := []RemoteSensorDevice{{"/dev/ttyACM3", 9600}, {"/dev/ttyACM6", 0}}; !reflect.DeepEqual(globalSettings.RemoteSensorDevices, want) {
		t.Errorf("remote devices %v; want %v", globalSettings.RemoteSensorDevices, want)
	}
	if globalSettings.Quorum_HeadingDeg != 8 || globalSettings.Quorum_SetSec != 2 {
		t.Errorf("heading %v set %v; want 8 and the default 2", globalSettings.Quorum_HeadingDeg, globalSettings.Quorum_SetSec)
	}
}

// /setSettings takes RemoteSensorDevices and the thresholds: 0 restores the default, a
// value out of range or not a number leaves the setting as it was.
func TestQuorumSettingsSet(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState()
	applyQuorumDefaults()
	post := func(body string) {
		handleSettingsSetRequest(httptest.NewRecorder(), httptest.NewRequest("POST", "/setSettings", strings.NewReader(body)))
	}
	post(`{"Quorum_RollDeg": 7.5, "Quorum_AltitudeFt": 300, "RemoteSensorDevices": [{"Device": "/dev/ttyACM3"}, {"Device": "/dev/ttyACM4", "Baud": 57600}]}`)
	if globalSettings.Quorum_RollDeg != 7.5 || globalSettings.Quorum_AltitudeFt != 300 {
		t.Errorf("set: roll %v altitude %v", globalSettings.Quorum_RollDeg, globalSettings.Quorum_AltitudeFt)
	}
	if want := []RemoteSensorDevice{{"/dev/ttyACM3", 0}, {"/dev/ttyACM4", 57600}}; !reflect.DeepEqual(globalSettings.RemoteSensorDevices, want) {
		t.Errorf("remote devices %v; want %v", globalSettings.RemoteSensorDevices, want)
	}
	post(`{"Quorum_RollDeg": 0, "Quorum_AltitudeFt": -1, "Quorum_PitchDeg": 91, "Quorum_ClearSec": "5"}`)
	if globalSettings.Quorum_RollDeg != 6 || globalSettings.Quorum_AltitudeFt != 300 || globalSettings.Quorum_PitchDeg != 5 ||
		globalSettings.Quorum_ClearSec != 5 {
		t.Errorf("0 / refused: roll %v altitude %v pitch %v clear %v; want 6, 300, 5, 5", globalSettings.Quorum_RollDeg,
			globalSettings.Quorum_AltitudeFt, globalSettings.Quorum_PitchDeg, globalSettings.Quorum_ClearSec)
	}
	post(`{"RemoteSensorDevices": []}`)
	if len(globalSettings.RemoteSensorDevices) != 0 {
		t.Errorf("emptied: %v", globalSettings.RemoteSensorDevices)
	}
}

// remoteChild is a child with the list given and a clock the returned step moves by
// 100 ms: the lines of each device, then one tick of the attitude, barometer and airspeed
// managers and of the feed check.
func remoteChild(t *testing.T, priority ...string) (step func(lines map[string]string), now func() time.Time) {
	attitudeChildState(priority...)
	withAlerts(t)
	withSystemErrors(t)
	activeBaroSource, internalBaroTime = ATT_SRC_NONE, time.Time{}
	start := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	clock := start
	stratuxClock = &monotonic{Time: clock}
	hold, baroSince, airSince := attitudeHold{}, map[string]time.Time{}, map[string]time.Time{}
	return func(lines map[string]string) {
		clock = clock.Add(100 * time.Millisecond)
		stratuxClock.Time = clock
		for dev, line := range lines {
			if line != "" {
				handleSerialLine(dev, appendNmeaChecksum(line), clock)
			}
		}
		attitudeSourceStep(hold, clock)
		baroSourceStep(baroSince, clock)
		airspeedSourceStep(airSince, clock)
		attitudeSerialFeedCheck(start, clock)
	}, func() time.Time { return clock }
}

// Two devices on the list are two sources: the horizon comes from the first alone, never
// a mix of the two; when it stops the second takes over at once, and the first is back
// after 10 s of health. The device names are in AHRSSource and /status.
// Covers: RB-HLR-QRM-010
func TestTwoDevicesDoNotInterleave(t *testing.T) {
	if !inChild(t) {
		return
	}
	const a, b = "/dev/ttyACM2", "/dev/ttyACM3"
	step, _ := remoteChild(t, "SERIAL:"+a, "SERIAL:"+b)
	globalSettings.RemoteSensorDevices = []RemoteSensorDevice{{Device: a}, {Device: b}}
	att := func(roll string) string { return "$RBATT," + roll + ",2,0,1,0,0,0,0,0,,,,,,,,,0.5" }
	both := map[string]string{a: att("10"), b: att("-20")}
	for i := 0; i < 20; i++ {
		step(both)
		if i > 0 && (activeAttitudeSource != "SERIAL:"+a || mySituation.AHRSRoll != 10) {
			t.Fatalf("tick %d: roll %v from %q; want 10 from %s only", i, mySituation.AHRSRoll, activeAttitudeSource, a)
		}
	}
	if mySituation.AHRSSource != "SERIAL:"+a || activeLoadSource != "SERIAL:"+a || activeTurnSource != "SERIAL:"+a {
		t.Errorf("published %q, load %q, turn %q; want SERIAL:%s", mySituation.AHRSSource, activeLoadSource, activeTurnSource, a)
	}
	for i := 0; i < 12; i++ { // a stops
		step(map[string]string{b: att("-20")})
	}
	if activeAttitudeSource != "SERIAL:"+b || mySituation.AHRSRoll != -20 {
		t.Errorf("a silent: roll %v from %q; want -20 from %s", mySituation.AHRSRoll, activeAttitudeSource, b)
	}
	for i := 0; i < 99; i++ {
		step(both)
	}
	if activeAttitudeSource != "SERIAL:"+b {
		t.Errorf("a back for 9.9 s: %q; want still %s", activeAttitudeSource, b)
	}
	step(both)
	step(both)
	step(both) // the switch is at the end of a tick; a's next sentence is the first it publishes
	if activeAttitudeSource != "SERIAL:"+a || mySituation.AHRSRoll != 10 {
		t.Errorf("a back for 10 s: roll %v from %q; want 10 from %s", mySituation.AHRSRoll, activeAttitudeSource, a)
	}
}

// Each device offers what it sends: an AHRS-only node the horizon, load and turn rate; a
// magnetometer-only node the heading; a barometer-only node the barometer; a pitot node
// the airspeed and OAT. Each function takes the first device of the list that offers it,
// so one list serves all. A function not sent for 3 s is no longer offered. The feed
// alert is per device and function: the barometer-only node raises nothing for the
// $RBATT it never sends, and names the function a device stopped.
// Covers: RB-HLR-QRM-020
func TestDeviceCapabilitiesPerFunction(t *testing.T) {
	if !inChild(t) {
		return
	}
	const ahrsDev, magDev, baroDev, airDev = "/dev/ttyACM2", "/dev/ttyACM3", "/dev/ttyACM4", "/dev/ttyACM5"
	devs := []RemoteSensorDevice{{Device: ahrsDev}, {Device: magDev}, {Device: baroDev}, {Device: airDev}}
	step, now := remoteChild(t, "SERIAL:"+ahrsDev, "SERIAL:"+magDev, "SERIAL:"+baroDev, "SERIAL:"+airDev)
	globalSettings.RemoteSensorDevices = devs
	v := bodyField(90, 10, 30)
	lines := map[string]string{
		ahrsDev: "$RBATT,5,2,0,1,0,0,0,0,0,,,,,,,,,0.5",
		magDev:  fmt.Sprintf("$RBATT,,,,,,,,,,,,,%.2f,%.2f,%.2f,,,", v[0], v[1], v[2]),
		baroDev: "$RBAIR,26.8154,,,500,,,",
		airDev:  "$RBAIR,,,12.5,,185.2,,",
	}
	for i := 0; i < 15; i++ {
		step(lines)
	}
	r := func(dev string) remoteSensor { s, _ := remoteSnapshot(dev); return s }
	for dev, want := range map[string]string{ahrsDev: "HLT", magDev: "M", baroDev: "B", airDev: "AO"} {
		if got := capString(r(dev).offers(now())); got != want {
			t.Errorf("%s offers %q; want %q", dev, got, want)
		}
	}
	if activeAttitudeSource != "SERIAL:"+ahrsDev || activeHeadingSource != "SERIAL:"+magDev || activeBaroSource != "SERIAL:"+baroDev ||
		activeAirspeedSourceNow() != "SERIAL:"+airDev {
		t.Errorf("horizon %q heading %q baro %q airspeed %q", activeAttitudeSource, activeHeadingSource, activeBaroSource, activeAirspeedSourceNow())
	}
	if up, _ := raised("baro-source"); up {
		t.Errorf("the first device offering a barometer in use: baro-source %q", systemErrs["baro-source"])
	}
	if mySituation.AHRSMagHeading == ahrs.Invalid || math.Abs(float64(mySituation.IndicatedAirSpeed)-100) > 1e-3 || mySituation.BaroVerticalSpeed != 500 {
		t.Errorf("heading %v airspeed %v kt vs %v; want a heading, 100 kt, 500", mySituation.AHRSMagHeading, mySituation.IndicatedAirSpeed,
			mySituation.BaroVerticalSpeed)
	}
	if up, _ := raised("attitude-serial-feed"); up {
		t.Errorf("every device sending what it has: feed alert %q", systemErrs["attitude-serial-feed"])
	}

	delete(lines, baroDev) // the barometer node stops
	for i := 0; i < 35; i++ {
		step(lines)
	}
	if got := capString(r(baroDev).offers(now())); got != "" || capString(r(baroDev).ever) != "B" {
		t.Errorf("baro node silent 3.5 s: offers %q ever %q; want none, B", got, capString(r(baroDev).ever))
	}
	if activeBaroSource != ATT_SRC_NONE {
		t.Errorf("baro source %q; want none", activeBaroSource)
	}
	up, _ := raised("attitude-serial-feed")
	if msg := systemErrs["attitude-serial-feed"]; !up || !strings.Contains(msg, baroDev+" no data") || strings.Contains(msg, ahrsDev) {
		t.Errorf("feed alert %v %q; want it naming %s only", up, msg, baroDev)
	}

	lines[ahrsDev] = "$RBATT,,,0,1,0,0,0,0,0,,,,,,,,," // the AHRS node loses its fix and its turn rate
	for i := 0; i < 35; i++ {
		step(lines)
	}
	if msg := systemErrs["attitude-serial-feed"]; !strings.Contains(msg, ahrsDev+" lost T") || strings.Contains(msg, "lost HT") {
		t.Errorf("feed alert %q; want %s lost T (the horizon is the tilt alert's)", msg, ahrsDev)
	}
	if activeLoadSource != "SERIAL:"+ahrsDev || activeTurnSource != ATT_SRC_NONE {
		t.Errorf("load %q turn %q; want the AHRS node, none", activeLoadSource, activeTurnSource)
	}
}

// A remote airspeed ($RBAIR field 5, km/h) is used only while the pitot sensor gives none,
// or when the list puts INTERNAL below it; not listed, INTERNAL comes first. Losing the
// remote with nothing else blanks the airspeed. Field 3 is the OAT, field 5 is read
// without the barometer fields.
// Covers: RB-HLR-QRM-020
func TestRemoteAirspeed(t *testing.T) {
	if !inChild(t) {
		return
	}
	split := func(s string) []string {
		body, _ := validateNMEAChecksum(appendNmeaChecksum(s))
		return strings.Split(body, ",")
	}
	for line, want := range map[string]rbairAir{
		"$RBAIR,,,12.5,,185.2,,":         {iasKt: 100, oatC: 12.5, hasIAS: true, hasOAT: true},
		"$RBAIR,26.8154,29.92,,500,0,,":  {hasIAS: true},
		"$RBAIR,26.8154,29.92,99,500,,,": {},
		"$RBAIR,,,abc,,1001,,":           {},
	} {
		got, ok := parseRBAIRAir(split(line))
		if math.Abs(got.iasKt-want.iasKt) > 1e-9 {
			got.iasKt = want.iasKt + 1 // reported below
		} else {
			got.iasKt = want.iasKt
		}
		if got != want || ok != (want.hasIAS || want.hasOAT) {
			t.Errorf("%s: %+v %v; want %+v", line, got, ok, want)
		}
	}
	const dev = "/dev/ttyACM5"
	air := map[string]string{dev: "$RBAIR,,,,,185.2,,"}
	pitot := func() { remoteAirspeedActive(true) } // what airspeedSender does on a reading
	for _, c := range []struct {
		list      []string
		pitotOK   bool
		wantFirst string
	}{
		{[]string{"SERIAL:" + dev}, false, "SERIAL:" + dev},
		{[]string{"SERIAL:" + dev}, true, ATT_SRC_INTERNAL},
		{[]string{"SERIAL:" + dev, ATT_SRC_INTERNAL}, true, "SERIAL:" + dev},
		{[]string{ATT_SRC_INTERNAL, "SERIAL:" + dev}, true, ATT_SRC_INTERNAL},
	} {
		step, _ := remoteChild(t, c.list...)
		globalSettings.MS4525DO_Enabled, globalStatus.AirspeedConnected = c.pitotOK, c.pitotOK
		for i := 0; i < 5; i++ {
			if c.pitotOK {
				pitot()
			}
			step(air)
		}
		if got := activeAirspeedSourceNow(); got != c.wantFirst {
			t.Errorf("list %q pitot %v: airspeed from %q; want %q", c.list, c.pitotOK, got, c.wantFirst)
		}
	}
	step, _ := remoteChild(t, "SERIAL:"+dev)
	globalSettings.MS4525DO_Enabled, globalStatus.AirspeedConnected = false, false
	step(air)
	step(air)
	if math.Abs(float64(mySituation.IndicatedAirSpeed)-100) > 1e-3 {
		t.Errorf("remote airspeed %v; want 100 kt", mySituation.IndicatedAirSpeed)
	}
	for i := 0; i < 25; i++ {
		step(nil)
	}
	if activeAirspeedSourceNow() != ATT_SRC_NONE || mySituation.IndicatedAirSpeed != 0 {
		t.Errorf("remote silent 2.5 s: %q %v kt; want none, 0", activeAirspeedSourceNow(), mySituation.IndicatedAirSpeed)
	}
}
