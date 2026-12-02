/*
	cloud_test.go: GET /cloud/status (cloud.go) against a fake RB-Cloud.
*/

package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var cloudNow = time.Date(2026, time.December, 2, 12, 0, 0, 0, time.UTC)

func cloudJWT(claims map[string]interface{}) string {
	enc := base64.RawURLEncoding
	payload, _ := json.Marshal(claims)
	return enc.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." +
		enc.EncodeToString(payload) + "." + enc.EncodeToString([]byte("signature-not-checked"))
}

func writeCloudConfig(t *testing.T, body string) string {
	path := filepath.Join(t.TempDir(), "rb-cloud.json")
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func cloudConfigJSON(deviceID, baseURL, token string) string {
	js, _ := json.Marshal(map[string]string{"device_id": deviceID, "base_url": baseURL, "authorization": token})
	return string(js)
}

// A missing file is reported, and nothing is asked to the server.
func TestCloudStatusMissingConfig(t *testing.T) {
	st := checkCloudStatus(filepath.Join(t.TempDir(), "rb-cloud.json"), http.DefaultClient, cloudNow)
	if st.ConfigFound || st.ConfigError != "not found" || st.Checked {
		t.Fatalf("got %+v", st)
	}
}

// The rb-cloud-upload template is not a configuration.
func TestCloudStatusTemplate(t *testing.T) {
	path := writeCloudConfig(t, cloudConfigJSON("YOUR_DEVICE_ID", "https://example.com/api", "YOUR_AUTHORIZATION_TOKEN"))
	st := checkCloudStatus(path, http.DefaultClient, cloudNow)
	if !st.ConfigFound || st.Checked || len(st.Placeholders) != 3 ||
		!strings.HasPrefix(st.ConfigError, "still the template") {
		t.Fatalf("got %+v", st)
	}
}

func TestCloudStatusBadJSON(t *testing.T) {
	st := checkCloudStatus(writeCloudConfig(t, "{"), http.DefaultClient, cloudNow)
	if !strings.HasPrefix(st.ConfigError, "not valid JSON") || st.Checked {
		t.Fatalf("got %+v", st)
	}
}

// A working setup: the uploader's call, flights counted without the deleted
// ones, the newest named; the token comes back masked with its claims.
func TestCloudStatusConnected(t *testing.T) {
	token := cloudJWT(map[string]interface{}{"aud": []string{"I-TEST"}, "exp": cloudNow.Add(24 * time.Hour).Unix(), "role": "device"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/list_files.php" || r.URL.Query().Get("deviceId") != "I-TEST" ||
			r.URL.Query().Get("Authorization") != token {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		w.Write([]byte(`[
			{"path":"flightlog-1.sqlite","size":1,"modified":"2026-11-20T10:00:00","deleted":false},
			{"path":"flightlog-2.sqlite","size":1,"modified":"2026-11-29T10:00:00","deleted":false},
			{"path":"flightlog-3.sqlite","size":1,"modified":"2026-12-01T10:00:00","deleted":true}]`))
	}))
	defer srv.Close()

	st := checkCloudStatus(writeCloudConfig(t, cloudConfigJSON("I-TEST", srv.URL+"/api/", token)), srv.Client(), cloudNow)
	if !st.Checked || !st.Connected || st.HTTPStatus != 200 || st.Error != "" {
		t.Fatalf("got %+v", st)
	}
	if st.FlightsCount != 2 || st.LastFlight != "flightlog-2.sqlite" {
		t.Fatalf("flights %d last %q", st.FlightsCount, st.LastFlight)
	}
	if st.Token == nil || !st.Token.Valid || st.Token.Expired || st.Token.AudienceMismatch || st.Token.Role != "device" {
		t.Fatalf("token %+v", st.Token)
	}
	js, _ := json.Marshal(st)
	if strings.Contains(string(js), token) {
		t.Fatal("the status carries the whole token")
	}
}

// A refused token: the server's reason is shown, and the decoded claims say
// why before asking (expired, another device).
func TestCloudStatusRefused(t *testing.T) {
	token := cloudJWT(map[string]interface{}{"aud": "I-OTHER", "exp": cloudNow.Add(-time.Hour).Unix()})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"Invalid or expired token","message":"Token expired"}`))
	}))
	defer srv.Close()

	st := checkCloudStatus(writeCloudConfig(t, cloudConfigJSON("I-TEST", srv.URL, token)), srv.Client(), cloudNow)
	if st.Connected || st.HTTPStatus != 401 || st.Error != "HTTP 401: Invalid or expired token: Token expired" {
		t.Fatalf("got %+v", st)
	}
	if !st.Token.Expired || !st.Token.AudienceMismatch {
		t.Fatalf("token %+v", st.Token)
	}
}

// No network: the cause is kept, the token is not.
func TestCloudStatusUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close()
	token := cloudJWT(map[string]interface{}{"aud": "I-TEST"})
	st := checkCloudStatus(writeCloudConfig(t, cloudConfigJSON("I-TEST", base, token)), &http.Client{Timeout: time.Second}, cloudNow)
	if st.Connected || st.Error == "" || strings.Contains(st.Error, token) {
		t.Fatalf("got %+v", st)
	}
}

func TestCloudStatusDemoToken(t *testing.T) {
	tok := decodeCloudToken("DEMO", "DEMO", cloudNow)
	if !tok.Demo || tok.Valid {
		t.Fatalf("got %+v", tok)
	}
}

func readCloudConfig(t *testing.T, path string) map[string]interface{} {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]interface{}{}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// The template becomes a working file: aircraft, token and the RB-Cloud server.
func TestCloudConfigSaveOverTemplate(t *testing.T) {
	path := writeCloudConfig(t, cloudConfigJSON("YOUR_DEVICE_ID", "https://example.com/api", "YOUR_AUTHORIZATION_TOKEN"))
	token := cloudJWT(map[string]interface{}{"aud": []string{"I-TEST"}, "typ": "device", "exp": cloudNow.Unix() + 86400})
	// Pasted from an e-mail: wrapped and padded
	pasted := "  " + token[:20] + "\n" + token[20:] + " \n"
	if err := saveCloudConfig(path, CloudConfigUpdate{DeviceID: " I-TEST ", Authorization: pasted}, cloudNow); err != nil {
		t.Fatal(err)
	}
	doc := readCloudConfig(t, path)
	if doc["device_id"] != "I-TEST" || doc["authorization"] != token || doc["base_url"] != rbCloudDefaultBaseURL {
		t.Fatalf("got %v", doc)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("the temporary file is left behind")
	}
}

// A missing file and folder are created.
func TestCloudConfigSaveCreates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rb", "rb-cloud.json")
	if err := saveCloudConfig(path, CloudConfigUpdate{DeviceID: "I-TEST", Authorization: "DEMO"}, cloudNow); err != nil {
		t.Fatal(err)
	}
	if doc := readCloudConfig(t, path); doc["authorization"] != "DEMO" || doc["base_url"] != rbCloudDefaultBaseURL {
		t.Fatalf("got %v", doc)
	}
}

// An empty token keeps the current one; a set server and unknown keys stay.
func TestCloudConfigSaveKeepsToken(t *testing.T) {
	token := cloudJWT(map[string]interface{}{"aud": []string{"I-NEW", "I-OLD"}})
	path := writeCloudConfig(t, `{"device_id":"I-OLD","base_url":"https://my.server/api","authorization":"`+token+`","extra":7}`)
	if err := saveCloudConfig(path, CloudConfigUpdate{DeviceID: "I-NEW"}, cloudNow); err != nil {
		t.Fatal(err)
	}
	doc := readCloudConfig(t, path)
	if doc["device_id"] != "I-NEW" || doc["authorization"] != token ||
		doc["base_url"] != "https://my.server/api" || doc["extra"] != float64(7) {
		t.Fatalf("got %v", doc)
	}
}

// Tokens that cannot work are refused and the file is left as it was.
func TestCloudConfigSaveRefuses(t *testing.T) {
	template := cloudConfigJSON("YOUR_DEVICE_ID", "https://example.com/api", "YOUR_AUTHORIZATION_TOKEN")
	cases := []struct {
		name string
		upd  CloudConfigUpdate
		want string
	}{
		{"no aircraft", CloudConfigUpdate{Authorization: "DEMO"}, "aircraft name is required"},
		{"bad aircraft", CloudConfigUpdate{DeviceID: "I RVDX", Authorization: "DEMO"}, "letters, digits"},
		{"template aircraft", CloudConfigUpdate{DeviceID: "YOUR_DEVICE_ID", Authorization: "DEMO"}, "letters, digits"},
		{"no token yet", CloudConfigUpdate{DeviceID: "I-TEST"}, "token is required"},
		{"garbage", CloudConfigUpdate{DeviceID: "I-TEST", Authorization: "hello world"}, "not an RB-Cloud token"},
		{"unreadable", CloudConfigUpdate{DeviceID: "I-TEST", Authorization: "a.b.c"}, "cannot be read"},
		{"website", CloudConfigUpdate{DeviceID: "I-TEST",
			Authorization: cloudJWT(map[string]interface{}{"aud": []string{"I-TEST"}, "typ": "web"})}, "website login"},
		{"other aircraft", CloudConfigUpdate{DeviceID: "I-TEST",
			Authorization: cloudJWT(map[string]interface{}{"aud": []string{"I-RVDX"}})}, "for I-RVDX, not I-TEST"},
		{"expired", CloudConfigUpdate{DeviceID: "I-TEST",
			Authorization: cloudJWT(map[string]interface{}{"aud": "I-TEST", "exp": cloudNow.Unix() - 1})}, "expired on 2026-12-02"},
	}
	for _, c := range cases {
		path := writeCloudConfig(t, template)
		err := saveCloudConfig(path, c.upd, cloudNow)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
		if data, _ := os.ReadFile(path); string(data) != template {
			t.Errorf("%s: the file changed", c.name)
		}
	}
}
