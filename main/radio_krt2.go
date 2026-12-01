/*
	This file is part of RB.

	Copyright (C) 2023 XIAPROJECTS SRL

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.

	radio_krt2.go: the receive side of the KRT2 remote protocol (Driver "SERIAL").
	See docs/tech-debt/krt2-remote-interface.md, section 1.

	What is here: one reader goroutine per open SERIAL port, a byte-by-byte parser,
	and the update of RadioStatus with what the radio reports, broadcast on
	/radio/ws like a POST. What is not here: nothing is written to the port. The
	keep-alive `S` is recorded, not answered, so the radio does not enter the
	active remote connection and, per Rev. 002, does not send the changes made on
	its own panel. ACK/NAK are recorded, not matched to a command.

	A received value never goes back to the radio: it is stored directly, not
	through the radioSet... functions.
*/

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/xiaprojects/serial"
)

const (
	KRT2_ACK       = 0x06
	KRT2_NAK       = 0x15
	KRT2_KEEPALIVE = 'S' // Bare, outside a frame. STX S is a different thing

	KRT2_MHZ_MIN      = 118
	KRT2_MHZ_MAX      = 137 // Rev. 002 says 136, the band goes to 137.975
	KRT2_CHANNEL_MAX  = 198 // kHz / 5
	KRT2_NAME_LENGTH  = 8
	KRT2_MEMORY_SLOTS = 100
)

var (
	// A frame of 13 bytes takes 14 ms at 9600 baud: a gap this long ends it
	krt2FrameTimeout = 100 * time.Millisecond
	// The read returns at least this often, to see a frame time-out, an unplug, the exit
	krt2ReadTimeout = 100 * time.Millisecond
	// How often a silent port checks that its device is still there
	krt2PresenceInterval = 1 * time.Second
	// Turning a knob sends a stream of messages: save stratux.conf once it settles
	krt2SaveDebounce = 3 * time.Second
)

// krt2PayloadLength is the number of bytes after STX and the class code, from the radio.
// A code not listed is not parsed: the frame is dropped and the parser resynchronises.
// `J` from the radio is "receiving" (to the radio it is the copilot microphone gain).
// `C` follows Rev. 002, an exchange with no data: V11 describes a long message instead.
// `E` and `W` are left out, as the two documents give them different meanings.
var krt2PayloadLength = map[byte]int{
	'U': 11, // MHz kHz name[8] chk: active frequency
	'R': 11, // MHz kHz name[8] chk: standby frequency
	'Z': 12, // MHz kHz name[8] slot chk: a memory channel stored
	'A': 4,  // VOL SQ VOX chk
	'1': 1,  // SIT
	'2': 1,  // PTT
	'3': 1,  // INT
	'4': 1,  // EXT
	'C': 0,  // Exchange active and standby
	'8': 0,  // 8.33 kHz spacing
	'6': 0,  // 25 kHz spacing
	'O': 0,  // DUAL on
	'o': 0,  // DUAL off
	'B': 0,  // Low battery
	'D': 0,  // Low battery cleared
	'J': 0,  // Receiving
	'V': 0,  // Receiving ended
	'K': 0,  // Transmitting
	'Y': 0,  // RX, TX, DUAL RX ended
	'L': 0,  // Transmit time-out, stuck microphone
	'M': 0,  // DUAL receiving on the active side
	'm': 0,  // DUAL receiving on the standby side
	'F': 0,  // All errors cleared
	'a': 0,  // ADC error
	'b': 0,  // Antenna VSWR error
	'c': 0,  // FPAA error
	'd': 0,  // Synthesizer error
	'e': 0,  // PLL error
	'f': 0,  // Blocked keys
	'g': 0,  // I2C bus error
	'h': 0,  // Antenna switch error
}

type krt2Kind int

const (
	krt2Frame krt2Kind = iota
	krt2KeepAlive
	krt2Ack
	krt2Nak
)

type krt2Message struct {
	Kind    krt2Kind
	Class   byte
	Payload []byte
}

const (
	krt2Idle = iota
	krt2WantClass
	krt2WantPayload
)

// krt2Parser turns the byte stream into messages. Frames have no common length and no
// end marker: STX, class code, then the length of that code. Payload bytes are binary,
// so an STX inside one (PTT 2, a channel number) does not start a frame, and a bare S is
// the keep-alive only outside a frame (a channel name may hold an S). A frame that fails
// its checksum or range check, or stops for longer than krt2FrameTimeout, is dropped and
// the bytes after its STX are parsed again, so a real frame inside it is not lost.
type krt2Parser struct {
	state   int
	class   byte
	payload []byte
	want    int
	last    time.Time
	Dropped int // Frames and stray bytes discarded
	out     []krt2Message
}

func (p *krt2Parser) reset() {
	p.state = krt2Idle
	p.payload = p.payload[:0]
}

// Feed takes one byte and returns the messages it completes, usually none or one.
func (p *krt2Parser) Feed(b byte, now time.Time) []krt2Message {
	p.out = p.out[:0]
	if p.state != krt2Idle && now.Sub(p.last) > krt2FrameTimeout {
		p.resync()
	}
	p.last = now
	p.feed(b)
	return p.out
}

func (p *krt2Parser) feed(b byte) {
	switch p.state {
	case krt2Idle:
		switch b {
		case RADIO_DRIVER_RS232_STX:
			p.state = krt2WantClass
		case KRT2_KEEPALIVE:
			p.out = append(p.out, krt2Message{Kind: krt2KeepAlive})
		case KRT2_ACK:
			p.out = append(p.out, krt2Message{Kind: krt2Ack})
		case KRT2_NAK:
			p.out = append(p.out, krt2Message{Kind: krt2Nak})
		default:
			p.Dropped++
		}
	case krt2WantClass:
		length, known := krt2PayloadLength[b]
		if known == false {
			p.Dropped++
			p.reset()
			p.feed(b) // It may be the STX of the next frame
			return
		}
		if length == 0 {
			p.reset()
			p.out = append(p.out, krt2Message{Kind: krt2Frame, Class: b})
			return
		}
		p.class, p.want, p.state = b, length, krt2WantPayload
		p.payload = p.payload[:0]
	case krt2WantPayload:
		p.payload = append(p.payload, b)
		if len(p.payload) < p.want {
			return
		}
		msg := krt2Message{Kind: krt2Frame, Class: p.class, Payload: append([]byte(nil), p.payload...)}
		if krt2Valid(msg) == false {
			p.resync()
			return
		}
		p.reset()
		p.out = append(p.out, msg)
	}
}

// resync drops the frame in progress and parses again what followed its STX
func (p *krt2Parser) resync() {
	var again []byte
	if p.state == krt2WantPayload {
		again = append([]byte{p.class}, p.payload...)
	}
	p.Dropped++
	p.reset()
	for _, b := range again {
		p.feed(b)
	}
}

// krt2Valid checks a complete frame: checksum where the code has one, and every value
// inside its range, as the checksum of U, R and Z does not cover the name.
func krt2Valid(m krt2Message) bool {
	v := m.Payload
	switch m.Class {
	case 'U', 'R', 'Z':
		if krt2ChannelValid(v[0], v[1]) == false || v[len(v)-1] != v[0]^v[1] {
			return false
		}
		for _, c := range v[2 : 2+KRT2_NAME_LENGTH] {
			if c < 0x20 || c > 0x7E {
				return false
			}
		}
		return m.Class != 'Z' || int(v[10]) < KRT2_MEMORY_SLOTS
	case 'A':
		return krt2InRange(v[0], 1, 20) && krt2InRange(v[1], 1, 10) && krt2InRange(v[2], 1, 10) && v[3] == v[1]+v[2]
	case '1', '3':
		return krt2InRange(v[0], 1, 9)
	case '2':
		return krt2InRange(v[0], 0, 2)
	case '4':
		return krt2InRange(v[0], 0, 9)
	}
	return true
}

func krt2InRange(v byte, min byte, max byte) bool {
	return v >= min && v <= max
}

// krt2ChannelValid: the channel is kHz / 5, and 4, 9, 14, ... are not channels
func krt2ChannelValid(mhz byte, channel byte) bool {
	return mhz >= KRT2_MHZ_MIN && mhz <= KRT2_MHZ_MAX && channel <= KRT2_CHANNEL_MAX && channel%5 != 4
}

// krt2Frequency gives the name RB uses for a frequency, as radioSerialSetFrequency reads it
func krt2Frequency(mhz byte, channel byte) string {
	return fmt.Sprintf("%d.%03d", mhz, int(channel)*5)
}

func krt2Name(raw []byte) string {
	return strings.TrimRight(string(raw), " ")
}

// RadioSerialState is the live state of a KRT2 port. It is not a setting: it is
// cleared at start and when the port closes. A zero time means never.
type RadioSerialState struct {
	Open          bool      // The port is open and read
	LastReceived  time.Time // Last message of any kind, keep-alive included
	LastKeepAlive time.Time // Last bare S. It is not answered yet: the radio does not show `r`
	LastAck       time.Time
	LastNak       time.Time
	Receiving     bool   // J, until V or Y
	Transmitting  bool   // K, until Y
	DualRxActive  bool   // M, until Y
	DualRxStandby bool   // m, until Y
	TxTimeout     bool   // L, stuck microphone. Held until F or the port closes
	LowBattery    bool   // B, until D
	Errors        string // The letters a to h reported, sorted, until F. See krt2PayloadLength
}

// krt2Apply stores one message into the radio. changed says that the JSON of the radio
// changed, persist that a setting did, so stratux.conf has to be saved.
func krt2Apply(r *RadioStatus, m krt2Message, now time.Time) (changed bool, persist bool) {
	if r.Serial == nil {
		r.Serial = &RadioSerialState{Open: true}
	}
	s := r.Serial
	s.LastReceived = now
	switch m.Kind {
	case krt2KeepAlive:
		s.LastKeepAlive = now
		return false, false
	case krt2Ack:
		s.LastAck = now
		return false, false
	case krt2Nak:
		s.LastNak = now
		return false, false
	}

	v := m.Payload
	setting := func(field **int, value byte) bool {
		if *field != nil && **field == int(value) {
			return false
		}
		n := int(value)
		*field = &n
		return true
	}
	flag := func(field *bool, value bool) bool {
		if *field == value {
			return false
		}
		*field = value
		return true
	}

	switch m.Class {
	case 'U':
		frequency, name := krt2Frequency(v[0], v[1]), krt2Name(v[2:10])
		if r.FrequencyActive == frequency && r.LabelActive == name {
			return false, false
		}
		r.FrequencyActive, r.LabelActive = frequency, name
		return true, true
	case 'R':
		frequency, name := krt2Frequency(v[0], v[1]), krt2Name(v[2:10])
		if r.FrequencyStandby == frequency && r.LabelStandby == name {
			return false, false
		}
		r.FrequencyStandby, r.LabelStandby = frequency, name
		return true, true
	case 'C':
		r.FrequencyActive, r.FrequencyStandby = r.FrequencyStandby, r.FrequencyActive
		r.LabelActive, r.LabelStandby = r.LabelStandby, r.LabelActive
		return true, true
	case 'Z':
		log.Printf("KRT2: memory %d stored %s %s\n", v[10], krt2Frequency(v[0], v[1]), krt2Name(v[2:10]))
		return false, false
	case 'A':
		vol, sq := int(v[0]), int(v[1])
		changed = r.VolumeLevel != vol || r.SquelchLevel != sq
		r.VolumeLevel, r.SquelchLevel = vol, sq
		changed = setting(&r.Vox, v[2]) || changed
		return changed, changed
	case '1':
		changed = setting(&r.Sidetone, v[0])
		return changed, changed
	case '2':
		changed = setting(&r.Ptt, v[0])
		return changed, changed
	case '3':
		changed = setting(&r.Intercom, v[0])
		return changed, changed
	case '4':
		changed = setting(&r.ExtAudio, v[0])
		return changed, changed
	case '8', '6':
		spacing833 := m.Class == '8'
		if r.Spacing833 != nil && *r.Spacing833 == spacing833 {
			return false, false
		}
		r.Spacing833 = &spacing833
		return true, true
	case 'O', 'o':
		changed = flag(&r.Dual, m.Class == 'O')
		return changed, changed
	case 'B':
		return flag(&s.LowBattery, true), false
	case 'D':
		return flag(&s.LowBattery, false), false
	case 'J':
		return flag(&s.Receiving, true), false
	case 'V':
		return flag(&s.Receiving, false), false
	case 'K':
		return flag(&s.Transmitting, true), false
	case 'M':
		return flag(&s.DualRxActive, true), false
	case 'm':
		return flag(&s.DualRxStandby, true), false
	case 'Y':
		changed = flag(&s.Receiving, false)
		changed = flag(&s.Transmitting, false) || changed
		changed = flag(&s.DualRxActive, false) || changed
		changed = flag(&s.DualRxStandby, false) || changed
		return changed, false
	case 'L':
		return flag(&s.TxTimeout, true), false
	case 'F':
		changed = s.Errors != "" || s.TxTimeout
		s.Errors, s.TxTimeout = "", false
		return changed, false
	case 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h':
		if strings.IndexByte(s.Errors, m.Class) >= 0 {
			return false, false
		}
		letters := []byte(s.Errors + string(m.Class))
		sort.Slice(letters, func(i, j int) bool { return letters[i] < letters[j] })
		s.Errors = string(letters)
		return true, false
	}
	return false, false
}

// krt2Handle applies one message to radio index and broadcasts the list when it changed,
// as handleRadioPost does. The save of stratux.conf is left to radioThread, debounced.
func (radioInstance *RadioStratuxPlugin) krt2Handle(index int, m krt2Message, now time.Time) {
	radioInstance.radioDataMutex.Lock()
	if index >= len(radioInstance.radioData) {
		radioInstance.radioDataMutex.Unlock()
		return
	}
	changed, persist := krt2Apply(&radioInstance.radioData[index], m, now)
	var statusJSON []byte
	if changed {
		if persist {
			globalSettings.Radio = radioInstance.radioData
			radioInstance.saveAfter = now.Add(krt2SaveDebounce)
		}
		statusJSON, _ = json.Marshal(&radioInstance.radioData)
	}
	radioInstance.radioDataMutex.Unlock()
	if statusJSON != nil {
		radioUpdate.Send(statusJSON)
	}
}

// krt2Read reads the port until it fails, its device goes away or the daemon stops.
// A read that returns nothing is the read time-out (io.EOF from a tty with VTIME).
func (radioInstance *RadioStratuxPlugin) krt2Read(index int, port io.Reader, present func() bool) error {
	var parser krt2Parser
	buf := make([]byte, 64)
	lastCheck := time.Now()
	for radioInstance.requestToExit == false {
		n, err := port.Read(buf)
		now := time.Now()
		for _, b := range buf[:n] {
			for _, m := range parser.Feed(b, now) {
				radioInstance.krt2Handle(index, m, now)
			}
		}
		if err != nil && err != io.EOF {
			return err
		}
		if n == 0 && now.Sub(lastCheck) >= krt2PresenceInterval {
			lastCheck = now
			if present() == false {
				return os.ErrNotExist
			}
		}
	}
	return nil
}

// krt2ReaderThread owns the read side of one SERIAL port. When it ends it closes the
// port and clears serialPort, so radioThread opens it again.
func (radioInstance *RadioStratuxPlugin) krt2ReaderThread(index int, port *serial.Port, path string) {
	err := radioInstance.krt2Read(index, port, func() bool {
		_, statErr := os.Stat(path)
		return statErr == nil
	})
	log.Printf("KRT2 %s: reader stopped: %v\n", path, err)
	port.Close()
	radioInstance.krt2Closed(index, port)
}

// krt2Closed forgets the port and the live state, if the port is still the radio's own
func (radioInstance *RadioStratuxPlugin) krt2Closed(index int, port *serial.Port) {
	radioInstance.radioDataMutex.Lock()
	var statusJSON []byte
	if index < len(radioInstance.radioData) && radioInstance.radioData[index].serialPort == port {
		radioInstance.radioData[index].serialPort = nil
		radioInstance.radioData[index].Serial = nil
		statusJSON, _ = json.Marshal(&radioInstance.radioData)
	}
	radioInstance.radioDataMutex.Unlock()
	if statusJSON != nil {
		radioUpdate.Send(statusJSON)
	}
}
