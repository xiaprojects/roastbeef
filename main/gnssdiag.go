/*
	gnssdiag.go: what a u-blox receiver knows about its own reception and NMEA does not
	carry: interference, antenna supervisor, spoofing detector, firmware, time to first
	fix. Plus the receiver's integrity check (RAIM) from the NMEA GBS sentence.

	The receiver answers polls in UBX, its binary protocol, on the port the NMEA comes
	from. ubxFilter takes the UBX frames out of that stream, so the NMEA parser reads what
	it always read. Diagnostics only: nothing here touches the position, its validity or
	its accuracy. A fault raises a silent alert, so the flight log keeps it.

	The results go in the GNSS_ fields of /status, and so in the flight log, for the RB-01
	gnssdiag addon. Layouts: u-blox UBX-13003221 (M8) and UBX-20053845 (M10).
	docs/tech-debt/gnss-diagnostics.md
*/

package main

import (
	"encoding/binary"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	GNSSDIAG_POLL_PERIOD = 2 * time.Second
	// A frame longer than this is not one of ours: a corrupted length must not hold the
	// NMEA behind it back. MON-VER, the longest, is a few hundred bytes.
	UBX_MAX_PAYLOAD = 1024

	UBX_NAV        = 0x01
	UBX_NAV_STATUS = 0x03
	UBX_ACK        = 0x05
	UBX_CFG        = 0x06
	UBX_CFG_ITFM   = 0x39
	UBX_CFG_VALSET = 0x8A
	UBX_MON        = 0x0A
	UBX_MON_VER    = 0x04
	UBX_MON_HW     = 0x09
	UBX_MON_RF     = 0x38

	UBX_PROTVER_SPOOFING = 18 // NAV-STATUS spoofDetState
	UBX_PROTVER_MON_RF   = 27 // MON-RF replaces MON-HW from the F9 and M9 on
)

// ubxFilter reads r and hands on every byte that is not part of a valid UBX frame. Each
// frame goes to onFrame. Bytes that only look like a frame are handed on unchanged.
type ubxFilter struct {
	r       io.Reader
	onFrame func(class, id byte, payload []byte)
	in, out []byte
	err     error
}

func (f *ubxFilter) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	chunk := make([]byte, 1024)
	for len(f.out) == 0 {
		if f.err != nil {
			return 0, f.err
		}
		n, err := f.r.Read(chunk)
		f.in = append(f.in, chunk[:n]...)
		f.split()
		if err != nil { // the rest is no complete frame
			f.out, f.in, f.err = append(f.out, f.in...), nil, err
		} else if n == 0 {
			break
		}
	}
	n := copy(p, f.out)
	f.out = f.out[n:]
	return n, nil
}

// split moves what is decided from in to out and onFrame, and keeps a frame still arriving.
func (f *ubxFilter) split() {
	for len(f.in) > 0 {
		length, state := ubxFrameAt(f.in)
		switch state {
		case ubxIncomplete:
			return
		case ubxFrame:
			f.onFrame(f.in[2], f.in[3], append([]byte{}, f.in[6:length-2]...))
			f.in = f.in[length:]
		default:
			f.out = append(f.out, f.in[0])
			f.in = f.in[1:]
		}
	}
}

const (
	ubxNone = iota
	ubxIncomplete
	ubxFrame
)

// ubxFrameAt says whether b starts with a UBX frame, and how long it is.
func ubxFrameAt(b []byte) (int, int) {
	if b[0] != 0xB5 || (len(b) > 1 && b[1] != 0x62) {
		return 0, ubxNone
	}
	if len(b) > 2 && b[2] != UBX_NAV && b[2] != UBX_ACK && b[2] != UBX_CFG && b[2] != UBX_MON {
		return 0, ubxNone
	}
	if len(b) < 6 {
		return 0, ubxIncomplete
	}
	payload := int(binary.LittleEndian.Uint16(b[4:]))
	if payload > UBX_MAX_PAYLOAD {
		return 0, ubxNone
	}
	length := payload + 8
	if len(b) < length {
		return 0, ubxIncomplete
	}
	sum := chksumUBX(b[2 : length-2])
	if sum[0] != b[length-2] || sum[1] != b[length-1] {
		return 0, ubxNone
	}
	return length, ubxFrame
}

// gnssDiagnostics is what the receiver last reported. The times are stratuxClock's, zero
// for never.
type gnssDiagnostics struct {
	firmware, hardware, module, protocol string

	rfAt                       time.Time // MON-HW or MON-RF
	jamming, antenna, antPower uint8
	jammingCW                  uint8
	noise, agc                 uint16

	statusAt time.Time // NAV-STATUS
	spoofing uint8
	ttffMs   uint32

	raimAt        time.Time // GBS
	raimH, raimV  float32   // -1: the receiver could not check
	raimFailedSat string
}

var gnssDiag gnssDiagnostics
var gnssDiagMutex sync.Mutex

func gnssDiagReset() {
	gnssDiagMutex.Lock()
	defer gnssDiagMutex.Unlock()
	gnssDiag = gnssDiagnostics{}
}

// isUbloxType: the types initGPSSerial configures as u-blox. Only these are polled.
func isUbloxType(detected uint) bool {
	switch detected & 0x0f {
	case GPS_TYPE_UBX_GEN, GPS_TYPE_UBX6or7, GPS_TYPE_UBX8, GPS_TYPE_UBX9, GPS_TYPE_UBX10:
		return true
	}
	return false
}

// gnssDiagPolls is what to ask next. Until the receiver has said its protocol version it
// is asked for it, with MON-HW, which every generation up to the M8 answers.
func gnssDiagPolls() [][]byte {
	gnssDiagMutex.Lock()
	protver := gnssDiag.protver()
	gnssDiagMutex.Unlock()
	polls := [][]byte{makeUBXCFG(UBX_NAV, UBX_NAV_STATUS, 0, nil)}
	if protver == 0 {
		polls = append(polls, makeUBXCFG(UBX_MON, UBX_MON_VER, 0, nil))
	}
	if protver >= UBX_PROTVER_MON_RF {
		return append(polls, makeUBXCFG(UBX_MON, UBX_MON_RF, 0, nil))
	}
	return append(polls, makeUBXCFG(UBX_MON, UBX_MON_HW, 0, nil))
}

// gnssDiagPoller asks the receiver until stop closes.
func gnssDiagPoller(w io.Writer, stop <-chan struct{}) {
	ticker := time.NewTicker(GNSSDIAG_POLL_PERIOD)
	defer ticker.Stop()
	for {
		for _, poll := range gnssDiagPolls() {
			if _, err := w.Write(poll); err != nil {
				logDbg("GPS - diagnostics poll failed: %s\n", err.Error())
				break // the reader sees a lost port itself
			}
		}
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
	}
}

// writeUbloxDiagConfig turns on the jamming monitor, which is off by default. It only
// reports; the reception is not changed.
func writeUbloxDiagConfig(w io.Writer) {
	// CFG-ITFM: the default thresholds and the fixed words the manual asks for, with the
	// enable bit (31). Antenna type left unknown.
	w.Write(makeUBXCFG(UBX_CFG, UBX_CFG_ITFM, 8, []byte{0xF3, 0xAC, 0x62, 0xAD, 0x1E, 0x03, 0x00, 0x00}))
	if t := globalStatus.GPS_detected_type & 0x0f; t == GPS_TYPE_UBX9 || t == GPS_TYPE_UBX10 {
		// CFG-ITFM is deprecated there: CFG-VALSET, RAM layer, CFG-ITFM-ENABLE (0x1041000d) = 1
		w.Write(makeUBXCFG(UBX_CFG, UBX_CFG_VALSET, 9, []byte{0x00, 0x01, 0x00, 0x00, 0x0D, 0x00, 0x41, 0x10, 0x01}))
	}
}

// protver is the major protocol version, 0 while not known. The caller holds gnssDiagMutex.
func (d *gnssDiagnostics) protver() int {
	major, _ := strconv.Atoi(strings.SplitN(d.protocol, ".", 2)[0])
	return major
}

// processUBX takes one frame from the receiver. A message too short for its layout is ignored.
func processUBX(class, id byte, p []byte) {
	gnssDiagMutex.Lock()
	defer gnssDiagMutex.Unlock()
	d := &gnssDiag
	switch {
	case class == UBX_MON && id == UBX_MON_VER && len(p) >= 40:
		d.parseVersion(p)
	case class == UBX_MON && id == UBX_MON_HW && (len(p) == 60 || len(p) == 68):
		d.rfAt = stratuxClock.Time
		d.noise, d.agc = binary.LittleEndian.Uint16(p[16:]), binary.LittleEndian.Uint16(p[18:])
		d.antenna, d.antPower = p[20], p[21]
		d.jamming = p[22] >> 2 & 0x03
		d.jammingCW = p[45]
		if len(p) == 68 { // u-blox 6: 25 pins in the map before it, not 17
			d.jammingCW = p[53]
		}
	case class == UBX_MON && id == UBX_MON_RF && len(p) >= 28 && len(p) >= 4+24*int(p[1]) && p[1] > 0:
		d.rfAt = stratuxClock.Time
		d.noise, d.agc = binary.LittleEndian.Uint16(p[16:]), binary.LittleEndian.Uint16(p[18:])
		d.antenna, d.antPower = p[6], p[7]
		d.jamming, d.jammingCW = 0, 0
		for n := 0; n < int(p[1]); n++ { // a block per band: the worst one counts
			block := p[4+24*n:]
			d.jamming = max(d.jamming, block[1]&0x03)
			d.jammingCW = max(d.jammingCW, block[16])
		}
	case class == UBX_NAV && id == UBX_NAV_STATUS && len(p) >= 16:
		d.statusAt = stratuxClock.Time
		d.ttffMs = binary.LittleEndian.Uint32(p[8:])
		d.spoofing = 0
		if d.protver() >= UBX_PROTVER_SPOOFING {
			d.spoofing = p[7] >> 3 & 0x03
		}
	}
}

// parseVersion reads MON-VER: "PROTVER 15.00" and "MOD NEO-M8N-0" up to protocol 17, with
// "=" from 18 on.
func (d *gnssDiagnostics) parseVersion(p []byte) {
	text := func(b []byte) string {
		return strings.TrimSpace(strings.SplitN(string(b), "\x00", 2)[0])
	}
	d.firmware, d.hardware = text(p[:30]), text(p[30:40])
	for p = p[40:]; len(p) >= 30; p = p[30:] {
		key, value, _ := strings.Cut(strings.Replace(text(p[:30]), "=", " ", 1), " ")
		switch key {
		case "PROTVER":
			d.protocol = value
		case "MOD":
			d.module = value
		case "FWVER":
			d.firmware = value
		}
	}
}

// processGBS takes the receiver's integrity check: $xxGBS,time,errLat,errLon,errAlt,svid,...
// The errors (1 sigma, m) are empty when it could not check, as with four satellites or
// fewer; svid is the satellite it found faulty.
func processGBS(x []string) {
	if len(x) < 9 {
		return
	}
	lat, err1 := strconv.ParseFloat(x[2], 32)
	lon, err2 := strconv.ParseFloat(x[3], 32)
	alt, err3 := strconv.ParseFloat(x[4], 32)
	gnssDiagMutex.Lock()
	defer gnssDiagMutex.Unlock()
	gnssDiag.raimAt = stratuxClock.Time
	gnssDiag.raimH, gnssDiag.raimV = -1, -1
	if err1 == nil && err2 == nil && err3 == nil && isFinite(lat) && isFinite(lon) && isFinite(alt) {
		gnssDiag.raimH, gnssDiag.raimV = float32(math.Hypot(lat, lon)), float32(alt)
	}
	gnssDiag.raimFailedSat = ""
	if sv, err := strconv.Atoi(x[5]); err == nil {
		gnssDiag.raimFailedSat, _ = nmeaSatellite(sv)
	}
}

// publishGNSSDiagnostics copies the diagnostics into globalStatus. Called once a second by
// updateStatus. The addon decides what they mean.
func publishGNSSDiagnostics() {
	gnssDiagMutex.Lock()
	defer gnssDiagMutex.Unlock()
	d := gnssDiag
	globalStatus.GNSS_Firmware, globalStatus.GNSS_Hardware = d.firmware, d.hardware
	globalStatus.GNSS_Module, globalStatus.GNSS_Protocol = d.module, d.protocol
	globalStatus.GNSS_RF_AgeMs = ageMsOrNever(d.rfAt)
	globalStatus.GNSS_Jamming, globalStatus.GNSS_JammingCW = d.jamming, d.jammingCW
	globalStatus.GNSS_Noise, globalStatus.GNSS_AGC = d.noise, d.agc
	globalStatus.GNSS_Antenna, globalStatus.GNSS_AntennaPower = d.antenna, d.antPower
	globalStatus.GNSS_Status_AgeMs = ageMsOrNever(d.statusAt)
	globalStatus.GNSS_Spoofing, globalStatus.GNSS_FirstFixMs = d.spoofing, d.ttffMs
	globalStatus.GNSS_RAIM_AgeMs = ageMsOrNever(d.raimAt)
	globalStatus.GNSS_RAIM_ErrorH, globalStatus.GNSS_RAIM_ErrorV = d.raimH, d.raimV
	globalStatus.GNSS_RAIM_FailedSat = d.raimFailedSat
}

const (
	// Reports older than this say nothing about now: five polls missed
	GNSSDIAG_REPORT_MAX_AGE = 10 * time.Second
	// How long a fault must be gone before its alert closes. One that comes and goes is one
	// entry: the list holds EVENT_MAX_QUEUE alerts and drops the oldest.
	GNSSDIAG_ALERT_HOLD = 60 * time.Second
)

// gnssDiagAlert is one fault the receiver can report.
type gnssDiagAlert struct {
	title   string
	present func(d *gnssDiagnostics) bool
	silentAlert
}

func gnssReportCurrent(at time.Time) bool {
	return !at.IsZero() && stratuxClock.Since(at) <= GNSSDIAG_REPORT_MAX_AGE
}

func newGNSSDiagAlerts() []*gnssDiagAlert {
	rf := func(test func(d *gnssDiagnostics) bool) func(d *gnssDiagnostics) bool {
		return func(d *gnssDiagnostics) bool { return gnssReportCurrent(d.rfAt) && test(d) }
	}
	return []*gnssDiagAlert{
		{title: "GNSS interference", present: rf(func(d *gnssDiagnostics) bool { return d.jamming == 2 })},
		{title: "GNSS jammed", present: rf(func(d *gnssDiagnostics) bool { return d.jamming == 3 })},
		{title: "GNSS antenna short", present: rf(func(d *gnssDiagnostics) bool { return d.antenna == 3 })},
		{title: "GNSS antenna open", present: rf(func(d *gnssDiagnostics) bool { return d.antenna == 4 })},
		{title: "GNSS spoofing", present: func(d *gnssDiagnostics) bool { return gnssReportCurrent(d.statusAt) && d.spoofing >= 2 }},
		{title: "GNSS satellite faulty", present: func(d *gnssDiagnostics) bool { return gnssReportCurrent(d.raimAt) && d.raimFailedSat != "" }},
	}
}

var gnssDiagAlerts = newGNSSDiagAlerts()

// checkGNSSDiagAlerts raises and closes the silent alerts: listed and written to the flight
// log, whose status table has a row only every 30 s, with no sound, balloon or voice. Called
// once a second.
func checkGNSSDiagAlerts(now time.Time) {
	if !alerts.started() {
		return
	}
	gnssDiagMutex.Lock()
	d := gnssDiag
	gnssDiagMutex.Unlock()
	for _, a := range gnssDiagAlerts {
		a.update(a.present(&d), a.title, GNSSDIAG_ALERT_HOLD, now)
	}
}

// silentAlert is a condition kept in the alert list with no sound. Shared with quorum.go.
type silentAlert struct {
	open     bool
	id       int
	lastSeen time.Time
}

// update raises the alert while present, and closes it once absent for hold: what comes and
// goes within it is one entry.
//
// Each episode is a new alert. Opening the old one again would not be silent: the display
// replays the sound of an alert that comes back (servicealerts.js followAlerts).
func (a *silentAlert) update(present bool, title string, hold time.Duration, now time.Time) {
	if present {
		a.lastSeen = now
		if a.open && alerts.pushEvent(Alert{Id: a.id, Active: true}) >= 0 {
			return
		}
		a.id = alerts.pushEvent(Alert{Type: EVENT_TYPE_UNKOWN_WARNING, Title: title, Timestamp: time.Now(), Active: true}.quiet())
		a.open = a.id >= 0
	} else if a.open && now.Sub(a.lastSeen) >= hold {
		a.open = false
		alerts.pushEvent(Alert{Id: a.id, Active: false}) // its end stays the last sight
	}
}
