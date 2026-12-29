# Modernization Audit

This document records opportunities to modernize the stratux codebase: outdated
dependencies, deprecated language/stdlib usage, end-of-life frameworks, and aging
build/CI/packaging tooling. It is a companion to the [dead-code audit](dead-code.md).

The audit was produced by reference analysis (repo-wide grep, reading the manifests
and build files) cross-checked against upstream release pages and published security
advisories. Line-number citations are snapshot anchors and will drift.

First written 2026-06-08. **Re-checked against the tree on 2026-12-29: the dependency, toolchain
and Trixie parts are solved, the rest is open.** The upstream "latest" versions were not looked up
again.

| Part | State 2026-12-29 |
| --- | --- |
| Go dependencies and the known CVEs in them | ✅ solved |
| Go toolchain, Dockerfile Go, Debian Trixie | ✅ solved |
| Tests and `go vet` in CI | ✅ solved (`make check`) |
| Serial libraries | ✅ solved |
| SVG.js in RB-01 | ✅ solved |
| Go source clean-up | open, and grown |
| `govulncheck`, Dependabot | open |
| AngularJS and the legacy web libraries | open |
| `dump978` C fixes | open, lower risk than first written |
| Scripts, Python 2, packaging | open |

## Priority legend

| Tier | Meaning |
| --- | --- |
| 🔴 Security | Known CVE or EOL software with unpatched advisories — address first. |
| 🟢 Quick win | Low risk, mechanical or self-contained; high ROI. |
| 🟡 Needs care | API-breaking, cgo, or hardware-dependent — test before/after. |
| 🔵 Strategic | Large effort; plan as its own project. |

---

## 🔴 Security-critical

| Item | Where | Issue | Tier |
| --- | --- | --- | --- |
| AngularJS 1.4.6 | `web/maui/js/angular*.js`, `web/RB-01/maui/js/angular*.js` | EOL since Dec 2021; multiple unpatched CVEs (XSS/template injection, ReDoS, sanitizer bypass incl. CVE-2025-0716). Mitigated in practice by device-local Wi-Fi serving, but unambiguously past EOL. Strategic remediation — see Frontend. | 🔴 / 🔵 |
| Buffer overflow on RF-derived text | `dump978/uat_decode.c`, `decode_dlac()` and the text product (`strcpy` into `report_buf[1024]`) | `decode_dlac()` writes into a 1024-byte buffer with no bound, and a tab code expands to as many as 63 spaces, so a crafted frame can overrun it. **Not on the unit:** `make lib` does not compile this file into `libdump978.so`; it is only in the command-line tools (`uat2text`, `uat2json`, …), which `make all` does not build. Found by reading, not reproduced. | 🟢 |

✅ Solved: `golang.org/x/net` (v0.61.0), `golang.org/x/text` (v0.43.0) and
`google.golang.org/protobuf` (v1.36.12) are past the versions that fixed the CVEs listed here in
June.

`govulncheck` is not currently run anywhere. Installing it
(`go install golang.org/x/vuln/cmd/govulncheck@latest`) and wiring it into CI would
give call-graph-aware confirmation of which advisories are actually reachable.

---

## Go dependencies & toolchain

✅ **Solved.** `go.mod` declares `go 1.27`, and every upgrade the first audit listed is in:

| Module | June 2026 | Now |
| --- | --- | --- |
| `golang.org/x/net` / `x/text` / `x/sys` | v0.1.0 / v0.4.0 / v0.11.0 | v0.61.0 / v0.43.0 / v0.49.0 |
| `prometheus/client_golang` | v1.10.0 | v1.25.0 (dropped `golang/protobuf` and `golang_protobuf_extensions`) |
| `mattn/go-sqlite3` | v1.14.6 | v1.14.52 |
| `tinygo.org/x/bluetooth` | v0.10.0 | v0.16.0 |
| `BertoldVdb/go-ais` / `adrianmo/go-nmea` | v0.1.0 / v1.3.0 | v0.4.0 / v1.11.0 |
| `gonum.org/v1/plot` | v0.9.0 | v0.17.0 |
| `stianeikeland/go-rpio/v4` | pseudo-version | v4.6.0 |
| `gorilla/websocket`, `logrus`, `go-humanize`, `glog` | v1.4.2, v1.9.3, v1.0.0, 2016 | v1.5.3, v1.10.2, v1.1.0, v1.2.5 |

Dependencies with no newer upstream (custom, forked or abandoned): `jpoirier/gortlsdr`,
`kellydunn/golang-geo`, `felixge/pidctrl`, `gansidui/geohash`, `kidoman/embd`. `goflying` and
`serial` are now the project's own forks (`xiaprojects/`).

### Three serial libraries (consolidation)

✅ Consolidated onto one library, now the fork `xiaprojects/serial`; `tarm/serial` and `uavionix/serial` are no longer used.

- `uavionix/serial` was identical to `stratux/serial` minus `ClearRTS()` (used by Pong).
- Both forks branched from a pre-2018 `tarm/serial` to keep cgo POSIX code off Linux, where it capped
  baud rates (Pong runs at 3 Mbaud). Upstream `tarm/serial` fixed this later, so that reason is gone.
- Behavioral gap vs. `tarm/serial`: the fork returned `(nil, nil)` for an unrecognized baud rate
  (tarm returns an error), and `Flush()`/`ClearRTS()` returned a non-nil `errno 0` on success.
  User-configurable bauds (serial output, `GpsManualTargetBaud`) can hit the first case. Fixed in
  `stratux/serial` e864308 (unknown baud now returns an error; both calls return `nil` on success).

### Toolchain

✅ **Solved.** The Dockerfile is on `debian:trixie` and installs a checksum-pinned Go 1.27.3 from go.dev
with `GOTOOLCHAIN=local`. CI builds in that container, so its Go is the pinned one.

---

## Go source modernization

Language/stdlib idiom opportunities in `main/`, `common/`, `uatparse/`, `godump978/`,
`sensors/`, `ogn/` (test files and vendored C excluded). These are independent of the
dependency bumps above.

**Open.** The `go` directive no longer waits for any of these.

### Mechanical / safe

| Change | Count 2026-12-29 | Notes |
| --- | --- | --- |
| `io/ioutil` → `os`/`io` | 12 files (6 in June) | Deprecated since Go 1.16. `ReadFile`/`WriteFile`/`ReadAll`/`Discard` are renames; `ReadDir` needs a follow-up (`os.ReadDir` returns `[]os.DirEntry`). |
| `interface{}` → `any` | 80 lines (25 in June) | `gofmt -r 'interface{} -> any'` handles it. |
| Remove `IMin`/`IMax` | 2 funcs, `common/equations.go` | No production caller; a unit test uses them. |
| `golang.org/x/exp/slices` → stdlib `slices` | 1 import, `main/trace.go` | The only x/exp import in the tree. |
| Remove redundant legacy build tag | 1 line, `test/uat_read.go:2` | The file already has `//go:build`. |

### Needs judgment

| Change | Where | Notes |
| --- | --- | --- |
| Loop-variable capture | `main/gps.go`, the tracker detection | ✅ Solved by the `go 1.27` directive: since Go 1.22 each iteration has its own variable. |
| Error wrapping | `main/sensors.go:493`, `main/datalog.go:409` | The 2 `fmt.Errorf` calls don't use `%w`; `errors.Is`/`errors.As` are used nowhere. Low value since these errors aren't inspected downstream. Optional. |

### Checked and clean (no action)

`rand.Seed` (none — one benign `rand.Int()`), `strings.Title` (none), `time.Now().Sub`
(none — all `.Sub` calls are on stored timestamps), `os.Setenv` (none), `panic`/`recover`
(only intentional deferred guards + standalone test tools). No other `// +build` lines.

---

## Frontend / web UI

All assets are hand-vendored committed `.min.js` (plus full copies); there is **no build
tooling** (no `package.json`, `bower.json`, webpack/gulp). `web/Makefile` only `cp`s files
and stamps the appcache. `web/index.html` loads ~15 separate `<script>` tags with a literal
`<!-- TODO: combine and minify -->`.

### Library inventory

| Library | Vendored | Latest | Status | Tier |
| --- | --- | --- | --- | --- |
| AngularJS | 1.4.6 (2015) | 1.8.3 (final 1.x) | **EOL Dec 2021**, unpatched CVEs | 🔴🔵 |
| angular-ui-router | 0.2.15 | 1.0.x (`@uirouter/angularjs`) | Deprecated; dies with AngularJS | 🔵 |
| mobile-angular-ui (bundles Bootstrap 3) | ~1.x | 1.3.3 (2016) | Unmaintained ~10 yrs; Bootstrap 3 also EOL | 🔵 |
| OpenLayers (`ol.js`) | ~6.x (2021) | 10.x | Behind, self-contained, no critical CVEs | 🟢 |
| ol-mapbox-style (`olms.js`) | OL6-era | tracks OL 10 | Pairs with OL | 🟢 |
| ol-layerswitcher | OL6-era | 4.x | Pairs with OL | 🟢 |
| svg.js (legacy UI only) | 2.7.1 | 3.2.5 | One major behind; renders AHRS gauges in the legacy `web/` UI only. RB-01 no longer uses svg.js (replaced by DIV instruments, see SVG-TO-DIV-MIGRATION.md) | 🟢 |
| NoSleep.js | 0.5.0 | 0.12.0 | Behind; replaceable by native Screen Wake Lock API | 🟢 |
| add-to-homescreen (cubiq) | archived build | — | Repo archived Feb 2019; obsolete | 🟢 |
| jQuery | not present | — | Only jqLite refs inside angular.js | — |

CSS: Bootstrap 3 (via mobile-angular-ui). Icons: Font Awesome v4-era.

### AngularJS embedding

Deeply embedded — it is the core of the UI: **11 controllers** (June count, one per screen/plate),
**10 custom directives** (input validators in `settings.js`), ui-router routing in `main.js`,
~300+ `ng-*` directive uses across the HTML plates, ~4,500 LOC of `$scope`/`$http`/`$interval`-coupled
app JS. The two interactive non-Angular pieces — svg.js (AHRS gauges, `plates/js/ahrs.js`; legacy `web/` UI only, RB-01 no longer uses svg.js) and
OpenLayers (map/radar) — are framework-independent and would survive a migration unchanged.

Options: (A) bridge to a patched AngularJS 1.8.3 build — small/medium; (B) migrate to a modern
framework (Vue/Svelte/React + Vite) — large→very-large; (C) vanilla JS / Web Components — large.

### PWA / mobile cruft (removable)

Legacy AppCache (`<html manifest="stratux.appcache">` — removed from modern browsers, no
service worker, no `manifest.json` in the legacy UI; RB-01 has one), archived add-to-homescreen, and many pre-iPhone-6
`apple-touch-startup-image` splash tags.

### Frontend quick wins

1. Bump OpenLayers + olms + ol-layerswitcher to current majors (only `map.js`/`radar.js` consume them).
2. Bump svg.js 2.7.1 → 3.2.5 (legacy `web/` UI only, via `plates/js/ahrs.js`; RB-01 no longer uses svg.js; reconcile minor v3 API changes).
3. Replace NoSleep.js with the native Screen Wake Lock API (single call site in `gps.js`).
4. Remove dead PWA cruft; if PWA install is wanted, add a real `manifest.json` + minimal service worker.

---

## Build / CI/CD / Docker / packaging

### GitHub Actions

Both workflows run on `ubuntu-24.04-arm` (native arm64).

✅ Solved: CI runs `make check` in the build container (`go vet`, `go test`, `gofmt` on the leaf
packages, the hash check and the requirements trace) next to `make ddpkg`, with the pinned Go of
the Dockerfile, so `setup-go` is not needed.

Open:

- **No `.github/dependabot.yml` or renovate config** — for `gomod`, `github-actions`, `docker` and submodules.
- **No security scanning** — add `govulncheck` (and consider CodeQL).
- **No `golangci-lint`**, and `.vscode/settings.json` sets `go.lintFlags: ["--disable-all"]`.
- **No amd64 job** — the amd64 path of the Makefile is not exercised in CI.
- `ci.yml` uses `actions/checkout@v4` in the `check` job and `@v7` in the `build` job.

### Dockerfile (dev/build container)

✅ Solved: pinned Go, one `RUN` layer for the packages, and `librtlsdr` from Debian instead of unchecked
`.deb` downloads.

Open:

1. arm64 only (the Go archive, and `platform: linux/arm64/v8` in `docker-compose.yaml`).
   Parameterize via `TARGETARCH` or document the constraint.
2. No `--no-install-recommends` and no apt cache cleanup.
3. `FROM debian:trixie` is a floating tag; `docs/certification/scmp.md` tracks pinning it by digest.
4. `NOPASSWD: ALL` sudoers for the build user — acceptable for a throwaway container, but noted.

`docker-compose.yaml` / `docker_run.sh` are otherwise modern (host UID/GID, GOCACHE set).

### Makefile / image build / packaging

- **Makefile:** several targets not declared `.PHONY` (`all`, `clean`, `install`, …); `xrtlais` does a non-idempotent `sed -i` into the rtl-ais submodule's Makefile on every build (dirties the submodule tree, mitigated by `ignore = dirty`). No deprecated `go get` install antipattern present.
- **Stale VSCode configs:** `.vscode/tasks.json` and `launch.json` reference the non-existent `gen_gdl90` target/binary — renamed to `stratuxrun`.
- **Pi image build:** ✅ the pi-gen submodule is on Trixie (2026-09). Open: `wget` of `.deb`s and of WiringPi with no checksum, `pip install --break-system-packages esptool` (a venv would be cleaner), one `make -j8` left in `image_build/stage2/10-stratux/01-run.sh`.
- **Debian packaging:** hand-rolled `dpkg-deb` (only a `control.dpkg` template; no `debian/rules`, `changelog`, or debhelper-compat). Functional but non-standard; migrating to debhelper would add changelog/versioning/lintian for free — large, low-urgency. systemd units are basically modern; minor: `ExecStopPost=/usr/bin/killall` is blunt, `StandardOutput=null` discards logs, no hardening directives.

---

## Native C / submodules / scripts

### Submodules

| Name | Path | Upstream | Pin (date) | Health |
| --- | --- | --- | --- | --- |
| dump1090 | `dump1090/` | flightaware/dump1090 | v11.1 + 13 (2026-11) | Follows the `dev` branch. |
| rtl-ais | `rtl-ais/` | mik3y/rtl-ais (fork) | 2021-01 | At the fork's HEAD, but the fork is dormant. Consider migrating the submodule URL to the maintained `dgiardini/rtl-ais` origin (confirm the `-k` TCP-streaming feature exists there first). 🟡 |
| ogn-tracker | `ogn/ogn-tracker/` | pjalocha/ogn-tracker | 2026-02 | Fresh. |
| pi-gen | `image_build/pi-gen/` | RPi-Distro/pi-gen | 2026-09 (Trixie) | ✅ Moved to Trixie. |

`dump978/` is **vendored in-tree** (not a submodule); upstream `mutability/dump978` is itself
deprecated (superseded by `flightaware/dump978-fa`), but a wholesale swap is out of scope —
keep the vendored copy and apply the targeted fixes below.

### C code (dump978)

- **`uat_decode.c`**: bound `decode_dlac()` and the copies into `report_buf` (see the security table). Command-line tools only.
- `uat2json.c:167-169` two `strcpy` into `char[9]` fields — currently size-matched and bounded, but fragile; prefer `snprintf`/bounded `memcpy`. (`:169` copies the callsign field into `squawk` intentionally — worth a comment.)
- **Makefile hardening (cheap):** `CFLAGS = -O2 -Wall -Werror -Ifec` has no `-std=` (pin `-std=gnu11`), no `-Wextra`, no `-D_FORTIFY_SOURCE=2 -fstack-protector-strong`. The `lib:` target duplicates flags rather than reusing `CFLAGS`.
- No `gets`/`sprintf`/`system`/`popen` found. `fec/` (KA9Q Reed-Solomon) is clean — leave it.

### Python (Py3 compatibility)

| File | Verdict | Issues |
| --- | --- | --- |
| `dump978/plot_nexrad.py` | **Py2 only — broken on Py3** | `print` statements, `xrange`, Py2 cairo API. Auxiliary NEXRAD tool, not on the runtime path. Port or remove. |
| `scripts/download_osm_tiles.py` | **Py3-clean** | Runs on 3.12+. Minor: unused `subdomain` var. |
| `test/screen/screen.py` | **Py2 only — broken on Py3** | `import urllib2`, `print x`, `from daemon import runner`. OLED status-display tool. Port or remove. |

### Shell scripts (sampled)

All in-tree scripts are `#!/bin/bash` (so bashisms are legitimate). Common patterns:

- **Missing `set -euo pipefail`** (most prevalent). The firmware flashers (`ogn`/`softrf` `install-*-firmware-pi.sh`) have no error handling — they `systemctl start stratux` even if `esptool.py` fails mid-flash. Add `set -e` + an esptool exit-code check there first.
- `cli.sh` has **no shebang** (first line is a comment).
- Deprecated backticks instead of `$(…)` in `debian/stratux-pre-start.sh`, `stratux-wifi.sh`, `sdr-tool.sh`, `image_build/build.sh`.
- Unquoted variables — `debian/stratux-wifi.sh` is the worst offender (`kill $pid`, `ps -p $pid`, unquoted `$interface`/`$1`).
- `stratux-pre-start.sh` parses `ls -1t | head -1` to pick the newest update file — fragile-on-odd-filenames, but the input is controlled.

---

## Suggested sequencing

Done: the security dependency bumps, the careful bumps, the toolchain and the tests in CI. Left, in order:

1. **CI automation:** `govulncheck` and Dependabot. They keep the solved part solved.
2. **Mechanical Go PR:** ioutil→os/io, `interface{}`→`any`, `IMin`/`IMax`, x/exp→stdlib `slices`, build tag.
3. **Firmware flashers:** `set -e` and an exit-code check on `esptool.py`.
4. **`dump978`:** the bounds in `uat_decode.c`.
5. **Self-contained frontend bumps:** OpenLayers, svg.js (legacy `web/` UI only), NoSleep→Wake Lock, PWA cruft.
6. **Strategic:** plan the AngularJS migration as its own project.
