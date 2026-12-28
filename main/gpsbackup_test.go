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


	gpsbackup_test.go: the GNSS of the RB-SERIAL device as a backup (gpsbackup.go): when the
	source changes and when it goes back, which device is accepted, that two receivers are
	never mixed, the system clock, the status fields, the port guard and the settings.
*/

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	backupDev   = "/dev/ttyACM2"
	helloSim    = "RBDSP,11,,1.0,,44B1761A47B0,,,3740,11,,,,,,1,3BF0,esp32c3,RB-11-C3-SIM-BENCH"
	helloTTL    = "RBDSP,11,,1.0,,44B1761A47B0,,,3740,11,,,,,,1,3BF0,esp32c3,RB-11-C3-GY91-GNSS-TTL"
	helloRB2Now = "RBDSP,2,28,1.7.5,TMIAGU,F412FA9C1E20"
)

// gpsBackupBench is an own GPS near 43 N 12 E and an RB-11 near 45 N 9 E, on a clock that
// only step moves.
type gpsBackupBench struct {
	t          *testing.T
	own        bool // the own GPS has a fix
	ownSilent  bool
	node       bool // the node has a 3D fix
	nodeSilent bool
	hello      string // "" = the node does not say what it is
}

func withGPSBackup(t *testing.T) *gpsBackupBench {
	t.Helper()
	withGPSState(t)
	withAlerts(t)
	withGPSFixAlert(t)
	savedReceivers, savedHellos, savedSats, savedErrs := gpsReceivers, rbdspHellos, Satellites, systemErrsMutex
	reset := func() {
		gpsBackupActive.Store(false)
	}
	t.Cleanup(func() {
		reset()
		gpsReceivers, rbdspHellos, Satellites, systemErrsMutex = savedReceivers, savedHellos, savedSats, savedErrs
	})
	reset()
	gpsReceivers = struct {
		own, backup  gnssHealth
		backupDevice string
		backupReady  bool
		ownGoodSince time.Time
		ownFixed     bool
		ownTime      bool
	}{}
	rbdspHellos = map[string]rbdspHello{}
	Satellites = map[string]SatelliteInfo{}
	mySituation.muSatellite = &sync.Mutex{}
	globalSettings.GPS_Enabled = true
	globalSettings.GPS_Backup_RBSerial = true
	globalSettings.GPS_Backup_StartDelaySec = 10
	globalSettings.AttitudeSerialInDevice = backupDev
	return &gpsBackupBench{t: t, own: true, node: true, hello: helloTTL}
}

func gnssSentences(talker, lat, lon string, fix bool) []string {
	utc, date := stratuxClock.Time.Format("150405.00"), stratuxClock.Time.Format("020106")
	status, q, mode := "A", 1, 3
	if !fix {
		status, q, mode = "V", 0, 1
	}
	return []string{
		fmt.Sprintf("%sRMC,%s,%s,%s,N,%s,E,95.0,90.0,%s,,,A", talker, utc, status, lat, lon, date),
		fmt.Sprintf("%sGGA,%s,%s,N,%s,E,%d,09,0.92,152.4,M,47.0,M,,", talker, utc, lat, lon, q),
		fmt.Sprintf("%sGSA,A,%d,02,05,07,09,13,15,20,24,29,,,,1.70,0.92,1.43", talker, mode),
	}
}

func (b *gpsBackupBench) sendNode(body string) {
	handleSerialLine(backupDev, appendNmeaChecksum("$"+body), stratuxClock.Time)
}

// step is half a second: both receivers send, and once a second the status is worked out.
func (b *gpsBackupBench) step() {
	stratuxClock.Time = stratuxClock.Time.Add(500 * time.Millisecond)
	if !b.ownSilent {
		for _, s := range gnssSentences("GP", "4300.000", "01200.000", b.own) {
			nmea(s)
			b.notMixed()
		}
	}
	if !b.nodeSilent {
		if b.hello != "" {
			b.sendNode(b.hello)
		}
		for _, s := range gnssSentences("GN", "4530.000", "00900.000", b.node) {
			b.sendNode(s)
			b.notMixed()
		}
	}
	gpsReceiversNow(stratuxClock.Time)
	gpsFixAlert.check(isGPSValid(), stratuxClock.Time)
}

// notMixed: a valid position is all of one receiver, the one GPSSource names.
func (b *gpsBackupBench) notMixed() {
	b.t.Helper()
	s := mySituation
	if !isGPSValid() {
		return
	}
	lat, lon := float32(43), float32(12)
	if s.GPSSource == GPS_SRC_RBSERIAL {
		lat, lon = 45.5, 9
	}
	if s.GPSLatitude != lat || s.GPSLongitude != lon {
		b.t.Fatalf("position %v %v from %q", s.GPSLatitude, s.GPSLongitude, s.GPSSource)
	}
}

func (b *gpsBackupBench) run(d time.Duration) {
	for ; d > 0; d -= 500 * time.Millisecond {
		b.step()
	}
}

func (b *gpsBackupBench) want(source, when string) {
	b.t.Helper()
	if got := gpsSourceNow(); got != source {
		b.t.Fatalf("%s: source %q, want %q", when, got, source)
	}
}

// Covers: RB-HLR-SIT-170, RB-HLR-SIT-180
func TestSelectGPSBackup(t *testing.T) {
	const s = time.Second
	for _, c := range []struct {
		inUse, ownGood bool
		goodFor        time.Duration
		ready, wait    bool
		want           bool
		what           string
	}{
		{false, true, 60 * s, true, false, false, "own good"},
		{false, false, 0, true, false, true, "own lost, backup ready"},
		{false, false, 0, false, false, false, "both lost"},
		{false, false, 0, true, true, false, "still waiting for the first own fix"},
		{true, false, 0, true, false, true, "own still lost"},
		{true, true, 9 * s, true, false, true, "own back for 9 s"},
		{true, true, 10 * s, true, false, false, "own back for 10 s"},
		{true, true, 0, false, false, false, "backup lost, own just back"},
		{true, false, 0, false, false, true, "both lost in backup"},
	} {
		if got := selectGPSBackup(c.inUse, c.ownGood, c.goodFor, c.ready, c.wait); got != c.want {
			t.Errorf("%s: backup %v, want %v", c.what, got, c.want)
		}
	}
}

// The own GPS says it has no fix: the position is the node's at once, with no alert, and
// the own GPS is back after 10 s without a break; a break starts the 10 s again.
// Covers: RB-HLR-SIT-170, RB-HLR-SIT-180
func TestGPSBackupTakesOverAndGivesBack(t *testing.T) {
	b := withGPSBackup(t)
	b.run(5 * time.Second)
	b.want(GPS_SRC_OWN, "both good")
	if !globalStatus.GPS_Backup_Ready || globalStatus.GPS_Backup_Device != backupDev {
		t.Fatalf("ready %v on %q before it is needed", globalStatus.GPS_Backup_Ready, globalStatus.GPS_Backup_Device)
	}
	b.own = false
	b.run(time.Second)
	b.want(GPS_SRC_RBSERIAL, "own without a fix")
	if s := mySituation; s.GPSSource != GPS_SRC_RBSERIAL || s.GPSFixQuality != 1 || s.GPSAltitudeMSL < 499 || s.GPSAltitudeMSL > 501 {
		t.Fatalf("situation of the backup: %q quality %d altitude %v", s.GPSSource, s.GPSFixQuality, s.GPSAltitudeMSL)
	}
	b.own = true
	b.run(6 * time.Second)
	b.want(GPS_SRC_RBSERIAL, "own back for 6 s")
	b.own = false
	b.step()
	b.own = true
	b.run(9 * time.Second)
	b.want(GPS_SRC_RBSERIAL, "own back for 9 s after a break")
	b.run(2 * time.Second)
	b.want(GPS_SRC_OWN, "own back for 11 s")
	if got := queued(); len(got) != 0 {
		t.Errorf("alerts %v, want none", got)
	}
}

// Own GPS silent, or unplugged (GPS_connected false): valid again within 4 s, and "GPS fix
// lost" is not raised. With no backup it is.
// Covers: RB-HLR-SIT-130, RB-HLR-SIT-170
func TestGPSBackupSilentOrUnpluggedOwnGPS(t *testing.T) {
	for _, unplugged := range []bool{false, true} {
		t.Run(fmt.Sprintf("unplugged %v", unplugged), func(t *testing.T) {
			b := withGPSBackup(t)
			b.run(5 * time.Second)
			b.ownSilent = true
			globalStatus.GPS_connected = !unplugged
			b.run(4 * time.Second)
			b.want(GPS_SRC_RBSERIAL, "4 s later")
			b.run(20 * time.Second)
			b.want(GPS_SRC_RBSERIAL, "24 s later")
			if own, backup := gpsReceiversNow(stratuxClock.Time); own || !backup {
				t.Errorf("own receiving %v, backup %v: the own GPS would not be looked for", own, backup)
			}
			if got := queued(); len(got) != 0 {
				t.Fatalf("alerts %v, want none", got)
			}
			b.nodeSilent = true
			b.run(10 * time.Second)
			b.want("", "both lost")
			if got := queued(); len(got) != 1 || got[0].Type != EVENT_TYPE_GPS_NOT_FIXED {
				t.Errorf("both lost: alerts %v, want GPS fix lost", got)
			}
		})
	}
}

// A satellite sentence is the first one used after a change: it must not rename the
// position of the other receiver.
// Covers: RB-HLR-SIT-190
func TestGPSBackupSatellitesDoNotNameThePosition(t *testing.T) {
	b := withGPSBackup(t)
	b.run(2 * time.Second)
	globalStatus.GPS_connected = false
	b.sendNode("GNGSA,A,3,02,05,07,09,13,15,20,24,29,,,,1.70,0.92,1.43")
	if !gpsBackupActive.Load() || !isGPSValid() {
		t.Fatalf("in use %v, valid %v; want the backup just taken, the last own position still current", gpsBackupActive.Load(), isGPSValid())
	}
	b.notMixed()
	b.want(GPS_SRC_OWN, "before the first position of the backup")
}

// The backup is lost while in use and the own GPS has a fix: no 10 s of waiting.
// Covers: RB-HLR-SIT-180
func TestGPSBackupLostReturnsAtOnce(t *testing.T) {
	b := withGPSBackup(t)
	b.run(2 * time.Second)
	b.own = false
	b.run(time.Second)
	b.want(GPS_SRC_RBSERIAL, "own lost")
	b.own, b.node = true, false
	b.run(time.Second)
	b.want(GPS_SRC_OWN, "backup lost")
}

// Each condition alone keeps the backup out: the setting, the GPS switch, the device, a 3D
// fix.
// Covers: RB-HLR-SIT-170
func TestGPSBackupConditions(t *testing.T) {
	for name, change := range map[string]func(*gpsBackupBench){
		"setting off":      func(*gpsBackupBench) { globalSettings.GPS_Backup_RBSerial = false },
		"GPS off":          func(*gpsBackupBench) { globalSettings.GPS_Enabled = false },
		"another device":   func(*gpsBackupBench) { globalSettings.AttitudeSerialInDevice = "/dev/ttyACM9" },
		"node with no fix": func(b *gpsBackupBench) { b.node = false },
	} {
		t.Run(name, func(t *testing.T) {
			b := withGPSBackup(t)
			change(b)
			b.own = false
			b.run(5 * time.Second)
			b.want("", name)
			if globalStatus.GPS_Backup_Ready || mySituation.GPSSource == GPS_SRC_RBSERIAL {
				t.Errorf("ready %v, source %q", globalStatus.GPS_Backup_Ready, mySituation.GPSSource)
			}
		})
	}
	for _, missing := range []string{"RMC", "GGA", "GSA"} {
		t.Run("without "+missing, func(t *testing.T) {
			b := withGPSBackup(t)
			b.own, b.nodeSilent = false, true
			for i := 0; i < 5; i++ {
				b.step()
				b.sendNode(helloTTL)
				for _, s := range gnssSentences("GN", "4530.000", "00900.000", true) {
					if s[2:5] != missing {
						b.sendNode(s)
					}
				}
			}
			b.want("", "no "+missing)
		})
	}
	t.Run("2D", func(t *testing.T) {
		b := withGPSBackup(t)
		b.run(time.Second)
		b.sendNode("GNGSA,A,2,02,05,07,,,,,,,,,,1.70,0.92,1.43")
		if gpsReceiversNow(stratuxClock.Time); globalStatus.GPS_Backup_Ready {
			t.Error("ready with a 2D fix")
		}
	})
	t.Run("setting turned off in use", func(t *testing.T) {
		b := withGPSBackup(t)
		b.own = false
		b.run(2 * time.Second)
		b.want(GPS_SRC_RBSERIAL, "in use")
		globalSettings.GPS_Backup_RBSerial = false
		b.run(4 * time.Second)
		b.want("", "turned off")
	})
}

// Any device is accepted, whatever it says it is or if it says nothing (owner, 2026-12-28).
// Covers: RB-HLR-SIT-170
func TestGPSBackupAcceptsAnyDevice(t *testing.T) {
	for name, hello := range map[string]string{"RB-11": helloTTL, "SIM-BENCH": helloSim, "RB-02": helloRB2Now, "no hello": ""} {
		t.Run(name, func(t *testing.T) {
			b := withGPSBackup(t)
			b.own, b.hello = false, hello
			b.run(time.Second)
			b.want(GPS_SRC_RBSERIAL, name)
		})
	}
}

// RB-01's own RMC, GGA and constant GSA, returned by the device, are never a position: that
// GSA names no satellite. Taken as a fix, RB-01 would follow its own last position for ever.
// Covers: RB-HLR-SIT-170
func TestGPSBackupIgnoresItsOwnOutput(t *testing.T) {
	b := withGPSBackup(t)
	b.nodeSilent = true
	b.run(2 * time.Second)
	for i := 0; i < 20; i++ {
		b.ownSilent = i >= 4
		b.step()
		for _, line := range []string{makeGPRMCString(), makeGPGGAString(), "$GPGSA,A,3,,,,,,,,,,,,,1.0,1.0,1.0*33\r\n"} {
			handleSerialLine(backupDev, strings.TrimSpace(line), stratuxClock.Time)
		}
		if gpsReceiversNow(stratuxClock.Time); globalStatus.GPS_Backup_Ready {
			t.Fatal("RB-01's own output taken as a backup")
		}
	}
	b.want("", "own GPS silent, only its echo")
}

// A receiver with several systems sends a GSA for each: an empty one hides nothing.
// Covers: RB-HLR-SIT-170
func TestGPSBackupEmptyGSAOfAnotherSystem(t *testing.T) {
	b := withGPSBackup(t)
	b.run(time.Second)
	b.sendNode("GNGSA,A,3,,,,,,,,,,,,,1.70,0.92,1.43")
	if gpsReceiversNow(stratuxClock.Time); !globalStatus.GPS_Backup_Ready {
		t.Error("an empty GSA ended the 3D fix")
	}
}

// The wait at start ends with the setting; after a first own fix there is none.
// Covers: RB-HLR-SIT-170
func TestGPSBackupStartDelay(t *testing.T) {
	b := withGPSBackup(t)
	stratuxClock.Time = time.Time{}
	b.own = false
	b.run(9 * time.Second)
	b.want("", "9 s after start")
	b.run(2 * time.Second)
	b.want(GPS_SRC_RBSERIAL, "11 s after start")

	b = withGPSBackup(t)
	stratuxClock.Time = time.Time{}
	b.run(3 * time.Second)
	b.want(GPS_SRC_OWN, "own fix 3 s after start")
	b.own = false
	b.run(time.Second)
	b.want(GPS_SRC_RBSERIAL, "own fix lost 4 s after start")
}

// While the backup is in use the own port still gives traffic and pressure, and the node
// can send nothing but GNSS. What was worked out over several fixes starts again.
// Covers: RB-HLR-SIT-190
func TestGPSBackupOnlyReplacesGNSS(t *testing.T) {
	b := withGPSBackup(t)
	mySituation.muBaro = &sync.Mutex{}
	b.run(3 * time.Second)
	mySituation.GPSLastAccuracyTime = stratuxClock.Time
	Satellites["G99"] = SatelliteInfo{SatelliteID: "G99"}
	fixes := len(myGPSPerfStats)
	b.own = false
	b.step()
	b.want(GPS_SRC_RBSERIAL, "own lost")
	if _, kept := Satellites["G99"]; kept || !mySituation.GPSLastAccuracyTime.IsZero() || len(myGPSPerfStats) >= fixes {
		t.Errorf("kept over the change: satellite %v, accuracy time %v, %d fixes of %d", kept, mySituation.GPSLastAccuracyTime, len(myGPSPerfStats), fixes)
	}
	globalStatus.GPS_detected_type = GPS_TYPE_SERIAL
	if nmea("GPGST,104200.00,1.2,,,,2.0,1.5,3.0") {
		t.Error("the own GPS wrote its accuracy while the backup is in use")
	}
	if !nmea("PGRMZ,1089,f,3") || mySituation.BaroPressureAltitude != 1089 {
		t.Error("$PGRMZ of the own port not read while the backup is in use")
	}
	b.sendNode("PGRMZ,5000,f,3")
	b.sendNode("POGNB,22.0,+29.1,100972.3,3.8,+29.4,+87.2,-0.04,+32.6")
	if mySituation.BaroPressureAltitude != 1089 {
		t.Errorf("the node moved the pressure altitude to %v", mySituation.BaroPressureAltitude)
	}
	b.step()
	if globalStatus.GPS_detected_type != GPS_TYPE_SERIAL {
		t.Errorf("the backup changed the type of the own GPS to %#x", globalStatus.GPS_detected_type)
	}
}

// Covers: RB-HLR-SIT-200
func TestGPSBackupClock(t *testing.T) {
	b := withGPSBackup(t)
	now := stratuxClock.Time
	b.sendNode(helloSim)
	gpsReceivers.backupDevice = backupDev
	if gpsMaySetClock(true, now) {
		t.Error("a BENCH image may set the clock")
	}
	b.sendNode(helloTTL)
	if !gpsMaySetClock(true, now) {
		t.Error("the only receiver with the time may not set the clock")
	}
	if !gpsMaySetClock(false, now) || gpsMaySetClock(true, now) {
		t.Error("after the own GPS gave the time, only the own GPS sets the clock")
	}
}

// Covers: RB-HLR-SIT-200
func TestGPSBackupPortIsNotTheOwnGPS(t *testing.T) {
	withGPSBackup(t)
	dir := t.TempDir()
	port, link := filepath.Join(dir, "ttyACM0"), filepath.Join(dir, "serialin")
	if err := os.WriteFile(port, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(port, link); err != nil {
		t.Fatal(err)
	}
	globalSettings.AttitudeSerialInDevice = port
	if !gpsPortIsRemote(link) || !gpsPortIsRemote(port) || gpsPortIsRemote("/dev/ublox8") {
		t.Error("the port of the node must be known by any of its names, and no other port")
	}
	globalSettings.GpsManualConfig, globalSettings.GpsManualDevice = true, link
	if initGPSSerial() {
		t.Error("the port of the node opened as the own GPS")
	}
	globalSettings.GPS_Backup_RBSerial = false
	if gpsPortIsRemote(link) {
		t.Error("the guard holds with the setting off")
	}
}

// Covers: RB-HLR-SIT-170
func TestGPSBackupSettings(t *testing.T) {
	if !inChild(t) {
		return
	}
	defaultSettings()
	if globalSettings.GPS_Backup_RBSerial || globalSettings.GPS_Backup_StartDelaySec != 10 {
		t.Errorf("defaults: %v, %d s; want off, 10 s", globalSettings.GPS_Backup_RBSerial, globalSettings.GPS_Backup_StartDelaySec)
	}
	for in, want := range map[int]int{0: 0, 10: 10, 600: 600, -1: 10, 601: 10} {
		if got := validGPSBackupStartDelay(in); got != want {
			t.Errorf("start delay %d reads as %d, want %d", in, got, want)
		}
	}
}
