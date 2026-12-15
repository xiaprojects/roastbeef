# Radar Altimeter: Height Callouts, Addon Service and Traffic Pattern View

**Status: approved 2026-12-15 with the proposals of section 2 as decisions (D1 open: the sensor is unknown, so a generic serial line driver is built). RB-01 side (steps 1, 2a, 2b) built the same day, uncommitted, not on the bench; the addon (steps 3–8) is being built in `../rb-radar-altimeter`. Built state: section 14.**
Owner: xiaprojects. A builder has fitted a radar altimeter that works well. This plan
supports it in RB-01 and changes RB-01 itself as little as possible.

**What this plan answers**

1. How RB-01 speaks "200 … 100 … 50, 40, 30, 20, 10" on the Pi's own speaker and in
   Chromium, reusing the alert system and its REST API.
2. How a service publishes the radar height, reusing the float bridge.
3. How the feature is switched on and off.
4. An addon page that switches the feature and shows a traffic pattern, with mockups that
   start from the competitors and aim at what a private pilot needs.
5. How RB-01 knows which field and which pattern the pilot is flying **without** an
   autopilot destination, including a diversion to another known field.

Where the work happens:

| Repo | What |
|---|---|
| `../rb-radar-altimeter` (new, empty, no commits) | The addon: Python daemon, config, plate, tools, interface doc. Made from `../rb-addons-template` with `tools/rename.sh` |
| `roastbeef` | Alert rows and voice files (data only), plus two small changes to the alert path (step 2) |
| `../rb-addons-template` | Unchanged. An "alert pusher" helper could move up into it later, if a second addon needs one |

---

## 0. What exists today (checked 2026-12-15)

| Piece | Where | What it gives us |
|---|---|---|
| `POST /alert` | `main/managementinterface.go` `handleAlertPost` | `{"Type": n, "Title": "...", "Tts": "..."}` raises an alert and returns `{"Id": n}`. `Type` must be a row of `alertsMapping.json` (`alertTypeDefined`), so **a new type needs only its row**, with no Go change |
| Alert rows | `web/settings/alertsMapping.json`, `en-US` and `it-IT`, 31 rows each (0–30; row 30 `EVENT_TYPE_AUTOPILOT_EXTERNAL_LOST` is uncommitted) | `Id`, `Text`, `Icon`, `Sound`. The row index is the event type |
| Pi playback | `main/alerts.go` `pushEvent` | With `Audio_Enabled` on (off by default): `aplay <Audio_SoundsDir>/<Sound>.wav`, always from the `en-US` row, with no queue: each alert starts its own `aplay` ([daemon-alert-speaker.md](daemon-alert-speaker.md)) |
| Chromium playback | `web/RB-01/services/servicealerts.js` `raiseAlert` | `sounds/<Sound>.mp3` from the row in the browser's language. One `audioproxy` element, so a new sound cuts the one playing. Gated by `Display_Audio_Alerts_Enabled`. **When `Tts` is filled the display stays silent** unless `Display_Audio_Alerts_WithTts_Enabled` is on (RB-HLR-ALR-350, [flight-20261212/01](flight-20261212/01-alert-single-speaker.md)) |
| `Tts` | `Alert.withTts`, `Alerts_Tts` (default on) | Absent `Tts` falls back to the row's `Text`, so rbvoice speaks it. `"Tts": ""` means nobody speaks it |
| Alert list | `EVENT_MAX_QUEUE = 100` | Past 100 the oldest alerts go, active or not. Every raise also lights the bell, shows a balloon and writes a row to the flight log's `alerts` table |
| `Group` on rows | [voice-alerts.md](voice-alerts.md) step 3 | **Not built.** It would gate a row's sound by a Switchboard flag, keep the bell dark, and never let a grouped row cut an ungrouped one |
| AGL display flag | `switchboard.js` `AUDIO_STATUS_AGL` → `Display_Audio_Agl_Enabled`, Settings "Altitude Callouts", default on | Exists. Nothing reads it yet |
| Float bridge | `main/bridge.go`, `/bridge/float`, `/bridge/float/ws` | Numbers only. A change broadcasts the whole map to every client and logs each changed key to the flight log (`bridgefloat` table). Values never expire; `bridgeFloatChanged` keeps the time of each key's last change (#228) |
| Addon template | `../rb-addons-template` | Working Python and Go daemons: bridge client, publisher (deadband, rate limit, keepalive), setpoints, exactly-once commands (`tmplcmd`/`tmplseq`/`tmplack`), JSON config in `/boot/firmware/rb/`, plate, mock bridge, OTA package |
| GPS AGL | `main/terrain.go`: `Terrain_AglFt`, `Terrain_AglValid` on `/status` (1 Hz) | GPS altitude above the elevation grid cell. The grid reads up to 755 ft low ([terrain-alerts.md](terrain-alerts.md)), so it is fine for testing the chain and wrong for 10 ft calls |
| Flight phase | `Terrain_Phase` `GROUND`/`TAKEOFF`/`CRUISE`/`LANDING`, held 10 s ([flight-20261212/09](flight-20261212/09-terrain-phase-flapping.md)) | A 5 NM / 1000 ft box around the nearest field |
| Airfields | `web/settings/db.airfields.json`, 671 rows | `Lat`, `Lon`, `Ele` (**metres**), `QFU`, `heading` (one runway, the longest), `length_ft`, `surface`. No thresholds, no second runway, no pattern side |
| Wind | `web/RB-01/services/windestimator.js` | Browser only, published into the situation |
| Planned GPS callouts | [spoken-callouts.md](spoken-callouts.md) (500 / 1000 ft, types 34–35, not built) | Overlaps with this plan: see decision D5 |

---

## 1. Answers in short

1. **Yes, reuse the alerts.** One alert row per callout height, with a recorded voice
   (`.wav` for the Pi, `.mp3` for Chromium). The addon raises them with `POST /alert`. Adding
   rows and sounds needs no code. Two small changes to the alert path are still recommended
   (step 2). Without them, every "forty" lights the bell, shows a balloon and takes one of the
   100 places in the alert list: one landing uses 7 places, and ten circuits push an engine red
   alert out of the list.
2. **Yes, reuse the float bridge**, exactly as the template does. The addon publishes the
   height with the template's publisher, at a higher rate only near the ground. The callout
   decision is taken **inside the addon** on the raw 20–50 Hz sensor stream, never on the
   bridge's rate-limited copy. So the bridge carries data for display and logging, and the alert
   API carries the callouts.
3. **Enable/disable has three layers:** the addon's JSON config (defaults that survive a reboot),
   two bridge setpoints the plate switches in flight (`raltenable`, `raltcallouts`), and the
   existing per-display "Altitude Callouts" flag (`Display_Audio_Agl_Enabled`) once rows carry a
   `Group`. The Pi speaker keeps `Audio_Enabled`, and TTS keeps `Alerts_Tts`.
4. **Plate `radaraltimeter`** with three views: PATTERN, HEIGHT and SETUP. The pattern view does
   more than ForeFlight's drawn pattern. It finds the field and runway by itself, shows where the
   aircraft is in the circuit, the headwind and crosswind components for the runway, a
   stabilised-approach check, the FLARM/ADS-B traffic in the circuit **by leg**, and whether the
   runway is within glide from the downwind leg (section 9).
5. **Landing intent comes from the last 60 s of flight**, never from the route. Each field
   within 10 NM is scored on closure, height for distance, descent, slowing down, and above all
   on flying the legs of a circuit (parallel to the runway at circuit spacing, or lined up with
   it). A lock has hysteresis, and the pilot can override it with one tap. A diversion changes
   the scores within about 30 s (section 8). The pattern's side and height come from layered
   sources: a local pattern file, learned from this aircraft's own flights, learned from FLARM
   and ADS-B tracks seen around the field, and otherwise the default rule (left hand,
   1000 ft above the field).

---

## 2. Owner decisions needed before step 3

| # | Question | Proposal |
|---|---|---|
| D1 | Which radar is it (make, model), which interface (UART, CAN, I²C, analogue), what rate, range and minimum height? | Needed only for step 5b, the driver. Everything else is built and tested with the GPS and simulated sources first, as you asked |
| D2 | Default callout heights | `[200, 100, 50, 40, 30, 20, 10]`, editable in the config. Optionally `500` and `minimums` |
| D3 | Do plate toggles survive a reboot? | No: the plate changes the bridge setpoint, and the config is the default after a restart (the template's rule). Writing back to `/boot/firmware` from a daemon is avoided |
| D4 | Speech mode default | `recorded` (the daemon sends `"Tts": ""`). `tts` is allowed per height in the config, but only for 100 ft and above: rbvoice's Piper latency and queue are unmeasured, and the 2026-12-12 log shows it queuing 13 alerts. A "thirty" heard late is worse than none |
| D5 | Overlap with the planned GPS 500/1000 ft callouts (spoken-callouts.md, not built) | While `raltvalid` is fresh, the radar addon owns every call at 500 ft and below, and the GPS 500 ft call stays quiet. The 1000 ft climb-out call is unaffected |
| D6 | Step 2 changes to RB-01 (`Group` and transient rows) | Build them. They are small, `Group` is already planned in voice-alerts.md step 3, and without them the list and the bell fill up (answer 1) |
| D7 | Feed radar height into RB-01 itself (bottom bar AGL, terrain phase)? | Later, step 10, optional. Not needed for the callouts |

---

## 3. Architecture

```
 radar sensor ──UART/CAN──┐
 (or GPS sources, sim) ───┤
                          ▼
              rb-radar-altimeter (Python, systemd)
              ┌───────────────────────────────────────────┐
              │ Source ─► Filter ─► Core (pure)           │
              │   20–50 Hz   height, rate, valid          │
              │                │                          │
              │                ├─► CalloutEngine (pure) ─┼──► POST /alert  {"Type":n,"Tts":""}
              │                │                          │        │
              │                └─► Publisher (template) ─┼──► POST /bridge/float  ralt*
              │ Bridge client ◄── setpoints, commands ◄───┼─── /bridge/float/ws
              │ Situation client ◄── GS, roll, pitch ◄────┼─── ws /situation (gates)
              └───────────────────────────────────────────┘
                                                            │
             roastbeef stratuxrun                           ▼
             pushEvent ─► ws /alerts ─► Chromium raiseAlert ─► sounds/EVENT_TYPE_RALT_40.mp3
                        └► aplay  <Audio_SoundsDir>/EVENT_TYPE_RALT_40.wav   (Audio_Enabled)
                        └► rbvoice (only when Tts is filled)
             bridge ─► /bridge/float/ws ─► plate radaraltimeter (HEIGHT, PATTERN, SETUP)
                     └► flight log bridgefloat table (the radar height is recorded for analysis)
```

Rules taken from the template and kept: Core and the callout engine are pure (no I/O, no clock,
time is a parameter), there is one event loop, every number posted is finite and an integer
where possible, and there are no runtime dependencies beyond `python3-aiohttp` and
`python3-websockets`.

---

## 4. Step 1: callout voices and alert rows (roastbeef, data only)

**Rows**, appended to `alertsMapping.json` in `en-US` and `it-IT`, one per height in the default
list. The type numbers do not matter, because the addon finds them by `Id` (step 6).

| `Id` | `en-US` `Text` | `it-IT` `Text` | `Sound` (`en-US` / `it-IT`) | `Icon` |
|---|---|---|---|---|
| `EVENT_TYPE_RALT_500` | Five hundred | Cinquecento | `EVENT_TYPE_RALT_500` / `EVENT_TYPE_RALT_500_IT` | `info` |
| `EVENT_TYPE_RALT_200` | Two hundred | Duecento | … | `info` |
| `EVENT_TYPE_RALT_100` | One hundred | Cento | … | `info` |
| `EVENT_TYPE_RALT_50` | Fifty | Cinquanta | … | `info` |
| `EVENT_TYPE_RALT_40` | Forty | Quaranta | … | `info` |
| `EVENT_TYPE_RALT_30` | Thirty | Trenta | … | `info` |
| `EVENT_TYPE_RALT_20` | Twenty | Venti | … | `info` |
| `EVENT_TYPE_RALT_10` | Ten | Dieci | … | `info` |
| `EVENT_TYPE_RALT_MINIMUMS` | Minimums | Minimi | … | `info` |
| `EVENT_TYPE_RALT_FAIL` | Radar altimeter failed | Radioaltimetro guasto | `generic_warning` | `warning` |

`_IT` follows the terrain rows' convention. `EVENT_TYPE_RALT_FAIL` is a normal alert, not a
callout: it is raised once when the sensor stops while callouts are armed (step 6).

**Voice files** in `web/RB-01/sounds/` (and `web/sounds/` for the Pi copy): `.wav` 16 bit mono
48 kHz and `.mp3` 64 kbps mono 48 kHz, as for the existing voices. They are recorded by the
owner, or made with the voice-alerts.md step 1 script (`tools/voices/make_alert_voices.py`,
Piper) if that is built first. Requirements for the clips:

- **Each clip of 50 ft and below at most 0.5 s, with the leading silence trimmed.** At 1000 fpm,
  10 ft passes in 0.6 s. The 500/200/100 ft clips can be longer (up to 0.8 s): 100 ft passes in 6 s. A new sound cuts the one playing on the display, which is what we want
  (the latest number wins), but the Pi's `aplay` overlaps instead (daemon-alert-speaker.md,
  debt 3), so clips must end before the next call.
- The same loudness as the terrain voices.
- Their origin and licence recorded in `docs/certification/provenance.md`.

**Checks**

- `TestEverySoundAndIconTheMappingNamesExists` already fails on a row that names a missing file.
- **Latency measurement on the bench** (bench-rb01 skill): `curl -X POST /alert` with a
  timestamp, against the `play` event in the kiosk Chromium over CDP and against `aplay`'s
  start. **Target: under 250 ms from POST to sound** (2 ft at 500 fpm). The first play of a file
  includes its load; if it is over the target, step 2c preloads the files.

At the end of step 1, `curl -X POST http://192.168.10.1/alert -d '{"Type":<n>,"Tts":""}'`
already speaks "forty" on the display and on the Pi.

---

## 5. Step 2: minor changes to RB-01's alert path (roastbeef, Go + JS)

Small and generic: they serve every callout source, the planned bank and speed callouts
included.

**2a. `Group` on rows** (this is voice-alerts.md step 3, built now). Callout rows carry
`"Group": "AUDIO_STATUS_AGL"`. In `raiseAlert()`, a grouped row plays only while that display's
flag is on (missing means on), does not light the bell, shows no balloon (or a 1 s one: owner's
choice), and never cuts the sound of an ungrouped alert, so "thirty" never cuts "terrain, pull
up". `EventHolder` in `main/alerts.go` gets the `Group` field.

**2b. Transient rows.** A row with `"Transient": true`:

- **does:** broadcast on `ws /alerts`, play on the Pi, go to rbvoice, and write to the flight
  log's `alerts` table, so the replay still hears it;
- **does not:** enter the `/getAlerts` list, which keeps its 100 places for real alerts, or
  count for the bell.

About 10 lines in `pushEvent`, with a test in `main/alerts_test.go`. A display that connects late
does not replay transient alerts, which is correct: a stale "forty" means nothing.

**2c. Preload (only if step 1 measures over 250 ms).** `servicealerts.js` creates the `Audio`
objects of grouped rows at start-up, so the first play does not wait for its load.

**Requirements:** the next free `RB-HLR-ALR-` numbers after 350 (checked when built) for
2a/2b, traced by `scripts/trace.py`. **Tests:** `main/alerts_test.go` (a transient row is
broadcast and logged but not listed), and `test/display/test_alerts.py` (a grouped row with its
flag off is silent, a grouped row does not cut terrain, there is no bell). Run through the
rb-finish-change checklist.

---

## 6. Step 3: the addon skeleton (`../rb-radar-altimeter`)

1. Copy the template's tracked files in, and run `tools/rename.sh radaraltimeter ralt`. The
   prefix becomes `ralt`, the plate `radaraltimeter.html` with controller `RadaraltimeterCtrl`
   (no `-` in plate names), and the service `rb-radar-altimeter-py.service`.
2. Keep the **Python flavour only** (owner's starting point). Drop `go/`, and drop the
   "two flavours" rule from this repo's AGENTS.md.
3. Write `docs/RALT-IF-v1.0.md` from `TMPL-IF-v1.0.md`. It is the contract between the daemon,
   the plate and `tools/bridgectl.py`.
4. CI and OTA as in the template (`make check`: compileall, version, unittest).

### 6.1 Bridge interface `RALT-IF v1.0` (draft)

Setpoints (RB-01 → addon). An absent key means the config's default.

| Key | Values | Meaning |
|---|---|---|
| `raltenable` | 0/1 | Sensor and publishing on or off |
| `raltcallouts` | 0/1 | Callouts on or off. The height is still published |

Commands (`raltcmd` / `raltarg` / `raltseq` → `raltack` / `raltrc` / `raltret`, the
template's exactly-once procedure):

| `raltcmd` | Name | `raltarg` | Effect |
|---|---|---|---|
| 1 | PING | n | Returns n |
| 2 | ZERO | – | On the ground only (GS < 5 kt for 10 s): stores the current reading as the installation offset (the antenna's height above the wheels), returned in 0.1 ft. Refused (rc ≠ 0) in flight |
| 3 | TESTCALL | height | Raises that callout once, on the ground only: an audio check before flight |
| 4 | SOURCE | 0–3 | Changes the source at run time (radar, gps_field, gps_grid, sim) |

Status (addon → RB-01). All integers.

| Key | Unit | Meaning |
|---|---|---|
| `raltstatus` | code | 0 stopped, 1 running, 2 sensor fault, 3 no sensor found, 4 out of range (above the sensor's maximum: normal in cruise) |
| `raltsource` | code | 0 radar, 1 gps_field, 2 gps_grid, 3 sim |
| `raltft` | ft | Height above ground, offset applied. 0 while `raltvalid` is 0 |
| `raltvalid` | 0/1 | A height to trust now: sensor fresh, in range, bank and pitch within limits |
| `raltvs` | fpm | Rate of height change, filtered (negative is descending). Over sloping ground this is not the VSI |
| `raltarmed` | ft | The highest callout still armed, 0 if none |
| `raltlast` | ft | The last height called, 0 if none since start |
| `raltenableactive`, `raltcalloutsactive` | 0/1 | The setpoints in force |
| `raltoffset` | 0.1 ft | The installation offset in use |
| `raltalive` | counter | The template's keepalive (5 s). The addon is gone after 15 s without a change |

**Publish policy** (the template's publisher, with a height-dependent deadband and period):

| Height | Deadband | Period at most | Why |
|---|---|---|---|
| > 1000 ft or out of range | 50 ft | 2 s | Cruise: display only |
| 200–1000 ft | 10 ft | 0.5 s | |
| < 200 ft | 1 ft | 0.2 s | The last 30 s of a landing: the HEIGHT view and the flight log |

That is about 150 POSTs per landing and a few per minute in cruise. It is light for every other
bridge client, and the flight log keeps the landing at 5 Hz.

### 6.2 Configuration `/boot/firmware/rb/rb-radar-altimeter.json` (draft)

```json
{
  "version": "1.0",
  "bridge":   { "...": "as in the template" },
  "rb01":     { "alert_url": "http://127.0.0.1/alert",
                "mapping_url": "http://127.0.0.1/settings/alertsMapping.json",
                "situation_ws": "ws://127.0.0.1/situation",
                "status_ws": "ws://127.0.0.1/status" },
  "sensor":   { "enabled": true, "source": "gps_field",
                "radar": { "driver": "TBD (D1)", "device": "/dev/ttyUSB0", "baud": 115200,
                           "max_range_ft": 2500, "min_range_ft": 1, "offset_ft": 0.0 },
                "stale_s": 0.5 },
  "validity": { "max_bank_deg": 30, "max_pitch_deg": 20 },
  "callouts": { "enabled": true,
                "heights_ft": [200, 100, 50, 40, 30, 20, 10],
                "minimums_ft": 0,
                "arm_above_ft": 300,
                "rearm_margin_ft": 20, "rearm_margin_pct": 20,
                "min_sink_fpm": 100,
                "min_ground_speed_kt": 35,
                "speech": "recorded",
                "tts_text": { "200": "two hundred", "100": "one hundred" },
                "fail_alert": true },
  "log": { "level": "INFO" }
}
```

`speech` is `recorded` or `tts`, and can be set per height with `"speech_by_height":
{"200": "tts"}`. In `recorded` the daemon always sends `"Tts": ""`. **Leaving `Tts` out would
be a bug:** RB-01 would fill in the row's `Text`, rbvoice would speak it late, and the display
would stay silent (RB-HLR-ALR-350).

---

## 7. Steps 4–6: sources, callout engine, alert pusher

### Step 4: height sources (`sources.py`, one interface)

`read() -> Sample(t, height_ft | None, quality)`, polled by the event loop at the source's rate.

| Source | How | Rate | Accuracy | Use |
|---|---|---|---|---|
| `sim` | Scripted profiles: 3° approach, flare, touch-and-go, go-around, dropout, noise | 20 Hz | exact | Unit and integration tests, bench audio |
| `gps_grid` | `Terrain_AglFt` while `Terrain_AglValid`, from `ws /status` | 1 Hz | grid error up to 755 ft | Proves the chain end to end. Not for callouts below 200 ft |
| `gps_field` | GPS MSL altitude from `ws /situation` minus the `Ele` of the nearest field within 3 NM (metres → ft). Invalid beyond 3 NM | the GPS rate (measure it on the bench: 5 or 10 Hz) | GPS vertical ±15–30 ft, and the field must be flat | **Your proposed validation source.** Better than the grid near the runway |
| `radar` | Driver for the builder's sensor (D1), behind a `Driver` class: open, parse frames, return metres | 20–50 Hz | per datasheet | The product |

Things to expect from a radar altimeter, which the driver and the validity rules handle:

- It reads the slant range in a bank. Above `max_bank_deg` or `max_pitch_deg` (from
  `/situation` `AHRSRoll`/`AHRSPitch`) the height is invalid, not corrected.
- It measures to the top of trees, roofs and crops, so the height over a wood is lower. That is
  correct for collision and wrong for "height above the runway". The pattern view shows height
  above the field from GPS/baro for that reason (section 9).
- On the ground it reads the antenna's height, which ZERO stores as the offset.
- It has a minimum range: below it the value is clamped, and a value under `min_range_ft` counts
  as "on the ground".

### Step 5a: callout engine (`callouts.py`, pure, unit-tested)

Input per sample: `t`, `h` (ft or None), `vs` (fpm, filtered), `gs` (kt), `valid`.

```
state per height c: ARMED | FIRED
arm all            when h > arm_above_ft for 2 s and airborne (gs >= min_ground_speed_kt)
fire c             when ARMED[c] and prev_h > c >= h (crossing downwards)
                   and vs <= -min_sink_fpm and valid for the last 0.5 s
                   -> only the LOWEST height crossed in this step is spoken (a fast sink or a
                      short dropout never queues "50 40 30" late); the higher ones become FIRED
rearm c            when h > c + max(rearm_margin_ft, c * rearm_margin_pct/100)
                   (go-around, bounce, touch-and-go)
landed             h < 3 ft and gs < min_ground_speed_kt for 3 s -> all FIRED until "arm all"
dropout            not valid -> prev_h forgotten: no crossing across a gap
fail alert         valid lost for > 2 s while any height is ARMED and h was < arm_above_ft
                   -> one EVENT_TYPE_RALT_FAIL per approach
minimums           if minimums_ft > 0: the same rule, its own row
```

Hysteresis comes from the rearm margin (a height jittering around 40 ft speaks "forty" once),
and from the crossing rule, which needs a strict `prev_h > c`.

**Tests** (`tests/test_callouts.py`, profiles from `sim`):

| Profile | Expected |
|---|---|
| 3° approach at 500 fpm to landing | 200 100 50 40 30 20 10, in order, once each |
| Same at 1200 fpm | every call spoken. If two crossings fall between samples, only the lower one |
| Flare: level at 8–12 ft for 4 s | "ten" once |
| Go-around from 30 ft to 400 ft, second approach | the full list again |
| Touch-and-go | the full list on each circuit |
| Low pass at 60 ft, level | 200 100 only |
| Climb after take-off | nothing |
| Jitter ±3 ft around 40 ft | "forty" once |
| Dropout 25 → (gap) → 12 ft | nothing for 20, then "ten" |
| Bank 45° on base at 300 ft | invalid, nothing, no fail alert |
| Taxi with a noisy sensor | nothing (ground speed gate) |
| Aerobatics at 1500 ft (recorded I-RVDX profile) | nothing |

### Step 6: alert pusher (`alerts.py`, the daemon's only new I/O)

- At start, and on every `alertsMapping.json` change (polled every 60 s): `GET mapping_url`
  and find the type index of each `EVENT_TYPE_RALT_*` by `Id` in the `en-US` list. A missing
  row disables that height and logs it once. There are no hard-coded numbers, so rows added by
  other plans never break the addon.
- `POST /alert {"Type": n, "Title": "", "Tts": ""}` (or the TTS text), timeout 0.3 s, no retry:
  a late callout is dropped, never replayed.
- At most 2 callouts per second, a cap that can only cut nonsense.
- Each raise is logged with the sample time, so latency can be measured from the logs.

---

## 8. Step 7: which field, which runway, which pattern (no autopilot destination)

This is the core of the traffic pattern view. It is a pure JS module,
`addons/js/patternestimator.js`, in the style of `windestimator.js`: it is fed every situation
frame, driven by the data clock, testable in node and the display tests, and replayable on the
recorded flights.

### 8.1 Landing intent: scoring candidate fields

Candidates: every field of `db.airfields.json` within 10 NM, re-listed every 10 s. Each one is
scored once a second over the **last 60 s**, never over the route, so a decision to divert
shows within about 30 s.

| Feature | Measure | Points towards landing |
|---|---|---|
| Closure | `-d(distance)/dt` divided by GS | Approaching, not passing by |
| Height for distance | height above the field `H = alt − Ele` against `Hexp(d) = min(pattern_alt, 318 ft/NM · d)` | `\|H − Hexp\|` small |
| Descent | VS over 60 s | Descending towards the field |
| Slowing | GS (or IAS) against its median of the last 10 min | Slower than cruise |
| **Circuit geometry** | Aircraft in the runway frame (`x` along the runway, `y` across) with its track relative to the runway heading: parallel at 0.4–1.5 NM (downwind), perpendicular beyond the threshold (base), lined up with `\|y\| < 0.15 NM` (final) | **Strongest**: nobody flies a circuit by accident |
| Pilot | A field tapped on the plate, or the autopilot target when it is a field | Override: locks at once |

The weights are tuned on the recorded I-RVDX flights (section 11), not guessed.

- **Lock:** the best field above a threshold for 15 s, or at once on final (lined up, under
  2 NM, `H` < 700 ft).
- **Switch:** another field must beat the locked one by a margin for 20 s. This hysteresis keeps
  two fields 3 NM apart from flapping.
- **Release:** climbing above `pattern_alt + 500 ft` with the distance growing for 30 s
  (departure), or 60 s on the ground (landed). A touch-and-go keeps the field.
- **Output:** `{field, runwayEnd, side, patternAltFt, leg, confidence, source}`. Below 0.5
  confidence the view says "intent unknown" and shows the nearest field without a leg.

This deliberately uses the same 5 NM / 1000 ft picture as `Terrain_Phase` but does not depend on
it. It could later replace the "nearest field" in `terrain.go`, so that terrain suppression and
callouts follow the field the pilot is really flying to (owner decision, not in this plan).

### 8.2 Runway end in use

Used in this order, each with its source shown on the screen:

1. The pilot flipped it (one tap on the runway).
2. **Geometry:** already on downwind or final for one end. What the aircraft does beats the
   theory.
3. **Wind:** `windestimator` in the situation (or the field's METAR from `/wx/metar` when it has
   an ICAO code): the end with the most headwind, as ForeFlight's pattern tool proposes. Below
   4 kt of wind, the field's preferred end from the pattern file.
4. Otherwise: the end closest to the aircraft's arrival direction.

### 8.3 Pattern side and height: where the "design" comes from

The database has no pattern data, and authority sources for Italian strips have no reuse licence
([airfield-database-sources.md](airfield-database-sources.md)). So the pattern is layered, and
the view always says which layer it uses:

| Layer | Source | Content |
|---|---|---|
| L1 | `settings/patterns.json`, edited by the builder or owner (cloud-shared later) | Per field and runway end: side, altitude AAL, downwind offset, no-fly side, notes ("avoid village N") |
| L2 | Learned from this aircraft's own flight logs | Side and height of the circuits flown there before |
| L3 | Learned from traffic seen around the field: OGN/FLARM and ADS-B tracks in the flight log's traffic data | Side and height that other aircraft fly. A track below 1500 ft AAL within 2 NM that ends at the field is a sample |
| L4 | Default rule | Left hand, 1000 ft AAL, downwind offset 0.7 NM (0.5 NM for ULM fields `IT-*`), the 45° entry |

L2 and L3 come from an **offline tool**, `tools/learn_patterns.py` in the addon repo. It reads
datalog SQLite files (flight-log-analysis skill, `~/Desktop/win10/`), cuts each arrival into
legs in the runway frame, and writes `patterns.learned.json` with a sample count and
confidence. L1 always wins over learned data. Learned data with fewer than 5 samples is shown as
a hint, never as fact.

This is how RB-01 "understands the design" of a circuit at a field with no published data: from
what is actually flown there.

### 8.4 Leg in the circuit

From `(x, y, track − runway heading, H)` of the chosen runway end and side: `ENTRY`, `CROSSWIND`,
`DOWNWIND`, `ABEAM` (abeam the threshold), `BASE`, `FINAL`, `SHORT FINAL` (< 0.5 NM), `UPWIND`,
`DEPARTURE`, with a 5 s hold. The same function classifies every traffic target (section 9).

### 8.5 Data the airfield file needs (dependency)

`db.airfields.json` carries one runway and no thresholds. The leg geometry works with the
reference point and heading, but it is only good where the reference point lies near the runway
middle, as on most strips. Recommended, not blocking: extend the OurAirports rebuild script
(airfield-database-sources.md) to add `runways: [{le_ident, he_ident, le_lat, le_lon, he_lat,
he_lon, heading, length_ft, surface}]` from `runways.csv`. That gives real thresholds and
second runways. Fields without it keep today's single-runway model.

---

## 9. Step 8: the addon plate `radaraltimeter`

### 9.1 What the competitors do (sources at the end)

| Product | Radar height and callouts | Pattern and runway |
|---|---|---|
| Garmin G3X Touch | Radio altimeter as a minimums source. Callouts configurable from 50 ft down to 1 ft with a radar altimeter. Display to 1 ft below 50 ft | Extended runway centrelines (200 ft – 5 NM), Visual Approach with a 3° vertical path to a runway, runway locator chevrons. No drawn traffic pattern |
| Garmin GHA 15 | Radar "height advisor" for experimental aircraft, callouts from 300 ft down to 1 ft, with G3X and GI 275 | – |
| Dynon SkyView | No native radar altimeter found. AGL on a map info item | – |
| ForeFlight | AGL alerts at up to six heights (GPS based) | Traffic Pattern procedure: pick a runway (the one with the best headwind is flagged) and an entry (45°, midfield), set a pattern altitude, the pattern drawn on the map. **Pilot plans it by hand** |

The gap for a private pilot at an unfamiliar or uncontrolled strip:

- Nobody **infers** the pattern from the flight. Everybody asks the pilot to plan it.
- Nobody says where **the other traffic is in the circuit**.
- Nobody joins the pattern to engine-out glide reach.

RB-01 has all three inputs already: FLARM, ADS-B and OGN traffic; the glide model; and the wind.

### 9.2 Views

A knob or a swipe cycles three views (keypad navigation, like every other page). The 480 panel
is round, with no corners: everything stays inside the circle.

**PATTERN, 480 × 480 round panel**

```
              .-~~~~~~~~~~~~~~~~-.
          .-~  LIQF 20 · LH · 1000  ~-.          field · runway end · side · circuit alt
       .-~   wind 230/12  HW 9 XW 7R    ~-.      components for that end, XW in amber over limit
     /                                      \
    |      ┌─────────── DOWNWIND ────────┐    |
    |      │            ✈ ← you           │    |  own ship on the leg it is flying, leg lit
    |  B   │                              │    |
    |  A   │      ════════════════ 20     │ C  |  runway to scale, threshold of the active end
    |  S   │                              │ W  |
    |  E   │   ◆ F-GXYZ  FINAL  +200 ft  │    |  traffic placed and labelled BY LEG
    |      └──────────── UPWIND ──────────┘    |
    |                                          |
     \   H 1050 AAL  ▲ on profile   GLIDE ✓  /   height above field · profile · runway in glide
       ~-.   1 on final · 0 on downwind   .-~    traffic summary, spoken as a hint later
          ~-.     LH learned (14 trk)  .-~       pattern source and confidence
              `-~~~~~~~~~~~~~~~~~~~-´
```

**PATTERN, 1024 × 600**

```
┌───────────────────────────────────────────────┬──────────────────────────────┐
│ LIQF  San Sepolcro   RWY 20 ▸ LH  1000 ft AAL │  HEIGHT                       │
│ source: patterns.json         [⇄ RWY] [FIELD] │   RA   ┃ 380 ft  ▼ 520 fpm    │
│                                               │        ┃ next call 200       │
│        ┌──────────── DOWNWIND ──────────┐     │  AAL 1050 ft (GPS)           │
│        │  ✈ ABEAM — start descent       │     ├──────────────────────────────┤
│   BASE │                                │ CW  │  WIND 230/12 G18             │
│        │   ═════════════════ 20         │     │  HW  9 kt   XW  7 kt R       │
│        │                   ◆ D-MABC     │     │  XW limit 15 kt  ✓           │
│        └──── FINAL ◂ 1 traffic ─────────┘     ├──────────────────────────────┤
│                                               │  STABILISED at 500 ft        │
│  3° profile: ▲ 120 ft high                    │   ✓ lined up  ✓ sink < 1000  │
│  Glide to runway from here: ✓ +300 ft spare   │   ✗ speed 85 kt (Vref 65)    │
├───────────────────────────────────────────────┴──────────────────────────────┤
│  TRAFFIC IN CIRCUIT   D-MABC final 0.8 NM +200 ft   ·   OGN 3F21 downwind     │
└──────────────────────────────────────────────────────────────────────────────┘
```

**HEIGHT** (the radar view, large type, for the last 500 ft)

```
          .-~~~~~~~~~~~~~~~~-.
       .-~     RADAR ALT      ~-.
     /                          \
    |          ┃  200 ○            |     callout heights on the tape: ○ armed, ● called
    |          ┃  100 ○            |
    |     4 2  ┃   50 ●            |     big height, to 1 ft below 50 ft (as G3X)
    |          ┃   40 ○            |
    |    ▼ 520 fpm                 |
     \   RADAR · valid · 0.0 ft off /     source · validity · ZERO offset
       ~-.  CALLOUTS ON       .-~
          `-~~~~~~~~~~~~~~~~-´
```

**SETUP**

```
  RADAR             [ ON  ]        raltenable
  CALLOUTS          [ ON  ]        raltcallouts
  SOURCE            [ RADAR ▾ ]    SOURCE command: RADAR / GPS FIELD / GPS GRID / SIM
  VOICE ON DISPLAY  [ ON  ]        Display_Audio_Agl_Enabled (this display, same as Settings)
  ZERO ON GROUND    [ SET ]        ZERO command, greyed in flight
  TEST VOICE        [ 40 ▸ ]       TESTCALL, greyed in flight
  status: running · alive 3 s ago · offset 1.8 ft · 312 calls since start
```

### 9.3 What is there for the private pilot, beyond the competitors

1. **Automatic pattern** (section 8): no planning, and it works after a diversion.
2. **Traffic by leg:** "1 on final, 1 on downwind". This is the situational awareness that
   matters at an uncontrolled strip with FLARM traffic. A spoken hint ("traffic on final") is a
   later option, through the same transient rows.
3. **Gates instead of numbers:** "ABEAM, start descent", the 3° profile as high or low in feet,
   and the stabilised check at 500 ft: lined up, sink under 1000 fpm, speed within Vref
   +10/−5. The bands come from `aircraft.json` and the rules (voice-alerts.md decision 2).
4. **Crosswind for the chosen end** against the aircraft's demonstrated crosswind (a new
   `aircraft.json` field), in amber over the limit.
5. **Glide reach to the runway** from the current position, with the existing glide model
   ([glide-range.md](../glide-range.md)), so an engine failure on downwind has its answer
   already on the screen.
6. **The pattern's source on screen** (file, learned, default), so the pilot knows how much to
   trust the drawing.

The plate is drawn as SVG/DIV in the existing style. Display tests go into `test/display`
(rb01-display-tests skill): every view at 480 round and 1024 × 600, knob navigation, no data,
and the addon gone (`raltalive` stale → NO DATA).

---

## 10. Step 9 (optional): radar height inside RB-01 (D7)

Only if the owner wants it, after the callouts have flown:

- Bottom bar AGL: `RA 42` instead of the GPS AGL while `raltvalid` is 1 and the key changed in
  the last 2 s (`bridgeFloatChanged`, the stale rule of #228).
- Attitude plate: a radar height box under 2500 ft, as G3X shows it.
- `terrain.go`: phase and suppression trust the radar height below 1000 ft.
- GPS callouts (spoken-callouts.md): the 500 ft call stays quiet while the radar is valid (D5).

Each is a separate, small change with its own requirement and test.

---

## 11. Verification and validation

| Level | How | Pass |
|---|---|---|
| Unit | `tests/test_callouts.py`, `test_sources.py`, `test_alerts.py` (mapping by `Id`, `Tts: ""` always present in recorded mode), `node` tests of `patternestimator.js` | All profiles of step 5a |
| Integration (no RB-01) | `tools/mock_bridge.py --hmi ../roastbeef` plus a mock `/alert` that records calls; `sim` source | The calls arrive in order; the plate shows HEIGHT and SETUP |
| Daemon (dev box) | `stratuxrun` with a replayed recorded flight (daemon-local-run skill), addon on `gps_field` | Per landing: the calls heard, in order, and **0 callouts** in cruise, aerobatics and taxi across all flights in `~/Desktop/win10/` |
| Pattern estimator | Replay of the I-RVDX flights with landings (PG26, LIPV, Delfina) | Correct field ≥ 90 % of the last 3 min before each landing, locked by 1 NM final, correct runway end, no field flapping. Diversions found in the logs are checked by hand |
| Bench | bench-rb01: latency POST → sound (target < 250 ms), Pi `aplay` and Chromium, Italian browser plays `_IT` | Step 1 numbers recorded in this doc |
| Flight | Owner, with `gps_field` first, then the builder with the radar | The calls heard where expected. The flight log's `bridgefloat` `raltft` against the GPS height above the field |

---

## 12. Order, effort, where

| Step | What | Repo | Effort | Code impact |
|---|---|---|---|---|
| 1 | Callout rows + voice files + latency measurement | roastbeef | S | data only |
| 2 | `Group` (voice-alerts step 3), transient rows, optional preload | roastbeef | S | `alerts.go` ~10 lines, `servicealerts.js`, tests |
| 3 | Addon skeleton from the template, `RALT-IF v1.0`, config | rb-radar-altimeter | S | new repo |
| 4 | Sources `sim`, `gps_grid`, `gps_field` | rb-radar-altimeter | S | |
| 5a | Callout engine + tests | rb-radar-altimeter | M | |
| 5b | Radar driver (after D1) | rb-radar-altimeter | S–M | |
| 6 | Alert pusher (mapping by `Id`) | rb-radar-altimeter | S | |
| 7 | Pattern estimator + `learn_patterns.py` + `patterns.json` format | rb-radar-altimeter (JS module in the plate) | M–L | |
| 8 | Plate: SETUP, HEIGHT, then PATTERN | rb-radar-altimeter | M | |
| 9 | Optional RB-01 integration (D7) | roastbeef | S each | |
| 10 | Replay, bench, flight validation | both | M | |

Steps 1 + 3–6 give working callouts on GPS heights and prove the chain before the radar is
connected. Step 2 can run in parallel. Step 7 does not depend on the radar at all, and can start
as soon as step 3 exists.

## 13. Risks and open points

- The sensor itself (D1): rate, range, interface, behaviour over grass, water and tall crops.
- rbvoice latency for the `tts` mode: unmeasured. That is why `recorded` is the default (D4).
- The Pi's `aplay` has no queue (daemon-alert-speaker.md). Short clips make this harmless. A
  queue stays out of scope.
- Learned patterns (L2/L3) are only as good as the traffic recorded. Fields with no history
  fall back to the default rule, and the screen says so.
- Licence of any data source added for patterns or runways: check before shipping, as
  airfield-database-sources.md requires.
- This is a supplemental, advisory display. The callouts and the pattern view assist the pilot
  and never replace the pilot's look outside. The wording on the plate and in the manual should
  say so.

## Sources (competitor cells, read 2026-12-15)

- Garmin G3X Touch: [Altitude Voice Callouts](https://www8.garmin.com/manuals/webhelp/GUID-7317DC85-4516-4684-BBAF-FD7BE84D5E86/EN-US/GUID-D7FEC598-8765-445B-8D96-B5F2CDBC7CA3.html), [Radio AGL](https://www8.garmin.com/manuals/webhelp/GUID-1FA95EDE-BA0A-4000-B109-7E73945389F7/EN-US/GUID-08825856-C502-4583-93FE-F08B0834F861.html), [Visual Approaches](https://www8.garmin.com/manuals/webhelp/GUID-1FA95EDE-BA0A-4000-B109-7E73945389F7/EN-US/GUID-F02465DC-94F9-440B-9B36-25437A333719.html), [Extended runway centerlines](https://www.garmin.com/en-US/blog/aviation/terminal-safety-solutions-extended-runway-centerlines/)
- Garmin GHA 15: [Kitplanes](https://www.kitplanes.com/garmin-introduces-gha-15-height-advisor/), [AVweb](https://www.avweb.com/aviation-news/garmin-introduces-radar-height-advisor/)
- Dynon SkyView: [software updates](https://dynonavionics.com/skyview-software-updates.php), [forum: AGL on SkyView](https://forum.flydynon.com/threads/agl-on-skyview-display.13457)
- ForeFlight: [AGL alert altitudes](https://foreflight.com/enhancements/agl-alert-altitudes), [12.7 visual approaches and traffic pattern](https://ipadpilotnews.com/?p=18607), [runway selection](https://ipadpilotnews.com/2015/01/10-tips-increase-runway-awareness-foreflight/)

## 14. Built (2026-12-15, uncommitted)

**roastbeef**

| What | Where | Check |
|---|---|---|
| 10 rows `EVENT_TYPE_RALT_500` … `_10`, `_MINIMUMS` (`Group` `AUDIO_STATUS_AGL`, `Transient`), `_FAIL` (ordinary warning with its own voice, so it is spoken without TTS), types 31–40, `en-US` and `it-IT` | `web/settings/alertsMapping.json` | `TestEveryEventTypeHasARowInEveryLanguage`, `TestEveryCalloutRowNamesAKnownDisplayFlagInEveryLanguage` |
| 20 placeholder voices (9 callouts + the failure, two languages), `.wav` + `.mp3`, Piper (rbvoice voices), -14 LUFS. Lengths: 0.30–0.49 s at 50 ft and below, 0.33–0.78 s above | `web/RB-01/sounds/EVENT_TYPE_RALT_*`, `tools/voices/make_alert_voices.py` (`--check` for CI, `--missing` keeps hand recordings) | `TestEverySoundAndIconTheMappingNamesExists`; Vosk speech recognition: 18/20 exact, "Minimums"/"Minimi" not recognised (listen to them) |
| `Group` and `Transient` in `EventHolder`; a transient row is broadcast, logged and played, never listed | `main/alerts.go` `pushEvent`, `alertTypeTransient` | `TestATransientAlertIsSentAndLoggedButNotListed` (RB-HLR-ALR-360) |
| A grouped row: display flag, no bell, no balloon, never cuts an ungrouped sound | `web/RB-01/services/servicealerts.js` `raiseAlert`, `alertGroupWanted` | `test/display/test_alerts.py` `check_callout_group` (RB-HLR-ALR-370), 135/135 |
| Requirements, FHA, provenance, API | `requirements/RB-HLR-ALR.md`, `docs/certification/fha.md`, `docs/certification/provenance.md`, `docs/http-api.md` | `scripts/trace.py --check`, `scripts/provenance.sh --verify` |

| End-to-end test: real `stratuxrun` (alerts on, `Audio_Enabled`, null ALSA, `strace` on `aplay`), NMEA rebuilt from the flight logs into TCP :30011 at the recorded pace, the addon on `gps_field` | `test/integration/test_radar_altimeter.py` (local only; `RALT_KEEP=<dir>` keeps the logs) | 4 windows, 2026-12-15: Montemelino 200…10 (all 7), Delfina 200…20, Foligno 200…10, aerobatics over Foligno none. Every callout with `Tts ""`, none in `/getAlerts`, one `aplay` of the right `.wav` per callout |

**../rb-radar-altimeter** (built by that repo's session, staged and not committed): Python daemon
(sources `radar` with a generic line driver, `gps_field`, `gps_grid`, `sim`; callout engine;
alert pusher resolving the rows by `Id`; publisher; RALT-IF v1.0), plate `radaraltimeter`
(SETUP, HEIGHT, PATTERN), `patternestimator.js`, `learn_patterns.py`, `replay_sqlite.py`,
`replay_patterns.js`. 99 Python tests and 10 node tests pass. Results in its `docs/validation.md`:

| Replay of 35 flights (29 landings, 30 slow-downs as negatives) | Result |
|---|---|
| Calls in cruise, aerobatics, taxi | 0 |
| `gps_field` 1 Hz: landings with 200 / 100 / 50 / 40 called | 27 / 28 / 28 / 28 of 29 |
| `gps_field` 1 Hz: 30 / 20 / 10 | 26 / 19 / 11: GPS touchdown bias −38 to +35 ft, the 10 ft call came only where the bias was ≤ +6 ft. This is what the radar is for |
| Calls outside a landing | 8, all real descents below 200 ft (go-around from 105 ft, low passes at 164–193 ft, a log ending on short final) |
| 200 ft call lost to the 30° bank gate in the turn to final | 4 of 29 landings at 1 Hz |
| Pattern: right field for ≥ 90 % of the last 3 min / locked by 1 NM final | 22 / 23 of 29 (targets 90 % not met: Montemelino against Molinella 2.6 NM away) |
| Pattern: runway end / side / slow-downs taken for a landing | 20 of 27 / 22 of 26 / 0 of 30 |

Not done: 2c (preload; waits for the bench latency measurement), step 9 (D7), the bench,
the radar itself (D1), the plate at real panel sizes, and the flight checks.

