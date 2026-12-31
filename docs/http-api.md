# Stratux HTTP & WebSocket API Reference

Stratux exposes a set of HTTP JSON endpoints and WebSocket streams accessible on the Stratux IP address (default `192.168.10.1`). These are used by the web UI and can also be used by external tools, EFBs, or custom integrations.

---

## HTTP JSON Endpoints

### Status & Telemetry

#### `GET /getStatus`
Returns the current Stratux system status as JSON, including software version, connected devices, message counts, GPS status, CPU temperature, and error list.

Example fields: `Version`, `GPS_connected`, `GPS_satellites_locked`, `UAT_messages_last_minute`, `ES_messages_last_minute`, `CPUTemp`, `Errors`, `FLARM_In_connected` (FLARM serial-in port open), `AttitudeSerialIn_connected` / `AttitudeSerialIn_receiving` (RB-02 `$RBATT` serial-in port open / valid sentence in the last second), `FLARM_In_receiving` (valid `$PFLAU`/`$PFLAA` in the last 10 s), `FLARM_In_targets` (aircraft the FLARM reports receiving, `$PFLAU` RX from the FLARM serial-in or GPS port; 0 after 10 s without one)

The receiver of the position (`main/gpsbackup.go`): `GPS_Source`, `OWN`, `RB-SERIAL` (the backup) or `""` while there is no valid fix; `GPS_Backup_Ready`, the backup has a 3D fix now, in use or not; `GPS_Backup_Device`, its device, `""` while `GPS_Backup_RBSerial` is off. `GPS_connected` and `GPS_detected_type` are about the own GPS only. `/getSituation` and the flight log carry `GPSSource`, the receiver of that position.

Also carries the GPS Hobbs meter (`main/hobbsmeter.go`): `HobbsTimeMinutes` (the whole flight log, flight in progress included) and `HobbsFlightMinutes` (the flight in progress, 0 on the ground). Both are live; the RB-01 Aircraft plate adds `HobbsTimeMinutes` to the `propellerTime` / `engineTime` base values of `settings/aircraft.json`, and its Propeller and Engine tiles open the Logbook plate (`#/logbook`), which lists `GET /settings/hobbsmeter.json` and reads it again whenever `HobbsTimeMinutes` changes.

And the terrain function (`main/terrain.go`), updated once a second: `Terrain_State` (`OFF`, `CLEAR`, `CAUTION`, `WARNING`, `UNAVAILABLE`), `Terrain_Reason` (why unavailable: `NO_FIX`, `POOR_FIX`, `NO_RATE`, `OFF_GRID`, `GRID_BAD`), `Terrain_Phase` (`GROUND`, `CRUISE`, `TAKEOFF`, `LANDING`, each held 10 s before it changes), `Terrain_Suppressed` (near a field, no alert), `Terrain_ClearanceFt` (lowest predicted height above terrain in the next 60 s, 0 if not evaluated) and the threat on the path: `Terrain_TimeToThreatS`, `Terrain_ThreatLat`, `Terrain_ThreatLon`, `Terrain_ThreatElevationFt` (0 when there is none), and `Terrain_AglFt`, the GPS altitude above the grid cell under the aircraft. It can be negative, and is valid while `Terrain_AglValid` is true: a usable fix over the grid, on the ground too, whatever the state (0 otherwise). See [tech-debt/terrain-alerts.md](tech-debt/terrain-alerts.md).

And the sensor health the RB-01 `sensors` addon (`web/RB-01/addons/js/sensors.js`) reads, which decides every state itself from these, the rest of `/status`, `/situation`, `/getSettings` and `/getEMS`. Set by `publishSensorHealth` (`main/sensors.go`) once a second, the chips on detection, the dongles by `sdrWatcher`. Ages are in ms, -1 = never: `IMU_Chip` (IMU found and its I²C address, `""` while none), `IMU_AgeMs` (since the last good IMU read), `Mag_Chip` (the magnetometer read with the IMU, `""` = none fitted), `Mag_AgeMs` (since the last sample the magnetometer checks accepted), `Mag_Fault` (why the last sample was refused, `""` if accepted), `Baro_Chip`, `ES_Dongle` / `UAT_Dongle` / `OGN_Dongle` / `AIS_Dongle` (the SDR assigned to the band, `"SDR"` plus its USB serial; `""` = none), `EMS_AgeMs` (since the last `POST /setEMS` frame), `EMS_OAT_Received` (a sender has posted `outsidetemperature` since start), `Attitude_Active` (the attitude source in use, `""` for none), `Attitude_LoadSource` / `Attitude_TurnSource` / `Attitude_HeadingSource` (the source of the load factor and slip, of the turn rate, of the magnetic heading; `""` for none), `Attitude_Healthy` (`INTERNAL`, `NETWORK`, `RB-SERIAL`: working or not, listed in `AttitudeSourcePriority` or not) and `Attitude_InternalAgeMs` (since the internal AHRS engine's last valid attitude). `Attitude_Healthy` also has `SERIAL:<device>` for each serial input. Serial devices (`main/remotesensor.go`, once a second): `RemoteSensors`, one entry per serial input (`AttitudeSerialInDevice`, serial outputs with `InputProtocol` `1`, `RemoteSensorDevices`) with `Device`, `Source` (`SERIAL:<device>`), `Opened`, `Offers` (what it sent valid data for in the last 3 s: `H` horizon, `L` load factor and slip, `T` turn rate, `M` magnetic heading, `B` barometer, `A` airspeed, `O` OAT), `Ever` (the same since start), `AgeMs` (since its last valid sentence), `Sentences` and `Rejected` (`$RB...` sentences with a good and a wrong checksum since start); `Quorum`, the comparison of the sources (`main/quorum.go`): for `Horizon`, `Heading`, `Baro` and `Airspeed` the `State` (0 no compare, 1 OK, 2 a source isolated, 3 miscompare), how many sources are `Paired` and `Voting`, the `Source` shown and the `Isolated` ones (separated by a space), and `SelfTest` (0 not run, 1 passed, 2 failed); `Airspeed_Source` (`INTERNAL` the pitot sensor, `SERIAL:<device>`, `""` none or the bridge).

And what a **u-blox** receiver reports about itself, for the RB-01 `gnssdiag` addon (`main/gnssdiag.go`, polled every 2 s; they are logged in the `status` table with the rest, every 30 s). Other receivers leave the ages at -1 and the texts empty. Diagnostics only: the position does not depend on them. Interference, antenna faults, spoofing and a faulty satellite raise silent alerts titled `GNSS …`, listed and logged. `GNSS_Firmware`, `GNSS_Hardware`, `GNSS_Module`, `GNSS_Protocol` (UBX protocol version). `GNSS_RF_AgeMs` is the age of: `GNSS_Jamming` (0 not checked, 1 none, 2 visible but fix OK, 3 critical and no fix), `GNSS_JammingCW` (narrow-band interference, 0 to 255 strong), `GNSS_Noise`, `GNSS_AGC` (0 to 8191), `GNSS_Antenna` (0 starting, 1 not known, 2 OK, 3 short, 4 open) and `GNSS_AntennaPower` (0 off, 1 on, 2 not known). `GNSS_Status_AgeMs` is the age of: `GNSS_Spoofing` (0 not checked, 1 none, 2 indicated, 3 several indications; protocol 18 and later) and `GNSS_FirstFixMs`. `GNSS_RAIM_AgeMs` is the age of the last NMEA GBS sentence: `GNSS_RAIM_ErrorH` / `GNSS_RAIM_ErrorV` (expected error, 1 sigma, m; -1 = the receiver could not check) and `GNSS_RAIM_FailedSat` (the satellite it found faulty, `""` = none).

#### `GET /devices`
The RB device (RB-02 family, RB-11) on each configured serial port, from its hello `$RBDSP` (`main/rbdsp.go`): a list with one entry per port, serial outputs included, sorted by `device`. `available` is true for 30 s after a hello, and `source` is then `"hello"`. An RB-11 with no hello is known from the two texts it sends at its start: `source` is `"boot"`, with `image`, `version` and `serial` only, until the port closes. Otherwise `source` is `"none"`, `ageMs` is -1 and every other value is empty or 0. `product` is the product line (2 = RB-02, 11 = RB-11), `version` the software version, `serial` the serial number, `image` the firmware model, `chip`, `features` (letters), `protocol` the command protocol version and `groups` the command groups it obeys, hexadecimal. A port is heard only if RB-01 reads it: `AttitudeSerialInDevice`, `RemoteSensorDevices`, `ControlSerialDevices`, or a serial output with `InputProtocol` `1` or `2`. It says who the device is, not whether its data is valid. Field meaning: rb-platform `docs/remote-commands.md`. For the RB-01 settings page, which asks every 5 s.

#### `/rbcmd`: commands to the RB devices
`main/rbcmd_rest.go`, since 2026-12-30, for the RB-01 `devicecommands` addon. The full interface is in rb-platform `docs/rbp-008/interfaces.md`, E. All answer 403 while `RBCMD_Enabled` is `false`. A refusal is `{"reason": "…"}`.

| Address | Answer |
|---|---|
| `GET /rbcmd/catalogue` | the known commands: `version`, `groups`, `models`, `commands` |
| `GET /rbcmd/targets` | the serial ports of the settings: `id` (the path, as in `GET /devices`), `label`, `open`, `held` (a firmware install has it), `readBack` (RB-01 reads its answers), `model` (from `RBCMD_Devices`) and `offer`, the commands its device obeys |
| `POST /rbcmd` | sends one command to one port: `{"target": "/dev/…", "name": "LIGHT", "values": ["60"]}`, or `"line": "LIGHT,60"` in place of name and values. `"confirmed": true` says that the pilot confirmed; `"raw": true` sends values the catalogue does not accept. 200 `{id, line, class, result}` = written. 403 not from here, or not while the aircraft moves (over 5 kt, an airspeed over 30 kt, or a GPS fix lost while moving: then only display commands, `QNH`, `QNHAUTO`, `CALIBRATION`, `ATTRATE`, `MAGALIGN` and `MAGCAL` with `START`, `ACCEPT` or `CANCEL` go), 404 no such port, 409 `{line, class, reason}` = ask the pilot with this text and send again with `confirmed`, 422 not valid, 429 less than 250 ms after the one before to this port, 503 the port is closed or held |
| `GET /rbcmd/history?since=<id>` | the last 100 commands after that id, the oldest first: `id`, `time`, `target`, `line`, `class`, `result`, `reason`, `answers` (what the device said in the 5 s after) |

`result` is `sent` (up to 2 s), `confirmed` (the device sent the line back: it understood it, which does not say that it did it), `no answer` (it may have done it; RB-01 never sends a command again by itself), `not readable` (RB-01 does not read this port) or `failed` (not written). Each command written is a row in the `alerts` table of the flight log, `Event` = `rbcmd`. The serial number in `RESET` and `OFF` is cut to its last 4 characters there, in the daemon log and in the history.

The knobs of `ControlSerialDevices` are in `/status` as `ControlDevices`, once a second: `Device`, `Opened`, `UsedBy` (who has the port when it is not opened for that reason, else `""`), `AgeMs` (since its last valid `$RB` sentence, -1 = never; a knob is silent until it is used) and `Sentences`.

`GET /devices/ports` is the USB serial ports by the names that stay the same in another socket: a list of the paths in `/dev/serial/by-id/`, `[]` when there is none.

#### `GET /display`
The browser displays connected to this RB-01 (`main/displays.go`): a dictionary by display id with those heard in the last 60 s, `{}` if none. `name` (`""` = not set), `width` and `height` of the browser window, `audio` (the beeper) and `audioAlerts` (the alert sounds), `page` (`"#/map"`), `panels` (the open ones of `left`, `right`, `top`, `bottom`), `default` (a knob works it, `main/displaycmd.go`), `address` (IP) and `ageMs` since the last heartbeat. For the RB-01 `displays` addon.

It is filled by the **heartbeat** each display writes on the `/keypad` WebSocket every 10 s and at a change (`web/RB-01/services/servicedisplay.js`): `{"type": "heartbeat", "id": "…", "name", "width", "height", "audio", "audioAlerts", "page", "panels", "default"}`, 4096 bytes at most. Anything else written there is ignored.

#### `PUT /remote/voice`
Sent on to every display on the `/keypad` WebSocket, for rbvoice and the `displays` addon: `{"source": "voice", "target": "primario", "key": "map", "status": 0}`. `key` is a key or a screen word of `settings/keypad.json`; `status` 0 is a press, 2 a hold. A display with a name ignores another `target` (letter case apart); one without a name, and a message with an empty `target`, match everything. With `targetId` (optional, an id of `GET /display`) only that display acts, whatever the names. `source` `"remote"` marks a knob key of the addon: a display showing the addon ignores it.

#### `GET /quorum`
The sources of each function as of the last comparison (`main/quorum.go`, 5 times a second), for the RB-01 `sensors` addon, which asks once a second while it is open. `{"Functions": [...]}`, empty before the first vote; one entry each for `Horizon`, `Heading`, `Baro`, `Airspeed`, with the columns of the flight log table `quorum` and in `Sources` those of `quorum_source` (`docs/tech-debt/sensor-quorum.md` §5.6).

#### `GET /quorum/offsets?reference=NETWORK`
Measures the installation offsets (`Quorum_Offsets`) from the newest of the last 10 flight logs that has at least 60 s of level flight with the reference and another source voting (`main/quorumoffsets.go`); it changes nothing. Level flight: GPS fix, 40 kt or more, under 300 ft/min, under 10° of bank. `reference` is a source as in `AttitudeSourcePriority`, taken as right. Replies `{"Log", "Reference", "Sources": [{"Source", "Roll", "Pitch", "Heading", "AltitudeFt", "AirspeedKt", "Samples"}], "Refused": [...]}`: the median difference from the reference, `null` where there was nothing to measure, and in `Refused` what was left out because it was not steady (the central 80 % spreads over more than twice the comparison threshold) or is beyond the setting's limit. `400` for an unknown reference, `404` with no usable log, `409` while another measurement runs.

#### `GET /getSituation`
Returns the current GPS/AHRS situation: position, altitude, track, speed, vertical speed, and attitude (pitch/roll/slip-skid) if AHRS is connected.

The attitude values of one answer are of one sample, the GPS values of one update, the barometer values of one update (`main/situationcopy.go`; the WebSocket sends the same). Values the daemon cannot read at the moment are repeated, then marked not valid: attitude `3276.7` after 1 s, `GPSFixQuality` 0 after 3 s; for the barometer, `BaroLastMeasurementTime` stops.

`IndicatedAirSpeed` (knots, 0 = no airspeed source) comes from the MS4525DO pitot-static sensor when one is recognised on the I²C bus (`main/airspeed.go`, `airspeedSender`; see [hardware/sensors.md](hardware/sensors.md)), together with `PitotPressure` (Pa, after the zero offset and filter), `PitotTemperature` (°C) and `PitotLastMeasurementTime`; the airspeed is multiplied by the `AirspeedScale` setting (position error correction, default 1), the pressure is not. Without one, an external airspeed board feeds it with `POST /bridge/float` and the JSON body `{"ias_mps": <m/s>}` (`main/managementinterface.go`, `handleBridgeFloatSetRequest`), which converts to knots; that key is ignored while the pitot sensor is connected. The RB-01 HMI shows it in place of `GPSGroundSpeed` on the speed gauge, the attitude tape and the bottom bar whenever it is above 0, labelled `IAS`, and falls back to ground speed labelled `GS` otherwise (`web/RB-01/services/servicesituation.js`).

`GPSHDOP` and `GPSPDOP` are the horizontal and position dilution of precision from the receiver's last GSA sentence with a fix (0 = none received yet; an empty field keeps the last value). They are shown on the web UI's GNSS page (`#/gnss`, `web/plates/gnss.html`) and the RB-01 GNSS diagnostics addon (`#/addons/gnssdiag`), and feed nothing else: the accuracy fields come from GST, or from the HDOP when there is no GST.

`AirQualityIndex` (1..5, UBA scale, 0 = no sensor), `AirQualityTVOC` (ppb), `AirQualityECO2` (ppm, estimated from volatile organics: not a CO or CO₂ measurement), `AirQualityValidity` (`normal`, `warm-up`, `start-up`, `invalid`, empty = no sensor) and `AirQualityLastMeasurementTime` come from the ENS160 gas sensor when one is recognised on the I²C bus (`main/airquality.go`; see [hardware/sensors.md](hardware/sensors.md#air-quality-sensor)). `BaroHumidity` (%RH) comes from a BME680 baro or, without one, an AHT20/AHT21 (`main/humidity.go`).

#### `GET /getTowers`
Returns all ADS-B ground towers that have been received, as a JSON object keyed by `"(lat,lng)"`. Each entry includes:
- `Lat`, `Lng` — tower coordinates
- `Signal_strength_last_minute`, `Signal_strength_max`
- `Messages_last_minute`, `Messages_total`

Useful for coverage mapping and signal analysis.

#### `GET /getSatellites`
Returns all GNSS satellites currently being tracked, with signal levels and fix status per satellite.

#### `GET /getClients`
Returns all currently connected GDL90 clients (EFBs, apps) with their IP addresses and connection metadata.

#### `GET /getRegion`
Returns the currently selected region as JSON: `{"IsSet": true, "Region": "US"}` or `{"IsSet": false}`. Region values: `US`, `EU`.

---

### Settings

#### `GET /getSettings`
Returns the full `stratux.conf` settings as JSON. All fields are returned, including those not exposed in the web UI (see [Advanced Settings](#advanced-settings) below).

#### `POST /setSettings`
Accepts a JSON body with one or more settings fields to update. Changes are applied immediately and persisted to `stratux.conf`.

Example:
```json
{ "UAT_Enabled": true, "ES_Enabled": true, "PPM": -5 }
```

One serial output port is changed per request with a `SerialOutput` object, for a device already in `SerialOutputs`; the port is reopened with the new values:

```json
{ "SerialOutput": { "DeviceString": "/dev/serialout_nmea0", "Baud": 38400, "Capability": 8, "DumpFile": "/var/log/serialout_nmea0.log", "InputProtocol": 1 } }
```

`DumpFile` and `InputProtocol` are optional (absent keeps the current value). They are about what the port **receives**, read by one reader per port in `main/network.go` (`serialInputReader`), which runs only when one of them is set:

- `DumpFile`: with an absolute path, every byte received is appended to that file, raw, with no timestamps or framing; the file and its folder are created if missing. Empty or a relative path = off. Under `/var/log` the file can be downloaded from `/logs/`.
- `InputProtocol`: `0` none, `1` `$RBATT`/`$RBAIR` from an RB-02 or RB-11: the port is the source `SERIAL:<port>` (list it in `AttitudeSourcePriority`), and `RB-SERIAL` when `AttitudeSerialInDevice` is empty. `2` messages only, for a display: `$RBDSP` and `$RBDIA`, nothing else, and the port is no source. An RB-09 prints back all it receives: with `1` RB-01 would read its own attitude as that of another device. Unknown values read as `0`, as `2` does in an RB-01 before 2026-12-30.

A port with either set is opened even when its `Capability` is 0. A serial output port and `AttitudeSerialInDevice` are separate inputs: do not configure the same device in both (the second opener gets errors or half the data). `AttitudeSerialInDevice` has no dump.

#### `POST /setRegion`
Sets the region. Accepts JSON: `{"Region": "US"}` or `{"Region": "EU"}`. This applies the region change at runtime (UAT band selection, OGN behavior); note that it does **not** itself write `stratux.conf` — persistence is handled by the region-change path, not an explicit settings save in the handler.

---

### Logs & Data

#### `GET /logs/`
Browse and download log files via HTTP. Useful for remote diagnostics without SSH access. Serves `/var/log`; a `*.sqlite` name is looked up in `ReplayLogPath` first, so the links from `/flightlogs` work wherever the flight logs are kept.

#### `GET /flightlogs`
Lists the SQLite flight logs in `ReplayLogPath` (written when the `ReplayLog` setting is on) as `[{Name, Size, ModTime, Path}]`, with `Path` under `/logs/`.

#### `GET /settings/hobbsmeter.json`
The GPS Hobbs meter's flight log (`main/hobbsmeter.go`): one entry per flight, a flight being the time the GPS ground speed stays above 50 km/h (opened after 5 s above, closed after 60 s below, so a touch-and-go does not split it). Only a fix with a horizontal accuracy under 30 m counts towards opening a flight, and a leg with less than a minute above the threshold is dropped when it closes, so a GPS wandering in a hangar or a high-speed taxi leaves no entry. Read-only over HTTP; the file of the same name under `settings/` (the boot partition on RB devices) is hand-editable and is flushed at most every 5 minutes, at landing and at shutdown — this endpoint answers from memory, so it is live and returns `[]` before the first flight, when the file does not exist yet.

```json
[
  {
    "departureTime": "2026-09-17T10:23:45Z",
    "departureLatitude": 41.952841,
    "departureLongitude": 12.50197,
    "departureAltitudeMeters": 35,
    "landedTime": "2026-09-17T11:10:02Z",
    "landedLatitude": 41.952841,
    "landedLongitude": 12.50197,
    "landedAltitudeMeters": 35,
    "hobbsTimeMinutes": 45
  }
]
```

`departureTime` is the first second above the threshold, `landedTime` the last drop below it (RFC 3339 UTC, GPS time), altitudes are GPS MSL in meters, `hobbsTimeMinutes` the seconds above the threshold truncated to minutes. The flight in progress is present with an empty `landedTime`; after a power cut it stays in the log as last flushed.

#### `GET /settings/deviation.json`
Magnetic declination (variation), a static file generated from the World Magnetic Model by `scripts/gen_deviation.py`. The generator writes one grid per region under `settings/databases/deviations/` and `deviation.json` is the one in use, a copy of one of them (`europe.json` as shipped):

| File | Grid, 1° nodes | Covers |
|---|---|---|
| `europe.json` | 27°N 32°W to 72°N 45°E | Canary Islands and Azores to Moscow, Cyprus to North Cape |
| `usa.json` | 17°N 180°W to 72°N 64°W | CONUS, Alaska (Aleutians east of 180°), Hawaii, Puerto Rico |
| `canada.json` | 41°N 142°W to 84°N 52°W | All of Canada up to northern Ellesmere |

Each grid is at sea level, evaluated at `date` (decimal year) and valid from `validFrom` to `validTo`. `declination[i][j]` (degrees, East positive: magnetic = true − declination) is the value at latitude `planimetry.start.lat + i * step.lat` and longitude `planimetry.start.lon + j * step.lon`, both ends included; `annualChange[i][j]` is its rate in degrees per year. Interpolate bilinearly between the four nodes around the position and add `annualChange * (year - date)`: over the validity window this stays within 0.06° of the full model in Europe, 0.08° in the USA and 0.15° in Canada south of 78°N, well inside the model's own uncertainty (about 0.3–0.5° at mid latitudes). North of about 70°N in the Canadian Arctic the horizontal field is under 6000 nT, the WMM caution zone where the model and any magnetic compass degrade; there the grid is up to 0.8° off. Regenerate the grids when NOAA publishes the next model.

```json
{
    "model": "WMM-2025",
    "validFrom": 2025.0,
    "validTo": 2030.0,
    "date": 2027.5,
    "planimetry": {"start": {"lat": 27, "lon": -32}, "end": {"lat": 72, "lon": 45}},
    "step": {"lat": 1, "lon": 1},
    "declination": [[-9.4, -9.0, …], …],
    "annualChange": [[0.17, 0.17, …], …]
}
```

#### `GET /downloadlog`
Downloads the current debug log file.

#### `GET /downloadahrslogs`
Downloads AHRS log files as a zip archive.

#### `GET /downloaddb`
Downloads the traffic/message database.

#### `POST /deletelogfile`
Deletes the current debug log file.

#### `POST /deleteahrslogfiles`
Deletes all AHRS log files.

---

### System Control

#### `POST /reboot`
Reboots the Raspberry Pi.

#### `POST /shutdown`
Shuts down the Raspberry Pi.

#### `POST /restart`
Restarts the Stratux software without rebooting the Pi.

#### `POST /develmodetoggle`
**Enables** Developer Mode (equivalent to tapping the version number in the web UI Settings page). Despite the name this is one-way — it only ever sets `DeveloperMode` to `true`; it does not toggle it back off. To disable Developer Mode, clear it via `POST /setSettings` (`{"DeveloperMode": false}`).

#### `POST /roPartitionRebuild`
Rebuilds the read-only filesystem partition. Use with caution — intended for recovery scenarios.

---

### AHRS Calibration

#### `POST /orientAHRS`
Triggers AHRS orientation detection.

#### `POST /calibrateAHRS`
Calibrates the gyro zero (`D`): averages the IMU for 5 s at the AHRS rate. Do it at rest with the engine off; the time and IMU die temperature go to `GyroCalibrated`.

#### `POST /cageAHRS`
Cages the AHRS with the aircraft at rest: averages the IMU for 5 s, re-solves the accelerometer offset of the axis carrying gravity so the corrected reading is 1 g (`AccelOffset`), stores the corrected reading as `C`, and derives `SensorQuaternion` so that this reading is the given attitude.

Optional parameters (query or form), degrees, within ±45:
- `pitch` — nose up positive, default 0
- `roll` — right wing down positive, default 0

Without them the current attitude becomes level, as before. A tailwheel aircraft is caged on the ground at its ground attitude, e.g. `POST /cageAHRS?pitch=11&roll=0`; the AHRS then reads 11° parked and 0° in level flight. Use the attitude read from a reference (a certified attitude indicator, or an inclinometer on the longerons): an error in it becomes the same error in flight. Replies `400` when a parameter is not a number within ±45.

#### `POST /trimAHRS`
Moves the internal attitude by a small step, with no measurement: turns `SensorQuaternion` about the aircraft's pitch or roll axis, and `MagSensorQuaternion` with it. The horizon follows within a few seconds. Unlike `Quorum_Offsets`, which only corrects the comparison, this changes what the pilot sees.

Parameters (query or form), degrees, at least one, each step within ±1; the total has no limit:
- `pitch` — nose up positive
- `roll` — right wing down positive

Replies the total since the last cage, `{"Pitch": 0.3, "Roll": -0.1}`, also in `AHRSTrim` of `/getSettings`. `400` for a bad step. `409` with the reason when the aircraft may be flying (above 5 kt, the fix lost while moving, or an airspeed above 30 kt), with no IMU, or before the first cage. A tailwheel aircraft starts from `POST /cageAHRS?pitch=11`, then trims.

#### `POST /resetGMeter`
Resets the G-meter min/max values.

#### `POST /magnetometer/calibrate`
One step of the magnetometer calibration, `{"Action": "start"}`:

| `Action` | Does |
|---|---|
| `start` | Empties the envelope and collects a new one, AUTOCAL off. No magnetic heading until `store` or `cancel` |
| `store` | Fits an ellipsoid to the readings and stores its centre and half ranges. `409` with what is missing, for example after a flat turn; the collection goes on. Enough: one full circle level, one banked 45° right, one 45° left |
| `cancel` | Goes back to the calibration before `start`. A restart does the same |
| `autocal-on`, `autocal-off` | The finished envelope goes on growing with what the sensor sees, or is frozen. Stored |

Replies the live magnetometer object, the same as `GET /magnetometer`: `Calibrating` while collecting, `AutoCal` with AUTOCAL on. `409` with the reason as text when the action is refused, `400` for an unknown one. Without a finished calibration `AHRSMagHeading` is 3276.7 and `MagBody.Valid` is false (`main/magcalibration.go`). `PUT` (store) and `POST` (apply) `/magnetometer` still take a whole envelope, as `test/magnetometer_check -flightlog` prints it, without the check of `store`. A `PUT` with `Calibrating` true stores only its `Offset`.

#### `GET /magnetometer/swing`, `POST /magnetometer/swing`
Finds how the magnetometer chip is turned, for any board (`main/magswing.go`). It needs a finished calibration with AUTOCAL off, the aircraft on the ground, and a GPS fix since the start or the `MagDip` setting. `{"Action": "start"}`, then:

| `Action` | Does |
|---|---|
| `start` | Begins, or begins again, with north |
| `mark` | The unit points at the next of magnetic north, east, south, west and is still. Answers after 2 s. Always turn right |
| `finish` | Proposes the mapping, from two points or more. Nothing is stored |
| `apply` | Stores it in `MagAxisMappingX/Y/Z` and sets the heading `Offset` to 0. At once, no restart |
| `cancel` | Ends it, nothing stored |

Replies the state, as `GET` does: `Active`; `Holding` while a point is averaged; `Next`, the point to mark; `Turned`, the degrees to the right since the last point taken, now; `Points` (`Name`, `Taken`, `Pitch`, `Roll`, and `Turn`, the degrees to the right since the point before); `Result` after `finish` (`Rows`, `SkewDeg`, `DipDeg`, `Deviation` per point, `ErrDeg`), else `null`; `Reason`, why the last action was refused or the discovery ended. `409` with the reason as text when refused: a refused `mark` can be repeated. `400` for an unknown action.

```sh
curl -d '{"Action":"start"}' http://192.168.10.1/magnetometer/swing
```

#### `POST /calibrateAirspeed`
Zeroes the pitot airspeed sensor: averages 2 s of differential pressure into the `AirspeedZeroOffset` setting. The RB-01 *Zero Airspeed* button (Settings → Hardware) calls it and reads the new offset back from `/getSettings` 2.6 s later. Do it with the aircraft stationary in still air and the pitot cover off. Replies `409` with a plain-text reason when no pitot sensor is connected or the GPS reports the aircraft moving (> 5 kt).

---

### OTA Update

#### `GET /updates/available`
The RB-Cloud packages for this unit's model, as an array: `component`, `version`, `file`, `md5sum`, `size`, and `installed`, the version on this unit (`-1` when missing). `[]` also when RB-Cloud cannot be reached or refuses; the reason is in the daemon log.

#### `GET /updates/remote?model=RB-11`
The packages RB-Cloud has for another product, such as a remote sensor connected to this unit. Without `model`, those of this unit. The same array, but nothing is compared with what is installed: ignore `installed`. A model is letters, digits, `-` and `_`, at most 32 characters, case-sensitive; any other gives `[]`, as every error does.

```sh
curl 'http://192.168.10.1/updates/remote?model=RB-11'
```

#### `GET /updates/remote/matches`
For each device of `GET /devices`, the packages that match it, as an array: `device`, `image` and `version` from its hello, `model` (the RB-Cloud folder), `packages` (rows of `/updates/remote`, the newest first) and `reason`, why there is none. A match has the whole image name of the device and a number higher than its version: `1.7.4` is 174. It asks RB-Cloud, so it can take some seconds.

#### `POST /updates/remote/install`
Downloads one of these packages and writes it with `esptool` on a device connected by USB, in the background. `file` is a row of `/updates/remote`, `device` one of `GET /devices`. RB-01 stops using that serial port during the install. The package must match the device at that moment; `"manual":true` takes any package, at your own risk. **Whether the package works on the device, and whether the aircraft is on the ground, are not checked.** The settings of the device are kept when the package has them in the same place as the device. Otherwise nothing is written, and the install ends as `failed` with `erase` true in the status: `"erase":true` in the request then writes it all the same, and the settings and the compass calibration can be erased. Answers `202` started, `400` a field is missing, `404` the device is not in the settings, `409` an install is running or the package does not match.

```sh
curl -X POST http://192.168.10.1/updates/remote/install -d '{"model":"RB-11","file":"C3-SIM-BENCH-1-20261228","device":"/dev/ttyACM0","manual":true}'
```

#### `GET /updates/remote/status`
The running install, or the last one since the start of the daemon: `state` (`idle`, `running`, `done`, `failed`), `message` (the step, or the reason of a failure), `device`, `file`, `log` (the end of the output of `esptool`), `erase` (nothing was written, because the settings of the device cannot be kept). `done` means written and verified by `esptool`, not that the device works.

#### `POST /updates/install`
Installs one row of `/updates/available` on this unit, in the background. Never for a package of another model. 400 with the reason, and nothing is started, when `file` or `component` has other characters than letters, digits, `.`, `_` and `-` (none of `.` and `-` first), when `md5sum` is not 32 hex digits, or when `rb-cloud.json` has an unusable `base_url`, `device_id` or `authorization`.

#### `POST /updateUpload`
Upload a `.deb` OTA update package directly via HTTP POST (multipart form).

#### `POST /updatePong`
Upload firmware for the Pong ADS-B receiver.

---

### Radio

#### `GET /radio`
The radios of the `Radio` setting as an array, with their live state. `ws://…/radioStatus` pushes the same array on a change.

#### `POST /radio/{index}`
Changes one radio. The body holds the fields that change; what it leaves out keeps its value. A refused command raises an `EVENT_TYPE_RADIO_COMMAND_NOT_OK` alert and leaves that field as it was.

| Field | Meaning |
|---|---|
| `FrequencyActive`, `FrequencyStandby` | MHz as a string, such as `"118.030"` |
| `LabelActive`, `LabelStandby` | Station names. Empty after a new frequency from an EFB (`$PMRRC`, `$PGRMC`), which sends no name |
| `Dual` | Dual watch. On the `SDR` driver the radio takes turns on active and standby, one tuner hearing one place at a time, and the active channel always wins |
| `Enabled` | `true` selects this radio and disables the others. On the `SDR` driver `false` turns the receiver off |
| `VolumeLevel` | `SDR` only, 0 to 100. 0 is the off position: `Enabled` goes `false` and the receiver releases the dongle and the sound device, whatever else the body says. `Enabled` `true` brings the radio back on its last level. A level alone does not turn it on, as `Enabled` also selects between radios |
| `SquelchLevel` | `SDR` only, 0 to 100 dB above the noise, of which the plate's slider covers 0 to 10. 0 holds the squelch open |
| `Record` | `SDR` only. Save received audio to the recording folder |

With `"Driver": "SDR"` these become commands to the `rb-sdr-radio` daemon, sent through the float bridge (`main/radio.go`; the contract is `docs/RB-SDR-RADIO-IF-v1.1.md` in that repository):

| Field | Bridge key |
|---|---|
| `FrequencyActive` | `sdrradiofreq`, the channel name in MHz, from 108.000 to 136.990. Below 118 only the 50 kHz grid of the VOR band exists |
| `FrequencyStandby` with `Dual` on | `sdrradiofreqsecondary`, the channel name in MHz. 0 when `Dual` is off, when the radio is off, or while the standby is not a channel |
| `VolumeLevel` | `sdrradiovolume` |
| `SquelchLevel` | `sdrradiosquelch` |
| `Record` | `sdrradiorecord`, 0 or 1 |

`FrequencyActive` must be a channel name: 25 or 8.33 kHz from 118.000 to 136.990, where names ending 20, 45, 70 and 95 do not exist, or the 50 kHz grid from 108.000 to 117.950. Anything else is refused, so the radio stays on its channel. `FrequencyStandby` is not checked, as the plate's spinner passes through names that are not channels. It reaches the radio with `Dual` on, and otherwise takes effect when swapped to active.

The serial radios keep the COM band: the plate stops at 118 for them.

`Enabled` decides whether the receiver runs. With no SDR radio enabled, `sdrradiofreq` is 0, the bridge's empty frequency, and the daemon releases the dongle and the sound device. That includes selecting another radio. `FrequencyActive` is kept and can still be changed while off; enabling the radio tunes it. Volume, squelch and `Record` keep working as settings.

A level named in a body is always sent, even if it equals the stored value, as a stored 0 can also mean the daemon is on its own default.

The bridge is held in memory, so with `Radio_Enabled` set the levels, `Record` and both frequencies are sent again at start-up, 0 if the radio is disabled. A level of 0 is not sent, because it cannot be told from a level never set, and `Record` is not sent until it has been chosen. The daemon's own defaults apply in those cases.

What the radio is really doing is on the same bridge, in the `sdrradio*` status keys of `ws://…/bridge/float/ws`. The radio plate shows `sdrradiofreqactive` as the active channel, the reply to `sdrradiofreq`, as the VOR plate does with `vorfreqactive`, and marks `sdrradiofreqheard`.

---

### Alerts

#### `GET /getAlerts`
Every alert raised since the daemon started, oldest first, as an array.

| Field | Meaning |
|---|---|
| `Id` | The raise time as the integer `HHMMSScc`: 19:06:44.55 is `19064455`, 00:00:00.00 is `0`. Unique in the list, taking the next free centisecond if needed. Not ordered: a flight can cross midnight and the GPS steps the clock, so do not sort by it. |
| `Type` | Event type, the row of `settings/alertsMapping.json` |
| `Title` | Text of the alert, can be empty |
| `Tts` | Text a voice client (rbvoice) speaks for the alert; `""` means silent. Always present. With `Alerts_Tts` off it is always `""`. Otherwise it is the text the producer set (`POST /alert` `Tts`, `""` included), else the `en-US` mapping row `Text` of the type. Also written to the flight log `alerts` table. |
| `Timestamp` | When it was raised |
| `TimestampEnd` | When its condition was last seen. The same as `Timestamp` for a one-shot event. `TimestampEnd - Timestamp` is the overall duration, which counts the gaps of a condition that came back. |
| `Active` | The condition has not been seen to go. It clears when an EMS update finds the rule out of that colour, not when the updates stop. Always false for a one-shot event. |
| `ActiveSeconds` | Time actually spent in the condition, without those gaps |
| `DaemonPlays` | The daemon plays the alert's sound on the aircraft's audio, so a display plays no sound for it (TER-500). True only for a terrain alert while `Audio_Enabled` is on, its row has a sound and the sounds folder is there; false for every other alert. Absent from an older daemon. |

Today only the alerts raised by a rule and "EMS data lost" have a condition to follow. The rules include the callouts (`BANK`, `OVERSPEED`, `LOWSPEED`, `ALTSEL`, rows `EVENT_TYPE_<RULE>_<COLOUR>` with a `Group`), which read probes the daemon publishes once a second in flight (`main/callouts.go`): `attitude_bank`, `speed_kt`, `speed_low_kt` and `altitude_selected_dev_ft`. They are in `GET /getEMS` and the `/ems` socket like any probe, but not in the flight log's EMS table. `altitude_selected_dev_ft` is published only once the selected altitude is captured: the HMI's altitude bug posts it to `POST /bridge/float` as `{"selected_altitude_ft": <feet on the QNH>}`, 0 for off, and the daemon compares it with the baro altitude on the bridge's `qnh`. The times use the system clock, so a duration spanning a GPS clock step can be off.

#### `ws://…/alerts`
One alert, with the fields above, each time an alert is raised. Nothing is sent when an alert changes: a client sounds an alarm for every frame, so a client that wants the state reads `/getAlerts`.

**Callouts.** A mapping row with `"Transient": true` (the radar altimeter heights `EVENT_TYPE_RALT_500` … `_10` and `_MINIMUMS`) is raised like any other: it has an `Id`, is sent here, played on the Pi and written to the flight log, but it never enters `/getAlerts` (RB-HLR-ALR-360). A row with `"Group": "<toggle>"` plays on a display only while that display's Switchboard flag is on (`AUDIO_STATUS_AGL` is Settings › Audio "Altitude Callouts", on when never set), lights no bell, shows no balloon and never cuts the sound of an alert without a group (RB-HLR-ALR-370). A producer that wants the recorded voice and not rbvoice sends `"Tts": ""`: an absent `Tts` takes the row's `Text`, which rbvoice speaks and the display then leaves silent while the bridge says that rbvoice speaks (`voice_tts`, RB-HLR-ALR-350). Find a type by its `Id` in `/settings/alertsMapping.json` (`en-US`), never by number: rows are appended as features are added. Plan: [tech-debt/radar-altimeter.md](tech-debt/radar-altimeter.md).

---

### Weather (METAR / TAF)

A narrow proxy to aviationweather.gov for the RB-01 weather addon, which cannot call the
provider from the browser (no CORS). `main/wx.go`; plan and requirements in
[tech-debt/metar-taf.md](tech-debt/metar-taf.md). It is not a generic proxy: the host and paths
are fixed and only the parameters below are accepted. The body is the provider's JSON, unchanged;
the addon decodes the raw text itself.

| Endpoint | Forwards to | Parameters |
| --- | --- | --- |
| `GET /wx/metar` | `/api/data/metar?format=json` | `ids` or `bbox` |
| `GET /wx/taf` | `/api/data/taf?format=json` | `ids` |
| `GET /wx/stationinfo` | `/api/data/stationinfo?format=json` | `ids` |

- `ids`: up to 20 station ids of 3-4 letters or digits, comma separated (`LIRZ,LIRQ`), case ignored.
- `bbox`: `minLat,minLon,maxLat,maxLon` in **whole degrees**, at most 6 degrees a side, so the
  provider learns the 1-degree cell and not the aircraft's position.
- `_` is ignored (a cache buster); any other parameter, both `ids` and `bbox`, or a bad value is a
  `400` with `{"Error": "..."}`.

Answers are cached (METAR 2 min, TAF 10 min, station info 24 h) and the daemon calls the provider
at most 10 times a minute. Headers on every answer: `X-WX-Age` (seconds since the provider
answered) and `X-WX-Offline` (`1` when served from the cache because the provider could not be
reached or answered 429/5xx). Over the rate limit an older cached answer is served with its age.
With nothing cached, no connection is a `503` with `X-WX-Offline: 1`; a provider `204` is `[]`;
a provider `400`/`403` is a `502`. User-Agent `RB-Avionics/<version>`, no device or owner id.

Every METAR and TAF answer, fetched, cached or old, is also sent on [`ws://…/weather`](#ws-weather)
as one FIS-B message per report, with `Source: "aviationweather.gov"`. A client asks here and
reads the reports there, just as it reads the UAT ones. Station info is not sent there. Each
request goes to the daemon log on one line:
`wx: GET /wx/metar?bbox=42,12,44,14 from <addr>: 200 cache, age 40 s, 34 sent on /weather`.

---

### Autopilot / direct-to

The waypoint list the internal autopilot flies (`main/autopilot.go`) and its navigation solution,
the same one sent as NMEA to a G5 or an autopilot
([nmea-navigation-output.md](integration/nmea-navigation-output.md)). A waypoint is
`{Lat, Lon, Ele, Status, Cmt}`: `Ele` in feet, 0 meaning "no altitude"; `Status` 0 on the way,
1 the target, 2 passed.

| Method | Effect |
|---|---|
| `GET /autopilot` | The waypoint list |
| `POST /autopilot` | Replaces the list (a JSON array of waypoints) |
| `PUT /autopilot` | Starts flying it (`Active` goes true if the list is not empty) |
| `DELETE /autopilot` | Stops; the list is kept |

#### `ws://…/autopilot`
<a id="ws-autopilot"></a>
One `AutopilotStatus` a second while the `Autopilot_Enabled` setting is on, active or not, and while an external `$GPRMB` is live (below) with the setting off. The
RB-01 HSIs (`#/hsi`, the synthetic view's, `#/autopilot`) draw only this, through
`hsiNavFromAutopilot()` in `web/RB-01/plates/js/hsi.js`, and call it stale 3 s after the last one.
The fields they rely on:

| Field | Meaning |
|---|---|
| `Active` | The autopilot is flying the list. False: the HSI shows `NO NAV` |
| `External` | The solution is an external device's `$GPRMB` from the UDP NMEA forwarder (`AutopilotUdp_Enabled`, `main/autopilotudp.go`), passed through to the outputs as received; the HSIs label it `EXT` instead of `GPS`. `Active` is true while it keeps coming, and the internal autopilot writes no sentence of its own. 3 s after the last one the internal autopilot takes over its destination (a direct-to from where the last sentence found the aircraft) if `Autopilot_Enabled`, or disengages if not. Either way an alert of type 30, `EVENT_TYPE_AUTOPILOT_EXTERNAL_LOST`, says which: `External nav lost: RB direct to <name>` or `External nav lost: autopilot off`. `GPRMB.LegCourse` is derived from the external `$GPRMB` (bearing, distance and cross-track); VNAV is never active. A sentence with status `V`, or without a readable position, is not flown: it changes neither the route nor the engagement, and a live external source that turns to `V` counts as silent |
| `To.Cmt` | Name of the active waypoint |
| `GPRMB.Status` | `A` with a target, `V` without (`NO NAV`) |
| `GPRMB.LegCourse` | Course of the leg, origin to waypoint, degrees true: the course pointer. The origin is the waypoint before, or on a direct-to where the aircraft was when the leg began |
| `GPRMB.XTRKDistance`, `GPRMB.Steer` | Cross-track from the leg in NM, unsigned, and the way to steer: `L` means the aircraft is right of course, `R` left of it |
| `GPRMB.TrueBearing`, `GPRMB.Distance` | Bearing (degrees true) and distance (NM) from the aircraft to the waypoint: TO / FROM, and the display-only OBS |
| `GPRMB.Vnav.Active`, `GPRMB.Vnav.ErrorFt` | Advisory VNAV: the vertical deviation, + above the path, only while `Active` |

The solution is computed only with a valid GPS fix; without one the last solution keeps being
sent, so a client must check the fix itself.

---

### Map Data

#### `GET /tiles/tilesets`
Returns available offline map tilesets.

#### `GET /tiles/{tileset}/{z}/{x}/{y}`
Serves individual map tiles from offline tilesets.

#### `GET /mapdata/styles/…`
Serves vector-tile map style JSON files (referenced by the `stratux_style_url` field in the `/tiles/tilesets` response). Backed by a static file server rooted at `$STRATUX_HOME/mapdata/styles`.

---

### Web UI (static)

#### `GET /`
The root path is a catch-all static file server for the web configuration UI (served from `$STRATUX_WWW_DIR`, default `/opt/stratux/www`). Responses carry a short `Cache-Control: max-age` header. Not a JSON API, but listed here for completeness since it shares the same HTTP server.

---

## WebSocket Streams

All WebSocket endpoints are at `ws://192.168.10.1/<endpoint>`.

#### `ws://…/gdl90`
Live GDL90 binary message stream. This is the same data sent over UDP port 4000 but delivered via WebSocket. Used by the web UI map and traffic display.

#### `ws://…/status`
Live status updates pushed as JSON whenever system status changes.

#### `ws://…/situation`
Live GPS/AHRS situation updates pushed as JSON.

#### `ws://…/weather`
<a id="ws-weather"></a>
Weather text reports, one JSON object per report, sent as they are received. Nothing is buffered:
a client that connects late sees only what arrives after it connected. Sources: the UAT uplink
(FIS-B text) and every `/wx/metar` and `/wx/taf` answer.

| Field | Meaning |
| --- | --- |
| `Type` | `METAR`, `SPECI`, `TAF`, `TAF.AMD` (`TAF.COR`), and from UAT also `WINDS`, `PIREP` |
| `Location` | Station id |
| `Time` | `DDHHMMZ` of the report, `""` when the report has none |
| `Data` | The rest of the report text. A corrected METAR starts with `COR` |
| `LocaltimeReceived` | When the daemon received it |
| `Source` | `UAT` or `aviationweather.gov` |
| `Lat`, `Lon`, `Elev`, `Name` | Station position, elevation in m and name. Internet reports only, left out otherwise |
| `ObsTime` | Observation time in Unix seconds, internet METARs only |

Stratux clients read only the first five fields. The whole report text is
`Type` (with `.` read as a space) + `Location` + `Time` + `Data`. The RB-01 keeps the latest
report of each kind and station in `web/RB-01/services/serviceweather.js`.

#### `ws://…/traffic`
Live traffic updates pushed as JSON.

#### `ws://…/radar`
Radar/NEXRAD data stream.

#### `ws://…/jsonio`
Live traffic as JSON objects, one per message. On connect, sends all currently tracked traffic with valid positions, then pushes updates. Alternative to GDL90 for integrations that prefer JSON.

---

## Advanced Settings

The following settings are available via `/getSettings` and `/setSettings` but are not exposed in the web UI. They are persisted to `stratux.conf`.

### Manual GPS Configuration

Useful when GPS autodetection fails or for non-standard hardware:

| Field | Type | Description |
|-------|------|-------------|
| `GpsManualConfig` | bool | Enable manual GPS config (disables autodetect) |
| `GpsManualDevice` | string | Serial device path, e.g. `/dev/ttyAMA0` |
| `GpsManualChip` | string | Chip type: `ublox6`, `ublox7`, `ublox8`, `ublox9`, `ublox10`, or `ublox` (generic). Any other/empty value leaves the chip unconfigured |
| `GpsManualTargetBaud` | int | Target baud rate, e.g. `115200` |

Example:
```json
{
  "GpsManualConfig": true,
  "GpsManualDevice": "/dev/ttyAMA0",
  "GpsManualChip": "ublox9",
  "GpsManualTargetBaud": 115200
}
```

### Other Advanced Settings

| Field | Type | Description |
|-------|------|-------------|
| `ClearLogOnStart` | bool | Wipe the debug log file on each boot |
| `NoSleep` | bool | Disable sleep mode detection for GDL90 clients. Useful for always-on panel-mount EFIS installations where the display never sleeps |
| `SensorQuaternion` | [4]float64 | AHRS calibration quaternion. Set by the calibration wizard; can be set manually for aircraft-specific alignment |
| `RegionSelected` | int | `0`=none, `1`=US, `2`=EU. Drives UAT band selection and some OGN behavior. Prefer using `/setRegion` |
| `DeveloperMode` | bool | Enables additional SDR diagnostics. Enable via `/develmodetoggle` (one-way) or by tapping the version number in Settings; disable by posting `{"DeveloperMode": false}` to `/setSettings` |

---

## Notes

- All endpoints are HTTP (not HTTPS). Stratux operates on a local Wi-Fi network.
- No authentication is required.
- The default Stratux IP is `192.168.10.1` in AP mode, or the DHCP-assigned address in client mode.
- `Content-Type: application/json` is returned on all JSON endpoints.
- WebSocket connections remain open until the client disconnects.
