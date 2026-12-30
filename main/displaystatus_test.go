/*
	displaystatus_test.go: $RBSTA,DSP, the list of the displays for an RB-12 (displaystatus.go).
	The lines are those of rb-platform docs/display-control/interfaces.md.
*/

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const helloRB12 = "$RBDSP,12,28,1.8.0,TU,F412FA9C1E22,0,0,3600,1,12.31,REM,0,183420,29812,1,0,esp32s3,RB-12-TOUCH-30hz-USB-2.8-20MHz*2F"

func deliveredPages(t *testing.T) keypadPages {
	t.Helper()
	buf, err := os.ReadFile("../web/settings/keypad.json")
	if err != nil {
		t.Fatal(err)
	}
	pages, err := parseKeypadPages(buf)
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

func beatPage(id, name, page string, width, height int, isDefault bool, at time.Time) {
	displayHeard([]byte(fmt.Sprintf(`{"type":"heartbeat","id":"%s","name":"%s","page":"%s","width":%d,"height":%d,"default":%v}`,
		id, name, page, width, height, isDefault)), "", at)
}

// Covers: RB-HLR-DSP-160
func TestDisplayStatusLines(t *testing.T) {
	withDisplays(t)
	now, pages := displaysStart, deliveredPages(t)
	list := func(at time.Time) []string {
		got := displayStatusLines(pages, at)
		for i := range got {
			got[i] = appendNmeaChecksum(got[i])
		}
		return got
	}
	if got := list(now); !reflect.DeepEqual(got, []string{"$RBSTA,DSP,0,0,,,*11"}) {
		t.Errorf("no display: %v", got)
	}
	beatPage("1", "", "#/synthview", 1024, 600, false, now)
	beatPage("2", "left panel", "#/map", 480, 480, true, now)
	if got := list(now); !reflect.DeepEqual(got, []string{"$RBSTA,DSP,1,2,left panel,MAP,1*32", "$RBSTA,DSP,2,2,,SYN,0*65"}) {
		t.Errorf("two displays: %v", got)
	}
	beatPage("3", "Left panel", "#/", 480, 480, false, now)
	beatPage("4", "Cabina, è", "#/addons/gnssdiag-long?x=1", 480, 480, false, now)
	want := []string{"1,4,Cabina_ _,addons_gnssdiag-,0", "2,4,left panel,MAP,1", "3,4,Left panel,HOM,0", "4,4,,SYN,0"}
	for i, line := range displayStatusLines(pages, now) {
		if line != "$RBSTA,DSP,"+want[i] {
			t.Errorf("line %d: %s, want %s", i+1, line, want[i])
		}
	}
	for i := 5; i <= 9; i++ {
		beatPage(fmt.Sprint(i), fmt.Sprintf("z%d", i), "#/", 480, 480, false, now)
	}
	got := displayStatusLines(pages, now) // 9 displays: the one that cannot be chosen is left out
	if len(got) != 8 || got[7] != "$RBSTA,DSP,8,8,z9,HOM,0" {
		t.Errorf("9 displays: %v", got)
	}
}

// Covers: RB-HLR-DSP-165
func TestDisplayStatusForgetsASilentDisplay(t *testing.T) {
	withDisplays(t)
	beatPage("1", "tablet", "#/map", 480, 480, false, displaysStart)
	for after, want := range map[time.Duration]int{24900 * time.Millisecond: 1, 25100 * time.Millisecond: 0} {
		if got := len(liveDisplays(displaysStart.Add(after))); got != want {
			t.Errorf("%v after the last heartbeat: %d displays, want %d", after, got, want)
		}
	}
}

// The screen of a page: what a word opens on a display of that shape, then on any.
// Covers: RB-HLR-DSP-160
func TestDisplayStatusScreen(t *testing.T) {
	pages := deliveredPages(t)
	for _, c := range []struct {
		page   string
		w, h   int
		screen string
	}{
		{"#/", 1024, 600, "HOM"}, {"", 1024, 600, "HOM"}, {"#/map?a=1", 1024, 600, "MAP"},
		{"#/sixpack", 1024, 600, "ATT"}, {"#/sixpack", 600, 1024, "ATT"}, {"#/sixpack", 480, 480, "SPD"},
		{"#/attitude", 480, 480, "ATT"}, {"#/attitude", 1024, 600, "ATT"},
		{"#/ems", 1024, 600, "EMS"}, {"#/emsegt", 480, 480, "EMS"}, {"#/ems", 480, 480, "ems"},
		{"#/autopilot", 1024, 600, "autopilot"}, {"#/addons/settings", 1024, 600, "addons_settings"},
	} {
		if got := pages.screen(displayInfo{Page: c.page, Width: c.w, Height: c.h}); got != c.screen {
			t.Errorf("%s at %dx%d: %q, want %q", c.page, c.w, c.h, got, c.screen)
		}
	}
	if got := (keypadPages)(nil).screen(displayInfo{Page: "#/map"}); got != "map" {
		t.Errorf("with no mapping: %q", got)
	}
}

// The mapping is read again when the pilot changes it; an unreadable file changes nothing.
// Covers: RB-HLR-DSP-160
func TestKeypadPagesReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keypad.json")
	write := func(text string) { os.WriteFile(path, []byte(text), 0644) }
	read := keypadPagesReader(path)
	if read() != nil {
		t.Error("pages from no file")
	}
	for _, c := range [][2]string{{`{"keypad":{"directKey":{"map":{"href":"#/map"}}}}`, "MAP"}, {"{ half a file", "MAP"},
		{`{"keypad":{"directKey":{"radar":{"href":"#/map"}},"SwipeLeft":["a"]}}`, "RDR"}} {
		write(c[0])
		if got := read().screen(displayInfo{Page: "#/map"}); got != c[1] {
			t.Errorf("after %s: %s, want %s", c[0], got, c[1])
		}
	}
}

// On real ttys: every 2 s and at once after a change, on the port of the RB-12 and on no
// other, and nothing 30 s after its last hello.
// Covers: RB-HLR-DSP-160
func TestDisplayStatusGoesToTheRB12Only(t *testing.T) {
	if !inChild(t) {
		return
	}
	master, rb12 := openPty(t)
	knobMaster, knob := openPty(t)
	now := withKnobs(t, rb12, knob)
	withDisplays(t)
	pages := deliveredPages(t)
	if s := controlSerialStep(now, map[string]time.Time{}); len(s) != 2 || !s[0].Opened || !s[1].Opened {
		t.Fatalf("%+v; want both open", s)
	}
	heard := func(m *os.File) chan string {
		c := make(chan string, 100)
		go func() {
			buf := make([]byte, 4096)
			for {
				n, err := m.Read(buf)
				if err != nil {
					return
				}
				for _, l := range strings.Split(strings.TrimSpace(string(buf[:n])), "\r\n") {
					c <- l
				}
			}
		}()
		return c
	}
	got, other := heard(master), heard(knobMaster)
	ports := map[string]displayStatusSent{}
	look := func() []string {
		displayStatusStep(func() keypadPages { return pages }, ports, now)
		lines := []string{}
		for {
			select {
			case l := <-got:
				lines = append(lines, l)
			case <-time.After(60 * time.Millisecond):
				return lines
			}
		}
	}
	beatPage("1", "tablet", "#/map", 480, 480, false, now)
	if l := look(); len(l) != 0 {
		t.Errorf("before a hello: %v", l)
	}
	handleControlLine(rb12, helloRB12, now)
	handleControlLine(knob, helloKnob, now)
	sent := []time.Duration{}
	for start := now; now.Sub(start) <= 4*time.Second; now = now.Add(displayStatusLook) {
		if len(look()) == 1 {
			sent = append(sent, now.Sub(start))
		}
	}
	if !reflect.DeepEqual(sent, []time.Duration{0, 2 * time.Second, 4 * time.Second}) {
		t.Errorf("sent at %v, want every 2 s", sent)
	}
	beatPage("1", "tablet", "#/radar", 480, 480, false, now)
	if l := look(); !reflect.DeepEqual(l, []string{appendNmeaChecksum("$RBSTA,DSP,1,1,tablet,RDR,0")}) {
		t.Errorf("a change: %v", l)
	}
	now = now.Add(31 * time.Second)
	if l := look(); len(l) != 0 {
		t.Errorf("31 s after the last hello: %v", l)
	}
	select {
	case l := <-other:
		t.Errorf("the knob got %q", l)
	default:
	}
}

// A port that takes nothing holds up neither the next look nor the port of another RB-12.
// Covers: RB-HLR-DSP-160
func TestDisplayStatusNeverWaits(t *testing.T) {
	if !inChild(t) {
		return
	}
	master, slave := openPty(t) // nobody reads the other end
	now := withKnobs(t, slave)
	withDisplays(t)
	if !opened(controlSerialStep(now, map[string]time.Time{})) {
		t.Fatal("not open")
	}
	handleControlLine(slave, helloRB12, now)
	ports := map[string]displayStatusSent{}
	start := time.Now()
	for i := 0; i < 2000; i++ {
		beatPage("1", fmt.Sprintf("a long name for a display %d", i), "#/", 480, 480, false, now)
		displayStatusStep(func() keypadPages { return nil }, ports, now)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("2000 looks took %v", took)
	}
	if len(ports) != 0 {
		t.Error("a list that found no room counts as sent")
	}
	if controlWrite(slave, "$RBSTA,DSP,0,0,,,") == nil {
		t.Fatal("the port took everything: this proves nothing")
	}
	buf := make([]byte, 65536) // the device reads again: the next look sends
	master.Read(buf)
	for end := time.Now().Add(3 * time.Second); len(ports) == 0 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		displayStatusStep(func() keypadPages { return nil }, ports, now)
	}
	if len(ports) != 1 {
		t.Error("nothing sent after the device read again")
	}
	for controlWrite(slave, "$RBSTA,DSP,0,0,,,") == nil { // full again
	}
	setSerialHold(slave) // a firmware install wants the port
	defer setSerialHold("")
	if !knobSteps(&now, map[string]time.Time{}, func(s []ControlDeviceStatus) bool {
		return !s[0].Opened && portUser(slave) == ""
	}) {
		t.Error("the port is not given up while it takes nothing")
	}
}
