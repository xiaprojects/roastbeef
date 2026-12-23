/*
	rbdia_test.go: the $RBDIA diagnostic messages of a sensor node (main/rbdia.go): the
	parser, and the alerts and notifications they raise.
*/

package main

import (
	"strings"
	"testing"
	"time"
)

func withRBDIA(t *testing.T) {
	withAlerts(t)
	rbdiaMutex.Lock()
	saved := rbdiaAlerts
	rbdiaAlerts = map[string]*rbdiaAlert{}
	rbdiaMutex.Unlock()
	t.Cleanup(func() {
		rbdiaMutex.Lock()
		rbdiaAlerts = saved
		rbdiaMutex.Unlock()
	})
}

// The examples of rb-remote-sensor docs/protocol.md parse; a bad level, component or an
// empty text reject the sentence; a comma that came through stays in the text.
func TestParseRBDIA(t *testing.T) {
	split := func(body string) []string { return strings.Split(body, ",") }
	for body, want := range map[string]rbdiaMessage{
		"RBDIA,0,I2C,0x68 MPU-6500 (no compass)":           {0, "I2C", "0x68 MPU-6500 (no compass)"},
		"RBDIA,1,I2C,0x68 not recognised; ID 00=00 75=68":  {1, "I2C", "0x68 not recognised; ID 00=00 75=68"},
		"RBDIA,2,ACC,not found":                            {2, "ACC", "not found"},
		"RBDIA,1,ATT,none; settling; accelerometer 1.11 g": {1, "ATT", "none; settling; accelerometer 1.11 g"},
		"RBDIA,2,EGT1,open":                                {2, "EGT1", "open"},
		"RBDIA,1,SYS,a, b":                                 {1, "SYS", "a, b"},
		"RBDIA,0,SYS," + strings.Repeat("x", 70):           {0, "SYS", strings.Repeat("x", 62)},
	} {
		if got, ok := parseRBDIA(split(body)); !ok || got != want {
			t.Errorf("%q = %+v (%v), want %+v", body, got, ok, want)
		}
	}
	for _, body := range []string{
		"RBDIA,3,SYS,x", "RBDIA,-1,SYS,x", "RBDIA,,SYS,x", "RBDIA,E,SYS,x",
		"RBDIA,1,,x", "RBDIA,1,sys,x", "RBDIA,1,TOOLONG,x", "RBDIA,1,A-B,x",
		"RBDIA,1,SYS,", "RBDIA,1,SYS", "RBCMD,1,SYS,x",
	} {
		if got, ok := parseRBDIA(split(body)); ok {
			t.Errorf("%q accepted as %+v", body, got)
		}
	}
}

// An error is a warning alert with its sound; a warning is a notification with the info
// sound and no voice; an info is listed only. The same line again moves the end of its
// alert and sounds nothing; another line of the component closes the old alert.
func TestRBDIARaisesAlertsAndNotifications(t *testing.T) {
	withRBDIA(t)
	t0 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	line := func(s string, at time.Time) { handleAttitudeSerialLine(appendNmeaChecksum(s), at) }

	line("$RBDIA,0,I2C,0x68 MPU-6500 (no compass)", t0)
	line("$RBDIA,2,ACC,not found", t0)
	line("$RBDIA,1,MAG,not calibrated", t0)
	got := queued()
	if len(got) != 3 {
		t.Fatalf("%d alerts, want 3: %+v", len(got), got)
	}
	if got[0].Type != EVENT_TYPE_UNKOWN_INFO || got[0].Title != "I2C: 0x68 MPU-6500 (no compass)" || !got[0].Active {
		t.Errorf("info: %+v", got[0])
	}
	if got[1].Type != EVENT_TYPE_UNKOWN_WARNING || got[1].Title != "ACC: not found" {
		t.Errorf("error: %+v", got[1])
	}
	if got[2].Type != EVENT_TYPE_UNKOWN_INFO || got[2].Tts != "" {
		t.Errorf("warning: %+v, want an info with no voice", got[2])
	}
	if s := sent(t); len(s) != 2 || s[0].Title != "ACC: not found" || s[1].Title != "MAG: not calibrated" {
		t.Errorf("sent to the display %+v, want the error and the warning, not the info", s)
	}

	// The 10 s report: the same lines, nothing new.
	time.Sleep(5 * time.Millisecond)
	line("$RBDIA,2,ACC,not found", t0.Add(10*time.Second))
	if now := queued(); len(now) != 3 || !now[1].Active || !now[1].TimestampEnd.After(got[1].TimestampEnd) {
		t.Errorf("a repeat: %+v, want the same three, the error's end moved", now)
	}
	if s := sent(t); len(s) != 0 {
		t.Errorf("a repeat sent %+v", s)
	}

	// The accelerometer comes back: the error closes, the info is listed with no sound.
	line("$RBDIA,0,ACC,0x68 MPU-6500", t0.Add(20*time.Second))
	now := queued()
	if len(now) != 4 || now[1].Active || now[3].Title != "ACC: 0x68 MPU-6500" || !now[3].Active {
		t.Errorf("recovery: %+v", now)
	}
	if s := sent(t); len(s) != 0 {
		t.Errorf("an info sent %+v", s)
	}
}

// A component that changes its line at the same level within a minute raises it with no
// sound; an escalation always sounds, and so does a change after a minute.
func TestRBDIAChangingTextDoesNotChimeEveryReport(t *testing.T) {
	withRBDIA(t)
	t0 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	line := func(s string, at time.Time) { handleAttitudeSerialLine(appendNmeaChecksum(s), at) }

	line("$RBDIA,1,ATT,none; settling; accelerometer 1.11 g", t0)
	line("$RBDIA,1,ATT,none; settling; accelerometer 1.12 g", t0.Add(10*time.Second))
	if s := sent(t); len(s) != 1 {
		t.Errorf("two warnings 10 s apart sounded %d times, want once", len(s))
	}
	line("$RBDIA,2,ATT,none; accelerometer 1.40 g", t0.Add(20*time.Second))
	if s := sent(t); len(s) != 1 || s[0].Type != EVENT_TYPE_UNKOWN_WARNING {
		t.Errorf("an escalation: %+v, want the error sounded", s)
	}
	line("$RBDIA,1,ATT,none; settling; accelerometer 1.10 g", t0.Add(30*time.Second))
	line("$RBDIA,1,ATT,none; settling; accelerometer 1.09 g", t0.Add(90*time.Second))
	if s := sent(t); len(s) != 1 || !strings.HasSuffix(s[0].Title, "1.09 g") {
		t.Errorf("after the error: %+v, want only the warning a minute later sounded", s)
	}
	if n := len(queued()); n != 5 {
		t.Errorf("%d alerts, want every change listed: 5", n)
	}
}

// $RBCMD is skipped: RB-01 obeys no command, and takes none for another sentence.
func TestRBCMDIsSkipped(t *testing.T) {
	withRBDIA(t)
	handleAttitudeSerialLine(appendNmeaChecksum("$RBCMD,MAGCAL,GROUND"), time.Now())
	handleAttitudeSerialLine(appendNmeaChecksum("$RBCMD,RBDIA,2,SYS,x"), time.Now())
	if got := queued(); len(got) != 0 {
		t.Errorf("$RBCMD raised %+v", got)
	}
}
