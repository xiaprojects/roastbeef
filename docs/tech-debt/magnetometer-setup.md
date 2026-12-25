# Magnetometer setup: calibration, axis discovery, settings

Plan of 2026-12-25, issue #254. Step 1 is built with this document, step 2 with #256, step 3
with #258. The later steps are not started, and each gets its own issue.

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
| **1** | The calibration as a state of the daemon; no heading without one; the red X (built, #254) | – |
| **2** | Axis discovery from four headings, in the daemon (built, #256) | 1 |
| **3** | The discovery page, and a Magnetometer panel in Settings > AHRS (built, #258) | 2 |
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

**The maths**, `MagSwing()` in `common/magswing.go`, a pure function:

1. Calibrate and normalise the points (`CalibrateFromMag`).
2. For each of the 24 rotations by right angles: compose with `SensorQuaternion`, tilt-compensate, take the
   heading, subtract 0, 90, 180, 270°. The mean is the skew, the largest rest is the error.
3. Put the skew into the rotation and repeat until it stands still, so the tilt uses the real axes. The rows
   may be any rotation, so the skew needs no setting of its own.
4. Accept when the error is under 15°, the dip is the same within 10°, its sign fits the place, and
   only one orientation passes (four a quarter turn apart with their skew are the same one).
5. Test the 24 mirrored orientations too, **only to name the fault**. A quaternion cannot
   hold a mirror image. It means a wrong sign in a driver, so nothing is stored.

**The daemon**, `main/magswing.go`, `GET` and `POST /magnetometer/swing {"Action": …}`:

| Action | Does | Refused when |
|---|---|---|
| `start` | begins with north | no IMU, cage or finished calibration; AUTOCAL on; not on the ground (`notOnGround()`); position unknown |
| `mark` | averages 2 s and answers | the unit moved, is not level, or the gyro saw no quarter turn right since the last point |
| `finish` | proposes the mapping, from two points or more | nothing fits, two orientations fit, or only a mirror image |
| `apply` | stores the rows, rebuilds `MagSensorQuaternion`, sets `Offset` to 0 | no proposal; not on the ground |
| `cancel` | ends it, nothing stored | |

A refused `mark` can be repeated. A calibration, a cage, a trim or 1 s without samples ends the discovery.

Decisions:

- **The gyro is needed.** Turning left by mistake makes the mirrored orientation read perfectly.
  `AHRSGyroHeading` needs a GPS track, so the loop integrates the rate about the vertical. The gyro's
  zero is taken again at every point: at 0.8°/s off, a minute between two points would be 48°.
- **The tilt comes from gravity, not from the AHRS** (the plan said AHRS). In the test the AHRS is 2 to 3° off just
  after a turn, with that gyro and no GPS speed; at a dip of 60° this is about 5° of heading.
- **The position is needed** for the sign of the dip, which is what tells a mirrored chip. It comes from
  `MagDip`, or from any GPS fix since the start. Within 10° of dip of the magnetic equator the sign is not used.
- **The calibration is not touched.** The firmware also moves its horizontal centre to fit the points; here a wrong
  centre shows as deviation, or as a mismatch when it is large.
- **An error common to all points** (a compass rose turned, the unit held 3° off each time) cannot be told from
  the chip being turned, and goes into the mapping.

Tests: all 24 orientations with skews of 0, ±20 and ±44° on three board mountings, level and 11° nose up, both
hemispheres, two and four points; each fault; 27 vectors made by the C code (`common/testdata/magswing_vectors.c`); the
daemon's loop on a simulated turntable. **Not done: the bench, with a board in three known positions.
The C version has not passed its own hardware check either (rb-remote-sensor, PLAN 4.6), so nothing here
counts as proven before that.**

## 5. Step 3: pages

- **Magnetometer page:** DISCOVER AXES opens a view with four points and one MARK button, which names the
  next point. The page follows the state of the daemon twice a second (`GET /magnetometer/swing`): the degrees
  turned since the last point, a refusal, and a discovery started on another display or left before its end.
  - After the fourth point the page asks for `finish` itself; with two or three, FINISH does it. The
    result shows the deviation of each point. Only APPLY stores.
  - The heading is not shown meanwhile: it uses the old axes.
  - Reachable with the knob, inside the round panel.
- **Settings > AHRS, panel Magnetometer**, next to *Forward Axis*: the chip (`Mag_Chip`), the date of the
  calibration (`MagCalibrated`), `Offset`, the mapping in words with where it comes from (found by RB-01, set by
  hand, or never checked on this unit), and a link to the page. By hand: for each accelerometer axis one of ±X, ±Y, ±Z; an impossible set (twice the same axis, a
  mirror image) cannot be saved. Axes found at an angle read "as found", and saving something else leaves them alone.
- **The daemon:** `POST /setSettings` takes the three rows as one and refuses a set that is no rotation: the old
  rows stay. Before, each row was taken alone, and an impossible set was stored and then ignored.
  `MagAxisMappingSource` (`discovered`, `manual`, empty) is a new setting, for display only.
- **No list of known boards.** It was planned. The rows of a board depend on the driver, and
  those of the GY-91 change with the new goflying drivers (step 4), so a list would be wrong for
  one of the two. The table is not complete either (section 1), and the discovery needs none.

Not done: the bench, with the round panel and the knob in an aircraft being turned.

## 6. Step 4: shipped defaults

`image_build_rb/root/home/pi/stratux.json` carries the old GY-91 mapping and the calibration of one unit. Every new
installation starts with a valid-looking, wrong compass. After step 1 the right default is simple:
identity mapping, no calibration. The unit then shows the red X until it is calibrated.

**Existing units with an MPU-9250 or ICM-20948** need a new calibration with the new goflying drivers:
their stored one is on another scale, and step 1 accepts it because it is finished. **Owner decision,
2026-12-25:** no code for this. The owner has alerted the community, so the chip and the driver scale
are not stored with the calibration.

## 7. Step 6: a calibration from samples

Collect up to 600 samples spread over directions, fit with `common.FitMagEllipsoid()` and accept with
`WellSwept()` (55 % of the fitted diameter) and a residual limit. It needs less movement than min/max
because the centre comes from the curvature, not from the extremes. RB-11 does it with two banked circles
(`MAGCAL,GROUND`). The actions and the page of step 1 stay as they are.

## 8. Certification

- Function HDG. New: RB-HLR-HDG-090, -100, -110 (step 1), -120, -130 (step 2), -140, -150 (step 3).
- `fha.md` has no row for a wrong magnetic heading shown as valid. FHA-HDG-2 covers a change of source without
  indication. To be assessed; steps 1 and 2 are the mitigations.
- Hardware checks per step: the bench RB-01, then the aircraft against a compass rose.
