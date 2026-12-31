/*
	bughunt_flight_test.go: bugs found on 2026-12-26 in the flight functions. Every test
	asserts the correct behaviour and fails until its bug is fixed.
*/

package main

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// Symptom: the external navigator is lost in the climb and RB takes over direct to its
// destination. Once the aircraft is 1100 ft higher, the G5 and the HSI show a descent path to
// 1000 ft above the altitude at which the link was lost, whatever the field elevation.
// Cause: parseAndManageGPRMB (autopilotudp.go:348) stores the aircraft's own altitude as the
// destination's Ele, which vnavSolution takes for the field elevation.
// Authority: docs/integration/nmea-navigation-output.md 6.1, "Ele == 0 means no altitude
// (fail-safe)": $GPRMB carries no altitude, so VNAV must stay inactive.
// Issue: #268
// Covers: RB-HLR-NAV-050
func TestBugFlightExternalTakeOverHasNoVnav(t *testing.T) {
	if !inChild(t) {
		return
	}
	bugFlightAutopilot()
	mySituation.GPSAltitudeMSL = 1000
	parseAndManageGPRMB(appendNmeaChecksum("$GPRMB,A,0.00,L,LIQQ,LIPE,4320.0000,N,01208.2000,E,8.9,000.0,100.0,V"))

	mySituation.GPSAltitudeMSL = 4500 // the climb went on
	autopilot.autopilotStep(time.Now().Add(4 * time.Second))
	g := autopilot.status.GPRMB
	if autopilot.status.External || g.Status != GPRMB_STATUS_OK || g.WaypointDest != "LIPE" {
		t.Fatalf("setup: RB did not take over direct to LIPE: %+v", autopilot.status)
	}
	if g.Vnav.Active || g.Vnav.VsToWptFpm != nil {
		t.Errorf("no altitude is known for LIPE, but VNAV guides a descent: %s",
			strings.TrimSpace(makePGRMHString(pgrmhFromSolution(g))))
	}
}

func bugFlightAutopilot() {
	netMutex, avoidLoopBackMutex, avoidLoopBackMap = &sync.Mutex{}, &sync.Mutex{}, make(map[string]time.Time)
	clientConnections = map[string]connection{}
	autopilot.waypointsDataMutex = &sync.Mutex{}
	autopilotUpdate = NewUIBroadcaster()
	globalSettings.Autopilot_Enabled = true
	globalStatus.GPS_connected = true
	mySituation.GPSFixQuality, mySituation.GPSLastFixLocalTime = 1, stratuxClock.Time.Add(time.Hour)
	mySituation.GPSLatitude, mySituation.GPSLongitude, mySituation.GPSAltitudeMSL = 43.1853, 12.1367, 3500
	mySituation.GPSGroundSpeed, mySituation.GPSTrueCourse = 100, 0
	mySituation.GPSVerticalAccuracy = 5
}
