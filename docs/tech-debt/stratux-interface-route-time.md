# The original Stratux interface shows times 1.85 times too long

Status (2026-12-30): **not corrected**, to discuss with the teams. Found with #280, which corrected
the RB-01 pages only.

`web/plates/js/autopilot.js` (three places), `web/plates/js/airfields.js` (three) and
`web/plates/js/hsi.js` (one) multiply nautical miles by 1.852 and divide by a ground speed in knots:
60 NM at 120 kt gives 56 minutes, not 30. From reading the code, not tried in a browser.

**The correction**, as in `web/RB-01/`: remove `* 1.852`. The speed used before a real one is known
is 200, meant as km/h: 108 kt.

**Why it is not done:** `web/plates/` is in `.gitignore`, and ignored files are not committed. What
to settle first is in
[stratux-interface-map-traffic-age.md](stratux-interface-map-traffic-age.md).
