# Improvements from the 2026-12-12 flights

**Status: recorded 2026-12-12, nothing built.** Data: `test-data/20261212/` (git-ignored):
4 flight logs, journal, `serialout_nmea0.txt` (FLARM port) and `serialout_nmea1.txt` (RB-02).
Build on the aircraft: `b13da4bd`-dirty (2026-12-08). It does not have the stale-barometer fix
#228.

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

| # | Item | Raised by | Weight |
|---|---|---|---|
| 1 | [One speaker per alert](01-alert-single-speaker.md) | owner | nuisance |
| 2 | [ILS with HSI and autopilot on an external source](02-ils-autopilot-external-source.md) (built, uncommitted) | owner | function |
| 3 | [EFIS heading used while wrong](03-network-heading-validity.md) | log | **safety** |
| 4 | [RB-02 attitude: cross-check and return after fail-over](04-rb02-attitude-crosscheck.md) | log | **safety** |
| 5 | [RB-02 feed gaps of 1–3 s](05-rbatt-feed-gaps.md) | log | availability |
| 6 | [Attitude and baro source alerts and status](06-source-alert-text.md) | log | clarity |
| 7 | [VOR dongle on tail hub port 4 drops](07-tail-hub-port4-sdr.md) | log | hardware |
| 8 | [FLARM inputs carry no traffic](08-flarm-inputs.md) | owner question | function |
| 9 | [Terrain flight phase flaps](09-terrain-phase-flapping.md) (built, uncommitted) | log | quality |
| 10 | [Log hygiene](10-log-hygiene.md) | log | maintenance |

Not here because it is already fixed: the barometer frozen at 4283 ft in L1 (10:56–11:12Z,
1500–2900 ft off the G5, still the selected source). That is the stale-BMP bug, fixed in
#228 / goflying v1.2.2. It needs deploying.
