package main

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	helloRB02    = "$RBDSP,2,28,1.7.5,TMIAGU,F412FA9C1E20,0,0,3600,1,12.31,ATT,7,183420,29812,1,21F,esp32s3,RB-02-TOUCH-30hz-USB-2.8-20MHz*7C"
	helloRB02Old = "$RBDSP,2,28,1.7.4,TMI,F412FA9C1E20,0,0,3600,1,12.31,ATT,7,183420,29812*26"
	helloRB11    = "$RBDSP,11,,1.0,,A1B2C3D4E5F6,,,120,1,,,,,,1,2AF0,esp32c3,RB-11-C3-GY91-GNSS-USB*6F"
	helloRB01    = "$RBDSP,1,,v2.4.3,,,,,5400,,,,,,,1,0,,*25"
)

// withDevices is a child with two inputs, no hello yet, and the time it starts at.
func withDevices(t *testing.T) time.Time {
	attitudeChildState(ATT_SRC_INTERNAL, ATT_SRC_RBSERIAL)
	withAlerts(t)
	withSystemErrors(t)
	rbdspHellos, rbdspOutputs = map[string]rbdspHello{}, map[string]bool{}
	globalSettings.AttitudeSerialInDevice = "/dev/ttyACM2"
	globalSettings.RemoteSensorDevices = []RemoteSensorDevice{{Device: "/dev/ttyACM3"}}
	refreshAttitudeSerialOutputs()
	start := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	stratuxClock = &monotonic{Time: start}
	return start
}

// The hellos of rb-platform docs/rbp-008/interfaces.md, those of rb-esp 1.7.4 included.
// Only the product line must be valid: any other field missing or unreadable is unknown,
// and field 15 or 16 unreadable is a device that obeys no command.
// Covers: RB-HLR-CMD-090
func TestParseRBDSP(t *testing.T) {
	parse := func(line string) (rbdspHello, bool) {
		body, ok := validateNMEAChecksum(line)
		if !ok {
			t.Fatalf("%q: bad checksum", line)
		}
		return parseRBDSP(strings.Split(body, ","))
	}
	for line, want := range map[string]rbdspHello{
		helloRB02: {Product: 2, Version: "1.7.5", Serial: "F412FA9C1E20", Features: "TMIAGU", Chip: "esp32s3",
			Image: "RB-02-TOUCH-30hz-USB-2.8-20MHz", Protocol: 1, Groups: 0x21F},
		helloRB02Old: {Product: 2, Version: "1.7.4", Serial: "F412FA9C1E20", Features: "TMI"},
		helloRB11: {Product: 11, Version: "1.0", Serial: "A1B2C3D4E5F6", Chip: "esp32c3",
			Image: "RB-11-C3-GY91-GNSS-USB", Protocol: 1, Groups: 0x2AF0},
	} {
		if got, ok := parse(line); !ok || got != want {
			t.Errorf("%q = %+v (%v), want %+v", line, got, ok, want)
		}
	}
	if _, ok := parse(helloRB01); ok {
		t.Error("RB-01's own hello taken for a device")
	}
	for _, product := range []string{"", "x", "0", "-2", "2.5"} {
		if h, ok := parseRBDSP([]string{"RBDSP", product, "28", "1.7.5"}); ok {
			t.Errorf("product %q accepted: %+v", product, h)
		}
	}
	if _, ok := parseRBDSP([]string{"RBDSP"}); ok {
		t.Error("a hello with no field accepted")
	}

	good := strings.Split(strings.TrimPrefix(strings.Split(helloRB02, "*")[0], "$"), ",")
	for _, bad := range []string{"", "x", "-1", "0x21F", strings.Repeat("9", 300)} {
		for _, i := range []int{15, 16} {
			fields := append([]string(nil), good...)
			fields[i] = bad
			if h, ok := parseRBDSP(fields); !ok || h.Groups != 0 || h.Version != "1.7.5" || h.Image == "" {
				t.Errorf("field %d = %.10q: %+v (%v), want no groups and the rest", i, bad, h, ok)
			}
		}
	}
	for _, bad := range []string{"", "<b>1</b>", "1 2", strings.Repeat("a", 300), "\xff"} {
		fields := append([]string(nil), good...)
		fields[3] = bad
		if h, ok := parseRBDSP(fields); !ok || h.Version != "" || h.Serial != "F412FA9C1E20" || h.Groups != 0x21F {
			t.Errorf("version %.10q: %+v (%v), want it unknown and the rest", bad, h, ok)
		}
	}
}

// GET /devices lists every configured port, serial outputs that are not read included, each
// with its own device. A device replaced by another shows the new one; 30 s after the last
// hello every value is empty.
// Covers: RB-HLR-CMD-090
func TestDevicesFromTheirHello(t *testing.T) {
	if !inChild(t) {
		return
	}
	start := withDevices(t)
	globalSettings.SerialOutputs = map[string]serialConnection{"/dev/serialout_nmea0": {DeviceString: "/dev/serialout_nmea0"}}
	refreshAttitudeSerialOutputs()
	get := func(at time.Time) []serialDevice {
		stratuxClock.Time = at
		w := httptest.NewRecorder()
		handleDevicesGet(w, httptest.NewRequest("GET", "/devices", nil))
		var got []serialDevice
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got) != 3 {
			t.Fatalf("GET /devices: %v %s", err, w.Body.String())
		}
		return got
	}
	none := func(dev string) serialDevice {
		return serialDevice{Device: dev, Source: "none", AgeMs: -1, Groups: "0"}
	}
	nothing := []serialDevice{none("/dev/serialout_nmea0"), none("/dev/ttyACM2"), none("/dev/ttyACM3")}
	if got := get(start); !reflect.DeepEqual(got, nothing) {
		t.Errorf("before any hello: %+v", got)
	}

	handleSerialLine("/dev/ttyACM2", "I (3201) RB02: ready "+helloRB02, start) // log text in front
	handleSerialLine("/dev/ttyACM3", helloRB11, start)
	handleSerialLine("/dev/ttyACM3", strings.Replace(helloRB02, "*7C", "*7D", 1), start) // bad checksum
	handleSerialLine("/dev/ttyACM3", helloRB01, start)                                   // echoed back
	want := []serialDevice{none("/dev/serialout_nmea0"),
		{"/dev/ttyACM2", true, "hello", 29000, 2, "1.7.5", "F412FA9C1E20", "TMIAGU", 1, "21F", "esp32s3", "RB-02-TOUCH-30hz-USB-2.8-20MHz"},
		{"/dev/ttyACM3", true, "hello", 29000, 11, "1.0", "A1B2C3D4E5F6", "", 1, "2AF0", "esp32c3", "RB-11-C3-GY91-GNSS-USB"}}
	if got := get(start.Add(29 * time.Second)); !reflect.DeepEqual(got, want) {
		t.Errorf("29 s after:\n got %+v\nwant %+v", got, want)
	}
	if got := get(start.Add(31 * time.Second)); !reflect.DeepEqual(got, nothing) {
		t.Errorf("31 s after: %+v, want every value empty", got)
	}

	handleSerialLine("/dev/ttyACM2", helloRB11, start.Add(32*time.Second))
	if got := get(start.Add(33 * time.Second)); got[1].Product != 11 || got[1].Features != "" || got[2].Available {
		t.Errorf("replaced on one port: %+v", got)
	}
}

// A hello is not data: a device that sends nothing else offers no function, is never heard
// as a source, and raises no alert.
// Covers: RB-HLR-CMD-090
func TestHelloIsNotData(t *testing.T) {
	if !inChild(t) {
		return
	}
	start := withDevices(t)
	handleSerialLine("/dev/ttyACM2", helloRB02, start)
	r, _ := remoteSnapshot("/dev/ttyACM2")
	if !r.lastLine.IsZero() || r.ever != 0 || r.offers(start) != 0 {
		t.Errorf("the hello marked the source: %+v", r)
	}
	if h := attitudeSourceHealth([]string{ATT_SRC_RBSERIAL}, start); h[ATT_SRC_RBSERIAL] {
		t.Error("RB-SERIAL healthy from a hello")
	}
	if a := queued(); len(a) != 0 {
		t.Errorf("alerts %+v", a)
	}
}
