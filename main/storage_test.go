package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

const testProcMounts = `/dev/mmcblk0p2 / ext4 rw,noatime 0 0
proc /proc proc rw 0 0
/dev/mmcblk0p1 /boot/firmware vfat rw 0 0
tmpfs /var/log tmpfs rw 0 0
/dev/loop0 /snap/core vfat ro 0 0
/dev/sda1 /media/usb\040stick vfat rw 0 0
/dev/mmcblk0p2 /var/lib/bind ext4 rw 0 0
tmpfs /run tmpfs rw 0 0
`

func TestParseMountsUnescapes(t *testing.T) {
	m := parseMounts(testProcMounts)
	if len(m) != 8 {
		t.Fatalf("got %d mounts", len(m))
	}
	if m[5].Mount != "/media/usb stick" {
		t.Errorf("escaped space: %q", m[5].Mount)
	}
}

func TestMountOfLongestPrefix(t *testing.T) {
	m := parseMounts(testProcMounts)
	cases := map[string]string{
		"/var/log/playback": "/var/log",
		"/var/log":          "/var/log",
		"/var/logs":         "/",
		"/opt/stratux":      "/",
		"/boot/firmware/rb": "/boot/firmware",
	}
	for path, want := range cases {
		if i := mountOf(m, path); i < 0 || m[i].Mount != want {
			t.Errorf("%s: got %d, want %s", path, i, want)
		}
	}
}

func TestStorageDevicesOnePerDevice(t *testing.T) {
	statfs := func(path string) (uint64, uint64, uint64, error) {
		if path == "/run" {
			return 0, 0, 0, errors.New("not wanted")
		}
		return 1000, 400, 550, nil
	}
	got := storageDevices(parseMounts(testProcMounts),
		[]storageHold{{"/var/log", "logs"}, {"/var/log", "flightlogs"}, {"/var/log/playback", "recordings"}, {"/opt/stratux", "other"}}, statfs)
	byDev := map[string]StorageDevice{}
	for _, d := range got {
		byDev[d.Device+" "+d.Mount] = d
	}
	if len(got) != 4 {
		t.Fatalf("want SD root, boot, tmpfs /var/log, USB; got %+v", got)
	}
	if d := byDev["tmpfs /var/log"]; d.Kind != "ram" || len(d.Holds) != 3 || d.Holds[0] != "flightlogs" || d.Holds[1] != "logs" {
		t.Errorf("/var/log: %+v", d)
	}
	if d := byDev["/dev/mmcblk0p2 /"]; d.Kind != "sd" || d.TotalBytes != 1000 || d.FreeBytes != 400 || d.UsedBytes != 550 {
		t.Errorf("root: %+v", d)
	}
	if d := byDev["/dev/sda1 /media/usb stick"]; d.Kind != "usb" {
		t.Errorf("usb: %+v", d)
	}
	if _, ok := byDev["/dev/loop0 /snap/core"]; ok {
		t.Error("loop devices are not storage")
	}
}

func writeFiles(t *testing.T, dir string, names ...string) {
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("12345"), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func listDir(t *testing.T, dir string) []string {
	entries, _ := os.ReadDir(dir)
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func TestCleanRecordingsOnlyWav(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, "radio_1.wav", "radio_2.WAV", "radio_3.mp3", "notes.txt")
	os.Mkdir(filepath.Join(dir, "sub.wav"), 0755)
	if f := scanFolder([]string{dir}, isRecording, ""); f.Files != 2 || f.Bytes != 10 {
		t.Errorf("scan: %+v", f)
	}
	res := cleanFolder([]string{dir}, isRecording, "")
	if res.Deleted != 2 || res.FreedBytes != 10 || len(res.Errors) != 0 {
		t.Errorf("clean: %+v", res)
	}
	if got := listDir(t, dir); len(got) != 3 || got[0] != "notes.txt" || got[1] != "radio_3.mp3" || got[2] != "sub.wav" {
		t.Errorf("left: %v", got)
	}
}

func TestCleanFlightLogsKeepsTheOneInUse(t *testing.T) {
	dir := t.TempDir()
	inUse := "flightlog-20261203101500.0042.sqlite"
	writeFiles(t, dir,
		"flightlog-20261201090000.0001.sqlite", "flightlog-20261201090000.0001.sqlite-wal",
		"flightlog-20261201090000.0001.sqlite-shm", "flightlog-20261202090000.0007.sqlite",
		inUse, inUse+"-wal", inUse+"-shm",
		"stratux.log", "sensors_1.csv")
	if f := scanFolder([]string{dir}, isFlightLog, inUse); f.Files != 4 || f.InUse != inUse {
		t.Errorf("scan: %+v", f)
	}
	res := cleanFolder([]string{dir}, isFlightLog, inUse)
	if res.Deleted != 4 || len(res.Skipped) != 3 {
		t.Errorf("clean: %+v", res)
	}
	want := []string{inUse, inUse + "-shm", inUse + "-wal", "sensors_1.csv", "stratux.log"}
	sort.Strings(want)
	got := listDir(t, dir)
	if len(got) != len(want) {
		t.Fatalf("left: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("left: %v, want %v", got, want)
			break
		}
	}
}

func TestStorageCleanHandler(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, "a.wav")
	h := storageCleanHandler("test", func() []string { return []string{dir} }, isRecording, func() string { return "" })

	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/storage/clean/playback", nil))
	if rec.Code != http.StatusMethodNotAllowed || len(listDir(t, dir)) != 1 {
		t.Fatalf("GET must not delete: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPost, "/storage/clean/playback", nil))
	var res StorageCleanResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Deleted != 1 || res.Status.Devices == nil {
		t.Errorf("POST: %v %s", err, rec.Body.String())
	}
}
