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

	rbcmd_journal.go: what happened to each command sent ($RBCMD, RBP-008): the last 100, the
	answer of the device, and the row in the flight log.
*/

package main

import (
	"log"
	"strings"
	"sync"
	"time"
)

const (
	rbcmdHistoryMax  = 100
	rbcmdAnswersMax  = 20
	rbcmdMinInterval = 250 * time.Millisecond // between two commands to one port: an RB-11 holds one line
	rbcmdConfirmTime = 2 * time.Second        // for the device to send the line back
	rbcmdAnswerTime  = 5 * time.Second        // its other messages belong to the command until then
)

// The result of a command
const (
	rbcmdSent        = "sent"         // written, the device can still answer
	rbcmdConfirmed   = "confirmed"    // the device understood it; not: it is done
	rbcmdNoAnswer    = "no answer"    // it may or may not have acted
	rbcmdNotReadable = "not readable" // RB-01 does not read this port
	rbcmdFailed      = "failed"       // not written
)

// rbcmdRecord is one command in GET /rbcmd/history. A serial number is cut to its last 4 characters.
type rbcmdRecord struct {
	Id      int       `json:"id"`
	Time    time.Time `json:"time"`
	Target  string    `json:"target"`
	Line    string    `json:"line"`
	Class   string    `json:"class"`
	Result  string    `json:"result"`
	Reason  string    `json:"reason"`
	Answers []string  `json:"answers"`

	confirm string    // the text the device sends back
	serials []string  // typed serial numbers, not to be shown
	at      time.Time // stratuxClock
}

// rbcmdMu guards the history. A leaf lock.
var (
	rbcmdMu      sync.Mutex
	rbcmdHistory []*rbcmdRecord // the oldest first
	rbcmdLastId  int
	rbcmdLast    = map[string]time.Time{} // of each port
)

// rbcmdSerials is the serial numbers in a line: the values of RESET and OFF that can be one.
func rbcmdSerials(line string) (serials []string) {
	body, _, _ := strings.Cut(strings.TrimPrefix(line, "$RBCMD,"), "*")
	fields := strings.Split(body, ",")
	if fields[0] != "RESET" && fields[0] != "OFF" {
		return nil
	}
	for _, v := range fields[1:] {
		if len(v) > 4 {
			serials = append(serials, v)
		}
	}
	return serials
}

func rbcmdHideSerials(text string, serials []string) string {
	for _, s := range serials {
		text = strings.ReplaceAll(text, s, "..."+s[len(s)-4:])
	}
	return text
}

// rbcmdBegin puts a command in the history before it is written: the answer can come at
// once. nil: less than rbcmdMinInterval after the one before to this port.
func rbcmdBegin(target, line, class string, readBack bool, now time.Time) *rbcmdRecord {
	line = strings.TrimSpace(line)
	serials := rbcmdSerials(line)
	r := &rbcmdRecord{Time: time.Now().UTC(), Target: target, Line: rbcmdHideSerials(line, serials), Class: class, Result: rbcmdSent,
		Answers: []string{}, confirm: strings.TrimSpace(rbcmdClean(line)), serials: serials, at: now}
	if !readBack {
		r.Result = rbcmdNotReadable
	}
	rbcmdMu.Lock()
	defer rbcmdMu.Unlock()
	if last, ok := rbcmdLast[target]; ok && now.Sub(last) < rbcmdMinInterval {
		return nil
	}
	rbcmdLast[target] = now
	rbcmdLastId++
	r.Id = rbcmdLastId
	rbcmdHistory = append(rbcmdHistory, r)
	if n := len(rbcmdHistory) - rbcmdHistoryMax; n > 0 {
		rbcmdHistory = append([]*rbcmdRecord(nil), rbcmdHistory[n:]...)
	}
	return r
}

// rbcmdEnd is what the write gave: the daemon log, and for a command that went the row in the flight log.
//
// Requirement: RB-HLR-CMD-060
func rbcmdEnd(r *rbcmdRecord, local bool, err error) {
	origin := "the network"
	if local {
		origin = "the screen"
	}
	if err != nil {
		rbcmdMu.Lock()
		r.Result, r.Reason = rbcmdFailed, err.Error()
		rbcmdMu.Unlock()
		log.Printf("rbcmd: %s, class %s, from %s to %s: not written: %s\n", r.Line, r.Class, origin, r.Target, err)
		return
	}
	log.Printf("rbcmd: %s, class %s, from %s to %s: written\n", r.Line, r.Class, origin, r.Target)
	logAlert(AlertDataLogger{Clock: time.Now(), Event: ALERT_LOG_COMMAND, Title: r.Line + " from " + origin + " to " + r.Target, Timestamp: r.Time, TimestampEnd: r.Time})
}

// rbcmdObserve takes a message of the device on dev. false: it is a command sent back, and no
// alert: it would replace the last message of the device there. The others go on, a typed
// serial number cut; those of the first 5 s are also an answer to the last command of the port.
//
// Requirement: RB-HLR-CMD-080
func rbcmdObserve(dev string, m rbdiaMessage, now time.Time) (rbdiaMessage, bool) {
	rbcmdMu.Lock()
	defer rbcmdMu.Unlock()
	var last, late *rbcmdRecord
	for _, r := range rbcmdHistory { // the oldest first: two equal commands are confirmed in order
		if r.Target != dev || r.Result == rbcmdFailed {
			continue
		}
		if m.level == RBDIA_INFO && m.component == "SYS" && m.text == r.confirm {
			if r.Result == rbcmdSent && now.Sub(r.at) <= rbcmdConfirmTime {
				r.Result = rbcmdConfirmed
				log.Printf("rbcmd: %s confirmed by %s\n", r.Line, dev)
				return m, false
			}
			late = r
		}
		last = r
	}
	if late != nil {
		if late.Result != rbcmdConfirmed {
			late.answer("sent back late")
		}
		return m, false
	}
	if last != nil {
		m.text = rbcmdHideSerials(m.text, last.serials)
		if now.Sub(last.at) <= rbcmdAnswerTime {
			last.answer(m.component + ": " + m.text)
		}
	}
	return m, true
}

func (r *rbcmdRecord) answer(text string) {
	if len(r.Answers) < rbcmdAnswersMax {
		r.Answers = append(r.Answers, text)
	}
}

// rbcmdSince is the commands after id, the oldest first.
//
// Requirement: RB-HLR-CMD-080
func rbcmdSince(id int, now time.Time) []rbcmdRecord {
	rbcmdMu.Lock()
	defer rbcmdMu.Unlock()
	out := []rbcmdRecord{}
	for _, r := range rbcmdHistory {
		if r.Id <= id {
			continue
		}
		c := *r
		c.Answers = append([]string{}, r.Answers...)
		if c.Result == rbcmdSent && now.Sub(r.at) > rbcmdConfirmTime {
			c.Result = rbcmdNoAnswer
		}
		out = append(out, c)
	}
	return out
}
