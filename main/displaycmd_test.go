/*
	displaycmd_test.go: $RBCMD,NAV from a serial input to the default displays (displaycmd.go).
	The lines are those of rb-platform docs/display-control/interfaces.md.
*/

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

const knobDev = "/dev/serial/by-id/usb-knob"

// withNav starts with no display and a knob whose port was opened long ago. What is sent
// stays in the queue.
func withNav(t *testing.T) time.Time {
	t.Helper()
	withDisplays(t)
	saved := navPorts
	t.Cleanup(func() { navPorts = saved })
	navPorts = map[string]*navPort{}
	noteSerialOpened(knobDev, displaysStart)
	keypadUpdate = &uibroadcaster{messages: make(chan []byte, 1024)}
	return displaysStart.Add(time.Hour)
}

func displayBeat(id, name string, isDefault bool, at time.Time) {
	displayHeard([]byte(fmt.Sprintf(`{"type":"heartbeat","id":"%s","name":"%s","default":%v}`, id, name, isDefault)), "", at)
}

// sentKeys takes what is in the queue, as "id:key".
func sentKeys(t *testing.T) []string {
	t.Helper()
	keys := []string{}
	for len(keypadUpdate.messages) > 0 {
		var k KeyEvent
		if err := json.Unmarshal(<-keypadUpdate.messages, &k); err != nil {
			t.Fatal(err)
		}
		if k.Source != "device" || k.Status != 0 || k.Target != "" || k.TargetID == "" {
			t.Errorf("%+v; want a press of a device for one display by its id", k)
		}
		keys = append(keys, k.TargetID+":"+k.Key)
	}
	return keys
}

// Each key for one default display is the key of the USB knob, for that display only.
// Covers: RB-HLR-DSP-120
func TestNavWorksTheDefaultDisplay(t *testing.T) {
	now := withNav(t)
	displayBeat("panel", "primario", true, now)
	displayBeat("tablet", "tablet", false, now)
	displayHeard([]byte(`{"type":"heartbeat","id":"oldpage","name":""}`), "", now)
	for line, want := range map[string]string{
		"$RBCMD,NAV,,UP*2A": "1", "$RBCMD,NAV,,DOWN*3D": "3", "$RBCMD,NAV,,PUSH*31": "2",
		"$RBCMD,NAV,,A*6E": "A", "$RBCMD,NAV,,B*6D": "B", "$RBCMD,NAV,,C*6C": "C", "$RBCMD,NAV,,D*6B": "D",
		"$RBCMD,NAV,,PGPREV*29": "a", "$RBCMD,NAV,,PGNEXT*3F": "b",
	} {
		handleControlLine(knobDev, line, now)
		if got := sentKeys(t); !reflect.DeepEqual(got, []string{"panel:" + want}) {
			t.Errorf("%s sent %v, want panel:%s", line, got, want)
		}
	}
}

// None by default, two at the same time, and none that was silent for 25 s.
// Covers: RB-HLR-DSP-120
func TestNavWithNoneOrTwoDefaults(t *testing.T) {
	now := withNav(t)
	press := func(at time.Time) []string {
		handleControlLine(knobDev, "$RBCMD,NAV,,UP*2A", at)
		return sentKeys(t)
	}
	displayBeat("panel", "", false, now)
	if got := press(now); len(got) != 0 {
		t.Errorf("a new installation: %v, want nothing", got)
	}
	displayBeat("panel", "", true, now)
	displayBeat("tablet", "", true, now.Add(20*time.Second))
	if got := press(now.Add(24 * time.Second)); !reflect.DeepEqual(got, []string{"panel:1", "tablet:1"}) {
		t.Errorf("two defaults: %v", got)
	}
	if got := press(now.Add(25 * time.Second)); !reflect.DeepEqual(got, []string{"tablet:1"}) {
		t.Errorf("one silent for 25 s: %v, want the other only", got)
	}
	displayBeat("tablet", "", false, now.Add(26*time.Second))
	if got := press(now.Add(26 * time.Second)); len(got) != 0 {
		t.Errorf("switched off: %v", got)
	}
}

// Each reason alone, and the next good line is done. The other verbs of $RBCMD are not for RB-01.
// Covers: RB-HLR-DSP-125
func TestNavDropped(t *testing.T) {
	now := withNav(t)
	displayBeat("panel", "tablet", true, now)
	for _, line := range []string{
		"$RBCMD,NAV,,UP*2B",                     // checksum
		"$RBCMD,NAV,,E*6A", "$RBCMD,NAV,,up*2A", // not a key
		"$RBCMD,NAV,UP*06", "$RBCMD,NAV,,UP,1*37", // a field missing, one too many
		appendNmeaChecksum("$RBCMD,NAV,,"), appendNmeaChecksum("$RBCMD,NAV"), appendNmeaChecksum("$RBCMD"),
		appendNmeaChecksum("$RBCMD,NAV, ,UP"), // a name of nothing is not the default
		"$RBCMD,SHOW,,map*09",                 // not a screen
		appendNmeaChecksum("$RBCMD,SHOW,,UP"), appendNmeaChecksum("$RBCMD,NAV,,MAP"), appendNmeaChecksum("$RBCMD,SHOW,MAP"),
		appendNmeaChecksum("$RBCMD,SHOW,,MAP,1"), appendNmeaChecksum("$RBCMD,RESET"), appendNmeaChecksum("$RBCMD,,,UP"),
	} {
		now = now.Add(time.Second)
		handleControlLine(knobDev, line, now)
		if got := sentKeys(t); len(got) != 0 {
			t.Errorf("%s sent %v", line, got)
		}
		handleControlLine(knobDev, "$RBCMD,NAV,,A*6E", now)
		if got := sentKeys(t); len(got) != 1 {
			t.Errorf("after %s the next key gave %v", line, got)
		}
		displayBeat("panel", "tablet", true, now)
	}
}

// A port just opened, or opened again, can bring old presses. One nobody noted obeys nothing.
// Covers: RB-HLR-DSP-125
func TestNavAfterThePortWasOpened(t *testing.T) {
	now := withNav(t)
	displayBeat("panel", "", true, now)
	press := func(dev string, at time.Time) int {
		handleControlLine(dev, "$RBCMD,NAV,,UP*2A", at)
		return len(sentKeys(t))
	}
	noteSerialOpened(knobDev, now)
	for after, want := range map[time.Duration]int{0: 0, 999 * time.Millisecond: 0, time.Second: 1} {
		if got := press(knobDev, now.Add(after)); got != want {
			t.Errorf("%v after the port was opened: %d keys, want %d", after, got, want)
		}
	}
	if press("/dev/unknown", now) != 0 {
		t.Error("a port that was never opened moved a display")
	}
}

// 40 lines a second from one port, no more; another port is not held back.
// Covers: RB-HLR-DSP-125
func TestNavTooManyLines(t *testing.T) {
	now := withNav(t)
	displayBeat("panel", "", true, now)
	noteSerialOpened("/dev/ttyACM9", displaysStart)
	burst := func(dev string, n int, at time.Time) int {
		sent := 0
		for i := 0; i < n; i++ {
			handleControlLine(dev, "$RBCMD,NAV,,UP*2A", at.Add(time.Duration(i)*time.Millisecond))
			sent += len(sentKeys(t))
		}
		return sent
	}
	if got := burst(knobDev, 60, now); got != 40 {
		t.Errorf("60 lines at once: %d keys, want 40", got)
	}
	if got := burst("/dev/ttyACM9", 5, now); got != 5 {
		t.Errorf("another port: %d keys, want 5", got)
	}
	if got := burst(knobDev, 5, now.Add(1100*time.Millisecond)); got != 5 {
		t.Errorf("a second later: %d keys, want 5", got)
	}
}

// Displays that take nothing do not hold up the port, and old presses are not kept for them.
// Covers: RB-HLR-DSP-120
func TestNavNeverWaits(t *testing.T) {
	now := withNav(t)
	displayBeat("panel", "", true, now)
	keypadUpdate.messages = make(chan []byte) // nobody takes one
	done := make(chan struct{})
	go func() {
		handleControlLine(knobDev, "$RBCMD,NAV,,UP*2A", now)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the reader of the port waits for a display")
	}
	keypadUpdate.messages = make(chan []byte, 1024)
	for i := 0; i < 2*navMaxWaiting; i++ {
		handleControlLine(knobDev, "$RBCMD,NAV,,UP*2A", now.Add(time.Duration(i)*time.Second/10))
	}
	if n := len(sentKeys(t)); n != navMaxWaiting {
		t.Errorf("%d presses kept, want %d", n, navMaxWaiting)
	}
}

// The three kinds of serial input obey it, on a real tty to a real socket, within 200 ms. A
// line of the network takes no way to here: UDP, TCP, Bluetooth and HTTP have no reader that
// calls handleSerialLine.
// Covers: RB-HLR-DSP-120, RB-HLR-DSP-125
func TestNavFromEverySerialInput(t *testing.T) {
	if !inChild(t) {
		return
	}
	master, slave := openPty(t)
	now := withKnobs(t, slave)
	withDisplays(t)
	stratuxClock = &monotonic{Time: now}
	conn := dialSocket(t, handleKeypadWS, keypadUpdate)
	websocket.Message.Send(conn, `{"type":"heartbeat","id":"panel","name":"","default":true}`)
	if !waitDisplays(t, 1)["panel"].Default {
		t.Fatal("GET /display does not say that it is the default")
	}
	if !opened(controlSerialStep(now, map[string]time.Time{})) {
		t.Fatal("the knob is not open")
	}
	stratuxClock.Time = now.Add(2 * time.Second)
	start := time.Now()
	master.Write([]byte("$RBCMD,NAV,,DOWN*3D\r\n"))
	var k KeyEvent
	receiveJSON(t, conn, &k)
	if took := time.Since(start); k.Key != "3" || k.TargetID != "panel" || took > 200*time.Millisecond {
		t.Errorf("%+v after %v", k, took)
	}
	for name, take := range map[string]func(string, string, time.Time){"sensor": handleSerialLine, "messages only": handleSerialMessages} {
		noteSerialOpened(name, now)
		take(name, "$RBCMD,NAV,,PUSH*31", now.Add(2*time.Second))
		if receiveJSON(t, conn, &k); k.Key != "2" {
			t.Errorf("%s: %+v", name, k)
		}
	}
}

// The keypad mapping that is delivered has the keys the daemon sends, but D: that one waits
// for the pilot.
// Covers: RB-HLR-DSP-120
func TestNavKeysAreInTheKeypadMapping(t *testing.T) {
	buf, err := os.ReadFile("../web/settings/keypad.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Keypad struct {
			Prev   []string                     `json:"KEYPAD_MAPPING_PREV"`
			Tap    []string                     `json:"KEYPAD_MAPPING_TAP"`
			Next   []string                     `json:"KEYPAD_MAPPING_NEXT"`
			Direct map[string]map[string]string `json:"directKey"`
		} `json:"keypad"`
	}
	if err := json.Unmarshal(buf, &file); err != nil {
		t.Fatal(err)
	}
	for key, list := range map[string][]string{"UP": file.Keypad.Prev, "PUSH": file.Keypad.Tap, "DOWN": file.Keypad.Next} {
		if !strings.Contains(","+strings.Join(list, ",")+",", ","+navKeys[key]+",") {
			t.Errorf("%s sends %q, which is not in %v", key, navKeys[key], list)
		}
	}
	for key, page := range map[string]string{"A": "#/", "B": "#/radar", "C": "#/airfields"} {
		if got := file.Keypad.Direct[navKeys[key]]["href"]; got != page {
			t.Errorf("%s opens %q, want %q", key, got, page)
		}
	}
}

// Every screen of the interfaces is a word that the delivered keypad mapping opens.
// Covers: RB-HLR-DSP-150
func TestShowOpensEachScreen(t *testing.T) {
	now := withNav(t)
	displayBeat("panel", "", true, now)
	displayBeat("tablet", "", false, now)
	pages := deliveredPages(t)
	codes := []string{"HOM", "ATT", "SPD", "ALT", "TRN", "TRK", "VAR", "GMT", "MAP", "RDR", "CLK", "CHK", "EMS", "SYN", "AFD", "COM"}
	if len(codes) != len(displayScreens) {
		t.Errorf("%d screens, want %d", len(displayScreens), len(codes))
	}
	for _, code := range codes {
		handleControlLine(knobDev, appendNmeaChecksum("$RBCMD,SHOW,,"+code), now)
		word := screenWord(code)
		if got := sentKeys(t); !reflect.DeepEqual(got, []string{"panel:" + word}) || pages["directKey"][word].Href == "" {
			t.Errorf("%s sent %v, the word %q opens %q", code, got, word, pages["directKey"][word].Href)
		}
		now = now.Add(time.Second)
		displayBeat("panel", "", true, now)
	}
}

// A name works every display with that name and no other, never the default one instead.
// Covers: RB-HLR-DSP-170
func TestCommandForADisplayByItsName(t *testing.T) {
	now := withNav(t)
	displayBeat("a", "Tablet", false, now)
	displayBeat("b", " tablet ", false, now)
	displayBeat("c", "left panel", false, now)
	displayBeat("d", "Cabina, è", false, now)
	displayBeat("e", "", true, now)
	displayBeat("f", "primario", true, now)
	displayBeat("old", "tablet", false, now.Add(-25*time.Second))
	for line, want := range map[string][]string{
		"$RBCMD,NAV,tablet,B*67":                         {"a:B", "b:B"},
		"$RBCMD,SHOW,left panel,MAP*64":                  {"c:map"},
		appendNmeaChecksum("$RBCMD,SHOW,LEFT PANEL,SYN"): {"c:synthview"},
		appendNmeaChecksum("$RBCMD,NAV,Cabina_ _,UP"):    {"d:1"},
		appendNmeaChecksum("$RBCMD,NAV,left,UP"):         {},
		appendNmeaChecksum("$RBCMD,NAV,secondario,UP"):   {},
		appendNmeaChecksum("$RBCMD,SHOW,secondario,MAP"): {},
		appendNmeaChecksum("$RBCMD,NAV,,UP"):             {"e:1", "f:1"},
		appendNmeaChecksum("$RBCMD,NAV,primario,PUSH"):   {"f:2"},
	} {
		handleControlLine(knobDev, line, now)
		if got := sentKeys(t); !reflect.DeepEqual(got, want) {
			t.Errorf("%s worked %v, want %v", line, got, want)
		}
	}
}
