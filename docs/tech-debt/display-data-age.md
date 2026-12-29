# The displays do not check the age of the data

Status (2026-12-29): **not built**, future work (owner, 2026-12-29). Found while working on #313.

## Today

Each situation message has the times of its values, on the daemon's uptime clock. The RB-01 pages
use them only for the barometer:

| Data | How the pages decide it is not valid | Time in the message |
|---|---|---|
| Attitude, G, slip, turn rate, heading | the value is `3276.7` | `AHRSLastAttitudeTime`, not checked |
| Position, ground speed, track | `GPSFixQuality` is 0 | `GPSLastFixLocalTime`, not checked |
| Barometer | `BaroLastMeasurementTime` has not changed for 1 to 3 s (`situationBaro()`, `web/RB-01/services/servicesituation.js`) | checked |

So for attitude and GPS the pages rely on the daemon to mark old values. It does, in each source
and, for values it cannot read, in `main/situationcopy.go` (RB-HLR-SIT-240). If a fault in the
daemon left old values unmarked, the pages would show them as current: a frozen horizon looks like
level, steady flight (FHA-ATT-3).

## Proposal

The same check as for the barometer, as a second barrier. The browser's clock cannot be compared
with the daemon's, so the test is: the time in the message has not changed for longer than the
limit. 1 s for the attitude, 3 s for the GPS, the limits of the daemon.

## To settle first

- The pages get several attitude values from different sources: `AHRSLastAttitudeTime` is that of
  the horizon only. The load factor, the turn rate and the heading have no time of their own.
- A message that does not come at all. The check must also run without one, on a timer.
- The replay page and the simulator must send times that move.
- The airspeed has a time (`PitotLastMeasurementTime`) only from the internal sensor.

It needs its own issue, display tests (`test/display/`), and a requirement for the displays.
