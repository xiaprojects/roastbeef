# roastbeef: RB-01 and RB-03

The daemon (Go, with C libraries) and the cockpit display (`web/RB-01/`, AngularJS without a build step).
Main branch: `master`. Its guides win on details: `AGENTS.md`, `docs/certification/development-process.md`.

This repository owns this page: update it in the same pull request as the change that makes it wrong. The steps and rules
common to all projects are in the [RB-Avionics tutorial](https://github.com/xiaprojects/rb-platform/blob/main/docs/tutorial/README.md).

## Development box

**Needs:** Linux, Docker, Git, Python 3, and Chrome or Chromium on `PATH` for the display tests. Without Docker: Go from
[go.dev](https://go.dev/dl/) at the version `go.mod` asks for (Debian's is too old), gcc, `libusb-1.0-0-dev`,
`librtlsdr-dev`, `ncurses-dev`. The container is arm64: on an x86 computer it needs QEMU emulation and is slow.

**Prepare** each clone and each worktree:

```bash
git submodule update --init --recursive
./scripts/fetch_rbvoice_rules.sh          # a file the tests need, not committed here
make libdump978.so
```

**Check:**

```bash
GOWORK=off make check                     # format, vet, Go tests, third-party hashes, requirement trace
./docker_run.sh "cd data && make check"   # the same in the container, as GitHub does
```

`make check` stops at the first failing step: read it to the end.

**Suites that GitHub does not run.** Run the ones for what you touched, and put the pass count before and after in the
pull request. Some have known failures: the rule is no new ones.

| You touched | Run |
|---|---|
| `web/RB-01/` | `cd test/display && ./run.py <name>` for one file, `./run.py -k` for all (most of an hour) |
| traffic, GPS, sockets, FLARM output | `cd test/integration && python3 test_daemon.py` |
| u-blox diagnostics, sensor quorum | `python3 test_gnssdiag.py`, `python3 test_quorum.py`, same folder |
| radio, VOR | `python3 test_radio_dual.py`, `python3 test_vor_radio.py`: need `../rb-sdr-radio` and `../rb-vor` |
| `web/RB-01/js/perfengine.js` | `node tools/performance/test_perfengine.js` |

Run one Chromium suite at a time. The integration suites look for the sibling repositories beside the checkout, which is
where the script puts your worktree.

**Try it without hardware:**

```bash
cd test/display && ./simulator.py --idle  # http://localhost:8000/RB-01/, move the aircraft at /sim/
```

Edit `web/RB-01/`, reload the page.

## Bench

**Needs:** a Raspberry Pi with the RB-01 image that is not fitted for flight, its display, a GPS with a view of the sky, and
the sensor or dongle your change is about.

1. Back up the settings ([why and how](https://github.com/xiaprojects/rb-platform/blob/main/docs/tutorial/bench-and-flight.md#bench-before-you-start)). The DEB replaces files under
   `www/settings` ([packaging](https://github.com/xiaprojects/rb-platform/blob/main/docs/packaging.md#build-the-deb)).
2. Download the `stratux debian package` artifact of your pull request, copy it over and install it:

   ```bash
   scp stratux-*.deb pi@192.168.10.1:/tmp/
   ssh pi@192.168.10.1 'sudo dpkg -i /tmp/stratux-*.deb && sudo systemctl restart stratux'
   curl -s http://192.168.10.1/getStatus      # Version and Build must be yours, without "-dirty"
   ```

3. Put the settings back if they changed, and restart.
4. For a display change only, first try it against the unit without installing:
   `./simulator.py --device http://192.168.10.1`. It refuses to write unless you add `--write`.
5. Run the [common checks](https://github.com/xiaprojects/rb-platform/blob/main/docs/tutorial/bench-and-flight.md#bench-before-you-start), and those of your requirement. Watch
   `journalctl -u stratux -f`.
6. For attitude, heading and air data: compare with a level, a compass and a static source you trust, in each axis
   and with the right sign.

## Flight

Needed for attitude in turns, heading, airspeed, traffic range, terrain and other alerts in flight, and autopilot
guidance. Autopilot output needs the function owner's agreement before any test.

1. First replay: a recorded flight through the new build (`simulator.py`, or `-trace` for the daemon), and
   count the alerts.
2. Follow the [flight rules](https://github.com/xiaprojects/rb-platform/blob/main/docs/tutorial/bench-and-flight.md#flight-before-you-go).
3. The unit writes a flight log (`flightlog-*.sqlite`). Note the times of each test in UTC, and find the values there afterwards.
4. Report the difference from the independent instrument, not an impression.

## Watch out

- `web/` is mostly CRLF, Go is LF. `git ls-files --eol <file>` before you edit.
- A test names an `RB-HLR-…` requirement, not an `RBP` one. If the need comes from an `RBP` requirement, name that in the
  **Source** field of the `RB-HLR` one.
- Alert type numbers, bridge keys, status fields and log columns are [contracts](https://github.com/xiaprojects/rb-platform/blob/main/docs/contracts.md).
- Never commit `web/plates/` or `web/settings/elevations.json`: git tracks them and also ignores them.
