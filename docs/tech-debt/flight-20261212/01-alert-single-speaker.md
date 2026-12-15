# 1. One speaker per alert

**Raised by the owner, 2026-12-12. Built 2026-12-12, uncommitted, not on the bench.**

## What happened
In flight, rbvoice spoke an alert while Chromium played that alert's row sound at the same
time. The voice and the chime overlapped.

## Improvement
In `web/RB-01/services/servicealerts.js` `raiseAlert`: when the alert's `Tts` is filled
(rbvoice will speak it, `Alerts_Tts` on), the display plays **no** sound in JavaScript. The
bell and the balloon stay. When `Tts` is empty, the display plays its sound as today.

Today `pushAlert(alertType, alertTitle, newUrl)` receives no `Tts`, so the alert's `Tts` has to
be passed to `raiseAlert`.

## Built
- `pushAlert(alertType, alertTitle, newUrl, tts)` and `raiseAlert(row, alertTitle, sticky, tts)`
  take the alert's `Tts`, from the `/alerts` socket and from the `/alerts/ws` list for a replay.
  `alertSoundWanted(tts)` decides the sound.
- New browser flag `Display_Audio_Alerts_WithTts_Enabled`, **off by default** (owner): Settings ›
  Audio "Alert Sounds with Voice", Switchboard display toggle `AUDIO_STATUS_ALARMS_TTS`.

| `Display_Audio_Alerts_Enabled` | `Tts` | `..._WithTts_Enabled` | Sound on this display |
|---|---|---|---|
| off | any | any | none |
| on | empty or absent | any | plays |
| on | filled | off (default) | none: rbvoice speaks it |
| on | filled | on | plays as well |

The AVIONICS MALFUNCTION balloon is raised by the display itself, has no `Tts` and keeps its
sound. Requirement RB-HLR-ALR-350, test `check_alert_tts_sound` in
`test/display/test_alerts.py`.

## Related, seen the same day
- An OAT glitch (MAX31856, `OAT probe failure`, 8 times in L1, 1 in L2, 2 in L3, each 3–20 s)
  is spoken as "Pericolo, dati motore persi" ("danger, engine data lost"). An OAT probe is not
  engine data, and a glitch of a few seconds is not a danger. The text and the level need
  choosing.
- rbvoice's queue spoke 13 alerts in a row for L1's EGT and OAT probe failures.

See [voice-alerts.md](../voice-alerts.md) and [daemon-alert-speaker.md](../daemon-alert-speaker.md).
