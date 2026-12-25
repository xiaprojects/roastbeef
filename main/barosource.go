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

	barosource.go: barometer source priority, the same list as the attitude
	(AttitudeSourcePriority: INTERNAL, NETWORK, RB-SERIAL).
	Design: docs/tech-debt/attitude-source-priority.md section 12.
*/

package main

import (
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/xiaprojects/roastbeef/common"
	"github.com/xiaprojects/roastbeef/quorum"
)

const (
	// baroInternalTimeout: the internal barometer is healthy while it gave a plausible
	// altitude less than this ago (it is read at 10 Hz).
	baroInternalTimeout = time.Second
	// baroSerialTimeout: RB-SERIAL is healthy while the last valid $RBAIR is younger than
	// this. The RB-02 sends it at 2 Hz (rb-esp 1.7.4; 10 Hz before), so up to three
	// can be lost in a row.
	baroSerialTimeout = 2 * time.Second
	// baroNetworkTimeout: NETWORK is healthy while the EFIS air-data counter
	// (airdata_counter_ms) changed less than this ago. mag-can-bridge posts at 1 Hz:
	// flight 2026-12-06, gap p99 1.01 s, max 5.0 s.
	baroNetworkTimeout = 3 * time.Second
	// baroExternalMinFt, baroExternalMaxFt: an external pressure altitude outside is not used.
	baroExternalMinFt = -2000.0
	baroExternalMaxFt = 40000.0
	// baroExternalMaxFpm: an external vertical speed beyond this is not used.
	baroExternalMaxFpm = 20000.0

	// The bridge keys of the EFIS air data (DD0A frame, ../mag-can-bridge).
	bridgeKeyPressAlt    = "press_alt_m"        // pressure altitude, m, 1013.25 hPa
	bridgeKeyBaroVs      = "baro_vs_mps"        // barometric vertical speed, m/s
	bridgeKeyAirdataTick = "airdata_counter_ms" // DD0A counter: changes with every frame
)

// activeBaroSource is the source whose values are in mySituation.Baro*, in the names of
// the attitude sources, or ATT_SRC_NONE: then OGN, $PGRMZ and the ADS-B estimate write
// as they always did. Guarded by mySituation.muBaro.
var activeBaroSource string

// internalBaroTime is the stratux clock of the last plausible altitude of the internal
// barometer, stamped whichever source is active. Guarded by mySituation.muBaro.
var internalBaroTime time.Time

// rbairSample is one $RBAIR as RB-01 uses it.
type rbairSample struct {
	altFt float64 // pressure altitude, ISA, no AltitudeOffset
	vsFpm float64
}

// baroBackupActiveLocked is whether NETWORK or RB-SERIAL supplies the barometer: then
// the internal sensor, OGN, $PGRMZ and the ADS-B estimate must not write. The caller
// holds mySituation.muBaro.
func baroBackupActiveLocked() bool {
	return activeBaroSource == ATT_SRC_NETWORK || isSerialSource(activeBaroSource)
}

// baroBackupActive is baroBackupActiveLocked for a caller that does not hold the lock.
func baroBackupActive() bool {
	mySituation.muBaro.Lock()
	defer mySituation.muBaro.Unlock()
	return baroBackupActiveLocked()
}

// baroSourcePriority is the barometer's list: AttitudeSourcePriority as the attitude uses
// it, with INTERNAL added last when it is not listed. The attitude list must not switch
// off a working barometer of the unit's own.
//
// Requirement: RB-HLR-ALT-240
func baroSourcePriority(attitude []string) []string {
	p := effectiveAttitudePriority(attitude)
	for _, name := range p {
		if name == ATT_SRC_INTERNAL {
			return p
		}
	}
	return append(p, ATT_SRC_INTERNAL)
}

// networkBaroNow is the EFIS pressure altitude (ft) and vertical speed (ft/min) from the
// bridge, if both are there, in range, and the air-data counter changed less than
// baroNetworkTimeout before now. mag-can-bridge sends a key only when it changes, so the
// age of press_alt_m alone cannot tell level flight from a dead bridge; the counter can.
//
// Requirement: RB-HLR-ALT-250
func networkBaroNow(now time.Time) (altFt, vsFpm float64, ok bool) {
	if addonsBridge.bridgeDataMutex == nil {
		return 0, 0, false
	}
	addonsBridge.bridgeDataMutex.Lock()
	alt, hasAlt := addonsBridge.bridgeFloatData[bridgeKeyPressAlt]
	vs, hasVs := addonsBridge.bridgeFloatData[bridgeKeyBaroVs]
	tick, hasTick := addonsBridge.bridgeFloatChanged[bridgeKeyAirdataTick]
	addonsBridge.bridgeDataMutex.Unlock()
	if !hasAlt || !hasVs || !hasTick || now.Sub(tick) >= baroNetworkTimeout {
		return 0, 0, false
	}
	altFt = float64(alt) * 3.28084
	vsFpm = float64(vs) * 196.850394
	if !(altFt >= baroExternalMinFt && altFt <= baroExternalMaxFt) || !(math.Abs(vsFpm) <= baroExternalMaxFpm) {
		return 0, 0, false
	}
	return altFt, vsFpm, true
}

// parseRBAIR reads the fields of a checked $RBAIR (fields[0] == "RBAIR"):
// 1 static pressure inHg, 4 vertical speed ft/min (docs/integration/slave-nmea-display-
// format.md section 3). Both are needed; the QNH, OAT, airspeed and wind are not used.
// The pressure becomes the ISA pressure altitude, without AltitudeOffset: that offset is
// the calibration of the unit's own sensor.
//
// Requirement: RB-HLR-ALT-260
func parseRBAIR(fields []string) (rbairSample, bool) {
	if len(fields) < 5 || fields[0] != "RBAIR" {
		return rbairSample{}, false
	}
	inHg, err := strconv.ParseFloat(strings.TrimSpace(fields[1]), 64)
	if err != nil {
		return rbairSample{}, false
	}
	hPa := inHg * 33.8639
	if !plausiblePressure(hPa) {
		return rbairSample{}, false
	}
	vs, err := strconv.ParseFloat(strings.TrimSpace(fields[4]), 64)
	if err != nil || !(math.Abs(vs) <= baroExternalMaxFpm) { // NaN fails the comparison
		return rbairSample{}, false
	}
	alt := common.CalcAltitude(hPa, 0)
	if !(alt >= baroExternalMinFt && alt <= baroExternalMaxFt) {
		return rbairSample{}, false
	}
	return rbairSample{altFt: alt, vsFpm: vs}, true
}

// applyRBAIR takes one parsed $RBAIR of dev: it is recorded as the device's barometer
// (remotesensor.go), and written to the situation only while a serial source reading dev
// is the barometer source.
func applyRBAIR(dev string, s rbairSample, now time.Time) {
	remoteMu.Lock()
	r := remoteLocked(dev)
	r.air, r.airTime, r.lastLine = s, now, now
	r.mark(capBaro, now)
	remoteMu.Unlock()
	mySituation.muBaro.Lock()
	defer mySituation.muBaro.Unlock()
	if sourceIsDevice(activeBaroSource, dev) {
		writeBaroLocked(s.altFt, s.vsFpm, BARO_TYPE_RBSERIAL, now)
	}
}

// writeBaroLocked publishes an external barometer. The caller holds mySituation.muBaro.
func writeBaroLocked(altFt, vsFpm float64, source uint8, now time.Time) {
	mySituation.BaroPressureAltitude = float32(altFt)
	mySituation.BaroVerticalSpeed = float32(vsFpm)
	mySituation.BaroLastMeasurementTime = now
	mySituation.BaroSourceType = source
}

// baroSourceHealth says which of the listed sources are healthy at now.
func baroSourceHealth(priority []string, now time.Time) map[string]bool {
	healthy := make(map[string]bool, 3)
	for _, name := range priority {
		switch name {
		case ATT_SRC_INTERNAL:
			if globalSettings.BMP_Sensor_Enabled && globalStatus.BMPConnected {
				mySituation.muBaro.Lock()
				t := internalBaroTime
				mySituation.muBaro.Unlock()
				healthy[name] = !t.IsZero() && now.Sub(t) < baroInternalTimeout
			}
		case ATT_SRC_NETWORK:
			_, _, healthy[name] = networkBaroNow(now)
		default:
			if dev, ok := serialSourceDevice(name); ok {
				r, _ := remoteSnapshot(dev)
				healthy[name] = !r.airTime.IsZero() && now.Sub(r.airTime) < baroSerialTimeout
			}
		}
	}
	return healthy
}

// baroSourceStep is one tick of the barometer manager: the attitude's selection
// (selectAttitudeSource: first healthy source, back up the list only after 10 s of
// health) on the barometer's list. On a change it logs, and raises baro-source while a
// backup, any source other than the first of the list, is in use. While NETWORK is the
// source it writes the bridge's values.
//
// Requirement: RB-HLR-ALT-240, RB-HLR-ALT-270
func baroSourceStep(healthySince map[string]time.Time, now time.Time) {
	priority := baroSourcePriority(globalSettings.AttitudeSourcePriority)
	healthy := withoutIsolated(quorum.Baro, baroSourceHealth(priority, now))
	for _, name := range priority {
		if !healthy[name] {
			delete(healthySince, name)
		} else if _, ok := healthySince[name]; !ok {
			healthySince[name] = now
		}
	}

	mySituation.muBaro.Lock()
	prev := activeBaroSource
	next := selectAttitudeSource(priority, healthy, prev, healthySince, now)
	activeBaroSource = next
	if dev, ok := serialSourceDevice(next); ok && prev != next {
		r, _ := remoteSnapshot(dev)
		writeBaroLocked(r.air.altFt, r.air.vsFpm, BARO_TYPE_RBSERIAL, r.airTime)
	}
	mySituation.muBaro.Unlock()

	// The first source that can supply it: a device that never sent it is skipped.
	first := firstOffering(priority, capBaro)
	if next != prev {
		log.Printf("Baro Info: barometer source %s -> %s\n", attitudeSourceLabel(prev), attitudeSourceLabel(next))
		removeSingleSystemError("baro-source")
		if next != ATT_SRC_NONE && next != first {
			addSingleSystemErrorf("baro-source", "Baro: %s %s, pressure altitude from %s", first, lostOrDisagrees(quorum.Baro, first), next)
		}
	} else if next == first {
		removeSingleSystemError("baro-source") // the sources above it turned out not to offer it
	}
	if next == ATT_SRC_NETWORK {
		if alt, vs, ok := networkBaroNow(now); ok {
			mySituation.muBaro.Lock()
			if activeBaroSource == ATT_SRC_NETWORK {
				writeBaroLocked(alt, vs, BARO_TYPE_NETWORK, now)
			}
			mySituation.muBaro.Unlock()
		}
	}
}

// baroSourceManager runs baroSourceStep and airspeedSourceStep at 10 Hz.
func baroSourceManager() {
	timer := time.NewTicker(attitudeSourceTick)
	healthySince := make(map[string]time.Time)
	airspeedSince := make(map[string]time.Time)
	for {
		<-timer.C
		baroSourceStep(healthySince, stratuxClock.Time)
		airspeedSourceStep(airspeedSince, stratuxClock.Time) // remotesensor.go
	}
}
