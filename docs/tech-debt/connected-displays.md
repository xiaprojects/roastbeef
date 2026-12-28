# Connected displays: heartbeat, `GET /display`, names and remote control

**Status: steps 1 to 6 built 2026-12-28, not tried on a unit (§8 open). Owner
decisions of the same day in §10.**

§1 describes the state before.

Every browser display tells the daemon who it is every 10 s. The daemon keeps the list, a new
addon page shows it and can send a key or a page to one display. The display name is set in
Settings, and the Voice page only shows it.

## 1. Today

- `/keypad` carries keys and voice commands from the daemon to every browser. Nothing comes back:
  `handleKeypadWS` reads the socket only to notice that it closed (`waitSocketClosed`).
- A display's name is `displayName` in the browser's localStorage, set by three buttons on the
  Voice page: `primario`, `secondario`, `display`. No page shows it and no control clears it.
- The filter is in `services/servicekeypad.js`. A message with a `target` is dropped only if the
  display has a **different** name. A display with no name obeys every message.
- So the daemon cannot list the displays, two displays can have the same name, and an unnamed
  display cannot be addressed alone.

## 2. Heartbeat (display to daemon)

On the existing `/keypad` socket, one text frame:

```json
{
  "type": "heartbeat",
  "id": "k3f9a1c27b",
  "name": "primario",
  "width": 1280,
  "height": 800,
  "audio": true,
  "audioAlerts": false,
  "page": "#/map",
  "panels": ["left", "top"]
}
```

| Field | From |
|---|---|
| `id` | Random, made once and kept in localStorage as `displayId`. Not shown to the pilot. It separates two displays with the same name, or with none |
| `name` | `displayName`, `""` if not set |
| `width`, `height` | `window.innerWidth` and `innerHeight`: the size the HMI lays out on, not the glass |
| `audio` | `Display_Audio_Enabled`, the flag of `Enable Audio` on the Voice page (the beeper) |
| `audioAlerts` | `Display_Audio_Alerts_Enabled`. Alert sounds have their own flag, so `audio` alone would mislead |
| `page` | `document.location.hash` without its `?...` part |
| `panels` | Open ones among `left`, `right`, `top`, `bottom`. Side panels from `Ui.isActive()`, not localStorage, which is not restored at start. Bars count only if `barsAllowed` |

**When:** within 1 s of the socket opening, every 10 s, and within 1 s of a change of page, name, panel, sound or
size. The extra sends keep "current page" from being up to 10 s old. At most one frame per second.

New file `web/RB-01/services/servicedisplay.js` builds the frame. `servicekeypad.js` owns the
socket and sends it; if the socket is not open the frame is skipped, never queued. One timer only,
also after reconnections.

A browser slows the timers of a hidden tab to about one a minute, so a tablet with the HMI in the
background can leave the list. That is acceptable: nobody is looking at it. Two tabs of one browser
share the id and the name, and count as one display.

## 3. Daemon

New file `main/displays.go`:

- A map from `id` to the last heartbeat, its arrival time on `stratuxClock` (the wall clock jumps
  at the first GPS fix) and the client's IP address. One mutex.
- `handleKeypadWS` reads whole messages instead of discarding bytes. A bad or unknown message is
  ignored and does not close the socket. An older HMI that sends nothing keeps working.
- Limits, because any client on the Wi-Fi can write here: 4 KB per frame, 64 characters for the
  id, 32 for the name, 128 for the page, only the four known panels, 32 displays (the oldest
  leaves first).
- Entries are kept in RAM only. No log line per heartbeat, nothing in the flight log.

### `GET /display`

A dictionary keyed by `id`, with only the displays heard in the **last 60 s**. Older entries are
deleted at the same time. No display: `{}`.

```json
{
  "k3f9a1c27b": {
    "name": "primario", "width": 1280, "height": 800,
    "audio": true, "audioAlerts": false,
    "page": "#/map", "panels": ["left", "top"],
    "address": "192.168.10.21", "ageMs": 3200
  }
}
```

A closed display stays up to 60 s, as asked. `ageMs` lets the page grey it after 25 s (two missed
heartbeats).

## 4. Sending to one display

`PUT /remote/voice` stays the only way in. `KeyEvent` gets one optional field:

```json
{"source": "remote", "targetId": "k3f9a1c27b", "target": "", "key": "2", "status": 0}
```

- With `targetId`, only the display with that `id` acts, whatever the names are. The others do not
  even show it on their Voice page.
- The legacy web page (`web/js/keypad.js`) shares the socket and ignores messages with `targetId`.
- Without it, the filter works as today. rbvoice needs no change.
- **Update order:** a display still running the old JavaScript ignores `targetId` and would act on
  the message. Reload all displays after the update.

## 5. Settings > Display: the name

- A text field `Display Name` at the top of the section, saved with the section's own Save button
  into `displayName`. Trimmed, 32 characters at most. Empty removes the name.
- Hint: "Voice commands reach this display by this name. Known to voice: primario, secondario,
  display." Any other name works on the addon page, but voice reaches it only if it is a wake word
  or a `display_targets` value in the `rbvoice-cases` files.
- The comparison ignores case and outer spaces, now that the name is typed by hand.

**Voice page:** `PRIMARIO`, `SECONDARIO` and `DISPLAY` are removed, with `setName()`. In their place
a read-only line reminds the pilot of the current name: "This display: primario", or "This display
has no name: it obeys every voice command". The line is not a knob stop. `PUSH TO TALK`,
`WAKE WORD` and `Enable Audio` stay. A name already set with the old buttons is kept: the
localStorage key is the same.

**Typing on the kiosk:** the name now needs a keyboard. A tablet has its own; the kiosk needs a USB
keyboard until the suggested names exist (§9), because the three buttons were the way to set it by
touch or knob.

## 6. Addon page `#/addons/displays`

Files `addons/displays.html`, `.css`, `js/displays.js`. `GET /addons` finds them by itself.

Redesigned 2026-12-28 for turbulence (concept A, "Big sides", chosen by the owner): large keys, no
scrolling, no drop-down list. On a 7 inch 1024x600 panel, an assumed size, no key is under 15 mm.

**Displays**, from `GET /display` every 2 s: one key each at the top, three at most; with more, the
third is `MORE` and shows the next two. This display is last and marked. The address appears when a
name is missing or used twice. A display silent for 25 s turns grey, then leaves at 60 s.

**Middle:** the selected display's page, address, size, sound and open panels.

**Actions**, after selecting a display:

| Control | Sends |
|---|---|
| Side keys, each with the name of the page it opens | `source: "remote"` and the first key of `SwipeLeft`, `SwipeRight` in `keypad.json` |
| knob `◄`, `PUSH`, knob `►` | `source: "remote"` and the first key of `KEYPAD_MAPPING_PREV`, `_TAP`, `_NEXT` |
| `SCREENS`, then a screen | `source: "voice"` and the screen word, the message rbvoice sends |
| `UNDO` | the direct key of the page before, or the opposite swipe if it has none |
| `CLOSE` | nothing: opens `#/addons` here |

- The page names come from `navigation.json` and `keypad.json`, for the shape (`width`, `height`) of
  the selected display.
- A page asked for is grey until the display reports it; the next press already counts from it. After
  5 s without it the page says so and shows the real one.
- A second press of a page key, `PUSH` or a screen within 400 ms is a bounced finger: ignored.
- `UNDO` goes back one page only, and is off once somebody else has moved that display.
- The navigation arrows of this display are hidden here: the keys use the edges, and an arrow for this
  display beside a key for another one is easy to confuse.
- Round 480x480 panel: one key goes through the displays, `SCREENS` is a wheel of three. No knob keys
  and no `UNDO`, for lack of room.
- The screens are the words of three or more lower-case letters in `directKey` of `keypad.json`,
  18 today: speed, synthview, airfields, autopilot, timers, radio, ems, checklist, voice, map,
  radar, altimeter, turnslip, attitude, gmeter, resources, heading, variometer. Single letters
  and media keys are left out. A page added to `directKey` appears by itself.
- HSI, six-pack, charts, camera and alerts have no word there, so they cannot be sent, by voice
  either. Adding them is a change to `keypad.json` alone.
- Nothing is sent without a selection. If the selected display leaves the list, the selection is
  dropped and does not move to another one.
- Every control is a knob stop (`KeypadFocus`), like the other addons.

**Two traps**

1. **Loop.** `PUSH` sent to a display that is on this same page would press its own `PUSH`, which
   sends another. So a display showing `#/addons/displays` ignores `source: "remote"` keys, the change of page included.
   Screens still work.
2. **Settings.** The keypad is off on the Settings page (F10), so a display there obeys neither
   keys nor screens. The page says "On Settings: takes no command".

## 7. Steps

Issue first, then one commit per step, `make check` green at each.

| # | Step | Checked by |
|---|---|---|
| 1 | Requirements: new function code `DSP` in the standard, `requirements/RB-HLR-DSP.md` | `scripts/trace.py --check` |
| 2 | `main/displays.go`, socket reader, `GET /display`, `targetId` | `main/displays_test.go`: 59 s listed and 61 s not, bad and oversized frames leave the socket open, limits, same name twice, clock jump, `targetId` passed on. `TestStreamSocketsReleaseOnClose` still passes |
| 3 | `servicedisplay.js`, filter with `targetId` and case | `test/display/test_displays.py`: every field, 10 s period, send on change, one timer after a reconnection, the filter table (there is no test of it today) |
| 4 | Name field in Settings; name buttons off the Voice page, read-only name in their place | `test_settings.py`: save, trim, empty. `test_keypad_voice.py`: the stops become PUSH TO TALK, WAKE WORD, Enable Audio; name shown, and the no-name text |
| 5 | Addon page | `test_displays_addon.py`: list, grey, selection, each message sent, both traps, 480x480 round to 1920x1080 |
| 6 | Docs: `docs/http-api.md`, `AGENTS.md`, the `voice` rows of `keypad-page-navigation.md`, this file; tell rb-manuals that the name moved to Settings | review |
| 7 | Bench: kiosk and one tablet | §8 |

Test support: `rbserver.py` must keep the frames received on `/keypad` and serve `/display`. The
simulator has no daemon, so its loopback socket must accept the frame and the addon page must show
an empty list.

Steps 2 and 4 touch `main/managementinterface.go` and the settings addon, which hold the
uncommitted `$RBDSP` work: commit that first.

## 8. Bench acceptance

1. Kiosk and tablet both listed within 2 s of opening, with the right page and size.
2. Page changed on the tablet: seen in the list within about 3 s.
3. Tablet Wi-Fi off: grey after 25 s, gone after 60 s, back by itself.
4. `◄ PUSH ►` and `SHOW` act on the selected display only, also with two equal names and with none.
5. "Primary, show map" by voice still works as before.
6. Name set in Settings, shown on the Voice page, kept after a reboot.

## 9. Not in this plan

- **Suggested names in Settings (future, owner 2026-12-28).** Predefined names to pick from,
  translated, taken from the rbvoice JSON (`wake_words` and `display_targets` of
  `rbvoice-cases.<lang>.json`), beside the free text. To decide first: where the names are kept and
  who reads them. Today they are in five language files, in the rbvoice repo and copied to
  `web/settings/`; `wake_words` also holds words that are not displays (`computer`, `avionics`),
  and nothing tells the display which language rbvoice is using.
- **The name is lost at an update:** `update_script.sh` deletes the kiosk's Chromium profile, and
  the name and `id` with it. Keeping it needs a copy in the daemon.
- **Generic wake words:** "computer, show map" sends `target: "computer"`, which every named
  display ignores. Once the daemon knows the names it could treat an unknown target as "all".
- **USB keyboard on the daemon** (`Keypad_Enabled`): different key names and a possible double
  press with the kiosk's own Chromium.
- No password: whoever is on the Wi-Fi can already send `PUT /remote/voice` today. The page makes
  it easier to change another display in flight.

## 10. Owner decisions (2026-12-28)

1. Two sound fields, beeper (`audio`) and alert sounds (`audioAlerts`).
2. The name is any text, also one that voice does not know.
3. The name is set only in Settings. The Voice page shows it read-only.
4. Suggested translated names come later (§9).

Default used, not discussed: the page is `#/addons/displays`, titled "Displays".
