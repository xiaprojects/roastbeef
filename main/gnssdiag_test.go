/*
	gnssdiag_test.go: the receiver diagnostics (gnssdiag.go). The first group guards the
	position input: whatever UBX comes on the port, the NMEA parser must read the same
	stream it read before.
*/

package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

type ubxMsg struct {
	class, id byte
	payload   []byte
}

func filtered(t *testing.T, r io.Reader) (string, []ubxMsg) {
	t.Helper()
	var got []ubxMsg
	out, err := io.ReadAll(&ubxFilter{r: r, onFrame: func(c, i byte, p []byte) { got = append(got, ubxMsg{c, i, p}) }})
	if err != nil {
		t.Fatal(err)
	}
	return string(out), got
}

const diagNMEA = "$GPGGA,123519,4807.038,N,01131.000,E,1,08,0.9,545.4,M,46.9,M,,*47\r\n" +
	"$GPRMC,123519,A,4807.038,N,01131.000,E,022.4,084.4,230394,003.1,W*6A\r\n"

// A frame between, or in the middle of, NMEA sentences comes out of the stream whole, at
// every position and however the bytes arrive. Its payload holds a newline and a "$", which
// would cut a sentence if it stayed in.
func TestUBXFilterLeavesTheNMEAUnchanged(t *testing.T) {
	payload := []byte("\n$GPGGA\r\n\xb5\x62")
	frame := string(makeUBXCFG(UBX_MON, UBX_MON_HW, uint16(len(payload)), payload))
	for at := 0; at <= len(diagNMEA); at++ {
		stream := diagNMEA[:at] + frame + frame + diagNMEA[at:]
		for name, r := range map[string]io.Reader{"whole": strings.NewReader(stream), "bytewise": iotest.OneByteReader(strings.NewReader(stream))} {
			out, got := filtered(t, r)
			if out != diagNMEA || len(got) != 2 || !bytes.Equal(got[0].payload, payload) {
				t.Fatalf("%s, frames at %d: %d frames, NMEA %q", name, at, len(got), out)
			}
		}
	}
}

// Bytes that look like a frame and are not go on to the parser, as before the filter. A
// corrupted length in particular must not swallow the sentences behind it.
func TestUBXFilterPassesWhatIsNoFrame(t *testing.T) {
	bad := makeUBXCFG(UBX_MON, UBX_MON_HW, 4, []byte{1, 2, 3, 4})
	bad[len(bad)-1]++
	for name, junk := range map[string]string{
		"checksum":       string(bad),
		"sync byte":      "\xb5",
		"unknown class":  "\xb5\x62\x77\x01\x04\x00",
		"length 65535":   "\xb5\x62\x0a\x09\xff\xff",
		"length, inside": "\xb5\x62\x0a\x09\x20\x00",
	} {
		out, got := filtered(t, iotest.OneByteReader(strings.NewReader(junk+diagNMEA)))
		if out != junk+diagNMEA || len(got) != 0 {
			t.Errorf("%s: %d frames, %q", name, len(got), out)
		}
	}
}

// A frame cut off by the end of the stream is handed on and the error comes after it.
func TestUBXFilterAtTheEndOfTheStream(t *testing.T) {
	cut := "\xb5\x62\x0a\x09\x3c\x00\x01"
	out, got := filtered(t, iotest.DataErrReader(strings.NewReader(diagNMEA+cut)))
	if out != diagNMEA+cut || len(got) != 0 {
		t.Errorf("%d frames, %q", len(got), out)
	}
	if _, err := (&ubxFilter{r: iotest.ErrReader(io.ErrClosedPipe)}).Read(make([]byte, 8)); err != io.ErrClosedPipe {
		t.Errorf("a lost port reads %v", err)
	}
}

// Through the same scanner as gpsSerialReader, the parser takes the position with frames around it.
func TestNMEAParsesAroundUBXFrames(t *testing.T) {
	withGPSState(t)
	frame := string(makeUBXCFG(UBX_MON, UBX_MON_HW, 60, make([]byte, 60)))
	scanner := bufio.NewScanner(&ubxFilter{r: strings.NewReader(diagNMEA[:20] + frame + diagNMEA[20:]), onFrame: processUBX})
	used := 0
	for scanner.Scan() {
		if processNMEALine(scanner.Text()) {
			used++
		}
	}
	if used != 2 || !near(mySituation.GPSLatitude, 48+7.038/60, latTol) {
		t.Errorf("%d of 2 sentences used, latitude %f", used, mySituation.GPSLatitude)
	}
}

func withGNSSDiag(t *testing.T) {
	t.Helper()
	withGPSState(t)
	saved := gnssDiag
	t.Cleanup(func() { gnssDiag = saved; publishGNSSDiagnostics() })
	gnssDiag = gnssDiagnostics{}
}

func monVer(sw, hw string, ext ...string) []byte {
	p := make([]byte, 40+30*len(ext))
	copy(p, sw)
	copy(p[30:], hw)
	for n, e := range ext {
		copy(p[40+30*n:], e)
	}
	return p
}

func polled(id byte) bool {
	for _, p := range gnssDiagPolls() {
		if p[2] == UBX_MON && p[3] == id {
			return true
		}
	}
	return false
}

// The RB-01's own receiver: the values docs/hardware/gps-authenticity.md records from it.
// Protocol 15 has no spoofing detector, so whatever is in those bits is not reported.
func TestGNSSDiagnosticsOfTheM8(t *testing.T) {
	withGNSSDiag(t)
	if !polled(UBX_MON_VER) || !polled(UBX_MON_HW) {
		t.Error("a receiver not known yet is not asked for its version and hardware status")
	}
	processUBX(UBX_MON, UBX_MON_VER, monVer("2.01 (75331)", "00080000", "PROTVER 15.00", "GPS;SBAS;GLO;BDS;QZSS"))
	hw := make([]byte, 60)
	binary.LittleEndian.PutUint16(hw[16:], 85)
	binary.LittleEndian.PutUint16(hw[18:], 2808)
	hw[20], hw[21], hw[22], hw[45] = 2, 1, 0x01|2<<2, 49 // rtcCalib set, jamming 2
	processUBX(UBX_MON, UBX_MON_HW, hw)
	status := make([]byte, 16)
	status[7] = 2 << 3
	binary.LittleEndian.PutUint32(status[8:], 28500)
	processUBX(UBX_NAV, UBX_NAV_STATUS, status)
	publishGNSSDiagnostics()
	s := globalStatus
	if s.GNSS_Firmware != "2.01 (75331)" || s.GNSS_Hardware != "00080000" || s.GNSS_Protocol != "15.00" || s.GNSS_Module != "" {
		t.Errorf("version %q %q %q %q", s.GNSS_Firmware, s.GNSS_Hardware, s.GNSS_Protocol, s.GNSS_Module)
	}
	if s.GNSS_Noise != 85 || s.GNSS_AGC != 2808 || s.GNSS_Antenna != 2 || s.GNSS_AntennaPower != 1 || s.GNSS_Jamming != 2 ||
		s.GNSS_JammingCW != 49 || s.GNSS_RF_AgeMs != 0 {
		t.Errorf("noise %d AGC %d antenna %d/%d jamming %d CW %d age %d", s.GNSS_Noise, s.GNSS_AGC, s.GNSS_Antenna,
			s.GNSS_AntennaPower, s.GNSS_Jamming, s.GNSS_JammingCW, s.GNSS_RF_AgeMs)
	}
	if s.GNSS_FirstFixMs != 28500 || s.GNSS_Spoofing != 0 {
		t.Errorf("first fix %d ms, spoofing %d; want 28500 and not checked", s.GNSS_FirstFixMs, s.GNSS_Spoofing)
	}
	if polled(UBX_MON_VER) || !polled(UBX_MON_HW) || polled(UBX_MON_RF) {
		t.Error("protocol 15: want MON-HW only")
	}
	stratuxClock.Time = stratuxClock.Time.Add(7 * time.Second)
	publishGNSSDiagnostics()
	if globalStatus.GNSS_RF_AgeMs != 7000 {
		t.Errorf("7 s without an answer: age %d ms", globalStatus.GNSS_RF_AgeMs)
	}
	gnssDiagReset()
	publishGNSSDiagnostics()
	if globalStatus.GNSS_RF_AgeMs != -1 || globalStatus.GNSS_Firmware != "" {
		t.Error("a new connection still shows the last receiver")
	}
}

// u-blox 6 has a longer pin map, so its CW indicator sits 8 bytes further on.
func TestMonHWOfTheUblox6(t *testing.T) {
	withGNSSDiag(t)
	hw := make([]byte, 68)
	hw[45], hw[53] = 200, 12
	processUBX(UBX_MON, UBX_MON_HW, hw)
	if gnssDiag.jammingCW != 12 {
		t.Errorf("CW %d, want 12", gnssDiag.jammingCW)
	}
}

// From protocol 27 MON-RF has a block per band; the worst band counts. Spoofing from 18.
func TestGNSSDiagnosticsOfTheM10(t *testing.T) {
	withGNSSDiag(t)
	processUBX(UBX_MON, UBX_MON_VER, monVer("ROM SPG 5.10 (7b202e)", "000A0000", "FWVER=SPG 5.10", "PROTVER=34.10", "MOD=MAX-M10S"))
	if gnssDiag.firmware != "SPG 5.10" || gnssDiag.protocol != "34.10" || gnssDiag.module != "MAX-M10S" {
		t.Errorf("version %+v", gnssDiag)
	}
	if !polled(UBX_MON_RF) || polled(UBX_MON_HW) {
		t.Error("protocol 34: want MON-RF")
	}
	rf := make([]byte, 4+2*24)
	rf[1] = 2
	rf[5], rf[6], rf[7], rf[20] = 1, 4, 0, 10
	binary.LittleEndian.PutUint16(rf[16:], 90)
	binary.LittleEndian.PutUint16(rf[18:], 4000)
	rf[4+24+1], rf[4+24+16] = 3, 220
	processUBX(UBX_MON, UBX_MON_RF, rf)
	d := gnssDiag
	if d.jamming != 3 || d.jammingCW != 220 || d.antenna != 4 || d.antPower != 0 || d.noise != 90 || d.agc != 4000 {
		t.Errorf("MON-RF %+v", d)
	}
	status := make([]byte, 16)
	status[7] = 2 << 3
	processUBX(UBX_NAV, UBX_NAV_STATUS, status)
	if gnssDiag.spoofing != 2 {
		t.Errorf("spoofing %d, want 2", gnssDiag.spoofing)
	}
}

// A message shorter than its layout, or with more blocks announced than sent, changes nothing.
func TestUBXMessagesTooShort(t *testing.T) {
	withGNSSDiag(t)
	for n := 0; n < 60; n++ {
		p := bytes.Repeat([]byte{0xff}, n)
		processUBX(UBX_MON, UBX_MON_HW, p)
		processUBX(UBX_MON, UBX_MON_RF, p)
		if n < 40 {
			processUBX(UBX_MON, UBX_MON_VER, p)
		}
		if n < 16 {
			processUBX(UBX_NAV, UBX_NAV_STATUS, p)
		}
	}
	if gnssDiag != (gnssDiagnostics{}) {
		t.Errorf("%+v", gnssDiag)
	}
}

// The two GBS examples of the u-blox manual, then one with four satellites or fewer. GBS
// is never a position: it is not "used" and the fix stays as it is.
func TestGBSIntegrityCheck(t *testing.T) {
	withGNSSDiag(t)
	for _, c := range []struct {
		body, failed string
		h, v         float64
	}{
		{"GPGBS,235503.00,1.6,1.4,3.2,,,,,,", "", 2.126, 3.2},
		{"GNGBS,235458.00,1.4,1.3,3.1,03,,-21.4,3.8,1,0", "G3", 1.910, 3.1},
		{"GNGBS,235458.00,,,,,,,", "", -1, -1},
	} {
		lat := mySituation.GPSLatitude
		if nmea(c.body) || mySituation.GPSLatitude != lat {
			t.Errorf("%s taken as a position", c.body)
		}
		publishGNSSDiagnostics()
		s := globalStatus
		if !near(s.GNSS_RAIM_ErrorH, c.h, 0.001) || !near(s.GNSS_RAIM_ErrorV, c.v, 0.001) || s.GNSS_RAIM_FailedSat != c.failed || s.GNSS_RAIM_AgeMs != 0 {
			t.Errorf("%s: H %f V %f failed %q age %d", c.body, s.GNSS_RAIM_ErrorH, s.GNSS_RAIM_ErrorV, s.GNSS_RAIM_FailedSat, s.GNSS_RAIM_AgeMs)
		}
	}
	nmea("GNGBS,235458.00") // short: ignored
}

// Only receivers the daemon configures as u-blox are written to.
func TestOnlyUbloxIsPolled(t *testing.T) {
	for typ, want := range map[uint]bool{0x18: true, GPS_TYPE_UBX6or7: true, GPS_TYPE_UBX10: true, GPS_TYPE_UBX_GEN: true,
		GPS_TYPE_ANY: false, GPS_TYPE_PROLIFIC: false, GPS_TYPE_SERIAL: false, GPS_TYPE_SOFTRF_DONGLE: false, GPS_TYPE_NETWORK: false} {
		if isUbloxType(typ) != want {
			t.Errorf("type %#x: polled %v", typ, !want)
		}
	}
}

// Each fault is one silent alert: listed and logged, nothing sent to the display. One that
// comes and goes within the hold is the same entry; after it, a later one is a new alert,
// never the old one opened again, which the display would sound.
func TestGNSSFaultsRaiseSilentAlerts(t *testing.T) {
	for _, c := range []struct {
		title      string
		set, clear func()
	}{
		{"GNSS interference", func() { gnssDiag.jamming = 2 }, func() { gnssDiag.jamming = 1 }},
		{"GNSS jammed", func() { gnssDiag.jamming = 3 }, func() { gnssDiag.jamming = 1 }},
		{"GNSS antenna short", func() { gnssDiag.antenna = 3 }, func() { gnssDiag.antenna = 2 }},
		{"GNSS antenna open", func() { gnssDiag.antenna = 4 }, func() { gnssDiag.antenna = 2 }},
		{"GNSS spoofing", func() { gnssDiag.spoofing = 2 }, func() { gnssDiag.spoofing = 1 }},
		{"GNSS satellite faulty", func() { gnssDiag.raimFailedSat = "G3" }, func() { gnssDiag.raimFailedSat = "" }},
	} {
		t.Run(c.title, func(t *testing.T) {
			withGNSSDiagAlerts(t)
			ch := withFlightLog(t, true)
			now := time.Now()
			at := func(s int) { checkGNSSDiagAlerts(now.Add(time.Duration(s) * time.Second)) }
			at(0)
			if got := queued(); len(got) != 0 {
				t.Fatalf("a healthy receiver raised %+v", got)
			}
			c.set()
			at(1)
			c.clear()
			at(2)
			at(59)
			c.set()
			at(60) // inside the hold
			c.clear()
			at(119)
			got := queued()
			if len(got) != 1 || got[0].Title != c.title || !got[0].Active || got[0].Tts != "" {
				t.Fatalf("flickering: %+v, want one active alert", got)
			}
			at(120)
			c.set()
			at(200)
			got = queued()
			if len(got) != 2 || got[0].Active || !got[1].Active || got[0].Id == got[1].Id {
				t.Errorf("a later episode: %+v, want the first closed and a new one", got)
			}
			if s := sent(t); len(s) != 0 {
				t.Errorf("the display was sent %+v", s)
			}
			var events []string
			for _, r := range alertRows(t, ch) {
				events = append(events, r.Event)
			}
			if strings.Join(events, " ") != "raise close raise" {
				t.Errorf("flight log %v", events)
			}
		})
	}
}

func withGNSSDiagAlerts(t *testing.T) {
	t.Helper()
	withGNSSDiag(t)
	withAlerts(t)
	saved := gnssDiagAlerts
	t.Cleanup(func() { gnssDiagAlerts = saved })
	gnssDiagAlerts = newGNSSDiagAlerts()
	stratuxClock.Time = stratuxClock.Time.Add(time.Minute) // the clock's zero is "never"
	gnssDiag = gnssDiagnostics{rfAt: stratuxClock.Time, statusAt: stratuxClock.Time, raimAt: stratuxClock.Time, jamming: 1, antenna: 2, spoofing: 1}
}

// Reports the receiver stopped sending raise nothing, and neither does a daemon in -trace
// replay, where the alert function is not started.
func TestOldGNSSReportsRaiseNothing(t *testing.T) {
	withGNSSDiagAlerts(t)
	gnssDiag.jamming, gnssDiag.antenna, gnssDiag.spoofing, gnssDiag.raimFailedSat = 3, 4, 2, "G3"
	stratuxClock.Time = stratuxClock.Time.Add(GNSSDIAG_REPORT_MAX_AGE + time.Second)
	checkGNSSDiagAlerts(time.Now())
	if got := queued(); len(got) != 0 {
		t.Errorf("old reports raised %+v", got)
	}
	gnssDiag.rfAt = stratuxClock.Time
	alerts = AlertsStratuxPlugin{}
	checkGNSSDiagAlerts(time.Now())
}
