/*
	This file is part of RB.

	Copyright (C) 2023 XIAPROJECTS SRL

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.

	This source is part of the project RB:
	01 -> Display with Synthetic vision, Autopilot and ADSB
	02 -> Display with SixPack
	03 -> Display with Autopilot, ADSB, Radio, Flight Computer
	04 -> Display with EMS: Engine monitoring system
	05 -> Display with Stratux BLE Traffic
	06 -> Display with Android 6.25" 7" 8" 10" 10.2"

	Community edition will be free for all builders and personal use as defined by the licensing model
	Dual licensing for commercial agreement is available
	Please join Discord community

	callouts.go: spoken callout probes (bank, speed, low speed, selected altitude) for the EMS rules
*/

package main

import (
	"math"
	"time"
)

// Callout probes (docs/tech-debt/voice-alerts.md step 4). A 1 Hz loop publishes them as
// internal probes and withdraws them when they stop applying. It holds no limits and raises
// no alert: the BANK, OVERSPEED, LOWSPEED and ALTSEL rules in rbvoice-aircraft-rules.json
// hold every threshold (owner decision 2 of 2026-12-09) and raise the alerts.
const (
	PROBE_ATTITUDE_BANK            = "attitude_bank"            // |roll|, whole degrees
	PROBE_SPEED_KT                 = "speed_kt"                 // the Callouts_SpeedSource speed, whole knots
	PROBE_SPEED_LOW_KT             = "speed_low_kt"             // the same, only at or above CALLOUTS_LOW_SPEED_MIN_AGL_FT
	PROBE_ALTITUDE_SELECTED_DEV_FT = "altitude_selected_dev_ft" // |indicated - selected altitude|, whole feet, after capture

	BRIDGE_SELECTED_ALTITUDE_FT = "selected_altitude_ft" // posted by the HMI's altitude bug; 0 or missing = off

	CALLOUTS_INTERVAL              = time.Second
	CALLOUTS_LOW_SPEED_MIN_AGL_FT  = 300              // speed_low_kt only from here up: take-off and landing never say "low speed"
	CALLOUTS_ALTSEL_CAPTURE_FT     = 200              // within this of the selected altitude...
	CALLOUTS_ALTSEL_CAPTURE_TIME   = 10 * time.Second // ...for this long captures it
	CALLOUTS_IAS_STALE             = 3 * time.Second  // an airspeed older than this is not valid
	CALLOUTS_FT_PER_HPA            = 27.0             // the HMI's altimeter: BaroPressureAltitude + 27 * (QNH - 1013.25)
	CALLOUTS_SPEED_SOURCE_IAS      = "IAS"
	CALLOUTS_SPEED_SOURCE_IAS_GPS  = "IAS_GPS"
	CALLOUTS_SPEED_SOURCE_GPS      = "GPS"
	CALLOUTS_STANDARD_PRESSURE_HPA = 1013.25
)

// calloutProbes are the probes the callout loop owns, in publishing order.
var calloutProbes = []string{PROBE_ATTITUDE_BANK, PROBE_SPEED_KT, PROBE_SPEED_LOW_KT, PROBE_ALTITUDE_SELECTED_DEV_FT}

// isCalloutProbe tells if the probe is one of the callout loop's.
func isCalloutProbe(key string) bool {
	for _, p := range calloutProbes {
		if p == key {
			return true
		}
	}
	return false
}

// emsProbeLogged tells if a probe goes to the flight log's EMS table. The callout probes do
// not (voice-alerts.md decision 6): the callouts themselves are in the alerts table.
func emsProbeLogged(key string) bool {
	return !isCalloutProbe(key)
}

// calloutSpeedSourceValid tells if s is a value Callouts_SpeedSource takes.
func calloutSpeedSourceValid(s string) bool {
	return s == CALLOUTS_SPEED_SOURCE_IAS || s == CALLOUTS_SPEED_SOURCE_IAS_GPS || s == CALLOUTS_SPEED_SOURCE_GPS
}

// calloutInput is what one evaluation reads; each value comes with whether it is valid.
type calloutInput struct {
	enabled     bool
	airborne    bool // ground speed at or above terrainMinGroundSpeedKt(), the terrain gate
	bankDeg     float64
	bankOK      bool
	iasKt       float64
	iasOK       bool
	gsKt        float64
	gsOK        bool
	speedSource string
	aglFt       int
	aglOK       bool
	altitudeFt  float64 // indicated: the baro altitude on the HMI's QNH
	altitudeOK  bool
	selectedFt  float64 // 0 = no selected altitude
}

// calloutState is what the loop remembers between evaluations: the capture of the selected
// altitude, and what the EMS holds from the loop now.
type calloutState struct {
	selectedFt  float64
	withinSince time.Time // start of the present spell within CALLOUTS_ALTSEL_CAPTURE_FT, zero outside
	captured    bool
	published   map[string]float32
}

var callouts = calloutState{}

// calloutSpeed is the speed of the pilot's source (spoken-callouts.md): IAS, IAS with GPS
// ground speed while the IAS is not valid, or GPS ground speed always. Any other value of
// the setting reads as IAS.
func calloutSpeed(in calloutInput) (float64, bool) {
	switch in.speedSource {
	case CALLOUTS_SPEED_SOURCE_GPS:
		return in.gsKt, in.gsOK
	case CALLOUTS_SPEED_SOURCE_IAS_GPS:
		if in.iasOK {
			return in.iasKt, true
		}
		return in.gsKt, in.gsOK
	}
	return in.iasKt, in.iasOK
}

/*
calloutState.compute().

	The callout probes for one evaluation at now; a probe missing from the result is
	withdrawn. Nothing while the function is off or the aircraft is on the ground. The
	selected altitude deviation appears only once the altitude is captured: within
	CALLOUTS_ALTSEL_CAPTURE_FT for CALLOUTS_ALTSEL_CAPTURE_TIME since it was set, so that
	setting a new altitude far away says nothing. A change of the selected altitude, or
	switching it off, starts over. The capture is followed on the ground too.
*/
func (st *calloutState) compute(in calloutInput, now time.Time) map[string]float32 {
	out := make(map[string]float32)
	if in.selectedFt != st.selectedFt {
		st.selectedFt, st.withinSince, st.captured = in.selectedFt, time.Time{}, false
	}
	deviation := math.Abs(in.altitudeFt - in.selectedFt)
	switch {
	case in.selectedFt <= 0 || !in.altitudeOK:
		st.withinSince = time.Time{}
	case st.captured:
	case deviation <= CALLOUTS_ALTSEL_CAPTURE_FT:
		if st.withinSince.IsZero() {
			st.withinSince = now
		}
		st.captured = now.Sub(st.withinSince) >= CALLOUTS_ALTSEL_CAPTURE_TIME
	default:
		st.withinSince = time.Time{}
	}
	if !in.enabled || !in.airborne {
		return out
	}
	if in.bankOK {
		out[PROBE_ATTITUDE_BANK] = float32(math.Round(math.Abs(in.bankDeg)))
	}
	if speed, ok := calloutSpeed(in); ok {
		out[PROBE_SPEED_KT] = float32(math.Round(speed))
		if in.aglOK && in.aglFt >= CALLOUTS_LOW_SPEED_MIN_AGL_FT {
			out[PROBE_SPEED_LOW_KT] = float32(math.Round(speed))
		}
	}
	if st.captured && in.selectedFt > 0 && in.altitudeOK {
		out[PROBE_ALTITUDE_SELECTED_DEV_FT] = float32(math.Round(deviation))
	}
	return out
}

// publish hands the EMS the callout probes that changed, and withdraws the ones that no
// longer apply, which closes their rule's alert.
func (st *calloutState) publish(values map[string]float32) {
	if st.published == nil {
		st.published = make(map[string]float32)
	}
	changed := make(map[string]float32)
	var gone []string
	for _, key := range calloutProbes {
		v, ok := values[key]
		old, had := st.published[key]
		switch {
		case ok && (!had || old != v):
			changed[key] = v
			st.published[key] = v
		case !ok && had:
			gone = append(gone, key)
			delete(st.published, key)
		}
	}
	if len(changed) > 0 {
		ems.publishInternal(changed)
	}
	if len(gone) > 0 {
		ems.withdrawInternal(gone...)
	}
}

// readCalloutInput reads the situation, the settings, the terrain status and the bridge.
func readCalloutInput() (in calloutInput) {
	in.enabled = globalSettings.Callouts_Enabled
	in.speedSource = globalSettings.Callouts_SpeedSource

	mySituation.muGPS.Lock()
	gpsValid := isGPSValid()
	in.gsOK = isGPSGroundTrackValid()
	in.gsKt = mySituation.GPSGroundSpeed
	mySituation.muGPS.Unlock()
	in.airborne = gpsValid && in.gsKt >= terrainMinGroundSpeedKt()

	mySituation.muAttitude.Lock()
	in.bankOK = isAHRSValid()
	in.bankDeg = mySituation.AHRSRoll
	mySituation.muAttitude.Unlock()
	in.bankOK = in.bankOK && !math.IsNaN(in.bankDeg) && math.Abs(in.bankDeg) <= 180

	// 0 means no airspeed source. The unit's own pitot stamps the stratux clock; an
	// external board posting ias_mps to the bridge stamps the wall clock
	in.iasKt = float64(mySituation.IndicatedAirSpeed)
	stamp := mySituation.PitotLastMeasurementTime
	if globalStatus.AirspeedConnected {
		in.iasOK = !stamp.IsZero() && stratuxClock.Since(stamp) < CALLOUTS_IAS_STALE
	} else {
		in.iasOK = !stamp.IsZero() && time.Since(stamp) < CALLOUTS_IAS_STALE
	}
	in.iasOK = in.iasOK && in.iasKt > 0

	in.aglFt, in.aglOK = globalStatus.Terrain_AglFt, globalStatus.Terrain_AglValid

	qnh := float32(CALLOUTS_STANDARD_PRESSURE_HPA)
	if addonsBridge.bridgeDataMutex == nil {
		return in // the bridge is not started: no QNH, no selected altitude, no altitude
	}
	addonsBridge.bridgeDataMutex.Lock()
	if addonsBridge.bridgeFloatData != nil {
		if v, ok := addonsBridge.bridgeFloatData["qnh"]; ok && v >= 850 && v <= 1100 {
			qnh = v
		}
		if v, ok := addonsBridge.bridgeFloatData[BRIDGE_SELECTED_ALTITUDE_FT]; ok && v > 0 {
			in.selectedFt = float64(v)
		}
	}
	addonsBridge.bridgeDataMutex.Unlock()

	mySituation.muBaro.Lock()
	in.altitudeOK = isTempPressValid() && mySituation.BaroSourceType != BARO_TYPE_NONE && mySituation.BaroSourceType != BARO_TYPE_ADSBESTIMATE
	in.altitudeFt = float64(mySituation.BaroPressureAltitude) + CALLOUTS_FT_PER_HPA*(float64(qnh)-CALLOUTS_STANDARD_PRESSURE_HPA)
	mySituation.muBaro.Unlock()
	return in
}

// calloutsLoop evaluates the callout probes once a second while the EMS runs.
func (emsInstance *EMSStratuxPlugin) calloutsLoop() {
	ticker := time.NewTicker(CALLOUTS_INTERVAL)
	defer ticker.Stop()
	for emsInstance.emsIsSendingData {
		<-ticker.C
		callouts.publish(callouts.compute(readCalloutInput(), time.Now()))
	}
}

// ruleReadsOnlyCallouts tells if every probe of the rule is a callout probe.
func ruleReadsOnlyCallouts(rule EMSRule) bool {
	for _, p := range rule.ProbeNames {
		if !isCalloutProbe(p) {
			return false
		}
	}
	return len(rule.ProbeNames) > 0
}
