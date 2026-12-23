---
name: rb01-display-tests
description: Run, write or debug the RB-01 HMI display tests in test/display (Python + headless Chromium against the fake rbserver.py backend), and prove whether a red result is a regression. Use whenever a change touches web/RB-01/ (plates, services, addons, synthview, map), when asked to run ./run.py or any test_*.py there, to add a display test, to take panel screenshots at real sizes, or to hit-test a control.
---

# RB-01 display tests

Local only. They never run on GitHub, and no workflow for them may be added. Background:
`test/display/README.md`, and the "Before pushing" table in
`docs/certification/development-process.md`.

## Running

```sh
cd test/display
python3 -u test_<area>.py > "$LOG" 2>&1      # one file
./run.py <area>                              # same, through the runner
./run.py -k                                  # everything, keep going
```

- **Run one Chromium suite at a time.** Two at once on this 8 GB box got the session killed
  (exit 137) and lost both results. Write output to a log file.
- Try from the ordinary sandboxed Bash first, which usually works. If it says "could not reach
  Chrome", check what you can without a browser (`rbserver.py` + a `cdp.WebSocket` client, or the
  real daemon, see the `daemon-local-run` skill), then ask the owner to run the suite.
- Chromium won't start with `TMPDIR` pointing into the long scratchpad path. Unset it or use a
  disk directory such as `~/.cache/rb-ci-tmp`. `/tmp` is a quota'd tmpfs.
- A full run takes minutes. `test_vor_hsi.py` alone takes ~4 min.

## Is it my regression?

Some suites are known red. Read the "Known-red baselines" memory for the current numbers.
The rule is **no new failures**: report the pass count before and after.

To prove it, run the suite against a baseline tree that holds only your files reverted:

```sh
S=<scratch dir>; cp -rs "$PWD/web" "$S/web_base"        # symlink tree: a 49 MB copy breaks the quota
rm "$S/web_base/RB-01/plates/js/foo.js"; git show HEAD:web/RB-01/plates/js/foo.js > "$S/web_base/RB-01/plates/js/foo.js"
RB_WEB="$S/web_base" python3 -u test_foo.py
```

## Writing a test: traps that already cost a session

- **Selectors collide outside the routed plate.** EMS side-panel widgets reuse
  `.speed`/`.speed-label`/`.arc`, and the closed right sidebar holds a live second copy of the
  radio plate (same ids, it hears the knob and posts too). Always prefix with `[ui-view]`, never
  assert on "the last POST", and use `d.page.click()`, not `click_expr`.
- `d.page.click` does not scroll: an off-screen target takes no press and looks like a plate bug.
- **Bottom bar** is `ng-if="uiSidebarBottom"` and off by default. Turn it on with
  `angular.element(document.body).scope().uiSidebarBottom = true` + `$apply()`.
- **Addons:** the fixture's `/addons` lists `example`, `vhfdf`, `vhfdfdisplay` and `vor`. To drive
  another (magnetometer, settings, ...), append its entry to `d.srv.rest["/addons"]` **before**
  `with d:`. Never append one that is already listed, because `main.js` throws
  `State '...' is already defined`. Writes land in `d.srv.posted` (PUT too, DELETE is not recorded).
- **Exact viewport:** `Display(window="480,480")` includes browser chrome (gives 500x337). Use
  `d.page.send("Emulation.setDeviceMetricsOverride", width=w, height=h, deviceScaleFactor=1, mobile=False)`
  then `d.page.goto(...)` again, because `MainCtrl` reads `innerHeight` once.
- **Panel sizes** to check: 480x480 (round: keep everything inside the circle), 800x480,
  1024x600, 1280x800, 1920x1080.
- **FAB zones** (`.fabNorth`/`.fabSouth` 35-65 % width, 72 px from the edge, only when
  height > 480; `.fabEast`/`.fabWest` on every panel) keep taking presses after they fade. A
  button there looks pressable but isn't. Hit-test the **corners** of a control's text with
  `elementFromPoint`, as `check_reachable` in `test_radio.py` does.
- WebGL synthview capture without a GPU can pass the 30 s socket timeout:
  `d.page.ws.sock.settimeout(120)`.
- Shared plate state that drives the knob belongs on `$rootScope` (see `radioLevelsShown`).
- Don't `$apply` on every bridge frame: it redraws every screen, the sidebar copies included.
- A check is only worth something if it fails on the old code: run it once against a baseline tree.

## Files

- `web/RB-01/plates/js/*.js` and `web/RB-01/js/global.js` are mostly **CRLF**, while
  `plates/js/map.js` and `plates/map.html` are LF. Keep each file's ending. The Edit tool
  preserves it, but Python text mode does not (use `newline=""`). Check with
  `git diff --ignore-cr-at-eol --stat`.
- `simulator.html` is a copy of `index.html`: a script added to one must be mirrored in the other.
- A new suite goes into the AGENTS.md testing notes and, if it has known failures, `known.py`.

## Quick HMI loop without tests

`./simulator.py --idle` serves the working tree at `http://localhost:8000/RB-01/` with the aircraft
snapshot behind it. `/sim/` moves the aircraft or plays a recorded flight (`./simulator.py --list`).
