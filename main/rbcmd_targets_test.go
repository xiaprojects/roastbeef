/*
	rbcmd_targets_test.go: a command goes to one serial port and to nobody else (rbcmd_targets.go).
*/

package main

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const commandLight = "$RBCMD,LIGHT,60*02\r\n"

// targetNamed is the target dev, which must be in the list.
func targetNamed(t *testing.T, dev string) rbcmdTarget {
	t.Helper()
	for _, target := range rbcmdTargets() {
		if target.Id == dev {
			return target
		}
	}
	t.Fatalf("%s is no target", dev)
	return rbcmdTarget{}
}

func queuedLines(conn connection) (got []string) {
	for _, d := range conn.MessageQueue().GetQueueDump(false) {
		got = append(got, string(d.([]byte)))
	}
	return got
}

// Every serial port of the settings is a target, once, and nothing else is. A command to one
// output is in the queue of that one.
// Covers: RB-HLR-CMD-010
func TestCommandGoesToOnePort(t *testing.T) {
	if !inChild(t) {
		return
	}
	withDevices(t) // RB-02 device /dev/ttyACM2, remote sensor /dev/ttyACM3
	globalSettings.ControlSerialDevices = []RemoteSensorDevice{{Device: "/dev/knob"}}
	globalSettings.GpsManualConfig, globalSettings.GpsManualDevice = true, "/dev/gps"
	globalSettings.FlarmSerialInDevice = "/dev/flarm"
	globalSettings.RemoteSensorDevices = append(globalSettings.RemoteSensorDevices, RemoteSensorDevice{Device: "/dev/out2"})
	for _, dev := range []string{"/dev/out1", "/dev/out2", "/dev/out3"} {
		noteSerialOutput(dev)
	}
	all := uint8(0xFF)
	out1 := &serialConnection{Capability: all, Queue: NewMessageQueue(16), InputProtocol: SERIAL_INPUT_MESSAGES}
	out2 := &serialConnection{Capability: all, Queue: NewMessageQueue(16)}
	clientConnections = map[string]connection{"/dev/out1": out1, "/dev/out2": out2,
		"192.168.10.5:2000": &networkConnection{Capability: all, Queue: NewMessageQueue(16)},
		"TCP:x":             &tcpConnection{Capability: all, Queue: NewMessageQueue(16)},
		"BLE:x":             &bleConnection{Capability: all, Queue: NewMessageQueue(16)},
	}
	setSerialHold("/dev/out3")
	defer setSerialHold("")

	var got []string
	for _, target := range rbcmdTargets() {
		got = append(got, fmt.Sprintf("%s|%s|open %v|held %v|read %v", target.Id, target.Label, target.Open, target.Held, target.ReadBack))
	}
	want := []string{
		"/dev/knob|Knob or RB-12 /dev/knob|open false|held false|read false",
		"/dev/out1|Serial output /dev/out1|open true|held false|read true",
		"/dev/out2|Serial output /dev/out2|open true|held false|read false",
		"/dev/out3|Serial output /dev/out3|open false|held true|read false",
		"/dev/ttyACM2|Remote sensor /dev/ttyACM2|open false|held false|read false",
		"/dev/ttyACM3|Remote sensor /dev/ttyACM3|open false|held false|read false",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("targets\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if err := targetNamed(t, "/dev/out1").write([]byte(commandLight)); err != nil {
		t.Fatal(err)
	}
	for name, conn := range clientConnections {
		var want []string
		if name == "/dev/out1" {
			want = []string{commandLight}
		}
		if got := queuedLines(conn); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// A command is the first of a full queue, and one that waited more than 2 s never leaves.
// Covers: RB-HLR-CMD-010
func TestCommandOvertakesAndExpires(t *testing.T) {
	if !inChild(t) {
		return
	}
	now := withDevices(t)
	noteSerialOutput("/dev/out1")
	out := &serialConnection{Capability: NETWORK_FLARM_NMEA, Queue: NewMessageQueue(64)}
	clientConnections = map[string]connection{"/dev/out1": out}
	fill := func() {
		for i := 0; i < 200; i++ {
			out.Queue.Put(int32(i%5-3), time.Minute, []byte("$GPRMC*00\r\n"))
		}
	}
	fill()
	target := targetNamed(t, "/dev/out1")
	target.write([]byte(commandLight))
	fill()
	if got := string(collectMessages(out)); !strings.HasPrefix(got, commandLight) {
		t.Errorf("a full queue sends %.40q first, want the command", got)
	}
	target.write([]byte(commandLight))
	stratuxClock.Time = now.Add(1900 * time.Millisecond)
	if data, _ := out.Queue.PeekFirst(); string(data.([]byte)) != commandLight {
		t.Errorf("after 1.9 s the first is %q, want the command", data)
	}
	stratuxClock.Time = now.Add(2100 * time.Millisecond)
	for data, _ := out.Queue.PopFirst(); data != nil; data, _ = out.Queue.PopFirst() {
		if string(data.([]byte)) == commandLight {
			t.Fatal("a command is sent 2.1 s late")
		}
	}
}

// A port RB-01 reads takes a command too, while its data go on. A device that has stopped
// reading holds up nothing: the write fails, and the port is given up when a firmware install wants it.
// Covers: RB-HLR-CMD-010
func TestCommandToAPortThatIsRead(t *testing.T) {
	if !inChild(t) {
		return
	}
	master, slave := openPty(t)
	stuckMaster, stuck := openPty(t)
	now, begin := withDevices(t), time.Now()
	globalSettings.AttitudeSerialInDevice = slave
	globalSettings.RemoteSensorDevices = []RemoteSensorDevice{{Device: stuck}}
	go attitudeSerialManager()
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(8 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("not in 8 s: " + what)
			}
			stratuxClock.Time = now.Add(time.Since(begin)) // a port silent for 2.5 s is opened again
		}
	}
	until("both ports open", func() bool { return targetNamed(t, slave).Open && targetNamed(t, stuck).Open })

	line := make(chan string)
	go func() {
		buf := make([]byte, 256)
		n, _ := master.Read(buf)
		line <- string(buf[:n])
	}()
	if err := targetNamed(t, slave).write([]byte(commandLight)); err != nil {
		t.Fatal(err)
	}
	if got := <-line; got != commandLight {
		t.Errorf("on the wire %q, want %q", got, commandLight)
	}

	start, refused := time.Now(), 0
	target := targetNamed(t, stuck)
	for i := 0; i < 10000; i++ {
		if target.write([]byte(commandLight)) != nil {
			refused++
		}
	}
	if took := time.Since(start); refused == 0 || took > time.Second {
		t.Errorf("10000 writes to a device that does not read: %d refused, %v", refused, took)
	}
	hello := func(serial string) []byte {
		return []byte(appendNmeaChecksum("$RBDSP,11,,1.2,,"+serial+",,,1,1,,,,,,1,2AF0,esp32c3,RB-11-C3-GY91") + "\r\n")
	}
	heard := func(dev, serial string) func() bool {
		return func() bool {
			device := master
			if dev == stuck {
				device = stuckMaster
			}
			device.Write(hello(serial))
			h, _ := deviceHello(dev, stratuxClock.Time)
			return h.Serial == serial
		}
	}
	until("the first device is still read", heard(slave, "ONE"))
	until("the stuck device is still read", heard(stuck, "TWO"))

	setSerialHold(stuck)
	defer setSerialHold("")
	until("the stuck port is given up", func() bool { return portUser(stuck) == "" && !targetNamed(t, stuck).Open })
	if target.write([]byte(commandLight)) == nil {
		t.Error("a write to a closed port is no error")
	}
	if !targetNamed(t, stuck).Held {
		t.Error("the port of a firmware install is not shown as held")
	}
	until("the other device is still read", heard(slave, "THREE"))
}

// Writes while the port closes: an error, or a line that went; never another file. Run it with -race.
// Covers: RB-HLR-CMD-010
func TestPortWriterCloses(t *testing.T) {
	_, slave := openPty(t)
	w, err := openPortWriter(slave)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for w.write([]byte("x")) == nil {
			}
		}()
	}
	time.Sleep(10 * time.Millisecond)
	w.close()
	w.close()
	wg.Wait()
	if w.write([]byte("x")) == nil {
		t.Error("written after the close")
	}
}

// An $RBCMD that comes in is passed on to nobody, also not behind a sentence that is.
// Covers: RB-HLR-CMD-020
func TestCommandIsNeverPassedOn(t *testing.T) {
	if !inChild(t) {
		return
	}
	now := withDevices(t)
	noteSerialOutput("/dev/out1")
	all := uint8(0xFF)
	clientConnections = map[string]connection{
		"/dev/out1": &serialConnection{Capability: all, Queue: NewMessageQueue(64)},
		"udp":       &networkConnection{Capability: all, Queue: NewMessageQueue(64)},
		"ble":       &bleConnection{Capability: all, Queue: NewMessageQueue(64)},
	}
	apb := strings.TrimSpace(appendNmeaChecksum("$GPAPB,A,A,0.10,R,N,V,V,011,M,DEST,011,M,011,M"))
	command := strings.TrimSpace(commandLight)
	for _, line := range []string{command, apb + command, apb + "\r\n" + command + "\r\n", "$GPAPB," + command, "$PMRRC" + command} {
		bleRemoteWriteCommand(0, 0, []byte(line))
		sendNetFLARM(line+"\n", time.Second, 0) // as the UDP listener does
		handleSerialLine("/dev/ttyACM2", line, now)
		handleSerialMessages("/dev/out1", line, now)
		handleControlLine("/dev/knob", line, now)
	}
	for name, conn := range clientConnections {
		for _, got := range queuedLines(conn) {
			if strings.Contains(got, "RBCMD") {
				t.Errorf("%s was sent %q", name, got)
			}
		}
	}
	bleRemoteWriteCommand(0, 0, []byte(apb))
	if got := queuedLines(clientConnections["/dev/out1"]); !strings.Contains(strings.Join(got, ""), apb) {
		t.Errorf("the approved sentence alone is not passed on: %q", got)
	}
}
