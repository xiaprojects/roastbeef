#!/usr/bin/env python3
"""Rebuild the Italian airfield database from OurAirports.

Reads OurAirports airports.csv, runways.csv and airport-frequencies.csv (downloaded, or from a
folder given with --oa-dir), merges them into the current web/settings/db.airfields.json and
writes the result, with a Markdown report of every change.

Merge rules (docs/tech-debt/airfield-database-sources.md):

- An OurAirports small, medium or large airport in the chosen countries (IT, SM) is a field.
- A current row is matched by `ident`, else by `gps_code`. Matched rows take the OurAirports
  values; the row keeps its place in the file. New fields go at the end, in OurAirports order.
- A current row that OurAirports now lists as closed, a heliport or a seaplane base is dropped.
- A current row OurAirports does not know at all (the hand-added `airfield` rows) is kept as it is.
- Runway: the longest open runway (the old build kept the last row: Bari got its 512 ft one).
- tools/airfields/overrides.json: checked corrections (with sources and date) replace the
  OurAirports value afterwards; the report lists them and the ones OurAirports has caught up with.
- The row format is the one the HMI reads: `Ele` metres, `freq` "%.3f" MHz, the field's own
  (TWR, AFIS, Radio, ... before APP or FIS; the current one is kept when OurAirports has none), `QFU` the high-end designator, `heading` the true heading of the low end
  when known, else QFU x 10. New: `surface` (asphalt, concrete, grass, dirt, gravel, water,
  snow), left out when unknown.

Usage:
    python3 tools/airfields/build_airfields.py --report /tmp/report.md          # dry run
    python3 tools/airfields/build_airfields.py --write --report /tmp/report.md  # write files
"""

import argparse
import csv
import io
import json
import math
import os
import sys
import urllib.request

OA_URL = "https://davidmegginson.github.io/ourairports-data/"
OA_FILES = ("airports.csv", "runways.csv", "airport-frequencies.csv")
FIELD_TYPES = ("small_airport", "medium_airport", "large_airport")
FT_TO_M = 0.3048

REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
DEFAULT_DB = os.path.join(REPO, "web", "settings", "db.airfields.json")
DEFAULT_OVERRIDES = os.path.join(os.path.dirname(os.path.abspath(__file__)), "overrides.json")
DEFAULT_COUNTRY_FILE = os.path.join(REPO, "web", "settings", "databases", "airfields_with_freq", "IT.json")

# OurAirports surface is free text. Order matters: the first match wins.
SURFACES = (
    ("water", ("WATER", "WAT")),
    ("snow", ("SNOW", "ICE", "GLACIER")),
    ("concrete", ("CON", "PEM")),
    ("asphalt", ("ASP", "ASF", "BIT", "TAR", "PAVED", "MAC")),
    ("grass", ("GRASS", "GRS", "TURF", "GRAS", "ERBA", "PRATO", "SOD")),
    ("gravel", ("GRAVEL", "GRV", "GRAV")),
    ("dirt", ("DIRT", "SOIL", "GROUND", "EARTH", "CLAY", "SAND", "SAN", "TERRA", "STERRATO")),
)


def map_surface(text):
    """OurAirports surface text -> asphalt/concrete/grass/... or None when unknown."""
    t = (text or "").strip().upper()
    if not t or t in ("UNK", "U", "UNKNOWN", "GRE"):  # GRE: gravel or graded earth, undocumented
        return None
    if t == "G":  # OurAirports Italy uses a bare G for grass (146 runways)
        return "grass"
    for name, keys in SURFACES:
        if any(t.startswith(k) or k in t for k in keys):
            return name
    return None


def read_csv(text):
    return list(csv.DictReader(io.StringIO(text)))


def load_ourairports(oa_dir):
    """Returns dict name -> rows for the three OurAirports files, from oa_dir or the web."""
    out = {}
    for name in OA_FILES:
        if oa_dir:
            with open(os.path.join(oa_dir, name), encoding="utf-8", newline="") as f:
                out[name] = read_csv(f.read())
        else:
            with urllib.request.urlopen(OA_URL + name, timeout=120) as r:
                out[name] = read_csv(r.read().decode("utf-8"))
    return out


def to_int(s):
    try:
        return int(float(s))
    except (TypeError, ValueError):
        return None


def designator_number(ident):
    """'25L' -> 25, '07' -> 7, 'H1' or '' -> None."""
    digits = ""
    for ch in (ident or "").strip():
        if ch.isdigit():
            digits += ch
        else:
            break
    n = to_int(digits) if digits else None
    return n if n is not None and 1 <= n <= 36 else None


def pick_runway(runways):
    """The longest open runway with a usable designator; None if there is none."""
    best = None
    for r in runways:
        if r.get("closed") == "1":
            continue
        if designator_number(r.get("le_ident")) is None and designator_number(r.get("he_ident")) is None:
            continue  # helipads (H1) and lettered strips: no direction to draw
        if best is None or (to_int(r.get("length_ft")) or 0) > (to_int(best.get("length_ft")) or 0):
            best = r
    return best


# VHF airband the radio tunes. Frequency types of the field itself, best first. Anything else (APP, FIS, ATIS, GND, ...) is
# only taken when the field lists nothing of its own.
AIRBAND_MHZ = (118.0, 136.99)
OWN_FREQ_TYPES = ("TWR", "AFIS", "INFO", "RADIO", "A/G", "AG", "UNICOM", "TIBA", "CTAF", "MULTICOM", "ARCAL")


def in_airband(text):
    try:
        return AIRBAND_MHZ[0] <= float(text) <= AIRBAND_MHZ[1]
    except (TypeError, ValueError):
        return False


def pick_freq(freqs):
    """The field's own frequency as "%.3f" MHz, "" when OurAirports lists none."""
    best, best_rank = "", None
    for i, f in enumerate(freqs):
        try:
            v = float(f["frequency_mhz"])
        except (TypeError, ValueError):
            continue
        if not AIRBAND_MHZ[0] <= v <= AIRBAND_MHZ[1]:
            continue  # military UHF/low VHF (33.832, 142.050, 264.800): the radio cannot tune it
        mhz = "%.3f" % v
        kind = (f.get("type") or "").strip().upper()
        rank = OWN_FREQ_TYPES.index(kind) if kind in OWN_FREQ_TYPES else len(OWN_FREQ_TYPES)
        if best_rank is None or (rank, i) < best_rank:
            best, best_rank = mhz, (rank, i)
    return best


def metres(ft):
    """Feet text -> metres, one decimal, written as an integer when whole (25, not 25.0)."""
    try:
        m = round(float(ft) * FT_TO_M, 1)
    except (TypeError, ValueError):
        return 0
    return int(m) if m == int(m) else m


def build_row(a, runways, freqs):
    """One db.airfields.json row from an OurAirports airport, its runways and frequencies."""
    row = {
        "type": a["type"],
        "name": a["name"],
        "gps_code": a["gps_code"] or a["ident"],
        "freq": "",
        "Lat": float(a["latitude_deg"]),
        "Lon": float(a["longitude_deg"]),
        "Ele": metres(a["elevation_ft"]),
    }
    row["freq"] = pick_freq(freqs)
    if a["local_code"]:
        row["local_code"] = a["local_code"]
    row["ident"] = a["ident"]
    row["iso_country"] = a["iso_country"]
    for k in ("icao_code", "iata_code"):
        if a[k]:
            row[k] = a[k]
    r = pick_runway(runways)
    if r is not None:
        length = to_int(r.get("length_ft"))
        width = to_int(r.get("width_ft"))
        if length:
            row["length_ft"] = length
        if width:
            row["width_ft"] = width
        he = designator_number(r.get("he_ident"))
        le = designator_number(r.get("le_ident"))
        if he is None:
            he = le + 18 if le <= 18 else le - 18
        row["QFU"] = "%02d" % he  # digits only, as the committed file has them ("35", not "35R")
        true_hdg = to_int(r.get("le_heading_degT"))
        row["heading"] = true_hdg if true_hdg is not None else he * 10
        surface = map_surface(r.get("surface"))
        if surface:
            row["surface"] = surface
    return row


def distance_m(lat1, lon1, lat2, lon2):
    p = math.pi / 180
    a = (math.sin((lat2 - lat1) * p / 2) ** 2
         + math.cos(lat1 * p) * math.cos(lat2 * p) * math.sin((lon2 - lon1) * p / 2) ** 2)
    return 2 * 6371000 * math.asin(math.sqrt(a))


def merge(current, oa, countries, overrides=()):
    """Returns (rows, report) where report is a dict of change lists."""
    airports = oa["airports.csv"]
    by_ident = {a["ident"]: a for a in airports}
    by_gps = {}
    for a in airports:
        if a["gps_code"]:
            by_gps.setdefault(a["gps_code"], a)
    runways, freqs = {}, {}
    for r in oa["runways.csv"]:
        runways.setdefault(r["airport_ident"], []).append(r)
    for f in oa["airport-frequencies.csv"]:
        freqs.setdefault(f["airport_ident"], []).append(f)

    rep = {k: [] for k in ("added", "dropped", "kept_local", "renamed", "moved", "elevation",
                           "runway", "freq", "codes", "type", "surface_added",
                           "override", "override_unused")}
    todo = {o["ident"]: o for o in overrides}
    out, seen = [], set()
    for old in current:
        a = None
        if old.get("ident") in by_ident:
            a = by_ident[old["ident"]]
        elif old.get("gps_code") and old["gps_code"] in by_ident:
            a = by_ident[old["gps_code"]]
        elif old.get("gps_code") and old["gps_code"] in by_gps:
            a = by_gps[old["gps_code"]]
        if a is None:
            out.append(old)
            rep["kept_local"].append(old)
            continue
        if a["ident"] in seen:
            rep["dropped"].append((old, "duplicate of %s" % a["ident"]))
            continue
        if a["type"] not in FIELD_TYPES:
            rep["dropped"].append((old, "OurAirports type now '%s'" % a["type"]))
            seen.add(a["ident"])
            continue
        new = build_row(a, runways.get(a["ident"], []), freqs.get(a["ident"], []))
        if a["ident"] in todo:  # judged against the OurAirports value, before keeping ours
            apply_override(new, todo.pop(a["ident"]), rep)
        if not new["freq"] and in_airband(old.get("freq")):
            new["freq"] = old["freq"]  # OurAirports lists none: absence is not evidence, keep ours
        seen.add(a["ident"])
        out.append(new)
        compare(old, new, rep)

    for a in airports:
        if a["iso_country"] in countries and a["type"] in FIELD_TYPES and a["ident"] not in seen:
            new = build_row(a, runways.get(a["ident"], []), freqs.get(a["ident"], []))
            if a["ident"] in todo:
                apply_override(new, todo.pop(a["ident"]), rep)
            out.append(new)
            rep["added"].append(new)
    for ident in todo:
        rep["override_unused"].append((ident, "no such field"))
    return out, rep


def apply_override(row, o, rep):
    """Replace the fields of one row named in an overrides.json entry, and report it."""
    for k, v in o.items():
        if k in ("ident", "checked", "why"):
            continue
        if row.get(k) == v:
            rep["override_unused"].append((o["ident"], "%s is already %s from OurAirports" % (k, v)))
        else:
            rep["override"].append((o["ident"], row["name"], k, row.get(k, ""), v, o.get("why", "")))
            row[k] = v


def compare(old, new, rep):
    who = new["ident"]
    if old.get("name") != new["name"]:
        rep["renamed"].append((who, old.get("name"), new["name"]))
    if old.get("type") != new["type"]:
        rep["type"].append((who, new["name"], old.get("type"), new["type"]))
    d = distance_m(old.get("Lat", 0), old.get("Lon", 0), new["Lat"], new["Lon"])
    if d > 100:
        rep["moved"].append((who, new["name"], round(d)))
    oe, ne = old.get("Ele") or 0, new["Ele"] or 0
    if abs(oe - ne) > 3:
        rep["elevation"].append((who, new["name"], oe, ne))
    o = (old.get("length_ft"), old.get("width_ft"), old.get("QFU"))
    n = (new.get("length_ft"), new.get("width_ft"), new.get("QFU"))
    if o != n:
        rep["runway"].append((who, new["name"], o, n))
    if (old.get("freq") or "") != new["freq"]:
        rep["freq"].append((who, new["name"], old.get("freq") or "", new["freq"]))
    for k in ("gps_code", "local_code", "icao_code", "iata_code"):
        if (old.get(k) or "") != (new.get(k) or ""):
            rep["codes"].append((who, k, old.get(k) or "", new.get(k) or ""))
    if "surface" in new:
        rep["surface_added"].append(who)


def fmt_runway(t):
    length, width, qfu = t
    if length is None and qfu is None:
        return "none"
    return "%s x %s ft, QFU %s" % (length if length is not None else "?",
                                   width if width is not None else "?",
                                   qfu if qfu is not None else "?")


def report_markdown(rows, rep, current, source_note):
    L = ["# Airfield database rebuild report", "", source_note, ""]
    L.append("| | Count |")
    L.append("|---|---|")
    L.append("| Rows before | %d |" % len(current))
    L.append("| Rows after | %d |" % len(rows))
    for k, label in (("added", "Added (new in OurAirports)"),
                     ("dropped", "Dropped (closed, heliport, duplicate)"),
                     ("kept_local", "Kept as they are (not in OurAirports)"),
                     ("renamed", "Renamed"), ("type", "Type changed"),
                     ("moved", "Moved more than 100 m"),
                     ("elevation", "Elevation changed more than 3 m"),
                     ("runway", "Runway changed (length, width or QFU)"),
                     ("freq", "Frequency changed"), ("codes", "Code changed"),
                     ("surface_added", "Rows with a runway surface (new field)"),
                     ("override", "Overrides applied (overrides.json)"),
                     ("override_unused", "Overrides not needed any more")):
        L.append("| %s | %d |" % (label, len(rep[k])))
    L.append("")

    def section(title, items, line):
        if not items:
            return
        L.append("## %s (%d)" % (title, len(items)))
        L.append("")
        for it in items:
            L.append("- " + line(it))
        L.append("")

    section("Added", rep["added"], lambda r: "%s %s (%s), %s" % (
        r["ident"], r["name"], r["type"], fmt_runway((r.get("length_ft"), r.get("width_ft"), r.get("QFU")))))
    section("Dropped", rep["dropped"], lambda t: "%s %s: %s" % (
        t[0].get("ident") or t[0].get("gps_code"), t[0].get("name"), t[1]))
    section("Kept as they are, not in OurAirports", rep["kept_local"], lambda r: "%s (%s)%s" % (
        r.get("name"), r.get("type"), ", " + r["gps_code"] if r.get("gps_code") else ""))
    section("Overrides applied (tools/airfields/overrides.json)", rep["override"],
            lambda t: "%s %s: %s '%s' -> '%s' (%s)" % t)
    section("Overrides not needed any more: remove them", rep["override_unused"], lambda t: "%s: %s" % t)
    section("Runway changed", rep["runway"], lambda t: "%s %s: %s -> %s" % (
        t[0], t[1], fmt_runway(t[2]), fmt_runway(t[3])))
    section("Frequency changed", rep["freq"], lambda t: "%s %s: '%s' -> '%s'" % t)
    section("Elevation changed", rep["elevation"], lambda t: "%s %s: %s m -> %s m" % t)
    section("Moved", rep["moved"], lambda t: "%s %s: %d m" % t)
    section("Renamed", rep["renamed"], lambda t: "%s: %s -> %s" % t)
    section("Type changed", rep["type"], lambda t: "%s %s: %s -> %s" % t)
    section("Code changed", rep["codes"], lambda t: "%s %s: '%s' -> '%s'" % t)
    return "\n".join(L)


def write_json(path, rows):
    # Same layout as the committed file: 2-space indent, UTF-8, LF, no final newline.
    with open(path, "w", encoding="utf-8", newline="\n") as f:
        f.write(json.dumps(rows, indent=2, ensure_ascii=False))


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[1])
    ap.add_argument("--oa-dir", help="folder with the OurAirports CSV files (default: download)")
    ap.add_argument("--current", default=DEFAULT_DB, help="current database (default: %(default)s)")
    ap.add_argument("--countries", default="IT,SM", help="ISO countries to add new fields from")
    ap.add_argument("--write", action="store_true",
                    help="write db.airfields.json and the IT country file (default: dry run)")
    ap.add_argument("--out", action="append",
                    help="file to write (repeatable; default: db.airfields.json and IT.json)")
    ap.add_argument("--overrides", default=DEFAULT_OVERRIDES,
                    help="checked corrections applied after the merge (default: %(default)s; '' for none)")
    ap.add_argument("--report", help="write the Markdown report here (default: stdout)")
    args = ap.parse_args(argv)

    with open(args.current, encoding="utf-8") as f:
        current = json.load(f)
    oa = load_ourairports(args.oa_dir)
    overrides = []
    if args.overrides:
        with open(args.overrides, encoding="utf-8") as f:
            overrides = json.load(f)["fields"]
    rows, rep = merge(current, oa, set(args.countries.split(",")), overrides)

    note = "Source: OurAirports (public domain), %s. Countries: %s." % (
        "files in " + args.oa_dir if args.oa_dir else OA_URL, args.countries)
    text = report_markdown(rows, rep, current, note)
    if args.report:
        with open(args.report, "w", encoding="utf-8", newline="\n") as f:
            f.write(text + "\n")
    else:
        print(text)

    if args.write:
        for path in args.out or [DEFAULT_DB, DEFAULT_COUNTRY_FILE]:
            write_json(path, rows)
            print("wrote %s (%d rows)" % (path, len(rows)), file=sys.stderr)
    else:
        print("dry run: nothing written (use --write)", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
