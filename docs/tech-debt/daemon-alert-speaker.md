# Technical Debt: the Daemon's Alert Speaker

**Status: recorded 2026-12-09, left as it is by owner decision** ([voice-alerts.md](voice-alerts.md),
decision 7).

## What it does today

When `Audio_Enabled` is on in `stratux.conf` (off by default), `pushEvent()` in
`main/alerts.go` plays every new alert on the Pi's own audio output:

```go
item := EventLanguages[ALERT_DEFAULT_LANGUAGE][event.Type]   // always "en-US"
cmd := exec.Command("/usr/bin/aplay", soundFile(item.Sound)) // <Audio_SoundsDir>/<Sound>.wav
go startAndWaitCmd(cmd)
```

Each display also plays the alert itself, as an `.mp3` from the row in the browser's language
(`servicealerts.js` `raiseAlert`).

## The debt

1. **Always English.** `ALERT_DEFAULT_LANGUAGE` is the constant `"en-US"`. An Italian cockpit
   with `Audio_Enabled` on hears the English voice from the Pi and the Italian one from the
   display, at the same time. Nothing in `stratux.conf` chooses the daemon's language.
2. **The display flags do not reach it.** The Switchboard flags (`AUDIO_STATUS_*`,
   `Display_Audio_Alerts_Enabled`) belong to one browser. The daemon ignores them, so a
   callout silenced on the panel still speaks from the Pi.
3. **No queue.** Each alert starts its own `aplay`. Two alerts in the same second play over
   each other (the code's own `TODO: Queue sounds in case of multiple events`).
4. **No priority.** A callout can play over a terrain warning on the Pi's output. The display
   avoids this (voice-alerts.md step 3), but the daemon does not.
5. **WAV only, player fixed.** The daemon needs a `.wav` next to every `.mp3`, and the player
   is a hard-coded `/usr/bin/aplay` (`TODO: Migrate from Wav to Mp3`, `TODO: Let's customisable
   the player command line`).

## Why it is left

`Audio_Enabled` is off by default, and on RB-01 the kiosk display is always connected and
speaks. The debt only bites on an installation that turns the daemon's speaker on, mainly one
with no display, or with Bluetooth audio wired to the Pi.

## A fix, when it is wanted

- A `stratux.conf` setting for the daemon's alert language, defaulting to `en-US` (today's
  behaviour). `pushEvent` picks the row from it and falls back to `en-US`.
- One playback queue with the display's rule: an alert with no `Group` cuts a grouped one, and
  a grouped one never cuts an alert with no `Group`.
- A `stratux.conf` switch per callout group for the daemon, matching the display flags. Or,
  simpler, the daemon never plays grouped rows, which `spoken-callouts.md` proposed.
- Tests in `main/alerts_test.go` for the language choice and the queue order.
