# Attitude source priority: INTERNAL, NETWORK, RB-SERIAL

**Status:** built 2026-12-07 (#213; settings, `main/attitudesource.go`, gates, requirements
RB-HLR-ATT-390..460, tests, settings page). Owner answers recorded the same day (§10). Written
to be handed to an implementing agent. Deviations and open points of the implementation: §11.

**Why.** On the last flights the internal IMU failed (2026-11-28 I2C hang, 2026-12-06 the
whole GY-85 dropped off I2C1). When it fails today, RB-01 shows no attitude
(RB-HLR-ATT-380). Two other attitude sources are already wired to the aircraft and go unused:

| Id | Source | How it reaches RB-01 today |
|---|---|---|
| `INTERNAL` | The RB-01 IMU through the Simple AHRS | `main/sensors.go` `sensorAttitudeSender()` writes `mySituation.AHRS*` |
| `NETWORK` | The EFIS ADAHRS, through the CAN wrapper (`../mag-can-bridge`) | `POST /bridge/float` (and the `/bridge/float/ws` socket): keys `roll_deg`, `pitch_deg`, `heading_deg`, `turn_rate_dps`, `accel_*_mps2`, … in `addonsBridge.bridgeFloatData` (`main/bridge.go`). Stored and logged, never used as attitude |
| `RB-SERIAL` | An RB-02 with NMEA output on, over USB serial | Not read. Prints `$RBATT` at 10 Hz (rb-esp `main/RB/RB02.c`, `rb_increase_lvgl_tick()`) |

**Goal.** The owner sets an ordered priority list in the RB-01 settings. The daemon draws
the attitude from the first healthy source in that list, moves to the next one when that
source fails, and raises an alert while a backup is in use.

**Minimal impact rule.** No new package. No change to the AHRS engines, to the
`mySituation` field names or meanings, or to any output format. **No change to the HMI
pages** beyond the settings page (owner, 2026-12-07). Every consumer (HMI, GDL90, `$RPYL`,
Levil, `$RBATT` out, logs) keeps reading `mySituation.AHRS*` as it does today. Only the
code that *writes* those fields changes.

---

## 1. Settings (`stratux.conf`, `/setSettings`, RB-01 Settings → AHRS tab)

| Key | Type | Default | Meaning |
|---|---|---|---|
| `AttitudeSourcePriority` | `[]string` | `["INTERNAL"]` | Ordered list of `INTERNAL`, `NETWORK`, `RB-SERIAL`. A source not listed is never used. Empty, missing or all-unknown reads as `["INTERNAL"]`, today's behaviour. Duplicates and unknown names are dropped when the setting is stored |
| `AttitudeSerialInDevice` | `string` | `""` | The RB-02 serial device, e.g. `/dev/ttyACM2` or a udev link like `/dev/rb02`. Empty = no reader |
| `AttitudeSerialInBaud` | `int` | `115200` | Baud for that device (the ESP32 console default; USB CDC ignores it) |

Where to add them:

- `main/gen_gdl90.go`: the three fields in the settings struct next to
  `FlarmSerialInDevice`, the defaults next to `globalSettings.FlarmSerialInDevice = ""`.
- `main/managementinterface.go` `handleSettingsSetRequest`: three `case` entries. Take
  `IMUMapping` as the model for the array. The device is not checked against the serial
  outputs (see the loopback note below).
- `web/RB-01/addons/js/settings.js` `ahrsSection = confSection([...])`: add the three
  keys. Add `AttitudeSerialInDevice` to `SETTINGS_CONF_TYPES.string` and
  `AttitudeSerialInBaud` to `.int`. The array is posted as it is, like `IMUMapping`.
- `web/RB-01/addons/settings.html`, AHRS tab (`section == 'ahrs'`): three selects
  ("1st / 2nd / 3rd source", options *none*, Internal IMU, Network (EFIS), RB-02 serial)
  that build the list, a text field for the device, a number field for the baud. Validate
  in `validate:` that no source appears twice.
- `docs/settings-reference.md`: one row per key, with the loopback note on
  `AttitudeSerialInDevice`.
- The settings page JS is CRLF (see the repo's line-ending notes). Keep it CRLF.

**Loopback note (owner, 2026-12-07), to write into the documentation.** RB-01 sends its own
`$RBATT` on its NMEA outputs for a slave display (`main/slavenmeadisplay.go`). The RB-02
build ignores the loopback of its own sentences, so an RB-02 on a port that is also an
RB-01 output is fine. The loopback happens when an **RB-09** is on the line: RB-01 would
read its own attitude back as `RB-SERIAL`. Do not set `AttitudeSerialInDevice` to an
RB-09's port. Write this note in:

- `docs/settings-reference.md`, on the `AttitudeSerialInDevice` row;
- `docs/integration/slave-nmea-display-format.md` §1 (Transport), as one paragraph;
- the comment block of the new RB-SERIAL reader.

**Second `$RBATT` input (owner, 2026-12-07).** An RB-02 can also be on a serial output port
(`/dev/serialout_nmea*`) that RB-01 writes to: that port's `InputProtocol` 1 parses its
`$RBATT` into the same `RB-SERIAL` source (`serialInputReader`, `main/network.go`, through
`handleAttitudeSerialLine`). The two inputs are separate and never share a device: if the
user sets the same device in both, the resource-busy or split-data errors are accepted.
The feed alert and the `AttitudeSerialIn_*` status flags follow `AttitudeSerialInDevice`
only. `AttitudeSerialInDevice` has no dump.

## 2. Health of each source

A source is **healthy** when all of its conditions hold. Use `stratuxClock`, not wall time.

| Source | Healthy when |
|---|---|
| `INTERNAL` | `IMU_Sensor_Enabled && IMUConnected`, not `ahrsCalibrating`, and the engine gave a valid attitude (`s.Valid()`) less than **1 s** ago. Add `internalAttitudeTime`, stamped in `sensorAttitudeSender()` whenever `s.Valid()`, whichever source is active |
| `NETWORK` | `roll_deg` and `pitch_deg` are both present in the bridge, with \|roll\| ≤ 180 and \|pitch\| ≤ 90. **No freshness check** (see below) |
| `RB-SERIAL` | The last `$RBATT` that passed the parser (§4) arrived less than **1 s** ago (the RB-02 sends at 10 Hz) |

Put the timeouts in named constants next to the code that uses them.

**Why NETWORK has no freshness check (owner, 2026-12-07: not handled today).**
mag-can-bridge posts at 1 Hz and sends only keys whose value changed, plus a full resend
every 60 s, and `main/bridge.go` keeps no receive time. A frozen EFIS or a dead bridge
therefore cannot be told from a steady attitude. That is tracked in
`../mag-can-bridge/docs/tech-debt/bridge-float-freshness.md`. **Do not change
`main/bridge.go` in this work.** Write the limitation into the comment of the NETWORK
health function and into RB-HLR-ATT-440 (§7), so it is not mistaken for an oversight.
`ahrs_flags` and `ahrs_quality_pct` are not used either: they belong to the existing CAN
technical-debt request.

## 3. Selection: `main/attitudesource.go` (new file, package main)

- Constants: `ATT_SRC_NONE = ""`, `ATT_SRC_INTERNAL = "INTERNAL"`,
  `ATT_SRC_NETWORK = "NETWORK"`, `ATT_SRC_RBSERIAL = "RB-SERIAL"`.
- `activeAttitudeSource string`, guarded by `mySituation.muAttitude` (the same lock the
  writers hold, so the check and the write cannot race).
- `selectAttitudeSource(priority []string, healthy map[string]bool, current string,
  healthySince map[string]time.Time, now time.Time) string`: a **pure function** so it can
  be unit tested. Rules:
  1. If `current` is healthy and no source above it in `priority` has been healthy
     continuously for **10 s**, keep `current`.
  2. Otherwise return the first healthy source in `priority`. When the current source
     fails, the fail-over is immediate. Going back up the list, including back to the
     internal IMU, is **automatic after 10 s** of continuous health (owner, 2026-12-07). A
     flapping IMU therefore cannot switch the horizon several times a second.
  3. If none is healthy, return `ATT_SRC_NONE`.
- `attitudeSourceManager()`: a goroutine on a **10 Hz** ticker, started where
  `sensorAttitudeSender()` and `gpsAttitudeSender()` are started. Each tick it
  evaluates health, calls `selectAttitudeSource`, and on a change:
  - sets `activeAttitudeSource` and `mySituation.AHRSSource` (§6);
  - when the new source is `ATT_SRC_NONE`, calls `invalidateAttitudeLocked()`. Nothing is
    left standing (RB-HLR-ATT-380 still holds);
  - when the new source is not the first entry of the priority list, raises
    `addSingleSystemErrorf("attitude-source", "AHRS: %s lost, attitude from %s", …)`.
    When it is back to the first entry, calls `removeSingleSystemError("attitude-source")`.
    The existing alert path takes care of the display and the voice;
  - does **not** reset `AHRSGLoadMin/Max` (owner, 2026-12-07). The extremes carry across
    sources;
  - logs one line `AHRS Info: attitude source X -> Y`.
- `attitudeSourceIs(src string) bool`: the caller holds `muAttitude`.

## 4. Writers

**INTERNAL** (`sensorAttitudeSender()` in `main/sensors.go`). Keep the computation
exactly as it is. Change only the write:

- Stamp `internalAttitudeTime = t` whenever `s.Valid()`.
- Inside the existing `mySituation.muAttitude.Lock()` block, write roll, pitch, gyro
  heading, slip, turn rate, G, G min/max and `AHRSLastAttitudeTime` **only if
  `attitudeSourceIs(ATT_SRC_INTERNAL)`**. The same goes for the `invalidateAttitudeLocked()` in the
  `else` branch. The raw `AHRSAcc*`, `AHRSGyro*` and `AHRSTemperature` keep being written
  always, because they are sensor logs.
- `AHRSMagHeading` and `MagBody` stay owned by the internal sensor whatever the source.
  The magnetometer is its own function (`HDG`).
- `invalidateIMUOutputs()` (start of the loop, IMU given up): keep invalidating `MagBody`
  always. Invalidate the attitude fields only when INTERNAL is active. Without that change,
  an IMU dropping out would blank a backup that is already in use.
- `makeAHRSGDL90Report()` / `makeAHRSSimReport()` / `makeAHRSLevilReport()`: call them
  from here only when INTERNAL is active.

**NETWORK** (in `attitudesource.go`, written on each manager tick while active), under
`muAttitude`:

- `AHRSRoll = roll_deg`, `AHRSPitch = pitch_deg`. The signs agree with RB-01 (2026-10-25
  comparison: roll agrees, pitch differs by RB's own −4.4° error), so no sign change.
- `AHRSGyroHeading = heading_deg` when the key is present and in 0…360, otherwise
  `ahrs.Invalid`. The owner accepts the EFIS heading as the backup heading (2026-12-07):
  the external device may be connected to an independent compass system. On the test aircraft
  today it is fed by RB-01's own magnetometer through mag-can-bridge. That is known and
  accepted, and needs no code.
  **Since 2026-12-30** only while it agrees with the GPS track (#407, RB-HLR-ATT-580).
- `AHRSTurnRate = turn_rate_dps` when present, otherwise `ahrs.Invalid`.
- Slip and G: the meaning and sign of `accel_lat_mps2`, `accel_vert_mps2` and
  `accel_norm_mps2` are **not established** (in the 2026-12-06 log `accel_norm_mps2` spans
  −4.8 … +7.8 and never shows a steady 9.8, so it may already exclude gravity). Fit them
  against RB's `AHRSGLoad` / `AHRSSlipSkid` in `test-data/20261017/` and
  `test-data/20261206/` (the first part of the flight, while the IMU still worked), and
  write the fitted mapping and its evidence into this file. **If the fit is not clean,
  publish slip and G as `ahrs.Invalid` from NETWORK.** An invalid field is better than a
  wrong one.
  **Fit, 2026-12-07 (implementation): not clean, so NETWORK publishes slip and G as
  `ahrs.Invalid`.** Method: `bridgefloat` (value changes only, so forward-filled) joined to
  `mySituation` (1 Hz) by `timestamp_id`, on the samples where RB's attitude was valid. Files:
  `test-data/flightlog-20261017161040.0001.sqlite` (957 samples, roll agreement r 0.975),
  `flightlog-20261017165832.0128.sqlite` (aerobatics, 1120), and
  `test-data/20261206/flightlog-20261206101302.0338.sqlite` (549). `test-data/20261017/`
  itself holds no sqlite; the logs are the two `flightlog-20261017*` in `test-data/`. The
  first 12-06 log has no bridge keys, and the later 12-06 ones come after the IMU dropped out.
  - G against `accel_norm_mps2`: r 0.85 (10-17 first flight), 0.98 (aerobatics), 0.61
    (12-06). The best simple model, `G = 1 + accel_norm/9.80665`, leaves a residual sd of
    0.055 g against the signal's 0.099 g on the first 10-17 flight, and 0.112 g against
    0.078 g on 12-06, i.e. worse than a constant. A least-squares fit over all four
    accelerations gives a gain of 0.82 to 1.08 on `accel_norm` and -0.1 to -0.5 on
    `accel_vert` depending on the flight: the two axes are not RB's normal axis in a stable
    way (the EFIS frame, and probably a pitch-dependent mix of gravity). `accel_norm` spans
    -20 to +18 m/s2 in the aerobatic flight, so it excludes gravity, as suspected.
  - Slip against `accel_lat_mps2`: r 0.46, 0.19, 0.38. `atan(accel_lat/g)` leaves a residual
    sd of 2.6 deg (10-17) and 3.2 deg (12-06) against the slip's own 2.1 and 1.8 deg, with
    either sign. The sampling is 1 Hz on both sides and the two filters differ, which a
    1 Hz comparison cannot separate from a wrong axis.
  - Roll and pitch agree (r 0.975 and 0.95 on the first flight; roll mean difference
    2.6 deg, pitch 4.6 deg, the known RB mounting error), as the spec says.
  To do it properly it takes a recording at 10 Hz or more of the raw bridge keys and a straight
  and level G-1 test (a parked aircraft with the nose raised, or a steady turn at a known
  bank) to fix the axes of the EFIS frame. Until then an invalid field is better than a
  wrong one. Consequence worth knowing: `makeRBATTString()` sends nothing while slip or G is
  Invalid, so an RB-09 shows INOP while NETWORK is the source.
- G min/max: updated through the helper shared by all three writers (see RB-SERIAL).
- `AHRSLastAttitudeTime = now`, then the three `makeAHRS*Report()` calls.
- The horizon will move about once a second, because mag-can-bridge posts at 1 Hz. That
  is a known limitation, recorded in the mag-can-bridge note. Do not work around it here.

**RB-SERIAL** (in `attitudesource.go`, modelled on `initFlarmSerial()` /
`flarmSerialReader()` / `flarmSerialManager()` in `main/gps.go`):

- `attitudeSerialManager()`: opens `AttitudeSerialInDevice` at `AttitudeSerialInBaud`,
  reconnects every 4 s if the device is missing or closed, and stops when the setting is
  emptied. Uses `bufio.Scanner`. A read may hold several sentences: split on `$` as the
  FLARM reader does. The RB-02 ends lines with `\n` only, and its console can interleave
  ESP log text. Anything without a valid checksum is dropped silently
  (`validateNMEAChecksum`).
- `parseRBATT(fields []string) (rbattSample, bool)`, a pure function:
  - name `RBATT`, at least 9 data fields (RB-01's own layout has 18 with 8 empty, the
    RB-02 sends 18 filled, older senders 17);
  - field 18, the turn rate (2026-12-07, rb-esp), is optional: missing, empty, not a
    number or beyond ±2048 °/s it is absent, and the sentence still counts. Fields after
    the 18th are ignored;
  - fields 1–6 (roll, pitch, yaw, ax, ay, az) must parse as numbers;
  - **2026-12-19, RB-11:** roll and pitch, or fields 1–6, may be empty: section 13;
  - ranges: \|roll\| ≤ 180, \|pitch\| ≤ 90, \|ax\|, \|ay\|, \|az\| ≤ 16 g (the RB-09 ranges,
    rb-esp `RB09_RBATT_RANGE`). Any field out of range rejects the whole sentence.
- When `attitudeSourceIs(ATT_SRC_RBSERIAL)`, under `muAttitude`:
  - `AHRSRoll = roll`, `AHRSPitch = pitch`, with **no sign change**. The owner checked on
    the bench on 2026-12-07: pitch + nose up, − nose down. Roll is + right wing down, as
    RB-01's own `$RBATT` out, and RB-09 parses both masters the same way;
  - `AHRSGLoad = ax` (the normal axis, as RB-01 encodes it);
  - `AHRSSlipSkid = atan2(ay, ax)` in degrees. This is the inverse of
    `makeRBATTString()`, which sends `ay = G·sin(slip)` with slip positive for the ball
    left;
  - `AHRSGyroHeading = ahrs.Invalid`. The RB-02 yaw comes from a 6-axis Madgwick filter
    with no magnetometer and no GPS reference, so it drifts. The firmware side is tracked
    in `../rb-esp/docs/tech-debt/rb02-rbatt-yaw-reference.md`, and the owner will handle
    it in a separate session. When the firmware sends a referenced heading, or `3276.70`
    for none, this line becomes "yaw → heading unless out of −360…360";
    **2026-12-14:** the heading is field 16, the RB-02 compass, when present (0…360, not
    the all-zero placeholder of fields 13–16 that firmware before the compass port sends),
    and `ahrs.Invalid` otherwise. Field 3 is still not used;
  - `AHRSTurnRate = −field 18` (`AttitudeYawDegreePerSecond`, the rate of the yaw, which
    grows turning left), `ahrs.Invalid` when field 18 is absent;
  - G min/max: factor the four lines of the internal path into a helper
    (`updateGLoadExtremesLocked(g)`) shared by all three writers;
  - `AHRSLastAttitudeTime = now`, then the three `makeAHRS*Report()` calls, at most once
    per received sentence.
- Status: `globalStatus.AttitudeSerialIn_connected` / `_receiving`, like the FLARM-in
  pair, and an alert `attitude-serial-feed` when RB-SERIAL has an input (the device, or a
  serial output port with `InputProtocol` 1, `attitudeSerialInputs()`) but none has given
  a valid `$RBATT` for 3 s (copy `flarmFeedCheck`). The alert is raised only if
  `RB-SERIAL` is in the priority list.

## 5. Gates that assume the internal IMU

These read `IMUConnected` to decide whether an attitude exists. With a backup active they
would wrongly stay silent:

| Where | Today | Change |
|---|---|---|
| `main/slavenmeadisplay.go` `makeRBATTString()` | `IMU_Sensor_Enabled && IMUConnected` | `activeAttitudeSource != ATT_SRC_NONE` (read under the lock it already takes). An RB-09 then keeps a horizon on backup. A source that has no heading sends the `3276.70` sentinel, which is already specified |
| `main/flarm-nmea.go` `makeAHRSLevilReport()` | `!IMUConnected` | same replacement |
| `main/gps.go` `gpsAttitudeSender()` | runs while `!IMU_Sensor_Enabled` | also require that `AttitudeSourcePriority` lists no `NETWORK` or `RB-SERIAL`. Otherwise two writers would fight over the same fields |
| `main/sensors.go` `updateAHRSStatus()` bit 1 | "IMU being used" | keep its meaning (internal IMU). The new `AHRSSource` field says what is drawn |
| `main/gen_gdl90.go:616` heartbeat IMU bit | hardware present | unchanged |

Grep `IMUConnected` and `isAHRSValid` again before starting. If a new use has appeared,
add it to this table.

`isAHRSValid()` keeps requiring a GPS fix (RB-HLR-ATT-210). A backup attitude without a
fix stays invalid, as the internal one does. Do not change that here.

## 6. Telling the pilot

- New field `mySituation.AHRSSource string` (JSON `AHRSSource`): `INTERNAL`, `NETWORK`,
  `RB-SERIAL` or `""`. It goes out on the situation socket and the datalog records it.
  **No HMI page reads it in this change** (owner, 2026-12-07: no UI changes).
- The `attitude-source` alert of §3 goes through the existing alert list and voice. That
  is the only thing the pilot sees.

## 7. Requirements and tests

Requirements (`requirements/RB-HLR-ATT.md`, rules in
`docs/certification/standards/requirements.md`):

- **Amend RB-HLR-ATT-380**: "…shall publish the attitude as not available *unless another
  source listed in `AttitudeSourcePriority` is healthy*…".
- **Amend RB-HLR-ATT-030**: GPS attitude also needs no external source configured.
- **New**, numbered from 390:
  - 390: the source is the first healthy one in the list;
  - 400: fail-over within one manager tick after the source stops being healthy;
  - 410: automatic return up the list only after 10 s continuously healthy;
  - 420: no source healthy → everything invalid;
  - 430: `$RBATT` in parsing and range rejection;
  - 440: NETWORK health is presence and range only. State the missing freshness check as
    a known limitation that points to the mag-can-bridge note;
  - 450: the source in use is published (`AHRSSource`), and leaving the first source raises
    an alert;
  - 460: load-factor extremes are kept across a change of source.
  Each one has `Parent: RB-SYS-ATT-040` (check that it fits), `Verification: test`, and
  a Source line naming the function.

Go tests (`main/attitudesource_test.go`, each with a `// Covers:` line):

- `selectAttitudeSource`: the default list, every ordering, immediate fail-over, the 10 s
  hold on the way back, a flapping source, none healthy, unknown names in the list.
- `parseRBATT`, with these vectors (both checksums verified correct):
  - the owner's first line, roll 0.39, pitch −11.69:
    `$RBATT,0.39,-11.69,-127.96,1.01,-0.01,-0.21,0.01,0.04,-0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96*78`
  - the owner's bench line of 2026-12-07, nose up, roll 1.35, pitch **+8.19**: it must come
    out as `AHRSPitch = 8.19` (+ up):
    `$RBATT,1.35,8.19,119.03,1.02,-0.02,0.15,0.06,0.14,-0.14,0.00,0.00,0.00,0.00,0.00,0.00,0.00,0.96*62`
  - RB-01's own test vectors from `docs/integration/slave-nmea-display-format.md` §4: the
    round trip `makeRBATTString` → `parseRBATT` gives back roll, pitch, slip and G within
    rounding;
  - a bad checksum, a short sentence, an out-of-range roll, and a log line glued in front
    of a sentence.
- The NETWORK writer: roll, pitch, heading and turn rate are taken from the bridge. A
  missing `heading_deg` gives Invalid heading.
- The internal writer gate: with NETWORK active, an IMU sample does not touch
  `AHRSRoll`. An IMU give-up does not invalidate a NETWORK attitude.
- G extremes: they survive a change of source.
- The settings: unknown or duplicate names are dropped, and the default is `["INTERNAL"]`.

Then the end-of-change checklist (`.claude/skills/rb-finish-change`): `make check` as CI
sees it, line endings, and the known-red display baselines. Report what was not run.

Integration on the dev box (`.claude/skills/daemon-local-run`): run the daemon with
`AttitudeSourcePriority = ["INTERNAL","RB-SERIAL","NETWORK"]` and no IMU (x86). Feed the
bench line at 10 Hz through a `socat` pty pair as `AttitudeSerialInDevice`, and check that
`/getSituation` shows `AHRSSource: "RB-SERIAL"` with pitch 8.19. Stop the feed: within
about 1.1 s it must be `NETWORK` if `roll_deg` / `pitch_deg` were posted to
`/bridge/float`, or `""` with the attitude fields Invalid. Restart the feed: after 10 s it
goes back to `RB-SERIAL`.

## 8. Order of work

1. Settings plumbing (Go + `settings-reference.md` with the loopback note), with defaults
   that keep today's behaviour. Tests.
2. `attitudesource.go`: `selectAttitudeSource` + manager + `AHRSSource` + alert. Tests.
3. INTERNAL write gate, `invalidateIMUOutputs` split, G-extremes helper. Tests.
4. RB-SERIAL reader and parser, and the loopback paragraph in
   `slave-nmea-display-format.md`. Tests.
5. NETWORK writer: roll, pitch, heading and turn rate first. Slip and G only after the fit
   in §4.
6. The §5 gates.
7. Requirements + `Covers:` tags; `make check`.
8. RB-01 settings page (AHRS tab): the only UI change.

Leave everything uncommitted. The owner reviews and commits.

## 9. Out of scope

- Blending or voting between sources, or comparing them to detect a wrong IMU. This
  change handles a source that **stops**, not one that is **wrong**. NETWORK cannot even
  detect a stop yet (§2).
- Freshness of bridge data, and the 1 Hz post rate: tracked in
  `../mag-can-bridge/docs/tech-debt/bridge-float-freshness.md`.
- The RB-02 yaw and turn rate: tracked in
  `../rb-esp/docs/tech-debt/rb02-rbatt-yaw-reference.md`.
- `ahrs_flags` / `ahrs_quality_pct`: the existing CAN technical-debt request.
- Any HMI page change, including a source label on the attitude plate.
- A udev rule for a stable RB-02 device name. On the test aircraft, `ttyACM0` and `ttyACM1` are
  already taken (NMEA out, FLARM in) and ACM numbers follow enumeration order. Propose the
  rule in `docs/hardware/` without installing it.
- Any change to mag-can-bridge or the RB-02 firmware.

## 10. Owner decisions, 2026-12-07

| # | Question | Decision |
|---|---|---|
| 1 | Return to a higher-priority source | Automatic, after 10 s continuously healthy |
| 2 | Reset G min/max on a change of source | No |
| 3 | `ahrs_quality_pct` / `ahrs_flags` as NETWORK health | Ignored here. There is already a CAN technical-debt request |
| 4 | RB-02 pitch sign | Checked on the bench: + up, − down. Bench line in §7 |
| 5 | Source label on the attitude plate | No UI changes |
| — | Frozen network data | Not handled today. Note opened in mag-can-bridge |
| — | EFIS `heading_deg` as backup heading | Used. The external device may have an independent compass. Since 2026-12-30 only while it agrees with the GPS track (#407, RB-HLR-ATT-580) |
| — | RB-02 yaw unreferenced | Heading Invalid from RB-SERIAL. Note opened in rb-esp, separate session. Since 2026-12-14 the heading is the RB-02 compass, `$RBATT` field 16, when the sentence carries one; the yaw is still never used |
| — | RB-02 port also an RB-01 output | Allowed: the RB-02 build ignores the loopback. Loopback only with an RB-09, documented |

## 11. Implementation notes, 2026-12-07

Deviations from the text above and points for the owner:

- **Going back up the list.** `selectAttitudeSource` returns the first source above the one in
  use that has been healthy 10 s, not the first healthy one: with [A, B, C], C in use, B held
  for 10 s and A for 3 s, it goes to B, not to A (which would break A's hold).
- **No source.** The `attitude-source` alert is cleared when no source is healthy, not raised
  with "attitude from none": the failed source's own alert (`imu-read`,
  `attitude-serial-feed`) speaks then. NETWORK cannot be seen to fail (§2), so losing it is
  silent. Both new alerts are typed as attitude alerts in `pushEventByIdent`.
- **Load-factor extremes with no source.** `invalidateAttitudeLocked()` on a change to none
  resets `AHRSGLoadMin/Max`, as the IMU give-up does today; they carry across changes
  between sources only (RB-HLR-ATT-460).
- **Start-up.** Until the manager picks a source (first tick after the first valid sample) the
  sensor loop writes nothing, and the loop's own `invalidateIMUOutputs()` still blanks the
  attitude while the source is none, so a level zero attitude is never published.
- **`AHRSMagHeading`.** The internal loop computed it from `mySituation.AHRSRoll/Pitch`; it
  now uses its own roll and pitch (same numbers), so it does not depend on the source. It is
  invalidated by `invalidateIMUOutputs()` even with a backup in use.
- **`makeAHRSGDL90Report()`** etc. are sent by the sensor loop when INTERNAL is the source or
  there is none (invalid reports, as before), and by the manager/reader for the backups.
- **Where the managers start.** `attitudeSourceManager()` and `attitudeSerialManager()` are
  started in `main()` after `initI2CSensors()`, because on a box without I2C that function
  returns before `sensorAttitudeSender()` starts.
- **RB-09 on NETWORK.** With slip and G Invalid, no `$RBATT` goes out (section 4).

## 12. The barometer on the same list, 2026-12-11

Owner, 2026-12-11, flying the test aircraft with the I2C BMP disconnected and the RB-02 as attitude
backup: the barometer uses the same priority as the AHRS. Built in `main/barosource.go`,
requirements RB-HLR-ALT-240 to -270, tests in `main/barosource_test.go`. Not flown.

| Source | Barometer | Healthy |
|---|---|---|
| `INTERNAL` | the I2C BMP (`tempAndPressureSender`) | a plausible altitude < 1 s ago |
| `NETWORK` | EFIS DD0A `press_alt_m`, `baro_vs_mps` from mag-can-bridge | both present and in range, `airdata_counter_ms` changed < 3 s ago |
| `RB-SERIAL` | RB-02 `$RBAIR` (field 1 static inHg, field 4 ft/min), same reader as `$RBATT` | a valid sentence < 2 s ago |

- The list is `AttitudeSourcePriority`; INTERNAL is added last when not listed.
- Selection is `selectAttitudeSource()` itself, on its own 10 Hz manager
  (`baroSourceManager`): same fail-over, same 10 s return hold.
- `BaroSourceType` 5 = NETWORK, 6 = RB-SERIAL. The HMI's stale limit
  (`servicesituation.js` `BARO_STALE_MS`) is 1 s and 2 s for them; the terrain alerts take
  their vertical speed as they do the BMP's.
- Alert `baro-source`, typed as a barometer alert, while a backup is in use.
- With no listed source healthy, OGN, `$PGRMZ` and the ADS-B estimate write as before.
- **No `AltitudeOffset`** on NETWORK or RB-SERIAL: it calibrates the unit's own sensor.
  The EFIS reads the aircraft static port; the RB-02 BMP280 sits in its case, as RB-01's.
- **Freshness.** The bridge now keeps a change time per float key
  (`bridgeFloatChanged`). The attitude NETWORK source (section 2) still does not use it;
  `ahrs_time_ms` could serve it the way `airdata_counter_ms` serves the barometer.
- **Loopback.** RB-01 sends its own `$RBAIR` on its NMEA outputs. Like `$RBATT`, an RB-09
  on the RB-SERIAL input would echo it back; the RB-02 does not.
- The AHRS itself (`baroRateCurrent`) still takes the vertical speed only from the
  internal BMP.

## 13. A source per function, 2026-12-19

Owner, 2026-12-19, for the RB-11 remote sensor (`../rb-remote-sensor`), which may have no roll and
pitch (no GNSS fix) or be a magnetometer only. Each function now has its own source, on the same
selection (1 s to leave, 10 s to return). Requirements RB-HLR-ATT-470 and -480. Not on hardware,
not flown.

| Function | Order | Fields |
|---|---|---|
| Horizon | `AttitudeSourcePriority` | `AHRSRoll`, `AHRSPitch`, `AHRSGyroHeading`, `AHRSLastAttitudeTime` |
| Load | the horizon's source, then the list; `NETWORK` has none | `AHRSGLoad`, `AHRSSlipSkid` |
| Turn rate | the horizon's source, then the list | `AHRSTurnRate` |
| Heading | internal magnetometer, then `RB-SERIAL` if listed | `AHRSMagHeading` |

- The sources are in `/status`: `Attitude_Active`, `Attitude_LoadSource`, `Attitude_TurnSource`,
  `Attitude_HeadingSource`.
- `RB-SERIAL` gives no `AHRSGyroHeading` any more: its compass is magnetic and that field is true.
  So `$RPYL`, GDL90 and X-Plane carry no heading while it is the horizon.
- `attitude-serial-tilt`: sentences arrive without roll and pitch for 3 s and nobody has an attitude.
- Decided against: an attitude computed here from the RB-11 accelerometer and gyro at 10 Hz. Send
  it the GPS over USB instead; it has a build for that.
- Open: a setting to put the remote magnetometer first, after a flight comparison; the 1 deg/s and
  3 s wings-level limits.

## 14. One source per serial device, 2026-12-23

Phase 1 of [sensor-quorum.md](sensor-quorum.md) (§2.3 there, requirements RB-HLR-QRM-010 and
-020). Not on hardware, not flown.

- Every serial input is its own source `SERIAL:<device>`: `AttitudeSerialInDevice`, each
  serial output with `InputProtocol` `1`, and the new `RemoteSensorDevices` list. `RB-SERIAL`
  stays, as the alias of one device (`AttitudeSerialInDevice`, else the first such serial
  output, else the first remote device), so an old `stratux.conf` reads as before. A second
  input is no longer merged into `RB-SERIAL`: list it as `SERIAL:<device>`.
- Each function takes the first source of the one list that is healthy **for it**: horizon,
  load and slip, turn rate (as §13), heading (internal first, then the serial sources in list
  order), barometer (§12), and now the airspeed (`$RBAIR` field 5; `INTERNAL` first when not
  listed). What each device offers is learnt from its data, kept 3 s, shown in `/status`
  `RemoteSensors`.
- `attitude-serial-feed` is per device and function; `attitude-source` and `baro-source`
  compare with the first source that can supply the function.
- The per-device records are in `main/remotesensor.go` under `remoteMu`, a leaf lock taken
  inside `muAttitude` or `muBaro`, never around them.
