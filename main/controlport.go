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
	setting ControlSerialDevices. A knob is silent most of the time and is no sensor: its
	port stays open through silence, and nothing it sends is flight data.
*/

package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/xiaprojects/serial"
)

// controlSerialRetry is the period between tries to open a knob that does not open.
const controlSerialRetry = 2 * time.Second

// controlPort is one open knob.
type controlPort struct {
	port  *serial.Port // read
	outMu sync.Mutex   // guards out, never held for long: a write does not wait
	out   int          // the same port for writing, not blocking; -1 when closed
	baud  int
	done  chan struct{} // closed when its reader has ended and the port is closed
}

// controlSeen is what a knob has sent since start.
type controlSeen struct {
	last      time.Time // stratuxClock
	sentences int64
}

// ControlDeviceStatus is one knob of the settings in /status (ControlDevices), once a second.
type ControlDeviceStatus struct {
	Device    string // the path in the settings
	Opened    bool   // open now
	UsedBy    string // why it is not opened: who has the port, "" = nobody
	AgeMs     int64  // since its last valid sentence, -1 never. A knob is silent until it is used
	Sentences int64  // $RB... sentences with a valid checksum since start
}

// controlMu guards controlPorts and controlHeard. A leaf lock, never held during a write.
var (
	controlMu    sync.Mutex
	controlPorts = map[string]*controlPort{}
	controlHeard = map[string]controlSeen{}
)

// gpsPortNames are the names by which the GPS search knows a receiver (gps.go). Not
// /dev/serialin: udev gives that name to every ESP32, a knob too.
var gpsPortNames = []string{"/dev/ublox9", "/dev/ublox8", "/dev/ublox7", "/dev/ublox6", "/dev/prolific0",
	"/dev/softrf_dongle", "/dev/serial0"}

// controlPortTaken is the other function whose settings have the port of dev, by any of
// its names, "" if none. That one keeps it: two readers take each other's bytes.
//
// Requirement: RB-HLR-DSP-140
func controlPortTaken(dev string) string {
	port := realPort(dev)
	has := func(names ...string) bool {
		for _, n := range names {
			if n != "" && realPort(n) == port {
				return true
			}
		}
		return false
	}
	if has(attitudeSerialInputs()...) {
		return "Remote Sensors"
	}
	if has(globalSettings.FlarmSerialInDevice) {
		return "FLARM input"
	}
	if has(gpsPortNames...) || globalSettings.GpsManualConfig && has(globalSettings.GpsManualDevice) {
		return "GPS"
	}
	rbdspMu.Lock()
	outputs := make([]string, 0, len(rbdspOutputs))
	for o := range rbdspOutputs {
		outputs = append(outputs, o)
	}
	rbdspMu.Unlock()
	if has(outputs...) {
		return "serial output"
	}
	return ""
}

// controlReadDevices is every knob RB-01 is to have open, with its baud, and for the others
// who has the port.
func controlReadDevices() (want map[string]int, taken map[string]string) {
	want, taken = map[string]int{}, map[string]string{}
	ports := map[string]bool{}
	for _, d := range globalSettings.ControlSerialDevices {
		port := realPort(d.Device)
		if by := controlPortTaken(d.Device); by != "" {
			taken[d.Device] = by
		} else if ports[port] {
			taken[d.Device] = "another knob of the list"
		} else if serialHeld(d.Device) {
			taken[d.Device] = "firmware install"
		} else {
			ports[port] = true
			want[d.Device] = d.Baud
			if d.Baud <= 0 {
				want[d.Device] = 115200
			}
		}
	}
	return want, taken
}

// gpsMayOpen: dev is free for the GPS search: no firmware install, remote sensor or knob
// has it.
func gpsMayOpen(dev string) bool {
	return !serialHeld(dev) && !gpsPortIsRemote(dev) && !gpsPortIsControl(dev)
}

// gpsPortIsControl: dev, by any of its names, is the port of a knob. The GPS search must
// not open it.
//
// Requirement: RB-HLR-DSP-135
func gpsPortIsControl(dev string) bool {
	port := realPort(dev)
	for _, d := range globalSettings.ControlSerialDevices {
		if realPort(d.Device) == port {
			return true
		}
	}
	return false
}

// handleControlLine takes one line of the knob dev. Only its messages are used ($RBCMD,
// $RBDSP, $RBDIA): attitude, air, engine and GNSS sentences are dropped, and it is no source.
//
// Requirement: RB-HLR-DSP-135
func handleControlLine(dev, line string, now time.Time) {
	for _, msg := range strings.Split(line, "$") {
		if _, ok := validateNMEAChecksum("$" + msg); ok && strings.HasPrefix(msg, "RB") {
			controlMu.Lock()
			s := controlHeard[dev]
			s.last, s.sentences = now, s.sentences+1
			controlHeard[dev] = s
			controlMu.Unlock()
		}
	}
	handleSerialMessages(dev, line, now)
}

// openControlPort opens the knob dev, for reading and writing, and reads it until the port
// is gone or closed. Silence does not end it.
//
// Requirement: RB-HLR-DSP-130
func openControlPort(dev string, baud int) (*controlPort, error) {
	// ReadTimeout is for reads only: the reader can then see that the port is gone
	p, err := serial.OpenPort(&serial.Config{Name: dev, Baud: baud, ReadTimeout: serialInputReadTimeout})
	if err != nil {
		return nil, err
	}
	node, err := os.Stat(dev)
	if err != nil {
		p.Close()
		return nil, err
	}
	noteSerialOpened(dev, stratuxClock.Time)
	// For writing, a second handle that never blocks: a write that waits for a device that has
	// stopped reading would keep p.Close(), and with it every other knob, waiting too
	out, err := syscall.Open(dev, syscall.O_WRONLY|syscall.O_NOCTTY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		p.Close()
		return nil, err
	}
	c := &controlPort{port: p, out: out, baud: baud, done: make(chan struct{})}
	go func() {
		defer close(c.done)
		defer p.Close()
		defer c.closeOut()
		defer forgetBootText(dev)
		var pending []byte
		err := serialInputLoop(p, func() bool {
			// Pulled and plugged again between two reads, the name is back but is another node
			now, err := os.Stat(dev)
			return err != nil || !os.SameFile(node, now)
		}, func(data []byte) {
			pending, _ = serialInputConsume(data, pending, nil, func(line string) {
				handleControlLine(dev, line, stratuxClock.Time)
			})
		})
		if err != nil {
			log.Printf("Knob %s: read error: %s\n", dev, err.Error())
		}
	}()
	return c, nil
}

func (c *controlPort) closeOut() {
	c.outMu.Lock()
	defer c.outMu.Unlock()
	syscall.Close(c.out)
	c.out = -1
}

// controlOpenPorts is the knobs and RB-12 with an open port, sorted.
func controlOpenPorts() []string {
	controlMu.Lock()
	defer controlMu.Unlock()
	devs := make([]string, 0, len(controlPorts))
	for dev := range controlPorts {
		devs = append(devs, dev)
	}
	sort.Strings(devs)
	return devs
}

// controlWrite writes one sentence, with no checksum yet ("$RBSTA,DSP,0"), to the knob dev.
// Never waits: if the port has no room for all of it the sentence is lost, and the error says so.
func controlWrite(dev, sentence string) error {
	controlMu.Lock()
	c := controlPorts[dev]
	controlMu.Unlock()
	if c == nil {
		return fmt.Errorf("%s is not open", dev)
	}
	c.outMu.Lock()
	defer c.outMu.Unlock()
	if c.out < 0 {
		return fmt.Errorf("%s is closed", dev)
	}
	line := []byte(appendNmeaChecksum(sentence) + "\r\n")
	n, err := syscall.Write(c.out, line)
	if err == nil && n < len(line) {
		err = syscall.EAGAIN // the receiver drops the half line: no checksum
	}
	return err
}

// controlSerialStep opens every knob of the settings that is not open, closes those no
// longer there or with a new baud, and gives the status. tried is when each was last tried.
func controlSerialStep(now time.Time, tried map[string]time.Time) []ControlDeviceStatus {
	want, taken := controlReadDevices()
	controlMu.Lock()
	open := map[string]*controlPort{}
	for dev, c := range controlPorts {
		select {
		case <-c.done:
			log.Printf("Knob: %s closed\n", dev)
			delete(controlPorts, dev)
		default:
			open[dev] = c
		}
	}
	controlMu.Unlock()
	for dev, c := range open {
		if baud, ok := want[dev]; !ok || baud != c.baud {
			c.port.Close() // the reader sees it and ends
		}
	}
	for dev, baud := range want {
		if t := tried[dev]; open[dev] != nil || !t.IsZero() && now.Sub(t) < controlSerialRetry {
			continue
		}
		if _, err := os.Stat(dev); err != nil {
			continue // not plugged in
		}
		if portUser(realPort(dev)) != "" {
			taken[dev] = "another function" // a radio, or the GPS search until it gives up
			continue
		}
		tried[dev] = now
		c, err := openControlPort(dev, baud)
		if err != nil {
			log.Printf("Knob: cannot open %s @ %d: %s\n", dev, baud, err.Error())
			continue
		}
		log.Printf("Knob: connected on %s @ %d\n", dev, baud)
		open[dev] = c
		controlMu.Lock()
		controlPorts[dev] = c
		controlMu.Unlock()
	}
	status := make([]ControlDeviceStatus, 0, len(globalSettings.ControlSerialDevices))
	controlMu.Lock()
	defer controlMu.Unlock()
	for _, d := range globalSettings.ControlSerialDevices {
		s := controlHeard[d.Device]
		status = append(status, ControlDeviceStatus{Device: d.Device, Opened: open[d.Device] != nil && want[d.Device] != 0,
			UsedBy: taken[d.Device], AgeMs: ageMsOrNever(s.last), Sentences: s.sentences})
	}
	return status
}

func controlSerialManager() {
	tried := map[string]time.Time{}
	for range time.Tick(time.Second) {
		globalStatus.ControlDevices = controlSerialStep(stratuxClock.Time, tried)
	}
}

// serialPortNames are the USB serial ports by the names that stay the same in another
// socket, for the settings page.
func serialPortNames() []string {
	names, _ := filepath.Glob("/dev/serial/by-id/*")
	if names == nil {
		names = []string{}
	}
	sort.Strings(names)
	return names
}
