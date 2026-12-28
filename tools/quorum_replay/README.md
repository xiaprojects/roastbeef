# Quorum replay

Replays recorded test aircraft flights for the sensor quorum,
[docs/tech-debt/sensor-quorum.md](../../docs/tech-debt/sensor-quorum.md) §5.3, and measures
the open points T1 (two-source tie-breaker), T2 (regime inhibits) and T4 (slow drift).

Status 2026-12-23: first run. The vote ran on an in-progress `quorum` package; its numbers
change when the package does.

## Run

```sh
S=<scratch dir>                                    # outputs are not kept in git
python3 -I tools/quorum_replay/extract.py $S       # test-data/*.sqlite -> $S/<flight>.csv
python3 -I tools/quorum_replay/stats.py -write-bias $S > /dev/null   # + <flight>.bias.csv
GOWORK=off go run ./tools/quorum_replay/vote $S            # -> <flight>.vote.csv
GOWORK=off go run ./tools/quorum_replay/vote -unbias $S    # -> <flight>.vote-unbiased.csv
python3 -I tools/quorum_replay/stats.py $S > $S/report.md  # all the tables below
```

The data is in `test-data/` (git-ignored). The databases are opened read-only
(`immutable=1`). The extraction takes 5 s and the vote takes a few seconds.

| File | Role |
|---|---|
| `extract.py` | One row per logged `mySituation` row (~1 Hz), one column per source and quantity; the flight list is `FLIGHTS` |
| `stats.py` | Pairwise statistics without the vote, the known faults (`FAULTS`), T1 and T4; reports the vote when its CSVs are present |
| `third.py` | A simulated third source, healthy or failing, and its report (§6) |
| `vote/main.go` | **The hook into the quorum package.** It feeds the series into `quorum.Voter.Step`, one step per row. Slots: 0 INT, 1 SER, 2 NET, 3 EST |

## What the recordings hold

Only what was logged is used. Nothing is reconstructed. The one exception is the 10-25
Kalman series, which is a replay of the existing `test/ahrs_kalman_replay.go` and is marked
as such.

| Source | Columns | Where it comes from |
|---|---|---|
| INT | `int_roll/pitch`, `int_mag`, `int_palt_ft` | Internal IMU only while `AHRSStatus` bit 1 (IMU in use) is set, plus `AHRSSource` empty or INTERNAL. Without bit 1, on 11-28 the daemon wrote a GPS pseudo-attitude, which is excluded. BMP while `BaroSourceType` = 1 |
| SER | `ser_roll/pitch`, `ser_palt_ft` | RB-02 `$RBATT`/`$RBAIR`, **only while it was the published source** (`AHRSSource` RB-SERIAL, `BaroSourceType` 6). The datalog keeps only the published attitude |
| NET | `net_*` | EFIS on CAN via `bridgefloat`, always logged; fresh if ≤ 1.5 s old (posts ~1 Hz, median age 0.5 s) |
| EST | `est_palt_ft` | ADS-B baro estimate (`BaroSourceType` 4) |
| GPS | `gps_*` | Track, MSL altitude, vertical speed; turn rate from track differences; bank = atan(V·ω/g) with V = EFIS TAS; flight path angle |

Airborne rows (GS > 40 kt) per flight and source:

| Flight | Airborne rows | UTC | INT att | SER att | NET att | INT BMP | SER baro | ADS-B est | NET baro |
|---|---|---|---|---|---|---|---|---|---|
| 20261025a | 2028 | 10:22:51-10:57:01 | 2028 | 0 | 2024 | 2028 | 0 | 0 | 2024 |
| 20261025b | 2210 | 13:40:39-14:18:16 | 2210 | 0 | 2206 | 2210 | 0 | 0 | 2206 |
| 20261128a | 1370 | 11:57:06-12:20:13 | 977 | 0 | 1367 | 793 | 0 | 577 | 1367 |
| 20261128b | 1719 | 14:26:46-14:55:48 | 678 | 0 | 1715 | 515 | 0 | 1204 | 1715 |
| 20261206a | 4106 | 10:20:47-11:31:23 | 920 | 0 | 4101 | 1927 | 0 | 1878 | 4101 |
| 20261206b | 3427 | 14:28:53-15:26:47 | 39 | 0 | 3421 | 3234 | 0 | 193 | 3421 |
| 20261212a | 1065 | 10:55:39-11:13:37 | 0 | 995 | 1065 | 932 | 133 | 0 | 1065 |
| 20261212b | 434 | 14:04:04-14:11:23 | 0 | 388 | 434 | 0 | 424 | 0 | 434 |
| 20261212c | 782 | 14:51:31-15:04:42 | 0 | 737 | 782 | 0 | 772 | 0 | 782 |

Not available, so not measured:

- **No row has three voters for one function.** INT and SER are never logged at the same
  time, and the baro sources are exclusive by `BaroSourceType`. Every comparison here is
  **two sources against each other**, so the replay can say nothing about isolation. A
  three-source replay needs a datalog of every source, not only the published one.
- **Airspeed**: `IndicatedAirSpeed` is the EFIS `ias_mps` relayed by `/bridge/float`
  (`AirspeedConnected` 0 on every flight), so there is one source and no pair.
- **Heading**: NET `heading_deg` is the RB magnetometer mirrored by mag-can-bridge, so INT
  vs NET heading is **not independent**: the differences come from the EFIS tilting the same
  vector with its own attitude. On 12-12 there is no RB magnetometer, and the RB-02 yaw
  (`AHRSGyroHeading`) is not logged as valid, so NET is the only heading.
- **Load factor** is not extracted, so the 3 g / 0 g inhibit of T2 is not measured. The
  aerobatic regime stands in for it.
- **1 Hz rows** are one instantaneous sample per second (datalog), so turns and aerobatics
  overstate the disagreement (aliasing). The latency term uses the logged ages.

## Regimes

Applied in this order, from the EFIS attitude (else INT, else SER):

| Regime | Rule |
|---|---|
| ground | GS < 40 kt |
| aerobatic | \|roll\| > 60° or \|pitch\| > 30°, plus 10 s either side |
| turn | \|roll\| > 15° or \|GPS turn rate\| > 3°/s |
| cruise | the rest |

## Results

Thresholds are the §3.3 defaults: down-vector angle 6°, pitch 5°, heading 6°, altitude
200 ft, set after 2 s, clear after 5 s. The known fault windows and the degraded periods
(12-06 10:22-10:37, 11-28 12:02-12:13:40 and 14:35-14:38:20) are taken out of the nuisance
counts, with 60 s either side.

### 1. Alignment offset dominates the horizon

Clean-cruise median pitch difference against the EFIS:

| Pair | Pitch offset per flight |
|---|---|
| INT − NET | −5.0, −4.2 (10-25); −3.3, −2.3 (11-28); −1.3, −3.1 (12-06, few rows) |
| SER − NET | −5.2, −4.8, −4.2 (12-12) |
| INT BMP − NET baro | +86, +92 (10-25); +46, +53 (11-28) ft |
| SER baro − NET baro | +34, +31, +46 ft |

The default 5° pitch threshold is about where these offsets sit. As logged, the INT-NET and
SER-NET horizons are over threshold **27-42 % of clean cruise**, which is 53 and 37 debounced
events. **With the offset removed and the latency term applied, that drops to 1 event each
in cruise.** The quorum therefore needs each source aligned first: caging, or a per-source
pitch offset. Without that, the Garmin pitch value cannot be used on the test aircraft. This is a
finding for the plan, not a threshold to tune.

### 2. Nuisance per regime (T2)

Pairwise, debounced, offset removed, latency term on. Events per hour:

| Pair | ground | cruise | turn | aerobatic |
|---|---|---|---|---|
| horizon INT-NET | 37.2 | **0.8** | 59.0 | 129.7 |
| horizon SER-NET | 7.0 | **2.3** | 70.6 | (24 rows) |
| heading INT mag-NET (dependent) | 35.4 | 18.5 | 101.2 | 145.9 |
| baro INT BMP-NET | 4.7 | **0.0** | 0.0 | 0.0 |
| baro SER-NET | 0.0 | 3.6 | (114 rows) | (106 rows, 31 % over) |
| baro ADS-B est-NET | 0.0 | 0.0 | 0.0 | (57 rows) |

The latency term alone cuts the INT-NET cruise events from 53 to 29 and the SER-NET ones
from 37 to 22, as logged.

The vote (quorum package, airborne, faults excluded), in episodes per hour:

| Function | As logged | Offsets removed |
|---|---|---|
| Horizon (1.78 h compared) | 45.0 | 15.7 |
| Heading (1.36 h) | 38.4 | 25.1 |
| Baro (2.52 h) | 4.0 | 2.0 |

Reading for T2: cruise is quiet once aligned. Turns and aerobatics produce most episodes,
and on 1 Hz data part of that is sampling. The heading compare is noisy in every regime
even though both values come from the same magnetometer. That supports the §3.5 rule and an
in-bank heading inhibit. On the ground the horizon compare is noisy at 37/h, as is taxiing
with the tailwheel. A ground inhibit for the horizon too is worth measuring.

### 3. Known faults

Pairwise, raw thresholds. T1 counts the rows where the GPS reference sides with the good
source. For a single-source heading, it counts the rows where GPS shows the source wrong by
more than 30°. The baro GPS reference uses a GPS-minus-pressure offset fixed from the first
120 airborne rows where the baro sources agree within 200 ft, as an AutoQNH set after
takeoff and then held.

| Fault | Max diff | Detected (pair) | Detected (vote, offsets removed) | T1 right / wrong / unusable |
|---|---|---|---|---|
| 12-12 L2 NET heading 155-169° off (no RB mag) | — | no compare (one heading source) | no compare | **433 / 0 / 0**, GPS track 157° away |
| 12-12 L3 NET heading 60-86° off | — | no compare | no compare | **781 / 0 / 0**, 77° away |
| 12-12 L2 RB-02 in aerobatics | 68° | already set as the figure began | already set | 33 / 13 / 23 |
| 12-12 L3 RB-02 wingover 14:52:06 | 99° | already set | 8 s | 12 / 2 / 9 |
| 12-12 L3 RB-02 wrong after return 14:52:17-50 | 58° | 3 s | **not compared**: 2 rows (see below) | **32 / 0 / 0** |
| 12-12 L1 BMP frozen 4283 ft | 3039 ft | 20 s | 51 s | **910 / 0 / 38** |
| 12-06 F1 internal attitude wrong, valid | 102° | 2 s | 2 s | **283 / 3 / 0** |
| 12-06 F1 BMP frozen 5184 ft | 708 ft | 70 s (aircraft level near the frozen value) | 70 s | 944 / 62 / 0 |
| 12-06 F2 BMP frozen 2798 ft | 2733 ft | before the window | already set | 3074 / 40 / 199 |
| 11-28 F2 BMP reset → roll −163° | 163° | 4 s | 4 s | **28 / 0 / 0** |
| 11-28 F2 BMP reset → 9389 ft | 5081 ft | 4 s | 4 s | 26 / 0 / 2 |
| 11-28 F1 mag spikes 12:10-12:13 | 16.5° | 28 s | 28 s (not detected as logged) | 99 / 94 / 0 |

Notes:

- **"Wrong after return" is not compared by the vote** because RB-02 reappears in the log
  only when it becomes the published source again. The voter then holds it for
  `SettleSec` (30 s), which covers the whole 33 s fault. In the daemon the voter would see
  RB-02 throughout, so this is a replay artefact. It still raises a question for the
  package: **if a source's own gaps restart the settle time, a source that returns wrong is
  hidden for 30 s.** The 12-12 `$RBATT` gaps were 1-3 s.
- The frozen-BMP faults are found by difference, not by freezing. The pair diverges only as
  fast as the aircraft climbs or descends, which took 20-70 s here. The frozen detector
  (§3.6) needs another source that moves; in level flight nothing moves.

### 4. T1: a GPS tie-breaker

- **Baro: decisive.** With the post-takeoff offset, GPS altitude sided with the good source in
  96-100 % of fault rows, and 94 % in the 12-06 F1 case.
- **Heading, gross errors: decisive.** The 12-12 NET heading was 77-157° off the track. A
  one-source "heading vs GPS track > 30°" check would have flagged every row. It is the only
  check that could have caught that fault, since no second heading existed.
- **Heading, small errors: useless.** With the 11-28 spikes of 10-23°, GPS track picked the
  right source in 99 rows and the wrong one in 94. Crab angle is the same size as the error.
- **Horizon: good for gross errors in steady flight** (283/3 and 28/0 for the internal faults,
  32/0 after the RB-02 return). It is weak during aerobatics (33/13/23 and 12/2/9), where the
  coordinated-turn bank is wrong.
- **Not measured: how often GPS would pick the wrong source in normal flight.** Without truth,
  only the fault windows can be scored.

### 5. T4: slow drift

Every logged fault is a **step** (the internal attitude, the BMP reset, the mag spikes) or
grows as fast as the aircraft's own vertical speed (frozen BMP, 2-45 ft/s). None is a slow
drift.

The one slow drift is the **10-25 morning Kalman pitch drift**, which is **replayed, not
logged** (Kalman never ran in flight). It comes from `test/ahrs_kalman_replay.go` with
`-sensorlog test-data/sensors_20261025_115800.csv` (the 20 Hz log of that flight, 10:15-10:58Z)
and `-settings test-data/stratux-20261025.conf`, goflying v1.2.2 defaults. The values are
Kalman minus EFIS pitch, wings within 15°:

| Minutes from session start | 20 | 24 | 28 | 31 | 34 | 35 | 37 |
|---|---|---|---|---|---|---|---|
| Median difference | −1.5° | −3.2° | −4.6° | −6.4° | −9.2° | −14.0° | −17.7° |

- Slope: **−0.012°/s over minutes 20-37** (−0.007°/s over minutes 25-31), so about 0.4-0.7° a minute.
- Threshold 5° on the offset-corrected difference: set at **minute 30.7**.
- Kalman's own validity flag drops at **minute 29.45**, before the comparator.
- T4 predictor (60 s linear fit, alert when the difference plus 60 s of slope passes 5°):
  first real alert at **minute 28.4**, 2.3 min earlier than the threshold.
- The same predictor on Simple against the EFIS over the whole flight: **2 alerts**,
  which would be nuisances. There is also an edge alert at minute 20.0, where the fit
  starts.

So on the one drift on record the predictor gains about 2 minutes and costs about 2
nuisances a flight, and the filter's own monitor beat both.

### 6. A simulated third source (2026-12-24)

`third.py` adds SIM to the two recorded sources; its header has the commands. SIM is the EFIS plus
its own noise and slow bias, so **it sides with the EFIS**: these numbers say how the vote behaves,
not how three independent sensors agree. Rows are 1 Hz, which overstates turns and aerobatics.

Four runs: as logged; each flight's **own** best offsets, which nobody knows in advance; **one set**
for all flights, what `Quorum_Offsets` can hold (values in the plan §5.7, table from
`stats.py -write-bias`); and the set from the **other days**, what an earlier measurement would have
given. The RB-02 flew one day, so there the last column has no offset for it.

SIM healthy, airborne, the known real faults left out. Isolations of a real source per hour:

| | Hours | As logged | Own | One set | Other days |
|---|---|---|---|---|---|
| Horizon, cruise | 1.55 | INT 5.8, SER 1.9 | INT 0.6, SER 0.6 | SER 0.6 | INT 0.6, SER 1.9 |
| Horizon, turn | 0.21 | INT 24.0, SER 4.8 | INT 14.4, SER 19.2 | INT 14.4, SER 19.2 | INT 14.4, SER 4.8 |
| Horizon, time isolated | | INT 25.4 %, SER 16.1 % | INT 5.2 %, SER 3.9 % | **INT 5.0 %, SER 3.9 %** | INT 5.2 %, SER 16.1 % |
| Baro, cruise | 2.26 | NET 0.9, SER 0.9 | NET 0.9, SER 0.4 | NET 0.9, SER 0.4 | EST 0.9, NET 0.9, SER 0.9 |
| Baro, turn | 0.24 | none | SER 4.1 | SER 4.1 | none |
| Baro, time isolated | | under 1 % | under 1 % | under 1 % | EST 8.5 % |

Aerobatics are 0.02-0.03 h, too short for a rate. A source that is isolated for long is isolated
fewer times: compare the time, not only the count.

SIM failing for 60 s every 4 minutes, one set of offsets:

| Fault | Horizon | Baro | A real source isolated during it |
|---|---|---|---|
| Step, 20° roll / 600 ft | 7 of 7, 2 s median, 4 s worst | 12 of 12, 2 s, 2 s | 0 |
| Frozen | 10 of 10, 5 s, 26 s | 14 of 14, 5 s, 32 s | 0 |
| Drift, 0.3°/s / 15 ft/s | 10 of 10, 23 s, 52 s | 12 of 12, 16 s, 18 s | 0 |

As logged, a horizon fault was missed twice in 27 (one frozen, one drift). With the other days'
offsets, one horizon drift of 28 and three baro faults of 38 were missed.

Earlier numbers of the same day removed the pitch offset only, not the roll.

Cost of the vote on the development PC (i7-5557U): 8-9 µs for the vote, 14 µs for a whole step with
three sources, five times a second, below 0.01 % of a core. Not measured on the Pi.

## Next

- Rerun when the quorum package settles. Check whether `SettleSec` restarts after a short
  gap (§3 note above).
- For a real three-source replay, the datalog needs every source logged each row (INT, SER,
  NET), not only the published one. That is a daemon change, outside this tool.
- Add the EFIS load factor (`accel_vert_mps2`) to measure the 3 g / 0 g inhibit (T2).
