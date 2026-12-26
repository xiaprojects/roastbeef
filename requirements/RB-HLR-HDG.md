# Software High-Level Requirements — Heading (`HDG`)

Function: offer three headings — the GPS track, the AHRS gyro heading and the magnetic
heading — let the pilot choose which one drives the heading plate, show the other two
beside it, turn the true ones magnetic, and say "---" when the chosen one has nothing to
say.

Recovered from `main/sensors.go` (`sensorAttitudeSender()`, the gyro and magnetic
headings), `github.com/xiaprojects/goflying/ahrs` (`SimpleState.RollPitchHeading()`) and
`web/RB-01/plates/js/SixPackInstruments.js` (`SixPackInstrumentHeading`, and the heading
box of `SixPackInstrumentAttitude`) under DO-178C §12.1.4, against the behaviour pinned by
`main/sensors_test.go` and `test/display/test_heading.py`. Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).
The magnetometer's *alignment* is in `RB-HLR-ATT.md` (RB-HLR-ATT-280…300); its heading is
here.

**Two displays.** The heading plate does what FHA-HDG-2 asks: it names its source, shows
"---" for a GPS track below 5 kt, hands GPS over to GYRO without a fix and says so. The
heading box on the attitude plate used to switch between the GPS track and the gyro heading
with no label. Since 2026-11-25, by the owner's decision, it is the GPS track and nothing
else, labelled TRK, "---" without a fix, and the track the daemon holds below 3 kt is shown
held (RB-HLR-HDG-070; RB-HLR-HDG-080 withdrawn). There is no longer a substitution to
annunciate, and the label says it is a track rather than a heading.

**What the FHA feared does not happen, for a reason it did not know.** FHA-HDG-2 worries
about a silent switch to an unslaved gyro heading that drifts after the GPS is lost. The
shipped Simple AHRS has no heading of its own: it aligns its yaw to the GPS track and
reports `Invalid` the moment it has no ground track at 5 kt or more
(RB-HLR-HDG-050). So the gyro source cannot drift; it goes blank. That holds for the
Simple engine only — the Kalman engine (not selectable, RB-HLR-ATT-360) uses the
magnetometer and was not examined.

**The source that can freeze is the magnetometer.** A magnetic heading whose sensor stops
delivering usable samples is held at its last value indefinitely, and on a unit with no
magnetometer it is published as 0 — a valid-looking north (RB-HLR-HDG-060).

Code references in **Source** name the function, not a line number, so the trace survives
a refactor.

---

## The heading plate

### RB-HLR-HDG-010 — The heading plate names its source

**The system shall turn the heading plate's card to the heading of the selected source and
display the name of that source, GPS, GYRO or MAG.**

- **Parent:** RB-SYS-HDG-010
- **Source:** `SixPackInstrumentHeading` (`Heading.sourceName`, `.gyroheading-source`)
- **Verification:** test
- **Derived:** no

The other two sources are drawn on the card as marks at their own values, so a
disagreement between them is visible whichever one drives the card.

### RB-HLR-HDG-020 — GPS gives way to the gyro without a fix, and says so

**The system shall change the heading plate's selected source from GPS to GYRO, and
display GYRO, when the GPS has no fix.**

- **Parent:** RB-SYS-HDG-010
- **Source:** `SixPackInstrumentHeading` `updateSituation`
- **Verification:** test
- **Derived:** no

The change is not undone when the fix returns: the plate stays on GYRO until the pilot
selects again. That is the conservative way round — a source never changes without a
reason — and it is written down so nobody "fixes" it.

### RB-HLR-HDG-030 — A source with nothing to say reads "---"

**The system shall display "---" in place of the heading on the heading plate, and hide
that source's mark, when the selected source has no valid heading, the GPS track counting
as invalid below 5 kt of ground speed.**

- **Parent:** RB-SYS-HDG-020, RB-SYS-HDG-030
- **Source:** `SixPackInstrumentHeading` `sourceHeadings()` (`TRACK_MIN_SPEED_KT`),
  `global.js` `globalAHRSValueIsValid()` (the 3276.7 sentinel)
- **Verification:** test
- **Derived:** no

The card holds where it was; the digits are what say it is not current.

### RB-HLR-HDG-040 — The card is magnetic, or says it is true

**The system shall present the GPS track and the gyro heading on the heading plate
corrected from true to magnetic by the magnetic variation, East positive, and shall label
the card TRUE when no variation is available.**

- **Parent:** RB-SYS-HDG-010
- **Source:** `SixPackInstrumentHeading` `updateVariation()`; `servicesituation.js`
  `situationVariation()`
- **Verification:** test
- **Derived:** no

## The heading sources

### RB-HLR-HDG-050 — The gyro heading exists only with a GPS track

**The system shall report the gyro heading as invalid while the AHRS has no GPS ground
track or the smoothed ground speed is below 5 kt.**

- **Parent:** RB-SYS-HDG-020
- **Source:** `goflying/ahrs` `SimpleState` (`staticMode`, `minGS`) and
  `RollPitchHeading()`; `main/sensors.go` `sensorAttitudeSender()`
- **Verification:** test
- **Derived:** no

"Ground track" is `isGPSGroundTrackValid()`: a fix under 3 s old, accurate to under 30 m.
The test flies 100 kt straight and through a 30° turn — the gyro heading equals the true
heading — then loses the fix and taxis at 3 kt, and both give `Invalid`.

### RB-HLR-HDG-060 — A magnetometer that has stopped gives no heading

**The system shall report the magnetic heading as invalid when the magnetometer has not
delivered a usable sample within the last 1 s.**

- **Parent:** RB-SYS-HDG-020
- **Source:** `main/sensors.go` `sensorAttitudeSender()` (the magnetic heading is written
  only when `m.MValid`)
- **Verification:** test
- **Derived:** no

**Open finding**, found by reading the code and not yet reproduced by a test. A sample that
fails, or that the magnetometer checks reject (RB-HLR-ATT-310, -312, -314), leaves
`AHRSMagHeading` at its previous value, and nothing ever ages it out: a magnetometer that
dies in flight leaves the MAG source frozen and drawn as valid. (A magnetometer that dies
by repeating its last sample is rejected after 2 s since 2026-12-09, RB-HLR-ATT-312;
before that it was taken as a live field.) On a unit whose IMU has no magnetometer the
magnetic heading is never written at all and is published as its zero value, 0: a MAG
mark at north, and a MAG primary reading 000. The heading is
set to `Invalid` only when the whole attitude is, which the Simple AHRS never reports
(`SimpleState.Valid()` is unconditionally true, `roadmap.md` progress log).

## The attitude plate's heading box

### RB-HLR-HDG-070 — The attitude plate's heading box is the GPS track, and says so

**The system shall show in the attitude plate's heading box the GPS true track only,
labelled TRK, and "---" in red while the GPS has no fix.**

- **Parent:** RB-SYS-HDG-010
- **Source:** `SixPackInstrumentAttitude` `updateFailures()`, `updateSituation`;
  `web/RB-01/plates/attitude.html` (`.attitude-heading`, `.attitude-heading-source`);
  owner decision of 2026-11-25
- **Verification:** test
- **Derived:** no

Until 2026-11-25 the box switched between the GPS track (with a fix) and the gyro heading
(without) and named neither — FHA-HDG-2 as written. One source and a label close it. The
heading tape and the turn-rate vector drawn on it go with the box: without a fix both are
hidden, where the turn rate used to stay on the gyro heading.

### RB-HLR-HDG-080 — The attitude plate does not show a GPS track as heading at low speed

**The system shall not present the GPS track as the heading on the attitude plate while
the ground speed is below 5 kt.**

- **Parent:** RB-SYS-HDG-030
- **Source:** `SixPackInstrumentAttitude` `updateSituation`
- **Verification:** test
- **Derived:** no
- **Status:** withdrawn

Withdrawn 2026-11-25 by the owner's decision: the attitude plate's box keeps the GPS track,
held by the daemon below 3 kt (RB-HLR-SIT-050), and since RB-HLR-HDG-070 labels it TRK it
presents a track, not a heading, so RB-SYS-HDG-030 does not apply to it. What the pilot
sees on the ground is the direction the aircraft last moved in — after a turn onto the
runway, the taxiway's — labelled as such. `fha.md` §4 records the trade.

## The magnetometer calibration

### RB-HLR-HDG-090 — No magnetic heading without a finished calibration

**The system shall report the magnetic heading of the internal magnetometer and its
body-frame field as invalid while there is no calibration, and while one is being
collected.**

- **Parent:** RB-SYS-HDG-020
- **Source:** `main/sensors.go` `magBodyField()`, `sensorAttitudeSender()`;
  `main/magcalibration.go` `calibrated()`; issue #254
- **Verification:** test
- **Derived:** no

Before 2026-12-25 an empty envelope still gave a heading, 180° off for a level, aligned
sensor. The heading of another source in `AttitudeSourcePriority` is not affected: it takes
over, as for a magnetometer that failed.

### RB-HLR-HDG-100 — A calibration is stored only when every axis was turned

**When the collection of a calibration ends, the system shall keep the previous stored
calibration and give the reason if the readings do not determine an ellipsoid along the three
axes of the sensor: a sensor that hardly moved, a flat turn, a single circle, a mean error over
4 % of the field, or half ranges more than a factor 2 apart. Otherwise it shall store the centre
and the half ranges of that ellipsoid. A new collection shall not contain readings of an earlier
one.**

- **Parent:** RB-SYS-HDG-020
- **Source:** `common/magcal.go` `MagCollector`; `main/magcalibration.go`
  `magCalibrationAction()`; `web/RB-01/addons/js/magnetometer.js`; issues #254, #261
- **Verification:** test
- **Derived:** no

All limits are ratios, because the drivers deliver µT, milligauss or counts. "Determine" is a limit
on the spread of the readings and on the dilution of precision of the fit, set from a simulation and
from recorded flights (`docs/tech-debt/magnetometer-setup.md`, section 7). Until #261 the smallest and
largest reading of each axis were stored, and a single banked circle was accepted, with a heading
up to 50° wrong. A calibration written as a
whole with `PUT /magnetometer`, from the flight fit, is not checked.

### RB-HLR-HDG-110 — The missing magnetic heading is crossed out

**The system shall draw a red X with the reason over the heading plate while MAG is the
selected source and has no valid heading.**

- **Parent:** RB-SYS-HDG-020
- **Source:** `SixPackInstrumentHeading` `magneticFailure()`; `web/RB-01/plates/heading.html`
  (`.gyro-fail`); owner request of 2026-12-25
- **Verification:** test
- **Derived:** no

Not for GPS and GYRO: neither has a value while the aircraft stands still, which is not a
failure; they read "---" (RB-HLR-HDG-030).

### RB-HLR-HDG-120 — The axes of the magnetometer are found from its headings

**On request, the system shall find the rotation from the magnetometer to the accelerometer
from the unit held still on magnetic north, east, south and west, or on at least two of them
next to each other; it shall store it only when the installer applies it, together with a
heading offset of zero.**

- **Parent:** RB-SYS-HDG-020
- **Source:** `common/magswing.go` `MagSwing()`; `main/magswing.go`; issue #256
- **Verification:** test
- **Derived:** no

Any of the 24 right-angle orientations, and any turn about the vertical on top. The heading
offset is zeroed because the turn it used to correct is in the rotation found.

### RB-HLR-HDG-130 — A doubtful axis discovery changes nothing

**The system shall refuse, with the reason and without changing the stored rotation, an axis
discovery in which the aircraft is not known to be on the ground, a point was not still or not
level, the gyro did not see a quarter turn to the right between two points, the readings are
15° or more from the points or the dip 10° or more from its mean, or no single right-handed
orientation gives them; and one during which the calibration or the cage changed.**

- **Parent:** RB-SYS-HDG-020
- **Source:** `common/magswing.go` `MagSwing()`; `main/magswing.go`; issue #256
- **Verification:** test
- **Derived:** no

"Known to be on the ground" is `notOnGround()`, as for the attitude trim (RB-HLR-ATT-570). The
limits are those of the RB-02 and RB-11 firmware. An error common to all points is not seen: it
becomes part of the rotation.

### RB-HLR-HDG-140 — The axis discovery is led by the display

**While an axis discovery is running, the magnetometer page shall name the point to take next,
show the reason of each refusal and the deviation of each point of the result, and show no
magnetic heading; it shall store the result only on a separate action of the installer.**

- **Parent:** RB-SYS-HDG-020
- **Source:** `web/RB-01/addons/js/magnetometer.js`; `web/RB-01/addons/magnetometer.html`; issue #258
- **Verification:** test
- **Derived:** no

The heading is hidden on that page only, because it still uses the old axes and nobody must point
the aircraft by it. The other pages keep their heading.

### RB-HLR-HDG-150 — Axes set by hand are a possible rotation

**When the rotation from the magnetometer to the accelerometer is set by hand, the system shall
take its three rows as one, and shall keep the stored rotation if they are not a right-handed
rotation.**

- **Parent:** RB-SYS-HDG-020
- **Source:** `main/magswing.go` `setMagAxisMapping()`; `main/managementinterface.go`
  `handleSettingsSetRequest()`; `web/RB-01/addons/js/settings.js`; issue #258
- **Verification:** test
- **Derived:** no

Three zero rows are the identity, as before. The settings page does not let such a set be saved
and says why: an axis used twice, or a mirror image.

### RB-HLR-HDG-160 — The local geomagnetic field is that of the World Magnetic Model

**Where no local field is set, the system shall take its strength and dip from the World
Magnetic Model at the GPS position and the date, without a network; without a valid position it
shall refuse the axis discovery and give no field to the fusion filter.**

- **Parent:** RB-SYS-HDG-020
- **Source:** `earthfield/earthfield.go`; `main/localfield.go` `localMagField()`; `main/magswing.go`
  `magSwingDip()`; `main/sensors.go` `magBodyField()`, `kalmanField.update()`; issue #298
- **Verification:** test
- **Derived:** no

"Set" is `MagField` and `MagDip`. The sign of the dip tells a mirrored magnetometer in the axis
discovery (RB-HLR-HDG-130). Until #298 a centred dipole gave both values: up to 93 % of strength
and 40° of dip wrong between 60°S and 70°N, and near the magnetic equator the wrong sign. The
strength scales the published body field only, nominal 50 µT without a position, and does not move
the heading. A clock outside 2025 to 2035 is taken as the nearest of these years. The coefficients
are valid to 2030 and are replaced then; the declination on the display has its own grids from the
same model.
