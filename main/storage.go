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

	storage.go: the Storage page of the RB-01 settings addon.

	GET /storage/status answers, for each storage device, its size and free
	space, and what the two folders the page can clean hold:
	  - every mounted block device (/dev/..., the SD card, a USB stick, an
	    NVMe), once even when it is mounted more than once;
	  - the file system holding /var/log, the radio recordings and the flight
	    logs, whatever it is (a tmpfs when logs are kept in RAM);
	  - the radio recordings: *.wav in /var/log/playback (and in the web
	    playback folder that /playback lists, when that is somewhere else);
	  - the flight logs: *.sqlite in ReplayLogPath (/var/log), as /flightlogs
	    lists them, with their -wal, -shm and -journal side files and the
	    .noupload marker of cloudflights.go.
	Free is what an ordinary user may still write (statfs f_bavail); used
	counts the blocks reserved for root too, so used + free can be less than
	the total.

	POST /storage/clean/playback deletes the radio recordings.
	POST /storage/clean/flightlogs deletes the flight logs, except the one
	being written (datalog.go) and its side files.
	Both answer {"deleted": n, "freedBytes": b, "skipped": [...], "errors":
	[...], "status": <the GET's answer, after the clean>}.

	Test with:
	curl "http://localhost/storage/status"
	curl -X POST "http://localhost/storage/clean/playback"
	curl -X POST "http://localhost/storage/clean/flightlogs"
*/

package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

const storagePlaybackDir = "/var/log/playback"
const storageLogDir = "/var/log"

// StorageDevice is one file system of GET /storage/status.
type StorageDevice struct {
	Device     string   `json:"device"`
	Mount      string   `json:"mount"`
	FsType     string   `json:"fsType"`
	Kind       string   `json:"kind"` // sd, usb, nvme, disk, ram, other
	TotalBytes uint64   `json:"totalBytes"`
	FreeBytes  uint64   `json:"freeBytes"`
	UsedBytes  uint64   `json:"usedBytes"`
	Holds      []string `json:"holds"` // "logs", "recordings", "flightlogs"
}

// StorageFolder is what one cleanable folder holds.
type StorageFolder struct {
	Paths []string `json:"paths"`
	Files int      `json:"files"`
	Bytes int64    `json:"bytes"`
	InUse string   `json:"inUse,omitempty"` // the flight log being written
}

// StorageStatus is the answer of GET /storage/status.
type StorageStatus struct {
	Devices    []StorageDevice `json:"devices"`
	Recordings StorageFolder   `json:"recordings"`
	FlightLogs StorageFolder   `json:"flightLogs"`
}

// StorageCleanResult is the answer of POST /storage/clean/...
type StorageCleanResult struct {
	Deleted    int           `json:"deleted"`
	FreedBytes int64         `json:"freedBytes"`
	Skipped    []string      `json:"skipped"`
	Errors     []string      `json:"errors"`
	Status     StorageStatus `json:"status"`
}

type storageMount struct {
	Device string
	Mount  string
	FsType string
}

// unescapeMountField undoes the octal escapes of /proc/mounts (\040 is a space).
func unescapeMountField(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// parseMounts reads /proc/mounts.
func parseMounts(data string) []storageMount {
	var mounts []storageMount
	for _, line := range strings.Split(data, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		mounts = append(mounts, storageMount{Device: unescapeMountField(f[0]), Mount: unescapeMountField(f[1]), FsType: f[2]})
	}
	return mounts
}

// mountOf is the mount point holding path: the longest mount that prefixes it.
func mountOf(mounts []storageMount, path string) int {
	best := -1
	for i, m := range mounts {
		if path != m.Mount && !strings.HasPrefix(path, strings.TrimSuffix(m.Mount, "/")+"/") {
			continue
		}
		// a later mount over the same point hides the earlier one
		if best < 0 || len(m.Mount) >= len(mounts[best].Mount) {
			best = i
		}
	}
	return best
}

func storageDeviceKind(device, fsType string) string {
	switch {
	case fsType == "tmpfs" || fsType == "ramfs" || strings.HasPrefix(device, "/dev/zram"):
		return "ram"
	case strings.HasPrefix(device, "/dev/mmcblk"):
		return "sd"
	case strings.HasPrefix(device, "/dev/nvme"):
		return "nvme"
	case strings.HasPrefix(device, "/dev/sd"):
		return "usb"
	case strings.HasPrefix(device, "/dev/"):
		return "disk"
	}
	return "other"
}

type statfsFunc func(path string) (total, free, used uint64, err error)

func statfsBytes(path string) (total, free, used uint64, err error) {
	var st syscall.Statfs_t
	if err = syscall.Statfs(path, &st); err != nil {
		return
	}
	bs := uint64(st.Bsize)
	return st.Blocks * bs, st.Bavail * bs, (st.Blocks - st.Bfree) * bs, nil
}

// resolvePath follows symlinks where it can, so a linked folder counts where it is.
func resolvePath(path string) string {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		return p
	}
	return filepath.Clean(path)
}

// storageHold: a folder the page reports, and what it holds.
type storageHold struct {
	Path string
	What string
}

// storageDevices lists the block devices, plus the file systems holding the
// folders in holds, one entry per device.
func storageDevices(mounts []storageMount, holds []storageHold, statfs statfsFunc) []StorageDevice {
	wanted := map[int][]string{}
	for _, h := range holds {
		if i := mountOf(mounts, resolvePath(h.Path)); i >= 0 {
			wanted[i] = append(wanted[i], h.What)
		}
	}
	devices := []StorageDevice{}
	seen := map[string]int{} // device -> index in devices
	for i, m := range mounts {
		what, isWanted := wanted[i]
		if !isWanted && (!strings.HasPrefix(m.Device, "/dev/") || strings.HasPrefix(m.Device, "/dev/loop")) {
			continue
		}
		// a block device mounted twice (a bind mount) is one device; RAM file
		// systems all say "tmpfs" and are different ones
		key := m.Device
		if !strings.HasPrefix(m.Device, "/dev/") {
			key = m.Device + " " + m.Mount
		}
		if j, ok := seen[key]; ok {
			devices[j].Holds = append(devices[j].Holds, what...)
			continue
		}
		total, free, used, err := statfs(m.Mount)
		if err != nil || total == 0 {
			continue
		}
		seen[key] = len(devices)
		devices = append(devices, StorageDevice{Device: m.Device, Mount: m.Mount, FsType: m.FsType,
			Kind: storageDeviceKind(m.Device, m.FsType), TotalBytes: total, FreeBytes: free, UsedBytes: used,
			Holds: append([]string{}, what...)})
	}
	for i := range devices {
		sort.Strings(devices[i].Holds)
	}
	return devices
}

// The folders the radio recordings may be in, each once.
func storagePlaybackDirs() []string {
	dirs := []string{}
	seen := map[string]bool{}
	for _, d := range []string{storagePlaybackDir, STRATUX_WWW_DIR + "playback"} {
		r := resolvePath(d)
		if seen[r] {
			continue
		}
		if fi, err := os.Stat(r); err != nil || !fi.IsDir() {
			continue
		}
		seen[r] = true
		dirs = append(dirs, r)
	}
	return dirs
}

func isRecording(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".wav")
}

// isFlightLog: a flight log as /flightlogs lists it, or one of its side files.
func isFlightLog(name string) bool {
	for _, side := range []string{"", "-wal", "-shm", "-journal", flightLogNoUploadSuffix} {
		if strings.HasSuffix(name, ".sqlite"+side) {
			return true
		}
	}
	return false
}

// flightLogInUse is the file name of the flight log being written, or "".
func flightLogInUse() string {
	if !dataLogStarted.Load() || dataLogFilef == "" {
		return ""
	}
	return filepath.Base(dataLogFilef)
}

// keep: a file of the flight log in use (the log or a side file of it).
func keepFile(name, inUse string) bool {
	return inUse != "" && strings.HasPrefix(name, inUse)
}

func scanFolder(dirs []string, match func(string) bool, inUse string) StorageFolder {
	f := StorageFolder{Paths: dirs, InUse: inUse}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || !match(e.Name()) || keepFile(e.Name(), inUse) {
				continue
			}
			if info, err := e.Info(); err == nil {
				f.Files++
				f.Bytes += info.Size()
			}
		}
	}
	return f
}

// cleanFolder deletes the regular files of dirs that match, except those of inUse.
func cleanFolder(dirs []string, match func(string) bool, inUse string) StorageCleanResult {
	res := StorageCleanResult{Skipped: []string{}, Errors: []string{}}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if !os.IsNotExist(err) {
				res.Errors = append(res.Errors, err.Error())
			}
			continue
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || !match(e.Name()) {
				continue
			}
			if keepFile(e.Name(), inUse) {
				res.Skipped = append(res.Skipped, e.Name())
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				res.Errors = append(res.Errors, err.Error())
				continue
			}
			res.Deleted++
			res.FreedBytes += info.Size()
		}
	}
	return res
}

func storageFlightLogDirs() []string {
	return []string{resolvePath(globalSettings.ReplayLogPath)}
}

func readStorageStatus() StorageStatus {
	data, _ := os.ReadFile("/proc/mounts")
	holds := []storageHold{{storageLogDir, "logs"}, {globalSettings.ReplayLogPath, "flightlogs"}}
	playbackDirs := storagePlaybackDirs()
	for _, d := range playbackDirs {
		holds = append(holds, storageHold{d, "recordings"})
	}
	return StorageStatus{
		Devices:    storageDevices(parseMounts(string(data)), holds, statfsBytes),
		Recordings: scanFolder(playbackDirs, isRecording, ""),
		FlightLogs: scanFolder(storageFlightLogDirs(), isFlightLog, flightLogInUse()),
	}
}

func handleStorageStatusGet(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	js, _ := json.Marshal(readStorageStatus())
	w.Write(js)
}

func storageCleanHandler(what string, dirs func() []string, match func(string) bool, inUse func() string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setNoCache(w)
		setJSONHeaders(w)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			w.Write([]byte(`{"error":"POST only"}`))
			return
		}
		res := cleanFolder(dirs(), match, inUse())
		logInf("storage: deleted %d %s (%d bytes), %d kept, %d errors\n", res.Deleted, what, res.FreedBytes, len(res.Skipped), len(res.Errors))
		res.Status = readStorageStatus()
		js, _ := json.Marshal(res)
		w.Write(js)
	}
}

var handleStorageCleanPlayback = storageCleanHandler("recordings", storagePlaybackDirs, isRecording,
	func() string { return "" })

var handleStorageCleanFlightLogs = storageCleanHandler("flight logs", storageFlightLogDirs, isFlightLog,
	flightLogInUse)
