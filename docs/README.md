# Stratux Developer Documentation

These are the **developer-facing** docs that track the code (build, architecture, APIs,
hardware integration). User-facing how-tos live in the
[project wiki](https://github.com/stratux/stratux/wiki) — see
[the main README](../README.md#docs-in-repository-vs-in-wiki) for the rationale of that split.

## Start here

- **[architecture.md](architecture.md)** — what the daemon is, the three signal-source
  patterns, fusion and output, the web UI. Read this first.
- **[building.md](building.md)** — build targets, CI/release workflows, repo organization, and
  the OTA update process.
- **[dev-setup.md](dev-setup.md)** — setting up a development environment (remote on a Pi, or
  local Linux).

## Interfaces (for EFB / app / tool developers)

- **[integration/README.md](integration/README.md)** — the transport map (GDL90, FLARM/NMEA,
  X-Plane, CoT) and the `Capability` routing bitmask. Start here for output integration.
  - [integration/gdl90.md](integration/gdl90.md) — GDL90 over UDP, recognizing Stratux, sleep
    mode, traffic lifecycle, ForeFlight specifics.
  - [integration/other-transports.md](integration/other-transports.md) — FLARM/NMEA
    (TCP/UDP/serial/BLE), X-Plane, Cursor-on-Target.
  - [integration/nmea-navigation-output.md](integration/nmea-navigation-output.md) — spec
    (proposed): autopilot NMEA for an external HSI (`$GPRMB`/`$GPBOD`/`$PGRMH` VNAV).
  - [integration/pgrmh-format.md](integration/pgrmh-format.md) — `$PGRMH` wire format:
    fields, encoding, null rules, test vectors, reference encoder.
  - [integration/slave-nmea-display-format.md](integration/slave-nmea-display-format.md) —
    `$RBATT`/`$RBAIR`, the attitude and air data RB-01 sends a slave display (RB-09); what
    its `RB-SERIAL` input reads from a node: `$RBEMS`/`$RBCYL` as EMS data, `$RBDIA` as alerts.
  - [tech-debt/rbcmd-commands.md](tech-debt/rbcmd-commands.md) — `$RBCMD`, commands to RB
    devices: what each class can do wrong, and the decisions taken. The command table itself is in
    rb-platform `docs/remote-commands.md`.
  - [tech-debt/magnetometer-setup.md](tech-debt/magnetometer-setup.md) — magnetometer:
    calibration state, axis discovery, settings page (plan, steps 1 to 3 and 6 built)
  - [tech-debt/rbcmd-plan.md](tech-debt/rbcmd-plan.md) — the plan to send `$RBCMD` from RB-01:
    the hello `$RBDSP`, any configured port, a JSON catalogue, custom commands, confirmation, answers.
- **[http-api.md](http-api.md)** — the full HTTP + WebSocket JSON API.
- **[settings-reference.md](settings-reference.md)** — every `stratux.conf` / `/getSettings`
  field.
- **[tech-debt/top-bottom-bars.md](tech-debt/top-bottom-bars.md#changing-the-top-bar)** — the
  RB-01 top and bottom bars; how to hide, show, reorder or add top bar slots, per unit or in
  the code.
- **[v-speeds.md](v-speeds.md)** — the V-speeds of `aircraft.json` (`vSpeeds`): their letters on the speed gauge, the speed tapes and the
  synthetic view, the arcs made from them, and what they do not say on a ground speed.
- **[projected-path.md](projected-path.md)** — the projected paths of the own aircraft (map) and of the traffic (map and radar): what a line says, when it is
  not there, its setting and its limits.
- **[glide-range.md](glide-range.md)** — the glide range on the RB-01 map and synthetic view:
  the `bestGlide` parameters in `aircraft.json`, the `glideRange` curtain style in
  `synthview.json`, how the reachable area is computed over terrain and wind, and what is not
  modelled.
- **[flight-path-marker.md](flight-path-marker.md)** — the flight path marker on the RB-01
  attitude plate and synthetic view, the speed and altitude trend vectors, and the pitch
  ladder: sources, scale, limits, gates, the `flightPathMarker` setting in `synthview.json`.
- **[attitude-rendering.md](attitude-rendering.md)** — how the RB-01 attitude is drawn:
  vector roll scale and symbols, compositor layers, measured frame cost, contrast, and the
  open sky/ground pointer choice.
- **[performance/README.md](performance/README.md)** — the RB-01 aircraft performance KPIs
  (cruise, attitude, climb, engine, fuel, density, icing): the engine, `performance.json`,
  training from flight logs, and how closed-source algorithms plug in.
- **[synthview-traffic-tubes.md](synthview-traffic-tubes.md)** — the vertical tube and the
  predicted path (speed, track and vertical speed) of every aircraft on the synthetic view,
  the `projection` setting in `synthview.json`, traffic altitude reference and scene scale.
- **[terrain-elevations.md](terrain-elevations.md)** — the `elevations.json` terrain grid
  behind synthetic vision: format, grid geometry, how the HMI reads it, known gaps, and a
  proposed water layer.

## Hardware

- **[hardware/README.md](hardware/README.md)** — overview + the udev-recognized USB device
  table.
  - [hardware/sdr-and-bands.md](hardware/sdr-and-bands.md) — RTL-SDR dongles and band
    assignment.
  - [hardware/gps.md](hardware/gps.md) — GPS/GNSS receivers.
  - [hardware/gps-authenticity.md](hardware/gps-authenticity.md) — how to identify a u-blox
    receiver and spot a clone chip, with the RB-01 reference unit as an example.
  - [hardware/sensors.md](hardware/sensors.md) — barometric and IMU/AHRS sensors.
  - [hardware/supported-sensor-chips.md](hardware/supported-sensor-chips.md) — every supported chip,
    its address and detection order.
  - [hardware/nvme-boot.md](hardware/nvme-boot.md) — booting from an NVMe drive.
  - [hardware/ogn-ais-receivers.md](hardware/ogn-ais-receivers.md) — OGN trackers (RX/TX),
    AIS, and external ADS-B receivers (Ping/Pong/UATRadio).
  - [hardware/power-budget.md](hardware/power-budget.md) — measured current of an RB-01 +
    RB-06 installation and the per-device budget, for sizing supplies and fuses.

## Tech debt

Point-in-time audits tracking cleanup backlogs. Findings are candidates, not commitments —
re-verify before acting.

### Solved, or mostly (re-checked 2026-12-29)

"Solved" means in the code and the tests. Several items still need the bench or a flight: the
status line of each document says so.

| Debt | State |
|---|---|
| [SVG-TO-DIV-MIGRATION.md](tech-debt/SVG-TO-DIV-MIGRATION.md) | Solved: RB-01 no longer uses SVG.js |
| [ota-model-url.md](tech-debt/ota-model-url.md) | Solved in the daemon (#305); mind the order of the release |
| [voice-ptt-availability.md](tech-debt/voice-ptt-availability.md) | Solved, not tried on a unit |
| [glideslope-reception.md](tech-debt/glideslope-reception.md) | Built in `rb-vor` and on the plate; no real glideslope decoded yet |
| [rb02-compass-port.md](tech-debt/rb02-compass-port.md) | Built in rb-esp |
| [modernization.md](tech-debt/modernization.md) | Dependencies, toolchain, Trixie and CI tests solved; AngularJS, Go clean-up and scripts open |
| [voice-off-alert-sound.md](tech-debt/voice-off-alert-sound.md) | Solved except a crashed rbvoice |
| [top-bottom-bars.md](tech-debt/top-bottom-bars.md) | Phase 1 built, roadmap open |
| [ota-improvements.md](tech-debt/ota-improvements.md) | Version and confirmation on the page done; rollback, progress, signature open |

### All documents

- **[tech-debt/modernization.md](tech-debt/modernization.md)** — outdated dependencies,
  deprecated language/stdlib usage, EOL frameworks (AngularJS), and aging build/CI/packaging
  tooling: what is solved since June 2026 and the backlog that is left.
- **[tech-debt/usb-firmware-update.md](tech-debt/usb-firmware-update.md)** — plan to update the
  firmware of RB-02 and RB-11 devices over USB from the OTA page, and the roadmap: cloud
  download, two partitions, signed images, Wi-Fi. §12: an RB-11 updated by hand from
  RB-Cloud (built 2026-12-28); the rest is not built.
- **[tech-debt/display-data-age.md](tech-debt/display-data-age.md)** — future work: the RB-01
  pages check the age of the attitude and the GPS themselves, as they do for the barometer.
- **[tech-debt/flight-log-write.md](tech-debt/flight-log-write.md)** — two faults in how the
  flight log is written: a list without a lock, and rows outside the transaction.
- **[tech-debt/traffic-lost-flarm-position.md](tech-debt/traffic-lost-flarm-position.md)** —
  future work: an aircraft whose position is lost while its transponder is still heard is
  missing for up to about a minute.
- **[tech-debt/stratux-interface-map-traffic-age.md](tech-debt/stratux-interface-map-traffic-age.md)** —
  to discuss with the teams: the map of the original Stratux interface draws lost traffic as current.
- **[tech-debt/stratux-interface-route-time.md](tech-debt/stratux-interface-route-time.md)** —
  to discuss with the teams: its times to waypoints and airfields are 1.85 times too long.
- **[tech-debt/helicopter-hover.md](tech-debt/helicopter-hover.md)** — known limit: functions that take
  a low ground speed for "on the ground" are wrong in a hover.
- **[tech-debt/dead-code.md](tech-debt/dead-code.md)** — functions, types, and fields that are
  defined but never referenced.
- **[tech-debt/avionics-standards-open-source.md](tech-debt/avionics-standards-open-source.md)** —
  avionics standards against the open-source model: pros and cons, what the NORSEE / CS-STAN /
  ASTM routes actually say, licence and EU product-law debts, precedents and literature.
- **[tech-debt/ALERTS-NAVIGATION-UI-PROPOSAL.md](tech-debt/ALERTS-NAVIGATION-UI-PROPOSAL.md)** —
  proposed alert popups and navigation panel for the 480×480 round and 1280×800 displays, by
  touch and external keypad, with mockups on the real HMI, competitor review and phased plan.
- **[tech-debt/day-night-mode.md](tech-debt/day-night-mode.md)** — day/night on the RB-01
  display: measured light per page, why a night overlay and not a light theme, where the state
  belongs, design, risks and tests. Parked by the owner, not built.
- **[tech-debt/keypad-page-navigation.md](tech-debt/keypad-page-navigation.md)** — plan for
  operating every RB-01 page with the three keypad functions (previous, tap, next): page
  inventory, what works today, per-page proposal and highlight, priorities, costs and tests.
- **[tech-debt/connected-displays.md](tech-debt/connected-displays.md)** — plan: each display
  sends a heartbeat, `GET /display` lists them, a name field in Settings, and an addon page that
  sends a key or a page to one display. Built 2026-12-28, not on the bench.
- **[tech-debt/radio-active-status.md](tech-debt/radio-active-status.md)** — the radio plate's
  ACTIVE shows the command, not the radio, and a dead receiver stays on its plate as if alive.
- **[tech-debt/krt2-remote-interface.md](tech-debt/krt2-remote-interface.md)** — KRT2: the
  serial reader, the full command set, a KRT2 addon, VOL/SQ sync from the radio plate and
  the VOX UI; also an `NMEA` radio bug that writes to the GPS port.
- **[tech-debt/autopilot-terrain-agl.md](tech-debt/autopilot-terrain-agl.md)** — proposal: the
  autopilot's height limits today, route and ending points, and a terrain floor along the
  whole path.
- **[tech-debt/terrain-alerts.md](tech-debt/terrain-alerts.md)** — spoken terrain alerts:
  the requirements (TER-nnn), what step 1 in `main/terrain.go` builds and leaves out, and how
  it was checked against recorded flights and the real daemon.
- **[tech-debt/voice-alerts.md](tech-debt/voice-alerts.md)** — voice callouts and engine
  limit alerts on the existing alert system, owner's decisions of 2026-12-09: Piper voices
  per alert row, every callout an rbvoice rule (BANK, OVERSPEED, LOWSPEED, ALTSEL) with its
  probes in `main/ems.go`, spoken once on entering a colour, not in the EMS table.
- **[tech-debt/flight-20261212/](tech-debt/flight-20261212/README.md)** — what is still open
  from the 2026-12-12 flights on RB-02/EFIS attitude, re-checked 2026-12-24: EFIS heading used
  while wrong, RB-02 cross-check and return, feed gaps, source alert texts, port-4 VOR dongle,
  FLARM inputs, log hygiene, and the flight checks of what was built.
- **[tech-debt/daemon-alert-speaker.md](tech-debt/daemon-alert-speaker.md)** — the Pi's own
  alert speaker (`Audio_Enabled`): always English, ignores the display flags, no queue; left
  as it is.
- **[tech-debt/voice-off-alert-sound.md](tech-debt/voice-off-alert-sound.md)** — safety: the
  display plays the sound of an alert unless the bridge key `voice_tts` says that rbvoice speaks it
  (built); open: an rbvoice that crashes.
- **[tech-debt/voice-ptt-availability.md](tech-debt/voice-ptt-availability.md)** — push to
  talk is red and does nothing when voice recognition is off or rbvoice is not there, and the top
  bar reads `INOP` when it is off (RBP-001-30, built).
- **[tech-debt/glide-landable-fields.md](tech-debt/glide-landable-fields.md)** — landable
  fields for glide help: what `db.airfields.json` holds (measured), the gaps, candidate
  sources and licences, how data would get in, filters, and the recommended order.
- **[tech-debt/airfield-database-sources.md](tech-debt/airfield-database-sources.md)** —
  online sources to keep the airfield database up to date (OurAirports, openAIP, open
  flightmaps, OSM, ENAC, EAD), their licences, today's file against OurAirports (measured), and
  how updates would reach the aircraft.
- **[tech-debt/icing-alerts.md](tech-debt/icing-alerts.md)** — icing advisories: the owner's
  decisions, what `main/icing.go` builds (dew point, carb-icing chart %, airframe icing %),
  what the sensors cannot detect, and the open steps (replay, spoken warnings, pitot icing).
- **[tech-debt/metar-taf.md](tech-debt/metar-taf.md)** — METAR and TAF plan: the weather
  addon (nearby, search, decode), the narrow `/wx/*` proxy to aviationweather.gov, the OAT
  ground check against the nearest METAR, and the `wx_*` float bridge keys the page posts to SQLite; built 2026-12-09 (decoder and OAT check in the addon JavaScript), not yet on the bench.
- **[tech-debt/glideslope-reception.md](tech-debt/glideslope-reception.md)** — the glideslope
  is built in `rb-vor` and on the VOR plate; open: a real signal and a dead receiver.
- **[tech-debt/voice-switchboard-trim-flaps.md](tech-debt/voice-switchboard-trim-flaps.md)** —
  trim and flaps by voice through the switchboard: what must confirm and limit the action, and
  what is missing in rbvoice and here.
- **[tech-debt/legacy-settings-trixie.md](tech-debt/legacy-settings-trixie.md)** — the legacy
  Stratux settings that act on the operating system (Wi-Fi, updates, overlay, logs, fan): script
  invoked, whether it works on Raspberry Pi OS Trixie, and the cost of migrating it.
- **[tech-debt/legacy-settings-migration.md](tech-debt/legacy-settings-migration.md)** — the plan
  to migrate them: `overlayctl` wrapper, NetworkManager, internet passthrough, static IPs, update
  upload, with costs and acceptance checks.
- **[tech-debt/internet-passthrough.md](tech-debt/internet-passthrough.md)** — internet
  passthrough Yes/No: the `rb-internet-passthrough.sh` step built so far, and what is missing.
- **[tech-debt/upstream-pr-fixes.md](tech-debt/upstream-pr-fixes.md)** — to do soon: four fixes
  from the open Stratux pull requests (Ping/Pong empty line, safe settings save, SoftRF echoes,
  BLE write channel for XCSoar), and why the rest is not merged.
- **[tech-debt/dynon-d180-ems.md](tech-debt/dynon-d180-ems.md)** — plan: engine data from a Dynon
  FlightDEK-D180 over RS-232: frame format, wiring, the work, open questions. Replaces the
  removed `EMSDrivers/` prototype.
- **[tech-debt/gnss-backup-rb-serial.md](tech-debt/gnss-backup-rb-serial.md)** — the GNSS of
  the `RB-SERIAL` device (RB-11) as a backup when RB-01's own GPS has no fix: the design. Not flown.
- **[tech-debt/attitude-source-priority.md](tech-debt/attitude-source-priority.md)** — attitude and
  barometer fail-over between INTERNAL, NETWORK and RB-SERIAL. Built, not flown.
- **[tech-debt/sensor-quorum.md](tech-debt/sensor-quorum.md)** — comparing the sources, isolating the
  wrong one. Phases 1 to 4 built, not flown.
- **[tech-debt/gnss-diagnostics.md](tech-debt/gnss-diagnostics.md)** — jamming, antenna and RAIM from
  the u-blox receiver. Phase 1 built; dual frequency needs another receiver.
- **[tech-debt/radar-altimeter.md](tech-debt/radar-altimeter.md)** — height callouts and the pattern
  view with the `rb-radar-altimeter` addon. Built; the sensor is not chosen.
- **[tech-debt/spoken-callouts.md](tech-debt/spoken-callouts.md)** — bank, speed and selected altitude
  callouts: built; 500/1000 ft AGL not built.
- **[tech-debt/hsi-autopilot-ux.md](tech-debt/hsi-autopilot-ux.md)** — the HSI and the autopilot page:
  phase Z (correctness) built; layout and pilot engagement are proposals.
- **[tech-debt/sensor-chip-support.md](tech-debt/sensor-chip-support.md)** — the sensor chips evaluated,
  built and postponed.
- **[tech-debt/nmea-serial-out-bandwidth.md](tech-debt/nmea-serial-out-bandwidth.md)** — what fits on a
  9600 baud NMEA output.
- **[tech-debt/cloud-upload-selection.md](tech-debt/cloud-upload-selection.md)** — which flights go to
  RB-Cloud: the switch per flight is built, deleting from the cloud is not.
- **[tech-debt/cloud-flight-alerts-analysis.md](tech-debt/cloud-flight-alerts-analysis.md)** — the alerts
  of a flight in RB-Cloud: logged by the daemon, the cloud side is not built.
- **[tech-debt/ota-improvements.md](tech-debt/ota-improvements.md)** — the OTA update: rollback, progress,
  signature. Open. **[tech-debt/ota-model-url.md](tech-debt/ota-model-url.md)** — the product model in the URLs.
- **[tech-debt/display-backlight.md](tech-debt/display-backlight.md)** — a script that sets the backlight in
  percent. Not built.
- **[tech-debt/pre-installation-measurements.md](tech-debt/pre-installation-measurements.md)** — bench
  procedure and pass criteria; the limits are not measured yet.
- **[tech-debt/wifi-settings-trixie.md](tech-debt/wifi-settings-trixie.md)** — why the legacy Wi-Fi settings
  do not change the RB-01 access point.
- **[tech-debt/rb02-compass-port.md](tech-debt/rb02-compass-port.md)** — the magnetic compass of the RB-02,
  built in rb-esp.
- **[tech-debt/synthview-terrain-rendering.md](tech-debt/synthview-terrain-rendering.md)** — the terrain of
  the synthetic view. Built.
- **[tech-debt/synthview-aircraft-models.md](tech-debt/synthview-aircraft-models.md)** — low-poly aircraft
  models: tools and renders committed, the models are not in the repository.
- **[tech-debt/SVG-TO-DIV-MIGRATION.md](tech-debt/SVG-TO-DIV-MIGRATION.md)** — the plan that removed SVG.js
  from RB-01. Done.
- **[tech-debt/shipped-defaults.md](tech-debt/shipped-defaults.md)** — defaults in the code that
  disagree with "every feature shipped enabled" in the 2.4.1 image.
- **[tech-debt/hobbs-provisional-landing.md](tech-debt/hobbs-provisional-landing.md)** — after a
  touch-and-go and a power cut, the logbook file can keep a landing that was not one: when it
  happens, options, acceptance criteria. Not built.

## Certification

- **[certification/roadmap.md](certification/roadmap.md)** — ordered plan (easiest first) to
  bring RB-01 under DO-178C / ED-12C and the related standards (DO-160, DO-330, DO-200B,
  DO-326A, ARP4761), with the reality check on the current stack and the recommended
  NORSEE / CS-STAN target.
- **[certification/scmp.md](certification/scmp.md)** — configuration management plan:
  how items are identified (version, build id, hashes), change control, archive, load
  control; pending actions listed.
- **[certification/development-process.md](certification/development-process.md)** — how
  every change is made, committed and released: issue first, one commit per step
  (requirements, implementation, tests), the `make check` gate per commit, the local
  suites, hardware check, release and OTA.
- **[certification/provenance.md](certification/provenance.md)** — every prebuilt binary and
  vendored library with version, origin, licence and SHA-256; verified by `make check`.
- **[certification/attitude-as396b.md](certification/attitude-as396b.md)** — our attitude against the limits of
  SAE AS396B (TSO-C4c, ETSO-C4c), by simulation, and what does not meet them.
- **[certification/installer-checklist.md](certification/installer-checklist.md)** — what the installer checks and records:
  hazards, electrical load, interference, cooling (AC 43.13-2C).
- **[certification/fha.md](certification/fha.md)** — preliminary functional hazard
  assessment: installation assumptions, failure conditions and proposed DAL per function.
- **[certification/standards/requirements.md](certification/standards/requirements.md)** —
  the requirements standard: identifier scheme, required fields, phrasing rules, derived
  requirements, traceability and the review checklist. Read it before touching
  [`requirements/`](../requirements/).
- **[../requirements/](../requirements/)** — the system and software high-level
  requirements themselves, with `scripts/trace.py` enforcing the trace both ways from
  `make check`.
- **[certification/agent-tasks.md](certification/agent-tasks.md)** — the open roadmap
  items rewritten as self-contained briefs a coding agent can execute in this checkout,
  each graded by whether an agent can finish it alone, needs a human decision first, or is
  not agent work at all.
- **[certification/hardware/platform-assessment.md](certification/hardware/platform-assessment.md)**
  — how the standards treat a COTS board, the Raspberry Pi 5 compliance fact sheet, the
  derogation register (12 findings with the clause that carries each), and a graded
  reference table of ARM64 alternatives compatible with the RB-01.

## Product

- **[product/competitor-features.md](product/competitor-features.md)** — RB-01 against
  Garmin G3X Touch, Dynon SkyView HDX, MGL iEFIS, Kanardia Nesis and Stratux: parity list,
  gap and differentiator matrix, and the ranked implementation priorities.

- **[product/sensor-quorum-pilot.md](product/sensor-quorum-pilot.md)** — the sensor comparison,
  explained for pilots.

## Doc conventions

- Keep these docs in sync with the code in the same PR — they are reviewed alongside code
  changes.
- Cite code by package/file where it helps (`main/sdr.go`, `main/traffic.go`, …) rather than
  pinning line numbers that drift.
- User how-tos and buyer's-guide content belong in the wiki; cross-link instead of
  duplicating.
