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

	displaystatus.go: $RBSTA,DSP, the list of the connected displays for an RB-12, and what
	the keypad mapping of the pages (settings/keypad.json) says about their screens.
	rb-platform docs/display-control/interfaces.md, parts B to D
*/

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	displayStatusPeriod  = 2 * time.Second
	displayStatusLook    = 250 * time.Millisecond // a change goes within 500 ms
	displayStatusMax     = 8                      // displays in the list
	displayStatusTextMax = 16                     // characters of a page that has no code
	rbdspProductRB12     = 12
)

// displayScreens is each screen of a SHOW with its word in keypad.json. When two words open
// one page, the first here is its name.
var displayScreens = []struct{ code, word string }{
	{"HOM", "A"}, {"ATT", "attitude"}, {"SPD", "speed"}, {"ALT", "altimeter"}, {"TRN", "turnslip"},
	{"TRK", "heading"}, {"VAR", "variometer"}, {"GMT", "gmeter"}, {"MAP", "map"}, {"RDR", "radar"},
	{"CLK", "timers"}, {"CHK", "checklist"}, {"EMS", "ems"}, {"SYN", "synthview"}, {"AFD", "airfields"},
	{"COM", "radio"},
}

// screenWord is the word of the keypad mapping for a screen of SHOW, "" if there is none.
func screenWord(code string) string {
	for _, s := range displayScreens {
		if s.code == code {
			return s.word
		}
	}
	return ""
}

// wireName is the name of a display as it goes on the wire: letters, digits, space, '.', '-'
// and '_', any other character one '_'.
func wireName(name string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune(" .-_", c) {
			return c
		}
		return '_'
	}, strings.TrimSpace(name))
}

// keypadPages is the part of settings/keypad.json that says which page a word opens.
type keypadPages map[string]map[string]struct {
	Href string `json:"href"`
}

func parseKeypadPages(buf []byte) (keypadPages, error) {
	var file struct {
		Keypad map[string]json.RawMessage `json:"keypad"`
	}
	if err := json.Unmarshal(buf, &file); err != nil {
		return nil, err
	}
	pages := keypadPages{}
	for _, table := range []string{"directKey", "directKeyLandscape", "directKeyPortrait", "directKeySquare"} {
		entry := pages[table]
		if raw, ok := file.Keypad[table]; ok {
			if err := json.Unmarshal(raw, &entry); err != nil {
				return nil, err
			}
			pages[table] = entry
		}
	}
	return pages, nil
}

// displayShape is whichKeywordIsForThisDisplay() of web/RB-01/js/global.js.
func displayShape(width, height int) string {
	switch {
	case width <= 0 || height <= 0:
		return ""
	case float64(width) > float64(height)*1.1:
		return "Landscape"
	case float64(height) > float64(width)*1.1:
		return "Portrait"
	}
	return "Square"
}

// screen is the code of the page a display shows, or the page's own name if it has none.
func (k keypadPages) screen(d displayInfo) string {
	page := strings.SplitN(d.Page, "?", 2)[0]
	if page == "" || page == "#" {
		page = "#/"
	}
	// The table for its shape is what a word opens there. A page touched open can be in the
	// table for all shapes only
	for _, table := range []string{"directKey" + displayShape(d.Width, d.Height), "directKey"} {
		for _, s := range displayScreens {
			if href := k[table][s.word].Href; href != "" && href == page {
				return s.code
			}
		}
	}
	return cutText(wireName(strings.TrimPrefix(page, "#/")), displayStatusTextMax)
}

// displayStatusLines is the list of the displays heard in the last 25 s, with no checksum
// yet: those with a name first, at most displayStatusMax.
//
// Requirement: RB-HLR-DSP-160, RB-HLR-DSP-165
func displayStatusLines(k keypadPages, now time.Time) []string {
	list := liveDisplays(now)
	sort.SliceStable(list, func(i, j int) bool {
		a, b := wireName(list[i].info.Name), wireName(list[j].info.Name)
		if (a == "") != (b == "") {
			return a != ""
		}
		return strings.ToLower(a) < strings.ToLower(b)
	})
	if len(list) > displayStatusMax {
		list = list[:displayStatusMax]
	}
	if len(list) == 0 {
		return []string{"$RBSTA,DSP,0,0,,,"}
	}
	lines := make([]string, len(list))
	for i, d := range list {
		isDefault := 0
		if d.info.Default {
			isDefault = 1
		}
		lines[i] = fmt.Sprintf("$RBSTA,DSP,%d,%d,%s,%s,%d", i+1, len(list), wireName(d.info.Name), k.screen(d.info), isDefault)
	}
	return lines
}

// displayStatusPort is what went to one RB-12.
type displayStatusPort struct {
	sent string // the lines
	at   time.Time
	busy sync.Mutex // held while its port takes the lines
}

// displayStatusStep sends the list to the port of each RB-12, if it changed or the last one
// is 2 s old. A port that does not take its lines misses the next ones and holds up nobody.
//
// Requirement: RB-HLR-DSP-160
func displayStatusStep(k func() keypadPages, ports map[string]*displayStatusPort, now time.Time) {
	for _, dev := range controlOpenPorts() {
		h, ok := deviceHello(dev, now)
		if !ok || h.Product != rbdspProductRB12 {
			delete(ports, dev)
			continue
		}
		lines := displayStatusLines(k(), now)
		p := ports[dev]
		if p == nil {
			p = &displayStatusPort{}
			ports[dev] = p
		}
		text := strings.Join(lines, "\n")
		if text == p.sent && now.Sub(p.at) < displayStatusPeriod || !p.busy.TryLock() {
			continue
		}
		p.sent, p.at = text, now
		go func(dev string) {
			defer p.busy.Unlock()
			for _, line := range lines {
				if controlWrite(dev, line) != nil {
					return // pulled: controlSerialStep sees it
				}
			}
		}(dev)
	}
}

// keypadPagesReader reads settings/keypad.json again when the pilot has changed it. While it
// cannot be read the last good one stays.
func keypadPagesReader(path string) func() keypadPages {
	var pages keypadPages
	var read os.FileInfo
	return func() keypadPages {
		info, err := os.Stat(path)
		if err != nil || read != nil && info.ModTime().Equal(read.ModTime()) && info.Size() == read.Size() {
			return pages
		}
		read = info
		buf, err := os.ReadFile(path)
		if err == nil {
			var p keypadPages
			if p, err = parseKeypadPages(buf); err == nil {
				pages = p
			}
		}
		if err != nil {
			log.Printf("Displays: %s: %s\n", path, err.Error())
		}
		return pages
	}
}

// displayStatusSender looks every displayStatusLook.
func displayStatusSender() {
	pages := keypadPagesReader(STRATUX_WWW_DIR + "settings/keypad.json")
	ports := map[string]*displayStatusPort{}
	for range time.Tick(displayStatusLook) {
		displayStatusStep(pages, ports, stratuxClock.Time)
	}
}
