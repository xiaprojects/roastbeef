# Software High-Level Requirements — Navigation guidance (`NAV`)

Function: the descent path to the destination, as sent in `$PGRMH` and drawn in the 3D view, and the times to the waypoints.

The model and its worked example: [`../docs/integration/nmea-navigation-output.md`](../docs/integration/nmea-navigation-output.md) section 6.
Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Written 2026-12-31 for what was built on 2026-12-28 to 12-30 (#317, #268, #280). Built, not flown. The output to a coupled autopilot
is outside the first baseline (FHA assumption A5); the guidance on the displays is not.

**No requirement here protects from terrain or obstacles**: the path does not look at them (FHA-AP-2,
[`../docs/tech-debt/autopilot-terrain-agl.md`](../docs/tech-debt/autopilot-terrain-agl.md)).

### RB-HLR-NAV-010 — One descent path, down to the destination

**The system shall compute the vertical guidance on one straight path at the set descent angle (3.0° by default) that ends at the last waypoint of the descent, at the altitude of that waypoint, within 5 ft.**

- **Parent:** none
- **Source:** `main/autopilot.go` `vnavRouteTarget()`, `vnavSolution()`; owner decision 2026-12-28 (#317); FHA-AP-2
- **Verification:** test
- **Derived:** yes

Derived. At 3° the path is 1000 ft above the destination 3.14 NM before it. There is no minimum height and no level part before it.


### RB-HLR-NAV-020 — No descent guidance to an unknown altitude

**The system shall give no vertical guidance while neither the active waypoint nor a later one has an altitude, an altitude of 0 ft being "not known".**

- **Parent:** none
- **Source:** `main/autopilot.go` `vnavRouteTarget()`; FHA-AP-2
- **Verification:** test
- **Derived:** yes

Derived. A route point imported without an altitude is stored as 0. A destination at exactly 0 ft therefore has no guidance.


### RB-HLR-NAV-030 — Descent guidance only when it can be trusted

**The system shall give no VNAV error and no vertical speed to the target while the own altitude is not known, the aircraft is at or below the end of the descent, the top of the descent is more than 60 s ahead, the closing speed is below 30 kt, or the GPS vertical accuracy is worse than 30 m.**

- **Parent:** none
- **Source:** `main/autopilot.go` `vnavSolution()`; FHA-AP-2
- **Verification:** test
- **Derived:** yes

Derived. 30 m is loose for the last 300 ft: open point O4 of `docs/tech-debt/autopilot-terrain-agl.md`. The vertical speed to the waypoint, field 5 of `$PGRMH`,
needs neither the accuracy nor the top of the descent.


### RB-HLR-NAV-040 — The descent guidance never asks for a climb

**The system shall never send a positive vertical speed to the target or to the waypoint.**

- **Parent:** none
- **Source:** `main/autopilot.go` `vnavSolution()`; FHA-AP-2
- **Verification:** test
- **Derived:** yes

Derived. Below the path the error is negative and the rates are 0.


### RB-HLR-NAV-050 — No descent guidance after an external navigator is lost

**When RB-01 takes over the steering from an external navigator that has stopped, the system shall give no vertical guidance to the destination of that navigator.**

- **Parent:** none
- **Source:** `main/autopilotudp.go` `parseAndManageGPRMB()`; `$GPRMB` has no altitude; #268; FHA-AP-2
- **Verification:** test
- **Derived:** yes

Derived. Until 2026-12-29 the altitude of the aircraft at the loss was taken for that of the destination.


### RB-HLR-NAV-060 — The frames show the path that is sent

**The synthetic view shall draw the frames of the descent within 5 m of the path of RB-HLR-NAV-010, also where that path goes near or into the terrain.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/synthview.js`; #317; FHA-AP-2
- **Verification:** test
- **Derived:** yes

Derived. The picture shows a path that meets the terrain; it is not moved, and nothing else says so.


### RB-HLR-NAV-070 — The times to waypoints and airfields

**The Autopilot and Airfields pages shall show as time to a point its distance divided by the ground speed, and by 108 kt while no ground speed above 10 kt has been received, within 0.6 minutes.**

- **Parent:** none
- **Source:** `web/RB-01/js/global.js` `minutesToFly()`; #280; FHA-NAV-4
- **Verification:** test
- **Derived:** yes

Derived. Before 2026-12-30 the times were 1.85 times too long and did not agree with the bottom bar. 108 kt is a fixed value, not the cruise speed of the aircraft.
