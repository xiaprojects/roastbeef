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

	rbcmd_targets.go: the serial ports that can take a command ($RBCMD, RBP-008), and how to write
	to each. A target is a port of the settings: a serial output, a remote sensor, a knob or
	RB-12. The GPS receiver, the radios and every network and Bluetooth client are none.
*/

package main

import (
	"errors"
	"sort"
	"time"
)

const (
	// Before everything in the queue, and past the filters of collectMessages (network.go)
	rbcmdQueuePriority = -100
	// A command not on the wire by then is dropped, and not sent late
	rbcmdQueueMaxAge = 2 * time.Second
)

// rbcmdTarget is one port. The identity of its device is in GET /devices, with the same path.
type rbcmdTarget struct {
	Id       string `json:"id"` // the path in the settings
	Label    string `json:"label"`
	Open     bool   `json:"open"`
	Held     bool   `json:"held"`     // a firmware install has it
	ReadBack bool   `json:"readBack"` // RB-01 reads the messages of the device, so an answer is seen
	write    func(line []byte) error
}

// rbcmdTargets is every port of the settings, once, sorted by path. A path in two lists is
// written where it is open, a serial output through its queue first: one line stays whole.
//
// Requirement: RB-HLR-CMD-010
func rbcmdTargets() []rbcmdTarget {
	found := map[string]*rbcmdTarget{}
	add := func(dev, label string, open, readBack bool, write func([]byte) error) {
		t := found[dev]
		if t == nil {
			t = &rbcmdTarget{Id: dev, Label: label + " " + dev, Held: serialHeld(dev)}
			found[dev] = t
		}
		if open && !t.Open {
			t.Open, t.write = true, write
		}
		t.ReadBack = t.ReadBack || open && readBack
	}

	rbdspMu.Lock()
	outputs := make([]string, 0, len(rbdspOutputs))
	for dev := range rbdspOutputs {
		outputs = append(outputs, dev)
	}
	rbdspMu.Unlock()
	netMutex.Lock()
	for _, dev := range outputs {
		conn, open := clientConnections[dev].(*serialConnection)
		add(dev, "Serial output", open, open && validSerialInputProtocol(conn.InputProtocol) != SERIAL_INPUT_NONE,
			func(line []byte) error {
				conn.MessageQueue().Put(rbcmdQueuePriority, rbcmdQueueMaxAge, line)
				return nil
			})
	}
	netMutex.Unlock()

	for dev := range remoteReadDevices() {
		out, open := remoteWriter(dev)
		add(dev, "Remote sensor", open, true, func(line []byte) error {
			if out == nil {
				return errors.New("RB-01 can only read this port")
			}
			return out.write(line)
		})
	}
	for _, d := range globalSettings.ControlSerialDevices {
		controlMu.Lock()
		c := controlPorts[d.Device]
		controlMu.Unlock()
		add(d.Device, "Knob or RB-12", c != nil, true, func(line []byte) error { return c.out.write(line) })
	}

	targets := make([]rbcmdTarget, 0, len(found))
	for _, t := range found {
		targets = append(targets, *t)
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Id < targets[j].Id })
	return targets
}
