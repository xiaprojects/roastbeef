# 2. ILS procedures with the HSI and autopilot on an external source

**Raised by the owner, 2026-12-12. Built 2026-12-12 with the lost alert, uncommitted; run live on the dev box with EasyVFR, not on the bench, not flown.**

## What happened
The ILS procedure (#226) on the HSI and autopilot pages did not engage while the attitude
source was external (RB-02 / EFIS), with the internal AHRS unplugged.

Owner, 2026-12-12: the missing feature is that **external guidance received on the UDP NMEA
forwarder** (EasyVFR `$GPRMB`) does not show its target on the HSI. The internal autopilot shall
engage with the external source too, whatever the AHRS source; the external destination is
already taken; the internal autopilot's NMEA sentences are written only when the external
source disappears.

## Facts from the log
- While RB-02 (`RB-SERIAL`) is active, RB has **no heading**: the RB-02 yaw is published as
  Invalid (`applyRBATT`). AHRSMagHeading was valid in 0 of 760 (L2) and 0 of 1066 (L3)
  rows.
- During `NETWORK` windows the heading was valid but wrong (item 3).
- rb-vor was not working (wrong RTL-SDR identifier after the dongle swap), although
  LOC 110.95 / GS 330.65 were tuned at 14:55:01Z and 14:56:21Z (L3).

## Cause (code review)
1. **The engage path needs no heading and no attitude source.** The HSI (`hsiNavFromAutopilot`,
   `plates/js/hsi.js`) is track-up from `GPSTrueCourse` and needs only a GPS fix, a fresh
   `/autopilot` status, `Active`, `GPRMB.Status` A and a `LegCourse`. So the RB-02 / EFIS
   attitude was not the cause.
2. **An external `$GPRMB` disengaged the autopilot.** `parseAndManageGPRMB`
   (`main/autopilotudp.go`) set `Active = false` on every sentence (that was how the internal
   autopilot was kept from writing), and the HSI draws `NO NAV` when not `Active`.
3. **No leg course.** `$GPRMB` carries none, so `LegCourse` stayed 0.
4. **No status without `Autopilot_Enabled`**: the loop broadcast only with that setting on.
5. **No take-over.** The comment said the waypoints were stored "to switch on internal AP in
   case of timeout", but no timeout existed: after the external source went silent the internal
   autopilot stayed off.

## Built (2026-12-12)
- `parseAndManageGPRMB`: sets `Active`, the new `AutopilotStatus.External`, the time of the
  sentence, and `LegCourse` from `legCourseFromGPRMB()`: bearing + asin(sin(xtk/R) / sin(dist/R)),
  `$GPRMB` alone (EasyVFR's `$GPAPB` marks true bearings M). On the EasyVFR sample it gives
  341.8°, its `$GPAPB` says 342.
- `main/autopilot.go`: the loop is `autopilotStep()`. While external is live (3 s,
  `AUTOPILOT_EXTERNAL_TIMEOUT`, the HSI's stale time) it computes and writes nothing and
  broadcasts the external solution, even with `Autopilot_Enabled` off. After 3 s of silence
  (`autopilotExternalCheck`): `Autopilot_Enabled` on → the internal autopilot flies the external
  destination as a direct-to from where the last sentence found the aircraft and starts writing;
  off → disengaged, the HSI parks. An external sentence that lands during an internal pass wins.
- **External guidance lost alert** (owner, 2026-12-12): event type 30
  `EVENT_TYPE_AUTOPILOT_EXTERNAL_LOST`, rows in `alertsMapping.json` (en-US "External navigation
  lost", it-IT "Navigazione esterna persa", icon warning, sound `generic_warning`: no recorded
  voice yet; rbvoice speaks the row text). Title says what happens next:
  `External nav lost: RB direct to SANSEPOLCRO` or `External nav lost: autopilot off`. Raised
  once per loss, on the 3 s timeout.
- **Waypoint names after the take-over** (owner, 2026-12-12): RB's own `$GPRMB`/`$GPAPB`/`$GPBOD`
  name the waypoints as the external device did (`FIX` → `SANSEPOLCRO`), not `001`/`002`.
  Only for a list that came from the external source (`namesFromExternal`, cleared by
  `POST /autopilot`): a pilot's GPX names carry commas (`LIQQ Serristori, 866ft`) and keep the
  numbers. `nmeaWaypointId()` falls back to the number for a name with an NMEA delimiter
  (`, * $ ! \ ^ ~`) or non-ASCII.
- **Cross-track `-0.00` fixed** (found in the replay): on the leg's origin, where every
  take-over starts, the cross-track is −0 and RB sent `$GPRMB,A,-0.00,L,…` (also `$GPAPB`,
  `$GPXTE`). The unsigned fields now go through `math.Abs`.
- HSI: source label `EXT` instead of `GPS` when `External` (all three hosts).
- Docs: `docs/http-api.md` `ws://…/autopilot` (`External`).

Tests: `TestNmeaWaypointId`, `TestAutopilotPostClearsExternalNames`,
`TestCrossTrackNeverNegativeZero`, `TestLegCourseFromGPRMB`, `TestExternalGPRMBEngagesTheHSI` (invalid heading set, both
alert titles, one alert per loss; fails on the old `Active = false`); `make check` green. `test_hsi_nav.py` 93/93 (89 + the external
check on hsi and autopilot at 480 and 1280; on the HEAD `hsi.js` 89/93, the 4 new ones fail).

Live run on the dev box (2026-12-12): real daemon, u-blox 7 fix (7 sats), real EasyVFR UDP
relayed 25 s on / 12 s off / 15 s on. While live: `/autopilot` Active + External, dest
SANSEPOLCRO, LegCourse 0.3; the NMEA out on :2000 carried only EasyVFR's sentences. 2.5 s into
the silence: the alert `External nav lost: RB direct to SANSEPOLCRO`, `Tts` "External navigation
lost", and RB's own `$GPRMB`/`$GPAPB` (dest `002`) once a second. EasyVFR back: its sentences
won on the first datagram, RB's stopped. A second alert when the relay ended.
Names and `-0.00`: checked the same way with the recorded EasyVFR datagrams replayed and the GPS
fed as NMEA on TCP :30011 (the u-blox and the tablet had gone): RB's own sentences read
`$GPRMB,A,0.00,L,FIX,SANSEPOLCRO`, `$GPBOD,0.3,T,,M,SANSEPOLCRO`.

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

## Open
- Not on the bench with EasyVFR, not flown.
- No recorded voice for the alert: `generic_warning` plays on the display.
- Requirements: no RB-HLR-ALR entry for type 30 yet (another change is editing that file).
- STOP AP while external is live lasts until the next sentence (≤ 1 s).
- VNAV from the external `$PGRMH` is not read (EasyVFR sent field 3 as −999).
- RB still needs its own GPS fix for the HSI (`NO GPS` otherwise), external or not.
- rb-vor LOC/GS (VOR addon HSI) is a separate path, item 7 and the dongle identifier.
