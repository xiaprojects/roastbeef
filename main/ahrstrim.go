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

	ahrstrim.go: fine trim of the internal attitude (POST /trimAHRS).

	A trim turns the cage (globalSettings.SensorQuaternion) by a small step about the
	aircraft's own pitch and roll axes, so the internal attitude reads that much more. It takes
	no measurement, unlike POST /cageAHRS, so the steps add up exactly and the aircraft need not
	be still. It moves the horizon the pilot flies on, unlike Quorum_Offsets, which only corrects
	the comparison: so it is refused unless the aircraft is on the ground.

	There is no limit on the total: a tailwheel aircraft stands at 10 deg and more. The total
	since the last cage is AHRSTrim; a cage, or a new mounting, starts it again from zero.
*/

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/common"
)

const (
	ahrsTrimMaxStep     = 1.0 // deg, per request: a mistyped 10 is refused, ten presses are not
	ahrsTrimMaxGSKt     = 5.0 // as handleCalibrateAirspeed
	ahrsTrimMaxIASKt    = 30.0
	ahrsTrimIASStale    = 3 * time.Second
	ahrsTrimLoopTimeout = 2 * time.Second
)

type ahrsTrimRequest struct {
	pitch, roll float64         // deg, nose up and right wing down positive
	done        chan [2]float64 // buffered: the total after it, pitch and roll
}

// ahrsTrims is served by sensorAttitudeSender, which owns the AHRS engine.
var ahrsTrims = make(chan ahrsTrimRequest)

// trimmedQuaternion turns the sensor-to-aircraft quaternion q so that the same reading gives
// pitchDeg more pitch and rollDeg more roll. goflying's body frame is x nose, y left wing,
// z up, so nose up turns about +y and right wing down about -x.
func trimmedQuaternion(q [4]float64, pitchDeg, rollDeg float64) [4]float64 {
	p, r := pitchDeg*ahrs.Deg/2, rollDeg*ahrs.Deg/2
	turn := common.QuaternionProduct(
		[4]float64{math.Cos(r), -math.Sin(r), 0, 0},
		[4]float64{math.Cos(p), 0, math.Sin(p), 0})
	return common.QuaternionUnit(common.QuaternionProduct(turn, q))
}

// applyAHRSTrim turns the stored alignment and saves it. Called by sensorAttitudeSender only,
// which then gives the engine the new quaternion.
func applyAHRSTrim(pitchDeg, rollDeg float64) (total [2]float64) {
	globalSettings.SensorQuaternion = trimmedQuaternion(globalSettings.SensorQuaternion, pitchDeg, rollDeg)
	globalSettings.MagSensorQuaternion = makeMagOrientationQuaternion()
	for i, step := range [2]float64{pitchDeg, rollDeg} {
		// A hundred steps of 0.1 are 10, not 9.99999999999998.
		globalSettings.AHRSTrim[i] = math.Round((globalSettings.AHRSTrim[i]+step)*1000) / 1000
	}
	total = globalSettings.AHRSTrim
	log.Printf("AHRS Info: Trimmed pitch %+.2f roll %+.2f deg, total since the cage %+.2f %+.2f, to quaternion %v\n",
		pitchDeg, rollDeg, total[0], total[1], globalSettings.SensorQuaternion)
	saveSettings()
	return total
}

// notOnGround says why the aircraft may be flying, or "" on the ground. A fix that was moving
// when it was lost counts as moving until the next one: a GPS outage in flight is not a landing.
// With no fix since the start and no airspeed (a hangar) nothing says that it flies.
func notOnGround() string {
	mySituation.muGPS.Lock()
	gs, hadFix := mySituation.GPSGroundSpeed, !mySituation.GPSLastFixLocalTime.IsZero()
	valid := isGPSValid()
	mySituation.muGPS.Unlock()
	if hadFix && !(gs <= ahrsTrimMaxGSKt) {
		if !valid {
			return fmt.Sprintf("the GPS was lost while moving at %.0f kt", gs)
		}
		return fmt.Sprintf("the aircraft is moving at %.0f kt", gs)
	}
	// The unit's own pitot stamps the stratux clock, an EFIS posting to the bridge the wall clock.
	ias, stamp := float64(mySituation.IndicatedAirSpeed), mySituation.PitotLastMeasurementTime
	fresh := !stamp.IsZero() && (stratuxClock.Since(stamp).Abs() < ahrsTrimIASStale || time.Since(stamp).Abs() < ahrsTrimIASStale)
	if fresh && ias > ahrsTrimMaxIASKt {
		return fmt.Sprintf("the airspeed is %.0f kt", ias)
	}
	return ""
}

// trimAHRS trims the internal attitude and returns the total since the last cage.
func trimAHRS(pitchDeg, rollDeg float64) (total [2]float64, err error) {
	if !globalSettings.IMU_Sensor_Enabled || !globalStatus.IMUConnected {
		return total, errors.New("no IMU connected")
	}
	if !common.QuaternionIsSet(globalSettings.SensorQuaternion) {
		return total, errors.New("the AHRS is not caged yet: set level first")
	}
	if why := notOnGround(); why != "" {
		return total, errors.New("on the ground only: " + why)
	}
	req := ahrsTrimRequest{pitchDeg, rollDeg, make(chan [2]float64, 1)}
	select {
	case ahrsTrims <- req:
		return <-req.done, nil
	case <-time.After(ahrsTrimLoopTimeout):
		return total, errors.New("the AHRS is busy (calibrating?): try again")
	}
}

// handleTrimAHRS: POST /trimAHRS?pitch=0.1&roll=-0.1, steps in degrees.
func handleTrimAHRS(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")
	if r.Method != "POST" { // an OPTIONS request needs the headers only
		return
	}
	var step [2]float64
	for i, name := range []string{"pitch", "roll"} {
		v := r.FormValue(name)
		if v == "" {
			continue
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || !(math.Abs(f) <= ahrsTrimMaxStep) {
			http.Error(w, fmt.Sprintf("%s must be a step within +-%.0f degree, got %q", name, ahrsTrimMaxStep, v), http.StatusBadRequest)
			return
		}
		step[i] = f
	}
	if step == [2]float64{} {
		http.Error(w, "give a step: ?pitch=0.1 or ?roll=-0.1", http.StatusBadRequest)
		return
	}
	total, err := trimAHRS(step[0], step[1])
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]float64{"Pitch": total[0], "Roll": total[1]})
}
