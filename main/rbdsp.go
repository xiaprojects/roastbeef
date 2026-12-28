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

	rbdsp.go: $RBDSP, the hello an RB device (RB-02 family, RB-11) sends at its start and
	every 10 s: product, software version, serial number, firmware image. Kept per serial
	port and served by GET /devices for the settings page. It is never data: no source is
	healthy, and no value valid, because of it.
	Fields: rb-platform docs/remote-commands.md, "The hello" (RBP-008).
*/

package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// rbdspTimeout: a device is not available this long after its last hello, 3 periods.
	rbdspTimeout = 30 * time.Second
	// rbdspTextMax is the longest text field taken; the longest image name is about 40.
	rbdspTextMax = 64
	// rbdspProductRB01 is RB-01's own product line: its hello printed back by an RB-09.
	rbdspProductRB01 = 1
)

// rbdspHello is one $RBDSP.
type rbdspHello struct {
	Product                                int
	Version, Serial, Features, Chip, Image string // "" = not said
	Protocol                               int    // 0 = obeys no command
	Groups                                 uint32 // 0 = obeys no command
	Seen                                   time.Time
}

// rbdspText is a text field: letters, digits, '.', '-' and '_'. Anything else, or a text
// too long, is unknown.
func rbdspText(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > rbdspTextMax {
		return ""
	}
	for _, c := range s {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune(".-_", c)) {
			return ""
		}
	}
	return s
}

// parseRBDSP reads the fields of a checked $RBDSP (fields[0] == "RBDSP"). Only the product
// line, field 1, must be valid, and not RB-01's own. Any other field missing or unreadable
// is unknown; without a readable protocol version (15) or command groups (16) the device
// obeys no command.
//
// Requirement: RB-HLR-CMD-090
func parseRBDSP(fields []string) (rbdspHello, bool) {
	if len(fields) < 2 || fields[0] != "RBDSP" {
		return rbdspHello{}, false
	}
	field := func(i int) string {
		if i < len(fields) {
			return strings.TrimSpace(fields[i])
		}
		return ""
	}
	product, err := strconv.ParseUint(field(1), 10, 16)
	if err != nil || product == 0 || product == rbdspProductRB01 {
		return rbdspHello{}, false
	}
	h := rbdspHello{
		Product:  int(product),
		Version:  rbdspText(field(3)),
		Features: rbdspText(field(4)),
		Serial:   rbdspText(field(5)),
		Chip:     rbdspText(field(17)),
		Image:    rbdspText(field(18)),
	}
	if p, err := strconv.ParseUint(field(15), 10, 16); err == nil {
		h.Protocol = int(p)
	}
	if g, err := strconv.ParseUint(field(16), 16, 32); err == nil && h.Protocol > 0 {
		h.Groups = uint32(g)
	}
	return h, true
}

// rbdspMu guards rbdspHellos and rbdspOutputs. A leaf lock: nothing else is taken under it.
var (
	rbdspMu     sync.Mutex
	rbdspHellos = map[string]rbdspHello{} // the last hello of each serial device
	// rbdspOutputs is the names in globalSettings.SerialOutputs, a map its writers change
	// with no lock: GET /devices must not walk it.
	rbdspOutputs = map[string]bool{}
)

// applyRBDSP keeps the hello dev has just sent.
func applyRBDSP(dev string, h rbdspHello, now time.Time) {
	h.Seen = now
	rbdspMu.Lock()
	defer rbdspMu.Unlock()
	rbdspHellos[dev] = h
}

// noteSerialOutput adds a serial output port to those GET /devices lists.
func noteSerialOutput(dev string) {
	rbdspMu.Lock()
	defer rbdspMu.Unlock()
	rbdspOutputs[dev] = true
}

// deviceHello is the last hello of dev, and whether it is less than 30 s old.
//
// Requirement: RB-HLR-CMD-090
func deviceHello(dev string, now time.Time) (rbdspHello, bool) {
	rbdspMu.Lock()
	defer rbdspMu.Unlock()
	h, ok := rbdspHellos[dev]
	return h, ok && now.Sub(h.Seen) < rbdspTimeout
}

// serialDevice is one entry of GET /devices. While not Available every value is empty: an
// old identity is never sent.
type serialDevice struct {
	Device    string `json:"device"`
	Available bool   `json:"available"`
	Source    string `json:"source"` // "hello", or "none"
	AgeMs     int64  `json:"ageMs"`  // since the last hello, -1 while not available
	Product   int    `json:"product"`
	Version   string `json:"version"`
	Serial    string `json:"serial"`
	Features  string `json:"features"`
	Protocol  int    `json:"protocol"`
	Groups    string `json:"groups"` // hexadecimal
	Chip      string `json:"chip"`
	Image     string `json:"image"`
}

// serialDevices is every configured serial port, sorted, with what is connected to it.
func serialDevices(now time.Time) []serialDevice {
	ports := map[string]bool{}
	for _, dev := range attitudeSerialInputs() {
		ports[dev] = true
	}
	rbdspMu.Lock()
	for dev := range rbdspOutputs {
		ports[dev] = true
	}
	rbdspMu.Unlock()
	out := make([]serialDevice, 0, len(ports))
	for dev := range ports {
		d := serialDevice{Device: dev, Source: "none", AgeMs: -1, Groups: "0"}
		if h, ok := deviceHello(dev, now); ok {
			d = serialDevice{
				Device: dev, Available: true, Source: "hello", AgeMs: now.Sub(h.Seen).Milliseconds(),
				Product: h.Product, Version: h.Version, Serial: h.Serial, Features: h.Features,
				Protocol: h.Protocol, Groups: strings.ToUpper(strconv.FormatUint(uint64(h.Groups), 16)),
				Chip: h.Chip, Image: h.Image,
			}
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Device < out[j].Device })
	return out
}

// handleDevicesGet is GET /devices.
func handleDevicesGet(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	js, err := json.Marshal(serialDevices(stratuxClock.Time))
	if err != nil {
		log.Printf("GET /devices: %s\n", err.Error())
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Write(js)
}
