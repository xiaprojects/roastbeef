/*
	bughunt_services_test.go: bugs of the web and logging services, each shown by a test
	that fails until it is fixed. They run in a child process (inChild): several of these
	bugs leave a mutex locked or a goroutine spinning in the process that meets them.
*/

package main

import (
	"database/sql"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

// bugWaitFor polls cond until it is true or d is over.
func bugWaitFor(d time.Duration, cond func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}

// bugLiveGPS gives the daemon a 3D fix, kept fresh for the length of the test.
func bugLiveGPS() {
	fix := func() {
		mySituation.GPSLastFixLocalTime = stratuxClock.Time
		mySituation.GPSLastGPSTimeStratuxTime = stratuxClock.Time
	}
	globalStatus.GPS_connected = true
	mySituation.GPSFixQuality = 1
	mySituation.GPSLatitude, mySituation.GPSLongitude = 41.95, 12.50
	mySituation.GPSGroundSpeed = 100   // kt
	mySituation.GPSAltitudeMSL = 10000 // ft
	fix()
	go func() {
		for range time.Tick(200 * time.Millisecond) {
			fix()
		}
	}()
}

// bugOneChartSample starts the charts as main() does and waits for its first one-minute
// sample, which the listener stores after CHARTS_SAMPLING seconds.
func bugOneChartSample(t *testing.T) {
	t.Helper()
	bugLiveGPS()
	ems.emsDataMutex, ems.emsData = &sync.Mutex{}, make(map[string]float32)
	charts.InitFunc()
	globalSettings.Charts_Enabled = true
	charts.logSituation()
	stored := func() bool {
		charts.chartsDataMutex.Lock()
		defer charts.chartsDataMutex.Unlock()
		return len(charts.export.Epoch) > 0
	}
	if !bugWaitFor((CHARTS_SAMPLING+15)*time.Second, stored) {
		t.Fatal("no chart sample was stored")
	}
}

/*
Symptom: with Charts on, GPX, KML or CSV on the Charts page downloads nothing, and the GPS
position freezes from then on until the daemon restarts.
Cause: charts.go ListenerFunc never appends Fuel1, Fuel2, Oilpressure ... OutsideTemperature,
and chartsSamplesByIndexToSample (charts.go:522) indexes them: index out of range.
handleChartsExportRequest holds chartsDataMutex without a defer, net/http recovers the panic,
the mutex stays locked, and charts.logSituation(), called by registerSituationUpdate() on the
GPS reader, waits for it for ever.
Authority: charts.go header, "usable Chart data to be exported directly on Tablet/Smartphone".
Issue: #266
*/
func TestBugServicesChartsExportFreezesGPS(t *testing.T) {
	if !inChild(t) {
		return
	}
	bugOneChartSample(t)
	func() {
		defer func() {
			if p := recover(); p != nil { // net/http does the same
				t.Errorf("GET /charts/export/x.gpx panics: %v", p)
			}
		}()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/charts/export/x.gpx", nil)
		handleChartsExportRequest(w, r)
		if !strings.Contains(w.Body.String(), "<rtept lat=\"41.95") {
			t.Errorf("the export has no track point: %q", w.Body.String())
		}
	}()
	done := make(chan bool)
	go func() {
		charts.logSituation() // what the GPS reader calls on every update
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Error("after the export charts.logSituation() blocks: the GPS reader is stuck")
	}
}

/*
Symptom: the exported track is 1.5 % low (10000 ft gives 3003 m, not 3048 m) and its speed is
almost half (100 kt gives 27.8 m/s, not 51.4 m/s).
Cause: export-gpx.go:119 converts GPSGroundSpeed as if it were km/h, it is knots (gps.go,
from the RMC sentence); export-gpx.go:125 divides feet by 3.33 instead of 3.28084
(export-kml.go and export-csv.go the same).
Authority: 1 kt = 1852/3600 m/s, 1 ft = 0.3048 m; GPX <ele> is metres.
Issue: #275
*/
func TestBugServicesTrackExportUnits(t *testing.T) {
	sample := ChartDataCurrent{Epoch: 1, GPSLatitude: 42, GPSLongitude: 12.5, GPSGroundSpeed: 100, Alt: 10000}
	gpx := (&ExportGPXStratuxPlugin{}).generatePointBySample(sample)
	number := func(tag string) float64 {
		m := regexp.MustCompile("<" + tag + ">([-0-9.]+)</" + tag + ">").FindStringSubmatch(gpx)
		if m == nil {
			t.Fatalf("no <%s> in %s", tag, gpx)
		}
		v, _ := strconv.ParseFloat(m[1], 64)
		return v
	}
	if got := number("speed"); math.Abs(got-51.4) > 0.2 {
		t.Errorf("GPX speed of 100 kt is %.1f m/s, want 51.4", got)
	}
	if got := number("ele"); math.Abs(got-3048) > 1 {
		t.Errorf("GPX elevation of 10000 ft is %.0f m, want 3048", got)
	}
	kml := strings.TrimSpace((&ExportKMLStratuxPlugin{}).generatePointBySample(sample))
	if !strings.HasSuffix(kml, ",3048") {
		t.Errorf("KML coordinate of 10000 ft is %q, want 3048 m", kml)
	}
}

// bugLogLimit counts the lines a handler logs and ends its goroutine after max of them, so
// that an endless loop shows and stops.
type bugLogLimit struct {
	match string
	max   int32
	lines atomic.Int32
}

func (l *bugLogLimit) Write(p []byte) (int, error) {
	if strings.Contains(string(p), l.match) && l.lines.Add(1) >= l.max {
		runtime.Goexit()
	}
	return len(p), nil
}

// bugCutPost sends the start of a JSON body and closes the connection, as a client does
// whose Wi-Fi drops, and returns how many error lines the handler logged.
func bugCutPost(t *testing.T, handler http.HandlerFunc, match string) int32 {
	t.Helper()
	limit := &bugLogLimit{match: match, max: 1000}
	log.SetOutput(limit)
	defer log.SetOutput(os.Stderr)
	server := httptest.NewServer(handler)
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: rb\r\nContent-Length: 100\r\n\r\n{\"DEBUG\": tr")
	conn.(*net.TCPConn).CloseWrite()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	io.Copy(io.Discard, conn) // until the handler ends
	conn.Close()
	return limit.lines.Load()
}

/*
Symptom: one POST /setSettings (or /setRegion) whose body is cut or is not JSON leaves a
goroutine that uses a CPU core and writes the same error line to /var/log/stratux.log without
end, until the daemon restarts; the 10 MB rotation runs only every 30 s.
Cause: managementinterface.go handleSettingsSetRequest and handleRegionSet loop on
decoder.Decode() and leave only on io.EOF; a json.Decoder returns a syntax error or
io.ErrUnexpectedEOF again on every later call.
Authority: encoding/json Decoder; the handler's own loop is meant to end with the body.
Issue: #274
*/
func TestBugServicesCutSettingsPostLoopsForever(t *testing.T) {
	if !inChild(t) {
		return
	}
	if n := bugCutPost(t, handleSettingsSetRequest, "handleSettingsSetRequest:error"); n > 1 {
		t.Errorf("/setSettings logged the same error %d times and was still looping, want once", n)
	}
	if n := bugCutPost(t, handleRegionSet, "handleRegionSet:error"); n > 1 {
		t.Errorf("/setRegion logged the same error %d times and was still looping, want once", n)
	}
}

// bugFlightLog starts the flight log with the real watchdog and waits until it takes rows.
func bugFlightLog(t *testing.T) {
	t.Helper()
	bugLiveGPS()
	globalSettings.CloudUpload_Auto = true
	globalSettings.ReplayLogPath = os.Getenv("RB_CHILD_DIR")
	globalSettings.ReplayLog = true
	initDataLog()
	if !bugWaitFor(20*time.Second, isDataLogReady) {
		t.Fatal("the flight log did not start")
	}
}

/*
Symptom: Replay Log switched off and on again records nothing more until the daemon restarts:
the switch shows on, no flight log is written.
Cause: closeDataLog() sets dataLogRequestShutdown (datalog.go:728) also when the setting is
switched off, dataLogWatchdog() ends on it (datalog.go:707), and nothing starts it again.
Authority: comment of dataLogWatchdog(): "If logging was switched from off to on, it starts
datalog()".
Issue: #282
*/
func TestBugServicesFlightLogDoesNotRestart(t *testing.T) {
	if !inChild(t) {
		return
	}
	bugFlightLog(t)
	globalSettings.ReplayLog = false
	if !bugWaitFor(10*time.Second, func() bool { return !dataLogStarted }) {
		t.Fatal("the flight log did not stop")
	}
	time.Sleep(1500 * time.Millisecond) // the watchdog looks once a second
	globalSettings.ReplayLog = true
	if !bugWaitFor(10*time.Second, isDataLogReady) {
		t.Error("ReplayLog is on again and 10 s later the flight log has not started")
	}
}

/*
Symptom: a flight log closed in the regular way (shutdown, restart, switch off) ends up to 10 s
early: the last situation, traffic, EMS and alert rows are missing.
Cause: dataLogWriter() writes its queue every 10 s, and on the shutdown message returns
without writing what is queued (datalog.go:419).
Authority: comment of closeDataLog(): it "won't exit until the log is safely written. This
prevents data loss on shutdown".
Issue: #282
*/
func TestBugServicesFlightLogLosesItsLastRows(t *testing.T) {
	if !inChild(t) {
		return
	}
	bugFlightLog(t)
	for i := 0; i < 5; i++ {
		logAlert(AlertDataLogger{Clock: time.Now(), Event: ALERT_LOG_RAISE, AlertId: i, Title: "last seconds"})
	}
	time.Sleep(500 * time.Millisecond) // all in the writer's queue
	closeDataLog()

	db, err := sql.Open("sqlite3", dataLogFilef)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM alerts").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Errorf("%d of 5 alert rows logged just before closeDataLog() are in the flight log", n)
	}
}

/*
Symptom: a shutdown or restart that falls while the flight log is being written (every 10 s,
for as long as the card takes) never ends: gracefulShutdown() waits for ever, what follows it
(the Hobbs meter's last save) is not run, and systemd kills the daemon after its time-out.
Cause: dataLogWriter() leaves its loop on dataLogRequestShutdown after the write
(datalog.go:424), and closeDataLog() then sends on shutdownDataLogWriter, which has no reader
any more (datalog.go:732).
Authority: comment of closeDataLog(): shut down "without corrupting data or blocking execution".
Issue: #282
*/
func TestBugServicesShutdownHangsDuringALogWrite(t *testing.T) {
	if !inChild(t) {
		return
	}
	bugFlightLog(t)
	logAlert(AlertDataLogger{Clock: time.Now(), Event: ALERT_LOG_RAISE, AlertId: 1})

	// A slow card: another connection holds the write lock, so the 10 s write takes a while.
	slow, err := sql.Open("sqlite3", dataLogFilef+"?_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	var tx *sql.Tx
	if !bugWaitFor(5*time.Second, func() bool { tx, err = slow.Begin(); return err == nil }) {
		t.Fatal(err)
	}
	writing := func() bool {
		buf := make([]byte, 1<<20)
		return strings.Contains(string(buf[:runtime.Stack(buf, true)]), "main.bulkInsert")
	}
	if !bugWaitFor(15*time.Second, writing) {
		t.Fatal("the writer did not start its 10 s write")
	}
	done := make(chan bool)
	go func() {
		closeDataLog()
		close(done)
	}()
	time.Sleep(300 * time.Millisecond)
	tx.Rollback() // the card is done
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Error("closeDataLog() has not returned 20 s after the write ended")
	}
}

/*
Symptom: every page load or reconnection of a display or companion service leaves goroutines
and open sockets in the daemon for ever.
Cause: handleAlertsWS, handleKeypadWS, handleAutopilotWS, handleRadioWS, handleEMSWS and
handleBridgeFloatWS (managementinterface.go) loop on a ticker and never return, so the
server never closes the connection; the broadcaster only forgets it.
Authority: comment of waitSocketClosed(): the handler returning is what closes the socket.
Issue: #290
*/
func TestBugServicesClosedSocketsLeak(t *testing.T) {
	if !inChild(t) {
		return
	}
	const clients = 20
	for _, c := range []struct {
		name    string
		handler func(*websocket.Conn)
		update  **uibroadcaster
	}{
		{"/alerts", handleAlertsWS, &alertUpdate},
		{"/keypad", handleKeypadWS, &keypadUpdate},
		{"/autopilot", handleAutopilotWS, &autopilotUpdate},
		{"/radioStatus", handleRadioWS, &radioUpdate},
		{"/ems", handleEMSWS, &emsUpdate},
		{"/bridge/float/ws", handleBridgeFloatWS, &bridgeFloatUpdate},
	} {
		*c.update = NewUIBroadcaster()
		var running atomic.Int32
		server := httptest.NewServer(websocket.Server{Handler: func(conn *websocket.Conn) {
			running.Add(1)
			defer running.Add(-1)
			c.handler(conn)
		}})
		for i := 0; i < clients; i++ {
			conn, err := websocket.Dial("ws"+strings.TrimPrefix(server.URL, "http"), "", "http://localhost/")
			if err != nil {
				t.Fatal(err)
			}
			conn.Close()
		}
		// Two messages: the broadcaster drops a closed socket at a failed write
		(*c.update).Send([]byte("{}"))
		time.Sleep(200 * time.Millisecond)
		(*c.update).Send([]byte("{}"))
		if !bugWaitFor(3*time.Second, func() bool { return running.Load() == 0 }) {
			t.Errorf("%s: %d of %d handlers still run 3 s after their clients closed", c.name, running.Load(), clients)
		}
	}
}

/*
Symptom: when rtl_ais stops (a dongle error, a USB glitch) no ship is received until the dongle
is replugged or a receiver setting changed.
Cause: AIS.read() (sdr.go) returns after cmd.Wait() without the restart that ES.read() and
OGN.read() have.
Authority: docs/hardware/sdr-and-bands.md: each demodulator (dump1090, ogn-rx-eu, rtl_ais) is
"auto-restarted on crash".
The daemon runs its receivers from /opt/stratux/bin, so the child process gets its own
/opt/stratux in a mount namespace.
Issue: #291
*/
func TestBugServicesAISReceiverNotRestarted(t *testing.T) {
	if dir := os.Getenv("RB_AIS_DIR"); dir != "" {
		stratuxClock = NewMonotonic()
		createAISDev(0, "stratux:162", true)
		starts := func() int {
			data, _ := os.ReadFile(filepath.Join(dir, "starts"))
			return strings.Count(string(data), "start")
		}
		if !bugWaitFor(5*time.Second, func() bool { return starts() == 1 }) {
			t.Fatalf("rtl_ais started %d times, want once", starts())
		}
		if !bugWaitFor(12*time.Second, func() bool { return starts() > 1 }) {
			t.Error("rtl_ais died and was not started again within 12 s")
		}
		return
	}
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "bin"), 0755)
	fake := "#!/bin/sh\necho start >> " + dir + "/starts\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "bin", "rtl_ais"), []byte(fake), 0755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("unshare", "-Urm", "mount", "--bind", dir, STRATUX_HOME).CombinedOutput(); err != nil {
		t.Skipf("no mount namespace on %s here: %v %s", STRATUX_HOME, err, out)
	}
	cmd := exec.Command("unshare", "-Urm", "sh", "-c", `mount --bind "$1" "$2" && exec "$0" -test.run="^$3\$" -test.v`,
		os.Args[0], dir, STRATUX_HOME, t.Name())
	cmd.Env = append(os.Environ(), "RB_AIS_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
}

/*
Symptom: a map file (.mbtiles) without "bounds" in its metadata loses its southernmost row of
tiles, and claims one row more in the north.
Cause: readMbTilesMetadata (managementinterface.go:3087) takes tileToDegree() of the TMS rows
ymin and ymax+1, but tileToDegree flips to the XYZ row, whose origin is the north edge: the
south edge of ymin is the north edge of ymin-1.
Authority: MBTiles 1.3 (TMS rows, bounds is the extent of the tiles): the one tile of zoom 1
in the south-west covers 85.05 S to the equator.
Issue: #293
*/
func TestBugServicesMbtilesBoundsOneRowOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "map.mbtiles")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range []string{
		"CREATE TABLE metadata (name TEXT, value TEXT)",
		"CREATE TABLE tiles (zoom_level INTEGER, tile_column INTEGER, tile_row INTEGER, tile_data BLOB)",
		"INSERT INTO metadata VALUES ('minzoom','1'), ('maxzoom','1'), ('format','png')",
		"INSERT INTO tiles VALUES (1, 0, 0, x'00')", // TMS row 0 is the south
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	const want = "-180.000000,-85.051129,0.000000,0.000000"
	if got := readMbTilesMetadata(path, db)["bounds"]; got != want {
		t.Errorf("bounds of the south-west tile of zoom 1 are %s, want %s", got, want)
	}
}
