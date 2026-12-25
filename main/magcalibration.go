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
	collecting  Calibrating: the envelope starts empty and grows, no heading. The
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
	"math"
	"net/http"

	"github.com/xiaprojects/goflying/ahrs"
)

const (
	// magMinAxisRatio: the least-moved axis must span at least this part of the
	// most-moved one. A sensor turned every way gives about 1 (axes of real chips
	// differ by up to 2). A flat turn, or banks up to about 30 deg, stays under it:
	// the centre of the unswept axis is then a guess.
	magMinAxisRatio = 1.0 / 3
	// magMinCentreRatio: the envelope against its distance from zero. A sensor that
	// was not turned at all collects noise, on all axes alike, around the field.
	magMinCentreRatio = 0.1
)

// magCalPrevious is the calibration CANCEL goes back to. Guarded by
// MagnetometerDataMutex.
var magCalPrevious MagnetometerData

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

// sweepProblem says why the collected envelope must not be stored, "" if it may.
//
// Requirement: RB-HLR-HDG-100
func (p MagnetometerData) sweepProblem() string {
	if !p.hasEnvelope() {
		return "nothing collected yet: turn the unit"
	}
	semi := [3]float64{(p.MagMaxX - p.MagMinX) / 2, (p.MagMaxY - p.MagMinY) / 2, (p.MagMaxZ - p.MagMinZ) / 2}
	centre := math.Sqrt(math.Pow((p.MagMaxX+p.MagMinX)/2, 2) + math.Pow((p.MagMaxY+p.MagMinY)/2, 2) + math.Pow((p.MagMaxZ+p.MagMinZ)/2, 2))
	least, most := 0, 0
	for i := range semi {
		if semi[i] < semi[least] {
			least = i
		}
		if semi[i] > semi[most] {
			most = i
		}
	}
	if semi[most] < magMinCentreRatio*centre {
		return "the unit has hardly moved: turn it every way"
	}
	if r := semi[least] / semi[most]; r < magMinAxisRatio {
		return fmt.Sprintf("axis %c moved too little (%.0f%% of axis %c, at least %.0f%% needed): turn it more ways",
			"XYZ"[least], 100*r, "XYZ"[most], 100*magMinAxisRatio)
	}
	return ""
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
		live.Calibrating, live.AutoCal = true, false
		mySituation.MagBody.Valid = false
		live.Heading = ahrs.Invalid
		invalidateInternalHeadingLocked()
	case "store":
		if !live.Calibrating {
			err = fmt.Errorf("no calibration in progress: press CALIBRATE first")
		} else if why := live.sweepProblem(); why != "" {
			err = fmt.Errorf("not stored: %s", why)
		} else {
			live.Calibrating = false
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
