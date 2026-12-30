/*
	controlport_test.go: the serial ports of the knobs (controlport.go), on real ttys.
*/

package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const helloKnob = "$RBDSP,11,,1.2,,A1B2C3D4E5F8,,,120,1,,,,,,1,0,esp32c3,RB-11-C3-KNOB*05"

// withKnobs is a child with these knobs in the settings and no other serial input.
func withKnobs(t *testing.T, devs ...string) time.Time {
	start := withDevices(t)
	withEMS(t)
	globalSettings.AttitudeSerialInDevice, globalSettings.RemoteSensorDevices = "", nil
	globalSettings.FlarmSerialInDevice, globalSettings.GpsManualConfig = "", false
	refreshAttitudeSerialOutputs()
	globalSettings.ControlSerialDevices = nil
	for _, d := range devs {
		globalSettings.ControlSerialDevices = append(globalSettings.ControlSerialDevices, RemoteSensorDevice{Device: d})
	}
	return start
}

// knobSteps runs the manager's step, a clock second apart, until ok or for 5 s.
func knobSteps(now *time.Time, tried map[string]time.Time, ok func([]ControlDeviceStatus) bool) bool {
	for i := 0; i < 50; i++ {
		if ok(controlSerialStep(*now, tried)) {
			return true
		}
		*now = now.Add(100 * time.Millisecond)
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func opened(s []ControlDeviceStatus) bool { return len(s) == 1 && s[0].Opened }

// Silent for more than two read timeouts, then one press: it arrives, on the port opened at
// the start. A sensor's reader ends in the same silence.
// Covers: RB-HLR-DSP-130
func TestKnobIsReadThroughSilence(t *testing.T) {
	if !inChild(t) {
		return
	}
	master, slave := openPty(t)
	now := withKnobs(t, slave)
	tried := map[string]time.Time{}
	if s := controlSerialStep(now, tried); !opened(s) || s[0].AgeMs != -1 || s[0].Sentences != 0 {
		t.Fatalf("%+v; want it open and nothing heard", s)
	}
	first := controlPorts[slave]
	silence := 2*serialInputReadTimeout + 500*time.Millisecond
	for end := time.Now().Add(silence); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		now = now.Add(200 * time.Millisecond)
		if !opened(controlSerialStep(now, tried)) {
			t.Fatal("closed in the silence")
		}
	}
	master.Write([]byte("$RBCMD,NAV,,UP*2A\r\n"))
	if !knobSteps(&now, tried, func(s []ControlDeviceStatus) bool { return s[0].Sentences == 1 }) {
		t.Error("the press after the silence did not arrive")
	}
	if controlPorts[slave] != first {
		t.Error("the port was opened again")
	}
	if err := controlWrite(slave, "$RBSTA,DSP,0"); err != nil {
		t.Error(err)
	}
	buf := make([]byte, 64)
	if n, _ := master.Read(buf); string(buf[:n]) != appendNmeaChecksum("$RBSTA,DSP,0")+"\r\n" {
		t.Errorf("the knob got %q", buf[:n])
	}
	if controlWrite("/dev/none", "$RBSTA,DSP,0") == nil {
		t.Error("written to a port that is not open")
	}
}

// Pulled and plugged in again under the same name, also between two looks at the name: read
// again within 5 s. Taken out of the settings, or wanted for a firmware install: closed.
// Covers: RB-HLR-DSP-130
func TestKnobPulledAndPlugged(t *testing.T) {
	if !inChild(t) {
		return
	}
	link := filepath.Join(t.TempDir(), "usb-knob")
	master, slave := openPty(t)
	os.Symlink(slave, link)
	now := withKnobs(t, link)
	tried := map[string]time.Time{}
	if !opened(controlSerialStep(now, tried)) {
		t.Fatal("not opened")
	}
	first := controlPorts[link]
	other, slave2 := openPty(t) // opened first, or it could get the same number
	os.Remove(link)
	os.Symlink(slave2, link)
	defer master.Close() // the old port only goes silent, as a hung-up tty: no error ends the reader
	start := time.Now()
	if !knobSteps(&now, tried, func(s []ControlDeviceStatus) bool { return opened(s) && controlPorts[link] != first }) {
		t.Fatalf("not read again after %v", time.Since(start))
	}
	other.Write([]byte(helloKnob + "\r\n"))
	if !knobSteps(&now, tried, func(s []ControlDeviceStatus) bool { return s[0].Sentences == 1 }) {
		t.Error("nothing from the knob plugged in again")
	}

	setSerialHold(slave2)
	if !knobSteps(&now, tried, func(s []ControlDeviceStatus) bool {
		return !s[0].Opened && s[0].UsedBy == "firmware install" && portUser(slave2) == ""
	}) {
		t.Error("the port is not free for the firmware install")
	}
	setSerialHold("")
	if !knobSteps(&now, tried, opened) {
		t.Error("not opened again after the install")
	}
	globalSettings.ControlSerialDevices = nil
	if !knobSteps(&now, tried, func(s []ControlDeviceStatus) bool { return len(s) == 0 && portUser(slave2) == "" }) {
		t.Error("still open after it left the settings")
	}
}

// A knob alone: no attitude source, no sensor, no alert however long it is silent, and flight
// data from its port changes nothing. Its hello and its messages are taken, and GET /devices
// has it.
// Covers: RB-HLR-DSP-135
func TestKnobIsNoSensor(t *testing.T) {
	if !inChild(t) {
		return
	}
	const dev = "/dev/serial/by-id/usb-knob"
	now := withKnobs(t, dev)
	if in := attitudeSerialInputs(); len(in) != 0 || aliasSerialDevice() != "" || len(remoteReadDevices()) != 0 {
		t.Errorf("sources %v, RB-SERIAL %q, sensors %v; want none", in, aliasSerialDevice(), remoteReadDevices())
	}
	situation, engine := mySituation, len(ems.emsData)
	globalSettings.GPS_Enabled, globalSettings.GPS_Backup_RBSerial = true, true
	for _, s := range []string{
		"$RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96",
		"$RBAIR,26.8154,29.92124,,-750,180,,", "$RBEMS,2450,28,85,62,90,-15,3,45,44,12.6",
		"$RBCYL,145,140,138,140,612,630,640,655", "$GPRMC,120000,A,4400.000,N,01100.000,E,100.0,090.0,301226,,,A",
	} {
		handleControlLine(dev, appendNmeaChecksum(s), now)
	}
	if !reflect.DeepEqual(situation, mySituation) || len(ems.emsData) != engine || len(remoteSensors) != 0 {
		t.Error("flight data was taken from the port of a knob")
	}
	handleControlLine(dev, helloKnob, now)
	handleControlLine(dev, appendNmeaChecksum("$RBDIA,1,KNOB,button B stuck"), now)
	if a := queued(); len(a) != 1 || a[0].Title != "KNOB: button B stuck" {
		t.Errorf("alerts %+v; want the message of the knob", a)
	}
	if d := serialDevices(now); len(d) != 1 || d[0].Device != dev || d[0].Image != "RB-11-C3-KNOB" {
		t.Errorf("devices %+v; want the knob", d)
	}
	systemErrsMutex.Lock()
	before := len(systemErrs)
	systemErrsMutex.Unlock()
	attitudeSerialFeedCheck(now, now.Add(10*time.Minute))
	systemErrsMutex.Lock()
	defer systemErrsMutex.Unlock()
	if len(systemErrs) != before {
		t.Errorf("an error for a silent knob: %v", systemErrs)
	}
}

// udev gives /dev/serialin to every ESP32: with a knob in the settings the GPS search leaves
// it alone, with the GPS backup on and off.
// Covers: RB-HLR-DSP-135
func TestKnobIsNeverTheGPS(t *testing.T) {
	if !inChild(t) {
		return
	}
	dir := t.TempDir()
	port, byID, serialin := filepath.Join(dir, "ttyACM0"), filepath.Join(dir, "by-id"), filepath.Join(dir, "serialin")
	os.WriteFile(port, nil, 0644)
	os.Symlink(port, byID)
	os.Symlink(port, serialin)
	withKnobs(t)
	for _, backup := range []bool{false, true} {
		globalSettings.GPS_Enabled, globalSettings.GPS_Backup_RBSerial = true, backup
		globalSettings.ControlSerialDevices = nil
		if !gpsMayOpen(serialin) {
			t.Errorf("backup %v: no knob, and the GPS may not open it", backup)
		}
		globalSettings.ControlSerialDevices = []RemoteSensorDevice{{Device: byID}}
		if gpsMayOpen(serialin) || !gpsMayOpen(filepath.Join(dir, "other")) {
			t.Errorf("backup %v: the GPS may open the knob, or no port at all", backup)
		}
	}
}

// A port that is in another list too, by any of its names, stays with that one, and the status
// says who has it. The same knob twice is opened once.
// Covers: RB-HLR-DSP-140
func TestKnobPortHasOneReader(t *testing.T) {
	if !inChild(t) {
		return
	}
	dir := t.TempDir()
	port, link := filepath.Join(dir, "ttyACM0"), filepath.Join(dir, "link")
	os.WriteFile(port, nil, 0644)
	os.Symlink(port, link)
	for want, set := range map[string]func(){
		"":               func() {},
		"Remote Sensors": func() { globalSettings.RemoteSensorDevices = []RemoteSensorDevice{{Device: port}} },
		"FLARM input":    func() { globalSettings.FlarmSerialInDevice = port },
		"GPS":            func() { globalSettings.GpsManualConfig, globalSettings.GpsManualDevice = true, port },
		"serial output":  func() { noteSerialOutput(port) },
	} {
		withKnobs(t, link)
		set()
		devs, taken := controlReadDevices()
		if taken[link] != want || (want == "") != (devs[link] == 115200) {
			t.Errorf("read %v, taken %v; want %q", devs, taken, want)
		}
	}
	withKnobs(t, link, port)
	if devs, taken := controlReadDevices(); len(devs) != 1 || devs[link] == 0 || taken[port] == "" {
		t.Errorf("the same knob twice: read %v, taken %v", devs, taken)
	}
	// Open already in a function with no list here, as a radio: not opened a second time
	f, err := os.Open(port)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	now := withKnobs(t, port)
	if s := controlSerialStep(now, map[string]time.Time{}); s[0].Opened || s[0].UsedBy != "another function" {
		t.Errorf("%+v; want it left to the one that has it", s)
	}
}

// Covers: RB-HLR-DSP-130
func TestKnobSettings(t *testing.T) {
	if !inChild(t) {
		return
	}
	withKnobs(t)
	configLocation = filepath.Join(t.TempDir(), "stratux.conf")
	post := func(body string) {
		handleSettingsSetRequest(httptest.NewRecorder(), httptest.NewRequest("POST", "/setSettings", strings.NewReader(body)))
	}
	post(`{"ControlSerialDevices": [{"Device": "/dev/serial/by-id/usb-knob", "Baud": 115200}, {"Device": "ttyACM5"}, {"Device": "/dev/serial/by-id/usb-knob"}]}`)
	want := []RemoteSensorDevice{{"/dev/serial/by-id/usb-knob", 115200}}
	if !reflect.DeepEqual(globalSettings.ControlSerialDevices, want) || len(globalSettings.RemoteSensorDevices) != 0 {
		t.Errorf("knobs %v, sensors %v; want %v and none", globalSettings.ControlSerialDevices, globalSettings.RemoteSensorDevices, want)
	}
	post(`{"ControlSerialDevices": "no list"}`)
	readSettings()
	if !reflect.DeepEqual(globalSettings.ControlSerialDevices, want) {
		t.Errorf("after a wrong value and a restart: %v; want %v", globalSettings.ControlSerialDevices, want)
	}
	post(`{"ControlSerialDevices": []}`)
	if len(globalSettings.ControlSerialDevices) != 0 {
		t.Errorf("emptied: %v", globalSettings.ControlSerialDevices)
	}
	os.WriteFile(configLocation, []byte("{}"), 0644)
	if readSettings(); len(globalSettings.ControlSerialDevices) != 0 {
		t.Error("a new installation has a knob")
	}
}
