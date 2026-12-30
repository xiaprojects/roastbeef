/*
	firmware_test.go: an RB-Cloud package installed on a device with esptool (firmware.go),
	against a fake server, a pseudo-terminal and a fake esptool.
*/

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func firmwarePackage(files map[string]string) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0644, Size: int64(len(content)), Typeflag: tar.TypeReg})
		tw.Write([]byte(content))
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

// firmwareSetup is a cloud with the package "sim-1", a port with a link to it, and an
// esptool that appends its arguments and the image to a file, then runs script.
func firmwareSetup(t *testing.T, pkg []byte, sum, script string) (link, port, wrote string) {
	if sum == "" {
		s := md5.Sum(pkg)
		sum = hex.EncodeToString(s[:])
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/updates/I-TEST/RB-11":
			fmt.Fprintf(w, `[{"version":1,"component":"sim","file":"sim-1","md5sum":"%s","size":%d}]`, sum, len(pkg))
		case "/updates/I-TEST/RB-11/sim-1/download":
			w.Write(pkg)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	withOTAConfig(t, map[string]string{"device_id": "I-TEST", "base_url": server.URL, "authorization": "SECRET"})
	dir := t.TempDir()
	_, port = openPty(t)
	link = filepath.Join(dir, "serialout_nmea0")
	os.Symlink(port, link)
	wrote = filepath.Join(dir, "wrote")
	tool := filepath.Join(dir, "esptool")
	os.WriteFile(tool, []byte("#!/bin/sh\necho \"$1 $2 $3 $4\" >> "+wrote+"\ncat \"$5\" >> "+wrote+"\n"+script+"\n"), 0755)

	if stratuxClock == nil {
		stratuxClock = NewMonotonic()
	}
	if netMutex == nil {
		netMutex = &sync.Mutex{}
	}
	programs, closeTimeout, timeout := firmwarePrograms, firmwareCloseTimeout, firmwareTimeout
	firmwarePrograms, firmwareCloseTimeout = []string{"esptool-missing", tool}, 500*time.Millisecond
	rbdspMu.Lock()
	outputs := rbdspOutputs
	rbdspOutputs = map[string]bool{link: true}
	rbdspMu.Unlock()
	firmwareStatus = FirmwareStatus{State: "idle"}
	t.Cleanup(func() {
		firmwarePrograms, firmwareCloseTimeout, firmwareTimeout = programs, closeTimeout, timeout
		rbdspMu.Lock()
		rbdspOutputs = outputs
		rbdspMu.Unlock()
	})
	return link, port, wrote
}

// firmwarePost asks by hand and accepts that the settings are lost: the port of these tests
// says no hello, and their images have no partition table.
func firmwarePost(device, file string) *httptest.ResponseRecorder {
	js, _ := json.Marshal(map[string]any{"model": "RB-11", "file": file, "device": device, "manual": true, "erase": true})
	rec := httptest.NewRecorder()
	handleFirmwareInstallPost(rec, httptest.NewRequest("POST", "/updates/remote/install", bytes.NewReader(js)))
	return rec
}

func firmwareNow() (s FirmwareStatus) {
	rec := httptest.NewRecorder()
	handleFirmwareStatusGet(rec, httptest.NewRequest("GET", "/updates/remote/status", nil))
	json.Unmarshal(rec.Body.Bytes(), &s)
	return s
}

func firmwareEnd(t *testing.T) FirmwareStatus {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if s := firmwareNow(); s.State != "running" {
			return s
		}
	}
	t.Fatal("the install does not end")
	return FirmwareStatus{}
}

// The chosen package goes whole to 0x0 of the real port of the chosen device, and the port
// is held by every name while esptool runs, one install at a time.
// Covers: RB-HLR-FWU-100, RB-HLR-FWU-220, RB-HLR-FWU-380
func TestFirmwareInstall(t *testing.T) {
	pkg := firmwarePackage(map[string]string{"README": "x", "../../RB-11-sim.bin": "IMAGE"})
	link, port, wrote := firmwareSetup(t, pkg, "", "sleep 1; echo Hash of data verified.")
	if rec := firmwarePost(link, "sim-1"); rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for end := time.Now().Add(5 * time.Second); firmwareNow().Message != "writing" && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if !serialHeld(link) || !serialHeld(port) || serialHeld("/dev/null") {
		t.Errorf("held: link %v, port %v, another %v", serialHeld(link), serialHeld(port), serialHeld("/dev/null"))
	}
	if rec := firmwarePost(link, "sim-1"); rec.Code != http.StatusConflict {
		t.Errorf("a second install: %d", rec.Code)
	}
	if s := firmwareEnd(t); s.State != "done" || !strings.Contains(s.Log, "verified") || s.Device != link || s.File != "sim-1" {
		t.Errorf("%+v", s)
	}
	if got, _ := os.ReadFile(wrote); string(got) != "--port "+port+" write_flash 0x0\nIMAGE" {
		t.Errorf("esptool got %q", got)
	}
	if serialHeld(link) {
		t.Error("the port is still held")
	}
}

// A refused or failed install says why, without the token, and gives the port back.
// Covers: RB-HLR-FWU-100, RB-HLR-FWU-380
func TestFirmwareInstallFails(t *testing.T) {
	good := firmwarePackage(map[string]string{"a.bin": "IMAGE"})
	for name, c := range map[string]struct {
		pkg               []byte
		sum, file, script string
		change            func()
		want              string
		written           bool
	}{
		"damaged":       {pkg: good, sum: "00", want: "wrong MD5"},
		"not listed":    {pkg: good, file: "other-1", want: "no package"},
		"not a package": {pkg: []byte("no"), want: "package:"},
		"no image":      {pkg: firmwarePackage(map[string]string{"a.txt": "x"}), want: "no .bin"},
		"two images":    {pkg: firmwarePackage(map[string]string{"a.bin": "x", "b.bin": "y"}), want: "more than one"},
		"no esptool":    {pkg: good, change: func() { firmwarePrograms = []string{"esptool-missing"} }, want: "not installed"},
		"esptool fails": {pkg: good, script: "echo No serial data; exit 2", want: "exit status 2", written: true},
		"esptool hangs": {pkg: good, script: "exec sleep 30", change: func() { firmwareTimeout = 300 * time.Millisecond }, want: "no end after", written: true},
		"cloud is gone": {pkg: good, change: func() {
			withOTAConfig(t, map[string]string{"base_url": "http://127.0.0.1:1", "authorization": "SECRET"})
		}, want: "RB-Cloud: "},
	} {
		link, _, wrote := firmwareSetup(t, c.pkg, c.sum, c.script)
		if c.change != nil {
			c.change()
		}
		if c.file == "" {
			c.file = "sim-1"
		}
		if rec := firmwarePost(link, c.file); rec.Code != http.StatusAccepted {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
		s := firmwareEnd(t)
		if s.State != "failed" || !strings.Contains(s.Message, c.want) || strings.Contains(s.Message, "SECRET") {
			t.Errorf("%s: %+v, want %q", name, s, c.want)
		}
		if _, err := os.Stat(wrote); (err == nil) != c.written {
			t.Errorf("%s: esptool started: %v", name, err == nil)
		}
		if serialHeld(link) {
			t.Errorf("%s: the port is still held", name)
		}
	}
	link, _, _ := firmwareSetup(t, good, "", "")
	if rec := firmwarePost(link+"x", "sim-1"); rec.Code != http.StatusNotFound {
		t.Errorf("a device not in the settings: %d", rec.Code)
	}
}

// A port somebody still has open is not written.
// Covers: RB-HLR-FWU-240
func TestFirmwarePortInUse(t *testing.T) {
	link, port, wrote := firmwareSetup(t, firmwarePackage(map[string]string{"a.bin": "IMAGE"}), "", "")
	f, err := os.OpenFile(port, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	firmwarePost(link, "sim-1")
	if s := firmwareEnd(t); s.State != "failed" || !strings.Contains(s.Message, port+" is in use by ") {
		t.Errorf("%+v", s)
	}
	if _, err := os.Stat(wrote); err == nil {
		t.Error("esptool was started")
	}
}
