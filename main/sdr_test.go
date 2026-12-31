/*
	sdr_test.go: the receiver programs the daemon starts, here rtl_ais.
*/

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// rtl_ais that ends by itself is started again after a pause, and not after the receiver was
// switched off, neither in the pause nor while it runs. Until 2026-12-30 ships were gone until the
// dongle was plugged in again (#291).
// Covers: RB-HLR-TRF-410
func TestAISReceiverIsStartedAgain(t *testing.T) {
	if !inChild(t) {
		return
	}
	dir := os.Getenv("RB_CHILD_DIR")
	rtlAISPath = filepath.Join(dir, "rtl_ais")
	if err := os.WriteFile(rtlAISPath, []byte(`#!/bin/sh
cd "$(dirname "$0")"
echo start >> starts
[ -e stay ] && exec sleep 60
exit 1
`), 0755); err != nil {
		t.Fatal(err)
	}
	starts := func() int {
		data, _ := os.ReadFile(filepath.Join(dir, "starts"))
		return strings.Count(string(data), "start")
	}
	startsReach := func(n int, limit time.Duration) time.Duration {
		t.Helper()
		took, ok := waitFor(limit, func() bool { return starts() >= n })
		if !ok {
			t.Fatalf("rtl_ais started %d times in %s; want %d", starts(), limit, n)
		}
		return took
	}
	switchOff := func() {
		t.Helper()
		n, from := starts(), time.Now()
		AISDev.shutdown()
		if d := time.Since(from); d > 3*time.Second {
			t.Errorf("the switch-off took %s", d)
		}
		time.Sleep(6 * time.Second)
		if starts() != n {
			t.Errorf("rtl_ais was started %d times more after the switch-off", starts()-n)
		}
	}

	createAISDev(0, "stratux:162", true)
	startsReach(1, 5*time.Second)
	if took := startsReach(2, 12*time.Second); took < 4*time.Second {
		t.Errorf("rtl_ais was started again after %s; want a pause of 5 s", took)
	}
	switchOff() // in the pause: the program ends at once

	if err := os.WriteFile(filepath.Join(dir, "stay"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	createAISDev(0, "stratux:162", true)
	startsReach(3, 5*time.Second)
	switchOff() // while it runs
}

// rtl_ais that cannot be started stops the AIS receiver only. Until 2026-12-30 it stopped the 1090
// receiver: no ADS-B traffic until a dongle or a receiver setting changed (#291).
// Covers: RB-HLR-TRF-400
func TestAISReceiverMissingLeavesADSB(t *testing.T) {
	if !inChild(t) {
		return
	}
	rtlAISPath = filepath.Join(os.Getenv("RB_CHILD_DIR"), "not-there")
	createAISDev(0, "stratux:162", true)
	waitFor(5*time.Second, func() bool { return shutdownAIS || shutdownES })
	if shutdownES {
		t.Error("without rtl_ais the 1090 receiver is stopped")
	}
	if !shutdownAIS {
		t.Error("without rtl_ais the AIS receiver is not stopped")
	}
}
