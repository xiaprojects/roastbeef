---
name: daemon-local-run
description: Build and run the stratuxrun daemon on the x86 dev box without root, replay a recorded trace through it, feed it GPS, watch what it executes, and run the test/integration suites (test_daemon.py, test_vor_radio.py, test_radio_dual.py). Use when a change in main/ needs checking in the real daemon rather than only go test, when asked to "run the daemon", smoke-test sockets/REST/alerts/FLARM output, or reproduce a backend bug locally.
---

# Running the daemon locally

## Build

```sh
make libdump978.so                      # once
LIBRARY_PATH=$PWD CGO_CFLAGS_ALLOW="-L$PWD" go build -o <scratch>/stratuxrun ./main/
```

- A git-ignored `go.work` makes local builds use `../goflying` HEAD. Add `GOWORK=off` to build
  what CI builds.
- `link: ... disk quota exceeded` or `No space left on device`: `/tmp` is a quota'd tmpfs. Set
  `GOTMPDIR`/`TMPDIR` to a disk directory such as `~/.cache/rb-tmp`.
- Simulator build: `make stratuxrun-sim` / `make check-sim` (`-tags rbsim`, version suffix `-SIM`)
  for github.com/xiaprojects/rbsimulator. It is never for an aircraft and is not in `all`, `dpkg`
  or `check`.

## Run

```sh
HOME=<scratch> LD_LIBRARY_PATH=$PWD <scratch>/stratuxrun -port 8123
```

- Non-root, the daemon reads `$HOME/.stratux.conf` (partial JSON merges over defaults), serves
  `./web/` next to the binary, logs to stdout, and listens on **:8000** unless `-port` is given.
- Fixed ports that `-port` does not move: FLARM NMEA out **TCP :2000**, NMEA in **TCP :30011**.
  So two daemons cannot both have them.
- I²C init fails and recovers, so sensor paths can't be exercised here (use the scripted-bus Go tests).
- **A web dir symlinked to the repo lets the daemon write into the tree.** The Hobbs meter appends
  to `web/settings/hobbsmeter.json`. Copy `web/settings` or restore it afterwards.
- If a radio test is running, give a scratch daemon all receivers off so it can't take a dongle.
- Stopping: `pkill -f stratuxrun` also matches your own shell. Find the pid with
  `ps -eo pid,comm | awk '$2=="stratuxrun"'`. Every child a test starts must die with it.

## Replay and inputs

- `test/integration/replay.py` `run()` already does build + scratch HOME + free port + `-trace`
  replay + socket readers (`/traffic` `/radar` `/gdl90` `/situation`). Reuse it rather than
  hand-rolled scripts. A replay takes ~2.5 min, so pickle the Run and re-run the checks on it.
- `-trace` skips `alerts.InitFunc()`, so alerts can't be checked in a replay. Instead, run normally
  and push NMEA (GGA, RMC, GST) into TCP :30011.
- A replay has no baro: after ~2 min the daemon switches to its ADS-B baro estimate.
- `/gdl90` frames are JSON base64 strings. A socket reader blocked > 1 s is dropped.
- **Seeing what it executes** (`aplay` has no test seam):
  `strace -f -s 400 -e trace=execve,exit_group`, plus `ALSA_CONFIG_PATH` pointing at a file with
  `pcm.!default { type null }` so the alarms stay off the dev box speakers.
- Non-root `/getStatus` Errors always holds a `/var/log/stratux.log` line, so filter for yours.

## Integration suites (no root, local only)

| Suite | Needs | Note |
|---|---|---|
| `python3 test_daemon.py` | Go, Python | ~2.5 min. FLARM checks SKIP if :2000 is taken |
| `python3 test_vor_radio.py` | Chromium, `../rb-vor`, `../rb-sdr-radio` | stand-in dongle, `--dongle` for the real Nano 3 |
| `python3 test_radio_dual.py` | Chromium, `../rb-sdr-radio` | dual watch on the stand-in |

Force a suspected race deterministically rather than rerunning: 5 of 5 green has proven nothing
here. To show that a new check bites, run it against `git archive HEAD` in the scratchpad, never
by mutating the working tree.

Don't name a directory under `test/` after a `test/*.go` tool: those names are git-ignored
binaries (for example `test/replay`).
