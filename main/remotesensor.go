/*
	This file is part of RB.

	Copyright (C) 2026 XIAPROJECTS SRL

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.

	remotesensor.go: one source per serial device (RB-02, RB-11 variants), what each one
	offers now, the readers of the devices, and the remote airspeed.
	Design: docs/tech-debt/sensor-quorum.md section 2.3 (phase 1).
*/

package main

import (
	"bufio"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/quorum"
	"github.com/xiaprojects/serial"
)

// ATT_SRC_SERIAL_PREFIX names one serial device as a source in AttitudeSourcePriority:
// "SERIAL:/dev/ttyACM2". RB-SERIAL stays an alias of one device (aliasSerialDevice).
const ATT_SRC_SERIAL_PREFIX = "SERIAL:"

const (
	// remoteCapWindow: a device offers a function while it sent valid data for it less
	// than this ago.
	remoteCapWindow = 3 * time.Second
	// remoteAirTimeout: a remote airspeed or OAT is used while younger than this, as the
	// barometer of the same sentence (baroSerialTimeout).
	remoteAirTimeout = 2 * time.Second
	// remoteIASMaxKmh, remoteOATMin/MaxC: a field outside is not a reading.
	remoteIASMaxKmh = 1000.0
	remoteOATMinC   = -80.0
	remoteOATMaxC   = 80.0
	// airspeedInternalTimeout: the pitot sensor is healthy while it gave an airspeed
	// less than this ago (it is read at 20 Hz).
	airspeedInternalTimeout = time.Second
)

// The functions a device can offer, as bits, and their letters in RemoteSensorStatus:
// H horizon (roll and pitch), L load factor and slip, T turn rate, M magnetic heading
// (vector or compass), B barometer, A airspeed, O outside air temperature.
const (
	capHorizon = 1 << iota
	capLoad
	capTurn
	capHeading
	capBaro
	capAirspeed
	capOAT
	capCount = iota
)

const capLetters = "HLTMBAO"

// remoteSensor is what one device sent. All guarded by remoteMu, a leaf lock: it may be
// taken while holding mySituation.muAttitude or muBaro, never the other way round.
type remoteSensor struct {
	lastLine   time.Time   // the last sentence of any kind that parsed
	att        rbattSample // the last $RBATT
	attTime    time.Time
	tiltTime   time.Time // the last $RBATT with roll and pitch
	levelSince time.Time // since when its turn rate is wings level, zero when not or unknown
	magHeading float64   // the smoothed heading made from its vector while it is the heading source
	air        rbairSample
	airTime    time.Time // the last $RBAIR with pressure and vertical speed
	iasKt      float64
	iasTime    time.Time
	oatC       float64
	oatTime    time.Time
	capTime    [capCount]time.Time
	ever       int   // the functions it has offered since start
	sentences  int64 // $RB... sentences with a valid checksum since start
	rejected   int64 // $RB... sentences with a wrong one: a bad line or baud
}

var (
	remoteMu      sync.Mutex
	remoteSensors = map[string]*remoteSensor{}
)

// remoteLocked is the record of dev, made on first use. The caller holds remoteMu.
func remoteLocked(dev string) *remoteSensor {
	r := remoteSensors[dev]
	if r == nil {
		r = &remoteSensor{magHeading: ahrs.Invalid}
		remoteSensors[dev] = r
	}
	return r
}

// remoteSnapshot is a copy of the record of dev, and whether there is one.
func remoteSnapshot(dev string) (remoteSensor, bool) {
	remoteMu.Lock()
	defer remoteMu.Unlock()
	r, ok := remoteSensors[dev]
	if !ok {
		return remoteSensor{magHeading: ahrs.Invalid}, false
	}
	return *r, true
}

func (r *remoteSensor) mark(bits int, now time.Time) {
	for i := 0; i < capCount; i++ {
		if bits&(1<<i) != 0 {
			r.capTime[i] = now
		}
	}
	r.ever |= bits
}

// offers is the functions r sent valid data for less than remoteCapWindow before now.
//
// Requirement: RB-HLR-QRM-020
func (r remoteSensor) offers(now time.Time) int {
	bits := 0
	for i := 0; i < capCount; i++ {
		if t := r.capTime[i]; !t.IsZero() && now.Sub(t) < remoteCapWindow {
			bits |= 1 << i
		}
	}
	return bits
}

// capString is bits as letters, in the order of capLetters.
func capString(bits int) string {
	var b strings.Builder
	for i := 0; i < capCount; i++ {
		if bits&(1<<i) != 0 {
			b.WriteByte(capLetters[i])
		}
	}
	return b.String()
}

// ---- names ---------------------------------------------------------------------------

func serialSourceName(dev string) string { return ATT_SRC_SERIAL_PREFIX + dev }

// isSerialSource: RB-SERIAL or a SERIAL:<device> entry.
func isSerialSource(name string) bool {
	return name == ATT_SRC_RBSERIAL || strings.HasPrefix(name, ATT_SRC_SERIAL_PREFIX)
}

// serialSourceDevice is the device a serial source reads, and whether name is one.
//
// Requirement: RB-HLR-QRM-010
func serialSourceDevice(name string) (string, bool) {
	if name == ATT_SRC_RBSERIAL {
		return aliasSerialDevice(), true
	}
	if strings.HasPrefix(name, ATT_SRC_SERIAL_PREFIX) {
		return name[len(ATT_SRC_SERIAL_PREFIX):], true
	}
	return "", false
}

// sourceIsDevice: the source src reads dev.
func sourceIsDevice(src, dev string) bool {
	d, ok := serialSourceDevice(src)
	return ok && d == dev
}

// aliasSerialDevice is the device RB-SERIAL stands for: AttitudeSerialInDevice, else the
// first serial output read as $RBATT, else the first RemoteSensorDevices entry. A
// stratux.conf written before the per-device sources had one input, so it reads as before.
// "" when none is configured.
func aliasSerialDevice() string {
	if d := globalSettings.AttitudeSerialInDevice; d != "" {
		return d
	}
	attitudeSerialOutputsMu.Lock()
	ports := attitudeSerialOutputs
	attitudeSerialOutputsMu.Unlock()
	if len(ports) > 0 {
		return ports[0]
	}
	for _, d := range globalSettings.RemoteSensorDevices {
		if d.Device != "" {
			return d.Device
		}
	}
	return ""
}

// canonicalAttitudeSource is name as AttitudeSourcePriority keeps it, or "" when it is not
// a source: INTERNAL, NETWORK, RB-SERIAL in capitals, SERIAL:<absolute path> with the path
// as given (paths are case sensitive).
func canonicalAttitudeSource(name string) string {
	name = strings.TrimSpace(name)
	upper := strings.ToUpper(name)
	if knownAttitudeSource(upper) {
		return upper
	}
	if strings.HasPrefix(upper, ATT_SRC_SERIAL_PREFIX) {
		path := strings.TrimSpace(name[len(ATT_SRC_SERIAL_PREFIX):])
		if strings.HasPrefix(path, "/") {
			return ATT_SRC_SERIAL_PREFIX + path
		}
	}
	return ""
}

// effectiveAttitudePriority is the list as the selection uses it: normalised, and an entry
// dropped when it reads the same device as one above it (RB-SERIAL and SERIAL:<its device>).
func effectiveAttitudePriority(list []string) []string {
	p := normalizeAttitudePriority(list)
	out := make([]string, 0, len(p))
	seen := make(map[string]bool, len(p))
	for _, name := range p {
		key := name
		if dev, ok := serialSourceDevice(name); ok {
			key = serialSourceName(dev)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
	}
	return out
}

// externalAttitudeListed: the list names a source other than INTERNAL.
func externalAttitudeListed() bool {
	for _, name := range normalizeAttitudePriority(globalSettings.AttitudeSourcePriority) {
		if name != ATT_SRC_INTERNAL {
			return true
		}
	}
	return false
}

// listedSerialDevices is the devices of the serial sources of the list, in its order.
func listedSerialDevices() []string {
	var devs []string
	for _, name := range effectiveAttitudePriority(globalSettings.AttitudeSourcePriority) {
		if dev, ok := serialSourceDevice(name); ok {
			devs = append(devs, dev)
		}
	}
	return devs
}

// firstOffering is the first source of priority that can supply the function bit:
// INTERNAL and NETWORK always, a serial device unless it has sent data and never that
// function. The backup alerts (attitude-source, baro-source) compare against it, so a
// magnetometer-only node at the top of the list does not make every horizon a backup.
//
// Requirement: RB-HLR-QRM-020
func firstOffering(priority []string, bit int) string {
	for _, name := range priority {
		dev, ok := serialSourceDevice(name)
		if !ok {
			return name
		}
		r, _ := remoteSnapshot(dev)
		if r.ever == 0 || r.ever&bit != 0 {
			return name
		}
	}
	return ATT_SRC_NONE
}

// setSingleSystemError raises ident with msg, and raises it again when msg changed: the
// set of devices an alert names can change while it is up.
func setSingleSystemError(ident, msg string) {
	systemErrsMutex.Lock()
	old, up := systemErrs[ident]
	systemErrsMutex.Unlock()
	if up && old == msg {
		return
	}
	if up {
		removeSingleSystemError(ident)
	}
	addSingleSystemErrorf(ident, "%s", msg)
}

// ---- input ---------------------------------------------------------------------------

// RemoteSensorDevice is one entry of RemoteSensorDevices: a serial device RB-01 opens and
// reads $RBATT, $RBAIR, $RBEMS, $RBCYL, $RBDIA and $RBDSP on.
type RemoteSensorDevice struct {
	Device string
	Baud   int // 0 = 115200
}

// validRemoteSensorDevices is the list cleaned: absolute paths only, each once, baud
// 1200 to 4000000 or 0 (the default).
func validRemoteSensorDevices(in []RemoteSensorDevice) []RemoteSensorDevice {
	out := make([]RemoteSensorDevice, 0, len(in))
	seen := map[string]bool{}
	for _, d := range in {
		d.Device = strings.TrimSpace(d.Device)
		if !strings.HasPrefix(d.Device, "/") || seen[d.Device] {
			continue
		}
		if d.Baud != 0 && (d.Baud < 1200 || d.Baud > 4000000) {
			d.Baud = 0
		}
		seen[d.Device] = true
		out = append(out, d)
	}
	return out
}

// parseSerialDevices is a list of serial devices as /setSettings gets it, cleaned. False:
// it is no list of {Device, Baud}.
func parseSerialDevices(val interface{}) ([]RemoteSensorDevice, bool) {
	list, ok := val.([]interface{})
	devs := make([]RemoteSensorDevice, 0, len(list))
	for _, v := range list {
		m, isMap := v.(map[string]interface{})
		if !isMap {
			return nil, false
		}
		d := RemoteSensorDevice{}
		d.Device, _ = m["Device"].(string)
		if b, isNum := m["Baud"].(float64); isNum {
			d.Baud = int(b)
		}
		devs = append(devs, d)
	}
	return validRemoteSensorDevices(devs), ok
}

// handleAttitudeSerialLine is handleSerialLine for the device RB-SERIAL stands for.
func handleAttitudeSerialLine(line string, now time.Time) {
	handleSerialLine(aliasSerialDevice(), line, now)
}

// handleSerialLine takes one line of dev: $RBATT feeds the attitude functions, $RBAIR the
// barometer (RB-HLR-ALT-260) and the airspeed and OAT, $RBEMS and $RBCYL the EMS data as
// POST /setEMS does (an RB-11 EMS node, ems.go), $RBDIA an alert (rbdia.go), $RBDSP says which device it is
// (rbdsp.go) and is no data, $RBCMD,NAV and SHOW a key for a display (displaycmd.go), the GNSS
// sentences the backup position (gpsbackup.go). Other names are skipped. A read may hold several sentences, and the RB-02 console
// can put ESP log text in front of one: split on '$' as the FLARM reader does. Whatever
// has no valid checksum is dropped silently.
func handleSerialLine(dev, line string, now time.Time) {
	for _, msg := range strings.Split(line, "$") {
		if len(msg) == 0 {
			continue
		}
		body, ok := validateNMEAChecksum("$" + msg)
		if strings.HasPrefix(msg, "RB") {
			countSentence(dev, ok)
		}
		if !ok {
			continue
		}
		fields := strings.Split(body, ",")
		if isGNSSSentence(fields[0]) {
			processBackupNMEA(dev, "$"+msg, fields, now) // gpsbackup.go
		} else if s, ok := parseRBATT(fields); ok {
			applyRBATT(dev, s, now)
		} else if fields[0] == "RBAIR" {
			if a, ok := parseRBAIR(fields); ok {
				applyRBAIR(dev, a, now) // barosource.go
			}
			if air, ok := parseRBAIRAir(fields); ok {
				applyRemoteAir(dev, air, now)
			}
		} else if v, ok := parseRBEMS(fields); ok {
			ems.postFrame(v)
		} else if v, ok := parseRBCYL(fields); ok {
			ems.postFrame(v)
		} else {
			handleSerialMessage(dev, fields, now)
		}
	}
}

// handleSerialMessages takes one line of a device read for its messages only
// (SERIAL_INPUT_MESSAGES): $RBDIA, $RBDSP and $RBCMD. Everything else is dropped, and not counted.
//
// Requirement: RB-HLR-CMD-110
func handleSerialMessages(dev, line string, now time.Time) {
	for _, msg := range strings.Split(line, "$") {
		if body, ok := validateNMEAChecksum("$" + msg); ok {
			handleSerialMessage(dev, strings.Split(body, ","), now)
		}
	}
}

// handleSerialMessage takes the fields of one checked sentence of dev that is no data.
func handleSerialMessage(dev string, fields []string, now time.Time) {
	if d, ok := parseRBDIA(fields); ok {
		if d, ok := rbcmdObserve(dev, d, now); ok { // rbcmd_journal.go
			applyRBDIA(d, now)
			applyBootText(dev, d, now)
		}
	} else if h, ok := parseRBDSP(fields); ok {
		applyRBDSP(dev, h, now)
	} else if fields[0] == "RBCMD" {
		handleDisplayCommand(dev, fields, now) // displaycmd.go
	}
}

// countSentence counts a $RB... sentence of dev for the flight log and the sensors addon.
func countSentence(dev string, valid bool) {
	remoteMu.Lock()
	defer remoteMu.Unlock()
	if r := remoteLocked(dev); valid {
		r.sentences++
	} else {
		r.rejected++
	}
}

// rbairAir is the airspeed and OAT of one $RBAIR.
type rbairAir struct {
	iasKt, oatC    float64
	hasIAS, hasOAT bool
}

// parseRBAIRAir reads field 5, the indicated airspeed in km/h (0 to 1000), and field 3,
// the OAT in °C (-80 to 80), of a checked $RBAIR. Each is on its own: empty or not a number
// is no reading, and the barometer fields do not matter (a pitot-only node sends none).
func parseRBAIRAir(fields []string) (rbairAir, bool) {
	var a rbairAir
	if len(fields) == 0 || fields[0] != "RBAIR" {
		return a, false
	}
	num := func(i int) (float64, bool) {
		if len(fields) <= i {
			return 0, false
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(fields[i]), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	if v, ok := num(5); ok && v >= 0 && v <= remoteIASMaxKmh {
		a.iasKt, a.hasIAS = v/1.852, true
	}
	if v, ok := num(3); ok && v >= remoteOATMinC && v <= remoteOATMaxC {
		a.oatC, a.hasOAT = v, true
	}
	return a, a.hasIAS || a.hasOAT
}

// applyRemoteAir records the airspeed and OAT of dev, and writes the airspeed while dev
// is the airspeed source. The OAT is recorded and shown, not published: no consumer of a
// remote OAT is decided yet.
func applyRemoteAir(dev string, a rbairAir, now time.Time) {
	remoteMu.Lock()
	r := remoteLocked(dev)
	r.lastLine = now
	if a.hasIAS {
		r.iasKt, r.iasTime = a.iasKt, now
		r.mark(capAirspeed, now)
	}
	if a.hasOAT {
		r.oatC, r.oatTime = a.oatC, now
		r.mark(capOAT, now)
	}
	write := a.hasIAS && sourceIsDevice(activeAirspeedSource, dev)
	remoteMu.Unlock()
	if write {
		mySituation.IndicatedAirSpeed = float32(a.iasKt)
		mySituation.PitotLastMeasurementTime = now
	}
}

// ---- airspeed source -----------------------------------------------------------------

// activeAirspeedSource is INTERNAL (the MS4525DO), a serial source, or none.
// internalAirspeedTime is the stratux clock of the pitot sensor's last airspeed. Both
// guarded by remoteMu.
var (
	activeAirspeedSource string
	internalAirspeedTime time.Time
)

// remoteAirspeedActive: a remote device supplies the airspeed, so the pitot sensor and
// the bridge's ias_mps must not write it. Stamps the pitot's health when internal is set,
// and then a pitot the quorum isolated must not write it either.
func remoteAirspeedActive(internalSample bool) bool {
	remoteMu.Lock()
	defer remoteMu.Unlock()
	if internalSample {
		internalAirspeedTime = stratuxClock.Time
	}
	return isSerialSource(activeAirspeedSource) || internalSample && quorumIsolated(quorum.Airspeed, ATT_SRC_INTERNAL)
}

// airspeedSourcePriority is the airspeed's list: the attitude list's serial sources, with
// INTERNAL (the pitot sensor) where the list has it and first when it is not listed. A
// remote airspeed is used only while the pitot gives none, or when the list puts INTERNAL
// below it. NETWORK has no airspeed here (the bridge's ias_mps keeps its own rule).
func airspeedSourcePriority(attitude []string) []string {
	p := effectiveAttitudePriority(attitude)
	out := make([]string, 0, len(p)+1)
	listed := false
	for _, name := range p {
		if name == ATT_SRC_INTERNAL {
			listed = true
		}
		if name == ATT_SRC_INTERNAL || isSerialSource(name) {
			out = append(out, name)
		}
	}
	if !listed {
		out = append([]string{ATT_SRC_INTERNAL}, out...)
	}
	return out
}

// airspeedSourceStep is one tick of the airspeed selection, the attitude's rules (first
// healthy source, back up the list after 10 s). The pitot sensor is healthy while enabled,
// connected and read less than 1 s ago; a device while its last airspeed is younger than
// remoteAirTimeout. Leaving a remote source for none blanks the airspeed (0 = none).
func airspeedSourceStep(since map[string]time.Time, now time.Time) {
	priority := airspeedSourcePriority(globalSettings.AttitudeSourcePriority)
	healthy := make(map[string]bool, len(priority))
	remoteMu.Lock()
	for _, name := range priority {
		if name == ATT_SRC_INTERNAL {
			healthy[name] = globalSettings.MS4525DO_Enabled && globalStatus.AirspeedConnected &&
				!internalAirspeedTime.IsZero() && now.Sub(internalAirspeedTime) < airspeedInternalTimeout
		} else if dev, ok := serialSourceDevice(name); ok {
			if r, ok := remoteSensors[dev]; ok {
				healthy[name] = !r.iasTime.IsZero() && now.Sub(r.iasTime) < remoteAirTimeout
			}
		}
	}
	healthy = withoutIsolated(quorum.Airspeed, healthy)
	for _, name := range priority {
		if !healthy[name] {
			delete(since, name)
		} else if _, ok := since[name]; !ok {
			since[name] = now
		}
	}
	prev := activeAirspeedSource
	next := selectAttitudeSource(priority, healthy, prev, since, now)
	activeAirspeedSource = next
	var ias float64
	var iasTime time.Time
	if dev, ok := serialSourceDevice(next); ok && next != prev {
		if r, ok := remoteSensors[dev]; ok {
			ias, iasTime = r.iasKt, r.iasTime
		}
	}
	remoteMu.Unlock()
	if next == prev {
		return
	}
	log.Printf("Airspeed Info: airspeed source %s -> %s\n", attitudeSourceLabel(prev), attitudeSourceLabel(next))
	if isSerialSource(next) {
		mySituation.IndicatedAirSpeed = float32(ias)
		mySituation.PitotLastMeasurementTime = iasTime
	} else if next == ATT_SRC_NONE && (isSerialSource(prev) || quorumIsolated(quorum.Airspeed, prev)) {
		mySituation.IndicatedAirSpeed = 0
		mySituation.PitotLastMeasurementTime = time.Time{}
	}
}

// ---- readers -------------------------------------------------------------------------

// remoteReader is one open device.
type remoteReader struct {
	port *serial.Port
	out  *portWriter // for the commands to the device (rbcmd_targets.go), nil: it can only be read
	baud int
	done chan struct{}
}

// remoteReaders is the open devices. Only attitudeSerialManager changes it: it reads it with
// no lock, and everybody else with remoteReadersMu, a leaf lock.
var (
	remoteReadersMu sync.Mutex
	remoteReaders   = map[string]*remoteReader{}
)

// remoteWriter is the writer of the device dev, nil if dev is not open or can only be read,
// and whether RB-01 reads it.
func remoteWriter(dev string) (out *portWriter, open bool) {
	remoteReadersMu.Lock()
	defer remoteReadersMu.Unlock()
	rd := remoteReaders[dev]
	if rd == nil {
		return nil, false
	}
	return rd.out, true
}

// remoteReadDevices is every device RB-01 opens itself, with its baud:
// AttitudeSerialInDevice and RemoteSensorDevices. A serial output read as $RBATT is read by
// its own writer (network.go) and is not opened again.
func remoteReadDevices() map[string]int {
	want := map[string]int{}
	attitudeSerialOutputsMu.Lock()
	outputs := attitudeSerialOutputs
	attitudeSerialOutputsMu.Unlock()
	isOutput := func(d string) bool {
		for _, o := range outputs {
			if o == d {
				return true
			}
		}
		return false
	}
	if d := globalSettings.AttitudeSerialInDevice; d != "" {
		baud := globalSettings.AttitudeSerialInBaud
		if baud <= 0 {
			baud = 115200
		}
		want[d] = baud
	}
	for _, d := range globalSettings.RemoteSensorDevices {
		if _, have := want[d.Device]; have || d.Device == "" || isOutput(d.Device) {
			continue
		}
		baud := d.Baud
		if baud <= 0 {
			baud = 115200
		}
		want[d.Device] = baud
	}
	return want
}

// attitudeSerialInputs is every serial input: AttitudeSerialInDevice if set, then the
// $RBATT serial output ports, then RemoteSensorDevices, each once.
func attitudeSerialInputs() []string {
	var inputs []string
	seen := map[string]bool{}
	add := func(d string) {
		if d != "" && !seen[d] {
			seen[d] = true
			inputs = append(inputs, d)
		}
	}
	add(globalSettings.AttitudeSerialInDevice)
	attitudeSerialOutputsMu.Lock()
	for _, port := range attitudeSerialOutputs {
		add(port)
	}
	attitudeSerialOutputsMu.Unlock()
	for _, d := range globalSettings.RemoteSensorDevices {
		add(d.Device)
	}
	return inputs
}

func openRemoteReader(dev string, baud int) *remoteReader {
	p, err := serial.OpenPort(&serial.Config{Name: dev, Baud: baud, ReadTimeout: time.Millisecond * 2500})
	if err != nil {
		log.Printf("Remote sensor: cannot open %s @ %d: %s\n", dev, baud, err.Error())
		return nil
	}
	logInf("Remote sensor: connected on %s @ %d", dev, baud)
	noteSerialOpened(dev, stratuxClock.Time)
	out, err := openPortWriter(dev)
	if err != nil { // its data matter more than the commands to it
		log.Printf("Remote sensor %s: no commands to it: %s\n", dev, err.Error())
	}
	rd := &remoteReader{port: p, out: out, baud: baud, done: make(chan struct{})}
	go func() {
		defer close(rd.done)
		defer p.Close()
		if out != nil {
			defer out.close()
		}
		defer forgetBootText(dev)
		scanner := bufio.NewScanner(p)
		for scanner.Scan() {
			handleSerialLine(dev, scanner.Text(), stratuxClock.Time)
		}
		if err := scanner.Err(); err != nil {
			log.Printf("Remote sensor %s: read error: %s\n", dev, err.Error())
		}
	}()
	return rd
}

// attitudeSerialManager opens every configured device that is not open, every
// attitudeSerialReconnect, closes those no longer configured or with a new baud, and once
// a second keeps the status flags and the feed alerts.
func attitudeSerialManager() {
	timer := time.NewTicker(time.Second)
	watchFrom := stratuxClock.Time
	lastTry := map[string]time.Time{}
	for {
		<-timer.C
		now := stratuxClock.Time
		want := remoteReadDevices()
		for dev := range want {
			if serialHeld(dev) {
				delete(want, dev) // a firmware install has it (firmware.go)
			}
		}
		for dev, rd := range remoteReaders {
			select {
			case <-rd.done:
				remoteReadersMu.Lock()
				delete(remoteReaders, dev)
				remoteReadersMu.Unlock()
				continue
			default:
			}
			if baud, ok := want[dev]; !ok || baud != rd.baud {
				rd.port.Close() // the reader sees the error and ends
			}
		}
		for dev, baud := range want {
			if _, open := remoteReaders[dev]; open {
				continue
			}
			if t := lastTry[dev]; !t.IsZero() && now.Sub(t) < attitudeSerialReconnect {
				continue
			}
			lastTry[dev] = now
			if rd := openRemoteReader(dev, baud); rd != nil {
				remoteReadersMu.Lock()
				remoteReaders[dev] = rd
				remoteReadersMu.Unlock()
			}
		}
		_, open := remoteReaders[globalSettings.AttitudeSerialInDevice]
		globalStatus.AttitudeSerialIn_connected = globalSettings.AttitudeSerialInDevice != "" && open
		inputs := attitudeSerialInputs()
		receiving := false
		status := make([]RemoteSensorStatus, 0, len(inputs))
		remoteMu.Lock()
		for _, dev := range inputs {
			st := RemoteSensorStatus{Device: dev, Source: serialSourceName(dev), AgeMs: -1}
			_, st.Opened = remoteReaders[dev]
			if _, ok := want[dev]; !ok && !serialHeld(dev) {
				st.Opened = true // a serial output, opened by its writer
			}
			if r, ok := remoteSensors[dev]; ok {
				st.Offers, st.Ever = capString(r.offers(now)), capString(r.ever)
				st.AgeMs = ageMsOrNever(r.lastLine)
				st.Sentences, st.Rejected = r.sentences, r.rejected
				if !r.attTime.IsZero() && now.Sub(r.attTime) < attitudeSerialTimeout {
					receiving = true
				}
			}
			status = append(status, st)
		}
		remoteMu.Unlock()
		globalStatus.AttitudeSerialIn_receiving = receiving
		globalStatus.RemoteSensors = status
		globalStatus.Airspeed_Source = activeAirspeedSourceNow()
		attitudeSerialFeedCheck(watchFrom, now)
	}
}

// activeAirspeedSourceNow is activeAirspeedSource for a caller not holding remoteMu.
func activeAirspeedSourceNow() string {
	remoteMu.Lock()
	defer remoteMu.Unlock()
	return activeAirspeedSource
}

// RemoteSensorStatus is one serial input in /status (RemoteSensors), once a second.
type RemoteSensorStatus struct {
	Device    string // the path
	Source    string // its name in AttitudeSourcePriority: SERIAL:<path>
	Opened    bool   // open now (a serial output: opened by its writer, always true)
	Offers    string // the functions it sends valid data for now, letters of capLetters
	Ever      string // the functions it has sent since start
	AgeMs     int64  // since its last valid sentence, -1 never
	Sentences int64  // $RB... sentences with a valid checksum since start
	Rejected  int64  // $RB... sentences with a wrong checksum since start
}

// attitudeSerialFeedCheck keeps two alerts over the serial devices of the list (RB-SERIAL
// and SERIAL:<device>), each naming every device it is up for:
//
//   - attitude-serial-feed: a device that sent nothing valid for attitudeSerialFeedTimeout,
//     counted from watchFrom (the manager's start) when it never did; or that stopped a
//     function it had offered (the letters of capLetters). The horizon counts as stopped
//     only when its $RBATT stopped: roll and pitch going empty is attitude-serial-tilt's.
//     A barometer-only node raises nothing for the $RBATT it never sent.
//   - attitude-serial-tilt: a device alive with $RBATT but no roll and pitch for as long,
//     only while no source has an attitude: an RB-11 without GNSS next to a working IMU
//     is not a failure.
//
// Both are cleared when the list has no serial source with an input.
//
// Requirement: RB-HLR-ALR-150, RB-HLR-ALR-160, RB-HLR-QRM-020
func attitudeSerialFeedCheck(watchFrom, now time.Time) {
	inputs := attitudeSerialInputs()
	var devs []string
	for _, dev := range listedSerialDevices() {
		for _, in := range inputs {
			if in == dev {
				devs = append(devs, dev)
				break
			}
		}
	}
	if len(devs) == 0 {
		removeSingleSystemError("attitude-serial-feed")
		removeSingleSystemError("attitude-serial-tilt")
		return
	}
	mySituation.muAttitude.Lock()
	noAttitude := activeAttitudeSource == ATT_SRC_NONE
	mySituation.muAttitude.Unlock()
	var feed, tilt []string
	for _, dev := range devs {
		r, _ := remoteSnapshot(dev)
		last := r.lastLine
		if last.Before(watchFrom) {
			last = watchFrom
		}
		if r.ever == 0 && now.Sub(last) > attitudeSerialFeedTimeout || r.ever != 0 && now.Sub(last) >= remoteCapWindow {
			feed = append(feed, dev+" no data")
			continue
		}
		lost := r.ever &^ r.offers(now)
		if lost&capHorizon != 0 && !r.attTime.IsZero() && now.Sub(r.attTime) < remoteCapWindow {
			lost &^= capHorizon // $RBATT still comes, without roll and pitch
		}
		if lost != 0 {
			feed = append(feed, dev+" lost "+capString(lost))
		}
		t := r.tiltTime
		if t.Before(watchFrom) {
			t = watchFrom
		}
		if noAttitude && r.att.noTilt && !r.attTime.IsZero() && now.Sub(r.attTime) <= attitudeSerialFeedTimeout &&
			now.Sub(t) > attitudeSerialFeedTimeout {
			tilt = append(tilt, dev)
		}
	}
	if len(tilt) > 0 {
		setSingleSystemError("attitude-serial-tilt", fmt.Sprintf("AHRS Error: no roll and pitch from %s (no GNSS fix, or no IMU): no attitude",
			strings.Join(tilt, ", ")))
	} else {
		removeSingleSystemError("attitude-serial-tilt")
	}
	if len(feed) > 0 {
		setSingleSystemError("attitude-serial-feed", fmt.Sprintf("AHRS Error: remote sensor %s for %.0f s, serial input lost",
			strings.Join(feed, "; "), attitudeSerialFeedTimeout.Seconds()))
	} else {
		removeSingleSystemError("attitude-serial-feed")
	}
}
