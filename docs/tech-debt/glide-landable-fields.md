# Landable Fields for Glide Help

**Status: proposal, 2026-12-09. Nothing built, no data file changed.** Owner: xiaprojects.

**Question this answers:** the GLIDE list on the Airfields plate (`docs/glide-range.md`) can
only offer the fields it knows. Which fields does RB-01 know today, which ones does a pilot
need after an engine failure, where could the rest come from, and in what order should we
add them?

## Decisions recorded

- **No automatic opening of the GLIDE list on engine-out** (owner, 2026-12-09). The pilot
  opens it. This document is about the data, not about engine-out detection.
- **This document changes no data.** `db.airfields.json` and the other files under
  `web/settings/` stay as they are until the owner picks an option below.

## What `db.airfields.json` holds today (measured 2026-12-09)

Measured with a Python script over `web/settings/db.airfields.json` in the working tree. The
same 667 rows are in `web/settings/databases/airfields_with_freq/IT.json`. The two files differ
in one value: the LIRZ frequency, 118.100 against 118.105.

| What | Count |
|---|---|
| Rows | **667** |
| Type `small_airport` / `medium_airport` / `large_airport` / `airfield` | 584 / 57 / 16 / 10 |
| `iso_country` `IT` / missing | 649 / 18 (the 10 `airfield` rows and 8 others, all in Italy or San Marino by position) |
| `Ele` 0 or missing (glide help then takes the terrain grid) | **109** (105 `small_airport`, 4 `airfield`) |
| `Ele` unit | metres (LIRZ 212.4, LIMC 234.1) |
| With `length_ft` | **335** (all 73 medium and large, 262 of 584 small) |
| With `width_ft` | 292 |
| With `QFU` / `heading` | 337 / 337 (2 have a QFU and no length) |
| With a runway surface field | **0**: the schema has no surface at all |
| With `freq` | 187 |
| With `icao_code` | 72 |
| `services` | 0 |
| Closed fields marked | 0: the schema has no "closed" type or flag |
| Duplicate positions | 0 |
| Extent | 35.5–46.9° N, 6.8–18.4° E |
| Outside the shipped terrain grid (37–47° N, 4–19° E): glide help cannot judge them | 8 (Sicily south of 37° N, Lampedusa, Pantelleria) |

**Runway lengths** of the 335 rows that have one: median 1,969 ft; under 1,000 ft: 25; under
1,300 ft: 52; under 1,640 ft (500 m): 118; under 2,000 ft: 172.

**Quality problems seen while measuring** (not checked one by one):

- Some lengths are wrong. Lugo is listed at 50 ft, Bari Karol Wojtyła at 512 ft (a large
  airport), and Biella-Cerrione at 331 ft. A length filter built on this data would hide
  real airports. (2026-12-10: these come from the import keeping the wrong runway row.
  OurAirports lists Bari at 9,843 and 512 ft; see
  [airfield-database-sources.md](airfield-database-sources.md).)
- 8 rows are glacier landing sites ("Rutor Glacier Altiport", "Ghiacciaio del Lys", …). They
  are not landable fields for a glide and today they appear in the GLIDE list if they are in reach.
- The rows carry no source and no date. `docs/certification/provenance.md` lists airfields as
  "To be documented", and agent task AT-14 (DO-200B data chain) covers the same gap.

**The rest of the world is already on the card.** `web/settings/databases/airfields_with_freq/`
has 239 country files with 47,366 rows in the same schema (FR 1,191, CH 68), including
`length_ft` on 28,631 of them. Nothing in the code reads these files. Only `db.airfields.json`
is loaded, by the Airfields plate, the autopilot plate and `main/terrain.go`.

## The gaps

| Gap | Why it matters for a glide | Today |
|---|---|---|
| **Ultralight fields** (aviosuperfici, campi di volo) | The densest network in Italy, and the nearest field after an engine failure in the Po plain is often one of them | Many are in (the 524 `IT-` idents), but there is no way to tell how complete the list is. The 109 rows without elevation are mostly these |
| **Glider sites** | Long grass, often in valleys under the ridges where a glide ends | Not marked as such. Some are in as `small_airport` |
| **Private strips** | Often the only flat ground in a valley | Only those in OurAirports |
| **Emergency fields and outlanding fields** (fields chosen in advance as landable, not aerodromes) | In the Alps and the Apennines these are the only option once the airfields are out of reach | None |
| **Runway length against the aircraft** | A field too short for the aircraft should not be offered first | `aircraft.json` has no landing distance; 322 small fields have no length; some lengths are wrong |
| **Surface** | Grass, asphalt, water, snow (the glacier sites) | No surface field |
| **Closed or seasonal fields** | Offering a closed field is worse than offering none | No flag |
| **Abroad** | Corsica, Switzerland, Austria, Slovenia, Croatia are in glide reach from Italian border areas | Not loaded, although the files are on the card. The terrain grid also stops at 47° N |

## Candidate sources

Licence notes are what we know now. **Each one must be checked against the source's current
terms before any data ships**, because RB-01 is sold (dual licence) and the image is public.

| Source | What it adds | Licence (to confirm) | Notes |
|---|---|---|---|
| **OurAirports** (`airports.csv`, `runways.csv`) | Airports and many small fields worldwide; `runways.csv` has length, width, **surface**, lighted, **closed** per runway end | Public domain, as OurAirports states | The current schema follows it (`docs/manual-answers/RB-01.md`, Q-01A-4ed19). The cheapest source to rebuild from. Lengths are crowd-sourced: the errors above may come from here |
| **openAIP** (airports API / export) | Airports, ultralight fields, glider sites, runway surface and length, frequencies, maintained by the community | CC BY-NC 4.0 is our understanding: **non-commercial**. Commercial use needs an agreement with openAIP | The best coverage for glider and ultralight sites in Europe. The map already uses openAIP tiles online, with the API key inherited from Stratux |
| **National AIP** (ENAV AIP Italia, AD 2 and AD 3) | Certified aerodromes, exact elevation and runways | State data, copyright of the provider; reuse terms differ per state | Small count, high quality. Mostly already in OurAirports |
| **National ultralight / Aero Club lists** (Aero Club d'Italia and ENAC aviosuperfici lists, regional lists) | Ultralight fields with operator and runway | Varies. Often published without a clear reuse licence | Ask the publisher. Possibly the best Italian ultralight source |
| **Glider outlanding catalogues** (club "campi fuori campo" lists, SeeYou `.cup` turnpoint files with landable flags, e.g. soaringweb.org) | Outlanding fields with surface and length, chosen by glider pilots | Varies per author, often free for personal use only | The only source for emergency fields. Best handled as a pilot's own file (option B) so that no redistribution is needed |
| **User-added fields** | The pilot's own strips, fields known locally | The pilot's own | Needs no licence. Also covers fields every other source lacks |

## How the data would get in

### A. Rebuild script (the shipped database)

A script in `tools/` (e.g. `tools/airfields/build_airfields.py`) builds `db.airfields.json`, and
the per-country files, from named sources at a recorded date. It adds the missing fields
(`surface`, `closed`, `source`, `updated`), drops or flags the glacier sites, and writes the
source and date into the provenance table.

- For: one reviewed file, the same for everyone, the DO-200B chain (AT-14) gets its input.
- Against: only sources whose licence allows redistribution (OurAirports, yes; openAIP, not
  without an agreement). Each update is an image or OTA release.

### B. A pilot's own landable-fields file, merged at load

A second file, e.g. `settings/landable.user.json` (or the pilot's `.cup` file converted on
import), in the same schema plus `surface`, `lengthM`, `note`. The Airfields plate and
`main/terrain.go` load it with `db.airfields.json`. A user row with the same `ident` replaces
the shipped one; any other row is added. Settings could offer an upload and an editor, as for the
checklist.

- For: covers outlanding fields and private strips; no redistribution, so no licence problem;
  the pilot knows the fields and owns the choice.
- Against: unreviewed data in a safety function; it must be shown as the pilot's own (a marker in
  the list); it must survive OTA updates (the settings folder lives on `/boot/firmware/rb`, so it
  should).

### C. Cloud

RB-Cloud serves a regional landable-fields file to the aircraft (as the uploader already talks
to `list_files.php`), built by option A on the server, or shared between pilots of a club.

- For: updates without an image; a club can share its outlanding list.
- Against: needs internet on the ground, a server-side process, and the same licence limits as
  A for anything we redistribute.

## Filters glide help would need

| Filter | Source of the value | Default | Note |
|---|---|---|---|
| Minimum runway length | New `aircraft.json` `bestGlide.minRunwayM` (landing distance over 15 m obstacle, from the POH, plus a margin) | 0 = off | A field **without** a length is kept and marked "length unknown", not dropped: 322 small fields have none |
| Surface | New field per row; `bestGlide.surfaces` allowed (e.g. `["asphalt","grass"]`) | all except water and snow/glacier | Needs option A or B for the data |
| Closed fields | `closed` from OurAirports `runways.csv` / openAIP | closed fields are dropped | |
| Glacier and altiport sites | type or surface | dropped for aeroplanes | Today's 8 glacier rows |
| Pilot's own fields | option B | always shown, marked | |
| Wind on the runway | QFU + wind estimate | not a filter: show the headwind / crosswind in the row | Later |

## Recommended order

| Step | What | Effort | Needs the owner |
|---|---|---|---|
| 1 | **Mark, do not filter:** show "length unknown" and the listed length in the GLIDE row; hide the 8 glacier sites from GLIDE by name/ident list in code, not in the data | S | yes: agree the glacier exclusion |
| 2 | **Pilot's own landable-fields file (B)**, merged at load in the plate and `main/terrain.go`, with a marker in the list; import of a `.cup` file | M | yes: file name, schema, whether terrain alerts use it too |
| 3 | **Rebuild script (A) from OurAirports** with `runways.csv`: surface, closed, length cross-check (flag a length far below the type's norm, e.g. Bari 512 ft), `source` and `updated` per row; provenance entry; then load the neighbouring countries' files near the border | M | yes: confirm OurAirports as the source, the update rhythm |
| 4 | **Filters:** `bestGlide.minRunwayM` and surfaces in Settings → Aircraft → Best Glide, applied in `glideFieldsInReach` | S | yes: the defaults |
| 5 | **openAIP or national ultralight lists**, only after a written licence agreement | M + agreement | yes: contact openAIP / Aero Club |
| 6 | **Cloud distribution (C)** of club outlanding lists | L | yes: RB-Cloud scope |

Steps 1 and 2 give the most safety per hour: the pilot's own outlanding fields are exactly
what no public source has, and they need no licence.

## Open questions

1. Who maintains `db.airfields.json` today, from which source and on which date? (Also open
   in provenance and AT-14.)
2. Are the 239 country files on the card meant to be loaded (by position, or by a country
   setting), or are they leftovers?
3. Should the glacier sites stay in the Airfields list and only leave GLIDE, or leave both?
4. Pilot's own file: one file per display or per aircraft on RB-Cloud? Should terrain alerts
   (`main/terrain.go`, TER inhibit near the destination field) also count these fields?
5. Is a commercial openAIP agreement worth asking for, given the partner app (EasyVFR 4) already
   covers aeronautical data?
6. Minimum runway length for the test aircraft, and whether a field without a known length should be
   listed after the ones with a sufficient length, or among them by arrival height.
7. Should the terrain grid on the card extend past 47° N (Switzerland, Austria), so that
   border fields can be judged?
