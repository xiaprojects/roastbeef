# Software High-Level Requirements — Attitude (`ATT`)

Function: read the IMU, remove its calibration, fuse the samples into an aircraft
attitude, and publish pitch, roll, slip/skid, turn rate and load factor to the RB-01
display and to the EFB interfaces — with every one of them marked invalid the moment it
stops being true.

Recovered from `main/sensors.go` (`sensorAttitudeSender()` and the cage), `main/gps.go`
(`makeAHRSGDL90Report()`, `isAHRSValid()`) and `github.com/xiaprojects/goflying/ahrs`
under DO-178C §12.1.4, against the behaviour pinned by `main/sensors_test.go`. Rules and
field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Magnetic **heading** is not here: its source is selected independently of the attitude
(GPS track, gyro heading or magnetic heading) and it has its own function code, `HDG`.
What is here is the magnetometer's *alignment*, because it hangs off the same cage as the
accelerometer and is part of the installation.

Code references in **Source** name the function, not a line number, so the trace survives
a refactor.

---

## Sampling and output rate

### RB-HLR-ATT-010 — Attitude update rate

**The system shall compute a new attitude from a new IMU sample at a rate of at least
20 Hz while the IMU is enabled and connected.**

- **Parent:** RB-SYS-ATT-020
- **Source:** `main/sensors.go` `sensorAttitudeSender()`, a 50 ms ticker; FHA-ATT-2
  (*attitude update ≥ 10 Hz, latency ≤ 200 ms*)
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-020 — One attitude message per sample on every enabled output

**The system shall transmit the attitude once per computed sample to each enabled
attitude output interface.**

- **Parent:** RB-SYS-ATT-020
- **Source:** `main/sensors.go` `sensorAttitudeSender()` calling `makeAHRSGDL90Report()`,
  `makeAHRSSimReport()` and `makeAHRSLevilReport()`
- **Verification:** test
- **Derived:** no

The rate is a currency requirement, not a bandwidth one: an EFB that stops receiving
attitude messages is how the loss of RB-HLR-ATT-240 reaches the client.

### RB-HLR-ATT-025 — Raw samples are recorded as the driver delivers them

**The system shall record the accelerometer and gyro sample of each IMU read as the
driver delivered it, before the calibration is applied, whether or not the resulting
attitude is valid.**

- **Parent:** none
- **Source:** `main/sensors.go` `sensorAttitudeSender()`, `AHRSAccX`/`AHRSGyroX` and
  siblings
- **Verification:** test
- **Derived:** yes

Derived: it exists so that a calibration can be refitted from a recorded flight, which no
safety requirement asks for. It earns its place in the attitude function because the
samples are kept precisely when the attitude is *not* valid, which is when the recording
is worth having.

### RB-HLR-ATT-030 — GPS-derived attitude only without an IMU

**The system shall derive the attitude from GPS track and speed changes only while the
IMU is not enabled or not connected, and no external attitude source (`NETWORK`,
`RB-SERIAL`) is listed in `AttitudeSourcePriority`.**

- **Parent:** none
- **Source:** `main/gps.go` `gpsAttitudeSender()`, whose inner loop runs only while
  `!IMU_Sensor_Enabled` and neither `NETWORK` nor `RB-SERIAL` is in the priority list
  (`attitudeSourceListed()`)
- **Verification:** analysis
- **Derived:** yes

Verified by analysis: `gpsAttitudeSender()` is a 10 Hz loop over package globals with no
seam a unit test can drive, and the guard is a single condition on its inner loop that
code review can check. The requirement is here because the substitution is invisible on
the interface — a GPS-derived pitch and roll are published in the same fields as the IMU's,
and only bit 1 of `AHRSStatus` (RB-HLR-ATT-340) says which one the display is drawing.

## The cage: calibration and mounting

### RB-HLR-ATT-040 — Gyro zero bias is removed

**The system shall subtract the stored per-axis gyro zero bias from every gyro sample
before the sample reaches the attitude computation.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `main/sensors.go` `sensorAttitudeSender()` via `SetCalibrations`; settings
  field `D`
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-050 — Accelerometer calibration is applied

**The system shall correct every accelerometer sample to `(raw − offset) / gain` per axis
before the sample reaches the attitude computation, and shall treat a stored gain of zero
as a gain of one.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `main/sensors.go` `accelCorrect()`, `accelGain()`
- **Verification:** test
- **Derived:** no

The zero-reads-as-one rule is what keeps a `stratux.conf` written before the gain setting
existed from multiplying every acceleration by infinity.

### RB-HLR-ATT-060 — Caging establishes the mounting orientation

**The system shall derive from the accelerometer reading taken at rest a sensor
orientation such that the computed attitude equals the attitude the aircraft was at when
the reading was taken, for any mounting of the sensor board.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/sensors.go` `makeOrientationQuaternion()`, `CageAHRSAt()`
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-070 — Caging at a commanded ground attitude

**The system shall accept the pitch and roll, in degrees, at which the aircraft stands
when it is caged, and shall treat that attitude rather than level as the reference.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/sensors.go` `CageAHRSAt()`, the `level <pitch> <roll>` request
- **Verification:** test
- **Derived:** no

A tailwheel aircraft stands nose-up in the hangar. Without this the horizon sits at the
ground attitude for the whole flight.

### RB-HLR-ATT-080 — The orientation is a unit quaternion for every mounting

**The orientation derived by caging shall be a quaternion of unit length for every
mounting of the sensor board, including one requiring a rotation of 180°.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/sensors.go` `makeOrientationQuaternion()`, which uses
  `common.RotationMatrixToQuaternion` rather than `ahrs.RotationMatrixToQuaternion`
- **Verification:** test
- **Derived:** no

Recovered from a defect, and the reason the test sweeps all 24 square mountings: the
goflying conversion divides by `sqrt(1+trace)/2`, which is zero for the half turn a flat
board with the default forward axis needs. It returned NaN, and a NaN attitude is drawn as
a blank or a frozen horizon, not as a failure.

### RB-HLR-ATT-090 — The gravity-axis zero offset is re-solved at each cage

**The system shall, when caging, re-solve the zero offset of the accelerometer axis
carrying gravity so that the corrected reading at rest has a magnitude of 1 g, holding the
gains and the other two offsets.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/sensors.go` `accelRestOffset()`
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-100 — A reading that cannot be 1 g at rest is refused

**The system shall not update the accelerometer offset from a reading whose other two
axes already account for 1 g or more, or that would require an offset of more than 0.3 g
on the gravity axis, and shall leave the stored calibration unchanged in both cases.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/sensors.go` `accelRestOffset()`, `restOffsetLimit`
- **Verification:** test
- **Derived:** no

Either condition means the aircraft is not at rest or the stored gains are wrong. Both
produce an offset that would tilt the horizon permanently, so refusing is the safe action
and the previous calibration stays in force.

### RB-HLR-ATT-110 — Calibration rests on an averaged window

**The system shall average the IMU over a window of 5 s, requiring at least half of the
samples the window can hold, before it updates any stored calibration from it.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `main/sensors.go` `calSample()`, `calWindow`
- **Verification:** analysis
- **Derived:** no

Verified by analysis: `calSample()` paces itself on the caller's 20 Hz ticker over a 5 s
wall-clock deadline, so a unit test of it costs five seconds of test time for one case.
The averaging matters — a single GY-85 gyro sample scatters by 2–2.5 °/s with the engine
running, which is more than the zero bias being measured.

### RB-HLR-ATT-120 — Implausible calibration samples are rejected

**The system shall reject an averaged calibration sample whose accelerometer magnitude
differs from 1 g by more than 0.20 g or whose gyro magnitude exceeds 15 °/s, and shall
make no more than four attempts.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/sensors.go` `sensorAttitudeSender()`, `calCLimit`, `calDLimit`,
  `calMaxTries`
- **Verification:** analysis
- **Derived:** no

Verified by analysis for the same reason as RB-HLR-ATT-110: the gates sit inside the
calibration branch of the attitude loop, which a test can only reach through a 5 s window
per attempt.

### RB-HLR-ATT-130 — The orientation step names a signed axis

**The system shall report, for the installer's orientation step, the accelerometer axis
reading the largest magnitude together with its sign, and shall report an error rather
than choose when two axes read the same magnitude.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/sensors.go` `getMinAccelDirection()`
- **Verification:** test
- **Derived:** no

## Attitude, load factor and turn rate

### RB-HLR-ATT-140 — Pitch and roll accuracy in coordinated flight

**The computed pitch and roll shall be within 1° of the aircraft's attitude in
coordinated flight up to 45° of bank, with a GPS ground track available.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `main/sensors_test.go` `TestAttitudeInCoordinatedTurns`; `goflying/ahrs`
  Simple AHRS
- **Verification:** test
- **Derived:** no

The qualifier is not decoration: without the GPS the same manoeuvre produces
RB-HLR-ATT-350, the known hazard at the end of this file.

### RB-HLR-ATT-150 — Load factor

**The computed load factor shall be within 0.01 g of the aircraft's load factor in
coordinated flight up to 45° of bank.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `main/sensors.go` `sensorAttitudeSender()` via `GLoad()`; FHA-G-1
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-160 — Slip/skid in coordinated flight

**The computed slip/skid angle shall be within 0.5° of zero in coordinated flight up to
45° of bank.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `main/sensors.go` `sensorAttitudeSender()` via `SlipSkid()`; FHA-TRN-1
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-170 — Turn rate

**The computed turn rate shall be within 0.1 °/s of the aircraft's rate of turn in
coordinated flight up to 45° of bank.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `main/sensors.go` `sensorAttitudeSender()` via `RateOfTurn()`; FHA-TRN-1
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-180 — Load factor extremes are retained

**The system shall retain the smallest and largest load factor computed since the last
reset.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `main/sensors.go` `sensorAttitudeSender()`, `AHRSGLoadMin`/`AHRSGLoadMax`
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-190 — Load factor extremes are resettable

**The system shall set both retained load factor extremes to the current load factor on
request or, while the load factor is not available, to the first one that is, and shall show
no extremes until then.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `main/sensors.go` `ResetAHRSGLoad()`; `main/attitudesource.go`
  `updateGLoadExtremesLocked()`; `main/managementinterface.go`; `web/RB-01/plates/js/SixPackInstruments.js`
- **Verification:** test
- **Derived:** no

## Validity, staleness and annunciation

### RB-HLR-ATT-200 — Attitude is not current 1 s after its last update

**The system shall mark the attitude not current on every output interface when the
attitude has not been updated for 1 s.**

- **Parent:** RB-SYS-ATT-020
- **Source:** `main/gps.go` `isAHRSValid()`; FHA-ATT-3
- **Verification:** test
- **Derived:** no

This is the attitude half of RB-SYS-SYS-020 and the mitigation the FHA credits for keeping
a frozen horizon at Major rather than Hazardous.

### RB-HLR-ATT-210 — No attitude without a position fix

**The system shall mark the attitude not current on every output interface while no valid
GPS fix is available.**

- **Parent:** RB-SYS-ATT-020
- **Source:** `main/gps.go` `isAHRSValid()`, which requires `isGPSValid()`
- **Verification:** test
- **Derived:** no

Recovered as written, and it is stronger than the sensor needs: the IMU does not depend on
the GPS to know which way is up, yet losing the fix blanks the attitude on every EFB
interface. The reason is in RB-HLR-ATT-350 — without a ground track the fused attitude
degrades silently — so this coupling is currently a mitigation, not a defect. It should be
revisited together with that hazard, because it also means a GPS outage removes the
attitude from the EFB at the moment the pilot has fewest references.

### RB-HLR-ATT-220 — An invalid field is encoded as invalid

**The system shall encode as the interface's unavailable value every attitude field whose
computed value is the invalid sentinel, independently of the other fields.**

- **Parent:** RB-SYS-ATT-060
- **Source:** `main/gps.go` `makeAHRSGDL90Report()`, `isAHRSInvalidValue()`; `main/slavenmeadisplay.go`
  `makeRBATTString()`, whose yaw field carries the sentinel itself and whose magnetometer
  and compass fields (13–16) go empty
- **Verification:** test
- **Derived:** no

Per field, not per message: the Simple AHRS returns a valid pitch and roll with an invalid
turn rate whenever it has no ground track, and an all-or-nothing rule would blank a good
horizon or publish a bad rate.

### RB-HLR-ATT-230 — Nothing is sent on an interface that cannot say "invalid"

**The system shall transmit no attitude on an output interface that has no encoding for an
unavailable value when any transmitted field holds the invalid sentinel.**

- **Parent:** RB-SYS-ATT-060
- **Source:** `main/gps.go` `makeAHRSSimReport()` (X-Plane `XATT`, UDP 49002); `main/slavenmeadisplay.go`
  `makeRBATTString()` (Slave NMEA Display `$RBATT`: roll, pitch, slip and load factor)
- **Verification:** test
- **Derived:** no

Silence is the only available annunciation on that interface. Sending the sentinel instead
would put 3276.7° of pitch on the wire, which a receiver draws as 36.7°.

### RB-HLR-ATT-240 — A failed sensor read does not update the attitude

**The system shall not update the attitude, nor its time of last update, from an IMU read
that returned an error.**

- **Parent:** RB-SYS-ATT-040
- **Source:** `main/sensors.go` `sensorAttitudeSender()`
- **Verification:** test
- **Derived:** no

Together with RB-HLR-ATT-200 this is what turns a silent sensor into an annunciated loss
within 1 s instead of a frozen horizon (FHA-ATT-3).

### RB-HLR-ATT-250 — A persistently failing IMU is disconnected

**The system shall declare the IMU disconnected and release it after 51 consecutive failed
reads.**

- **Parent:** RB-SYS-ATT-040
- **Source:** `main/sensors.go` `sensorAttitudeSender()`, `numRetries`
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-260 — A disconnected IMU is retried

**The system shall attempt to reconnect to the IMU every 4 s while the IMU is enabled and
not connected.**

- **Parent:** RB-SYS-ATT-040
- **Source:** `main/sensors.go` `pollSensors()`
- **Verification:** analysis
- **Derived:** no

Verified by analysis: `pollSensors()` is a bare 4 s ticker loop started from
`initI2CSensors()`, which needs a real I2C host. The reconnect path itself —
`initIMU()` — is driven by the sensor driver tests in `sensors/`.

### RB-HLR-ATT-270 — Turn rate is invalid without a ground track

**The system shall mark the turn rate invalid while no valid GPS ground track is
available.**

- **Parent:** RB-SYS-ATT-060
- **Source:** `goflying/ahrs` `SimpleState.RateOfTurn()` in static mode;
  `main/gps.go` `isGPSGroundTrackValid()`
- **Verification:** test
- **Derived:** no

The turn rate is the one quantity the AHRS does flag when the ground track goes away. The
pitch and roll beside it do not — RB-HLR-ATT-350.

## Magnetometer alignment

The heading computed from these samples belongs to `HDG`. What follows is the part of the
magnetometer that is installation and attitude: where the die points, and which samples
are fit to use at all.

### RB-HLR-ATT-280 — Magnetometer alignment is composed from the cage

**The system shall derive the magnetometer alignment as the sensor orientation of the
cage composed with the magnetometer die's own axis mapping.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/sensors.go` `makeMagOrientationQuaternion()`
- **Verification:** test
- **Derived:** no

Caging therefore realigns the compass as well as the horizon, and the persistent input is
the die mapping rather than the composed result.

### RB-HLR-ATT-290 — A non-rotation axis mapping falls back to identity

**The system shall use the identity mapping, and record the rejection, when the
configured magnetometer axis mapping is not a rotation.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/sensors.go` `makeMagOrientationQuaternion()`,
  `common.MagAxisMappingToQuaternion()`
- **Verification:** test
- **Derived:** no

A reflection — an odd number of sign flips — has no quaternion. Taking the identity keeps
the compass wrong in a visible, correctable way instead of producing a mirrored heading
that looks plausible.

### RB-HLR-ATT-300 — No alignment before the cage

**The system shall leave the magnetometer alignment unset until a sensor orientation
exists for it to hang off.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/sensors.go` `makeMagOrientationQuaternion()`
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-310 — A sample that is not a field is rejected

**The system shall discard, and shall not fuse into the attitude, a magnetometer sample
that the driver reports as failed, that holds a value that is not a finite number, or
whose three axes all read exactly zero.**

- **Parent:** RB-SYS-ATT-060
- **Source:** `main/maggate.go` `magGate.check()`; `main/sensors.go` `sensorAttitudeSender()`
- **Verification:** test
- **Derived:** no

An IMU without a magnetometer reports it as an error (`errNoIMUMagnetometer` in
`sensors/`, the BMI270 included since 2026-12-09); the all-zero check stays for one that
does not. Until 2026-12-09 this requirement discarded a sample with any axis under 5 µT.
That is a property of the heading, not of the sensor: in level flight an axis across the
horizontal field reads near zero, and with the field of northern Italy (47 µT, dip 59°)
the rule threw away 26 % of all headings for the drivers that report µT (2.6 % for the
GY-85, in mGauss). A dead axis is caught by RB-HLR-ATT-312 instead.

### RB-HLR-ATT-312 — A stuck axis or a frozen magnetometer is rejected

**The system shall discard magnetometer samples while one axis has kept exactly the same
value for 60 consecutive new samples (3 s at 20 Hz) while the sample as a whole changed,
and while the whole sample has repeated unchanged for 40 consecutive reads (2 s); it shall
take samples again from the first one in which the axis, or the sample, changes.**

- **Parent:** RB-SYS-ATT-060
- **Source:** `main/maggate.go` `magGate.check()` (`magStuckReads`, `magFrozenReads`)
- **Verification:** test
- **Derived:** no

A working axis always moves by at least one count from sample to sample. One that does
not is dead, disconnected or saturated, and a heading computed through it is meaningless.
A driver repeats its last sample while the chip has nothing new, at most twice in a row for
the slowest one (the BMX160, 12.5 Hz), so short repeats keep the verdict of the first
copy. A magnetometer that has stopped measuring but whose driver keeps answering
repeats forever, and is caught after 2 s.

### RB-HLR-ATT-314 — A spike in the field is rejected

**The system shall discard a magnetometer sample whose field magnitude is less than 0.5
or more than 1.5 times the running mean of the magnitudes it has accepted, the mean
being an exponential average with a 30 s time constant started from the first 20
samples. The magnitude shall be that of the field through the stored calibration while
one exists and none is being taken, else that of the raw sample, and the mean shall start
again when the system changes from one to the other, and after 200 consecutive samples
(10 s) outside the band.**

- **Parent:** RB-SYS-ATT-060
- **Source:** `main/maggate.go` `magGate.check()`, `magGateNorm()`
- **Verification:** test
- **Derived:** no

The Earth's field does not change strength in flight. A sample far from the recent
magnitude is a corrupted read: the 2026-11-28 flight logged magnetometer spikes from a
corrupted I²C bus (12:10 to 12:13) that nothing rejected. The calibrated magnitude is used where it
can be, because a hard-iron offset makes the raw magnitude swing with the attitude. A
spike does not move the mean. A field that stays at a new level for 10 s (a changed
installation, a new calibration) is a new reference, not a spike; mag-sensor-read is up by
then (RB-HLR-ALR-150), so the pilot has been told.

### RB-HLR-ATT-320 — Magnetometer conditioning for the fusion filter

**The system shall present the magnetometer to the fusion filter hard- and soft-iron
corrected, scaled to the local field magnitude, and expressed in the accelerometer's
frame.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `main/sensors.go` `kalmanMagnetometer()`, `kalmanField.update()`
- **Verification:** test
- **Derived:** no

The accelerometer's frame, not the aircraft's: it is the frame the sensor orientation
applies to, so the filter can treat the magnetometer exactly as it treats the gyro.

### RB-HLR-ATT-330 — No magnetometer without a calibration

**The system shall withhold the magnetometer from the fusion filter while the compass
calibration is incomplete, in progress, or taken before the cage.**

- **Parent:** RB-SYS-ATT-060
- **Source:** `main/sensors.go` `kalmanMagnetometer()`
- **Verification:** test
- **Derived:** no

## Status

### RB-HLR-ATT-340 — Sensor status is published

**The system shall publish, at least once per second, which of the GPS ground track, the
IMU and the pressure sensor are in use, and whether a calibration is in progress.**

- **Parent:** RB-SYS-ATT-040
- **Source:** `main/sensors.go` `updateAHRSStatus()`, `AHRSStatus` bits 0–4;
  `web/RB-01/plates/js/SixPackInstruments.js`, which draws bit 3 as "align" rather than
  "fail"
- **Verification:** analysis
- **Derived:** no

Verified by analysis: `updateAHRSStatus()` is a 250 ms ticker loop with no return and no
seam; the bit assignments are a straight read of it. The display half — that the pilot
sees the difference between "calibrating" and "failed" — belongs to the HMI suite and is
the natural companion to RB-HLR-TRF-340.

## Not yet verified

The requirements below are specified but have no passing test. They are counted in
`untraced.txt`; see the README for how that budget works.

### RB-HLR-ATT-350 — The attitude survives a loss of GPS, or says it has not

**The system shall either hold the computed pitch and roll within 1° of the aircraft's
attitude for 30 s after the GPS ground track becomes unavailable, or mark the pitch and
roll not current within 1 s of it becoming unavailable.**

- **Parent:** RB-SYS-ATT-020
- **Source:** FHA-ATT-2; `main/sensors_test.go` `TestAttitudeThroughAGPSOutage`
- **Verification:** test
- **Derived:** no

**Known hazard, measured and not mitigated.** The test exists, measures the error and
skips with the numbers rather than failing, so that `make check` stays green and
`go test -v` shows it; it will pass and the skip will come out when either branch of the
"or" holds.

What happens today: goflying's Simple AHRS takes the accelerometer for gravity, and in a
turn the accelerometer points down the aircraft's own z axis. The horizon therefore
levels itself while the aircraft is banked, and nothing in `/situation` says so — only the
turn rate goes invalid (RB-HLR-ATT-270). The ground track counts as lost 3 s after the
last fix, or immediately when the fix is worse than 30 m
(`isGPSGroundTrackValid()`); while a fix under 3 s old is still held the attitude does not
move at all, and when the hold runs out the filter integrates the gyro rate of that one
instant over the whole 3 s.

The mitigation in force is RB-HLR-ATT-210: losing the fix entirely blanks the attitude on
the EFB interfaces. It does **not** cover the inaccurate-fix case, where the attitude stays
"valid" and is wrong, and it does not cover the RB-01's own display.

### RB-HLR-ATT-360 — The attitude engine is the one that was selected

**The system shall compute the attitude with the fusion engine named by the `AHRSEngine`
setting.**

- **Parent:** none
- **Source:** `main/sensors.go` `newAHRS()`
- **Verification:** test
- **Derived:** yes

**Recovered with low confidence, and the code does not implement it.** The Kalman branch
of `newAHRS()` is commented out pending flight test, so every value of `AHRSEngine`
returns the Simple AHRS. Two consequences are visible in the loop that uses it, and both
are why this is written down rather than left as a dormant setting:

- with `AHRSEngine` set to `kalman`, the magnetometer is conditioned for a filter that is
  not running (RB-HLR-ATT-320) and handed to the Simple AHRS, which uses it differently;
- the recovery branch resets the engine only when the engine is not `kalman`, so selecting
  `kalman` also disables the restart that is supposed to recover a broken arithmetic state.

Raised as a problem report rather than written as if the behaviour existed, per §9.1 of
the requirements standard. The decision needed before anything is implemented is whether
`kalman` should be rejected by the settings interface until the branch is restored.

Note also that the second consequence is currently unreachable: `SimpleState.Valid()`
returns `true` unconditionally, so the loop's invalid branch — the one that writes the
sentinel into every attitude field — never runs with the shipped engine. Loss of attitude
is detected downstream instead, by RB-HLR-ATT-200 and RB-HLR-ATT-240.

### RB-HLR-ATT-370 — The fusion filter holds the attitude through aerobatic figures

**The fusion filter shall indicate the vertical within 7° through aileron rolls, a loop,
an Immelmann and 20 s of inverted flight without GPS, within 4° from 5 s after each, and
shall not indicate a valid attitude more than 10° in error.**

- **Parent:** none
- **Source:** `main/sensors.go` `kalmanConfig()`; goflying `ahrs.KalmanAHRS`
- **Verification:** test
- **Derived:** yes

Derived: the figures are the ones flown on the development aircraft, which RB-SYS-ATT-030's
envelope leaves out, and the numbers are what the filter achieves on simulated figures with
perfect sensors (5.2°, 3.3° and none) plus a margin, not what any standard asks for. To be
reviewed together with RB-SYS-ATT-030, and confirmed in flight against an independent
attitude reference before the Kalman branch of `newAHRS()` is restored (RB-HLR-ATT-360).
The vertical, not roll and pitch: those are undefined with the nose straight up.

### RB-HLR-ATT-380 — A lost IMU leaves no attitude standing

**While an IMU is enabled and no IMU is being read — before the first read and after the
IMU has been given up on — the system shall publish the roll, pitch, headings, slip, rate
of turn and load factor as not available, unless another source listed in
`AttitudeSourcePriority` is healthy (RB-HLR-ATT-390), and the body-frame magnetometer
vector as not valid, and shall not substitute an attitude estimated from the GPS track;
and it shall mark the body-frame magnetometer vector not valid after any failed IMU
read. Within 3 s of the IMU being switched off in the settings, the system shall mark that
vector not valid, and once blank the values the IMU supplied.**

- **Parent:** RB-SYS-ATT-040
- **Source:** `main/sensors.go` `invalidateIMUOutputs()`, `sensorAttitudeSender()`;
  `main/attitudesource.go` `attitudeSourceStep()`; `main/gps.go` `gpsAttitudeSender()`
- **Verification:** test
- **Derived:** no

Found on the 2026-11-28 flight: the I2C bus hung 12 minutes after take-off and the IMU was
given up on, but the attitude indicator kept a GPS-estimated attitude with no failure flag,
the magnetic heading and G stayed frozen for 17 minutes, the stats log kept reporting the
IMU as read "now", and `MagBody` stayed valid, so the EFIS fed by mag-can-bridge showed a
frozen heading as a working compass. The GPS estimate is still produced for an
installation with no IMU enabled, flagged by bit 5 of `AHRSStatus`.

The IMU switched off in the settings was not covered until 2026-12-29 (#286): `MagBody` stayed
valid with its last vector. "Once", because the GPS estimate may then write the attitude.

## Attitude source priority

The attitude can come from the internal IMU (`INTERNAL`), from the EFIS ADAHRS through
the CAN wrapper and `POST /bridge/float` (`NETWORK`), or from an RB-02 on a USB serial
port (`RB-SERIAL`), in the order of the setting `AttitudeSourcePriority`, default
`["INTERNAL"]`. Only the source in use writes `mySituation.AHRS*`; every consumer reads
them as before. Design and the owner's decisions of 2026-12-07:
[`../docs/tech-debt/attitude-source-priority.md`](../docs/tech-debt/attitude-source-priority.md).

### RB-HLR-ATT-390 — The attitude is the first healthy source of the list

**The system shall publish the attitude of the first source in `AttitudeSourcePriority`
that is healthy, and of no other; a source not in the list shall never be used; an empty,
missing or all-unknown list shall read as `INTERNAL` alone.**

- **Parent:** RB-SYS-ATT-040
- **Source:** `main/attitudesource.go` `selectAttitudeSource()`, `attitudeSourceStep()`,
  `normalizeAttitudePriority()`; `sensorAttitudeSender()` writes only while `INTERNAL` is
  the source
- **Verification:** test
- **Derived:** no

The backup sources exist because the internal IMU failed in flight on 2026-11-28
and 2026-12-06 (RB-HLR-ATT-380). Healthy means: `INTERNAL` the IMU enabled, connected, not
calibrating and its engine valid less than 1 s ago; `NETWORK` see RB-HLR-ATT-440;
`RB-SERIAL` a valid `$RBATT` less than 1 s ago.

### RB-HLR-ATT-400 — A failed source is left within one manager tick

**The system shall move the attitude to the next healthy source of the list within 100 ms
of the source in use ceasing to be healthy.**

- **Parent:** RB-SYS-ATT-040
- **Source:** `main/attitudesource.go` `attitudeSourceManager()`, a 10 Hz loop
- **Verification:** test
- **Derived:** no

100 ms is the tick of the manager. The source is declared unhealthy 1 s after its
last valid sample (RB-HLR-ATT-390), so the whole fail-over takes about 1.1 s; the attitude is
marked not current (RB-HLR-ATT-240) for that time, so the pilot is never shown a stale one.

### RB-HLR-ATT-410 — Return up the list needs 10 s of continuous health

**The system shall go back to a source higher in the list than the one in use only after
that source has been healthy, without a break, for 10 s.**

- **Parent:** none
- **Source:** `main/attitudesource.go` `selectAttitudeSource()`, `attitudeReturnHold`
- **Verification:** test
- **Derived:** yes

Derived (owner, 2026-12-07): a flapping IMU must not move the horizon several times a
second.

### RB-HLR-ATT-420 — No healthy source leaves no attitude standing

**While no listed source is healthy the system shall publish the roll, pitch, headings,
slip, rate of turn and load factor as not available, except what RB-HLR-ATT-470 and -480 give a source of its own.**

- **Parent:** RB-SYS-ATT-040
- **Source:** `main/attitudesource.go` `attitudeSourceStep()`, `invalidateAttitudeLocked()`
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-430 — `$RBATT` is parsed and range-checked

**The system shall accept an RB-SERIAL attitude only from a `$RBATT` sentence with a valid
checksum, at least 9 data fields, a number in each of roll, pitch, yaw and the three
accelerations, |roll| <= 180 deg, |pitch| <= 90 deg and each acceleration within 16 g, and
shall reject the whole sentence when any of those fails. Roll and pitch both empty are
accepted as a sample without an attitude (RB-HLR-ATT-470), one of them alone is not; with them the
yaw and the three accelerations may be empty too, all four, if fields 13–15 are present. Field 18, the turn rate, is
optional: missing, empty, not a number or beyond ±2048 deg/s, it is absent and the rest of
the sentence still counts. Fields 13–15, the magnetometer, and 16, the compass, are optional
the same way: the vector present only as three numbers within ±9 999 999 µT, not all 0, the
compass only as a number from 0 to 360 and not 0 with an all-0 vector. Fields after the 18th
are ignored.**

- **Parent:** none
- **Source:** `main/attitudesource.go` `parseRBATT()`, `handleAttitudeSerialLine()`
- **Verification:** test
- **Derived:** yes

Derived: the limits are the RB-09 ranges (rb-esp `RB09_RBATT_RANGE`). Roll and pitch are
taken with no change of sign (+ right wing down, + nose up, checked on the bench on
2026-12-07), the load factor from `ax` and the slip from `atan2(ay, ax)`. The heading is
RB-HLR-ATT-480's; the yaw, field 3, is never
used: it has no reference (`../rb-esp/docs/tech-debt/rb02-rbatt-yaw-reference.md`). RB-02
firmware before the compass port sends `0.00` in fields 13–16, which would read as north;
the all-0 rule keeps it out. The vector is parsed and not published. The turn rate is minus field 18
(the rate of the yaw, which grows turning left; `AHRSTurnRate` is + turning right), and not
available when field 18 is absent (older senders, 17 fields).

### RB-HLR-ATT-440 — NETWORK health is presence and range only

**The system shall count the `NETWORK` source healthy while `roll_deg` and `pitch_deg` are
both present in the bridge with |roll| <= 180 deg and |pitch| <= 90 deg, and shall publish
its roll, pitch, and its heading (RB-HLR-ATT-580) and turn rate when present and in range.**

- **Parent:** none
- **Source:** `main/attitudesource.go` `networkAttitudeNow()`, `writeNetworkAttitude()`
- **Verification:** test
- **Derived:** yes

**Known limitation, not an oversight.** There is no freshness check: mag-can-bridge posts
at 1 Hz, only the keys whose value changed plus a full resend every 60 s, and
`main/bridge.go` keeps no receive time, so a frozen EFIS or a dead bridge cannot be told
from a steady attitude, and the horizon on `NETWORK` moves about once a second. Tracked in
`../mag-can-bridge/docs/tech-debt/bridge-float-freshness.md`. `ahrs_flags` and
`ahrs_quality_pct` are not used. The slip and the load factor of `NETWORK` are published as
not available: the accelerations of the bridge did not fit RB's own on the recorded flights
(docs/tech-debt/attitude-source-priority.md section 4).

### RB-HLR-ATT-450 — The source in use is published and a backup is announced

**The system shall publish the source in use in `AHRSSource` (`INTERNAL`, `NETWORK`,
`RB-SERIAL` or empty), and shall raise the alert `attitude-source` while the source in use
is not the first of the list and not none, and clear it when the first is back or none is
left.**

- **Parent:** RB-SYS-ATT-040
- **Source:** `main/attitudesource.go` `attitudeSourceStep()`; `main/alerts.go`
  `pushEventByIdent()` types it as an attitude alert
- **Verification:** test
- **Derived:** no

### RB-HLR-ATT-460 — Load-factor extremes are kept across a change of source

**The system shall not reset the recorded load-factor minimum and maximum when the source
of the attitude changes.**

- **Parent:** none
- **Source:** `main/attitudesource.go` `updateGLoadExtremesLocked()`, shared by the three
  writers
- **Verification:** test
- **Derived:** yes

Derived (owner, 2026-12-07): the extremes are the aircraft's, not the source's. They are
still blanked with the rest of the attitude while no source is healthy (RB-HLR-ATT-420), as
they are when the IMU is given up on today.

### RB-HLR-ATT-470 — Load factor, slip and turn rate have a source of their own

**The system shall not count `RB-SERIAL` healthy as the source of the attitude while its last
`$RBATT` has roll and pitch empty; and shall take the load factor and slip, and the turn rate,
each from the source of the attitude if it supplies them and otherwise from the first other
source of `AttitudeSourcePriority` that does, under the rules of RB-HLR-ATT-400 and -410.**

- **Parent:** none
- **Source:** `main/attitudesource.go` `attitudeSourceStep()`, `applyRBATT()`
- **Verification:** test
- **Derived:** yes

Derived (owner, 2026-12-19): an RB-11 remote sensor omits roll and pitch without a GNSS fix,
because its horizon then shows level in a steady turn. What its accelerometer and gyro measure
is still good, and `NETWORK` has no load factor. The consequence, accepted: the horizon and the
load factor may come from different boxes, so `/status` names the source of each
(`Attitude_LoadSource`, `Attitude_TurnSource`) and the sensors page shows them.

### RB-HLR-ATT-480 — The remote magnetometer backs up the internal one

**The system shall take the magnetic heading from the internal magnetometer while that gave one
from a calibrated sample less than 1 s ago, and otherwise, with `RB-SERIAL` in
`AttitudeSourcePriority`, from the last `$RBATT` less than 1 s old: its magnetic vector
tilt-compensated with the roll and pitch in use; without a vector, its compass when it has roll
and pitch; with no source of the attitude, its compass only after its turn rate has been below
1 deg/s for 3 s. It shall return to the internal magnetometer under the rule of RB-HLR-ATT-410.**

- **Parent:** none
- **Source:** `main/attitudesource.go` `attitudeSourceStep()`, `serialHeadingLocked()`
- **Verification:** test
- **Derived:** yes

Derived (owner, 2026-12-19): backup only until a flight comparison, then a setting may put the
remote one first. The vector is compensated here because the sender's own compass is wrong in a
turn when it has no GNSS. 1 deg/s is about 5 deg of bank at 100 kt; the two limits are a first
choice, not yet checked in flight. The heading goes to `AHRSMagHeading`; before, the compass of
`RB-SERIAL` went to `AHRSGyroHeading`, which the displays take as true. An internal magnetometer
with no calibration is published as before while there is no remote one.

---

## Flight path marker (display)

The flight path marker (FPM) is a display cue built from the attitude, the GPS and the
heading: where the aircraft is going, against the horizon. It is here because it rides the
attitude plate's horizon and is gated on the attitude; its inputs come from `SIT` (track,
ground and vertical speed) and `HDG` (magnetic heading and variation). Added 2026-12-09 for
the competitor gap list (`docs/product/competitor-features.md`, rank 4).

### RB-HLR-ATT-500 — The flight path marker is the flight path angle and the drift on the horizon's scale

**The system shall draw the flight path marker on the attitude plate at the flight path
angle, the arctangent of the GPS vertical speed over the GPS ground speed, above the
horizon, and, while the heading and the magnetic variation are known, at the drift angle,
the GPS track less the true heading, right of the centre, on the scale the horizon moves in
for pitch, and shall turn it with the horizon in roll.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/SixPackInstruments.js` `fpmAngles()`,
  `updateFlightPathMarker()`; `attitude.html` `.attitude-fpm-frame`, `css/Attitude.css`
- **Verification:** test
- **Derived:** yes

Derived: a new cue, not in the FHA's instrument list. The true heading is `AHRSMagHeading`
plus the magnetic variation of `/settings/deviation.json`. Both angles are damped with a
1 s time constant. On this plate one degree of pitch is 1 % of the plate's height, and
the pitch ladder is drawn on the same scale (RB-HLR-ATT-550), so the marker, the aircraft
symbol and the ladder's numbers agree. GPS vertical speed rather than barometric: the two
speeds of the ratio then come from one receiver on one clock. Without the heading the
marker is drawn by RB-HLR-ATT-540.

### RB-HLR-ATT-510 — A marker that would leave the attitude area is held at its edge and greyed

**The system shall hold the flight path marker at 20° of drift either side of the centre
and at 25° above or below the aircraft symbol, and shall draw it grey instead of green while
it is held.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/SixPackInstruments.js` `FPM_LIMIT_DRIFT`,
  `FPM_LIMIT_VERTICAL`; `css/Attitude.css` `.attitude-fpm-limited`
- **Verification:** test
- **Derived:** yes

Derived: a held marker is no longer where the aircraft is going, and the grey says so.

### RB-HLR-ATT-520 — No flight path marker without its inputs

**The system shall not draw the flight path marker on the attitude plate while the GPS has
no fix, the attitude is failed, or the ground speed is below 30 kt; once removed for the
ground speed it shall not be drawn again below 35 kt.**

- **Parent:** RB-SYS-SYS-020
- **Source:** `web/RB-01/plates/js/SixPackInstruments.js` `fpmAngles()`,
  `fpmGroundSpeedGate()`, `updateFlightPathMarker()`
- **Verification:** test
- **Derived:** no

Below 30 kt the GPS angles are taxi noise (30/35 kt accepted by the owner, 2026-12-09). A
missing heading no longer removes the marker: see RB-HLR-ATT-540.

### RB-HLR-ATT-530 — The synthetic view draws the marker at the tip of the predicted path

**The system shall draw the flight path marker in the synthetic view at the end of the
aircraft's own predicted path, over the terrain, while the GPS has a fix and the ground
speed passes the gate of RB-HLR-ATT-520, unless `synthview.json` `flightPathMarker.enabled`
is false, and shall not draw the attitude plate's marker in its overlay.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/synthview.js` `buildFlightPathMarker()`,
  `updateFlightPathMarker()`; the overlay gate in `SixPackInstruments.js`
- **Verification:** test
- **Derived:** yes

Derived: in the scene the marker is a point on the path (projection.seconds ahead, 60 s by
default) rather than an angle, so it needs no heading and keeps the scene's height scale:
against a ridge it means the path meets the ridge. It is drawn without a depth test so the
terrain in front never hides it. The overlay is drawn on the camera's field of view, not at
1 % a degree, so the attitude plate's marker would be misplaced there.

### RB-HLR-ATT-540 — Without a heading the marker shows the flight path angle only, and says so

**The system shall draw the flight path marker on the attitude plate at the flight path
angle and centred across, without its wings and with a dashed ring, while the magnetic
heading is invalid or the magnetic variation is not known.**

- **Parent:** RB-SYS-SYS-020
- **Source:** `web/RB-01/plates/js/SixPackInstruments.js` `fpmAngles()` (`driftValid`),
  `updateFlightPathMarker()`; `css/Attitude.css` `.attitude-fpm-nodrift`
- **Verification:** test
- **Derived:** no

An invalid `AHRSMagHeading` is how the daemon says "heading not available" (owner decision
of 2026-11-24). The drift is then unknown, but the flight path angle is not. The owner
chose a vertical-only marker over none on 2026-12-09. The wings would put it at a lateral
position, so they go, and the dashed ring tells the pilot that the centring is not "no
drift". When the heading comes back, the drift starts again from the measured value; it is
not eased in from the centre.

### RB-HLR-ATT-550 — The pitch ladder is on the horizon's scale and rolls with it

**The system shall draw the attitude plate's pitch ladder with a rung every 5° of pitch,
numbered every 10°, on the scale the horizon moves in for pitch, turned with the horizon in
roll and moved at right angles to it, and only inside a circle round the aircraft symbol 28° of pitch in radius.**

- **Parent:** RB-SYS-ATT-030
- **Source:** `web/RB-01/plates/attitude.html` `.attitude-ladder-window`, `ticks.pitch` in
  `SixPackInstruments.js`; `css/Attitude.css`
- **Verification:** test
- **Derived:** no

Until 2026-12-09 the ladder was an image (`css/AttitudePitch.png`) drawn at about 0.73 % of
the plate's height a degree while the horizon moved 1 %, and it did not roll: read against
it the aircraft symbol showed about 1.4 times the pitch, so an attitude within RB-SYS-ATT-030
was indicated outside it. Found while building the flight path marker. The owner asked for
the fix on 2026-12-09. The window keeps the ladder inside the roll scale and off the tapes.
The six-pack ball shares the plate and the fix.

**Corrected 2026-12-30 (issue #387):** with pitch and bank together the ladder, the horizon and the flight path marker read pitch × cos(bank) at the
aircraft symbol, 7.1° for 10° at 45° of bank: they moved down the screen and not at right angles to the horizon
(`docs/certification/attitude-as396b.md`).

### RB-HLR-ATT-560 — The internal attitude can be trimmed in small steps

**The system shall, on request, turn the stored mounting orientation so that the internal
attitude reads the requested step more in pitch or in roll, for any mounting of the sensor
board, without a measurement, without limiting the total of the steps, and without the
displayed attitude leaving the interval between the old and the new value.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/ahrstrim.go` `trimmedQuaternion()`, `applyAHRSTrim()`;
  `main/sensors.go` `sensorAttitudeSender()`
- **Verification:** test
- **Derived:** no

Requested by the owner on 2026-12-24, with no limit because a tailwheel aircraft stands at
10° and more. One request moves an axis by at most 1°, so a mistyped value is refused. The
total since the last cage is kept in `AHRSTrim` and cleared by a cage or a new mounting. The
filter is not reset: it restarts level, which on such an aircraft would throw the horizon off
by 10° for every 0.1° step.

### RB-HLR-ATT-570 — The attitude is trimmed on the ground only

**The system shall refuse to trim the internal attitude while the ground speed is above 5 kt
or not a number, while the last known ground speed was above 5 kt and the GPS fix is lost,
or while an airspeed newer than 3 s is above 30 kt, and shall say why.**

- **Parent:** RB-SYS-ATT-050
- **Source:** `main/ahrstrim.go` `notOnGround()`
- **Verification:** test
- **Derived:** no

With no GPS fix since the start and no airspeed source nothing tells the ground from flight,
and the trim is accepted: that is the hangar.

### RB-HLR-ATT-580 — The heading of the EFIS is used only while it agrees with the GPS track

**The system shall publish the heading of `NETWORK` only after it has been within 30° of the GPS track for 10 s of level flight, and shall stop when it
is more than 45° from it for 5 s of level flight, or at once when the compass bridge says that it sends the EFIS no compass
(`mag_tx_valid` 0). Its roll, pitch and turn rate shall stay in use.**

- **Parent:** none
- **Source:** `main/efisheading.go` `efisHeadingTrust.step()`, `checkEFISHeading()`; issue #407
- **Verification:** test
- **Derived:** yes

Derived (maintainer, 2026-12-30). An EFIS without a working compass goes on sending a heading: on two recorded legs it was up to 174° and 102° off in
level flight. Level flight is a bank under 10° and more than 50 kt, with a current GPS track; the track is corrected with the magnetic
variation. In a turn, when slow, or without a GPS track there is no conclusion: the state stays and the times start again. A missing
`mag_tx_valid` says nothing: an EFIS with its own compass never sends it. 45° because drift is real: 35 kt across at 60 kt is 36°.

Known limits: an error under 45° is not found, nor one in a turn until the next level flight; if the bridge stops, its last `mag_tx_valid` stays
(RB-HLR-ATT-440). On the one recorded leg with a right heading `mag_tx_valid` was 0 for the whole flight: this rule would not have used it. Open point in
`docs/tech-debt/flight-20261212/03-network-heading-validity.md`.

### RB-HLR-ATT-590 — The GPS substitutes in `$RPYL` have its units

**When the attitude has no heading or no turn rate, the `$RPYL` sentence shall carry the GPS track or the GPS turn rate in their place, in tenths of a degree.**

- **Parent:** RB-SYS-ATT-070
- **Source:** `main/flarm-nmea.go` `makeAHRSLevilReport()`; #284; FHA-HDG-2
- **Verification:** test
- **Derived:** no

The sentence cannot say that the value is a track. An EFB draws it as the heading: they differ by the drift. Whether to send no heading instead is open (FHA-HDG-2).
