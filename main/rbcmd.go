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

	rbcmd.go: $RBCMD, a command from RB-01 to an RB device (RBP-008): a request goes in, and a
	ready line comes out, or why not. Pure: no port, no HTTP, no clock, no settings. It sends
	nothing. The commands are in rbcmd_catalogue.go, who may send them in rbcmd_gate.go.
*/

package main

import (
	"regexp"
	"slices"
	"strings"
)

const (
	rbcmdCustom  = "CUSTOM" // the class of a line that is not in the catalogue
	rbcmdLineMax = 82       // with checksum and CR LF
	rbcmdTextMax = 62       // of a $RBDIA
)

// rbcmdRequest is what the page asks: a free line, or a listed command with its values.
type rbcmdRequest struct {
	Target    string   `json:"target"` // device path
	Line      string   `json:"line"`   // free text, or
	Name      string   `json:"name"`   // a listed command
	Values    []string `json:"values"`
	Confirmed bool     `json:"confirmed"` // the pilot said yes to the dialog
	Raw       bool     `json:"raw"`       // send a listed command although a value is out of range. Refused for ARC, EMSBAR, EMSNUM
	Local     bool     `json:"-"`         // from the RB-01 screen; set by the server, never by the request
	Moving    string   `json:"-"`         // why the aircraft may be moving, "" on the ground; set by the server
}

type rbcmdDecision struct {
	Line   []byte // the whole line with checksum, CR LF; nil when refused
	Class  string // "A".."G", "CUSTOM"
	Flight bool   // may go while the aircraft moves
	Status int    // 200, or the HTTP status of the refusal: 403, 409, 422
	Reason string // why refused, or for 409 the text of the dialog
}

var rbcmdTypedChecksum = regexp.MustCompile(`\*[0-9A-Fa-f]{2}$`)

// rbcmdBody is the text between "$RBCMD," and the checksum, or why the request is no command. A
// checksum in a free line is dropped: the line gets a new one.
//
// Requirement: RB-HLR-CMD-030
func rbcmdBody(req rbcmdRequest) (body, why string) {
	body = strings.Join(append([]string{req.Name}, req.Values...), ",")
	if req.Line != "" {
		if req.Name != "" || len(req.Values) > 0 {
			return "", "Either a line or a listed command, not both."
		}
		body = rbcmdTypedChecksum.ReplaceAllString(strings.Trim(req.Line, " "), "")
		if strings.HasPrefix(body, "$") {
			rest, ok := strings.CutPrefix(body, "$RBCMD,")
			if !ok {
				return "", "Only $RBCMD can be sent."
			}
			body = rest
		}
	}
	for _, c := range []byte(body) {
		if c < 0x20 || c > 0x7E || strings.IndexByte(`$*!\^~`, c) >= 0 {
			return "", `Not allowed in a command: $ * ! \ ^ ~, line breaks and accented letters.`
		}
	}
	if name, _, _ := strings.Cut(body, ","); !rbcmdNamePattern.MatchString(name) {
		return "", "The command name must be 1 to 12 capital letters or digits, and begin with a letter."
	}
	if len("$RBCMD,"+body+"*hh\r\n") > rbcmdLineMax {
		return "", "The line is too long: 82 characters at most, with the checksum."
	}
	return body, ""
}

// rbcmdDecide says what happens to a request. hello nil: not available; model: what the user set, or "".
//
// Requirement: RB-HLR-CMD-030, RB-HLR-CMD-070
func rbcmdDecide(req rbcmdRequest, hello *rbdspHello, model string, networkAllowed bool) rbcmdDecision {
	refuse := func(class string, status int, reason string) rbcmdDecision {
		return rbcmdDecision{Class: class, Status: status, Reason: reason}
	}
	if rbcmdKnown == nil {
		return refuse(rbcmdCustom, 422, "RB-01 cannot read its list of commands.")
	}
	body, why := rbcmdBody(req)
	if why != "" {
		return refuse(rbcmdCustom, 422, why)
	}
	fields := strings.Split(body, ",")
	name, values := fields[0], fields[1:]
	product, version, groups := rbcmdDevice(hello, model)
	serial := ""
	if hello != nil {
		serial = hello.Serial
	}

	class, confirm, warning, flight := rbcmdCustom, true, "", false
	entries, listed := rbcmdKnown.matching(product, name, values)
	if listed {
		var entry *rbcmdEntry
		why = name + " does not know this value"
		for _, e := range entries { // several only when the device is not known
			w := e.refuse(values, serial)
			if w == "" {
				entry = e
				break
			}
			why = w
		}
		switch {
		case entry != nil:
			class, warning, flight = entry.Class, entry.Warning, rbcmdInFlight(entry)
			offered := entry.offeredTo(product, version, groups)
			confirm = entry.Confirm || !offered
			if warning == "" {
				warning = rbcmdWarnings[class]
			}
			if !offered {
				warning = strings.TrimSpace("The device did not say that it obeys this command. " + warning)
			}
		case !req.Raw || slices.ContainsFunc(entries, func(e *rbcmdEntry) bool { return e.Check != "" }):
			return refuse(class, 422, why+".")
		default: // out of the limits, and the pilot wants it: newer firmware can know more
			warning = "RB-01 thinks that this command is wrong: " + why + ". " + rbcmdWarnings[rbcmdCustom]
		}
	}

	line := appendNmeaChecksum("$RBCMD," + body)
	if status, reason := rbcmdGate(req, line, name, class, flight, confirm, warning, networkAllowed); status != 200 {
		return refuse(class, status, reason)
	}
	return rbcmdDecision{Line: []byte(line + "\r\n"), Class: class, Flight: flight, Status: 200}
}

// rbcmdClean is the text a device sends back to confirm a line: without its line ending, ','
// as ';', reserved and control characters as a space, cut at 62.
func rbcmdClean(line string) string {
	b := []byte(strings.TrimRight(line, "\r\n"))
	for i, c := range b {
		switch {
		case c == ',':
			b[i] = ';'
		case c < 0x20 || c > 0x7E || strings.IndexByte(`$*!\^~`, c) >= 0:
			b[i] = ' '
		}
	}
	return string(b[:min(len(b), rbcmdTextMax)])
}
