# Software High-Level Requirements — Sensor quorum (`QRM`)

Function: take each serial sensor device (an RB-02, or an RB-11 remote sensor in any of its
variants) as a source of its own, find out from its data which functions it supplies, and,
in later phases, compare the sources of each function, annunciate a disagreement and stop
using the one that is wrong.

Plan and owner decisions: [`../docs/tech-debt/sensor-quorum.md`](../docs/tech-debt/sensor-quorum.md).
Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Phase 1 of the plan (2026-12-23) is here: one source per device and its capabilities. The
comparison and the vote (RB-HLR-QRM-030 onwards in the plan, section 1.4) are not built and
not yet requirements. Not on hardware, not flown.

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
