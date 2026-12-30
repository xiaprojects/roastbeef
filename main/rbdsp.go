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
	healthy, and no value valid, because of it. RB-01 sends its own on the serial outputs.
	Fields: rb-platform docs/remote-commands.md, "The hello" (RBP-008).
*/

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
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
	// rbdspPeriod is the time between two hellos, of a device and of RB-01.
	rbdspPeriod = 10 * time.Second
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

// rbdspMu guards rbdspHellos, rbdspBoot and rbdspOutputs. A leaf lock: nothing else is taken under it.
var (
	rbdspMu     sync.Mutex
	rbdspHellos = map[string]rbdspHello{} // the last hello of each serial device
	rbdspBoot   = map[string]rbdspHello{} // the start texts of an RB-11 since its port was opened, if no hello came after them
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
	delete(rbdspBoot, dev)
}

// The two texts an RB-11 sends once, at its start. An older one, with no hello, says who it
// is only there: "RB-11-C3-GY91-GNSS-USB 1.0", "serial A1B2C3D4E5F6; reset reason 1".
var (
	bootImagePattern  = regexp.MustCompile(`^(RB-11-[A-Za-z0-9._-]+) ([A-Za-z0-9._-]+)$`)
	bootSerialPattern = regexp.MustCompile(`^serial ([A-Za-z0-9._-]+)[;,] reset reason `)
)

// applyBootText keeps the identity in a start text of dev; any other message is none.
//
// Requirement: RB-HLR-CMD-090
func applyBootText(dev string, m rbdiaMessage, now time.Time) {
	if m.component != "SYS" {
		return
	}
	image, serial := bootImagePattern.FindStringSubmatch(m.text), bootSerialPattern.FindStringSubmatch(m.text)
	if image == nil && serial == nil {
		return
	}
	rbdspMu.Lock()
	defer rbdspMu.Unlock()
	if image != nil { // the first of the two: a new start
		rbdspBoot[dev] = rbdspHello{Product: 11, Image: image[1], Version: image[2], Seen: now}
	} else if h, ok := rbdspBoot[dev]; ok {
		h.Serial = serial[1]
		rbdspBoot[dev] = h
	}
}

// forgetBootText: the port of dev was closed, so what is on it now is not known. The start
// texts come once and have no other end.
func forgetBootText(dev string) {
	rbdspMu.Lock()
	defer rbdspMu.Unlock()
	delete(rbdspBoot, dev)
}

// deviceBootText is the identity of dev from its start texts, and whether there is one.
func deviceBootText(dev string) (rbdspHello, bool) {
	rbdspMu.Lock()
	defer rbdspMu.Unlock()
	h, ok := rbdspBoot[dev]
	return h, ok
}

// ownHello is RB-01's own $RBDSP: product line 1, its software version and its uptime. It
// obeys no command.
//
// Requirement: RB-HLR-CMD-100
func ownHello(version string, uptime time.Duration) string {
	return appendNmeaChecksum(fmt.Sprintf("$RBDSP,%d,,%s,,,,,%d,,,,,,,1,0,,", rbdspProductRB01, rbdspText(version), int64(uptime.Seconds()))) + "\r\n"
}

// sendOwnHello puts the hello in the queue of each serial output that carries NMEA. Not
// sendNetFLARM: that reaches the UDP, TCP and Bluetooth clients too.
//
// Requirement: RB-HLR-CMD-100
func sendOwnHello() {
	msg := []byte(ownHello(stratuxVersion, time.Duration(stratuxClock.Milliseconds)*time.Millisecond))
	netMutex.Lock()
	defer netMutex.Unlock()
	for _, conn := range clientConnections {
		if out, ok := conn.(*serialConnection); ok && out.Capabilities()&(NETWORK_FLARM_NMEA|NETWORK_FLARM_NMEA_9600) != 0 {
			out.MessageQueue().Put(4, rbdspPeriod, msg) // after position, traffic and attitude
		}
	}
}

// serialHelloSender sends the own hello every rbdspPeriod.
func serialHelloSender() {
	for range time.NewTicker(rbdspPeriod).C {
		sendOwnHello()
	}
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
	Source    string `json:"source"` // "hello", "boot" (the start texts of an RB-11 with no hello) or "none"
	AgeMs     int64  `json:"ageMs"`  // since the last hello or the start texts, -1 while not available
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
	for _, d := range globalSettings.ControlSerialDevices { // the knobs
		ports[d.Device] = true
	}
	rbdspMu.Lock()
	for dev := range rbdspOutputs {
		ports[dev] = true
	}
	rbdspMu.Unlock()
	out := make([]serialDevice, 0, len(ports))
	for dev := range ports {
		d := serialDevice{Device: dev, Source: "none", AgeMs: -1, Groups: "0"}
		source := "hello"
		h, ok := deviceHello(dev, now)
		if !ok {
			source = "boot"
			h, ok = deviceBootText(dev)
		}
		if ok {
			d = serialDevice{
				Device: dev, Available: true, Source: source, AgeMs: now.Sub(h.Seen).Milliseconds(),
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

// handleDevicePortsGet is GET /devices/ports.
func handleDevicePortsGet(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	json.NewEncoder(w).Encode(serialPortNames())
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
