package main

// Tests of the METAR/TAF proxy (main/wx.go) against a fake provider: no real network.
// Requirements WX-001 to WX-006 of docs/tech-debt/metar-taf.md (advisory, not an
// RB-HLR, so no Covers: tags, as terrain_test.go does with TER-nnn).

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const wxLIRZ = `[{"icaoId":"LIRZ","temp":5,"dewp":3,"rawOb":"METAR LIRZ 091650Z AUTO VRB02KT 9999 BKN029/// 05/03 Q1020","lat":43.097,"lon":12.51,"elev":206}]`

// fakeWxProvider answers with status and body, counts the calls and keeps the last request.
type fakeWxProvider struct {
	mu     sync.Mutex
	status int
	body   string
	calls  int
	last   *http.Request
}

func (f *fakeWxProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.last = r
	w.WriteHeader(f.status)
	w.Write([]byte(f.body))
}

// wxRig is a proxy on a fake provider with a clock the test moves.
type wxRig struct {
	prov  *fakeWxProvider
	srv   *httptest.Server
	proxy *wxProxy
	clock time.Time
	sent  []WeatherMessage // what went on /weather
}

func newWxRig(t *testing.T) *wxRig {
	rig := &wxRig{prov: &fakeWxProvider{status: 200, body: wxLIRZ}, clock: time.Date(2026, 12, 9, 17, 0, 0, 0, time.UTC)}
	rig.srv = httptest.NewServer(rig.prov)
	t.Cleanup(rig.srv.Close)
	rig.proxy = newWxProxy(rig.srv.URL+"/api/data/", &http.Client{Timeout: 2 * time.Second})
	rig.proxy.userAgent = "RB-Avionics/test"
	rig.proxy.now = func() time.Time { return rig.clock }
	rig.proxy.broadcast = func(wm WeatherMessage) { rig.sent = append(rig.sent, wm) }
	return rig
}

func (rig *wxRig) get(path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	rig.proxy.handle(w, httptest.NewRequest("GET", path, nil))
	return w
}

// WX-001: the provider path is fixed by the endpoint, the format always JSON.
func TestWxForwardsToFixedPath(t *testing.T) {
	rig := newWxRig(t)
	for _, c := range []struct{ path, want string }{
		{"/wx/metar?ids=LIRZ", "/api/data/metar?ids=LIRZ&format=json"},
		{"/wx/taf?ids=lirz,limc", "/api/data/taf?ids=LIRZ,LIMC&format=json"},
		{"/wx/stationinfo?ids=LIRZ", "/api/data/stationinfo?ids=LIRZ&format=json"},
		{"/wx/metar?bbox=42,12,44,14&_=123", "/api/data/metar?bbox=42,12,44,14&format=json"},
	} {
		w := rig.get(c.path)
		if w.Code != 200 {
			t.Fatalf("%s: HTTP %d %s", c.path, w.Code, w.Body.String())
		}
		if got := rig.prov.last.URL.RequestURI(); got != c.want {
			t.Errorf("%s forwarded as %s, want %s", c.path, got, c.want)
		}
		if w.Body.String() != wxLIRZ {
			t.Errorf("%s: body not passed through: %s", c.path, w.Body.String())
		}
	}
}

// WX-001: an unknown product or another method never reaches the provider.
func TestWxUnknownEndpointAndMethod(t *testing.T) {
	rig := newWxRig(t)
	if w := rig.get("/wx/notam?ids=LIRZ"); w.Code != http.StatusNotFound {
		t.Errorf("unknown product: HTTP %d", w.Code)
	}
	w := httptest.NewRecorder()
	rig.proxy.handle(w, httptest.NewRequest("POST", "/wx/metar?ids=LIRZ", strings.NewReader("x")))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: HTTP %d", w.Code)
	}
	if rig.prov.calls != 0 {
		t.Errorf("provider called %d times", rig.prov.calls)
	}
}

// WX-002, WX-006: anything but checked ids or a whole-degree bbox is a 400 with a JSON
// error, and the provider is not called.
func TestWxRejectsBadParameters(t *testing.T) {
	rig := newWxRig(t)
	for _, path := range []string{
		"/wx/metar",                           // nothing
		"/wx/metar?ids=LIRZ&bbox=42,12,44,14", // both
		"/wx/metar?ids=LI",                    // too short
		"/wx/metar?ids=LIRZZ",                 // too long
		"/wx/metar?ids=LIRZ;rm",               // not a station
		"/wx/metar?ids=" + strings.Repeat("LIRZ,", 20) + "LIRZ", // 21 ids
		"/wx/metar?ids=LIRZ&url=http://x",                       // another parameter
		"/wx/metar?bbox=42.5,12,44,14",                          // not whole degrees: the position would leak
		"/wx/metar?bbox=42,12,44",                               // three numbers
		"/wx/metar?bbox=44,12,42,14",                            // min above max
		"/wx/metar?bbox=40,12,47,14",                            // 7 degrees
		"/wx/metar?bbox=89,0,91,2",                              // past the pole
		"/wx/taf?bbox=42,12,44,14",                              // bbox only for METAR
	} {
		w := rig.get(path)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"Error"`) {
			t.Errorf("%s: HTTP %d %s, want 400 with Error", path, w.Code, w.Body.String())
		}
	}
	if rig.prov.calls != 0 {
		t.Errorf("provider called %d times for bad requests", rig.prov.calls)
	}
}

// WX-003: a fresh answer comes from the cache, with its age; past the TTL it is asked again.
func TestWxCacheAndAge(t *testing.T) {
	rig := newWxRig(t)
	rig.get("/wx/metar?ids=LIRZ")
	rig.clock = rig.clock.Add(90 * time.Second)
	w := rig.get("/wx/metar?ids=lirz") // same query in lower case
	if rig.prov.calls != 1 {
		t.Fatalf("provider called %d times within the 2 min TTL", rig.prov.calls)
	}
	if w.Header().Get("X-WX-Age") != "90" || w.Header().Get("X-WX-Offline") != "0" {
		t.Errorf("age %q offline %q, want 90 and 0", w.Header().Get("X-WX-Age"), w.Header().Get("X-WX-Offline"))
	}
	rig.clock = rig.clock.Add(31 * time.Second)
	w = rig.get("/wx/metar?ids=LIRZ")
	if rig.prov.calls != 2 || w.Header().Get("X-WX-Age") != "0" {
		t.Errorf("past the TTL: %d calls, age %q", rig.prov.calls, w.Header().Get("X-WX-Age"))
	}
	// A TAF keeps 10 minutes
	rig.get("/wx/taf?ids=LIRZ")
	rig.clock = rig.clock.Add(9 * time.Minute)
	rig.get("/wx/taf?ids=LIRZ")
	if rig.prov.calls != 3 {
		t.Errorf("TAF within 10 min: %d calls, want 3", rig.prov.calls)
	}
}

// WX-003: at most 10 provider calls a minute; over it an old answer is served with its
// age, and with none a 503.
func TestWxRateLimit(t *testing.T) {
	rig := newWxRig(t)
	ids := []string{"LIRA", "LIRB", "LIRC", "LIRD", "LIRE", "LIRF", "LIRG", "LIRH", "LIRI", "LIRJ"}
	for _, id := range ids {
		if w := rig.get("/wx/metar?ids=" + id); w.Code != 200 {
			t.Fatalf("%s: HTTP %d", id, w.Code)
		}
	}
	if w := rig.get("/wx/metar?ids=LIRK"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("11th call in a minute: HTTP %d, want 503", w.Code)
	}
	rig.clock = rig.clock.Add(150 * time.Second) // a new minute; every answer above is now stale
	// Refill the minute with 10 calls (9 stale ones and LIRX), then ask for LIRA
	for _, id := range ids[1:] {
		rig.get("/wx/metar?ids=" + id)
	}
	rig.get("/wx/metar?ids=LIRX")
	w := rig.get("/wx/metar?ids=LIRA")
	if w.Code != 200 || w.Header().Get("X-WX-Age") != "150" {
		t.Errorf("over the limit with a stale answer: HTTP %d age %q, want 200 and 150", w.Code, w.Header().Get("X-WX-Age"))
	}
	if rig.prov.calls != 20 {
		t.Errorf("provider called %d times, want 20", rig.prov.calls)
	}
}

// WX-004: the provider failing or rate limiting us serves the last answer marked offline;
// with nothing cached a 503, never an empty list.
func TestWxOfflineServesLastAnswer(t *testing.T) {
	rig := newWxRig(t)
	rig.get("/wx/metar?ids=LIRZ")
	for _, status := range []int{429, 500, 502, 504} {
		rig.clock = rig.clock.Add(3 * time.Minute)
		rig.prov.status = status
		w := rig.get("/wx/metar?ids=LIRZ")
		if w.Code != 200 || w.Header().Get("X-WX-Offline") != "1" || w.Body.String() != wxLIRZ {
			t.Errorf("provider %d: HTTP %d offline %q body %q", status, w.Code, w.Header().Get("X-WX-Offline"), w.Body.String())
		}
	}
	w := rig.get("/wx/metar?ids=LIMC")
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("X-WX-Offline") != "1" || !strings.Contains(w.Body.String(), "Error") {
		t.Errorf("nothing cached: HTTP %d offline %q %s", w.Code, w.Header().Get("X-WX-Offline"), w.Body.String())
	}
}

// WX-004: no connection at all is offline too.
func TestWxNoConnection(t *testing.T) {
	rig := newWxRig(t)
	rig.get("/wx/metar?ids=LIRZ")
	rig.srv.Close()
	rig.clock = rig.clock.Add(3 * time.Minute)
	w := rig.get("/wx/metar?ids=LIRZ")
	if w.Code != 200 || w.Header().Get("X-WX-Offline") != "1" {
		t.Errorf("no connection: HTTP %d offline %q", w.Code, w.Header().Get("X-WX-Offline"))
	}
}

// WX-004: a provider 204 (valid, no data) is an empty list; a 400 is a 502, not offline,
// and not answered from the cache.
func TestWxNoDataAndRejected(t *testing.T) {
	rig := newWxRig(t)
	rig.prov.status, rig.prov.body = 204, ""
	if w := rig.get("/wx/metar?ids=ZZZZ"); w.Code != 200 || w.Body.String() != "[]" {
		t.Errorf("204: HTTP %d %q, want 200 []", w.Code, w.Body.String())
	}
	rig.prov.status, rig.prov.body = 400, "bad"
	if w := rig.get("/wx/metar?ids=LIRZ"); w.Code != http.StatusBadGateway {
		t.Errorf("provider 400: HTTP %d, want 502", w.Code)
	}
}

// WX-004: an answer over 1 MiB is refused.
func TestWxBodyCap(t *testing.T) {
	rig := newWxRig(t)
	rig.prov.body = "[" + strings.Repeat(" ", wxMaxBody) + "]"
	if w := rig.get("/wx/metar?ids=LIRZ"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("over 1 MiB: HTTP %d, want 503", w.Code)
	}
}

// WX-005: the User-Agent carries the product and version only.
func TestWxUserAgent(t *testing.T) {
	rig := newWxRig(t)
	rig.proxy.userAgent = ""
	rig.get("/wx/metar?ids=LIRZ")
	if ua := rig.prov.last.Header.Get("User-Agent"); !strings.HasPrefix(ua, "RB-Avionics/") || strings.ContainsAny(ua, " @") {
		t.Errorf("User-Agent %q", ua)
	}
}

// The cache stays bounded however many different queries come.
func TestWxCacheBounded(t *testing.T) {
	rig := newWxRig(t)
	now := rig.clock
	for i := 0; i < wxMaxCacheItems+50; i++ {
		rig.proxy.store("k"+string(rune('A'+i%26))+string(rune('A'+i/26)), []byte("[]"), now.Add(time.Duration(i)*time.Second))
	}
	if n := len(rig.proxy.cache); n > wxMaxCacheItems {
		t.Errorf("cache holds %d entries, max %d", n, wxMaxCacheItems)
	}
}

// Raw reports split into the FIS-B fields as the UAT text is.
func TestWxFisbMessage(t *testing.T) {
	for _, c := range []struct {
		kind, raw            string
		typ, loc, time, data string
		ok                   bool
	}{
		{"METAR", "METAR LIRZ 091950Z AUTO VRB01KT 9999 BKN025/// 05/03 Q1019", "METAR", "LIRZ", "091950Z", "AUTO VRB01KT 9999 BKN025/// 05/03 Q1019", true},
		{"METAR", "LIRZ 091950Z 36003KT CAVOK 05/03 Q1019", "METAR", "LIRZ", "091950Z", "36003KT CAVOK 05/03 Q1019", true},
		{"METAR", "SPECI COR LIRZ 091955Z 36003KT CAVOK", "SPECI", "LIRZ", "091955Z", "COR 36003KT CAVOK", true},
		{"METAR", "METAR LIRZ 091950Z NIL", "METAR", "LIRZ", "091950Z", "NIL", true},
		{"TAF", "TAF LIRZ 091700Z 0918/1018 VRB05KT\n      9999 BKN030", "TAF", "LIRZ", "091700Z", "0918/1018 VRB05KT 9999 BKN030", true},
		{"TAF", "TAF AMD LIRZ 091800Z 0918/1018 VRB05KT", "TAF.AMD", "LIRZ", "091800Z", "0918/1018 VRB05KT", true},
		{"TAF", "TAF LIRZ 0918/1018 VRB05KT", "TAF", "LIRZ", "", "0918/1018 VRB05KT", true},
		{"METAR", "METAR LIRZ", "", "", "", "", false},
		{"METAR", "", "", "", "", "", false},
	} {
		wm, ok := wxFisbMessage(c.kind, c.raw)
		if ok != c.ok {
			t.Errorf("%q: ok %v, want %v", c.raw, ok, c.ok)
			continue
		}
		if ok && (wm.Type != c.typ || wm.Location != c.loc || wm.Time != c.time || wm.Data != c.data) {
			t.Errorf("%q: got %q %q %q %q", c.raw, wm.Type, wm.Location, wm.Time, wm.Data)
		}
	}
}

// Every METAR and TAF answer, fetched or from the cache, goes on /weather; station info does not.
func TestWxBroadcastsFisbMessages(t *testing.T) {
	rig := newWxRig(t)
	rig.prov.body = `[{"icaoId":"LIRZ","obsTime":1796846400,"rawOb":"METAR LIRZ 091950Z AUTO VRB01KT 9999 05/03 Q1019","lat":43.097,"lon":12.51,"elev":206,"name":"Perugia"},` +
		`{"icaoId":"XXXX","rawOb":"METAR"},{"icaoId":7}]`
	if w := rig.get("/wx/metar?bbox=42,12,44,14"); w.Code != 200 {
		t.Fatalf("HTTP %d", w.Code)
	}
	if len(rig.sent) != 1 {
		t.Fatalf("sent %d messages, want 1 (the unreadable ones skipped): %+v", len(rig.sent), rig.sent)
	}
	m := rig.sent[0]
	if m.Type != "METAR" || m.Location != "LIRZ" || m.Time != "091950Z" || m.Data != "AUTO VRB01KT 9999 05/03 Q1019" ||
		m.Source != "aviationweather.gov" || m.Name != "Perugia" || m.ObsTime != 1796846400 ||
		m.Lat == nil || *m.Lat != 43.097 || m.Lon == nil || *m.Lon != 12.51 || m.Elev == nil || *m.Elev != 206 {
		t.Errorf("message %+v", m)
	}
	// The FIS-B field names the old web UI reads, plus the additions
	j, _ := json.Marshal(m)
	for _, k := range []string{`"Type":"METAR"`, `"Location":"LIRZ"`, `"Time":"091950Z"`, `"Data":`, `"LocaltimeReceived":`, `"Source":`, `"Lat":43.097`, `"Elev":206`} {
		if !strings.Contains(string(j), k) {
			t.Errorf("JSON %s lacks %s", j, k)
		}
	}
	// From the cache: sent again, so a page that asks always hears the answer
	rig.get("/wx/metar?bbox=42,12,44,14")
	if rig.prov.calls != 1 || len(rig.sent) != 2 {
		t.Errorf("cached answer: %d provider calls, %d sent", rig.prov.calls, len(rig.sent))
	}
	rig.prov.body = `[{"icaoId":"LIRZ","rawTAF":"TAF AMD LIRZ 091800Z 0918/1018 VRB05KT 9999 BKN030","lat":43.097,"lon":12.51,"elev":206}]`
	rig.get("/wx/taf?ids=LIRZ")
	if len(rig.sent) != 3 || rig.sent[2].Type != "TAF.AMD" || rig.sent[2].Time != "091800Z" || rig.sent[2].ObsTime != 0 {
		t.Errorf("TAF: %+v", rig.sent[len(rig.sent)-1])
	}
	rig.prov.body = `[{"icaoId":"LIRZ","site":"Perugia","lat":43.097,"lon":12.51}]`
	rig.get("/wx/stationinfo?ids=LIRZ")
	if len(rig.sent) != 3 {
		t.Errorf("station info went on /weather: %+v", rig.sent[3:])
	}
	// Offline: the old answer is sent again; an error sends nothing
	rig.clock = rig.clock.Add(time.Hour)
	rig.prov.status = 503
	rig.get("/wx/taf?ids=LIRZ")
	if len(rig.sent) != 4 {
		t.Errorf("offline old answer: %d sent", len(rig.sent))
	}
	rig.get("/wx/taf?ids=LIMC")
	rig.get("/wx/metar?ids=bad!")
	if len(rig.sent) != 4 {
		t.Errorf("errors sent %d messages", len(rig.sent)-4)
	}
}
