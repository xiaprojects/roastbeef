# HSI and autopilot page: correctness first, then layout and pilot engagement

**Status: phase Z built 2026-12-11, not on the bench and not flown; D1–D6 applied as proposed and still open for the owner (§2.1). Phases A, B, C: proposal.** Owner: xiaprojects. Phase Z is handed to an
implementer session; phases A, B and C wait for the owner's decisions below. Written from a
review of the code at `c46b26e4`+ and screenshots of the autopilot plate at 480×480 and 1280×800
taken with `test/display` (fake backend, a direct-to set, synthetic situation).

Phases: **Z** fixes what the HSI shows wrong today, in `plates/hsi.html` (and the HSI that
`synthview.html` embeds) and `plates/autopilot.html`. **A** completes the HSI, **B** lays out the
autopilot page, **C** is pilot engagement around the flight. Z changes no layout.

## 1. Findings

| # | Finding | Evidence |
|---|---|---|
| F1 | **The course pointer follows the bearing to the waypoint, not the leg course.** `calcRouting()` sets `xtrk = currentTrk - bearing(aircraft → waypoint)`; the course layer turns by it. When the aircraft drifts off track the pointer follows it, and the pilot never regains the leg. `main/autopilot.go` says the same about steering to `TrueBearing` (comment on `LegCourse`) | `plates/js/hsi.js` `calcRouting()`, `loadSituationInHSI()`; the copy in `plates/js/autopilot.js` |
| F2 | **The CDI shows the miss distance on the current track**, `dist × tan(track error)`, not the cross-track from the leg. Full scale ±6 of those units, no stated scale | `hsi.js` `calcRouting()` (`newTo.hsi`), `hsiUpdate()` clamp |
| F3 | **RB-01 and the G5 disagree.** Since b69d6263 the daemon computes a leg-based cross-track (`crossTrackNM` from the leg origin, `LegCourse`, `Steer`) and sends it to the G5 and autopilots as `$GPRMB`/`$GPBOD`/`$PGRMH`. It also broadcasts it on the `/autopilot` socket (`AutopilotStatus.GPRMB`, event `AutopilotUpdated` in `services/serviceautopilot.js`), but no HSI reads it | `main/autopilot.go` (`gprmb.LegCourse`, `XTRKDistance`, `Vnav`); `services/serviceautopilot.js` |
| F4 | **The GS marks show the % gradient to the waypoint** (altitude difference over distance, clamped ±15), not a deviation from a path; at −12 % they sit pinned at the bottom without a label. A pilot can read them as a glideslope. Already recorded as a trap in `glideslope-reception.md` | `hsi.js` `calcRouting()` (`slope`), `hsiUpdate()` |
| F5 | **Track-up card on a plate named HSI**, with no label. With wind the aircraft symbol is the track; the crab is invisible | `loadSituationInHSI()` passes `GPSTrueCourse` as the card |
| F6 | **No source, TO/FROM, scale or validity shown.** Nothing says GPS, nothing says the guidance is stale; with no active leg the CDI still draws | `hsi.html`, `autopilot.html` HSI panel |
| F7 | **Unformatted coordinates at 480×480**: the Destination header reads `From: 43.708000000000006, …`; the destination line shows coordinates instead of the waypoint name; `▼4000 ft` and `-13 %` carry no labels | `autopilot.html` `#dest_panel` |
| F8 | Layout (phase B): at 1280×800 the AHRS and HSI fill the screen and the destination data is below the fold; **STOP AP sits next to HOME**, both one tap; at 480 round the panel titles sit in the corners, outside the circle (`rb01-480-panel-is-round`) | `autopilot.html` |

Consumers of the HSI code, to keep working: `plates/hsi.html` (`HSICtrl`), `plates/synthview.html`
(`HSICtrl` with `init('SynthViewCtrl', '#000000')`), `plates/autopilot.html` (`hsiCreate`/`hsiUpdate`
from `autopilot.js`), `addons/js/vor.js` (`hsiUpdate` with VOR/LOC/GS semantics, **must not
change**), `plates/js/bottom.js` and `addons/js/G5Viewer.js` (read `AutopilotUpdated`). The
standalone simulator's `servicesSimulator/servicedaemon.js` serves a static `/autopilot` that
"takes a route but never flies it".

## 2. Phase Z: make the HSI tell the truth (no layout change)

Goal: both HSI hosts draw the **daemon's** navigation solution, the one the G5 and the autopilot
receive, with its source, scale and validity on the instrument. One step per commit, `#N` from
one issue, `make check` green, CRLF kept in `web/RB-01/**`.

| Step | Change | Done when |
|---|---|---|
| Z0 | **Issue + baseline.** Open the issue (owner). Record the display-test baselines before touching anything: `test_keypad_autopilot.py`, `test_keypad_hsi.py`, `test_vor_hsi.py` (known red 221/251), `test_synthview.py`, `test_plates.py`, `test_layout.py`. Screenshots "before" (§4) | Baseline numbers in the issue |
| Z1 | **One shared function** in `hsi.js`, e.g. `hsiNavFromAutopilot(status, situation, now)` → `{valid, course, xtkNM, toFrom, vnavFt, source, ageS}`, fed by `AutopilotUpdated`. Course = `GPRMB.LegCourse` (true); cross-track = `XTRKDistance` signed by `Steer` (R = aircraft left of course). Valid only when `Active` and the last status is younger than the timeout (D4). `autopilot.js` drops its copy of `calcRouting()` for the HSI and calls the same function | Unit-style display test pushes `push_autopilot(...)` and reads the scope values |
| Z2 | **CDI on a stated scale**: needle = cross-track, full scale per D1, the dots at fractions of it. Course pointer = leg course on the card. With no valid solution the CDI and pointer are parked (`showCdi=false`) and the instrument says `NO NAV` | Needle offset in px at 0, ½ and full scale and beyond (clamped); parked when inactive and when stale |
| Z3 | **TO/FROM flag** from the daemon's bearing to the waypoint against the leg course (> 90° apart = FROM) | Flag flips past the waypoint in a pushed sequence |
| Z4 | **Vertical scale only from VNAV.** The diamond shows `GPRMB.Vnav.ErrorFt` (+ above the path) on the scale of D2, labelled `VNAV`; hidden when `Vnav.Active` is false. The gradient moves to the Destination panel as text, labelled `GRAD %`. The VOR addon's GS path is untouched | Diamond hidden with no VNAV; at ±½ and full scale with VNAV; `test_vor_hsi` unchanged |
| Z5 | **Labels on the instrument**: source `GPS` (magenta, top-left), `TRK UP` while the card is track-up (heading-up is A3), the scale (`±2 NM`), `OBS 123°` when the knob override is in use (D3) | Visible and inside the circle at 480 round |
| Z6 | **Override radial = OBS** per D3: course pointer = the OBS course through the active waypoint; the CDI = cross-track from that radial; label `OBS`. The keypad stop and 1°/click stay as chosen on 2026-11-18 | `test_keypad_autopilot.py` and `test_keypad_hsi.py` still green, with the new label |
| Z7 | **Destination panel text (F7)**: one formatter for coordinates (4 decimals) everywhere; the waypoint `Cmt` instead of coordinates; labels `Δ ALT` and `GRAD %` | No float with more than 4 decimals in any plate text at any panel size |
| Z8 | **Standalone simulator** per D6, so the online simulator's HSI does not go to `NO NAV` | `test_simulator.py` green; HSI moves on the demo route |
| Z9 | **Docs**: `docs/http-api.md` (`/autopilot` fields the HMI now relies on), `docs/integration/nmea-navigation-output.md` §2 (stale: `$PGRMH` is now generated, not passthrough only), this file's status | — |

New test file: `test/display/test_hsi_nav.py` (both plates, synthview HSI included), covering Z1–Z7.

### Owner decisions for Z

| # | Question | Proposal |
|---|---|---|
| D1 | CDI full scale | **±2 NM** fixed in Z (en-route), so 3 dots = 0.67 NM each. Terminal/approach scales come with the VFR approach |
| D2 | VNAV vertical full scale | **±500 ft** (4 dots of 125 ft); confirm against what the G5 shows for the same `$PGRMH` on the bench |
| D3 | Override radial | **Display-only OBS**, labelled, with a small `G5: LEG` note, because the daemon and the G5 keep the leg. Sending OBS to the daemon is a later change |
| D4 | Stale timeout | **3 s** without an `/autopilot` status → parked, `NAV ---`. The daemon sends 1 Hz while active |
| D5 | Card in Z | Stays track-up, labelled `TRK UP`; heading-up is A3 |
| D6 | Online simulator | **Port the leg solution** (leg origin, `crossTrackNM`, `LegCourse`) to `servicesSimulator/servicedaemon.js` so the plates have one code path; alternative: keep a local browser solution only in the simulator, labelled `SIM` |

### Risks (Z is checked without flight and without the bench)

- The needle now **behaves differently** (returns to the leg instead of chasing the bearing): the
  pilot's habit changes. Z ships the source and scale labels in the same release, and the flight
  test card checks one leg with a deliberate 1 NM offset against the G5.
- The daemon's leg origin on a direct-to is the position where the leg became active; a direct-to
  made while turning gives a leg the pilot did not expect. Same on the G5 today; documented, not changed.
- Daemon status arrives at 1 Hz: the needle moves in steps. Acceptable for Z; interpolation is A.
- The VOR addon shares `hsiUpdate`: a regression there shows in `test_vor_hsi` (221/251 then; 271/271 since the page was corrected on 2026-12-30).

### 2.1 Phase Z as built (2026-12-11)

| Step | Built |
|---|---|
| Z1 | `hsiNavFromAutopilot(last, situation, now, obsOffset)` and `hsiShowNav(HSI, nav, track)` in `plates/js/hsi.js`; `services/serviceautopilot.js` keeps the latest status in `window.autopilotLast = {status, at}`. `HSICtrl` (HSI plate, synthview) and `autopilot.js` draw only through them; `calcRouting()` stays in `autopilot.js` for the tables and the Destination text, and is gone from `hsi.js` |
| Z2 | Needle ±2 NM to the third dot, pegged beyond; with no solution the needle and course pointer are hidden (`HSI.showCourse`) and a red flag says `NO NAV` (no leg, not active, `GPRMB.Status` V, or no `LegCourse` from an older daemon), `NAV ---` (stale) or `NO GPS` (no fix: the daemon keeps sending its last solution) |
| Z3 | `TO`/`FROM` text, magenta, bottom right |
| Z4 | Diamond from `Vnav.ErrorFt` only while `Vnav.Active`, 125 ft a dot, announced `VNAV` inside the course ring under `GPS` (not on the scale columns, whose corners fall outside the circle; the VOR addon's `GS` labels stay there); the gradient is text on the Destination panel, `GRAD −6 %` |
| Z5 | `GPS` (magenta), `VNAV`, `TRK UP`, `±2 NM`, `TO`/`FROM`, `OBS 043° G5: LEG`, inside the course ring, light text on a dark backing plate (75 %) with a halo, so they read on the black plates and over the synthetic view's sky and terrain (3.7:1 or better even over white) |
| Z6 | The knob's override is an offset on the leg course: course = leg + offset through the active waypoint, cross-track from that line. HSI plate 5°/click, autopilot plate 1°/click as before; the autopilot panel label reads `OBS +2°` / `OBS OFF` |
| Z7 | `navFormatCoord()` (4 decimals) for every coordinate on the autopilot plate, `To:` shows `Cmt` (the old `To:` was swallowed as an HTML attribute), one item per figure, label then value then unit, wrapping between items only: `XTK ◄ 0.4 NM`, `BRG 033°`, `DIST 8.0 NM`, `GRAD −6 %` (true minus, `navFormatSigned()`), then `WPT LIRP PISA`, `Δ ALT ▼ 3000 ft`; at most two rows at 480; the steer arrow comes from the daemon's cross-track |
| Z8 | `servicesSimulator/servicedaemon.js` ports `autopilotRoutine` (target, leg origin, `LegCourse`, cross-track, 500 m sequencing) and sends the status every second; `PUT` starts, `DELETE` stops and keeps the list, as the daemon. VNAV is not ported (always inactive) |
| Z9 | `docs/http-api.md` §Autopilot / `ws://…/autopilot`; `nmea-navigation-output.md` §2 marked out of date |

Tests (one Chromium suite at a time; before = HEAD files in an `RB_WEB` tree):
`test_hsi_nav.py` 89/89 new (73 at first; +16 after the owner's review: VNAV label whole at every size, Destination rows and spacing, synthview label contrast) (on the HEAD files it stops at the first check: the function does not
exist); `test_keypad_autopilot` 29/29 → 29/29, `test_keypad_hsi` 8/8 → 8/8, `test_synthview`
15/15 → 15/15, `test_plates` 50/50 → 50/50, `test_layout` 10/10 → 10/10, `test_simulator` 20/20 →
20/20, `test_gps_fix_cross` 20/20 → 20/20, `test_vor_hsi` 221/251 → 221/251 (the same 30 failures).

Corrections to this document found while building Z:
- `test_simulator.py` does not load `simulator.html` (it tests `simulator.py`, the /sim API and
  proxy mode); the standalone simulator is checked by `test_hsi_nav.py simulator`.
- The synthview HSI shows only above 800 px of height (`displayHSI()`): of the panel sizes, only
  1920×1080.

Owner review of the first screenshots (2026-12-11), fixed the same day: the `VNAV` label was
clipped at every size (it sat on the scale columns), the 480 Destination line ran values and
units together, and the synthview HSI's labels vanished in its black foreground.

Open after Z (layout is phase A/B): at 480 round the vertical scale columns still sit in the
corners of the square instrument, outside the circle.

## 3. Phase A: complete the HSI

| # | Change |
|---|---|
| A1 | Done by Z1 (one navigation solution) |
| A2 | Scales by phase: en-route ±2 NM, terminal ±1 NM within 30 NM of the last waypoint, approach angular for the VFR approach; smoothed needle between 1 Hz updates |
| A3 | **Heading-up card** when the AHRS heading is valid, with a magenta ground-track pointer (wind correction visible); `TRK UP` fallback; invalid yaw = heading not available (owner decision 2026-11-24) |
| A4 | Source annunciator for every source: `GPS` magenta, `VOR`/`LOC` green (rb-vor), `VFR APP` magenta hatched. Real and synthetic guidance never share a colour |
| A5 | Done by Z4 (vertical only from a real profile) |
| A6 | **Data corners** on the instrument: waypoint name, desired track, distance, ETE, ground speed |
| A7 | **Output status chip** `NAV OUT → G5 / AP`: live, stale, off, from the serial-out state |

## 4. Phase B: the autopilot page

```
1280×800 / 1024×600                         480 round
┌────────────┬──────────────────┬───────┐      ╭───────────────╮
│ NEXT WPTS  │    HSI (Z + A)   │ WP1   │    ╭─  WP1  33°  5.2NM ─╮
│ WP1  5.2NM │  GPS  ▲TO        │ DTK33°│   │      ┌─HSI─┐        │
│ WP2 12.0NM │                  │ 5.2NM │   │      │     │  GPS   │
│ LIRP 18NM  │                  │ ETE 4m│    ╲     └─────┘       ╱
│ [GLIDE]    │                  │ VNAV  │     ╲ HOME  NRST  ⋯  ╱
├────────────┴──────────────────┴───────┤      ╰───────────────╯
│ D→HOME   NEAREST   GLIDE    …  STOP AP (hold 1 s) │
```

| # | Change |
|---|---|
| B1 | **STOP AP** at the far end of the button row, hold 1 s or press twice (keypad: long press) |
| B2 | **No AHRS panel on this page** (the attitude plate has it); the HSI gets the space |
| B3 | Flight plan as a **next-waypoints strip**; the full table, GPX import and Drop Route behind a ground tab |
| B4 | Waypoint names everywhere, coordinates only in details |
| B5 | **480 round**: everything inside the circle, data on an arc around the HSI |
| B6 | Keypad stops re-checked against the 2026-11-18 order (HSI, HOME, waypoints, airfields) |

Screenshots for every review at 480×480, 800×480, 1024×600, 1280×800, 1920×1080, for both
`#/hsi` and `#/autopilot`, in these states: on the leg; 1 NM right; full-scale left; FROM;
VNAV active above the path; no active leg; stale status; OBS in use; no GPS fix.

## 5. Phase C: pilot engagement

Engagement happens on the ground; in the air the job is low workload and trust.

| Phase of flight | Proposal | Builds on |
|---|---|---|
| Before | "Today's flight" card: METAR/TAF at both ends, route, glide fields along it, last flight's open alerts | weather addon, GLIDE list, RB-Cloud alerts |
| In flight | Trust signals: source and validity on every number, stale values greyed, one status place; voice "direct to home", "nearest" | A4, A7, rbvoice |
| In flight, practice (VMC, opt-in, off by default) | Proficiency trainer: steep turns, slow flight, VFR approach, "fly the tunnel"; **score shown only after the manoeuvre** | AHRS, trends, synthview guidance tunnel, callouts |
| After | RB-Cloud debrief: replay with practice scores, stabilised-at-500-ft count, centreline at touchdown, smoothness, engine trend, personal bests; logbook from the hobbs meter (#190) | flight-log SQLite, rb-cloud charts |
| Community | Shareable, anonymised flight cards (no registration, no home field) | privacy rules |

Never call a practice score a check ride; practice modes silent below the pattern altitude and on
takeoff and landing.

## 6. Improvement from the 2026-12-12 flights (owner)

Moved to [flight-20261212/02-ils-autopilot-external-source.md](flight-20261212/02-ils-autopilot-external-source.md).
