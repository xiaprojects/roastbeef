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

	rbcmd_rest.go: the commands to RB devices over HTTP (rb-platform docs/rbp-008/interfaces.md, E).
*/

package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const rbcmdBodyMax = 4096

// rbcmdMotion says why the aircraft may be moving, or "": the rule of the calibrations of RB-01.
// With no fix since the start and no airspeed, a hangar, it is "". Replaced by the tests.
//
// Requirement: RB-HLR-CMD-190
var rbcmdMotion = notOnGround

// requestIsLocal: the request comes from this computer, the RB-01 screen.
func requestIsLocal(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(host).IsLoopback()
}

func rbcmdAnswer(w http.ResponseWriter, status int, body any) {
	setNoCache(w)
	w.Header().Set("Content-Type", "application/json") // and not setJSONHeaders: for the pages of RB-01 only
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func rbcmdRefuse(w http.ResponseWriter, status int, reason string) {
	rbcmdAnswer(w, status, map[string]string{"reason": reason})
}

// rbcmdHandler is h, for one method, while commands are switched on.
func rbcmdHandler(method string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			rbcmdRefuse(w, http.StatusMethodNotAllowed, method+" only.")
		} else if !globalSettings.RBCMD_Enabled {
			rbcmdRefuse(w, http.StatusForbidden, "Commands are switched off in the settings.")
		} else {
			h(w, r)
		}
	}
}

func registerRbcmd() {
	http.HandleFunc("/rbcmd", rbcmdHandler("POST", handleRbcmdPost))
	http.HandleFunc("/rbcmd/catalogue", rbcmdHandler("GET", func(w http.ResponseWriter, r *http.Request) {
		rbcmdAnswer(w, http.StatusOK, json.RawMessage(rbcmdCatalogueJSON))
	}))
	http.HandleFunc("/rbcmd/targets", rbcmdHandler("GET", handleRbcmdTargets))
	http.HandleFunc("/rbcmd/history", rbcmdHandler("GET", handleRbcmdHistory))
}

// rbcmdIdentity is what the device on dev obeys: its hello, nil if not available, and the model the user set.
func rbcmdIdentity(dev string) (*rbdspHello, string) {
	model := globalSettings.RBCMD_Devices[dev]
	if h, ok := deviceHello(dev, stratuxClock.Time); ok {
		return &h, model
	}
	return nil, model
}

func handleRbcmdTargets(w http.ResponseWriter, r *http.Request) {
	type entry struct {
		rbcmdTarget
		Model string   `json:"model"`
		Offer []string `json:"offer"`
	}
	list := []entry{}
	for _, t := range rbcmdTargets() {
		e := entry{rbcmdTarget: t, Offer: []string{}}
		hello, model := rbcmdIdentity(t.Id)
		e.Model = model
		for _, c := range rbcmdOffer(hello, model) {
			e.Offer = append(e.Offer, c.key())
		}
		list = append(list, e)
	}
	rbcmdAnswer(w, http.StatusOK, list)
}

func handleRbcmdHistory(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	rbcmdAnswer(w, http.StatusOK, rbcmdSince(since, stratuxClock.Time))
}

// handleRbcmdPost sends one command to one port. The answer of the device comes in the history.
//
// Requirement: RB-HLR-CMD-010, RB-HLR-CMD-050, RB-HLR-CMD-200
func handleRbcmdPost(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); origin != "" {
		if u, err := url.Parse(origin); err != nil || u.Host != r.Host {
			rbcmdRefuse(w, http.StatusForbidden, "Commands can be sent only from the pages of RB-01.")
			return
		}
	}
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, rbcmdBodyMax))
	var req rbcmdRequest
	if err != nil || kind != "application/json" || json.Unmarshal(body, &req) != nil {
		rbcmdRefuse(w, http.StatusUnprocessableEntity, "The request is not a command in JSON.")
		return
	}
	req.Local, req.Moving = requestIsLocal(r), rbcmdMotion()

	var target *rbcmdTarget
	for _, t := range rbcmdTargets() {
		if t.Id == req.Target {
			target = &t
			break
		}
	}
	switch {
	case target == nil:
		rbcmdRefuse(w, http.StatusNotFound, "This port is not in the settings.")
		return
	case target.Held:
		rbcmdRefuse(w, http.StatusServiceUnavailable, "A firmware install has this port.")
		return
	case !target.Open:
		rbcmdRefuse(w, http.StatusServiceUnavailable, "This port is closed.")
		return
	}
	hello, model := rbcmdIdentity(target.Id)
	d := rbcmdDecide(req, hello, model, globalSettings.RBCMD_NetworkAllowed)
	if d.Status == http.StatusConflict {
		line, _ := rbcmdBody(req)
		rbcmdAnswer(w, d.Status, map[string]string{"line": strings.TrimSpace(appendNmeaChecksum("$RBCMD," + line)), "class": d.Class, "reason": d.Reason})
		return
	}
	if d.Status != http.StatusOK {
		log.Printf("rbcmd: a command to %s refused, %d\n", target.Id, d.Status)
		rbcmdRefuse(w, d.Status, d.Reason)
		return
	}
	record := rbcmdBegin(target.Id, string(d.Line), d.Class, target.ReadBack, stratuxClock.Time)
	if record == nil {
		rbcmdRefuse(w, http.StatusTooManyRequests, "Too fast: the device takes one command at a time. Try again.")
		return
	}
	if moving := rbcmdMotion(); moving != "" && !d.Flight { // it can have started to move since
		reason := rbcmdOnGroundOnly(moving)
		rbcmdEnd(record, req.Local, errors.New(reason))
		rbcmdRefuse(w, http.StatusForbidden, reason)
		return
	}
	err = target.write(d.Line)
	rbcmdEnd(record, req.Local, err)
	if err != nil {
		rbcmdRefuse(w, http.StatusServiceUnavailable, "Not written: "+err.Error()+".")
		return
	}
	result := rbcmdSent
	if !target.ReadBack {
		result = rbcmdNotReadable
	}
	rbcmdAnswer(w, http.StatusOK, map[string]any{"id": record.Id, "line": strings.TrimSpace(string(d.Line)), "class": d.Class, "result": result})
}

// validRbcmdDevices is the model the user set for each port, for a device with no hello: absolute
// paths, and models of the catalogue only.
func validRbcmdDevices(in map[string]string) map[string]string {
	out := map[string]string{}
	for dev, model := range in {
		if product, _, _ := rbcmdDevice(nil, model); strings.HasPrefix(dev, "/") && product > 0 {
			out[dev] = model
		}
	}
	return out
}
