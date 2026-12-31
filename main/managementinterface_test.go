/*
	managementinterface_test.go: requests to the web interface.
*/

package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// errorLines counts the error lines a handler logs, and ends its goroutine after 1000 of them,
// so that an endless loop shows and stops.
type errorLines struct{ n atomic.Int32 }

func (l *errorLines) Write(p []byte) (int, error) {
	if strings.Contains(string(p), ":error:") && l.n.Add(1) >= 1000 {
		runtime.Goexit()
	}
	return len(p), nil
}

// A cut or invalid /setSettings or /setRegion ends with status 400, is logged once and changes
// no setting that was not read completely. Until 2026-12-29 it left a goroutine that logged the
// same error without end (#274). Valid requests, also several objects in one body, are applied.
// Covers: RB-HLR-SYS-030
func TestInvalidSettingsRequestEnds(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState()
	const ok, bad = http.StatusOK, http.StatusBadRequest
	for _, c := range []struct {
		path, body string
		cut        bool // the connection is lost before the end
		status     int
		ppm        int // the setting after it, 1 before
		region     int // the same
	}{
		{"/setSettings", `{"PPM": 7}`, false, ok, 7, 1},
		{"/setSettings", `{"PPM": 7} {"PPM": 8}`, false, ok, 8, 1},
		{"/setSettings", ``, false, ok, 1, 1},
		{"/setSettings", `{"PPM": 7, "ES_Ena`, true, bad, 1, 1},
		{"/setSettings", `{"PPM": 7, "ES_Ena`, false, bad, 1, 1},
		{"/setSettings", `PPM=7`, false, bad, 1, 1},
		{"/setSettings", `[{"PPM": 7}]`, false, bad, 1, 1},
		{"/setSettings", `{"PPM": 7} {"PPM": `, false, bad, 7, 1}, // the first was complete
		{"/setRegion", `{"Region": "EU"}`, false, ok, 1, 2},
		{"/setRegion", `{"Region": "E`, true, bad, 1, 1},
		{"/setRegion", `EU`, false, bad, 1, 1},
	} {
		globalSettings.PPM, globalSettings.RegionSelected = 1, 1
		handler := http.HandlerFunc(handleSettingsSetRequest)
		if c.path == "/setRegion" {
			handler = handleRegionSet
		}
		length := len(c.body)
		if c.cut {
			length = 100
		}
		lines := &errorLines{}
		log.SetOutput(lines)
		server := httptest.NewServer(handler)
		conn, err := net.Dial("tcp", server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: rb\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%s", c.path, length, c.body)
		conn.(*net.TCPConn).CloseWrite()
		conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		answer, _ := io.ReadAll(conn)
		conn.Close()
		log.SetOutput(os.Stderr)

		if want := fmt.Sprintf("HTTP/1.1 %d ", c.status); !strings.HasPrefix(string(answer), want) {
			t.Errorf("%s %s (cut %v): answer %.40q; want %s", c.path, c.body, c.cut, answer, want)
		}
		if n, want := lines.n.Load(), int32(c.status/bad); n != want {
			t.Errorf("%s %s (cut %v): %d error lines; want %d", c.path, c.body, c.cut, n, want)
		}
		if globalSettings.PPM != c.ppm || globalSettings.RegionSelected != c.region {
			t.Errorf("%s %s (cut %v): PPM %d region %d; want %d and %d", c.path, c.body, c.cut,
				globalSettings.PPM, globalSettings.RegionSelected, c.ppm, c.region)
		}
	}
}
