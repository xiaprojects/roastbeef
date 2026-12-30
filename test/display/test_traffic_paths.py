#!/usr/bin/env python3
"""The projected paths of the traffic, on the map and on the radar (RBP-017, js/projection.js).

projection_check.js has the arithmetic, without a browser. Here the two pages, from the /traffic and
/radar sockets to the line.

    ends      three targets: from the symbol to where they will be, at the speed and track received
    none      each reason for no path alone, the target itself stays
    direction a target that sends no track: a symbol that shows none; 0 is north
    age       5 s and 6 s; a target that stops reporting, with no message to say so
    setting   0 minutes, 10 minutes, no answer, a daemon that does not know it
    layer     off, also after a reload, while the targets and the own path stay; its place; the trails are grey dots
    radar     the same at each range, cut at the outer ring, only for the targets it shows
"""

import math
import sys

from plates import Display, Result, _png_rgb
from test_map_projection import ends as own_ends, fly, line, near, offset, open_map, pixel
from test_map_terrain import SCOPE

LAYER = "%s.map.getLayers().getArray().find(l => l.get('title') === 'Traffic paths')" % SCOPE
RADAR = "angular.element(document.querySelector('[ui-view] .radar-range')).scope()"
SEEN = [0]


def clock(s):
    return "0001-01-01T00:00:%09.6fZ" % s


def target(icao=0x300001, lat=44.05, lon=10.05, track=0.0, speed=120, age=0.5, speed_behind=0.0, **more):
    """speed_behind: how long before the position the speed came, s; None: the source does not say."""
    SEEN[0] += 1          # each call is a new report
    return dict({"Icao_addr": icao, "Addr_type": 0, "TargetType": 1, "Emitter_category": 1, "SurfaceVehicleType": 0, "Tail": "T%X" % (icao & 15),
                 "Reg": "", "Lat": lat, "Lng": lon, "Position_valid": True, "Alt": 3000, "Track": float(track), "Speed": speed, "Speed_valid": True, "Track_valid": True,
                 "OnGround": False, "TurnRate": 0, "Vvel": 0, "Vvel_valid": True, "Age": age, "Last_source": 1, "SignalLevel": -10, "Distance": 5000,
                 "DistanceEstimated": 0, "Timestamp": "2026-12-30T10:00:00Z", "Last_seen": clock(30 + SEEN[0] / 1000),
                 "Last_speed": "0001-01-01T00:00:00Z" if speed_behind is None else clock(30 + SEEN[0] / 1000 - speed_behind),
                 "Last_alt": "0001-01-01T00:00:01Z"}, **more)


def hear(d, page, *targets):
    for t in targets:
        d.srv.push("/traffic" if page == "map" else "/radar", t)
    d.page.pump(0.25)


def map_path(d, icao=0x300001):
    """[lat, lon] of the start and of the end of the path, None without one, "gone" without the target."""
    return d.page.eval("""(() => { const s = %s, a = s.aircraft.find(a => a.Icao_addr === %d);
        if (!a) return 'gone';
        if (!a.path || !s.trafficPaths.hasFeature(a.path)) return null;
        const g = a.path.getGeometry(); return [g.getFirstCoordinate(), g.getLastCoordinate()].map(c => { const p = ol.proj.toLonLat(c); return [p[1], p[0]]; });
    })()""" % (SCOPE, icao))


def radar_path(d, icao=0x300001):
    """The same on the radar, in its units: read from the page, not from the scope."""
    return d.page.eval("""(() => { const t = %s.data_list.find(t => t.icao_int === %d);
        if (!t || !t.shown) return 'gone';
        const line = [...document.querySelectorAll('[ui-view] .traffic-path')].find(e => angular.element(e).scope().t === t);
        const p = [...line.points].map(p => [p.x, p.y]); return p.length ? p : null; })()""" % (RADAR, icao))


PATH = {"map": map_path, "radar": radar_path}


def open_radar(d, reach=10, minutes=1):
    d.srv.settings.update(RadarRange=reach, RadarLimits=2000)
    if minutes is None:
        d.srv.settings.pop("Projection_Minutes", None)
    else:
        d.srv.settings["Projection_Minutes"] = minutes
    d.page.eval("window.location.hash = '#/home'")
    d.page.pump(1.2)
    d.show("radar", "[ui-view] .radar-range")
    d.page.wait(RADAR + ".projectionMinutes !== null", timeout=10, label="limits")
    fly(d, n=1)
    d.page.pump(0.2)


def open_page(d, page):
    (open_map if page == "map" else open_radar)(d)


# Covers: RB-HLR-TRF-360
def check_ends(d, res):
    open_map(d, 1)
    three = [(0x300001, 0, 120, (2, 0)), (0x300002, 90, 450, (0, 7.5)), (0x300003, 213, 97, (-1.3558, -0.8805))]
    hear(d, "map", *[target(i, lon=10.0 + 0.05 * (i & 15), track=t, speed=v, TurnRate=3) for i, t, v, _ in three])
    for icao, track, speed, want in three:
        p = map_path(d, icao)
        res.check(p and near(p[0], (44.05, 10.0 + 0.05 * (icao & 15)), 1e-5) and near(offset(*p), want),
                  "map: %d kt, track %d: from the target to %s NM north and east, straight in a turn" % (speed, track, want), p)
    hear(d, "map", target(0x300001, lat=44.06, lon=10.05, track=90))
    p = map_path(d)
    res.check(near(p[0], (44.06, 10.05), 1e-5) and near(offset(*p), (0, 2)), "map: the next report moves and turns the path", p)
    res.check(d.page.eval(SCOPE + ".trafficPaths.getFeatures().length") == 3, "map: one path for each target")
    open_map(d, 1)          # a map that was left kept its listener, and took the marker of each new target
    hear(d, "map", *[target(i, lon=10.0 + 0.05 * (i & 15), track=t, speed=v) for i, t, v, _ in three])
    count = d.page.eval("[%s.aircraftSymbols.getFeatures().length, %s.trafficPaths.getFeatures().length]" % (SCOPE, SCOPE))
    res.check(count == [3, 3], "map: opened again: each target has its symbol and its path", count)
    # the pixels
    d.page.eval("(v => { v.cancelAnimations(); v.setCenter(ol.proj.fromLonLat([10.1, 44.05])); v.setZoom(11); })(%s.map.getView())" % SCOPE)
    fly(d)
    d.page.pump(0.6)
    color = d.page.eval("(c => { const x = document.createElement('canvas').getContext('2d'); x.fillStyle = c; x.fillRect(0, 0, 1, 1); return [...x.getImageData(0, 0, 1, 1).data]; })(%s.aircraft[0].path.get('color'))" % SCOPE)
    a, b = [pixel(d, q) for q in map_path(d)]
    w, _, rgb = _png_rgb(d.shot("traffic_paths_map"))
    x, y = int((a[0] + 3 * b[0]) / 4), int(a[1])
    seen = min(max(abs(rgb[((y + k) * w + x) * 3 + c] - color[c]) for c in range(3)) for k in range(-3, 4))
    res.check(seen < 60, "map: the line is on the screen in the colour of the target", (seen, color))


# Covers: RB-HLR-TRF-361
def check_none(d, res):
    for page in ("map", "radar"):
        open_page(d, page)
        reasons = [("speed and track not valid", {"Speed_valid": False}), ("a speed without a track", {"Track_valid": False}), ("on the ground", {"OnGround": True}), ("a vessel", {"TargetType": 5, "SurfaceVehicleType": 70}),
                   ("0 kt", {"speed": 0}), ("6 s old", {"age": 6.0}), ("a fresh position, the speed 6 s old", {"speed_behind": 6.0}),
                   ("no time of the speed", {"speed_behind": None}), ("extrapolated, 12 s old", {"age": 12.0, "ExtrapolatedPosition": True})]
        for n, (what, bad) in enumerate(reasons):
            icao = 0x300010 + n
            hear(d, page, target(icao, **bad))
            alone = PATH[page](d, icao)
            hear(d, page, target(icao, TargetType=1))
            good = PATH[page](d, icao)
            hear(d, page, target(icao, lat=44.07, **bad))
            again = PATH[page](d, icao)
            res.check(alone is None and good not in (None, "gone") and again is None, "%s: %s: the target without a path, new or after a good report" % (page, what), (alone, good, again))
        hear(d, page, target())
        had = PATH[page](d)
        hear(d, page, target(Position_valid=False))
        res.check(had not in (None, "gone") and PATH[page](d) in (None, "gone"), "%s: the position is no longer valid: the path goes at once" % page, PATH[page](d))
        hear(d, page, target())
        res.check(PATH[page](d) not in (None, "gone"), "%s: valid again: the path is back" % page)


def map_symbol(d, icao=0x300001):
    """[file, turned by, degrees, 0 to 360] of the symbol drawn."""
    return d.page.eval("""(() => { const i = %s.aircraft.find(a => a.Icao_addr === %d).marker.getStyle().getImage();
        return [i.getSrc().split('/').pop(), Math.round((i.getRotation() * 180 / Math.PI + 360) %% 360)]; })()""" % (SCOPE, icao))


def radar_symbol(d, icao=0x300001):
    """["diamond" or "plane", turned by]: read from the page."""
    return d.page.eval("""(() => { const s = [...document.querySelectorAll('[ui-view] .radar-target')].find(e => angular.element(e).scope().t.icao_int === %d).querySelector('.radar-plane');
        return [s.querySelector('path').getAttribute('d').length < 60 ? 'diamond' : 'plane', +s.style.transform.match(/-?[0-9.]+/)[0]]; })()""" % icao)


# Covers: RB-HLR-TRF-371
def check_direction(d, res):
    none = {"Track_valid": False}
    cases = [("a track of 0 that was sent", {"track": 0}, 0), ("a track of 90", {"track": 90}, 90), ("no track", none, None), ("no track, no speed", dict(none, Speed_valid=False), None),
             ("a track without a speed", {"track": 90, "Speed_valid": False}, 90)]
    for page, symbol, plane, diamond in (("map", map_symbol, "light.svg", "nodirection.svg"), ("radar", radar_symbol, "plane", "diamond")):
        open_page(d, page)
        for n, (what, more, turned) in enumerate(cases):
            hear(d, page, target(0x300010 + n, lon=9.9 + 0.05 * n, **more))
            got = symbol(d, 0x300010 + n)
            res.check(got == ([diamond, 0] if turned is None else [plane, turned]), "%s: %s: %s" % (page, what, "a diamond" if turned is None else "the aircraft at %d" % turned), got)
        if page == "map":
            d.page.eval("(v => { v.cancelAnimations(); v.setCenter(ol.proj.fromLonLat([10.0, 44.05])); v.setZoom(12); })(%s.map.getView())" % SCOPE)
            d.page.pump(0.8)
        d.shot("traffic_direction_" + page)
        hear(d, page, target(track=90))
        hear(d, page, target(**none))
        lost = symbol(d)
        hear(d, page, target(track=180))
        res.check(lost == [diamond, 0] and symbol(d) == [plane, 180], "%s: the track is no longer sent: a diamond, and back with the next one" % page, (lost, symbol(d)))
        old = target(track=90)
        del old["Track_valid"]
        hear(d, page, old)
        res.check(symbol(d) == [plane, 90] and PATH[page](d) not in (None, "gone"), "%s: a daemon that does not know the field: as before" % page, symbol(d))
        hear(d, page, {k: v for k, v in target(0x300030, Speed_valid=False).items() if k != "Track_valid"})
        res.check(symbol(d, 0x300030) == [diamond, 0], "%s: and its target without a speed: a diamond, not north" % page, symbol(d, 0x300030))
    open_map(d)
    for n in range(8):      # east, 200 m each
        hear(d, "map", target(lon=10.05 + n * 0.0025, **none))
    res.check(map_symbol(d) == ["light.svg", 90] and map_path(d) is None, "map: no track, but it has moved 500 m: turned as it moved, without a path", (map_symbol(d), map_path(d)))
    hear(d, "map", target(0x300002, Emitter_category=10, **none), target(0x300003, Emitter_category=10, track=90), target(0x300004, TargetType=5, SurfaceVehicleType=70, **none))
    got = [map_symbol(d, 0x300000 + i) for i in (2, 3, 4)]
    res.check(got == [["lighter-than-air.svg", 0]] * 2 + [["nodirection.svg", 0]], "map: a balloon has no nose: itself, upright; a vessel without a heading: a diamond", got)


# Covers: RB-HLR-TRF-361
def check_age(d, res):
    for page in ("map", "radar"):
        open_page(d, page)
        hear(d, page, target(age=5.0))
        res.check(PATH[page](d) not in (None, "gone"), "%s: 5 s old: a path" % page)
        d.page.pump(1.6)
        res.check(PATH[page](d) is None, "%s: no more reports, 6 s old: the path goes, the target stays" % page, PATH[page](d))
        hear(d, page, target(speed_behind=4.5))
        fresh = PATH[page](d)
        d.page.pump(1.6)
        res.check(fresh not in (None, "gone") and PATH[page](d) is None, "%s: a fresh position, the speed 5 s old: a path until the speed is 6 s old" % page, (fresh, PATH[page](d)))
        hear(d, page, target(age=1.0))
        d.page.pump(3.0)
        held = PATH[page](d)
        d.page.pump(2.6)
        res.check(held not in (None, "gone") and PATH[page](d) is None, "%s: a target that stops: there after 4 s, not after 6" % page, (held, PATH[page](d)))
    open_map(d)
    t = target(age=5.0)
    for _ in range(8):      # altitude replies between two cycles: the same report, the same Age
        hear(d, "map", t)
    res.check(map_path(d) is None, "map: messages without a new report do not keep the path", map_path(d))


# Covers: RB-HLR-TRF-360, RB-HLR-TRF-362
def check_setting(d, res):
    open_map(d, 0)
    hear(d, "map", target())
    res.check(map_path(d) is None, "map: 0 minutes: none", map_path(d))
    open_map(d, 10)
    hear(d, "map", target())
    res.check(near(offset(*map_path(d)), (20, 0)), "map: 10 minutes: ten times as long", map_path(d))
    open_radar(d, 40, 0)
    hear(d, "radar", target())
    res.check(radar_path(d) is None, "radar: 0 minutes: none", radar_path(d))
    open_radar(d, 40, None)
    hear(d, "radar", target())
    p = radar_path(d)
    res.check(p and near((p[1][0] - p[0][0], p[1][1] - p[0][1]), (0, -10), 0.05), "radar: a daemon that does not know the setting: 1 minute", p)
    d.page.send("Network.enable")
    d.page.send("Network.setBlockedURLs", urls=["*/getSettings*"])
    open_map(d, "none")
    hear(d, "map", target())
    res.check(map_path(d) is None, "map: the setting is not read: none, it could be switched off", map_path(d))
    d.page.send("Network.setBlockedURLs", urls=[])
    d.page.wait(SCOPE + ".projectionMinutes !== null", timeout=8, label="asked again")


# Covers: RB-HLR-TRF-365
def check_trail(d, res):
    open_map(d)
    for n in range(12):     # east, 400 m each
        hear(d, "map", target(lon=10.0 + n * 0.005, track=90))
    d.page.eval("(v => { v.cancelAnimations(); v.setCenter(ol.proj.fromLonLat([10.055, 44.05])); v.setZoom(12.5); })(%s.map.getView())" % SCOPE)
    d.page.pump(0.8)
    strokes = d.page.eval("""(() => { const l = %s.map.getLayers().getArray().find(l => l.get('title') === 'Aircraft trails 5NM'), f = l.getSource().getFeatures();
        const s = l.getStyle(); return [f.length, (Array.isArray(s) ? s : [s]).map(s => [ol.color.asArray(s.getStroke().getColor()).slice(0, 3), s.getStroke().getLineDash()])]; })()""" % SCOPE)
    grey = [c for c, _ in strokes[1]]
    res.check(strokes[0] == 1 and all(max(c) - min(c) < 10 for c in grey) and all(dash for _, dash in strokes[1]), "map: the trail is grey and dotted", strokes)
    w, _, rgb = _png_rgb(d.shot("traffic_trail"))
    a, b = [pixel(d, (44.05, lon)) for lon in (10.005, 10.045)]
    dark = [sum(rgb[(int(a[1]) * w + x) * 3:(int(a[1]) * w + x) * 3 + 3]) < 400 for x in range(int(a[0]), int(b[0]))]
    dots = sum(1 for p, q in zip(dark, dark[1:]) if q and not p)
    res.check(dots > 8, "map: the dots are on the screen", dots)


# Covers: RB-HLR-TRF-363
def check_layer(d, res):
    check_trail(d, res)
    open_map(d)
    z = "(t => %s.map.getLayers().getArray().find(l => l.get('title') === t).getZIndex())" % SCOPE
    order = d.page.eval("['Glide range', 'Traffic paths', 'My path', 'Aircraft trails 5NM', 'Aircraft symbols'].map%s" % z)
    res.check(order == sorted(set(order)), "above the glide range, below the own path, the trails and the symbols", order)
    names = d.page.eval("(p => { document.querySelector('.layer-switcher button').click(); return document.querySelector('.layer-switcher').innerText; })()")
    res.check("Traffic paths" in names, "it is in the list of layers", names)
    d.page.eval(LAYER + ".setVisible(false)")
    d.page.goto(d.srv.url + "/RB-01/index.html#/home")
    d.page.wait("!!window.situation", timeout=20, label="page")
    open_map(d)
    fly(d)
    hear(d, "map", target())
    others = d.page.eval("['My path', 'Aircraft trails 5NM', 'Aircraft symbols'].map(t => %s.map.getLayers().getArray().find(l => l.get('title') === t).getVisible())" % SCOPE)
    res.check(d.page.eval(LAYER + ".getVisible()") is False and others == [True] * 3 and line(d) is not None and near(own_ends(d), (2, 0)) and map_path(d) != "gone",
              "switched off, also after a reload: the targets and the own path stay", others)
    d.page.eval(LAYER + ".setVisible(true)")
    d.page.eval("%s.aircraft.forEach(a => a.Age = a.ageReceived = 100)" % SCOPE)
    d.page.pump(1.5)
    res.check(d.page.eval("[%s.aircraft.length, %s.trafficPaths.getFeatures().length]" % (SCOPE, SCOPE)) == [0, 0], "a target that is removed leaves no path")


# Covers: RB-HLR-TRF-362
def check_radar(d, res):
    cos = math.cos(math.radians(44))
    for reach in (2, 5, 10, 20, 40):
        open_radar(d, reach)
        unit = 200 / reach
        # half way out to the north, 97 kt on 213: across the ring at 2 NM, inside at the others
        hear(d, "radar", target(lat=44 + reach / 120, lon=10.0, track=213, speed=97), target(0x300002, lat=44.0, lon=10 + reach * 0.9 / 60 / cos, track=90, speed=450))
        p, q = radar_path(d), radar_path(d, 0x300002)
        res.check(p and near(p[0], (0, -100), 0.3) and near((p[1][0] - p[0][0], p[1][1] - p[0][1]), (-0.8805 * unit, 1.3558 * unit), 0.05),
                  "radar %d NM: 97 kt on 213, not rounded to 95 and 215" % reach, p)
        want = min(200, 180 + 7.5 * unit)
        res.check(q and near(q[1], (want, 0), 0.5), "radar %d NM: 450 kt outwards: ends at %d of 200" % (reach, want), q)
    fly(d, n=1, track=90.0)
    open_radar(d, 10)
    hear(d, "radar", target(track=0))
    d.shot("traffic_paths_radar")
    res.check(d.page.eval("(e => [getComputedStyle(e).stroke, getComputedStyle(e).fill, getComputedStyle(e).strokeDasharray])(document.querySelector('[ui-view] .traffic-path'))") == ["rgb(255, 255, 255)", "none", "none"],
              "radar: solid, in the white of the targets")
    hear(d, "radar", target(lat=44.3))
    res.check(radar_path(d) == "gone" and d.page.eval("[...document.querySelectorAll('[ui-view] .traffic-path')].every(e => !e.points.length)"), "radar: a target that leaves the range: no path")
    hear(d, "radar", target())
    back = radar_path(d)
    hear(d, "radar", target(Alt=9000))
    res.check(back not in (None, "gone") and d.page.eval("[...document.querySelectorAll('[ui-view] .traffic-path')].every(e => !e.points.length)"), "radar: a target that leaves the altitude band: no path", back)
    hear(d, "radar", target())
    d.page.eval("document.querySelector('[ui-view] .radar-zoomout').click()")
    d.page.pump(0.3)
    res.check(d.page.eval("[...document.querySelectorAll('[ui-view] .traffic-path')].every(e => !e.points.length)"), "radar: another range: none until the next report, as the symbol")


def main():
    res = Result()
    with Display(window="1024,768") as d:
        d.page.wait("!!window.situation", timeout=25, label="page")
        for part in sys.argv[1:] or ["ends", "none", "direction", "age", "setting", "layer", "radar"]:
            globals()["check_" + part](d, res)
        res.check(not d.js_errors(), "no JS errors", d.js_errors()[:2])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
