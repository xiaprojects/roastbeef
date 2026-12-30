/*
	Copyright (c) 2023 XIAPROJECTS SRL
	Distributable under the terms of The "BSD New" License
	that can be found in the LICENSE file, herein included
	as part of this header.

	alerts.go: Alarm interface
*/

package main

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Resources
const ALERT_MAPPING_JSON_NAME = "alertsMapping.json"
const ALERT_DEFAULT_LANGUAGE = "en-US"
// The folder of the sounds the daemon plays, unless Audio_SoundsDir names another
const ALERT_SOUNDS_DIR = "RB-01/sounds"

// Please define a unique Id and check for collision using the keyword "EVENT_TYPE_"
const (
	EVENT_TYPE_UNKOWN_WARNING           = 0
	EVENT_TYPE_UNKOWN_INFO              = 1
	EVENT_TYPE_TIMER                    = 2
	EVENT_TYPE_SYSTEM_DANGER            = 3
	EVENT_TYPE_SYSTEM_DANGER_BAROMETER  = 4
	EVENT_TYPE_SYSTEM_DANGER_SDR        = 5
	EVENT_TYPE_SYSTEM_DANGER_SETTINGS   = 6
	EVENT_TYPE_STARTUP_INFO             = 7
	EVENT_TYPE_AUTOPILOT_ENGAGE         = 8
	EVENT_TYPE_AUTOPILOT_DISENGAGE      = 9
	EVENT_TYPE_AUTOPILOT_ABEAM          = 10
	EVENT_TYPE_AUTOPILOT_GOTO           = 11
	EVENT_TYPE_RADIO_COMMAND_NOT_OK     = 12
	EVENT_TYPE_EMS_GENERIC_FAILURE		= 13
	EVENT_TYPE_EMS_RULE_YELLOW            = 14
	EVENT_TYPE_EMS_RULE_RED               = 15
	EVENT_TYPE_GPS_NOT_FIXED              = 16
	EVENT_TYPE_TERRAIN_CAUTION            = 17
	EVENT_TYPE_TERRAIN_WARNING            = 18
	EVENT_TYPE_TERRAIN_UNAVAILABLE        = 19
	EVENT_TYPE_CABINAIR_YELLOW           = 20 // EMS rule CABINAIR (rbvoice-aircraft-rules.json, main/ems.go alertTypeFor)
	EVENT_TYPE_CABINAIR_RED              = 21
	EVENT_TYPE_ICINGCARB_YELLOW          = 22 // EMS rule ICINGCARB, main/icing.go probes
	EVENT_TYPE_ICINGCARB_RED             = 23
	EVENT_TYPE_ICINGAIRFRAME_YELLOW      = 24 // EMS rule ICINGAIRFRAME
	EVENT_TYPE_ICINGAIRFRAME_RED         = 25
	// A core function's failure names the function (RB-HLR-ALR-150): pushEventByIdent()
	EVENT_TYPE_SYSTEM_DANGER_ATTITUDE    = 26 // imu-read
	EVENT_TYPE_SYSTEM_DANGER_AIRSPEED    = 27 // airspeed-sensor-read
	EVENT_TYPE_SYSTEM_DANGER_HEADING     = 28 // mag-sensor-read
	EVENT_TYPE_SYSTEM_DANGER_TRAFFIC     = 29 // flarm-feed
	// The external $GPRMB (UDP NMEA forwarder) went silent: main/autopilot.go autopilotExternalCheck
	EVENT_TYPE_AUTOPILOT_EXTERNAL_LOST   = 30
	// The defined types when the mapping did not load: keep it one past the last constant
	EVENT_TYPE_COUNT = EVENT_TYPE_AUTOPILOT_EXTERNAL_LOST + 1
)

// Maximum events in the list
const EVENT_MAX_QUEUE = 100

// How far behind the last Id the clock may be and still be a burst, see newEventId()
const ALERT_ID_BURST_WINDOW = time.Minute

// Resource Parsing
type EventHolder struct {
	Text  string
	Id    string
	Icon  string
	Sound string
	// The Switchboard display toggle that gates the row's sound on a display, "" for none:
	// a callout. Read by the display (servicealerts.js raiseAlert), RB-HLR-ALR-370
	Group string
	// A callout that means something only as it is spoken: broadcast, played and logged,
	// never kept in the alert list. RB-HLR-ALR-360
	Transient bool
}

// Alerts Mapping
var EventLanguages map[string][]EventHolder

// Web Interaction
type Alert struct {
	// Raise time as HHMMSScc, 19:06:44.55 is 19064455 and 00:00:00.00 is 0
	// Unique in the list but not ordered: a flight can cross midnight and the GPS steps the clock
	Id    int
	Type  int
	Title string
	// Set on a new alert. An event without it updates the alert with that Id, see pushEvent()
	Timestamp time.Time
	// Last time the condition was seen, Timestamp until then
	TimestampEnd time.Time
	// The condition has not been seen to go. Always false for a one-shot event
	Active bool
	// Time in the condition, TimestampEnd-Timestamp also counts the gaps of a condition that came back
	ActiveSeconds float64
	// Text a voice client (rbvoice) speaks for the alert, "" for silent. Always in the JSON.
	// Set by pushEvent() on a new alert from Alerts_Tts, the producer's text and the mapping
	Tts string
	// The producer set Tts, "" included: see alertTts(). Not in the JSON
	ttsSet bool
	// The daemon plays the alert's sound on the aircraft's audio, and a display keeps silent
	// so that two speakers never play it out of step (TER-500). Set by pushEvent() on a new
	// alert, see alertDaemonPlays()
	DaemonPlays bool
	// A new alert raised with no sound anywhere: listed and logged, not sent on /alerts,
	// not played and with no Tts. Not in the JSON, see quiet()
	silent bool
}

// quiet is the new alert raised with no sound: the episode of another alert going on under
// a new type, as a terrain warning falling back to a caution (TER-450)
func (a Alert) quiet() Alert {
	a.silent = true
	return a
}

// withTts is the alert with its text to speak set by the producer: "" keeps it silent
func (a Alert) withTts(tts string) Alert {
	a.Tts = tts
	a.ttsSet = true
	return a
}

/*
alertTts().

	The text to speak for a new alert: "" with Alerts_Tts off, whatever the producer set;
	else the producer's text if it set one, "" included; else the en-US mapping row Text
	of the alert's type, "" if the mapping has no row
*/
func alertTts(event Alert) string {
	if !globalSettings.Alerts_Tts {
		return ""
	}
	if event.ttsSet {
		return event.Tts
	}
	if rows := EventLanguages[ALERT_DEFAULT_LANGUAGE]; event.Type >= 0 && event.Type < len(rows) {
		return rows[event.Type].Text
	}
	return ""
}

// Kinds of row in the flight log's alerts table, see logAlertEvent()
const (
	ALERT_LOG_RAISE  = "raise"  // a new alert, Active false for a one-shot event
	ALERT_LOG_REOPEN = "reopen" // a closed alert is active again, same AlertId
	ALERT_LOG_CLOSE  = "close"  // the condition went, TimestampEnd is its last sight
	// No alert: a command sent to a device (rbcmd_journal.go), Title is its line, origin and port
	ALERT_LOG_COMMAND = "rbcmd"
)

// One row of the flight log's alerts table. Alert cannot be logged as it is: its Id
// column would clash with the table's own id, as SQLite column names ignore case
type AlertDataLogger struct {
	Clock         time.Time // when the row was written, with the m=+ of the other tables
	Event         string    // ALERT_LOG_*
	AlertId       int
	Type          int
	Title         string
	Tts           string // what a voice client was given to speak, "" for silent
	Active        bool
	Timestamp     time.Time
	TimestampEnd  time.Time
	ActiveSeconds float64
}

/*
logAlertEvent().

	Writes an alert to the flight log: its raise and every change of Active. The moves of
	the end of an alert that stays active are not written, the close row carries the end.
	Call it without alertsDataMutex: a full log queue blocks
*/
func logAlertEvent(event string, a Alert) {
	logAlert(AlertDataLogger{
		Clock:         time.Now(),
		Event:         event,
		AlertId:       a.Id,
		Type:          a.Type,
		Title:         a.Title,
		Tts:           a.Tts,
		Active:        a.Active,
		Timestamp:     a.Timestamp,
		TimestampEnd:  a.TimestampEnd,
		ActiveSeconds: a.ActiveSeconds,
	})
}

type AlertsStratuxPlugin struct {
	StratuxPlugin
	alertsData      []interface{}
	alertsDataMutex *sync.Mutex
	// The time the last Id was taken from, after newEventId() walked it
	lastIdTime time.Time
}

// Shared instance
var alerts = AlertsStratuxPlugin{}

/*
plugin.InitFunc().

	initialise the mutex and local variables
	load default configuration
	start thread in background, if any
*/
func (alertsInstance *AlertsStratuxPlugin) InitFunc() bool {
	log.Println("Entered AlertsStratuxPlugin init() ...")
	alertsInstance.Name = "Audio"
	alertsInstance.alertsDataMutex = &sync.Mutex{}
	alertsInstance.alertsData = make([]interface{}, 0)
	alertsMapping := STRATUX_WWW_DIR + "settings/" + ALERT_MAPPING_JSON_NAME
	log.Println("AlertsStratuxPlugin Loading Sound Mapping from: ", alertsMapping)
	// Open our jsonFile
	jsonFile, err := os.Open(alertsMapping)
	// if we os.Open returns an error then handle it
	if err != nil {
		fmt.Println(err)
	}
	// defer the closing of our jsonFile so that we can parse it later on
	defer jsonFile.Close()
	// read our opened jsonFile as a byte array.
	byteValue, _ := ioutil.ReadAll(jsonFile)
	err = json.Unmarshal(byteValue, &EventLanguages)
	if err != nil {
		fmt.Println(err)
	}
	log.Println("AlertsStratuxPlugin Loadded Sound Mapping Count: ", len(EventLanguages[ALERT_DEFAULT_LANGUAGE]))
	// Push initial event to track the startup
	alertsInstance.pushEvent(Alert{Type: EVENT_TYPE_STARTUP_INFO, Title: "Startup", Timestamp: time.Now()})
	// Nothing reads the result of aplay: this is the only report of a folder gone missing
	if globalSettings.Audio_Enabled && !soundsDirExists(globalSettings.Audio_SoundsDir) {
		addSingleSystemErrorf("sounds-dir", "Sounds folder not found: %s", soundsDir(globalSettings.Audio_SoundsDir))
	}
	return true
}

/*
plugin.ShutdownFunc().

	set halt variable status to allow thread gracefully exit, if any
*/
func (alertsInstance *AlertsStratuxPlugin) ShutdownFunc() bool {
	log.Println("Entered AlertsStratuxPlugin shutdown() ...")
	return true
}

/*
alerts.pushEventByIdent().

	wide event for System to pipe alerts
	returns the Id as pushEvent()
*/
func (alertsInstance *AlertsStratuxPlugin) pushEventByIdent(ident string, event Alert) int {
	// System wide alert signal mapping
	if(ident=="save-settings" || 
		ident=="disk-space" ||
		ident=="partition-rebuild" ||
		ident=="fs-write"){
			event.Type = EVENT_TYPE_SYSTEM_DANGER_SETTINGS

	} else if (ident=="pressure-sensor-temp-read" ||
	ident=="pressure-sensor-pressure-read" ||
	ident=="BaroBroken" ||
	ident=="baro-source"){
		event.Type = EVENT_TYPE_SYSTEM_DANGER_BAROMETER
	} else if (ident=="sdrconfig" ||
	ident=="ping-missing"){
		event.Type = EVENT_TYPE_SYSTEM_DANGER_SDR
	} else if ident == "imu-read" || ident == "attitude-source" || ident == "attitude-serial-feed" || ident == "attitude-serial-tilt" {
		event.Type = EVENT_TYPE_SYSTEM_DANGER_ATTITUDE
	} else if ident == "airspeed-sensor-read" {
		event.Type = EVENT_TYPE_SYSTEM_DANGER_AIRSPEED
	} else if ident == "mag-sensor-read" {
		event.Type = EVENT_TYPE_SYSTEM_DANGER_HEADING
	} else if ident == "flarm-feed" {
		event.Type = EVENT_TYPE_SYSTEM_DANGER_TRAFFIC
	} else if ident == "ems-feed" {
		event.Type = EVENT_TYPE_EMS_GENERIC_FAILURE
	} else if strings.HasPrefix(ident, "ems-") {
		// An EMS rule alert: the rule typed it (main/ems.go alertTypeFor)
	} else if ident == "terrain-caution" {
		event.Type = EVENT_TYPE_TERRAIN_CAUTION
	} else if ident == "terrain-warning" {
		event.Type = EVENT_TYPE_TERRAIN_WARNING
	} else if ident == "terrain-unavailable" {
		event.Type = EVENT_TYPE_TERRAIN_UNAVAILABLE
	} else {
		// Fallback to system danger
		event.Type = EVENT_TYPE_SYSTEM_DANGER
	}
	return alertsInstance.pushEvent(event)
}

/*
alerts.started().

	The alert function has been started: InitFunc() ran. It does not in a -trace replay,
	where a producer that pushes would only log "too early"
*/
func (alertsInstance *AlertsStratuxPlugin) started() bool {
	return alertsInstance.alertsData != nil
}

/*
alerts.pushEvent().

	wide generic event api to pipe info,warning,danger
	An event with a Timestamp is a new alert
	An event without one updates the alert with that Id, if found: see updateEvent()
	Timestamp tells them apart and not Id, because 0 is the Id of the alert of 00:00:00.00
	Returns the Id, the caller can keep it to update the alert, -1 if nothing was raised or found
*/
func (alertsInstance *AlertsStratuxPlugin) pushEvent(event Alert) int {
	// incoming data without right InitFunc timing
	if alertsInstance.alertsData == nil {
		log.Println("Entered AlertsStratuxPlugin::pushEvent() too early")
		// Event discarded
		return -1
	}
	if event.Timestamp.IsZero() {
		return alertsInstance.updateEvent(event)
	}
	// The type can come from the network, see handleAlertPost(): RB-HLR-ALR-210
	if !alertTypeDefined(event.Type) {
		log.Printf("AlertsStratuxPlugin::pushEvent() undefined event type %d discarded", event.Type)
		return -1
	}
	event.Tts = alertTts(event)
	sound := alertSound(event.Type)
	if event.silent {
		event.Tts, sound = "", ""
	}
	event.DaemonPlays = alertDaemonPlays(event.Type, sound)
	transient := alertTypeTransient(event.Type)
	// Queue the Alert
	alertsInstance.alertsDataMutex.Lock()
	event.Id = alertsInstance.newEventId(event.Timestamp)
	event.TimestampEnd = event.Timestamp
	// A transient row (a callout) is never listed: it would push real alerts out of the
	// list (RB-HLR-ALR-360). It keeps its Id, the flight log and the display still see it
	if !transient {
		alertsInstance.alertsData = append(alertsInstance.alertsData, event)
	}
	// The list is in the order raised: past EVENT_MAX_QUEUE the oldest go, active or not
	// (RB-HLR-ALR-220). An update of a dropped alert finds nothing and returns -1
	if count := len(alertsInstance.alertsData); count > EVENT_MAX_QUEUE {
		copy(alertsInstance.alertsData, alertsInstance.alertsData[count-EVENT_MAX_QUEUE:])
		alertsInstance.alertsData = alertsInstance.alertsData[:EVENT_MAX_QUEUE]
	}
	alertsInstance.alertsDataMutex.Unlock()
	logAlertEvent(ALERT_LOG_RAISE, event)
	// Dispatch event on web interface, if any: every frame there is a new alert with its
	// sound, so a silent one is only on the list
	if !event.silent {
		alertUpdate.SendJSON(event)
	}
	if !transient {
		notifyAlertsListChanged()
	}
	// Play audio locally on RPI, if enabled
	if globalSettings.Audio_Enabled == true && len(sound) > 0 {
		// TODO: Migrate from Wav to Mp3
		soundPath := soundFile(sound)
		// TODO: Let's customisable the player command line
		// TODO: Queue sounds in case of multiple events
		cmd := exec.Command("/usr/bin/aplay", soundPath)
		go startAndWaitCmd(cmd)
	}
	// Event pushed
	return event.Id
}

// alertSound is the en-US mapping row Sound of the type, "" for none
func alertSound(alertType int) string {
	if rows := EventLanguages[ALERT_DEFAULT_LANGUAGE]; alertType >= 0 && alertType < len(rows) {
		return rows[alertType].Sound
	}
	return ""
}

/*
alertDaemonPlays().

	The daemon plays the sound of a new alert of the type on the aircraft's audio and the
	displays keep silent: a terrain alert, while Audio_Enabled is on, its row has a sound and
	the sounds folder is there (TER-500). Every other alert is played by both, as before
*/
func alertDaemonPlays(alertType int, sound string) bool {
	terrainType := alertType >= EVENT_TYPE_TERRAIN_CAUTION && alertType <= EVENT_TYPE_TERRAIN_UNAVAILABLE
	return terrainType && globalSettings.Audio_Enabled && sound != "" && soundsDirExists(globalSettings.Audio_SoundsDir)
}

/*
alertTypeDefined().

	A type is defined if the mapping has a row for it, so a new type needs only its row.
	Without a mapping alerts are still raised (RB-HLR-ALR-060), up to the last constant
*/
// alertTypeByName is the event type whose alertsMapping.json row has Id name, -1 for an
// empty name or one the mapping does not have (or no mapping loaded).
func alertTypeByName(name string) int {
	if name == "" {
		return -1
	}
	for i, row := range EventLanguages[ALERT_DEFAULT_LANGUAGE] {
		if row.Id == name {
			return i
		}
	}
	return -1
}

// alertTypeTransient is true for a row of the loaded mapping marked Transient (RB-HLR-ALR-360)
func alertTypeTransient(alertType int) bool {
	rows := EventLanguages[ALERT_DEFAULT_LANGUAGE]
	return alertType >= 0 && alertType < len(rows) && rows[alertType].Transient
}

func alertTypeDefined(alertType int) bool {
	count := len(EventLanguages[ALERT_DEFAULT_LANGUAGE])
	if count == 0 {
		count = EVENT_TYPE_COUNT
	}
	return alertType >= 0 && alertType < count
}

/*
alerts.updateEvent().

	Copy Active on the alert with the Id of event and, while it is active, move its end to now
	/alerts is not told: every message on it is a new alert, with its sound and balloon.
	The display reads the state from /alerts/ws and decides by itself if to replay the alarm
	A change of Active is written to the flight log, see logAlertEvent()
*/
func (alertsInstance *AlertsStratuxPlugin) updateEvent(event Alert) int {
	alertsInstance.alertsDataMutex.Lock()
	id, logEvent, logged := alertsInstance.updateEventLocked(event)
	alertsInstance.alertsDataMutex.Unlock()
	if logEvent != "" {
		logAlertEvent(logEvent, logged)
	}
	return id
}

// updateEventLocked is updateEvent() with alertsDataMutex held. It returns the Id, and
// the flight log row to write once the mutex is released, "" for none
func (alertsInstance *AlertsStratuxPlugin) updateEventLocked(event Alert) (int, string, Alert) {
	for i := len(alertsInstance.alertsData) - 1; i >= 0; i-- {
		found, ok := alertsInstance.alertsData[i].(Alert)
		if !ok || found.Id != event.Id {
			continue
		}
		if event.Active {
			now := time.Now()
			if found.Active {
				found.ActiveSeconds += now.Sub(found.TimestampEnd).Seconds()
			}
			found.TimestampEnd = now
		}
		// Inactive staying inactive changes nothing
		changed := event.Active || found.Active
		logEvent := ""
		if event.Active && !found.Active {
			logEvent = ALERT_LOG_REOPEN
		} else if !event.Active && found.Active {
			logEvent = ALERT_LOG_CLOSE
		}
		found.Active = event.Active
		alertsInstance.alertsData[i] = found
		if changed {
			notifyAlertsListChanged()
		}
		return found.Id, logEvent, found
	}
	return -1, "", Alert{}
}

/*
alerts.newEventId().

	The time as HHMMSScc, alone it separates the alerts of a flight which is less than 24 hours
	An Id already in the list takes the next free centisecond, or one alert could not be updated
	A burst walks the Ids ahead of the clock, so a new Id starts past the last one: starting
	from the clock, it could take the Id of an alert the list has dropped (RB-HLR-ALR-220),
	and a late update of that alert would change this one. The Id is then later than the
	raise time, which Timestamp keeps. A clock further behind than ALERT_ID_BURST_WINDOW
	has been stepped back, by the GPS or a new day in a test, and the Id follows it again:
	a dropped Id can come back only if both happen together
	Call it with alertsDataMutex held
*/
func (alertsInstance *AlertsStratuxPlugin) newEventId(t time.Time) int {
	if behind := alertsInstance.lastIdTime.Sub(t); behind >= 0 && behind < ALERT_ID_BURST_WINDOW {
		t = alertsInstance.lastIdTime.Add(10 * time.Millisecond)
	}
	for {
		id := t.Hour()*1000000 + t.Minute()*10000 + t.Second()*100 + t.Nanosecond()/10000000
		if !alertsInstance.hasEventId(id) {
			alertsInstance.lastIdTime = t
			return id
		}
		t = t.Add(10 * time.Millisecond)
	}
}

func (alertsInstance *AlertsStratuxPlugin) hasEventId(id int) bool {
	for _, item := range alertsInstance.alertsData {
		if alert, ok := item.(Alert); ok && alert.Id == id {
			return true
		}
	}
	return false
}

/*
soundsDir().

	the folder a value of Audio_SoundsDir names: absolute, or relative to the web folder
	No value is ALERT_SOUNDS_DIR. Only the daemon reads it, the browser has its own copy
*/
func soundsDir(dir string) string {
	if dir == "" {
		dir = ALERT_SOUNDS_DIR
	}
	if filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return filepath.Join(STRATUX_WWW_DIR, dir)
}

// soundFile is the file the daemon plays for a sound of the mapping
func soundFile(sound string) string {
	return filepath.Join(soundsDir(globalSettings.Audio_SoundsDir), sound+".wav")
}

func soundsDirExists(dir string) bool {
	info, err := os.Stat(soundsDir(dir))
	return err == nil && info.IsDir()
}

/*
setSoundsDir().

	change the folder of the sounds, for /setSettings
	A folder that is not there would silence every alert on the aircraft's audio
	Returns false if it is refused, the folder in use stays
*/
func setSoundsDir(dir string) bool {
	if !soundsDirExists(dir) {
		return false
	}
	globalSettings.Audio_SoundsDir = dir
	removeSingleSystemError("sounds-dir")
	return true
}

func startAndWaitCmd(cmd *exec.Cmd) {
	cmd.Start()
	cmd.Wait()
}