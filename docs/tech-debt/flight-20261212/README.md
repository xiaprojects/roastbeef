# Still open from the 2026-12-12 flights

**Status: re-checked against HEAD (7990245b) on 2026-12-24.** Closed notes are deleted; they stay in
git: `git show 3cf43ee7:docs/tech-debt/flight-20261212/<file>`.

Data: `test-data/20261212/` (git-ignored): 4 flight logs, journal, `serialout_nmea0.txt` (FLARM
port) and `serialout_nmea1.txt` (RB-02). Build on the aircraft: `b13da4bd`-dirty (2026-12-08),
without the stale-barometer fix #228.

| Leg | Times (UTC) | Route |
|---|---|---|
| L1 | 10:55:37–11:13:45 | Montemelino (PGMAG) → Delfina, Trevi (PG25) |
| L2 | 14:04:02–14:12:13 | Delfina → Foligno (LIAF), low-level aerobatics 14:04:50–14:06 |
| L3 | 14:51:28–15:04:54 | Foligno → Montemelino, wingover 14:51:53 |

Configuration that day: internal AHRS and barometer unplugged (the board still answered on the
bus in L1). Attitude and baro came from the RB-02 (`RB-SERIAL`), with the EFIS/G5 (`NETWORK`)
as backup. Priority `INTERNAL, RB-SERIAL, NETWORK`.

Airfield DB note: `db.airfields.json` names Delfina "Aviosuperficie Delfina, PGTRE, IT-0387";
the owner's code is PG25 (Trevi).

## Open

| # | Item | Weight | State 2026-12-24 |
|---|---|---|---|
| 3 | [EFIS heading used while wrong](03-network-heading-validity.md) | **safety** | open, narrower: only `AHRSGyroHeading` is affected now |
| 4 | [RB-02 attitude: cross-check and return after fail-over](04-rb02-attitude-crosscheck.md) | **safety** | open; the quorum (#246) drives the source selection since #250, not flown; with two sources it only reports |
| 5 | [RB-02 feed gaps of 1–3 s](05-rbatt-feed-gaps.md) | availability | open; the dump file still has no receive time (postponed 2026-12-30), so the next flight cannot explain them either |
| 6 | [Attitude and baro source alerts and status](06-source-alert-text.md) | clarity | open |
| 7 | [VOR dongle on tail hub port 4 drops](07-tail-hub-port4-sdr.md) | hardware | open, a hand job on the aircraft; rb-vor now detects a dead dongle and retries (rb-vor #8), not tried on this fault |
| 8 | [FLARM inputs carry no traffic](08-flarm-inputs.md) | function | open, device configuration |
| 10 | [Log hygiene](10-log-hygiene.md) | maintenance | open, none of the five rows is done |
| 2 | [External guidance on the HSI and autopilot](02-ils-autopilot-external-source.md) | function | built (#230); bench, flight and a requirement open |

Suggested order: 3, 6, then 5 step 1 (timestamps, postponed 2026-12-30), then 4 with
the quorum's phase 4.

## Closed in code, flight check open

| # | Item | Closed by | Still to see in flight |
|---|---|---|---|
| 1 | One speaker per alert | #229 f3f134ff, RB-HLR-ALR-350, `test_alerts.py` | an alert is spoken once, no chime under the voice |
| 9 | Terrain flight phase flaps | #229 f3f134ff, `TestTerrainPhaseFollowsTheFlight` | `Terrain_Phase` steady on the ground and in aerobatics |
| — | Barometer frozen at 4283 ft in L1 | #228, goflying v1.2.2 | needs deploying on the aircraft |

Left over from note 1, still open: an OAT probe glitch of 3–20 s is spoken as "engine data
lost" at danger level, and rbvoice spoke 13 probe alerts in a row in L1. Text and level need
the owner's choice; see [voice-alerts.md](../voice-alerts.md).
