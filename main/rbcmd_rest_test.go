/*
	rbcmd_rest_test.go: the commands over HTTP, the answer of the device and the flight log row
	(rbcmd_rest.go, rbcmd_journal.go).
*/

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	fromScreen  = "127.0.0.1:50000"
	fromNetwork = "192.168.10.5:50000"
)

// rbcmdBench is an RB-02 on /dev/out1, which RB-01 reads for its messages, and an output not read on /dev/out2.
func rbcmdBench(t *testing.T) (now time.Time, out1, out2 *serialConnection) {
	t.Helper()
	now = withDevices(t)
	registerRbcmd()
	globalSettings.RBCMD_Enabled = true
	out1 = &serialConnection{Capability: 0xFF, Queue: NewMessageQueue(64), InputProtocol: SERIAL_INPUT_MESSAGES}
	out2 = &serialConnection{Capability: 0xFF, Queue: NewMessageQueue(64)}
	clientConnections = map[string]connection{"/dev/out1": out1, "/dev/out2": out2}
	noteSerialOutput("/dev/out1")
	noteSerialOutput("/dev/out2")
	handleSerialMessages("/dev/out1", helloP1, now)
	return now, out1, out2
}

func rbcmdCall(method, path, from, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://rb01"+path, strings.NewReader(body))
	r.RemoteAddr = from
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	http.DefaultServeMux.ServeHTTP(w, r)
	return w
}

// post sends a command, a second after the one before, and gives the status and the answer.
func post(t *testing.T, from, body string, header ...string) (int, map[string]any) {
	t.Helper()
	stratuxClock.Time = stratuxClock.Time.Add(time.Second)
	w := rbcmdCall("POST", "/rbcmd", from, body, header...)
	var answer map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		t.Fatalf("%s: answer %q: %s", body, w.Body, err)
	}
	return w.Code, answer
}

func command(target, line string, confirmed bool) string {
	b, _ := json.Marshal(map[string]any{"target": target, "line": line, "confirmed": confirmed})
	return string(b)
}

func history(t *testing.T, since int) (list []rbcmdRecord) {
	t.Helper()
	w := rbcmdCall("GET", fmt.Sprintf("/rbcmd/history?since=%d", since), fromScreen, "")
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 {
		t.Fatalf("history: %d %q", w.Code, w.Body)
	}
	return list
}

// sentBack is the confirmation of a line by a device.
func sentBack(line string) string {
	return strings.TrimSpace(appendNmeaChecksum("$RBDIA,0,SYS," + rbcmdClean(line)))
}

// Every status of the interface, and only a 200 writes.
// Covers: RB-HLR-CMD-010, RB-HLR-CMD-050
func TestRbcmdPostStatus(t *testing.T) {
	if !inChild(t) {
		return
	}
	_, out1, out2 := rbcmdBench(t)
	noteSerialOutput("/dev/closed")
	noteSerialOutput("/dev/held")
	setSerialHold("/dev/held")
	defer setSerialHold("")
	light := command("/dev/out1", "LIGHT,60", false)
	form := []string{"Content-Type", "application/x-www-form-urlencoded"}
	for _, c := range []struct {
		name, from, body string
		header           []string
		status           int
	}{
		{"no such port", fromScreen, command("/dev/none", "LIGHT,60", false), nil, 404},
		{"no port", fromScreen, command("", "LIGHT,60", false), nil, 404},
		{"closed", fromScreen, command("/dev/closed", "LIGHT,60", false), nil, 503},
		{"held by a firmware install", fromScreen, command("/dev/held", "LIGHT,60", false), nil, 503},
		{"value too large", fromScreen, command("/dev/out1", "LIGHT,101", false), nil, 422},
		{"not a command", fromScreen, command("/dev/out1", "$PFLAC,R,ID", true), nil, 422},
		{"not JSON", fromScreen, "LIGHT,60", nil, 422},
		{"a form", fromScreen, light, form, 422},
		{"text", fromScreen, light, []string{"Content-Type", "text/plain"}, 422},
		{"1 MB", fromScreen, `{"target":"/dev/out1","line":"` + strings.Repeat("A", 1<<20) + `"}`, nil, 422},
		{"another site", fromScreen, light, []string{"Origin", "http://example.com"}, 403},
		{"no site", fromScreen, light, []string{"Origin", "null"}, 403},
		{"the network", fromNetwork, light, nil, 403},
		{"the network that says local", fromNetwork, `{"target":"/dev/out1","line":"LIGHT,60","local":true,"Local":true}`, nil, 403},
		{"to be confirmed", fromScreen, command("/dev/out1", "QNH,1013", false), nil, 409},
	} {
		status, answer := post(t, c.from, c.body, c.header...)
		if status != c.status || answer["reason"] == "" || answer["reason"] == nil {
			t.Errorf("%s: %d %v, want %d with a reason", c.name, status, answer, c.status)
		}
		if status == 409 && (answer["line"] != strings.TrimSpace(appendNmeaChecksum("$RBCMD,QNH,1013")) || answer["class"] != "B") {
			t.Errorf("%s: %v", c.name, answer)
		}
	}
	if got := append(queuedLines(out1), queuedLines(out2)...); len(got) != 0 || len(history(t, 0)) != 0 {
		t.Fatalf("a refused command is written: %q, history %+v", got, history(t, 0))
	}

	for i, from := range []string{fromScreen, "[::1]:50000"} {
		status, answer := post(t, from, light, "Origin", "http://rb01")
		want := map[string]any{"id": float64(i + 1), "line": "$RBCMD,LIGHT,60*02", "class": "A", "result": "sent"}
		if status != 200 || !reflect.DeepEqual(answer, want) {
			t.Errorf("from %s: %d %v, want %v", from, status, answer, want)
		}
	}
	if got := queuedLines(out1); !reflect.DeepEqual(got, []string{commandLight, commandLight}) || len(queuedLines(out2)) != 0 {
		t.Errorf("written: %q and %q", got, queuedLines(out2))
	}
	globalSettings.RBCMD_NetworkAllowed = true
	if status, answer := post(t, fromNetwork, light); status != 200 {
		t.Errorf("allowed from the network: %d %v", status, answer)
	}

	// The device holds one line: the next needs 250 ms
	stratuxClock.Time = stratuxClock.Time.Add(249 * time.Millisecond)
	if w := rbcmdCall("POST", "/rbcmd", fromScreen, light); w.Code != 429 {
		t.Errorf("249 ms after: %d %s", w.Code, w.Body)
	}
	if w := rbcmdCall("POST", "/rbcmd", fromScreen, command("/dev/out2", "LIGHT,60", true)); w.Code != 200 {
		t.Errorf("at once to another port: %d %s", w.Code, w.Body)
	}
	stratuxClock.Time = stratuxClock.Time.Add(time.Millisecond)
	if w := rbcmdCall("POST", "/rbcmd", fromScreen, light); w.Code != 200 {
		t.Errorf("250 ms after: %d %s", w.Code, w.Body)
	}

	if w := rbcmdCall("GET", "/rbcmd", fromScreen, ""); w.Code != 405 {
		t.Errorf("GET /rbcmd: %d", w.Code)
	}
	globalSettings.RBCMD_Enabled = false
	for _, path := range []string{"/rbcmd/targets", "/rbcmd/catalogue", "/rbcmd/history"} {
		if w := rbcmdCall("GET", path, fromScreen, ""); w.Code != 403 {
			t.Errorf("%s while switched off: %d", path, w.Code)
		}
	}
	if status, _ := post(t, fromScreen, light); status != 403 {
		t.Errorf("a command while switched off: %d", status)
	}
}

// The ports with what their devices obey, and the catalogue.
// Covers: RB-HLR-CMD-010
func TestRbcmdTargetsAndCatalogue(t *testing.T) {
	if !inChild(t) {
		return
	}
	rbcmdBench(t)
	globalSettings.RBCMD_Devices = map[string]string{"/dev/out2": "RB-11 engine"}
	var list []struct {
		Id, Label, Model     string
		Open, Held, ReadBack bool
		Offer                []string
	}
	w := rbcmdCall("GET", "/rbcmd/targets", fromNetwork, "")
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 4 {
		t.Fatalf("targets: %s", w.Body)
	}
	if d := list[0]; d.Id != "/dev/out1" || !d.Open || !d.ReadBack || d.Model != "" || !strings.Contains(strings.Join(d.Offer, " "), "LIGHT") {
		t.Errorf("the RB-02: %+v", d)
	}
	if d := list[1]; d.Id != "/dev/out2" || !d.Open || d.ReadBack || d.Model != "RB-11 engine" || !strings.Contains(strings.Join(d.Offer, " "), "TCCAL") {
		t.Errorf("the port with a model: %+v", d)
	}
	if d := list[2]; d.Id != "/dev/ttyACM2" || d.Open || d.Offer == nil || len(d.Offer) != 0 {
		t.Errorf("a port with no device: %+v", d)
	}
	var catalogue map[string]any
	w = rbcmdCall("GET", "/rbcmd/catalogue", fromScreen, "")
	if json.Unmarshal(w.Body.Bytes(), &catalogue) != nil || catalogue["version"] == nil || catalogue["commands"] == nil || catalogue["models"] == nil || catalogue["groups"] == nil {
		t.Errorf("catalogue: %.200s", w.Body)
	}
}

// The device sends the line back from the same port in 2 s: confirmed, and no alert.
// Covers: RB-HLR-CMD-080
func TestRbcmdConfirmation(t *testing.T) {
	if !inChild(t) {
		return
	}
	_, out1, _ := rbcmdBench(t)
	noteSerialOutput("/dev/out3")
	clientConnections["/dev/out3"] = &serialConnection{Capability: 0xFF, Queue: NewMessageQueue(64), InputProtocol: SERIAL_INPUT_MESSAGES}
	long := "NEW," + strings.Repeat("1", 60) // sent back cut at 62
	for _, c := range []struct {
		name, line, port, back string
		after                  time.Duration
		result                 string
		answers                []string
	}{
		{"in 1.9 s", "LIGHT,60", "/dev/out1", "", 1900 * time.Millisecond, "confirmed", []string{}},
		{"in 2.1 s", "LIGHT,60", "/dev/out1", "", 2100 * time.Millisecond, "no answer", []string{"sent back late"}},
		{"in a minute", "LIGHT,60", "/dev/out1", "", time.Minute, "no answer", []string{"sent back late"}},
		{"from another port", "LIGHT,60", "/dev/out3", "", time.Second, "no answer", []string{}},
		{"cut at 62", long, "/dev/out1", "", time.Second, "confirmed", []string{}},
		{"the line itself", "LIGHT,60", "/dev/out1", "$RBCMD,LIGHT,60*02", time.Second, "no answer", []string{}},
		{"another line", "LIGHT,60", "/dev/out1", sentBack("$RBCMD,LIGHT,61*03"), time.Second, "no answer", []string{"SYS: RBCMD;LIGHT;61 03"}},
	} {
		alerts.alertsData = []interface{}{}
		handleSerialMessages("/dev/out1", helloP1, stratuxClock.Time)
		status, answer := post(t, fromScreen, command("/dev/out1", c.line, true))
		if status != 200 {
			if c.line != long {
				t.Fatalf("%s: %d %v", c.name, status, answer)
			}
			b, _ := json.Marshal(map[string]any{"target": "/dev/out1", "line": c.line, "confirmed": true, "raw": true})
			if status, answer = post(t, fromScreen, string(b)); status != 200 {
				t.Fatalf("%s: %d %v", c.name, status, answer)
			}
		}
		id := int(answer["id"].(float64))
		back := c.back
		if back == "" {
			back = sentBack(answer["line"].(string))
		}
		stratuxClock.Time = stratuxClock.Time.Add(c.after)
		handleSerialMessages(c.port, back, stratuxClock.Time)
		stratuxClock.Time = stratuxClock.Time.Add(3 * time.Second)
		if got := history(t, id-1); len(got) != 1 || got[0].Result != c.result || !reflect.DeepEqual(got[0].Answers, c.answers) {
			t.Errorf("%s: %+v, want %q %q", c.name, got, c.result, c.answers)
		}
		// Only what is no confirmation of a command to that port is an alert
		if got, want := len(alerts.alertsData) > 0, c.name == "from another port" || c.name == "another line"; got != want {
			t.Errorf("%s: alerts %+v", c.name, alerts.alertsData)
		}
		stratuxClock.Time = stratuxClock.Time.Add(10 * time.Second)
	}
	if n := len(queuedLines(out1)); n != 7 {
		t.Errorf("%d lines written for 7 commands: a command is never sent again", n)
	}

	// Two equal commands: the answer is that of the one that still waits
	handleSerialMessages("/dev/out1", helloP1, stratuxClock.Time)
	_, first := post(t, fromScreen, command("/dev/out1", "LIGHT,60", false))
	stratuxClock.Time = stratuxClock.Time.Add(2 * time.Second)
	post(t, fromScreen, command("/dev/out1", "LIGHT,60", false))
	handleSerialMessages("/dev/out1", sentBack(commandLight), stratuxClock.Time)
	if got := history(t, int(first["id"].(float64))-1); len(got) != 2 || got[0].Result != "no answer" || got[1].Result != "confirmed" {
		t.Errorf("two equal commands: %+v", got)
	}

	// A port RB-01 does not read
	if _, answer := post(t, fromScreen, command("/dev/out2", "LIGHT,60", true)); answer["result"] != "not readable" {
		t.Errorf("a port not read: %v", answer)
	}
}

// What the device says in the 5 s after a command is its answer, and an alert as always.
// Covers: RB-HLR-CMD-080
func TestRbcmdRefusedByTheDevice(t *testing.T) {
	if !inChild(t) {
		return
	}
	rbcmdBench(t)
	_, answer := post(t, fromScreen, command("/dev/out1", "CAGE", true))
	handleSerialMessages("/dev/out1", sentBack(answer["line"].(string)), stratuxClock.Time)
	say := func(after time.Duration, text string) {
		stratuxClock.Time = stratuxClock.Time.Add(after)
		handleSerialMessages("/dev/out1", strings.TrimSpace(appendNmeaChecksum("$RBDIA,1,ATT,"+text)), stratuxClock.Time)
	}
	say(time.Second, "CAGE refused, moving")
	say(4100*time.Millisecond, "something else")
	got := history(t, 0)
	if len(got) != 1 || got[0].Result != "confirmed" || !reflect.DeepEqual(got[0].Answers, []string{"ATT: CAGE refused, moving"}) {
		t.Errorf("history %+v", got)
	}
	if len(alerts.alertsData) != 2 {
		t.Errorf("%d alerts, want 2: %+v", len(alerts.alertsData), alerts.alertsData)
	}
}

// A command that goes is one row of the flight log and no alert. A typed serial number is cut
// to its last 4 characters in the flight log, the daemon log and the history.
// Covers: RB-HLR-CMD-060
func TestRbcmdFlightLog(t *testing.T) {
	if !inChild(t) {
		return
	}
	rbcmdBench(t)
	h := helloOf(t, helloP1)
	h.Protocol = 2 // RESET
	rbdspMu.Lock()
	kept := rbdspHellos["/dev/out1"]
	kept.Protocol = 2
	rbdspHellos["/dev/out1"] = kept
	rbdspMu.Unlock()
	rows := withFlightLog(t, true)
	var daemonLog bytes.Buffer
	log.SetOutput(&daemonLog)

	reset := "RESET,ALL," + h.Serial
	if status, answer := post(t, fromScreen, command("/dev/out1", reset, false)); status != 409 {
		t.Fatalf("not confirmed: %d %v", status, answer)
	}
	status, answer := post(t, fromScreen, command("/dev/out1", reset, true))
	if status != 200 {
		t.Fatalf("%d %v", status, answer)
	}
	handleSerialMessages("/dev/out1", sentBack(answer["line"].(string)), stratuxClock.Time)
	handleSerialMessages("/dev/out1", strings.TrimSpace(appendNmeaChecksum("$RBDIA,1,SYS,erasing "+h.Serial)), stratuxClock.Time)

	got := alertRows(t, rows)
	if len(got) != 2 || got[0].Event != ALERT_LOG_COMMAND || got[0].Active || !strings.HasPrefix(got[0].Title, "$RBCMD,RESET,ALL,...1E20*") ||
		!strings.HasSuffix(got[0].Title, " from the screen to /dev/out1") {
		t.Errorf("flight log %+v", got)
	}
	list := history(t, 0)
	if len(list) != 1 || list[0].Class != "F" || list[0].Result != "confirmed" || !strings.Contains(list[0].Line, "...1E20") {
		t.Errorf("history %+v", list)
	}
	for where, text := range map[string]string{"flight log": fmt.Sprint(got), "history": fmt.Sprintf("%+v", list), "daemon log": daemonLog.String()} {
		if strings.Contains(text, h.Serial) || !strings.Contains(text, "1E20") {
			t.Errorf("the serial number in the %s: %s", where, text)
		}
	}
}

// The history has the last 100 commands.
// Covers: RB-HLR-CMD-080
func TestRbcmdHistoryIsShort(t *testing.T) {
	if !inChild(t) {
		return
	}
	rbcmdBench(t)
	for i := 0; i < 130; i++ {
		post(t, fromScreen, command("/dev/out2", "LIGHT,60", true))
	}
	if all, some := history(t, 0), history(t, 128); len(all) != 100 || all[0].Id != 31 || all[99].Id != 130 || len(some) != 2 {
		t.Errorf("%d kept, %d after 128", len(all), len(some))
	}
}

// Commands from the network can be allowed from the screen only.
// Covers: RB-HLR-CMD-050
func TestRbcmdSettings(t *testing.T) {
	if !inChild(t) {
		return
	}
	withDevices(t)
	set := func(from, body string) {
		r := httptest.NewRequest("POST", "/setSettings", strings.NewReader(body))
		r.RemoteAddr = from
		handleSettingsSetRequest(httptest.NewRecorder(), r)
	}
	globalSettings.RBCMD_Enabled = true
	set(fromNetwork, `{"RBCMD_NetworkAllowed":true,"RBCMD_Enabled":false}`)
	if globalSettings.RBCMD_NetworkAllowed || globalSettings.RBCMD_Enabled {
		t.Errorf("from the network: allowed %v, enabled %v", globalSettings.RBCMD_NetworkAllowed, globalSettings.RBCMD_Enabled)
	}
	set(fromScreen, `{"RBCMD_NetworkAllowed":true,"RBCMD_Enabled":true}`)
	if !globalSettings.RBCMD_NetworkAllowed || !globalSettings.RBCMD_Enabled {
		t.Error("the screen cannot set them")
	}
	set(fromNetwork, `{"RBCMD_NetworkAllowed":false}`)
	set(fromScreen, `{"RBCMD_NetworkAllowed":"no"}`)
	if !globalSettings.RBCMD_NetworkAllowed {
		t.Error("changed from the network, or by a text")
	}
	set(fromNetwork, `{"RBCMD_Devices":{"/dev/a":"RB-11 sensor","/dev/b":"RB-99","rel":"RB-02","/dev/c":5}}`)
	if want := map[string]string{"/dev/a": "RB-11 sensor"}; !reflect.DeepEqual(globalSettings.RBCMD_Devices, want) {
		t.Errorf("models %v, want %v", globalSettings.RBCMD_Devices, want)
	}
	readSettings()
	if !globalSettings.RBCMD_NetworkAllowed || globalSettings.RBCMD_Devices["/dev/a"] != "RB-11 sensor" {
		t.Errorf("not kept: %v %v", globalSettings.RBCMD_NetworkAllowed, globalSettings.RBCMD_Devices)
	}
	defaultSettings()
	if !globalSettings.RBCMD_Enabled || globalSettings.RBCMD_NetworkAllowed || globalSettings.RBCMD_Devices != nil {
		t.Error("the defaults")
	}
}

// Moving is the rule of the calibrations, and a hangar without GPS and airspeed refuses nothing.
// Covers: RB-HLR-CMD-170, RB-HLR-CMD-190
func TestRbcmdSpeedCheck(t *testing.T) {
	if !inChild(t) {
		return
	}
	_, out1, _ := rbcmdBench(t)
	globalStatus.GPS_connected = true
	total := 0
	written := func() int { // since the last call
		n := len(queuedLines(out1)) - total
		total += n
		return n
	}
	for _, c := range []struct {
		name   string
		fixAge time.Duration // -1: no fix since the start
		gs     float64
		ias    float32 // 0: no pitot
		reason string
	}{
		{"a hangar, no fix and no airspeed", -1, 0, 0, ""},
		{"parked", 0, 1.2, 0, ""},
		{"parked in a breeze", 0, 0, 15, ""},
		{"ground speed", 0, 6, 0, "the aircraft is moving at 6 kt"},
		{"airspeed without a fix", -1, 0, 31, "airspeed is 31 kt"},
		{"the fix lost while moving", time.Minute, 95, 0, "lost while moving at 95 kt"},
	} {
		stratuxClock.Time = stratuxClock.Time.Add(2 * time.Minute)
		mySituation.GPSLastFixLocalTime, mySituation.PitotLastMeasurementTime, mySituation.GPSFixQuality = time.Time{}, time.Time{}, 1
		if c.fixAge >= 0 {
			mySituation.GPSLastFixLocalTime = stratuxClock.Time.Add(time.Second - c.fixAge)
		}
		mySituation.GPSGroundSpeed, mySituation.IndicatedAirSpeed = c.gs, c.ias
		if c.ias > 0 {
			mySituation.PitotLastMeasurementTime = stratuxClock.Time.Add(time.Second)
		}
		for _, line := range []string{"CAGE", "NEW,1"} {
			status, answer := post(t, fromScreen, command("/dev/out1", line, true))
			n := written()
			if c.reason == "" && (status != 200 || n != 1) {
				t.Errorf("%s, %s: %d %v, %d written; want it sent", c.name, line, status, answer, n)
			}
			if c.reason != "" && (status != 403 || n != 0 || !strings.Contains(fmt.Sprint(answer["reason"]), c.reason)) {
				t.Errorf("%s, %s: %d %v, %d written; want 403, %s", c.name, line, status, answer, n, c.reason)
			}
		}
		if status, answer := post(t, fromScreen, command("/dev/out1", "LIGHT,60", true)); status != 200 || written() != 1 {
			t.Errorf("%s, LIGHT: %d %v; want it sent", c.name, status, answer)
		}
	}
}

// The aircraft starts to move after the question, and after the request was accepted.
// Covers: RB-HLR-CMD-200
func TestRbcmdSpeedCheckBeforeTheWrite(t *testing.T) {
	if !inChild(t) {
		return
	}
	_, out1, _ := rbcmdBench(t)
	defer func(f func() string) { rbcmdMotion = f }(rbcmdMotion)
	const why = "the aircraft is moving at 12 kt"
	rbcmdMotion = func() string { return "" }
	if status, _ := post(t, fromScreen, command("/dev/out1", "CAGE", false)); status != 409 {
		t.Fatalf("the question: %d", status)
	}
	rbcmdMotion = func() string { return why }
	if status, answer := post(t, fromScreen, command("/dev/out1", "CAGE", true)); status != 403 || !strings.Contains(fmt.Sprint(answer["reason"]), why) {
		t.Errorf("moving when the pilot confirms: %d %v", status, answer)
	}
	if h := history(t, 0); len(h) != 0 {
		t.Errorf("refused at the request, and in the history: %+v", h)
	}
	for _, line := range []string{"CAGE", "LIGHT,60"} {
		asked, want := 0, 200
		if line == "CAGE" {
			want = 403
		}
		rbcmdMotion = func() string {
			if asked++; asked == 1 {
				return ""
			}
			return why
		}
		status, answer := post(t, fromScreen, command("/dev/out1", line, true))
		if written := queuedLines(out1); status != want || (len(written) == 1) != (want == 200) {
			t.Errorf("%s, moving just before the write: %d %v, written %q; want %d", line, status, answer, written, want)
		}
		if h := history(t, 0); want == 403 && (len(h) == 0 || h[len(h)-1].Result != "failed" || !strings.Contains(h[len(h)-1].Reason, why)) {
			t.Errorf("%s: history %+v; want it failed, with the reason", line, h)
		}
	}
}
