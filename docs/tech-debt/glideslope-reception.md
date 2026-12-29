# Glideslope reception: built, no real glideslope decoded yet

**Status, re-checked 2026-12-29: the debt recorded here is largely paid.** `rb-vor` decodes the
glideslope (RB-VOR-IF v2.4) and the VOR plate shows it (since #178, 2026-11-19). What is missing
is a real signal.

| Piece | State | Where |
|---|---|---|
| Localizer reception and plate | Built | `../rb-vor/docs/loc-sweep.md`; `web/RB-01/addons/vor.html`, `addons/js/vor.js` (#168) |
| Glideslope reception | Built, on in the shipped `rb-vor.json`. Checked on synthetic signals only | `../rb-vor/docs/gs-plan.md`, `RB-VOR-IF-v2.4.md`, CHANGELOG |
| Glideslope on the plate | Built: GS status words, diamonds only at `gsstatus` 4 and 5, LOC / GS switch when one dongle serves both, "GS SUPPLEMENTAL / NOT APPROACH GUIDANCE" | `addons/vor.html`, `addons/js/vor.js` `gsUsable()`; `test/display/test_vor_gs.py` |
| Vertical marks on the HSI and autopilot pages | GPS guidance, not reception: annunciated `VNAV`, and the diamond shows only with an active, valid VNAV path | `plates/js/hsi.js` `hsiShowNav()`, [hsi-autopilot-ux.md](hsi-autopilot-ux.md) |

## Still open

1. **A real glideslope** (G8 of the plan). The sense, the scale and the channel pairing are checked
   only against our own generator (O31 to O33 in `../rb-vor/docs/open-items.md`).
2. **Liveness.** If `rb-vor` is killed, its last `gsstatus` and `gsdev` stay on the bridge (O37 there),
   and a frozen glideslope looks like valid guidance. It needs the keep-alive that
   [radio-active-status.md](radio-active-status.md) asks for.
3. **False glide paths** cannot be detected in the receiver (O40): the notice on the plate is the
   only protection.

## Done when
- At least one real glideslope is decoded, with the right sense and scale.
- A dead receiver is shown as dead on the plate within a timeout.
