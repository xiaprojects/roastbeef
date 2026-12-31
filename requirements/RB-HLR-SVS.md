# Software High-Level Requirements — Synthetic view (`SVS`)

Function: what the 3D synthetic view does when it cannot draw the terrain. The view itself, and the quality of the terrain data, have no
requirements yet (FHA-SVS-1, second baseline).

Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Written 2026-12-31 for what was built on 2026-12-30. Tested in a browser on a PC, not on a unit.

### RB-HLR-SVS-010 — The view says why there is no terrain

**While the synthetic view has no terrain to draw, it shall show the reason: no WebGL, terrain not loaded, or no terrain data at the position.**

- **Parent:** RB-SYS-SYS-020
- **Source:** `web/RB-01/plates/js/synthview.js` `synthviewFault`; FHA-SVS-2
- **Verification:** test
- **Derived:** no

An empty or old picture could be taken for flat ground.


### RB-HLR-SVS-020 — The speed and the altitude do not need the terrain

**The synthetic view shall go on updating the speed and the altitude readouts while it cannot draw in 3D.**

- **Parent:** RB-SYS-SYS-030
- **Source:** `web/RB-01/plates/js/synthview.js` `synthviewFault`; FHA-SVS-2
- **Verification:** test
- **Derived:** no

Before 2026-12-30 a browser without WebGL stopped the whole page.


### RB-HLR-SVS-030 — The view comes back by itself

**When a terrain file that failed, the terrain data at the position or a lost drawing context is available again, the synthetic view shall draw again without the page being left, asking for a file that failed not more than once every 30 s.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/synthview.js` `synthviewFault`; FHA-SVS-2
- **Verification:** test
- **Derived:** yes

Derived. After a start without WebGL the page has to be left and opened again; a context lost later comes back by itself.
