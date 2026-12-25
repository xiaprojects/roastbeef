# Software High-Level Requirements — Sensor quorum (`QRM`)

Function: take each serial sensor device (an RB-02, or an RB-11 remote sensor in any of its
variants) as a source of its own, find out from its data which functions it supplies, and,
in later phases, compare the sources of each function, annunciate a disagreement and stop
using the one that is wrong.

Plan and owner decisions: [`../docs/tech-debt/sensor-quorum.md`](../docs/tech-debt/sensor-quorum.md).
Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Phase 1 (2026-12-23, one source per device and its capabilities) and phase 4 (2026-12-24, the
comparison wired to the source selection) are here. The annunciations on the plates (phase 6)
are not built: a miscompare or an isolation is a silent alert, a line of the RB-01 sensors
addon and a row of the flight log. Not on hardware, not flown.

### RB-HLR-QRM-010 — Each serial device is a source of its own

**The system shall take each configured serial input (`AttitudeSerialInDevice`, a serial
output read as `$RBATT`, each `RemoteSensorDevices` entry) as a separate source named
`SERIAL:<device path>` in `AttitudeSourcePriority`, shall take the values of a function from
one source at a time, and shall read `RB-SERIAL` as the name of one device:
`AttitudeSerialInDevice`, else the first serial output read as `$RBATT`, else the first
`RemoteSensorDevices` entry.**

- **Parent:** none
- **Source:** `main/remotesensor.go` `serialSourceDevice()`, `aliasSerialDevice()`,
  `effectiveAttitudePriority()`, `handleSerialLine()`; `main/attitudesource.go`
  `normalizeAttitudePriority()`, `applyRBATT()`, `attitudeSourceStep()`; `main/barosource.go`
  `applyRBAIR()`
- **Verification:** test
- **Derived:** yes

Derived (owner, 2026-12-23, sensor-quorum.md section 8 decision 5): the plain device path,
no udev name; stable names are open point T3 there. Before, every serial input fed the one
`RB-SERIAL` source, so two nodes interleaved their values. A `stratux.conf` written before
names `RB-SERIAL` with one input and reads as before. `RB-SERIAL` and `SERIAL:<the same
device>` in one list are one source, kept at the first place.

### RB-HLR-QRM-020 — A device supplies a function only while it sends it

**The system shall count a serial device as offering a function (horizon, load factor and
slip, turn rate, magnetic heading, barometer, airspeed, outside air temperature) while it
sent valid data for it less than 3 s ago; shall take each function from the first source of
`AttitudeSourcePriority` that is healthy for it, skipping the others; and shall raise
`attitude-serial-feed` for a listed device that sent nothing for 3 s or stopped a function
it had sent, naming the device and the function.**

- **Parent:** none
- **Source:** `main/remotesensor.go` `remoteSensor.offers()`, `attitudeSerialFeedCheck()`,
  `firstOffering()`, `airspeedSourceStep()`; `main/attitudesource.go` `attitudeSourceStep()`;
  `main/barosource.go` `baroSourceStep()`
- **Verification:** test
- **Derived:** yes

Derived (sensor-quorum.md section 2.3): nothing to configure per variant. A
magnetometer-only node is a heading source, a barometer-only node a barometer source, and
neither raises an alert for the sentences it never sends. The horizon counts as stopped only
when the `$RBATT` stops; roll and pitch going empty is `attitude-serial-tilt`'s. The backup
alerts (`attitude-source`, `baro-source`) compare with the first source that can supply the
function, not the first of the list. A remote airspeed (`$RBAIR` field 5) is used only while
the pitot sensor gives none or the list puts `INTERNAL` below it; `INTERNAL` not listed is
first for the airspeed. The remote OAT (field 3) is recorded and shown, not published.

### RB-HLR-QRM-030 — Two sources that disagree are a miscompare

**For each of horizon, heading, pressure altitude and airspeed, the system shall declare a
miscompare when the valid sources differ by more than the function's threshold for
`Quorum_SetSec` without interruption and no majority agrees, shall clear it after
`Quorum_ClearSec` of agreement, shall raise a silent alert `<ATT|HDG|ALT|IAS> MISCOMP`, and
shall not change the source in use because of it.**

- **Parent:** none
- **Source:** `quorum/quorum.go` `StepFunction()`; `main/quorum.go` `quorumCollect()`,
  `quorumStep()`, `checkQuorumAlerts()`
- **Verification:** test
- **Derived:** yes

Derived (owner, sensor-quorum.md section 8 decision 2): with two sources nothing says which is
wrong. Only the sources the selection can choose from are compared, plus the EFIS airspeed. The
EFIS heading (`NETWORK`) is listed and logged but not compared: through mag-can-bridge it can be
RB-01's own magnetometer sent back, and the pair would outvote an independent third source.

### RB-HLR-QRM-040 — With three or more sources the wrong one is not used

**With three or more valid sources of a function, the system shall isolate a source that
differs by more than the threshold from every member of the agreeing majority for
`Quorum_SetSec`, shall treat it as not healthy in the source selection of that function only,
and shall raise a silent alert naming the source and the function.**

- **Parent:** none
- **Source:** `quorum/quorum.go` `StepFunction()`; `main/quorum.go` `quorumIsolated()`,
  `withoutIsolated()`; `main/attitudesource.go` `attitudeSourceStep()`,
  `setInternalHeadingLocked()`; `main/barosource.go` `baroSourceStep()`;
  `main/remotesensor.go` `airspeedSourceStep()`, `remoteAirspeedActive()`; `main/sensors.go`
- **Verification:** test
- **Derived:** yes

Derived (section 8 decision 1). The load factor and the turn rate are not voted. A source that
does not move while the others do is isolated as frozen by the same path.

### RB-HLR-QRM-050 — An isolated source returns only by agreeing

**The system shall end the isolation of a source only after it has agreed with the majority
for 10 s without interruption, and shall not use an isolated source for the function when no
other source is left.**

- **Parent:** none
- **Source:** `quorum/quorum.go` `StepFunction()`; `main/attitudesource.go`
  `attitudeSourceStep()`
- **Verification:** test
- **Derived:** yes

Derived: the last source standing is then the one shown to be wrong, and an invalid indication
is safer than a misleading one. The selection's own 10 s (RB-HLR-ATT-400) follows, so the
display goes back to a recovered source after about 20 s.

### RB-HLR-QRM-060 — Fewer than two sources is "no compare"

**With fewer than two valid sources of a function, the system shall report the state "no
compare" for it, not a miscompare and not an agreement.**

- **Parent:** none
- **Source:** `quorum/quorum.go` `StepFunction()`; `main/quorum.go` `quorumNetwork()`,
  `quorumSerialHeading()`
- **Verification:** test
- **Derived:** yes

Derived. Valid means recent (horizon 0.5 s, heading 1 s, barometer and airspeed 2 s, any EFIS
value 2 s by its frame counter) and settled for 30 s. A magnetometer without its own attitude
is held above 10 deg of bank, where it would repeat the error of the attitude that tilts it.

### RB-HLR-QRM-070 — The value shown is one source's

**The system shall show, for each function, the value of one source, never a combination.**

- **Parent:** none
- **Source:** `main/quorum.go` `quorumStep()`; `main/attitudesource.go` `attitudeSourceStep()`
- **Verification:** test
- **Derived:** yes

Derived. The installation offsets (`Quorum_Offsets`) are used in the comparison only.

### RB-HLR-QRM-080 — The comparator is tested at start

**The system shall test the comparator at start with an injected difference on each source of
each function, and shall report a failed test in `/status` and with a silent alert
`COMP FAIL`.**

- **Parent:** none
- **Source:** `quorum/selftest.go` `SelfTest()`; `main/quorum.go` `quorumSelfTest()`
- **Verification:** test
- **Derived:** yes

Derived. The test runs on a comparator of its own with the default thresholds, so it proves the
code, not the settings nor the sources.

### RB-HLR-QRM-090 — The flight log tells what the quorum saw

**While the flight log is on and a function has two or more sources, the system shall write
every second the function's state, the source in use, the isolated sources and the largest
difference since the previous row, and for each source its reading as received, its age and
whether it voted; and for every serial sensor device its good and bad sentences. With fewer
than two sources it shall write the function once a minute and at each change.**

- **Parent:** none
- **Source:** `main/quorum.go` `logQuorum()`; `main/datalog.go`
- **Verification:** test
- **Derived:** yes

Derived. Until now the log held only the published source, so no recording could show a third
source being right or wrong (`tools/quorum_replay/README.md`).

### RB-HLR-QRM-100 — Installation offsets are proposed from level flight, never set

**The system shall, on request, propose for each source the median difference of its logged
readings from a chosen reference source over at least 60 s of level flight, shall refuse a
difference whose central 80 % spreads over more than twice the comparison threshold, and shall
not change the stored offsets itself.**

- **Parent:** none
- **Source:** `main/quorumoffsets.go` `measureQuorumOffsets()`
- **Verification:** test
- **Derived:** yes

Derived. An offset is taken off before the comparison, so a wrong one hides a wrong source.
Reading them off a log by hand invites typing errors; setting them without the pilot would
absorb a real fault. A source that was wrong by a constant amount for the whole flight is still
proposed: the page says so.
