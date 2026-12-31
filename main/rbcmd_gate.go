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

	rbcmd_gate.go: who may send a command ($RBCMD, RBP-008), and what the pilot must confirm.
*/

package main

import "strings"

// What can go wrong, by class (docs/tech-debt/rbcmd-commands.md section 2). An entry of the
// catalogue can have a text of its own.
var rbcmdWarnings = map[string]string{
	"B":         "The altimeter setting of the display changes. A wrong one shows a wrong altitude.",
	"C":         "A stored correction changes. A wrong one gives a wrong attitude, heading, altitude, airspeed or engine temperature on every display that uses it, also after a power cycle.",
	"D":         "The device calibrates itself from what it measures now. Started at the wrong moment, the attitude, heading or airspeed is wrong afterwards.",
	"E":         "The device changes what it sends or listens to. RB-01 can lose its data.",
	"F":         "The device can be lost for the rest of the flight.",
	rbcmdCustom: "RB-01 does not know this command and cannot say what it does.",
}

// rbcmdInFlight: the command may go while the aircraft moves. Those that show, set the altimeter
// or read, the rate of the attitude, and the compass procedures that need flight (RBP-009-20).
//
// Requirement: RB-HLR-CMD-180
func rbcmdInFlight(e *rbcmdEntry) bool {
	switch e.Class {
	case "A", "B", "G":
		return true
	}
	switch e.key() {
	case "ATTRATE", "MAGCAL,START", "MAGCAL,ACCEPT", "MAGCAL,CANCEL", "MAGALIGN":
		return true
	}
	return false
}

func rbcmdOnGroundOnly(moving string) string {
	return "This command can be sent on the ground only: " + moving + "."
}

// rbcmdGate is the one place that decides whether a valid command may go: 200, or the HTTP
// status of the refusal and its reason. 403: not from the network. 409: ask the pilot first, the
// reason is the text of the question.
//
// flight: the command may go while the aircraft moves (rbcmdInFlight); a free line never does.
//
// Requirement: RB-HLR-CMD-040, RB-HLR-CMD-050, RB-HLR-CMD-070, RB-HLR-CMD-170
func rbcmdGate(req rbcmdRequest, line, name, class string, flight, confirm bool, warning string, networkAllowed bool) (int, string) {
	if !req.Local {
		if !networkAllowed {
			return 403, "Commands can be sent only from the screen of RB-01."
		}
		// By name too: with values RB-01 does not know, they are of class CUSTOM
		if class == "F" || name == "RESET" || name == "OFF" {
			return 403, name + " can be sent only from the screen of RB-01."
		}
	}
	if req.Moving != "" && !flight {
		return 403, rbcmdOnGroundOnly(req.Moving)
	}
	if (confirm || class != "A" && class != "G") && !req.Confirmed {
		if warning == "" {
			warning = rbcmdWarnings[class]
		}
		return 409, strings.TrimSpace("Send " + line + " to the device? " + warning)
	}
	return 200, ""
}
