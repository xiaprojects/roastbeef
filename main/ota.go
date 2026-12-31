/*
	This file is part of RB.

	Copyright (C) 2025 XIAPROJECTS SRL

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.

	This source is part of the project RB:
	01 -> Display with Synthetic vision, Autopilot and ADSB
	02 -> Display with SixPack
	03 -> Display with Autopilot, ADSB, Radio, Flight Computer
	04 -> Display with EMS: Engine monitoring system
	05 -> Display with Stratux BLE Traffic
	06 -> Display with Android 6.25" 7" 8" 10" 10.2"
    07 -> Display with Stratux BLE Traffic composed by RB-05 + RB-03 in the same box
    08 -> Voice Recognition Box with LLM and Natural speaking and Voice Recorder

	Community edition will be free for all builders and personal use as defined by the licensing model
	Dual licensing for commercial agreement is available
	Please join Discord community
*/

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

type OTAStratuxPlugin struct {
	StratuxPlugin
}

var ota = OTAStratuxPlugin{}

func (otaInstance *OTAStratuxPlugin) InitFunc() bool {
	log.Println("Entered OTAStratuxPlugin init() ...")
	otaInstance.Name = "OTA"
	return true
}

func (otaInstance *OTAStratuxPlugin) ShutdownFunc() bool {
	log.Println("Entered OTAStratuxPlugin shutdown() ...")
	return true
}

// UpdateInfo represents the structure of update information from the API
type UpdateInfo struct {
	Version   int    `json:"version"`
	Installed int    `json:"installed"`
	Component string `json:"component"`
	File      string `json:"file"`
	MD5Sum    string `json:"md5sum"`
	Size      int64  `json:"size"`
}

// Config holds the device configuration
type Config struct {
	DeviceID      string `json:"device_id"`
	BaseURL       string `json:"base_url"`
	Authorization string `json:"authorization"`
	Model         string `json:"model"` // the RB product, for the OTA packages: otaDefaultModel if missing
}

// RB-Cloud keeps the packages of each model apart and has no default: the unit must say
// what it is (docs/tech-debt/ota-model-url.md)
const otaDefaultModel = "RB-01"

// What RB-Cloud accepts as a model, case-sensitive
var otaModelPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// What a package of RB-Cloud is named, <component>-<version>-<date>, and its component
var otaNamePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)

var otaMD5Pattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// The settings of rb-cloud.json in the download URL. device_id: rbCloudDeviceIDPattern
var (
	otaBaseURLPattern       = regexp.MustCompile(`^https?://[A-Za-z0-9.-]+(:[0-9]{1,5})?(/[A-Za-z0-9._~/-]*)?$`)
	otaAuthorizationPattern = regexp.MustCompile(`^[A-Za-z0-9._=-]+$`)
)

// Replaced by the tests
var (
	otaConfigPath   = rbCloudConfigPath
	otaUpdateScript = "/opt/stratux/bin/update_script.sh"
	otaLogDir       = "/tmp"
)

// updatesURL is where the packages for this unit's model are, without the query
func (config *Config) updatesURL() string {
	return fmt.Sprintf("%s/updates/%s/%s", config.BaseURL, config.DeviceID, config.Model)
}

func (config *Config) updatesListURL() string {
	return fmt.Sprintf("%s?Authorization=%s", config.updatesURL(), config.Authorization)
}

func (config *Config) updatesDownloadURL(file string) string {
	return fmt.Sprintf("%s/%s/download?Authorization=%s", config.updatesURL(), file, config.Authorization)
}

// 1. FetchAvailableUpdates retrieves available updates from the remote API: the packages of
// this unit, or with a model those of another product, as an RB-11 connected to it
func (otaInstance *OTAStratuxPlugin) FetchAvailableUpdates(model string) ([]UpdateInfo, error) {
	config, err := otaInstance.loadConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}
	if model != "" {
		if !otaModelPattern.MatchString(model) {
			return nil, fmt.Errorf("invalid model %q in the request", model)
		}
		config.Model = model
	}

	resp, err := http.Get(config.updatesListURL())
	if err != nil {
		return nil, fmt.Errorf("failed to fetch updates: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	var updates []UpdateInfo
	if err := json.Unmarshal(body, &updates); err != nil {
		return nil, fmt.Errorf("failed to parse JSON response: %w", err)
	}

	return updates, nil
}

// 2. GetCurrentVersion reads the current installed version for a component
func (otaInstance *OTAStratuxPlugin) GetCurrentVersion(component string) (int, error) {
	if !otaNamePattern.MatchString(component) {
		return -1, fmt.Errorf("invalid component %q", component)
	}
	filePath := fmt.Sprintf("/opt/stratux/%s.version", component)

	data, err := ioutil.ReadFile(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return -1, fmt.Errorf("file not found %s: %w", filePath, err) // Component not installed
		}
		return -1, fmt.Errorf("failed to read %s: %w", filePath, err)
	}

	versionStr := strings.TrimSpace(string(data))
	version, err := strconv.Atoi(versionStr)
	if err != nil {
		return 0, fmt.Errorf("invalid version format in %s: %w", filePath, err)
	}

	return version, nil
}

// loadConfig reads the configuration from rb-cloud.json
func (otaInstance *OTAStratuxPlugin) loadConfig() (*Config, error) {
	configPath := otaConfigPath

	data, err := ioutil.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file %s: %w", configPath, err)
	}

	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse config JSON: %w", err)
	}
	config.Model = strings.TrimSpace(config.Model)
	if config.Model == "" {
		config.Model = otaDefaultModel
	}
	if !otaModelPattern.MatchString(config.Model) {
		return nil, fmt.Errorf("invalid model %q in %s", config.Model, configPath)
	}

	return &config, nil
}

// 3. GetAvailableUpdates fetches remote updates and compares with local versions
func (otaInstance *OTAStratuxPlugin) GetAvailableUpdates() ([]UpdateInfo, error) {
	remoteUpdates, err := otaInstance.FetchAvailableUpdates("")
	if err != nil {
		return nil, err
	}

	var available []UpdateInfo
	for _, update := range remoteUpdates {
		currentVersion, err := otaInstance.GetCurrentVersion(update.Component)
		if err != nil {
			update.Installed = -1
		} else {
			update.Installed = currentVersion
		}
		available = append(available, update)
	}

	return available, nil
}

// checkUpdate refuses a package or a setting with a name that is not one of ours. The value of
// the authorization is not in the error, which goes into the log.
func (config *Config) checkUpdate(update UpdateInfo) error {
	switch {
	case !otaNamePattern.MatchString(update.File):
		return fmt.Errorf("invalid file %q", update.File)
	case !otaNamePattern.MatchString(update.Component):
		return fmt.Errorf("invalid component %q", update.Component)
	case !otaMD5Pattern.MatchString(update.MD5Sum):
		return fmt.Errorf("invalid checksum %q", update.MD5Sum)
	case !rbCloudDeviceIDPattern.MatchString(config.DeviceID):
		return fmt.Errorf("invalid device_id %q in %s", config.DeviceID, otaConfigPath)
	case !otaBaseURLPattern.MatchString(config.BaseURL):
		return fmt.Errorf("invalid base_url %q in %s", config.BaseURL, otaConfigPath)
	case !otaAuthorizationPattern.MatchString(config.Authorization):
		return fmt.Errorf("invalid authorization in %s", otaConfigPath)
	}
	return nil
}

// 4. ApplyUpdate starts the update script in the background. The script stops the daemon and
// goes on: stratux.service has KillMode=process, and the session of its own keeps signals away.
func (otaInstance *OTAStratuxPlugin) ApplyUpdate(update UpdateInfo) error {
	config, err := otaInstance.loadConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}
	if err := config.checkUpdate(update); err != nil {
		return fmt.Errorf("update refused: %w", err)
	}

	logPath := filepath.Join(otaLogDir, "update-"+update.Component+".log")
	logFile, err := os.Create(logPath)
	if err != nil {
		return fmt.Errorf("failed to create the update log: %w", err)
	}
	defer logFile.Close() // the script has its own copy

	cmd := exec.Command(otaUpdateScript, config.updatesDownloadURL(update.File),
		"systemctl stop stratux", "systemctl start stratux", update.MD5Sum)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start the update: %w", err)
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("Update of %s: %s (log: %s)", update.Component, err, logPath)
		}
	}()

	log.Printf("Background update started for %s (log: %s)", update.Component, logPath)
	return nil
}
