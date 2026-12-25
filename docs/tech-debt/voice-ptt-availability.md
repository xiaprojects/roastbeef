# Technical Debt: Push to Talk Offered When Nobody Listens

**Status: the Voice page and the top bar are built 2026-12-24, with automated tests, not tried on a
unit.** Requirement: RBP-001-30 in `rb-platform` (`requirements/RBP-001-modular-voice.md`): "With voice
recognition off, RB-01 shall not offer push-to-talk as if it worked." Related:
[voice-off-alert-sound.md](voice-off-alert-sound.md).

## The debt

The Voice page (`web/RB-01/plates/voice.html`, `plates/js/voice.js`) offered PUSH TO TALK and WAKE WORD
also with rbvoice's recognition off (`VR=off` in `rbvoice.conf`), with a Vosk that could not start, and
with no rbvoice at all. In the last case one press left the button on LISTENING.

## What was built

The owner's decision of 2026-12-24: **the button turns red**, it is not hidden.

| `voice_recognition` | `voice_wakeword` | Means | PUSH TO TALK | WAKE WORD |
|---|---|---|---|---|
| 1 | any | recognition runs | blue, green while LISTENING | as before |
| 0 | any | recognition is off or failed | **red, a press does nothing** | OFF, a press does nothing |
| missing | present | an rbvoice from before the key, recognition on | as for 1 | as before |
| missing | missing | no rbvoice | as for 0 | as for 0 |

- `voiceAvailable` in `voice.js` holds this. It is undefined until the bridge answers, and false if it does not.
- The knob still stops on both buttons, so the order never changes.
- `test/display/test_keypad_voice.py` checks the four rows, a change with the page open, and the walk of
  the knob. It was red before: it expected four buttons, from before the page had these two.

The top bar's VOICE slot (`barVoice()` in `plates/js/bottom.js`) reads **`INOP`** with
`voice_recognition` 0, over every other state; it read `MNUAL`, "press to talk". With no rbvoice at all it
stays `---`. `test/display/test_bars.py` (T13) checks it.

The keys are the last known state: with a crashed rbvoice the button stays blue and the bar keeps its last state.

## Still open

- The list of phrases on the page still teaches commands that nobody hears.
- A requirement in `requirements/`, with RBP-001-30 in its **Source** field.
