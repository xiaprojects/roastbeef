/*
	uisockets_test.go: the two sockets that replaced polling on the display.

	/alerts/ws carries the whole alert list, once on connect and again on every
	change, /playback/ws does the same for the recordings in the playback
	folder and /timers/ws for the timers. Both are driven through the real handlers by a real WebSocket client.
	The goroutines that pace them (alertsListSender, playbackWatcher) run forever
	on the package globals, so each test does their one step itself instead.
*/

package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

// dialSocket serves handler, connects to it and waits until the broadcaster has the socket
func dialSocket(t *testing.T, handler func(*websocket.Conn), broadcaster *uibroadcaster) *websocket.Conn {
	t.Helper()
	server := httptest.NewServer(websocket.Server{Handler: websocket.Handler(handler)})
	t.Cleanup(server.Close)
	conn, err := websocket.Dial("ws"+strings.TrimPrefix(server.URL, "http"), "", "http://localhost/")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	for deadline := time.Now().Add(2 * time.Second); !broadcaster.HasSockets(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("socket never subscribed")
		}
	}
	return conn
}

// receiveJSON reads the next message into v, failing the test after two seconds
func receiveJSON(t *testing.T, conn *websocket.Conn, v interface{}) {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var text string
	if err := websocket.Message.Receive(conn, &text); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(text), v); err != nil {
		t.Fatalf("%q: %s", text, err)
	}
}

// drainAlertsListChanged empties the pending change, as alertsListSender would; true if there was one
func drainAlertsListChanged() bool {
	select {
	case <-alertsListChanged:
		return true
	default:
		return false
	}
}

// What alertsListSender does on a change, without its pacing
func sendAlertsListStep(t *testing.T) {
	t.Helper()
	if !drainAlertsListChanged() {
		t.Fatal("the change did not wake the sender")
	}
	alertsListUpdate.Send(alertsListJSON())
}

// The list on connect, then a new alert, an alert going inactive, and nothing for no change.
func TestAlertsListSocketFollowsTheList(t *testing.T) {
	withAlerts(t)
	saved := alertsListUpdate
	t.Cleanup(func() { alertsListUpdate = saved })
	alertsListUpdate = NewUIBroadcaster()
	drainAlertsListChanged()

	conn := dialSocket(t, handleAlertsListWS, alertsListUpdate)
	var list []Alert
	receiveJSON(t, conn, &list)
	if len(list) != 0 {
		t.Fatalf("on connect: %v, want the empty list", list)
	}

	id := alerts.pushEvent(Alert{Type: EVENT_TYPE_EMS_RULE_RED, Title: "Oil", Timestamp: time.Now(), Active: true})
	sendAlertsListStep(t)
	receiveJSON(t, conn, &list)
	if len(list) != 1 || list[0].Id != id || !list[0].Active || list[0].Title != "Oil" {
		t.Fatalf("after pushEvent: %+v", list)
	}

	alerts.pushEvent(Alert{Id: id, Active: false})
	sendAlertsListStep(t)
	receiveJSON(t, conn, &list)
	if len(list) != 1 || list[0].Active {
		t.Fatalf("after going inactive: %+v", list)
	}

	alerts.pushEvent(Alert{Id: id, Active: false})
	if drainAlertsListChanged() {
		t.Error("an inactive alert staying inactive woke the sender")
	}
	alerts.pushEvent(Alert{Id: 1, Active: true}) // no such alert
	if drainAlertsListChanged() {
		t.Error("an update of an unknown Id woke the sender")
	}
}

// /getAlerts answers what /alerts/ws carries.
func TestAlertsRequestMatchesTheSocket(t *testing.T) {
	withAlerts(t)
	alerts.pushEvent(Alert{Type: EVENT_TYPE_EMS_RULE_YELLOW, Title: "CHT", Timestamp: time.Now()})
	recorder := httptest.NewRecorder()
	handleAlertsRequest(recorder, httptest.NewRequest("GET", "/getAlerts", nil))
	if got, want := strings.TrimSpace(recorder.Body.String()), string(alertsListJSON()); got != want {
		t.Errorf("/getAlerts %s, socket %s", got, want)
	}
}

// The folder on connect, then a recording appearing, growing and going; nothing when it holds still.
func TestPlaybackSocketFollowsTheFolder(t *testing.T) {
	savedDir, savedUpdate := STRATUX_WWW_DIR, playbackUpdate
	t.Cleanup(func() { STRATUX_WWW_DIR, playbackUpdate = savedDir, savedUpdate })
	STRATUX_WWW_DIR = t.TempDir() + "/"
	folder := filepath.Join(STRATUX_WWW_DIR, "playback")
	if err := os.Mkdir(folder, 0755); err != nil {
		t.Fatal(err)
	}
	playbackUpdate = NewUIBroadcaster()
	if playbackWatchStep(nil) != nil {
		t.Error("the folder was read with no display connected")
	}

	conn := dialSocket(t, handlePlaybackWS, playbackUpdate)
	var list []RadioPlayback
	receiveJSON(t, conn, &list)
	if len(list) != 0 {
		t.Fatalf("on connect: %v, want the empty list", list)
	}
	last := playbackWatchStep(nil) // the first read sends even if nothing changed
	receiveJSON(t, conn, &list)

	recording := filepath.Join(folder, "radio_20261110_101500_122500000.mp3")
	if err := os.WriteFile(recording, []byte("ID3"), 0644); err != nil {
		t.Fatal(err)
	}
	last = playbackWatchStep(last)
	receiveJSON(t, conn, &list)
	if len(list) != 1 || list[0].Path != "/playback/radio_20261110_101500_122500000.mp3" || list[0].Size != 3 {
		t.Fatalf("after a recording: %+v", list)
	}

	if err := os.WriteFile(recording, []byte("ID3 and more"), 0644); err != nil {
		t.Fatal(err)
	}
	last = playbackWatchStep(last)
	receiveJSON(t, conn, &list)
	if len(list) != 1 || list[0].Size != 12 {
		t.Fatalf("after the recording grew: %+v", list)
	}

	// Nothing changed: no message, so the next one received is the removal
	last = playbackWatchStep(last)
	os.Remove(recording)
	playbackWatchStep(last)
	receiveJSON(t, conn, &list)
	if len(list) != 0 {
		t.Fatalf("after the removal: %+v", list)
	}
}

// A missing folder is the empty list on the socket, as on /playback.
func TestPlaybackSocketWithoutFolder(t *testing.T) {
	savedDir, savedUpdate := STRATUX_WWW_DIR, playbackUpdate
	t.Cleanup(func() { STRATUX_WWW_DIR, playbackUpdate = savedDir, savedUpdate })
	STRATUX_WWW_DIR = t.TempDir() + "/"
	playbackUpdate = NewUIBroadcaster()

	conn := dialSocket(t, handlePlaybackWS, playbackUpdate)
	var list []RadioPlayback
	receiveJSON(t, conn, &list)
	if list == nil || len(list) != 0 {
		t.Fatalf("%v, want []", list)
	}
	recorder := httptest.NewRecorder()
	handlePlaybackGet(recorder, httptest.NewRequest("GET", "/playback", nil))
	if got := strings.TrimSpace(recorder.Body.String()); got != "[]" {
		t.Errorf("/playback answered %q", got)
	}
}

// withTimers: two stopped timers, a countdown and a chrono, and a fresh /timers/ws broadcaster
func withTimers(t *testing.T) {
	t.Helper()
	saved, savedUpdate := timers, timersListUpdate
	t.Cleanup(func() { timers, timersListUpdate = saved, savedUpdate })
	timers = TimersStratuxPlugin{
		timersDataMutex: &sync.Mutex{},
		timersData:      []SingleTimer{{0, 1200, false, false}, {0, 0, false, false}},
	}
	timersListUpdate = NewUIBroadcaster()
	drainTimersListChanged()
}

// drainTimersListChanged empties the pending change, as timersListSender would; true if there was one
func drainTimersListChanged() bool {
	select {
	case <-timersListChanged:
		return true
	default:
		return false
	}
}

// What timersListSender does on a change
func sendTimersListStep(t *testing.T) {
	t.Helper()
	if !drainTimersListChanged() {
		t.Fatal("the change did not wake the sender")
	}
	timersListUpdate.Send(timersListJSON())
}

// timersRequest runs one request through the /timers handler
func timersRequest(method, path, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handleTimersRest(recorder, httptest.NewRequest(method, path, strings.NewReader(body)))
	return recorder
}

// The list on connect, then create, start, delete and a countdown firing each push the list.
func TestTimersSocketFollowsTheList(t *testing.T) {
	withTimers(t)
	conn := dialSocket(t, handleTimersWS, timersListUpdate)
	var list []SingleTimer
	receiveJSON(t, conn, &list)
	if len(list) != 2 || list[0].CountDown != 1200 {
		t.Fatalf("on connect: %+v", list)
	}

	timersRequest("PUT", "/timers", "")
	sendTimersListStep(t)
	receiveJSON(t, conn, &list)
	if len(list) != 3 {
		t.Fatalf("after PUT: %+v", list)
	}

	epoch := time.Now().Unix() - 1300
	timersRequest("POST", "/timers", fmt.Sprintf(`{"0":{"CountDown":1200,"Epoch":%d,"Status":true,"Fired":false}}`, epoch))
	sendTimersListStep(t)
	receiveJSON(t, conn, &list)
	if !list[0].Status || list[0].Epoch != epoch {
		t.Fatalf("after POST: %+v", list)
	}

	// The countdown is 100 s past its end: it fires once
	if fired := timers.fireDue(time.Now().Unix()); len(fired) != 1 || fired[0] != 0 {
		t.Fatalf("fireDue: %v, want [0]", fired)
	}
	if fired := timers.fireDue(time.Now().Unix()); len(fired) != 0 {
		t.Fatalf("fireDue again: %v, want none", fired)
	}

	timersRequest("DELETE", "/timers/1", "")
	sendTimersListStep(t)
	receiveJSON(t, conn, &list)
	if len(list) != 2 || list[0].CountDown != 1200 {
		t.Fatalf("after DELETE /timers/1: %+v", list)
	}
}

// A POST of an index that does not exist, or a DELETE of one, changes nothing and sends nothing.
func TestTimersNoChangeSendsNothing(t *testing.T) {
	withTimers(t)
	timersRequest("POST", "/timers", `{"5":{"CountDown":60,"Status":true},"-1":{"Status":true}}`)
	if drainTimersListChanged() {
		t.Error("a POST of unknown indexes woke the sender")
	}
	timersRequest("DELETE", "/timers/5", "")
	if drainTimersListChanged() {
		t.Error("a DELETE of an unknown index woke the sender")
	}
	if recorder := timersRequest("DELETE", "/timers/ws", ""); recorder.Code != 400 {
		t.Errorf("DELETE /timers/ws: %d, want 400", recorder.Code)
	}
	if len(timers.timersData) != 2 {
		t.Errorf("the timers changed: %+v", timers.timersData)
	}
}

// GET /timers answers what /timers/ws carries.
func TestTimersRequestMatchesTheSocket(t *testing.T) {
	withTimers(t)
	if got, want := strings.TrimSpace(timersRequest("GET", "/timers", "").Body.String()), string(timersListJSON()); got != want {
		t.Errorf("GET /timers %s, socket %s", got, want)
	}
}

// Each of the six stream WebSockets must release its handler when the client closes,
// while keeping idle open connections alive and continuing to broadcast to them (#290).
func TestStreamSocketsReleaseOnClose(t *testing.T) {
	const closedClients = 20
	streams := []struct {
		name    string
		handler func(*websocket.Conn)
		update  **uibroadcaster
	}{
		{"/alerts", handleAlertsWS, &alertUpdate},
		{"/keypad", handleKeypadWS, &keypadUpdate},
		{"/autopilot", handleAutopilotWS, &autopilotUpdate},
		{"/radioStatus", handleRadioWS, &radioUpdate},
		{"/ems", handleEMSWS, &emsUpdate},
		{"/bridge/float/ws", handleBridgeFloatWS, &bridgeFloatUpdate},
	}

	waitFor := func(d time.Duration, cond func() bool) bool {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if cond() {
				return true
			}
		}
		return cond()
	}

	for _, c := range streams {
		c := c
		saved := *c.update
		t.Cleanup(func() { *c.update = saved })
		*c.update = NewUIBroadcaster()

		var running atomic.Int32
		server := httptest.NewServer(websocket.Server{Handler: func(conn *websocket.Conn) {
			running.Add(1)
			defer running.Add(-1)
			c.handler(conn)
		}})
		t.Cleanup(server.Close)
		wsURL := "ws" + strings.TrimPrefix(server.URL, "http")

		// One open client that never sends anything
		keeper, err := websocket.Dial(wsURL, "", "http://localhost/")
		if err != nil {
			t.Fatalf("%s: dial keeper: %v", c.name, err)
		}
		t.Cleanup(func() { keeper.Close() })
		if !waitFor(2*time.Second, func() bool { return running.Load() == 1 && (*c.update).HasSockets() }) {
			t.Fatalf("%s: keeper did not subscribe", c.name)
		}

		// Connect and close 20 clients
		for i := 0; i < closedClients; i++ {
			conn, err := websocket.Dial(wsURL, "", "http://localhost/")
			if err != nil {
				t.Fatalf("%s: dial %d: %v", c.name, i, err)
			}
			conn.Close()
		}

		// Broadcasts drop closed sockets and must still reach the open client
		(*c.update).Send([]byte(`{"seq":1}`))
		var msg map[string]int
		receiveJSON(t, keeper, &msg)
		if msg["seq"] != 1 {
			t.Fatalf("%s: keeper got %v, want seq 1", c.name, msg)
		}

		if !waitFor(3*time.Second, func() bool { return running.Load() == 1 }) {
			t.Errorf("%s: %d handlers still run 3 s after %d clients closed (want only the 1 open keeper)",
				c.name, running.Load(), closedClients)
		}

		// Idle open connection stays open with nothing sent by the client and still receives broadcasts
		time.Sleep(200 * time.Millisecond)
		if got := running.Load(); got != 1 {
			t.Errorf("%s: idle open client did not stay open: %d handlers running, want 1", c.name, got)
		}
		(*c.update).Send([]byte(`{"seq":2}`))
		receiveJSON(t, keeper, &msg)
		if msg["seq"] != 2 {
			t.Fatalf("%s: keeper after idle got %v, want seq 2", c.name, msg)
		}

		keeper.Close()
		if !waitFor(3*time.Second, func() bool { return running.Load() == 0 }) {
			t.Errorf("%s: %d handlers still run 3 s after keeper closed", c.name, running.Load())
		}
	}
}
