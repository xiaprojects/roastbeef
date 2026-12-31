# `$RBATT` / `$RBAIR` — Slave NMEA Display: Format Specification

**Status:** implemented, 2026-10-30 (`main/slavenmeadisplay.go`, tests in
`main/slavenmeadisplay_test.go`).

**What this file covers.** The two sentences RB-01 sends so that a slave display can draw
RB-01's attitude and air data. The display has no sensors of its own. Today that display is
the RB-09, whose firmware (rb-esp `main/RB/RB09_Slave.c`, `RB09_Slave_ParseData()`) defines
the layout: the one an RB-02 master prints with its NMEA output on. RB-01 follows the
mapping of RB-Sim's `rb09` profile (rbsimulator `docs/protocol.md` §4.4, RB-SIM-ESP-090,
decision D24). Its signs were checked on an RB-09 screen.

**Not RB-SIM-IF's `$RBATT`.** RB-Sim also specifies a 7-field `$RBATT` (RB-SIM-ESP-020) for
a future SIM firmware. Same name, different layout: RB-09 rejects it.

## 1. Transport and rate

Both sentences go to every output with the FLARM/NMEA capability (`NETWORK_FLARM_NMEA`):
UDP and TCP `:2000`, the `/dev/serialout_nmea*` serial ports and BLE. On the RB image a
display on USB is `/dev/ttyACM1`, which `rc.local` links to `/dev/serialout_nmea0`. Other
NMEA consumers ignore the two sentences.

**Loopback with the attitude source.** RB-01 can read an RB-02's `$RBATT` as an attitude
source (`AttitudeSourcePriority` `RB-SERIAL`, device `AttitudeSerialInDevice`,
`docs/settings-reference.md`). The RB-02 build ignores the loopback of its own sentences, so
an RB-02 on a port that is also an RB-01 output is fine. The loopback happens when an
**RB-09** is on the line: RB-01 would read its own `$RBATT` back as `RB-SERIAL`. Do not set
`AttitudeSerialInDevice` to the port of an RB-09.

The same input reads the RB-02 `$RBAIR` as the barometer source `RB-SERIAL` (§3, field 1 and 4 only;
`docs/tech-debt/attitude-source-priority.md` §12), with the same loopback caveat.

**Several inputs, one source each** (since 2026-12-23, `main/remotesensor.go`,
`docs/tech-debt/sensor-quorum.md` §2.3). Every serial input, `AttitudeSerialInDevice`, a
serial output with `InputProtocol` `1` or a `RemoteSensorDevices` entry, is its own source
`SERIAL:<device>`; `RB-SERIAL` names one of them. Two nodes no longer interleave. Of
`$RBAIR`, RB-01 now also reads field 5, the airspeed (a remote airspeed source, used only
while the pitot sensor gives none or `INTERNAL` is listed below the device) and field 3, the
OAT (shown per device, not used). Each field is read on its own, so a pitot-only node may
leave fields 1 and 4 empty. The loopback caveat holds per device, and is worse for field 5:
RB-01's own `$RBAIR` carries its airspeed, so an RB-09 port listed as a source would feed it
back.

It also reads `$RBEMS` and `$RBCYL`, the sentences of an RB-11 EMS node, in the field order
RB-01 writes them for an RB-04 (`makeRBEMSString()`, `makeRBCYLString()` in `main/ems.go`):
`$RBEMS` RPM, manifold pressure, oil temperature, oil pressure, coolant, OAT, fuel pressure,
fuel 1, fuel 2 and, optional, battery voltage; `$RBCYL` CHT 1-4 then EGT 1-4. Each value goes
into the EMS data as a `POST /setEMS` frame does (rules, Min/Max, log, the EMS feed timer).
An **empty field is no reading** and leaves that probe as it was; a field that is not a
number rejects the sentence. No attitude setting is needed: the reader runs whenever the
device or port is configured. The loopback caveat is worse here: an echo
of RB-01's own `$RBEMS`/`$RBCYL` would keep the EMS feed alive with frozen values.

RB-01 leaves a field of its own `$RBEMS`/`$RBCYL` **empty** when no sender has sent that value
in the last 5 s, and sends no sentence when every field would be empty. A true 0 is a `0`. A
sender of `POST /setEMS` must therefore repeat a steady value at least every 5 s, changed or
not. An RB-04 that does not know empty fields reads them as 0.

The Slave NMEA Display plugin (`slaveNMEADisplay`, started by `InitFunc()` and stopped by
`ShutdownFunc()` from `main/gen_gdl90.go`) runs one loop. It sends `$RBATT` and `$RBAIR`
together, each only if it has data (§2, §3), then sleeps for **`SlaveNMEADisplay_SleepMs`**
(`stratux.conf`, `/setSettings`):

| `SlaveNMEADisplay_SleepMs` | Effect |
|---|---|
| `1000` (default, also for a `stratux.conf` written before the setting existed) | both sentences once a second, 1 Hz |
| `n` > 0 | both every `n` ms |
| `0` (or negative) | neither is sent; the loop checks the setting again every second |

A sentence still queued when the next pair is due is dropped: the queue's max age is the
sleep. The priority is 4, behind traffic and position, as for `$RPYL`.

**RB-09's timeouts.** RB-09 firmware up to 1.8.0 shows attitude INOP 1 s after the last
`$RBATT`, and air data INOP 3 s after the last `$RBAIR`. At the default 1000 ms, each
`$RBATT` arrives just over 1 s after the previous one, so the attitude can flag INOP
briefly between sentences, and the horizon moves once a second. An RB-02 master sends at
10 Hz, `100` here.

| Element | Rule |
|---|---|
| Framing | `$` … `*hh\r\n`, `hh` = two uppercase hex digits, the XOR of every byte between `$` and `*`. **Mandatory**: RB-09 drops a sentence without it |
| Numbers | optional `-`, digits, at most one `.`; no exponent, no `+`. At most 7 integer digits |
| Empty field | not known. Only the optional fields may be empty: RB-09 reads an empty field as **0** (rb-esp `2bb67c4`, `parse_sentence()`), so an empty roll and pitch would show level |
| All or nothing | RB-09 drops a sentence only for its checksum or when no field is valid, and there is no status field. **A sentence that stops is the only "invalid"** |

## 2. `$RBATT` — attitude

```
$RBATT,<roll>,<pitch>,<yaw>,<ax>,<ay>,<az>,<gx>,<gy>,<gz>,,,,<mx>,<my>,<mz>,<compass>,,<turn rate>*hh<CR><LF>
```

| # | Field | From | Unit, sign | Format |
|---|---|---|---|---|
| 1 | roll | `AHRSRoll` | deg, + right wing down | `%.2f` |
| 2 | pitch | `AHRSPitch` | deg, + nose up | `%.2f` |
| 3 | yaw | −`AHRSGyroHeading` | deg, 0 … −360: the display's heading card shows −yaw and its turn needle differentiates it. **`3276.70` (the Invalid sentinel, not negated) while the heading is unknown** | `%.2f` |
| 4 | accel x | G·cos(slip) | g, normal axis | `%.3f` |
| 5 | accel y | G·sin(slip) | g, lateral: the display draws the ball at −y, and `AHRSSlipSkid` is + ball left | `%.3f` |
| 6 | accel z | 0 | g | `%.3f` |
| 7–9 | gyro x y z | 0 | deg/s: RB-09 reads none | `%.2f` |
| 10–12 | GPS acceleration x y z | — | optional, RB-09 uses none | empty |
| 13–15 | magnetometer x y z | `MagBody` | µT, body frame: X forward (nose), Y right wing, Z down. The calibrated direction scaled to the local field (`MagField`, else the World Magnetic Model at the fix, else 50 µT), so the magnitude is nominal and only the direction carries information. **Empty while `MagBody.Valid` is false** (no calibration, no alignment, sample rejected, sensor gone) | `%.2f` |
| 16 | compass | `AHRSMagHeading` | deg magnetic, 0 … 360, tilt compensated, the heading `Offset` applied. **Empty while it is Invalid** | `%.2f` |
| 17 | filter beta | — | optional, RB-09 uses none | empty |
| 18 | turn rate | −`AHRSTurnRate` | deg/s, the rate of change of the yaw field: **negative turning right**. RB-09 draws its turn needle from it, and differentiates the yaw when it is absent. Empty while the turn rate is unknown or beyond ±2048 | `%.2f` |

Fields 13–16 were filled on 2026-12-14 (before, empty). They come from RB-01's own
magnetometer whatever attitude source is in use, and they are never `0` for "unknown": a 0 in
field 16 would read as north. RB-09 parses them (`RB09_Slave.c`, `slave->mag`,
`slave->compass`) and draws nothing from them; an empty field there reads 0 with its present
bit clear. RB-01's own `parseRBATT` (the `RB-SERIAL` reader) makes its backup
heading from fields 13–15, or from field 16 without them (RB-HLR-ATT-480); it does not publish the
vector (`MagBody` stays the internal sensor's). A vector of three numbers that are all 0 is the placeholder of
RB-02 firmware before the compass port: it is absent, and a `0` compass with it is absent too,
not north. The RB-02 side is
`../rb-esp/docs/tech-debt/rb02-rbatt-mag-fields.md`.

**Sentences without an attitude (RB-11, 2026-12-19).** RB-01 accepts these on its `RB-SERIAL`
input and never sends them. **Never connect such a sender to an RB-09:** up to rb-esp `2bb67c4` it
reads the empty roll and pitch as 0 and shows a level horizon (RB-11 `docs/PLAN.md` 7.5).

| Fields 1, 2 | Fields 3–6 | Fields 13–15 | Meaning |
|---|---|---|---|
| empty | filled | optional | no roll and pitch, for example no GNSS fix: never a horizon (RB-HLR-ATT-470) |
| empty | all empty | **filled** | a magnetometer on its own |
| one of the two empty, or filled with any of 3–6 empty | | | rejected |

```
$RBATT,,,-171.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,21.50,-1.25,40.75,268.40,,3.04*6A
$RBATT,,,,,,,,,,,,,21.50,-1.25,40.75,,,*64
```

RB-01 makes the remote heading from fields 13–15 and the roll and pitch it has in use
(RB-HLR-ATT-480), not from field 16. **The vector must therefore carry every correction of the
sender**, its heading offset included: what is applied to field 16 alone is lost.

Field 18 was added on 2026-12-07 (rb-esp, the RB-02 sends `AttitudeYawDegreePerSecond`
there). Parsers accept 17 or 18 fields: a missing, empty or out-of-range field 18 means
"no turn rate", not 0, and fields after the 18th are ignored.

G is `AHRSGLoad` clamped to ±9.99, and slip is `AHRSSlipSkid` clamped to ±20°. |accel| is
therefore the load factor, which the display's G-meter shows. The fields are read together
under `mySituation.muAttitude`.

**Not sent** without an attitude source (`AHRSSource` empty: the internal IMU, or a backup
listed in `AttitudeSourcePriority`; the GPS-derived attitude never goes out), while the attitude is not current (`isAHRSValid()`: more than 1 s old or no
GPS fix, RB-HLR-ATT-200/210), or while roll, pitch, slip or load factor holds the Invalid
sentinel (RB-HLR-ATT-230).
With the `NETWORK` source in use slip and load factor are Invalid (the EFIS accelerations are
not mapped), so no `$RBATT` goes out then.

**The heading sentinel.** The Simple AHRS has no heading below taxi speed (static mode), while
its roll and pitch are good. The yaw field then carries `3276.70` unchanged, as the
field's unavailable value (RB-HLR-ATT-220).

**Rule for every display (owner, 2026-11-24):** a yaw outside −360 … 360, `3276.70` included,
means the heading is **not ready / not available**. The display shows its heading as not
available (for example `HDG ---` or a "not ready" flag on the heading card) and keeps drawing
roll, pitch, slip and G from the same sentence, which stay valid. It must not read the value as
000, and it must not flag the whole attitude INOP. RB-09 firmware up to 1.8.0 rejected
`|yaw| > 360` and showed attitude INOP instead; the firmware side belongs to `../rb-esp`.

## 3. `$RBAIR` — air data

```
$RBAIR,<static>,<qnh>,<oat>,<vs>,<ias>,<wind>,<wind dir>*hh<CR><LF>
```

| # | Field | From | Unit | Format |
|---|---|---|---|---|
| 1 | static pressure | `common.CalcPressure(BaroPressureAltitude)` | inHg (hPa / 33.8639) | `%.4f` |
| 2 | QNH | bridge `"qnh"`, posted by the HMI (`servicesituation.js`) | inHg | `%.5f`, so a setting made in hPa comes back exact (`RB09_Slave_FormatAir()`) |
| 3 | OAT | — | °C | empty: the baro sits inside the case |
| 4 | vertical speed | `BaroVerticalSpeed` | ft/min | `%.0f` |
| 5 | indicated airspeed | `IndicatedAirSpeed` × 1.852 | km/h | `%.1f`; empty while it is 0, the "no airspeed source" value |
| 6, 7 | wind, direction | — | km/h, deg | empty: only the HMI estimates the wind |

The static pressure is the one behind the pressure altitude, so it includes the
`AltitudeOffset` correction. RB-09 adopts the QNH, because a remote display follows its
master's setting.

**Not sent** without a pressure altitude of RB-01's own (`isTempPressValid()`, and a source
other than none or the ADS-B estimate: the `$PGRMZ` rule), or without a QNH in the bridge
between 850 and 1100 hPa. That is RB-09's own window, and with no QNH it would show an
altitude on a setting nobody made. The QNH reaches the bridge only once the RB-01 HMI has
one. The daemon keeps the bridge in RAM, so after a restart `$RBAIR` waits for the HMI to
post it again.

**Altimeter on RB-09.** RB-09 turns pressure into altitude with RB-02's linear 30 ft/hPa
(`Get_BMP280()`), not the ISA formula RB-01 uses. For the same pressure and QNH it reads
about +155 ft at 3000 ft and −500 ft at 10 000 ft against RB-01, and above about 12 000 ft it
goes INOP. That is a firmware matter, and RB-01 sends the true static pressure.

## 4. Test vectors

From `main/slavenmeadisplay_test.go`. Roll −12.34°, pitch 5.67°, heading 271.5°, slip 1.2
(ball left), 1.234 g; 3000 ft pressure altitude, QNH 1013.25 hPa, +500 ft/min, 100 kt:

```
$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,3.04*57
$RBATT,-12.34,5.67,3276.70,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,3.04*4C
$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,,,,,,*4E
$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,21.50,-1.25,40.75,268.40,,3.04*74
$RBATT,-12.34,5.67,-271.50,1.234,0.026,0.000,0.00,0.00,0.00,,,,21.50,-1.25,40.75,,,3.04*62
$RBAIR,26.8154,29.92124,,500,185.2,,*48
$RBAIR,26.8154,29.97292,,500,185.2,,*43
```

Turn rate −3.04 °/s (a left turn, so +3.04 in field 18). The second line has the heading
unknown, the third the turn rate unknown. The first three have no magnetometer; the fourth has
the vector (21.5, −1.25, 40.75) µT and magnetic heading 268.4°, the fifth the same vector with
the magnetic heading Invalid. The last `$RBAIR` has QNH 1015 hPa.

## 5. `$RBDIA`, `$RBCMD` and `$RBDSP` — messages, commands, hello

RB-01 sends its hello `$RBDSP`, and since 2026-12-31 the `$RBCMD` that the pilot sends from the page `#/addons/devicecommands`, to one serial port. Every serial input reads `$RBDIA`, `$RBDSP` and, of `$RBCMD`, only
`NAV` and `SHOW`. `$RBDIA` comes from the RB-11 sensor node (`../rb-remote-sensor/docs/protocol.md`).

### `$RBDIA` — a message for a person

```
$RBDIA,<level>,<component>,<text>*hh<CR><LF>
```

| # | Field | Values |
|---|---|---|
| 1 | level | `0` info, `1` warning, `2` error |
| 2 | component | 1 to 5 capitals or digits: `SYS`, `I2C`, `ACC`, `MAG`, `BARO`, `PITOT`, `ATT`, `GNSS`, or an EMS probe such as `EGT1` |
| 3 | text | up to 62 characters, a comma sent as `;` |

A bad level or component, or an empty text, rejects the sentence. A longer text is cut at 62
characters.

**What RB-01 does with it** (`main/rbdia.go`, preliminary, 2026-12-23). Nothing decides from it
whether data is valid: that is the presence of `$RBATT` and the others. Each line becomes an
entry in the alert list and the flight log, titled `<component>: <text>`:

| Level | RB-01 raises | Sound, balloon | Voice (rbvoice) |
|---|---|---|---|
| 2 error | `EVENT_TYPE_UNKOWN_WARNING`, active | yes | "Warning" |
| 1 warning | `EVENT_TYPE_UNKOWN_INFO`, active: a notification | the info sound | none |
| 0 info | `EVENT_TYPE_UNKOWN_INFO`, active, silent | none, listed only | none |

- **One alert per component.** The same line again (the node's 10 s report) keeps it active
  and moves its end, with no sound. A different line closes the old alert and raises the new one.
- **Not a chime every report.** A component whose line changes at the same or a lower level
  less than 60 s after the last sound is raised silently. A higher level always sounds.
- **Silence closes nothing.** An EMS node reports a probe only when it changes, so the alert of
  a component stays active until that component sends another line, also after the node is
  unplugged. Open point: tie it to the `RB-SERIAL` input being alive.

### `$RBCMD` — a command to a device

**RB-01 sends** one command to one serial port when the pilot asks for it (`main/rbcmd_rest.go`, `POST /rbcmd` in [http-api.md](../http-api.md)), never by itself and never to a UDP, TCP or
Bluetooth client. The device sends the line back in a `$RBDIA`: it understood it. Not in a release, and not tried on a unit.

**RB-01 obeys** two, from a serial input only (`main/displaycmd.go`, 2026-12-30):

```
$RBCMD,NAV,,UP*2A
$RBCMD,SHOW,left panel,MAP*64
```

**`NAV`**, a key: a knob or an RB-12 sends it for each step and press. The key is `UP`, `DOWN`, `PUSH`, `A`, `B`, `C` or `D`: the key `1`, `3`, `2`, `A`, `B`,
`C` or `D` of the keypad mapping. An RB-12 also has `PGPREV` and `PGNEXT`: `a` and `b`, the page before and after.

**`SHOW`**, a screen: `HOM`, `ATT`, `SPD`, `ALT`, `TRN`, `TRK`, `VAR`, `GMT`, `MAP`, `RDR`, `CLK`, `CHK`, `EMS`, `SYN`, `AFD` or `COM`. It opens the page that the
word for it has in the keypad mapping.

Both work every display with the name between the commas, or, with no name, each one with "This display is the default" on. A
name that no display has works none. What is dropped: [the lines](https://github.com/xiaprojects/rb-platform/blob/main/docs/display-control/interfaces.md).

The table of commands, devices and priorities:
[rb-platform `docs/remote-commands.md`](https://github.com/xiaprojects/rb-platform/blob/main/docs/remote-commands.md). How RB-01 sends it:
[`docs/tech-debt/rbcmd-plan.md`](../tech-debt/rbcmd-plan.md). What each class can do wrong:
[`docs/tech-debt/rbcmd-commands.md`](../tech-debt/rbcmd-commands.md).

### `$RBSTA,DSP` — the displays, for an RB-12

```
$RBSTA,DSP,1,2,left panel,MAP,1*32
$RBSTA,DSP,2,2,,SYN,0*65
```

Number, how many, name, screen, 1 = default. Sent (`main/displaystatus.go`, 2026-12-30) every 2 s and within 500 ms of a change, only to a port of
the list "Knobs and RB-12" with a hello of product line 12 in the last 30 s. At most 8 lines; no display: `0,0` and three empty fields. The screen is a
code of `SHOW`, or for another page its own name, at most 16 characters. In a name any character but letters, digits, space, `.`, `-` and `_` is one `_`.

### `$RBDSP` — the hello

The RB-02 family sends it at boot and every 10 s (rb-esp 1.7.4, 14 fields): product line, software version, serial
number, health. The first release after it adds four (protocol version, command groups, chip, image name), and RB-11 sends them too.
RB-01 reads it (`main/rbdsp.go`, 2026-12-27) and shows the device in Settings > AHRS, `GET /devices`. Since 2026-12-30 it sends its own every 10 s, on the serial
outputs that carry NMEA (`Capability` 8 or 64), never to a UDP, TCP or Bluetooth client:

```
$RBDSP,1,,v2.4.3,,,,,5400,,,,,,,1,0,,*25
```

A display must ignore it. **An RB-09 prints it back**, with everything else it receives: read such a port with `InputProtocol` `2`, messages only. Fields:
[rb-platform `docs/remote-commands.md`](https://github.com/xiaprojects/rb-platform/blob/main/docs/remote-commands.md#the-hello). It never decides whether data is valid.
