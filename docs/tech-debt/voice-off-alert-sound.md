# Technical Debt: an Alert Nobody Speaks When the Voice Is Off

**Status: built 2026-12-24 on the display and in rbvoice, with automated tests. Not tried on a unit.
Safety. One gap stays open: [an rbvoice that crashes](#still-open).** From RBP-001 in `rb-platform`
(`requirements/RBP-001-modular-voice.md`). Requirement: RB-HLR-ALR-350, reworded.

## The debt

The display played no sound for an alert with a `Tts`, because rbvoice speaks it
([01-alert-single-speaker](flight-20261212/README.md)). The daemon fills `Tts` whenever `Alerts_Tts`
is on, the default, and does not know whether anybody speaks. The pilot then had only the balloon and
the bell in these cases:

| # | Case | Now |
|---|---|---|
| 1 | rbvoice's speech is off (`TTS=off` in `rbvoice.conf`), or failed | the sound plays |
| 2 | rbvoice is not installed, or has not started yet | the sound plays |
| 3 | rbvoice speaks, but its alerts are switched off (`ALERTS=off` in `rbvoice.sh`, or `alert_speech` missing or not enabled in the case file) | rbvoice publishes `voice_tts` 0, the sound plays |
| 4 | rbvoice works and **has no sentence for the alert** | every alert has a sentence, in the five languages |
| 5 | rbvoice crashed or hangs | **open** |
| 6 | the first sentence that fails | **open** |

Case 4 happened with everything working. rbvoice does not read the daemon's default text, which is
English: it says its own sentence for the type or the engine rule, or nothing. 25 types had
none, among them the attitude, airspeed, heading, barometer and traffic failures.

## What was built

**Display** (`web/RB-01/services/servicealerts.js`)

- `alertSoundWanted()` keeps an alert with a `Tts` silent only while `voiceSpeaksAlerts` is true, from the
  bridge keys of rbvoice (`docs/voice-control.md` there):

  | `voice_tts` | `voice_wakeword` | Means | Alert with a `Tts` |
  |---|---|---|---|
  | 1 | any | rbvoice speaks the alerts | silent |
  | 0 | any | it does not, by choice or by a fault | sound |
  | missing | present | an rbvoice from before `voice_tts`: it speaks | silent |
  | missing | missing | no rbvoice | sound |

- The map is read with a GET each time the alerts socket opens, because the bridge socket says nothing
  on connect and a restarted daemon has lost the map. Then it follows `BridgeUpdated`. Until the GET
  answers, or if it fails, the sound plays.
- "Alert Sounds" off, "Alert Sounds with Voice" on and `DaemonPlays` work as before.

**rbvoice** (branch `rbp-001-voice-switches`)

- 25 sentences in each `rbvoice-cases.<lang>.json`, and the current `alertsMapping.json` as test fixture.
- `test_every_alert_has_a_sentence` fails when a row of the mapping has none. The exceptions are
  written there: the two generic engine rows, spoken from the rule in the `Title`, and the radar altimeter
  heights, which their sender posts with an empty `Tts` so that the display plays them.

**Mapping** (`web/settings/alertsMapping.json`): the en-US text of `EVENT_TYPE_SYSTEM_DANGER_SETTINGS`
was its own name. It is now "Error on the storage or settings".

Tests: `check_alert_tts_sound` in `test/display/test_alerts.py`; `tests/test_alerts.py` and
`tests/test_functions.py` in rbvoice.

## On a unit

**`make install` of rbvoice does not replace the case files that are already in `/boot/firmware/rb`.** Until
`rbvoice-cases.<lang>.json` is copied there, case 4 is still open on that unit. When a row is added to
the mapping, add its sentences to rbvoice in the same release.

## Still open

- **A crashed rbvoice (5).** `voice_tts` is the last known state and stays 1. It needs a heartbeat. It
  must be a counter that changes: the bridge sends nothing when a value is repeated
  (`main/bridge.go` `setFloats()`). Not built, by the owner's choice of 2026-12-24.
- **The first failed sentence (6).** The key turns 0 only after the failure, up to 30 s for a Piper that
  hangs. That one alert is not heard.
- **A spoken alert can come late or not at all:** rbvoice waits for a quiet moment and drops an alert
  after 30 s, or when more than 5 wait. The display does not know.
- **An engine alert whose rule is not in rbvoice's rules file** has no sentence. Both read the same file on
  a unit, but rbvoice reads it only at its start: restart it after a change.
- Hear it on a unit: voice on, `TTS=off`, rbvoice stopped before the RB-01 starts.
