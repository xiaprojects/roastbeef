# Software High-Level Requirements — Speed (`SPD`)

Function: read the pitot-static differential pressure, turn it into an indicated airspeed,
let the installer zero and scale it, drop it the moment the sensor stops being believable,
and on the display present whichever speed there is — airspeed or GPS ground speed — under
a label that says which.

Recovered from `main/airspeed.go` (`airspeedSender()`, `CalibrateAirspeed()`),
`main/managementinterface.go` (`handleCalibrateAirspeed()`, the `AirspeedScale` branch of
`handleSettingsSetRequest()`), `sensors/ms4525do.go`,
`web/RB-01/services/servicesituation.js` (`situationSpeed()`) and the speed gauge, the
attitude plate's speed tape and the top bar under DO-178C §12.1.4, against the behaviour
pinned by `main/airdata_test.go`, `common/equations_test.go`, `sensors/ms4525do_test.go` and
`test/display/test_speed_source.py`. Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

The function comes out well: of the first fifteen requirements fourteen are met and traced; the
pitot chain was rebuilt in October and November 2026 with FHA-SPD-4 in hand, and it
shows. The fifteenth, no colour arcs on a ground speed (RB-HLR-SPD-220), was withdrawn on
2026-12-29. The V-speeds (280 to 350) are of 2026-12-30.

What is not here, deliberately: a plausibility check of the airspeed against the ground
speed (FHA-SPD-4's "flag IAS vs GS disagreement > 30 kt outside a plausible wind"). It is
an FHA candidate, not a decision, and no behaviour in the code to recover it from. A
blocked pitot that decays slowly is therefore detected by nothing but the pilot.

Code references in **Source** name the function, not a line number, so the trace survives
a refactor.

---

## Indicated airspeed

### RB-HLR-SPD-010 — Airspeed from the dynamic pressure

**The system shall compute the indicated airspeed, in knots, from the filtered dynamic
pressure by the ISA compressible pitot equation, to within 0.5 % at a steady pressure.**

- **Parent:** RB-SYS-SPD-010
- **Source:** `common/equations.go` `CalcIndicatedAirspeed()`; `main/airspeed.go`
  `airspeedSender()`, a 500 ms ticker with a 0.3 s exponential average on the pressure
- **Verification:** test
- **Derived:** no

The equation is the inverse of `q = P0 ((1 + 0.2 M²)^3.5 − 1)`, read as `M × a0`. Below
100 kt it agrees with the incompressible `√(2q / ρ0)` to 0.2 %, which is what the sender
test checks against, so the expected value does not come from the code under test.

### RB-HLR-SPD-020 — The zero offset comes off, and the tube order does not matter

**The system shall subtract the stored zero offset from each differential pressure reading
and use the magnitude of the result.**

- **Parent:** RB-SYS-SPD-010
- **Source:** `main/airspeed.go` `airspeedSender()` (`math.Abs(raw − AirspeedZeroOffset)`)
- **Verification:** test
- **Derived:** no

The magnitude is what stops pitot and static lines connected the wrong way round from
reading zero in flight (FHA-SPD-4).

### RB-HLR-SPD-030 — No airspeed below the deadband

**The system shall report an indicated airspeed of 0 kt while the filtered dynamic
pressure is below 10 Pa.**

- **Parent:** none
- **Source:** `main/airspeed.go` (`airspeedDeadbandPa`)
- **Verification:** test
- **Derived:** yes

Derived: 10 Pa is about 8 kt, chosen to absorb the zero offset's drift and the sensor's
noise floor, which the square root inflates near zero. An airspeed of 0 is what the display
takes for "no airspeed", so below 8 kt the speed indication shows the ground speed
(RB-HLR-SPD-200). The scale of RB-HLR-SPD-040 never lifts a reading out of the deadband.

### RB-HLR-SPD-040 — The position error correction

**The system shall multiply the indicated airspeed above the deadband by the
`AirspeedScale` setting when it is between 0.5 and 1.5, and by 1 otherwise.**

- **Parent:** RB-SYS-SPD-010
- **Source:** `main/airspeed.go` `airspeedScale()`, `validAirspeedScale()`
- **Verification:** test
- **Derived:** no

The default is 1. A stored value outside the range can only come from a hand-edited
`stratux.conf`; RB-HLR-SPD-050 keeps the settings interface from writing one.

### RB-HLR-SPD-050 — A position error correction outside the range is refused

**The system shall refuse a `POST /setSettings` that sets `AirspeedScale` to a value
outside 0.5 to 1.5 or to a non-number, keeping the previous value, and shall save an
accepted value.**

- **Parent:** RB-SYS-SPD-010
- **Source:** `main/managementinterface.go` `handleSettingsSetRequest()`
- **Verification:** test
- **Derived:** no

## The sensor failing

### RB-HLR-SPD-060 — A failed read blanks the airspeed within 1 s

**The system shall keep the last indicated airspeed through two consecutive failed reads
and shall set the indicated airspeed and its measurement time to zero on the third, 1 s
after the first.**

- **Parent:** RB-SYS-SPD-040
- **Source:** `main/airspeed.go` (`airspeedHoldTicks`)
- **Verification:** test
- **Derived:** no

The hold rides out a single I²C error without the indication flickering to GS and back.
The 1 s is measured from the first read that failed; from the last good reading it is
1.5 s.

### RB-HLR-SPD-070 — A sensor that stops answering is dropped and alerted

**The system shall close the pitot sensor, return it to the sensor search and raise the
`airspeed-sensor-read` system error after 10 consecutive failed reads.**

- **Parent:** RB-SYS-SPD-040
- **Source:** `main/airspeed.go` (`airspeedDropTicks`); `pollAirspeedSensor()` clears the
  error on reconnect
- **Verification:** test
- **Derived:** no

That is 5 s after the first failure, 4 s after the airspeed was blanked. The alert this
raises is the airspeed-sensor alert (RB-HLR-ALR-150).

### RB-HLR-SPD-080 — Turning the sensor off blanks the airspeed

**The system shall close the pitot sensor and set the indicated airspeed and its
measurement time to zero within 1 s of the `MS4525DO_Enabled` setting being turned off.**

- **Parent:** RB-SYS-SPD-040
- **Source:** `main/airspeed.go` `airspeedSender()` (the loop condition and its exit)
- **Verification:** test
- **Derived:** no

### RB-HLR-SPD-090 — Stale or faulted sensor data is a failed read

**The system shall treat a pitot sensor reading as failed when the sensor reports a fault,
or when it has reported stale data for 20 consecutive polls.**

- **Parent:** RB-SYS-SPD-040
- **Source:** `sensors/ms4525do.go` (`ms4525doStaleLimit`, `errMS4525DOStale`,
  `errMS4525DOFault`)
- **Verification:** test
- **Derived:** no

20 polls at 20 Hz is 1 s. This is the "sensor hung on stale data" case of FHA-SPD-4: the
MS4525DO keeps answering with its last measurement and a status bit when its converter
stops, and without this rule the airspeed would freeze rather than blank.

## Zeroing

### RB-HLR-SPD-100 — Zeroing averages 2 s of readings

**The system shall, on a zeroing request, store the mean of the next 4 differential
pressure readings as the zero offset, save it to the settings, and report an indicated
airspeed of 0 kt until the mean is stored.**

- **Parent:** RB-SYS-SPD-010
- **Source:** `main/airspeed.go` `airspeedSender()` (the calibration branch,
  `airspeedCalSamples`)
- **Verification:** test
- **Derived:** no

### RB-HLR-SPD-110 — Zeroing is refused while moving

**The system shall refuse a zeroing request with HTTP 409 when no pitot sensor is
connected, or while the GPS ground track is valid and the ground speed is above 5 kt.**

- **Parent:** RB-SYS-SPD-010
- **Source:** `main/managementinterface.go` `handleCalibrateAirspeed()`; FHA-SPD-4 (*zero
  offset only settable stationary*)
- **Verification:** test
- **Derived:** no

With no valid ground track — no fix, a fix 3 s old, or one worse than 30 m — the request is
accepted, because the equipment cannot tell. That is the installer zeroing in a hangar, and
it is also a pilot zeroing in flight after losing the GPS. FHA-SPD-4 asks for "only
settable stationary"; whether "not known to be moving" is close enough is for the review.

## Presentation

### RB-HLR-SPD-200 — The speed source is resolved once for every indication

**The system shall present as the speed the indicated airspeed when it is a finite number
above 0 kt, and the GPS ground speed otherwise, and shall give every speed indication the
same source.**

- **Parent:** RB-SYS-SPD-020
- **Source:** `web/RB-01/services/servicesituation.js` `situationSpeed()` (`SpeedKt`,
  `SpeedSource`)
- **Verification:** test
- **Derived:** no

The substitution is automatic in both directions and is what makes RB-HLR-SPD-060 an
annunciation rather than a blank: the indication relabels itself GS.

### RB-HLR-SPD-210 — Every speed indication says which speed it is

**The system shall label the speed gauge, the attitude plate's speed tape and the top bar's
speed slot IAS or GS according to the speed source, with the value in the pilot's unit.**

- **Parent:** RB-SYS-SPD-020
- **Source:** `web/RB-01/plates/speed.html`, `attitude.html` (`.attitude-speed-source`),
  `plates/js/bottom.js`; `aircraft.json` `units`
- **Verification:** test
- **Derived:** no

### RB-HLR-SPD-220 — No airspeed arcs on a ground speed

**The system shall draw the speed gauge's coloured airspeed arcs only while the speed
source is the indicated airspeed.**

- **Parent:** RB-SYS-SPD-030
- **Source:** FHA-SPD-2; `SixPackInstruments.js` (the gauge's `arcs`, coloured from
  `aircraft.json` whatever the source)
- **Verification:** test
- **Derived:** no
- **Status:** withdrawn

Withdrawn 2026-12-29 with its parent, by the function owner's decision (issue #324): the arcs stay on a ground speed, and the label (RB-HLR-SPD-210)
says that it is one. `test_speed_source.py` `check_gauge_arcs` now checks that. `fha.md` §5 item 2 records the risk that remains.

### RB-HLR-SPD-230 — A ground speed without a fix is marked failed

**The system shall mark the speed gauge and the attitude plate's speed tape failed while
the speed source is the ground speed and the GPS has no fix, and shall not mark an
indicated airspeed failed for the lack of a fix.**

- **Parent:** RB-SYS-SPD-050
- **Source:** `web/RB-01/plates/speed.html`, `attitude.html` (`gpsNoFix`)
- **Verification:** test
- **Derived:** no

"No fix" is `GPSFixQuality` 0 as the daemon publishes it, so this inherits the GPS currency
limit (RB-HLR-SIT-070, 3 s) and its open finding (RB-HLR-SIT-080). The top bar's slot
has no failure marking; not specified, for the review.

### RB-HLR-SPD-270 — The speed gauge needle matches the dial scale and stops at its ends

**The system shall position the speed gauge needle at the angle corresponding to the
displayed speed on the dial's configured range and sweep, held at the start angle below
the minimum speed and at the end angle at or above the maximum speed, while keeping the
real speed in the numeric readout.**

- **Parent:** none
- **Source:** FHA-SPD-3, FHA-SPD-4; `web/RB-01/plates/js/SixPackInstruments.js`
  `SixPackInstrumentSpeed()`
- **Verification:** test
- **Derived:** yes

Derived: the gauge dial is configured per aircraft with a speed range and an angular sweep.
Until #276 the needle multiplied by speed-per-degree instead of dividing, which was hidden
on the shipped 50–400 over 350° dial (ratio 1) but pointed at the wrong mark on any other
ratio, and had no upper stop past the maximum speed. The upper stop is taken at the end of
the scale (`maxSpeed` at `endSpeedDegree`), because the last printed tick number can be
lower than `maxSpeed`.

## Speed trend

### RB-HLR-SPD-240 — The speed trend vector points at the speed six seconds ahead

**The system shall draw on the attitude plate's speed tape a bar from the pointer line to
the speed predicted six seconds ahead at the present rate of change of the displayed speed,
on the tape's own scale, shall not draw it for a predicted change under 2 units of the
pilot's speed unit, and shall stop it at 30cqmin with an arrowhead.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/SixPackInstruments.js` `createRateFilter()`,
  `trendVector()`, `updateSpeedTrend()`; `attitude.html` `.attitude-speed-trend`
- **Verification:** test
- **Derived:** yes

Derived: a new cue (competitor gap list, rank 6). The rate is taken from the displayed
speed smoothed with a 1 s time constant and its derivative smoothed again over 1.5 s, so a
GPS speed that steps once a second does not spike it. A change of speed source (IAS to GS
or back) starts the rate again: the step between the two is not an acceleration.

### RB-HLR-SPD-250 — No speed trend on a failed ground speed

**The system shall not draw the speed trend vector while the speed source is the ground
speed and the GPS has no fix.**

- **Parent:** RB-SYS-SPD-050
- **Source:** `web/RB-01/plates/js/SixPackInstruments.js` `updateSpeedTrend()`
- **Verification:** test
- **Derived:** no

The same condition marks the speed box failed (RB-HLR-SPD-230).

### RB-HLR-SPD-260 — Speed trend on the synthetic view

**The system shall draw beside the synthetic view's ground speed readout a bar from the
readout's middle of the length RB-HLR-SPD-240 gives for the ground speed's predicted change
in six seconds, with the same blanking and the same 30cqmin limit and arrowhead, and shall
not draw it while the GPS has no fix.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/synthview.js` `updateTrendVectors()`; `synthview.html`
  `.SynthView-trend`
- **Verification:** test
- **Derived:** yes

Derived: the cue of RB-HLR-SPD-240 on the synthetic view, which has no speed tape. The rate
is that of the ground speed the readout shows, as the synthetic view shows no airspeed. It
keeps the tape's 0.6cqmin per unit so that a trend is as long on both pages.

## V-speeds

The function owner's requirements (issue #324), built 2026-12-30. The arithmetic is in `web/RB-01/js/vspeeds.js`; how it works and what the pilot sees is in
[`../docs/v-speeds.md`](../docs/v-speeds.md). Tests: `test/display/test_vspeeds.py`, and `vspeeds_check.js` without a browser.

### RB-HLR-SPD-280 — V-speeds are data of the aircraft

**The system shall keep a list of V-speeds in `aircraft.json`, each with a name of 1 to 4 characters, a speed in knots IAS and a switch to show it, and shall
draw nothing for an empty or missing list.**

- **Parent:** none
- **Source:** `vspeeds.js` `vSpeedList()`; `web/settings/aircraft.json`; `addons/js/settings.js` `normalizeAircraft()`; issue #324
- **Verification:** test
- **Derived:** yes

Derived. `Vg` has no speed of its own: it is `bestGlide.speedKt`, and it is not drawn when that is missing. The delivered list is empty, because a pilot could take
example speeds for the limits of the aircraft.

### RB-HLR-SPD-290 — The V-speeds on the speed gauge

**The system shall draw on the speed gauge the letters of each shown V-speed, with a tick within 1 degree of where the needle points at that speed, in any display unit.**

- **Parent:** none
- **Source:** `vspeeds.js` `vSpeedDial()`; `plates/speed.html`; issue #324
- **Verification:** test
- **Derived:** yes

Derived. A speed outside the dial has no tick. Letters with no room beside their tick stand further in with a line to it; equal speeds share one label. They never
cover the speed.

### RB-HLR-SPD-300 — The V-speeds on the speed tapes

**The system shall draw on the attitude plate's speed tape and on the G5 viewer's speed tape the letters of each shown V-speed, level with the pointer, within 1
unit of the display, when the speed is that V-speed.**

- **Parent:** none
- **Source:** `vspeeds.js` `vSpeedTape()`, `vSpeedCell()`; `SixPackInstruments.js` `colourSpeedTape()`; `G5Viewer.js` `drawSpeedTape()`; issue #324
- **Verification:** test
- **Derived:** yes

Derived. The attitude tape has one colour in each step of 10 units. The last arc, never exceed, is the exception: it starts at its threshold, so red never starts
above Vne.

### RB-HLR-SPD-310 — The V-speeds beside the synthetic view's speed

**The system shall draw beside the synthetic view's speed a moving scale with the arc colours and the letters, 30cqmin up and down, when at least one V-speed is
shown and the GPS has a fix.**

- **Parent:** none
- **Source:** `plates/js/synthview.js` `updateSpeedScale()`; `synthview.html` `.SynthView-speed-scale`; issue #324
- **Verification:** test
- **Derived:** yes

Derived. 50 units up and down, at the scale of the trend vector (RB-HLR-SPD-260).

### RB-HLR-SPD-320 — The synthetic view's speed is labelled GS

**The system shall label the synthetic view's speed `GS`, with its unit.**

- **Parent:** RB-SYS-SPD-020
- **Source:** `plates/js/synthview.js` `pilotGPSGroundSpeedUnit`; issue #324
- **Verification:** test
- **Derived:** no

That speed is always the GPS ground speed, also with an airspeed board.

### RB-HLR-SPD-330 — The arcs from the V-speeds

**The system shall fill the arcs of the speed gauge from the V-speeds when the pilot asks for it, with degrees and thresholds of the same speeds, and store them
only on Save.**

- **Parent:** none
- **Source:** `vspeeds.js` `vSpeedArcs()`; `addons/js/settings.js` `fillArcs()`; issue #324
- **Verification:** test
- **Derived:** yes

Derived. White from Vs0 to Vs, green to Vno, yellow to Vne, a red mark at Vne, and a thin white arc from Vs to Vfe over the green; without Vs0 or Vfe no white.
It replaces the arcs that are there, after a question. The arcs do not follow a later change of a speed, the unit or the dial.

### RB-HLR-SPD-340 — Wrong V-speeds are refused, with the reason

**The system shall refuse to fill the arcs, with the reason, when Vs, Vno or Vne is missing, and refuse to save V-speeds that are out of range, duplicated, without
a name or in a wrong order, with the reason.**

- **Parent:** none
- **Source:** `vspeeds.js` `vSpeedProblem()`, `vSpeedArcs()`; `addons/js/settings.js` `validateAircraft()`; issue #324
- **Verification:** test
- **Derived:** yes

Derived. The order: Vs0 < Vs < Vno < Vne; Vs < Vfe < Vne; Vs < Va < Vne; Vs < Vx <= Vy < Vne, only for speeds that are there. Of Vr, Vmc, Vyse, Vg and free
names only the range is checked.

### RB-HLR-SPD-350 — An unusable V-speed is left out

**The system shall leave out a V-speed that is not a finite number from 20 to 400 kt, without affecting the others or the speed itself.**

- **Parent:** none
- **Source:** `vspeeds.js` `vSpeedKt()`; issue #324
- **Verification:** test
- **Derived:** yes

Derived: the file can also be written by hand.
