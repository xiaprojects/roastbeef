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

	cloud.go: GET /cloud/status and POST /cloud/config, the RB-Cloud page of
	the RB-01 settings addon.

	It reads /boot/firmware/rb/rb-cloud.json (the file the OTA page and the
	rb-cloud-upload service use), decodes the device token without checking its
	signature (only the server can), and asks RB-Cloud for the device's flight
	list with the same call the uploader makes:
	  GET {base_url}/list_files.php?deviceId=…&Authorization=…
	A 200 with a JSON array means the URL, device id and token all work.

	The token is never sent back whole: only its first and last characters.

	POST /cloud/config {"device_id": "X-ABCD", "authorization": "eyJ…"} writes
	the aircraft and its device token into rb-cloud.json, keeping every other
	key. An empty authorization keeps the token already there. base_url is
	set to RB-Cloud only when the file has none (or the template's). A token
	that cannot work for this aircraft (another aircraft's, a website login,
	expired) is refused with 400 {"error": "..."}. The answer is the GET's.
	The uploader reads the file at every loop: no restart is needed.

	Test with:
	curl "http://localhost/cloud/status"
	curl -X POST -d '{"device_id":"X-ABCD","authorization":"DEMO"}' "http://localhost/cloud/config"
*/

package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const rbCloudConfigPath = "/boot/firmware/rb/rb-cloud.json"

// The uploader service of ../rb-cloud-upload (rb_cloud_sync.service)
const rbCloudUploadService = "rb_cloud_sync"

const rbCloudCheckTimeout = 10 * time.Second

// Written when rb-cloud.json has no server yet
const rbCloudDefaultBaseURL = "https://app.rbavionics.com/api"

// What RB-Cloud accepts as a deviceId: the aircraft registration or a name
var rbCloudDeviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// A JWT: three base64url parts
var rbCloudTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+={0,2}\.[A-Za-z0-9_-]+={0,2}\.[A-Za-z0-9_-]*={0,2}$`)

const rbCloudTokenMaxLength = 4096

// The values the rb-cloud-upload template ships with: a file still holding
// them was never filled in.
var rbCloudPlaceholders = map[string]bool{
	"YOUR_DEVICE_ID":           true,
	"https://example.com/api":  true,
	"YOUR_AUTHORIZATION_TOKEN": true,
}

type CloudToken struct {
	Masked   string   `json:"masked"`             // first and last characters only
	Demo     bool     `json:"demo"`               // the public DEMO login
	Valid    bool     `json:"valid"`              // decodes as a JWT (signature not checked)
	Audience []string `json:"audience,omitempty"` // device ids the token grants
	Expires  int64    `json:"expires,omitempty"`  // unix seconds, 0 if none
	Expired  bool     `json:"expired"`
	Issued   int64    `json:"issued,omitempty"`
	Role     string   `json:"role,omitempty"`
	Type     string   `json:"type,omitempty"` // "web" for a website token, refused by upload
	// The device id is not in Audience: the server will refuse it
	AudienceMismatch bool `json:"audienceMismatch"`
}

type CloudStatus struct {
	ConfigPath   string      `json:"configPath"`
	ConfigFound  bool        `json:"configFound"`
	ConfigError  string      `json:"configError"`
	ConfigTime   int64       `json:"configTime,omitempty"` // file modification, unix seconds
	DeviceID     string      `json:"deviceId"`
	BaseURL      string      `json:"baseUrl"`
	Placeholders []string    `json:"placeholders"` // keys still holding the template value
	Token        *CloudToken `json:"token"`
	// The connection check
	Checked      bool   `json:"checked"`
	Connected    bool   `json:"connected"`
	HTTPStatus   int    `json:"httpStatus"`
	Error        string `json:"error"`
	LatencyMs    int64  `json:"latencyMs"`
	CheckedAt    int64  `json:"checkedAt"`    // unix seconds
	FlightsCount int    `json:"flightsCount"` // flight logs on RB-Cloud, deleted ones excluded
	LastFlight   string `json:"lastFlight"`   // newest file name on RB-Cloud
	LastModified string `json:"lastModified"` // its server time, no zone
	// systemctl is-active rb_cloud_sync: active, inactive, failed, unknown...
	UploaderService string `json:"uploaderService"`
}

func maskSecret(s string) string {
	if len(s) <= 12 {
		return strings.Repeat("•", len(s))
	}
	return s[:4] + "…" + s[len(s)-4:]
}

// decodeCloudToken reads the claims of an HS256 JWT. The signature is the
// server's to check: this only tells the pilot what the token says.
func decodeCloudToken(token string, deviceID string, now time.Time) *CloudToken {
	t := &CloudToken{Masked: maskSecret(token)}
	if token == "DEMO" {
		t.Demo = true
		return t
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return t
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return t
	}
	var claims map[string]interface{}
	if json.Unmarshal(payload, &claims) != nil {
		return t
	}
	t.Valid = true
	switch aud := claims["aud"].(type) {
	case string:
		t.Audience = []string{aud}
	case []interface{}:
		for _, a := range aud {
			if s, ok := a.(string); ok {
				t.Audience = append(t.Audience, s)
			}
		}
	}
	if exp, ok := claims["exp"].(float64); ok {
		t.Expires = int64(exp)
		t.Expired = now.Unix() >= t.Expires
	}
	if iat, ok := claims["iat"].(float64); ok {
		t.Issued = int64(iat)
	}
	if role, ok := claims["role"].(string); ok {
		t.Role = role
	}
	if typ, ok := claims["typ"].(string); ok {
		t.Type = typ
	}
	if deviceID != "" && len(t.Audience) > 0 {
		t.AudienceMismatch = true
		for _, a := range t.Audience {
			if a == deviceID {
				t.AudienceMismatch = false
			}
		}
	}
	return t
}

// cloudErrorMessage turns an RB-Cloud error body into one line.
func cloudErrorMessage(status int, body []byte) string {
	var e struct {
		Error   interface{} `json:"error"`
		Message string      `json:"message"`
	}
	text := strings.TrimSpace(string(body))
	if json.Unmarshal(body, &e) == nil && e.Error != nil {
		text = fmt.Sprint(e.Error)
		if e.Message != "" {
			text += ": " + e.Message
		}
	}
	if len(text) > 200 {
		text = text[:200] + "…"
	}
	if text == "" {
		return fmt.Sprintf("HTTP %d", status)
	}
	return fmt.Sprintf("HTTP %d: %s", status, text)
}

// checkCloudStatus reads the config at path and, when it is complete, asks
// RB-Cloud for the flight list.
func checkCloudStatus(path string, client *http.Client, now time.Time) CloudStatus {
	st := CloudStatus{ConfigPath: path, Placeholders: []string{}}

	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			st.ConfigError = "not found"
		} else {
			st.ConfigError = err.Error()
		}
		return st
	}
	st.ConfigFound = true
	st.ConfigTime = info.ModTime().Unix()
	data, err := os.ReadFile(path)
	if err != nil {
		st.ConfigError = err.Error()
		return st
	}
	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		st.ConfigError = "not valid JSON: " + err.Error()
		return st
	}
	config.DeviceID = strings.TrimSpace(config.DeviceID)
	config.BaseURL = strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	config.Authorization = strings.TrimSpace(config.Authorization)
	st.DeviceID = config.DeviceID
	st.BaseURL = config.BaseURL
	for key, value := range map[string]string{
		"device_id": config.DeviceID, "base_url": config.BaseURL, "authorization": config.Authorization,
	} {
		if rbCloudPlaceholders[value] {
			st.Placeholders = append(st.Placeholders, key)
		}
	}
	if config.Authorization != "" {
		st.Token = decodeCloudToken(config.Authorization, config.DeviceID, now)
	}

	var missing []string
	if config.DeviceID == "" {
		missing = append(missing, "device_id")
	}
	if config.BaseURL == "" {
		missing = append(missing, "base_url")
	}
	if config.Authorization == "" {
		missing = append(missing, "authorization")
	}
	if len(missing) > 0 {
		st.ConfigError = "missing " + strings.Join(missing, ", ")
		return st
	}
	if len(st.Placeholders) > 0 {
		st.ConfigError = "still the template: " + strings.Join(st.Placeholders, ", ")
		return st
	}

	// Same call as rb_cloud_sync.py: the direct script works without mod_rewrite
	q := url.Values{}
	q.Set("deviceId", config.DeviceID)
	q.Set("Authorization", config.Authorization)
	checkURL := config.BaseURL + "/list_files.php?" + q.Encode()

	st.Checked = true
	st.CheckedAt = now.Unix()
	start := time.Now()
	resp, err := client.Get(checkURL)
	st.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		// The error repeats the URL, token included: keep only the cause
		msg := err.Error()
		if ue, ok := err.(*url.Error); ok {
			msg = ue.Err.Error()
		}
		st.Error = strings.ReplaceAll(msg, config.Authorization, st.Token.Masked)
		return st
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	st.HTTPStatus = resp.StatusCode
	if resp.StatusCode != http.StatusOK {
		st.Error = cloudErrorMessage(resp.StatusCode, body)
		return st
	}
	var files []struct {
		Name     string `json:"name"`
		Path     string `json:"path"`
		Modified string `json:"modified"`
		Deleted  bool   `json:"deleted"`
	}
	if err := json.Unmarshal(body, &files); err != nil {
		st.Error = "unexpected answer (not a flight list)"
		return st
	}
	st.Connected = true
	for _, f := range files {
		if f.Deleted {
			continue
		}
		st.FlightsCount++
		name := f.Path
		if name == "" {
			name = f.Name
		}
		// "Y-m-d\TH:i:s" sorts as text
		if f.Modified > st.LastModified {
			st.LastModified = f.Modified
			st.LastFlight = name
		}
	}
	return st
}

func cloudUploaderServiceState() string {
	// is-active exits non-zero for every state but active, still printing it
	out, _ := exec.Command("systemctl", "is-active", rbCloudUploadService).Output()
	if state := strings.TrimSpace(string(out)); state != "" {
		return state
	}
	return "unknown"
}

func handleCloudStatusGet(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	client := &http.Client{Timeout: rbCloudCheckTimeout}
	st := checkCloudStatus(rbCloudConfigPath, client, time.Now())
	st.UploaderService = cloudUploaderServiceState()
	js, _ := json.Marshal(&st)
	w.Write(js)
}

// CloudConfigUpdate is the body of POST /cloud/config.
type CloudConfigUpdate struct {
	DeviceID      string `json:"device_id"`
	Authorization string `json:"authorization"` // empty: keep the current token
}

// saveCloudConfig checks the update and writes it into the config at path,
// keeping the keys it does not know.
func saveCloudConfig(path string, upd CloudConfigUpdate, now time.Time) error {
	deviceID := strings.TrimSpace(upd.DeviceID)
	if deviceID == "" {
		return fmt.Errorf("the aircraft name is required")
	}
	if !rbCloudDeviceIDPattern.MatchString(deviceID) || rbCloudPlaceholders[deviceID] {
		return fmt.Errorf("aircraft name: letters, digits, '-', '_' and '.' only, up to 64")
	}
	// A pasted token can wrap over lines or carry spaces from an e-mail
	token := strings.Join(strings.Fields(upd.Authorization), "")

	doc := map[string]interface{}{}
	if data, err := os.ReadFile(path); err == nil {
		// A broken file is replaced: its values could not be used anyway
		if json.Unmarshal(data, &doc) != nil || doc == nil {
			doc = map[string]interface{}{}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	current := func(key string) string {
		v, _ := doc[key].(string)
		v = strings.TrimSpace(v)
		if rbCloudPlaceholders[v] {
			return ""
		}
		return v
	}

	if token == "" {
		token = current("authorization")
		if token == "" {
			return fmt.Errorf("the token is required: paste the device token of this aircraft")
		}
	} else if len(token) > rbCloudTokenMaxLength || (token != "DEMO" && !rbCloudTokenPattern.MatchString(token)) {
		return fmt.Errorf("not an RB-Cloud token: paste the whole device token, it starts with eyJ")
	}
	t := decodeCloudToken(token, deviceID, now)
	if token != "DEMO" && !t.Valid {
		return fmt.Errorf("not an RB-Cloud token: it cannot be read, paste it again")
	}
	if t.Type == "web" {
		return fmt.Errorf("this is a website login token, not the aircraft's device token")
	}
	if t.AudienceMismatch {
		return fmt.Errorf("this token is for %s, not %s", strings.Join(t.Audience, ", "), deviceID)
	}
	if t.Expired {
		return fmt.Errorf("this token expired on %s: ask RB-Avionics for a new one",
			time.Unix(t.Expires, 0).UTC().Format("2006-01-02"))
	}

	doc["device_id"] = deviceID
	doc["authorization"] = token
	if current("base_url") == "" {
		doc["base_url"] = rbCloudDefaultBaseURL
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}

// writeFileMutex: one writer at a time, two would share the sibling file.
var writeFileMutex sync.Mutex

// writeFileAtomic writes a sibling file and renames it over path, so a power
// loss leaves the old file or the new one, never half of it. A link stays a link:
// the file it names is replaced.
func writeFileAtomic(path string, data []byte) error {
	writeFileMutex.Lock()
	defer writeFileMutex.Unlock()
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	// The rename itself reaches the card with the directory
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		dir.Sync()
		dir.Close()
	}
	return nil
}

func handleCloudConfigPost(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var upd CloudConfigUpdate
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err == nil {
		err = json.Unmarshal(body, &upd)
	}
	if err == nil {
		err = saveCloudConfig(rbCloudConfigPath, upd, time.Now())
	}
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		js, _ := json.Marshal(map[string]string{"error": err.Error()})
		w.Write(js)
		return
	}
	handleCloudStatusGet(w, r)
}
