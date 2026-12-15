# 8. FLARM inputs carry no traffic

**Owner question 2026-12-12 ("did we receive something after the protocol change?").**

## Two FLARM-side inputs, neither delivered traffic

| Port | Device | What arrived |
|---|---|---|
| `/dev/ttyACM1` 38400 (`FlarmSerialInDevice`) | T-Beam (CH9102, hub port 2) | Valid `$PFLAU` all day (`FLARM_In_receiving` 1 in every status row), RX = 0 in every row, no `$PFLAA`. Same as every flight since 11-28 |
| `serialout_nmea0` 9600, InputProtocol 0 (dump only) | device on nmea0 | `$GPGGA`, `$GPGLL`, `$GPRMC`, `$GPGSA`, `$PGRMZ`, 1 Hz, 3548 sets, no gaps within a boot. **No `$PFLAU` or `$PFLAA` at all** |

Observations on the nmea0 device (`serialout_nmea0.txt`):
- It is not RB's own output echoed back: RB writes `$PGRMZ,%d` (integer) and 5-decimal
  minutes, and this device writes `856.5` and 3-decimal minutes.
- Its `$GPGGA` altitude reads +125/+144/+138 ft (L1/L2/L3 medians) above RB's GPS MSL, and
  the geoid field is empty. It looks like ellipsoid height in the MSL field (geoid separation
  here is about +150 ft).
- Its `$PGRMZ` reads +192/+207/+209 ft above the G5 pressure altitude. RB treats `$PGRMZ` as
  standard-pressure altitude (`gps.go:1847`), so if this port is ever parsed for baro it
  would be about 200 ft high.

## To do
- Configure the nmea0 device to output FLARM sentences (FLARM data port `NMEAOUT`
  setting, to check against its manual), then set InputProtocol to parse it.
- T-Beam: still the radio/protocol/antenna side, as on 12-06.
- Decide whether `$PGRMZ` from this device may feed the baro chain at all.
