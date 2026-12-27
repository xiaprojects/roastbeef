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

// Symptom: an EFB tunes the radio over UDP or BLE with the compact sentence, and the display
// shows the new frequency under the name of the previous station; a KRT2 is sent that name.
// Cause: ParsePMRRCCompact (autopilotudp.go:205) replaces the frequency in a copy of the
// current status and leaves its label.
// Authority: LabelActive and LabelStandby are the name of that frequency (radio.go:153, and
// 'U' MHz kHz name in docs/tech-debt/krt2-remote-interface.md).
// Issue: #285
func TestBugFlightCompactRadioCommandKeepsOldStationName(t *testing.T) {
	now := RadioStatus{FrequencyActive: "125.600", LabelActive: "Perugia", FrequencyStandby: "118.000", LabelStandby: "Valdera"}
	for _, c := range []struct{ sentence, frequency string }{{"$PMRRC00G4N29", "119.100"}, {"$PMRRC01G4N29", "119.100"}} {
		got, err := ParsePMRRCCompact(c.sentence, now)
		if err != nil {
			t.Fatal(err)
		}
		frequency, label, was := got.FrequencyActive, got.LabelActive, now.LabelActive
		if strings.HasPrefix(c.sentence, "$PMRRC01") {
			frequency, label, was = got.FrequencyStandby, got.LabelStandby, now.LabelStandby
		}
		if frequency != c.frequency {
			t.Fatalf("setup: %s gives %s, want %s", c.sentence, frequency, c.frequency)
		}
		if label == was {
			t.Errorf("%s: %s is named %q, the station of the previous frequency", c.sentence, frequency, label)
		}
	}
}

// Symptom: after a touch-and-go or a stop shorter than 60 s the logbook shows the flight as
// landed there while it goes on, and a power cut in flight leaves it so in the log.
// Cause: update() (hobbsmeter.go:275) writes the landed fields at the first second below the
// threshold and never clears them when the speed comes back (hobbsmeter.go:236).
// Authority: hobbsmeter.go:59 and docs/http-api.md, "The flight in progress is present with
// an empty landedTime".
// Issue: #294
func TestBugFlightHobbsTouchAndGoLeavesFlightLanded(t *testing.T) {
	m := &HobbsMeterStratuxPlugin{entries: make([]HobbsEntry, 0)}
	at := time.Date(2026, 9, 17, 10, 0, 0, 0, time.UTC)
	fly := func(seconds int, kmh float64) {
		for i := 0; i < seconds; i++ {
			m.update(hobbsSample{Valid: true, Accurate: true, Time: at, SpeedKmh: kmh, Lat: 45, Lon: 9, AltMeters: 100})
			at = at.Add(time.Second)
		}
	}
	fly(600, 150)
	fly(20, 30) // touch and go
	fly(600, 150)
	if len(m.entries) != 1 || !m.flying {
		t.Fatalf("setup: %d entries, flying %t; want one flight in progress", len(m.entries), m.flying)
	}
	if e := m.entries[0]; e.LandedTime != "" {
		t.Errorf("10 minutes after the touch-and-go, in flight: landedTime %q, want empty", e.LandedTime)
	}
}
