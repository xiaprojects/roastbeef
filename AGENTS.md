# AGENTS.md

This file provides guidance to coding agents (Claude Code, etc.) when working with code in this repository.

## What Stratux is

Stratux turns a Raspberry Pi + RTL-SDR dongles into a multi-band aviation receiver
(1090 ADS-B, 978 UAT, OGN/FLARM on 868MHz, AIS) and broadcasts the fused traffic,
weather, GPS and AHRS data to Electronic Flight Bags (ForeFlight, etc.) as **GDL90**
over Wi-Fi. It is a single long-running Go daemon plus several bundled C programs, served
alongside a web configuration UI. This repo is the EU-flavored community fork (originally
cyoung/Stratux) that also targets the US and rest of world.

## Build

Stratux mixes Go and C and pulls C sources in via git submodules. **Always init submodules
first** or the build fails:

```sh
git submodule update --init --recursive
```

Common targets (see `Makefile`):

| Command | Result |
|---|---|
| `make` / `make all` | Builds everything: `libdump978.so`, `dump1090`, `rtl_ais`, the main `stratuxrun` binary, and `fancontrol` |
| `make stratuxrun` | Just the main Go daemon (needs `libdump978.so` present) |
| `make www` | Copies the web UI into `$STRATUX_HOME/www` (default `/opt/stratux`) |
| `make optinstall` | Installs binaries/libs/web/config into `/opt/stratux` (needed before running on a dev machine so it can find dump1090, ogn-rx, etc.) |
| `make dpkg` | Builds the `.deb`. **Only works on the target OS/arch** (Debian 13 Trixie, arm64 — what `Dockerfile` provides) |
| `make dall` / `make ddpkg` | Runs `make all` / `make dpkg` inside Docker (`docker_run.sh`) — use this to produce target-arch artifacts from any host |
| `make test` | Compiles the standalone diagnostic utilities in `test/` (see Testing) |
| `make check` | The CI gate: `gofmt` (leaf packages), `go vet` on every package, `go test`, the third-party hash check (`scripts/provenance.sh --verify`) and the requirements trace (`scripts/trace.py --check`). Run it before pushing. |
| `make check-race` | The situation tests (`main/situationcopy_test.go`) under the race detector. A CI step of its own |
| `make clean` | Cleans Go output and the C submodule builds |

Notes:
- The Go build needs CGO and the locally-built shared lib: the Makefile sets
  `LIBRARY_PATH=$(CURDIR)` and `CGO_CFLAGS_ALLOW="-L$(CURDIR)"`. Replicate these env vars if
  building `stratuxrun` by hand.
- **Go toolchain:** `go.mod` needs `go 1.27` and the dependencies set their own floor
  (`golang.org/x/exp` >= 1.26, `tinygo.org/x/bluetooth` >= 1.25). Debian's `golang-go` is
  Go 1.24 with `GOTOOLCHAIN=local` patched in, so it refuses rather than upgrading itself;
  `Dockerfile` therefore installs a checksum-pinned Go from go.dev (`ARG GO_VERSION`).
  Bump that ARG (and `GO_SHA256`) when raising the `go` directive, or CI fails with
  `go.mod requires go >= ...`.
- A local `go.work` (for developing `../goflying` alongside) silently changes module
  resolution; use `GOWORK=off` to reproduce what CI and `make` see.
- `make debug=true ...` adds `-gcflags '-N -l'` for delve debugging.
- Version comes from the latest git tag (`scripts/getversion.sh`); arch from `uname -m`
  normalized by `scripts/getarch.sh` (`x86_64`→`amd64`, `aarch64`→`arm64`). The chosen
  `ogn-rx-eu` prebuilt binary depends on arch.
- `make check` is the static-analysis step and must stay green: `go vet` is clean on every
  package (keep it so — use `log.Print(s)` not `log.Printf(s)` for non-constant strings),
  `gofmt` is enforced on `common`, `quorum`, `uatparse`, `godump978`, `sensors` (not yet on `main/`,
  which has many unformatted files). CI (`.github/workflows/ci.yml`) runs `make check` in
  the build container and `make ddpkg`. The RB-01 display tests are **local only**: they
  do not run on GitHub, and no workflow for them should be added.

## Running & testing

- **On the Pi**, Stratux runs as the systemd `stratux` service. Aliases (from
  `image_build/.../stxAliases.txt`, available in the image shell): `stxstart`, `stxstop`,
  `stxrestart`. Typical dev loop: `stxstop` then `make && make install && stxrestart`.
- **Not running as root** (i.e. local desktop dev), `main()` remaps the web dir to `./web/`
  next to the binary and config to `~/.stratux.conf` instead of `/opt/stratux` and
  `/boot/firmware/stratux.conf`.
- The binary is `stratuxrun`. Useful flags (parsed in `main/gen_gdl90.go`):
  `-replay -uatlog <file>` (replay a UAT log), `-trace <file> -traceSpeed -traceFilter`
  (replay a recorded trace; filter contexts: `ais,nmea,aprs,ogn-rx,dump1090,godump978,lowpower_uat`),
  `-port <n>`, `-cpuprofile <file>`, `-write-network-config`.
- **Go unit tests** exist for `common/` (`equations_test.go`), `sensors/`
  (`ms4525do_test.go`, against a scripted I2C bus; the drivers added 2026-12-09 -
  magnetometers, ICM-42688-P, QMI8658 (`qmi8658_test.go`), LSM6DSO, LIS3MDL and LPS22DF (`lsm6dso_test.go`, `mag_lis3mdl_test.go`, `lps22df_test.go`), BMI088/BMI055, MS5611, BMP085/180, GY-85 identification -
  in `mag_test.go`, `imu_new_test.go` and `baro_new_test.go` on the register bus of
  `regbus_test.go`, `bme680_test.go` (heater code, gas resistance and pressure over temperature against Bosch's formulas), `baro_stale_test.go` for a barometer that stops measuring
  (RB-HLR-ALT-038), and `sensors/bmm150/`) and `uatparse/`
  (`uatparse_test.go`, golden frame from `test-data/`); `main/` has `bridge_test.go`,
  `hobbsmeter_test.go`, `autopilot_test.go`, `gen_gdl90_test.go` (GDL90 framing against
  the ICD examples) and `traffic_test.go` (UAT/1090 decoding against recorded frames and
  dump978's `uat2text`, the GDL90 traffic report, `icao2reg`, ownship filter, and the
  `sendTrafficUpdates` cycle: staleness, expiry, radar limits, bearingless),
  `flarm-nmea_test.go` (PFLAA/PFLAU out and in, ownship NMEA) and `sensors_test.go` (the
  attitude function: cage over all 24 board mountings, a simulated coordinated turn with an
  exact IMU, the GDL90/ForeFlight/X-Plane attitude outputs, and `sensorAttitudeSender`
  itself on a fake IMU), `maggate_test.go` (the magnetometer checks: not a field, stuck
  axis or frozen sample, spike), `magcalibration_test.go` (the calibration state and its
  actions, no heading without one; `docs/tech-debt/magnetometer-setup.md`), `magswing_test.go`
  (the axis discovery on a simulated turntable; its maths is `common/magswing_test.go`), `localfield_test.go` (the strength and dip of the local field at the fix; the World Magnetic Model itself is in package `earthfield/`, tested against NOAA's values), `common/magcal_test.go` (which movements give a calibration, on simulated units), `airdata_test.go` (the pitot and baro senders on scripted sensors)
  and `attitudesource_test.go` (the attitude source priority INTERNAL / NETWORK / RB-SERIAL: the
  pure selection, the `$RBATT` parser, the writers, the gate on the sensor loop, the settings;
  `docs/tech-debt/attitude-source-priority.md`),
  `deadimu_test.go` (an ICM-20948 or MPU-9250 simulated on the I2C bus, which dies and comes
  back under the real goflying driver and attitude loop),
  `barosource_test.go` (the barometer on the same list: the `$RBAIR` parser, the EFIS
  `press_alt_m` freshness via `airdata_counter_ms`, the manager, the writers that yield;
  §12 of the same doc),
  `rbdsp_test.go` (the hello `$RBDSP` of an RB-02 or RB-11, `GET /devices`, a hello is not data),
  `controlport_test.go` (the serial port of a knob: read through silence, no sensor, no GPS, one reader),
  `displaycmd_test.go` (`$RBCMD,NAV` and `SHOW`: a key or a screen for the default displays or those with a name, and what is dropped),
  `displaystatus_test.go` (`$RBSTA,DSP`: the list of the displays, to the port of an RB-12 only),
  `rbcmd_test.go`, `rbcmd_catalogue_test.go` (the rules of the commands `$RBCMD`: the line, the limits, who may send and what is confirmed; the catalogue
  against the table of rb-platform, copied in `testdata/`),
  `gpsbackup_test.go` (the GNSS of the `RB-SERIAL` device as a backup: when the source changes and
  goes back, any device accepted, two receivers never mixed; `docs/tech-debt/gnss-backup-rb-serial.md`),
  `firmware_test.go` (an RB-Cloud package installed on a device with a fake `esptool`, the hold on its port; `main/firmware.go`),
  `displays_test.go` (the heartbeat of each display on `/keypad`, `GET /display`, a command for one display),
  `quorum_test.go` (the sensor quorum on the live sources: what votes, isolation per
  function, silent alerts, `GET /quorum`, the flight log tables; the vote itself is in
  package `quorum/`; `docs/tech-debt/sensor-quorum.md`),
  `quorumoffsets_test.go` (`GET /quorum/offsets`: the offsets measured from a flight log),
  `ahrstrim_test.go` (`POST /trimAHRS`: the step for any mounting, ground only, the live loop),
  `daynight_test.go` (no day/night flag in the settings or the status; an old `DarkMode` key is
  ignored; `docs/tech-debt/day-night-mode.md`),
  `serialinput_test.go` (what a serial output port receives: `DumpFile` and `InputProtocol` 1
  `$RBATT`, the line splitter and read loop, and end to end on a real pseudo-terminal)
  `gnssdiag_test.go` (the u-blox diagnostics: UBX frames taken out of the stream with the
  NMEA unchanged, MON-VER / MON-HW / MON-RF / NAV-STATUS, GBS, the silent alerts)
  and `gps_test.go` (the NMEA parser: textbook sentences, all hemispheres, malformed input,
  NACp, VTG ignored since RMC + GGA are mandatory), `lastposition_test.go` (the startup position: clean and power-cut logs read with
  nothing written, log order, the Hobbs fallback), `slavenmeadisplay_test.go` (the Slave
  NMEA Display plugin: `$RBATT`/`$RBAIR` for an RB-09, its loop and its setting,
  `docs/integration/slave-nmea-display-format.md`), `radio_test.go` (the SDR driver: every
  channel name through float32 and JSON, the `POST /radio` handler, restore after a restart,
  a real `/bridge/float/ws` client), `uisockets_test.go` (`/alerts/ws` and `/playback/ws`,
  the lists the display used to poll, through real clients), `alertsrest_test.go` (`POST /alert`,
  alerts raised and updated by an external service, no undefined event type on any path, the
  list held to `EVENT_MAX_QUEUE` and no dropped Id issued again),
  `terrain_test.go` (the terrain alerts on a synthetic
  grid: confirmation, one alert per episode, the settings and the minimum speed, the height above ground, field box, the TSO-C151c
  Class C tables, the window cut as `web/RB-01/js/global.js` cuts it; TER-nnn ids from
  `docs/tech-debt/terrain-alerts.md`, no `Covers:` tags yet), `wx_test.go` (the METAR/TAF proxy
  `GET /wx/*` against a fake provider: parameter checks, cache, rate limit, offline; WX-nnn ids
  from `docs/tech-debt/metar-taf.md`; the decoder is JavaScript, checked by
  `test/display/test_weather_addon.py` and `node test/display/wxcrosscheck.js`), `ota_test.go`
  (the OTA requests against a fake RB-Cloud: the product model in the URLs, its default, a
  refused model, server errors; `docs/tech-debt/ota-model-url.md`). The sensor loops run on real tickers, each in a child process (`inChild`), in
  parallel, so `go test ./main/` takes ~15 s. A known, undecided hazard is a test that
  measures it and `t.Skip`s with the numbers, so `go test -v ./main/` lists them. They are
  written requirements-style (one behaviour per test, robustness cases documented) — see
  `docs/certification/roadmap.md` Step 5 for the intent. Run with `make check` or
  `go test ./common/ ./uatparse/`. The `test/` directory is a collection of independent
  `package main` diagnostic tools (e.g. `icao2reg.go`, `uat_read.go`,
  `nexrad_annunciator.go`); `make -C test` just compiles each one — it is deliberately
  excluded from `go vet ./...`-style globs. Sample input lives in `test-data/`.
- **Requirements and traceability.** `requirements/` holds the system and software
  high-level requirements for the certified core; the rules are in
  `docs/certification/standards/requirements.md`. The traffic function is fully specified
  and traced — a test declares what it verifies with a `// Covers: RB-HLR-TRF-150` line in
  the comment block above it, and `scripts/trace.py --check` (run by `make check`) fails
  the build if a tag names a requirement that does not exist, or if a requirement loses its
  last test without being added to the agreed budget in `requirements/untraced.txt`.
  **If you delete or rename a tagged test, move its `Covers:` tag to whatever replaces
  it.** `scripts/trace.py --matrix` prints the trace matrix.
  `docs/certification/agent-tasks.md` carries the open certification work as task briefs
  written to be handed to an agent: read the house rules there before starting one, and the
  grade column before accepting one — some of that work is not agent work.
- **RB-01 display tests** live in `test/display/` (Python 3 + a Chromium, nothing else):
  `cd test/display && ./run.py`. They drive the real HMI against a fake backend
  (`rbserver.py`) whose REST answers are a snapshot of a real aircraft
  (`fixtures/rb01-device.json`, refreshed with `./capture.py`, GET-only), and can replay a
  recorded SQLite flight log through it (`flightlog.py`; `test_flight.py` verifies the plates
  against `expected/<log>.json` derived from a specific recording). See its `README.md`.
  The home page's GPS tile (tracked/seen, red until a 3D fix) is covered by `test_home_gps_tile.py`.
  The timers plate is covered by `test_timers.py` (STOP holds the value).
  The recordings on the radio page (order, and the list follows the folder): `test_radio_playback.py`.
  The sensors status addon is covered by `test_sensors_addon.py`, the GNSS diagnostics addon
  (`#/addons/gnssdiag`, sky map, signals, DOP, trend) by `test_gnssdiag_addon.py`. The connected
  displays: `test_displays.py` (the heartbeat, which messages a display obeys) and
  `test_displays_addon.py` (`#/addons/displays`); `test_devicecommands.py` (`#/addons/devicecommands`, `$RBCMD`; its parts `offer send results knob panels` can run side by side). Marketing screenshots
  (not tests) come from `marketing.py` (released plates) and `marketing_upcoming.py`
  (features after the last release, each scene checked before it is shot, `captions.json`
  alongside); update the scene list in `marketing_upcoming.py` when a release ships.
- **Daemon integration test** in `test/integration/` (Go + Python 3, no root):
  `cd test/integration && python3 test_daemon.py` builds `stratuxrun`, replays two minutes of a
  real flight's dump1090 input and GPS through `-trace`, and checks the daemon's sockets
  (`/traffic`, `/radar`, `/gdl90`, `/situation`) against what the aircraft's daemon logged from
  the same input, and its FLARM NMEA output (TCP `:2000`) against its GDL90. Fixtures are cut
  from a recording with `replay.py make`. See its `README.md`. Non-root, `stratuxrun` serves the
  API on `:8000`, or on `-port` when one is given; `:2000` is fixed, so the FLARM checks SKIP if
  another daemon holds it.
- **VOR and radio integration test** in `test/integration/` (also needs Chromium, `../rb-vor`
  and `../rb-sdr-radio`, no root): `python3 test_vor_radio.py` presses the real HMI, on a
  `stratuxrun` built from this checkout, and checks the real `rb-vor` and `rb-sdr-radio` taking
  turns on one dongle, a stand-in (`dongle.py`) that refuses a second claim and radiates each
  station on its own channel. It also checks that `rb-vor` waits for a dongle the radio holds and
  comes back on the pilot's station after a kill. `--dongle` uses the real device. It skips if the
  sibling repos are missing. See its `README.md`.
- **GNSS diagnostics integration test** in `test/integration/` (no root, no hardware):
  `python3 test_gnssdiag.py` runs the real daemon on a pseudo-terminal with a simulated u-blox M8
  that answers UBX only once the daemon has enabled it, and checks the `GNSS_` fields of
  `/getStatus`, that the NMEA loses nothing, and the flight log's `status` and `alerts` rows.
- **GNSS backup integration test** in `test/integration/` (no root):
  `python3 test_gpsbackup.py` runs the real daemon (race detector on) with an own GPS on TCP 30011
  and a simulated RB-11 on a pseudo-terminal, loses the own GPS by silence and by disconnection, and
  checks that every position is of the receiver `GPSSource` names. `--device /dev/ttyACM0` uses a
  real RB-11 whose image sends GNSS.
- **Display command integration test** in `test/integration/` (also needs Chromium, no root, no
  hardware): `python3 test_display_commands.py` runs the real daemon, two real browsers and a
  simulated knob and RB-12 on pseudo-terminals, and checks which display moves on each `$RBCMD`,
  the list `$RBSTA,DSP`, and a display that goes silent and comes back.
- **Device update integration test** in `test/integration/` (also needs Chromium, no root, no
  hardware): `python3 test_device_update.py` runs the real daemon and the real OTA page with a
  simulated RB-Cloud, `esptool` and RB-11, and checks which packages AUTO offers, that the settings
  of the device are kept, a damaged package, settings that cannot be kept, and MANUAL back to the
  old version. It never reads the `rb-cloud.json` of this computer.
- **Command integration test** in `test/integration/` (no root, no hardware, about 10 s):
  `python3 test_rbcmd.py` runs the real daemon with a simulated RB-02, RB-04 and RB-11, sends
  commands over HTTP, and checks the answers, the refusals and the cut serial numbers.
  `python3 test_devicecommands_page.py` drives the commands page in Chromium against the real daemon.
- **Command test with a real RB-11** in `test/integration/` (optional, skipped without a port, 13 to
  26 minutes, needs Chromium): `RB11_PORT=/dev/ttyACM0 python3 test_rb11_board.py` with a board that has
  the image `RB-11-C3-SIM-BENCH`, or `RB11_SIM=<path of rb11_sim>` without a board. Sends commands on the
  ground, in flight and after the landing of its circuit, and checks what RBP-009 refuses.
- **Sensor quorum integration test** in `test/integration/` (no root, no hardware):
  `python3 test_quorum.py` runs the real daemon with three simulated RB-11s on pseudo-terminals,
  makes the first one wrong, and checks the isolation, the switch, `/getStatus`, `GET /quorum`,
  the silent alert and the flight log's `quorum`, `quorum_source` and `remote_sensor` tables.
- **Dual watch integration test** in `test/integration/` (also needs Chromium and
  `../rb-sdr-radio`, no root): `python3 test_radio_dual.py` presses the real radio plate on a
  `stratuxrun` built from this checkout and checks the real `rb-sdr-radio` taking turns on two
  channels of the stand-in dongle, which keys each station on and off: sliders, DUAL, the
  primary taking the lock, a restart, the VOR band. `--dongle` uses the real device. It skips
  if the sibling repo is missing. See its `README.md`.
- **Performance KPIs** (`#/addons/performance`, engine `web/RB-01/js/perfengine.js`): unit
  tests with `node tools/performance/test_perfengine.js`, the page with
  `test/display/test_performance.py`, training from flight logs with
  `tools/performance/perf_train.py`. The engine stays pure (no DOM, no clock) because the
  trainer runs the same code in Node. See `docs/performance/implementation.md`.
- **Engine-out glide help** (`web/RB-01/js/glidereach.js`, pure): the glide range on the map
  and the synthetic view, and the GLIDE list of airfields in reach on the Airfields plate
  (`plates/js/airfields.js`, `css/airfields.css`). Tests: `test/display/test_map_glide.py`,
  `test_synthview_glide.py`, `test_settings_glide.py`, `test_airfields_glide.py`. See
  `docs/glide-range.md`.
- **Projected path** (`web/RB-01/js/projection.js`, pure): where the own aircraft goes in the next `Projection_Minutes`, a layer of the
  map (`plates/js/map.js`), and the straight paths of the traffic on the map and the radar (`plates/js/radar.js`). The own turn rate comes from the GPS track, not from `GPSTurnRate`. Tests: `node test/display/projection_check.js`,
  `test/display/test_map_projection.py`, `test/display/test_traffic_paths.py`, `main/projection_test.go`. See `docs/projected-path.md`.
- **V-speeds** (`web/RB-01/js/vspeeds.js`, pure): the letters on the speed gauge, the attitude and G5 tapes and the synthetic
  view, and the arcs of the gauge made from them. Tests: `node test/display/vspeeds_check.js`,
  `test/display/test_vspeeds.py`. See `docs/v-speeds.md`.
- **Airfield database** (`web/settings/db.airfields.json`, same rows in
  `databases/airfields_with_freq/IT.json`): rebuilt from OurAirports by
  `tools/airfields/build_airfields.py` (dry run by default, `--write` to write, `--report` for
  the change list; keep the report under `tools/airfields/reports/`). Checked corrections, each
  with its sources and date, go in `tools/airfields/overrides.json`, never by hand in the JSON
  (a rebuild would undo them). Unit tests:
  `python3 tools/airfields/test_build_airfields.py`. Rows OurAirports does not know (the
  `airfield` type) are kept as they are. See `docs/tech-debt/airfield-database-sources.md`.
- **Flight path marker, trend vectors and pitch ladder** on the RB-01 attitude plate
  (`plates/js/SixPackInstruments.js` `fpmAngles()`, `trendVector()`, `ticks.pitch`; the
  scene's marker in `plates/js/synthview.js`). Tests: `test/display/test_flight_path_marker.py`,
  `test_trend_vectors.py`, `test_pitch_ladder.py`. See `docs/flight-path-marker.md`.
- **GPS HSI** (`#/hsi`, the synthetic view's HSI, `#/autopilot`): all draw the daemon's leg
  solution from `ws://…/autopilot` through `hsiNavFromAutopilot()` / `hsiShowNav()` in
  `plates/js/hsi.js` (CDI ±2 NM full scale, VNAV ±500 ft, stale after 3 s, display-only OBS);
  the standalone simulator's `servicesSimulator/servicedaemon.js` computes the same solution.
  `addons/js/vor.js` keeps calling `hsiUpdate()` directly. Test:
  `test/display/test_hsi_nav.py` (`hsi`, `autopilot`, `synthview` or `simulator` to run one
  part). See `docs/tech-debt/hsi-autopilot-ux.md` phase Z.
- **HMI dev loop without the Pi**: `cd test/display && ./simulator.py --idle` serves the
  working tree at `http://localhost:8000/RB-01/` with the aircraft snapshot behind it; edit
  `web/RB-01/`, reload. `/sim/` moves the aircraft or plays a recorded flight (any
  `test-data/*.sqlite` by name: `./simulator.py --list`);
  `--device http://192.168.10.1` proxies the live aircraft instead (writes blocked unless
  `--write`). Details in `docs/dev-setup.md`.
- **VSCode** has preconfigured Build + debug tasks (`.vscode/tasks.json`, `launch.json`).
  ⚠️ These still reference an older `gen_gdl90` binary/target; the current Makefile produces
  `stratuxrun`. If using them, expect to update the program/target name.

## Architecture

### The daemon (`main/` package → `stratuxrun`)

`main/gen_gdl90.go` holds `func main()` and the central shared state. Everything else in
`main/` is a feature module that `main()` wires together by launching goroutines. Key shared
globals (all defined in `gen_gdl90.go`, guarded by mutexes):

- `globalSettings` — the user config, serialized to `stratux.conf`. Adding a setting means
  adding a struct field here; it is automatically exposed via the `/getSettings` /
  `/setSettings` API and the web UI reads it by field name.
- `globalStatus` — runtime status (message counts, device state, CPU temp, errors), exposed
  via `/getStatus`.
- `mySituation` — current GPS/AHRS fix and attitude.

### Signal sources — three different C-integration patterns

Understanding these three patterns is the key to the codebase:

1. **978 UAT → linked C library.** `dump978/` is compiled into `libdump978.so` and bound into
   Go through the `godump978` package via cgo (`#cgo LDFLAGS: -ldump978`). Raw UAT frames are
   decoded in-process, then parsed by the `uatparse` package (FIS-B weather, NEXRAD, etc.).
2. **1090 ES, OGN, AIS → external subprocesses.** `main/sdr.go` launches `dump1090`
   (FlightAware fork, submodule) and pipes its output over TCP `:30006`; `ogn-rx-eu` (prebuilt
   binary in `ogn/`) for 868MHz; and `rtl_ais` (submodule) for AIS. Each is spawned with
   `exec.Command`, monitored, and **auto-restarted on crash**. OGN APRS parsing is in
   `main/ogn.go` / `main/ogn-aprs.go`; AIS in `main/ais.go`.
3. **GPS / baro / IMU / pitot → direct hardware.** `main/gps.go` (serial GPS, large file with
   chip autodetect for various u-blox/SiRF modules), `main/sensors.go` (baro + IMU/AHRS),
   `main/airspeed.go` (pitot, auto-detected, no enable setting) and the `sensors/` package
   (BMP280/388/BME680 baro, ICM20948/MPU9250/GY85/BMI270 IMU, MS4525DO pitot airspeed,
   AHT20 humidity, ENS160 air quality drivers; see `docs/hardware/sensors.md`).

SDR dongles are assigned to bands by EEPROM serial prefix (`stx:1090`, `stx:978`, etc.);
`main/sdr.go` owns this assignment and reconfiguration when settings change.

### Fusion and output

`main/traffic.go` is the heart: it merges traffic targets from all sources, dedupes,
extrapolates positions between updates, and estimates Mode-S target distance. Outputs:

- **GDL90** binary messages — `gen_gdl90.go` builds them; sent over **UDP :4000** to EFB
  clients (`main/network.go`, `clientconnection.go`) and mirrored over the `/gdl90` WebSocket.
- **FLARM / NMEA** (PFLAA/PFLAU) — `main/flarm-nmea.go`, over **TCP :2000** and serial.
- **Bluetooth LE** traffic output, **Cursor-on-Target** (`cot-in.go`), **X-Plane**
  (`xplane.go`).
- Traffic/situation history logged to SQLite via `main/datalog.go`.
- GPS Hobbs meter / flight log: `main/hobbsmeter.go` counts the minutes above 50 km/h ground
  speed, one entry per flight in `settings/hobbsmeter.json` (flushed every 5 minutes; no
  default file is shipped, `make www` would overwrite it), totals in `/getStatus`. The RB-01
  Logbook plate (`web/RB-01/plates/logbook.html`, from the Propeller / Engine tiles of the
  Aircraft plate) lists it, newest first, named by the nearest airfield of `db.airfields.json`.
- Last known position: `main/lastposition.go` seeds lat/lon/altitude at startup (fix quality
  left 0) from the newer of the newest flight log's last fix and the Hobbs log's last landing.
  It writes nothing to the card: a WAL-mode SQLite file opened even `mode=ro` rewrites its
  `-shm`, so a power-cut log is read `readonly_shm=1` and a clean one `immutable=1`.

### Web UI + HTTP/WebSocket API (`main/managementinterface.go`)

`managementInterface()` is the HTTP server. It serves the web UI and the JSON/WebSocket API
documented in `docs/http-api.md` (e.g. `GET /getStatus`, `/getSituation`, `POST
/setSettings`, WebSocket `/gdl90`, `/situation`, `/traffic`, `/weather`). No auth — it's a
local AP network.

**Two AngularJS frontends coexist**, both plain static files served from `STRATUX_WWW_DIR`
by `http.FileServer` (no build step / bundler for either):

- `web/` — the original Stratux config/EFB UI, served at `/`.
- `web/RB-01/` — the **RB-01 product HMI**, served at `/RB-01/` (see the next section).

In both, each screen is a "plate": HTML in `…/plates/*.html` with its controller in
`…/plates/js/*.js`, talking to the API above. Both use mobile-angular-ui + OpenLayers (maps).

### The RB-01 HMI (`web/RB-01/`)

The avionics display the pilot actually sees (Chromium full-screen on the Pi). It is
**AngularJS 1.x** (`maui/js/angular.min.js`, modules `ui.router` + `mobile-angular-ui`) —
static files, no build step, reached at `/RB-01/`. It reuses shared assets from `web/`
rather than duplicating them: `web/synthview/` (Three.js synthetic vision — `GLTFLoader`/
`OrbitControls`, `*.glb` aircraft models, `elevations.json` terrain), shared
`web/plates/js/ahrs.js`, and libs `ol.js` (OpenLayers), `chart.js`, `svg.min.js`.

- **Entry/structure.** `web/RB-01/index.html` bootstraps app module `bobby` with root
  `MainCtrl`; `web/RB-01/js/main.js` registers each screen as a ui-router state ("plate").
  HTML lives in `web/RB-01/plates/*.html`, controllers in `web/RB-01/plates/js/*.js`. The
  startup plate is remembered in `localStorage`.
- **Live data.** `web/RB-01/services/*.js` is a thin layer of one service per backend
  WebSocket. Each opens its socket, parses the JSON frame, and re-dispatches a DOM
  `CustomEvent` (e.g. `SituationUpdated`) that the plates listen for; all auto-reconnect ~1s
  after a drop. Stream → service:

  | WebSocket | Service | Carries |
  |---|---|---|
  | `/situation` | `servicesituation.js` | GPS fix + AHRS attitude/baro |
  | `/traffic` | `servicetraffic.js` | fused ADS-B/FLARM/AIS targets |
  | `/radar` | `serviceradar.js` | radar/traffic display data |
  | `/alerts` | `servicealerts.js` | alerts (with audio) |
  | `/autopilot` | `serviceautopilot.js` | autopilot status/modes |
  | `/ems` | `serviceems.js` | engine monitoring telemetry |
  | `/status` | `servicestatus.js` | system health (temp/CPU/errors) |
  | `/keypad` | `servicekeypad.js`, `servicedisplay.js` | hardware knob/keypad input, voice and remote commands; back: the heartbeat of each display |
  | `/radioStatus` | `serviceradio.js` | radio device status |
  | `/bridge/float/ws` | `servicebridge.js` | addon/probe numeric bridge |

- **Feature → file map** (plate HTML + controller under `web/RB-01/plates/`):

  | Feature | HTML | Controller |
  |---|---|---|
  | Attitude / six-pack | `attitude.html`, `sixpack.html` | `js/SixPackInstruments.js` |
  | Speed / altimeter / vario / turn-slip / heading / g-meter | `speed.html`, `altimeter.html`, `variometer.html`, `turnslip.html`, `heading.html`, `gmetergauge.html` | `js/SixPackInstruments.js` |
  | Synthetic 3D view | `synthview.html` | `js/synthview.js` (+ `web/synthview/`) |
  | HSI | `hsi.html` | `js/hsi.js` |
  | Radar / traffic | `radar.html` | `js/radar.js` |
  | Map | `map.html` | `js/map.js` (OpenLayers) |
  | Alerts | `alerts.html` | `js/alerts.js` |
  | Checklist | `checklist.html` | `js/checklist.js` |
  | Charts / datalogger | `charts.html` | `js/charts.js` (Chart.js) |
  | EMS (engine) | `ems.html`, `emsegt.html` | `js/ems.js`, `js/emsegt.js` |
  | Autopilot | `autopilot.html` | `js/autopilot.js` |
  | OTA updates | `ota.html` | `js/ota.js` |
  | Radio remote | `radio.html` | `js/radio.js` |
  | GPIO switchboard | `switchboard.html` | `js/switchboard.js` |
  | Timers / resources / voice / camera / airfields / aircraft | `timers.html`, `resources.html`, `voice.html`, `camera.html`, `airfields.html`, `aircraft.html` | `js/timers.js`, `js/resources.js`, `js/voice.js`, `js/camera.js`, `js/airfields.js`, `js/aircraft.js` |

- **Addons.** A plugin system: `GET /addons` lists JS+HTML under `web/RB-01/addons/`
  (e.g. `vhfdf.*`, `example.*`), which `main.js` injects and registers at runtime.
- **Engine / addon probes.** External probe (engine) data is pushed in over REST/WebSocket
  rather than read from hardware here: `POST /bridge/float` and the `/bridge/float/ws`
  stream (`main/bridge.go`), plus `/getEMS` / `/setEMS` (`main/ems.go`). The `RB-SERIAL`
  input also takes `$RBEMS` / `$RBCYL` from an RB-11 EMS node into the same EMS data
  (`ems.postFrame()`, empty field = no reading; `ems_test.go`), and `$RBDIA` node messages
  as alerts (`main/rbdia.go`, `rbdia_test.go`); `$RBCMD` is skipped
  (`docs/tech-debt/rbcmd-commands.md`). See
  `docs/http-api.md` for the full endpoint set.

### Other binaries

- `fancontrol_main/` → `fancontrol` binary (PID-controlled cooling fan), its own systemd
  service.
- `common/` holds code shared between `main` and `fancontrol` (CPU temp, aviation equations,
  helpers).

## Repo layout quick map

- `main/` — the daemon (Go). `common/` — shared Go helpers.
- `dump978/` (C lib, built locally), `godump978/` (cgo wrapper), `uatparse/` (UAT/FIS-B parser).
- `dump1090/`, `rtl-ais/`, `ogn/ogn-tracker/`, `image_build/pi-gen/` — git **submodules**.
- `sensors/` — baro/IMU/magnetometer/pitot hardware drivers; the supported chips are listed in `docs/hardware/supported-sensor-chips.md`.
- `web/` — AngularJS UIs and shared assets: the legacy Stratux UI (served at `/`) and the
  RB-01 product HMI in `web/RB-01/` (served at `/RB-01/`); shared 3D/synthetic-vision assets
  in `web/synthview/`.
- `debian/` — systemd units, udev rules, `.deb` packaging scripts, boot/network templates.
- `image_build/` — pi-gen stages that produce the Raspberry Pi SD-card image.
- `test/` — standalone diagnostic tools. `test-data/` — sample logs. `notes/` — design notes.
- `docs/` — developer docs: architecture, building, dev setup, the HTTP/WebSocket API
  (`http-api.md`), the integration guide (`integration/`), the settings reference, and
  hardware support (`hardware/`). Index in `docs/README.md`.

## Versioning & OTA

Semantic `MAJOR.MINOR` (e.g. `3.6`). **OTA updates work only between minor versions.** Two OTA
mechanisms run through the same boot-time path (`debian/stratux-pre-start.sh`): a `.deb` for the
Stratux app, and a legacy update script (`US`) for system-level changes. Full flow in
`docs/building.md`.

## Conventions

- **Ignored files:** never commit a file that `.gitignore` matches, even one git already tracks
  (`web/plates/`, `web/settings/elevations.json`), and never use `git add -f`. Name it in the
  report instead.
- **Development process:** every change follows `docs/certification/development-process.md`
  (issue first, one commit per step referencing `#N`, `make check` green at every commit).

- Match the style of the file/area you are editing (project guidance in `docs/building.md`).
- User-facing docs live in the GitHub **wiki**; **developer** docs that track the code live in
  `docs/` in this repo (so they're reviewed in PRs alongside code changes).
- Keep the image small: the target is to fit the SD-card image on a 4GB card.
