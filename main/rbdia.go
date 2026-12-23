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

	rbdia.go: $RBDIA, the diagnostic messages of a sensor node (RB-11) on the RB-SERIAL
	input, turned into alerts and notifications. Preliminary: for a person only, nothing
	in RB-01 decides from them whether data is valid
	(docs/integration/slave-nmea-display-format.md, section 5).
*/

package main

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

// $RBDIA levels, field 1
const (
	RBDIA_INFO    = 0
	RBDIA_WARNING = 1
	RBDIA_ERROR   = 2
)

const (
	rbdiaComponentMax = 5  // field 2: 1 to 5 capitals or digits
	rbdiaTextMax      = 62 // field 3, cut beyond
	// A component that changes its line at the same or a lower level within this time
	// raises the new one without sound: a node that reports a drifting number every 10 s
	// ("accelerometer 1.11 g", "1.12 g") would otherwise chime every 10 s.
	rbdiaSoundHold = 60 * time.Second
)

type rbdiaMessage struct {
	level     int
	component string
	text      string
}

// parseRBDIA reads the fields of a checked $RBDIA (fields[0] == "RBDIA"):
// level 0-2, component 1 to 5 capitals or digits, text. The sender writes a comma of the
// text as ';', but a comma that comes through anyway is kept, not taken for a field.
// An empty text, an unknown level or a bad component rejects the sentence.
func parseRBDIA(fields []string) (rbdiaMessage, bool) {
	if len(fields) < 4 || fields[0] != "RBDIA" {
		return rbdiaMessage{}, false
	}
	level, err := strconv.Atoi(strings.TrimSpace(fields[1]))
	if err != nil || level < RBDIA_INFO || level > RBDIA_ERROR {
		return rbdiaMessage{}, false
	}
	component := strings.TrimSpace(fields[2])
	if len(component) == 0 || len(component) > rbdiaComponentMax {
		return rbdiaMessage{}, false
	}
	for _, c := range component {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return rbdiaMessage{}, false
		}
	}
	text := strings.TrimSpace(strings.Join(fields[3:], ","))
	if text == "" {
		return rbdiaMessage{}, false
	}
	if len(text) > rbdiaTextMax {
		text = text[:rbdiaTextMax]
	}
	return rbdiaMessage{level: level, component: component, text: text}, true
}

// rbdiaAlert is the alert of one component: the last line it sent and its alert.
type rbdiaAlert struct {
	msg       rbdiaMessage
	id        int
	open      bool
	lastSound time.Time
}

var (
	rbdiaMutex  sync.Mutex
	rbdiaAlerts = map[string]*rbdiaAlert{}
)

// applyRBDIA raises the alert of a $RBDIA. Each component has one alert at a time:
//   - the same line again keeps its alert active and moves its end, with no sound;
//   - another line closes the old alert and raises a new one.
//
// The level picks the kind: an error is a warning alert (its sound, the balloon, the voice
// says "Warning"); a warning is a notification (the info sound, no voice); an info is
// listed and logged only, with no sound. Nothing closes an alert but the next line of its
// component: an EMS node reports a probe only when it changes, so silence is not recovery.
func applyRBDIA(m rbdiaMessage, now time.Time) {
	if !alerts.started() {
		return
	}
	rbdiaMutex.Lock()
	defer rbdiaMutex.Unlock()
	a := rbdiaAlerts[m.component]
	if a != nil && a.open && a.msg == m {
		if alerts.pushEvent(Alert{Id: a.id, Active: true}) >= 0 {
			return
		}
		// dropped from the list (RB-HLR-ALR-220): raise it again below
	}
	if a == nil {
		a = &rbdiaAlert{}
		rbdiaAlerts[m.component] = a
	} else if a.open {
		alerts.pushEvent(Alert{Id: a.id, Active: false})
	}
	escalation := a.msg.level < m.level
	sound := m.level > RBDIA_INFO && (escalation || a.lastSound.IsZero() || now.Sub(a.lastSound) >= rbdiaSoundHold)
	alert := Alert{Type: EVENT_TYPE_UNKOWN_INFO, Title: m.component + ": " + m.text, Timestamp: time.Now(), Active: true}
	if m.level == RBDIA_ERROR {
		alert.Type = EVENT_TYPE_UNKOWN_WARNING
	} else {
		alert = alert.withTts("")
	}
	if !sound {
		alert = alert.quiet()
	} else {
		a.lastSound = now
	}
	a.msg = m
	a.id = alerts.pushEvent(alert)
	a.open = a.id >= 0
	logInf("RBDIA %d %s: %s", m.level, m.component, m.text)
}
