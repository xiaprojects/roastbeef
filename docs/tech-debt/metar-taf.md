# METAR and TAF

Plan for bringing METAR and TAF into RB-01: a weather addon page that searches, decodes and
lists the stations nearby, a daemon endpoint that fetches the reports over HTTPS for the page,
a ground check of the OAT sensor against the nearest METAR, and the decoded values on the float
bridge so every flight log keeps them in SQLite.

**Status: built 2026-12-09, uncommitted, not yet run on the bench or the aircraft.** Plan written
and revised the same day with the owner's decisions below; what was built and how it was checked
is in [§12](#12-built-2026-12-09). Open questions are in [§11](#11-open-questions).

## Owner decisions (2026-12-09)

| # | Decision | Where |
| --- | --- | --- |
| A | Decoding, the reference station, the bridge publishing and the OAT check are **JavaScript only**, in the addon page; the decoder in the **same file as the page**, `js/weather.js`. Once tested, the owner decides whether the code moves to Go. The daemon only gets the narrow proxy. | §4, §5, §6, §7 |
| B | **No raw-text table** in the flight log. The page prints each raw METAR and TAF it receives on the browser console; they are retrieved from the logs. | §6 (WX-022) |
| C | The OAT check is **only a status on the page** for now: no alert, no bridge key, nothing logged, until the system is shown to be reliable. | §7 |

## 1. Goals

| # | Goal |
| --- | --- |
| G1 | An addon page, `#/addons/weather`, that finds METAR/TAF stations near the aircraft or by search, and shows each report decoded, with the raw text one tap away. |
| G2 | The browser cannot call the weather provider itself (no CORS, see §3), so the daemon fetches for it: a narrow proxy endpoint that passes the provider's answer through. |
| G3 | On the ground, compare the OAT probe with the nearest METAR temperature, corrected for elevation, and show pass / check / fail on the page (decision C). |
| G4 | The page publishes the decoded METAR and TAF of the reference station (§6) on `/bridge/float`, so the `bridgefloat` table of the flight log records them. |
| G5 | Take the best of what competitors show (§2) and add what only RB-01 can: the aircraft's own sensors, runways, its knob and its panel sizes. |

Not goals: weather on the 2D map or Synthview (a later step, §10), NOTAMs, winds aloft, radar
imagery, satellite or graphical forecasts. Those stay with the partner EFB (EasyVFR 4), as the
competitor priorities already agree (`docs/product/competitor-features.md`).

The weather shown is **advisory**. It is not part of the certified core, so no `RB-HLR` is
added; the requirements below carry `WX-nnn` ids, as `docs/tech-debt/terrain-alerts.md` does
with `TER-nnn`.

## 2. Competitors and what RB-01 does better

From the vendors' public material and their apps as commonly known; not re-checked for this
plan.

| Product | What it does well | Where it falls short for RB-01's pilot |
| --- | --- | --- |
| ForeFlight | Decoded and raw side by side, flight-category dot per airport, age of the report, nearest list, TAF as a time bar, runway wind components | US categories (VFR/MVFR/IFR/LIFR) everywhere, visibility in statute miles by default, tablet only, no link to the aircraft's sensors |
| SkyDemon | Coloured airports on the map, plain-language TAF, works well with European reports (CAVOK, metres, trends) | Map-centric: a report is a popup, no sensor checks, tablet only |
| Garmin Pilot | Decoded with colour per element, crosswind per runway, density altitude | Same as ForeFlight on units; tablet only |
| EasyVFR 4 (partner) | European coverage, TAF on the route, offline packs | Tablet; RB-01 should not duplicate the route planning |
| Garmin G3X / Dynon SkyView | Weather on the panel, "nearest" page, text METAR/TAF; in the US from FIS-B with no internet | Text only or a coloured dot, little decoding, nothing outside FIS-B coverage without a datalink subscription |

What the RB-01 page adds:

1. **A check of the aircraft's own sensors against the station**: OAT now (§7), baro altitude
   and dew point later (§10). No competitor does this, and on the test aircraft the OAT thermocouple is
   known to be degrading (journal 2026-11-14).
2. **Crosswind and headwind for the runways in `db.airfields.json`**, with the runway closest
   to the wind marked, coloured against a crosswind limit (§11 Q4).
3. **European decoding first**: metres, CAVOK, NOSIG, BECMG/TEMPO/PROBnn, `9999`, RVR, recent
   weather, wind shear. The provider's own decoded JSON is US-centred (§3) and is not used for
   what the pilot sees.
4. **One line that answers "can I go"**: worst element of the METAR and of the TAF for the
   next hours, in words ("TEMPO 03-08Z vis 1200 m BCFG"), above the detail.
5. **Built for the panel**: the round 480×480 panel and 1024×600, the knob (every RB-01 page
   has it), large type, colour plus text so the meaning survives a bright cockpit.
6. **History**: what the pilot saw is in the flight log (§6), so a flight can be replayed with
   the weather of that day.

## 3. Provider: aviationweather.gov Data API

Measured from this machine on 2026-12-09 with a generic User-Agent:

| Request | Answer |
| --- | --- |
| `GET /api/data/metar?ids=LIRZ&format=json` | 200, one object: `icaoId`, `obsTime` (Unix s), `reportTime`, `temp`, `dewp` (°C), `wdir` (`"VRB"` or degrees), `wspd`, `wgst` (kt), `visib` (`"6+"`, statute miles), `altim` (hPa), `clouds[] {cover, base ft}`, `fltCat`, `rawOb`, `lat`, `lon`, `elev` (m), `name`, `metarType` |
| `GET /api/data/metar?bbox=42.5,12,43.5,13&format=json` | 200, same objects; bbox is `minLat,minLon,maxLat,maxLon` |
| `GET /api/data/taf?ids=LIRZ&format=json` | 200: `rawTAF`, `issueTime`, `validTimeFrom/To`, `lat/lon/elev`, `fcsts[] {timeFrom, timeTo, timeBec, fcstChange ("TEMPO", "BECMG", "FM", null), probability, wdir, wspd, wgst, visib, clouds[], wxString, ...}` |
| `GET /api/data/metar?ids=LIRZ&format=raw&taf=true` | 200, plain text METAR then TAF |
| `GET /api/data/stationinfo?ids=LIRZ&format=json` | 200: `icaoId`, `site`, `lat`, `lon`, `elev`, `country`, `siteType ["METAR","TAF"]` |

From the API page (https://aviationweather.gov/data/api/): coverage is worldwide, 100 requests
a minute, at most 400 entries a request, a custom User-Agent is asked for, **CORS is not
permitted** (so the browser must go through the daemon), 204 means no data, 429 rate limited.
The full OpenAPI file answered 403 to the fetch tool, so parameters beyond the ones above are
taken from the measurements only.

Why the page uses its own decoder of `rawOb` / `rawTAF` and not the provider's fields: for
LIRZ the raw `9999` came back as `"visib":"6+"` (statute miles, the metres lost) and the TEMPO
`1200` as `0.75`; `fltCat` uses the FAA thresholds; BECMG/TEMPO/NOSIG trends of a European
METAR have no field. The provider's fields are kept as a cross-check in the tests (§9) and for
position and elevation.

Other providers (a national met service, UAT/FIS-B text the daemon already receives in the US,
`main/gen_gdl90.go`) feed the same decoder through the `/weather` websocket (§4), because it
works on the raw text.

## 4. Architecture

```
 RB-01 page (addon weather)                    stratuxrun            aviationweather.gov
 ──────────────────────────────────            ────────────          ───────────────────
 js/weather.js    WxDecode: decoder (raw → object)
                  WeatherCtrl: nearby, search,
                  reference, OAT check, page
 services/serviceweather.js
   request(): GET /wx/metar?bbox=… ──────────▶ main/wx.go     HTTPS
              GET /wx/taf?ids=LIRZ ──────────▶  validate,    ──────▶ /api/data/metar|taf|stationinfo
              GET /wx/stationinfo  ──────────▶  cache, limit ◀──────
                                   ◀────────── provider JSON, unchanged (status, errors)
   ws /weather ◀──────────────────────────────  each METAR/TAF as a FIS-B message
     keeps the latest per station,              ▲
     "WeatherUpdated" on change                 │ UAT 978 MHz text (FIS-B, US only)
   POST /bridge/float {wx_*}       ──────────▶ setFloats ─▶ bridgefloat table
   console.log(raw, WXREQ, WXWS)   ─▶ browser console ─▶ logs;  "wx: GET …" ─▶ daemon log
```

**One path for every source (2026-12-10, owner).** The page does not read the REST body
for the weather. It asks through `weatherService.request()`, and the daemon sends each
METAR and TAF of the answer on the `/weather` websocket in the FIS-B shape Stratux always used
(`Type, Location, Time, Data`), with `Source` and, from the internet, the station's `Lat`,
`Lon`, `Elev`, `Name` and `ObsTime` added (`docs/http-api.md`). `serviceweather.js` keeps the
latest report of each kind and station and fires `WeatherUpdated` when one is new or changed.
The page builds its list, TAFs, reference and detail from those reports. Consequences:

- UAT METARs and TAFs show in the page too. A report without a position (UAT) takes it from
  `db.airfields.json`.
- The old Stratux weather page (`web/plates/weather.html`) shows the internet reports. It also
  asks `/wx` for its watch list when it opens and every 5 minutes after that.
- A new source (a European broadcast, another internet provider) only has to send the same
  message on `/weather`.
- The REST answer is still read for its status headers and errors, for the TAF ids to ask for,
  and to tell a search with no METAR.
- Console: `WXREQ` for each request and its answer and `WXWS` for each new or changed report,
  next to the raw `WX METAR` / `WX TAF` lines of WX-022. The daemon logs each `/wx` request.

Everything but the fetch is in the page (decision A): the decoder, the distances, the reference
station, the bridge posting and the OAT check. The daemon only fetches, because the browser may
not.

Consequences of keeping it in the page, accepted for the test phase:

- The flight log gets `wx_*` rows only while a display has the addon open, and the console
  only has the raw text it received then.
- Two displays with the page open post the same values; `setFloats` skips equal values, so the
  log does not double. They would fight only if each had a different station pinned (§6).
- The decoder is tested in Chromium through `test/display`, not by `go test` (§9).

Kept portable for a later move to Go: `WxDecode`, at the top of `js/weather.js`, is pure
functions with no Angular, no DOM and no fetch, and its test corpus is plain files under
`test/display/fixtures/wx/` that a Go test can read as they are.

### 4.1 The proxy is narrow, not generic

The endpoint does **not** forward an arbitrary URL. A generic proxy on the aircraft Wi-Fi
would let any client reach the LAN behind it (other RB units at 192.168.10.x, the EFIS, the
LTE router's admin page) and spend LTE data.

| # | Requirement |
| --- | --- |
| WX-001 | The daemon calls only the configured provider host over HTTPS, on the three paths of §4.2; no URL, host or path comes from the client. |
| WX-002 | `ids` matches `^[A-Z0-9]{3,4}(,[A-Z0-9]{3,4}){0,19}$`; bbox is four whole degrees in range, at most 6 a side; anything else is a 400 with a JSON error. |
| WX-003 | Requests to the provider are cached by query (METAR 2 min, TAF 10 min, station info 24 h) and limited to 10 a minute in total, far under the provider's 100. A cached answer says its age. |
| WX-004 | Timeout 10 s, answer body capped at 1 MiB. A 429/5xx or no connection is answered from the cache with the header `X-WX-Offline: 1`, or with a 503 and a JSON error when nothing is cached, never with an empty list. |
| WX-005 | User-Agent `RB-Avionics/<version>`: no aircraft registration, owner or device id. |
| WX-006 | The page rounds the bbox outward to whole degrees and the daemon refuses any other, so the provider learns the 1° cell, not the aircraft's position, and nearby queries share the cache. The page computes distances from the exact position. |

Connectivity: RB-01 reaches the internet through the LTE router or a Wi-Fi uplink when one is
present; most of the time in flight it has none. With no internet the page shows the last
results with their age, and the bridge keeps the last values (it never withdraws a key).

### 4.2 Endpoints

| Endpoint | Forwards to | Allowed parameters |
| --- | --- | --- |
| `GET /wx/metar` | `/api/data/metar?format=json` | `ids` (WX-002) or `bbox` of whole degrees, at most 6°×6° |
| `GET /wx/taf` | `/api/data/taf?format=json` | `ids` |
| `GET /wx/stationinfo` | `/api/data/stationinfo?format=json` | `ids` |

The body is the provider's, unchanged. Headers added: `X-WX-Age` (s since the provider
answered), `X-WX-Offline` (1 when served from the cache because the provider could not be
reached). `docs/http-api.md` gets these when built.

Done in the page, not by an endpoint:

- **Nearby**: bbox from the GPS position, or the last known position before the first fix (as
  the map terrain does), widened to the radius and rounded to whole degrees; distance and
  bearing per station; sorted.
- **Search**: `db.airfields.json` (ident, icao_code, name), already loaded by the HMI; an id not
  in it goes to `/wx/stationinfo`.
- **Reference station** (§6).

## 5. Decoder

`WxDecode` at the top of `web/RB-01/addons/js/weather.js`, pure functions from the raw text to a
plain object, no I/O (decision A: in the page's own file).

| # | Requirement |
| --- | --- |
| WX-010 | METAR and SPECI: station, time (DDHHMMZ), AUTO/COR, wind (dir, VRB, speed, gust, variable sector `dddVddd`, KT and MPS), visibility in metres (`9999` = 10 km or more), minimum visibility with direction, `CAVOK`, RVR, present weather (intensity, descriptor, phenomena), clouds (FEW/SCT/BKN/OVC, base, CB/TCU, `///`), `VV`, `NSC`, `NCD`, temperature and dew point with `M`, QNH `Q` hPa and `A` inHg, recent weather `RE`, wind shear `WS`, trend `NOSIG`/`BECMG`/`TEMPO`, `RMK` kept as text. |
| WX-011 | TAF: issue time, validity, base period and each change group (`FM`, `BECMG`, `TEMPO`, `PROB30`/`PROB40`, `PROBnn TEMPO`), with the same elements as WX-010, `TX`/`TN`. |
| WX-012 | A group the decoder does not know is kept in `notDecoded` and shown, never dropped silently; the decode of the rest goes on. |
| WX-013 | Ceiling = lowest BKN, OVC or VV layer. Category computed from visibility and ceiling with thresholds from settings (§11 Q3), not taken from the provider. |
| WX-014 | Values are kept in the units aviation reports use: wind kt (m/s and km/h converted), visibility m (SM converted), heights ft, °C, hPa (inHg converted). Temperatures are shown in the pilot's unit from `aircraft.json` (`units`), as the rest of the HMI does; the other values as reported. |
| WX-015 | "Worst in the next N hours" from a TAF: lowest visibility, lowest ceiling, highest wind and gust, and present weather of TS, FG, FZ, SN, +RA, across every group in force in the window, TEMPO and PROB included and marked as such. |

## 6. Float bridge and SQLite

The page posts to `/bridge/float`; in the daemon `setFloats` stores, logs every changed value as a `bridgefloat` row (`Clock`, `SensorName`,
`SensorValue`) and pushes the whole map to every `/bridge/float/ws` client. Two constraints
follow, and shape the keys:

- **The map never forgets a key and is sent whole on every change.** One key set per nearby
  station would grow it without bound and send it to every display. So only one station, the
  **reference station**, is published, with a fixed set of keys.
- **Values are float32.** Text, `VRB` and Unix times do not fit as they are; they are encoded
  as below.

Reference station: the one the pilot pinned on the page (kept in the browser's
`localStorage`), or else the nearest station with a METAR within 50 km. It changes only when the
pinned one changes or the nearest one does by more than 5 km, so the log does not flap between
two equidistant stations. Two displays with different stations pinned would post in turn;
acceptable while testing, and a reason to hold the pin in the daemon if the code moves to Go.

| Key | Value |
| --- | --- |
| `wx_station` | Station id in base 36 (`0-9` = 0-9, `A-Z` = 10-35, first letter most significant). Four characters reach 36⁴ − 1 = 1 679 615, exact in float32 (2²⁴ = 16 777 216). `LIRZ` = 1 004 111. 0 = no station. |
| `wx_station_dist_km`, `wx_station_elev_m` | Distance from the aircraft when the METAR came in, station elevation |
| `wx_metar_obs` | Observation time as the METAR writes it, DDHHMM: `091650` → 91650 (exact) |
| `wx_metar_wdir` | Degrees true; −1 = VRB; −2 = calm |
| `wx_metar_wspd_kt`, `wx_metar_wgst_kt` | Gust 0 = none |
| `wx_metar_vis_m` | 10000 for `9999` and CAVOK |
| `wx_metar_ceil_ft` | Lowest BKN/OVC/VV; −1 = no ceiling |
| `wx_metar_temp_c`, `wx_metar_dewp_c`, `wx_metar_qnh_hpa` | |
| `wx_metar_cat` | 1 VFR, 2 MVFR, 3 IFR, 4 LIFR (thresholds WX-013) |
| `wx_metar_wx` | Bit field: 1 RA, 2 SN, 4 TS, 8 FG/BR, 16 FZ, 32 SH, 64 CB/TCU present, 128 heavy (+) |
| `wx_taf_valid_to` | DDHH of the TAF end; 0 = no TAF |
| `wx_taf_worst_vis_m`, `wx_taf_worst_ceil_ft`, `wx_taf_worst_wspd_kt`, `wx_taf_worst_wgst_kt`, `wx_taf_worst_wx`, `wx_taf_worst_cat` | WX-015 over the next 3 hours (§11 Q5) |

All keys start `wx_`, so they never clash with the EMS senders, the EFIS or `rb-sdr-radio`.

| # | Requirement |
| --- | --- |
| WX-020 | A new METAR or TAF of the reference station is posted within 5 s of the page decoding it; an unchanged report is not posted again. |
| WX-021 | A field missing from the report (no dew point, no gust) is published as its "none" value above, not left at the previous station's value. |
| WX-022 | Every raw METAR and TAF the page receives is printed once on the browser console, one line each, prefixed `WX METAR ` / `WX TAF ` with the station and the receive time, so the logs can be searched and re-decoded later (decision B). No SQLite table for it. |

## 7. OAT ground check

The OAT probe (`outsidetemperature`, `$RBEMS`, MAX31856 on the test aircraft) has no second source today.
On the ground the METAR gives one, with known limits.

It runs in the page (decision A) on the EMS stream and the situation the HMI already receives,
and is **only a status on the page** (decision C): no alert, no bridge key, nothing logged.

Conditions, all needed, else the card shows "not available" with the condition that is missing:

| # | Condition | Why |
| --- | --- | --- |
| C1 | GPS fix, ground speed < 30 kt and not airborne | It is a ground check |
| C2 | Reference station within 30 km and 300 m of elevation | Further, the air is not the same air |
| C3 | METAR not older than 75 min | Hourly reports plus the provider's delay |
| C4 | OAT fresh (< 10 s) and inside −60…+60 °C | Same gate as `main/icing.go` (`icingOATMin/Max`) |
| C5 | Engine running (`enginerpm` > 0) for at least 2 min, or ground speed > 5 kt | A parked aircraft in the sun heat-soaks the probe by 5-10 °C; airflow over it is needed |

Expected OAT = METAR temperature − 6.5 °C/km × (aircraft GPS altitude − station elevation).
Delta = median OAT over the last 60 s − expected.

| Delta | Status | Page |
| --- | --- | --- |
| \|d\| ≤ 3 °C | pass | green "OAT agrees with LIRZ (+1.2 °C)" |
| 3 < \|d\| ≤ 5 °C | check | amber, the delta and the conditions |
| \|d\| > 5 °C | fail | red, "OAT probe disagrees with LIRZ by −7.8 °C" |

The 3 °C band covers the METAR rounding (±0.5 °C), the distance between the station and the
apron, and the probe's own tolerance. The thresholds are constants in `js/weather.js` for now,
to be tuned on ground runs (§9).

| # | Requirement |
| --- | --- |
| WX-030 | The check runs once a second in the page while it is open and C1-C5 hold, and updates the card; it raises no alert and posts nothing. |
| WX-031 | The check never alters the OAT, the icing advisories or any other consumer; it only shows. |
| WX-032 | Shown before C5 holds, the delta is grey and labelled "engine off: probe heat-soaked". |

Later, once the check is trusted: logging the delta would give the probe's trend over many
flights, so a thermocouple failing slowly shows up as a delta growing from flight to flight.
Not now (decision C).

## 8. The addon page

`web/RB-01/addons/weather.html`, `js/weather.js` (`WxDecode` and `WeatherCtrl`), `weather.css`;
listed by `/addons` automatically.

Layout, top to bottom:

1. **Status line**: online/offline, age of the data, GPS or last known position, reference
   station.
2. **OAT check card** (§7): probe value, expected value, delta, status, or the condition that
   is missing. Shown only on the ground. A status only: no alert.
3. **Search box** and **radius chips** 25 / 50 / 100 / 200 km.
4. **Station list**, nearest first: category dot plus text (VFR…), id, name, distance and
   bearing, age (amber past 60 min, red past 120 min), wind, visibility, ceiling, temperature,
   QNH. One line each at 1024×600; two lines inside the circle of the 480×480 panel.
5. **Station detail** (tap or knob press): the "can I go" line (WX-015), decoded METAR with
   each element coloured against the thresholds, runway table with head/crosswind per runway
   from `db.airfields.json` (`heading`, `QFU`), TAF as a time bar (base, BECMG, TEMPO, PROB
   coloured by category), raw text toggle, **Pin as reference** button.

| # | Requirement |
| --- | --- |
| WX-040 | Every control is reachable with the knob: rotate moves through list rows and buttons, press opens or acts, the back action returns to the list (as `docs/tech-debt/keypad-page-navigation.md`). |
| WX-041 | Nothing important outside the inscribed circle on the 480×480 panel; no control under a navigation FAB zone. |
| WX-042 | Colour is never the only carrier: the category and every coloured element also carry text. |
| WX-043 | Offline, the page shows the last data with its age and an "offline" banner; it never shows an empty list as if there were no stations. |
| WX-044 | The page refreshes every 60 s while open; it does not poll when closed. |
| WX-045 | Each figure shows its unit (WX-014). |

## 9. Tests

| What | Where | How |
| --- | --- | --- |
| Decoder vs provider | `test/display/wxcrosscheck.js` (`wxCrossCheck`), run in the page by `test_weather_addon.py` and alone by `node test/display/wxcrosscheck.js` | 54 METARs and 20 TAFs recorded from aviationweather.gov on 2026-12-09 (`test/display/fixtures/wx/metar-italy.json`, `metar-world.json`, `taf-world.json`: Italy and the Alps, northern Europe, US, Canada, Iceland, Russia, Japan, Australia). Every report decoded with nothing left undecoded, and wind, visibility, clouds, temperature, dew point, QNH, TAF periods, their times, probability and weather agree with the provider's own fields. Normalised for the provider's habits: it splits `-RADZ` into `-RA -DZ`, drops a layer with no base (`BKN///`), restates unchanged elements in a BECMG. |
| Decoder edge cases | `test/display/fixtures/wx/hand.json` (`wxHandCheck`) | 36 cases: RVR, minimum visibility, VV, m/s, inHg, US fractions over two groups, AUTO with nothing observed, recent weather, trends with NSW, calm, SPECI, wind shear, CB, NIL, an unknown group, a trailing `=`, the weather bits; TAF BECMG/TEMPO/FM/PROB/PROB TEMPO/TX/TN/AMD/NIL, the worst of a window, the end of each prevailing period; DDHH across a month and a year, hour 24; the station code; the category limits at exactly 3000 ft, 3 SM and 5 SM. |
| Proxy | `main/wx_test.go` | A fake provider (`httptest`): fixed paths, unknown product and method (WX-001), 13 bad parameter cases (WX-002, WX-006), cache and age (WX-003), the rate limit with and without an old answer (WX-003), 429/5xx/no connection served from the cache as offline (WX-004), 204, a provider 400, the 1 MiB cap, the User-Agent (WX-005), the cache bound. No real network in `make check`. |
| Page, bridge, console, OAT | `test/display/test_weather_addon.py` | `rbserver.py` serves the recorded reports, their times moved to a few minutes ago: list order and radius, category in text, LIRZ as the reference, the decoded LIRZ on `/bridge/float` (base 36 station, every key), no repost of an unchanged report (WX-020), only `wx_` numbers, nothing from the OAT check; each raw report once on the console (WX-022); detail, runways, TAF, raw; pin and unpin; a daemon without `/wx` (WX-043); the OAT card pass/check/fail/heat-soaked/no OAT/too far/too high/too old/in flight; the knob walk (WX-040); on the glass and a tap on each control reaching it, not a navigation button, at 480×480, 800×480, 1024×600 and 1280×800 (WX-041). |
| Real data | bench and the test aircraft | **Not done.** Run the OAT check on several ground runs with the engine running and note the deltas from the page, before fixing the thresholds or deciding to log them. |

## 10. Steps

| Step | Content | State |
| --- | --- | --- |
| 1 | `main/wx.go`: the three proxy endpoints, cache, limits, and `main/wx_test.go`. | Built 2026-12-09 |
| 2 | `WxDecode` in `js/weather.js` + corpus + checks (§5, §9). | Built 2026-12-09 |
| 3 | Addon page: nearby, search, detail, reference station, `wx_*` posts, console lines; `test_weather_addon.py`. | Built 2026-12-09 |
| 4 | OAT check card, then thresholds from ground runs. | Card built; thresholds not measured |
| 5 | Owner review after testing: move the decoder, reference station and posting to Go or keep them in the page (decision A); log the OAT delta or not (decision C). | Open |
| Later | Baro check (METAR QNH → altitude at the field elevation, as `pre-installation-measurements.md` does by hand); dew point check against the icing's carried-over dew point (`main/icing.go`); category dots on the 2D map; spoken "weather at destination" in the callouts; FIS-B METAR/TAF text through the same decoder for US users without internet. | |

## 11. Open questions

| # | Question | Proposal |
| --- | --- | --- |
| Q3 | Category thresholds: FAA (VFR = ceiling above 3000 ft and visibility above 5 SM, as ForeFlight; familiar) or European VMC-based, as settings? | FAA defaults, editable |
| Q4 | Crosswind limit for the runway colours: a new `aircraft.json` field (`maxCrosswindKt`)? | Yes, empty = no colour |
| Q5 | TAF "worst" window: 3 h fixed, or until the ETA at the destination of the autopilot/direct-to when there is one? | 3 h now, ETA later |
| Q7 | Offer the METAR QNH as a suggestion on the baro setting on the ground? The owner decided QNH is not kept across reboots; this would be a one-tap suggestion, never automatic. | Ask |
| Q8 | Provider: aviationweather.gov only, or also a national service as a fallback? | aviationweather.gov only to start |

## 12. Built 2026-12-09

Files: `main/wx.go`, `main/wx_test.go`, the `/wx/` route in `main/managementinterface.go`;
`web/RB-01/addons/weather.html`, `js/weather.js`, `weather.css`; `test/display/test_weather_addon.py`,
`test/display/wxcrosscheck.js`; `test/display/fixtures/wx/` (the recorded corpus and `hand.json`);
`docs/http-api.md` (Weather section).

Checked:

- `go test ./main/ -run TestWx`: 11/11.
- `node test/display/wxcrosscheck.js`: 54 METARs, 20 TAFs, 36 hand cases, 0 failures.
- `test/display/test_weather_addon.py`: 66/66.
- The provider itself answered `curl` on 2026-12-09 for every path and parameter the proxy uses
  (§3).

Found and fixed while testing: a visibility given as exactly 3 SM decoded to 4828 m, under
3 × 1609.344, and read as IFR (the limits now allow for the metre rounding); the OAT check used
the station distance from when the list was fetched (now the live position); on 1024×600 and
1280×800 the Raw and Pin buttons and the last list row were under the south navigation button
(the page now ends above it); the round panel's status line reached outside the circle.

Not done:

- The daemon has not called the real provider through `/wx/*` (only a fake provider and `curl`).
- Not run on the bench unit or on the test aircraft; no OAT ground run measured.
- Bridge "none" values: a missing temperature, dew point, QNH, visibility, wind speed or station
  elevation is posted as −999; a missing ceiling as −1; no gust as 0; no TAF as `wx_taf_valid_to` 0.
- Headers `X-WX-Age` / `X-WX-Offline` are read by the page; the fake backend does not send them,
  so the offline banner is not covered by the display test (the 404 path is).

