# Magnetometer setup: calibration, axis discovery, settings

Plan of 2026-12-25, issue #254. Step 1 is built with this document. The later steps are not
started, and each gets its own issue.

## 1. Why

The magnetic heading needs two things that belong to one installation:

| | What | Where it is stored | Wrong value gives |
|---|---|---|---|
| Calibration | centre and half range of each axis (the envelope) | `MagCalibration` | an error that changes with the heading and with bank |
| Axis mapping | how the magnetometer chip is turned against the accelerometer chip | `MagAxisMappingX/Y/Z` | a heading that is turned, mirrored or nearly constant |

Until now both could be wrong without a sign to the pilot:

1. **The calibration.** One flag, `Calibrating`, meant both "a calibration is running" and "AUTOCAL
   is on". With AUTOCAL on, the page offered STOP & STORE first, which stored the old values. An empty
   envelope still gave a heading, 180° off for a level, aligned sensor.
2. **The mapping.** The table in [sensors.md](../hardware/sensors.md#known-board-orientations) knows
   a few boards. A builder can fit any board, and a separate magnetometer in any position. The
   chip's datasheet does not say how the board or the kit is assembled. So **no table can be
   complete: RB-01 has to measure the axes**, as the RB-02 and RB-11 firmware does (`MAGSWING`).

## 2. Steps

| Step | Content | Depends on |
|---|---|---|
| **1** | The calibration as a state of the daemon; no heading without one; the red X | – (this change) |
| 2 | Axis discovery from four headings, in the daemon | 1 |
| 3 | The discovery page, and a Magnetometer panel in Settings > AHRS | 2 |
| 4 | Shipped defaults: identity mapping and no calibration in `stratux.json` | 1; ship with the new goflying drivers (goflying#13) or before |
| 5 | Manuals (`rb-manuals`) and [sensors.md](../hardware/sensors.md) | 1 to 4 |
| 6 | Optional: a calibration fitted to samples in place of min/max | 1 |

## 3. Step 1: the calibration state

`main/magcalibration.go`. The daemon owns the state; the page only asks and shows.

| State | `Calibrating` | `AutoCal` | Envelope | Heading |
|---|---|---|---|---|
| none | false | false | empty | none |
| collecting | true | false | starts empty, grows | none |
| stored | false | false | finished, frozen | yes |
| autocal | false | true | finished, grows | yes |

`POST /magnetometer/calibrate {"Action": …}`:

| Action | From | To | Stored in `stratux.conf` |
|---|---|---|---|
| `start` | any | collecting | no |
| `store` | collecting | stored, or refused with 409 | yes |
| `cancel` | collecting | the state before `start` | no |
| `autocal-on`, `autocal-off` | stored, autocal | autocal, stored | yes |

- **A restart during a collection** starts with the stored calibration, because `start` writes nothing.
- **Old settings:** `Calibrating` with an envelope is read as AUTOCAL on. Without an envelope it was the
  default of a new unit, and is read as no calibration.
- **`PUT /magnetometer` during a collection** (the offset of the CONFIG panel) stores the offset only.
- **What `store` refuses** (`sweepProblem`). The units of a driver are not known here (µT, mG or
  counts), so both limits are ratios:
  - the least-moved axis spans under 1/3 of the most-moved one. With a dip of 59°, a flat turn
    gives about 0 for Z, and banks of 30° about 0.3. Axes of unequal gain (up to 2 seen) pass;
  - the widest half range is under 1/10 of the distance of the centre from zero: the unit was
    not turned, and all axes hold noise.
- **One condition for a heading:** `magBodyField()` is valid. It needs a calibration, none in
  progress, and the alignment of the cage. The sensor loop and `POST /magnetometer` both use it. A heading
  source that is not valid is already replaced by a backup (`main/attitudesource.go`).
- **The low pass** on X, Y, Z starts from the first sample of a connection. It used to start from the
  stored values, which could stretch the envelope of a calibration started right after power-on.
- **AUTOCAL and the Kalman engine:** the engine still gets no magnetometer while the envelope moves,
  as before. The compass no longer freezes in that case.
- **The display:** the red X of the attitude plate, with the reason, on the heading plate when MAG is
  selected. Not for GPS and GYRO: they have no value whenever the aircraft stands still, which is no failure.

**Known limit.** Min/max needs the unit to be turned nearly upside down for a good Z. That is
possible on the bench, not with the unit in an aircraft on the ground. There, STOP & STORE will now refuse what it used to accept.
The way out today is a calibration from a recorded flight (`test/magnetometer_check -flightlog`),
written with `PUT` and `POST /magnetometer`, which this step does not restrict. Step 6 removes the limit.

## 4. Step 2: axis discovery

**Principle** (`RB02_Compass_Swing()` in rb-esp, used by RB-11 as `MAGSWING`). With a calibration, the
aircraft stands level on magnetic north, east, south and west. At each point the mean field is
taken. Every possible orientation of the chip turns the four samples into four headings. Only the
right one reads them a quarter turn apart, the right way round, with the same dip.

Port to Go in `common/magswing.go`, a pure function:

```go
type MagSwingPoint struct {
    Raw         [3]float64 // mean while held, driver's units
    Pitch, Roll float64    // deg, of the AHRS
    Yaw         float64    // integrated gyro, deg: only its change between points counts
    Taken       bool
}
type MagSwingResult struct {
    Rows      [3][3]float64 // MagAxisMappingX/Y/Z, skew included
    SkewDeg   float64
    DipDeg    float64
    Deviation [4]float64
    ErrDeg    float64
}
func MagSwing(cal MagCalibration, sensor [4]float64, points [4]MagSwingPoint, south bool) (MagSwingResult, MagSwingFault)
```

1. Calibrate and normalise the points (`CalibrateFromMag`).
2. For each of the 24 rotations by right angles: compose with `SensorQuaternion`, tilt-compensate, take the
   heading, subtract 0, 90, 180, 270°. The mean is the skew, the largest rest is the error.
3. Put the skew into the rotation and repeat (3 times), so the tilt uses the real axes. RB-01's rows may be any
   rotation, so the skew needs no setting of its own.
4. Accept when the error is under 15°, the dip is the same within 10°, its sign fits the hemisphere, and
   only one orientation passes (four a quarter turn apart with their skew are the same one).
5. Test the 24 mirrored orientations too, **only to name the fault**. A quaternion cannot
   hold a mirror image. It means a wrong sign in a driver, so nothing is stored.

| Fault | Meaning for the installer |
|---|---|
| few points | at least two next to each other are needed; four give the deviation |
| wrong order | the gyro saw a left turn, or not a quarter turn |
| not level, moving | the point is not taken |
| mismatch | no orientation fits: metal nearby, bad calibration, wrong headings |
| unclear | two orientations fit |
| mirrored | driver fault, please report |

The gyro check is needed: turning left by mistake makes the mirrored orientation read perfectly.
RB-01's `AHRSGyroHeading` needs a GPS track, so the loop integrates the calibrated vertical gyro
rate from point to point.

Daemon: `POST /magnetometer/swing {"Action": "start" | "mark" | "finish" | "cancel" | "apply"}` and `GET` for the
points and the result. On the ground only (`notOnGround()` of `ahrstrim.go`). `mark` averages 2 s and refuses a moving unit.
`finish` proposes; only `apply` stores the rows, rebuilds `MagSensorQuaternion` and sets `Offset` to 0.

Tests: all 24 orientations with skews of 0, ±20 and ±44°, tilts of a tailwheel (11°), noise and wrong hard iron;
left turn; each fault; a comparison with vectors made by the C code. Then the bench, with a board in
three known positions. **The C version has not passed its own hardware check yet (rb-remote-sensor, PLAN
4.6), so nothing here counts as proven before that.**

## 5. Step 3: pages

- **Magnetometer page:** DISCOVER AXES after a calibration: four points with MARK, the deviation of
  each, the result, APPLY. Reachable with the knob, inside the round panel.
- **Settings > AHRS, panel Magnetometer**, next to *Forward Axis*: the chip (`Mag_Chip`), the date of the
  calibration (`MagCalibrated`), the mapping (discovered, a known board, or by hand), `Offset`, and a link
  to the page. By hand: for each accelerometer axis one of ±X, ±Y, ±Z; an impossible set (twice the same axis, a
  mirror image) cannot be saved. Uses the existing `POST /setSettings`, which rebuilds the
  alignment at once. `MagAxisMappingSource` (`discovered`, `board:<name>`, `manual`) is a new setting, for display only.

## 6. Step 4: shipped defaults

`image_build_rb/root/home/pi/stratux.json` carries the old GY-91 mapping and the calibration of one unit. Every new
installation starts with a valid-looking, wrong compass. After step 1 the right default is simple:
identity mapping, no calibration. The unit then shows the red X until it is calibrated.

**Existing units with an MPU-9250 or ICM-20948** are the open risk of the new goflying drivers: their stored
calibration is finished, so step 1 accepts it although it is on another scale. Step 4 has to decide between the release
note agreed on #253 and storing the chip and driver scale with the calibration. The second also catches a
replaced sensor board. **Owner decision.**

## 7. Step 6: a calibration from samples

Collect up to 600 samples spread over directions, fit with `common.FitMagEllipsoid()` and accept with
`WellSwept()` (55 % of the fitted diameter) and a residual limit. It needs less movement than min/max
because the centre comes from the curvature, not from the extremes. RB-11 does it with two banked circles
(`MAGCAL,GROUND`). The actions and the page of step 1 stay as they are.

## 8. Certification

- Function HDG. New: RB-HLR-HDG-090, -100, -110 (step 1). Step 2 adds requirements for the discovery and for its refusals.
- `fha.md` has no row for a wrong magnetic heading shown as valid. FHA-HDG-2 covers a change of source without
  indication. To be assessed; steps 1 and 2 are the mitigations.
- Hardware checks per step: the bench RB-01, then the aircraft against a compass rose.
