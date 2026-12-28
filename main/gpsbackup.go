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


	gpsbackup.go: the GNSS of the RB-SERIAL device, whichever it is, as a backup
	when RB-01's own GPS has no fix. GPS_Backup_RBSerial, off by default.
	docs/tech-debt/gnss-backup-rb-serial.md

	One receiver writes the position at a time. The own GPS (serial, or network on TCP
	30011) comes in by processNMEALine, the backup by processBackupNMEA, both end in the
	same parser. The source is checked and the sentence applied under one hold of
	mySituation.muGPS.
*/

package main

import (
	"log"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// The receivers, in the names of GPS_Source and GPSSource.
const (
	GPS_SRC_OWN      = "OWN"
	GPS_SRC_RBSERIAL = ATT_SRC_RBSERIAL
)

const (
	// gnssFixTimeout: a fix is current for this long, as in isGPSValid.
	gnssFixTimeout = 3 * time.Second
	// gnssLineTimeout: a receiver is connected this long after its last sentence.
	gnssLineTimeout = 5 * time.Second
	// gpsReturnHold: how long the own GPS must be good without a break to be used again.
	gpsReturnHold = 10 * time.Second
	// The default of GPS_Backup_StartDelaySec, and its largest value.
	gpsBackupStartDelayDefault = 10
	gpsBackupStartDelayMax     = 600
)

// gnssHealth is what one receiver last said about its fix. Times are of stratuxClock.
type gnssHealth struct {
	lineAt time.Time // its last valid sentence of any kind
	rmcAt  time.Time // its last RMC, if that has status A
	ggaAt  time.Time // its last GGA, if that has a fix
	gsaAt  time.Time // its last GSA that names satellites, if none since says there is no 3D fix
	lost   bool      // its last RMC or its last GGA says there is no fix
	rmcV   bool
	ggaV   bool
}

func gnssRecent(t, now time.Time, limit time.Duration) bool {
	return !t.IsZero() && now.Sub(t) < limit
}

// note takes the fields of a checked sentence.
func (h *gnssHealth) note(x []string, now time.Time) {
	h.lineAt = now
	stamp := func(at *time.Time, good bool) {
		*at = time.Time{}
		if good {
			*at = now
		}
	}
	switch x[0] {
	case "GNRMC", "GPRMC":
		h.rmcV = len(x) < 11 || x[2] != "A"
		stamp(&h.rmcAt, !h.rmcV)
	case "GNGGA", "GPGGA":
		q := 0
		if len(x) >= 15 {
			q, _ = strconv.Atoi(x[6])
		}
		h.ggaV = q <= 0
		stamp(&h.ggaAt, !h.ggaV)
	case "GNGSA", "GPGSA":
		// Without satellites it says nothing: one of a system not in use, or RB-01's own
		// constant $GPGSA (gen_gdl90.go) returned by a loop on the wire.
		if len(x) < 18 || x[2] != "3" {
			h.gsaAt = time.Time{}
		} else if strings.Join(x[3:15], "") != "" {
			h.gsaAt = now
		}
	}
	h.lost = h.rmcV || h.ggaV
}

// fix is whether the receiver has a fix by the rule of isGPSValid: a GGA with a fix, and a
// position younger than 3 s.
func (h *gnssHealth) fix(now time.Time) bool {
	return !h.lost && !h.ggaAt.IsZero() &&
		(gnssRecent(h.ggaAt, now, gnssFixTimeout) || gnssRecent(h.rmcAt, now, gnssFixTimeout))
}

// fix3D is whether RMC, GGA and GSA all say there is a 3D fix now, the
// GSA with its satellites. RB-01's own GSA names none, so its own position returned by a loop
// on the wire is never a fix.
func (h *gnssHealth) fix3D(now time.Time) bool {
	return !h.lost && gnssRecent(h.rmcAt, now, gnssFixTimeout) &&
		gnssRecent(h.ggaAt, now, gnssFixTimeout) && gnssRecent(h.gsaAt, now, gnssFixTimeout)
}

// gpsReceivers is the state of both receivers. Guarded by mySituation.muGPS.
var gpsReceivers struct {
	own, backup  gnssHealth
	backupDevice string    // the device backup is about
	backupReady  bool      // as of the last step
	ownGoodSince time.Time // since when the own GPS is good without a break, zero = not good
	ownFixed     bool      // the own GPS has had a fix since start
	ownTime      bool      // the own GPS has given the time since start
}

// gpsBackupActive is whether the backup writes the position. Changed under muGPS only; read
// without it by isGPSValid, which the parser also calls while it holds muGPS.
var gpsBackupActive atomic.Bool

// gpsBackupEnabled: the pilot asked for the backup, and for a GPS at all.
func gpsBackupEnabled() bool {
	return globalSettings.GPS_Backup_RBSerial && globalSettings.GPS_Enabled
}

// gpsConnected: a receiver supplies RB-01, its own or the backup. GPS_connected stays about
// the own one, which pollGPS looks for while it is false.
func gpsConnected() bool {
	return globalStatus.GPS_connected || gpsBackupActive.Load()
}

// isGNSSSentence: a position, satellite or accuracy sentence the parser knows. These are
// all the backup may send, and what the own GPS may not write while the backup is in use.
func isGNSSSentence(name string) bool {
	switch name {
	case "GNRMC", "GPRMC", "GNGGA", "GPGGA", "GNGSA", "GPGSA", "GNGST", "GPGST",
		"GPGSV", "GLGSV", "GAGSV", "GBGSV":
		return true
	}
	return false
}

// selectGPSBackup is whether the backup is to be used, from whether it is now (inUse).
// ownGoodFor is how long the own GPS has been good without a break. startWait: RB-01 has
// just started and still waits for its own first fix.
//
// Requirement: RB-HLR-SIT-170, RB-HLR-SIT-180
func selectGPSBackup(inUse, ownGood bool, ownGoodFor time.Duration, backupReady, startWait bool) bool {
	if !inUse {
		return !ownGood && backupReady && !startWait
	}
	if ownGood && (ownGoodFor >= gpsReturnHold || !backupReady) {
		return false
	}
	return true
}

// gpsSourceStep chooses the receiver. Called with muGPS held, on each sentence of either
// receiver and once a second.
func gpsSourceStep(now time.Time) {
	g := &gpsReceivers
	ownGood := globalStatus.GPS_connected && g.own.fix(now)
	if !ownGood {
		g.ownGoodSince = time.Time{}
	} else if g.ownFixed = true; g.ownGoodSince.IsZero() {
		g.ownGoodSince = now
	}
	enabled := gpsBackupEnabled()
	if dev := aliasSerialDevice(); !enabled || dev != g.backupDevice {
		g.backup, g.backupDevice = gnssHealth{}, dev
	}
	g.backupReady = enabled && g.backup.fix3D(now)

	inUse := gpsBackupActive.Load()
	uptime := now.Sub(time.Time{}) // stratuxClock starts at zero
	startWait := !g.ownFixed && uptime < time.Duration(globalSettings.GPS_Backup_StartDelaySec)*time.Second
	next := enabled && selectGPSBackup(inUse, ownGood, now.Sub(g.ownGoodSince), g.backupReady, startWait)
	if next == inUse {
		return
	}
	gpsBackupActive.Store(next)
	resetGPSDerived()
	if next {
		log.Printf("GPS: no fix from the own receiver, position from %s\n", g.backupDevice)
	} else {
		log.Printf("GPS: position from the own receiver again\n")
	}
}

// resetGPSDerived forgets what was worked out over several fixes: a slope or a turn across
// two receivers is false. The caller holds muGPS.
//
// Requirement: RB-HLR-SIT-190
func resetGPSDerived() {
	gpsVSpeed.reset()
	mySituation.GPSVerticalSpeed = 0
	mySituation.GPSLastAccuracyTime = time.Time{}
	mySituation.GPSFixMode, mySituation.GPSHDOP, mySituation.GPSPDOP = 0, 0, 0
	mySituation.muGPSPerformance.Lock()
	myGPSPerfStats = nil
	mySituation.muGPSPerformance.Unlock()
	mySituation.muSatellite.Lock()
	Satellites = make(map[string]SatelliteInfo)
	mySituation.muSatellite.Unlock()
}

// ownGPSSentence notes a checked sentence of the own GPS, and is whether it may be applied.
// The caller holds muGPS.
//
// Requirement: RB-HLR-SIT-190
func ownGPSSentence(x []string, now time.Time) bool {
	gpsReceivers.own.note(x, now)
	gpsSourceStep(now)
	return !gpsBackupActive.Load() || !isGNSSSentence(x[0])
}

// processBackupNMEA takes a checked GNSS sentence of the serial device dev, x its fields.
// It is applied only while the backup is in use.
//
// Requirement: RB-HLR-SIT-170, RB-HLR-SIT-190
func processBackupNMEA(dev, line string, x []string, now time.Time) {
	if !gpsBackupEnabled() || dev != aliasSerialDevice() || !isGNSSSentence(x[0]) {
		return
	}
	mySituation.muGPS.Lock()
	defer mySituation.muGPS.Unlock()
	if dev != gpsReceivers.backupDevice {
		gpsReceivers.backup, gpsReceivers.backupDevice = gnssHealth{}, dev
	}
	gpsReceivers.backup.note(x, now)
	gpsSourceStep(now)
	if gpsBackupActive.Load() {
		processNMEALineLocked(line, false, true)
	}
}

// gpsMaySetClock: the time of this sentence may set the system clock. The own GPS always;
// the backup only if the own GPS has given no time since start, or two receivers would move
// the clock back and forth, and never from a BENCH image, whose time may be simulated. The
// caller holds muGPS.
//
// Requirement: RB-HLR-SIT-200
func gpsMaySetClock(backup bool, now time.Time) bool {
	if !backup {
		gpsReceivers.ownTime = true
		return true
	}
	h, _ := deviceHello(gpsReceivers.backupDevice, now)
	return !gpsReceivers.ownTime && !strings.Contains(strings.ToUpper(h.Image), "BENCH")
}

// gpsReceiversNow steps the choice and says which receivers still send, for updateStatus.
func gpsReceiversNow(now time.Time) (own, backup bool) {
	mySituation.muGPS.Lock()
	defer mySituation.muGPS.Unlock()
	gpsSourceStep(now)
	own = now.Sub(gpsReceivers.own.lineAt) < gnssLineTimeout
	backup = gpsBackupActive.Load() && gnssRecent(gpsReceivers.backup.lineAt, now, gnssLineTimeout)
	globalStatus.GPS_Backup_Ready = gpsReceivers.backupReady
	globalStatus.GPS_Backup_Device = ""
	if gpsBackupEnabled() {
		globalStatus.GPS_Backup_Device = gpsReceivers.backupDevice
	}
	return own, backup
}

// gpsSourceName is GPSSource for a position the parser takes.
func gpsSourceName(backup bool) string {
	if backup {
		return GPS_SRC_RBSERIAL
	}
	return GPS_SRC_OWN
}

// gpsSourceNow is the receiver of the position, "" while there is no valid one. Just after
// a change it is still the one that gave the position, not the one now chosen.
func gpsSourceNow() string {
	if !isGPSValid() {
		return ""
	}
	return mySituation.GPSSource
}

// gpsPortIsRemote: dev, by any of its names, is read as a remote sensor and may be the
// backup. The own GPS must not open it: two readers take each other's bytes.
//
// Requirement: RB-HLR-SIT-200
func gpsPortIsRemote(dev string) bool {
	if !gpsBackupEnabled() {
		return false
	}
	port := realPort(dev)
	for _, d := range attitudeSerialInputs() {
		if realPort(d) == port {
			return true
		}
	}
	return false
}

// validGPSBackupStartDelay is the setting held to 0 to 600 s.
func validGPSBackupStartDelay(sec int) int {
	if sec < 0 || sec > gpsBackupStartDelayMax {
		return gpsBackupStartDelayDefault
	}
	return sec
}
