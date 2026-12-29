# GNSS diagnostics

What the RB-01 `gnssdiag` addon (`#/addons/gnssdiag`) could not show when it was first built,
because the daemon did not read it from the receiver: interference, antenna faults, spoofing,
integrity, dual frequency. What each needs, what is built and what is still open.

**Status: phase 1 built 2026-12-19, uncommitted. Tested against a simulated receiver, not yet on
the bench or the aircraft.** Phases 2 and 3 are open and need a receiver RB-01 does not have.

## 1. What was missing

NMEA, the only protocol the daemon read, does not carry most of this. u-blox receivers report it
in UBX, their binary protocol, on the same port. The daemon had UBX output switched off.

| # | Information | Receiver message | First protocol | RB-01 receiver (M8, 15.00) | State |
| --- | --- | --- | --- | --- | --- |
| 1 | Jamming: none / visible / critical | `MON-HW`, `MON-RF` from 27 | M8: 15 | yes | **built** |
| 2 | Narrow-band interference level, noise, AGC | same | same | yes | **built** |
| 3 | Antenna: OK / short / open, power | same | same | yes, see §4 | **built** |
| 4 | Firmware, module, protocol version | `MON-VER` | all | yes | **built** |
| 5 | Time to first fix | `NAV-STATUS` | all | yes | **built** |
| 6 | Spoofing indicated | `NAV-STATUS` | 18 | **no**: shown as "Not supported" | **built** |
| 7 | Integrity check (RAIM): passed, faulty satellite, expected error | NMEA `GBS` | M8: 15 | yes | **built** |
| 8 | Dual frequency: signals per band, L1 and L5 / L2 | `NAV-SIG` | 27 | no: single band | open, phase 2 |
| 9 | Protection levels (the bound on the error, as HPL / VPL) | `NAV-PL` | not in the M8 or M10 SPG 5.00 manual | no | open, phase 2 |
| 10 | Satellite health and ephemeris per satellite | `NAV-SAT` | 15 | yes | open, phase 3 |

Layouts are from u-blox UBX-13003221 R17 (M8) and UBX-20053845 R01 (M10 SPG 5.00). The u-blox 6
`MON-HW` (68 bytes) is from memory, not checked against its manual.

## 2. Phase 1, as built

| Part | Where |
| --- | --- |
| UBX output on for the UART, jamming monitor on (`CFG-ITFM`; `CFG-VALSET` too on u-blox 9 and 10), `GBS` once a second | `initGPSSerial`, `writeUbloxGenericCommands`, `writeUbloxDiagConfig` |
| UBX frames taken out of the serial stream before the NMEA parser | `ubxFilter`, `main/gnssdiag.go` |
| Polls every 2 s: `NAV-STATUS`, `MON-HW` or `MON-RF`; `MON-VER` until answered | `gnssDiagPoller` |
| `GNSS_` fields of `/status`, also logged in the `status` table of the flight log | `publishGNSSDiagnostics`, `docs/http-api.md` |
| DATA view: Interference, Integrity, Receiver. TREND: narrow-band interference. States INTERFERENCE, JAMMED, ANTENNA, SPOOFING | `web/RB-01/addons/js/gnssdiag.js` |

Design choices:

- **Nothing acts on it.** The position, its validity and accuracy are computed as before.
- **Silent alerts** (owner, 2026-12-19). The flight log's `status` table gets a row only every
  30 s, so a short burst could fall between two rows. Six faults therefore raise a quiet alert,
  type 0, listed and written to the `alerts` table, with no sound, balloon or voice: GNSS
  interference, GNSS jammed, GNSS antenna short, GNSS antenna open, GNSS spoofing, GNSS satellite
  faulty. An alert closes after 60 s without the fault, so one that comes and goes is one entry.
  A later episode is a new alert: the display sounds an old one that comes back.
- **The position comes first.** The filter only removes a frame with a known class, a length up to
  1024 bytes and a correct checksum. Anything else reaches the parser as before.
- **Only receivers configured as u-blox are polled.** Trackers, SiRF, network and "other" chips
  are not written to.
- **A silent report is not a good report.** Values older than 10 s read `--`.

Found on the way, and fixed because the diagnostics depend on it: with `GpsManualConfig`, or a
receiver on `/dev/serial0`, the baud detection parses a sentence and so adds the protocol flag to
`GPS_detected_type`. `initGPSSerial` compared the whole value and then skipped the u-blox
configuration. It now compares the type alone. Receivers found as `/dev/ublox6` to `/dev/ublox9`
were not affected. The same comparison in the HDOP accuracy estimate (GSA, only without GST)
is **not** changed: u-blox 9 and 10 there get the u-blox 8 factor.

Tests: `main/gnssdiag_test.go`; `test/integration/test_gnssdiag.py` (the real daemon with a
simulated M8 on a pseudo-terminal); `test/display/test_gnssdiag_addon.py` (the page).

## 3. To check on the bench, then in flight

| # | Check | Expected |
| --- | --- | --- |
| B1 | `GNSS_RF_AgeMs` in `/getStatus` | stays under about 3000. -1 means the receiver does not answer |
| B2 | Fix rate on the page, before and after this change | still 10 Hz |
| B3 | `GNSS_Jamming` | 1. A constant 0 means `CFG-ITFM` was not accepted: the receiver is a probable clone |
| B4 | RAIM check with 5 or more satellites | "Passed" with an error of a few metres |
| B5 | Unplug the antenna | tells whether this board can detect OPEN at all (§4) |
| F1 | Narrow-band level in the flight log against radio transmissions and the other RB units | gives the normal level for the test aircraft |

## 4. Limits

- **Antenna "OK" does not prove the antenna is connected.** Short and open detection need a
  supply-sensing circuit on the receiver board. Without it the receiver can keep reporting OK.
- **RAIM here is the receiver's own check, not a certified integrity monitor**, and gives no
  protection level. It needs at least 5 satellites.
- **"None" for spoofing means not detected**, not that the signals are genuine (u-blox manual).
- The limits for the narrow-band level (quiet below 50, interfering above 100) are those of
  `docs/hardware/gps-authenticity.md`, not a u-blox specification.
- The u-blox 9 and 10 paths follow the manual and are tested with constructed messages only.

## 5. Review after some flights

With `ReplayLog` on, from the flight log:

```sql
select Title, Event, Timestamp, TimestampEnd, ActiveSeconds from alerts where Title like 'GNSS%';
select max(GNSS_JammingCW), avg(GNSS_JammingCW), avg(GNSS_Noise), avg(GNSS_AGC) from status where GNSS_RF_AgeMs >= 0;
```

Then decide which of the six deserve a sound. The narrow-band level, noise and AGC are in the
`status` table only, one sample every 30 s.

## 6. Open phases

**Phase 2: dual frequency and protection levels.** Only with a receiver that has them.
`NAV-SIG` gives each signal's band, level and use: the list gets a second signal column and the
sky map can mark satellites used on both bands. `NAV-PL` needs the manual of the receiver chosen.

**Phase 3: satellite health.** `NAV-SAT` says which satellites are unhealthy and which have
orbit data. It explains why a received satellite is not used. It works on the present receiver
and costs about 300 bytes per poll.

## 7. Questions for the owner

| # | Question | Suggestion |
| --- | --- | --- |
| Q1 | Should jamming or an antenna fault raise an alert? | **Answered 2026-12-19:** a silent one, to review after some flights |
| Q2 | Is a dual-frequency receiver planned? | **Answered 2026-12-19:** yes, date not known. Phase 2 waits for it |
