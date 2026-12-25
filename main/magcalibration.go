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
	magcalibration.go: the state of the magnetometer calibration and the actions
	that change it, POST /magnetometer/calibrate (RB-HLR-HDG-090, -100).

	none        empty envelope: no magnetic heading
	collecting  Calibrating: the readings are collected, no heading. The envelope starts
	            empty and grows, for the page; store replaces it with the fit. The
	            previous calibration stays in the settings and in magCalPrevious,
	            so CANCEL and a restart both bring it back
	stored      a finished envelope: heading
	autocal     AutoCal: a finished envelope that goes on growing: heading

	Design: docs/tech-debt/magnetometer-setup.md
*/

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/common"
)

// magCalPrevious is the calibration CANCEL goes back to. Guarded by
// MagnetometerDataMutex.
var magCalPrevious MagnetometerData

// magCalReadings are the readings of the collection in progress. Guarded by
// MagnetometerDataMutex; the attitude loop adds to it.
var magCalReadings common.MagCollector

// hasEnvelope reports whether every axis has a range (Max > Min): not after a
// reset, nor on a unit that was never calibrated.
func (p MagnetometerData) hasEnvelope() bool {
	return p.MagMaxX > p.MagMinX && p.MagMaxY > p.MagMinY && p.MagMaxZ > p.MagMinZ
}

// calibrated reports whether a heading may be made with p: an envelope that is not
// the half-collected one of a calibration in progress.
//
// Requirement: RB-HLR-HDG-090
func (p MagnetometerData) calibrated() bool {
	return p.hasEnvelope() && !p.Calibrating
}

// settled reports whether p is calibrated and does not change: what the Kalman
// engine and the spike test of maggate.go need.
func (p MagnetometerData) settled() bool {
	return p.calibrated() && !p.AutoCal
}

// magCalibrationAtStart turns the stored state into the one to start with. A
// collection does not survive a restart. Settings from before AutoCal have
// Calibrating for both: with an envelope it was AUTOCAL, without one the default of
// a new unit, which has no calibration.
func magCalibrationAtStart(p MagnetometerData) MagnetometerData {
	if p.Calibrating {
		p.Calibrating, p.AutoCal = false, true
	}
	p.AutoCal = p.AutoCal && p.hasEnvelope()
	return p
}

// magCalibrationAction runs one action of the magnetometer page on the live
// calibration and stores the result where the action does. The error is the reason
// for the pilot why nothing was changed.
//
// Requirement: RB-HLR-HDG-090, RB-HLR-HDG-100
func magCalibrationAction(action string) error {
	mySituation.muAttitude.Lock() // before MagnetometerDataMutex, as the sensor loop nests them
	MagnetometerDataMutex.Lock()
	live := &mySituation.Magnetometer
	var err error
	store, stamp := false, false
	switch action {
	case "start":
		if !live.Calibrating {
			magCalPrevious = *live
		}
		live.resetEnvelope()
		magCalReadings = common.MagCollector{}
		live.Calibrating, live.AutoCal = true, false
		mySituation.MagBody.Valid = false
		live.Heading = ahrs.Invalid
		invalidateInternalHeadingLocked()
	case "store":
		if !live.Calibrating {
			err = fmt.Errorf("no calibration in progress: press CALIBRATE first")
		} else if cal, off, why := magCalReadings.Fit(); why != "" {
			err = fmt.Errorf("not stored: %s", why)
		} else {
			e := cal.Envelope()
			live.MagMinX, live.MagMaxX, live.MagMinY, live.MagMaxY, live.MagMinZ, live.MagMaxZ = e[0], e[1], e[2], e[3], e[4], e[5]
			live.Calibrating = false
			log.Printf("Magnetometer calibrated: centre %.4g, half ranges %.4g, error %.1f%%\n", cal.Centre, cal.Semi, 100*off)
			store, stamp = true, true
		}
	case "cancel":
		if !live.Calibrating {
			err = fmt.Errorf("no calibration in progress")
		} else {
			x, y, z := live.X, live.Y, live.Z
			*live = magCalPrevious
			live.X, live.Y, live.Z = x, y, z
		}
	case "autocal-on", "autocal-off":
		if !live.calibrated() {
			err = fmt.Errorf("no calibration to refine: press CALIBRATE first")
		} else {
			live.AutoCal = action == "autocal-on"
			store = true
		}
	default:
		err = errMagAction
	}
	done := *live
	MagnetometerDataMutex.Unlock()
	mySituation.muAttitude.Unlock()

	if store {
		globalSettings.MagCalibration = done
		if stamp {
			globalSettings.MagCalibrated = newCalibrationRecord(imuTemperature())
		}
		saveSettings()
	}
	return err
}

// storeMagCalibration puts a whole calibration (PUT /magnetometer) into the settings.
// While one is being collected only its Offset is taken: the page sends the live
// envelope with it, and the half-collected one must not replace the stored one.
//
// Requirement: RB-HLR-HDG-090
func storeMagCalibration(msg MagnetometerData) {
	if msg.Calibrating {
		globalSettings.MagCalibration.Offset = msg.Offset
		MagnetometerDataMutex.Lock()
		magCalPrevious.Offset = msg.Offset // for CANCEL
		MagnetometerDataMutex.Unlock()
		return
	}
	globalSettings.MagCalibration = msg
	if msg.calibrated() {
		globalSettings.MagCalibrated = newCalibrationRecord(imuTemperature())
	}
}

var errMagAction = fmt.Errorf("unknown Action: start, store, cancel, autocal-on or autocal-off")

// handleMagnetometerCalibrate is POST /magnetometer/calibrate {"Action": "start"}: 200
// with the live magnetometer object, 409 with the reason when the action is refused,
// 400 for a bad request.
func handleMagnetometerCalibrate(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")
	if r.Method == "OPTIONS" {
		return
	}
	if r.Method != "POST" {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var msg struct{ Action string }
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		http.Error(w, "bad JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := magCalibrationAction(msg.Action); err == errMagAction {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	} else if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	handleMagnetometerGet(w, r)
}
