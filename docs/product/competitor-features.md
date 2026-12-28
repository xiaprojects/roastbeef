# Competitor Feature Comparison and Implementation Priorities

Status: 2026-10-31, with partner coverage and the agreed next features; RB-01 column and
priorities re-checked against the tree on 2026-12-24 (competitor cells not re-verified). Owner: xiaprojects.
The RB-01 column is checked against this repository; competitor cells come from the sources at
the end, and cells marked **?** could not be confirmed. Re-check a competitor cell against that
vendor's current pilot's guide before using it in marketing.

**Question this answers:** which features do pilots get from the EFIS products RB-01 competes
with that RB-01 lacks, who covers each one, and in what order should we build the ones that
fall to RB-01?

The website review of 2026-10-11 (`www.rbavionics.com` project: legal footer, prices,
downloads, spec tables) compared the *sites*. This file compares the *products*.

## Competitors

| Column | Product | Why it is here |
|---|---|---|
| **G3X** | Garmin G3X Touch | The market reference for experimental and light-sport panels. |
| **SkyView** | Dynon SkyView HDX | The other big integrated system. Advanced Flight Systems, in the website review, sells SkyView-based panels and is covered here. |
| **MGL** | MGL Avionics iEFIS | Integrated EFIS/EMS/autopilot, strong in Europe and the ultralight class. |
| **Kanardia** | Kanardia Nesis | European ultralight EFIS/EMS, the closest peer in price and class. |
| **Stratux** | Stratux (upstream) | Open-source baseline that RB-01 forks; a traffic receiver for EFB apps, not a display. |

GRT (HXr, Horizon) was in the website review but is left out: GRT sells for experimental
aircraft only, mainly in the US, and its current feature set could not be confirmed.

## Parity: what RB-01 already matches

RB-01 already offers what the EFIS competitors list as their core, so these are not gaps:
attitude, airspeed, altimeter, VSI and turn-slip instruments with AHRS failure flags, turn-rate
trend, QNH readout and heading bug (`web/RB-01/plates/attitude.html`); synthetic vision with
TAWS colouring and a magenta pathway (`synthview`); HSI; moving map with a terrain-colour
overlay (`map`); GPX routes, direct-to and nearest with VNAV guidance to an external autopilot
(`main/autopilot.go`, `$GPRMB` / `$PGRMH`); wind and magnetic variation
(`services/windestimator.js`, `services/variation.js`); EMS and EGT pages (`ems`, `emsegt`,
`main/ems.go`); com radio control (`main/radio.go`, KRT2-compatible `$PMRRC`); checklists,
timers, Hobbs meter; camera page; switchboard for actuators; slave displays (RB-09 via
`$RBATT`/`$RBAIR`, RB-02); flight data logging with GPX/KML/CSV export; OTA updates.

## Re-check of 2026-12-24

What the rows below still call "uncommitted" is in HEAD now: bank, overspeed, low speed and
selected-altitude callouts (#233), terrain flight phases (#229), radar altimeter support (#232).
New since the last check:

| Feature | RB-01 now | State |
|---|---|---|
| Comparing redundant sensors (miscompare) | `quorum` package, per-device sources (#246, [sensor-quorum.md](../tech-debt/sensor-quorum.md)) | drives the source selection since #250; no labels on the instruments yet, not on the bench or flown |
| Remote attitude and magnetometer node | RB-11 as a source (#238, #244) | bench |
| GNSS and antenna diagnostics | addon page (#237), GPS status on the home page (#243) | built |
| Pilot decides which flights go to the cloud | per-flight switch (#245) | built. **Cockpit audio does not follow it yet** |
| External navigator lost: internal autopilot takes over | #230 | built, checked live with EasyVFR on the desk |

The main gap is no longer missing features but missing flights: ranks 1 to 6 are built and none
has a flight report. Next, in order: the flight checks, the open safety notes of
[flight-20261212](../tech-debt/flight-20261212/README.md), then rank 7 (fuel computer).

## How each gap is covered

RB-01 does not build every gap itself. Each one falls to one of these:

- **Partner app.** RB-01 is a partner of EasyVFR 4, and any Android navigator that implements
  the features can take the same role. The partner app covers airspace alerts, offline
  airspace, aeronautical map data, the obstacle database, weight and balance, flight plan and
  EFB, and IFR coupled approaches. RB-01 feeds the app over GDL90 and NMEA (position, pressure
  altitude, attitude, traffic) and follows its route through `$GPRMB` over UDP
  (`main/autopilotudp.go`).
- **Autopilot integration.** Autopilots are supported through Garmin (CAN or NMEA) and
  Dynon. RB-01 already sends route and VNAV guidance as `$GPRMB` / `$PGRMH`.
- **RB-01.** Everything else is built in RB-01 and ranked under
  [Implementation priorities](#implementation-priorities).

## Feature matrix: gaps and differentiators

✓ has it · ◐ partial, or needs an extra module · ✗ does not have it · ? not confirmed

### Where RB-01 is behind

| Feature | G3X | SkyView | MGL | Kanardia | Stratux | RB-01 today | Covered by |
|---|---|---|---|---|---|---|---|
| Voice callouts (altitude, bank, speed arcs, engine limits) | ✓ | ✓ | ✓ | ? | ✗ | ◐ engine limits are alerts (rbvoice rules in `main/ems.go`, icing in `main/icing.go`); rbvoice speaks every alert's `Tts`. Bank, overspeed, low speed and selected-altitude callouts built 2026-12-17 as rules, uncommitted, not flown; the four rules still to go into rbvoice (`docs/tech-debt/voice-alerts.md` step 4). The old Italian callout texts left `alertsMapping.json` in `ad26f670` | **RB-01** |
| Engine limit alerts | ✓ | ✓ | ✓ | ? | ✗ | ✓ every alerting rbvoice rule raises a yellow or red alert (oil, EGT, CHT, spreads, RPM, battery, undervoltage, cabin air, icing); most still say the generic "engine parameter" text, own voices are step 2 of `voice-alerts.md` | **RB-01** |
| Engine-out glide help (glide range ring, best field in reach) | ✓ Smart Glide, ring accounts for terrain | ? | ? | ? | ✗ | ◐ glide range on the map and the synthetic view, terrain and wind corrected; GLIDE list of airfields in reach, best arrival first, one-tap direct-to (`docs/glide-range.md`). No engine-out detection, no automatic activation | **RB-01** |
| Spoken terrain alerts ("terrain ahead") | ✓ | ? | ✓ TAWS | ? | ✗ | ◐ `main/terrain.go` announces caution and warning along the predicted path, on by default since 2026-11-24, with recorded voices in English and Italian; flight phase hold uncommitted (2026-12-12). No status chip or manual inhibit yet (`docs/tech-debt/terrain-alerts.md`) | **RB-01** |
| Flight path marker | ✓ | ✓ | ? | ? | ✗ | ✓ built 2026-12-09, not flight-checked: attitude plate (GPS flight path angle, drift from the magnetometer heading) and synthetic view (`docs/flight-path-marker.md`) | **RB-01** |
| Airspeed and altitude trend vectors | ✓ | ✓ | ? | ? | ✗ | ✓ built 2026-12-09, not flight-checked: 6 s vectors on both tapes of the attitude plate, beside the turn-rate trend (`docs/flight-path-marker.md`) | **RB-01** |
| Selected altitude bug and altitude alerting | ✓ | ✓ | ? | ? | ✗ | ◐ built 2026-12-17, uncommitted, not flown: bug on the attitude plate's altitude tape (knob and touch), `ALTSEL` callout after capture | **RB-01** |
| Radar altimeter height callouts | ? | ? | ? | ? | ✗ | ◐ RB-01 side built 2026-12-15, uncommitted; addon in `../rb-radar-altimeter` (`docs/tech-debt/radar-altimeter.md`) | **RB-01** addon |
| Fuel computer (flow, endurance, range ring) | ✓ | ✓ | ✓ | ? | ✗ | ✗ the EMS data has fuel level and pressure but no fuel flow | **RB-01** |
| AOA indication and stall warning | ✓ | ✓ | ✓ | ? | ✗ | ✗ no AOA sensor; a "Stallo" callout text exists | **RB-01** (needs an AOA probe) |
| Airspace alerts (proximity, penetration) | ✓ | ? | ? | ? | ✗ | ✗ | **Partner app** |
| Offline airspace and aeronautical map data | ✓ | ✓ | ✓ | ✓ | ✗ | ◐ openAIP map tiles fetched online; MBTiles layers work offline | **Partner app** |
| Obstacle database | ✓ | ? | ? | ? | ✗ | ✗ | **Partner app** |
| Weight and balance | ✓ | ? | ? | ? | ✗ | ✗ | **Partner app** |
| Flight plan and EFB | ✓ Garmin Pilot | ? | ? | ? | — | ◐ GPX import; follows an EFB's `$GPRMB` over UDP (`main/autopilotudp.go`) | **Partner app** |
| IFR coupled approaches | ✓ with IFR navigator | ✓ | ? | ? | ✗ | ✗ | **Partner app** |
| Autopilot servos with level button and envelope protection | ✓ ESP | ✓ | ✓ built-in, MGL servos | ◐ separate product | ✗ | ◐ guidance to an external autopilot | **Autopilot integration:** Garmin (CAN / NMEA), Dynon |
| ADS-B Out / transponder control | ✓ | ✓ | ? | ? | ✗ | ✗ OGN transmit via T-Beam only | Out of scope |

### Where RB-01 is ahead

| Feature | G3X | SkyView | MGL | Kanardia | Stratux | RB-01 today |
|---|---|---|---|---|---|---|
| ADS-B 1090 and UAT receivers built in | ◐ separate module | ◐ SV-ADSB-472 module | ? | ? | ✓ | ✓ |
| FLARM / OGN traffic built in | ◐ via FLARM's TIS adapter | ? | ? | ? | ✓ | ✓ `ogn-rx-eu`, OGN transmit via T-Beam |
| AIS vessel traffic | ✗ | ✗ | ? | ? | ✓ | ✓ `rtl-ais` |
| Any browser or tablet as a display, GDL90 to EFB apps | ◐ via Garmin Pilot | ? | ? | ? | ✓ | ✓ |
| Open source (AGPL-3 and commercial), price | ✗ | ✗ | ✗ | ✗ | ✓ free | ✓ RB-01 €2,500 |

## Implementation priorities

Only the gaps that fall to RB-01. Ranking rule, in order: **safety value** for a supplemental
display (RB-SYS-SYS-010/020: the pilot is told, not left to notice); **market expectation**
(every EFIS competitor has it); **cost**, lowest when the data and assets are already in
RB-01; **no new hardware**.

| Rank | Feature | Why | Already in RB-01 | Work | Effort | Priority |
|---|---|---|---|---|---|---|
| 1 | **Voice callouts wired to events**, engine limit alerts included | Standard on G3X, SkyView and MGL. Ranks 2 and 3 speak through it. | **Engine limits done** (rules in `main/ems.go`, icing); rule `hysteresis` / `repeatSeconds`, grouped rows gated by the Switchboard flags (2026-12-15). **Built 2026-12-17, uncommitted:** `BANK`, `OVERSPEED`, `LOWSPEED`, `ALTSEL` probes, rows and voices (`voice-alerts.md` step 4) | Open: the four rules in `../rbvoice` with the test aircraft's real limits, the flight test, own voices for the engine rows (steps 1–2), 500/1000 ft AGL callouts | S | **P1** |
| 2 | **Engine-out glide help** | Garmin's headline safety feature (Smart Glide, a glide ring that accounts for terrain); none of the EU peers is confirmed to have it. | `db.airfields.json`, the elevations grid, `directToNearest`, wind estimator, `$GPRMB` guidance **Built 2026-11-23 to 2026-12-09, not flight-tested:** best-glide speed and ratio in `aircraft.json`; reach corrected for wind and terrain; glide ring on map and SV; "best field" list (Airfields plate, GLIDE); one-tap direct-to. **Open:** The test aircraft's real ratio and speed; engine-out detection to open the list by itself | M | **P1** |
| 3 | **Spoken terrain alerts** | G3X and MGL (TAWS) announce terrain. | **Step 1 built** (`main/terrain.go`, on by default since 2026-11-24); flight phase hold and GROUND built 2026-12-12, uncommitted | Open: status chip, manual inhibit, threat display (TER-210…260, TER-490); flight check. Obstacle alerts stay with the partner app | M | **P1** |
| 4 | Flight path marker | Standard on G3X and SkyView; the Oct 3 attitude gap list. | Drift angle, VS and GS | **Built 2026-12-09** on attitude and SV (RB-HLR-ATT-500…530); flight check open | S | P2 |
| 5 | Selected altitude bug and altitude alerting | Standard; pairs with the QNH readout already shipped. | Autopilot target altitude | **Built 2026-12-17** with rank 1, uncommitted: bug on the attitude plate's altitude tape posted as `selected_altitude_ft`, ±200 ft `ALTSEL` alert after capture. Open: synthetic view tapes | S | **P1** (moved up with rank 1) |
| 6 | Airspeed and altitude trend vectors | Standard; same pattern as the turn-rate trend. | `SixPackInstruments.js` turn trend | **Built 2026-12-09**: two 6-second trend bars (RB-HLR-SPD-240, RB-HLR-ALT-210), also on the synthetic view since 2026-12-10 (RB-HLR-SPD-260, RB-HLR-ALT-230); flight check open | S | P2 |
| 7 | Fuel computer | Every competitor with an EMS has one; range ring is a planning safety net. | Fuel level and pressure from the EMS | Fuel flow in `$RBEMS` (rb-ems-go, cross-repo), totaliser, endurance, range ring, fuel at destination | M | P2 |
| 8 | AOA and stall warning | G3X, SkyView, MGL. | Differential pressure sensor path in `main/airspeed.go` | Needs an AOA probe and a second pressure port: hardware first | L | P3 |

**Out of scope for now:** ADS-B Out and transponder control (a hardware product, not RB-01
software work).

**Next after the P1 ranks (2026-12-17):** flight checks of ranks 2, 4 and 6 and of the
terrain phase hold, then rank 7, which starts with fuel flow in `$RBEMS` in rb-ems-go.

**Not in this table:** internal quality work that is already under way, such as integrating
the INS AHRS engine.

## Decision

Agreed 2026-10-31: build **rank 1, voice callouts** first (engine limit alerts come with
them), then **rank 2, glide help** and **rank 3, terrain warnings**. Airspace alerts are not
built in RB-01: the partner app provides them.

## Sources

- Garmin G3X Touch Pilot's Guide 190-01754-00 (terrain alerts, glide range ring, weight and
  balance): <https://static.garmin.com/pumac/190-01754-00_y.pdf>
- Garmin Smart Glide on G3X Touch: <https://www.asdnews.com/news/aviation/2022/01/12/garmin-smart-glide-now-available-g3x-touch-flight-display-g5-electronic-flight-instrument-certified-aircraft>
- Garmin ESP-X for G3X: <https://www.kitplanes.com/garmin-brings-esp-x-to-experimental-and-light-sport-aircraft/>
- FLARM Garmin TIS interface: <https://shop.flarm.com/shop/garmin-tis-interface>
- Dynon order form 04/2026 (autopilot, ADS-B Out): <https://dynonavionics.com/downloads/order_form-042026.pdf>
- Dynon SkyView HDX IFR package: <https://avweb.com/aviation-news/dynon-expands-skyview-hdx-ifr-package/>
- MGL iEFIS (synthetic vision, TAWS, AOA, voice alerts, autopilot, video): <https://www.mglavionics.co.za/iEFIS.htm>
- Kanardia Nesis: <https://www.kanardia.eu/>, <https://www.airframer.com/product/1052-nesis>
- GRT, experimental only: <https://www.kitplanes.com/grand-rapids-hxr-debuts-at-snf/>
