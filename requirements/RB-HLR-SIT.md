# Software High-Level Requirements — Situation (`SIT`)

Function: parse the GPS receiver's NMEA sentences into the ownship position, altitude,
ground speed, track, accuracy and fix validity; derive the GPS vertical speed; age the fix
out; and raise an alert when it is lost. Every other function reads the result: the
attitude takes the track and speed, the speed indication falls back to the ground speed,
the heading to the track, the vertical speed indication to the GPS rate, and the traffic
function places targets against the position.

Recovered from `main/gps.go` (`processNMEALine()`, `isGPSValid()`,
`isGPSGroundTrackValid()`, `calculateNACp()`), `main/gpsvspeed.go`, `main/gpsfixalert.go`
and `main/lastposition.go` under DO-178C §12.1.4, against the behaviour pinned by
`main/gps_test.go`, `main/gpsvspeed_test.go`, `main/gpsfixalert_test.go` and
`main/lastposition_test.go`. Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Scope: the sentences an RB-01 receiver sends — GGA, RMC and GST — through the generic NMEA
path. The u-blox UBX binary protocol, the receiver configuration and baud detection, and
the OGN, FLARM and `$PGRMZ` sentences that arrive on the same port are not specified here.

**The currency limit is 3 s, and RB-SYS-SYS-020 says 1 s.** A fix is current for 3 s from
the GGA that reported it (RB-HLR-SIT-070). That is three missed sentences at 1 Hz, which a
1 Hz receiver needs; at the RB-01's 10 Hz it is thirty. RB-SYS-SIT-020 is written, as
RB-SYS-TRF-020 is, against "the currency limit defined for it", so there is no
contradiction in the tree, but the number is the one to challenge: it is also the window in
which the AHRS holds its attitude through a GPS outage (`RB-HLR-ATT.md`), and it is three
times the end-to-end figure the whole safety case rests on.

**And a receiver that says it has no fix is not believed** (RB-HLR-SIT-080). An RMC with
status V and a GGA with quality 0 are dropped as malformed rather than taken at their word,
so the last fix stays current for the rest of its 3 s.

Code references in **Source** name the function, not a line number, so the trace survives
a refactor.

---

## Parsing

### RB-HLR-SIT-010 — Position, fix quality and fix time from GGA

**The system shall take from each valid GGA sentence the latitude and longitude in degrees,
the fix quality and the UTC time of the fix, with the time's decimal seconds optional, and
shall stamp the fix with the time it was received.**

- **Parent:** RB-SYS-SIT-010
- **Source:** `main/gps.go` `processNMEALine()` (GGA branch); NMEA 0183
- **Verification:** test
- **Derived:** no

The position is kept to float32 resolution: 0.4 m of latitude, 1.7 m of longitude past
128°.

### RB-HLR-SIT-020 — Altitudes from GGA

**The system shall take from each valid GGA sentence the altitude above mean sea level and
the geoid separation, converted from metres to feet, and shall set the height above the
ellipsoid to their sum.**

- **Parent:** RB-SYS-SIT-010
- **Source:** `main/gps.go` `processNMEALine()` (GGA branch)
- **Verification:** test
- **Derived:** no

### RB-HLR-SIT-030 — Ground speed and track from RMC

**The system shall take from each valid RMC sentence the ground speed in knots and the true
track in degrees, and shall stamp the ground track with the time it was received.**

- **Parent:** RB-SYS-SIT-010
- **Source:** `main/gps.go` `processNMEALine()` (RMC branch)
- **Verification:** test
- **Derived:** no

The stamp is what the AHRS reads as "a new GPS velocity sample"; RB-HLR-SIT-110 is why
there must be one per fix.

### RB-HLR-SIT-040 — South and west are negative

**The system shall give southern latitudes and western longitudes as negative degrees, and
shall read a longitude with three degree digits, identically from GGA and RMC.**

- **Parent:** RB-SYS-SIT-010
- **Source:** `main/gps.go` `processNMEALine()`
- **Verification:** test
- **Derived:** no

Every recorded flight is north and east, so only this test exercises the other three
quadrants.

### RB-HLR-SIT-050 — The track is held below 3 kt

**The system shall update the true track from an RMC sentence only when its ground speed is
above 3 kt, keeping the previous track otherwise, and shall take the ground speed from every
valid RMC sentence.**

- **Parent:** none
- **Source:** `main/gps.go` `processNMEALine()` (RMC branch)
- **Verification:** test
- **Derived:** yes

Derived: a stationary receiver's track wanders through all 360°, and some receivers send
none. The hold has a cost the heading function inherits — on the ground the "track" is the
direction the aircraft last moved in (RB-HLR-HDG-080).

### RB-HLR-SIT-060 — A malformed sentence changes nothing

**The system shall leave the position, fix time, fix quality, ground speed and track
unchanged on a sentence that fails its checksum, lacks its leading `$`, has too few fields,
or carries a non-numeric value in a numeric field.**

- **Parent:** RB-SYS-SIT-030
- **Source:** `main/gps.go` `processNMEALine()`, `validateNMEAChecksum()`
- **Verification:** test
- **Derived:** no

### RB-HLR-SIT-210 — A GPS sentence changes only GPS values

**The system shall not change a value of the barometer, the attitude, the airspeed, the
magnetometer or the air-quality sensor when it takes a position, speed, accuracy or satellite
sentence of the GPS.**

- **Parent:** RB-SYS-SIT-030
- **Source:** `main/gps.go` `copyGPSSentenceFields()`; issue #295
- **Verification:** test
- **Derived:** no

Until 2026-12-29 each sentence wrote the whole situation back, with the values the other sensors
had when the parser started. Normally that cost one sample; a value written only once, such as an
attitude marked not available, stayed lost.

## Currency

### RB-HLR-SIT-070 — A fix is current for 3 s

**The system shall treat the GPS as valid only while the last fix is under 3 s old, and
when it is not shall publish a fix quality of 0, no satellites, an accuracy of 999 999 m,
a GPS vertical speed of 0 and a NACp of 0.**

- **Parent:** RB-SYS-SIT-020
- **Source:** `main/gps.go` `isGPSValid()`
- **Verification:** test
- **Derived:** no

The position, ground speed and track keep their last values; it is the fix quality of 0
that the plates read as "no fix" (RB-HLR-SPD-230, RB-HLR-HDG-020). See the preamble for
the number.

### RB-HLR-SIT-080 — A receiver that reports no fix is believed at once

**The system shall treat the GPS as invalid from the first RMC sentence with status V, or
GGA sentence with fix quality 0, that the receiver sends.**

- **Parent:** RB-SYS-SIT-020
- **Source:** `main/gps.go` `processNMEALine()`; NMEA 0183 (RMC status, GGA quality);
  FHA-SPD-3
- **Verification:** test
- **Derived:** no

**Open finding.** Both sentences are dropped as if malformed, so the last fix stays valid
until RB-HLR-SIT-070's 3 s run out: 3 s of the last ground speed, track and position
presented as current after the receiver has said they are not.
`TestNMEAExplicitNoFixEndsValidity` measures it and skips.

### RB-HLR-SIT-140 — A restored position is not a fix

**The system shall restore the last known position at start-up without marking it a fix,
and shall not overwrite a position or a fix already present.**

- **Parent:** RB-SYS-SIT-020
- **Source:** `main/lastposition.go` `restoreLastPosition()`, `applyLastPosition()`
- **Verification:** test
- **Derived:** no

The restored position exists so that the map and the terrain can draw something before
the first fix; it must never be mistaken for one by the functions that check validity.

## Accuracy

### RB-HLR-SIT-090 — NACp is never better than the accuracy

**The system shall report as NACp the DO-260B category of the horizontal 95 % accuracy —
11 under 3 m, 10 under 10 m, 9 under 30 m, 8 under 92.6 m, 7 under 185.2 m, 6 under
555.6 m — and 0, unknown, for any worse accuracy.**

- **Parent:** RB-SYS-SIT-040
- **Source:** `main/gps.go` `calculateNACp()`
- **Verification:** test
- **Derived:** no

Categories 5 to 1 are not used: an accuracy past 0.3 NM reports "unknown", which is a worse
category than the truth, never a better one.

### RB-HLR-SIT-100 — Accuracy from GST

**The system shall take the horizontal accuracy from a valid GST sentence as twice the root
sum square of the latitude and longitude standard deviations, and the vertical accuracy as
twice the altitude standard deviation.**

- **Parent:** RB-SYS-SIT-040
- **Source:** `main/gps.go` `processNMEALine()` (GST branch)
- **Verification:** test
- **Derived:** no

2 DRMS is a 95–98 % radius, the confidence NACp is defined at.

### RB-HLR-SIT-150 — Dilution of precision from GSA

**The system shall report the PDOP and HDOP of each GSA sentence with a 2D or 3D fix,
whether or not a recent GST gives the accuracy, and shall keep the last value when a field
is empty.**

- **Parent:** none
- **Source:** `main/gps.go` `processNMEALine()` (GSA branch)
- **Verification:** test
- **Derived:** yes

Derived, for display: the GNSS page of the web UI shows them to judge the satellite
geometry, which matters with the RB-01's receiver, which has no Galileo. They feed nothing else:
the accuracy still comes from GST, or from the HDOP when GST is missing (RB-HLR-SIT-100).
Ported from the VirusPilot/stratux fork (rush0815, 2026-06-11).

### RB-HLR-SIT-160 — 2D or 3D fix from GSA

**The system shall report the solution type of each GSA sentence with a 2D or 3D fix, 2
for 2D and 3 for 3D, and 0 until a GSA has reported one.**

- **Parent:** none
- **Source:** `main/gps.go` `processNMEALine()` (GSA branch)
- **Verification:** test
- **Derived:** yes

Derived, for display: GGA reports quality 1 for a 2D fix as for a 3D one, so only GSA tells
them apart. The home page's GPS tile stays red until a 3D fix (GGA quality 1 or 2, and no
GSA saying 2D). A GSA with no solution leaves the last value; GGA quality 0 then says the
fix is gone.

## Derived quantities

### RB-HLR-SIT-110 — VTG is not used

**The system shall not change the ground speed, the track or the ground track time on a VTG
sentence.**

- **Parent:** none
- **Source:** `main/gps.go` `processNMEALine()`; flight of 2026-11-20
- **Verification:** test
- **Derived:** yes

Derived, from a flight finding: VTG carries no time stamp, so it cannot be tied to a fix,
and a second ground-track stamp per fix reached the AHRS as a sample with no change of
velocity. The Simple engine then showed 0.75 of the bank and 0.63 of the turn rate in
steady turns. RMC alone gives the velocity.

### RB-HLR-SIT-120 — GPS vertical speed

**The system shall compute the GPS vertical speed, in ft/s, as the least-squares slope of
the GGA altitude over the last 2 s of fix time, shall report 0 until the fixes span 0.5 s
and for an altitude step faster than 200 ft/s, shall start over when the fix time steps
back or jumps forward by more than 3 s, and shall ignore a repeated fix time.**

- **Parent:** none
- **Source:** `main/gpsvspeed.go`
- **Verification:** test
- **Derived:** yes

Derived: no sentence the RB-01 parses carries a vertical velocity, so the equipment makes
one. Fix time, not arrival time, so serial jitter does not show up as climb, and 23:59:59
to 00:00:00 is the next fix, not a step back. It drives the vertical speed indication on a
unit with no barometer (RB-HLR-ALT-200) and the AHRS's vertical velocity in that case.

### RB-HLR-SIT-130 — Loss of the fix raises one alert, and closes it

**The system shall raise one danger alert when the GPS has been invalid for 3 s after
having had a fix since power-on, close it when the fix returns, and raise a new one for
each later loss.**

- **Parent:** RB-SYS-SIT-050
- **Source:** `main/gpsfixalert.go` (`GPS_FIX_LOST_DELAY`), checked once per second from
  `updateStatus()`
- **Verification:** test
- **Derived:** no

The 3 s are counted from the GPS turning invalid, which is itself 3 s after the last fix:
6 s from the last fix to the alert. Before the first fix there is no alert — a unit
powered up in a hangar is not failing.

## Backup receiver

The GNSS of the `RB-SERIAL` device, for example an RB-11 with a receiver. Off by default. Design:
[`../docs/tech-debt/gnss-backup-rb-serial.md`](../docs/tech-debt/gnss-backup-rb-serial.md).

**The change is not announced** (owner, 2026-12-28): no alert, the source is a status field.
With the backup in use the AHRS and the RB-11's own attitude are corrected by the same
receiver, so if it is wrong they may agree, and the sensor quorum cannot see it.

### RB-HLR-SIT-170 — When the backup receiver is used

**While `GPS_Backup_RBSerial` and `GPS_Enabled` are on, the system shall take the position
from the `RB-SERIAL` device, whichever product it is, when the own GPS has no fix, if its RMC
(status A), GGA (quality above 0) and GSA (mode 3, naming at least one satellite) are each
younger than 3 s; until the own GPS has had its first fix, not before
`GPS_Backup_StartDelaySec` (0 to 600, default 10) seconds after start. Otherwise it shall not use the GNSS sentences of a remote sensor.**

- **Parent:** RB-SYS-SIT-050
- **Source:** `main/gpsbackup.go` `selectGPSBackup()`, `gnssHealth`; issue #316
- **Verification:** test
- **Derived:** no

The own GPS has no fix when it is not connected, when its last RMC or GGA says so, or when its
last position is 3 s old. The device is not asked what it is (owner, 2026-12-28), and a
`SIM-BENCH` node, whose position is simulated, is accepted too. The satellites are asked for
because of loops on the wire: RB-01 sends a constant `$GPGSA` with mode 3 and no satellite, and
its own RMC, GGA and GSA coming back would otherwise hold its last position for ever.

### RB-HLR-SIT-180 — Return to the own GPS

**The system shall return to the own GPS when it has had a fix for 10 s without a break, or at
once when it has a fix and the backup is no longer ready.**

- **Parent:** RB-SYS-SIT-050
- **Source:** `main/gpsbackup.go` `selectGPSBackup()`
- **Verification:** test
- **Derived:** no

10 s, as for the attitude sources: a receiver at the limit of its signal must not move the
position between two receivers every second.

### RB-HLR-SIT-190 — One receiver at a time

**The system shall apply the RMC, GGA, GSA, GST and GSV sentences of one receiver at a time,
shall take no other sentence from the backup, shall go on reading the other sentences of the
own GPS port, shall name the receiver with each position, and shall discard at each change what
was computed over several fixes.**

- **Parent:** none
- **Source:** `main/gpsbackup.go` `ownGPSSentence()`, `processBackupNMEA()`, `resetGPSDerived()`
- **Verification:** test
- **Derived:** yes

Derived: two receivers a few metres apart, applied in turn, read as a turn and a climb.

### RB-HLR-SIT-200 — The backup does not disturb the own GPS or the clock

**While the backup is on, the system shall not open as its own GPS a port it reads as a remote
sensor. The backup shall set the system clock only if the own GPS has given no time since start
and its firmware image is not a `BENCH` one.**

- **Parent:** none
- **Source:** `main/gpsbackup.go` `gpsPortIsRemote()`, `gpsMaySetClock()`
- **Verification:** test
- **Derived:** yes

Derived: two readers on one port take each other's bytes (measured 2026-12-28: about 40 % of
the `$RB` sentences lost), and an RB-11 has the same name, `/dev/serialin`, as a serial GPS. The
time of a `BENCH` image may be simulated.

## The situation the displays get

`main/situationcopy.go`: `/getSituation` and the `/situation` WebSocket. The groups are the
attitude, the GPS sentence values, the satellite counts, the GPS turn rate with the sample rate,
the barometer and the magnetometer. The airspeed and the air quality are not covered: nothing
protects them yet.

### RB-HLR-SIT-220 — One message, one sample of each group

**The system shall send in each situation message, for each group, values that were written
together, under the same names and types as they are kept.**

- **Parent:** none
- **Source:** `main/situationcopy.go` `situationCopy()`; FHA-ATT-2; issue #313
- **Verification:** test
- **Derived:** yes

Derived: the pitch of one sample with the roll of the next is an attitude the aircraft never had.

### RB-HLR-SIT-230 — Sending does not hold up a sensor

**The system shall hold no lock of the situation while a message is encoded or sent, shall
hold no two of them to make it, and shall wait at most 3 ms for each.**

- **Parent:** none
- **Source:** `main/situationcopy.go` `lockWithin()`, `situationMessage()`; issue #313
- **Verification:** test
- **Derived:** yes

Derived: a client that does not read, or a GPS parser that waits for a queue or a serial port,
would otherwise stop the attitude on every display.

### RB-HLR-SIT-240 — A group that cannot be read becomes not valid

**While a group cannot be read, the system shall send its last values, and shall mark them not
valid once the attitude or the magnetometer is 1 s old, or the GPS 3 s. The barometer shall keep
the time of its last measurement.**

- **Parent:** RB-SYS-SYS-020
- **Source:** `main/situationcopy.go` `situationGroups`; issue #313
- **Verification:** test
- **Derived:** no

The limits and the marks are those the daemon uses elsewhere (`isAHRSValid()`, `isGPSValid()`,
`ahrs.Invalid`). The displays do not judge the attitude or the GPS by their times, so old values
alone would be shown as current: `docs/tech-debt/display-data-age.md`. The barometer they do
(RB-HLR-ALT-070).

## Projected path of the own aircraft

The line on the 2D map: `docs/projected-path.md`. No alert, guidance or voice uses it.

### RB-HLR-SIT-250 — The projected path is where the aircraft goes if nothing changes

**The map shall draw a line from the present position to where the aircraft will be during the projection time with the present ground speed and
turn rate: straight along the ground track without a turn, else an arc of the radius speed / turn rate, to the side of the turn.**

- **Parent:** none
- **Source:** `web/RB-01/js/projection.js` `projectionOffset()`, `projectionPath()`; RBP-017
- **Verification:** test
- **Derived:** yes

Derived (RBP-017). At 120 kt: 2 NM in 1 min; at 3°/s half a circle of 1.273 NM across. Wind, terrain and traffic are not in it.

### RB-HLR-SIT-251 — The turn rate comes from the GPS track

**The system shall take the turn rate of the projected path from the ground tracks of the fixes of the last 5 s, each fix once, at least three
of them, across north and midnight. A fix shall count when its own track has come. After a hole of more than 3 s, or a time that goes back, it shall start again.**

- **Parent:** none
- **Source:** `web/RB-01/js/projection.js` `projectionFix()`, `projectionRate()`; RBP-017
- **Verification:** test
- **Derived:** yes

Derived (RBP-017). Not from `GPSTurnRate`: it is 0 while an IMU is connected. The same fix comes in many situation messages, and its position can
come before its track: with the track of the fix before, the turn looked slower for that moment, and the path could become straight too early.

### RB-HLR-SIT-252 — Curved from 2.0°/s until below 1.0°/s

**The projected path shall become curved at a turn rate of 2.0°/s, and straight again below 1.0°/s.**

- **Parent:** none
- **Source:** `web/RB-01/js/projection.js` `PROJECTION_CURVED_DEG_S`; RBP-017
- **Verification:** test
- **Derived:** yes

Derived (RBP-017-12, with the limits the owner decided on 2026-12-30). On the recorded flights 1.0 and 0.5°/s made the line bend 16 times per
hour of cruise without a turn, 2.0 and 1.0°/s about 2 to 3 times.

### RB-HLR-SIT-253 — At most one full turn

**The projected path shall end after 360° of turn, also when the projection time is longer.**

- **Parent:** none
- **Source:** `web/RB-01/js/projection.js` `projectionPath()`; RBP-017
- **Verification:** test
- **Derived:** yes

Derived (RBP-017). More turns would lie on each other.

### RB-HLR-SIT-254 — No path without a current position or on the ground

**The map shall draw no projected path without a GPS fix, when the last new fix with its track is 3 s old, also when the messages stop, and below 30 kt of
ground speed until 35 kt.**

- **Parent:** none
- **Source:** `web/RB-01/js/projection.js` `projectionFix()`, `projectionPath()`; `web/RB-01/plates/js/map.js` `drawProjection()`; RBP-017
- **Verification:** test
- **Derived:** yes

Derived (RBP-017). The age counts from the arrival of a fix with a new time: an old fix that is repeated stays old. After a gap the second fix
brings the path back, because the first can be an old one.

### RB-HLR-SIT-255 — The projection time

**`Projection_Minutes` shall be a whole number from 0 to 20, 1 when it is missing, and 0 shall draw no path. `/setSettings` shall refuse and log
any other value. Another value in `stratux.conf` shall be used as 1 and logged. The map shall draw no path before it has read the setting.**

- **Parent:** none
- **Source:** `main/projection.go`; `web/RB-01/js/projection.js` `projectionMinutes()`; `web/RB-01/plates/js/map.js`; RBP-017
- **Verification:** test
- **Derived:** yes

Derived (RBP-017). A wrong value does not stop the reading of the other settings.

### RB-HLR-SIT-256 — The path on the map

**The map shall draw the projected path as a solid cyan line with a dark edge, above the glide range and below the own symbol, and the own symbol below
the traffic, again at each new fix, as a layer that can be switched off and stays off.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/map.js` `projectionLayer`; RBP-017
- **Verification:** test
- **Derived:** yes

Derived (RBP-017).

### RB-HLR-SIT-257 — A mark each minute

**The projected path shall have a mark across it at each minute and the number of minutes at its end. Marks closer than 12 pixels shall be
left out.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/map.js` `projectionStyle()`; RBP-017
- **Verification:** test
- **Derived:** yes

Derived (RBP-017). After one full turn before the projection time there is no number at the end.

### RB-HLR-SIT-258 — The own symbol shows the track, or that there is none

**The map shall draw the own position as an aircraft turned to the GPS track, its centre on the position, and as a ring without a direction when
there is no fix, no new fix for 3 s, or the ground speed is 3 kt or less.**

- **Parent:** RB-SYS-SYS-020
- **Source:** `web/RB-01/js/projection.js` `projectionTrack()`; `web/RB-01/plates/js/map.js` `drawOwnSymbol()`; RBP-017; issue #390
- **Verification:** test
- **Derived:** no

Until 2026-12-30 it was a pin that stood on the position: it showed no direction and hid the start of the projected path. At 3 kt or less the
daemon keeps the last track. The page looks twice a second, so the ring can come up to 0.5 s later. The ring says nothing about the position, which
stays at the last one known, as before.

### RB-HLR-SIT-260 — A download of the recorded track does not stop the GPS

**The system shall go on updating the situation from the GPS during and after an export of the recorded track, also when the export fails.**

- **Parent:** RB-SYS-SYS-030
- **Source:** `main/charts.go` `snapshot()`; #266; FHA-NAV-2
- **Verification:** test
- **Derived:** no

Before 2026-12-30 one download could stop the position until the next start.


### RB-HLR-SIT-270 — The GPS chip set by hand decides its configuration

**With the manual GPS configuration, the chip chosen in the settings shall decide the receiver type that is configured, `ublox6` having that of `ublox7`.**

- **Parent:** none
- **Source:** `main/gps.go` `initGPSSerial()`; #289; `docs/hardware/gps.md`
- **Verification:** test
- **Derived:** yes

Derived. A receiver without its configuration can stay at one position per second.
