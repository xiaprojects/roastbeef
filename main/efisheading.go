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

	efisheading.go: whether the heading of the EFIS (NETWORK) can be used (issue #407).

	The EFIS sends a heading also when it has no working compass: it drifts, and on a
	recorded flight it was up to 174 deg wrong. It is the backup heading only while it
	agrees with the GPS track.
*/

package main

import (
	"log"
	"math"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/earthfield"
)

const (
	efisHeadingOff     = 45.0 // deg from the GPS track: more than this is not drift (35 kt across at 60 kt is 36)
	efisHeadingOffTime = 5 * time.Second
	efisHeadingOn      = 30.0 // deg, to be trusted again
	efisHeadingOnTime  = 10 * time.Second
	efisHeadingBank    = 10.0 // deg, less than this is level flight
	efisHeadingSpeed   = 50.0 // kt, more than this has a track to compare with
	efisHeadingGPSAge  = 3 * time.Second

	bridgeKeyMagTxValid = "mag_tx_valid"
)

// efisHeadingTrust is the state of the check. The zero value is the start: not trusted.
type efisHeadingTrust struct {
	trusted    bool
	apartSince time.Time // zero: not apart now
	nearSince  time.Time
}

// efisHeading is used by the attitude source manager only.
var efisHeading efisHeadingTrust

// step takes the difference of heading and GPS track, comparable only in level flight, and
// whether the compass bridge says that it sends the EFIS no compass. A turn, or no GPS,
// starts the times again and leaves the state.
//
// Requirement: RB-HLR-ATT-580
func (e *efisHeadingTrust) step(diff float64, comparable, noCompass bool, now time.Time) {
	since := func(t *time.Time, is bool) time.Duration {
		if !is {
			*t = time.Time{}
			return 0
		}
		if t.IsZero() {
			*t = now
		}
		return now.Sub(*t)
	}
	comparable = comparable && !noCompass
	apart := since(&e.apartSince, comparable && math.Abs(diff) > efisHeadingOff)
	near := since(&e.nearSince, comparable && math.Abs(diff) <= efisHeadingOn)
	was := e.trusted
	if noCompass || apart >= efisHeadingOffTime {
		e.trusted = false
	} else if near >= efisHeadingOnTime {
		e.trusted = true
	}
	if e.trusted != was {
		log.Printf("AHRS Info: EFIS heading trusted: %v, %.0f deg from the GPS track, no compass %v\n", e.trusted, diff, noCompass)
	}
}

// checkEFISHeading runs the check with the attitude of the bridge and the present GPS track.
func checkEFISHeading(a networkAttitude, now time.Time) {
	addonsBridge.bridgeDataMutex.Lock()
	valid, sent := addonsBridge.bridgeFloatData[bridgeKeyMagTxValid]
	addonsBridge.bridgeDataMutex.Unlock()

	mySituation.muGPS.Lock()
	track, speed := float64(mySituation.GPSTrueCourse), mySituation.GPSGroundSpeed
	lat, lng := float64(mySituation.GPSLatitude), float64(mySituation.GPSLongitude)
	current := mySituation.GPSFixQuality > 0 && mySituation.GPSHorizontalAccuracy < 30 &&
		!mySituation.GPSLastGroundTrackTime.IsZero() && now.Sub(mySituation.GPSLastGroundTrackTime) < efisHeadingGPSAge
	mySituation.muGPS.Unlock()

	diff := 0.0
	comparable := current && speed > efisHeadingSpeed && math.Abs(a.roll) < efisHeadingBank && a.heading != ahrs.Invalid
	if comparable {
		// The heading is magnetic, the track true
		field, err := earthfield.Default.Near(lat, lng, 0, time.Now())
		comparable = err == nil
		if comparable {
			diff = math.Remainder(a.heading-(track-field.Declination()), 360)
		}
	}
	efisHeading.step(diff, comparable, sent && valid == 0, now)
}
