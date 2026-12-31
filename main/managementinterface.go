/*
	Copyright (c) 2015-2016 Christopher Young
	Distributable under the terms of The "BSD New" License
	that can be found in the LICENSE file, herein included
	as part of this header.

	managementinterface.go: Web interfaces (JSON and websocket), web server for web interface HTML.
*/

package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"math"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"
	"unicode"

	_ "github.com/mattn/go-sqlite3"

	humanize "github.com/dustin/go-humanize"
	"golang.org/x/net/websocket"

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/common"
)

type SettingMessage struct {
	Setting string `json:"setting"`
	Value   bool   `json:"state"`
}

type MbTileConnectionCacheEntry struct {
	Path     string
	Conn     *sql.DB
	Metadata map[string]string
	fileTime time.Time
}

func (this *MbTileConnectionCacheEntry) IsOutdated() bool {
	file, err := os.Stat(this.Path)
	if err != nil {
		return true
	}
	modTime := file.ModTime()
	return modTime != this.fileTime
}

func NewMbTileConnectionCacheEntry(path string, conn *sql.DB) *MbTileConnectionCacheEntry {
	file, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return &MbTileConnectionCacheEntry{path, conn, nil, file.ModTime()}
}

var mbtileCacheLock = sync.Mutex{}
var mbtileConnectionCache = make(map[string]MbTileConnectionCacheEntry)

// Weather updates channel.
var weatherUpdate *uibroadcaster
var trafficUpdate *uibroadcaster
var radarUpdate *uibroadcaster
var gdl90Update *uibroadcaster
var emsUpdate *uibroadcaster
var bridgeFloatUpdate *uibroadcaster
var bridgeStringUpdate *uibroadcaster

/*
	Keypad Feature
	- Websocket
*/
// Keypad WS
var keypadUpdate *uibroadcaster

// Keypad WS Code. Keys and voice commands go out, the heartbeats of the displays come in
func handleKeypadWS(conn *websocket.Conn) {
	keypadUpdate.AddSocket(conn)
	readDisplaySocket(conn)
}

/*
	Alerts Feature
	- Websocket
	- Dispatcher for websocket
	- GetAlerts API
*/
// Alerts WS
var alertUpdate *uibroadcaster

// Alerts WS Code
func handleAlertsWS(conn *websocket.Conn) {
	alertUpdate.AddSocket(conn)
	waitSocketClosed(conn)
}

/*
waitSocketClosed().

	Block until the browser closes the socket. The handler returning closes it
	on the server side, and the broadcaster drops it at its next failed write
*/
func waitSocketClosed(conn *websocket.Conn) {
	buf := make([]byte, 512)
	for {
		if _, err := conn.Read(buf); err != nil {
			return
		}
	}
}

/*
Alerts list WS - /alerts/ws

	The whole list as /getAlerts answers it: once on connect, then on every change
	(new alert, Active going on or off, the end of an active alert moving).
	/alerts still carries each new alert alone, for its sound and balloon
*/
var alertsListUpdate *uibroadcaster

// One pending change wakes alertsListSender, more changes meanwhile are one message
var alertsListChanged = make(chan struct{}, 1)

// An active condition moves its end every time it is seen, several times a second
// for an engine rule: the list goes out at most this often
const ALERTS_LIST_MIN_INTERVAL = 500 * time.Millisecond

/*
notifyAlertsListChanged().

	Called by alerts.go on every change of alertsData, never blocks
*/
func notifyAlertsListChanged() {
	select {
	case alertsListChanged <- struct{}{}:
	default:
	}
}

// The list as JSON, nil if it does not marshal
func alertsListJSON() []byte {
	alerts.alertsDataMutex.Lock()
	defer alerts.alertsDataMutex.Unlock()
	statusJSON, err := json.Marshal(&alerts.alertsData)
	if err != nil {
		log.Printf("alerts list: %s", err)
		return nil
	}
	return statusJSON
}

func alertsListSender() {
	for range alertsListChanged {
		if statusJSON := alertsListJSON(); statusJSON != nil {
			alertsListUpdate.Send(statusJSON)
		}
		time.Sleep(ALERTS_LIST_MIN_INTERVAL)
	}
}

func handleAlertsListWS(conn *websocket.Conn) {
	// Added first: a change between the two is sent twice rather than lost
	alertsListUpdate.AddSocket(conn)
	if statusJSON := alertsListJSON(); statusJSON != nil {
		conn.Write(statusJSON)
	}
	waitSocketClosed(conn)
}

// AJAX call - /getAlerts. Responds with current Alerts status
func handleAlertsRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	if statusJSON := alertsListJSON(); statusJSON != nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
	}
}

// AJAX call - /putAlerts. Append Alerts from external system like EMS
func handleAlertsPutRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)

	parts := strings.Split(r.RequestURI, "/")
	log.Printf("%s %d", r.RequestURI, len(parts))

	if len(parts) < 3 {
		return
	}
	idx := len(parts) - 1
	alertId, err := strconv.Atoi(parts[idx])

	if err == nil {
		log.Printf("Push Alert %d", alertId)
		alerts.pushEvent(Alert{Type: alertId, Title: fmt.Sprintf(""), Timestamp: time.Now()})
	} else {
		log.Printf("Push Alert Error %d", alertId)
		log.Printf("%s %d", r.RequestURI, len(parts))
	}
}


/*
Alerts REST - POST /alert

	An external service raises an alert, or updates one it raised:

	  {"Type": 15, "Title": "CHT red 225", "Active": true}  raises a new alert
	  {"Id": 10152233, "Active": false}                     updates the alert with that Id

	Tts, optional on a new alert, is the text a voice client speaks: absent, the mapping
	Text of the type; "" keeps this alert silent; text is cut at ALERT_TITLE_MAX_LEN runes.
	With Alerts_Tts off every alert has Tts "". An update ignores it

	A body with an Id is an update, Id 0 included, as in pushEvent(). The answer is
	{"Id": n}: keep it to update the alert. A new alert goes out on /alerts, with its
	sound and balloon, and every change on /alerts/ws.
	400 for a body that does not parse or a type the mapping does not define,
	404 for an Id that is not in the list, 405 for anything but POST
*/
type AlertRequest struct {
	Id     *int
	Type   *int
	Title  string
	Active bool
	Tts    *string
}

// An external service has no business filling the list with essays
const ALERT_TITLE_MAX_LEN = 128

// cutRunes is s cut at max runes
func cutRunes(s string, max int) string {
	if runes := []rune(s); len(runes) > max {
		return string(runes[:max])
	}
	return s
}

func handleAlertPost(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		http.Error(w, `{"Error":"POST only"}`, http.StatusMethodNotAllowed)
		return
	}
	var request AlertRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&request); err != nil {
		http.Error(w, `{"Error":"the body is not an alert"}`, http.StatusBadRequest)
		return
	}
	var id int
	if request.Id != nil {
		id = alerts.pushEvent(Alert{Id: *request.Id, Active: request.Active})
		if id == -1 {
			http.Error(w, `{"Error":"no alert with this Id"}`, http.StatusNotFound)
			return
		}
	} else {
		if request.Type == nil || !alertTypeDefined(*request.Type) {
			http.Error(w, `{"Error":"Type is not a defined event type"}`, http.StatusBadRequest)
			return
		}
		event := Alert{Type: *request.Type, Title: cutRunes(request.Title, ALERT_TITLE_MAX_LEN), Active: request.Active, Timestamp: time.Now()}
		if request.Tts != nil {
			event = event.withTts(cutRunes(*request.Tts, ALERT_TITLE_MAX_LEN))
		}
		id = alerts.pushEvent(event)
		if id == -1 {
			http.Error(w, `{"Error":"the alert function is not ready"}`, http.StatusServiceUnavailable)
			return
		}
	}
	fmt.Fprintf(w, "{\"Id\":%d}\n", id)
}

// Alerts Feature End Code

func handleGDL90WS(conn *websocket.Conn) {
	// Subscribe the socket to receive updates.
	gdl90Update.AddSocket(conn)

	// Connection closes when function returns. Since uibroadcast is writing and we don't need to read anything (for now), just keep it busy.
	for {
		buf := make([]byte, 1024)
		_, err := conn.Read(buf)
		if err != nil {
			break
		}
		if buf[0] != 0 { // Dummy.
			continue
		}
		time.Sleep(1 * time.Second)
	}
}

// Situation updates channel.
var situationUpdate *uibroadcaster

// Raw weather (UATFrame packet stream) update channel.
var weatherRawUpdate *uibroadcaster

/*
The /weather websocket sends each weather text report (WeatherMessage, gen_gdl90.go) as it is
received, from then on: nothing is buffered, so a client that connects later sees only the
reports received after it connected. Reports come from the UAT uplink (FIS-B text, Source
"UAT") and from every /wx/metar and /wx/taf answer (main/wx.go), so a page asks for internet
weather over REST and reads it here like FIS-B.
*/
func handleWeatherWS(conn *websocket.Conn) {
	// Subscribe the socket to receive updates.
	weatherUpdate.AddSocket(conn)

	// Connection closes when function returns. Since uibroadcast is writing and we don't need to read anything (for now), just keep it busy.
	for {
		buf := make([]byte, 1024)
		_, err := conn.Read(buf)
		if err != nil {
			break
		}
		if buf[0] != 0 { // Dummy.
			continue
		}
		time.Sleep(1 * time.Second)
	}
}

func handleJsonIo(conn *websocket.Conn) {
	trafficMutex.Lock()
	for _, traf := range traffic {
		if !traf.Position_valid { // Don't send unless a valid position exists.
			continue
		}
		trafficJSON, _ := json.Marshal(&traf)
		conn.Write(trafficJSON)
	}
	// Subscribe the socket to receive updates.
	trafficUpdate.AddSocket(conn)
	radarUpdate.AddSocket(conn)
	weatherRawUpdate.AddSocket(conn)
	situationUpdate.AddSocket(conn)

	trafficMutex.Unlock()

	// Connection closes when function returns. Since uibroadcast is writing and we don't need to read anything (for now), just keep it busy.
	for {
		buf := make([]byte, 1024)
		_, err := conn.Read(buf)
		if err != nil {
			break
		}
		if buf[0] != 0 { // Dummy.
			continue
		}
		time.Sleep(1 * time.Second)
	}
}

// Helper to fetch traffics with HTTP Get Method
func handleTrafficRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	trafficArray := make([]TrafficInfo, 0)
	trafficMutex.Lock()

	for _, traf := range traffic {
		if !traf.Position_valid { // Don't send unless a valid position exists.
			continue
		}
		trafficArray = append(trafficArray, traf)
	}
	trafficJSON, err := json.Marshal(&trafficArray)
	trafficMutex.Unlock()

	if err == nil {
		fmt.Fprintf(w, "%s\n", trafficJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
		log.Printf("%s", err)
	}
}

// Works just as weather updates do.

func handleTrafficWS(conn *websocket.Conn) {
	trafficMutex.Lock()
	for _, traf := range traffic {
		if !traf.Position_valid { // Don't send unless a valid position exists.
			continue
		}
		trafficJSON, _ := json.Marshal(&traf)
		conn.Write(trafficJSON)
	}
	// Subscribe the socket to receive updates.
	trafficUpdate.AddSocket(conn)
	trafficMutex.Unlock()

	// Connection closes when function returns. Since uibroadcast is writing and we don't need to read anything (for now), just keep it busy.
	for {
		buf := make([]byte, 1024)
		_, err := conn.Read(buf)
		if err != nil {
			break
		}
		if buf[0] != 0 { // Dummy.
			continue
		}
		time.Sleep(1 * time.Second)
	}
}

func handleRadarWS(conn *websocket.Conn) {
	trafficMutex.Lock()
	// Subscribe the socket to receive updates. Not necessary to send old traffic
	radarUpdate.AddSocket(conn)
	trafficMutex.Unlock()

	radarUpdate.SendJSON(globalSettings)

	// Connection closes when function returns. Since uibroadcast is writing and we don't need to read anything (for now), just keep it busy.
	for {
		buf := make([]byte, 1024)
		_, err := conn.Read(buf)
		if err != nil {
			break
		}
		if buf[0] != 0 { // Dummy.
			continue
		}
		time.Sleep(1 * time.Second)
	}
}

func handleStatusWS(conn *websocket.Conn) {
	//	log.Printf("Web client connected.\n")

	timer := time.NewTicker(1 * time.Second)
	for {
		// The below is not used, but should be if something needs to be streamed from the web client ever in the future.
		/*		var msg SettingMessage
				err := websocket.JSON.Receive(conn, &msg)
				if err == io.EOF {
					break
				} else if err != nil {
					log.Printf("handleStatusWS: %s\n", err.Error())
				} else {
					// Use 'msg'.
				}
		*/

		// Send status.
		update, _ := json.Marshal(&globalStatus)
		_, err := conn.Write(update)

		if err != nil {
			//			log.Printf("Web client disconnected.\n")
			break
		}
		<-timer.C
	}
}

func handleSituationWS(conn *websocket.Conn) {
	timer := time.NewTicker(100 * time.Millisecond)
	for {
		if situationJSON, err := situationMessage(); err == nil { // main/situationcopy.go
			if _, err := conn.Write(situationJSON); err != nil {
				break
			}
		}
		<-timer.C

	}

}



/***
 * SwitchBoard REST API Start
 */
 func handleSwitchBoardGet(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "{}\n")
}
func handleSwitchBoardDelete(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "{}\n")
}

/***
 * handleSwitchBoardPut: this method will directly invoke a Command in Sync without keeping the result
 * TODO: to be removed in the future
 */
func handleSwitchBoardPut(w http.ResponseWriter, r *http.Request) {
		decoder := json.NewDecoder(r.Body)
		var msg switchModel
		err := decoder.Decode(&msg)
		if err == io.EOF {
			http.Error(w, err.Error(), 500)
			return
	
		} else if err != nil {
			log.Printf("%s", err)
			http.Error(w, err.Error(), 500)
			return
	
		} else {
			if(msg.Type==SW_TYPE_CMD){
				msg.EpochStart = time.Now().Unix()
				msg.Status = switchBoard.executeCommandLine(msg.Uri)
				msg.EpochFinish = time.Now().Unix()
				statusJSON, err := json.Marshal(&msg)
				if err == nil {
					fmt.Fprintf(w, "%s\n", statusJSON)
				} else {
					fmt.Fprintf(w, "{}\n")
					log.Printf("%s", err)
				}
			} else {
				http.Error(w, err.Error(), 500)
				return
			}
		}
}

func handleSwitchBoardPost(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.RequestURI, "/")
	log.Printf("%s %d", r.RequestURI, len(parts))

	if len(parts) < 3 {
		return
	}
	idx := len(parts) - 1
	switchId, err := strconv.Atoi(parts[idx])
	log.Printf("Command to start %d", switchId)

	if(err != nil){
		http.Error(w, err.Error(), 500)
		return
	}
	// TODO: Mutex
	if(switchId<0 || switchId>= len(globalSettings.Switches)){
		http.Error(w, err.Error(), 500)
		return
	} else {
		var msg = globalSettings.Switches[switchId]
		if(msg.Type==SW_TYPE_CMD){
			msg.EpochStart = time.Now().Unix()
			msg.Status = SW_STATUS_RUNNING
			
			err2 := switchBoard.forkCommand(msg,switchId)
			msg.EpochFinish = time.Now().Unix()
			if err2 == nil {
			} else {
				msg.Status = SW_STATUS_FINISH_2
				
			}

			globalSettings.Switches[switchId] = msg
			statusJSON, _ := json.Marshal(&msg)
			fmt.Fprintf(w, "%s\n", statusJSON)
		} else {
			// Only Bash commands are supported
			msg.Status = SW_STATUS_FINISH_2
			msg.EpochStart = time.Now().Unix()
			msg.EpochFinish = time.Now().Unix()
			globalSettings.Switches[switchId] = msg
			statusJSON, _ := json.Marshal(&msg)
			fmt.Fprintf(w, "%s\n", statusJSON)
		}
	}
}

func handleSwitchBoardRest(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, DELETE, PUT, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// for an OPTION method request, we return header without processing.
	// this insures we are recognized as supporting cross-domain AJAX REST calls

	if r.Method == "GET" {
		handleSwitchBoardGet(w, r)
	}

	if r.Method == "DELETE" {
		handleSwitchBoardDelete(w, r)
	}

	if r.Method == "PUT" {
		handleSwitchBoardPut(w, r)
	}

	if r.Method == "POST" {
		handleSwitchBoardPost(w, r)
	}
}

/***
 * SwitchBoard REST API End
 */

/***
 * Remote Keypad and Voice Recognition API
 *
 */
func handleRemoteRequest(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, DELETE, PUT, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// for an OPTION method request, we return header without processing.
	// this insures we are recognized as supporting cross-domain AJAX REST calls

	if r.Method == "GET" {
	}

	if r.Method == "DELETE" {
	}

	if r.Method == "PUT" {
		handleRemotePut(w, r)
	}

	if r.Method == "POST" {
	}
}

func handleRemotePut(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)

	var msg KeyEvent
	err := decoder.Decode(&msg)
	if err == io.EOF {

	} else if err != nil {
		log.Printf("handleRemotePut:error: %s\n", err.Error())
	} else {
		keypadUpdate.SendJSON(msg)
	}
	fmt.Fprintf(w, "{}\n")
}


/***
 * Timers REST API Start
 */
func handleTimersGet(w http.ResponseWriter, r *http.Request) {
	timers.timersDataMutex.Lock()
	statusJSON, err := json.Marshal(&timers.timersData)
	timers.timersDataMutex.Unlock()
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
		log.Printf("%s", err)
	}
}
func handleTimersDelete(w http.ResponseWriter, r *http.Request) {

	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 3 {
		http.Error(w, `{"Error":"DELETE /timers/<index>"}`, http.StatusBadRequest)
		return
	}
	timerId, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil || timerId < 0 {
		http.Error(w, `{"Error":"the index is not a number"}`, http.StatusBadRequest)
		return
	}
	log.Printf("Timer delete %d", timerId)
	timers.timersDataMutex.Lock()
	deleted := len(timers.timersData) > timerId
	if deleted {
		timers.timersData = append(timers.timersData[:timerId], timers.timersData[timerId+1:]...)
	}
	statusJSON, err := json.Marshal(&timers.timersData)
	timers.timersDataMutex.Unlock()
	if deleted {
		notifyTimersChanged()
	}
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
		log.Printf("%s", err)
	}
}
func handleTimersPut(w http.ResponseWriter, r *http.Request) {
	timers.timersDataMutex.Lock()
	timers.timersData = append(timers.timersData, SingleTimer{0, 0, false, false})
	statusJSON, err := json.Marshal(&timers.timersData)
	timers.timersDataMutex.Unlock()
	notifyTimersChanged()
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
		log.Printf("%s", err)
	}
}
func handleTimersPost(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)

	var msg map[int]SingleTimer
	err := decoder.Decode(&msg)
	if err == io.EOF {

	} else if err != nil {
		log.Printf("handleTimersSetRequest:error: %s\n", err.Error())
	} else {
		changed := false
		timers.timersDataMutex.Lock()
		for key, thisTimer := range msg {
			if key >= 0 && len(timers.timersData) > key {
				timers.timersData[key].CountDown = thisTimer.CountDown
				timers.timersData[key].Status = thisTimer.Status
				timers.timersData[key].Epoch = thisTimer.Epoch
				timers.timersData[key].Fired = thisTimer.Fired
				changed = true
			}
		}
		timers.timersDataMutex.Unlock()
		if changed {
			notifyTimersChanged()
		}
	}
}

func handleTimersRest(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, DELETE, PUT, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// for an OPTION method request, we return header without processing.
	// this insures we are recognized as supporting cross-domain AJAX REST calls
	// AJAX call - /getTimers. Responds with current CameraSources
	if r.Method == "GET" {
		handleTimersGet(w, r)
	}

	if r.Method == "DELETE" {
		handleTimersDelete(w, r)
	}

	if r.Method == "PUT" {
		handleTimersPut(w, r)
	}

	if r.Method == "POST" {
		handleTimersPost(w, r)
	}
}

/***
 * Timers REST API End
 */

// settingsFloatArray copies a JSON array from /setSettings into a fixed-size
// float slice. It returns false, leaving dst untouched, if the value is not an
// array of exactly len(dst) numbers.
func settingsFloatArray(val interface{}, dst []float64) bool {
	arr, ok := val.([]interface{})
	if !ok || len(arr) != len(dst) {
		return false
	}
	tmp := make([]float64, len(dst))
	for i, v := range arr {
		f, ok := v.(float64)
		if !ok {
			return false
		}
		tmp[i] = f
	}
	copy(dst, tmp)
	return true
}

/***
 * Magnetometer REST API Start
 */
func handleMagnetometerGet(w http.ResponseWriter, r *http.Request) {
	MagnetometerDataMutex.Lock()
	statusJSON, err := json.Marshal(&mySituation.Magnetometer)
	MagnetometerDataMutex.Unlock()
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
	}
}

func handleMagnetometerDelete(w http.ResponseWriter, r *http.Request) {
	globalSettings.MagCalibration.CalibrationReset()
	mySituation.Magnetometer.CalibrationReset()
	// Do not saveSettings()
	MagnetometerDataMutex.Lock()
	statusJSON, err := json.Marshal(&mySituation.Magnetometer)
	MagnetometerDataMutex.Unlock()
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
	}
}


func handleMagnetometerPut(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)
	var msg MagnetometerData
	err := decoder.Decode(&msg)
	if err == io.EOF {

	} else if err != nil {
		log.Printf("handleMagnetometerPost:error: %s\n", err.Error())
	} else {
		storeMagCalibration(msg)
		saveSettings()
	}
	statusJSON, err := json.Marshal(&globalSettings.MagCalibration)
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
		log.Printf("%s", err)
	}
}



func handleMagnetometerPost(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)
	var msg MagnetometerData
	err := decoder.Decode(&msg)
	if err == io.EOF {

	} else if err != nil {
		log.Printf("handleMagnetometerPost:error: %s\n", err.Error())
	} else {
		mySituation.muAttitude.Lock() // before MagnetometerDataMutex, as the sensor loop nests them
		MagnetometerDataMutex.Lock()
		if msg.Calibrating && !mySituation.Magnetometer.Calibrating {
			magCalPrevious = mySituation.Magnetometer
			magCalReadings = common.MagCollector{}
		}
		mySituation.Magnetometer = msg

		// The same condition as sensorAttitudeSender() (RB-HLR-HDG-090)
		if !magBodyField().Valid {
			mySituation.Magnetometer.Heading = ahrs.Invalid
			mySituation.MagBody.Valid = false
			invalidateInternalHeadingLocked()
		} else {

				magHeading := HeadingFromMag(mySituation.AHRSPitch,
					mySituation.AHRSRoll,
					mySituation.Magnetometer.X,
					mySituation.Magnetometer.Y,
					mySituation.Magnetometer.Z,
					mySituation.Magnetometer.MagMinX,mySituation.Magnetometer.MagMaxX,
					mySituation.Magnetometer.MagMinY,mySituation.Magnetometer.MagMaxY,
					mySituation.Magnetometer.MagMinZ,mySituation.Magnetometer.MagMaxZ,
					mySituation.Magnetometer.Offset,
					true, // must match sensorAttitudeSender(), or the preview lies
					internalMagHeading)
				mySituation.Magnetometer.Heading = magHeading
				setInternalHeadingLocked(magHeading, false, time.Time{})
		}

		MagnetometerDataMutex.Unlock()
		mySituation.muAttitude.Unlock()
	}

	MagnetometerDataMutex.Lock()
	statusJSON, err := json.Marshal(&mySituation.Magnetometer)
	MagnetometerDataMutex.Unlock()
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
		log.Printf("%s", err)
	}
}


 func handleMagnetometerRest(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, DELETE, PUT, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	if r.Method == "GET" {
		handleMagnetometerGet(w, r)
	}

	if r.Method == "DELETE" {
		handleMagnetometerDelete(w, r)
	}

	if r.Method == "PUT" {
		handleMagnetometerPut(w, r)
	}

	if r.Method == "POST" {
		handleMagnetometerPost(w, r)
	}
}

/***
 * Autopilot REST API
 */
// Autopilot WS
var autopilotUpdate *uibroadcaster

// Autopilot WS Code
func handleAutopilotWS(conn *websocket.Conn) {
	autopilotUpdate.AddSocket(conn)
	waitSocketClosed(conn)
}

func handleAutopilotGet(w http.ResponseWriter, r *http.Request) {
	autopilot.waypointsDataMutex.Lock()
	statusJSON, err := json.Marshal(&autopilot.waypointsData)
	autopilot.waypointsDataMutex.Unlock()
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
	}
}
func handleAutopilotPut(w http.ResponseWriter, r *http.Request) {

	// TODO: Future feature, inject the start location for pre-calculation
	/*
	var msg map[string]interface{} // support arbitrary JSON
	decoder := json.NewDecoder(r.Body)
	err := decoder.Decode(&msg)
	if err == nil {
		autopilot.status.Lat = float32(msg["Lat"].(float64))
		autopilot.status.Lon = float32(msg["Lon"].(float64))
	}
	*/
	autopilot.start()
}
func handleAutopilotPost(w http.ResponseWriter, r *http.Request) {

	raw, _ := httputil.DumpRequest(r, true)
	log.Printf("handleAutopilotPost:raw: %s\n", raw)
	decoder := json.NewDecoder(r.Body)

	var msg []Waypoint
	err := decoder.Decode(&msg)
	if err == io.EOF {

	} else if err != nil {
		log.Printf("handleAutopilotPost:error: %s\n", err.Error())
	} else {
		autopilot.waypointsDataMutex.Lock()
		autopilot.waypointsData = msg
		autopilot.namesFromExternal = false // a route of the pilot's: names may hold commas
		autopilot.waypointsDataMutex.Unlock()
	}

	fmt.Fprintf(w, "[]\n")

}
func handleAutopilotDelete(w http.ResponseWriter, r *http.Request) {
	/*
	autopilot.waypointsDataMutex.Lock()
	autopilot.waypointsData = make([]Waypoint, 0)
	autopilot.isActive = false
	autopilot.waypointsDataMutex.Unlock()
	*/
	autopilot.stop()
}

func handleAutopilotRest(w http.ResponseWriter, r *http.Request) {
	// Unified REST with WebSocket
	if len(r.Header["Upgrade"]) > 0 {
		s := websocket.Server{
			Handler: websocket.Handler(handleAutopilotWS)}
		s.ServeHTTP(w, r)
		return
	}


	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, DELETE, PUT, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// for an OPTION method request, we return header without processing.
	// this insures we are recognized as supporting cross-domain AJAX REST calls
	if r.Method == "GET" {
		handleAutopilotGet(w, r)
	}

	if r.Method == "DELETE" {
		handleAutopilotDelete(w, r)
	}

	if r.Method == "PUT" {
		handleAutopilotPut(w, r)
	}

	if r.Method == "POST" {
		handleAutopilotPost(w, r)
	}
}

/***
 * Audio replay REST API End
 */

// The recordings in the playback folder as JSON, as /playback answers
func playbackListJSON() ([]byte, error) {
	fileInfo, err := ioutil.ReadDir(STRATUX_WWW_DIR + "playback")
	if err != nil {
		return nil, err
	}

	list := []RadioPlayback{}

	for i := range fileInfo {
		r := RadioPlayback{Name: fileInfo[i].Name(), Size: fileInfo[i].Size(), ModTime: fileInfo[i].ModTime(), Path: "/playback/" + fileInfo[i].Name(), Source: "RTL", Frequency: ""}
		list = append(list, r)
	}

	return json.Marshal(&list)
}

func handlePlaybackGet(w http.ResponseWriter, r *http.Request) {
	statusJSON, err := playbackListJSON()
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
	}
}

/*
Playback WS - /playback/ws

	The list as /playback answers it: once on connect, then whenever the folder
	changes. The recorders are other processes, so the folder is read again every
	PLAYBACK_WATCH_INTERVAL, only while a display is connected. A recording still
	being written changes its size, and goes out on every read
*/
var playbackUpdate *uibroadcaster

const PLAYBACK_WATCH_INTERVAL = 1 * time.Second

// A folder that cannot be read is an empty list, as /playback answers
func playbackListOrEmpty() []byte {
	statusJSON, err := playbackListJSON()
	if err != nil {
		return []byte("[]")
	}
	return statusJSON
}

/*
playbackWatchStep().

	One read of the folder: sends the list if it is not last, returns the list to
	compare the next read with. Also sends when last is nil, so a change between
	the snapshot on connect and the first read is not lost
*/
func playbackWatchStep(last []byte) []byte {
	if !playbackUpdate.HasSockets() {
		return nil
	}
	statusJSON := playbackListOrEmpty()
	if !bytes.Equal(statusJSON, last) {
		playbackUpdate.Send(statusJSON)
	}
	return statusJSON
}

func playbackWatcher() {
	var last []byte
	ticker := time.NewTicker(PLAYBACK_WATCH_INTERVAL)
	for range ticker.C {
		last = playbackWatchStep(last)
	}
}

func handlePlaybackWS(conn *websocket.Conn) {
	playbackUpdate.AddSocket(conn)
	conn.Write(playbackListOrEmpty())
	waitSocketClosed(conn)
}


/***
 *
 *
 */
// GET /updates/remote?model=RB-11: the packages RB-Cloud has for a model, by default this unit's.
// Nothing is compared with what is installed: Installed means nothing here
func handleUpdatesRemoteGetRequest(w http.ResponseWriter, r *http.Request) {
	updates, err := ota.FetchAvailableUpdates(r.URL.Query().Get("model"))
	if err != nil {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
		return
    }
	statusJSON, err2 := json.Marshal(&updates)
	if err == nil && err2 == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
	}
}


func handleUpdatesAvailableGetRequest(w http.ResponseWriter, r *http.Request) {
	updates, err := ota.GetAvailableUpdates()
	if err != nil || len(updates) == 0{
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
		return
    }
	statusJSON, err2 := json.Marshal(&updates)
	if err == nil && err2 == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
	}
}


func handleUpdatesInstallPostRequest(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)

	var msg UpdateInfo
	err := decoder.Decode(&msg)
	if err == io.EOF {

	} else if err != nil {
		log.Printf("handleUpdatesInstallPostRequest:error: %s\n", err.Error())
	} else if err := ota.ApplyUpdate(msg); err != nil {
		log.Printf("handleUpdatesInstallPostRequest: %s", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
	}
}


// Capitalize returns a string with the first letter capitalized
func Capitalize(s string) string {
	if s == "" {
		return s
	}
	
	// Convert first character to uppercase
	result := make([]byte, len(s))
	for i, c := range s {
		if i == 0 {
			result[i] = byte(unicode.ToUpper(c))
		} else {
			result[i] = byte(c)
		}
	}
	
	return string(result)
}
type AddonDataModel struct {
	Name string `json:"name"`
	Js string `json:"js"`
	Hash string `json:"hash"`
	Html string `json:"html"`
	Controller string `json:"controller"`
}
func handleAddonsGet(w http.ResponseWriter, r *http.Request) {
	fileInfo, err := ioutil.ReadDir(STRATUX_WWW_DIR + "RB-01/addons")
    if err != nil {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
		return
    }

	list := []AddonDataModel{}

	for i := range fileInfo {
		if strings.HasSuffix(fileInfo[i].Name(),".html") {
			regEx, _ := regexp.Compile("\\.html")
			n := regEx.ReplaceAllString(fileInfo[i].Name(),"")
			ctrl := Capitalize(n)+"Ctrl"
			r := AddonDataModel{Name: n,Js: "addons/js/"+n+".js",Hash: "/addons/"+n,Html: "addons/"+n+".html",Controller: ctrl}
			list = append(list, r)
		}
	}

	statusJSON, err2 := json.Marshal(&list)
	if err == nil && err2 == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
	}
}

// handleSettingsFileRest serves the JSON files under /settings/ the RB-01 HMI
// loads on boot and its settings addon edits (aircraft.json, ems.json,
// navigation.json, keypad.json); it is registered per file, so the request
// path names one of them. GET returns the file like the static server would
// but uncached, so the addon reloads what was last written; POST and PUT
// replace it with the JSON object in the body.
func handleSettingsFileRest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, PUT, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	path := STRATUX_WWW_DIR + "settings/" + filepath.Base(r.URL.Path)
	if r.Method != "POST" && r.Method != "PUT" {
		http.ServeFile(w, r, path)
		return
	}

	body, err := ioutil.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		log.Printf("handleSettingsFileRest:error: %s\n", err.Error())
		http.Error(w, "{}", http.StatusBadRequest)
		return
	}
	var object map[string]interface{}
	if err := json.Unmarshal(body, &object); err != nil {
		log.Printf("handleSettingsFileRest:error: %s\n", err.Error())
		http.Error(w, "{}", http.StatusBadRequest)
		return
	}
	// Keep the file hand-editable.
	var indented bytes.Buffer
	if err := json.Indent(&indented, body, "", "    "); err != nil {
		indented.Reset()
		indented.Write(body)
	}
	indented.WriteString("\n")
	if err := writeFileAtomic(path, indented.Bytes()); err != nil {
		addSingleSystemErrorf("settings-file", "can't save %s: %s", path, err.Error())
		http.Error(w, "{}", http.StatusInternalServerError)
		return
	}
	log.Printf("wrote %s.\n", path)
	fmt.Fprintf(w, "{}\n")
}

// handleHobbsMeterRest serves /settings/hobbsmeter.json from the Hobbs meter's memory
// rather than from the file (main/hobbsmeter.go): the file is flushed only every 5
// minutes and does not exist before the first flight, while this answer is live and
// `[]` on a new aircraft. Read-only: the log is edited by hand on the boot partition.
func handleHobbsMeterRest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")
	if r.Method != "GET" {
		http.Error(w, "[]", http.StatusMethodNotAllowed)
		return
	}
	if hobbsMeter.mutex == nil { // not started (trace replay)
		fmt.Fprintf(w, "[]\n")
		return
	}
	entriesJSON, err := json.Marshal(hobbsMeter.getEntries())
	if err != nil {
		log.Printf("handleHobbsMeterRest:error: %s\n", err.Error())
		fmt.Fprintf(w, "[]\n")
		return
	}
	fmt.Fprintf(w, "%s\n", entriesJSON)
}

/***
 *
 * Static resources REST API End
 */
type ResourceDataModel struct {
	Name string
	Source string
	Path string
	Size int64
	ModTime time.Time
	Ident string
	Description string
}
func handleResourcesGet(w http.ResponseWriter, r *http.Request) {
	fileInfo, err := ioutil.ReadDir(STRATUX_WWW_DIR + "resources")
    if err != nil {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
		return
    }

	list := []ResourceDataModel{}

	for i := range fileInfo {
		r := ResourceDataModel{Name: fileInfo[i].Name(),Size: fileInfo[i].Size(),ModTime: fileInfo[i].ModTime(),Path: "/resources/"+fileInfo[i].Name(),Ident: "",Description: ""}
		list = append(list, r)
	}

	statusJSON, err2 := json.Marshal(&list)
	if err == nil && err2 == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
	}
}


func handleFlightLogsGet(w http.ResponseWriter, r *http.Request) {
	fileInfo, err := ioutil.ReadDir(globalSettings.ReplayLogPath)
    if err != nil {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
		return
    }

	list := []ResourceDataModel{}

	for i := range fileInfo {
		if(strings.HasSuffix(fileInfo[i].Name(),"sqlite")==false){
			continue
		}
		r := ResourceDataModel{Name: fileInfo[i].Name(),Size: fileInfo[i].Size(),ModTime: fileInfo[i].ModTime(),Path: "/logs/"+fileInfo[i].Name(),Ident: "",Description: ""}
		list = append(list, r)
	}

	statusJSON, err2 := json.Marshal(&list)
	if err == nil && err2 == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
	}
}

/***
 * Radio REST API
 */

var radioUpdate *uibroadcaster

func handleRadioWS(conn *websocket.Conn) {
	radioUpdate.AddSocket(conn)
	waitSocketClosed(conn)
}

func handleRadioGet(w http.ResponseWriter, r *http.Request) {
	radio.radioDataMutex.Lock()
	statusJSON, err := json.Marshal(&radio.radioData)
	radio.radioDataMutex.Unlock()
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err)
	}
}
func handleRadioPut(w http.ResponseWriter, r *http.Request) {
}
func handleRadioPost(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.RequestURI, "/")

	if len(parts) < 3 {
		http.Error(w, "", 500)
		return
	}
	idx := len(parts) - 1
	radioIndex, err1 := strconv.Atoi(parts[idx])

	if(err1 != nil){
		http.Error(w, err1.Error(), 500)
		return
	}

	decoder := json.NewDecoder(r.Body)

	radio.radioDataMutex.Lock()

	// No radio configured (the default) or a wrong index: answer before touching the
	// list, an index panic here would leave the mutex locked for every later radio call
	if(radioIndex < 0 || radioIndex >= len(radio.radioData)){
		radio.radioDataMutex.Unlock()
		http.Error(w, fmt.Sprintf("radio %d is not configured", radioIndex), http.StatusNotFound)
		return
	}

	// What a body leaves out keeps its value. radio.js sends levels one at a time, and on
	// the SDR 0 is a real one: volume releases ALSA, squelch is held open. As with the
	// frequencies, what the body does name goes only on a change, see radioCommandNeeded.
	msg := radio.radioData[radioIndex]
	msg.Record = nil
	// The KRT2 fields are what the radio reports, never set from a POST. msg is a copy, so
	// without this a body naming them would decode through the pointers into the stored radio
	msg.Vox, msg.Intercom, msg.ExtAudio, msg.Sidetone, msg.Ptt, msg.Spacing833, msg.Serial = nil, nil, nil, nil, nil, nil, nil
	msg.VolumeLevel, msg.SquelchLevel = RADIO_LEVEL_ABSENT, RADIO_LEVEL_ABSENT
	err2 := decoder.Decode(&msg)
	if err2 == io.EOF {
		log.Printf("handleRadioPostio.EOF:error: %s\n", err2.Error())
		http.Error(w, err2.Error(), 500)
	} else if err2 != nil {
		log.Printf("handleRadioPost:error: %s\n", err2.Error())
		http.Error(w, err2.Error(), 500)
	} else {
		wasEnabled := radio.radioData[radioIndex].Enabled
		// VOL 0 is the SDR radio's off position, whatever else the body says
		if(msg.VolumeLevel == 0 && radio.radioData[radioIndex].Driver == RADIO_DRIVER_SDR){
			msg.Enabled = false
		}
		// Multi radio support
		if(msg.Enabled == true) {
			for index, _ := range radio.radioData {
				radio.radioData[index].Enabled = (index == radioIndex)
			}	
		} else {
			radio.radioData[radioIndex].Enabled = false
		}
		// no need for Mutex because the writer is here, no other thread will access to the array
		if(radio.radioData[radioIndex].Dual != msg.Dual){
			// Dual is Changed
			ret := radio.radioSetDual(radioIndex,msg.Dual)
			if(ret==true){
				radio.radioData[radioIndex].Dual = msg.Dual
				globalSettings.Radio = radio.radioData
				time.Sleep(250 * time.Millisecond)
			} else {
				log.Printf("handleRadioPost:error: %s\n", "command not accepted")
				alerts.pushEvent(Alert{Type: EVENT_TYPE_RADIO_COMMAND_NOT_OK, Title: fmt.Sprintf("Radio DUAL Set fail"), Timestamp: time.Now()})

			}
		}
		if(radio.radioData[radioIndex].FrequencyActive != msg.FrequencyActive){
			// ActiveFrequency is Changed
			ret := radio.radioSetFrequency(radioIndex, msg.FrequencyActive, true, msg.LabelActive)
			if(ret==true){
				radio.radioData[radioIndex].FrequencyActive = msg.FrequencyActive
				radio.radioData[radioIndex].LabelActive = msg.LabelActive				
				globalSettings.Radio = radio.radioData
				time.Sleep(250 * time.Millisecond)
			} else {
					log.Printf("handleRadioPost:error: %s\n", "command not accepted")
					alerts.pushEvent(Alert{Type: EVENT_TYPE_RADIO_COMMAND_NOT_OK, Title: fmt.Sprintf("Radio Freq. Set Active fail"), Timestamp: time.Now()})
				}
			}
		if(radio.radioData[radioIndex].FrequencyStandby != msg.FrequencyStandby){
			// FrequencyStandby is Changed
			ret := radio.radioSetFrequency(radioIndex, msg.FrequencyStandby, false, msg.LabelStandby)
			if(ret==true){
				radio.radioData[radioIndex].FrequencyStandby = msg.FrequencyStandby
				radio.radioData[radioIndex].LabelStandby = msg.LabelStandby				
				globalSettings.Radio = radio.radioData
				time.Sleep(250 * time.Millisecond)
			} else {
					log.Printf("handleRadioPost:error: %s\n", "command not accepted")
					alerts.pushEvent(Alert{Type: EVENT_TYPE_RADIO_COMMAND_NOT_OK, Title: fmt.Sprintf("Radio Freq. Set Standby fail"), Timestamp: time.Now()})
				}
			}
		if(msg.VolumeLevel != RADIO_LEVEL_ABSENT &&
			radio.radioCommandNeeded(radioIndex, RADIO_SDR_KEY_VOLUME, float32(msg.VolumeLevel), msg.VolumeLevel == radio.radioData[radioIndex].VolumeLevel) &&
			!radio.radioSetVolume(radioIndex, msg.VolumeLevel)){
			log.Printf("handleRadioPost:error: %s\n", "command not accepted")
			alerts.pushEvent(Alert{Type: EVENT_TYPE_RADIO_COMMAND_NOT_OK, Title: fmt.Sprintf("Radio Volume Set fail"), Timestamp: time.Now()})
		}
		if(msg.SquelchLevel != RADIO_LEVEL_ABSENT &&
			radio.radioCommandNeeded(radioIndex, RADIO_SDR_KEY_SQUELCH, float32(msg.SquelchLevel), msg.SquelchLevel == radio.radioData[radioIndex].SquelchLevel) &&
			!radio.radioSetSquelch(radioIndex, msg.SquelchLevel)){
			log.Printf("handleRadioPost:error: %s\n", "command not accepted")
			alerts.pushEvent(Alert{Type: EVENT_TYPE_RADIO_COMMAND_NOT_OK, Title: fmt.Sprintf("Radio Squelch Set fail"), Timestamp: time.Now()})
		}
		storedRecord := radio.radioData[radioIndex].Record
		if(msg.Record != nil &&
			radio.radioCommandNeeded(radioIndex, RADIO_SDR_KEY_RECORD, radioSdrFlag(*msg.Record), storedRecord != nil && *storedRecord == *msg.Record) &&
			!radio.radioSetRecord(radioIndex, *msg.Record)){
			log.Printf("handleRadioPost:error: %s\n", "command not accepted")
			alerts.pushEvent(Alert{Type: EVENT_TYPE_RADIO_COMMAND_NOT_OK, Title: fmt.Sprintf("Radio Record Set fail"), Timestamp: time.Now()})
		}
		if(msg.Enabled == true && wasEnabled == false){
			radio.radioSdrVolumeOn(radioIndex)
		}
		// Last, on the stored frequency: a POST may enable the radio and set the channel
		radio.radioSdrTune()
	}
	// Store the current configuration back to facilitate the restore
	globalSettings.Radio = radio.radioData
	statusJSON, err4 := json.Marshal(&radio.radioData)
	radio.radioDataMutex.Unlock()
	if err4 == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
		radioUpdate.Send(statusJSON)
	} else {
		fmt.Fprintf(w, "[]\n")
		log.Printf("%s", err4)
	}
	saveSettings()
}
func handleRadioDelete(w http.ResponseWriter, r *http.Request) {

}

/***
 * Radio REST API End
 */

func handleRadioRest(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, DELETE, PUT, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// for an OPTION method request, we return header without processing.
	// this insures we are recognized as supporting cross-domain AJAX REST calls
	// AJAX call - /getTimers. Responds with current CameraSources
	if r.Method == "GET" {
		handleRadioGet(w, r)
	}

	if r.Method == "DELETE" {
		handleRadioDelete(w, r)
	}

	if r.Method == "PUT" {
		handleRadioPut(w, r)
	}

	if r.Method == "POST" {
		handleRadioPost(w, r)
	}
}

// AJAX call - /getCharts. Responds with current Charts
func handleChartsRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	samples := charts.snapshot()
	statusJSON, err := json.Marshal(&samples)
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
		log.Printf("%s", err)
	}
}

// AJAX call - Exports. Responds with current Charts
func handleChartsExportRequest(w http.ResponseWriter, r *http.Request) {
	// Fetch the session name by the URL
	parts := strings.Split(r.RequestURI, "/")
	sessionNameWithExtension := parts[len(parts)-1]
	parts2 := strings.Split(sessionNameWithExtension, ".")
	sessionName := parts2[0]
	ext := "gpx"
	if len(parts2) == 2 {
		ext = parts2[1]
	}

	setNoCache(w)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "application/octet-stream")

	// TODO: Change this part with retrieval of the stored session
	// Workaround to download a different file:
	samples := charts.snapshot()
	if(len(samples.Epoch)>0){
		sessionName = time.Unix(samples.Epoch[0], 0).Format(time.DateTime)
	}

	w.Header().Set("Content-Disposition", "attachment; filename=\""+sessionName+"."+ext+"\"")
	ret := ""
	if ext == "gpx" {
		exportGPX := ExportGPXStratuxPlugin{SessionName: sessionName, FilePath: "/tmp/" + sessionName + "." + ext}
		ret = exportGPX.generateHeader() +
			exportGPX.generatePointBySamples(samples) +
			exportGPX.generateTrailer()
	}
	if ext == "kml" {
		exportKML := ExportKMLStratuxPlugin{SessionName: sessionName, FilePath: "/tmp/" + sessionName + "." + ext}
		ret = exportKML.generateHeader() +
			exportKML.generatePointBySamples(samples) +
			exportKML.generateTrailer()
	}
	if ext == "csv" {
		exportCSV := ExportCSVStratuxPlugin{SessionName: sessionName, FilePath: "/tmp/" + sessionName + "." + ext}
		ret = exportCSV.generateHeader() +
			exportCSV.generatePointBySamples(samples) +
			exportCSV.generateTrailer()
	}
	fmt.Fprintf(w, "%s\n", ret)
}

/***
 * Checklist REST API
 */
// Restore or Get current Checklist Status
func handleChecklistGet(w http.ResponseWriter, r *http.Request) {
	checklist.checklistDataMutex.Lock()
	statusJSON, err := json.Marshal(&checklist.checklistData)
	checklist.checklistDataMutex.Unlock()
	if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
		log.Printf("%s", err)
	}
}

// Update current Checklist Status
func handleChecklistPost(w http.ResponseWriter, r *http.Request) {
	raw, _ := httputil.DumpRequest(r, true)
	log.Printf("handleChecklistPost:raw: %s\n", raw)
	decoder := json.NewDecoder(r.Body)
	var msg []interface{}
	err := decoder.Decode(&msg)
	if err == nil {
		checklist.checklistDataMutex.Lock()
		checklist.checklistData = msg
		checklist.checklistDataMutex.Unlock()
	} else {
		log.Printf("%s", err)
	}
	fmt.Fprintf(w, "{}\n")
}

// TODO: Modify and store the checklist items
func handleChecklistPut(w http.ResponseWriter, r *http.Request) {
}

// TODO: Reset checklist status
func handleChecklistDelete(w http.ResponseWriter, r *http.Request) {
}

func handleChecklistRest(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, DELETE, PUT, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	if r.Method == "GET" {
		handleChecklistGet(w, r)
	}
	if r.Method == "POST" {
		handleChecklistPost(w, r)
	}
	if r.Method == "PUT" {
		handleChecklistPut(w, r)
	}
	if r.Method == "DELETE" {
		handleChecklistDelete(w, r)
	}
}

/***
 * Addons Bridge
 */
func handleBridgeFloatWS(conn *websocket.Conn) {
	bridgeFloatUpdate.AddSocket(conn)
	waitSocketClosed(conn)
}
func handleBridgeStringWS(conn *websocket.Conn) {
	//	log.Printf("Web client connected.\n")
	bridgeStringUpdate.AddSocket(conn)
	timer := time.NewTicker(1 * time.Second)
	for {
		<-timer.C
	}
}


// AJAX call - /setEMS. receives via POST command, any/all EMS data.
func handleBridgeFloatSetRequest(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")
	if r.Method == "POST" {
		decoder := json.NewDecoder(r.Body)
		var msg map[string]float32
		err := decoder.Decode(&msg)
		if err == io.EOF {
			
		} else if err != nil {
			log.Printf("handleBridgeFloatSetRequest:error: %s\n", err.Error())
		} else {
			addonsBridge.setFloats(msg)
			// Keys the situation consumes. The airspeed board posts
			// "ias_mps" in m/s; the HMI reads IndicatedAirSpeed in knots
			// like GPSGroundSpeed, and 0 means no airspeed source. A
			// pitot sensor on the unit (main/airspeed.go airspeedSender)
			// owns the field while it is connected.
			// A remote airspeed in use (remotesensor.go) owns it too.
			if ival, ok := msg["ias_mps"]; ok && !globalStatus.AirspeedConnected && !remoteAirspeedActive(false) {
				mySituation.IndicatedAirSpeed = ival * 1.94384
				mySituation.PitotLastMeasurementTime = time.Now()
			}
		}
	}
	if r.Method == "GET" {
		addonsBridge.bridgeDataMutex.Lock()
		statusJSON, err := json.Marshal(&addonsBridge.bridgeFloatData)
		addonsBridge.bridgeDataMutex.Unlock()
		if err == nil {
		fmt.Fprintf(w, "%s\n", statusJSON)
		} else {
			fmt.Fprintf(w, "{}\n")
		}		
	}
}


/***
 * EMS REST API
 */
func handleEMSWS(conn *websocket.Conn) {
	emsUpdate.AddSocket(conn)
	waitSocketClosed(conn)
}

// AJAX call - /getEMS. Responds with current EMS status
func handleEMSRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	ems.emsDataMutex.Lock()
	statusJSON, err := json.Marshal(&ems.emsData)
	ems.emsDataMutex.Unlock()
	if err == nil {
	fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
	}
}

func handleEMSMinRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	ems.emsDataMutex.Lock()
	statusJSON, err := json.Marshal(&ems.emsDataMin)
	ems.emsDataMutex.Unlock()
	if err == nil {
	fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
	}
}
func handleEMSMaxRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	ems.emsDataMutex.Lock()
	statusJSON, err := json.Marshal(&ems.emsDataMax)
	ems.emsDataMutex.Unlock()
	if err == nil {
	fmt.Fprintf(w, "%s\n", statusJSON)
	} else {
		fmt.Fprintf(w, "{}\n")
	}
}

// AJAX call - /setEMS. receives via POST command, any/all EMS data.
func handleEMSSetRequest(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// for an OPTION method request, we return header without processing.
	// this insures we are recognized as supporting cross-domain AJAX REST calls
	if r.Method == "POST" {
		decoder := json.NewDecoder(r.Body)
		
			var msg map[string]float32 // support key:int JSON

			err := decoder.Decode(&msg)
			if err == io.EOF {
				
			} else if err != nil {
				log.Printf("handleSettingsSetRequest:error: %s\n", err.Error())
			} else {
				ems.postFrame(msg)
			}
	}
}


/***
 * Checklist REST API End
 */

// AJAX call - /getStatus. Responds with current global status
// a webservice call for the same data available on the websocket but when only a single update is needed
func handleStatusRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	statusJSON, _ := json.Marshal(&globalStatus)
	fmt.Fprintf(w, "%s\n", statusJSON)
}

// AJAX call - /getSituation. Responds with current situation (lat/lon/gdspeed/track/pitch/roll/heading/etc.)
func handleSituationRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	situationJSON, err := situationMessage() // main/situationcopy.go
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fmt.Fprintf(w, "%s\n", situationJSON)
}

// AJAX call - /getTowers. Responds with all ADS-B ground towers that have sent messages that we were able to parse, along with its stats.
func handleTowersRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)

	ADSBTowerMutex.Lock()
	towersJSON, err := json.Marshal(&ADSBTowers)
	if err != nil {
		log.Printf("Error sending tower JSON data: %s\n", err.Error())
	}
	// for testing purposes, we can return a fixed reply
	// towersJSON = []byte(`{"(38.490880,-76.135554)":{"Lat":38.49087953567505,"Lng":-76.13555431365967,"Signal_strength_last_minute":100,"Signal_strength_max":67,"Messages_last_minute":1,"Messages_total":1059},"(38.978698,-76.309276)":{"Lat":38.97869825363159,"Lng":-76.30927562713623,"Signal_strength_last_minute":495,"Signal_strength_max":32,"Messages_last_minute":45,"Messages_total":83},"(39.179285,-76.668413)":{"Lat":39.17928457260132,"Lng":-76.66841268539429,"Signal_strength_last_minute":50,"Signal_strength_max":24,"Messages_last_minute":1,"Messages_total":16},"(39.666309,-74.315300)":{"Lat":39.66630935668945,"Lng":-74.31529998779297,"Signal_strength_last_minute":9884,"Signal_strength_max":35,"Messages_last_minute":4,"Messages_total":134}}`)
	fmt.Fprintf(w, "%s\n", towersJSON)
	ADSBTowerMutex.Unlock()
}

// AJAX call - /getSatellites. Responds with all GNSS satellites that are being tracked, along with status information.
func handleSatellitesRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	mySituation.muSatellite.Lock()
	satellitesJSON, err := json.Marshal(&Satellites)
	if err != nil {
		log.Printf("Error sending GNSS satellite JSON data: %s\n", err.Error())
	}
	fmt.Fprintf(w, "%s\n", satellitesJSON)
	mySituation.muSatellite.Unlock()
}

// AJAX call - /getSettings. Responds with all stratux.conf data.
func handleSettingsGetRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	settingsJSON, err := json.Marshal(&globalSettings)
	if err != nil {
		log.Printf("%s", err)
	}
	fmt.Fprintf(w, "%s\n", settingsJSON)
}

func handleRegionGet(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	switch globalSettings.RegionSelected {
	case 1:
		RegionSettings.IsSet = true
		RegionSettings.Region = "US"
	case 2:
		RegionSettings.IsSet = true
		RegionSettings.Region = "EU"
	default:
		RegionSettings.IsSet = false
	}


	regionJSON, err := json.Marshal(&RegionSettings)
	if err != nil {
		log.Printf("%s", err)
	}
	fmt.Fprintf(w, "%s\n", regionJSON)
}

// AJAX call - /setRegion. receives via POST command, any/all stratux.conf data.
func handleRegionSet(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")
	if r.Method == "POST" {
		// raw, _ := httputil.DumpRequest(r, true)
		// log.Printf("handleRegionSet:raw: %s\n", raw)

		decoder := json.NewDecoder(r.Body)
		for {
			var msg map[string]interface{} // support arbitrary JSON

			err := decoder.Decode(&msg)
			if err == io.EOF {
				break
			} else if err != nil {
				log.Printf("handleRegionSet:error: %s\n", err.Error())
				// Cut or invalid: the decoder gives the same error for ever (#274)
				http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
				return
			} else {
				for key, val := range msg {
					// log.Printf("handleRegionSet:json: testing for key:%s of type %s\n", key, reflect.TypeOf(val))
					switch key {
					case "Region":
						val := val.(string)
						log.Printf("String is %s\n",val)
						if val == "US" {
							globalSettings.RegionSelected = 1
						} else if val == "EU" {
							globalSettings.RegionSelected = 2
						} else {
							globalSettings.RegionSelected = 0
						}
						changeRegionSettings()
					default:
						log.Printf("handleRegionSet:json: unrecognized key:%s\n", key)
					}
				}
//				saveSettings()
			}
		}
	}

}

// AJAX call - /setSettings. receives via POST command, any/all stratux.conf data.
func handleSettingsSetRequest(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// for an OPTION method request, we return header without processing.
	// this insures we are recognized as supporting cross-domain AJAX REST calls
	if r.Method == "POST" {
		// raw, _ := httputil.DumpRequest(r, true)
		// log.Printf("handleSettingsSetRequest:raw: %s\n", raw)

		decoder := json.NewDecoder(r.Body)
		for {
			var msg map[string]interface{} // support arbitrary JSON

			err := decoder.Decode(&msg)
			if err == io.EOF {
				break
			} else if err != nil {
				log.Printf("handleSettingsSetRequest:error: %s\n", err.Error())
				// Cut or invalid: the decoder gives the same error for ever (#274)
				http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
				return
			} else {
				magRows, magRowsSet := [3][3]float64{globalSettings.MagAxisMappingX, globalSettings.MagAxisMappingY, globalSettings.MagAxisMappingZ}, false
				reconfigureTracker := false
				reconfigureFancontrol := false
				for key, val := range msg {
					// log.Printf("handleSettingsSetRequest:json: testing for key:%s of type %s\n", key, reflect.TypeOf(val))
					switch key {
					case "UAT_Enabled":
						globalSettings.UAT_Enabled = val.(bool)
					case "ES_Enabled":
						globalSettings.ES_Enabled = val.(bool)
					case "OGN_Enabled":
						globalSettings.OGN_Enabled = val.(bool)
					case "AIS_Enabled":
						globalSettings.AIS_Enabled = val.(bool)
					case "Autopilot_Enabled":
						globalSettings.Autopilot_Enabled = val.(bool)
					case "AutopilotUdp_Enabled":
						globalSettings.AutopilotUdp_Enabled = val.(bool)
					case "AutopilotUdp_Port":
						globalSettings.AutopilotUdp_Port = (int(val.(float64)))
					case "Autopilot_HomeWaypoint":
						home := val.(map[string]interface{})
						waypoint := Waypoint{Lat: float32(home["Lat"].(float64)), Lon: float32(home["Lon"].(float64)), Ele: int32(home["Ele"].(float64)), Cmt: home["Cmt"].(string)}
						globalSettings.Autopilot_HomeWaypoint = waypoint
					case "APRS_Enabled":
						globalSettings.APRS_Enabled = val.(bool)
					case "Keypad_Enabled":
						globalSettings.Keypad_Enabled = val.(bool)
					case "Ping_Enabled":
						globalSettings.Ping_Enabled = val.(bool)
					case "Audio_Enabled":
						globalSettings.Audio_Enabled = val.(bool)
					case "Alerts_Tts":
						globalSettings.Alerts_Tts = val.(bool)
					case "CloudUpload_Auto":
						globalSettings.CloudUpload_Auto = val.(bool)
					case "Audio_SoundsDir":
						if dir, ok := val.(string); !ok || !setSoundsDir(dir) {
							log.Printf("handleSettingsSetRequest:json: Audio_SoundsDir %v refused, not a folder\n", val)
						}
					case "Camera_Enabled":
						globalSettings.Camera_Enabled = val.(bool)
					case "EMS_Enabled":
						globalSettings.EMS_Enabled = val.(bool)
					case "SlaveNMEADisplay_SleepMs":
						globalSettings.SlaveNMEADisplay_SleepMs = int(val.(float64))
					case "Terrain_Enabled":
						globalSettings.Terrain_Enabled = val.(bool)
					case "Terrain_Alerts_Enabled":
						globalSettings.Terrain_Alerts_Enabled = val.(bool)
					case "Terrain_Alerts_MinSpeedKmh":
						// GPS ground speed below which the terrain function counts the aircraft
						// on the ground, 0 = 45 kt. Bounded so that a slip of the finger cannot
						// switch the function off in flight
						if f, ok := val.(float64); ok && f >= 0 && f <= TERRAIN_SPEED_SETTING_MAX_KMH {
							globalSettings.Terrain_Alerts_MinSpeedKmh = int(math.Round(f))
						} else {
							log.Printf("handleSettingsSetRequest:json: Terrain_Alerts_MinSpeedKmh %v refused, not 0 to %d km/h\n", val, TERRAIN_SPEED_SETTING_MAX_KMH)
						}
					case "Projection_Minutes":
						if m, ok := validProjectionMinutes(val); ok {
							globalSettings.Projection_Minutes = m
						} else {
							log.Printf("handleSettingsSetRequest:json: Projection_Minutes %v refused, not a whole number from 0 to %d\n", val, projectionMinutesMax)
						}
					case "Callouts_Enabled":
						globalSettings.Callouts_Enabled = val.(bool)
					case "Callouts_SpeedSource":
						if s, ok := val.(string); ok && calloutSpeedSourceValid(s) {
							globalSettings.Callouts_SpeedSource = s
						} else {
							log.Printf("handleSettingsSetRequest:json: Callouts_SpeedSource %v refused, not IAS, IAS_GPS or GPS\n", val)
						}
					case "Charts_Enabled":
						globalSettings.Charts_Enabled = val.(bool)
					case "Switches":
						var newSwitches = make([]switchModel, 0)
						for _, rawModel := range val.([]interface{}) {
							modelItem := rawModel.(map[string]interface{})
							newSwitches = append(newSwitches,
								switchModel{Name: modelItem["Name"].(string),
								Uri: modelItem["Uri"].(string),
								Status: 0,
								EpochStart: 0,
								EpochFinish: 0,
								UriStatus: "",
								Type: int(modelItem["Type"].(float64))})
						}
						globalSettings.Switches = newSwitches
					case "Cameras":
						var newCameras = make([]cameraModel, 0)
						for _, rawModel := range val.([]interface{}) {
							modelItem := rawModel.(map[string]interface{})
							newCameras = append(newCameras, cameraModel{Name: modelItem["Name"].(string), Url: modelItem["Url"].(string), Type: int(modelItem["Type"].(float64))})
						}
						globalSettings.Cameras = newCameras
					case "Pong_Enabled":
						globalSettings.Pong_Enabled = val.(bool)
					case "OGNI2CTXEnabled":
						globalSettings.OGNI2CTXEnabled = val.(bool)
					case "GPS_Enabled":
						globalSettings.GPS_Enabled = val.(bool)
					case "GPS_Backup_RBSerial":
						if b, ok := val.(bool); ok {
							globalSettings.GPS_Backup_RBSerial = b
						} else {
							log.Printf("handleSettingsSetRequest:GPS_Backup_RBSerial: expected a bool, got %v\n", val)
						}
					case "RBCMD_Enabled", "RBCMD_NetworkAllowed":
						b, ok := val.(bool)
						if !ok || key == "RBCMD_NetworkAllowed" && !requestIsLocal(r) {
							log.Printf("handleSettingsSetRequest:%s refused: not a bool, or not from the screen of RB-01\n", key)
						} else if key == "RBCMD_Enabled" {
							globalSettings.RBCMD_Enabled = b
						} else {
							globalSettings.RBCMD_NetworkAllowed = b
						}
					case "RBCMD_Devices":
						models, ok := val.(map[string]interface{})
						if !ok {
							log.Printf("handleSettingsSetRequest:RBCMD_Devices: expected {path: model}, got %v\n", val)
							continue
						}
						devs := map[string]string{}
						for dev, model := range models {
							devs[dev], _ = model.(string)
						}
						globalSettings.RBCMD_Devices = validRbcmdDevices(devs)
					case "GPS_Backup_StartDelaySec":
						if f, ok := val.(float64); ok && f >= 0 && f <= gpsBackupStartDelayMax {
							globalSettings.GPS_Backup_StartDelaySec = int(f)
						} else {
							log.Printf("handleSettingsSetRequest:GPS_Backup_StartDelaySec: %v refused, not 0 to %d\n", val, gpsBackupStartDelayMax)
						}
					case "IMU_Sensor_Enabled":
						globalSettings.IMU_Sensor_Enabled = val.(bool)
						if !globalSettings.IMU_Sensor_Enabled && globalStatus.IMUConnected {
							myIMUReader.Close()
							globalStatus.IMUConnected = false
						}
					case "BMP_Sensor_Enabled":
						globalSettings.BMP_Sensor_Enabled = val.(bool)
						if !globalSettings.BMP_Sensor_Enabled && globalStatus.BMPConnected {
							myPressureReader.Close()
							globalStatus.BMPConnected = false
						}
					case "MS4525DO_Enabled":
						// airspeedSender closes the sensor and blanks the airspeed when it sees this off.
						globalSettings.MS4525DO_Enabled = val.(bool)
					case "AirspeedZeroOffset":
						globalSettings.AirspeedZeroOffset = val.(float64)
					case "AirspeedScale":
						// Factor on the pitot airspeed (main/airspeed.go). Bounded so that a slip
						// of the finger cannot halve or zero the airspeed.
						if f, ok := val.(float64); ok && validAirspeedScale(f) {
							globalSettings.AirspeedScale = f
						} else {
							log.Printf("handleSettingsSetRequest:json: AirspeedScale %v refused, not %g to %g\n", val, airspeedScaleMin, airspeedScaleMax)
						}
					case "DEBUG":
						globalSettings.DEBUG = val.(bool)
					case "DisplayTrafficSource":
						globalSettings.DisplayTrafficSource = val.(bool)
					case "ReplayLog":
						v := val.(bool)
						if v != globalSettings.ReplayLog { // Don't mark the files unless there is a change.
							globalSettings.ReplayLog = v
						}
					case "SwitchBoard_Enabled":
						globalSettings.SwitchBoard_Enabled = val.(bool)
					case "Radio_Enabled":
						globalSettings.Radio_Enabled = val.(bool)
					case "BleParser_Enabled":
						globalSettings.BleParser_Enabled = val.(bool)						
					case "TraceLog":
						globalSettings.TraceLog = val.(bool)
					case "AHRSLog":
						globalSettings.AHRSLog = val.(bool)
					case "PersistentLogging":
						globalSettings.PersistentLogging = val.(bool)
						setPersistentLogging(globalSettings.PersistentLogging)
					case "IMUMapping":
						// [forward, 0]: the signed sensor axis (+-1 X, +-2 Y, +-3 Z)
						// that points to the nose; only the first entry is used.
						var mapping [2]float64
						if !settingsFloatArray(val, mapping[:]) {
							log.Printf("handleSettingsSetRequest:IMUMapping: expected [forward, 0], got %v\n", val)
							continue
						}
						forward := int(mapping[0])
						if forward == 0 || forward < -3 || forward > 3 {
							log.Printf("handleSettingsSetRequest:IMUMapping: forward axis %d not in +-1..3\n", forward)
							continue
						}
						if globalSettings.IMUMapping[0] != forward {
							globalSettings.IMUMapping = [2]int{forward, 0}
							// The orientation quaternions were derived with the old
							// forward axis: drop them so the restarted AHRS levels
							// again, as the orientation wizard's second step does.
							globalSettings.SensorQuaternion = [4]float64{0, 0, 0, 0}
							globalSettings.AHRSTrim = [2]float64{}
							globalSettings.MagSensorQuaternion = [4]float64{0, 0, 0, 0}
							if myIMUReader != nil {
								myIMUReader.Close()
							}
							globalStatus.IMUConnected = false // Force a restart of the IMU reader
						}
					case "AttitudeSourcePriority":
						// Ordered list of INTERNAL, NETWORK, RB-SERIAL and SERIAL:<device>.
						// Unknown names and duplicates are dropped, an empty list reads as
						// ["INTERNAL"].
						list, ok := val.([]interface{})
						names := make([]string, 0, len(list))
						for _, v := range list {
							if name, isString := v.(string); isString {
								names = append(names, name)
							} else {
								ok = false
							}
						}
						if !ok {
							log.Printf("handleSettingsSetRequest:AttitudeSourcePriority: expected a list of names, got %v\n", val)
							continue
						}
						globalSettings.AttitudeSourcePriority = normalizeAttitudePriority(names)
					case "AttitudeSerialInDevice":
						// The RB-02 serial device. Not checked against the serial outputs:
						// an RB-02 on an RB-01 output is fine, an RB-09 on it is not (see
						// docs/settings-reference.md).
						if name, ok := val.(string); ok {
							globalSettings.AttitudeSerialInDevice = strings.TrimSpace(name)
						} else {
							log.Printf("handleSettingsSetRequest:AttitudeSerialInDevice: expected a string, got %v\n", val)
						}
					case "AttitudeSerialInBaud":
						if f, ok := val.(float64); ok && f >= 1200 && f <= 4000000 {
							globalSettings.AttitudeSerialInBaud = int(f)
						} else {
							log.Printf("handleSettingsSetRequest:AttitudeSerialInBaud: %v refused, not 1200 to 4000000\n", val)
						}
					case "SensorQuaternion":
						var q [4]float64
						if settingsFloatArray(val, q[:]) {
							globalSettings.SensorQuaternion = q
							globalSettings.AHRSTrim = [2]float64{}
							// The magnetometer alignment hangs off this; rebuild it.
							globalSettings.MagSensorQuaternion = makeMagOrientationQuaternion()
							myIMUReader.Close()
							globalStatus.IMUConnected = false // Force a restart so the AHRS picks it up
						}
					case "MagField":
						// Local field magnitude, uT. 0 restores the
						// World Magnetic Model at the GPS position.
						if f, ok := val.(float64); ok && f >= 0 && f < 100 {
							globalSettings.MagField = f
						}
					case "MagDip":
						// Local inclination, deg positive down. 0 restores the
						// World Magnetic Model.
						if f, ok := val.(float64); ok && f > -90 && f < 90 {
							globalSettings.MagDip = f
						}
					case "AHRSEngine":
						if e, ok := val.(string); ok && (e == "simple" || e == "kalman") {
							globalSettings.AHRSEngine = e
						}
					case "MagSensorQuaternion":
						var q [4]float64
						if settingsFloatArray(val, q[:]) {
							globalSettings.MagSensorQuaternion = q // read per sample, takes effect at once
						}
					case "AccelGain", "AccelOffset":
						// Accelerometer calibration, applied per sample before
						// the AHRS. C and SensorQuaternion were derived with the
						// old values: cage again after changing them.
						var v [3]float64
						if !settingsFloatArray(val, v[:]) {
							log.Printf("handleSettingsSetRequest:%s: want 3 numbers\n", key)
							continue
						}
						ok := true
						for _, x := range v {
							if key == "AccelGain" && x != 0 && (x < 0.5 || x > 1.5) || key == "AccelOffset" && math.Abs(x) > 0.5 {
								ok = false
							}
						}
						if !ok {
							log.Printf("handleSettingsSetRequest:%s: %v out of range (gain 0.5..1.5 or 0, offset +-0.5 g)\n", key, v)
							continue
						}
						if key == "AccelGain" {
							globalSettings.AccelGain = v
						} else {
							globalSettings.AccelOffset = v
						}
					case "MagAxisMappingX", "MagAxisMappingY", "MagAxisMappingZ":
						// Set together below: one row alone is not a rotation.
						row := key[len("MagAxisMapping")] - 'X'
						if !settingsFloatArray(val, magRows[row][:]) {
							log.Printf("handleSettingsSetRequest:%s: want 3 numbers\n", key)
							magRows[row] = [3]float64{math.NaN()} // refuses the set
						}
						magRowsSet = true
					case "Dump1090Gain":
						globalSettings.Dump1090Gain = (val.(float64))
					case "PPM":
						globalSettings.PPM = int(val.(float64))
					case "AltitudeOffset":
						globalSettings.AltitudeOffset = int(val.(float64))
					case "RadarLimits":
						globalSettings.RadarLimits = int(val.(float64))
						radarUpdate.SendJSON(globalSettings)
					case "RadarRange":
						globalSettings.RadarRange = int(val.(float64))
						radarUpdate.SendJSON(globalSettings)
					// Serial Management with Capabilities and Baud support
					case "SerialOutput":
						modelItem := val.(map[string]interface{})
						if(modelItem["DeviceString"]!=nil && len(modelItem["DeviceString"].(string))>0 &&
							modelItem["Baud"]!=nil && (modelItem["Baud"].(float64))>0){
								dev := modelItem["DeviceString"].(string)
								serialOut := globalSettings.SerialOutputs[dev]
								serialOut.Baud = int(modelItem["Baud"].(float64))
								serialOut.Capability = uint8(modelItem["Capability"].(float64))
								// Optional; absent keeps the path. Relative paths are refused (off).
								if dumpFile, ok := modelItem["DumpFile"].(string); ok {
									serialOut.DumpFile = validSerialDumpFile(strings.TrimSpace(dumpFile))
								}
								// Optional; absent keeps it. Unknown protocols read as 0 (none).
								if proto, ok := modelItem["InputProtocol"].(float64); ok {
									serialOut.InputProtocol = validSerialInputProtocol(int(proto))
								}
								globalSettings.SerialOutputs[dev]=serialOut
								refreshAttitudeSerialOutputs()
								closeSerial(dev)
						}
					// TODO: This method is obsolete and can be removed
					case "Baud":
						if globalSettings.SerialOutputs != nil {
							for dev, serialOut := range globalSettings.SerialOutputs {
								newBaud := int(val.(float64))
								if newBaud == serialOut.Baud { // Same baud rate. No change.
									continue
								}
								log.Printf("changing %s baud rate from %d to %d.\n", dev, serialOut.Baud, newBaud)
								serialOut.Baud = newBaud
								globalSettings.SerialOutputs[dev] = serialOut
								closeSerial(dev)
							}
						}
					case "WatchList":
						globalSettings.WatchList = val.(string)
					case "GLimits":
						globalSettings.GLimits = val.(string)
					case "OwnshipModeS":
						codes := strings.Split(val.(string), ",")
						codesFinal := make([]string, 0)
						for _, code := range codes {
							code = strings.Trim(code, " ")
							// Expecting a hex string less than 6 characters (24 bits) long.
							if len(code) > 6 { // Too long.
								continue
							}
							// Pad string, must be 6 characters long.
							vals := strings.ToUpper(code)
							for len(vals) < 6 {
								vals = "0" + vals
							}
							hexn, err := hex.DecodeString(vals)
							if err != nil { // Number not valid.
								log.Printf("handleSettingsSetRequest:OwnshipModeS: %s\n", err.Error())
								continue
							}
							codesFinal = append(codesFinal, fmt.Sprintf("%02X%02X%02X", hexn[0], hexn[1], hexn[2]))
						}
						globalSettings.OwnshipModeS = strings.Join(codesFinal, ",")
					case "StaticIps":
						ipsStr := val.(string)
						ips := strings.Split(ipsStr, " ")
						if ipsStr == "" {
							ips = make([]string, 0)
						}

						re, _ := regexp.Compile(`^(([0-9]|[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5])\.){3}([0-9]|[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5])$`)
						err := ""
						for _, ip := range ips {
							// Verify IP format
							if !re.MatchString(ip) {
								err = err + "Invalid IP: " + ip + ". "
							}
						}
						if err != "" {
							log.Printf("handleSettingsSetRequest:StaticIps: %s\n", err)
							continue
						}
						globalSettings.StaticIps = ips
					case "WiFiCountry":
						setWifiCountry(val.(string))
					case "WiFiSSID":
						setWifiSSID(val.(string))
					case "WiFiChannel":
						setWifiChannel(int(val.(float64)))
					case "WiFiSecurityEnabled":
						setWifiSecurityEnabled(val.(bool))
					case "WiFiPassphrase":
						setWifiPassphrase(val.(string))
					case "WiFiIPAddress":
						setWifiIPAddress(val.(string))
					case "WiFiMode":
						setWiFiMode(int(val.(float64)))
					case "WiFiDirectPin":
						setWifiDirectPin(val.(string))
					case "WiFiClientNetworks":
						var networks = make([]wifiClientNetwork, 0)
						for _, rawNetwork := range val.([]interface{}) {
							network := rawNetwork.(map[string]interface{})
							networks = append(networks, wifiClientNetwork{network["SSID"].(string), network["Password"].(string)})
						}
						setWifiClientNetworks(networks)
					case "WiFiInternetPassThroughEnabled":
						setWifiInternetPassthroughEnabled(val.(bool))
					case "EstimateBearinglessDist":
						globalSettings.EstimateBearinglessDist = val.(bool)

					case "OGNAddrType":
						globalSettings.OGNAddrType = int(val.(float64))
						reconfigureTracker = true
					case "OGNAddr":
						globalSettings.OGNAddr = val.(string)
						reconfigureTracker = true
					case "OGNAcftType":
						globalSettings.OGNAcftType = int(val.(float64))
						reconfigureTracker = true
					case "OGNPilot":
						globalSettings.OGNPilot = val.(string)
						reconfigureTracker = true
					case "OGNReg":
						globalSettings.OGNReg = val.(string)
						reconfigureTracker = true
					case "OGNTxPower":
						globalSettings.OGNTxPower = int(val.(float64))
						reconfigureTracker = true
					case "PWMDutyMin":
						globalSettings.PWMDutyMin = int(val.(float64))
						reconfigureFancontrol = true

					case "RemoteSensorDevices", "ControlSerialDevices":
						// More serial devices to read, each the source SERIAL:<Device>
						// (main/remotesensor.go), and the knobs (main/controlport.go): a
						// list of {"Device": "/dev/...", "Baud": n}. Relative paths and
						// duplicates are dropped, a baud outside 1200 to 4000000 reads as
						// the default 115200 (0).
						devs, ok := parseSerialDevices(val)
						if !ok {
							log.Printf("handleSettingsSetRequest:%s: expected a list of {Device, Baud}, got %v\n", key, val)
							continue
						}
						if key == "ControlSerialDevices" {
							globalSettings.ControlSerialDevices = devs
						} else {
							globalSettings.RemoteSensorDevices = devs
						}

					case "Quorum_Offsets":
						// Each source's installation error (main/quorumsettings.go).
						if !setQuorumOffsets(val) {
							log.Printf("handleSettingsSetRequest:json: %s %v refused\n", key, val)
							continue
						}

					default:
						if known, accepted := setQuorumSetting(key, val); known {
							if !accepted {
								log.Printf("handleSettingsSetRequest:json: %s %v refused\n", key, val)
							}
							continue
						}
						log.Printf("handleSettingsSetRequest:json: unrecognized key:%s\n", key)
					}
				}
				if magRowsSet {
					if err := setMagAxisMapping(magRows, magAxesManual); err != nil {
						log.Printf("handleSettingsSetRequest:MagAxisMapping: %s\n", err)
					}
				}
				saveSettings()
				applyNetworkSettings(false, false)
				if reconfigureTracker && detectedTracker != nil {
					writeTrackerConfigFromSettings()
				}
				if reconfigureFancontrol {
					exec.Command("killall", "-SIGUSR1", "fancontrol").Run()
				}
			}
		}

		// while it may be redundant, we return the latest settings
		settingsJSON, _ := json.Marshal(&globalSettings)
		fmt.Fprintf(w, "%s\n", settingsJSON)
	}
}

func setPersistentLogging(persistent bool) {
	if persistent {
		overlayctl("disable")
	} else {
		overlayctl("enable")
	}
}

func handleShutdownRequest(w http.ResponseWriter, r *http.Request) {
	exec.Command("sync").Run()
	exec.Command("systemctl", "poweroff").Run()
}

func doReboot() {
	exec.Command("sync").Run()
	exec.Command("systemctl", "reboot").Run()
}

func handleDeleteLogFile(w http.ResponseWriter, r *http.Request) {
	log.Println("handleDeleteLogFile called!!!")
	clearDebugLogFile()
}

func handleDeleteAHRSLogFiles(w http.ResponseWriter, r *http.Request) {
	files, err := ioutil.ReadDir("/var/log")
	if err != nil {
		http.Error(w, fmt.Sprintf("error deleting AHRS logs: %s", err), http.StatusNotFound)
		return
	}

	var fn string
	for _, f := range files {
		fn = f.Name()
		if v, _ := filepath.Match("sensors_*.csv", fn); v {
			os.Remove("/var/log/" + fn)
			log.Printf("Deleting AHRS log file %s\n", fn)
		}
		analysisLogger = nil
	}
}

func handleDevelModeToggle(w http.ResponseWriter, r *http.Request) {
	log.Printf("handleDevelModeToggle called!!!\n")
	globalSettings.DeveloperMode = true
	saveSettings()
}

func handleRestartRequest(w http.ResponseWriter, r *http.Request) {
	log.Printf("handleRestartRequest called\n")
	go doRestartApp()
}

func handleRebootRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")
	go delayReboot()
}

func handleOrientAHRS(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// For an OPTION method request, we return header without processing.
	// This ensures we are recognized as supporting cross-domain AJAX REST calls.
	if r.Method == "POST" {
		var (
			action []byte = make([]byte, 1)
			err    error
		)

		if _, err = r.Body.Read(action); err != nil {
			log.Println("AHRS Error: handleOrientAHRS received invalid request")
			http.Error(w, "orientation received invalid request", http.StatusBadRequest)
		}

		switch action[0] {
		case 'f': // Set sensor "forward" direction (toward nose of airplane).
			f, err := getMinAccelDirection()
			if err != nil {
				log.Printf("AHRS Error: sensor orientation: couldn't read accelerometer: %s\n", err)
				http.Error(w, fmt.Sprintf("couldn't read accelerometer: %s\n", err), http.StatusBadRequest)
				return
			}
			log.Printf("AHRS Info: sensor orientation success! forward axis is %d\n", f)
			globalSettings.IMUMapping = [2]int{f, 0}
		case 'd': // Set sensor "up" direction (toward top of airplane).
			globalSettings.SensorQuaternion = [4]float64{0, 0, 0, 0}
			globalSettings.AHRSTrim = [2]float64{}
			saveSettings()
			myIMUReader.Close()
			globalStatus.IMUConnected = false // restart the processes depending on the orientation
			ResetAHRSGLoad()
			time.Sleep(2000 * time.Millisecond)
		}
	}
}

func handleCageAHRS(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// For an OPTION method request, we return header without processing.
	// This ensures we are recognized as supporting cross-domain AJAX REST calls.
	if r.Method == "POST" {
		// Optional ?pitch=&roll=: the attitude the aircraft is at, deg (pitch
		// nose up, roll right wing down), e.g. a tailwheel aircraft on the
		// ground. Absent means level, as before.
		var att [2]float64
		for i, name := range []string{"pitch", "roll"} {
			v := r.FormValue(name)
			if v == "" {
				continue
			}
			f, err := strconv.ParseFloat(v, 64)
			if err != nil || math.IsNaN(f) || math.Abs(f) > 45 {
				http.Error(w, fmt.Sprintf("%s must be a number of degrees within +-45, got %q", name, v), http.StatusBadRequest)
				return
			}
			att[i] = f
		}
		CageAHRSAt(att[0], att[1])
	}
}

func handleCalibrateAHRS(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// For an OPTION method request, we return header without processing.
	// This ensures we are recognized as supporting cross-domain AJAX REST calls.
	if r.Method == "POST" {
		CalibrateAHRS()
	}
}

func handleResetGMeter(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// For an OPTION method request, we return header without processing.
	// This ensures we are recognized as supporting cross-domain AJAX REST calls.
	if r.Method == "POST" {
		ResetAHRSGLoad()
	}
}

// handleCalibrateAirspeed zeroes the pitot sensor: POST with the aircraft
// stationary in still air (main/airspeed.go CalibrateAirspeed). 409 when
// there is no sensor or the aircraft is moving, so the HMI can say why.
func handleCalibrateAirspeed(w http.ResponseWriter, r *http.Request) {
	// define header in support of cross-domain AJAX
	setNoCache(w)
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")

	// For an OPTION method request, we return header without processing.
	// This ensures we are recognized as supporting cross-domain AJAX REST calls.
	if r.Method == "POST" {
		if !globalStatus.AirspeedConnected {
			http.Error(w, "no pitot sensor connected", http.StatusConflict)
			return
		}
		if isGPSGroundTrackValid() && mySituation.GPSGroundSpeed > 5 {
			http.Error(w, "the aircraft is moving: zero the pitot sensor at a standstill", http.StatusConflict)
			return
		}
		CalibrateAirspeed()
	}
}

func doRestartApp() {
	time.Sleep(1)
	exec.Command("sync").Run()
	out, err := exec.Command("/bin/systemctl", "restart", "stratux").Output()
	if err != nil {
		log.Printf("restart error: %s\n%s", err.Error(), out)
	} else {
		log.Printf("restart: %s\n", out)
	}
}

// AJAX call - /getClients. Responds with all connected clients.
func handleClientsGetRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	netMutex.Lock()
	clientsJSON, _ := json.Marshal(&clientConnections)
	netMutex.Unlock()
	fmt.Fprintf(w, "%s\n", clientsJSON)
}

func delayReboot() {
	time.Sleep(1 * time.Second)
	doReboot()
}

func handleDownloadLogRequest(w http.ResponseWriter, r *http.Request) {
	//w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=stratux.log")
	http.ServeFile(w, r, "/var/log/stratux.log")
}

func handleDownloadAHRSLogsRequest(w http.ResponseWriter, r *http.Request) {
	// Common error handler
	httpErr := func(w http.ResponseWriter, e error) {
		http.Error(w, fmt.Sprintf("error zipping AHRS logs: %s", e), http.StatusNotFound)
	}

	files, err := ioutil.ReadDir("/var/log")
	if err != nil {
		httpErr(w, err)
		return
	}

	z := zip.NewWriter(w)
	defer z.Close()

	for _, f := range files {
		fn := f.Name()
		v1, _ := filepath.Match("sensors_*.csv", fn)
		v2, _ := filepath.Match("stratux.log", fn)
		if !(v1 || v2) {
			continue
		}

		unzippedFile, err := os.Open("/var/log/" + fn)
		if err != nil {
			httpErr(w, err)
			return
		}

		fh, err := zip.FileInfoHeader(f)
		if err != nil {
			httpErr(w, err)
			return
		}
		zippedFile, err := z.CreateHeader(fh)
		if err != nil {
			httpErr(w, err)
			return
		}

		_, err = io.Copy(zippedFile, unzippedFile)
		if err != nil {
			httpErr(w, err)
			return
		}
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=ahrs_logs.zip")
}

func handleDownloadDBRequest(w http.ResponseWriter, r *http.Request) {
	//w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=stratux.sqlite")
	http.ServeFile(w, r, dataLogFilef)
}

// Upload an update file.
func handleUpdatePostRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	reader, err := r.MultipartReader()
	if err != nil {
		log.Printf("Update failed from %s (%s).\n", r.RemoteAddr, err.Error())
		return
	}

	var temp_filename string
	var upload_filename string

	var base_dir string

	if common.IsRunningAsRoot() {
		base_dir = "/boot/firmware/StratuxUpdates"
	} else {
		base_dir = "."
		log.Printf("not running as root, using base_dir of %s", base_dir)
	}

	// Ensure the upload directory exists. The SD card flow relies on the user
	// creating this path manually; the web flow has no such step, so create it
	// here to avoid a silent failure when os.OpenFile cannot create the file.
	if err := os.MkdirAll(base_dir, 0755); err != nil {
		log.Printf("Update failed from %s (%s).\n", r.RemoteAddr, err.Error())
		return
	}

	for {
		part, err := reader.NextPart()
		if err != nil {
			log.Printf("Update failed from %s (%s).\n", r.RemoteAddr, err.Error())
			return
		}
		if part == nil {
			return
		}

		if part.FormName() != "update_file" {
			continue
		}

		temp_filename = fmt.Sprintf("%s/TMP_%s", base_dir, part.FileName())
		upload_filename = fmt.Sprintf("%s/%s", base_dir, part.FileName())

		fi, err := os.OpenFile(temp_filename, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0666)
		if err != nil {
			log.Printf("Update failed from %s (%s).\n", r.RemoteAddr, err.Error())
			return
		}
		defer fi.Close()
		_, err = io.Copy(fi, part)
		if err != nil {
			log.Printf("Update failed from %s (%s).\n", r.RemoteAddr, err.Error())
			return
		}

		break
	}

	os.Rename(temp_filename, upload_filename)
	log.Printf("%s uploaded %s for update.\n", r.RemoteAddr, upload_filename)
	// Successful update upload. stratux-pre-start.sh handles the rest on next boot.
	go delayReboot()
}

// Upload an update file for Pong
func handlePongUpdatePostRequest(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	log.Printf("request: %s\n",r.URL.RequestURI())
	err := r.ParseMultipartForm(8 << 20)
	if err != nil {
		log.Printf("Step 1 Update failed from %s (%s).\n", r.RemoteAddr, err.Error())
		return
	}
	file, _, err := r.FormFile("pong_update_file")
	if err != nil {
		log.Printf("FormFile returned error %s\n", err.Error())
		return
	}
	fi, err := os.OpenFile("/tmp/update_pong.zip",os.O_WRONLY | os.O_CREATE | os.O_TRUNC, 0666)
	if err != nil {
		log.Printf("Cannot open file for saving (%s)\n", err.Error())
		return
	}
	defer fi.Close()
	_, err = io.Copy(fi, file)
	if err != nil {
		log.Printf("Could not copy file (%s)\n", err.Error())
		return
	}
	log.Printf("Set update mode flag to signal Pong to run the update\n")
	pongSetUpdateMode();

	file.Close()
}

func setNoCache(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
}

func setJSONHeaders(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "application/json")
}

func defaultServer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "max-age=360") // 5 min, so that if user installs update, he will revalidate soon enough
	//	setNoCache(w)
	http.FileServer(http.Dir(STRATUX_WWW_DIR)).ServeHTTP(w, r)
}

func handleroPartitionRebuild(w http.ResponseWriter, r *http.Request) {
	out, err := exec.Command("/usr/sbin/rebuild_ro_part.sh").Output()

	if err != nil {
		addSingleSystemErrorf("partition-rebuild", "Rebuild RO Partition error: %s", err.Error())
	} else {
		addSingleSystemErrorf("partition-rebuild", "Rebuild RO Partition success: %s", out)
	}

}

// https://gist.github.com/alexisrobert/982674.
// Copyright (c) 2010-2014 Alexis ROBERT <alexis.robert@gmail.com>.
const dirlisting_tpl = `<?xml version="1.0" encoding="iso-8859-1"?>
<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.1//EN" "http://www.w3.org/TR/xhtml11/DTD/xhtml11.dtd">
<html xmlns="http://www.w3.org/1999/xhtml" xml:lang="en">
<!-- Modified from lighttpd directory listing -->
<head>
<title>Index of {{.Name}}</title>
<style type="text/css">
a, a:active {text-decoration: none; color: blue;}
a:visited {color: #48468F;}
a:hover, a:focus {text-decoration: underline; color: red;}
body {background-color: #F5F5F5;}
h2 {margin-bottom: 12px;}
table {margin-left: 12px;}
th, td { font: 90% monospace; text-align: left;}
th { font-weight: bold; padding-right: 14px; padding-bottom: 3px;}
td {padding-right: 14px;}
td.s, th.s {text-align: right;}
div.list { background-color: white; border-top: 1px solid #646464; border-bottom: 1px solid #646464; padding-top: 10px; padding-bottom: 14px;}
div.foot { font: 90% monospace; color: #787878; padding-top: 4px;}
</style>
</head>
<body>
<h2>Index of {{.Name}}</h2>
<div class="list">
<table summary="Directory Listing" cellpadding="0" cellspacing="0">
<thead><tr><th class="n">Name</th><th>Last Modified</th><th>Size (bytes)</th><th class="dl">Options</th></tr></thead>
<tbody>
{{range .Children_files}}
<tr><td class="n"><a href="/logs/{{.Path}}">{{.Name}}</a></td><td>{{.Mtime}}</td><td>{{.Size}}</td><td class="dl"><a href="/logs/{{.Path}}">Download</a></td></tr>
{{end}}
</tbody>
</table>
</div>
<div class="foot">{{.ServerUA}}</div>
</body>
</html>`

type fileInfo struct {
	Name  string
	Path  string
	Mtime string
	Size  string
}

// Manages directory listings
type dirlisting struct {
	Name           string
	Children_files []fileInfo
	ServerUA       string
}

// FIXME: This needs to be switched to show a "sessions log" from the sqlite database.
func viewLogs(w http.ResponseWriter, r *http.Request) {
	urlpath := strings.TrimPrefix(r.URL.Path, "/logs/")
	path := "/var/log/" + urlpath
	// Flight logs are listed by /flightlogs from ReplayLogPath (a USB stick or a
	// dedicated partition, when configured) but linked here under /logs/. Serve
	// them from where they actually are; everything else is still /var/log.
	if strings.HasSuffix(urlpath, ".sqlite") {
		flightLog := filepath.Join(globalSettings.ReplayLogPath, filepath.Base(urlpath))
		if _, err := os.Stat(flightLog); err == nil {
			http.ServeFile(w, r, flightLog)
			return
		}
	}
	finfo, err := os.Stat(path)
	if err != nil {
		w.Write([]byte(fmt.Sprintf("Failed to open %s: %s", path, err.Error())))
		return
	}

	if !finfo.IsDir() {
		http.ServeFile(w, r, path)
		return
	}

	names, err := ioutil.ReadDir(path)
	if err != nil {
		return
	}

	fi := make([]fileInfo, 0)
	for _, val := range names {
		if val.Name()[0] == '.' {
			continue
		} // Remove hidden files from listing

		if val.IsDir() {
			mtime := val.ModTime().Format("2006-Jan-02 15:04:05")
			sz := ""
			fi = append(fi, fileInfo{Name: val.Name() + "/", Path: urlpath + "/" + val.Name(), Mtime: mtime, Size: sz})
		} else {
			mtime := val.ModTime().Format("2006-Jan-02 15:04:05")
			sz := humanize.Comma(val.Size())
			fi = append(fi, fileInfo{Name: val.Name(), Path: urlpath + "/" + val.Name(), Mtime: mtime, Size: sz})
		}
	}

	tpl, err := template.New("tpl").Parse(dirlisting_tpl)
	if err != nil {
		return
	}
	data := dirlisting{Name: r.URL.Path, ServerUA: "Stratux " + stratuxVersion + "/" + stratuxBuild,
		Children_files: fi}

	err = tpl.Execute(w, data)
	if err != nil {
		log.Printf("viewLogs() error: %s\n", err.Error())
	}

}

func connectMbTilesArchive(path string) (*sql.DB, map[string]string, error) {
	mbtileCacheLock.Lock()
	defer mbtileCacheLock.Unlock()
	if conn, ok := mbtileConnectionCache[path]; ok {
		if !conn.IsOutdated() {
			return conn.Conn, conn.Metadata, nil
		}
		log.Print("Reloading MBTiles " + path)
	}

	conn, err := sql.Open("sqlite3", "file:"+path+"?mode=ro")
	if err != nil {
		return nil, nil, err
	}
	cacheEntry := NewMbTileConnectionCacheEntry(path, conn)
	cacheEntry.Metadata = readMbTilesMetadata(path, conn)
	if cacheEntry != nil {
		mbtileConnectionCache[path] = *cacheEntry
	}
	return conn, cacheEntry.Metadata, nil
}

func tileToDegree(z, x, y int) (lon, lat float64) {
	// osm-like schema:
	y = (1 << z) - y - 1
	n := math.Pi - 2.0*math.Pi*float64(y)/math.Exp2(float64(z))
	lat = 180.0 / math.Pi * math.Atan(0.5*(math.Exp(n)-math.Exp(-n)))
	lon = float64(x)/math.Exp2(float64(z))*360.0 - 180.0
	return lon, lat
}

func readMbTilesMetadata(fname string, db *sql.DB) map[string]string {
	rows, err := db.Query(`SELECT name, value FROM metadata 
		UNION SELECT 'minzoom', min(zoom_level) FROM tiles WHERE NOT EXISTS (SELECT * FROM metadata WHERE name='minzoom' and value is not null and value != '')
		UNION SELECT 'maxzoom', max(zoom_level) FROM tiles WHERE NOT EXISTS (SELECT * FROM metadata WHERE name='maxzoom' and value is not null and value != '')`)
	if err != nil {
		log.Printf("SQLite read error %s: %s", fname, err.Error())
		return nil
	}
	defer rows.Close()
	meta := make(map[string]string)
	for rows.Next() {
		var name, val string
		rows.Scan(&name, &val)
		if len(val) > 0 {
			meta[name] = val
		}
	}
	// determine extent of layer if not given.. Openlayers kinda needs this, or it can happen that it tries to do
	// a billion request do down-scale high-res pngs that aren't even there (i.e. all 404s)
	if _, ok := meta["bounds"]; !ok {
		maxZoomInt, _ := strconv.ParseInt(meta["maxzoom"], 10, 32)
		rows, err = db.Query("SELECT min(tile_column), min(tile_row), max(tile_column), max(tile_row) FROM tiles WHERE zoom_level=?", maxZoomInt)
		if err != nil {
			log.Printf("SQLite read error %s: %s", fname, err.Error())
			return nil
		}
		rows.Next()
		var xmin, ymin, xmax, ymax int
		rows.Scan(&xmin, &ymin, &xmax, &ymax)
		// tileToDegree gives the north-west corner of a tile, and the rows count from the south:
		// the south edge of the first row is the north edge of the one before it
		lonmin, latmin := tileToDegree(int(maxZoomInt), xmin, ymin-1)
		lonmax, latmax := tileToDegree(int(maxZoomInt), xmax+1, ymax)
		meta["bounds"] = fmt.Sprintf("%f,%f,%f,%f", lonmin, latmin, lonmax, latmax)
	}

	// check if it is vectortiles and we have a style, then add the URL to metadata...
	if format, ok := meta["format"]; ok && format == "pbf" {
		_, file := filepath.Split(fname)
		if _, err := os.Stat(STRATUX_HOME + "/mapdata/styles/" + file + "/style.json"); err == nil {
			// We found a style!
			meta["stratux_style_url"] = "/mapdata/styles/" + file + "/style.json"
		}

	}
	return meta
}

// Scans mapdata dir for all .db and .mbtiles files and returns json representation of all metadata values
func handleTilesets(w http.ResponseWriter, r *http.Request) {
	files, err := ioutil.ReadDir(STRATUX_HOME + "/mapdata/")
	if err != nil {
		log.Printf("handleTilesets() error: %s\n", err.Error())
		http.Error(w, err.Error(), 500)
	}
	result := make(map[string]map[string]string, 0)
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		if strings.HasSuffix(f.Name(), ".mbtiles") || strings.HasSuffix(f.Name(), ".db") {
			_, meta, err := connectMbTilesArchive(STRATUX_HOME + "/mapdata/" + f.Name())
			if err != nil {
				log.Printf("SQLite open "+f.Name()+" failed: %s", err.Error())
				continue
			}
			result[f.Name()] = meta
		}
	}
	resJson, _ := json.Marshal(result)
	w.Write(resJson)
}

func loadTile(fname string, z, x, y int) ([]byte, error) {
	db, meta, err := connectMbTilesArchive(STRATUX_HOME + "/mapdata/" + fname)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query("SELECT tile_data FROM tiles WHERE zoom_level=? AND tile_column=? AND tile_row=?", z, x, y)
	if err != nil {
		log.Printf("Failed to query mbtiles: %s", err.Error())
		return nil, nil
	}

	defer rows.Close()
	for rows.Next() {
		var res []byte
		rows.Scan(&res)
		// sometimes pbfs are gzipped...
		if format, ok := meta["format"]; ok && format == "pbf" && len(res) >= 2 && res[0] == 0x1f && res[1] == 0x8b {
			reader := bytes.NewReader(res)
			gzreader, _ := gzip.NewReader(reader)
			unzipped, err := ioutil.ReadAll(gzreader)
			if err != nil {
				log.Printf("Failed to unzip gzipped PBF data")
				return nil, nil
			}
			res = unzipped
		}
		return res, nil
	}
	return nil, nil
}

func handleTile(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.RequestURI, "/")
	if len(parts) < 4 {
		return
	}
	idx := len(parts) - 1
	y, err := strconv.Atoi(strings.Split(parts[idx], ".")[0])
	if err != nil {
		http.Error(w, "Failed to parse y", 500)
		return
	}
	idx--
	x, _ := strconv.Atoi(parts[idx])
	idx--
	z, _ := strconv.Atoi(parts[idx])
	idx--
	file, _ := url.QueryUnescape(parts[idx])
	tileData, err := loadTile(file, z, x, y)
	if err != nil {
		http.Error(w, err.Error(), 500)
	} else if tileData == nil {
		http.Error(w, "Tile not found", 404)
	} else {
		w.Write(tileData)
	}
}

func managementInterface() {
	weatherUpdate = NewUIBroadcaster()
	trafficUpdate = NewUIBroadcaster()
	radarUpdate = NewUIBroadcaster()
	situationUpdate = NewUIBroadcaster()
	weatherRawUpdate = NewUIBroadcaster()
	gdl90Update = NewUIBroadcaster()
	alertUpdate = NewUIBroadcaster()
	keypadUpdate = NewUIBroadcaster()
	emsUpdate = NewUIBroadcaster()
	radioUpdate = NewUIBroadcaster()
	autopilotUpdate = NewUIBroadcaster()
	bridgeFloatUpdate = NewUIBroadcaster()
	alertsListUpdate = NewUIBroadcaster()
	timersListUpdate = NewUIBroadcaster()
	playbackUpdate = NewUIBroadcaster()
	go alertsListSender()
	go timersListSender()
	go playbackWatcher()

	http.HandleFunc("/", defaultServer)
	//http.Handle("/logs/", http.StripPrefix("/logs/", http.FileServer(http.Dir("/var/log"))))
	http.Handle("/mapdata/styles/", http.StripPrefix("/mapdata/styles/", http.FileServer(http.Dir(STRATUX_HOME+"/mapdata/styles"))))
	http.HandleFunc("/logs/", viewLogs)

	http.HandleFunc("/gdl90",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleGDL90WS)}
			s.ServeHTTP(w, req)
		})
	http.HandleFunc("/status",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleStatusWS)}
			s.ServeHTTP(w, req)
		})
	// Radio Feature
	http.HandleFunc("/radioStatus",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleRadioWS)}
			s.ServeHTTP(w, req)
		})
	http.HandleFunc("/bridge/float/ws",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleBridgeFloatWS)}
			s.ServeHTTP(w, req)
		})
	// EMS Feature
	http.HandleFunc("/ems",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleEMSWS)}
			s.ServeHTTP(w, req)
		})
	// Alerts Feature
	http.HandleFunc("/alerts",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleAlertsWS)}
			s.ServeHTTP(w, req)
		})
	http.HandleFunc("/alerts/ws",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleAlertsListWS)}
			s.ServeHTTP(w, req)
		})
	// Radio Playback Feature
	http.HandleFunc("/playback/ws",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handlePlaybackWS)}
			s.ServeHTTP(w, req)
		})
	// Keypad Feature
	http.HandleFunc("/keypad",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleKeypadWS)}
			s.ServeHTTP(w, req)
		})
	http.HandleFunc("/situation",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleSituationWS)}
			s.ServeHTTP(w, req)
		})
	http.HandleFunc("/weather",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleWeatherWS)}
			s.ServeHTTP(w, req)
		})
	http.HandleFunc("/traffic",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleTrafficWS)}
			s.ServeHTTP(w, req)
		})
	http.HandleFunc("/radar",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleRadarWS)}
			s.ServeHTTP(w, req)
		})

	http.HandleFunc("/jsonio",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleJsonIo)}
			s.ServeHTTP(w, req)
		})

	http.HandleFunc("/getStatus", handleStatusRequest)
	http.HandleFunc("/charts/view/", handleChartsRequest)
	http.HandleFunc("/charts/export/", handleChartsExportRequest)
	http.HandleFunc("/getSituation", handleSituationRequest)
	http.HandleFunc("/getTraffic", handleTrafficRequest)
	http.HandleFunc("/getTowers", handleTowersRequest)
	http.HandleFunc("/autopilot", handleAutopilotRest)
	http.HandleFunc("/getSatellites", handleSatellitesRequest)
	http.HandleFunc("/getSettings", handleSettingsGetRequest)
	http.HandleFunc("/updates/remote", handleUpdatesRemoteGetRequest)
	http.HandleFunc("/updates/available", handleUpdatesAvailableGetRequest)
	http.HandleFunc("/updates/install", handleUpdatesInstallPostRequest)
	http.HandleFunc("/updates/remote/install", handleFirmwareInstallPost) // a package on a device with esptool (firmware.go)
	http.HandleFunc("/updates/remote/status", handleFirmwareStatusGet)
	http.HandleFunc("/updates/remote/matches", handleFirmwareMatchesGet) // the packages that fit each device (firmwarematch.go)
	// RB-Cloud: rb-cloud.json and the connection check (cloud.go)
	http.HandleFunc("/cloud/status", handleCloudStatusGet)
	http.HandleFunc("/cloud/config", handleCloudConfigPost)
	http.HandleFunc("/cloud/flights", handleCloudFlights)
	registerRbcmd() // the commands to them (rbcmd_rest.go)
	http.HandleFunc("/devices/ports", handleDevicePortsGet) // the USB serial ports, by name (controlport.go)
	http.HandleFunc("/devices", handleDevicesGet) // the RB devices on the serial ports, from their hello (rbdsp.go)
	http.HandleFunc("/display", handleDisplayGet) // the connected displays, from their heartbeat (displays.go)
	http.HandleFunc("/quorum", handleQuorumGet) // the sources compared, for the sensors addon (quorum.go)
	http.HandleFunc("/quorum/offsets", handleQuorumOffsetsGet) // measured from a flight log (quorumoffsets.go)
	// Storage: free space per device, clean recordings and flight logs (storage.go)
	http.HandleFunc("/storage/status", handleStorageStatusGet)
	http.HandleFunc("/storage/clean/playback", handleStorageCleanPlayback)
	http.HandleFunc("/storage/clean/flightlogs", handleStorageCleanFlightLogs)

	// Radio Platback Feature
	http.HandleFunc("/playback", handlePlaybackGet)
	// Resources Feature
	http.HandleFunc("/resources", handleResourcesGet)
	// Addons Feature
	http.HandleFunc("/addons", handleAddonsGet)
	http.HandleFunc("/wx/", handleWxRequest)      // main/wx.go: METAR/TAF proxy for the RB-01 weather addon
	// Settings files edited by the RB-01 settings addon
	http.HandleFunc("/settings/aircraft.json", handleSettingsFileRest)
	http.HandleFunc("/settings/ems.json", handleSettingsFileRest)
	http.HandleFunc("/settings/navigation.json", handleSettingsFileRest)
	http.HandleFunc("/settings/keypad.json", handleSettingsFileRest)
	// GPS Hobbs meter flight log, read-only and live
	http.HandleFunc("/settings/hobbsmeter.json", handleHobbsMeterRest)
	// Resources Flight logs
	http.HandleFunc("/flightlogs", handleFlightLogsGet)
	// Checklist Feature
	http.HandleFunc("/checklist/default/status", handleChecklistRest)
	// Alerts Feature
	http.HandleFunc("/getAlerts", handleAlertsRequest)
	http.HandleFunc("/alert/", handleAlertsPutRequest)
	http.HandleFunc("/alert", handleAlertPost)
	// Magnetometer Feature
	http.HandleFunc("/magnetometer", handleMagnetometerRest)
	http.HandleFunc("/magnetometer/calibrate", handleMagnetometerCalibrate)
	http.HandleFunc("/magnetometer/swing", handleMagnetometerSwing)
	// Timers Feature
	http.HandleFunc("/timers", handleTimersRest)
	// DELETE /timers/<index>
	http.HandleFunc("/timers/", handleTimersRest)
	// The list on connect and on every change
	http.HandleFunc("/timers/ws",
		func(w http.ResponseWriter, req *http.Request) {
			s := websocket.Server{
				Handler: websocket.Handler(handleTimersWS)}
			s.ServeHTTP(w, req)
		})
	// SwitchBoard Feature
	http.HandleFunc("/switches", handleSwitchBoardRest)
	http.HandleFunc("/switches/", handleSwitchBoardRest)
	// Radio Feature
	http.HandleFunc("/radio", handleRadioRest)
	http.HandleFunc("/radio/", handleRadioRest)
	// Addons Bridge
	http.HandleFunc("/bridge/float", handleBridgeFloatSetRequest)
	// EMS Feature
	http.HandleFunc("/getEMS", handleEMSRequest)
	http.HandleFunc("/getEMSMax", handleEMSMaxRequest)
	http.HandleFunc("/getEMSMin", handleEMSMinRequest)
	http.HandleFunc("/setEMS", handleEMSSetRequest)
	// Remote Keypad and Voice Recognition
	http.HandleFunc("/remote/", handleRemoteRequest)
	http.HandleFunc("/getRegion", handleRegionGet)
	http.HandleFunc("/setRegion", handleRegionSet)
	http.HandleFunc("/setSettings", handleSettingsSetRequest)
	http.HandleFunc("/restart", handleRestartRequest)
	http.HandleFunc("/shutdown", handleShutdownRequest)
	http.HandleFunc("/reboot", handleRebootRequest)
	http.HandleFunc("/getClients", handleClientsGetRequest)
	http.HandleFunc("/updateUpload", handleUpdatePostRequest)
	http.HandleFunc("/updatePong", handlePongUpdatePostRequest)
	http.HandleFunc("/roPartitionRebuild", handleroPartitionRebuild)
	http.HandleFunc("/develmodetoggle", handleDevelModeToggle)
	http.HandleFunc("/orientAHRS", handleOrientAHRS)
	http.HandleFunc("/calibrateAHRS", handleCalibrateAHRS)
	http.HandleFunc("/calibrateAirspeed", handleCalibrateAirspeed)
	http.HandleFunc("/cageAHRS", handleCageAHRS)
	http.HandleFunc("/trimAHRS", handleTrimAHRS)
	http.HandleFunc("/resetGMeter", handleResetGMeter)
	http.HandleFunc("/deletelogfile", handleDeleteLogFile)
	http.HandleFunc("/downloadlog", handleDownloadLogRequest)
	http.HandleFunc("/deleteahrslogfiles", handleDeleteAHRSLogFiles)
	http.HandleFunc("/downloadahrslogs", handleDownloadAHRSLogsRequest)
	http.HandleFunc("/downloaddb", handleDownloadDBRequest)
	http.HandleFunc("/tiles/tilesets", handleTilesets)
	http.HandleFunc("/tiles/", handleTile)

	var addr string
	var addrTls string
	if common.IsRunningAsRoot() {
		addr = fmt.Sprintf(":%d", ManagementAddr)
		addrTls = ":443"
	} else {
		addr = ":8000" // Make sure we can run without root priviledges on different port
		addrTls = ":8443"
		if ManagementAddr != defaultManagementAddr { // an explicit -port, e.g. a test beside a running simulator
			addr = fmt.Sprintf(":%d", ManagementAddr)
		}
	}

	go managementInterfaceForServe(addr)
	go managementInterfaceForServeTls(addrTls)
}


func managementInterfaceForServe(addr string){
	log.Printf("web configuration console on port %s", addr);
	if err :=http.ListenAndServe(addr, nil); err != nil {
		log.Printf("managementInterface ListenAndServe: %s\n", err.Error())
	}
}

func managementInterfaceForServeTls(addrTls string){
	// TLS Files
	certFile := "/boot/firmware/server.crt"
	keyFile := "/boot/firmware/server.pem"

	// TLS Setup
	if _, err := os.Stat(keyFile); errors.Is(err, os.ErrNotExist) {
		log.Printf("HTTPS server.crt or server.pem does not exists, creating new keypair...")
		exec.Command("openssl",
		"req","-x509",
		"-newkey","rsa:2048",
		"-keyout","/boot/firmware/server.pem",
		"-out","/boot/firmware/server.crt",
		"-sha256",
		"-days","3650",
		"-subj",
		"/C=EU/ST=Europe/L=City/O=Stratux/OU=Aviation/CN=192.168.10.1",
		"-nodes").Run()
	}

	// HTTPS is required for: Camera, Weather, Remote CORS API, OTA Updates
	if err := http.ListenAndServeTLS(addrTls, certFile, keyFile, nil); err != nil {
		log.Printf("managementInterface ListenAndServeTLS: %s\n", err.Error())
	}
}
