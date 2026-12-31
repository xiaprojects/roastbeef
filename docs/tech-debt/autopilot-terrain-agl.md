# Terrain Clearance (AGL) along the Whole Autopilot Path

**Status, 2026-12-28: the exact 3° path is built** ([decisions](#decided-and-built-2026-12-28)); **the
terrain check along the path is not.** Owner: xiaprojects.

**Question this answers:** the autopilot applies several fixed limits near the ground. When does
each one apply, why, and what happens if we change it? And how do we keep the guided path a
safe height above the terrain from the first waypoint to the last, and still let it reach a
runway?

Everything here is advisory guidance for VFR. A clear path is not proof of clearance: the grid
has no obstacles, and it reads summits low.

## The problem

**No part of the autopilot checks the terrain between two waypoints.**

- **The descent guidance (VNAV, `vnavSolution()` in `main/autopilot.go`) knows no terrain at all.**
  It draws a 3° line to a point near the destination.
- **The pink rectangles (`generateGuidanceElevations()` in `synthview.js`) check it only at the
  waypoints**, then join them with a straight line. That line can cross a ridge.
- **The two do not agree.** The rectangles stay 300 m above the destination, VNAV descends to
  1000 ft above it, 2 NM before it.

Measured on 2026-12-28 with `web/settings/db.airfields.json` and the Europe grid (0.01° cells).
555 airfields are on the grid and have an elevation:

| Path as guided today | Result |
|---|---|
| VNAV, straight arrivals from 36 directions, 10 NM to 2 NM out | **13 %** go through the terrain; 51 % pass less than 300 m above it. 223 of 555 fields have at least one direction through the terrain |
| Rectangles, 4000 random pairs of fields 20 to 80 NM apart, both ends at 300 m AGL | **47 %** go through the terrain somewhere; 82 % pass less than 300 m above it |

The random pairs include the Alps and give no planned altitude: a pilot's own route with real
altitudes does better. The figures show that nothing in the code prevents it.

## The limits before 2026-12-28

| Limit | Value, where | When it applies | Why it is there | Concern if removed or changed |
|---|---|---|---|---|
| Arrival height | 1000 ft, `glide.arrivalAglFt` in `aircraft.json` | VNAV, last waypoint only | Ends the descent at circuit height, not on the ground | At 0, **every** direct-to guides down to the field elevation, from any direction, with no terrain check |
| Arrival distance | 2 NM, `glide.arrivalOffsetNM` | VNAV, last waypoint only | Level before the circuit | At 0 with 1000 ft kept, the aircraft arrives high over the field. Change it together with the height |
| Descent angle | 3°, `glide.descentAngleDeg` (1 to 9) | VNAV, every waypoint with an altitude | Standard path | Flatter passes closer to the terrain; steeper may be more than the aircraft can fly |
| End of the cue | 100 ft above the target, `VNAV_MIN_ABOVE_FT` | VNAV, every waypoint | The descent is over | For a runway it is a useful minimum height. At 0, guidance continues to the ground on GPS height, which can be tens of feet wrong |
| No altitude | `Ele` = 0 | VNAV off for that waypoint | A GPX point without altitude is stored as 0 | **Never remove**: it would guide down to sea level. 107 airfields on the grid have no elevation, and a field really at 0 ft gets no VNAV |
| Quality | closing 30 kt, vertical accuracy 30 m, cue 60 s before the descent | VNAV | No guidance on a poor fix, or too early | 30 m is too loose for the last 300 ft of a runway approach: that needs a stricter value |
| Waypoint reached | 500 m, `AUTOPILOT_ARRIVAL_RADIUS_METERS` | Every waypoint | Changes leg; also the arrival flag sent out | On a runway, guidance ends about 86 ft up on a 3° path. Smaller: a waypoint passed wide is never reached |
| Rectangle floor | 300 m, `guidance.minAglMeters` in `synthview.json` | Pink rectangles, every waypoint, **not between them** | Keeps the path out of the hillside | At 0 a route with low or missing altitudes is drawn on the ground. Kept, the rectangles are too high for the last 3.1 NM to a runway |
| Terrain alerts | 100 to 250 ft by flight phase, `main/terrain.go` | The aircraft's **predicted** path, any navigation | Independent warning | **Do not change for the autopilot.** It is the safety net if the guidance is wrong. It is silent within 2 NM and 500 ft of a field |
| Glide clearance | 500 ft, `bestGlide.clearanceAglFt` | Glide ring and GLIDE list | Engine-out reach | Not an autopilot limit, listed to avoid confusion |

## Route point or ending point

**Owner's rule (2026-12-28):** a point more than 300 m above the terrain is a route point; a
point below 300 m is an ending point.

It works well on airfields: 551 of 555 are within 300 m of their grid cell, so 99 % are classed as
ending points. The four others are on steep ground, or have a wrong elevation in the list:
Zampieri (+607 m), Palosco (+382), Chamois (+376), Alino (+322).

Alone it is not enough, because "ending" is what removes the protection. Four cases need care:

| Case | With the 300 m rule alone | Proposed |
|---|---|---|
| A low point in the **middle** of a route (a pass, or a GPX whose altitudes are the terrain's) | Ending: the path goes down to it | Ending only if it is also the **last** waypoint. Otherwise a route point, raised to the floor |
| No altitude (`Ele` = 0) | Below 300 m: ending | Unknown: no vertical guidance to it |
| Terrain not known (outside the grid) | Cannot be decided | Route point, vertical guidance off, `NO TERRAIN` shown |
| An airfield the grid puts more than 300 m too low | Route point: guidance stays high | Accept: the error is on the safe side |

So the proposed rule is:

> **Ending point = the last waypoint, with an altitude, less than 300 m above the terrain.
> Every other point is a route point.**

It is decided once, when the route is loaded, so it cannot flicker in flight.

## Proposal: one path, computed once

The daemon computes the vertical path of the route. VNAV, the NMEA output and the rectangles all
use it, so they cannot disagree. `main/terrain.go` already holds the grid around the aircraft.

**1. On the route: a 300 m floor everywhere.**
Every 0.25 NM along each leg, the path is the higher of the planned altitude and the terrain +
300 m. The terrain is the highest of the 3 × 3 cells around the point, since a cell is about
1 km wide and holds a sample, not its highest point.

**2. At an ending point: the floor follows the 3° path down.**

```
floor above terrain = 300 m                      farther than 3.1 NM from the ending point
no 300 m floor, the 3° path rules                inside 3.1 NM
```

3.1 NM is not a new number to tune: it is where a 3° path is 300 m above its end.

**3. Inside 3.1 NM the terrain is still checked.** If the 3° path passes less than a small margin
above the terrain (decision D3), there is no vertical guidance from that direction, and the
display says `TERRAIN`. The path is never bent steeper to fit.

**4. (Not kept: see the decisions below.) The descent ends at the ending point only for a runway.** An ordinary direct-to an airfield
keeps 1000 ft and 2 NM. Only a target sent as a runway threshold (the AP button of
`rb-radar-altimeter`) descends to it. The waypoint needs a new field for this: position,
altitude, status and name cannot say it.

```
 route point            route point                     ending point (runway)
     o--------___            o
                 \__________/ \___
        ^ 300 m    ^ raised       \___   3° path, no 300 m floor
   ~~~~~~~~~/\~~~~~~~~/\~~~~~~~~~~~~~~\___====
                                  |<-3.1 NM->|
```

## Concerns

- **The plan is never changed in silence.** A raised path can enter airspace or cloud. The planned
  and the raised altitude are both shown.
- **VNAV only descends.** With a floor, the aircraft can be below the path. The guidance must say
  so, but no climb is commanded to a coupled autopilot without a decision (D4).
- **The grid ends.** The terrain in memory reaches about 54 NM north and south of the aircraft, less
  east and west. Farther along the route the path is unknown until the aircraft gets closer, and
  is shown as unknown.
- **No obstacles.** Masts, cables and wind turbines are not in the grid.
- **GPS height.** `Waypoint.Ele` is commented as pressure altitude in the code and used as MSL by
  VNAV, against the GPS altitude. It must be MSL everywhere, and the comment corrected.
- **Runway data.** The list has one heading and length per field, no thresholds. A final built on it
  can be beside the real one.

## Steps

| # | Step | Where |
|---|---|---|
| 1 | Class of each waypoint, and the path with its floor, as pure functions with tests | `main/`, using `terrainWindow` |
| 2 | Publish the path with the autopilot status; the rectangles draw it | `main/autopilot.go`, `synthview.js` |
| 3 | VNAV and `$PGRMH` follow it, with the `TERRAIN` and `NO TERRAIN` states on the HSI | `vnavSolution()`, `hsi.js` |
| 4 | Runway target: new waypoint field, sent by the AP button, own minimum and accuracy limits | `Waypoint`, `rb-radar-altimeter` |
| 5 | Requirements and hazard analysis, before step 3 is released | `requirements/`, `docs/certification/fha.md` |

Steps 1 and 2 only change what is drawn. From step 3 the output to a G5 or an autopilot changes.

## Owner's proposal and simulation (2026-12-28)

**Proposed by the owner.** Where it differs from the sections above, this is the newer proposal:

1. One 3° path to the exact destination, passing 1000 ft at 3.14 NM (1000 ft / tan 3°).
2. The terrain check along the path comes later, and makes the whole path safer.
3. The pink rectangles show the exact path, without the 300 m floor.
4. The same 3.14 NM for any destination.
5. To join a circuit, the traffic pattern page sends three points: base, final, threshold.

**How it was simulated.** 151 runs, 147 of them circuits: a simple aircraft model (25° bank at
most, 1 Hz guidance) steered by the daemon's own `autopilotRoutine()`. "Today" also uses the real
`vnavSolution()`; the proposed descent is a prototype. Terrain: 556 airfields, 652 runway ends,
4000 random pairs of fields 20 to 80 NM apart, on the 0.01° grid. The last 1 NM is not judged,
because the grid is too coarse there.

| Checked | Today | Proposed |
|---|---|---|
| Straight-in, guidance ends at | 1100 ft | 200 ft (the limit chosen for the run) |
| Three-point circuit, height on final | level at 500 ft: **no descent guidance on final** | 3° to 200 ft |
| Any direction, 10 NM out: path through terrain | 13 % | **21 %** |
| Straight final to a runway, from 10 NM: through terrain | not offered | 18 % |
| Three-point circuit, 1 NM final: through terrain | not offered | **10 %**; 612 of 652 ends have a clear side |
| Rectangles, 3500 ft above the higher field: through terrain | 33 % | 50 % with today's straight slope, **27 %** drawn level and then 3° down |

**Findings**

- **Length of the final:** (3.14 NM − side distance) / 2, so 1.22 NM for a 0.7 NM circuit. The
  descent then starts abeam the threshold, as pilots are taught, at 1000 ft.
- **Speed:** with 1.25 NM of final, the aircraft is lined up 1.06 NM out at 80 kt. At 100 kt with
  15 kt of tailwind on base it is lined up only 0.26 NM out, below the 200 ft limit.
- **Corners:** a waypoint is reached 500 m early, so the turns cut the corners, the real path is
  shorter, and the aircraft must descend at about 700 ft/min for a while instead of 425.
- **Intermediate points:** today's VNAV stops 100 ft above each one. The path must be computed on
  the distance left along the whole route, not point by point.

## Decided and built (2026-12-28)

The owner decided, after the simulation:

| # | Decision | What it means |
|---|---|---|
| 1 | One 3° path for **every** destination, runway or not | `arrivalAglFt` and `arrivalOffsetNM` are removed. The path passes 1000 ft at 3.14 NM and ends on the point |
| 2 | **All** the guidance is sent out, the descent too | `$PGRMH` carries the descent to a G5 or a coupled autopilot, down to the destination |
| 3 | Guidance continues to **0 ft** | No 100 ft end of cue, no 200 ft minimum. The last waypoint is flown to until it is abeam, not left 500 m before |
| 4 | Rectangles on the exact path | `guidance.minAglMeters` is removed. Drawn level, then 3° down, as VNAV steers |
| 5 | The circuit is three points: base, final, threshold | Sent by the AP button of `rb-radar-altimeter` |

Built the same day, not yet flown nor tried on a unit: `vnavRouteTarget()` and `vnavSolution()` in
`main/autopilot.go`, `generateGuidanceElevations()` in `synthview.js`, the simulator service, and
the AP button. Bug #268 is fixed with it: after an external navigator is lost, no descent is guided,
because its destination has no altitude. The limits table above describes the code before this change.

**What this accepts until the terrain check exists:** a direct-to from a random direction guides
through the terrain in about 1 case out of 5 (21 % from 10 NM out, 13 % before), and the
rectangles are drawn inside the hillside there. The independent terrain alerts are unchanged, but
they are silent within 2 NM and 500 ft of a field.

**Still open**

| # | Question | Proposed |
|---|---|---|
| O1 | The 300 m floor along the route, with the ending point rule above | On the roadmap (owner). Steps 1 to 3 above |
| O2 | Margin over the terrain inside 3.1 NM | To be measured on real approaches before choosing |
| O3 | Aircraft below the floor | Show `MIN ALT` and the altitude; no climb sent to a coupled autopilot |
| O4 | GPS height near the ground: the 30 m accuracy limit is loose for the last 300 ft | A stricter limit near the destination |
| O5 | Requirements and hazard analysis for a descent sent to 0 ft | Hazard row FHA-AP-2 written 2026-12-30, requirements RB-HLR-NAV-010 to -060 on 2026-12-31, for what is built. The severity is proposed. A terrain check needs its own requirements when it is built |

## Done when

- No point of a guided path is below the terrain + 300 m, except inside 3.1 NM of an ending
  point. Checked on the 4000 pairs and the 36 directions above.
- The rectangles, the HSI and `$PGRMH` give the same altitude at the same place.
- A route with a low middle point, a point without altitude, and a route leaving the grid each have
  a test.
- The recorded flights replay with no false `TERRAIN` on the approaches flown.

## Related

- [nmea-navigation-output.md](../integration/nmea-navigation-output.md) section 6, the VNAV model
- [terrain-alerts.md](terrain-alerts.md), the independent terrain warnings
- [terrain-elevations.md](../terrain-elevations.md), the grid and its limits
- [hsi-autopilot-ux.md](hsi-autopilot-ux.md), the HSI and the VFR approach scales
