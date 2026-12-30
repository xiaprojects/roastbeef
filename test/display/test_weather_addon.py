"""The weather addon (#/addons/weather): METAR and TAF near the aircraft, decoded in the page,
the reference station on the float bridge, the raw reports on the console, the OAT ground check.
docs/tech-debt/metar-taf.md, WX-0nn.

The page reads its reports from the /weather websocket in the FIS-B shape (services/
serviceweather.js): the fake backend sends each /wx answer there as main/wx.go does, and a
UAT-style report pushed there alone shows up too.

The fake backend answers /wx/metar and /wx/taf with reports recorded from aviationweather.gov
on 2026-12-09 (fixtures/wx/), their observation times moved to a few minutes ago, and
the clock of the page set to that evening, so nothing depends on the day the suite runs. The decoder itself is checked in the
page against the provider's own decoded fields and the hand-written cases (wxcrosscheck.js,
also runnable alone with node). The addon is not in the fixture's /addons: the suite adds it.
Screenshots go to shots/weather_*.png.
"""

import copy
import json
import math
import os
import sys
import time

import keypadtest as kt
from plates import Result

HERE = os.path.dirname(os.path.abspath(__file__))
WX = os.path.join(HERE, "fixtures", "wx")
READY = "[ui-view] .addonWxView .addonWxRow"
ADDON = {"controller": "WeatherCtrl", "hash": "/addons/weather", "html": "addons/weather.html",
         "js": "addons/js/weather.js", "name": "weather"}

# Parked at LIRZ (Perugia): METAR 05/03, station elevation 206 m
LIRZ = {"GPSLatitude": 43.0959, "GPSLongitude": 12.5132, "GPSAltitudeMSL": 676.0, "GPSFixQuality": 1,
        "GPSGroundSpeed": 0.0}


# The reports are of one evening: with the clock of another day the forecast has ended. The page
# and this suite run as on 2026-12-09, 20:00 UTC
OFFSET = 1796846400 - time.time()
PAGE_CLOCK = """(() => { const Real = Date, offset = %d;
    window.Date = class extends Real {
        constructor(...a) { if (a.length) super(...a); else super(Real.now() + offset); }
        static now() { return Real.now() + offset; }
    }; })()""" % (OFFSET * 1000)


def clock():
    return time.time() + OFFSET


def load(name):
    with open(os.path.join(WX, name)) as fh:
        return json.load(fh)


def fresh(reports, minutes=10):
    """The recorded reports observed `minutes` ago."""
    out = copy.deepcopy(reports)
    for o in out:
        if "obsTime" in o:
            o["obsTime"] = int(clock()) - minutes * 60
    return out


METARS = load("metar-italy.json")
TAFS = load("taf-world.json")


def setup(d):
    d.srv.rest["/addons"] = d.srv.rest["/addons"] + [ADDON]
    d.srv.rest["/wx/metar"] = fresh(METARS)
    d.srv.rest["/wx/taf"] = copy.deepcopy(TAFS)
    d.srv.situation.update(LIRZ)
    d.srv.rest["/getEMS"] = {"outsidetemperature": 5.5, "enginerpm": 0}


def ready(d):
    d.page.wait("""(() => { const i = angular.element(document.body).injector();
                            return !!i && !!i.get('$state').get('weather'); })()""", timeout=15, label="addon")
    d.page.eval("localStorage.removeItem('wx.reference')")
    kt.route(d, "addons/weather", READY)
    d.page.pump(1.0)


def posts(d):
    """The bodies posted to /bridge/float, decoded."""
    return [json.loads(b) for p, b in d.srv.posted if p.split("?")[0] == "/bridge/float"]


def scope(d, expr):
    return d.page.eval("angular.element(document.querySelector('[ui-view] .addonWxView')).scope().%s" % expr)


ROWS = """[...document.querySelectorAll('[ui-view] .addonWxRow')].map(r => ({
    cat: r.querySelector('.addonWxCat').textContent.trim(),
    name: r.querySelector('.addonWxName').textContent.replace(/\\s+/g, ' ').trim(),
    line: r.querySelector('.addonWxLine').textContent.trim() }))"""


def click(d, selector, text=None):
    js = """(() => { const els = [...document.querySelectorAll('[ui-view] %s')]
                      .filter(e => %s);
                    if (!els.length) return false; els[0].click(); return true; })()""" % (
        selector, "e.textContent.indexOf(%s) >= 0" % json.dumps(text) if text else "true")
    ok = d.page.eval(js)
    d.page.pump(0.6)
    return ok


def wx_lines(d):
    return [t for k, t in d.page.console if t.startswith("WX ")]


def check_decoder(d, res):
    with open(os.path.join(HERE, "wxcrosscheck.js")) as fh:
        d.page.eval(fh.read().split('if (typeof module !== "undefined"')[0] + "; window.wxCrossCheck = wxCrossCheck; window.wxHandCheck = wxHandCheck; true")
    metars = METARS + load("metar-world.json")
    fails = d.page.eval("wxCrossCheck(WxDecode, %s, %s)" % (json.dumps(metars), json.dumps(TAFS)))
    res.check(fails == [], "decoder agrees with the provider's fields on %d METARs and %d TAFs" % (len(metars), len(TAFS)),
              fails[:6])
    hand = load("hand.json")
    fails = d.page.eval("wxHandCheck(WxDecode, %s)" % json.dumps(hand))
    res.check(fails == [], "decoder passes the %d hand-written cases" % len(hand), fails[:6])


def check_list(d, res):
    rows = d.page.eval(ROWS)
    res.check(len(rows) >= 1 and rows[0]["name"].startswith("LIRZ"), "100 km: LIRZ first", rows[:3])
    click(d, ".addonWxChip", "200 km")
    d.page.wait("document.querySelectorAll('[ui-view] .addonWxRow').length > 3", timeout=5, label="200 km rows")
    rows = d.page.eval(ROWS)
    dists = [float(r["name"].split()[1]) for r in rows]
    res.check(dists == sorted(dists) and max(dists) <= 200, "200 km: nearest first, none beyond", dists)
    res.check(all(r["cat"] in ("VFR", "MVFR", "IFR", "LIFR", "?") for r in rows),
              "every row names its category in text (WX-042)", [r["cat"] for r in rows])
    lirz = [r for r in rows if r["name"].startswith("LIRZ")][0]
    res.check("BKN" not in lirz["line"] and "2500 ft" in lirz["line"] and "10 km+" in lirz["line"],
              "LIRZ row: 10 km+, ceiling 2500 ft", lirz)
    res.check("REF" in lirz["name"], "LIRZ is the reference station (nearest within 50 km)", lirz["name"])


def check_bridge(d, res):
    p = posts(d)
    res.check(len(p) >= 1, "the reference station is posted to /bridge/float", len(p))
    if not p:
        return
    last = p[-1]
    res.check(last.get("wx_station") == 1004111, "wx_station is LIRZ in base 36", last.get("wx_station"))
    want = {"wx_metar_temp_c": 5, "wx_metar_dewp_c": 3, "wx_metar_qnh_hpa": 1019, "wx_metar_ceil_ft": 2500,
            "wx_metar_vis_m": 10000, "wx_metar_wdir": -1, "wx_metar_wspd_kt": 1, "wx_metar_wgst_kt": 0,
            "wx_metar_obs": 91950, "wx_metar_cat": 2, "wx_station_elev_m": 206}
    got = {k: last.get(k) for k in want}
    res.check(got == want, "the decoded LIRZ METAR on the bridge", got)
    res.check(last.get("wx_taf_valid_to") == 1018, "the LIRZ TAF validity on the bridge (DDHH)", last.get("wx_taf_valid_to"))
    res.check(all(isinstance(v, (int, float)) for v in last.values()) and all(k.startswith("wx_") for k in last),
              "only wx_ numbers are posted", sorted(last))
    res.check(not any(k.startswith("wx_oat") for b in p for k in b), "the OAT check posts nothing (decision C)")
    n = len(p)
    click(d, ".addonWxChip", "200 km")  # the same data again
    d.page.pump(1.0)
    res.check(len(posts(d)) == n, "an unchanged report is not posted again (WX-020)", (n, len(posts(d))))


def check_console(d, res):
    lines = wx_lines(d)
    lirz = [l for l in lines if l.startswith("WX METAR LIRZ ")]
    res.check(len(lirz) == 1 and lirz[0].endswith("METAR LIRZ 091950Z AUTO VRB01KT 9999 BKN025/// BKN040/// 05/03 Q1019"),
              "the LIRZ METAR is printed once on the console (WX-022)", lirz)
    tafs = [l for l in lines if l.startswith("WX TAF LIRZ ")]
    res.check(len(tafs) == 1 and "TAF LIRZ 091700Z 0918/1018 VRB05KT 9999 BKN030" in tafs[0],
              "the LIRZ TAF is printed once, on one line", tafs)


def check_fisb(d, res):
    """One path: requests and reports on the console, a UAT report on /weather, search by socket."""
    lines = [t for k, t in d.page.console]
    req = [l for l in lines if l.startswith("WXREQ GET /wx/metar?bbox=")]
    res.check(len(req) >= 1 and any(l.startswith("WXREQ /wx/metar?bbox=") and ": 200, 34 reports" in l for l in lines),
              "each request and its answer on the console (WXREQ)", req[:2])
    ws = [l for l in lines if l.startswith("WXWS new aviationweather.gov METAR LIRZ 091950Z")]
    res.check(len(ws) == 1, "each new report heard on /weather on the console, once (WXWS)", ws)
    kept = d.page.eval("Object.keys(window.weatherReports).filter(k => k.indexOf('TAF ') == 0).length")
    res.check(kept >= 3, "the TAFs came over /weather too", kept)
    # A UAT report: no position, no name, no ObsTime; db.airfields.json places it (LIAF, 24 km)
    t = time.gmtime(clock() - 300)
    stamp = "%02d%02d%02dZ" % (t.tm_mday, t.tm_hour, t.tm_min)
    n = d.srv.push("/weather", {"Type": "METAR", "Location": "LIAF", "Time": stamp,
                                "Data": "27005KT 9999 FEW030 07/02 Q1018", "LocaltimeReceived": "0001-01-01T00:00:00Z",
                                "Source": "UAT"})
    d.page.pump(0.8)
    rows = [r for r in d.page.eval(ROWS) if r["name"].startswith("LIAF")]
    res.check(n >= 1 and len(rows) == 1 and " 24 km " in rows[0]["name"] and ("5 min" in rows[0]["name"] or "6 min" in rows[0]["name"]) and "FEW" not in rows[0]["line"],
              "a UAT report on /weather is listed, placed from db.airfields.json", (n, rows))
    # Search: the detail opens from the report that came on /weather
    d.srv.rest["/wx/metar"] = fresh(METARS + load("metar-world.json"))
    d.page.eval("""(() => { const s = angular.element(document.querySelector('[ui-view] .addonWxView')).scope();
                            s.openSearch({id: 'EGLL', name: 'Heathrow'}); s.$apply(); })()""")
    d.page.wait("!!document.querySelector('[ui-view] .addonWxDetail')", timeout=5, label="EGLL detail")
    title = d.page.eval("document.querySelector('[ui-view] .addonWxDetailTitle').textContent.replace(/\\s+/g, ' ').trim()")
    res.check(title.startswith("EGLL"), "search: the far station opens from its report on /weather", title)
    click(d, ".addonWxButton", "Back")
    d.page.eval("""(() => { const s = angular.element(document.querySelector('[ui-view] .addonWxView')).scope();
                            s.openSearch({id: 'ZZZZ', name: 'none'}); s.$apply(); })()""")
    d.page.pump(0.6)
    err = d.page.eval("(document.querySelector('[ui-view] .addonWxError') || {}).textContent || ''")
    res.check("ZZZZ: no METAR" in err and not d.page.eval("!!document.querySelector('[ui-view] .addonWxDetail')"),
              "search: a station without a METAR says so", err)
    d.srv.rest["/wx/metar"] = fresh(METARS)
    click(d, ".addonWxChip", "200 km")
    d.page.pump(0.8)


def check_detail(d, res, shot):
    click(d, ".addonWxRow", "LIRZ")
    d.page.wait("!!document.querySelector('[ui-view] .addonWxDetail')", timeout=5, label="detail")
    summary = d.page.eval("document.querySelector('[ui-view] .addonWxSummary').textContent.trim()")
    res.check(summary.startswith("Now MVFR (ceiling 2500 ft)") and "Next 3 h" in summary,
              "detail: the one line summary (WX-015)", summary)
    rows = d.page.eval("[...document.querySelectorAll('[ui-view] .addonWxDetail .addonWxTable tr')].map(r => r.innerText.replace(/\\s+/g, ' ').trim())")
    res.check(any(r.startswith("Observed 091950Z") for r in rows) and any(r.startswith("Wind VRB 1 kt") for r in rows) and any(r.startswith("QNH 1019 hPa") for r in rows)
              and any(r.startswith("Clouds BKN 2500 ft, BKN 4000 ft") for r in rows),
              "detail: decoded wind, clouds, QNH", rows[:10])
    res.check(any(r.startswith("RWY 01") for r in rows) and any(r.startswith("RWY 19") for r in rows),
              "detail: both runway ends of LIRZ from db.airfields.json", [r for r in rows if r.startswith("RWY")])
    taf = d.page.eval("[...document.querySelectorAll('[ui-view] .addonWxTafRow')].map(r => r.innerText.replace(/\\s+/g, ' ').trim())")
    res.check(len(taf) == 1 and "BASE 0918-1018Z" in taf[0] and "BKN 3000 ft" in taf[0], "detail: the LIRZ TAF period", taf)
    d.page.screenshot(shot)
    check_hit(d, res, 1024, 600, "detail")
    click(d, ".addonWxButton", "Raw")
    raw = d.page.eval("(document.querySelector('[ui-view] .addonWxRaw') || {}).textContent || ''")
    res.check("METAR LIRZ 091950Z" in raw and "TAF LIRZ 091700Z" in raw, "Raw shows both reports as received", raw[:80])
    # Pin another station: the bridge follows
    n = len(posts(d))
    click(d, ".addonWxButton", "Back")
    click(d, ".addonWxRow", "LIRQ")
    click(d, ".addonWxButton", "Pin as reference")
    d.page.pump(0.5)
    p = posts(d)
    res.check(len(p) > n and p[-1].get("wx_station") == int("LIRQ", 36), "pinning LIRQ posts it as the reference",
              p[-1].get("wx_station") if p else None)
    res.check(d.page.eval("localStorage.getItem('wx.reference')") == "LIRQ", "the pin is kept in the browser")
    click(d, ".addonWxButton", "Unpin")
    click(d, ".addonWxButton", "Back")
    d.page.pump(0.5)
    res.check(posts(d)[-1].get("wx_station") == 1004111, "unpinned: back to the nearest station")


def check_offline(d, res):
    rows_before = len(d.page.eval(ROWS))
    del d.srv.rest["/wx/metar"]
    click(d, ".addonWxChip", "200 km")
    d.page.pump(0.8)
    err = d.page.eval("(document.querySelector('[ui-view] .addonWxError') || {}).textContent || ''")
    res.check("no /wx" in err, "an older daemon without /wx is named (404)", err)
    res.check(len(d.page.eval(ROWS)) == rows_before, "the list already shown stays (WX-043)", rows_before)
    d.srv.rest["/wx/metar"] = fresh(METARS)
    click(d, ".addonWxChip", "200 km")
    d.page.pump(0.8)


def oat_case(d, situation, ems, wait=2.5):
    """Re-enter the page (fresh samples), set the situation and the EMS, read the OAT card."""
    d.show("emsegt", None)
    d.page.pump(0.3)
    d.srv.push_situation(**situation)
    d.srv.rest["/getEMS"] = ems
    kt.route(d, "addons/weather", READY)
    d.srv.push("/ems", ems)
    d.page.pump(wait)
    d.srv.push("/ems", ems)
    d.page.pump(0.5)
    return d.page.eval("""(() => { const c = document.querySelector('[ui-view] .addonWxOat');
        return c ? {cls: c.className, text: c.innerText.replace(/\\s+/g, ' ').trim()} : null; })()""")


def check_oat(d, res):
    taxi = dict(LIRZ, GPSGroundSpeed=10.0)
    c = oat_case(d, taxi, {"outsidetemperature": 5.5, "enginerpm": 1100})
    res.check(c and "addonWxOat-pass" in c["cls"] and "agrees with LIRZ" in c["text"], "OAT 5.5 °C vs LIRZ 5 °C: pass", c)
    c = oat_case(d, taxi, {"outsidetemperature": 9.0, "enginerpm": 1100})
    res.check(c and "addonWxOat-check" in c["cls"], "OAT +4 °C: check", c)
    c = oat_case(d, taxi, {"outsidetemperature": -3.0, "enginerpm": 1100})
    res.check(c and "addonWxOat-fail" in c["cls"] and "disagrees" in c["text"], "OAT −8 °C: fail", c)
    c = oat_case(d, LIRZ, {"outsidetemperature": 14.0, "enginerpm": 0})
    res.check(c and "addonWxOat-soak" in c["cls"] and "heat-soaked" in c["text"],
              "parked, engine off: grey, heat-soaked (WX-032)", c)
    c = oat_case(d, taxi, {"enginerpm": 1100})
    res.check(c and "addonWxOat-na" in c["cls"] and "No OAT" in c["text"], "no OAT from the EMS: says so", c)
    far = dict(taxi, GPSLatitude=43.5, GPSLongitude=12.5)   # 45 km north of LIRZ
    c = oat_case(d, far, {"outsidetemperature": 5.0, "enginerpm": 1100})
    res.check(c and "addonWxOat-na" in c["cls"] and "km away" in c["text"], "station over 30 km: not compared (C2)", c)
    high = dict(taxi, GPSAltitudeMSL=2400.0)                 # 525 m above LIRZ
    c = oat_case(d, high, {"outsidetemperature": 5.0, "enginerpm": 1100})
    res.check(c and "addonWxOat-na" in c["cls"] and "elevation" in c["text"], "elevation over 300 m apart: not compared (C2)", c)
    d.srv.rest["/wx/metar"] = fresh(METARS, minutes=90)
    c = oat_case(d, taxi, {"outsidetemperature": 5.0, "enginerpm": 1100})
    res.check(c and "addonWxOat-na" in c["cls"] and "older than 75" in c["text"], "METAR older than 75 min: not compared (C3)", c)
    d.srv.rest["/wx/metar"] = fresh(METARS)
    c = oat_case(d, dict(LIRZ, GPSGroundSpeed=95.0), {"outsidetemperature": 5.0, "enginerpm": 2300})
    res.check(c is None, "in flight: no OAT card", c)
    d.srv.push_situation(**LIRZ)


def check_knob(d, res, label):
    s = kt.stops(d)
    res.check(s[:4] == ["radius 25", "radius 50", "radius 100", "radius 200"] and len(s) > 4,
              "%s: the knob stops at the radius chips, then the rows (WX-040)" % label, s[:6])
    kt.check_walk(d, res, label)


GLASS = """[...document.querySelectorAll('[ui-view] .addonWxStatus, [ui-view] .addonWxOat, [ui-view] .addonWxTools,'
          + ' [ui-view] .addonWxSummary, [ui-view] .addonWxDetailHead, [ui-view] .addonWxDetailFoot')]
           .map(e => { const b = e.getBoundingClientRect();
                       return {c: e.className.split(' ')[0], l: b.left, r: b.right, top: b.top, bottom: b.bottom}; })"""


HIT = """[...document.querySelectorAll('[ui-view] .addonWxView button, [ui-view] .addonWxView [data-keypad], [ui-view] .addonWxSearch')]
    .filter(e => e.offsetParent !== null)
    .map(e => { const b = e.getBoundingClientRect();
                const list = e.closest('.addonWxRows, .addonWxDetailBody');
                const lb = list ? list.getBoundingClientRect() : null;
                const y = (Math.max(b.top, lb ? lb.top : -1e9) + Math.min(b.bottom, lb ? lb.bottom : 1e9)) / 2;
                if (lb && (b.bottom <= lb.top || b.top >= lb.bottom)) return null;  // scrolled out
                const hit = document.elementFromPoint(b.left + b.width / 2, y);
                return (hit === e || e.contains(hit)) ? null
                    : (e.getAttribute('data-keypad-name') || e.textContent.trim().slice(0, 20)) + ' under ' +
                      (hit ? (hit.id || hit.className || hit.tagName) : 'nothing'); })
    .filter(x => x)"""


def check_hit(d, res, w, h, label):
    """Every control is what a tap on its centre reaches: not under a navigation button."""
    covered = d.page.eval(HIT)
    res.check(covered == [], "%s %dx%d: a tap on each control reaches it (no FAB on top)" % (label, w, h), covered[:4])


def check_glass(d, res, w, h, label):
    off = []
    for b in d.page.eval(GLASS):
        if w == h:
            for x in (b["l"], b["r"]):
                for y in (b["top"], b["bottom"]):
                    if math.hypot(x - w / 2, y - h / 2) > kt.ROUND_RADIUS:
                        off.append((b["c"], round(x), round(y)))
        elif b["top"] < 0 or b["bottom"] > h + 1 or b["l"] < 0 or b["r"] > w + 1:
            off.append((b["c"], round(b["l"]), round(b["top"]), round(b["r"]), round(b["bottom"])))
    res.check(not off, "%s %dx%d: status, OAT card, tools and buttons on the glass (WX-041)" % (label, w, h), off[:4])


def main():
    res = Result()
    d = kt.boot((1024, 600), setup)
    d.page.eval(PAGE_CLOCK)
    try:
        ready(d)
        check_decoder(d, res)
        check_list(d, res)
        check_bridge(d, res)
        check_console(d, res)
        check_fisb(d, res)
        d.page.screenshot(os.path.join(HERE, "shots", "weather_list_1024x600.png"))
        check_glass(d, res, 1024, 600, "list")
        check_hit(d, res, 1024, 600, "list")
        check_detail(d, res, os.path.join(HERE, "shots", "weather_detail_1024x600.png"))
        check_offline(d, res)
        check_oat(d, res)
        check_knob(d, res, "list 1024x600")
        errs = kt.errors(d, "weather")
        res.check(errs == [], "no JS error", errs[:4])
    finally:
        kt.close(d)

    for size in ((480, 480), (800, 480), (1280, 800)):
        d = kt.boot(size, setup)
        try:
            ready(d)
            click(d, ".addonWxChip", "200 km")
            d.page.pump(0.8)
            name = "%dx%d" % size
            d.page.screenshot(os.path.join(HERE, "shots", "weather_list_%s.png" % name))
            check_glass(d, res, size[0], size[1], "list")
            check_hit(d, res, size[0], size[1], "list")
            kt.check_glass(d, res, "list", size[0], size[1])
            click(d, ".addonWxRow", "LIRZ")
            d.page.screenshot(os.path.join(HERE, "shots", "weather_detail_%s.png" % name))
            check_glass(d, res, size[0], size[1], "detail")
            check_hit(d, res, size[0], size[1], "detail")
            kt.check_glass(d, res, "detail", size[0], size[1])
            errs = kt.errors(d, "weather")
            res.check(errs == [], "%s: no JS error" % name, errs[:4])
        finally:
            kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
