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
	wx.go: GET /wx/metar, /wx/taf and /wx/stationinfo, the narrow proxy the RB-01
	weather addon (web/RB-01/addons/weather.html) uses to reach aviationweather.gov,
	which does not allow a browser to call it (no CORS). Plan and requirements:
	docs/tech-debt/metar-taf.md, WX-001 to WX-006.

	Every METAR and TAF it answers is also sent on the /weather websocket as a FIS-B
	text report (WeatherMessage in gen_gdl90.go, Source "aviationweather.gov"), the
	same message the UAT uplink makes, so one client path reads both: a page asks
	here and listens there (web/RB-01/services/serviceweather.js). Each request is
	logged on one line, "wx: GET ...", for debugging from the logs.

	It is not a generic proxy: the host and paths are fixed here and only checked
	ids or a whole-degree bbox come from the client, so nothing on the aircraft
	Wi-Fi can use it to reach the LAN or spend LTE data elsewhere. The provider's
	JSON is passed through unchanged; the decoding is in the page (owner decision
	A, 2026-12-09). Answers are cached and the calls to the provider limited.
*/

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	wxProviderName   = "aviationweather.gov" // WeatherMessage.Source
	wxProviderBase   = "https://aviationweather.gov/api/data/"
	wxTimeout        = 10 * time.Second
	wxMaxBody        = 1 << 20 // WX-004
	wxCallsPerMinute = 10      // WX-003, the provider allows 100
	wxMaxBBoxDegrees = 6       // a bbox side, in whole degrees
	wxMaxCacheItems  = 200
	wxMaxCacheAge    = 24 * time.Hour
)

// WX-002: up to 20 station ids, letters and digits, 3 or 4 characters.
var wxIdsPattern = regexp.MustCompile(`^[A-Z0-9]{3,4}(,[A-Z0-9]{3,4}){0,19}$`)

// One endpoint of the proxy: the provider path, how long an answer stays fresh, and
// the FIS-B report type its answers become on /weather ("" = not broadcast).
type wxProduct struct {
	path     string
	ttl      time.Duration
	allowBox bool
	fisb     string
}

var wxProducts = map[string]wxProduct{
	"metar":       {"metar", 2 * time.Minute, true, "METAR"},
	"taf":         {"taf", 10 * time.Minute, false, "TAF"},
	"stationinfo": {"stationinfo", 24 * time.Hour, false, ""},
}

type wxCacheEntry struct {
	body    []byte
	fetched time.Time
}

type wxProxy struct {
	base      string // provider base URL, a test server in the tests
	client    *http.Client
	userAgent string
	now       func() time.Time

	mu    sync.Mutex
	cache map[string]wxCacheEntry
	calls []time.Time // provider calls in the last minute

	// broadcast sends one report on /weather; the tests replace it
	broadcast func(WeatherMessage)
}

var wxDefault = newWxProxy(wxProviderBase, &http.Client{Timeout: wxTimeout})

func newWxProxy(base string, client *http.Client) *wxProxy {
	return &wxProxy{
		base:      base,
		client:    client,
		now:       time.Now,
		cache:     make(map[string]wxCacheEntry),
		broadcast: wxBroadcastWeather,
	}
}

func wxBroadcastWeather(wm WeatherMessage) {
	if weatherUpdate != nil {
		weatherUpdate.SendJSON(wm)
	}
}

// The fields of a provider METAR or TAF object that a FIS-B message carries.
type wxProviderReport struct {
	IcaoID  string   `json:"icaoId"`
	RawOb   string   `json:"rawOb"`
	RawTAF  string   `json:"rawTAF"`
	ObsTime int64    `json:"obsTime"`
	Lat     *float64 `json:"lat"`
	Lon     *float64 `json:"lon"`
	Elev    *float64 `json:"elev"`
	Name    string   `json:"name"`
}

var wxTimePattern = regexp.MustCompile(`^[0-9]{6}Z$`)

// wxFisbMessage splits one raw report into the FIS-B fields, as
// registerADSBTextMessageReceived does with UAT text: Type, Location, Time
// (DDHHMMZ) and the rest as Data. kind is "METAR" or "TAF".
//
//	METAR LIRZ 091950Z AUTO VRB01KT ...  -> METAR, LIRZ, 091950Z, "AUTO VRB01KT ..."
//	SPECI COR LIRZ 091950Z ...           -> SPECI, LIRZ, 091950Z, "COR ..." (US order)
//	TAF AMD LIRZ 091700Z 0918/1018 ...   -> TAF.AMD, LIRZ, 091700Z, "0918/1018 ..."
//
// A report with no station id after its type gives false.
func wxFisbMessage(kind, raw string) (WeatherMessage, bool) {
	var wm WeatherMessage
	t := strings.Fields(raw)
	if len(t) > 0 && (t[0] == "METAR" || t[0] == "SPECI" || t[0] == "TAF") {
		kind = t[0]
		t = t[1:]
	}
	wm.Type = kind
	cor := false
	for len(t) > 0 && (t[0] == "COR" || t[0] == "AMD") {
		if kind == "TAF" {
			wm.Type = "TAF." + t[0] // FIS-B writes TAF.AMD
		} else {
			cor = true
		}
		t = t[1:]
	}
	if len(t) < 2 {
		return wm, false
	}
	wm.Location = t[0]
	t = t[1:]
	if wxTimePattern.MatchString(t[0]) {
		wm.Time = t[0]
		t = t[1:]
	}
	if cor {
		t = append([]string{"COR"}, t...)
	}
	wm.Data = strings.Join(t, " ")
	return wm, true
}

// wxBroadcastAnswer sends each report of a METAR or TAF answer on /weather and
// returns how many it sent. An object it cannot read is skipped.
func (p *wxProxy) wxBroadcastAnswer(product wxProduct, body []byte) int {
	if product.fisb == "" || p.broadcast == nil {
		return 0
	}
	var items []json.RawMessage
	if json.Unmarshal(body, &items) != nil {
		return 0
	}
	sent := 0
	for _, item := range items {
		var r wxProviderReport
		if json.Unmarshal(item, &r) != nil {
			continue
		}
		raw := r.RawOb
		if product.fisb == "TAF" {
			raw = r.RawTAF
		}
		wm, ok := wxFisbMessage(product.fisb, raw)
		if !ok {
			continue
		}
		wm.Source = wxProviderName
		wm.LocaltimeReceived = p.now()
		if stratuxClock != nil { // as the UAT reports; nil in the tests
			wm.LocaltimeReceived = stratuxClock.Time
		}
		wm.Lat, wm.Lon, wm.Elev, wm.Name = r.Lat, r.Lon, r.Elev, r.Name
		if product.fisb == "METAR" {
			wm.ObsTime = r.ObsTime
		}
		p.broadcast(wm)
		sent++
	}
	return sent
}

// WX-005: the version only, no registration, owner or device id.
func (p *wxProxy) agent() string {
	if p.userAgent != "" {
		return p.userAgent
	}
	v := stratuxVersion
	if v == "" {
		v = "dev"
	}
	return "RB-Avionics/" + v
}

var errWxBadRequest = errors.New("bad request")

// wxQuery checks the client's parameters (WX-002, WX-006) and returns the provider
// query, always in the same order so equal requests share the cache.
func wxQuery(product wxProduct, q url.Values) (string, error) {
	for k := range q {
		if k != "ids" && k != "bbox" && k != "_" { // "_" is the page's cache buster
			return "", fmt.Errorf("%w: unknown parameter %q", errWxBadRequest, k)
		}
	}
	ids, box := q.Get("ids"), q.Get("bbox")
	switch {
	case ids != "" && box != "":
		return "", fmt.Errorf("%w: ids or bbox, not both", errWxBadRequest)
	case ids != "":
		ids = strings.ToUpper(ids)
		if !wxIdsPattern.MatchString(ids) {
			return "", fmt.Errorf("%w: ids must be up to 20 station ids of 3-4 letters or digits", errWxBadRequest)
		}
		return "ids=" + ids + "&format=json", nil
	case box != "":
		if !product.allowBox {
			return "", fmt.Errorf("%w: bbox only for /wx/metar", errWxBadRequest)
		}
		b, err := wxParseBBox(box)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("bbox=%d,%d,%d,%d&format=json", b[0], b[1], b[2], b[3]), nil
	}
	return "", fmt.Errorf("%w: ids or bbox needed", errWxBadRequest)
}

// wxParseBBox reads minLat,minLon,maxLat,maxLon in whole degrees (WX-006: the page
// rounds outward, so the provider learns the 1° cell and not the position).
func wxParseBBox(s string) ([4]int, error) {
	var b [4]int
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return b, fmt.Errorf("%w: bbox is minLat,minLon,maxLat,maxLon", errWxBadRequest)
	}
	for i, part := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return b, fmt.Errorf("%w: bbox takes whole degrees", errWxBadRequest)
		}
		b[i] = n
	}
	if b[0] < -90 || b[2] > 90 || b[1] < -180 || b[3] > 180 ||
		b[0] >= b[2] || b[1] >= b[3] ||
		b[2]-b[0] > wxMaxBBoxDegrees || b[3]-b[1] > wxMaxBBoxDegrees {
		return b, fmt.Errorf("%w: bbox out of range (at most %d degrees a side)", errWxBadRequest, wxMaxBBoxDegrees)
	}
	return b, nil
}

// allowCall counts a provider call against WX-003's limit; false when over it.
func (p *wxProxy) allowCall(now time.Time) bool {
	kept := p.calls[:0]
	for _, t := range p.calls {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	p.calls = kept
	if len(p.calls) >= wxCallsPerMinute {
		return false
	}
	p.calls = append(p.calls, now)
	return true
}

func (p *wxProxy) store(key string, body []byte, now time.Time) {
	for k, e := range p.cache {
		if now.Sub(e.fetched) > wxMaxCacheAge {
			delete(p.cache, k)
		}
	}
	for len(p.cache) >= wxMaxCacheItems {
		oldest := ""
		for k, e := range p.cache {
			if oldest == "" || e.fetched.Before(p.cache[oldest].fetched) {
				oldest = k
			}
		}
		delete(p.cache, oldest)
	}
	p.cache[key] = wxCacheEntry{body: body, fetched: now}
}

// errWxRejected is the provider refusing the request itself (400, 403): not offline,
// and not a reason to serve an old answer.
var errWxRejected = errors.New("provider rejected the request")

// fetch calls the provider once. A 204 is a valid empty answer.
func (p *wxProxy) fetch(target string) ([]byte, error) {
	req, err := http.NewRequest("GET", target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", p.agent())
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNoContent:
		return []byte("[]"), nil
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return nil, fmt.Errorf("provider answered HTTP %d", resp.StatusCode)
	default:
		return nil, fmt.Errorf("%w: HTTP %d", errWxRejected, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, wxMaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > wxMaxBody {
		return nil, fmt.Errorf("provider answer over %d bytes", wxMaxBody)
	}
	if len(body) == 0 {
		body = []byte("[]")
	}
	return body, nil
}

func wxError(w http.ResponseWriter, status int, msg string) {
	w.WriteHeader(status)
	fmt.Fprintf(w, "{\"Error\":%q}\n", msg)
}

func wxServe(w http.ResponseWriter, e wxCacheEntry, now time.Time, offline bool) {
	w.Header().Set("X-WX-Age", strconv.Itoa(int(now.Sub(e.fetched).Seconds())))
	if offline {
		w.Header().Set("X-WX-Offline", "1")
	} else {
		w.Header().Set("X-WX-Offline", "0")
	}
	w.Write(e.body)
}

func (p *wxProxy) handle(w http.ResponseWriter, r *http.Request) {
	// One line a request, whatever the outcome
	status, outcome, sent := http.StatusOK, "", 0
	defer func() {
		log.Printf("wx: %s %s from %s: %d %s, %d sent on /weather\n", r.Method, r.URL.RequestURI(), r.RemoteAddr, status, outcome, sent)
	}()
	fail := func(code int, msg string) {
		status, outcome = code, msg
		wxError(w, code, msg)
	}

	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Expose-Headers", "X-WX-Age, X-WX-Offline")
	if r.Method != "GET" {
		fail(http.StatusMethodNotAllowed, "GET only")
		return
	}
	product, ok := wxProducts[strings.TrimPrefix(r.URL.Path, "/wx/")]
	if !ok {
		fail(http.StatusNotFound, "/wx/metar, /wx/taf or /wx/stationinfo")
		return
	}
	query, err := wxQuery(product, r.URL.Query())
	if err != nil {
		fail(http.StatusBadRequest, err.Error())
		return
	}
	key := product.path + "?" + query
	// Every answer with reports goes on /weather too, fresh, cached or old
	serve := func(e wxCacheEntry, now time.Time, offline bool, how string) {
		outcome = fmt.Sprintf("%s, age %d s", how, int(now.Sub(e.fetched).Seconds()))
		sent = p.wxBroadcastAnswer(product, e.body)
		wxServe(w, e, now, offline)
	}

	now := p.now()
	p.mu.Lock()
	cached, haveCache := p.cache[key]
	if haveCache && now.Sub(cached.fetched) < product.ttl {
		p.mu.Unlock()
		serve(cached, now, false, "cache")
		return
	}
	allowed := p.allowCall(now)
	p.mu.Unlock()

	if !allowed {
		// Over the limit: an old answer says its age, none is a 503
		if haveCache {
			serve(cached, now, false, "rate limited, old answer")
			return
		}
		fail(http.StatusServiceUnavailable, "too many weather requests, try again in a minute")
		return
	}

	body, err := p.fetch(p.base + product.path + "?" + query)
	now = p.now()
	if err == nil {
		p.mu.Lock()
		p.store(key, body, now)
		p.mu.Unlock()
		serve(wxCacheEntry{body: body, fetched: now}, now, false, "fetched")
		return
	}
	if errors.Is(err, errWxRejected) {
		fail(http.StatusBadGateway, err.Error())
		return
	}
	// WX-004: offline, or the provider failing: the last answer, never an empty list
	if haveCache {
		serve(cached, now, true, "offline ("+err.Error()+"), old answer")
		return
	}
	w.Header().Set("X-WX-Offline", "1")
	fail(http.StatusServiceUnavailable, "weather provider not reachable: "+err.Error())
}

func handleWxRequest(w http.ResponseWriter, r *http.Request) {
	wxDefault.handle(w, r)
}
