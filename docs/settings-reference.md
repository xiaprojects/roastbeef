# Settings Reference (`stratux.conf`)

Every Stratux setting is a field on the `settings` struct in `main/gen_gdl90.go`
(`globalSettings`). The struct is serialized as-is to `stratux.conf`
(`/boot/firmware/stratux.conf` on the Pi, `~/.stratux.conf` for non-root desktop
dev) and is exposed verbatim over the HTTP API:

- `GET /getSettings` returns the whole object.
- `POST /setSettings` accepts a partial object — send only the fields you want to change.

Adding a setting in code is just adding a struct field; it then appears automatically in
the API and is readable by the web UI by field name. See [http-api.md](http-api.md) for the
endpoints and [the integration guide](integration/README.md) for the output transports that
several of these fields configure.

> Field names below are the exact JSON keys. Types are the Go types. "Advanced" marks fields
> that are not surfaced in the standard web UI and are intended to be set via `/setSettings`
> or by editing `stratux.conf` directly.

## Receivers / signal sources

| Field | Type | Description |
|---|---|---|
| `UAT_Enabled` | bool | 978 MHz UAT receiver (FIS-B weather + UAT traffic). |
| `ES_Enabled` | bool | 1090 MHz ES (ADS-B) receiver via `dump1090`. |
| `OGN_Enabled` | bool | 868 MHz OGN/FLARM receiver via `ogn-rx-eu`. |
| `APRS_Enabled` | bool | APRS traffic ingestion (glidernet/OGN path). |
| `AIS_Enabled` | bool | Marine AIS receiver via `rtl_ais`. |
| `Ping_Enabled` | bool | uAvionix Ping external USB receiver (`/dev/ping`, `/dev/pingusb`). |
| `Pong_Enabled` | bool | Pong dual-band external USB receiver (`/dev/pong`). Auto-enables when the device appears. |
| `GPS_Enabled` | bool | GPS/GNSS receiver. |
| `BMP_Sensor_Enabled` | bool | Barometric pressure sensor (BMP280/388/390). |
| `IMU_Sensor_Enabled` | bool | IMU / AHRS sensor (ICM-20948, MPU-9250 family). |
| `MS4525DO_Enabled` | bool | MS4525DO pitot-static airspeed sensor. Default `false`. RB-01 Settings → Hardware → *Airspeed Sensor*. |
| `Radio_Enabled` | bool | Radio function: opens the serial ports of the radios and sends the SDR radio its last settings at start-up. |
| `Radio` | array | Advanced, `stratux.conf` only, not settable through `/setSettings`. One object per radio: `Name`, `Driver` (`SERIAL`, `NMEA` or `SDR`), `Path` (the serial device, unused by `SDR`), and the state `POST /radio/{index}` changes, see [http-api.md](http-api.md). `SDR` drives the `rb-sdr-radio` daemon through the float bridge. |

See [hardware/sdr-and-bands.md](hardware/sdr-and-bands.md),
[hardware/gps.md](hardware/gps.md), [hardware/sensors.md](hardware/sensors.md), and
[hardware/ogn-ais-receivers.md](hardware/ogn-ais-receivers.md) for the hardware each enables.

## Outputs / network

| Field | Type | Description |
|---|---|---|
| `NetworkOutputs` | []networkConnection | UDP outputs. Default: `:4000` GDL90, `:2000` FLARM/NMEA, `:49002` X-Plane/FF-sim. Each entry carries a `Capability` bitmask (see [other-transports.md](integration/other-transports.md)). |
| `SerialOutputs` | map[string]serialConnection | Serial output ports (e.g. EFIS over RS-232/USB), keyed by device: `DeviceString`, `Baud`, `Capability`; for what the port receives, `DumpFile`, the absolute path every received byte is appended to (`""` = off), and `InputProtocol`, `0` none, `2` messages only (`$RBDSP` and `$RBDIA`, for a display such as an RB-09, which prints back all it receives) or `1` `$RBATT` making the port the source `SERIAL:<port>` (and `RB-SERIAL` when no `AttitudeSerialInDevice` is set; and `$RBEMS`/`$RBCYL` from an RB-11 EMS node into the EMS data) in place of `AttitudeSerialInDevice` (which then stays empty; the alert `attitude-serial-feed` watches the port the same way). Set per port in RB-01 Settings > Receiver; see `SerialOutput` in [http-api.md](http-api.md). Do not use the same device as `AttitudeSerialInDevice`. Serializes as `null` when empty. |
| `BleOutputs` | []bleConnection | Bluetooth LE outputs (FLARM/NMEA over GATT — SoftRF-style `FFE0/FFE1` and Nordic UART profiles). |
| `StaticIps` | []string | Additional client IPs to always send GDL90 to (beyond DHCP-lease clients). |
| `SlaveNMEADisplay_SleepMs` | int | Slave NMEA Display (`main/slavenmeadisplay.go`): milliseconds between the `$RBATT`/`$RBAIR` pairs sent on the FLARM/NMEA outputs for a slave display such as an RB-09; `0` sends neither. Default `1000` (1 Hz). Advanced. Format: [slave-nmea-display-format.md](integration/slave-nmea-display-format.md). |
| `DisplayTrafficSource` | bool | Annotate traffic with its source (UAT/ES/OGN) for debugging. |

## Wi-Fi / networking

| Field | Type | Description |
|---|---|---|
| `WiFiCountry` | string | Regulatory country code (affects allowed channels/power). |
| `WiFiSSID` | string | Access-point SSID. |
| `WiFiChannel` | int | Access-point channel. |
| `WiFiSecurityEnabled` | bool | Enable WPA on the AP. |
| `WiFiPassphrase` | string | AP passphrase (when security enabled). |
| `WiFiMode` | int | Wi-Fi mode (access point / client / direct). |
| `WiFiDirectPin` | string | Wi-Fi Direct PIN. |
| `WiFiIPAddress` | string | Static AP IP address (default `192.168.10.1`). |
| `WiFiClientNetworks` | []wifiClientNetwork | Saved networks for client mode. |
| `WiFiInternetPassThroughEnabled` | bool | Route internet from a client-mode uplink to AP clients. |

## GPS

| Field | Type | Description |
|---|---|---|
| `GpsManualConfig` | bool | *Advanced.* Disable autodetect and use the manual fields below. |
| `GpsManualDevice` | string | *Advanced.* Serial device path. Default `/dev/ttyAMA0`. |
| `GpsManualChip` | string | *Advanced.* Chip: `ublox6`, `ublox7`, `ublox8`, `ublox9`, `ublox10`, or `ublox` (generic). Other/empty → unconfigured. |
| `GpsManualTargetBaud` | int | *Advanced.* Target baud after reconfig. Default `115200`. |
| `GPS_Backup_RBSerial` | bool | Default `false`. When RB-01's own GPS has no fix, use the GNSS sentences of the `RB-SERIAL` device (see `AttitudeSerialInDevice`), any device with its own receiver and a 3D fix. No alert: the source is `GPS_Source` in `/status`. RB-01 goes back to its own GPS after 10 s of good fixes. Needs `GPS_Enabled`. While on, a port read as a remote sensor is not opened as the own GPS; if it already was, restart after changing the setting. A `SIM-BENCH` image is accepted too: its position is simulated. `docs/tech-debt/gnss-backup-rb-serial.md`. Set in RB-01 Settings > AHRS. |
| `GPS_Backup_StartDelaySec` | int | Default `10`, 0 to 600. Seconds after the start of the daemon to wait for the own GPS's first fix before the backup is used. After that first fix a loss changes over at once. |

See [hardware/gps.md](hardware/gps.md) for autodetection and chip support.

## Sensors / AHRS

| Field | Type | Description |
|---|---|---|
| `IMUMapping` | [2]int | `[forward, 0]`: the signed accelerometer axis that points to the aircraft nose (`±1` X, `±2` Y, `±3` Z; `-1` when unset, `2` for the RY836AI). Only the first entry is used; it feeds the sensor→aircraft quaternion when the AHRS levels. Set by the orientation wizard or the RB-01 settings addon (AHRS tab); a change through `/setSettings` is validated, drops `SensorQuaternion`/`MagSensorQuaternion` and restarts the IMU so the AHRS levels again from the current attitude. |
| `SensorQuaternion` | [4]float64 | *Advanced.* AHRS calibration quaternion (sensor→aircraft frame). Set by `POST /cageAHRS`; can be set manually for aircraft-specific alignment. |
| `AHRSTrim` | [2]float64 | *Read-only.* Total of the `POST /trimAHRS` steps since the last cage, pitch and roll, degrees. Already in `SensorQuaternion`; a cage or a new mounting clears it. After a trim, change this source's `Quorum_Offsets` entry by the same amount. |
| `MagAxisMappingX/Y/Z` | [3]float64 | Rows of the rotation from the magnetometer die to the accelerometer die: a signed axis permutation for the board layout, or any proper rotation - `test/magnetometer_check -flightlog` fits one from a recorded flight. The persistent alignment input; re-orthonormalized on load, so a few decimals are enough. `POST /setSettings` takes the rows it gets as one set: a set that is no rotation (a reflection, an axis used twice) is refused with a log message and the stored rows stay. All-zero rows mean identity. **Board-specific** - see the table of known orientations in [hardware/sensors.md](hardware/sensors.md); the GY-85 and GY-91 values are not interchangeable. |
| `MagAxisMappingSource` | string | Read-only, for display. Where the rows come from: `discovered` (`POST /magnetometer/swing`), `manual` (`POST /setSettings`), empty for the defaults of the image or a unit set up before 2026-12-25. |
| `MagSensorQuaternion` | [4]float64 | *Derived.* `SensorQuaternion (x) q(MagAxisMapping)`, rebuilt on every cage and whenever the rows change, so `POST /cageAHRS` realigns the compass too. All-zero means "not derived yet". Can be written directly for an experiment, but the next cage replaces it - put a lasting alignment in the rows. |
| `C` | [3]float64 | *Advanced.* Accelerometer reading at the last cage, after the `AccelGain`/`AccelOffset` correction (g). Its length is the G-meter's scale, so after a cage that solved the rest offset it is 1.000. |
| `AccelGain` | [3]float64 | *Advanced.* Accelerometer gain per axis, in the IMU driver's frame: the AHRS uses `(raw − AccelOffset) / AccelGain`. `0` (default) means 1. A gain cannot be measured at rest; it comes from a flight fit against a reference (e.g. the test aircraft: `[0.974, 0, 0.974]`). Accepted 0.5–1.5. **Cage again after changing it.** |
| `AccelOffset` | [3]float64 | *Advanced.* Accelerometer zero offset per axis, g (±0.5). Every `POST /cageAHRS` re-solves the offset of the axis that carries gravity so the corrected reading is exactly 1 g at rest, holding the gains and the other two offsets; it logs a warning when that offset moves more than 20 mg between cages (re-mount, or not at rest). The other two come from a flight fit. **Cage again after changing it.** `mySituation.AHRSAcc*` and the flight log keep the raw readings. |
| `D` | [3]float64 | *Advanced.* IMU gyro zero-bias. |
| `GyroCalibrated` | object | *Read-only.* When and at what IMU die temperature `D` was last calibrated (`POST /calibrateAHRS`). See **Calibration records** below. |
| `AccelCalibrated` | object | *Read-only.* Same for `C` and `SensorQuaternion`, i.e. the last cage (`POST /cageAHRS`). |
| `MagCalibrated` | object | *Read-only.* Same for the magnetometer envelope `MagCalibration`, stamped when a finished calibration is stored, with `POST /magnetometer/calibrate` or `PUT /magnetometer`. In `MagCalibration`, `AutoCal` is AUTOCAL; `Calibrating` is never stored true by a calibration, and from an older release it is read as AUTOCAL. |

#### Calibration records

`GyroCalibrated`, `AccelCalibrated` and `MagCalibrated` share one shape:

```json
{"Time": "2026-09-24T09:05:43Z", "TimeFromGPS": true, "Temperature": 27.8}
```

- `Time`: UTC timestamp from the system clock. `0001-01-01T00:00:00Z` means the calibration was never taken.
- `TimeFromGPS`: whether the system clock had been set from GPS when `Time` was taken. The Pi has no RTC, so without a fix since boot (indoors, for example) `Time` can be off by days.
- `Temperature`: IMU die temperature in °C (`AHRSTemperature`), or `null` when no IMU reported one. For `MagCalibrated` it is still the IMU die on the same board, because the magnetometer has no temperature sensor.

The daemon writes these; `POST /setSettings` ignores them. They record the last calibration *operation*: if `D`, `C` or a quaternion is later edited by hand, the record still shows the last measured calibration.
| `AHRSEngine` | string | Default `"simple"` (an empty or unknown value reads as simple): goflying's Simple AHRS (GPS/accel attitude with gyro smoothing; the compass is a separate tilt-compensated heading). `"kalman"`: goflying's Kalman filter, which fuses gyro, accelerometer, GPS velocity and the calibrated magnetometer into one attitude; the magnetometer gives it roll and heading, so `AHRSGyroHeading` is then magnetic and the filter also estimates the wind. Needs a calibrated magnetometer (`MagSensorQuaternion` and the `/magnetometer` envelope) and the local field, see `MagField`. Can be switched at runtime. |
| `AttitudeSourcePriority` | []string | Default `["INTERNAL"]`: today's behaviour. Ordered list of the attitude sources, `INTERNAL` (the RB-01 IMU through the AHRS), `NETWORK` (the EFIS ADAHRS: `roll_deg`, `pitch_deg`, `heading_deg`, `turn_rate_dps` posted to `/bridge/float` by mag-can-bridge) and `RB-SERIAL` (the `$RBATT` of an RB-02, see `AttitudeSerialInDevice`). The attitude comes from the first healthy source of the list and moves to the next one at once when it fails; it goes back up the list only after 10 s of continuous health. A source not listed is never used. Unknown names and duplicates are dropped when the setting is stored; an empty list reads as `["INTERNAL"]`. Backup in use: alert `attitude-source`, field `AHRSSource` of the situation. `NETWORK` has no freshness check (the bridge keeps no receive time) and publishes no slip and no load factor; `RB-SERIAL` gives a turn rate only from an 18-field `$RBATT`, and never a heading from the gyro yaw of field 3. **The load factor and slip, the turn rate and the magnetic heading each have their own source** (since 2026-12-19, §13 of the document below): a listed `RB-SERIAL` supplies the first two when the source of the attitude does not, and its magnetometer backs up the internal one. See `docs/tech-debt/attitude-source-priority.md`. **The barometer follows the same list** (since 2026-12-11, §12 there): `INTERNAL` the I2C BMP (added last when not listed), `NETWORK` the EFIS `press_alt_m` / `baro_vs_mps` while `airdata_counter_ms` moves, `RB-SERIAL` the RB-02 `$RBAIR`; `BaroSourceType` 5 and 6, alert `baro-source`. Set in the RB-01 settings addon (AHRS tab). |
| `AttitudeSerialInDevice` | string | Default `""` (no reader). Not needed when a serial output port has `InputProtocol` `1` (`SerialOutputs`): that port is then the input of `RB-SERIAL`. Serial device of an RB-02 with NMEA output on, read for `$RBATT` (10 Hz) when `RB-SERIAL` is in `AttitudeSourcePriority`, and for `$RBEMS`/`$RBCYL` (EMS data) whenever set, e.g. `/dev/ttyACM2` or a udev link such as `/dev/rb02` (ACM numbers follow the enumeration order). Reconnects every 4 s; the alert `attitude-serial-feed` is raised after 3 s without a valid `$RBATT` from any input (this device or a `$RBATT` serial output port). **Loopback:** RB-01 sends its own `$RBATT` on its NMEA outputs for a slave display. The RB-02 build ignores the loopback of its own sentences, so an RB-02 on a port that is also an RB-01 output is fine. The loopback happens when an **RB-09** is on the line: RB-01 would read its own attitude back as `RB-SERIAL`. Do not set this to the port of an RB-09. |
| `AttitudeSerialInBaud` | int | Default `115200`, the ESP32 console rate (USB CDC ignores it). Baud of `AttitudeSerialInDevice`. |
| `RemoteSensorDevices` | []{`Device` string, `Baud` int} | Default `null` (none). More serial devices RB-01 opens and reads like `AttitudeSerialInDevice` (`$RBATT`, `$RBAIR`, `$RBEMS`, `$RBCYL`, `$RBDIA`): RB-02s and RB-11 remote sensors in any variant. `Baud` `0` = 115200. Relative paths and duplicates are dropped. **Since 2026-12-23 each serial input is a source of its own**, `SERIAL:<device>` in `AttitudeSourcePriority` (`docs/tech-debt/sensor-quorum.md` §2.3, `main/remotesensor.go`): two devices never mix their values. `RB-SERIAL` is the alias of one device: `AttitudeSerialInDevice`, else the first serial output with `InputProtocol` `1`, else the first entry here. What each device sends now is in `/status` `RemoteSensors`; each function (horizon, load and slip, turn rate, magnetic heading, barometer, airspeed) takes the first source of the list that is healthy for it, so a magnetometer-only or barometer-only node raises no alert for what it never sends. `attitude-serial-feed` names the device and the function it stopped. A remote airspeed (`$RBAIR` field 5, km/h) is used only while the pitot sensor gives none, or when `INTERNAL` is listed below the device; the remote OAT (field 3) is shown, not used. Do not list a device that is also a serial output port. Set in RB-01 Settings > AHRS. |
| `ControlSerialDevices` | []{`Device` string, `Baud` int} | Default `null` (none). The knobs that move the pages: an RB-11 with a knob, an RB-12 (`main/controlport.go`). RB-01 opens each one and reads it through silence, and uses only its messages (`$RBCMD`, `$RBDSP`, `$RBDIA`): it is never a sensor nor the GPS, and has no alert when it is silent. `Baud` `0` = 115200. Use the name in `/dev/serial/by-id/`: it stays the same in another USB socket. A port that is also a remote sensor, the FLARM input, the GPS or a serial output stays with that function; `/status` `ControlDevices` says so. Settings > AHRS > Knobs and RB-12. Its keys work the displays with "This display is the default" on (Settings > Display, kept in that browser). An RB-12 here gets the list of the displays, `$RBSTA,DSP` |
| `RBCMD_Enabled` | bool | Default `true`. Commands to the RB devices (`/rbcmd`, `docs/http-api.md`) |
| `RBCMD_NetworkAllowed` | bool | Default `false`: commands only from the RB-01 screen. `true` = also from the network, but never `RESET` and `OFF`. It can be changed from the RB-01 screen only |
| `RBCMD_Devices` | {path: model} | Default `null`. The model of the device on a port, for a device with no hello `$RBDSP`: one of the `models` of `GET /rbcmd/catalogue`. It chooses the commands offered. Unknown models and relative paths are dropped |
| `Quorum_PitchDeg`, `Quorum_RollDeg`, `Quorum_HeadingDeg`, `Quorum_AltitudeFt`, `Quorum_AirspeedKt`, `Quorum_AirspeedMinKt`, `Quorum_SetSec`, `Quorum_ClearSec` | float64 | Defaults 5, 6, 6, 200, 10, 35, 2, 5 (the Garmin G1000 comparator values, `docs/tech-debt/sensor-quorum.md` §1.3 and §3.3). The limits of the comparison of the sources of one function (`main/quorum.go`, 5 times a second, the sources of `AttitudeSourcePriority`): pitch and roll (deg), heading (deg), pressure altitude (ft), airspeed (kt) and the airspeed below which it is not compared (kt), seconds of disagreement before a miscompare and of agreement before it clears. A missing, zero, negative or too large value reads as the default; `/setSettings` with `0` restores it. With two sources a disagreement is only reported; with three or more, the one that disagrees with all the others is not used until it has agreed for 10 s. Set in RB-01 Settings > AHRS > Sensor Comparison. |
| `Quorum_Offsets` | []{`Source` string, `Roll`, `Pitch`, `Heading`, `AltitudeFt`, `AirspeedKt` float64} | Default `null` (none). What each source reads above the truth in its installation (an AHRS 4° nose-low in level flight: `Pitch` `-4`), taken off before the comparison only: the value shown does not change. `Source` as in `AttitudeSourcePriority`. Limits: roll and pitch ±30, heading ±180, altitude ±2000, airspeed ±50; `/setSettings` refuses a list with an entry beyond them, an unknown source or a duplicate. Never learned by the unit. RB-01 settings addon, AHRS, Installation Offsets: typed, or filled from the last flight log (`GET /quorum/offsets`) and then saved. |
| `MagField` | float64 | *Advanced.* Magnitude of the local geomagnetic field in µT that the Kalman engine references the magnetometer to. `0` (default) uses the World Magnetic Model at the GPS position (`earthfield/`, offline). |
| `MagDip` | float64 | *Advanced.* Inclination of the local field in degrees, positive down (Europe ≈ 55–70). `0` uses the World Magnetic Model at the GPS position. |
| `AltitudeOffset` | int | Barometric pressure-altitude offset. |
| `AirspeedZeroOffset` | float64 | Differential pressure in Pa the MS4525DO pitot sensor reads at zero airflow, subtracted before the airspeed is computed. Set by `POST /calibrateAirspeed` (RB-01 Settings → Hardware → *Zero Airspeed*) with the aircraft stationary; must be measured on the installed unit (see [hardware/sensors.md](hardware/sensors.md)). The sensor itself has no enable setting: it is recognised on the I²C bus. |
| `AirspeedScale` | float64 | Factor on the MS4525DO airspeed: the pitot-static position error correction, measured in flight (1.03 if IAS reads 3 % low). 0.5 to 1.5, default 1; `/setSettings` refuses a value outside the range and a stored one outside it counts as 1. Applied after the 10 Pa deadband. Set in RB-01 Settings → Hardware (see [hardware/sensors.md](hardware/sensors.md)). |
| `GLimits` | string | G-meter limit configuration. |

## SDR tuning

| Field | Type | Description |
|---|---|---|
| `PPM` | int | SDR clock correction in parts-per-million (fallback when not encoded in the dongle serial). |
| `Dump1090Gain` | float64 | *Advanced.* RTL gain for the 1090ES dongle. Default `37.2`. |

## Ownship / traffic

| Field | Type | Description |
|---|---|---|
| `OwnshipModeS` | string | Own aircraft Mode S/ICAO hex address — used to filter your own ADS-B returns. |
| `WatchList` | string | ICAO addresses to flag/watch. |
| `EstimateBearinglessDist` | bool | Estimate distance for bearingless targets (FLARM/Mode-S with no position). |
| `RadarLimits` | int | Radar view altitude limit. |
| `RadarRange` | int | Radar view range. |

## OGN tracker (transmit) config

Used when an OGN/FLARM transmitter is attached (I2C TX module or a serial OGN-Tracker /
GXAirCom / SoftRF). See [hardware/ogn-ais-receivers.md](hardware/ogn-ais-receivers.md).

| Field | Type | Description |
|---|---|---|
| `OGNI2CTXEnabled` | bool | Enable the I2C TX module on `ogn-rx-eu` (omits `-t off`). |
| `OGNAddr` | string | Tracker address (hex). |
| `OGNAddrType` | int | Address type: `0`=random, `1`=ICAO, `2`=FLARM, `3`=OGN. |
| `OGNAcftType` | int | Aircraft type code. |
| `OGNPilot` | string | Pilot name. |
| `OGNReg` | string | Aircraft registration. |
| `OGNTxPower` | int | Transmit power. |

## Projected path

| Field | Type | Description |
|---|---|---|
| `Projection_Minutes` | int | How far ahead RB-01 draws the projected path of the own aircraft (map) and of the traffic (map and radar), in minutes: a whole number from 0 to 20, 0 = no path. `/setSettings` refuses and logs any other value; another value in `stratux.conf` is used as 1. A map or a radar that is open shows a change after it is opened again. Default `1`. See [projected-path.md](projected-path.md). |

## Terrain alerts

`main/terrain.go`, step 1 of [tech-debt/terrain-alerts.md](tech-debt/terrain-alerts.md). All
three take effect at the next evaluation, within a second, with no restart.

| Field | Type | Description |
|---|---|---|
| `Terrain_Enabled` | bool | *Advanced.* The terrain function evaluates the predicted path once a second against the grid that `elevationUrl` in `settings/synthview.json` names, and reports in the `Terrain_*` fields of `/getStatus` and in the flight log's `status` table. Off, it reports `OFF` and keeps no terrain in memory. Default `true` (since 2026-11-24). |
| `Terrain_Alerts_Enabled` | bool | *Advanced.* While `Terrain_Enabled` is on, the function raises its caution, warning and unavailable alerts through the alert pipeline: the display, and `aplay` when `Audio_Enabled` is on. Off, it reports the same with no alert (shadow mode), and turning it off closes the open alert. Default `true` (since 2026-11-24, after the owner tested the alerts and found them working). |
| `Terrain_Alerts_MinSpeedKmh` | int | *Advanced.* GPS ground speed in km/h below which the terrain function counts the aircraft as on the ground (TER-020). Below it nothing is evaluated or announced, the unavailable alert included, and an open alert is closed. `Terrain_State` reads `CLEAR` and `Terrain_ClearanceFt` 0. Below 1 it is 45 kt (83 km/h). `/setSettings` takes 0 to 500 and rounds to a whole km/h. Ground speed, not airspeed: set high, a headwind can take a slow cruise below it. Default `0`, that is 45 kt. |
| `Callouts_Enabled` | bool | The callout probes of `main/callouts.go` (bank, speed, low speed, selected altitude deviation), published once a second while the aircraft flies (the terrain minimum ground speed above). The `BANK`, `OVERSPEED`, `LOWSPEED` and `ALTSEL` rules in `rbvoice-aircraft-rules.json` hold the limits and raise the alerts, once on entering a colour. Off, nothing is published and an open callout closes. Each display mutes its own groups with its Audio flags. Default `true`. |
| `Callouts_SpeedSource` | string | Speed of the overspeed and low speed callouts: `IAS` (no IAS, no speed callout), `IAS_GPS` (GPS ground speed while there is no IAS) or `GPS` (always ground speed, even with an IAS; the rules' limits are then compared with ground speed). `/setSettings` refuses any other value. Default `IAS`. |

## Logging / diagnostics

| Field | Type | Description |
|---|---|---|
| `DEBUG` | bool | Enable debug logging. |
| `TraceLog` | bool | *Advanced.* Record every raw input message (NMEA, dump1090, APRS, …) to `/var/log/stratux/*_trace.txt.gz`, replayable through the daemon with `stratuxrun -trace`. |
| `ReplayLog` | bool | Write the SQLite flight log (`flightlog-<time>.<n>.sqlite` in `ReplayLogPath`, started once GPS has a fix): the broadcast situation/traffic/status/EMS structs, ~1 Hz. Listed by `GET /flightlogs`; replayable through the RB-01 HMI with `test/display/flightlog.py`. Not related to `-replay`, which replays UAT logs. |
| `ReplayLogPath` | string | Directory for the SQLite flight logs (default `/var/log`; a USB stick or dedicated partition works). |
| `AHRSLog` | bool | Write AHRS sensor CSV logs (`sensors_<time>.csv`, one row per IMU read, started once GPS has a fix; downloadable via `/downloadahrslogs`). The `Timestamp` column is the wall-clock time of the row, Unix seconds UTC; `T` is the stratux clock. Columns come in no fixed order: read them by header. |
| `PersistentLogging` | bool | Keep logs across reboots — also makes the filesystem writable (required for dev). |
| `ClearLogOnStart` | bool | *Advanced.* Wipe the debug log on each boot. |
| `DeveloperMode` | bool | Additional SDR diagnostics. Enable via `/develmodetoggle` (one-way) or by tapping the version number; disable via `/setSettings`. |

## Cooling / power / misc

| Field | Type | Description |
|---|---|---|
| `PWMDutyMin` | int | *Advanced.* Minimum fan PWM duty cycle (consumed by the `fancontrol` binary, `fancontrol_main/`). |
| `Alerts_Tts` | bool | Every alert carries a `Tts` text for a voice client such as rbvoice, which speaks alerts from `/alerts`: the producer's text, else the alert mapping `Text`. Off, `Tts` is always `""` and nothing is spoken. Does not affect `Audio_Enabled` or the display's sounds. Default `true`. |
| `Audio_SoundsDir` | string | *Advanced.* Folder of the `.wav` files the daemon plays through `aplay` when `Audio_Enabled` is on: absolute, or relative to the web folder. Default `RB-01/sounds`, which holds every sound the alert mapping names, and `""` reads as the default. `/setSettings` refuses a folder that does not exist, and one missing at start-up raises the system error `sounds-dir`. The display is not affected: the browser plays its own `.mp3` copy. |
| `NoSleep` | bool | *Advanced.* Disable [sleep-mode detection](integration/gdl90.md#sleep-mode) for GDL90 clients. Useful for always-on panel-mount EFIS where the display never sleeps. |
| `RegionSelected` | int | `0`=none, `1`=US, `2`=EU. Drives UAT band selection and some OGN behavior. Prefer `POST /setRegion`. |
