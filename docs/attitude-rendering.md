# Attitude plate rendering: vector marks and compositor layers

2026-12-10. `plates/attitude.html` + `css/Attitude.css`, used by the attitude plate, the
six-pack ball, the autopilot ball and the synthetic view overlay.

## What changed

- `AttitudeRoll.png` (roll scale) and `AttitudeCenter.png` (roll pointer + aircraft
  symbol) are now inline SVG in the plate, on the same 480 box and drawn the same way
  (square, centred, at the box's shorter side). `AttitudePitch.png` was already unused
  since the CSS ladder of 2026-12-09. All three PNGs are deleted.
- The horizon, roll scale, pitch ladder and flight path marker frame have
  `will-change: transform`, so each is its own compositor layer.
- Pitch moves those boxes with `translateY(pitch %)` in the same transform as the roll,
  not with `top`. The box is the plate's height, so it is the same 1 % per degree, and
  no layout is needed. (The old `transformOrigin:` in the style attribute was not a CSS
  property and did nothing. `Attitude.pitchOrigin` in `SixPackInstruments.js` is now
  bound nowhere and can go.)

## Measured (headless Chromium on the x86 dev box, software raster and compositing)

20 Hz situation updates, roll ±35°, pitch ±8°, 8 s. Per update:

| 1024x600 | raster | paint | layout | Chromium CPU, all processes |
|---|---|---|---|---|
| PNG (before) | 39.7 ms | 5.2–6.0 ms | 0.55 ms | 140–152 % |
| SVG, no layers | 34.1 ms | 7.1 ms | 0.72 ms | 148 % |
| PNG + layers + translateY | 1.2 ms | 4.0 ms | none | 124 % |
| SVG + layers + translateY (now) | 1.5–1.9 ms | 5.7–6.0 ms | none | 116–130 % |

At 480x480: raster 25 ms → 0.8 ms, total CPU 77 % → 80 %.

What this shows:

- **Vector against bitmap makes no difference to the cost.** Both are about 35–40 ms of
  raster per update without layers. The cost came from each update invalidating the
  plate, which then had to be repainted and rasterised again.
- **The layers are the gain.** Raster drops by about 97 %. In headless the compositor
  runs in software (SwiftShader), so most of that time moves into the GPU process's
  draw (DrawAndSwap 6 → 26 ms at 1024x600), and the total falls only 10–20 % (two runs; run-to-run spread is about ±7 %). At 480 it
  does not fall. On the Pi 5 the compositor draws on the V3D GPU, where moving a layer
  is cheap, so the CPU saving should be larger. **Not measured on the Pi yet**: the
  bench unit was not reachable. Read GPU load and Chromium CPU there before claiming
  a number.
- Memory: each layer is a texture of its box, overflow included. The horizon box is
  140 % × 180 % of the plate, about 6 MB at 1024x600.

## Readability

- The PNGs are 480 px, stretched by `background-size: contain`: 1.25× at 1024x600 and
  2.25× at 1920x1080, so their edges were soft. The SVG is sharp at every size.
- Contrast (WCAG luminance ratio):

| | old sky `deepskyblue` | old ground `chocolate` | new sky `#1c64c8` | new ground `#7c4f26` |
|---|---|---|---|---|
| white marks, ladder | 2.1 | 3.6 | 5.7 | 7.0 |
| old orange symbol `#ff4a24` | 1.6 | **1.1** | | |
| new yellow symbol `#ffd200` | | | 3.9 | 4.8 |

  The old aircraft symbol was nearly invisible against the ground except by hue. The
  yellow symbol also has a black outline, as do the white marks (dark keyline), so they
  hold over the 3D scene as well.
- **Correction (2026-12-12).** The darker sky and ground above raised the marks' contrast
  but cut the one that matters most, sky against ground, to 1.2:1: only the hue tells
  them apart, and hue is what a dim backlight loses first. The RB-02 colours, flight
  tested, give 3.3:1. The default is now those colours ("RB Classic"), and each display
  picks its own (next section).
- Following the usual digital attitude display conventions: yellow own-aircraft wing
  bars and a centre square, a white roll pointer tip to tip with the zero index, a white
  slip/skid bar under it, short ticks at 10/20, long at 30/60, triangles at 45, a drawn
  arc, and a white horizon line. Colours are `--attitude-sky`, `--attitude-ground` and
  `--attitude-symbol` on `.attitude`.

## Colour templates (per display, browser storage)

Settings > Display picks the sky, ground and aircraft symbol colours of this display, from a
template or by hand. Stored as `Display_Attitude_Colors` in the browser's localStorage
(`{"template": "classic"}`, or `"custom"` with the three colours), not in stratux.conf.
`ATTITUDE_COLOR_TEMPLATES` and `attitudeColorsApply` are in `js/global.js`: a `<style>`
with `:root .attitude { --attitude-sky ... }`, so the attitude plate, the six-pack and
autopilot balls repaint on Save. A stored template name takes the table's colours, so a
retuned template reaches every display; anything unreadable falls back to RB Classic.

| Template | sky | ground | symbol | sky/ground | white on sky / ground | symbol on sky / ground |
|---|---|---|---|---|---|---|
| RB Classic (default, = RB-02 firmware) | `#20a8e0` | `#803000` | `#ff0000` | 3.3 | 2.7 / 9.0 | 1.5 / 2.2 |
| High Contrast | `#28b4f0` | `#5a2400` | `#ffff00` | 5.3 | 2.4 / 12.4 | 2.2 / 11.6 |
| PFD Dark | `#1c64c8` | `#7c4f26` | `#ffd200` | 1.2 | 5.7 / 7.0 | 3.9 / 4.8 |
| (RB-01 2025, not a template) | `#00bfff` | `#d2691e` | `#ff4a24` | 1.7 | 2.1 / 3.6 | 1.6 / 1.1 |

Every mark and the symbol carry a black keyline, so their own contrast against the
background matters less than the horizon's. Panels (owner's notes, not measured):

| Panel | Owner's note | Template |
|---|---|---|
| RB-02 Waveshare 1.75" AMOLED | any colour | PFD Dark (night, true black) or RB Classic |
| RB-02 Waveshare 2.1" | high-contrast colours | RB Classic |
| RB-02 Waveshare 2.8" | poor luminosity, RB Classic found by trial | RB Classic, High Contrast to try |
| RB-01 Waveshare 8DP2 | poor backlight, high contrast | High Contrast |
| RB-01 Wisecoco 2.8" | high-contrast colours | RB Classic |

The RB-02 firmware (`rb-esp*/main/RB/RB02_AAttitude.c`) has its colours compiled in and
is not affected by this setting.

## Open: sky pointer or ground pointer (owner decision)

The roll scale still turns with the horizon and the pointer is fixed, as on an
analogue attitude indicator ("ground pointer"). Most digital displays default to the
other way round ("sky pointer"): the scale is fixed and the pointer turns with the
horizon, with the slip/skid bar riding under it. Some offer both as a setting. The
change would be small: move the `rotate()` from `.attitude-roll` to the pointer and the
slip/skid bar. Not done without a decision.
