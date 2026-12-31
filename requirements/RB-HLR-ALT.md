# Software High-Level Requirements — Altimetry (`ALT`)

Function: read the static pressure, turn it into a pressure altitude and a vertical speed,
take the altimeter setting from the pilot or derive it from the GPS, and draw the
corrected altitude, the setting and the vertical speed on the RB-01 — with each of them
marked not current when it stops being true.

Recovered from `main/sensors.go` (`tempAndPressureSender()`), `main/gps.go`
(`isTempPressValid()` and the three other writers of `BaroPressureAltitude`),
`web/RB-01/services/servicesituation.js` (the AUTO altimeter setting) and
`web/RB-01/plates/js/SixPackInstruments.js` (the altimeter plate, the attitude plate's
altitude box and vertical speed strip) under DO-178C §12.1.4, against the behaviour pinned
by `main/airdata_test.go`, `main/gps_test.go`, `common/equations_test.go`,
`test/display/test_keypad_altimeter.py`, `test/display/test_variometer.py` and
`test/display/test_baro.py`. Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

**Read this before the requirements.** When this file was first written, six of its
fifteen requirements were open findings, and four of them shared one shape: the daemon
knew more than the display used. It stamps every barometric measurement
(`BaroLastMeasurementTime`) and names its source (`BaroSourceType`), and the altimeter plate
read neither. Fixed on 2026-11-25: `servicesituation.js` now publishes `BaroStatus`
(`ok`, `stale`, `none`) with every frame, and the altimeter, the attitude plate's altitude
box, the vertical speed indications and the bar read it (RB-HLR-ALT-070, -130, -140, -200);
the impossible-pressure freeze is fixed in the daemon (RB-HLR-ALT-035). Two remain open:
the alert for a barometer lost after a glitch (RB-HLR-ALT-060) and the 27 ft/hPa setting
correction (RB-HLR-ALT-080).

Two behaviours are specified as they are and put to the review rather than called
defects, because the intent could not be recovered from the code:

- **AUTO is selected at every start-up** (`situationByPilot.AutoQNH = true`), and the
  pilot's own setting is not kept across a restart — an owner decision of 2026-11-24.
- **AUTO re-derives the setting continuously**, every published frame while the aircraft
  is level (RB-HLR-ALT-110, RB-HLR-ALT-120). In level flight with AUTO on, the altimeter
  therefore reads the GPS altitude to within one hectopascal, about 27 ft: it can never
  disagree with the GPS, and it does not behave like an altimeter set to a QNH and left
  alone. That is a reasonable design for a VFR microlight and it is the opposite of what
  FHA-ALT-2's mitigation ("flag baro-vs-GPS disagreement") assumes. `fha.md` §5 carries it.
  **The cross-check is available with AUTO off**: the altimeter plate always prints the GPS
  altitude under the barometric needles, so a pilot who sets the QNH by hand can compare the
  two; there is no automatic disagreement flag. A maximum range of validity for AUTO is
  proposed in `fha.md` §5 item 5 and waits for the owner's decision.

Code references in **Source** name the function, not a line number, so the trace survives
a refactor.

---

## Pressure altitude

### RB-HLR-ALT-010 — Pressure altitude is the ISA altitude of the static pressure

**The system shall compute the pressure altitude, in feet, as the ISA altitude of the
static pressure read, `145366.45 × (1 − (p / 1013.25 hPa)^0.190284)`, plus the
`AltitudeOffset` setting, to within 1 ft of that value at a constant pressure.**

- **Parent:** RB-SYS-ALT-010
- **Source:** `common/equations.go` `CalcAltitude()`; `main/sensors.go`
  `tempAndPressureSender()`, a 100 ms ticker
- **Verification:** test
- **Derived:** no

Within 3 ft while climbing at 600 ft/min, which is the 0.1 s between the read and the
check.

### RB-HLR-ALT-030 — An implausible altitude is not used

**The system shall not use a pressure altitude above 70 000 ft, or one more than 3000 ft
from the GPS altitude while the GPS has a valid fix, and shall then leave the last
accepted altitude and its measurement time unchanged and raise the `BaroBroken` system
error.**

- **Parent:** RB-SYS-ALT-010
- **Source:** `main/sensors.go` `tempAndPressureSender()`, `baroAltitudeImplausible()`
- **Verification:** test
- **Derived:** no

3000 ft is the widest a working sensor can disagree with the GPS: the altimeter setting
(27 ft/hPa, 950..1050 hPa: −1700..+1000 ft) plus the temperature error (ISA −30 °C at
10 000 ft: about −1200 ft). It was 5000 ft until 2026-11-28, when a BMP280 reset in flight
read 9389 ft, 4933 ft from the GPS, and was used for 10 s. It catches a broken sensor, not
a wrong one: a barometer reading 2000 ft wrong passes it. Nothing finer is specified
because, with AUTO on, the setting absorbs any steady disagreement (see the preamble).

### RB-HLR-ALT-032 — An altitude step no aircraft can fly is not used

**The system shall not use a pressure altitude that differs from the last accepted one by
more than 30 000 ft/min times the time since that one was read, plus 50 ft, and shall then
leave the last accepted altitude and its measurement time unchanged, raise the
`BaroBroken` system error and restart the vertical speed from the next accepted
altitude.**

- **Parent:** RB-SYS-ALT-010
- **Source:** `main/sensors.go` `tempAndPressureSender()`, `baroAltitudeImplausible()`
- **Verification:** test
- **Derived:** no

Catches a fault the GPS check cannot, with or without a fix: the 2026-11-28 reset reading
jumped 4900 ft in one 0.1 s read and its vertical speed, 49 919 ft/min, rolled the Simple
AHRS to 163° of bank for 25 s in level flight. The allowance grows with the time since the
last accepted altitude, so a sensor that comes back is taken back without a reconnect.

### RB-HLR-ALT-036 — A reset barometer is not read as an altitude

**The system shall treat a BMP280/BME280 reading equal to the compensated values of the
chip's power-on data register value (0x80000 for both temperature and pressure) as a
failed read, and shall then set the chip's configuration again, at most once a second.**

- **Parent:** RB-SYS-ALT-010
- **Source:** `sensors/bmp280.go` `Pressure()`, `rearm()`
- **Verification:** test
- **Derived:** no

After a power-on or brown-out reset the chip sits in sleep mode, its configuration lost,
and returns that value for ever: 9389 ft / 24.61 °C on the test aircraft, in both 2026-11-28 flights.
Both values must match, as 24.61 °C alone is a temperature a working sensor reads.

### RB-HLR-ALT-035 — An impossible pressure is not used

**The system shall not use a static pressure reading that is not a finite number between
300 hPa and 1100 hPa, and shall then leave the last accepted altitude and its measurement
time unchanged.**

- **Parent:** RB-SYS-ALT-010
- **Source:** FHA-ALT-2 derived-requirement candidate (*reject pressure ≤ 0 or out of
  300–1100 hPa*); `common/equations_test.go` `TestCalcAltitude` (its robustness note)
- **Verification:** test
- **Derived:** no

Fixed 2026-11-25 (`plausiblePressure()`): such a reading is a failed read, and counts
towards RB-HLR-ALT-050. Before the fix −1 hPa was published as an altitude of NaN and
2000 hPa as −20 080 ft, and the NaN was worse than it looked: `encoding/json` refuses to
encode a NaN and `handleSituationWS()` discards the error, so every `/situation` frame
after it went out empty and **every instrument froze on its last value, the attitude
included, with nothing marked failed**.

The same holds for the two other writers of the pressure altitude, the OGN tracker's
`$POGNB` and the SoftRF's `$PGRMZ`: `strconv.ParseFloat` accepts "NaN" and "Inf", and they
now refuse both. Writing that test found a crash: `$POGNB` checked for 5 fields and read
the 6th and 8th, so a short sentence on the serial port panicked the GPS reader. Fixed in
the same change.

**Not fixed, and wider than this function:** any other NaN anywhere in the situation still
empties every frame. A sanitising encoder in `handleSituationWS()` would close the class;
it is a candidate problem report.

The numbers are the FHA candidate's. The BMP388's datasheet range is 300–1250 hPa; 1100
is the highest QNH the pilot can set (RB-HLR-ALT-100). To confirm at review.

### RB-HLR-ALT-038 — A barometer that has stopped measuring is a failed read

**The system shall treat a read of the barometric sensor as a failed read when the sensor
has produced no new measurement for more than 1 s, or, for a sensor whose measurement
cycle is longer than a third of that, for more than three of its cycles, and shall then
leave the last accepted altitude and its measurement time unchanged.**

- **Parent:** RB-SYS-ALT-010
- **Source:** `sensors/pressure.go` `freshness`, `BaroStaleAfter`, `ErrPressureStale`;
  `sensors/bmp280.go` `accept()`, `current()`, `start()` (with goflying v1.2.2, whose
  `BMPData.T` is the time of the last successful read); `sensors/bmp388.go` `measure()`,
  `latest()`; `sensors/bme680.go` `check()`, `bme680StaleAfter()`
- **Verification:** test
- **Derived:** no

The BMP280, BMP388 and BME680 drivers read the chip in a goroutine of their own and keep
its last values when a read fails. Before this requirement they handed those values out as
current, so a chip that stopped answering looked live for ever: on the test aircraft, 2026-12-06,
I2C1 failed at 14:29:30Z and the RB-01 served a frozen 2798 ft as the current pressure
altitude for 58 min. The barometer never went stale (RB-HLR-ALT-070), the ADS-B estimate
could not take over, and the ownship check against that altitude sent the aircraft's own
transponder to the EFB as traffic near Rimini (RB-HLR-TRF-135).

As a failed read it counts towards RB-HLR-ALT-050, so the sensor is dropped 5 s after it
stops and looked for again, and its altitude goes stale 15 s after its last measurement.
The BMP5XX, MS5611 and BMP180 drivers already report a failed read as an error. 1 s is ten
of the daemon's reads and 16 cycles of the BMP280 (63 ms); the BME680 is read in forced
mode, a 250 ms wait plus its ticker, so with the daemon's 0.1 s it allows 1.05 s.

### RB-HLR-ALT-040 — Vertical speed from the pressure altitude

**The system shall compute the barometric vertical speed, in ft/min, as the rate of change
of successive pressure altitudes smoothed by an exponential average with a 5 s time
constant.**

- **Parent:** none
- **Source:** `main/sensors.go` `tempAndPressureSender()` (`u = 5 / (5 + dt)`)
- **Verification:** test
- **Derived:** yes

Derived: the 5 s is a design choice ("slightly faster than typical VSI", in the code),
and it is a lag the pilot sees — 20 reads into a climb the indication shows a third of the
rate. Fed back in `fha.md` §4.

### RB-HLR-ALT-050 — A sensor that stops answering is dropped and looked for again

**The system shall close the barometric sensor and return it to the sensor search after
50 consecutive failed reads, and shall not count a failed read that is followed by a
successful one towards that limit.**

- **Parent:** none
- **Source:** `main/sensors.go` `tempAndPressureSender()` (`numRetries`), `pollSensors()`
- **Verification:** test
- **Derived:** yes

Derived: a recovery strategy. A reading of 0 counts as a failed read.

### RB-HLR-ALT-060 — Each loss of the barometer is alerted

**The system shall raise an alert each time the barometric sensor is closed after failing
to answer.**

- **Parent:** RB-SYS-ALR-050
- **Source:** `main/sensors.go` `tempAndPressureSender()`; `main/airspeed.go`
  `airspeedSender()` (which does it this way)
- **Verification:** test
- **Derived:** no

**Open finding.** The barometer raises its system error on the *first* failed read — a
single glitch — and never clears it, and a system error is raised once per name. So after
any glitch since start-up the real loss of the sensor raises nothing.
`TestPressureSenderAlertsTheLoss` measures it and skips. The pitot does it right: it
raises its error when it drops the sensor and clears it on reconnect. Same finding family
as RB-HLR-ALR-160.

## Presentation

### RB-HLR-ALT-070 — A barometer that has stopped is not drawn as current

**The system shall mark the altimeter and the attitude plate's altitude not current, and
stop driving the vertical speed indications from the barometer, when the barometric
measurement time has not advanced for 1 s, or for 3 s for a barometer reporting over
NMEA.**

- **Parent:** RB-SYS-ALT-020
- **Source:** FHA-ALT-3; `web/RB-01/services/servicesituation.js` `situationBaro()`
  (`BARO_STALE_MS`, `BaroStatus`); `SixPackInstruments.js` (the altimeter plate and the
  attitude plate's altitude box)
- **Verification:** test
- **Derived:** no

Fixed 2026-11-25. The altimeter plate is crossed out BARO FAIL with the needles held and
the GPS altitude still printed; the attitude plate's altitude box reads "---" in red; the
vertical speed falls back to the GPS rate (RB-HLR-ALT-200). The measurement time is on the
daemon's uptime clock, which the browser cannot compare with its own, so "not advanced"
is measured in the browser's time between frames that carry the same stamp. Two
consequences: the 3 s for the OGN-tracker and `$PGRMZ` barometers, which report at 1 Hz
and would flicker at 1 s (the GPS currency limit has the same reason, RB-HLR-SIT-070); and
a `/situation` socket that stops altogether is not seen here — that is the whole-display
case of FHA-ATT-3 and needs its own requirement. A rejected altitude (RB-HLR-ALT-030,
-035) stops the stamp and is shown the same way. The daemon's own validity window for its
GDL90 and FLARM outputs (`isTempPressValid`, 15 s) is unchanged.

### RB-HLR-ALT-080 — The altimeter setting is applied as a barometric altimeter applies it

**The system shall correct the pressure altitude for the altimeter setting by the pressure
altitude difference between 1013.25 hPa and the setting, to within 20 ft for any setting
from 950 hPa to 1050 hPa.**

- **Parent:** RB-SYS-ALT-010
- **Source:** `web/RB-01/plates/js/SixPackInstruments.js` `SixPackInstrumentAltimeter`
  (`BaroPressureAltitude + 27 × (QNH − 1013.25)`); ISA
- **Verification:** test
- **Derived:** no

**Open finding.** The display uses a constant 27 ft/hPa. That is right near 1013 hPa and
drifts away from it: the altimeter reads 22 ft high at a setting of 980 hPa, 64 ft high at
950 hPa, and 371 ft high at 850 hPa, the lowest setting the pilot can dial — always high,
which is the direction that eats terrain clearance. `CalcAltitude()` already computes the
exact correction. The 20 ft tolerance is a TSO-C10b-class figure chosen by the author, not
taken from a requirement; to confirm at review.

### RB-HLR-ALT-090 — The setting and its origin are shown

**The system shall display the altimeter setting in use, in whole hectopascals, on every
plate that shows the barometric altitude, with an AUTO indication lit while the setting is
derived by the equipment and unlit while it was entered by the pilot.**

- **Parent:** RB-SYS-ALT-030
- **Source:** `web/RB-01/plates/altimeter.html`, `attitude.html` (`.altimeter-qnh-auto`,
  `.attitude-qnh-auto`)
- **Verification:** test
- **Derived:** no

The test reads the altimeter plate. The attitude plate shows AUTO only when it is lit,
and nothing when the pilot set the value; the six-pack altimeter is the same template.

### RB-HLR-ALT-100 — The pilot sets the setting in hectopascal steps within limits

**The system shall change the altimeter setting by 1 hPa per pilot step, within 850 hPa to
1100 hPa inclusive, shall turn AUTO off on the first step, and shall hold the pilot's
setting until the pilot selects AUTO again.**

- **Parent:** RB-SYS-ALT-010
- **Source:** `SixPackInstruments.js` (`QNH_MIN`, `QNH_MAX`, the knob and touch zones);
  `main/slavenmeadisplay.go` (the same window for RB-09)
- **Verification:** test
- **Derived:** no

A step past a limit stays on the limit; a step from an AUTO value outside the range lands
on the nearest limit.

### RB-HLR-ALT-110 — The AUTO setting

**While AUTO is selected, the system shall derive the altimeter setting as
`1013.25 + round(h_GPS / k) − round(h_P / k)` hPa, where `h_GPS` is the GPS altitude,
`h_P` the pressure altitude, both in feet, and `k = 27 + h_GPS / 1500` ft/hPa.**

- **Parent:** none
- **Source:** `web/RB-01/services/servicesituation.js` `onmessageTick`
- **Verification:** test
- **Derived:** yes

Derived, and the requirement in this file with the largest safety consequence — see the
preamble. The rounding makes the derived setting move in whole-hectopascal steps, so the
altimeter does not follow GPS altitude noise. `k` is an altitude-dependent ft/hPa that is
not the correction RB-HLR-ALT-080 applies (a constant 27), so even the derived setting
does not quite make the altimeter read the GPS altitude above sea level.

### RB-HLR-ALT-120 — AUTO derives only with a fix and while level

**While AUTO is selected, the system shall derive a new altimeter setting only while the
barometer is current (RB-HLR-ALT-070, RB-HLR-ALT-130), the GPS has a fix and the
barometric vertical speed is under 200 ft/min either way, and shall otherwise keep the
last derived setting.**

- **Parent:** none
- **Source:** `web/RB-01/services/servicesituation.js` `onmessageTick`
- **Verification:** test
- **Derived:** yes

The gate tests `GPSFixQuality > 0` only. It takes no account of the GPS's vertical
accuracy, which is the "AutoQNH from a poor GPS fix" case FHA-ALT-2 names; no
requirement is written for an accuracy gate because no number for it can be recovered.

### RB-HLR-ALT-130 — An estimated altitude is not drawn as barometric

**The system shall not draw a pressure altitude whose source is the ADS-B estimate as a
barometric altitude.**

- **Parent:** RB-SYS-ALT-040
- **Source:** `main/gps.go` (`BARO_TYPE_ADSBESTIMATE`, the estimate from nearby targets'
  GNSS–baro difference); `SixPackInstrumentAltimeter`
- **Verification:** test
- **Derived:** no

Fixed 2026-11-25. With no barometer fitted, the daemon fills `BaroPressureAltitude` with
the GPS height less a regression of other aircraft's reported GNSS–baro differences, and
marks it `BaroSourceType = 4`. `servicesituation.js` now treats that, no source, and a
measurement time that was never set alike (`BaroStatus` "none"): the altimeter plate is
crossed out NO BARO, the attitude plate's altitude box reads "---", the bar's altitude slot
reads its no-data mark, and AUTO derives nothing. The OGN-tracker and `$PGRMZ` sources are
real barometers, though someone else's, and are accepted — for the review.

### RB-HLR-ALT-140 — The attitude plate's altitude is the barometric altitude

**The system shall draw on the attitude plate, beside the altimeter setting, the
barometric altitude corrected for that setting and no other altitude.**

- **Parent:** RB-SYS-ALT-040
- **Source:** `SixPackInstruments.js` `SixPackInstrumentAttitude` `updateSituation`
  (`Altimeter.altitude = GPSAltitudeMSL`); `web/RB-01/plates/attitude.html`
  (`.attitude-altimeter`, `.attitude-qnh`)
- **Verification:** test
- **Derived:** no

Fixed 2026-11-25, the owner's choice: the box shows the barometric altitude on the
setting beside it, with the same 27 ft/hPa correction as the altimeter plate (so
RB-HLR-ALT-080 applies to both), and "---" in red without a current barometer. Before, it
was the GPS altitude, so a pilot who dialled a new QNH saw the setting change and the
altitude beside it stay where it was.

## Vertical speed indication

### RB-HLR-ALT-200 — Vertical speed source

**The system shall drive the vertical speed indications from the barometric vertical
speed while the barometer is current and its source supplies a vertical speed, from the
GPS vertical speed converted from ft/s to ft/min while that is not so and the GPS has a
fix, and shall mark them failed when neither is available.**

- **Parent:** none
- **Source:** `web/RB-01/js/global.js` `globalVerticalSpeed()`, used by the attitude
  plate's strip (`updateVariometer()`), the variometer gauge and the G5 Viewer addon
- **Verification:** test
- **Derived:** yes

Derived: a substitution, annunciated by the label of RB-HLR-ALT-280. The GPS rate lags the barometric one and is noisier (RB-HLR-SIT-120). With neither
source the strip reads "---" in red and the gauge is crossed out NO VS; until 2026-11-25
the gauge read the barometric rate whatever its state, and the strip showed a GPS rate of
0 — level — without a fix. Classified under FHA-VSI-1 (Minor) in `fha.md` §4.

The sources that supply a rate are the unit's sensor, an OGN tracker, `NETWORK` and
`RB-SERIAL` (`BaroSourceType` 1, 2, 5, 6), the list `main/terrain.go` uses. `$PGRMZ` (3)
carries an altitude only, and the daemon leaves `BaroVerticalSpeed` as it was: until #259
the indications showed 0 or the last rate of another source, unflagged, and the G5 Viewer
kept the last rate of a barometer that had stopped.

### RB-HLR-ALT-280 — The source of the vertical speed is shown

**The system shall show beside the vertical speed, on the attitude plate's strip and on the
variometer gauge, `BARO` while the value shown is the barometric vertical speed and `GPS`
while it is the GPS vertical speed, changing with the value, and shall show neither while
no vertical speed is available.**

- **Parent:** none
- **Source:** FHA-VSI-1; `web/RB-01/js/global.js` `globalVerticalSpeed()`, which returns the
  value and its source together; `attitude.html` `.attitude-vsi-source`; `variometer.html`
  `.variometer-source`
- **Verification:** test
- **Derived:** yes

Derived: the two rates behave differently — the internal barometer's is smoothed over 5 s
(RB-HLR-ALT-040), the GPS one is a slope over 2 s of fixes (RB-HLR-SIT-120) — and the pilot
could not tell which was shown (#259). The label stays in level flight, where the strip has
no digits. The altitude trend vectors (RB-HLR-ALT-210, -230) take the same rate and have no
label of their own; the G5 Viewer, a comparison page, has none either.

### RB-HLR-ALT-290 — The vertical speed indications stop at full scale

**The system shall show a vertical speed beyond ±2000 ft/min at the full scale mark of its
own side, on the attitude plate's strip and on the variometer gauge.**

- **Parent:** none
- **Source:** FHA-VSI-1; `web/RB-01/plates/js/SixPackInstruments.js`
  `SixPackInstrumentVariometer()`, `updateVariometer()`
- **Verification:** test
- **Derived:** yes

Derived: the dial of the gauge is a full circle with ±2000 at the bottom, so a needle that
goes on past it reads as the opposite: until #269 a climb of 3000 ft/min was drawn at 1000
down. The digits of the strip keep the real value; the gauge has none.

## Altitude trend

### RB-HLR-ALT-210 — The altitude trend vector points at the altitude six seconds ahead

**The system shall draw on the attitude plate's altitude tape a bar from the pointer line
to the altitude reached in six seconds at the vertical speed of RB-HLR-ALT-200, on the
tape's own scale, shall not draw it under 100 ft/min, and shall stop it at 30cqmin with an
arrowhead.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/SixPackInstruments.js` `trendVector()`,
  `updateAltitudeTrend()`; `attitude.html` `.attitude-altitude-trend`
- **Verification:** test
- **Derived:** yes

Derived: a new cue (competitor gap list, rank 6). It uses the rate the VSI strip beside it
shows, already smoothed by the daemon (RB-HLR-ALT-040), and blanks where the strip's digits
blank. The tape is 0.3cqmin a foot, so the vector pegs at 100 ft, 1000 ft/min.

### RB-HLR-ALT-220 — No altitude trend without a current barometer

**The system shall not draw the altitude trend vector while the barometer is not current.**

- **Parent:** RB-SYS-ALT-020
- **Source:** `web/RB-01/plates/js/SixPackInstruments.js` `updateAltitudeTrend()`
- **Verification:** test
- **Derived:** no

The tape it points along holds its last value then (RB-HLR-ALT-070); a GPS rate would
point at altitudes on a stopped tape.

### RB-HLR-ALT-230 — Altitude trend on the synthetic view

**The system shall draw beside the synthetic view's altitude readout a bar from the
readout's middle of the length RB-HLR-ALT-210 gives for the altitude change in six seconds
at the vertical speed of RB-HLR-ALT-200, with the same blanking and the same 30cqmin limit
and arrowhead, and shall not draw it while the GPS has no fix.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/synthview.js` `updateTrendVectors()`; `synthview.html`
  `.SynthView-trend`
- **Verification:** test
- **Derived:** yes

Derived: the cue of RB-HLR-ALT-210 on the synthetic view, which has no altitude tape. The
readout beside it is the GPS altitude, so the fix gates the vector. Without a current
barometer the vertical speed is the GPS one (RB-HLR-ALT-200), and that agrees with the
readout, so unlike RB-HLR-ALT-220 the vector stays.

## Barometer source

### RB-HLR-ALT-240 — The barometer follows the attitude source list

**The system shall take the pressure altitude and the barometric vertical speed from the
first healthy source of `AttitudeSourcePriority`, with `INTERNAL` the unit's own
barometer and `INTERNAL` added last when it is not listed; it shall leave a failed source
within one 100 ms tick, go back up the list only after 10 s of continuous health, and
while `NETWORK` or `RB-SERIAL` is in use the internal barometer, the OGN tracker, `$PGRMZ`
and the ADS-B estimate shall not write them. With no healthy source of the list those
four write as before.**

- **Parent:** none
- **Source:** `main/barosource.go` `baroSourcePriority()`, `baroSourceStep()` (the
  selection is `selectAttitudeSource()`, RB-HLR-ATT-390 to -420); `main/sensors.go`
  `tempAndPressureSender()`; `main/gps.go` the `$POGNB`, `$PGRMZ` and ADS-B writers
- **Verification:** test
- **Derived:** yes

Derived: an owner decision of 2026-12-11, flying the test aircraft with the I2C barometer
disconnected and an RB-02 as attitude backup: "use the same priority of the AHRS". INTERNAL
is added last rather than dropped, so a list written for the attitude never switches off a
working barometer. Healthy means: `INTERNAL` enabled, connected and a plausible altitude
less than 1 s ago; `NETWORK` see RB-HLR-ALT-250; `RB-SERIAL` a valid `$RBAIR` less than
2 s ago. The new `BaroSourceType` values are 5 (`NETWORK`) and 6 (`RB-SERIAL`).

### RB-HLR-ALT-250 — The EFIS pressure altitude is used only while the air data is live

**The system shall take `NETWORK` as healthy only while the bridge holds `press_alt_m`
(m, 1013.25 hPa) and `baro_vs_mps` (m/s) within −2000..40 000 ft and ±20 000 ft/min, and
`airdata_counter_ms` changed less than 3 s ago.**

- **Parent:** none
- **Source:** `main/barosource.go` `networkBaroNow()`; `main/bridge.go` `setFloats()`
  (`bridgeFloatChanged`)
- **Verification:** test
- **Derived:** yes

Derived: mag-can-bridge posts a key only when its value changes, so the age of
`press_alt_m` cannot tell level flight from a dead bridge. The DD0A counter changes with
every frame (flight 2026-12-06: 3 798 posts at 1 Hz, p99 gap 1.01 s, max 5.0 s). On the
2026-11-29 flights `press_alt_m` agreed with the RB-01 BMP to a median 41–54 ft.

### RB-HLR-ALT-260 — The RB-02 `$RBAIR` gives a pressure altitude

**The system shall read `$RBAIR` with a valid checksum on the `RB-SERIAL` inputs, and turn
field 1 (static pressure, inHg) into the ISA pressure altitude without `AltitudeOffset`
and take field 4 as the vertical speed (ft/min); a sentence without either, with a
pressure outside 300..1100 hPa, an altitude outside −2000..40 000 ft or a rate beyond
±20 000 ft/min shall not be used.**

- **Parent:** none
- **Source:** `main/barosource.go` `parseRBAIR()`, `applyRBAIR()`;
  `main/attitudesource.go` `handleAttitudeSerialLine()`
- **Verification:** test
- **Derived:** yes

Derived: the format is RB-01's own `$RBAIR` (`docs/integration/slave-nmea-display-format.md`
§3), which the RB-02 sends since firmware 1.7.2 while its BMP280 works. `AltitudeOffset` is
the calibration of the unit's own sensor and is not applied to another's.

### RB-HLR-ALT-270 — A backup barometer in use is alerted

**The system shall raise the barometer alert `baro-source` while the barometer comes from
a source other than the first of its list, and clear it when the first is back or when no
source of the list is healthy.**

- **Parent:** none
- **Source:** `main/barosource.go` `baroSourceStep()`; `main/alerts.go`
  `pushEventByIdent()`
- **Verification:** test
- **Derived:** yes

Derived: as `attitude-source` (RB-HLR-ATT-450).

### RB-HLR-ALT-300 — The pressure of a BME680 is right with a cold and a hot sensor

**The pressure read from a BME680 shall be within 0.1 hPa of the formula of the manufacturer, from −25 °C to 50 °C and from 500 hPa to 1080 hPa.**

- **Parent:** RB-SYS-ALT-010
- **Source:** `sensors/bme680.go` `compensatePressure()`; #353; FHA-ALT-2
- **Verification:** test
- **Derived:** no

0.1 hPa is about 3 ft at sea level. It is the error of the calculation; that of the sensor comes on top.
