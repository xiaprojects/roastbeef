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

	firmware.go: install an RB-Cloud package on a device connected by USB (the RB-02 family,
	RB-11), with esptool. The user asks for it: a package that matches the device
	(firmwarematch.go), or by hand any package, at their own risk. Whether the aircraft is on
	the ground is not checked. Plan and what is left out: docs/tech-debt/usb-firmware-update.md §12.
*/

package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	firmwareMaxBytes = 16 << 20 // of a package, and of the image in it
	firmwareLogMax   = 4000     // the end of esptool's output kept for the page
)

// Replaced by the tests
var (
	firmwarePrograms     = []string{"esptool", "esptool.py"} // version 5, version 4
	firmwareTimeout      = 5 * time.Minute                   // esptool
	firmwareCloseTimeout = 10 * time.Second                  // the readers of the port to let it go
	firmwareHTTP         = &http.Client{Timeout: 2 * time.Minute}
)

// FirmwareStatus is GET /updates/remote/status: the running install, or the last one.
type FirmwareStatus struct {
	State   string `json:"state"`   // idle, running, done, failed
	Message string `json:"message"` // the step, or why it failed
	Device  string `json:"device"`
	File    string `json:"file"`
	Log     string `json:"log"` // the end of esptool's output
	// Failed before writing: the settings cannot be kept. To go on, ask again with erase
	Erase bool `json:"erase"`
}

// firmwareMu guards firmwareStatus and firmwareHeld. A leaf lock.
var (
	firmwareMu     sync.Mutex
	firmwareStatus = FirmwareStatus{State: "idle"}
	firmwareHeld   string // the real path of the port esptool has, "" = none
)

// realPort is the port behind a name such as /dev/serialout_nmea0.
func realPort(dev string) string {
	if p, err := filepath.EvalSymlinks(dev); err == nil {
		return p
	}
	return dev
}

// serialHeld: the port behind dev, by any of its names, belongs to esptool. Who opens a
// serial port that may be an RB device asks first.
//
// Requirement: RB-HLR-FWU-220
func serialHeld(dev string) bool {
	firmwareMu.Lock()
	held := firmwareHeld
	firmwareMu.Unlock()
	return held != "" && realPort(dev) == held
}

func setSerialHold(port string) {
	firmwareMu.Lock()
	defer firmwareMu.Unlock()
	firmwareHeld = port
}

func setFirmwareStep(step string) {
	firmwareMu.Lock()
	defer firmwareMu.Unlock()
	firmwareStatus.Message = step
}

// portUser is the name of a process that has the port open, "" if none.
func portUser(port string) string {
	fds, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	for _, fd := range fds {
		if target, err := os.Readlink(fd); err == nil && target == port {
			name, _ := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(fd)), "comm"))
			return strings.TrimSpace(string(name))
		}
	}
	return ""
}

// takeSerialPort holds the port and waits until nobody has it open. The caller releases
// the hold, also after an error.
func takeSerialPort(port string) error {
	setSerialHold(port)
	for _, d := range serialDevices(stratuxClock.Time) {
		if realPort(d.Device) == port {
			closeSerial(d.Device) // a serial output; attitudeSerialManager closes its own
		}
	}
	for end := time.Now().Add(firmwareCloseTimeout); ; time.Sleep(200 * time.Millisecond) {
		user := portUser(port)
		if user == "" {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("%s is in use by %s", port, user)
		}
	}
}

// downloadFirmware gets the package of the list and leaves its image at path. No name in
// the package is used as a path.
func downloadFirmware(config *Config, update UpdateInfo, path string) error {
	resp, err := firmwareHTTP.Get(config.updatesDownloadURL(update.File))
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download: RB-Cloud answered %d", resp.StatusCode)
	}
	pkg, err := io.ReadAll(io.LimitReader(resp.Body, firmwareMaxBytes))
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	if sum := md5.Sum(pkg); hex.EncodeToString(sum[:]) != strings.ToLower(update.MD5Sum) {
		return errors.New("the downloaded package is damaged: wrong MD5")
	}
	image, err := firmwareImage(pkg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, image, 0600)
}

// firmwareImage is the one .bin file of a .tgz package.
func firmwareImage(pkg []byte) ([]byte, error) {
	gz, err := gzip.NewReader(strings.NewReader(string(pkg)))
	if err != nil {
		return nil, fmt.Errorf("package: %w", err)
	}
	var image []byte
	for files := tar.NewReader(gz); ; {
		h, err := files.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("package: %w", err)
		}
		if h.Typeflag != tar.TypeReg || !strings.HasSuffix(h.Name, ".bin") {
			continue
		}
		if image != nil {
			return nil, errors.New("package: more than one .bin file")
		}
		if h.Size <= 0 || h.Size > firmwareMaxBytes {
			return nil, fmt.Errorf("package: %d bytes is not the size of a firmware", h.Size)
		}
		if image, err = io.ReadAll(files); err != nil {
			return nil, fmt.Errorf("package: %w", err)
		}
	}
	if image == nil {
		return nil, errors.New("package: no .bin file")
	}
	return image, nil
}

// runEsptool runs one command of esptool on the port. The command names are those of version
// 4, which version 5 still takes.
func runEsptool(port string, args ...string) (string, error) {
	program := ""
	for _, name := range firmwarePrograms {
		if p, err := exec.LookPath(name); err == nil {
			program = p
			break
		}
	}
	if program == "" {
		return "", errors.New("esptool is not installed on this RB-01")
	}
	ctx, cancel := context.WithTimeout(context.Background(), firmwareTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, append([]string{"--port", port}, args...)...)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		err = errors.New("no end after " + firmwareTimeout.String())
	}
	if err != nil {
		err = fmt.Errorf("esptool: %w", err)
	}
	return string(out), err
}

// installFirmware does the whole install and returns esptool's output. erase: the settings of
// the device may be lost (writeFirmware).
//
// Requirement: RB-HLR-FWU-100, RB-HLR-FWU-220
func installFirmware(model, file, device string, erase bool) (string, error) {
	updates, err := ota.FetchAvailableUpdates(model)
	if err != nil {
		return "", err
	}
	config, err := ota.loadConfig()
	if err != nil {
		return "", err
	}
	config.Model = model // valid: FetchAvailableUpdates took it
	for _, update := range updates {
		if update.File != file {
			continue
		}
		dir, err := os.MkdirTemp("", "rb-firmware-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(dir)
		image := filepath.Join(dir, "image.bin")
		setFirmwareStep("downloading")
		if err := downloadFirmware(config, update, image); err != nil {
			return "", err
		}
		setFirmwareStep("stopping the serial port")
		port := realPort(device)
		defer setSerialHold("")
		if err := takeSerialPort(port); err != nil {
			return "", err
		}
		return writeFirmware(port, image, erase)
	}
	return "", errors.New("RB-Cloud has no package " + file)
}

// firmwareError is err for the page and the log: a failed request names its URL, which
// has the token of the unit in it.
func firmwareError(err error) string {
	var u *url.Error
	if errors.As(err, &u) {
		return "RB-Cloud: " + u.Err.Error()
	}
	return err.Error()
}

// handleFirmwareInstallPost is POST /updates/remote/install {model, file, device, manual, erase}:
// file from GET /updates/remote, device from GET /devices. Without manual the package must match what
// the device says now: another one may have been connected since the page was read.
// Without erase the settings of the device are kept, or nothing is written.
// 202 started, 409 one is running or no match.
//
// Requirement: RB-HLR-FWU-300, RB-HLR-FWU-600
func handleFirmwareInstallPost(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Model, File, Device string
		Manual, Erase       bool
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model == "" || req.File == "" {
		http.Error(w, "model, file and device are needed", http.StatusBadRequest)
		return
	}
	known, matches := false, false
	for _, d := range serialDevices(stratuxClock.Time) {
		if d.Device == req.Device {
			known, matches = true, firmwareMatches(d, req.Model, req.File)
		}
	}
	if !known {
		http.Error(w, "the device is not in the settings", http.StatusNotFound)
		return
	}
	if !matches && !req.Manual {
		http.Error(w, "the package does not match the device", http.StatusConflict)
		return
	}
	firmwareMu.Lock()
	if firmwareStatus.State == "running" {
		firmwareMu.Unlock()
		http.Error(w, "an install is running", http.StatusConflict)
		return
	}
	firmwareStatus = FirmwareStatus{State: "running", Message: "starting", Device: req.Device, File: req.File}
	firmwareMu.Unlock()
	log.Printf("Firmware: installing %s %q on %s, match %v, manual %v, erase %v\n", req.Model, req.File, req.Device, matches, req.Manual, req.Erase)
	go func() {
		out, err := installFirmware(req.Model, req.File, req.Device, req.Erase)
		if len(out) > firmwareLogMax {
			out = out[len(out)-firmwareLogMax:]
		}
		state, message := "done", "written and verified"
		if err != nil {
			state, message = "failed", firmwareError(err)
		}
		log.Printf("Firmware: %q on %s %s: %s\n%s\n", req.File, req.Device, state, message, out)
		firmwareMu.Lock()
		defer firmwareMu.Unlock()
		firmwareStatus.State, firmwareStatus.Message, firmwareStatus.Log = state, message, out
		firmwareStatus.Erase = errors.Is(err, errFirmwareSettings)
	}()
	w.WriteHeader(http.StatusAccepted)
}

// handleFirmwareStatusGet is GET /updates/remote/status.
func handleFirmwareStatusGet(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	firmwareMu.Lock()
	js, _ := json.Marshal(firmwareStatus)
	firmwareMu.Unlock()
	w.Write(js)
}
