#!/usr/bin/env python3
"""Merge rules of build_airfields.py on hand-written OurAirports rows.

Run: python3 tools/airfields/test_build_airfields.py
"""

import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import build_airfields as b  # noqa: E402

AIRPORT_KEYS = ("ident", "type", "name", "latitude_deg", "longitude_deg", "elevation_ft", "iso_country",
                "gps_code", "icao_code", "iata_code", "local_code")


def airport(ident, typ="small_airport", name=None, lat="43.0", lon="12.0", ele="1000", country="IT", **kw):
    a = dict.fromkeys(AIRPORT_KEYS, "")
    a.update(ident=ident, type=typ, name=name or ident, latitude_deg=lat, longitude_deg=lon,
             elevation_ft=ele, iso_country=country)
    a.update(kw)
    return a


def runway(ident, length, le, he, closed="0", width="", surface="", le_heading=""):
    return {"airport_ident": ident, "length_ft": str(length), "width_ft": str(width), "surface": surface,
            "closed": closed, "le_ident": le, "he_ident": he, "le_heading_degT": le_heading}


def freq(ident, typ, mhz):
    return {"airport_ident": ident, "type": typ, "frequency_mhz": str(mhz)}


def oa(airports, runways=(), freqs=()):
    return {"airports.csv": list(airports), "runways.csv": list(runways),
            "airport-frequencies.csv": list(freqs)}


class RunwayRules(unittest.TestCase):
    def test_longest_open_runway_wins(self):
        # Bari: the old build kept the last row, the closed 512 ft one
        data = oa([airport("LIBD", "large_airport")],
                  [runway("LIBD", 9843, "07", "25", width=148, surface="ASP", le_heading="67"),
                   runway("LIBD", 512, "12", "30", closed="1", width=164)])
        rows, _ = b.merge([], data, {"IT"})
        r = rows[0]
        self.assertEqual((r["length_ft"], r["width_ft"], r["QFU"], r["heading"]), (9843, 148, "25", 67))
        self.assertEqual(r["surface"], "asphalt")

    def test_helipad_and_closed_only_give_no_runway(self):
        data = oa([airport("IT-0006")],
                  [runway("IT-0006", 2822, "18", "36", closed="1"), runway("IT-0006", 80, "H1", "")])
        rows, _ = b.merge([], data, {"IT"})
        self.assertNotIn("length_ft", rows[0])
        self.assertNotIn("QFU", rows[0])

    def test_qfu_digits_and_designator_heading(self):
        data = oa([airport("LIMC")], [runway("LIMC", 12861, "17L", "35R", surface="G")])
        r = b.merge([], data, {"IT"})[0][0]
        self.assertEqual((r["QFU"], r["heading"], r["surface"]), ("35", 350, "grass"))

    def test_missing_high_end_is_derived(self):
        data = oa([airport("X1")], [runway("X1", 1500, "07", "")])
        r = b.merge([], data, {"IT"})[0][0]
        self.assertEqual((r["QFU"], r["heading"]), ("25", 250))


class FrequencyRules(unittest.TestCase):
    def test_own_frequency_before_approach(self):
        data = oa([airport("LICP")], freqs=[freq("LICP", "APP", 120.2), freq("LICP", "TIBA", 122.6)])
        self.assertEqual(b.merge([], data, {"IT"})[0][0]["freq"], "122.600")

    def test_radio_before_ctaf(self):
        data = oa([airport("LIVV")], freqs=[freq("LIVV", "CTAF", 130), freq("LIVV", "Radio", 118.95)])
        self.assertEqual(b.merge([], data, {"IT"})[0][0]["freq"], "118.950")

    def test_out_of_airband_is_ignored(self):
        data = oa([airport("LIMN")], freqs=[freq("LIMN", "TWR", 33.832), freq("LIMN", "TWR", 122.1)])
        self.assertEqual(b.merge([], data, {"IT"})[0][0]["freq"], "122.100")

    def test_current_kept_when_source_has_none_but_only_in_airband(self):
        data = oa([airport("LIKD", country="SM"), airport("LIPA")])
        current = [{"ident": "LIKD", "name": "LIKD", "freq": "118.075", "Lat": 43.0, "Lon": 12.0},
                   {"ident": "LIPA", "name": "LIPA", "freq": "264.800", "Lat": 43.0, "Lon": 12.0}]
        rows, _ = b.merge(current, data, {"IT", "SM"})
        self.assertEqual([r["freq"] for r in rows], ["118.075", ""])


class MergeRules(unittest.TestCase):
    def test_add_drop_keep_and_order(self):
        data = oa([airport("A1"), airport("CLOSED", "closed"), airport("NEW"), airport("FR1", country="FR")])
        local = {"type": "airfield", "name": "Cosenza", "Lat": 39.5, "Lon": 16.2, "Ele": 180, "freq": "130.000"}
        current = [{"ident": "CLOSED", "name": "x", "Lat": 43.0, "Lon": 12.0}, local,
                   {"ident": "A1", "name": "A1", "Lat": 43.0, "Lon": 12.0}]
        rows, rep = b.merge(current, data, {"IT"})
        self.assertEqual([r.get("ident", r["name"]) for r in rows], ["Cosenza", "A1", "NEW"])
        self.assertIs(rows[0], local)  # kept untouched
        self.assertEqual(len(rep["dropped"]), 1)
        self.assertEqual([r["ident"] for r in rep["added"]], ["NEW"])  # FR not in the countries

    def test_match_by_gps_code_and_duplicates(self):
        data = oa([airport("IT-0476")])
        current = [{"ident": "IT-0476", "name": "a", "Lat": 43.0, "Lon": 12.0},
                   {"gps_code": "IT-0476", "name": "b", "Lat": 43.0, "Lon": 12.0}]
        rows, rep = b.merge(current, data, {"IT"})
        self.assertEqual(len(rows), 1)
        self.assertEqual(rep["dropped"][0][1], "duplicate of IT-0476")

    def test_row_format(self):
        data = oa([airport("IT-0001", ele="768", local_code="TOMAZ"), airport("IT-0002", ele="82.02"),
                   airport("IT-0003", ele="")])
        rows = b.merge([], data, {"IT"})[0]
        self.assertEqual(rows[0]["Ele"], 234.1)
        self.assertEqual(rows[1]["Ele"], 25)          # whole metres are written as integers
        self.assertIsInstance(rows[1]["Ele"], int)
        self.assertEqual(rows[2]["Ele"], 0)
        self.assertEqual(rows[0]["gps_code"], "IT-0001")  # falls back to ident
        self.assertEqual(rows[0]["local_code"], "TOMAZ")
        self.assertNotIn("local_code", rows[1])          # left out when empty, as before
        self.assertEqual(list(rows[0])[:7], ["type", "name", "gps_code", "freq", "Lat", "Lon", "Ele"])


class Overrides(unittest.TestCase):
    def test_override_replaces_and_is_reported(self):
        data = oa([airport("LIME")], freqs=[freq("LIME", "TWR", 126.875)])
        current = [{"ident": "LIME", "name": "LIME", "freq": "126.750", "Lat": 43.0, "Lon": 12.0}]
        o = [{"ident": "LIME", "freq": "125.875", "checked": "2026-12-10", "why": "typo"}]
        rows, rep = b.merge(current, data, {"IT"}, o)
        self.assertEqual(rows[0]["freq"], "125.875")
        self.assertEqual(rep["override"][0][3:5], ("126.875", "125.875"))
        self.assertEqual(rep["freq"][0][2:], ("126.750", "125.875"))  # the change list shows the final value

    def test_override_is_not_stale_on_a_rerun(self):
        # Comiso: OurAirports has no frequency; the second run must still apply the override
        data = oa([airport("LICB")])
        o = [{"ident": "LICB", "freq": "125.275"}]
        first, _ = b.merge([], data, {"IT"}, o)
        second, rep = b.merge(first, data, {"IT"}, o)
        self.assertEqual(second[0]["freq"], "125.275")
        self.assertEqual((len(rep["override"]), rep["override_unused"]), (1, []))

    def test_stale_and_unknown_overrides_are_reported(self):
        data = oa([airport("A1")], freqs=[freq("A1", "TWR", 122.1)])
        o = [{"ident": "A1", "freq": "122.100"}, {"ident": "GONE", "freq": "130.000"}]
        rows, rep = b.merge([], data, {"IT"}, o)
        self.assertEqual(rows[0]["freq"], "122.100")
        self.assertEqual([u[0] for u in rep["override_unused"]], ["A1", "GONE"])

    def test_shipped_overrides_file_is_valid(self):
        with open(b.DEFAULT_OVERRIDES, encoding="utf-8") as f:
            entries = b.json.load(f)["fields"]
        for e in entries:
            self.assertTrue(e.get("ident") and e.get("checked") and e.get("why"), e)
            if "freq" in e:
                self.assertTrue(b.in_airband(e["freq"]), e)


class SurfaceMap(unittest.TestCase):
    def test_codes(self):
        cases = {"ASP": "asphalt", "ASFALT": "asphalt", "Asphalt": "asphalt", "CON": "concrete",
                 "concrete": "concrete", "G": "grass", "GRS": "grass", "TURF": "grass", "GRASS": "grass",
                 "GRE": None, "gravel": "gravel", "SOD": "grass", "SAN": "dirt", "dirt": "dirt", "SOIL-GRASS": "grass", "GROUND": "dirt", "WATER": "water",
                 "UNK": None, "": None}
        for text, want in cases.items():
            self.assertEqual(b.map_surface(text), want, text)


if __name__ == "__main__":
    unittest.main()
