"""Engine-out glide help on the airfields plate: the fields in glide reach, best first.

glideToPoint (js/glidereach.js) glides along the track to one field the way glideReach
glides along a radial: the same wind triangle, the same half-cell march, the glide path
clearanceAglFt above the terrain all the way, the field included. glideFieldsInReach keeps
the reachable fields, highest arrival above the field first. The airfields plate's GLIDE
toggle lists them, with the arrival height, and a tap (or the knob) on one sets a direct-to
it through the same route as any airfield. docs/glide-range.md.

    agrees       on flat ground a field just inside the radial's reach is reachable, just
                 outside is not; arrival height = height - distance / ratio - field
    ridge        a ridge it cannot clear on the way makes a field unreachable
    wind         the same distance downwind is reachable, upwind is not
    elevation    Ele 0 takes the terrain; a field listed above its cell is judged on it
    order        best arrival first; no grid / below the clearance say so
    real grid    8,000 ft over Vercelli: the list is exactly what a Python march says
    plate        GLIDE lists those, in that order, with the arrival in the pilot's unit;
                 the sort toggle hides; remembered
    empty        no fix, below the clearance, nothing in reach, glide help off: each says so
    knob         GLIDE is the first stop; TAP turns it on; TAP on a row sets the direct-to
    touch        a touch on a row sets the direct-to too
    round        480x480: the toggle is inside the circle and takes a press
"""

import json
import math
import os
import sys

import keypadtest as kt
from plates import Result, WEB
from test_map_terrain import load_grid
from test_map_glide import SYNTH, tas, ground_speed, FT, EARTH
from test_keypad_airfields import target, target_elevation

PLATE = "angular.element(document.querySelector('[ui-view] .panel-group')).scope()"
READY = "[ui-view] .panel-group"
ROWS = "[...document.querySelectorAll('[ui-view] tr[id^=line_0_]')].map(e => e.querySelector('strong').textContent.trim())"
ARRIVALS = "[...document.querySelectorAll('[ui-view] tr[id^=line_0_] .airfields-glide-arrival')].map(e => e.textContent.trim())"
TOGGLE = "[ui-view] a.airfields-glide"
EMPTY = """(() => { const e = document.querySelector('[ui-view] tr.airfields-glide-empty');
    return e && e.offsetParent !== null ? e.textContent.replace(/\\s+/g, ' ').trim() : null; })()"""
SAVED = "localStorage.getItem('stratux.airfields.glide')"

VERCELLI = (45.4, 8.4, 8000.0)
ALPS = (45.95, 7.75)        # 900 ft above the terrain there: no field in reach


def point(d, grid_js, lat, lon, alt, params, wind, flat, flon, fele):
    return d.page.eval("glideToPoint(%s, %r, %r, %r, glideParameters({bestGlide: %s}), %s, %r, %r, %s)"
                       % (grid_js, lat, lon, alt, json.dumps(params), json.dumps(wind), flat, flon, json.dumps(fele)))


def oracle(grid, lat, lon, alt_ft, ratio, ias, clr_ft, wind, flat, flon, fele):
    """(reachable, arrival AGL ft, the lowest clearance margin in metres on the way)."""
    h0, clr = alt_ft * FT, clr_ft * FT
    here, _ = grid.lookup(lat, lon)
    if here is None or h0 < max(here, 0) + clr:
        return None
    m_lat = EARTH * math.pi / 180
    m_lon = m_lat * math.cos(math.radians(lat))
    n, e = (flat - lat) * m_lat, (flon - lon) * m_lon
    dist = math.hypot(n, e)
    track = (math.degrees(math.atan2(e, n)) + 360) % 360
    under, _ = grid.lookup(flat, flon)
    field = fele if (fele and fele > 0) else under
    if under is None or field is None:
        return False, None, None
    v = tas(ias, alt_ft)
    gs = ground_speed(track, v, *(wind or (0, 0)))
    if gs <= 0:
        return False, None, None
    sink = v / (ratio * gs)
    arrival = (h0 - dist * sink - max(field, 0)) / FT
    step = max(50, 0.5 * min(grid.dlat, grid.dlon * math.cos(math.radians(lat))) * m_lat)
    low = float("inf")
    k = 1
    while k * step < dist:
        dk = k * step
        el, _ = grid.lookup(lat + dk * n / dist / m_lat, lon + dk * e / dist / m_lon)
        if el is None:
            return False, arrival, None
        low = min(low, h0 - dk * sink - max(el, 0) - clr)
        k += 1
    low = min(low, h0 - dist * sink - max(under, field, 0) - clr)
    return low >= 0, arrival, low


def pure(d, res):
    flat = SYNTH % (44.0, 9.0, 200, 200, 100.0, "null", 0.0)
    params = {"glideRatio": 10, "speedKt": 75, "clearanceAglFt": 500}
    r = d.page.eval("glideReach(%s, 45.0, 10.0, 3000, glideParameters({bestGlide: %s}), null)" % (flat, json.dumps(params)))
    north = r["reachM"][0]
    m_lat = EARTH * math.pi / 180
    inside = point(d, flat, 45.0, 10.0, 3000, params, None, 45.0 + (north - 40) / m_lat, 10.0, 100)
    outside = point(d, flat, 45.0, 10.0, 3000, params, None, 45.0 + (north + 40) / m_lat, 10.0, 100)
    res.check(inside["reachable"] and not outside["reachable"] and outside["limit"] == "terrain",
              "agrees: 40 m inside the radial's reach is reachable, 40 m outside is not (%.0f m)" % north,
              (inside, outside))
    want = (3000 * FT - (north - 40) / 10 - 100) / FT
    res.check(abs(inside["arrivalAglFt"] - want) < 1 and abs(inside["arrivalAglFt"] - 500) < 15,
              "agrees: arrival = height - distance / ratio - field, at the clearance on the edge",
              (inside["arrivalAglFt"], want))

    ridge = SYNTH % (44.0, 9.0, 200, 200, 100.0, 45.03, 600.0)
    f_n = point(d, ridge, 45.0, 10.0, 3000, params, None, 45.05, 10.0, 100)
    f_s = point(d, ridge, 45.0, 10.0, 3000, params, None, 44.95, 10.0, 100)
    res.check(not f_n["reachable"] and f_n["limit"] == "terrain" and f_s["reachable"],
              "ridge: a 600 m ridge on the way north cuts the field off; the same distance south is fine",
              (f_n, f_s))

    wind = {"from": 0, "speed": 30}
    down = point(d, flat, 45.0, 10.0, 3000, params, wind, 44.94, 10.0, 100)
    up = point(d, flat, 45.0, 10.0, 3000, params, wind, 45.06, 10.0, 100)
    res.check(down["reachable"] and not up["reachable"],
              "wind: 6.7 km downwind is reachable in 30 kt from the north, upwind is not", (down, up))
    gale = point(d, flat, 45.0, 10.0, 3000, params, {"from": 0, "speed": 200}, 45.01, 10.0, 100)
    res.check(not gale["reachable"] and gale["limit"] == "wind", "wind: stronger than the airspeed, no field upwind", gale)

    zero = point(d, flat, 45.0, 10.0, 3000, params, None, 45.02, 10.0, 0)
    high = point(d, flat, 45.0, 10.0, 3000, params, None, 45.02, 10.0, 400)
    res.check(zero["fieldElevM"] == 100 and abs(high["arrivalAglFt"] - (zero["arrivalAglFt"] - 300 / FT)) < 1,
              "elevation: Ele 0 takes the terrain (100 m); a listed 400 m is judged on 400 m",
              (zero["fieldElevM"], zero["arrivalAglFt"], high["arrivalAglFt"]))
    edge = point(d, flat, 45.0, 10.0, 3000, params, None, 50.0, 10.0, 100)
    res.check(not edge["reachable"] and edge["limit"] == "edge", "elevation: a field off the terrain data is not reachable", edge)

    fields = [{"Lat": 45.05, "Lon": 10.0, "Ele": 100, "name": "A"},
              {"Lat": 45.02, "Lon": 10.02, "Ele": 0, "name": "B"},
              {"Lat": 45.3, "Lon": 10.0, "Ele": 100, "name": "far"}]
    got = d.page.eval("glideFieldsInReach(%s, 45.0, 10.0, 3000, glideParameters({bestGlide: %s}), null, %s)"
                      ".fields.map(f => f.field.name)" % (flat, json.dumps(params), json.dumps(fields)))
    res.check(got == ["B", "A"], "order: the reachable fields, highest arrival first, the far one left out", got)
    st = [d.page.eval("glideFieldsInReach(%s, 45.0, 10.0, %r, glideParameters({}), null, %s).status"
                      % (g, alt, json.dumps(fields))) for g, alt in ((flat, 3000), ("null", 3000), (flat, 600))]
    res.check(st == ["ok", "nogrid", "low"], "order: ok, no grid, below the clearance", st)


def plate_state(d):
    return d.page.eval("(s => s ? {glide: s.airfieldsGlide, status: s.glideStatus, n: s.airfields.length,"
                       " grid: !!s.glideGrid, names: s.airfields.map(a => a.name)} : null)(%s)" % PLATE)


def fly(d, lat, lon, alt, fix=2, wait=None, timeout=20):
    for _ in range(int(timeout / 0.4)):
        d.srv.push_situation(GPSLatitude=lat, GPSLongitude=lon, GPSAltitudeMSL=float(alt), GPSFixQuality=fix,
                             GPSGroundSpeed=90.0)
        d.page.pump(0.4)
        if wait is None or d.page.eval(wait):
            return True
    return False


def plate(d, res, grid, airfields):
    d.page.eval("localStorage.removeItem('stratux.airfields.glide')")
    kt.route(d, "airfields", READY)
    lat, lon, alt = VERCELLI
    fly(d, lat, lon, alt, wait="document.querySelectorAll('[ui-view] tr[id^=line_0_]').length > 3")
    stops = kt.stops(d)
    res.check(stops[:2] == ["GLIDE", "SORT BY DISTANCE"] and len(d.page.eval(ROWS)) == 50,
              "knob: GLIDE is the first stop, then the sort toggle; 50 airfields by distance", stops[:3])

    kt.first(d)
    d.key(kt.TAP, settle=0.5)
    ok = fly(d, lat, lon, alt, wait="(s => s && s.glideGrid && s.glideStatus === null)(%s)" % PLATE, timeout=40)
    res.check(ok and d.page.eval("document.querySelector(%r).textContent.trim()" % TOGGLE) == "IN GLIDE REACH"
              and d.page.eval(SAVED) == "true",
              "knob: TAP on GLIDE turns it on, and the display remembers it", plate_state(d))

    p = d.page.eval("glideParameters(window.aircraftData)")
    wind_on = d.page.eval("(s => s.WindValid ? [s.WindDirection, s.WindSpeed] : null)(%s.situation)" % PLATE)
    wind = tuple(wind_on) if (wind_on and p["useWind"]) else None
    want, borderline = [], []
    for f in airfields:
        o = oracle(grid, lat, lon, alt, p["glideRatio"], p["speedKt"], p["clearanceAglFt"], wind,
                   f["Lat"], f["Lon"], f["Ele"])
        if o and o[2] is not None and abs(o[2]) < 30:
            borderline.append(f["name"])
        if o and o[0]:
            want.append((o[1], f["name"]))
    want.sort(reverse=True)
    names = plate_state(d)["names"]
    same = [n for n in names if n not in borderline] == [n for _, n in want if n not in borderline]
    res.check(same and len(want) >= 3,
              "real grid: 8,000 ft over Vercelli lists what a Python march finds, best first (%d)" % len(want),
              (names, want, borderline))
    arrivals = d.page.eval(ARRIVALS)
    unit = d.page.eval("%s.glideAltitudeUnit" % PLATE)
    shown = [float(a.split("/")[0]) for a in arrivals]
    exp = [a for a, n in want if n not in borderline][:len(shown)]
    res.check(unit == "ft" and len(shown) == len(names) and all(abs(s - e) <= 1.5 for s, e in zip(shown, exp)),
              "plate: each row shows +arrival ft / NM, as the march says", (unit, arrivals, exp))
    stops = kt.stops(d)
    res.check(stops[0] == "IN GLIDE REACH" and "SORT BY DISTANCE" not in stops and len(stops) == len(names) + 1,
              "plate: the sort toggle hides, the rows are the stops after GLIDE", stops)

    # The knob on the best field: a direct-to it, and the HSI
    kt.first(d)
    d.key(kt.NEXT, settle=0.2)
    lit = kt.lit(d)
    d.key(kt.TAP, settle=1.0)
    best = d.page.eval("%s.airfields[0].Cmt" % PLATE) if d.hash() == "#/airfields" else None
    res.check(lit and target(d) == lit[0] and d.hash() == "#/hsi",
              "knob: TAP on the first row sets a direct-to it and opens the HSI", (lit, target(d), d.hash(), best))

    # Back: still in GLIDE; a touch on the second row
    kt.route(d, "airfields", READY)
    ok = fly(d, lat, lon, alt, wait="document.querySelectorAll('[ui-view] tr[id^=line_0_]').length >= 2", timeout=30)
    rows = d.page.eval(ROWS)
    res.check(ok and d.page.eval("%s.airfieldsGlide" % PLATE) and rows[:len(names)] == d.page.eval(ROWS),
              "plate: back on the page, GLIDE is still on", plate_state(d))
    d.page.eval("document.querySelectorAll('[ui-view] tr[id^=line_0_]')[1].click()")
    d.page.pump(1.0)
    res.check(target(d) == rows[1] and d.hash() == "#/hsi", "touch: a tap on a row sets the direct-to too",
              (target(d), rows[1], d.hash()))
    got, want = target_elevation(d)
    res.check(want is not None and got == want,
              "direct-to: the field's elevation is posted in feet (db.airfields.json is metres)", (got, want))

    # Empty: each reason says so
    kt.route(d, "airfields", READY)
    elev, _ = grid.lookup(*ALPS)
    checks = [
        ("below the clearance", (lat, lon, 450.0, 2), "Below the glide clearance"),
        ("no fix", (lat, lon, alt, 0), "No GPS fix"),
        ("nothing in reach", (ALPS[0], ALPS[1], elev / FT + 900, 2), "NO AIRFIELD IN GLIDE REACH"),
    ]
    for label, (la, lo, al, fix), text in checks:
        ok = fly(d, la, lo, al, fix=fix, wait="((%s) || '').indexOf(%r) >= 0" % (EMPTY, text), timeout=40)
        res.check(ok and d.page.eval(ROWS) == [], "empty: %s says '%s'" % (label, text), (d.page.eval(EMPTY), plate_state(d)))
    d.page.eval("window.aircraftData.bestGlide = {enabled: false}")
    ok = fly(d, lat, lon, alt, wait="((%s) || '').indexOf('Glide help is off') >= 0" % EMPTY, timeout=10)
    res.check(ok and d.page.eval(ROWS) == [], "empty: glide help off says where to turn it on", d.page.eval(EMPTY))
    d.page.eval("delete window.aircraftData.bestGlide")

    # Off again: the old list, the sort toggle back
    d.page.click(TOGGLE)
    d.page.pump(0.5)
    fly(d, lat, lon, alt, wait="document.querySelectorAll('[ui-view] tr[id^=line_0_]').length == 50", timeout=10)
    res.check(d.page.eval(SAVED) == "false" and kt.stops(d)[:2] == ["GLIDE", "SORT BY DISTANCE"]
              and len(d.page.eval(ROWS)) == 50, "plate: GLIDE off brings back 50 airfields and the sort toggle",
              kt.stops(d)[:3])


def round_panel(res):
    d = kt.boot(size=(480, 480))
    try:
        kt.route(d, "airfields", READY)
        lat, lon, alt = VERCELLI
        fly(d, lat, lon, alt, wait="document.querySelectorAll('[ui-view] tr[id^=line_0_]').length > 3")
        box = d.page.eval("(r => ({l: r.left, t: r.top, r: r.right, b: r.bottom}))"
                          "(document.querySelector(%r).getBoundingClientRect())" % TOGGLE)
        corners = [(box["l"] + 2, box["t"] + 2), (box["r"] - 2, box["t"] + 2),
                   (box["l"] + 2, box["b"] - 2), (box["r"] - 2, box["b"] - 2)]
        out = [c for c in corners if math.hypot(c[0] - 240, c[1] - 240) > kt.ROUND_RADIUS]
        hit = [d.page.eval("(e => !!e && !!e.closest('a.airfields-glide'))(document.elementFromPoint(%r, %r))" % c)
               for c in corners]
        res.check(not out and all(hit), "round 480x480: the GLIDE toggle is inside the circle and takes a press "
                  "at every corner", (box, out, hit))
        d.page.click(TOGGLE)
        fly(d, lat, lon, alt, wait="(s => s && s.glideGrid && s.glideStatus === null)(%s)" % PLATE, timeout=40)
        kt.check_glass(d, res, "airfields GLIDE", 480, 480)
        d.shot("airfields_glide_480")
        d.page.eval("localStorage.removeItem('stratux.airfields.glide')")
        res.check(not kt.errors(d, "airfields"), "round: no JS error", kt.errors(d, "airfields")[:3])
    finally:
        kt.close(d)


def main():
    res = Result()
    d = kt.boot()
    try:
        pure(d, res)
        grid = load_grid(d.srv)
        airfields = json.load(open(os.path.join(WEB, "settings", "db.airfields.json")))
        plate(d, res, grid, airfields)
        res.check(not kt.errors(d, "airfields"), "no JS error", kt.errors(d, "airfields")[:3])
    finally:
        kt.close(d)
    round_panel(res)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
