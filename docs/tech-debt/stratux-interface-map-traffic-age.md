# The map of the original Stratux interface draws lost traffic as current

Status (2026-12-29): **not corrected**, to discuss with the teams (owner, 2026-12-29). Found while
working on #270, which corrected the RB-01 map only.

## Today

On the map of the original interface (`web/plates/`, page `/index.html#/map`) a target that is no
longer heard fades for 15 s, then is drawn at full strength again until it is removed at 59 s: the
oldest targets look like the freshest (FHA-TRF-2). Seen in Chromium with a simulated target; not
observed on a unit.

`web/plates/js/map.js` computes the opacity as `1 - Age / 15` with its own 15 s constant, and the
target is removed at the 59 s of `web/js/main.js`. From 15 s the opacity is negative, which a canvas
ignores.

## The correction, tried

The same three lines as in `web/RB-01/plates/js/map.js`: remove the local
`TRAFFIC_MAX_AGE_SECONDS = 15`, so that the shared 59 s is used, and limit the opacity to 0...1.
With them all the checks of `test/display/test_map_traffic_age.py`, pointed at this page, passed.
The change was taken back.

## Why it is not done

`web/plates/` is in `.gitignore`, although its files are tracked, and ignored files are not
committed.

## To settle with the teams

- Whether the original interface is still maintained here, corrected in Stratux, or retired.
- If it is maintained: whether `web/plates/` should stay in `.gitignore`.
- Whether its other pages have faults already corrected in the RB-01 pages. Not checked.
