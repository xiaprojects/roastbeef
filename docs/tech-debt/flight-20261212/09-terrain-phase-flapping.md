# 9. Terrain flight phase flaps

**Found in the 2026-12-12 log. Quality. Built 2026-12-12, uncommitted, not flown.**

## What happened
`Terrain_Phase` in the status rows (30 s apart) changes between `LANDING` and `TAKEOFF`
while parked (10:48–10:55Z at 0 kt, 14:11–14:13Z), and shows `LANDING` or `TAKEOFF` in the
middle of flight (14:05:27 `LANDING` at 889 ft AGL during aerobatics, 11:09:26–11:10:56
`TAKEOFF` at 500–900 ft AGL).

The three "Terrain ahead" warnings (11:09:16, 14:05:34, 14:06:44Z) came during fast descents
of 140–158 kt at roughly 900–1300 ft AGL. They look plausible, not nuisance.

## Improvement
Hysteresis on the phase (ground speed and AGL held for N s), and a `GROUND` phase when
parked. Check [terrain-alerts.md](../terrain-alerts.md) for which thresholds use the phase.

## Built (2026-12-12)
`classify()` in `main/terrain.go` now keeps the phase from one evaluation to the next:

- `GROUND` below the minimum ground speed (TER-020), where nothing is evaluated anyway.
- `TAKEOFF` in the box (5 NM, below 1000 ft above the nearest field) after `GROUND`, until
  the aircraft leaves the box. Turning back towards the field no longer makes it `LANDING`.
- `CRUISE` out of the box.
- `LANDING` in the box after `CRUISE`, or at the first classification in the air.

A change waits until every evaluation has called for it for 10 s (`TERRAIN_PHASE_HOLD`),
except leaving `GROUND` and the first classification, which are immediate so the takeoff
clearance applies from the first fix in the air. The range trend is gone.

AGL is not in the rule: parked on a weak fix (L4 log, 15:30Z, 6–7 satellites) the GPS put
the aircraft 0 to 530 ft above the cell, so it cannot tell parked from flying. Speed held
10 s is enough: the only slow run in the air in the four logs lasted 3 s (11:11:29Z).

Mirror of the rule over the four logs (1 Hz `mySituation` fixes, `db.airfields.json`):

| Log | Changes, range trend | Changes, new rule |
|---|---|---|
| 10:48 (L1) | 108 | 9 |
| 14:00 (L2, aerobatics) | 56 | 7 |
| 14:48 (L3) | 60 | 5 |
| 15:30 (parked) | 299 | 1 (`GROUND`) |

What remains in L1 and L2 are real crossings of the box's 1000 ft edge around Delfina, each
phase lasting 12 s or more. Test: `TestTerrainPhaseFollowsTheFlight`. Docs:
[terrain-alerts.md](../terrain-alerts.md) Flight phases and "Where it departs",
[http-api.md](../../http-api.md).
