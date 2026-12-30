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

	controlport.go: the serial ports of the knobs (RB-11 with a knob, RB-12), from the
	displaycmd.go: $RBCMD,NAV from a serial input, a knob or an RB-12: a key for the displays
	the pilot set as the default. RB-01 only passes the key on: its meaning is the keypad
	mapping of the pages (web/settings/keypad.json).
	rb-platform docs/display-control/interfaces.md
*/

package main

import (
	"log"
	"sort"
	"sync"
	"time"
)

const (
	// displayDefaultTimeout: a default display silent for this long gets no key. It sends
	// a heartbeat every 10 s.
	displayDefaultTimeout = 25 * time.Second
	// navAfterOpen: a sender can have old presses in its buffer when its port is opened.
	navAfterOpen = time.Second
	// navMaxPerSecond: no hand turns a knob faster.
	navMaxPerSecond = 40
	// navMaxWaiting: with this many messages not yet sent to the displays a press is
	// dropped, not kept: pages that all move a second later are worse than one lost step.
	navMaxWaiting = 20
)

// navKeys is the key of the USB knob for each key of a NAV.
var navKeys = map[string]string{"UP": "1", "DOWN": "3", "PUSH": "2", "A": "A", "B": "B", "C": "C", "D": "D"}

// navPort is what is known of one serial input.
type navPort struct {
	opened time.Time   // stratuxClock
	lines  []time.Time // of the last second, at most navMaxPerSecond
	logged map[string]bool
}

// navMu guards navPorts. A leaf lock.
var (
	navMu    sync.Mutex
	navPorts = map[string]*navPort{}
)

// noteSerialOpened: dev was opened for reading now. A port never noted obeys nothing.
func noteSerialOpened(dev string, now time.Time) {
	navMu.Lock()
	defer navMu.Unlock()
	if p := navPorts[dev]; p != nil {
		p.opened, p.lines = now, nil
		return
	}
	navPorts[dev] = &navPort{opened: now, logged: map[string]bool{}}
}

// navAllowed is why a NAV of dev is dropped, "" if it is not, and whether that is the first
// time for this port.
//
// Requirement: RB-HLR-DSP-125
func navAllowed(dev string, fields []string, now time.Time) (why string, first bool) {
	navMu.Lock()
	defer navMu.Unlock()
	p := navPorts[dev]
	if p == nil {
		p = &navPort{opened: now, logged: map[string]bool{}}
		navPorts[dev] = p
	}
	for len(p.lines) > 0 && now.Sub(p.lines[0]) >= time.Second {
		p.lines = p.lines[1:]
	}
	switch {
	case now.Sub(p.opened) < navAfterOpen:
		why = "in the first second after the port was opened"
	case len(p.lines) >= navMaxPerSecond:
		why = "more than 40 lines in a second"
	case len(fields) != 4:
		why = "a field is missing or there is one too many"
	case navKeys[fields[3]] == "":
		why = "not a key"
	case fields[2] != "":
		why = "for a display by its name, not built yet"
	}
	if len(p.lines) < navMaxPerSecond {
		p.lines = append(p.lines, now)
	}
	first = !p.logged[why]
	p.logged[why] = true
	return why, first
}

// defaultDisplays is the displays that a command with no name works, by id. The only place
// that decides it.
//
// Requirement: RB-HLR-DSP-120
func defaultDisplays(now time.Time) []string {
	displaysMutex.Lock()
	defer displaysMutex.Unlock()
	ids := []string{}
	for id, d := range displaysSeen {
		if d.info.Default && now.Sub(d.seen) < displayDefaultTimeout {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// handleDisplayCommand takes the fields of one checked $RBCMD of the serial input dev. Only
// NAV is for RB-01. Never waits: the attitude can come on the same port.
//
// Requirement: RB-HLR-DSP-120, RB-HLR-DSP-125
func handleDisplayCommand(dev string, fields []string, now time.Time) {
	if len(fields) < 2 || fields[1] != "NAV" {
		return
	}
	why, first := navAllowed(dev, fields, now)
	if why != "" {
		if first {
			log.Printf("NAV: %s: dropped, %s\n", dev, why)
		}
		return
	}
	ids := defaultDisplays(now)
	if first {
		log.Printf("NAV: %s: the first key, for %d default displays\n", dev, len(ids))
	}
	for _, id := range ids {
		// Not the source "remote": the Displays page ignores the knob keys of that one
		keypadUpdate.TrySendJSON(KeyEvent{Source: "device", TargetID: id, Key: navKeys[fields[3]]}, navMaxWaiting)
	}
}
