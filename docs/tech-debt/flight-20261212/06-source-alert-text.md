# 6. Attitude and baro source alerts and status

**Found in the 2026-12-12 log. Clarity. Not built.**

## What happened
- Every fail-over from `RB-SERIAL` to `NETWORK` raised "AHRS: INTERNAL lost, attitude from
  NETWORK", although `INTERNAL` had been lost since boot and it was the RB-02 that failed.
  The same holds for "Baro: INTERNAL lost, pressure altitude from NETWORK".
- Each switch and each return raises an alert: 45 attitude/baro source alerts over 3 legs
  (L1 23, L2 10, L3 12, returns included).
- `/status` showed `AttitudeSerialIn_connected = 0` while `AttitudeSerialIn_receiving = 1` all
  day, because the RB-02 comes in on a serial output port (`serialout_nmea1`, InputProtocol 1),
  not on `AttitudeSerialInDevice`.

## Improvement
- Alert text names the source that was lost and the one now in use: "AHRS: RB-SERIAL lost,
  attitude from NETWORK".
- One alert per loss, and the return closes it, rather than a new raise for each.
- `AttitudeSerialIn_connected` true when any `$RBATT` port is open.
