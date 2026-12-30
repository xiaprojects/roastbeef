# Voice Alerts: Recorded Voices on the Existing Alert System

Plan for rank 1 of the agreed priorities (`docs/product/competitor-features.md`, "Voice
callouts wired to events, engine limit alerts included").

**Status: plan, 2026-12-09, owner's decisions recorded. Step 3 built 2026-12-15, steps 4 and 4b
built 2026-12-17 (#233, not on the bench, not flown); the four rules are not in
`../rbvoice` yet. Steps 1–2 for the engine rows still open. Built state: "Built 2026-12-17" below.**

## Owner's decisions (2026-12-09)

1. **Reuse the current alert system; only add recorded voices to it.** The rbvoice rules
   are reused.
2. **Rules only, a single source of truth.** Every callout is a rule in
   `rbvoice-aircraft-rules.json`. Its thresholds are written only there, the speed limits
   included, with no copy in `aircraft.json` and no test that compares the two.
3. **Selected altitude is a rule too:** it has a name, `ALTSEL`, and it is evaluated by the same rule code as the
   other rules, `main/ems.go`. The callout probes themselves live in `main/callouts.go` (owner, 2026-12-17:
   moved out of `ems.go` to keep it clean).
4. **Piper voices**, the ones rbvoice uses.
5. **Speak once, on entering a colour.** No repeat while the colour holds.
6. **No EMS table:** the callout values are not written to the flight log's EMS table.
7. **The daemon's speaker stays as it is today.** Its language problem is written down as
   technical debt ([daemon-alert-speaker.md](daemon-alert-speaker.md)), not fixed here.

**Relation to `spoken-callouts.md` (2026-11-26).** Its decisions on 1 Hz, `mySituation`,
the pilot's speed source, bank 45°, alert list and flight log, on by default, and the
Switchboard flags still hold. This plan replaces three of its choices: the one chime becomes
recorded voices, its separate trigger code (`main/callouts.go`) becomes rules, and the
event types 30–37 it reserved are released. The 500 ft and 1000 ft AGL callouts are not in
this plan (see "Not in this plan").

## What exists today (checked 2026-12-09)

| Piece | Where | What it already does |
|---|---|---|
| Alert rows | `web/settings/alertsMapping.json`, `en-US` and `it-IT`, 30 rows each | One row per event type: `Id`, `Text`, `Sound`, `Icon`. The row index is the event type, and a new type only needs its row (`alertTypeDefined`) |
| Rules | `web/settings/rbvoice-aircraft-rules.json`, maintained in `../rbvoice`, fetched by `scripts/fetch_rbvoice_rules.sh` | 16 rules: name, algorithm (`average`, `max`, `min`, `averageDiff`), probes, colour bands, optional `"alert": false`. The same file drives rbvoice's spoken answers (`RuleEvaluator.py`) and the daemon's alerts |
| Rule alerts | `main/ems.go` `evaluateRules` | Entering yellow or red raises an alert, staying in that colour updates it, and leaving closes it. The same rule and colour is not raised again within `EMS_RULE_ALERT_INTERVAL` (5 min) |
| Per-rule rows | `EMSRule.alertTypeFor` | A rule uses the row `EVENT_TYPE_<RULE>_<COLOR>` when the mapping has one (found by name), else the generic `EVENT_TYPE_EMS_RULE_YELLOW` / `_RED` |
| Internal probes | `ems.publishInternal` / `withdrawInternal` | The daemon publishes values of its own (air quality, icing) the way a sender posts them. Withdrawing a probe closes its rule's alert |
| Daemon playback | `main/alerts.go` `pushEvent` | `aplay <Audio_SoundsDir>/<Sound>.wav`, always from the `en-US` row. `Audio_Enabled` is off by default |
| Display playback | `web/RB-01/services/servicealerts.js` `raiseAlert` | `sounds/<Sound>.mp3` from the row in the browser's language, `en-US` if that language has none; gated by `Display_Audio_Alerts_Enabled`; an alert with a `Tts` plays no sound while rbvoice is known to speak, unless `Display_Audio_Alerts_WithTts_Enabled` (off by default, RB-HLR-ALR-350); one `audioproxy` element, so a new sound cuts the one playing |
| Display flags | `SWITCHBOARD_DISPLAY_TOGGLES` in `switchboard.js` and the settings page (built 2026-12-02) | `AUDIO_STATUS_UNUSUALATTITUDE`, `AUDIO_STATUS_AGL`, `AUDIO_STATUS_AIRCRAFTLIMITS`, default on. Nothing reads them yet |
| Recorded voices | `web/RB-01/sounds/` | Terrain, autopilot, GPS, system and generic EMS voices; Italian terrain voices with the `_IT` suffix. WAV 16 bit mono 48 kHz, MP3 64 kbps mono 48 kHz |
| rbvoice TTS | `../rbvoice`, Piper | `en_GB-alan-medium`, `it_IT-paola-medium` (also fr, es, de); spoken probe names in `answers` of `rbvoice-cases.<lang>.json` ("exhaust one", "primo cilindro") |

Today only `CABINAIR` and the two `ICING` rules have rows of their own, and those play the
generic `generic_warning` / `danger` beeps. Every other alerting rule (`OILAVG`, `EGTMAX`,
`CHTMAX`, `CHTDIFF`, `EGTDIFF`, `RPMMAX`, `BATTERY`, `UNDERVOLTAGE`) says only "Engine
parameter in yellow / red range".

## Plan

### Step 1: the voice files

`tools/voices/make_alert_voices.py`:

- reads `alertsMapping.json`. For each row whose `Sound` is its own `Id` (the convention of
  the terrain and autopilot rows), it speaks the row's `Say` field if it has one, else its
  `Text`. `Say` is for a balloon text too long to speak, and the daemon ignores the field;
- Piper with the rbvoice voices: `en_GB-alan-medium` for `en-US` and `it_IT-paola-medium`
  for `it-IT`;
- writes `<Sound>.wav` (16 bit mono 48 kHz) and `<Sound>.mp3` (64 kbps mono) to
  `web/RB-01/sounds/`, and to `web/sounds/` where that copy has the row. Italian files end in
  `_IT`, and their `it-IT` row names them, as for terrain;
- trims the silence, matches the loudness of the existing voices, and records each voice
  model and its hash in `docs/certification/provenance.md`;
- `--check` only lists rows that have no file, so CI can run it without Piper.

Before anything ships, the licence on each Piper voice's model card is checked and recorded.
The Italian terrain voice has the same open point (`terrain-alerts.md`).

### Step 2: engine limit voices (data only)

One row for each non-green colour of every rule that raises alerts, in both languages, each
with its own voice. The names follow `alertTypeFor`, so Go does not change:

| Rule | Yellow (`en-US`) | Red (`en-US`) |
|---|---|---|
| `OILAVG` | Oil temperature high | Oil temperature, red line |
| `EGTMAX` | Exhaust temperature high | Exhaust temperature, red line |
| `CHTMAX` | Cylinder head temperature high | Cylinder head temperature, red line |
| `CHTDIFF` | Cylinder head temperatures uneven | Cylinder head temperatures, large spread |
| `EGTDIFF` | Exhaust temperatures uneven | Exhaust temperatures, large spread |
| `RPMMAX` | Engine RPM high | Engine overspeed |
| `BATTERY` | Battery voltage caution | Battery voltage low |
| `UNDERVOLTAGE` | — (no yellow band) | Undervoltage |

The six existing rows (`CABINAIR`, `ICINGCARB`, `ICINGAIRFRAME`, yellow and red) get a voice
instead of the generic beep. The Italian texts reuse rbvoice's words ("cilindro", "scarico",
"giri motore", "sottotensione").

- **`BATTERY` yellow covers two bands** (12.0–12.5 V and 15.9–99 V), so its text says neither
  "low" nor "high".
- **Numbering:** new rows are appended, from type 30 up. The callout rows are found by name,
  so their numbers do not matter.
- **Test** (`main/alerts_test.go`): every alerting rule in the fetched rules file has a row for
  each non-green colour it has. Today a missing row silently falls back to the generic one.
  `TestEverySoundAndIconTheMappingNamesExists` already catches a row that names a missing file.

### Step 3: the display speaks the callouts by flag

**Built 2026-12-15 for the radar altimeter callouts** (RB-HLR-ALR-370, [radar-altimeter.md](radar-altimeter.md) step 2a): `Group` in `EventHolder` and `raiseAlert()`, no balloon for a grouped row. The daemon's `aplay` still plays grouped rows. Step 1's script exists as `tools/voices/make_alert_voices.py`.

- A callout row carries `"Group"` with the name of its Switchboard toggle. `raiseAlert()` looks
  it up in `SWITCHBOARD_DISPLAY_TOGGLES`. If that display's flag is off (it defaults to on),
  the display plays no sound and shows no balloon.
- A grouped row does not light the bell. It also never cuts a sound with no group: "bank
  angle" never cuts a terrain warning. An ungrouped alert, such as terrain or engine red,
  still cuts a callout.
- Engine rows have no group and follow `Display_Audio_Alerts_Enabled`, as they do today.
- The daemon's `aplay` is left as it is (decision 7). With `Audio_Enabled` on it still speaks
  every row, grouped ones included, in English, whatever the display flags say. See
  [daemon-alert-speaker.md](daemon-alert-speaker.md).
- `EventHolder` in `main/alerts.go` gets the `Group` field, so `/alerts/mapping` and the tests
  can see it.

### Step 4: callout rules, probes in `main/callouts.go`

**Probes.** A 1 Hz loop in `main/callouts.go`, feeding the rule code in `main/ems.go` (decision 3), publishes the
callout probes through the internal-probe path and withdraws them when they stop applying. It
holds no thresholds and raises no alerts. Every limit is in a rule (decision 2).

| Probe | Value | Published when |
|---|---|---|
| `attitude_bank` | \|roll\|, whole degrees | airborne and attitude valid |
| `speed_kt` | the speed from `Callouts_SpeedSource` (`IAS`, `IAS_GPS`, `GPS`), whole knots | airborne and the source valid |
| `speed_low_kt` | the same speed | airborne and at least 300 ft AGL (`Terrain_AglFt` valid), so take-off and landing never say "low speed" |
| `altitude_selected_dev_ft` | \|indicated altitude − selected altitude\|, whole feet | a selected altitude is set **and has been captured**: within ±200 ft for 10 s since it was set. Changing it or switching it off withdraws the probe until the next capture |

- **Airborne** means ground speed at or above `TERRAIN_MIN_GROUND_SPEED_KT` (45 kt, or
  `Terrain_Alerts_MinSpeedKmh`). Terrain uses the same gate, so the daemon has one definition of
  "flying". When the gate closes, the probes are withdrawn and any active callout closes.
- **Capture** is what keeps `ALTSEL` quiet when the pilot sets a new altitude 3,000 ft away:
  without it, the first value would already be yellow and would speak at once.
- **Selected altitude source:** the HMI posts it to `/bridge/float` as `selected_altitude_ft`,
  as it already posts `qnh`; 0 or no key means off, and it is not kept across a reboot.
  Indicated altitude is the baro altitude corrected with that QNH, the same altitude the tape
  shows. The bug on the tape (touch and knob, 100 ft steps) is the HMI part
  (`spoken-callouts.md`, "Selected altitude"; competitor rank 5).
- **No EMS table** (decision 6): these four probes are marked as not logged.
  `publishInternal` skips `logEMS` for them, so the flight log's EMS table never sees them.
  They are still in the EMS data that `GET /getEMS` and the `/ems` socket carry, so rbvoice
  can answer "what is the bank angle", and a display test checks that the EMS page ignores
  probes it has no gauge for. The callouts themselves are in the flight log's alerts table,
  like every alert.

**Rules**, added to `rbvoice-aircraft-rules.json` in `../rbvoice` (decision 2). The numbers
here are placeholders; the test aircraft's values come from its POH:

```json
{ "name": "BANK",      "algorithm": "max", "probeNames": ["attitude_bank"],
  "colors": [ {"color": "green", "min": 0, "max": 45}, {"color": "yellow", "min": 45, "max": 60},
              {"color": "red", "min": 60, "max": 181} ], "hysteresis": 5, "repeatSeconds": 30 },
{ "name": "OVERSPEED", "algorithm": "max", "probeNames": ["speed_kt"],
  "colors": [ {"color": "green", "min": 0, "max": 130}, {"color": "yellow", "min": 130, "max": 160},
              {"color": "red", "min": 160, "max": 999} ], "hysteresis": 3, "repeatSeconds": 30 },
{ "name": "LOWSPEED",  "algorithm": "min", "probeNames": ["speed_low_kt"],
  "colors": [ {"color": "red", "min": 0, "max": 55}, {"color": "green", "min": 55, "max": 999} ],
  "hysteresis": 3, "repeatSeconds": 30 },
{ "name": "ALTSEL",    "algorithm": "max", "probeNames": ["altitude_selected_dev_ft"],
  "colors": [ {"color": "green", "min": 0, "max": 200}, {"color": "yellow", "min": 200, "max": 99999} ],
  "hysteresis": 50, "repeatSeconds": 30 }
```

| Row | `en-US` text | Group |
|---|---|---|
| `EVENT_TYPE_BANK_YELLOW` | Bank angle | `AUDIO_STATUS_UNUSUALATTITUDE` |
| `EVENT_TYPE_BANK_RED` | Bank angle, bank angle | `AUDIO_STATUS_UNUSUALATTITUDE` |
| `EVENT_TYPE_OVERSPEED_YELLOW` | Caution, speed | `AUDIO_STATUS_AIRCRAFTLIMITS` |
| `EVENT_TYPE_OVERSPEED_RED` | Overspeed | `AUDIO_STATUS_AIRCRAFTLIMITS` |
| `EVENT_TYPE_LOWSPEED_RED` | Low speed | `AUDIO_STATUS_AIRCRAFTLIMITS` |
| `EVENT_TYPE_ALTSEL_YELLOW` | Altitude | `AUDIO_STATUS_AGL` |

**Two optional rule fields, read by Go only.** `RuleEvaluator.py` reads only the keys it
knows, so rbvoice is unaffected; its tests are run to confirm.

- `hysteresis`: a colour changes only when the value is past the band edge by this much.
  Without it, a bank held at 45° would open and close an alert every second.
- `repeatSeconds`: the time before the same rule and colour may speak again after leaving
  it. It replaces `EMS_RULE_ALERT_INTERVAL` for that rule, and a rule without it keeps 5
  minutes, so the engine rules behave exactly as today.

**Speaking once on entering** (decision 5) is what `evaluateRules` already does: it raises
on entering a colour, then only updates while the colour holds. A worse colour (yellow → red)
is a new entry and speaks. Nothing repeats while a colour holds, so an aerobatic sequence adds at most one
alert per rule and colour per `repeatSeconds` to the 100-entry alert list.

**rbvoice side:** the four rules, plus `answers` entries for the probes in each
`rbvoice-cases.<lang>.json` ("bank angle" / "inclinazione", "speed" / "velocità",
"altitude deviation" / "scostamento di quota"). This goes to the rbvoice session, which
builds it uncommitted and reports back.

## Built 2026-12-17 (steps 4 and 4b)

| What | Where | Checked by |
|---|---|---|
| Rule `hysteresis` and `repeatSeconds` | `main/ems.go` `ruleColorHeld`, `repeatInterval` (built before 2026-12-17) | `TestARuleHysteresisHoldsTheColourNearTheEdge`, `TestARuleRepeatSecondsReplacesTheFiveMinutes` |
| 1 Hz callout probes `attitude_bank`, `speed_kt`, `speed_low_kt`, `altitude_selected_dev_ft`; airborne gate = terrain minimum ground speed; low speed from 300 ft AGL; ALTSEL capture 10 s within 200 ft, reset on a change | `main/callouts.go` `calloutState.compute`, `readCalloutInput`, `calloutsLoop` (started by the EMS) | `main/callouts_test.go` |
| Not in the flight log's EMS table | `emsProbeLogged` in `publishInternal` | `TestTheCalloutProbesAreNotLoggedInTheEMSTable` |
| A callout in alarm does not raise "EMS data lost" when an EMS sender stops | `ruleInAlarm` skips rules that read only callout probes | `TestACalloutInAlarmDoesNotRaiseEMSDataLost` |
| Settings `Callouts_Enabled` (default on), `Callouts_SpeedSource` (`IAS`, `IAS_GPS`, `GPS`; default `IAS`) | `main/gen_gdl90.go`, `main/managementinterface.go`; RB-01 settings addon, Callouts panel | `TestTheCalloutSpeedFollowsTheSource`; `test_settings.py` unchanged green |
| Six rows, types 41–46, both languages, with `Group`; 12 Piper voices (placeholders, provenance recorded) | `alertsMapping.json`, `web/RB-01/sounds/EVENT_TYPE_{BANK,OVERSPEED,LOWSPEED,ALTSEL}_*` | `TestTheCalloutRulesRaiseTheirOwnRows`, the mapping and sound tests |
| Altitude bug: magenta bug on the attitude plate's altitude tape (parked hollow off scale), value row `− 3600 +` above the tape; knob PREV/NEXT ±100 ft, TAP on at present altitude / off; posted to the bridge as `selected_altitude_ft` 300 ms after the last step; read back from the bridge so every display shows the same | `SixPackInstruments.js` (attitude), `attitude.html`, `Attitude.css`, `servicesituation.js` | `test/display/test_selected_altitude.py` 38/38: knob, touch, bridge, six-pack inert, every control pressable at 5 panel sizes and on the 480 glass; `test_keypad.py` no longer lists attitude as inert |

The four rules were added only to the local, git-ignored `web/settings/rbvoice-aircraft-rules.json`
for the bench; CI fetches the file from rbvoice `main`, so the Go tests carry their own copy. On the
round panel the value row covers the right end of the roll scale (owner to judge on the screenshot
`test/display/shots/selected_altitude_480x480.png`). Not shown on the synthetic view's tapes or the
six-pack altimeter.

## Not in this plan

- **500 ft and 1000 ft AGL callouts.** They are crossings in one direction, remembered once
  per approach. A colour band cannot express that: a band under 500 ft would speak on every
  take-off, and climbing out of a band raises nothing. They stay in `spoken-callouts.md`
  until a rule shape for them is agreed.
- **"Approaching selected altitude"** (1000 ft to go). `ALTSEL` covers the deviation after
  capture only. An approach call would need a second probe, published from the moment the
  altitude is set until capture, with a band under 1000 ft. It is left out until the
  owner asks for it.
- **The daemon's speaker:** see [daemon-alert-speaker.md](daemon-alert-speaker.md).
- **Gauge arcs in `aircraft.json`** still draw the speed tape's colours on their own. With the
  rules as the only source of the limits (decision 2), the tape could later read its arcs from
  the rules too. That is not in this plan.

## Verification

- `main/ems_test.go`:
  - **hysteresis:** 45 → 44 stays yellow, 39 closes;
  - **`repeatSeconds`:** missing keeps 5 minutes, unchanged for engine rules;
  - **gates:** withdrawal on the ground closes the alert;
  - **ALTSEL:** silent before capture, speaks once past 200 ft, silent again after a change
    until the next capture;
  - **no EMS table:** the callout probes never reach `logEMS`.
- `main/alerts_test.go`: every alerting rule has its rows, and grouped rows carry a known group.
- Display tests:
  - a grouped row with its flag off plays no sound and shows no balloon;
  - a callout does not cut a terrain voice;
  - an Italian browser plays the `_IT` file;
  - the EMS page ignores the callout probes.
- Replay of the recorded flights (`~/Desktop/win10/`): callouts per flight hour, per rule.
  The target is under 2 nuisance callouts an hour in cross-country flight. The aerobatic
  flights report how much of the alert list is used.
- Flight test with everything on by default; the owner decides afterwards.

## Order and effort

| Step | What | Effort | Code |
|---|---|---|---|
| 1 | Voice script (Piper, rbvoice voices) | S | Python tool |
| 2 | Engine limit voices: 15 new rows and 6 re-voiced, both languages; row test | S | data and one test |
| 3 | Display speaks grouped rows by flag | S | `servicealerts.js`, `Group` in `alerts.go` |
| 4 | Callout probes in `callouts.go`, rule fields in `ems.go`; 4 rules in rbvoice | M | `callouts.go`, `ems.go`, rbvoice rules |
| 4b | Selected altitude bug on the tape, posted to `/bridge/float` | S–M | attitude and sixpack plates |

Steps 1 and 2 alone give spoken engine limits. Step 4's `ALTSEL` stays silent until 4b gives
the pilot a way to set the altitude.

## Open points

- the test aircraft's VNO, VNE and low-speed values, and the bank bands if not 45°/60°.
- The licence of each Piper voice model (`en_GB-alan-medium`, `it_IT-paola-medium`).
- `ALTSEL` bands: 200 ft deviation with 50 ft hysteresis is from `spoken-callouts.md`; confirm
  them in flight.

## The spoken limits and the V-speeds can differ (owner, 2026-12-29)

The arcs and V-speeds of the display are in `aircraft.json`; the spoken overspeed and low speed warnings keep their own limits in `rbvoice-aircraft-rules.json`.
The two may differ, and **nothing compares them**: with a Vne changed on one side only, the voice warns at another speed than the red mark. Left like this by decision
(issue #324). If it is taken up one day, one of the two should be the source of the other.

## Improvement from the 2026-12-12 flights (owner)

Built in #229 (RB-HLR-ALR-350). What is left is in [flight-20261212/README.md](flight-20261212/README.md).
