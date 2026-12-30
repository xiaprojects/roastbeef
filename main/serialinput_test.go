/*
	serialinput_test.go: the input side of the serial output ports (network.go):
	DumpFile and InputProtocol, read by serialInputReader.
*/

package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/xiaprojects/serial"
)

func TestSerialInputSettings(t *testing.T) {
	paths := map[string]string{
		"":                          "",
		"dump.txt":                  "",
		"logs/serialout0.log":       "",
		"/var/log/serialout0.log":   "/var/log/serialout0.log",
		"/var/log//x/../serial.log": "/var/log/serial.log",
	}
	for in, want := range paths {
		if got := validSerialDumpFile(in); got != want {
			t.Errorf("validSerialDumpFile(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[int]int{-1: 0, 0: 0, 1: 1, 2: 2, 3: 0} {
		if got := validSerialInputProtocol(in); got != want {
			t.Errorf("validSerialInputProtocol(%d) = %d, want %d", in, got, want)
		}
	}
	// The port is read only when its input is wanted.
	for _, c := range []struct {
		conn serialConnection
		want bool
	}{
		{serialConnection{}, false},
		{serialConnection{DumpFile: "relative.log", InputProtocol: 7}, false},
		{serialConnection{DumpFile: "/var/log/x.log"}, true},
		{serialConnection{InputProtocol: SERIAL_INPUT_RBATT}, true},
		{serialConnection{InputProtocol: 2}, true},
	} {
		if got := serialInputNeeded(c.conn); got != c.want {
			t.Errorf("serialInputNeeded(%+v) = %v, want %v", c.conn, got, c.want)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestSerialInputConsume(t *testing.T) {
	// The dump gets every byte as received; the parser gets whole lines, split across
	// reads or several in one, without CR/LF.
	var dump bytes.Buffer
	var lines []string
	onLine := func(l string) { lines = append(lines, l) }
	var pending []byte
	for _, read := range []string{"$RBATT,1", ",2*00\r\n$RB", "ATT,3*00\r\n$X*00\n", "\x00\xffhalf"} {
		pending, _ = serialInputConsume([]byte(read), pending, &dump, onLine)
	}
	if want := "$RBATT,1,2*00\r\n$RBATT,3*00\r\n$X*00\n\x00\xffhalf"; dump.String() != want {
		t.Errorf("dump %q, want %q", dump.String(), want)
	}
	if want := []string{"$RBATT,1,2*00", "$RBATT,3*00", "$X*00"}; strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("lines %q, want %q", lines, want)
	}
	if string(pending) != "\x00\xffhalf" {
		t.Errorf("pending %q, want the unfinished line", pending)
	}

	// A line that never ends is dropped, not grown without bound.
	pending, _ = serialInputConsume(bytes.Repeat([]byte("x"), serialInputMaxLine+1), pending, nil, onLine)
	if len(pending) != 0 {
		t.Errorf("an over-long line is kept: %d bytes", len(pending))
	}

	// A failing dump is reported but the lines still go to the parser.
	lines = nil
	_, err := serialInputConsume([]byte("$A*00\n"), nil, failingWriter{}, onLine)
	if err == nil || len(lines) != 1 {
		t.Errorf("failing dump: err %v, lines %q; want the error and the line", err, lines)
	}

	// Dump only: no line work at all.
	dump.Reset()
	pending, _ = serialInputConsume([]byte("abc"), nil, &dump, nil)
	if dump.String() != "abc" || pending != nil {
		t.Errorf("dump only: dump %q pending %q", dump.String(), pending)
	}
}

// scriptedReader returns its chunks one per Read, each with its error.
type scriptedReader struct {
	chunks []string
	errs   []error
}

func (r *scriptedReader) Read(b []byte) (int, error) {
	if len(r.chunks) == 0 {
		return 0, os.ErrClosed
	}
	n := copy(b, r.chunks[0])
	err := r.errs[0]
	r.chunks, r.errs = r.chunks[1:], r.errs[1:]
	return n, err
}

func TestSerialInputLoop(t *testing.T) {
	// A read timeout surfaces as io.EOF: the loop goes on past it and stops on a real error.
	r := &scriptedReader{
		chunks: []string{"$GPRMC,1", "", "23*00\r\n"},
		errs:   []error{nil, io.EOF, nil},
	}
	var got bytes.Buffer
	err := serialInputLoop(r, func() bool { return false }, func(b []byte) { got.Write(b) })
	if got.String() != "$GPRMC,123*00\r\n" || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("read %q, ended with %v", got.String(), err)
	}
	// A closed or unplugged port ends it at the next timeout.
	r = &scriptedReader{chunks: []string{"abc", ""}, errs: []error{nil, io.EOF}}
	got.Reset()
	err = serialInputLoop(r, func() bool { return true }, func(b []byte) { got.Write(b) })
	if got.String() != "abc" || err != nil {
		t.Fatalf("read %q, ended with %v; want \"abc\", nil", got.String(), err)
	}
}

// openPty returns the master side and the slave's path.
func openPty(t *testing.T) (*os.File, string) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminals here: %v", err)
	}
	var unlock int32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); e != 0 {
		master.Close()
		t.Skipf("unlockpt: %v", e)
	}
	var n uint32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n))); e != 0 {
		master.Close()
		t.Skipf("ptsname: %v", e)
	}
	t.Cleanup(func() { master.Close() })
	return master, "/dev/pts/" + strconv.Itoa(int(n))
}

// End to end on a real tty, opened as serialOutWatcher opens a port that is read: with
// DumpFile and InputProtocol 1 the far end's bytes land in the file unchanged (appended),
// a $RBATT with a good checksum drives the RB-SERIAL source and one with a bad checksum
// does not, the port still takes writes, and closing it ends the reader.
// Covers: RB-HLR-ATT-430
func TestSerialInputReaderDumpsAndParsesRBATT(t *testing.T) {
	if !inChild(t) {
		return
	}
	master, slave := openPty(t)
	attitudeChildState(serialSourceName(slave))
	setAttitudeSources(serialSourceName(slave))
	path := filepath.Join(t.TempDir(), "sub", "serialout_nmea0.log")
	os.MkdirAll(filepath.Dir(path), 0755)
	os.WriteFile(path, []byte("old\n"), 0644)

	p, err := serial.OpenPort(&serial.Config{Name: slave, Baud: 38400, ReadTimeout: serialInputReadTimeout})
	if err != nil {
		t.Fatalf("open %s: %v", slave, err)
	}
	conn := &serialConnection{DeviceString: slave, Baud: 38400, DumpFile: path, InputProtocol: SERIAL_INPUT_RBATT,
		serialPort: p, Queue: NewMessageQueue(16)}
	done := make(chan struct{})
	go func() { serialInputReader(conn); close(done) }()

	good := "$RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96*62\r\n"
	bad := strings.Replace(good, "8.19", "9.19", 1) // checksum no longer matches
	master.Write([]byte(good[:30]))                 // one sentence split across two reads
	time.Sleep(50 * time.Millisecond)
	master.Write([]byte(good[30:]))
	time.Sleep(50 * time.Millisecond)
	master.Write([]byte(bad + "\x00\xff binary"))

	want := "old\n" + good + bad + "\x00\xff binary"
	var got []byte
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if got, _ = os.ReadFile(path); string(got) == want {
			break
		}
	}
	if string(got) != want {
		t.Fatalf("dump file holds %q, want %q", got, want)
	}
	mySituation.muAttitude.Lock()
	pitch := mySituation.AHRSPitch
	r, _ := remoteSnapshot(slave)
	stamped := !r.tiltTime.IsZero()
	mySituation.muAttitude.Unlock()
	if !stamped || pitch != 8.19 {
		t.Fatalf("RB-SERIAL stamped %v, pitch %v; want the good sentence (8.19), not the bad one (9.19)", stamped, pitch)
	}

	if _, err := p.Write([]byte("out\r\n")); err != nil {
		t.Fatalf("write on a port that is read: %v", err)
	}
	conn.Close()
	select {
	case <-done:
	case <-time.After(2 * serialInputReadTimeout):
		t.Fatal("reader still running after the port was closed")
	}
}

// A port read for its messages only (InputProtocol 2) on a real tty: what an RB-09 prints back
// of RB-01's own attitude, air and engine data changes nothing and is not counted, the port is
// no source, and the device's hello and message are taken. Closed, the reader ends.
// Covers: RB-HLR-CMD-110, RB-HLR-CMD-090
func TestSerialInputReaderMessagesOnly(t *testing.T) {
	if !inChild(t) {
		return
	}
	withDevices(t)
	withEMS(t)
	master, slave := openPty(t)
	globalSettings.AttitudeSerialInDevice, globalSettings.RemoteSensorDevices = "", nil
	globalSettings.SerialOutputs = map[string]serialConnection{slave: {DeviceString: slave, InputProtocol: 2}}
	refreshAttitudeSerialOutputs()
	if in := attitudeSerialInputs(); len(in) != 0 || aliasSerialDevice() != "" {
		t.Errorf("sources %v, RB-SERIAL %q; want none", in, aliasSerialDevice())
	}
	p, err := serial.OpenPort(&serial.Config{Name: slave, Baud: 38400, ReadTimeout: serialInputReadTimeout})
	if err != nil {
		t.Fatal(err)
	}
	conn := &serialConnection{DeviceString: slave, InputProtocol: 2, serialPort: p, Queue: NewMessageQueue(16)}
	done := make(chan struct{})
	go func() { serialInputReader(conn); close(done) }()
	situation, engine := mySituation, len(ems.emsData)
	for _, s := range []string{
		"$RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96",
		"$RBAIR,26.8154,29.92124,,-750,180,,", "$RBEMS,2450,28,85,62,90,-15,3,45,44,12.6", "$RBCYL,145,140,138,140,612,630,640,655",
		"$RBCMD,LIGHT,60", "$GPRMC,120000,A,4400.000,N,01100.000,E,100.0,090.0,301226,,,A",
	} {
		master.Write([]byte("Slave Data: " + appendNmeaChecksum(s) + "\r\n"))
	}
	master.Write([]byte(helloRB01 + "\r\nI (99) RB09: " + helloRB02 + "\r\n" + appendNmeaChecksum("$RBDIA,1,MAG,no compass chip") + "\r\n"))
	for end := time.Now().Add(3 * time.Second); len(queued()) == 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
	}
	if a := queued(); len(a) != 1 || a[0].Title != "MAG: no compass chip" {
		t.Errorf("alerts %+v; want the message of the device only", a)
	}
	if h, ok := deviceHello(slave, stratuxClock.Time); !ok || h.Product != 2 || h.Version != "1.7.5" {
		t.Errorf("the device is %+v (%v); want the RB-02 of its hello", h, ok)
	}
	if mySituation.AHRSPitch != situation.AHRSPitch || mySituation.BaroPressureAltitude != situation.BaroPressureAltitude ||
		mySituation.GPSLatitude != situation.GPSLatitude || len(ems.emsData) != engine {
		t.Error("data printed back was taken for the data of a device")
	}
	if r, known := remoteSnapshot(slave); known {
		t.Errorf("the port has a sensor record: %+v", r)
	}
	conn.Close()
	select {
	case <-done:
	case <-time.After(2 * serialInputReadTimeout):
		t.Fatal("reader still running after the port was closed")
	}
}

// Dump only (InputProtocol 0): the bytes are kept and nothing is parsed, so even a good
// $RBATT leaves the RB-SERIAL source unfed.
func TestSerialInputReaderDumpOnly(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState(ATT_SRC_RBSERIAL)
	master, slave := openPty(t)
	path := filepath.Join(t.TempDir(), "dump.log")
	p, err := serial.OpenPort(&serial.Config{Name: slave, Baud: 38400, ReadTimeout: serialInputReadTimeout})
	if err != nil {
		t.Fatal(err)
	}
	conn := &serialConnection{DeviceString: slave, DumpFile: path, serialPort: p, Queue: NewMessageQueue(16)}
	done := make(chan struct{})
	go func() { serialInputReader(conn); close(done) }()
	good := "$RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96*62\r\n"
	master.Write([]byte(good))
	var got []byte
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if got, _ = os.ReadFile(path); string(got) == good {
			break
		}
	}
	if string(got) != good {
		t.Fatalf("dump %q, want %q", got, good)
	}
	if r, _ := remoteSnapshot(slave); !r.tiltTime.IsZero() {
		t.Fatal("a dump-only port fed the RB-SERIAL source")
	}
	conn.Close()
	<-done
}

func TestSerialInputReaderOffWithNothingWanted(t *testing.T) {
	// No dump file and no protocol: the reader returns at once.
	conn := &serialConnection{DeviceString: "/dev/null", DumpFile: "relative.log", InputProtocol: 5}
	done := make(chan struct{})
	go func() { serialInputReader(conn); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("reader did not return")
	}
}
