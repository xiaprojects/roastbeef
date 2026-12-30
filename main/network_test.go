/*
	network_test.go: requirements-style unit tests for the NMEA output routing
	(network.go): the full FLARM NMEA capability and the reduced one for a
	9600 baud port, NETWORK_FLARM_NMEA_9600.
*/

package main

import (
	"strings"
	"sync"
	"testing"
	"time"

	"tinygo.org/x/bluetooth"
)

// captureByCapability points the outputs at one connection per capability set and
// returns a function that reads back, per set, the sentence prefixes sent since the
// last call.
func captureByCapability(t *testing.T, caps ...uint8) func() map[uint8][]string {
	t.Helper()
	netMu, conns, loopMap, loopMu := netMutex, clientConnections, avoidLoopBackMap, avoidLoopBackMutex
	t.Cleanup(func() {
		netMutex, clientConnections, avoidLoopBackMap, avoidLoopBackMutex = netMu, conns, loopMap, loopMu
	})
	netMutex, avoidLoopBackMutex, avoidLoopBackMap = &sync.Mutex{}, &sync.Mutex{}, make(map[string]time.Time)
	clientConnections = make(map[string]connection)
	byCap := make(map[uint8]*capConn)
	for _, c := range caps {
		conn := &capConn{captureConn{q: NewMessageQueue(1024)}, c}
		byCap[c] = conn
		clientConnections[string(rune('A'+len(byCap)))] = conn
	}
	return func() map[uint8][]string {
		sent := make(map[uint8][]string)
		for c, conn := range byCap {
			sent[c] = []string{}
			for _, d := range conn.q.GetQueueDump(false) {
				sent[c] = append(sent[c], strings.SplitN(string(d.([]byte)), ",", 2)[0])
			}
			conn.q = NewMessageQueue(1024)
		}
		return sent
	}
}

const bothFlarmNMEA = NETWORK_FLARM_NMEA | NETWORK_FLARM_NMEA_9600

// sendNetFLARM reaches the full and the reduced 9600 FLARM NMEA outputs,
// sendNetFLARMFull only the full ones. A port with both capabilities gets each
// sentence once, and a port with neither gets nothing.
func TestSendNetFLARM9600Routing(t *testing.T) {
	withTrafficState(t)
	sent := captureByCapability(t, NETWORK_FLARM_NMEA, NETWORK_FLARM_NMEA_9600, bothFlarmNMEA, NETWORK_GDL90_STANDARD)

	sendNetFLARM("$GPRMC,kept*00\r\n", 0, 0)
	sendNetFLARMFull("$RBEMS,full only*00\r\n", 0, 0)

	want := map[uint8][]string{
		NETWORK_FLARM_NMEA:      {"$GPRMC", "$RBEMS"},
		NETWORK_FLARM_NMEA_9600: {"$GPRMC"},
		bothFlarmNMEA:           {"$GPRMC", "$RBEMS"},
		NETWORK_GDL90_STANDARD:  {},
	}
	got := sent()
	for c, w := range want {
		if strings.Join(got[c], " ") != strings.Join(w, " ") {
			t.Errorf("capability %d: %v; want %v", c, got[c], w)
		}
	}
}

// $RPYL, 20 Hz from the sensor loop, goes to the full FLARM NMEA outputs only:
// on its own it would use 70 % of a 9600 baud port.
func TestRPYLNotOnFlarmNMEA9600(t *testing.T) {
	withTrafficState(t)
	mySituation.muAttitude = &sync.Mutex{}
	sent := captureByCapability(t, NETWORK_FLARM_NMEA, NETWORK_FLARM_NMEA_9600)
	attitudeAt(-12.34, 5.67, 271.5)
	globalStatus.IMUConnected = true
	withAttitudeSource(t, ATT_SRC_INTERNAL)

	makeAHRSLevilReport()

	got := sent()
	if strings.Join(got[NETWORK_FLARM_NMEA], " ") != "$RPYL" {
		t.Errorf("full FLARM NMEA: %v; want [$RPYL]", got[NETWORK_FLARM_NMEA])
	}
	if len(got[NETWORK_FLARM_NMEA_9600]) != 0 {
		t.Errorf("FLARM NMEA 9600: %v; want nothing", got[NETWORK_FLARM_NMEA_9600])
	}
}

// The EMS loop sends $RBEMS at 5 Hz and $RBCYL every tenth tick, both to the full
// FLARM NMEA outputs only: the slave-display sentences stay off a 9600 baud port.
func TestRBEMSAndRBCYLNotOnFlarmNMEA9600(t *testing.T) {
	withTrafficState(t)
	withEMS(t)
	sent := captureByCapability(t, NETWORK_FLARM_NMEA, NETWORK_FLARM_NMEA_9600)
	ems.postFrame(map[string]float32{"enginerpm": 2450, "cht1": 145})
	ems.emsIsSendingData = true
	done := make(chan bool)
	go func() { done <- ems.ListenerFunc() }()
	// 1 s start-up, then $RBCYL on the eleventh 200 ms tick, at about 3 s
	time.Sleep(3400 * time.Millisecond)
	ems.emsIsSendingData = false
	<-done

	got := sent()
	full := " " + strings.Join(got[NETWORK_FLARM_NMEA], " ") + " "
	if !strings.Contains(full, " $RBEMS ") || !strings.Contains(full, " $RBCYL ") {
		t.Errorf("full FLARM NMEA: %v; want $RBEMS and $RBCYL", got[NETWORK_FLARM_NMEA])
	}
	if len(got[NETWORK_FLARM_NMEA_9600]) != 0 {
		t.Errorf("FLARM NMEA 9600: %v; want nothing", got[NETWORK_FLARM_NMEA_9600])
	}
}

// With no engine data the EMS loop sends neither sentence: the display shows its warning.
// Covers: RB-HLR-CMD-160
func TestNoRBEMSWithoutEngineData(t *testing.T) {
	withTrafficState(t)
	withEMS(t)
	sent := captureByCapability(t, NETWORK_FLARM_NMEA)
	ems.emsIsSendingData = true
	done := make(chan bool)
	go func() { done <- ems.ListenerFunc() }()
	time.Sleep(3400 * time.Millisecond)
	ems.emsIsSendingData = false
	<-done
	if got := sent()[NETWORK_FLARM_NMEA]; len(got) != 0 {
		t.Errorf("sent %v, want nothing", got)
	}
}

// A BLE peer that echoes what RB sends must not keep RB's own sentences
// alive. On 2026-11-29 RB's $PGRMH came back over BLE, bleRemoteWriteCommand
// re-sent it to every output, and since only the last sentence per type was
// remembered, the older ones circulated forever (241 at 7000 lines/s). Every
// sentence RB sent in the last second is now dropped when it comes back, and
// a genuinely new one from the peer is still forwarded once.
func TestBLEEchoOfOwnSentencesIsDropped(t *testing.T) {
	withTrafficState(t)
	sent := captureByCapability(t, bothFlarmNMEA)
	var peer bluetooth.Connection

	a := "$PGRMH,A,1497,-295,846,846,900,124,0*00\r\n"
	b := "$PGRMH,A,-600,-450,732,732,700,124,0*00\r\n"
	sendNetFLARM(a, time.Second, 0)
	sendNetFLARM(b, time.Second, 0)
	if got := len(sent()[bothFlarmNMEA]); got != 2 {
		t.Fatalf("own sentences sent: got %d, want 2", got)
	}

	// The peer echoes both, alternating, with and without the line ending.
	for i := 0; i < 5; i++ {
		bleRemoteWriteCommand(peer, 0, []byte(a))
		bleRemoteWriteCommand(peer, 0, []byte(strings.TrimRight(b, "\r\n")))
	}
	if got := sent()[bothFlarmNMEA]; len(got) != 0 {
		t.Fatalf("echoes of own sentences were re-sent: %v", got)
	}

	// A sentence the peer writes itself is forwarded once; its echo is not.
	c := "$PGRMH,A,0,-320,715,715,700,124,0*00\r\n"
	bleRemoteWriteCommand(peer, 0, []byte(c))
	bleRemoteWriteCommand(peer, 0, []byte(c))
	if got := sent()[bothFlarmNMEA]; len(got) != 1 {
		t.Fatalf("new sentence from the peer: got %v, want it once", got)
	}

	// After the window the same text is no longer taken for an echo.
	avoidLoopBackMutex.Lock()
	avoidLoopBackMap[nmeaLoopBackKey(a)] = time.Now().Add(-2 * avoidLoopBackWindow)
	avoidLoopBackMutex.Unlock()
	bleRemoteWriteCommand(peer, 0, []byte(a))
	if got := sent()[bothFlarmNMEA]; len(got) != 1 {
		t.Fatalf("sentence older than the window: got %v, want it forwarded", got)
	}
}

// The loopback memory forgets sentences older than the window, so a day of
// traffic output does not grow it without bound.
func TestLoopBackMapIsPruned(t *testing.T) {
	loopMap, loopMu, lastPrune := avoidLoopBackMap, avoidLoopBackMutex, avoidLoopBackLastPrune
	t.Cleanup(func() { avoidLoopBackMap, avoidLoopBackMutex, avoidLoopBackLastPrune = loopMap, loopMu, lastPrune })
	avoidLoopBackMap, avoidLoopBackMutex, avoidLoopBackLastPrune = make(map[string]time.Time), &sync.Mutex{}, time.Time{}

	t0 := time.Now()
	for i := 0; i < 100; i++ {
		rememberNmeaSent("$PFLAA,"+string(rune('A'+i%26))+string(rune('a'+i/26))+"*00\r\n", t0)
	}
	rememberNmeaSent("$GPRMC,later*00\r\n", t0.Add(2*avoidLoopBackWindow))
	if n := len(avoidLoopBackMap); n != 1 {
		t.Fatalf("entries after pruning: got %d, want 1", n)
	}
	if isNmeaLoopBack("$PFLAA,Aa*00", t0.Add(2*avoidLoopBackWindow)) {
		t.Fatal("pruned sentence still taken for an echo")
	}
}
