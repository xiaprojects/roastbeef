# Day/night mode of the RB-01 display

Status (2026-12-24): **no night mode is built.** The two misleading flags of the daemon,
`DarkMode` and `NightMode`, are removed (#247). Recommendation for RB-01: keep today's dark
look as Day, add a Night dimming overlay, do not build a light theme. Points for the owner
are in [Open decisions](#open-decisions).

Related: [display-backlight.md](display-backlight.md) (the hardware half),
[attitude-rendering.md](../attitude-rendering.md) (attitude colours and layers).

## What exists

| Item | Kept in | What it really does |
|---|---|---|
| `css/dark-mode.css` | `web/RB-01/index.html`, `simulator.html` | Linked permanently. RB-01 has no light counterpart and no switch |
| Theme switch of the old web UI (`/`) | that browser's `localStorage`, `DarkMode` | Swaps `web/css/dark-mode.css` in and out; dark until switched. RB-01 does not read it |
| Attitude colours | browser `localStorage`, `Display_Attitude_Colors` | The only colour choice on RB-01, attitude only |
| `on.sh`, `off.sh` | image | Switch the HDMI output on or off; no dimming |

Colours are literals: about 780 in some 60 files under `web/RB-01` (`css`, `addons`,
`plates`; pattern count, bundled `ol*.css` included). CSS variables exist only for the
attitude, HSI foreground, heading, bars, alert balloon and flight path marker. On top of
these there are PNG dials (`RoundAltimeter.png`, `RoundGyro.png`, `TurnSlip.png`...), SVG
images, and colours drawn by JavaScript in canvas, SVG and WebGL.

## Measurements

Headless Chromium, 1024x600, default test fixture. Mean WCAG relative luminance of the
rendered pixels; a full white screen is 100 %. This is what the page asks of the panel, not
measured panel brightness.

| Page | Now | 70 % black overlay | `invert(1) hue-rotate(180deg)` |
|---|---|---|---|
| radar | 0.7 % | 0.1 % | 98.8 % |
| hsi | 2.5 % | 0.2 % | 95.6 % |
| heading | 4.5 % | 0.3 % | 91.1 % |
| altimeter | 8.2 % | 0.6 % | 84.4 % |
| home | 8.6 % | 0.6 % | 84.3 % |
| speed | 9.9 % | 0.7 % | 89.3 % |
| sixpack | 10.5 % | 0.8 % | 79.2 % |
| ems | 11.5 % | 0.9 % | 81.0 % |
| attitude | 22.0 % | 1.8 % | 41.3 % |
| **map** | **65.3 %** | 4.9 % | 5.9 % |
| **synthview** | **about 53 %** | not measured | not measured |

- The synthview figure comes from existing test screenshots: a new capture timed out on
  software WebGL. Older map screenshots range from 39 % to 67 %.
- The instrument pages are already dark. The night glare is the map and the synthetic view.

Contrast ratio of the colours in use (WCAG; 4.5 is the usual minimum for text):

| Colour | On black | On white |
|---|---|---|
| `#00ff00` green | 15.3 | 1.4 |
| `#ffff00` yellow | 19.6 | 1.1 |
| `#ffbf00` amber | 12.7 | 1.7 |
| `#00e5ff` cyan | 13.7 | 1.5 |
| `#ff00ff` magenta | 6.7 | 3.1 |
| `#ff0000` red | 5.3 | 4.0 |
| `#acacac` label grey | 9.3 | 2.3 |

## Options

| Option | Gain | Cost | Verdict |
|---|---|---|---|
| A. Light day theme | A brighter screen may mask reflections; white against black has the same contrast either way round | Every literal, dial image and canvas colour; a second warning palette; every page tested in two themes at every panel size | **No** |
| A2. CSS `invert()` | Same, for one line | Changes meanings: on the six-pack the red limit turns pink and the yellow arc nearly black. Also inverts the map | **No** |
| B. Night overlay | About 7 % of the light on every page measured, hues kept | One element, one flag, one Switchboard toggle, tests | **First** |
| C. Backlight | Also lowers the LCD's black glow, which B cannot | One method per panel, some panels have none | **Second** |
| D. Red-only night mode | Preserves dark adaptation best | Red, amber and green become the same | **No** |

For sunlight, use full backlight, the High Contrast attitude template, and a lighter label
grey than `#acacac` before considering a theme.

## Where the state belongs

**Not in `stratux.conf`.** Day or night is a state of one screen, not of the aircraft:

- One daemon serves several displays: the panel, a second panel, tablets and phones. Each has
  its own brightness and place in the cockpit. A global flag would dim them all.
- The daemon has no use for it, and `/setSettings` would write the boot partition at every
  press.
- A saved Night would come back at the next start, in daylight.

| State | Owner | Storage | Lifetime |
|---|---|---|---|
| Day or Night now | the display | `sessionStorage`, `Display_Night` | survives a page reload, gone when the browser restarts: **starts in Day** |
| Overlay strength | the display | `localStorage`, `Display_Night_Dim` | kept like the attitude colours |
| Backlight percent | the panel hardware | `/boot/firmware/rb/backlight.json` | kept by `backlight.sh` |

`sessionStorage` differs on purpose from the audio flags, which use `localStorage`. It was
checked to survive a reload in Chromium. That it is empty after a power cycle of the kiosk
(`--disable-restore-session-state`) still has to be checked on the unit.

**The two old fields (#247).** Do not bring either back.

- `DarkMode` was a `stratux.conf` setting read only by the old web UI, so one browser changed
  the theme of all of them. It is now kept by each browser. An old `stratux.conf` or settings
  backup that still has the key loads normally and the key is ignored.
- `NightMode` was a `/getStatus` field meant to keep the Pi's green ACT LED off. Nothing ever
  set it. Flight logs written before #247 have it as a column of `status`, always 0, so
  `test/display/flightlog.py` keeps the name.

## Design of step 1: the overlay

### Element

In `index.html`, just before `#alertsModal`, and the same in `simulator.html`:

```html
<div id="nightDim"></div>
<div id="alertsModal"></div>
```

```css
#nightDim {
  display: none;
  position: fixed;
  inset: 0;
  z-index: 9999999;      /* .fabNavigation; the alert balloon is 10000000 */
  background: #000000;
  pointer-events: none;
}
```

Checked with a prototype in headless Chromium on the six-pack:

| Point | Without | With 70 % overlay |
|---|---|---|
| Navigation FAB, forced white | `255,255,255` | `76,76,76` |
| Alert balloon, danger | `196,0,0` | `196,0,0` |
| Press on a FAB | reaches it | reaches it |

So the overlay covers the FABs (same z-index, later in the document) and alerts stay at full
brightness. The ALERTS lamp in the top bar is dimmed with the rest.

Do not use `filter: brightness()` on `body` or `html`: on `body` it changes the containing
block of `position: fixed` children, it includes the alert balloon, and it re-renders the
whole page through a filter at every frame.

### Strength

An overlay of opacity `a` leaves about `(1 - a)^2.2` of the light:

| Opacity | Light left |
|---|---|
| 0.5 | 22 % |
| 0.7 (proposed default) | 7 % |
| 0.8 (proposed limit) | 3 % |

Clamp when reading, not only in the editor: an unreadable or out-of-range value becomes the
default. All colours scale together, so rendered contrast falls only slowly; on an LCD the
black glow does not fall, so real contrast falls faster. The limit needs a real panel.

### Code

- **`js/global.js`**, next to `attitudeColorsApply`: `nightLoad()`, `nightStore(on)`,
  `nightApply()`. This file loads in `<head>`, before the element exists, so the first
  `nightApply()` must wait for `DOMContentLoaded`. The file is CRLF.
- **`plates/js/switchboard.js`**: a toggle `DISPLAY_NIGHT` in
  `SWITCHBOARD_DISPLAY_TOGGLES`. Today `switchBoardHelperToggle` and `displayFlagIsOn` only
  know `localStorage`: give the entry optional `get` and `set` functions instead of another
  special case. The file is CRLF.
- **`addons/js/settings.js`**: the Switchboard editor lists its toggles from `audioFlags`
  only. Without a change there `DISPLAY_NIGHT` can be stored but not picked,
  and its label is missing. Build the list from audio and display toggles together. The
  type's hint, "one of this display's Audio switches", also changes.
- **`addons/settings.html`**, Display section: the strength, with a live preview.
- **Daemon**: nothing. A type 5 switch is run by the browser. The key is stored in
  `Switches` in `stratux.conf`, but that is the key's place on the board, not its state.

### Knob

Each Switchboard tile is already a stop and TAP runs it, so the toggle works from the knob
without more code.

## Step 2: the map and the synthetic view

After dimming, the map (4.9 %) is still about 8 times brighter than Home. If that is too much
in flight:

- **Map**: darken only the raster base layers, so that traffic, route and terrain colours
  keep their brightness. Raster layers come from OSM and from the unit's own tilesets
  (`plates/js/map.js`); each needs its own `className` to get a separate canvas that CSS can
  filter. Measure the frame cost on the Pi. A dark tileset is cleaner but must be produced
  for every chart.
- **Synthetic view**: a night set of `skyColor`, `sun`, `haze` and ambient light in
  `synthview.json`. Terrain warning colours must not change.

## Step 3: backlight

When `backlight.sh` exists, Night can also lower the backlight through a daemon endpoint
(`POST /setBacklight`, not built). Rules:

- Only the display wired to the unit may call it. A phone switching to Night must not dim
  the panel. RB-01 pages do not know today whether they run on the panel: `localhost` in the
  address is a candidate test.
- Night restores the Day percent when it ends, and a restart starts from the Day percent.
- Overlay and backlight multiply: with both, use a weaker overlay.

## Step 4: automatic switching

Only after the manual key has been flown. Sun elevation from GPS position and UTC time needs
a valid fix and must fall back to manual. It should change once, at civil twilight, and never
override a choice the pilot made during that flight. A light sensor is better where a panel
offers one, with slow hysteresis against shadows.

## Risks

| Risk | Mitigation |
|---|---|
| Night left on in daylight, screen unreadable | Starts in Day; strength limit; the tile shows its state |
| A warning is missed because it is dim | Alert balloon above the overlay; sounds unaffected |
| A future dialog or alert with a higher or lower z-index | Pixel test below; keep the layer order in a comment |
| Extra GPU load on the Pi 5, synthetic view worst | Measure before release; not measured yet |
| Limit colours harder to tell apart when dim | Check EMS and speed arcs on a real panel in the dark |

## Certification

FHA-SYS-3 (unreadable display, Minor) names "human-factors review of alerts and night mode"
as its mitigation. There is no night mode to review yet, so that half stays open until step 1
is built and looked at in a dark cockpit.

## Tests

`test/display/test_night.py` (local only, like every display test):

1. Fresh browser: Day, no overlay.
2. The Switchboard toggle turns Night on and off, by touch and by the knob, and the tile
   shows the state.
3. A page reload keeps Night; a new browser session starts in Day.
4. Page pixels and FABs are darker by the expected ratio; the alert balloon is unchanged.
5. A press on a FAB and on a tile still lands.
6. `Display_Night_Dim` missing, not a number, or `1`: default or limit, never a black screen.
7. The editor offers `DISPLAY_NIGHT` and keeps its label.
8. 480x480 (round) and 1024x600.

On the unit: GPU load and Chromium CPU with and without the overlay on the synthetic view and
map; state after a power cycle; readability of every limit colour in a dark cockpit and, at
the strongest dimming, in daylight.

## Open decisions

1. Default and limit of the overlay: 0.7 and 0.8 proposed, to be set on a real panel.
2. Alert balloon at full brightness (proposed), or slightly dimmed to spare night vision.
3. Night as a Switchboard key only, or also a key in the bottom bar.
