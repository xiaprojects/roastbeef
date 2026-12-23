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

	cloudflights.go: which flight logs go to RB-Cloud.

	A flight log <name>.sqlite with a file <name>.sqlite.noupload next to it is
	never uploaded: the uploader (../rb-cloud-upload, rb_cloud_sync.py) skips
	it. The marker is an empty file, so the flight log itself is untouched and
	the switch also works on the log being written.

	CloudUpload_Auto (default true) decides for new logs: off, datalog.go
	creates the marker with the log, before the uploader can see it, and the
	home Cloud tile reads MANUAL.

	GET /cloud/flights lists the flight logs, newest first:
	  {"auto": true, "flights": [{"name": "flightlog-....sqlite", "bytes": n,
	   "modified": unix, "upload": true, "inUse": false}]}
	POST /cloud/flights {"name": "flightlog-....sqlite", "upload": false}
	creates the marker (true deletes it) and answers the list. A log already
	uploaded stays on RB-Cloud: the marker only stops further uploads.

	Test with:
	curl "http://localhost/cloud/flights"
	curl -X POST -d '{"name":"flightlog-20261223101500.0042.sqlite","upload":false}' "http://localhost/cloud/flights"
*/

package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const flightLogNoUploadSuffix = ".noupload"

// CloudFlight is one flight log of GET /cloud/flights.
type CloudFlight struct {
	Name     string `json:"name"`
	Bytes    int64  `json:"bytes"`
	Modified int64  `json:"modified"` // unix seconds
	Upload   bool   `json:"upload"`   // no .noupload marker
	InUse    bool   `json:"inUse"`    // the log being written
}

// CloudFlights is the answer of GET /cloud/flights.
type CloudFlights struct {
	Auto    bool          `json:"auto"` // CloudUpload_Auto
	Flights []CloudFlight `json:"flights"`
}

// markNewFlightLog: called by datalog.go before it creates path.
func markNewFlightLog(path string) {
	if globalSettings.CloudUpload_Auto {
		return
	}
	if err := setFlightLogUpload(path, false); err != nil {
		logErr("cloudflights: cannot mark %s: %s\n", path, err.Error())
	}
}

// setFlightLogUpload creates (upload false) or deletes the marker of path.
func setFlightLogUpload(path string, upload bool) error {
	marker := path + flightLogNoUploadSuffix
	if upload {
		if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	f, err := os.OpenFile(marker, os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	return f.Close()
}

// listCloudFlights: the *.sqlite of dir, newest first.
func listCloudFlights(dir string, inUse string) []CloudFlight {
	flights := []CloudFlight{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return flights
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".sqlite") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		_, err = os.Stat(filepath.Join(dir, e.Name()+flightLogNoUploadSuffix))
		flights = append(flights, CloudFlight{Name: e.Name(), Bytes: info.Size(), Modified: info.ModTime().Unix(),
			Upload: os.IsNotExist(err), InUse: e.Name() == inUse})
	}
	sort.Slice(flights, func(i, j int) bool {
		if flights[i].Modified != flights[j].Modified {
			return flights[i].Modified > flights[j].Modified
		}
		return flights[i].Name > flights[j].Name
	})
	return flights
}

func readCloudFlights() CloudFlights {
	return CloudFlights{Auto: globalSettings.CloudUpload_Auto,
		Flights: listCloudFlights(resolvePath(globalSettings.ReplayLogPath), flightLogInUse())}
}

// validFlightLogName: a plain file name of a flight log, no folder.
func validFlightLogName(name string) bool {
	return name != "" && name == filepath.Base(name) && strings.HasSuffix(name, ".sqlite") &&
		!strings.HasPrefix(name, ".")
}

func handleCloudFlights(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		var req struct {
			Name   string `json:"name"`
			Upload *bool  `json:"upload"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Upload == nil || !validFlightLogName(req.Name) {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"expected {\"name\": \"<flight log>.sqlite\", \"upload\": true|false}"}`))
			return
		}
		path := filepath.Join(resolvePath(globalSettings.ReplayLogPath), req.Name)
		if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"no such flight log"}`))
			return
		}
		if err := setFlightLogUpload(path, *req.Upload); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			js, _ := json.Marshal(map[string]string{"error": err.Error()})
			w.Write(js)
			return
		}
		logInf("cloudflights: %s upload %v\n", req.Name, *req.Upload)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		w.Write([]byte(`{"error":"GET or POST"}`))
		return
	}
	js, _ := json.Marshal(readCloudFlights())
	w.Write(js)
}
