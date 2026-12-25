# 2. ILS procedures with the HSI and autopilot on an external source

**Built and committed (#230, c5756bd8, 2026-12-13). Checked live on the dev box with EasyVFR.
Not on the bench, not flown.** Only the open part and the captured frames are kept here. The
cause, the design and the test record:
`git show 3cf43ee7:docs/tech-debt/flight-20261212/02-ils-autopilot-external-source.md`.

What it does now: an external `$GPRMB` engages the HSI (`External`, label `EXT`). After 3 s of
silence the internal autopilot takes over to the same destination, or disengages, with the
"External navigation lost" alert (type 30).

## Open
- Bench run with EasyVFR, then a flight.
- No RB-HLR-ALR requirement for alert type 30 (re-checked 2026-12-24: none in `requirements/`).
- No recorded voice for the alert: `generic_warning` plays on the display.
- STOP AP while external is live lasts until the next sentence (≤ 1 s).
- VNAV from the external `$PGRMH` is not read (EasyVFR sent field 3 as −999).
- RB still needs its own GPS fix for the HSI (`NO GPS` otherwise), external or not.
- Not tried: a route with several legs, and a descent.

## EasyVFR frames (captured 2026-12-12, 78 s, parked)
One datagram a second (0.85–0.98 s apart), always the same six sentences:
`$GPRMC`, `$GPVTG`, `$GPRMB`, `$GPAPB`, `$PGRMH`, `$GPGGA` (`$P3IGGA` of the older sample is gone).
EasyVFR also went quiet once for about 40 s with no action here (app in background?): that is
an alert now.

| Sentence | What it carries | Use |
|---|---|---|
| `$GPRMB` | Direct-to: origin `FIX`, full names (`SANSEPOLCRO`, 11 characters), true bearing | Used |
| `$GPAPB` | `000,M` while `$GPRMB` says 0.3 true and the variation is 4.1 E: **true values labelled M** | Not used, confirmed right |
| `$PGRMH` | Field 7 = EasyVFR's desired track, true, whole degrees (341 on the old sample, our derived 341.8; 0/4/5 for the three direct-tos). Field 3 −999 = no VNAV, else 0. Field 6 (HAT) 1000 / 1300 on the ground: not a terrain height. Field 8 0 (no next leg on a direct-to) | DTK could cross-check `LegCourse`; VNAV and HAT not trustworthy |
| `$GPRMC` / `$GPVTG` | **Magnetic variation 4.1 E** (VTG 355.9 M for 0.0 T) | RB has no variation today (`$GPAPB`/`$GPBOD` send true only): it could take it from here |
| `$GPGGA` | Quality 3, 0 satellites, HDOP 0, geoid −150 m: synthetic | Not a GPS backup; position agrees with the RB u-blox within ~5 m |

Not tried: a route with several legs (does `$GPRMB` then name the origin waypoint, and `$PGRMH`
field 8 the next leg?), and a descent (field 3).
