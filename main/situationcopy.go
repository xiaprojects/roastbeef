/*
	situationcopy.go: one consistent copy of mySituation for the displays (/getSituation
	and the /situation WebSocket).

	The sensors write mySituation under several locks. A reader without them can take the
	pitch of one sample and the roll of the next (#313). situationCopy takes the locks one
	after the other, each for its own fields, and never holds two: whatever order the
	writers nest them in, it cannot be part of a deadlock.

	It does not wait for a lock longer than situationLockWait: muGPS is held while a sentence
	is parsed, and the parser can wait for a queue or a serial port. The attitude on the
	displays must not stop for that. Values that could not be read are first those of the last
	copy, then marked as not valid, in the way the daemon marks them everywhere else.
*/

package main

import (
	"encoding/json"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
)

const (
	situationLockWait  = 3 * time.Millisecond
	situationLockRetry = 200 * time.Microsecond
)

// situationGroup is the fields of one lock.
type situationGroup struct {
	name  string
	lock  func() *sync.Mutex
	copy  func(dst, src *SituationData)
	stamp func(s *SituationData) time.Time // of the values, nil = only the age of the copy counts
	limit time.Duration                    // older than this, a value that cannot be read is not valid
	blank func(s *SituationData)
}

// situationGroups: which lock protects which fields. A new field of SituationData goes into
// one of these, TestSituationCopySameJSON fails without it.
var situationGroups = []situationGroup{
	{
		name: "GPS",
		lock: func() *sync.Mutex { return mySituation.muGPS },
		copy: copyGPSSentenceFields,
		// As isGPSValid: the position keeps its last value, a fix quality of 0 says "no fix".
		stamp: func(s *SituationData) time.Time { return s.GPSLastFixLocalTime },
		limit: 3 * time.Second,
		blank: func(s *SituationData) {
			s.GPSFixQuality, s.GPSNACp, s.GPSVerticalSpeed = 0, 0, 0
			s.GPSHorizontalAccuracy, s.GPSVerticalAccuracy = 999999, 999999
		},
	},
	{
		name: "satellites",
		lock: func() *sync.Mutex { return mySituation.muSatellite },
		copy: func(dst, src *SituationData) {
			dst.GPSSatellites = src.GPSSatellites
			dst.GPSSatellitesTracked = src.GPSSatellitesTracked
			dst.GPSSatellitesSeen = src.GPSSatellitesSeen
		},
		limit: 3 * time.Second,
		blank: func(s *SituationData) { s.GPSSatellites = 0 },
	},
	{
		name: "GPS performance",
		lock: func() *sync.Mutex { return mySituation.muGPSPerformance },
		copy: func(dst, src *SituationData) {
			dst.GPSTurnRate = src.GPSTurnRate
			dst.GPSPositionSampleRate = src.GPSPositionSampleRate
		},
		limit: 3 * time.Second,
		blank: func(s *SituationData) { s.GPSTurnRate, s.GPSPositionSampleRate = 0, 0 },
	},
	{
		// No blank: the displays judge the barometer by BaroLastMeasurementTime, which stops
		// with the values (RB-HLR-ALT-070).
		name: "barometer",
		lock: func() *sync.Mutex { return mySituation.muBaro },
		copy: func(dst, src *SituationData) {
			dst.BaroTemperature = src.BaroTemperature
			dst.BaroPressureAltitude = src.BaroPressureAltitude
			dst.BaroHumidity = src.BaroHumidity
			dst.BaroPpm = src.BaroPpm
			dst.BaroGasResistance = src.BaroGasResistance
			dst.BaroVerticalSpeed = src.BaroVerticalSpeed
			dst.BaroLastMeasurementTime = src.BaroLastMeasurementTime
			dst.BaroSourceType = src.BaroSourceType
		},
	},
	{
		name: "attitude",
		lock: func() *sync.Mutex { return mySituation.muAttitude },
		copy: func(dst, src *SituationData) {
			dst.AHRSPitch = src.AHRSPitch
			dst.AHRSRoll = src.AHRSRoll
			dst.AHRSGyroHeading = src.AHRSGyroHeading
			dst.AHRSMagHeading = src.AHRSMagHeading
			dst.AHRSSlipSkid = src.AHRSSlipSkid
			dst.AHRSTurnRate = src.AHRSTurnRate
			dst.AHRSGLoad = src.AHRSGLoad
			dst.AHRSGLoadMin = src.AHRSGLoadMin
			dst.AHRSGLoadMax = src.AHRSGLoadMax
			dst.AHRSLastAttitudeTime = src.AHRSLastAttitudeTime
			dst.AHRSSource = src.AHRSSource
			dst.AHRSStatus = src.AHRSStatus
			dst.AHRSTemperature = src.AHRSTemperature
			dst.AHRSAccX = src.AHRSAccX
			dst.AHRSAccY = src.AHRSAccY
			dst.AHRSAccZ = src.AHRSAccZ
			dst.AHRSGyroX = src.AHRSGyroX
			dst.AHRSGyroY = src.AHRSGyroY
			dst.AHRSGyroZ = src.AHRSGyroZ
		},
		// As invalidateAttitudeLocked, whatever the source: none of it can be read.
		stamp: func(s *SituationData) time.Time { return s.AHRSLastAttitudeTime },
		limit: time.Second,
		blank: func(s *SituationData) {
			s.AHRSRoll, s.AHRSPitch, s.AHRSGyroHeading = ahrs.Invalid, ahrs.Invalid, ahrs.Invalid
			s.AHRSMagHeading, s.AHRSTurnRate = ahrs.Invalid, ahrs.Invalid
			s.AHRSGLoad, s.AHRSSlipSkid = ahrs.Invalid, ahrs.Invalid
			s.AHRSGLoadMin, s.AHRSGLoadMax = ahrs.Invalid, 0
			s.AHRSLastAttitudeTime = time.Time{}
		},
	},
	{
		name: "magnetometer",
		lock: func() *sync.Mutex { return MagnetometerDataMutex },
		copy: func(dst, src *SituationData) {
			dst.Magnetometer = src.Magnetometer
			dst.MagBody = src.MagBody
		},
		limit: time.Second,
		blank: func(s *SituationData) { s.Magnetometer.Heading, s.MagBody.Valid = ahrs.Invalid, false },
	},
}

// copyUnlockedSituation copies the fields that no lock protects, as they were read before.
func copyUnlockedSituation(dst, src *SituationData) {
	dst.IndicatedAirSpeed = src.IndicatedAirSpeed
	dst.PitotPressure = src.PitotPressure
	dst.PitotTemperature = src.PitotTemperature
	dst.PitotLastMeasurementTime = src.PitotLastMeasurementTime
	dst.AirQualityIndex = src.AirQualityIndex
	dst.AirQualityTVOC = src.AirQualityTVOC
	dst.AirQualityECO2 = src.AirQualityECO2
	dst.AirQualityValidity = src.AirQualityValidity
	dst.AirQualityLastMeasurementTime = src.AirQualityLastMeasurementTime
}

// lastSituation is what the last copies read, and when, on the stratux clock. Its lock is
// taken only after the lock of a group is released.
var lastSituation struct {
	sync.Mutex
	values SituationData
	at     map[string]time.Time // by the name of the group, absent = never read
}

// lockWithin takes mu, or gives up after wait.
func lockWithin(mu *sync.Mutex, wait time.Duration) bool {
	for end := time.Now().Add(wait); !mu.TryLock(); time.Sleep(situationLockRetry) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}

// situationCopy is a copy of mySituation in which the values of each group belong together.
// The locks of the copy are nil.
//
// Requirement: RB-HLR-SIT-220, RB-HLR-SIT-230
func situationCopy() (s SituationData) {
	for i := range situationGroups {
		g := &situationGroups[i]
		if mu := g.lock(); lockWithin(mu, situationLockWait) {
			g.copy(&s, &mySituation)
			mu.Unlock()
			lastSituation.Lock()
			if lastSituation.at == nil {
				lastSituation.at = make(map[string]time.Time)
			}
			g.copy(&lastSituation.values, &s)
			lastSituation.at[g.name] = stratuxClock.Time
			lastSituation.Unlock()
			continue
		}

		lastSituation.Lock()
		g.copy(&s, &lastSituation.values)
		at, read := lastSituation.at[g.name]
		lastSituation.Unlock()
		if g.blank == nil {
			continue
		}
		old := !read || stratuxClock.Since(at) >= g.limit
		if g.stamp != nil && !g.stamp(&s).IsZero() {
			old = old || stratuxClock.Since(g.stamp(&s)) >= g.limit
		}
		if old {
			g.blank(&s)
		}
	}
	copyUnlockedSituation(&s, &mySituation)
	return
}

var situationMessageFailed atomic.Bool // one line in the log, not one per message

// situationMessage is the JSON the displays get. No lock is held while it is made or sent.
func situationMessage() ([]byte, error) {
	s := situationCopy()
	msg, err := json.Marshal(&s)
	if failed := err != nil; situationMessageFailed.Swap(failed) != failed && failed {
		log.Printf("Situation: cannot be sent to the displays: %s\n", err.Error())
	}
	return msg, err
}
