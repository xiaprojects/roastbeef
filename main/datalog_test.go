/*
	datalog_test.go: start and stop of the flight log. Each test runs in a child process with the
	real watchdog and a real SQLite file.
*/

package main

import (
	"database/sql"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// flightLogOn gives the daemon a fix, starts the watchdog with Replay Log on and waits until the
// log takes rows. It returns the file.
func flightLogOn(t *testing.T) string {
	t.Helper()
	mySituation.GPSFixQuality = 1
	fix := func() {
		mySituation.GPSLastFixLocalTime = stratuxClock.Time
		mySituation.GPSLastGPSTimeStratuxTime = stratuxClock.Time
	}
	globalStatus.GPS_connected = true
	fix()
	go func() {
		for range time.Tick(200 * time.Millisecond) {
			fix()
		}
	}()
	globalSettings.ReplayLogPath = os.Getenv("RB_CHILD_DIR")
	globalSettings.ReplayLog = true
	initDataLog()
	return flightLogReady(t)
}

func flightLogReady(t *testing.T) string {
	t.Helper()
	if _, ok := waitFor(20*time.Second, isDataLogReady); !ok {
		t.Fatal("the flight log did not start")
	}
	return dataLogFilef
}

func logTestAlerts(from, n int) {
	for i := from; i < from+n; i++ {
		logAlert(AlertDataLogger{Clock: time.Now(), Event: ALERT_LOG_RAISE, AlertId: i, Title: "last seconds"})
	}
}

// flightLogHolds checks that the file opens without errors and has n alert rows, each once and
// each with its time.
func flightLogHolds(t *testing.T, path string, n int) {
	t.Helper()
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var check string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Errorf("%s: integrity_check: %q %v", path, check, err)
	}
	var rows, different int
	if err := db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT AlertId) FROM alerts
		JOIN timestamp ON timestamp.id = alerts.timestamp_id`).Scan(&rows, &different); err != nil {
		t.Fatal(err)
	}
	if rows != n || different != n {
		t.Errorf("%d alert rows, %d different, in the flight log; want %d", rows, different, n)
	}
}

// slowCard holds the write lock of the log: a write takes until the lock is given back.
func slowCard(t *testing.T, path string) (giveBack func()) {
	t.Helper()
	slow, err := sql.Open("sqlite3", path+"?_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	var tx *sql.Tx
	if _, ok := waitFor(5*time.Second, func() bool { tx, err = slow.Begin(); return err == nil }); !ok {
		t.Fatal(err)
	}
	return func() {
		tx.Rollback()
		slow.Close()
	}
}

func flightLogWriting() bool {
	buf := make([]byte, 1<<20)
	return strings.Contains(string(buf[:runtime.Stack(buf, true)]), "main.bulkInsert")
}

// closesWithin calls closeDataLog() and is whether it came back in time.
func closesWithin(limit time.Duration) bool {
	done := make(chan struct{})
	go func() {
		closeDataLog()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(limit):
		return false
	}
}

// Rows logged just before the stop are in the file, also those still in the first queue. Until
// 2026-12-30 every regular stop lost what came after the last write, up to 10 s (#282).
func TestFlightLogKeepsItsLastRows(t *testing.T) {
	if !inChild(t) {
		return
	}
	path := flightLogOn(t)
	const rows = 5000
	logTestAlerts(0, rows)
	if !closesWithin(20 * time.Second) {
		t.Fatal("closeDataLog() did not return")
	}
	flightLogHolds(t, path, rows)
}

// A stop during a write ends when the write ends, with all the rows. Until 2026-12-30 it never
// ended, and the rest of the shutdown was not run (#282).
func TestFlightLogStopsDuringAWrite(t *testing.T) {
	if !inChild(t) {
		return
	}
	dataLogWritePeriod = time.Second
	path := flightLogOn(t)
	giveBack := slowCard(t, path)
	logTestAlerts(0, 5)
	if _, ok := waitFor(10*time.Second, flightLogWriting); !ok {
		t.Fatal("setup: the writer did not start a write")
	}
	logTestAlerts(5, 5)
	time.AfterFunc(300*time.Millisecond, giveBack)
	if !closesWithin(10 * time.Second) {
		t.Fatal("closeDataLog() has not returned 10 s after the write ended")
	}
	flightLogHolds(t, path, 10)
}

// A card that does not answer holds the shutdown for dataLogCloseLimit and no longer, a second
// call does no harm, and the log is complete when the card answers after all.
func TestFlightLogStopHasALimit(t *testing.T) {
	if !inChild(t) {
		return
	}
	dataLogCloseLimit = 500 * time.Millisecond
	path := flightLogOn(t)
	giveBack := slowCard(t, path)
	logTestAlerts(0, 5)
	for call := 1; call <= 2; call++ {
		if !closesWithin(1500 * time.Millisecond) {
			t.Fatalf("call %d of closeDataLog() did not return at its limit", call)
		}
		if !dataLogStarted.Load() {
			t.Fatal("setup: the log was closed although the card did not answer")
		}
	}
	globalSettings.ReplayLog = false
	giveBack()
	if _, ok := waitFor(10*time.Second, func() bool { return !dataLogStarted.Load() }); !ok {
		t.Fatal("the log was not closed after the card answered")
	}
	flightLogHolds(t, path, 5)
	closeDataLog() // nothing is open
}

// Replay Log off, on, off, on: a log of its own each time. Until 2026-12-30 nothing was recorded
// after the first switch-off, while the switch showed on (#282). When the daemon ends, no other
// log starts although the switch is on.
func TestFlightLogStartsAgain(t *testing.T) {
	if !inChild(t) {
		return
	}
	path := flightLogOn(t)
	seen := map[string]bool{}
	for round := 1; round <= 3; round++ {
		if seen[path] {
			t.Errorf("round %d writes again into %s", round, path)
		}
		seen[path] = true
		logTestAlerts(0, round)
		globalSettings.ReplayLog = false
		if _, ok := waitFor(10*time.Second, func() bool { return !dataLogStarted.Load() }); !ok {
			t.Fatalf("round %d: the flight log did not stop", round)
		}
		flightLogHolds(t, path, round)
		time.Sleep(1200 * time.Millisecond) // the watchdog looks once a second
		globalSettings.ReplayLog = true
		path = flightLogReady(t)
	}
	endDataLog()
	time.Sleep(2500 * time.Millisecond)
	if dataLogStarted.Load() || isDataLogReady() {
		t.Error("a flight log is open after the daemon ended")
	}
}

// Switched off while the file is being created: the log closes and takes no row.
func TestFlightLogStoppedWhileItStarts(t *testing.T) {
	if !inChild(t) {
		return
	}
	stopped := make(chan bool)
	go func() {
		waitFor(20*time.Second, dataLogStarted.Load)
		globalSettings.ReplayLog = false
		stopped <- closesWithin(10 * time.Second)
	}()
	mySituation.GPSFixQuality = 1
	mySituation.GPSLastFixLocalTime = stratuxClock.Time
	globalStatus.GPS_connected = true
	globalSettings.ReplayLogPath = os.Getenv("RB_CHILD_DIR")
	globalSettings.ReplayLog = true
	initDataLog()
	if !<-stopped {
		t.Fatal("closeDataLog() did not return")
	}
	if dataLogStarted.Load() || isDataLogReady() {
		t.Error("the log is open after it was stopped")
	}
	flightLogHolds(t, dataLogFilef, 0)
}
