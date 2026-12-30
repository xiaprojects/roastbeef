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

	displaycmd.go: $RBCMD,NAV and SHOW from a serial input, a knob or an RB-12: a key or a
	screen for the displays with that name, or for those the pilot set as the default. RB-01
	only passes it on: its meaning is the keypad mapping of the pages
	(web/settings/keypad.json).
	rb-platform docs/display-control/interfaces.md
*/

package main

import (
	"log"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// displayLiveTimeout: a display silent for this long gets no key and is in no list. It
	// sends a heartbeat every 10 s.
	displayLiveTimeout = 25 * time.Second
	// navAfterOpen: a sender can have old presses in its buffer when its port is opened.
	navAfterOpen = time.Second
	// navMaxPerSecond: no hand turns a knob faster.
	navMaxPerSecond = 40
	// navMaxWaiting: with this many messages not yet sent to the displays a press is
	// dropped, not kept: pages that all move a second later are worse than one lost step.
	navMaxWaiting = 20
)

// navKeys is the key of the USB knob for each key of a NAV, and for the two page keys of an
// RB-12 the swipes of keypad.json.
var navKeys = map[string]string{"UP": "1", "DOWN": "3", "PUSH": "2", "A": "A", "B": "B", "C": "C", "D": "D",
	"PGPREV": "a", "PGNEXT": "b"}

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

// displayCommandKey is the key or the word for the pages of one NAV or SHOW of dev, or why it
// is dropped, and whether that is the first time for this port.
//
// Requirement: RB-HLR-DSP-125
func displayCommandKey(dev string, fields []string, now time.Time) (key, why string, first bool) {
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
	if len(fields) == 4 && fields[1] == "SHOW" {
		key = screenWord(fields[3])
	} else if len(fields) == 4 {
		key = navKeys[fields[3]]
	}
	switch {
	case now.Sub(p.opened) < navAfterOpen:
		why = "in the first second after the port was opened"
	case len(p.lines) >= navMaxPerSecond:
		why = "more than 40 lines in a second"
	case len(fields) != 4:
		why = "a field is missing or there is one too many"
	case key == "":
		why = "not a key or a screen"
	}
	if len(p.lines) < navMaxPerSecond {
		p.lines = append(p.lines, now)
	}
	first = !p.logged[why]
	p.logged[why] = true
	return key, why, first
}

// liveDisplay is a display that was heard in the last displayLiveTimeout.
type liveDisplay struct {
	id   string
	info displayInfo
}

// liveDisplays is every such display, sorted by id.
func liveDisplays(now time.Time) []liveDisplay {
	displaysMutex.Lock()
	defer displaysMutex.Unlock()
	list := []liveDisplay{}
	for id, d := range displaysSeen {
		if now.Sub(d.seen) < displayLiveTimeout {
			list = append(list, liveDisplay{id, d.info})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].id < list[j].id })
	return list
}

// commandDisplays is the displays that a command works, by id: those with that name, or with
// no name those set as the default. The only place that decides it: a name nobody has never
// becomes the default.
//
// Requirement: RB-HLR-DSP-120, RB-HLR-DSP-170
func commandDisplays(name string, now time.Time) []string {
	want := strings.ToLower(wireName(name))
	ids := []string{}
	for _, d := range liveDisplays(now) {
		if name == "" && d.info.Default || want != "" && strings.ToLower(wireName(d.info.Name)) == want {
			ids = append(ids, d.id)
		}
	}
	return ids
}

// handleDisplayCommand takes the fields of one checked $RBCMD of the serial input dev. Only
// NAV and SHOW are for RB-01. Never waits: the attitude can come on the same port.
//
// Requirement: RB-HLR-DSP-120, RB-HLR-DSP-125, RB-HLR-DSP-150
func handleDisplayCommand(dev string, fields []string, now time.Time) {
	if len(fields) < 2 || fields[1] != "NAV" && fields[1] != "SHOW" {
		return
	}
	key, why, first := displayCommandKey(dev, fields, now)
	if why != "" {
		if first {
			log.Printf("Display command: %s: dropped, %s\n", dev, why)
		}
		return
	}
	ids := commandDisplays(fields[2], now)
	if first {
		log.Printf("Display command: %s: the first one, for %d displays\n", dev, len(ids))
	}
	for _, id := range ids {
		// Not the source "remote": the Displays page ignores the knob keys of that one
		keypadUpdate.TrySendJSON(KeyEvent{Source: "device", TargetID: id, Key: key}, navMaxWaiting)
	}
}
