/*
	firmwarematch_test.go: which packages of RB-Cloud fit a device (firmwarematch.go).
*/

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Covers: RB-HLR-FWU-560
func TestFirmwareVersionNumber(t *testing.T) {
	for version, want := range map[string]int{"1.7.4": 174, "1.7.5": 175, "0.0.1": 1, "9.9.9": 999, "2.0.0": 200, "0.0.0": 0} {
		if n, ok := firmwareVersionNumber(version); !ok || n != want {
			t.Errorf("%s: %d %v; want %d", version, n, ok, want)
		}
	}
	for _, version := range []string{"", "1.7", "1.10.0", "10.0.0", "1.7.4.1", "v1.7.4", "1.7.4-3-gabc1234", "1.7.4-dirty", "1.7.4 ", "1..4", "1.7.4\n", "174"} {
		if n, ok := firmwareVersionNumber(version); ok {
			t.Errorf("%q has the number %d; want none", version, n)
		}
	}
}

// Covers: RB-HLR-FWU-580
func TestFirmwarePackageName(t *testing.T) {
	for _, c := range []struct {
		model, file, image string
		number             int
	}{
		{"RB-02", "RB-02-TOUCH-30hz-GPS-2.8-20MHz-175-20270115.tgz", "RB-02-TOUCH-30hz-GPS-2.8-20MHz", 175},
		{"RB-02", "RB-02-TOUCH-30hz-GPS-2.8-20MHz-175-20270115", "RB-02-TOUCH-30hz-GPS-2.8-20MHz", 175},
		{"RB-11", "C3-SIM-BENCH-1-20261228", "RB-11-C3-SIM-BENCH", 1},
		{"RB-11", "RB-11-C3-SIM-BENCH-100-20270101", "RB-11-C3-SIM-BENCH", 100},
		{"RB-02", "C3-SIM-BENCH-1-20261228", "C3-SIM-BENCH", 1}, // the prefix is added for RB-11 only
		{"RB-02", "RB-02-X-074-20270101", "RB-02-X", 74},
	} {
		if image, number, ok := firmwarePackageName(c.model, c.file); !ok || image != c.image || number != c.number {
			t.Errorf("%s: %q %d %v; want %q %d", c.file, image, number, ok, c.image, c.number)
		}
	}
	for _, file := range []string{"", "RB-02-X", "RB-02-X-175", "RB-02-X-20270115", "RB-02-X-1.7.5-20270115", "RB-02-X-175-20270115.zip", "175-20270115"} {
		if image, number, ok := firmwarePackageName("RB-02", file); ok {
			t.Errorf("%q is read as %q %d; want no package name", file, image, number)
		}
	}
}

// Covers: RB-HLR-FWU-600
func TestFirmwareMatches(t *testing.T) {
	const image = "RB-02-TOUCH-30hz-GPS-2.8-20MHz"
	device := serialDevice{Available: true, Image: image, Version: "1.7.4"}
	change := func(f func(*serialDevice)) serialDevice { d := device; f(&d); return d }
	for _, c := range []struct {
		name string
		d    serialDevice
		file string
		want bool
	}{
		{"higher number", device, image + "-175-20270115", true},
		{"same number, later date", device, image + "-174-20270115", false},
		{"lower number", device, image + "-173-20270115", false},
		{"one letter different", device, "RB-02-TOUCH-30hz-GPS-2.8-20MHZ-175-20270115", false},
		{"another pixel clock", device, "RB-02-TOUCH-30hz-GPS-2.8-16MHz-175-20270115", false},
		{"a longer name", device, image + "-public-175-20270115", false},
		{"a shorter name", device, "RB-02-TOUCH-30hz-GPS-2.8-175-20270115", false},
		{"no package name", device, "firmware.tgz", false},
		{"no image in the hello", change(func(d *serialDevice) { d.Image = "" }), image + "-175-20270115", false},
		{"a version without a number", change(func(d *serialDevice) { d.Version = "1.7.4-3-gabc1234" }), image + "-175-20270115", false},
		{"no version", change(func(d *serialDevice) { d.Version = "" }), image + "-175-20270115", false},
		{"no hello", change(func(d *serialDevice) { d.Available = false }), image + "-175-20270115", false},
	} {
		if got := firmwareMatches(c.d, "RB-02", c.file); got != c.want {
			t.Errorf("%s: match %v; want %v", c.name, got, c.want)
		}
	}
	rb11 := serialDevice{Available: true, Image: "RB-11-C3-SIM-BENCH", Version: "0.0.1"}
	if !firmwareMatches(rb11, "RB-11", "C3-SIM-BENCH-2-20261228") || !firmwareMatches(rb11, "RB-11", "RB-11-C3-SIM-BENCH-2-20261228") {
		t.Error("an RB-11 package matches with and without RB-11- in its name")
	}
	if rb11.Source = "boot"; firmwareMatches(rb11, "RB-11", "C3-SIM-BENCH-2-20261228") {
		t.Error("a package matches an identity from the start texts, which can be of a device no longer there")
	}
}

// Each device gets its own packages, the newest first, or the reason why it has none, and
// RB-Cloud is asked once for each model.
// Covers: RB-HLR-FWU-720
func TestFirmwareOffers(t *testing.T) {
	device := func(dev, image, version string) serialDevice {
		return serialDevice{Device: dev, Available: true, Product: 2, Image: image, Version: version} // the product is not used
	}
	devices := []serialDevice{
		device("a", "RB-02-X", "1.7.4"), device("b", "RB-02-Y", "1.7.4"), device("c", "RB-04-Z", "1.0.0"),
		{Device: "d"}, device("e", "", "1.7.4"), device("f", "RB-02-X", "1.7.4-dirty"), device("g", "RB-02-X", "9.9.9"),
		device("h", "RB-09-Q", "1.0.0"), device("i", "OTHER-1", "1.0.0"),
		{Device: "j", Available: true, Source: "boot", Product: 11, Image: "RB-11-X", Version: "1.0.0"},
	}
	asked := map[string]int{}
	list := func(model string) ([]UpdateInfo, error) {
		asked[model]++
		switch model {
		case "RB-02":
			return []UpdateInfo{{File: "RB-02-X-175-20270101"}, {File: "RB-02-Y-180-20270101"}, {File: "RB-02-X-200-20270301"}, {File: "RB-02-X-90-20260101"}}, nil
		case "RB-04":
			return []UpdateInfo{{File: "RB-04-Z-101-20270101"}}, nil
		}
		return nil, errors.New("no network")
	}
	want := map[string][]string{"a": {"RB-02-X-200-20270301", "RB-02-X-175-20270101"}, "b": {"RB-02-Y-180-20270101"}, "c": {"RB-04-Z-101-20270101"}}
	reasons := map[string]string{"d": "does not say what it is", "e": "which firmware", "f": "cannot be compared", "g": "No newer", "h": "RB-Cloud", "i": "no updates for this product", "j": "does not say what it is"}
	offers := firmwareOffers(devices, list)
	if len(offers) != len(devices) {
		t.Fatalf("%d offers for %d devices", len(offers), len(devices))
	}
	for _, o := range offers {
		var files []string
		for _, u := range o.Packages {
			files = append(files, u.File)
		}
		if !reflect.DeepEqual(files, want[o.Device]) {
			t.Errorf("%s gets %v; want %v", o.Device, files, want[o.Device])
		}
		if reason := reasons[o.Device]; (o.Reason == "") != (reason == "") || !strings.Contains(o.Reason, reason) {
			t.Errorf("%s: reason %q; want %q", o.Device, o.Reason, reason)
		}
	}
	if !reflect.DeepEqual(asked, map[string]int{"RB-02": 1, "RB-04": 1, "RB-09": 1}) {
		t.Errorf("RB-Cloud was asked %v", asked)
	}
}

// Without manual only a match is installed, by what the device says at that moment; with it any
// package. An offer starts nothing.
// Covers: RB-HLR-FWU-600, RB-HLR-FWU-720
func TestFirmwareInstallOnlyMatches(t *testing.T) {
	link, _, _ := firmwareSetup(t, firmwarePackage(map[string]string{"a.bin": "IMAGE"}), "", "")
	post := func(file string, manual bool) int {
		js, _ := json.Marshal(map[string]any{"model": "RB-11", "file": file, "device": link, "manual": manual})
		rec := httptest.NewRecorder()
		handleFirmwareInstallPost(rec, httptest.NewRequest("POST", "/updates/remote/install", bytes.NewReader(js)))
		if rec.Code == http.StatusAccepted {
			firmwareEnd(t)
		}
		return rec.Code
	}
	t.Cleanup(func() {
		rbdspMu.Lock()
		delete(rbdspHellos, link)
		rbdspMu.Unlock()
	})
	hello := func(image, version string, age time.Duration) {
		applyRBDSP(link, rbdspHello{Product: 11, Image: image, Version: version}, stratuxClock.Time.Add(-age))
	}
	const file = "C3-X-101-20270101"
	if code := post(file, false); code != http.StatusConflict {
		t.Errorf("no hello: %d", code)
	}
	hello("RB-11-C3-Y", "1.0.0", 0)
	if code := post(file, false); code != http.StatusConflict {
		t.Errorf("another image: %d", code)
	}
	if code := post(file, true); code != http.StatusAccepted {
		t.Errorf("another image, by hand: %d", code)
	}
	hello("RB-11-C3-X", "1.0.0", time.Minute)
	if code := post(file, false); code != http.StatusConflict {
		t.Errorf("an old hello: %d", code)
	}
	hello("RB-11-C3-X", "1.0.0", 0)
	before := firmwareNow()
	rec := httptest.NewRecorder()
	handleFirmwareMatchesGet(rec, httptest.NewRequest("GET", "/updates/remote/matches", nil))
	var offers []firmwareOffer
	if err := json.Unmarshal(rec.Body.Bytes(), &offers); err != nil || len(offers) != 1 || offers[0].Device != link || offers[0].Model != "RB-11" {
		t.Errorf("offers %s %v", rec.Body, err)
	}
	if firmwareNow() != before {
		t.Error("the list started an install")
	}
	if code := post(file, false); code != http.StatusAccepted {
		t.Errorf("a match: %d", code)
	}
}
