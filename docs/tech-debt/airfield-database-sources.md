# Airfield Database: Online Sources for Updates

**Status: evaluation 2026-12-10; OurAirports rebuild script built and the Italian file rebuilt
the same day (uncommitted).** Owner: xiaprojects.

**Question this answers:** `web/settings/db.airfields.json` (and the 239 country files in
`web/settings/databases/airfields_with_freq/`) carry no source and no date, and nothing
rebuilds them. Which online sources could keep them up to date, under which licence, how
fresh, and how should an update reach the aircraft?

Companion to [glide-landable-fields.md](glide-landable-fields.md), which covers *which* fields
glide help needs. This document covers *where updates come from* for every user of the file
(Airfields plate, autopilot direct-to, logbook names, weather placement, `main/terrain.go`).

## What we measured (2026-12-10)

Compared `db.airfields.json` (667 rows, files dated 2025-09-10) with today's OurAirports dump
(`airports.csv` + `runways.csv`, last modified 2026-12-09), matching on `ident`. Script:
a throwaway Python run, not kept.

| Check | Result |
|---|---|
| OurAirports open aeroplane fields in IT + SM (small/medium/large) | 661 (also 132 `closed`, 360 heliports, 7 seaplane bases) |
| Fields in OurAirports now that we lack | **12** |
| Our fields that OurAirports now marks closed | 0 |
| Our idents no longer in OurAirports | 0 |
| Names changed | 24 |
| Position moved by more than ~500 m / elevation changed by more than 15 m | 3 / 2 |
| Our rows with elevation 0 or missing that OurAirports now has | 3 |
| Our rows without a length that OurAirports now has | 17 |
| Length differs by more than 100 ft | **28** |
| Runways marked `closed=1` among the open fields | 7 |

**The wrong lengths are an import bug, not bad source data.** OurAirports lists Bari LIBD at
9,843 ft **and** 512 ft, and Lugo LIDG at 2,624 ft and 50 ft. Our file kept the short row. A
rebuild that takes the longest open runway fixes the Bari, Lugo and Biella cases quoted in
the glide proposal. Several of the other 28 are real updates (Il Falco 1,148 → 2,133 ft).

**Conclusion:** 15 months of drift on the Italian file is small (12 new fields, a few dozen
corrections). A rebuild every few months is enough for airfields. The current file's bigger
problem is how it was built, not how old it is.

The 10 `type: "airfield"` rows (Cosenza, La Tomasina, …) do not come from OurAirports. A
rebuild must keep them as a separate local-additions file, or they are lost.

## Candidate sources

Licence wording below is quoted from the source's own page where we could read it. **Have it
checked before shipping**: RB-01 is sold and the image is public.

| Source | Coverage for us | Freshness / access | Licence (as read 2026-12-10) | Fit |
|---|---|---|---|---|
| **OurAirports** `airports.csv`, `runways.csv` | Worldwide. Italy: 661 open fields, mostly the `IT-` ultralight fields we already have. Runways carry length, width, `surface`, `lighted`, `closed`, heading (true), end elevations | Rebuilt **every night**, stable URLs on GitHub Pages (`davidmegginson.github.io/ourairports-data/`), 12.8 + 4.1 MB, no key. No per-row date: changes are found by diffing | "All data is released to the Public Domain, and comes with no guarantee of accuracy or fitness for use." Credit requested, not required | **Primary.** It is already the schema we use, it can be redistributed, and it costs nothing. Surface codes are free text (G, GRS, GRASS, ASP, ASFALT, …) and need mapping. The data uses type `closed`, not `closed_airport` as the dictionary says |
| **openAIP** | Best European coverage of ultralight fields and glider sites, with runways and frequencies. Not measured: the exports need a session and the API needs a key | Per-country bulk exports (`<cc>_apt.*` as GeoJSON, NDJSON, JSON, SeeYou CUP) served from S3 links that expire after 24 h; REST API with a key (docs are JavaScript-only, not read) | Homepage: "licensed under … CC BY-NC 4.0", **and** "Third parties may ship openAIP data with paid/commercial applications as long as they don't exclusively sell openAIP data, e.g. as a paid monthly data update." The two statements pull in different directions for a product we sell | **Best second source**, especially for glider sites. Use only after **written confirmation** from openAIP (contact@openaip.net) that bundling it in RB-01, and updating it for free, is allowed. Attribution required |
| **open flightmaps** (OFMX / AIXM) | Italy covered since June 2018; its Italy page says the private airfields there were validated | Data on AIRAC cycles; downloads on openflightmaps.org (not verified for Italy today) | OFMA General Users' License: worldwide, royalty-free; attribution required, and errors must be reported back. Their own disclaimer: complementary data only | **Cross-check and Italian ultralight source**, once the full licence text is read for commercial bundling |
| **OpenStreetMap** (`aeroway=aerodrome`, `aeroway=runway`) | Good for small strips that the aviation databases miss; runway geometry gives length and true heading | Live, via Overpass or Geofabrik extracts | ODbL. Pulling an airfield list out of OSM makes a **derivative database**: share-alike, so our airfield file would have to be published under ODbL too, and on request | **Cross-check only** (find fields the others lack, check positions). Do not merge OSM rows into the shipped file unless we accept ODbL for it |
| **ENAC / Avioportolano** (Italian authority) | The registry of aviosuperfici | Since 13 June 2024 ENAC says the aeronautical data of approved sites will be published **only** on the supplier's site, Avioportolano (`webaai.it`). ENAC's own map is "meramente indicativi e non costituiscono pubblicazione aeronautica". 24 March 2026: list of sites whose management ceased | No reuse licence found. ENAC's open-data section has no airfield data | **Not a feed.** Useful by hand: the March 2026 cessation list to flag closed sites. Ask Avioportolano about a data licence only if the owner wants authority-grade ultralight data |
| **National AIP via EUROCONTROL EAD** | The ~73 certified aerodromes (AD 2), with exact elevation and runways | EAD Basic: free registration, AIP PDFs on the web. Machine-readable data (MyEAD system-to-system, EAD Pro) needs an EAD Data User Agreement | State data; terms per the agreement | **Not for updates now.** It becomes the source for the certified aerodromes if the DO-200B data chain (AT-14) is pursued |
| **X-Plane apt.dat / Scenery Gateway** | Worldwide, detailed runways | Gateway downloads, meant for scenery authors | No data licence found; Laminar says the Gateway "is not meant to be a scenery file sharing site" | **Reject.** The same doubt covers flightplandatabase.com, which `db.vor.json` already uses (X-Plane derived) |
| **Partner (EasyVFR 4)** or commercial (Jeppesen, Navigraph, Garmin) | Complete, checked, with AIRAC cycles | Commercial feeds | Paid licence | Only if the owner wants certified data. EasyVFR already covers aeronautical data for our users: worth asking whether it would license an airfield feed |
| **Pilot's own file** | Private strips, outlanding fields | When the pilot edits it | The pilot's own | Already option B in the glide proposal. It needs no feed |

## How an update would reach the aircraft

| Way | How | For | Against |
|---|---|---|---|
| **1. Build script, shipped with releases** | `tools/airfields/build_airfields.py` downloads OurAirports, takes the longest open runway, maps surfaces, merges `local-additions.json` (the 10 `airfield` rows), keeps `freq` from today's file where the source has none, writes `db.airfields.json` + country files with `source` and `generated`, and prints a **diff report** (new, closed, moved, renamed, length changed) for review before commit | One reviewed file for everyone; diff is the evidence; feeds the provenance table | Updates only arrive with an image or OTA release |
| **2. Same build on RB-Cloud** | Server runs the script on a schedule; the aircraft fetches `db.airfields.json` the way the uploader talks to `list_files.php`, and writes it to the settings folder (`/boot/firmware/rb`) | Updates without a release; per-region files | Needs internet on the ground, a server job, and the diff still has to be reviewed by someone before it is published |
| **3. Device downloads the source itself** | Daemon fetches OurAirports on the ground (17 MB) and rebuilds | No server | Unreviewed data straight into a safety function, and 17 MB over a phone hotspot. **Not recommended** |

## Recommendation

1. **Build script on OurAirports (way 1)**, run before each release. That alone fixes the 28
   wrong or stale lengths, adds surface and closed runways (which glide help needs), and gives
   every row a source and a date. Effort M.
2. **Write to openAIP** asking whether RB-01 may bundle their airport export and update it for
   free, given the CC BY-NC wording. If they agree, add their glider and ultralight sites as a
   second input to the script, matched by position.
3. **Cross-checks in the diff report, not merged:** OSM and the ENAC cessation list, to flag
   fields that should be closed or are missing.
4. **RB-Cloud distribution (way 2)** later, once the script is stable, if releases turn out to
   be too slow for data.

## Built: OurAirports rebuild of the Italian file (2026-12-10)

Owner's request: build the rebuild script, compare it with the Italian database, update only
the Italian one, and decide later how to manage updates.

- `tools/airfields/build_airfields.py`: downloads (or reads with `--oa-dir`) `airports.csv`,
  `runways.csv`, `airport-frequencies.csv`; dry run by default, `--write` writes
  `db.airfields.json` and `databases/airfields_with_freq/IT.json` (the same rows), `--report`
  writes the change list. The other 238 country files are not touched.
- Tests: `python3 tools/airfields/test_build_airfields.py` (12 tests, one per merge rule).
- Report of this run: [tools/airfields/reports/2026-12-10-IT.md](../../tools/airfields/reports/2026-12-10-IT.md)
  (OurAirports files of 2026-12-09). A second run on the same files changes nothing.

**Rules** (the old build's rules, measured on today's file, except where marked as a fix):

| Field | Rule |
|---|---|
| Which rows | OurAirports small, medium and large airports in IT and SM. Current rows matched by `ident`, else `gps_code`, keep their place; new ones at the end |
| Rows OurAirports does not know | kept as they are (the 10 `airfield` rows: Cosenza, La Tomasina, …) |
| Rows now `closed` (or heliport, seaplane base) in OurAirports | dropped |
| Runway | **fix:** the longest open runway with a designator (the old build kept the last row, so Bari had its closed 512 ft runway, Lugo 50 ft, Biella 331 ft). Closed runways and helipads are skipped |
| `QFU` | high-end designator, digits only ("35" for 17L/35R), as before |
| `heading` | true heading of the low end when OurAirports has it, else QFU × 10, as before |
| `Ele` | `elevation_ft` × 0.3048, one decimal, 0 when missing, as before |
| `freq` | **fix:** the field's own frequency (TWR, AFIS, INFO, Radio, A/G, UNICOM, TIBA, CTAF, in that order) before APP, FIS or ATIS, and only 118.000–136.990 MHz. The old build took the first listed one, which gave approach frequencies and 14 values the radio cannot tune (36.230, 264.800, 108.900, …). When OurAirports lists none, the current airband value is kept |
| `surface` | **new field:** asphalt, concrete, grass, dirt, gravel, water, snow; left out when unknown (`GRE`, `UNK`, empty) |
| codes, name, type, position | from OurAirports |

Checked corrections live in `tools/airfields/overrides.json` (ident, field, value, date, the
sources that agree); the script applies them after the merge, lists them in the report, and
says when OurAirports has caught up so the entry can go. A correction made by hand in
`db.airfields.json` would be undone by the next rebuild.

**Result:** 667 → 671 rows. 12 added, 8 dropped (7 closed in OurAirports, 1 duplicate:
Carzago was in twice), 10 kept as they are, 55 runways changed, 63 frequencies changed, 81
codes changed (mostly ultralight fields that now have a 4-letter `gps_code`), 25 renamed, 9
types changed (LIRZ is now `large_airport`), 14 moved more than 100 m, 5 elevations changed
(Torraccia LIKD 787 → 239.9 m: the old value was in feet). 329 rows now have a surface.

**Frequency check (2026-12-10).** The AIP Italia is behind the ENAV login and the EAD library
is not public, so the 63 changed frequencies were checked against two other sources:
openAIP as stored in `db.vor.json` (444 aerodrome frequencies fetched 2026-11-11) and SkyVector.

| Outcome | Fields |
|---|---|
| New value = openAIP's own frequency (TWR, AFIS, INFO, RADIO) | 41 |
| Same frequency, 8.33 kHz channel name differs (120.600 vs 120.605) | 6: LIEE, LIPO, LIPQ, LIPY, LILQ, LILI (LILI also SkyVector) |
| OurAirports confirmed by SkyVector against openAIP | 4: LIMC 119.000, LIPR 119.100, LIRE 122.100 (both towers), LILI 118.855 |
| **Corrected** (openAIP and SkyVector agree, OurAirports wrong or empty) | 4: LICA 119.700 → 122.100, LICB → 125.275, LIME 126.875 → 125.875 (typo), LIPA → 122.100 |
| Ultralight fields, no openAIP or SkyVector entry: checked on the OurAirports descriptions | 9; **corrected** 1: IT-0156 Terra del Sole 128.100 → 130.000 (the "TWR" listed was Grosseto Tower) |

LIRZ stays 118.100 (SkyVector PERUGIA TWR 118.10; the old `IT.json` had the 8.33 name 118.105).

**Dropped fields (8).** Stintino (IT-0175) is confirmed by ENAC: "Superficie cessata con nota
ENAC-PROT-20/03/2026-0046414-P" (ENAC map avio-superfici.enac.gov.it and the list attached to
the note of 20 March 2026). Flying Tigers (IT-0169) and Pellicano (IT-0489): dated OurAirports
comments "closed" (20-21 Nov 2025). La Strozza (IT-0487): "CHIUSA" on ulm.it (last updated 2007).
Bibione (IT-0151), Policoro Saline (IT-0447), Ali dello Stilaro (IT-0533): OurAirports only;
these are not on the ENAC map, as VDS "campi di volo" need not be. Carzago: duplicate row.

**Found while checking, not changed (owner decision):** 28 fields still in the database are
"cessata" on the ENAC map since 20 March 2026 (the operator did not send the documents, so the
site lost its aviosuperficie status; the strip may still be there). Matched by name and town:
IT-0016 Sorvoliamo, IT-0017 Terranova, IT-0022 Marano, IT-0045 Cascina Colombare (Casaleggio),
IT-0053 Gattinara, IT-0094 Masseria Macrì, IT-0163 Sagrantino, IT-0214 Peter Pan, IT-0224
Monticchio, IT-0238 Delta Condor, IT-0312 San Terenziano, IT-0334 Antares, IT-0336 Loelle,
IT-0340 Delta Club Conselice, IT-0342 Umiltà, IT-0356 Giardini di Corcolle, IT-0365
Chiusa-Zerfaliu, IT-0368 Amici del Volo, IT-0457 Ocria, IT-0471 Aviocaipoli, IT-0476 Carzago
Riviera, IT-0490 Torre Foghe, IT-0492 Vraglia, IT-0511 La Ceriella, IT-0686 Aquila Solitaria,
IT-0721 Fly Team Paceco, IT-1011 Easy Flyte, LIDC Cà Negra. Options: keep them (a strip is still
a landing option after an engine failure), mark them, or drop them through `overrides.json`.

**Checked:** unit tests 16/16; display suites `test_airfields_glide` 27/27,
`test_keypad_airfields` 11/11, `test_keypad_autopilot` 28/28, `test_logbook` 28/28,
`test_weather_addon` 72/72, `test_map_terrain` 80/80; `make check` green (includes the Go
terrain tests that read the file). **Not checked:** on the bench or in flight; the frequency
choices were not compared with the AIP one by one.

**Fixed 2026-12-10:** the autopilot plate labelled rows without `local_code` "undefined - …"
(now skips missing codes; check in `test_keypad_autopilot.py`), and `provenance.md` now has
entries for the airfield, country, VOR and frequency files instead of "To be documented".

## Direction: cloud editor and push (owner, 2026-12-10)

The owner's direction for later: **a database editor on RB-Cloud, open to registered users,
and the cloud pushes the database to the aircraft.** Not designed yet. Points the design will
have to settle:

1. **Master copy.** The cloud database becomes the master; this script becomes its importer,
   run on a schedule. Edits by users must survive a re-import (an edit wins over OurAirports
   until the source changes that value, or it is reviewed again).
2. **Review.** Who approves a user's edit before it reaches aircraft (owner, trusted users,
   two-person check)? Every edit keeps author, date and reason: that is the DO-200B data chain
   (AT-14) and the provenance entry.
3. **Licence of contributions.** User edits must be given under terms that let RB ship them
   (public domain like OurAirports, or a contributor agreement). Data copied from openAIP or
   the AIP must not enter through the editor.
4. **Push.** Which file (region or country), how the aircraft checks for a new version
   (as the uploader talks to `list_files.php`), and that a download is checked (size, hash,
   schema) before it replaces `db.airfields.json` in `/boot/firmware/rb`. Only on the ground.
5. **Private fields.** A pilot's own strips (the glide proposal's option B) may stay private
   to one aircraft instead of public.

## Open questions for the owner

0. Review the report of the first rebuild before committing the new file, and decide what to do
   with the 28 ENAC-ceased fields above.
1. Is OurAirports acceptable as the primary source, with its "no guarantee of accuracy"
   disclaimer, for a product that is heading towards certification?
2. Update rhythm: every release, or a fixed cycle (e.g. every 3 months, or AIRAC 56 days)?
3. Who reviews the diff report before a new file is committed?
4. Should we contact openAIP (and possibly EasyVFR) about a data licence?
5. The 239 country files: rebuild all of them from the same script, or drop the ones nothing
   loads? (Also open in the glide proposal.)
6. Where did the 10 `airfield` rows and the `freq` values come from? A rebuild has to keep
   them, and provenance has to name their source.

## Sources read

- OurAirports data page and data dictionary: https://ourairports.com/data/,
  https://ourairports.com/help/data-dictionary.html, https://github.com/davidmegginson/ourairports-data
- openAIP homepage (licence section) and exports: https://www.openaip.net,
  https://www.openaip.net/data/exports
- open flightmaps: https://www.openflightmaps.org, https://openflightmaps.org/2018/06/22/release-of-italy/
- OSM licence FAQ: https://osmfoundation.org/wiki/Licence_and_Legal_FAQ
- ENAC: https://www.enac.gov.it/aeroporti/infrastrutture-aeroportuali/avio-eli-idrosuperfici/,
  https://www.enac.gov.it/open-data/
- EUROCONTROL EAD: https://www.ead.eurocontrol.int/cms-eadbasic/opencms/en/ead-solutions/ead-basic
- X-Plane Gateway notes: https://developer.x-plane.com/?p=5583
