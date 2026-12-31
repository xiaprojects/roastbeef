# RB-01 display tests

Automated tests that drive the **real** RB-01 HMI in a real Chromium, with a fake
Stratux backend behind it. No GPS, no SDR, no Go daemon, no aircraft.

```sh
cd test/display
./run.py                  # every test file
./run.py synthview        # just test_synthview.py
./run.py -k               # keep going after a failure
```

Screenshots land in `test/display/shots/` (git-ignored).

## Why it is written this way

**Zero required dependencies.** Python 3 and a `chrome`/`chromium` on `PATH`,
nothing else. No node, no npm, no pip, no Selenium, no Playwright. This matches
the rest of `web/`, which deliberately has no build step, and it means the tests
run on a Pi as-is. `cdp.py` speaks just enough of the WebSocket protocol and the
Chrome DevTools Protocol to drive the browser. Pillow is *optional*: the pixel
diff uses it when present and otherwise falls back to a small standard-library
PNG decoder that gives the same count about 7x slower (`apt install python3-pil`
on a Pi if `settle()` feels sluggish).

**The HMI's only inputs are static files and the service WebSockets.** So
`rbserver.py` serves `web/` and fakes `/situation`, `/traffic`, `/autopilot` and
friends. Every scenario is therefore exact and repeatable: you say where the
aircraft is and what the flight plan is, rather than waiting for one.

**A recording carries no flight plan.** `main/datalog.go` logs mySituation,
traffic, ems, bridgefloat and status - never the autopilot - so a log holds the
path *flown* and never the route *programmed*. `test_guidance.py` closes that
gap by deriving the plan from the track itself (`flightpath.waypoints()`), which
also gives the test its sharpest assertion: the route came from this very
flight, so the aircraft must fly down the middle of its own tunnel. Douglas-
Peucker bounds how far a dropped sample sits from the chord that replaced it, so
the tolerance is a guarantee rather than a guess - on the committed track, 0.5 NM
keeps 21 waypoints and the worst error to 877 m of the 926 m allowed. Measured
offsets on the display come out at 183-369 m; displacing the plan by 4 km pushes
them to ~3500 m and the test fails, which is how it was checked.

**Tracks are committed as JSON, recordings are not.** No `.sqlite` under
`test-data/` is tracked - the useful ones are 98-133 MB - so
`python3 flightlog.py path <log.sqlite>` writes the ground track to
`fixtures/<log>.path.json` (579 samples at 5 s, 171 KB, one readable line each).
`FlightPath` replays it through the same sockets, so no test that uses it needs
a recording present.

**Real flights replay through the same sockets.** The daemon's SQLite flight
log (`main/datalog.go`) stores the very structs it broadcasts, so
`flightlog.py` reads one back and `Replay` pushes it down the fake sockets on
the log's own clock. `test-data/flightlog-sample.sqlite` is three minutes of a
real flight - take-off, climb, a 250° turn, ~20 targets, engine data.

**The REST answers come from a real aircraft.** `capture.py` GETs every
endpoint the HMI reads from an installed RB-01 and stores the answers in
`fixtures/rb01-device.json`; `rbserver.py` serves that by default. So
`/getSettings`, `/getEMS`, `/resources`, `/updates/available`, the aircraft's
own `settings/*.json` and the rest are what the plates see in the aircraft,
not hand-typed placeholders. Constructor arguments (`settings=`, `status=`,
`settings_overrides=`) still take precedence, and `device=None` turns it off.

## Files

| File | Role |
|---|---|
| `cdp.py` | Minimal Chrome DevTools Protocol client: launch/attach, `eval`, `wait`, `screenshot`, `click`, `key`, console + error capture |
| `rbserver.py` | Fake Stratux: static `web/`, REST stubs, and the service WebSockets with scripted pushes; `Replay` drives a recorded flight through them. Settings writes (`/setSettings`, `settings/*.json`) are applied and served back, so a form can be driven round-trip |
| `flightlog.py` | Reads a `datalog.go` SQLite flight log back as socket frames; CLI `info` and `extract` (cut a fixture out of a full flight) |
| `simulator.py` | Serves the working tree with simulated or live data behind it: `./simulator.py [log]`, `--idle`, `--device URL [--write]` |
| `simpanel.html` | The `/sim/` control page: situation sliders, replay start/step/stop, a traffic target |
| `test_simulator.py` | The `/sim` API and proxy mode, against a stand-in aircraft; no browser needed |
| `capture.py` | Snapshots the GET endpoints of a real RB-01 (default `http://192.168.10.1`) into `fixtures/rb01-device.json`; GET only, secrets blanked, identifying values listed |
| `fixtures/rb01-device.json` | The aircraft's answers: 24 REST endpoints plus the `settings/*.json` files that differ from the repo's |
| `plates.py` | `Display` (boot, navigate, `fly`, `replay`, `settle`, `shot`) and pixel diffing |
| `test_plates.py` | Every plate loads, binds live data, and logs no errors |
| `test_instruments.py` | Instruments track their data source and settle when it is constant |
| `test_turnslip.py` | Turn coordinator: standard rate (3 °/s) on the "2 MIN." mark (18.8°, measured from `TurnSlip.png`), linear, pegged at twice standard rate, wings level on an Invalid rate, redraws on the turn rate alone, pivot on the dial's centre |
| `test_controls.py` | Presses every `ng-click` control on every screen: reachable by touch, and does not throw |
| `test_keypad.py` | Drives the hardware knob on every screen, walks the configured navigation order, and checks the real keys change nothing on the pages with nothing to operate (sixpack, speed, attitude, turnslip, variometer, ems, emsegt) |
| `test_keypad_service.py` | The keypad service through real key presses (Chromium and the `/keypad` socket): PREV, TAP, NEXT reach the plate on every route at each shape, in the navigation list or not; unmapped keys do nothing; swipe and direct keys still change page; typing in a field is not a keypad key; a mapped arrow does not scroll; a `keypad.json` missing a list does not throw. `docs/tech-debt/keypad-page-navigation.md` phase 0a |
| `test_keypad_radio.py` | The radio plate driven by the knob alone, through real key presses: every stop in order (MHz, kHz, SWITCH FREQ., VOL, SQL per radio, then each recording), TAP on SWITCH FREQ. swaps as a touch does, stop at both ends, TAP in edit mode posts what a touch posts, TAP on a recording plays that one, focus kept across a radio or playback refresh, the sidebar copy never moves or posts, and every stop on the glass at 480x480 to 1280x800 |
| `test_keypad_checklist.py` | The checklist plate driven by the knob alone, through real key presses: every row once across the sections, stop at both ends, TAP cycles the status and posts what a choice in the row's list posts, one row lit on a checklist saved with no knob place or with two, the knob's place never saved, the row kept across a visit to another page, every row on the glass at 480x480 to 1280x800 |
| `test_keypad_map.py` | The map plate: PREV / NEXT zoom out / in one whole level through real key presses and the `/keypad` socket, about the middle, from a pinched fractional level, stopping at 2 (or the widest the view allows) and 18; quick clicks count; TAP changes nothing; the arrows do not pan the map after a touch; no listener left by the last visit |
| `test_keypad_switchboard.py` | The switchboard plate on the shared knob helper (`js/keypadfocus.js`), through real key presses: no tile focused on entry and a TAP then runs nothing, every tile once in order, stop at both ends, TAP runs the tile as a touch does, the focus kept when the tile is redrawn with the daemon's answer, nothing run from another page, no listener left by the last visit, every tile on the glass at 480x480 to 1280x800 |
| `test_keypad_altimeter.py` | The altimeter plate: PREV / NEXT set the QNH -1 / +1 hPa with AUTO off and TAP turns AUTO on, through real key presses and the `/keypad` socket, at 480x480 and at 1280x800 (not in that navigation list); the needle and the AUTO label follow with the baro altitude unchanged; the pilot's QNH holds over new frames; the pilot QNH stops at 850 and 1100 hPa, and a step from an AUTO value outside that range lands on the limit; the knob matches the touch zones; the altimeter inside the sixpack stays inert |
| `test_keypad_gmeter.py` | The G-meter plate: TAP (key, Enter, `/keypad` socket) posts one `/resetGMeter` as the centre touch zone does and the restarted Max and Min show; PREV and NEXT post nothing; no reset from the altimeter or the sixpack; no listener left by the last visit; 480x480 and 1280x800 |
| `test_home_gps_tile.py` | The home page's GPS tile: satellites tracked/seen from `/status`, red until a 3D fix (GGA quality 1 or 2 and no GSA saying 2D, `GPSFixMode`), red on dead reckoning and when the fix is lost, live on a status change |
| `test_keypad_home.py` | The home page as a knob launcher: each tile that opens a page is a stop, left then right, on `#/` and `#/aircraft`; TAP opens each tile's page as a touch does; shared helper checks (`keypadtest.py`) and every stop on the glass |
| `test_logbook.py` | The Logbook plate (Hobbs meter flight log): opened from the Propeller and Engine tiles, one row per flight newest first, airfield names or coordinates, h:mm and the total, a broken entry, IN FLIGHT only on the newest unclosed flight (NO LANDING after a power cut), details on touch and TAP, the knob walk, live reload on a `HobbsTimeMinutes` change, every row on the 480x480 glass, the empty log |
| `test_timers.py` | Timers: STOP holds the value, also 25 minutes later and after another timer is deleted; a stopped countdown never turns red; a running one does (issue #281) |
| `test_keypad_timers.py` | Timers on the helper: START/STOP, mode, -5, +5 (running countdown only), DELETE last per timer, then Create; TAP posts what a touch posts; DELETE and Create through the fake's DELETE and PUT; on the glass, the first delete button included |
| `test_keypad_vor.py` | The VOR addon: TO/FROM and the search; with the list open OFF and each station, the knob starting afresh; TAP tunes (vorfreq) and closes the list; OFF posts 0 |
| `test_keypad_radar.py` | The radar: PREV / NEXT step the range 2 to 40 NM as Ra- / Ra+ (RadarRange); TAP switches to the altitude band, ±500 to ±50000 ft as Alt- / Alt+ (RadarLimits), and back; the turned label is outlined after the first key; the sidebar copy does not move |
| `test_keypad_alerts.py` | The alerts list: each row, TAP plays its sound as a touch on the row; a new alert above keeps the knob on its alert |
| `test_keypad_synthview.py` | The synthetic view: PREV / NEXT orbit 10 degrees (the MediaTrack keys too), TAP back to the pilot's view |
| `test_keypad_camera.py` | The camera plate: headings, the type list as an adjust stop while editing, the create buttons; text typed into a field stays there; SAVE saves |
| `test_keypad_resources.py` | Resources: with an image shown PREV / NEXT step images and TAP returns to the list; on the list TAP shows a row |
| `test_keypad_voice.py` | The voice plate: PRIMARIO, SECONDARIO, DISPLAY, Enable Audio as touches |
| `test_keypad_heading.py` | The heading plate: TAP cycles the source GPS > GYRO > MAG as the centre touch zone, PREV / NEXT inert |
| `test_keypad_magnetometer.py` | The magnetometer addon (added to `/addons`): seven stops, RESET last but one and armed by a first TAP, deleted by a second; CONFIG opens and closes; on the glass |
| `test_keypad_charts.py` | Charts: the chart list as an adjust stop (one reload per change, no Chart.js canvas error), KML, GPX, CSV through their buttons |
| `test_keypad_ota.py` | OTA: each addon row is a stop and TAP opens it; INSTALL and UPDATE are not stops; the RB-11 section lists the packages of `/updates/remote?model=RB-11`, newest first, with no action |
| `test_keypad_settings.py` | The settings addon: text, digits, arrows and Enter typed into its fields stay there and reach no keypad listener |
| `test_keypad_airfields.py` | Airfields, written against the old model and kept through the move onto the helper: rows walked in order, TAP sets a direct-to the lit row and opens the HSI as a touch does; on the helper no direct-to on entry and the sort toggle first |
| `test_keypad_autopilot.py` | The autopilot on the helper: stops HSI, HOME, the plan's waypoints, the airfields, nothing else; TAP on the HSI turns the approach direction 1 degree a click until the next TAP; TAP on HOME or a row flies direct to it, as a touch does, and the knob lands on the HSI |
| `test_keypad_hsi.py` | The HSI's own knob: course -5 / +5 degrees a click, TAP back to the track, at 480x480 and 1280x800 |
| `test_alerts.py` | The alert balloon at exactly 480x480 and 1280x800: colours, shape, one line, 10 s close, click to hide. The state of each alert in the Alerts list, and the alarm replayed when an alert comes back |
| `test_bars.py` | The top and bottom bars (`docs/tech-debt/top-bottom-bars.md`, T1 to T11) at exactly 480x480, 1280x800 and 1024x600: never drawn on the round panel, shown by the FABs and hidden by their own key, the plate area they reserve, the page outside the navigation list kept, the soft keys, the SIXPACK/3D, MAP/AUTOPILOT and EMS/EGT cycles, the QNH, ETA, timer, CPU and battery readings under the keys, and their menu level, the `softkey` event with the bar hidden, the status values and `---`, the ALERTS count and lamp, one row with nothing cut at both side panels open, and no listener left behind |
| `test_radio.py` | The radio plate: what the spinner and keypad post, by driver (kHz padding, wrap inside the MHz, the VOR band on an SDR), and the Enabled switch: nothing else on the plate changes the flag, it can be pressed on every panel and is on the round glass, with the fullest heading. The SDR's volume and squelch, shown by a button in the heading: every step by a real mouse press, the daemon's reply, along the whole of each slider on every panel. The reply on the digits, RX, DUAL and the knob |
| `test_vor.py` | The VOR addon's list: OFF posts `vorfreq` 0 and a station its frequency, and every corner of the word OFF can be pressed on all five panels and is on the round glass |
| `test_vor_hsi.py` | The VOR plate in VOR mode against RB-VOR-IF v2.3 on all five panels: the word for every `vorstatus`, the station and channel under it (Pisa stays Pisa on the 112.10 Catania shares), SNR/SUB/AM, the TO/FROM button pressed with a real mouse (every corner pressable, on the round glass), the course pointer reading the radial FROM or +180 TO on the rose at track 000 and 090 with the 359/0 wrap, no pointer below `vorstatus` 4 (4.1) or after 3 s with no frame (4.2), and no deviation bar |
| `test_vor_listen.py` | Listening to the VOR (RBP-003, RB-VOR-IF v2.5) on all five panels: the switch only for a receiver that sends `voraudioactive`, what it posts, the word for each state, the published identifier in letters and Morse, and no word that says the station is identified |
| `test_vor_loc.py` | The VOR plate in localizer mode (RB-VOR-IF v2.3) on all five panels: the ILS list entry and its notice, the deviation bar drawn only at `locstatus` >= 4 with sense and scale, bar and status word never disagreeing, mode changes to and from a VOR, NO LOC from a receiver without `loc.enabled` |
| `test_vor_gs.py` | The glide slope (RB-VOR-IF v2.4) on all five panels: the LOC/GS label as the switch, only with `gsshared` 1 and no VOR, on the round glass and clear of the FABs, pressed with a real mouse to post `gsselect` 1 / 0, GS words and values instead of VOR OFF while GS is received alone, the diamonds drawn only at `gsstatus` >= 4 (+ = fly up = above, full scale 125 units, clamped), hidden in VOR mode and when lost, an echoed `gsselect` lighting the switch |
| `test_vor_heartbeat.py` | A VOR receiver that has died (RB-VOR-IF v2.6): NO DATA and no pointer, bar, marker or values 6 s after the last `vorheartbeat`; a steady signal that beats stays; OFF with nothing selected. No ILS name of the list covers the values, the status or the notice |
| `test_layout.py` | Every screen on all five panel geometries, checking nothing overflows |
| `test_settings.py` | The settings addon: every tab saves, and every body it posts is a key `/setSettings` knows with the type the daemon asserts; the Cloud tab (`GET /cloud/status`) checks on opening and on Check Now and shows only the masked token; its editor posts the aircraft name and a pasted token to `POST /cloud/config`, shows a refusal and empties the token box after a save |
| `test_synthview.py` | Terrain, traffic and the autopilot guidance tunnel |
| `projection_check.js` | `node projection_check.js`, no browser: the projected path (`js/projection.js`) against the table of RBP-017 at three latitudes, the turn rate across north and midnight, repeated and missing fixes, the limits 2.0 / 1.0 °/s, 30 / 35 kt and 3 s; the traffic: its end, each reason for no path, its age, the cut at the ring |
| `test_map_projection.py` | The projected path on the map: its ends, the pixels, a lost fix, messages that stop, the ground speed, `Projection_Minutes` and a daemon that does not answer, the minute marks at two zooms, the layer after a reload and its place, the settings field |
| `test_traffic_paths.py` | The projected paths of the traffic on the map and the radar: the end of three targets, each reason for no path alone, 5 s and 6 s, a target that stops, `Projection_Minutes`, the layer after a reload, the radar at 2 to 40 NM cut at the outer ring; a map opened again still has its symbols |
| `test_map_glide.py` | The glide range on the map (`js/glidereach.js`): the `bestGlide` parameters of `aircraft.json` with their defaults; on synthetic ground the reach in still air, by the wind triangle, a wind stronger than the airspeed, a ridge, the edge of the data, too low; over the real grid (Po plain, Alps) every radial against an oracle; the polygon drawn in magenta; ratio and `enabled` from the profile; the 'Glide range' layer switched off and remembered |
| `test_synthview_fault.py` | The 3D synthetic view without WebGL (at the start, or taken away later), off the terrain grid, or with `synthview.json`, `elevations.json` or the airfields failing: the text, live readouts, retries at a limited rate, coming back |
| `test_synthview_glide.py` | The glide range on the 3D synthetic view: the same reach as the map over the shared window (and the oracle), one dashed magenta curtain whose every foot vertex is `liftMeters` above the terrain mesh and every top `wallMeters` above it, styled by `synthview.json` `glideRange`, gone below the clearance and with `bestGlide.enabled` false |
| `test_synthview_traffic.py` | Traffic and own tubes on the 3D synthetic view: cells keep true proportions (`eastScale`, `unitsPerMeter`), targets at their true distance, pressure altitude shifted to MSL by GPS MSL minus pressure altitude, the predicted path's end point over `projection.seconds` for a climb, a descent, a 000 track and the own aircraft, both tubes resized on update, no path without a speed report |
| `test_settings_glide.py` | The Best Glide panel of the settings addon (Aircraft section): `aircraft.json` `bestGlide` shown with the glide range defaults where missing, speed and clearance hints in km/h and m, out-of-range ratio, speed and clearance blocking Save with the reason, the save posting numbers and booleans with the rest of the profile untouched, `window.aircraftData` refreshed, the reload, and the map's glide range following a saved ratio |
| `test_map_terrain.py` | The map's terrain overlay flown over Europe (Alps, Genoa, Po plain, the grid's north edge): ~2000 probes per view read back from the layer canvas and checked against the grid at the aircraft's altitude, the Terrain box in the layer switcher tapped off and on (and remembered on the next visit), the 3D mesh holding the same window and coloured by the same rule, the shared window around the aircraft (only its cells in memory) moved on both screens once the aircraft is past half way to its edge, and the downloads counted (none at all for the map with the overlay and the glide range off) |
| `test_map_traffic_age.py` | Traffic no longer heard fades on the map to 59 s and does not come back (#270): the opacity set, and the one drawn read back from the canvas; full strength when heard again; removed at the limit; AIS vessels keep theirs |
| `test_radar_limits.py` | The radar page opens with the saved `RadarRange` and `RadarLimits` (#271); while `/getSettings` has not answered or fails it shows '---', no traffic, saves nothing and asks again; a late answer does not undo a button |
| `test_flight_path_marker.py` | The flight path marker on the attitude plate: conformal with the horizon (1 % of the height a degree), the drift and bank, held grey at its limits, gone without a fix, an attitude or 30 kt, the no-heading form, never on the six-pack, and the synthview sprite at the tip of the predicted path. `docs/flight-path-marker.md` |
| `test_trend_vectors.py` | The 6 s speed and altitude trend vectors on the attitude tapes: the tip on the predicted value, blanked under 2 units / 100 fpm, pegged with an arrowhead, gated on a current barometer and a fix, inside the round panel |
| `test_pitch_ladder.py` | The attitude pitch ladder on the horizon's scale (read from the screenshot), labelled both sides, rolling with the horizon, the pitch true in a bank up to 150°, clipped round the symbol, none on the synthview overlay |
| `test_airfields_glide.py` | Engine-out glide help: `glideToPoint` / `glideFieldsInReach` against a Python march (flat, ridge, wind, elevation, real grid over Vercelli), the airfields plate's GLIDE list and arrival heights, the empty reasons, the knob and touch direct-to, the toggle on the round glass. `docs/glide-range.md` |
| `test_web_theme.py` | The Theme switch of the old web UI (`/index.html`): kept in each browser, dark until changed, never posted to the daemon, ignored by RB-01 |
| `test_weather_addon.py` | The METAR/TAF weather addon (added to `/addons`) on recorded aviationweather.gov reports (`fixtures/wx/`): the decoder (also `node wxcrosscheck.js`), the list, the reference station on the float bridge, the raw console lines, FIS-B reports on `/weather`, the detail page, offline, the OAT check, the knob, at 480x480 to 1280x800. `docs/tech-debt/metar-taf.md` |
| `test_web_interface.py` | The Stratux web interface, not the RB-01 display: the Spoken Alerts (TTS) switch, and the internet METARs and TAFs of the watch list on the weather page |
| `test_sensors_addon.py` | The sensors status addon (added to `/addons`) fed `/status` and `/situation` health fields by a daemon stand-in: the enabled lines in groups and order, state colours, the attitude source in use and the backups, receiver counters, a recovery, a STALE GPS, an older daemon without health fields, on the glass at every panel |
| `test_gnssdiag_addon.py` | The GNSS diagnostics addon (added to `/addons`) on the snapshot's satellites and the sensors suite's daemon stand-in: each verdict (OK, NO FIX, POOR, WEAK, DEAD RECKONING, STALE, NOT FOUND, INTERFERENCE, JAMMED, ANTENNA, SPOOFING), nothing old shown once the receiver is silent, a satellite's dot at its azimuth and elevation, the list and its filter, the numbers, the knob, every button pressable and the text on the glass at every panel |
| `test_airquality.py` | The air quality addon: seven gauges (AQI, eCO2, TVOC, BME680 CO estimate, RH, carburettor and airframe icing) through every sensor state and the `main/icing.go` EMS probes |
| `test_performance.py` | The performance addon: KPIs from `js/perfengine.js` and `settings/performance.json`, the reasons before a flight, a synthetic flight fed to the engine |
| `test_baro.py` | `BaroStatus` (ok, stale, none) from the barometer's age and source, and how the plates show a stale or missing barometer |
| `test_g5viewer.py` | The G5 Viewer addon (added to `/addons`): its vertical speed follows the variometer's source, and shows no value without one |
| `test_chevrons.py` | The unusual-attitude recovery chevrons on the attitude ball, their thresholds, hysteresis and declutter |
| `test_slipskid.py` | The slip/skid bar under the roll pointer: scale and sign shared with the ball and synthview |
| `test_variometer.py` | The vertical speed strip on the attitude plate: bar, digits, full scale, blanking; and the `BARO` / `GPS` source label on the strip and on the round gauge, at five panel sizes |
| `test_vspeeds.py` | The V-speeds of `aircraft.json` against the needle and the pointers, in three units and on the panel sizes; the scale beside the synthetic view's speed; the settings list and the button that fills the arcs. `test_vspeeds.py gauge red` runs only those parts. `node vspeeds_check.js` checks the functions without a browser |
| `test_speed_source.py` | GPS ground speed vs indicated airspeed: `SpeedKt` / `SpeedSource` and how the speed gauge, the tape and the top bar name it |
| `test_wind.py` | The wind estimator (airspeed fit and compass triangle) and the wind shown on the attitude plate |
| `test_variation.py` | Magnetic variation from the WMM grid, and the magnetometer addon aligning to the magnetic track with it |
| `test_heading.py` | The heading plate: a magnetic card from every heading source, the variation and the wind; the red X of MAG without a heading |
| `test_magnetometer.py` | The calibration on the magnetometer addon: CALIBRATE, STOP & STORE, CANCEL and AUTOCAL ask the daemon, a refusal is shown, "---" under a red X without a heading; on the glass while collecting. DISCOVER AXES: the four points, a refusal, the result, APPLY, CANCEL, one already running; on the glass |
| `test_gps_fix_cross.py` | The NO GPS FIX cross goes when the fix comes, on every embedded six-pack copy, without changing page |
| `test_ems_units.py` | The EMS temperatures, scales and arcs in the pilot's unit from `aircraft.json` |
| `test_keypad_addons.py` | The addons page on the knob helper: one stop per addon row, TAP opens it |
| `test_synthview_camera.py` | The synthview camera locked to the aircraft (`cameraLockedToAircraft`) |
| `test_synthview_terrain.py` | The synthview never shows sky where the terrain is: back faces, the sky/ground dome, the clearance |
| `test_guidance.py` | The guidance tunnel flown down a **real recorded path**: the plan is derived from the track, so the aircraft must fly inside its own tunnel |
| `flightpath.py` | A committed JSON track: replay it through the sockets, and derive a flight plan from it |
| `fixtures/*.path.json` | Ground tracks cut from a recording with `flightlog.py path` - small enough to commit, so a real flight is available on a clean clone |
| `test_replay.py` | A recorded flight replayed through attitude, hsi, ems and at 20x across the plates |
| `test_flight.py` | Integration test of one specific recording: at each checkpoint of the flight the plates must show the recorded values (`expected/<log>.json`) |
| `expected/` | What the display must show at each checkpoint of a recording, derived by `flightlog.py expect`; readable, and checked against the recording on every run |
| `known.py` | Bugs these tests found in pre-existing code — reported every run, but not failing the suite |
| `marketing.py` | Not a test: marketing screenshots of the released plates from the recorded flight, 1280x800 and 720x720 at 2x, into `shots/marketing/` |
| `marketing_synthview.py` | Not a test: the synthview video frames for the website, autopilot engaged |
| `marketing_upcoming.py` | Not a test: marketing screenshots of the features after the last release (FPM + trend vectors + pitch ladder, synthview FPM, glide help, weather, sensors), each scene checked before its frame, with `captions.json`, into `shots/marketing/upcoming/` |
| `run.py` | Discovers and runs `test_*.py`, prints a summary |

## What the control test does and does not reach

`test_controls.py` clicks what a pilot could actually touch **in each plate's
default state**. Two things follow from that, and neither is a defect:

- **Most plates have no controls of their own.** attitude, hsi, speed, radar, map
  and ems are pure displays — every button on them is the shared navbar/FAB
  chrome. That chrome is identical everywhere, so it is clicked once (on the
  first screen) rather than 28 times; reachability is still checked on every
  screen, since that is cheap and does vary.
- **Controls inside collapsed panels are not clicked.** `radio.html` has 24
  `ng-click` handlers, but they live in panels that are shut on arrival, so they
  are invisible and untestable without first opening them. If you want them
  covered, drive the plate into that state first, then call `d.controls()`.
- **Neither are controls in a closed sidebar.** The radio and EMS widgets live
  in the sidebars, which mobile-angular-ui keeps laid out beneath the page and
  slides into view; until a sidebar is open its controls have a size but cannot
  be touched, and `controls()` reports them as not visible (`sidebar` says which
  one they are in). With the aircraft's settings a radio is configured, so this
  is what keeps the eight radio controls from being flagged on every screen.

Net effect: about 64 genuinely reachable controls across the 28 screens with
the aircraft snapshot in place (it was 28 with empty placeholders: no timers,
no resources, no radio meant nothing to press). If that number drops, coverage
regressed.

## Known issues

These tests were written after the code they exercise, and they immediately found
real bugs. Rather than leave the suite permanently red (which trains everyone to
ignore it) or silently skip them (which hides them), each one is listed in
`known.py` with the file and line, and printed on every run under **KNOWN
ISSUES**. A *new* failure still fails the suite.

**Delete the entry when you fix the bug.** A stale entry is worse than none — it
will swallow a future regression that happens to look similar.

The first sweep found six crashes — a keypad listener that kept firing on other
screens (`radio.js`, and the same missing guard in `timers.js`, `checklist.js`,
`switchboard.js`), four null dereferences on knob presses before a plate had
finished loading (`hsi.js`, `synthview.js`, `airfields.js`, `camera.js`), and an
undeclared variable that had silently disabled AHRS calibration since `3bd81f00`.
All six are fixed and their entries deleted; what remains in `known.py` is layout,
not crashes: the NW/NE corner FABs sit under the navbar, and on the timers plate
the east FAB covers a delete icon. Both need a product decision on z-order or
inset rather than a one-line fix.

## Writing a test

```python
from plates import Display, Result

res = Result()
with Display(port=9410, route=MY_ROUTE, situation={"GPSLatitude": 45.0}) as d:
    d.show("hsi", "#hsi")                 # navigate and wait for the root element
    d.fly(frames=6, GPSTrueCourse=135.0)  # push situation frames
    d.settle()                            # wait for the animation to stop
    res.check(not d.js_errors(), "hsi is error free")
    d.shot("hsi_135")
```

`Display(**backend)` forwards to `FakeStratux`, so `route=`, `traffic=`,
`situation=` and `settings_overrides=` are all available. `settings_overrides`
deep-merges over a real settings file, which is how a test varies configuration
without touching the repo:

```python
Display(settings_overrides={"/settings/synthview.json":
                            {"guidance": {"widthCells": 1.0}}})
```

## Refreshing the aircraft snapshot

```sh
./capture.py                        # aircraft on the default 192.168.10.1
./capture.py http://stratux.local   # or wherever it is
```

It only GETs, and only the endpoints listed in `capture.py` with the plate that
reads each - nothing with side effects (`/cageAHRS`, `/restart`, ...), so it is
safe against the installed aircraft. Passphrases and PINs are blanked before the
file is written; registration, pilot, Mode-S codes and addresses are kept but
printed, so whoever commits can decide. Unbounded listings (`/playback`,
`/flightlogs`) are truncated, and a settings file is stored only when it
differs from the repo's copy and is under 64 KB (`db.airfields.json` differs by
two entries but is served from `web/`). Addons the aircraft lists but this
checkout does not have are dropped from `/addons`, or the browser would 404 on
their scripts.

## Developing the HMI against the simulator

`simulator.py` serves **this checkout's `web/`** (with `Cache-Control:
no-store`, so an edit shows on the next reload) and puts one of three backends
behind it:

```sh
./simulator.py --idle                        # aircraft snapshot + a level situation
./simulator.py                               # ...+ the sample flight playing, real time
./simulator.py --list                        # the recordings in test-data/
./simulator.py 20260913111200 --speed 4 --from 600 --loop   # one of them, by (part of) its name
./simulator.py ~/some/flightlog.sqlite       # or any path
./simulator.py --device http://192.168.10.1  # the live aircraft
```

Wherever a log is named - the CLI, `POST /sim/replay {"log": ...}`, the
picker on `/sim/`, `FlightLog(...)`, `Display.replay(...)` - it can be a path
or the file name of a recording in `test-data/`, with or without `.sqlite`, or
any unique part of it (`sample`, `20260913111200`). `GET /sim/logs` and
`python3 flightlog.py list` show what is there, with duration and target
count; a file that is not a flight log (the daemon leaves an empty one behind
when it stops before the first write) is listed with the reason instead.

Open `/RB-01/` and work on a plate. `/sim/` is a control page - sliders for
pitch, roll, heading, track, speed, altitude, vertical speed, slip and g;
start, stop or step a recorded flight; drop a traffic target 2 nm ahead - and
the same is a JSON API for scripts:

```sh
curl -d '{"AHRSRoll": 30, "AHRSPitch": 5}' localhost:8000/sim/situation
curl localhost:8000/sim/logs               # recordings in test-data/, by name
curl -d '{"log": "sample", "start": 150, "speed": 0}' localhost:8000/sim/replay   # speed 0: stepped
curl -d '{"seconds": 10}'                  localhost:8000/sim/replay/step
curl -d '{"Icao_addr": 1, "Tail": "T1", "Position_valid": true, "Lat": 42.9, "Lng": 12.7, "Alt": 2000}' \
                                           localhost:8000/sim/push/traffic   # any socket path
curl localhost:8000/sim                    # state: situation, traffic, replay position
```

When a flight ends the last state is held and re-sent once a second, as the
daemon would, until Ctrl-C; `--loop` restarts instead.

**`--device` is the live aircraft.** Files that exist in the working tree are
served from here; everything else - every REST GET, every service WebSocket,
even an addon script this checkout does not have - is bridged to the aircraft.
So a plate under development runs against real sensors and real traffic
without copying anything to the Pi. Writes (`POST`/`PUT`/`DELETE`) are
answered `403` and printed, so nothing on the aircraft changes by accident;
`--write` forwards them. The fixture and replay are not used in this mode.

In a test:

```python
from plates import Display, FLIGHT

with Display() as d:
    d.show("attitude", "#attitude-rollpitch")
    rp = d.replay(FLIGHT, start=135)   # jump the display to t=135 s of the log
    rp.step(25)                        # advance 25 s: the HMI now shows t=160
    d.settle(); d.shot("in_the_turn")
    rp.play(speed=20); rp.wait()       # or run the rest in real time x20
```

`FLIGHT` is `test-data/flightlog-sample.sqlite` (override with `RB_FLIGHT`);
`d.replay("20260913111200")` picks another recording from `test-data/` by
name. Any log the daemon wrote works - `flightlog-*.sqlite` from
`ReplayLogPath`, or the older multi-session `stratux.sqlite`. Recording is off
by default: enable **Replay Log** in settings (`globalSettings.ReplayLog`); the
file is created once the GPS has a fix. Full recordings run to 100+ MB; keep
the ones that tests depend on small with `extract`, and think before
committing a whole flight.

To make a fixture, cut the interesting minutes out of a full flight. The raw
`es_messages` table (most of the bytes) is dropped; `timestamp_id` links are
kept, so a row in the extract is the same row as in the original:

```sh
python3 flightlog.py info    /var/log/flightlog-20260614112243.0294.sqlite
python3 flightlog.py extract /var/log/flightlog-20260614112243.0294.sqlite \
                             ../../test-data/flightlog-sample.sqlite --from 120 --to 300
```

`step()` is deterministic but not instantaneous, and that is on purpose. The
services in `web/RB-01/services/` rate-limit by wall clock - `/situation`
drops a frame that lands within 100 ms of the last one, `/ems` within 300 ms,
`/status` within 1 s - and the daemon never sends faster than that. So within a
step only the last snapshot per socket is delivered, and `step()` returns only
once each has been accepted (`Replay.SNAPSHOT_GAP`). Traffic is one frame per
target and is never throttled, so it is delivered exactly as recorded;
`rp.pushed + rp.coalesced` is the number of frames in the window.

## Verifying a specific flight

`test_flight.py` treats a recording as the ground truth of what the display
must show. `flightlog.py expect` reads the flight's own profile and picks the
moments worth checking - take-off (10 s after passing 40 kt), 60 % of the
climb, the steepest sustained bank, the top of climb, short final, and rolling
out after landing - then writes, for each, the situation, the accumulated
engine and bridge maps and the live traffic set to `expected/<log>.json`:

```sh
python3 flightlog.py expect 20260913111200      # -> expected/flightlog-20260913111200.0341.json
python3 test_flight.py                          # the default recording
RB_FLIGHT_LOG=20260905080041 python3 test_flight.py
```

At each checkpoint the test replays the five seconds leading up to it and
reads the plates back, not the sockets: the speed, altitude and heading
readouts and the bank angle on `attitude` (bound straight from the situation,
so they must match exactly), the gauges on `ems` whose sensors the flight
carries (RPM, oil temperature, OAT on this aircraft), and on `map` the ownship
position (within ~10 m) and the exact set of targets drawn - a target counts
while its recorded `Age` is within the shared 59 s limit in `js/global.js`
(the map's own 15 s constant only fades the icon). Then the take-off plays at
30x while the plates are flipped through, and nothing may throw.

The expectations file is regenerated in memory on every run and compared with
the committed one, so a fixture that changed under it is reported rather than
silently tested against. A recording with no take-off (a ground run) gets
start/middle/end checkpoints instead. If the recording itself is not in the
checkout (they are large; see the note under "Replaying a recorded flight"),
the test says so and passes vacuously, so a checkout without it stays green.

## Things worth knowing

- **Assert on pixels, not on SVG markup.** The instruments are drawn with svg.js
  and animate by setting attributes on the *root* `<svg>` (`viewBox`, transform).
  An `innerHTML` fingerprint reports "unchanged" while the needle visibly swings.
  `plates.moved_pixels()` is the reliable signal.
- **Use `settle()`, not `sleep()`.** The instruments ease toward a new value over
  a second or more. `settle()` polls the framebuffer and returns as soon as two
  consecutive frames agree.
- **three.js r136 assigns methods per instance.** `WebGLRenderer.render` and
  `OrbitControls.update` are **not** on the prototype, so patching the prototype
  silently does nothing. Wrap the constructor instead — see
  `Display.instrument_three()`.
- **Instrument before you navigate.** Plates build their scene on entry, so hooks
  must be installed while another plate is showing.
- **synthview is websocket-driven.** `animate()` renders a single frame and is
  re-armed by the `/situation` socket, so a test must keep pushing situations for
  the scene to redraw.
- **A flight log is not a trace.** `-trace` replays the daemon's raw *inputs*
  (NMEA, dump1090, APRS) through its parsers; the SQLite log holds its
  *outputs*, after fusion. Replaying it exercises the HMI, not the daemon. For
  the daemon's own pipeline use `stratuxrun -trace <file>`.

## Testing against a real RB-01

`cdp.py` can attach to the Chromium already running on a display, instead of
launching its own:

```sh
# on the Pi, start Chromium with the debug port open
chromium --remote-debugging-port=9222 --kiosk http://localhost/RB-01/

# then, from a machine that can reach it
ssh -N -L 9222:localhost:9222 pi@stratux &
python3 -c "
from cdp import Chrome
page = Chrome.attach(9222)
print(page.eval('window.location.hash'))
page.screenshot('display.png')"
```

That path uses the real daemon and real sensors, so it is a smoke test rather
than a deterministic one. The `run.py` suite always uses the fake backend.
