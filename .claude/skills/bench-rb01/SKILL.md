---
name: bench-rb01
description: Work against a live RB-01, either the bench unit or the owner's aircraft when the owner says it is connected, at http://192.168.10.1. Covers SSH, attaching to the kiosk Chromium over CDP, trying working-copy web files without writing to the device, reading GPU load, and the live REST endpoints. Use when asked to check, measure, screenshot or try something "on the bench", "on the Pi", "on the device" or "on the aircraft".
---

# Live RB-01 (bench or aircraft)

**Ask before writing anything to a live unit:** settings, files, cage/calibration calls, service
restarts. GET is fine. The aircraft is a flying machine, and the bench copy is the owner's
reference.

## Access

- `http://192.168.10.1` (port 80, not :8000): `GET /getStatus`, `/getSituation`, `/getSettings`,
  `/bridge/float`. Full API in `docs/http-api.md`.
- `ssh pi@192.168.10.1` (Pi 5, Debian trixie, wayfire, kiosk Chromium
  `--app=http://localhost/RB-01`). The password is not stored, so ask the owner and use `sshpass`.
- The bench **does not** follow the working copy. Check `/getStatus` Version/Build before
  assuming what it runs, and remember that Build can lie.

## Kiosk Chromium over CDP

```sh
ssh -fN -L 19222:localhost:9222 pi@192.168.10.1
# then test/display/cdp.py: Chrome(ws_url) attaches to the live page
```

- **Try new web files without deploying:** `Network.setCacheDisabled` + `Fetch.enable` and answer
  the RB-01 requests with `Fetch.fulfillRequest` from the working tree, then reload. Run
  `Fetch.disable` + reload to restore. Always reload at the end to drop injected changes.
- Kill the tunnel by pid from `pgrep -f "^ssh .*-L 19222"`. A looser pattern matches your own
  Bash command and kills the shell (exit 144).

## Measuring

- GPU: `/sys/devices/platform/axi/*v3d*/gpu_stats` (cumulative ns per queue, sample twice and
  diff). Clock: `vcgencmd measure_clock v3d` (500/1150 MHz).
- Power: `vcgencmd get_throttled`. Nothing logs it in flight.
- Journal: `journalctl -b -1` etc. Census USB faults by boot id.

## Recording the result

A hardware check goes on the issue (see `docs/certification/development-process.md` §5): unit,
Version/Build, place, and what was seen. A behaviour only a flight can show stays open.
