# The original Stratux interface draws traffic without a direction as flying north

Status (2026-12-30): **not corrected**, to discuss with the teams, as the
[fault of the map with lost traffic](stratux-interface-map-traffic-age.md). Found while working on
#404, which corrected the daemon and the RB-01 pages. Read in the code, not observed.

## Today

A target can come without a direction. The daemon says so since #404 with `Track_valid` false in each
message of `/traffic` and `/radar`; `Track` is then 0. The pages of the original interface
(`web/plates/`) do not read the new field:

- **Map** (`web/plates/js/map.js`): the symbol points north. For a target without a speed the
  direction is worked out from the positions, and is 0 until it has moved 500 m.
- **Radar** (`web/plates/js/radar.js`): the aircraft points north, also when the speed is not valid.

## The correction

As in `web/RB-01/plates/js/map.js` and `radar.js`: read `Track_valid`, and draw a symbol without a
nose when it is false.

## Why it is not done

`web/plates/` is in `.gitignore`, although its files are tracked, and ignored files are not
committed. What is to settle is in the other document.
