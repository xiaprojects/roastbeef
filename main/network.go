/*
	Copyright (c) 2015-2016 Christopher Young
	Distributable under the terms of The "BSD New" License
	that can be found in the LICENSE file, herein included
	as part of this header.

	network.go: Client networking routines, DHCP lease monitoring, queue management, ICMP monitoring.
*/

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaprojects/serial"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"tinygo.org/x/bluetooth"
)


var clientConnections map[string]connection // UDP out, TCP out, serial out

var dhcpLeases map[string]string
var networkGDL90Chan chan []byte      // For gdl90 web socket
var netMutex *sync.Mutex              // netMutex needs to be locked before accessing dhcpLeases, pingResponse, and outSockets and calling isSleeping() and isThrottled().

var totalNetworkMessagesSent uint32

const (
	NETWORK_DISABLED       = 0
	NETWORK_GDL90_STANDARD = 1
	NETWORK_AHRS_FFSIM     = 2
	NETWORK_AHRS_GDL90     = 4
	NETWORK_FLARM_NMEA     = 8
	NETWORK_POSITION_FFSIM = 16
	NETWORK_RESERVED_FEA32 = 32	
	// Reduced FLARM NMEA for a 9600 baud port: everything NETWORK_FLARM_NMEA
	// carries except the RB slave-display sentences ($RPYL, $RBEMS, $RBCYL,
	// $RBATT, $RBAIR), which alone would fill the port. See sendNetFLARMFull.
	NETWORK_FLARM_NMEA_9600 = 64
	dhcp_lease_file        = "/var/lib/misc/dnsmasq.leases"
	dhcp_lease_dir         = "/var/lib/misc/"
	extra_hosts_file       = "/etc/stratux-static-hosts.conf"
)

var dhcpLeaseDirectoryLastTest time.Time // Last time fsWriteTest() was run on the DHCP lease directory.

// Read the "dnsmasq.leases" file and parse out IP/hostname.
func getDHCPLeases() (map[string]string, error) {
	// Do a write test. Even if we are able to read the file, it may be out of date because there's a fs write issue.
	// Only perform the test once every 5 minutes to minimize writes.
	if stratuxClock.Since(dhcpLeaseDirectoryLastTest) >= 5*time.Minute {
		err := fsWriteTest(dhcp_lease_dir)
		if err != nil {
			addSingleSystemErrorf("fs-write", "Write error on '%s', your EFB may have issues receiving weather and traffic.", dhcp_lease_dir)
		}
		dhcpLeaseDirectoryLastTest = stratuxClock.Time
	}
	dat, err := ioutil.ReadFile(dhcp_lease_file)
	ret := make(map[string]string)

	if err == nil {
		lines := strings.Split(string(dat), "\n")
		for _, line := range lines {
			spaced := strings.Split(line, " ")
			if len(spaced) >= 4 {
				ip := spaced[2]
				host := spaced[3]
				if host == "*" {
					host = ""
				}
				ret[ip] = host
			}
		}
	}

	// Add IP's set through the settings page
	if globalSettings.StaticIps != nil {
		for _, ip := range globalSettings.StaticIps {
			ret[ip] = ""
		}
	}

	// Check kernel ARP table - useful when in client mode. We skip reverse hostname lookup since it can be very slow..
	dat2, err := ioutil.ReadFile("/proc/net/arp")
	if err != nil {
		return ret, nil
	}
	iplines := strings.Split(string(dat2), "\n")
	for _, ipline := range iplines {
		spacedip := strings.Split(ipline, " ")
		if len(spacedip) > 1 {
			ip := spacedip[0]
			if _, contained := ret[ip]; !contained && ip[0] >= '0' && ip[0] <= '2' {
				ret[ip] = ""
			}
		}
	}

	// Added the ability to have static IP hosts stored in /etc/stratux-static-hosts.conf

	dat3, err := ioutil.ReadFile(extra_hosts_file)
	if err != nil {
		return ret, nil
	}

	iplines = strings.Split(string(dat3), "\n")
	block_ip2 := ""
	for _, ipline := range iplines {
		spacedip := strings.Split(ipline, " ")
		if len(spacedip) == 2 {
			// The ip is in block_ip2
			block_ip2 = spacedip[0]
			// the hostname is here
			ret[block_ip2] = spacedip[1]
		}
	}

	return ret, nil
}

func networkOutWatcher() {
	for {
		ch := <-networkGDL90Chan
		gdl90Update.SendJSON(ch)
	}
}

// Monitor serial output channel, send to serial port.
func serialOutWatcher() {
	// Check every 30 seconds for a serial output device.
	serialTicker := time.NewTicker(10 * time.Second)

	//FIXME: This is temporary. Only one serial output device for each protocol for now.
	serialDevs := make([]string, 0)
	for i := 0; i < 10; i++ {
		serialDevs = append(serialDevs, fmt.Sprintf("/dev/serialout%d", i))
		serialDevs = append(serialDevs, fmt.Sprintf("/dev/serialout_nmea%d", i))
		// Improved Serial Output support for different devices
		//serialDevs = append(serialDevs, fmt.Sprintf("/dev/ttyUSB%d", i)) // avoid generic ttyUSB0 which may relay on a peripheral symlink
		//serialDevs = append(serialDevs, fmt.Sprintf("/dev/prolific%d", i))
		// TODO1: find the right path for USB devices
		// TODO2: add into serialConnection structure more detailed mapping function using udevadm info -q property -n {/dev/device}
		// TODO3: unify network.go with gps.go serial discovery
	}

	for {
		select {
		case <-serialTicker.C:
			for _, serialDev := range serialDevs {
				if _, err := os.Stat(serialDev); !os.IsNotExist(err) { // Check if the device file exists.
					var config serialConnection

					// Master is globalSettings.SerialOutputs. Once we connect to one, it will be copied to the active connections map
					if val, ok := globalSettings.SerialOutputs[serialDev]; !ok {
						// Improved Serial Output support for different devices
						// Step 1: Let's the user decide using Web Settings
						proto := uint8(NETWORK_DISABLED)
						// Step 2: Existing installation with serialout
						if strings.Contains(serialDev, "serialout") {
							proto = NETWORK_GDL90_STANDARD
						}
						// Step 3: nmea output 
						if strings.Contains(serialDev, "_nmea") {
							proto = NETWORK_FLARM_NMEA
						}
						if globalSettings.SerialOutputs == nil {
							globalSettings.SerialOutputs = make(map[string]serialConnection)
						}
						globalSettings.SerialOutputs[serialDev] = serialConnection{DeviceString: serialDev, Baud: 38400, Capability: proto, Queue: NewMessageQueue(1024)}
						log.Printf("detected new serial output, setting up now: %s. Default baudrate 38400.\n", serialDev)
						config = globalSettings.SerialOutputs[serialDev]
						noteSerialOutput(serialDev)

						saveSettings()
					} else {
						config = val
						if config.Capability == 0 {
							// Obsolete: using the new Web Settings the user can easily manage and change this
							config.Capability = NETWORK_GDL90_STANDARD // Fix old serial conns that didn't have protocol set
						}
					}

					netMutex.Lock()

					needsConnect := true
					// Disabled Serial Interface; still opened when its input is wanted
					if config.Capability == 0 && !serialInputNeeded(config) {
						needsConnect = false
					}
					if serialHeld(serialDev) { // a firmware install has it (firmware.go)
						needsConnect = false
					}
					if activeConn, ok := clientConnections[serialDev]; ok {
						if !activeConn.IsSleeping() {
							needsConnect = false
						} else {
							go activeConn.Close() // expired/unplugged? async because it might lock..
							delete(clientConnections, serialDev)
						}
					}

					if needsConnect {
						cfg := &serial.Config{Name: config.DeviceString, Baud: config.Baud}
						reading := serialInputNeeded(config)
						if reading {
							cfg.ReadTimeout = serialInputReadTimeout // reads only; writes are unaffected
						}
						p, err := serial.OpenPort(cfg)
						if err != nil {
							log.Printf("serialout port (%s) err: %s\n", config.DeviceString, err.Error())
						} else {
							log.Printf("opened serialout: Name: %s, Baud: %d\n", config.DeviceString, config.Baud)
							// Save the serial port connection.
							tmp := config
							tmp.serialPort = p
							clientConnections[serialDev] = &tmp
							go connectionWriter(&tmp)
							if reading {
								go serialInputReader(&tmp)
							}
						}
					}
					netMutex.Unlock()
				}
			}
		}
	}
}

// Input protocols a serial output port can parse (serialConnection.InputProtocol).
const (
	SERIAL_INPUT_NONE  = 0
	SERIAL_INPUT_RBATT = 1 // $RBATT/$RBAIR from an RB-02 or RB-11: the source SERIAL:<port> (remotesensor.go); $RBEMS/$RBCYL from an RB-11 the EMS data
	// Only $RBDSP and $RBDIA: for a display. An RB-09 prints back all it receives, and RB-01
	// would take its own $RBATT for the data of another device.
	SERIAL_INPUT_MESSAGES = 2
)

// serialInputReadTimeout bounds each read on a port that is read, so the reader
// notices a closed or unplugged port: a read with no timeout holds the fd open
// until the next byte arrives.
const serialInputReadTimeout = 2500 * time.Millisecond

// serialInputMaxLine is the longest line kept while waiting for its end; longer is dropped.
const serialInputMaxLine = 1024

// validSerialDumpFile returns the cleaned path, or "" (off) for an empty or relative one.
func validSerialDumpFile(path string) string {
	if path == "" || !filepath.IsAbs(path) {
		return ""
	}
	return filepath.Clean(path)
}

// validSerialInputProtocol returns p if it is a known input protocol, else SERIAL_INPUT_NONE.
func validSerialInputProtocol(p int) int {
	if p == SERIAL_INPUT_RBATT || p == SERIAL_INPUT_MESSAGES {
		return p
	}
	return SERIAL_INPUT_NONE
}

// serialInputNeeded: a serial output port is read only for a dump file or an input protocol.
func serialInputNeeded(c serialConnection) bool {
	return validSerialDumpFile(c.DumpFile) != "" || validSerialInputProtocol(c.InputProtocol) != SERIAL_INPUT_NONE
}

// serialInputConsume takes one read: appends it to dump (if any) as received, and passes
// each complete line, without its line end, to onLine (if any). pending is the unfinished
// line of the previous reads; the new one is returned.
func serialInputConsume(data, pending []byte, dump io.Writer, onLine func(string)) ([]byte, error) {
	var err error
	if dump != nil {
		_, err = dump.Write(data)
	}
	if onLine == nil {
		return nil, err
	}
	pending = append(pending, data...)
	for {
		i := bytes.IndexByte(pending, '\n')
		if i < 0 {
			break
		}
		onLine(strings.TrimRight(string(pending[:i]), "\r"))
		pending = pending[i+1:]
	}
	if len(pending) > serialInputMaxLine {
		pending = pending[:0]
	}
	return append([]byte(nil), pending...), err
}

// serialInputLoop reads r until it fails with anything but io.EOF, handing each read to
// consume. The serial port returns io.EOF when a read times out with no data; gone() is
// asked then, so a closed or unplugged port (whose reads return EOF at once) ends it.
func serialInputLoop(r io.Reader, gone func() bool, consume func([]byte)) error {
	buf := make([]byte, 1024)
	for {
		start := time.Now()
		n, err := r.Read(buf)
		if n > 0 {
			consume(buf[:n])
		}
		if err == nil {
			continue
		}
		if !errors.Is(err, io.EOF) {
			return err
		}
		if gone() {
			return nil
		}
		// EOF well before the read timeout: hung-up tty; don't spin on it.
		if time.Since(start) < serialInputReadTimeout/2 {
			time.Sleep(100 * time.Millisecond)
		}
	}
}

// serialInputHandler is what takes each line a serial output port receives, by its
// InputProtocol; nil when nothing does.
//
// Requirement: RB-HLR-CMD-110
func serialInputHandler(conn *serialConnection) func(string) {
	dev := conn.DeviceString
	switch validSerialInputProtocol(conn.InputProtocol) {
	case SERIAL_INPUT_RBATT:
		log.Printf("serialout %s: parsing $RBATT/$RBAIR as the source SERIAL:%s, $RBEMS/$RBCYL as EMS data\n", dev, dev)
		return func(line string) { handleSerialLine(dev, line, stratuxClock.Time) }
	case SERIAL_INPUT_MESSAGES:
		log.Printf("serialout %s: reading $RBDSP, $RBDIA and $RBCMD only\n", dev)
		return func(line string) { handleSerialMessages(dev, line, stratuxClock.Time) }
	}
	return nil
}

// serialInputReader reads what a serial output port receives, until the port is closed:
// appended to DumpFile if set, parsed as InputProtocol if set. One per open port that
// serialInputNeeded; serialOutWatcher starts it.
func serialInputReader(conn *serialConnection) {
	port := conn.serialPort
	if port == nil {
		return
	}
	var dump *os.File
	if path := validSerialDumpFile(conn.DumpFile); path != "" {
		err := os.MkdirAll(filepath.Dir(path), 0755)
		if err == nil {
			dump, err = os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0644)
		}
		if err != nil {
			log.Printf("serialout %s: cannot open dump file %s: %s\n", conn.DeviceString, path, err.Error())
			dump = nil
		} else {
			defer dump.Close()
			log.Printf("serialout %s: dumping received data to %s\n", conn.DeviceString, path)
		}
	}
	onLine := serialInputHandler(conn)
	if onLine != nil {
		noteSerialOpened(conn.DeviceString, stratuxClock.Time)
		defer forgetBootText(conn.DeviceString)
	}
	if dump == nil && onLine == nil {
		return
	}
	var dumpWriter io.Writer
	if dump != nil {
		dumpWriter = dump
	}

	var pending []byte
	var total int64
	dumpFailed := false
	err := serialInputLoop(port, func() bool {
		if conn.Queue != nil && conn.Queue.Closed { // set by conn.Close()
			return true
		}
		_, statErr := os.Stat(conn.DeviceString)
		return os.IsNotExist(statErr)
	}, func(data []byte) {
		total += int64(len(data))
		var werr error
		pending, werr = serialInputConsume(data, pending, dumpWriter, onLine)
		if werr != nil && !dumpFailed {
			dumpFailed = true // logged once; the parsing goes on
			log.Printf("serialout %s: writing dump file: %s\n", conn.DeviceString, werr.Error())
		}
	})
	if err != nil && !errors.Is(err, os.ErrClosed) {
		log.Printf("serialout %s: input reader stopped after %d bytes: %s\n", conn.DeviceString, total, err.Error())
	} else {
		log.Printf("serialout %s: input reader stopped after %d bytes\n", conn.DeviceString, total)
	}
}

// TCP port 2000 for Airconnect-like NMEA-Out
func tcpNMEAOutListener() {
	ln, err := net.Listen("tcp", ":2000")
	if err != nil {
		fmt.Println(err)
		return
	}

	for {
		conn, err := ln.Accept()
		if err != nil {
			fmt.Println(err)
			continue
		}
		key := "TCP:" + conn.RemoteAddr().String()

		tcpConn := &tcpConnection{
			conn.(*net.TCPConn),
			NewMessageQueue(1024),
			NETWORK_FLARM_NMEA,
			key,
		}
		netMutex.Lock() // sendMsg() ranges over the map; an unlocked write is a fatal runtime error
		clientConnections[tcpConn.GetConnectionKey()] = tcpConn
		netMutex.Unlock()
		go connectionWriter(tcpConn)
	}
}



/* Server that can be used to feed NMEA data to, e.g. to connect OGN Tracker wirelessly */
func tcpNMEAInListener() {
	ln, err := net.Listen("tcp", ":30011")
	if err != nil {
		log.Print(err.Error())
		return
	}
	for {
		conn, err := ln.Accept()
		if err != nil {
			log.Print(err.Error())
			continue
		}
		go handleNmeaInConnection(conn)
	}	
}
func handleNmeaInConnection(c net.Conn) {
	defer c.Close()
	reader := bufio.NewReader(c)
	// Set to fixed GPS_TYPE_NETWORK in the beginning, to override previous detected NMEA types
	globalStatus.GPS_detected_type = GPS_TYPE_NETWORK
	globalStatus.GPS_NetworkRemoteIp = strings.Split(c.RemoteAddr().String(), ":")[0]
	for {
		globalStatus.GPS_connected = true
		// Keep detected protocol, only ensure type=network
		globalStatus.GPS_detected_type = GPS_TYPE_NETWORK | (globalStatus.GPS_detected_type & 0xf0)
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		processNMEALine(line)
	}
	globalStatus.GPS_connected = false
	globalStatus.GPS_detected_type = 0
	globalStatus.GPS_NetworkRemoteIp = ""
}

// Returns the number of DHCP leases and prints queue lengths.
func getNetworkStats() {
	timer := time.NewTicker(15 * time.Second)

	for {
		<-timer.C
		netMutex.Lock()
		

		var numNonSleepingClients uint

		for k, conn := range clientConnections {
			// only use net conns
			netconn, ok := conn.(*networkConnection)
			if netconn == nil || !ok {
				continue
			}

			if globalSettings.DEBUG {
				queueBytes := 0
				queueDump := netconn.Queue.GetQueueDump(true)
				for _, msg := range queueDump {
					queueBytes += len(msg.([]byte))
				}
				log.Printf("On  %s:%d,  Queue length = %d messages / %d bytes\n", netconn.Ip, netconn.Port, len(queueDump), queueBytes)
			}
			ipAndPort := strings.Split(k, ":")
			if len(ipAndPort) != 2 {
				continue
			}
			// Don't count the ping time if it is the same as stratuxClock epoch.
			// If the client has responded to a ping in the last 15 minutes, count it as "connected" or "recent".
			if !netconn.LastPingResponse.IsZero() && stratuxClock.Since(netconn.LastPingResponse) < 15*time.Minute {
				numNonSleepingClients++
			}
			if !netconn.LastPongResponse.IsZero() && stratuxClock.Since(netconn.LastPongResponse) < 15*time.Minute {
				numNonSleepingClients++
			}
		}

		globalStatus.Connected_Users = numNonSleepingClients

		netMutex.Unlock()
	}
}

// See who has a DHCP lease and make a UDP connection to each of them.
func refreshConnectedClients() {
	validConnections := make(map[string]bool)
	t, err := getDHCPLeases()
	if err != nil {
		log.Printf("getDHCPLeases(): %s\n", err.Error())
		return
	}
	netMutex.Lock()
	defer netMutex.Unlock()

	dhcpLeases = t
	// Client connected that wasn't before.
	for ip, hostname := range dhcpLeases {
		for _, networkOutput := range globalSettings.NetworkOutputs {
			ipAndPort := ip + ":" + strconv.Itoa(int(networkOutput.Port))
			if _, ok := clientConnections[ipAndPort]; !ok {
				log.Printf("client connected: %s:%d (%s).\n", ip, networkOutput.Port, hostname)
				addr, err := net.ResolveUDPAddr("udp", ipAndPort)
				if err != nil {
					log.Printf("ResolveUDPAddr(%s): %s\n", ipAndPort, err.Error())
					continue
				}
				outConn, err := net.DialUDP("udp", nil, addr)
				if err != nil {
					log.Printf("DialUDP(%s): %s\n", ipAndPort, err.Error())
					continue
				}
				clientConnections[ipAndPort] = &networkConnection{
					Conn: outConn,
					Ip: ip,
					Port: networkOutput.Port,
					Capability: networkOutput.Capability,
					Queue: NewMessageQueue(1024),
				}
				go connectionWriter(clientConnections[ipAndPort])
			}
			validConnections[ipAndPort] = true
		}
	}
	// Client that was connected before that isn't.
	for ipAndPort, netconn := range clientConnections {
		if conn, ok := netconn.(*networkConnection); ok {
			if _, valid := validConnections[ipAndPort]; !valid {
				log.Printf("removed connection %s.\n", ipAndPort)
				conn.Queue.Close()
				conn.Conn.Close()
				delete(clientConnections, ipAndPort)
			}
		}
	}
}

func parseBleUuid(uuidStr string) (uuid bluetooth.UUID) {
	if len(uuidStr) == 4 {
		// Assume hex 16 bit
		var val uint64
		val, _ = strconv.ParseUint(uuidStr, 16, 16)
		uuid = bluetooth.New16BitUUID(uint16(val))
	} else {
		uuid, _ = bluetooth.ParseUUID(uuidStr)
	}
	return
}

func bleRemoteWriteCommand(client bluetooth.Connection, offset int, value []byte) {
	// Integration of remote commands via BLE
	nmeaSentence := string(value)
	passthruePrefixes := []string{
		"$PGRMH",
		"$GPVTG",
		"$P3IGGA",
		"$GPRMB",
		"$GPAPB",
		"$PMRRC",
		"$PGRMC"}


	for _, approvedSentence := range passthruePrefixes {
		if strings.HasPrefix(nmeaSentence, approvedSentence) {
			// A sentence RB itself sent in the last second is our own coming
			// back: re-sending it would feed it to every output again, BLE
			// included, and the peer would echo it forever (2026-11-29: 241
			// sentences circulating at 7000 lines/s). sendNetFLARM below
			// records what we forward, so its echo is dropped too.
			if isNmeaLoopBack(nmeaSentence, time.Now()) {
			} else {
				log.Printf("BLE client %d: received %s", client, nmeaSentence)
				if strings.HasPrefix(nmeaSentence, "$GPRMB") {
					parseAndManageGPRMB(nmeaSentence)
				}
				// TODO: correctly dispatch the message
				if !externalSentenceBlocked(nmeaSentence) {
					defer sendNetFLARM(nmeaSentence, time.Second, 0)
				}
				if strings.HasPrefix(nmeaSentence, "$PGRMC") && len(radio.radioData) > 0 {
					// TODO: multi radio...
					index := 0
					newStatus, _ := ParsePMRRCCompact(nmeaSentence, radio.radioData[index])
					if newStatus != nil {
						radio.radioDataMutex.Lock()
						radio.radioData[index].FrequencyActive = newStatus.FrequencyActive
						radio.radioData[index].LabelActive = newStatus.LabelActive
						radio.radioData[index].FrequencyStandby = newStatus.FrequencyStandby
						radio.radioData[index].LabelStandby = newStatus.LabelStandby
						radio.radioData[index].Dual = newStatus.Dual
						globalSettings.Radio = radio.radioData
						statusJSON, _ := json.Marshal(&radio.radioData)
						radio.radioDataMutex.Unlock()
						radioUpdate.Send(statusJSON)
					}
				}
			}
		}
	}
}

// Avoid loopback on BLE: every NMEA sentence RB sends, keyed by its text
// without the line ending, with the time it was last sent. A sentence that
// comes back from a BLE peer within avoidLoopBackWindow is our own echo.
// Keeping only the last sentence per type, as before, let a peer that echoes
// keep a growing ring of older sentences alive.
var avoidLoopBackMap map[string]time.Time
var avoidLoopBackMutex *sync.Mutex
var avoidLoopBackLastPrune time.Time

const avoidLoopBackWindow = time.Second

func nmeaLoopBackKey(msg string) string {
	return strings.TrimRight(msg, "\r\n")
}

// rememberNmeaSent records that msg was sent at now, and forgets entries
// older than the window, at most once per window, so the map stays small.
func rememberNmeaSent(msg string, now time.Time) {
	avoidLoopBackMutex.Lock()
	defer avoidLoopBackMutex.Unlock()
	avoidLoopBackMap[nmeaLoopBackKey(msg)] = now
	if now.Sub(avoidLoopBackLastPrune) >= avoidLoopBackWindow {
		for k, sent := range avoidLoopBackMap {
			if now.Sub(sent) >= avoidLoopBackWindow {
				delete(avoidLoopBackMap, k)
			}
		}
		avoidLoopBackLastPrune = now
	}
}

// isNmeaLoopBack tells whether msg is a sentence RB sent less than the window
// before now.
func isNmeaLoopBack(msg string, now time.Time) bool {
	avoidLoopBackMutex.Lock()
	defer avoidLoopBackMutex.Unlock()
	sent, ok := avoidLoopBackMap[nmeaLoopBackKey(msg)]
	return ok && now.Sub(sent) < avoidLoopBackWindow
}

var bleAdapter = bluetooth.DefaultAdapter
func initBluetooth() {
	if len(globalSettings.BleOutputs) == 0 {
		return
	}
	for {
		if err := bleAdapter.Enable(); err != nil {
			log.Printf("Failed to init BLE adapter: %s", err.Error())
			time.Sleep(5 * time.Second)
		} else {
			break
		}
	}
	services := []bluetooth.UUID{}
	for _, conn := range globalSettings.BleOutputs {
		services = append(services, parseBleUuid(conn.UUIDService))
	}

	adv := bleAdapter.DefaultAdvertisement()
	adv.Configure(bluetooth.AdvertisementOptions{
		LocalName: globalSettings.WiFiSSID,
	})
	if err := adv.Start(); err != nil {
		addSingleSystemErrorf("BLE", "BLE Advertising failed to start: %s", err.Error())
	}
	// TODO: not working if we have multiple GATTs in one service
	for i := range globalSettings.BleOutputs {
		conn := &globalSettings.BleOutputs[i]
		var writeEventHandler bluetooth.WriteEvent = nil
		if i==0 && globalSettings.BleParser_Enabled == true {
			writeEventHandler = bleRemoteWriteCommand
		}
		err := bleAdapter.AddService(&bluetooth.Service{
			UUID: parseBleUuid(conn.UUIDService),
			Characteristics: []bluetooth.CharacteristicConfig {
				{
					Handle: &conn.Characteristic,
					UUID:   parseBleUuid(conn.UUIDGatt),
					Value:  []byte{},
					Flags:  bluetooth.CharacteristicNotifyPermission | bluetooth.CharacteristicReadPermission | bluetooth.CharacteristicWriteWithoutResponsePermission | bluetooth.CharacteristicWritePermission,
					WriteEvent: writeEventHandler,
				},
			},

		})
		if err != nil {
			log.Printf("Failed to bring up BLE Gatt Service %s: %s", conn.UUIDService, err.Error())
			continue
		}
		netMutex.Lock()
		clientConnections[conn.GetConnectionKey()] = conn
		go connectionWriter(conn)
		netMutex.Unlock()
	}
}

func onConnectionClosed(conn connection) {
	if conn == nil {
		return
	}
	netMutex.Lock()
	key := conn.GetConnectionKey()
	delete(clientConnections, key)
	netMutex.Unlock()
}


func collectMessages(conn connection) []byte {
	data := make([]byte, 0)
	maxMsgLen := 0
	for {
		if conn.IsSleeping() || conn.IsThrottled() {
			_, prio := conn.MessageQueue().PeekFirst()
			if conn.IsSleeping() && prio > -10 {
				// If we are sleeping, only send heartbeats do detect a client becoming available
				return data
			}
			if conn.IsThrottled() && prio > 0 {
				// if throttled, only send important stuff (position, status, crucial traffic)
				return data
			}
		}

		newData, _ := conn.MessageQueue().PopFirst()
		if newData == nil {
			return data // no more data to send
		}
		msg := newData.([]byte)
		data = append(data, msg...)
		// So we can estimate if another message fits in
		if len(msg) > maxMsgLen {
			maxMsgLen = len(msg)
		}
		if len(data) + maxMsgLen > conn.GetDesiredPacketSize() {
			// Probably can't fit in another message
			return data
		}
	}
}

func connectionWriter(connection connection) {
	for {
		queue := connection.MessageQueue()
		<-queue.DataAvailable
		for {
			if queue.Closed {
				return
			}

			// Serial: wait until the kernel backlog drains, so messages age (and expire) in our queue, not in the tty buffers
			if paced, ok := connection.(pacedConnection); ok {
				paced.WaitForTxRoom()
				if queue.Closed {
					return
				}
			}

			// Try to send around 1kb of data per packet to reduce IOPS when queue is full
			msg := collectMessages(connection)
			if msg == nil || len(msg) == 0 {
				break // Wait for next time that the DataAvailable channel has more for us
			}
			//fmt.Printf("Sending message bytes %d\n", len(msg))
			paced, isPaced := connection.(pacedConnection)
			written := 0
			for written < len(msg) {
				writtenNow, err := connection.Writer().Write(msg[written:])
				written += writtenNow
				if isPaced && writtenNow > 0 {
					paced.OnWritten(writtenNow)
				}
				if err != nil {
					connection.OnError(err)
					break
				}
			}
			totalNetworkMessagesSent++
			globalStatus.NetworkDataMessagesSent++
			globalStatus.NetworkDataBytesSent += uint64(written)
			//time.Sleep(532 * time.Millisecond)
		}
	}
}


func sendMsg(msg []byte, msgType uint8, maxAge time.Duration, priority int32) {
	if (msgType & NETWORK_GDL90_STANDARD) != 0 {
		// It's a GDL90 message - do ui broadcast.
		networkGDL90Chan <- msg
	}

	netMutex.Lock()
	defer netMutex.Unlock()

	// Push to all UDP, TCP, Serial connections if they support the message
	for _, conn := range clientConnections {
		// Check if this port is able to accept the type of message we're sending.
		if (conn.Capabilities() & msgType) == 0 {
			continue
		}
		conn.MessageQueue().Put(priority, maxAge, msg)
	}
}

func sendGDL90(msg []byte, maxAge time.Duration, priority int32) {
	sendMsg(msg, NETWORK_GDL90_STANDARD, maxAge, priority)
}

func sendXPlane(msg []byte, maxAge time.Duration, priority int32) {
	sendMsg(msg, NETWORK_POSITION_FFSIM, maxAge, priority)
}

// sendNetFLARM sends an NMEA sentence to the full FLARM NMEA outputs and to
// the reduced 9600 baud ones. A sentence sent several times per second, or one
// only a slave display reads, must use sendNetFLARMFull instead, or it fills
// a 9600 port (docs/tech-debt/nmea-serial-out-bandwidth.md).
func sendNetFLARM(msg string, maxAge time.Duration, priority int32) {
	sendNetFLARMTo(msg, NETWORK_FLARM_NMEA|NETWORK_FLARM_NMEA_9600, maxAge, priority)
}

// sendNetFLARMFull sends an NMEA sentence to the full FLARM NMEA outputs only.
func sendNetFLARMFull(msg string, maxAge time.Duration, priority int32) {
	sendNetFLARMTo(msg, NETWORK_FLARM_NMEA, maxAge, priority)
}

// sendNetFLARMTo also sends what a Bluetooth or UDP client gave to pass on, checked by its
// beginning only. A command to a device must not hide behind that: RB-01 sends its own to
// one port (rbcmd_targets.go), and never through here.
//
// Requirement: RB-HLR-CMD-020
func sendNetFLARMTo(msg string, msgType uint8, maxAge time.Duration, priority int32) {
	if strings.Contains(msg, "$RBCMD") {
		return
	}
	rememberNmeaSent(msg, time.Now())
	sendMsg([]byte(msg), msgType, maxAge, priority)
}


func monitorDHCPLeases() {
	timer := time.NewTicker(30 * time.Second)
	for {
		select {
		case <-timer.C:
			refreshConnectedClients()
		}
	}
}

func icmpEchoSender(c *icmp.PacketConn) {
	timer := time.NewTicker(5 * time.Second)
	for {
		<-timer.C
		netMutex.Lock()
		// Collect IPs.
		ips := make(map[string]bool)
		for k, conn := range clientConnections {
			if _, ok := conn.(*networkConnection); ok {
				ipAndPort := strings.Split(k, ":")
				ips[ipAndPort[0]] = true
			}
		}
		// Send to all IPs.
		for ip := range ips {
			wm := icmp.Message{
				Type: ipv4.ICMPTypeEcho, Code: 0,
				Body: &icmp.Echo{
					ID: os.Getpid() & 0xffff, Seq: 1,
					Data: []byte("STRATUX"),
				},
			}
			wb, err := wm.Marshal(nil)
			if err != nil {
				log.Printf("couldn't send ICMP Echo: %s\n", err.Error())
				continue
			}
			if _, err := c.WriteTo(wb, &net.IPAddr{IP: net.ParseIP(ip)}); err != nil {
				log.Printf("couldn't send ICMP Echo: %s\n", err.Error())
				continue
			}
			totalNetworkMessagesSent++
		}
		netMutex.Unlock()
	}
}

func getNetworkConn(ipAndPort string) *networkConnection {
	netMutex.Lock()
	defer netMutex.Unlock()
	if strings.Contains(ipAndPort, ":") {
		if conn, ok := clientConnections[ipAndPort]; ok {
			if netconn, ok := conn.(*networkConnection); ok {
				return netconn;
			}
		}
	}
	return nil
}

func getNetworkConnsByIp(ip string) []*networkConnection {
	netMutex.Lock()
	defer netMutex.Unlock()
	conns := make([]*networkConnection, 0)
	// Search for any connection with the same IP to match ping responses
	for key, conn := range clientConnections {
		if netconn, ok := conn.(*networkConnection); ok {
			if strings.HasPrefix(key, ip) {
				conns = append(conns, netconn)
			}
		}
	}
	return conns
}

func getSerialConns() []*serialConnection {
	netMutex.Lock()
	defer netMutex.Unlock()
	conns := make([]*serialConnection, 0)
	for _, conn := range clientConnections {
		if s, ok := conn.(*serialConnection); ok {
			conns = append(conns, s)
		}
	}
	return conns
}

func closeSerial(dev string) {
	netMutex.Lock()
	defer netMutex.Unlock()
	if conn, ok := clientConnections[dev]; ok {
		delete(clientConnections, dev)
		go conn.Close()
	}
}

// Monitor clients going in/out of sleep mode via ICMP unreachable packets.
func sleepMonitor() {
	c, err := icmp.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		log.Printf("error listening for udp - sending data to all ports for all connected clients. err: %s", err)
		return
	}
	go icmpEchoSender(c)
	defer c.Close()
	for {
		buf := make([]byte, 1500)
		n, peer, err := c.ReadFrom(buf)
		if err != nil {
			log.Printf("%s\n", err.Error())
			continue
		}
		msg, err := icmp.ParseMessage(1, buf[:n])
		if err != nil {
			continue
		}

		ip := peer.String()

		// Look for echo replies, mark it as received.
		if msg.Type == ipv4.ICMPTypeEchoReply {
			for _, conn := range getNetworkConnsByIp(ip) {
				conn.LastPingResponse = stratuxClock.Time
				conn.LastPongResponse = stratuxClock.Time
			}
			continue // No further processing needed.
		}

		// Only deal with ICMP Unreachable packets (since that's what iOS and Android seem to be sending whenever the apps are not available).
		if msg.Type != ipv4.ICMPTypeDestinationUnreachable {
			continue
		}
		// Packet parsing.
		mb, err := msg.Body.Marshal(1)
		if err != nil {
			continue
		}
		if len(mb) < 28 {
			continue
		}

		// The unreachable port.
		port := (uint16(mb[26]) << 8) | uint16(mb[27])
		ipAndPort := ip + ":" + strconv.Itoa(int(port))
		conn := getNetworkConn(ipAndPort)
		if conn != nil {
			conn.LastUnreachable = stratuxClock.Time
		}
	}
}

func networkStatsCounter() {
	timer := time.NewTicker(1 * time.Second)
	var previousNetworkMessagesSent, previousNetworkBytesSent uint64

	for {
		<-timer.C
		globalStatus.NetworkDataMessagesSentLastSec = globalStatus.NetworkDataMessagesSent - previousNetworkMessagesSent
		globalStatus.NetworkDataBytesSentLastSec = globalStatus.NetworkDataBytesSent - previousNetworkBytesSent

		// debug option. Uncomment to log per-second network statistics. Useful for debugging WiFi instability.
		//log.Printf("Network data messages sent: %d total, %d last second.  Network data bytes sent: %d total, %d last second.\n", globalStatus.NetworkDataMessagesSent, globalStatus.NetworkDataMessagesSentLastSec, globalStatus.NetworkDataBytesSent, globalStatus.NetworkDataBytesSentLastSec)

		previousNetworkMessagesSent = globalStatus.NetworkDataMessagesSent
		previousNetworkBytesSent = globalStatus.NetworkDataBytesSent
	}
}


func initNetwork() {
	networkGDL90Chan = make(chan []byte, 1024)
	clientConnections = make(map[string]connection)
	avoidLoopBackMap = make(map[string]time.Time)
	avoidLoopBackMutex = &sync.Mutex{}

	netMutex = &sync.Mutex{}
	refreshConnectedClients()
	go monitorDHCPLeases() // Checks for new UDP connections
	go sleepMonitor()
	go networkStatsCounter()
	go serialOutWatcher() // Check for new Serial connections
	go serialHelloSender() // rbdsp.go
	go networkOutWatcher() // Pushes to websocket
	go tcpNMEAOutListener()
	go tcpNMEAInListener()
	go getNetworkStats()
	go initBluetooth()
}
