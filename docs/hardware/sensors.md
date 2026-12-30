# Barometric, IMU / AHRS & Pitot Sensors

Stratux can fuse a barometric pressure sensor and an IMU to provide pressure altitude,
attitude (AHRS), and a G-meter, and read a pitot-static sensor for indicated airspeed.
Detection and the polling loop are in `main/sensors.go`; the chip drivers live in the
`sensors/` package (the older ones built on `github.com/stratux/goflying`). Sensors sit on
**I²C bus 1** (bus 0 is tried second) and are probed every ~4 seconds.

## Barometric pressure sensors

The supported chips (BMP388/390, BME680/688, BMP280, BME280, BMP085/180, BMP58x, MS5611),
their addresses, chip IDs and detection order are in
[supported-sensor-chips.md](supported-sensor-chips.md#barometric-pressure-chips).

Enabled by `BMP_Sensor_Enabled`; reported as `BMPConnected` in `/getStatus`. Pressure
altitude appears as `BaroPressureAltitude` in `/getSituation`, offset by `AltitudeOffset`.

## Humidity sensor

| Chip | Detection | Driver |
|---|---|---|
| AHT20 (Aosong/ASAIR), also AHT21 / AHT25 | at I²C `0x38`: status read, calibration command if the status says uncalibrated, then one measurement that must pass the CRC and read -40 to 85 °C | `sensors/aht20.go` |

The AHT20 is usually the second chip on the common "AHT20 + BMP280" breakout, where it
supplies the humidity the BMP280 does not measure. It has no enable setting of its own:
it is probed every ~4 s while `BMP_Sensor_Enabled` is on, and reported as
`HumidityConnected` in `/getStatus`. A measurement is triggered with `0xAC 0x33 0x00`
and read 80 ms later as 7 bytes (status, 20 bits humidity, 20 bits temperature, CRC-8
poly `0x31` init `0xFF`). The driver measures every 2 s, the datasheet's limit for keeping
self-heating under 0.1 °C. The CRC check at detection keeps another chip at `0x38` (an
FT6236 touch controller, for example) from being taken for a humidity sensor. The older
AHT10 answers without the CRC byte and is not accepted.

`humiditySender()` (`main/humidity.go`) copies the reading into `BaroHumidity` (%RH) in
`/getSituation`. If the pressure sensor measures humidity itself (BME680, BME280), that value is
kept and the AHT20 is ignored. After 10 s of read errors the field is blanked to 0 (no
value), a `humidity-sensor-read` system error is raised and the sensor is probed again.
The AHT20's own temperature is not used: `BaroTemperature` stays the baro's.

## Air quality sensor

| Chip | Detection | Driver |
|---|---|---|
| ENS160 (ScioSense) metal-oxide multi-gas sensor | part ID `0x0160` (register `0x00`, little endian) at I²C `0x53`, then `0x52`; nothing is written before the ID matches | `sensors/ens160.go` |

Usually sold as the "ENS160 + AHT21" breakout. Like the AHT20 it has no setting of its own:
it is probed every ~4 s while `BMP_Sensor_Enabled` is on and reported as
`AirQualityConnected` in `/getStatus`. On detection the driver resets the chip and starts
standard mode, which produces one sample a second; `airQualitySender()`
(`main/airquality.go`) reads it into `/getSituation`:

| Field | Meaning |
|---|---|
| `AirQualityIndex` | 1..5 on the German UBA scale (1 excellent, 2 good, 3 moderate, 4 poor, 5 unhealthy); 0 = no sensor |
| `AirQualityTVOC` | total volatile organic compounds, ppb |
| `AirQualityECO2` | equivalent CO₂, ppm (400..65000) |
| `AirQualityValidity` | `normal`; `warm-up` for the first 3 min after power-on; `start-up` for the first hour of the sensor's very first operation; `invalid`; empty = no sensor |
| `AirQualityLastMeasurementTime` | time of the last new sample; zero while no sensor is read |

> **Not a CO detector.** eCO₂ is the chip's estimate from volatile organics (it tracks
> people breathing in a closed room), not a measurement of CO₂, and the ENS160 does not
> measure carbon monoxide. Engine exhaust in the cabin needs a dedicated CO sensor. The
> BME680's `BaroPpm` estimate is a separate field and the ENS160 never writes to it.

Each second, when the AHT20/AHT21 is read, its temperature and humidity are written to the
ENS160's `TEMP_IN`/`RH_IN` registers so the gas algorithm corrects for them (otherwise the
chip assumes 25 °C and 50 %RH). Readings taken during `warm-up` and `start-up` are published
with that validity; a display should show them as provisional. The RB-01 shows them on the *airquality* addon
(`web/RB-01/addons/airquality.html`, Addons → airquality): seven round gauges of the G-meter /
speed component (`css/Speed.css`) for AQI, eCO₂, TVOC, the BME680 CO estimate, cabin RH (with the cabin temperature),
carburettor icing and airframe icing (see [Icing advisories](#icing-advisories)), whose coloured arcs are the bands of the rules below, so the value box turns yellow or red
exactly when the daemon alarms. The AQI gauge's unit line gives the band word, or WARM-UP,
START-UP, NO DATA (10 s without a new sample), NO SENSOR; ▲/▼ after eCO₂ and TVOC is a
one-minute trend. `test/display/test_airquality.py` drives it.

The *CO EST* gauge shows `BaroPpm`, present only with a BME680/688 (`BaroGasResistance` > 0):
NO BME680 without one, NO DATA after 10 s without a new baro sample. Its bands (green to 35 ppm,
yellow to 70, red above) are written in `js/airquality.js` and there is no daemon rule, so it never
alarms. The value is `COppm()` in `sensors/bme680.go`: −50 · ln(gas resistance / baseline), corrected
for humidity, where the baseline is a moving average of the gas resistance (0.995 per 100 ms sample, a
time constant of about 20 s). It reacts to any reducing gas, not only CO. A steady level is
absorbed into the baseline within a minute or two and reads back towards 0, so it shows changes,
not a concentration. It is for bench tests only.

Until #288 the heater plate of the BME680 ran far above the 320 °C asked for (about 520 °C with the
example coefficients of the test) and the gas resistance was up to about 1 % off. Gas resistances recorded
before and after it cannot be compared.

### Alarms: EMS probes and rbvoice-aircraft-rules.json

Once the ENS160 is warmed up (validity `normal`), each sample is also published as EMS probes,
next to the ones the EMS senders post to `/setEMS`: `airquality_aqi`, `airquality_eco2`
(rounded to 10 ppm) and `airquality_tvoc` (10 ppb). The cabin humidity is not an EMS probe:
it stays in `BaroHumidity`, which the icing loop below reads for its own probes. They are in `GET /getEMS` for rbvoice, in the flight log `ems`
table, and evaluated by the rules of `settings/rbvoice-aircraft-rules.json`
(`publishInternal()`, `main/ems.go`). 
A **new** ENS160 first reports `start-up` instead of `warm-up`, and the gauges stay blank
until it ends. Nothing ends it but continuous running in standard mode: on the bench on
2026-12-14 a new chip switched to `normal` 71 minutes after the daemon started it, with no
reset in between. A daemon restart, a reboot or a sensor drop resets the chip, so leave a new
board running for well over an hour on its first boot.

Shipped rules:

| Rule | Probe | Green | Yellow | Red | Alert |
|---|---|---|---|---|---|
| `CABINAIR` | `airquality_aqi` | 1–3 | 4 (poor) | 5 (unhealthy) | yes, `EVENT_TYPE_CABINAIR_*` |
| `ECO2` | `airquality_eco2` | 400–1000 | 1000–1500 | > 1500 | no (`"alert": false`) |
| `TVOC` | `airquality_tvoc` | 0–660 | 660–2200 | > 2200 | no |
| `ICINGCARB` | `icing_carb` | 0–20 % | 20–60 % | 60–100 % | yes, `EVENT_TYPE_ICINGCARB_*` |
| `ICINGAIRFRAME` | `icing_airframe` | 0–20 % | 20–60 % | 60–100 % | yes, `EVENT_TYPE_ICINGAIRFRAME_*` |

Of the air quality rules only AQI alarms: the chip derives it from the same gas signal as eCO₂
and TVOC, so three alarms would announce one smell. A rule whose name has rows `EVENT_TYPE_<name>_YELLOW` / `_RED`
in `alertsMapping.json` raises those, so `CABINAIR` raises `EVENT_TYPE_CABINAIR_YELLOW` (20,
"Cabin air quality poor") and `_RED` (21, "Cabin air unhealthy, ventilate") rather than the
engine types; their sounds are `generic_warning` and `danger` until dedicated recordings exist.
The icing rules raise `EVENT_TYPE_ICINGCARB_YELLOW` / `_RED` (22, 23: "Carburettor icing risk at
reduced power", "Serious carburettor icing risk, apply carb heat") and
`EVENT_TYPE_ICINGAIRFRAME_YELLOW` / `_RED` (24, 25: "Airframe icing conditions possible",
"... likely"), with the same two sounds.
The probes differ from a sender's in two ways: they do not stamp the EMS feed (a dead engine
sender still raises "EMS data lost"; any rule in alarm, cabin air included, counts for it), and when the sensor drops, warms up again or reports invalid output the probes
are withdrawn from `/getEMS` and the rule's open alert is closed (`withdrawInternal()`). A sensor that reports an
invalid operating mode or an out-of-range value for 10 s, or stops producing new samples
for 5 s, is put to sleep and dropped: the fields are blanked, an `airquality-sensor-read`
system error is raised and the sensor is probed again.

## IMU sensors

The supported IMUs, the standalone magnetometers paired with an IMU that has none, their
addresses, chip IDs and detection order are in
[supported-sensor-chips.md](supported-sensor-chips.md#ahrs--imu-chips). The `IMUReader`,
`MagReader`, `PressureReader` and `AirspeedReader` interfaces are defined in
`sensors/imu.go`, `sensors/mag.go`, `sensors/pressure.go` and `sensors/airspeed.go`.

Enabled by `IMU_Sensor_Enabled`; reported as `IMUConnected` in `/getStatus`.

## Pitot-static airspeed sensor

| Chip | Detection | Driver |
|---|---|---|
| MS4525DO (TE Connectivity), ±1 psi differential, e.g. `MS4525DO-DS5AI001DP` | plain 4-byte read at I²C `0x28` (interface type I) answering with a fresh, in-range sample | `sensors/ms4525do.go` |

This is the sensor of the Pixhawk-class pitot kits: one port to the pitot tube, the other to
static. It has no registers; a 4-byte read returns 2 status bits, 14 bits of pressure and
11 bits of temperature, which the driver converts with the datasheet transfer functions
(type A output: 10–90 % of counts over the ±1 psi range). Other variants (address, range,
type B output) are a `sensors.MS4525DOConfig` away; the daemon probes the type I part only.
Detection insists on a *fresh* sample within a few reads, so a foreign chip at `0x28` (a
BNO055 answers `0xA0…`, which decodes as "stale", forever) is not taken for a pitot sensor.

The driver polls the sensor at 20 Hz (about 1 % of a 100 kHz I²C bus) and hands out the
mean of the fresh samples since the previous read (stale answers are repeats and are
skipped). `airspeedSender()` reads it at 2 Hz, so each value averages about 10 samples:
roughly 3× less white noise (the 1 Pa count steps and the sensor's own noise) at the cost
of a 0.5 s update period. Then
`airspeedSender()` (`main/airspeed.go`):

1. subtracts `AirspeedZeroOffset` (Pa), the sensor's reading at zero airflow;
2. takes the magnitude, so the tube order does not matter;
3. filters the dynamic pressure with a 0.3 s EWMA (the square root inflates the sensor
   noise near zero);
4. below 10 Pa (≈ 8 kt) reports 0, otherwise `common.CalcIndicatedAirspeed()` — the
   compressible ISA sea-level relation an airspeed indicator is calibrated to;
5. multiplies that by `AirspeedScale` (default 1), the installation's position error
   correction (see below).

The result is `IndicatedAirSpeed` (knots) in `/getSituation`, with `PitotPressure` (Pa,
filtered, after the offset), `PitotTemperature` (°C) and `PitotLastMeasurementTime`. 0 means
"no airspeed source": the RB-01 HMI then shows ground speed labelled `GS` instead of `IAS`
(`web/RB-01/services/servicesituation.js`). While the sensor is connected it owns the field;
the external-board `ias_mps` key of `POST /bridge/float` is ignored. When the sensor stops
answering (I²C errors, a fault status, or the ASIC stops converting and reports stale data
for 1 s) the last airspeed stands for 1 s, then is zeroed rather than left standing; after
5 s the sensor is dropped and the probe loop reconnects it.

**Zero it before flight.** The offset of the ±1 psi part is up to ±0.25 % of span (±34 Pa,
≈ 15 kt of spurious airspeed), so `AirspeedZeroOffset` must be measured on the installed
unit: `POST /calibrateAirspeed` with the aircraft stationary in still air and the pitot cover
off averages 2 s of samples into the setting (`409` if no sensor is connected or the GPS says
the aircraft is moving). The RB-01 HMI has a *Zero Airspeed* button in Settings → Hardware
(shown while the airspeed sensor is on), which shows the new offset in Pa when done; the
GPS/AHRS page of the legacy UI has one too and shows IAS / pitot pressure / temperature.
An unzeroed sensor typically reads 10–20 km/h on the ground: the first RB-01 install read
17.6 Pa at rest, 19 km/h of IAS standing on the bench.
The offset drifts a few Pa with temperature, which the deadband absorbs on the ground and is
negligible in flight (15 Pa at 100 kt ≈ 0.2 kt).

**Scale for the position error.** Zeroing fixes the sensor; it cannot fix where the pitot
and static ports sit on the airframe, which makes IAS read a few percent off calibrated
airspeed. `AirspeedScale` (Settings → Hardware → *Airspeed Scale*, 0.5 to 1.5, default 1)
multiplies the airspeed to correct it: 1.03 when IAS reads 3 % low. Measure it in flight,
e.g. with a GPS three-leg run at constant IAS and altitude: the TAS solved from the three
ground speeds, converted back to CAS for the altitude and temperature, divided by the IAS
shown. It is a single factor; if the error varies much across the speed range, use the
value at approach speed. It is applied after the deadband, so it never makes a parked
aircraft show an airspeed. The daemon refuses a value outside the range on `/setSettings`
and treats one in a hand-edited `stratux.conf` as 1. There is deliberately no offset in
km/h: airspeed goes with the square root of the pressure, so a fixed speed offset would
read wrong across the range or show speed when parked; the offset belongs in Pa, which is
`AirspeedZeroOffset`.

Enabled by `MS4525DO_Enabled` (default **off**; RB-01 Settings → Hardware → *Airspeed Sensor*). While
it is on, `pollSensors()` probes for the chip every ~4 s while none is
connected (a miss is logged only in `DEBUG`) and takes it into use as soon as it answers like
one; reported as `AirspeedConnected` in `/getStatus`. To stop using a fitted sensor, turn
the setting off.

## AHRS calibration & orientation

The IMU-to-aircraft mapping and zero-bias are stored in settings (see
[settings-reference.md](../settings-reference.md)): `IMUMapping`, `SensorQuaternion`, and the
accel/gyro bias vectors `C`/`D`. The HTTP endpoints `POST /orientAHRS`, `/calibrateAHRS`,
`/cageAHRS`, and `/resetGMeter` drive the calibration flow (see [http-api.md](../http-api.md)).

Attitude output appears in `/getSituation` as `AHRSPitch`, `AHRSRoll`, `AHRSGyroHeading`,
`AHRSMagHeading`, `AHRSSlipSkid`, `AHRSTurnRate`, and `AHRSGLoad`, with `3276.7` used as the
"invalid" sentinel value. `AHRSStatus` is a bitmask computed by `updateAHRSStatus()`.

## Magnetometer alignment

`AHRSMagHeading` is tilt-compensated using `AHRSPitch`/`AHRSRoll`, which are in the aircraft
body frame. The raw magnetometer sample is not: the die is rarely aligned with the
accelerometer die, and the board is rarely aligned with the aircraft. Both rotations are
folded into one quaternion, `MagSensorQuaternion`:

```
MagSensorQuaternion = SensorQuaternion (x) qAxis

  qAxis             magnetometer die -> accelerometer die
  SensorQuaternion  accelerometer die -> aircraft body
```

It is rebuilt by `makeMagOrientationQuaternion()` (`main/sensors.go`) whenever the AHRS is
caged, so `POST /cageAHRS` realigns the compass as well as the attitude. `qAxis` is the
`MagAxisMapping{X,Y,Z}` rows - the persistent alignment input, a signed permutation or any
proper rotation (see the flight fit below); `MagSensorQuaternion` is only ever derived.

Two things worth knowing when comparing against older behaviour:

- Tilt compensation used to be disabled on a fresh install, because
  `MagRollPitchInterference` defaulted to `{0,0}` and so zeroed the pitch and roll fed into
  the tilt correction. The heading was a flat-compass heading. At 30° of bank that is worth
  roughly 20° of error at 30° of magnetic dip and 80° at 60° dip — see
  `test/magnetometer_check -synth`.
- The heading was also mirrored: the tilt-compensation `atan2` used the branch that returns
  `360 - heading`, so E and W were swapped and the compass ran backwards. No choice of
  mapping or quaternion can correct that, because a rotation cannot flip handedness. Both
  are fixed, so **a unit upgrading from an older release must re-verify its heading against a
  known reference** before trusting it.

### Known board orientations

The die orientation is a property of the board, not of the aircraft, so it is the one part of
the magnetometer setup that transfers between installations of the same hardware. Everything
else - envelope, `Offset`, `SensorQuaternion` - is per-aircraft and must be recalibrated.

| Board | Magnetometer | Driver | `MagAxisMapping` X / Y / Z |
|---|---|---|---|
| GY-85 | QMC5883P | `sensors/gy85.go` | `{0,1,0}` `{-1,0,0}` `{0,0,1}` (-90 deg yaw) |
| GY-91 | AK8963, inside the MPU-9250 | `sensors/mpu9250.go` | `{1,0,0}` `{0,1,0}` `{0,0,1}` (identity) |
| ICM-20948 boards | AK09916, inside the ICM-20948 | `sensors/icm20948.go` | `{1,0,0}` `{0,1,0}` `{0,0,1}` (identity) |

**The GY-91 and ICM-20948 rows hold from the first release with the new goflying magnetometer
drivers** (xiaprojects/goflying#13, after goflying v1.2.2). These drivers give the field in µT
and turn it onto the accelerometer's axes themselves, so there is nothing left for the mapping
to do. This has been checked in simulation and with driver tests, not yet on real hardware:
compare the heading with a known reference before relying on it.

In earlier releases the GY-91 row was `{0,1,0}` `{1,0,0}` `{0,0,-1}`, and the ICM-20948's
magnetometer was not read at all. With the new drivers the old GY-91 rows turn the axes a
second time. A calibration made with the old driver does not fit either, because the scale
has changed. The heading is then wrong and **no alert says so**.

**When updating a unit that uses one of these two magnetometers, set the identity rows and
calibrate again.** A new installation from an image with goflying v1.3.0 or later has the identity
rows and no calibration (#253): the page shows no magnetic heading until you calibrate. Older images
have the old GY-91 rows and an example calibration. `POST /setSettings` takes the rows and
realigns the compass at once, without a new cage:

```sh
curl -X POST http://192.168.10.1/setSettings \
    -d '{"MagAxisMappingX":[1,0,0],"MagAxisMappingY":[0,1,0],"MagAxisMappingZ":[0,0,1]}'
```

On any other board, set that board's own rows before trusting the compass. Rows do not carry
over from one board to another: the GY-85's on a GY-91 turn the field by 90 degrees, and the
heading with it. The GY-85 row was confirmed against a known heading.

GY-91 boards report a range of WHO_AM_I values, including `0x75` on recent batches; all of
them route to the MPU-9250 driver (`main/sensors.go`). Boards that report
`0x71` or `0x73` use their AK8963. The others use a standalone magnetometer if one is found,
with that magnetometer's own rows and calibration.
The new driver applies the AK8963's factory gains and no longer reads `/etc/mpu9250cal.json`,
so a soft-iron matrix stored there has no effect.

**Magnetometer noise differs markedly between these boards.** On the reference installations,
parked and with the engine off:

| Board | Heading sd | Raw axis sd |
|---|---|---|
| GY-85 / QMC5883P | 0.24 deg | 1-3 counts |
| GY-91 / AK8963 | 2.3 deg | 12-27 counts |

Roughly ten times noisier on the GY-91, with the IMU on the same board quiet (attitude sd
0.09 deg), so it is the magnetometer rather than vibration. It is usable - the heading
smoother absorbs most of it - but expect a couple of degrees of jitter, and do not read a
small heading disagreement on a GY-91 as a calibration error. The GY-91 showed no drift with
`AHRSTemperature` over 12 hours of continuous testing.

The GY-91 figures were measured with the old driver, in its counts. They cannot be converted
to µT and have not been measured again with the new one.

**GY85 / QMC5883P note.** The QMC5883P's axes are right-handed relative to the ADXL345 on
the same board; the die sits at a -90 degree yaw, `MagAxisMapping = {0,1,0},{-1,0,0},{0,0,1}`.

A revision of this driver negated magnetometer Z, on the theory that the set was left-handed.
Never do that. A sign flip on one axis is a reflection, and a reflection inverts the vertical
field component while leaving the horizontal one recoverable: the heading still looks right in
level flight, a mapping fitted against GPS track still scores well, and only the tilt
compensation - the one thing the vertical component feeds - pushes the wrong way. The symptom
is a heading that is steady on the ground and degrades with bank. It also shows up as an
`Offset` near 180 degrees, which is a sign the mapping is half a turn out rather than a real
die orientation.

**Always check the dip.** `test/magnetometer_check -flightlog` reports it. In the northern
hemisphere the vertical component is positive (down) and the dip matches the WMM value for the
location - +59 degrees in central Italy. A negative dip means a reflection somewhere in the
chain, and no rotation will fix it. Changing an axis sign in the driver also invalidates a
stored calibration envelope: the Z range must be negated and swapped with it.

**Identifying the mapping on a new board.** One stationary sample at a *known* heading, with
the aircraft level and the AHRS caged, is enough to pick the mapping family. The field in the
body frame is then fully determined - at heading h and dip I it must be
`(cos I cos h, -cos I sin h, sin I)` - so for each of the 24 proper axis permutations you can
measure the angle between where the field is measured to point and where it must point. A
correct permutation leaves a few degrees (the die's off-axis yaw plus declination); a wrong
one leaves tens or hundreds. That is a far sharper test than comparing headings, because it
uses the vertical component too, and it needs no flying. It will not give you the envelope or
the final `Offset` - for those you still need the sweep and the flight below.

**Calibrate from a flight, not from a turn on the apron.** The min/max envelope collected
while taxiing a circle is a poor calibration: Z never sweeps its range, the field next to a
hangar is not the field in flight, the smoothed extremes clip, and it silently breaks whenever
the driver's scale factor changes. Record a normal flight with the datalog on (banks and
pitch changes are what make it work), then:

```sh
./test/magnetometer_check -flightlog flightlog-YYYYMMDDhhmmss.NNNN.sqlite \
    -sensorq w,x,y,z        # SensorQuaternion from GET /getSettings
```

For a GY-91 or ICM-20948, use a flight recorded after the update to the new drivers: an older
recording holds the old driver's values, and a calibration fitted to it is wrong.

It fits an ellipsoid to the raw samples (`common.FitMagEllipsoid`), reports the soft-iron
residual as the spread of |m|, scores every axis mapping against the GPS track, then refines
the orientation with a small body-frame rotation on top of the best permutation, and prints
the exact `/setSettings` and `/magnetometer` JSON to apply. The refinement matters: the cage's
`SensorQuaternion` carries the accelerometer's bias into the tilt (an ADXL345 reading 0.88 g
at rest put 17° of pitch into it where the magnetometer needed ~11°), and the magnetometer
inherits that error unless it is fitted from the field itself. On the reference RB unit the
in-flight heading residual went 44° (stale calibration) → 13° (calibration) → 9.6° (refined
orientation; 7° level, 13° banked), which also beats the pre-quaternion code (11° / 7° / 17°).
`MagAxisMapping` rows may be any proper rotation, not only a permutation; they are
re-orthonormalized on load, so rounding to a few decimals is fine. Re-run the fit after a
re-cage: the refinement corrects the *current* `SensorQuaternion`.

**Live view.** The RB-01 addon `web/RB-01/addons/magnetometer.*` (reached at
`/RB-01/#/addons/magnetometer`) shows the field vector in 3D in the magnetometer's own frame,
with a fading trail, the stored calibration envelope (green: the unit sphere in CALIBRATED
mode, the ellipsoid in counts in RAW mode) and the bounds seen since the plate was opened
(yellow). A good calibration keeps the trail on the green sphere at |m| ≈ 1 at any attitude;
hard iron shows as an off-centre trail, a wrong axis scale as an ellipse. CALIBRATE / STOP &
STORE drive the daemon's min/max envelope over `/magnetometer`. It uses the Three.js already
bundled for the synthetic vision, so it works with no network.

Validate the pipeline with the standalone tool (`make -C test`):

```sh
./test/magnetometer_check -synth      # heading recovery against a synthetic truth model
./test/magnetometer_check -ahrs       # same, with pitch/roll from goflying's own solver
./test/magnetometer_check -migrate    # legacy matrix -> quaternion conversion
./test/magnetometer_check -csv sensors_20260101_120000.csv   # replay an AHRS log
```

## Icing advisories

`main/icing.go` runs once a second. It reads `BaroHumidity` (the only humidity it uses) with the temperature next to it
(`BaroTemperature`, the baro on the same breakout, fresh within 5 s) and the outside air
temperature an EMS sender posts as `outsidetemperature` (taken only if a sender posted it, the
EMS feed is alive and it reads -60 to +60 °C). It publishes these EMS probes, each only while
its inputs are reliable and only when the value changed; a probe whose inputs go is withdrawn:

| Probe | Needs | Value |
|---|---|---|
| `dew_point` | humidity, cabin temperature | °C, 1 °C steps (Magnus formula). A ventilated cabin holds about as much water as the outside air, so the cabin dew point stands for the outside one |
| `outside_humidity` | the above and OAT | %RH at the OAT |
| `icing_carb` | the above and OAT | carburettor icing chart zone: 100 serious at any power, 75 moderate (serious at descent power), 50 serious at descent power, 25 light, 0 none. No RPM is used: it is the risk if power is reduced, for carburettor and injection engines alike |
| `icing_airframe` | the above and OAT | 0–100 %: full from 0 to -10 °C, fading to 0 at +3 and -20 °C, times saturation: full at an OAT - dew point spread of 1 °C or less, 0 from 4 °C |

The chart zones are the outlines of `docs/icing/licterature/map.txt`, shifted back by the
1 °C / 1.5 °C they sit off the axes of `image0.webp` (the chart of the BEA study in the same
folder). A dew point above the OAT reads as saturated. Airframe icing cannot tell cloud from
humid clear air, and nothing here sees ice forming: both are advisories. The design and the
open steps are in `docs/tech-debt/icing-alerts.md`; `main/icing_test.go` and
`test/display/test_airquality.py` cover them.
