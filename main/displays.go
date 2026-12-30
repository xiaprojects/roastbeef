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


	displays.go: the browser displays connected to this RB-01. Each one sends a heartbeat on its
	/keypad socket every 10 s, and at a change: its name, size, sound, page and open panels.
	Kept in RAM and served by GET /display for the displays addon.
	docs/tech-debt/connected-displays.md
*/

package main

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

const (
	// displayTimeout: a display is listed this long after its last heartbeat.
	displayTimeout = 60 * time.Second
	// Any client on the Wi-Fi can write here: nothing it sends may grow without limit.
	displaysMax          = 32
	displayFrameMax      = 4096 // bytes
	displayIDMax         = 64   // bytes, longer is refused
	displayNameMax       = 32   // characters, longer is cut
	displayPageMax       = 128  // characters, longer is cut
	displayHeartbeatType = "heartbeat"
)

// displayPanels are the panels a display can have open, in the order they are listed.
var displayPanels = []string{"left", "right", "top", "bottom"}

// displayInfo is what a display says about itself, and what GET /display answers.
type displayInfo struct {
	Name        string   `json:"name"`
	Width       int      `json:"width"`
	Height      int      `json:"height"`
	Audio       bool     `json:"audio"`       // the beeper
	AudioAlerts bool     `json:"audioAlerts"` // the alert sounds
	Page        string   `json:"page"`
	Panels      []string `json:"panels"`
	Default     bool     `json:"default"` // a knob works it (displaycmd.go), false from an old page
	Address     string   `json:"address"` // set here, never taken from the display
	AgeMs       int64    `json:"ageMs"`   // set here, since the last heartbeat
}

type displayHeartbeat struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	displayInfo
}

type displaySeen struct {
	info displayInfo
	seen time.Time // on stratuxClock: the wall clock jumps at the first GPS fix
}

var displaysMutex sync.Mutex
var displaysSeen = map[string]displaySeen{}

func cutText(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}

// readDisplaySocket reads the /keypad socket until the browser closes it. A message that is not
// a heartbeat, or is too long, is dropped and the socket stays open.
func readDisplaySocket(conn *websocket.Conn) {
	conn.MaxPayloadBytes = displayFrameMax
	address := ""
	if r := conn.Request(); r != nil {
		address = r.RemoteAddr
		if host, _, err := net.SplitHostPort(address); err == nil {
			address = host
		}
	}
	for {
		var frame []byte
		err := websocket.Message.Receive(conn, &frame)
		if err == websocket.ErrFrameTooLarge {
			continue
		}
		if err != nil {
			return
		}
		displayHeard(frame, address, stratuxClock.Time)
	}
}

// displayHeard keeps one heartbeat; false if the frame is not a valid one.
func displayHeard(frame []byte, address string, now time.Time) bool {
	var msg displayHeartbeat
	if err := json.Unmarshal(frame, &msg); err != nil {
		return false
	}
	if msg.Type != displayHeartbeatType || msg.ID == "" || len(msg.ID) > displayIDMax ||
		msg.Width < 0 || msg.Height < 0 {
		return false
	}
	info := msg.displayInfo
	info.Name = cutText(info.Name, displayNameMax)
	info.Page = cutText(info.Page, displayPageMax)
	info.Address = address
	info.AgeMs = 0
	info.Panels = []string{}
	for _, known := range displayPanels {
		for _, panel := range msg.Panels {
			if panel == known {
				info.Panels = append(info.Panels, known)
				break
			}
		}
	}

	displaysMutex.Lock()
	defer displaysMutex.Unlock()
	displaysForget(now)
	if _, listed := displaysSeen[msg.ID]; !listed && len(displaysSeen) >= displaysMax {
		oldest := ""
		for id, d := range displaysSeen {
			if oldest == "" || d.seen.Before(displaysSeen[oldest].seen) {
				oldest = id
			}
		}
		delete(displaysSeen, oldest)
	}
	displaysSeen[msg.ID] = displaySeen{info: info, seen: now}
	return true
}

// displaysForget drops the displays silent for more than displayTimeout. Call it locked.
func displaysForget(now time.Time) {
	for id, d := range displaysSeen {
		if now.Sub(d.seen) > displayTimeout {
			delete(displaysSeen, id)
		}
	}
}

// connectedDisplays is the answer of GET /display: the displays heard in the last minute, by id.
func connectedDisplays(now time.Time) map[string]displayInfo {
	displaysMutex.Lock()
	defer displaysMutex.Unlock()
	displaysForget(now)
	list := make(map[string]displayInfo, len(displaysSeen))
	for id, d := range displaysSeen {
		info := d.info
		info.AgeMs = now.Sub(d.seen).Milliseconds()
		list[id] = info
	}
	return list
}

func handleDisplayGet(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	js, err := json.Marshal(connectedDisplays(stratuxClock.Time))
	if err != nil {
		log.Printf("GET /display: %s\n", err.Error())
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Write(js)
}
