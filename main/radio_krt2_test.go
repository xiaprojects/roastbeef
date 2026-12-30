/*
	radio_krt2_test.go: the receive side of the KRT2 protocol (Driver "SERIAL").

	The frames are built from Rev. 002. None of them was captured from a radio yet,
	see docs/tech-debt/krt2-remote-interface.md.
*/

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/xiaprojects/serial"
)

func krt2FrequencyFrame(class byte, mhz byte, channel byte, name string) []byte {
	frame := []byte{RADIO_DRIVER_RS232_STX, class, mhz, channel}
	label := padTo8Bytes(name)
	frame = append(frame, label[:]...)
	return append(frame, mhz^channel)
}

func krt2LevelsFrame(vol, sq, vox byte) []byte {
	return []byte{RADIO_DRIVER_RS232_STX, 'A', vol, sq, vox, sq + vox}
}

// krt2Parse feeds bytes one at a time, all at the same instant
func krt2Parse(p *krt2Parser, data []byte) []krt2Message {
	now := time.Unix(1000, 0)
	var got []krt2Message
	for _, b := range data {
		for _, m := range p.Feed(b, now) {
			got = append(got, krt2Message{Kind: m.Kind, Class: m.Class, Payload: append([]byte(nil), m.Payload...)})
		}
	}
	return got
}

func krt2Classes(messages []krt2Message) string {
	s := ""
	for _, m := range messages {
		switch m.Kind {
		case krt2KeepAlive:
			s += "<S>"
		case krt2Ack:
			s += "<ACK>"
		case krt2Nak:
			s += "<NAK>"
		default:
			s += string(m.Class)
		}
	}
	return s
}

func TestKrt2ParsesEveryMessageFromTheRadio(t *testing.T) {
	var stream []byte
	stream = append(stream, krt2FrequencyFrame('U', 119, 130, "TOWER")...) // 119.650
	stream = append(stream, krt2FrequencyFrame('R', 121, 100, "GROUND")...)
	stream = append(stream, krt2LevelsFrame(12, 3, 5)...)
	stream = append(stream, RADIO_DRIVER_RS232_STX, '2', 2) // PTT both: a payload byte equal to STX
	stream = append(stream, RADIO_DRIVER_RS232_STX, 'J', KRT2_KEEPALIVE, KRT2_ACK, KRT2_NAK)
	stream = append(stream, RADIO_DRIVER_RS232_STX, 'C')
	var p krt2Parser
	got := krt2Parse(&p, stream)
	if want := "URA2J<S><ACK><NAK>C"; krt2Classes(got) != want {
		t.Fatalf("messages %q, want %q", krt2Classes(got), want)
	}
	if p.Dropped != 0 {
		t.Errorf("dropped %d on a clean stream", p.Dropped)
	}
	if got[3].Payload[0] != 2 {
		t.Errorf("PTT payload %v, want [2]", got[3].Payload)
	}
}

func TestKrt2ParsesTheStreamSplitAtEveryPosition(t *testing.T) {
	var stream []byte
	stream = append(stream, krt2FrequencyFrame('U', 118, 1, "SSSSSSSS")...)
	stream = append(stream, krt2LevelsFrame(20, 10, 10)...)
	stream = append(stream, KRT2_KEEPALIVE)
	stream = append(stream, krt2FrequencyFrame('R', 137, 195, "")...)
	var whole krt2Parser
	want := krt2Parse(&whole, stream)
	for split := 0; split <= len(stream); split++ {
		var p krt2Parser
		got := append(krt2Parse(&p, stream[:split]), krt2Parse(&p, stream[split:])...)
		if reflect.DeepEqual(got, want) == false {
			t.Fatalf("split at %d: %q, want %q", split, krt2Classes(got), krt2Classes(want))
		}
	}
}

func TestKrt2KeepAliveInsideANameIsPartOfTheName(t *testing.T) {
	var p krt2Parser
	got := krt2Parse(&p, krt2FrequencyFrame('U', 122, 160, "S S S"))
	if krt2Classes(got) != "U" {
		t.Fatalf("messages %q, want a single U", krt2Classes(got))
	}
	if name := krt2Name(got[0].Payload[2:10]); name != "S S S" {
		t.Errorf("name %q", name)
	}
}

func TestKrt2NoiseBetweenFramesIsSkipped(t *testing.T) {
	stream := []byte{0x00, 0xFF, 'x', 0x7F}
	stream = append(stream, krt2LevelsFrame(5, 2, 4)...)
	stream = append(stream, 0x99, 0x42)
	stream = append(stream, RADIO_DRIVER_RS232_STX, 'O')
	var p krt2Parser
	if got := krt2Classes(krt2Parse(&p, stream)); got != "AO" {
		t.Fatalf("messages %q, want AO", got)
	}
	if p.Dropped != 6 {
		t.Errorf("dropped %d, want 6", p.Dropped)
	}
}

func TestKrt2BadFramesAreDroppedAndTheNextOneParsed(t *testing.T) {
	cases := map[string][]byte{
		"frequency checksum": func() []byte { f := krt2FrequencyFrame('U', 119, 130, "X"); f[12] ^= 1; return f }(),
		"channel 4":          krt2FrequencyFrame('U', 119, 4, "X"),
		"MHz below the band": krt2FrequencyFrame('R', 117, 0, "X"),
		"MHz above the band": krt2FrequencyFrame('R', 138, 0, "X"),
		"channel 199":        krt2FrequencyFrame('R', 120, 199, "X"),
		"name not ASCII":     func() []byte { f := krt2FrequencyFrame('U', 119, 130, "X"); f[5] = 0xC3; return f }(),
		"levels checksum":    {RADIO_DRIVER_RS232_STX, 'A', 10, 3, 3, 7},
		"VOL 0":              krt2LevelsFrame(0, 3, 3),
		"VOL 21":             krt2LevelsFrame(21, 3, 3),
		"SQ 11":              krt2LevelsFrame(10, 11, 3),
		"VOX 0":              krt2LevelsFrame(10, 3, 0),
		"PTT 3":              {RADIO_DRIVER_RS232_STX, '2', 3},
		"SIT 0":              {RADIO_DRIVER_RS232_STX, '1', 0},
		"INT 10":             {RADIO_DRIVER_RS232_STX, '3', 10},
		"EXT 10":             {RADIO_DRIVER_RS232_STX, '4', 10},
		"unknown class":      {RADIO_DRIVER_RS232_STX, 'Q'},
		"service code T":     {RADIO_DRIVER_RS232_STX, 'T'},
		"memory slot 100":    func() []byte { f := krt2FrequencyFrame('Z', 119, 130, "X"); return append(f[:12], 100, f[12]) }(),
	}
	for name, bad := range cases {
		var p krt2Parser
		stream := append(append([]byte(nil), bad...), RADIO_DRIVER_RS232_STX, 'K')
		// A dropped frame's bytes are parsed again, and a value byte may read as an ACK
		// or a NAK (VOL 21 is 0x15): only the frames count here
		var got []krt2Message
		for _, m := range krt2Parse(&p, stream) {
			if m.Kind == krt2Frame {
				got = append(got, m)
			}
		}
		if krt2Classes(got) != "K" {
			t.Errorf("%s: messages %q, want only the K after it", name, krt2Classes(got))
		}
		if p.Dropped == 0 {
			t.Errorf("%s: nothing counted as dropped", name)
		}
	}
}

func TestKrt2AFrameInsideABadOneIsRecovered(t *testing.T) {
	// A U cut short after its MHz byte, then a whole A: the A must not be lost in the U
	stream := []byte{RADIO_DRIVER_RS232_STX, 'U', 119}
	stream = append(stream, krt2LevelsFrame(7, 2, 5)...)
	stream = append(stream, 0, 0, 0, 0) // The rest of the 11 bytes the U wanted
	var p krt2Parser
	got := krt2Parse(&p, stream)
	if krt2Classes(got) != "A" {
		t.Fatalf("messages %q, want A", krt2Classes(got))
	}
}

func TestKrt2AFrameStoppedHalfWayTimesOut(t *testing.T) {
	var p krt2Parser
	start := time.Unix(1000, 0)
	for _, b := range []byte{RADIO_DRIVER_RS232_STX, 'A', 10} {
		p.Feed(b, start)
	}
	later := start.Add(krt2FrameTimeout + time.Millisecond)
	var got []krt2Message
	for _, b := range append([]byte{KRT2_KEEPALIVE}, krt2LevelsFrame(9, 4, 6)...) {
		got = append(got, p.Feed(b, later)...)
	}
	if krt2Classes(got) != "<S>A" {
		t.Fatalf("messages %q, want <S>A", krt2Classes(got))
	}
	if got[1].Payload[0] != 9 {
		t.Errorf("VOL %d, want 9 from the second frame", got[1].Payload[0])
	}
}

func TestKrt2FrequencyNames(t *testing.T) {
	cases := []struct {
		mhz, channel byte
		want         string
	}{{118, 0, "118.000"}, {118, 1, "118.005"}, {119, 130, "119.650"}, {136, 195, "136.975"}, {121, 100, "121.500"}}
	for _, c := range cases {
		if got := krt2Frequency(c.mhz, c.channel); got != c.want {
			t.Errorf("%d/%d: %s, want %s", c.mhz, c.channel, got, c.want)
		}
	}
}

// krt2RadioState gives the daemon one SERIAL radio and a scratch stratux.conf
func krt2RadioState(t *testing.T) *RadioStatus {
	t.Helper()
	r := sdrRadioState(t, RADIO_DRIVER_RS232)
	saveAfter := radio.saveAfter
	t.Cleanup(func() { radio.saveAfter = saveAfter })
	radio.saveAfter = time.Time{}
	return r
}

func krt2Feed(t *testing.T, data []byte) {
	t.Helper()
	var p krt2Parser
	now := time.Now()
	for _, b := range data {
		for _, m := range p.Feed(b, now) {
			radio.krt2Handle(0, m, now)
		}
	}
}

func TestKrt2ReportedStateUpdatesTheRadio(t *testing.T) {
	r := krt2RadioState(t)
	var stream []byte
	stream = append(stream, krt2FrequencyFrame('U', 119, 130, "TOWER")...)
	stream = append(stream, krt2FrequencyFrame('R', 121, 100, "GUARD")...)
	stream = append(stream, krt2LevelsFrame(12, 3, 5)...)
	stream = append(stream, RADIO_DRIVER_RS232_STX, '1', 4, RADIO_DRIVER_RS232_STX, '2', 0)
	stream = append(stream, RADIO_DRIVER_RS232_STX, '3', 6, RADIO_DRIVER_RS232_STX, '4', 0)
	stream = append(stream, RADIO_DRIVER_RS232_STX, '8', RADIO_DRIVER_RS232_STX, 'O')
	krt2Feed(t, stream)

	if r.FrequencyActive != "119.650" || r.LabelActive != "TOWER" || r.FrequencyStandby != "121.500" || r.LabelStandby != "GUARD" {
		t.Errorf("frequencies %s %q / %s %q", r.FrequencyActive, r.LabelActive, r.FrequencyStandby, r.LabelStandby)
	}
	if r.VolumeLevel != 12 || r.SquelchLevel != 3 || r.Vox == nil || *r.Vox != 5 {
		t.Errorf("levels VOL %d SQ %d VOX %v", r.VolumeLevel, r.SquelchLevel, r.Vox)
	}
	for name, got := range map[string]*int{"SIT": r.Sidetone, "PTT": r.Ptt, "INT": r.Intercom, "EXT": r.ExtAudio} {
		want := map[string]int{"SIT": 4, "PTT": 0, "INT": 6, "EXT": 0}[name]
		if got == nil || *got != want {
			t.Errorf("%s %v, want %d", name, got, want)
		}
	}
	if r.Spacing833 == nil || *r.Spacing833 == false || r.Dual == false {
		t.Errorf("spacing %v, dual %v", r.Spacing833, r.Dual)
	}
	if radio.saveAfter.IsZero() {
		t.Error("a received setting did not schedule the save of stratux.conf")
	}

	krt2Feed(t, []byte{RADIO_DRIVER_RS232_STX, 'C', RADIO_DRIVER_RS232_STX, 'o', RADIO_DRIVER_RS232_STX, '6'})
	if r.FrequencyActive != "121.500" || r.LabelActive != "GUARD" || r.FrequencyStandby != "119.650" || r.LabelStandby != "TOWER" {
		t.Errorf("after C: %s %q / %s %q", r.FrequencyActive, r.LabelActive, r.FrequencyStandby, r.LabelStandby)
	}
	if r.Dual || *r.Spacing833 {
		t.Errorf("after o and 6: dual %v, spacing 8.33 %v", r.Dual, *r.Spacing833)
	}
}

func TestKrt2ReportsAreLiveStateNotSettings(t *testing.T) {
	r := krt2RadioState(t)
	stx := byte(RADIO_DRIVER_RS232_STX)
	krt2Feed(t, []byte{stx, 'J', stx, 'K', stx, 'M', stx, 'm', stx, 'B', stx, 'L', stx, 'g', stx, 'a', stx, 'g'})
	s := r.Serial
	if s == nil || !s.Receiving || !s.Transmitting || !s.DualRxActive || !s.DualRxStandby || !s.LowBattery || !s.TxTimeout || s.Errors != "ag" {
		t.Fatalf("live state %+v", s)
	}
	if radio.saveAfter.IsZero() == false {
		t.Error("a live report scheduled a save of stratux.conf")
	}
	krt2Feed(t, []byte{stx, 'Y', stx, 'D', stx, 'F'})
	if s.Receiving || s.Transmitting || s.DualRxActive || s.DualRxStandby || s.LowBattery || s.TxTimeout || s.Errors != "" {
		t.Errorf("after Y, D, F: %+v", s)
	}
	krt2Feed(t, []byte{stx, 'J', stx, 'V'})
	if s.Receiving {
		t.Error("V did not end receiving")
	}
}

func TestKrt2KeepAliveAndAckAreRecordedWithoutABroadcast(t *testing.T) {
	r := krt2RadioState(t)
	krt2Feed(t, []byte{KRT2_KEEPALIVE, KRT2_ACK, KRT2_NAK})
	if r.Serial == nil || r.Serial.LastKeepAlive.IsZero() || r.Serial.LastAck.IsZero() || r.Serial.LastNak.IsZero() {
		t.Fatalf("live state %+v", r.Serial)
	}
	if changed, _ := krt2Apply(r, krt2Message{Kind: krt2KeepAlive}, time.Now()); changed {
		t.Error("a keep-alive counts as a change, it would flood /radio/ws")
	}
}

func TestKrt2RepeatedValueIsNotAChange(t *testing.T) {
	r := krt2RadioState(t)
	krt2Feed(t, krt2LevelsFrame(12, 3, 5))
	m := krt2Message{Kind: krt2Frame, Class: 'A', Payload: krt2LevelsFrame(12, 3, 5)[2:]}
	if changed, persist := krt2Apply(r, m, time.Now()); changed || persist {
		t.Errorf("the same levels again: changed %v, persist %v", changed, persist)
	}
	m = krt2Message{Kind: krt2Frame, Class: 'U', Payload: krt2FrequencyFrame('U', 118, 0, "")[2:]}
	if changed, _ := krt2Apply(r, m, time.Now()); changed {
		t.Error("the stored active frequency again counts as a change")
	}
}

func TestKrt2ChangeIsBroadcastOnTheRadioSocket(t *testing.T) {
	krt2RadioState(t)
	update := radioUpdate
	t.Cleanup(func() { radioUpdate = update })
	radioUpdate = &uibroadcaster{messages: make(chan []byte, 4)}

	krt2Feed(t, append([]byte{KRT2_KEEPALIVE}, krt2FrequencyFrame('U', 123, 90, "INFO")...))
	select {
	case frame := <-radioUpdate.messages:
		var list []RadioStatus
		if err := json.Unmarshal(frame, &list); err != nil || len(list) != 1 || list[0].FrequencyActive != "123.450" {
			t.Fatalf("frame %s: %v", frame, err)
		}
	default:
		t.Fatal("nothing sent on /radio/ws")
	}
	if len(radioUpdate.messages) != 0 {
		t.Error("the keep-alive was broadcast too")
	}
}

func TestKrt2PostCannotWriteTheReportedValues(t *testing.T) {
	r := krt2RadioState(t)
	krt2Feed(t, append(krt2LevelsFrame(12, 3, 5), RADIO_DRIVER_RS232_STX, 'J'))
	postRadio(t, `{"Vox": 9, "Ptt": 1, "Serial": {"Receiving": false, "Errors": "abc"}}`)
	if *r.Vox != 5 || r.Ptt != nil || r.Serial.Receiving == false || r.Serial.Errors != "" {
		t.Errorf("after the POST: VOX %d, PTT %v, live %+v", *r.Vox, r.Ptt, r.Serial)
	}
}

func TestKrt2SaveWaitsForTheKnobToSettle(t *testing.T) {
	krt2RadioState(t)
	krt2Feed(t, krt2LevelsFrame(12, 3, 5))
	due := radio.saveAfter
	radio.radioSaveIfDue(due.Add(-time.Millisecond))
	if radio.saveAfter.IsZero() {
		t.Fatal("saved before the debounce")
	}
	radio.radioSaveIfDue(due.Add(time.Millisecond))
	if radio.saveAfter.IsZero() == false {
		t.Fatal("not saved after the debounce")
	}
	if _, err := os.Stat(configLocation); err != nil {
		t.Errorf("stratux.conf not written: %v", err)
	}
}

// krt2ScriptedPort returns the chunks one per Read, then reads that time out (io.EOF)
type krt2ScriptedPort struct {
	chunks [][]byte
	end    error
}

func (p *krt2ScriptedPort) Read(b []byte) (int, error) {
	if len(p.chunks) == 0 {
		if p.end != nil {
			return 0, p.end
		}
		return 0, io.EOF
	}
	n := copy(b, p.chunks[0])
	p.chunks = p.chunks[1:]
	return n, nil
}

func TestKrt2ReaderStopsOnAReadError(t *testing.T) {
	r := krt2RadioState(t)
	unplugged := errors.New("input/output error")
	frame := krt2FrequencyFrame('R', 124, 40, "APP")
	port := &krt2ScriptedPort{chunks: [][]byte{frame[:5], frame[5:]}, end: unplugged}
	if err := radio.krt2Read(0, port, func() bool { return true }); err != unplugged {
		t.Errorf("reader ended with %v", err)
	}
	if r.FrequencyStandby != "124.200" {
		t.Errorf("standby %s, the frame split across two reads was lost", r.FrequencyStandby)
	}
}

func TestKrt2ReaderStopsWhenTheDeviceGoesAway(t *testing.T) {
	krt2RadioState(t)
	interval := krt2PresenceInterval
	t.Cleanup(func() { krt2PresenceInterval = interval })
	krt2PresenceInterval = 0
	checks := 0
	present := func() bool { checks++; return checks < 3 }
	done := make(chan error, 1)
	go func() { done <- radio.krt2Read(0, &krt2ScriptedPort{}, present) }()
	select {
	case err := <-done:
		if errors.Is(err, os.ErrNotExist) == false {
			t.Errorf("reader ended with %v", err)
		}
	case <-time.After(2 * time.Second):
		radio.requestToExit = true
		<-done
		radio.requestToExit = false
		t.Fatal("the reader did not notice the device was gone")
	}
}

func TestKrt2ClosedPortClearsTheLiveState(t *testing.T) {
	r := krt2RadioState(t)
	krt2Feed(t, append(krt2LevelsFrame(12, 3, 5), RADIO_DRIVER_RS232_STX, 'J'))
	radio.krt2Closed(0, nil) // serialPort is nil in the test, the same as the port closed
	if r.Serial != nil {
		t.Errorf("live state kept after the port closed: %+v", r.Serial)
	}
	if r.Vox == nil {
		t.Error("the settings went with the live state")
	}
}

// A frequency without a station name goes to the KRT2 as a valid frame, with an empty name.
func TestKrt2SetFrequencyWithoutAName(t *testing.T) {
	master, slave := openPty(t)
	port, err := serial.OpenPort(&serial.Config{Name: slave, Baud: 9600, ReadTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer port.Close()
	if !radioSerialSetFrequency(port, "119.100", true, "") {
		t.Fatal("the frequency was not sent")
	}
	frame := make([]byte, 13)
	if _, err := io.ReadFull(master, frame); err != nil {
		t.Fatal(err)
	}
	if want := krt2FrequencyFrame('U', 119, 20, ""); !bytes.Equal(frame, want) {
		t.Errorf("sent % x, want % x", frame, want)
	}
}
