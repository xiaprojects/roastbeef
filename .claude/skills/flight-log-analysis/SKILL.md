---
name: flight-log-analysis
description: Analyse a real RB-01 flight or bench session from its datalog SQLite, journal, stratux.log, AHRSLog CSV and playback audio, and write up findings. Use when the owner drops a new test-data/<YYYYMMDD>/ folder, says "I flew today", asks why something misbehaved in flight (attitude, heading, airspeed, VOR, dongles, power, alerts, wind), or wants a replay fixture cut from a recording.
---

# Flight log analysis

## Where the data is

- New drops: `test-data/<YYYYMMDD>/` holds `flightlog-*.sqlite`, the journal export
  (`<YYYYMMDD>.txt`), `stratux.log*`, `chromium.log`, `stratux.conf`, `rb/` (aircraft config,
  `hobbsmeter.json`), `playback/` (radio WAVs) and `rb-vor/`. Older ones are in `~/Desktop/win10/`
  and `~/Desktop/<YYYYMMDD>/`.
- File mtimes are copy times. Order by the name, which is local time.
- A power-cut log keeps everything in `-wal`. **Open read-only without touching the files**:
  `sqlite3.connect('file:X.sqlite?immutable=1', uri=True)` (use `readonly_shm=1` when a `-wal` is
  present). Plain `mode=ro` still rewrites `-shm`.
- Sessions with CHT near ambient are ground or bench runs. The legs are in `rb/hobbsmeter.json`.

## Schema (main/datalog.go)

`timestamp` (clock per row, `StartupID`), `mySituation` (~1 Hz, the daemon sends 10 Hz),
`status` (~30 s), `traffic`, `es_messages` (raw 1090 JSON, which also holds own-ship loopback),
`ems` and `bridgefloat` (long format: `Clock, SensorName, SensorValue`), `alerts`, `settings`
(usually empty, take it from `stratux.conf`). Since 2026-12-24 also `quorum`, `quorum_source`
and `remote_sensor` (~1 s): every attitude/heading/baro/airspeed source compared, not only the
published one, with ready queries in `docs/tech-debt/sensor-quorum.md` §5.6. Join on `timestamp_id`. The autopilot plan is never
logged.

## Aircraft facts that flip conclusions

Facts about one aircraft (its installation, wiring, sensor offsets, how it is flown) are private:
keep them in memory, never in this file. Read the aircraft data quirks memory first. In general:

- Extreme pitch or roll that every source agrees on can be real (aerobatics).
- `bridgefloat` is the external EFIS/air-data unit. Check where its heading comes from: fed by
  RB's own magnetometer, it is not an independent reference. For truth use GPS velocity minus wind.
- An internal AHRS can read a constant offset against the external unit.
- OAT (MAX31856) and EGT (MAX31855) can glitch. A single 0.0 sample can raise an alert.
- Census the journal by boot id before blaming one USB dongle: the hub may be the fault.
- The status `Build` string is not always trustworthy.

## Method

1. List sessions: start/end, GPS-fix span, max ground speed, `StartupID` count (restarts).
2. Find the takeoff/landing windows and the airfields, then work only inside the window asked about.
3. Cross-check every claim against a second source: GPS against baro against external unit, and
   journal against sqlite.
4. Give numbers with times in UTC (`HH:MM:SSZ`), place and phase of flight.
5. Say what is proven and what is only consistent. A flight-only behaviour is not ticked from a
   bench test.

## Writing it up

- Save a `flight-<YYYYMMDD>-findings` memory: flights (times, route), each finding with
  evidence, what was fixed (and whether it is committed), and what is still open. Link the aircraft
  quirks memory and the previous flight's findings.
- Never rewrite a recording in place. If one must be patched (for example a backfill), keep the
  originals in a `pre-<what>-backup/` folder beside it and say so.
- To cut a display-test fixture: `test/display/flightlog.py extract`.
