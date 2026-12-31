# Software High-Level Requirements — Traffic (`TRF`)

Function: receive traffic from the 978 UAT, 1090 ES, OGN/FLARM and AIS sources; fuse them
into one target table; age and dead-reckon the targets; present them to EFB clients, to the
radar display and to the web UI.

Recovered from `main/traffic.go`, `main/gen_gdl90.go` and `main/flarm-nmea.go` under
DO-178C §12.1.4, against the GDL 90 Data Interface Specification (560-1058-00 Rev A) and
the behaviour pinned by `main/traffic_test.go`. Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Code references in **Source** name the function, not a line number, so the trace survives
a refactor.

---

## Reception and decoding

### RB-HLR-TRF-010 — UAT downlink decoding fidelity

**The system shall decode from a 978 MHz UAT downlink frame the target's address, address
qualifier, latitude, longitude, altitude, altitude type, ground speed, track, vertical
speed, emitter category, callsign, NIC and NACp, with no field differing from an
independent decode of the same frame by more than the resolution of that field.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/traffic.go` `parseDownlinkReport()`; verified against `dump978/uat2text`
- **Verification:** test
- **Derived:** no

Track is truncated to whole degrees, so a sub-degree difference is within the field's
resolution and is not a failure.

### RB-HLR-TRF-020 — Barometric altitude is preferred for UAT targets

**The system shall present a UAT target on pressure altitude when the frame's primary
altitude is geometric and an AUXSV element carries a barometric altitude, and shall record
the difference between the geometric and barometric values.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/traffic.go` `parseDownlinkReport()`; DO-282B AUXSV
- **Verification:** test
- **Derived:** no

Every other source reports pressure altitude; mixing altitude references in one target
table would make relative altitude meaningless.

### RB-HLR-TRF-030 — Surface track decoding covers the full circle

**The system shall decode a UAT surface target's 9-bit track field as `h × 360 / 512`
degrees truncated to whole degrees, for all 512 values, yielding a track of 0° to 359°.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/traffic.go` `parseDownlinkReport()`; DO-282B surface state vector
- **Verification:** test
- **Derived:** no

Reverse-engineered after a defect: tracks of 128° and above wrapped, so 207° was presented
as 79°.

### RB-HLR-TRF-040 — Address qualifier determines target type

**The system shall set the target type from the UAT address qualifier as: 0 → ADS-B,
2 → ADS-R when the target reports NIC ≥ 7 and an emitter category and TIS-B otherwise,
3 → TIS-B, 6 → ADS-R.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/traffic.go` `parseDownlinkReport()`; DO-282B §2.2.4.5.1.2
- **Verification:** test
- **Derived:** no

Qualifier 2 is ambiguous in the wild; NIC and emitter category are used to separate a
rebroadcast ADS-B target from a radar track. This is a design decision, not a flow-down
from the standard — see the FHA entry for the derived requirements of this function.

### RB-HLR-TRF-050 — Malformed UAT input is discarded

**The system shall discard a UAT input line that is not a complete frame, shall create no
target from it, and shall not terminate.**

- **Parent:** RB-SYS-TRF-030
- **Source:** `main/traffic.go` `parseInput()`
- **Verification:** test
- **Derived:** no

Noise, a truncated or merged line on the Ping/Pong serial link, or an edited replay log.
The daemon is one process, so a panic here takes the attitude display with it.

### RB-HLR-TRF-060 — 1090 ES messages fuse into one target

**The system shall maintain one target per 1090 ES address, each field holding the most
recent value received for that field, across identity, airborne position, Mode S altitude
reply, identity reply, airborne velocity and operational status messages.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/traffic.go` `esListen()`; DO-260B
- **Verification:** test
- **Derived:** no

### RB-HLR-TRF-070 — Mode S targets without position are tracked by altitude

**The system shall track a 1090 ES target that reports no position using its altitude
replies alone, shall leave its position invalid, shall advance its last-seen time on each
altitude reply, and shall estimate its distance from received signal level.**

- **Parent:** RB-SYS-TRF-010
- **Source:** `main/traffic.go` `esListen()`, `estimateDistance()`
- **Verification:** test
- **Derived:** no

### RB-HLR-TRF-075 — An external FLARM places a target that 1090 ES does not

**The system shall place a 1090 ES target that reports no position at the position an external
FLARM gives for the same ICAO address, and shall keep the altitude of its transponder while that
is under 5 s old. A 1090 ES position under 5 s old shall be kept.**

- **Parent:** RB-SYS-TRF-010
- **Source:** `main/flarm-nmea.go` `prefer1090()`, `setFlarmAltitude()`; issue #272; FHA-TRF-1
- **Verification:** test
- **Derived:** no

A FLARM report without a bearing does not replace the distance estimated from the signal.

### RB-HLR-TRF-080 — Receiver heartbeat and non-ICAO addresses

**The system shall not create a target from the 1090 ES receiver's heartbeat address
0x07FFFFFF, and shall clear bit 24 of a received address before using it.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/traffic.go` `esListen()`; bit 24 marks a TIS-B track number
- **Verification:** test
- **Derived:** no

### RB-HLR-TRF-090 — Malformed 1090 ES input is discarded

**The system shall discard a 1090 ES input line that is not a well-formed message object,
shall create no target from it, and shall not terminate.**

- **Parent:** RB-SYS-TRF-030
- **Source:** `main/traffic.go` `esListen()`
- **Verification:** test
- **Derived:** no

---

## Identity

### RB-HLR-TRF-100 — US civil registration lookup

**The system shall derive the registration of every ICAO address in the US civil block
A00001 to ADF7C7 as the N-number the FAA assigns to that address, and shall derive no
registration for addresses above ADF7C7.**

- **Parent:** RB-SYS-TRF-010
- **Source:** `main/traffic.go` `icao2reg()`; FAA address allocation
- **Verification:** test
- **Derived:** no

### RB-HLR-TRF-110 — Canadian civil registration lookup

**The system shall derive the registration of every ICAO address in the Canadian civil
block, the first and last of which are C-FAAA and C-IZZZ.**

- **Parent:** RB-SYS-TRF-010
- **Source:** `main/traffic.go` `icao2reg()`
- **Verification:** test
- **Derived:** no

### RB-HLR-TRF-120 — No registration outside the civil blocks

**The system shall derive no registration for an ICAO address outside the US and Canadian
civil blocks.**

- **Parent:** RB-SYS-TRF-010
- **Source:** `main/traffic.go` `icao2reg()`
- **Verification:** test
- **Derived:** no

Presenting a guessed registration for a foreign or non-civil address would be misleading
information about identity.

---

## Ownship

### RB-HLR-TRF-130 — An ownship code is accepted as ownship only when co-located

**The system shall treat a report carrying a configured ownship address as ownship only
while that report's horizontal position agrees with the current own position and its
altitude is within the limit of RB-HLR-TRF-135, shall present a report carrying an ownship
address from elsewhere as traffic, and shall present a report carrying an ownship address
whose position cannot be checked as neither ownship nor traffic.**

- **Parent:** RB-SYS-TRF-040
- **Source:** `main/traffic.go` `isOwnshipTrafficInfo()`
- **Verification:** test
- **Derived:** no

The same address can legitimately appear elsewhere — another aircraft the pilot also flies,
airborne at the same time — and must not blank the real target.

The altitude half of the agreement has changed twice: `3d02953c` removed it and `30b79a7e`
restored it at a wider limit, for the reasons RB-HLR-TRF-135 records.

### RB-HLR-TRF-135 — An ownship report is accepted within 2000 ft of own altitude

**The system shall treat a report carrying a configured ownship address, whose horizontal
position agrees with the current own position, as ownship while its altitude is within
±2000 ft of own altitude, and shall present it as traffic beyond that.**

- **Parent:** none
- **Source:** `main/traffic.go` `isOwnshipTrafficInfo()`, `ownshipMaxAltDiffFt`; issue #149
  (*during aerobatic sessions or nearby the sea level a shadow aircraft may be warned in
  FLARM sentences*); issue #127, GA integration
- **Verification:** test
- **Derived:** yes

Derived: a deliberate trade with no parent above it, and one that has moved twice. The
equipment hears its own transponder. Under the original 500 ft check, the lag during
aerobatics made that loopback fail the co-location test, so it was passed on as traffic and
annunciated in the FLARM sentences as an aircraft co-located with the pilot: a false
collision warning, generated by the aircraft about itself, in the manoeuvre where the pilot
can least afford one. `3d02953c` removed the check for that reason, which suppressed a
different aircraft carrying an ownship address at any altitude. `30b79a7e` restored it for
GA integration, so that such an aircraft is traffic again, and the limit here is wide enough
for the aerobatics.

The other installation that failed the 500 ft check, a transponder reporting zero altitude
near sea level, does not reach this limit: an altitude of zero cannot be compared, so the
report is neither ownship nor traffic under RB-HLR-TRF-130.

The limit comes from the development aircraft's recordings: 30 flights, 11 of them with
rolls past 120°, and 488 altitude replies heard from its own transponder.

| Measured against the barometric altitude | Worst case |
|---|---|
| A reply at most 2 s old, the corrupt reply aside | 170 ft |
| A reply up to 25 s old, the longest a target stays current (RB-HLR-TRF-160), the corrupt reply aside | 855 ft |
| Altitude change inside any 25 s, whether or not a reply was heard | 1193 ft |
| One corrupt reply, the only one of the 488 | 1414 ft |

A fresh reply agrees closely; the disagreement is age. The aircraft rarely hears itself, and
it keeps climbing while the last altitude it heard goes stale. A stale climb of 1193 ft plus
170 ft of disagreement is 1363 ft, and 1500 ft would clear the corrupt reply by only 86 ft.
2000 ft clears both, and also a pure zoom that trades 200 kt for height, about 1770 ft.

The cost is the same two failures, each smaller than before. A different aircraft carrying
an ownship address, horizontally within the plausibility radius and within 2000 ft, is still
suppressed; that needs a second aircraft on the configured list, or a misconfigured one, that
close. And the aircraft's own return beyond the limit is still passed on as traffic: a corrupt
reply more than 2000 ft out would do that until the next good one. Both are derived safety
decisions and belong in the review, with two limits on the evidence. The number is fitted to
one aircraft's figures, so a faster one needs measuring again. And since the disagreement is
age, a bound that starts near 200 ft and grows with the age of the altitude would be tighter
than any fixed number.

### RB-HLR-TRF-140 — Ownship is not presented as traffic

**The system shall not transmit, display on the radar, or log as traffic a report
identified as ownship, and shall retain it as the ownship report instead.**

- **Parent:** RB-SYS-TRF-040
- **Source:** `main/traffic.go` `trafficCycle()`
- **Verification:** test
- **Derived:** no

---

## Currency and ageing

### RB-HLR-TRF-150 — Currency limit for received positions

**The system shall transmit a target's position to EFB clients and to the radar display
only while the position is less than 6 s old, and shall continue to make the target's
growing age available to the web UI after that.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/traffic.go` `trafficCycle()`
- **Verification:** test
- **Derived:** no

### RB-HLR-TRF-160 — Currency limits for dead-reckoned positions

**The system shall transmit a dead-reckoned position, flagged as extrapolated, only while
the extrapolation is less than 2 s old and the last received position is less than 25 s
old.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/traffic.go` `trafficCycle()`
- **Verification:** test
- **Derived:** no

The 25 s limit is the point past which a dead-reckoned position is judged to carry no
useful information. The value is a design decision with no source in a standard — see the
FHA derived-requirements list.

### RB-HLR-TRF-170 — Target table retention

**The system shall retain a target in the table for 60 s after it was last heard, and an
AIS vessel for 15 minutes, and shall then delete it.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/traffic.go` `cleanupOldEntries()`
- **Verification:** test
- **Derived:** no

Retention past the currency limit of RB-HLR-TRF-150 keeps identity — callsign,
registration, emitter category — across a short reception gap. AIS vessels report far less
often, hence the longer retention.

### RB-HLR-TRF-180 — Age is published while a target is inactive

**The system shall publish a target's age to the web UI while the target is more than 2 s
old, including while no new report is being received for it.**

- **Parent:** RB-SYS-SYS-020
- **Source:** `main/traffic.go` `trafficCycle()`
- **Verification:** test
- **Derived:** no

Without this the web UI shows a target frozen at the age it had when it stopped being
heard, which is misleading about currency.

---

## Dead reckoning

### RB-HLR-TRF-190 — Position extrapolation

**The system shall extrapolate a target's position from its last received position by its
reported ground speed, track and vertical speed, shall retain the last received position
unchanged, and shall base each extrapolation step on the previous extrapolated position.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/traffic.go` `extrapolateTraffic()`
- **Verification:** test
- **Derived:** no

Basing each step on the previous extrapolation rather than on the fix is what stops the
same elapsed time being applied twice. A target without a direction: RB-HLR-TRF-373.

### RB-HLR-TRF-200 — Turn is carried through extrapolation

**The system shall apply a target's last reported turn rate while extrapolating, and shall
present the resulting track in the range 0° to less than 360°.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/traffic.go` `extrapolateTraffic()`
- **Verification:** test
- **Derived:** no

---

## Presentation

### RB-HLR-TRF-210 — Radar display limits

**The system shall send to the radar display only targets whose altitude is within
1.3 × `RadarLimits` of own altitude and, when a position is available, whose distance is
within 1.3 × `RadarRange`, and shall apply these limits to the radar display only.**

- **Parent:** RB-SYS-TRF-010
- **Source:** `main/traffic.go` `trafficCycle()`; `docs/settings-reference.md`
- **Verification:** test
- **Derived:** no

The 1.3 factor keeps a target visible while it leaves the selected range, instead of
blinking out at the boundary. EFB output is unfiltered — the EFB applies its own ranges.

### RB-HLR-TRF-215 — The radar page shows the limits in use

**The RB-01 radar page shall show the `RadarRange` and `RadarLimits` the system filters at,
and until it knows them shall show no limits and no traffic, and shall change none.**

- **Parent:** RB-SYS-TRF-010
- **Source:** `web/RB-01/plates/js/radar.js` `readLimits()`; issue #271; FHA-TRF-1
- **Verification:** test
- **Derived:** no

A page that shows a wider range than the filter's claims to cover airspace whose traffic it is
not sent.

### RB-HLR-TRF-220 — Radar altitude band without a baro reading

**The system shall centre the radar altitude band on GPS altitude when no current pressure
altitude is available, both when no pressure sensor has ever reported and when the last
pressure reading is no longer current.**

- **Parent:** RB-SYS-SYS-020
- **Source:** `main/traffic.go` `trafficCycle()`
- **Verification:** test
- **Derived:** no

A frozen pressure altitude would silently shift the whole band; this is the traffic-side
instance of the stale-data rule.

### RB-HLR-TRF-230 — Bearingless target presentation

**The system shall select, from the targets that report no position and whose last altitude
is less than 6 s old, the one within 2000 ft of own altitude with the smallest estimated
distance under 15 km, shall transmit it as a
FLARM PFLAA sentence with distance and no bearing, and shall additionally transmit it as
eight GDL90 targets on a circle of that radius when `EstimateBearinglessDist` is enabled.**

- **Parent:** RB-SYS-TRF-010
- **Source:** `main/traffic.go` `trafficCycle()`, `sendBearinglessTraffic()`
- **Verification:** test
- **Derived:** no

The 6 s are the limit of RB-HLR-TRF-150. Measured on 21.8 h of recorded flight: 93 % of the
altitude replies of such targets follow the previous one in less than 6 s, and a target is
dropped and comes back 3.4 times an hour. Before the limit, 44 % of the time a target was sent
its altitude was 6 s old or more (#273).

The eight-point circle exists for EFBs that cannot draw a range ring. Presenting one target
as eight is a deliberate distortion of the traffic picture and is why it is behind a
setting; it is listed in the FHA derived requirements.

### RB-HLR-TRF-240 — Geometry follows own position

**The system shall recompute each target's distance and bearing from the current own
position on every cycle.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/traffic.go` `trafficCycle()`
- **Verification:** test
- **Derived:** no

---

## GDL90 output

### RB-HLR-TRF-250 — Traffic report encoding

**The system shall encode a traffic report in the form specified by the GDL 90 Data
Interface Specification, such that the report produced for the specification's worked
example is byte-identical to the example.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/gen_gdl90.go` `makeTrafficReportMsg()`; GDL90 ICD §3.5.1.3
- **Verification:** test
- **Derived:** no

### RB-HLR-TRF-260 — Altitude field encoding

**The system shall encode altitude in 25 ft increments offset by −1000 ft, and shall encode
0xFFF when the altitude is outside −1000 ft to 101 350 ft or unavailable.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/gen_gdl90.go` `makeTrafficReportMsg()`; GDL90 ICD Table 10
- **Verification:** test
- **Derived:** no

### RB-HLR-TRF-265 — A GNSS height of a target is above sea level

**The system shall hold the GNSS height of a target, from any source, above sea level,
subtracting the geoid separation of own position from a height above the WGS-84 ellipsoid,
and shall compare it with own GPS altitude above sea level.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/traffic.go` `ellipsoidToMSL()`; issue #283; FHA-TRF-1
- **Verification:** test
- **Derived:** no

The radar page, the 3D view and the FLARM and GDL90 outputs all take it as it is held. It
matters without a barometer, when own altitude is the GPS one.

### RB-HLR-TRF-270 — GNSS height is converted to pressure altitude

**The system shall transmit a target that has a GNSS height at the pressure altitude obtained
by applying own aircraft's pressure-altitude-minus-GPS-MSL offset to its height above sea
level (RB-HLR-TRF-265).**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/gen_gdl90.go` `makeTrafficReportMsg()`
- **Verification:** test
- **Derived:** no

### RB-HLR-TRF-280 — Traffic alert bit

**The system shall set the traffic alert bit for a target within 2 NM, and for a target
whose distance cannot be computed.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/gen_gdl90.go` `makeTrafficReportMsg()`
- **Verification:** test
- **Derived:** no

A target of unknown range is never presented as harmless. This is the traffic function's
instance of RB-SYS-SYS-020.

### RB-HLR-TRF-290 — Report flags, vertical speed, priority and callsign

**The system shall encode in the traffic report: a flag for an extrapolated position, a
flag for an on-ground target, vertical speed as a signed 12-bit count of 64 fpm
increments, the priority code in the high nibble of the final byte, and the callsign
truncated to 8 characters with every character other than a digit, a capital letter, a
space and the source-prefix letters `e u a r t` replaced by a space.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/gen_gdl90.go` `makeTrafficReportMsg()`; GDL90 ICD §3.5.1.3
- **Verification:** test
- **Derived:** no

### RB-HLR-TRF-300 — End-to-end reception to output

**The system shall carry a received UAT target's identity, position, altitude and velocity
through to the transmitted GDL90 traffic report to the resolution of the GDL90 fields.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/traffic.go`, `main/gen_gdl90.go`
- **Verification:** test
- **Derived:** no

---

## Status

### RB-HLR-TRF-310 — Target counts by source

**The system shall publish the number of targets being tracked from each receiver.**

- **Parent:** RB-SYS-SYS-020
- **Source:** `main/traffic.go` `trafficCycle()`; `/getStatus`
- **Verification:** test
- **Derived:** no

---

## FLARM NMEA output

### RB-HLR-TRF-320 — FLARM NMEA conformance

**The system shall encode traffic as PFLAA and PFLAU sentences conforming to the FLARM NMEA
data port specification, including the checksum. The alarm level shall be 0 while no target
is a threat, and while there is no valid GPS fix.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/flarm-nmea.go`; `docs/integration/other-transports.md`
- **Verification:** test
- **Derived:** no

Verified field by field in `main/flarm-nmea_test.go`, and in `test/integration/test_daemon.py`
against the GDL90 output of a replayed flight, cycle by cycle. The specification revision is
not named here and should be: the ranges quoted in `flarm-nmea.go` (relative north and east
within ±32 767 m) are exceeded for a target more than 32.8 km away, which the daemon sends
unclamped - 1020 of the 1655 PFLAA in the replayed window, out to 169 km.

The second sentence is of 2026-12-29 (#279): before the first fix, with no traffic, a level 3
alarm for aircraft `000000` was sent once a second. Without a fix the distance to a target is
not known, only that to the last own position.

---

## Not yet verified

The requirements below are specified but have no test. They are counted in
`untraced.txt`; see the README for how that budget works.

### RB-HLR-TRF-330 — Target count limit

**The system shall limit the number of targets transmitted per cycle so that an EFB client
is not sent more messages than it can process.**

- **Parent:** none
- **Source:** `main/traffic.go` `trafficCycle()` — a code comment records that ForeFlight
  7.5 fails at roughly 1000–2000 messages, with a practical limit near 500 aircraft
- **Verification:** test
- **Derived:** yes

**Recovered with low confidence, and the code does not implement it.** The send loop in
`trafficCycle()` iterates the whole target table with no counter, cap or early exit; the
comment names the hazard without mitigating it. The only bound is implicit — a target is
transmitted while its position is under 6 s old (RB-HLR-TRF-150) — so the number of
messages per cycle is the number of distinct aircraft heard in the last 6 s, which is
precisely the dense-airspace case the comment warns about.

Raised as a problem report rather than written as if the behaviour existed, per §9.1 of the
requirements standard. Before implementing anything, the requirement needs a number: what
the limit should be, and which targets get dropped first when it bites. Dropping the
*furthest* is the obvious answer and is also the one that needs a hazard opinion, since it
means the EFB silently stops showing some traffic — FHA-TRF-1, missing target.

### RB-HLR-TRF-340 — Staleness is visible on the traffic display

**The RB-01 traffic and radar displays shall indicate to the pilot that the traffic picture
is not current within 1 s of the traffic stream stopping.**

- **Parent:** RB-SYS-SYS-020
- **Source:** FHA-TRF-2; FAA PS-AIR-21.8-1602 §1.5
- **Verification:** test
- **Derived:** no

The daemon side of staleness is covered (RB-HLR-TRF-150/160/180); the HMI side is not. The
`test/display/` harness can drive it — a plate's reaction to a socket going silent — but no
such test exists. Same gap as FHA-ATT-3 on the attitude display.

### RB-HLR-TRF-350 — Traffic that is not heard fades on the map

**The RB-01 map shall draw a target, AIS vessels excepted, with an opacity that decreases with the
time since it was last heard, from full strength to zero at 59 s, and shall remove it then.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `web/RB-01/plates/js/map.js` `updateOpacity()`; issue #270
- **Verification:** test
- **Derived:** no

Until 2026-12-29 the opacity ended at 15 s and then went negative, which a canvas ignores: the
oldest targets were drawn as the freshest. The map of the main web UI (`web/plates/`) still does.

## Projected paths

### RB-HLR-TRF-360 — The projected path of a target on the map

**The RB-01 map shall draw for each target a straight line from its position along its reported track, as long as the distance
flown in the projection time (RB-HLR-SIT-255) at its reported speed.**

- **Parent:** none
- **Source:** `web/RB-01/js/projection.js` `projectionTarget()`; `web/RB-01/plates/js/map.js` `drawTrafficPath()`; RBP-017; issue #392
- **Verification:** test
- **Derived:** yes

Derived (RBP-017). Straight also when the target reports a turn. The track that the map works out from the positions, when none is
reported, turns the symbol and gives no path.

### RB-HLR-TRF-361 — No path for a target that is not current, not flying or not known

**The RB-01 map and radar shall draw no projected path for a target without a valid position or without a valid speed and track (RB-HLR-TRF-370), whose last
position or last speed is 6 s old or older, or of unknown age, also when the messages stop, that is on the ground, or that is a vessel.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `web/RB-01/js/projection.js` `projectionReport()`, `projectionTarget()`; RBP-017; issue #392
- **Verification:** test
- **Derived:** no

The 6 s are the limit of RB-HLR-TRF-150, and count for a dead-reckoned position too: it can be shown up to 25 s, without a path. The page
looks twice a second, so a path can stay up to 0.5 s longer. A message sent between two cycles of the daemon repeats the age of the last
cycle: it does not make the report younger. The speed and the track of 1090 come in messages of their own and can stop while the positions go on:
their age is `Age` plus `Last_seen` less `Last_speed`.

### RB-HLR-TRF-364 — The time of the speed of a target

**The system shall set `Last_speed` of a target to the time at which a valid speed was received, for FLARM and Cursor-on-Target input as for the
other sources.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/flarm-nmea.go` `parseFlarmPFLAA()`; `main/cot-in.go` `processCotMessage()`; RBP-017; issue #392
- **Verification:** test
- **Derived:** no

Until 2026-12-30 these two left it at zero, or at the time of another source: a new speed looked old. The test is of these two sources.

### RB-HLR-TRF-365 — The trail of a target does not look like its path

**The RB-01 map shall draw where a target has been as grey dots, and not in the colour or as the solid line of its projected path.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/map.js` `aircraftTrailsLayer`; issue #392
- **Verification:** test
- **Derived:** yes

Derived. Both were blue lines on the same course: with several targets it was not clear which end was ahead (screenshots of recorded traffic,
2026-12-30).

### RB-HLR-TRF-362 — The projected path of a target on the radar

**The RB-01 radar page shall draw the path of RB-HLR-TRF-360 for each target it shows with a position, at the speed and track as received, cut
at the edge of the outer ring, and shall draw none before it has read the projection time.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/radar.js` `drawTargetPath()`; RBP-017; issue #392
- **Verification:** test
- **Derived:** yes

Derived (RBP-017). The labels round the speed and the symbol rounds the track to 5; the path does not. After a change of the range or of the
altitude band a path comes back with the next report, as the symbol does.

### RB-HLR-TRF-363 — The paths of the traffic can be switched off

**The RB-01 map shall draw the paths of the traffic below the own path, in the colour of the target, as a layer that can be switched off without
the targets or the own path, and stays off.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/map.js` `trafficPathsLayer`; RBP-017; issue #392
- **Verification:** test
- **Derived:** yes

Derived (RBP-017).

## Traffic without a direction

### RB-HLR-TRF-370 — The direction of a target is known or not

**The system shall say for each target whether its last report that can carry a direction had one (`Track_valid`), for every source, and shall
take a direction of 0° that was sent as north.**

- **Parent:** RB-SYS-SYS-020
- **Source:** `main/traffic.go` `TrafficInfo.Track_valid` and the receivers of 1090ES, UAT, FLARM, OGN, AIS, Ping and Cursor-on-Target; issue #404
- **Verification:** test
- **Derived:** no

Until 2026-12-30 a missing direction was stored as 0 and shown as a flight to the north. No direction is: an empty `<Track>` in `$PFLAA`; a
velocity message of 1090 without one; UAT with both velocities 0, or one not available, and on the ground a track type of 0; an AIS course or heading
that is not available; a heading of 0 from a Ping receiver that does not mark it as valid; no `course` in a Cursor-on-Target event. `$PFLAU`
carries none by design and leaves what the `$PFLAA` of the same second said. An empty `<GroundSpeed>` in `$PFLAA` is no speed, not 0.

### RB-HLR-TRF-371 — A target without a direction is drawn without one

**The RB-01 map, radar and synthetic view shall draw a target whose direction is not known as a diamond, not as an aircraft that points
somewhere. The map shall turn the symbol as the target moved instead, once it has moved 500 m.**

- **Parent:** RB-SYS-SYS-020
- **Source:** `web/RB-01/js/projection.js` `trafficTrackKnown()`; `web/RB-01/plates/js/map.js` `createPlaneSvg()`; `web/RB-01/plates/js/radar.js` `setAircraft()`; `web/RB-01/plates/js/synthview.js` `updateNoDirection()`; issue #404
- **Verification:** test
- **Derived:** no

The map did so before for a target without a speed, and showed north until it had moved. A balloon and a parachute have no nose: the map draws them
as they are, upright. A daemon that does not send `Track_valid`: the direction counts as long as the speed does.

### RB-HLR-TRF-372 — The outputs say that a direction is not known

**The system shall mark the track of a GDL90 traffic report as not valid, and leave the track of a `$PFLAA` empty, for a target whose direction is
not known.**

- **Parent:** RB-SYS-TRF-050
- **Source:** `main/traffic.go` `makeTrafficReportMsg()`; `main/flarm-nmea.go` `makeFlarmPFLAAString()`; issue #404
- **Verification:** test
- **Derived:** no

The X-Plane traffic message has no way to say it, and still sends 0.

### RB-HLR-TRF-373 — No dead reckoning without a direction

**The system shall leave a target that moves in a direction that is not known where it was last heard.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/traffic.go` `extrapolateStaleTraffic()`; issue #404
- **Verification:** test
- **Derived:** no

Until 2026-12-30 it was moved north. Not dead-reckoned, it leaves the outputs after 6 s without a report (RB-HLR-TRF-150), not after 25.

### RB-HLR-TRF-380 — A message without a vertical speed does not end the last one

**The system shall keep the last vertical speed of a target when a message has none, except an ADS-B airborne velocity message (DF17 or DF18,
type 19), which ends it.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/traffic.go` `parseDump1090Message()`, `parseDownlinkReport()`; `main/flarm-nmea.go` `parseFlarmPFLAA()`; issue #422
- **Verification:** test
- **Derived:** no

Some Mode S replies give speed and track alone. From 2026-11-24 to 2026-12-31 they set the vertical speed to 0: a target that climbs or descends
was shown and sent as level until its next ADS-B velocity message.

### RB-HLR-TRF-381 — A vertical speed ends after 6 s

**The system shall set the vertical speed of a target to 0 and not valid 6 s after the last report that gave one, whatever else is received from the
target, and shall not continue a climb or a descent by dead reckoning from then on.**

- **Parent:** none
- **Source:** `main/traffic.go` `expireVerticalSpeed()`; issue #422
- **Verification:** test
- **Derived:** yes

Derived. 6 s is the limit of RB-HLR-TRF-150. The time counts from the reception, for OGN from the age of the report. It is looked at once a second and
with each message, so it can end up to 1 s late. The outputs have no "not known" for it here: GDL90, `$PFLAA` and X-Plane get 0.

### RB-HLR-TRF-390 — The position of an OGN internet report

**The position of an OGN internet (APRS) report shall be decoded with its sign on the whole value, degrees and minutes, in the four hemispheres and below 1°.**

- **Parent:** RB-SYS-TRF-010
- **Source:** `main/ogn-aprs.go` `parseAprsMessage()`; #278; FHA-TRF-2
- **Verification:** test
- **Derived:** no


### RB-HLR-TRF-400 — An AIS receiver that cannot start leaves the 1090 receiver running

**When the AIS receiver program cannot be started, the system shall stop the AIS receiver only.**

- **Parent:** RB-SYS-SYS-030
- **Source:** `main/sdr.go` `AIS.read()`; #291; FHA-TRF-1
- **Verification:** test
- **Derived:** no

Before 2026-12-30 it also stopped the 1090 receiver, and ADS-B traffic was gone.


### RB-HLR-TRF-410 — An AIS receiver that has ended is started again

**When the AIS receiver program ends by itself, the system shall start it again not sooner than 4 s and not later than 12 s after its end, unless the receiver was switched off.**

- **Parent:** none
- **Source:** `main/sdr.go` `AIS.read()`; #291
- **Verification:** test
- **Derived:** yes

Derived: a pause of 5 s, as for the other receiver programs.

### RB-HLR-TRF-420 — The turn rate of a ship

**The system shall take as turn rate of a ship (ROT / 4.733)² / 60 degrees per second with the sign of the ROT of its AIS position report, right
positive, and 0 for an ROT of -128, 127 or -127.**

- **Parent:** RB-SYS-TRF-020
- **Source:** `main/ais.go` `aisTurnRate()`; ITU-R M.1371, messages 1 to 3; issue #436; FHA-TRF-2
- **Verification:** test
- **Derived:** no

-128 is "not available"; 127 and -127 say only "more than 5° in 30 s, without a turn indicator". The traffic data have no way to say that a turn is not
known: 0 draws the ship straight on between two reports, also when 127 or -127 say that it turns. Until 2026-12-31 the sign was lost and the
degrees per minute were used as degrees per second.
