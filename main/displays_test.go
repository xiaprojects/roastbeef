/*
	displays_test.go: the connected displays (displays.go), from the heartbeat on the /keypad
	socket to the answer of GET /display, and a command for one display through PUT /remote/voice.
*/

package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

const heartbeatPrimario = `{"type":"heartbeat","id":"k3f9","name":"primario","width":1280,"height":800,` +
	`"audio":true,"audioAlerts":false,"page":"#/map","panels":["top","left"]}`

var displaysStart = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

// withDisplays starts with no display and a clock the test moves itself.
func withDisplays(t *testing.T) {
	t.Helper()
	savedClock, savedSeen, savedUpdate := stratuxClock, displaysSeen, keypadUpdate
	t.Cleanup(func() { stratuxClock, displaysSeen, keypadUpdate = savedClock, savedSeen, savedUpdate })
	stratuxClock = &monotonic{Time: displaysStart}
	displaysSeen = map[string]displaySeen{}
	keypadUpdate = NewUIBroadcaster()
}

func getDisplays(t *testing.T) map[string]displayInfo {
	t.Helper()
	w := httptest.NewRecorder()
	handleDisplayGet(w, httptest.NewRequest("GET", "/display", nil))
	list := map[string]displayInfo{}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("%q: %s", w.Body.String(), err)
	}
	return list
}

// waitDisplays waits for the socket reader to have n displays.
func waitDisplays(t *testing.T, n int) map[string]displayInfo {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		if list := getDisplays(t); len(list) == n {
			return list
		} else if time.Now().After(deadline) {
			t.Fatalf("%d displays, want %d: %+v", len(list), n, list)
		}
	}
}

// The whole way: a heartbeat on the socket, the dictionary from GET /display. The address and
// the age are the daemon's, whatever the display writes in them.
// Covers: RB-HLR-DSP-010
func TestDisplayHeartbeatIsListed(t *testing.T) {
	withDisplays(t)
	if w := httptest.NewRecorder(); true {
		handleDisplayGet(w, httptest.NewRequest("GET", "/display", nil))
		if w.Body.String() != "{}" {
			t.Errorf("no display: %q, want {}", w.Body.String())
		}
	}
	conn := dialSocket(t, handleKeypadWS, keypadUpdate)
	forged := strings.Replace(heartbeatPrimario, `"type"`, `"address":"1.2.3.4","ageMs":99999,"type"`, 1)
	if err := websocket.Message.Send(conn, forged); err != nil {
		t.Fatal(err)
	}
	want := displayInfo{Name: "primario", Width: 1280, Height: 800, Audio: true, Page: "#/map",
		Panels: []string{"left", "top"}, Address: "127.0.0.1"}
	if got := waitDisplays(t, 1)["k3f9"]; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// Listed for 60 s after the last heartbeat, then gone; a new heartbeat brings it back.
// Covers: RB-HLR-DSP-020
func TestDisplayLeavesAfterAMinute(t *testing.T) {
	withDisplays(t)
	displayHeard([]byte(heartbeatPrimario), "", displaysStart)
	for _, c := range []struct {
		after time.Duration
		n     int
	}{{0, 1}, {59 * time.Second, 1}, {60 * time.Second, 1}, {61 * time.Second, 0}} {
		list := connectedDisplays(displaysStart.Add(c.after))
		if len(list) != c.n {
			t.Errorf("after %s: %d displays, want %d", c.after, len(list), c.n)
		}
		if c.n == 1 && list["k3f9"].AgeMs != c.after.Milliseconds() {
			t.Errorf("after %s: age %d ms", c.after, list["k3f9"].AgeMs)
		}
	}
	if len(displaysSeen) != 0 {
		t.Error("the silent display is still in memory")
	}
	back := displaysStart.Add(5 * time.Minute)
	displayHeard([]byte(heartbeatPrimario), "", back)
	if len(connectedDisplays(back)) != 1 {
		t.Error("the display did not come back")
	}
}

// Two displays with one name, or with none, are two entries.
// Covers: RB-HLR-DSP-010
func TestDisplaysWithTheSameName(t *testing.T) {
	withDisplays(t)
	for _, id := range []string{"a", "b", "c", "d"} {
		name := map[string]string{"a": "primario", "b": "primario"}[id]
		displayHeard([]byte(fmt.Sprintf(`{"type":"heartbeat","id":"%s","name":"%s"}`, id, name)), "", displaysStart)
	}
	if list := getDisplays(t); len(list) != 4 || list["a"].Name != "primario" || list["b"].Name != "primario" {
		t.Errorf("%+v", list)
	}
}

// What is not a heartbeat changes nothing and leaves the socket open, both ways.
// Covers: RB-HLR-DSP-030
func TestDisplaySocketSurvivesBadFrames(t *testing.T) {
	withDisplays(t)
	conn := dialSocket(t, handleKeypadWS, keypadUpdate)
	for _, bad := range []string{
		"", "x", "[]", "null", `{"type":"other","id":"a"}`, `{"type":"heartbeat"}`,
		`{"type":"heartbeat","id":"a","width":"wide"}`, `{"type":"heartbeat","id":"a","width":-1}`,
		`{"type":"heartbeat","id":"` + strings.Repeat("a", displayIDMax+1) + `"}`,
		`{"type":"heartbeat","id":"a","name":"` + strings.Repeat("n", 3*displayFrameMax) + `"}`,
	} {
		if err := websocket.Message.Send(conn, bad); err != nil {
			t.Fatalf("%.40q: %s", bad, err)
		}
	}
	websocket.Message.Send(conn, heartbeatPrimario)
	if list := waitDisplays(t, 1); list["k3f9"].Name != "primario" {
		t.Errorf("%+v", list)
	}
	keypadUpdate.Send([]byte(`{"key":"1"}`))
	var msg map[string]string
	receiveJSON(t, conn, &msg)
	if msg["key"] != "1" {
		t.Errorf("key after the bad frames: %v", msg)
	}
}

// Text is cut, unknown panels dropped, and the list stops at displaysMax, the oldest out first.
// Covers: RB-HLR-DSP-030
func TestDisplayLimits(t *testing.T) {
	withDisplays(t)
	long := fmt.Sprintf(`{"type":"heartbeat","id":"long","name":"%s","page":"%s","panels":["left","left","x"]}`,
		strings.Repeat("è", 100), strings.Repeat("p", 500))
	if !displayHeard([]byte(long), "", displaysStart) {
		t.Fatal("refused")
	}
	d := getDisplays(t)["long"]
	if d.Name != strings.Repeat("è", displayNameMax) || len(d.Page) != displayPageMax || !reflect.DeepEqual(d.Panels, []string{"left"}) {
		t.Errorf("%+v", d)
	}
	for i := 0; i < displaysMax; i++ {
		now := displaysStart.Add(time.Duration(i+1) * time.Millisecond)
		displayHeard([]byte(fmt.Sprintf(`{"type":"heartbeat","id":"d%d"}`, i)), "", now)
	}
	list := getDisplays(t)
	if _, ok := list["long"]; ok || len(list) != displaysMax {
		t.Errorf("%d displays, oldest listed: %v", len(list), ok)
	}
	// One already listed pushes nobody out
	displayHeard([]byte(`{"type":"heartbeat","id":"d0"}`), "", displaysStart.Add(time.Second))
	if len(getDisplays(t)) != displaysMax {
		t.Error("a repeated heartbeat changed the list")
	}
}

// PUT /remote/voice passes the id of the display on; without one the message is what it was.
// Covers: RB-HLR-DSP-040
func TestRemoteCommandForOneDisplay(t *testing.T) {
	withDisplays(t)
	conn := dialSocket(t, handleKeypadWS, keypadUpdate)
	for body, want := range map[string]string{
		`{"source":"remote","target":"","targetId":"k3f9","key":"2","status":0}`: "k3f9",
		`{"source":"voice","target":"primario","key":"map","status":0}`:          "",
	} {
		handleRemotePut(httptest.NewRecorder(), httptest.NewRequest("PUT", "/remote/voice", strings.NewReader(body)))
		var msg map[string]interface{}
		receiveJSON(t, conn, &msg)
		if id, there := msg["targetId"]; there != (want != "") || (there && id != want) {
			t.Errorf("%s: sent on as %v", body, msg)
		}
	}
}
