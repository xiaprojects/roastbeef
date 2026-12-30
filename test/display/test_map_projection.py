#!/usr/bin/env python3
"""The projected path of the own aircraft on the map (RBP-017, js/projection.js).

projection_check.js has the arithmetic, without a browser. Here the page: what is on the map,
from the situation socket to the line and the pixels.

    line       starts at the aircraft, ends where the table of RBP-017 says, cyan, straight and curved
    fix        none without a fix, 3 s after the last one, and when the daemon stops
    speed      none below 30 kt, back at 35
    setting    0 draws nothing, 10 minutes ten times as long, no answer no path, an old daemon 1 minute
    marks      one a minute, gone when they are closer than 12 px
    own        the own symbol: an aircraft turned to the track, a ring without a current one
    layer      switched off, also after a reload; above the glide range, below the symbols
    settings   the field, what blocks Save, what is posted
"""

import json
import math
import os
import subprocess
import sys
import time

from plates import Display, Result, _png_rgb
from test_map_terrain import LAYERS_RESTORED, SCOPE
from test_settings import ADDON, VIEW, blocked, count, posts, save, set_input, tab

HERE = os.path.dirname(os.path.abspath(__file__))
LAYER = "%s.map.getLayers().getArray().find(l => l.get('title') === 'My path')" % SCOPE
SAVED = "localStorage.getItem('stratux.map.layers.My path.visible')"
LINE = """(() => { const f = %s.projectionSource.getFeatures(); if (f.length !== 1) return null;
    return f[0].getGeometry().getCoordinates().map(c => { const p = ol.proj.toLonLat(c); return [p[1], p[0]]; }); })()""" % SCOPE
CLOCK = [40000.0]


def fly(d, rate=0.0, track=0.0, speed=120.0, n=26, step=0.2, lat=44.0, fix=2, **more):
    """n new fixes, the last with this track. In the page's own event, so that the pace is exact."""
    for i in range(n):
        CLOCK[0] += step
        s = dict({"GPSLastFixSinceMidnightUTC": CLOCK[0], "GPSTrueCourse": (track - rate * (n - 1 - i) * step) % 360, "GPSGroundSpeed": float(speed),
                  "GPSFixQuality": fix, "GPSLatitude": lat, "GPSLongitude": 10.0, "GPSAltitudeMSL": 3000.0, "GPSTurnRate": 0.0,
                  "GPSLastGroundTrackTime": "fix %.1f" % CLOCK[0]}, **more)
        send(d, s)


def send(d, s):
    d.page.eval("window.dispatchEvent(new CustomEvent('SituationUpdated', {detail: Object.assign({}, window.situation, %s)}))" % json.dumps(s))


def line(d):
    return d.page.eval(LINE)


def offset(a, b):
    """North and east of b from a, NM."""
    p, q, dl = math.radians(a[0]), math.radians(b[0]), math.radians(b[1] - a[1])
    dist = 2 * math.asin(math.sqrt(math.sin((q - p) / 2) ** 2 + math.cos(p) * math.cos(q) * math.sin(dl / 2) ** 2))
    course = math.atan2(math.sin(dl) * math.cos(q), math.cos(p) * math.sin(q) - math.sin(p) * math.cos(q) * math.cos(dl))
    return [math.degrees(dist) * 60 * math.cos(course), math.degrees(dist) * 60 * math.sin(course)]


def ends(d):
    pts = line(d)
    return offset(pts[0], pts[-1]) if pts else None


def near(got, want, by=0.01):
    return got is not None and all(abs(g - w) <= by for g, w in zip(got, want))


def open_map(d, minutes=1):
    """The map with this setting. None: a daemon without it. "none": do not wait for an answer."""
    if minutes == "none":
        pass
    elif minutes is None:
        d.srv.settings.pop("Projection_Minutes", None)
    else:
        d.srv.settings["Projection_Minutes"] = minutes
    d.page.eval("window.location.hash = '#/home'")
    d.page.pump(0.5)
    d.show("map", "#map_display canvas", timeout=30)
    d.page.wait(LAYERS_RESTORED, timeout=20, label="layers")
    if minutes != "none":
        d.page.wait(SCOPE + ".projectionMinutes !== null", timeout=10, label="the setting")


def zoom(d, z, lat=44.0):
    d.page.eval("(v => { v.cancelAnimations(); v.setCenter(ol.proj.fromLonLat([10, %r])); v.setZoom(%r); })(%s.map.getView())" % (lat, z, SCOPE))
    d.page.pump(0.8)


def cyan(d, name, box):
    """How many pixels of the path are in a box of the screen, [left, top, right, bottom]."""
    w, _, rgb = _png_rgb(d.shot(name))
    return sum(1 for y in range(int(box[1]), int(box[3])) for x in range(int(box[0]), int(box[2]))
               if rgb[(y * w + x) * 3] < 60 and rgb[(y * w + x) * 3 + 1] > 200 and rgb[(y * w + x) * 3 + 2] > 200)


def pixel(d, point):
    return d.page.eval("%s.map.getPixelFromCoordinate(ol.proj.fromLonLat([%r, %r]))" % (SCOPE, point[1], point[0]))


# Covers: RB-HLR-SIT-250, RB-HLR-SIT-251, RB-HLR-SIT-252, RB-HLR-SIT-253
def check_line(d, res):
    open_map(d, 10)
    for lat in (0.0, 44.0, -33.0):
        for track, rate, want in ((0, 0, (20, 0)), (90, 0, (0, 20)), (0, 3, (0, 0))):
            fly(d, rate, track, lat=lat)
            res.check(near(ends(d), want) and near(line(d)[0], (lat, 10.0), 1e-6), "10 min at 120 kt, lat %d, track %d, %d deg/s: ends %s NM north and east" % (lat, track, rate, want), ends(d))
    turned = d.page.eval(SCOPE + ".projectionShown")
    res.check(turned["whole"] is False and len(turned["points"]) == 73, "a turn of 3 deg/s for 10 min is one full turn", len(turned["points"]))
    open_map(d, 1)
    for rate, want in ((3, 1.273), (-3, -1.273)):
        fly(d, rate, 359.0 if rate > 0 else 1.0)
        a = math.radians(-1.0 if rate > 0 else 1.0)
        res.check(near(ends(d), (-want * math.sin(a), want * math.cos(a))), "1 min at %d deg/s across north: half a circle to the %s" % (rate, "right" if rate > 0 else "left"), ends(d))
    fly(d, 1.8)
    res.check(near(ends(d), (2, 0)), "1.8 deg/s: straight", ends(d))
    fly(d, 0, n=3)
    zoom(d, 12)
    fly(d, 0)
    d.page.pump(0.4)
    a, b = pixel(d, line(d)[0]), pixel(d, line(d)[-1])
    seen = cyan(d, "map_projection_straight", (a[0] - 3, b[1] + 25, a[0] + 3, a[1] - 40))
    long = a[1] - 40 - b[1] - 25
    res.check(long > 40 and seen >= 1.5 * long, "the line is on the screen, cyan, from the aircraft ahead", (seen, long))
    fly(d, 3)
    d.page.pump(0.4)
    d.shot("map_projection_turn")


# Covers: RB-HLR-SIT-254, RB-HLR-SIT-256
def check_fix(d, res):
    open_map(d, 1)
    fly(d)
    res.check(line(d) is not None, "a fix: the path")
    fly(d, n=1, fix=0)
    res.check(line(d) is None, "the fix is lost: none, at once")
    fly(d, n=1)
    res.check(line(d) is None, "one fix can be an old one: none yet")
    fly(d, n=1)
    res.check(line(d) is not None, "the next fix: the path is back")
    d.page.pump(2.2)
    held = line(d) is not None
    d.page.pump(1.6)
    res.check(held and line(d) is None, "no message for 3 s: the path is gone, with no message to say so", held)
    fly(d)
    for _ in range(8):
        send(d, {"GPSLastFixSinceMidnightUTC": CLOCK[0], "GPSTrueCourse": 0.0, "GPSGroundSpeed": 120.0, "GPSFixQuality": 2, "GPSLatitude": 44.0, "GPSLongitude": 10.0})
        d.page.pump(0.5)
    res.check(line(d) is None, "the same old fix repeated for 4 s: gone too")
    for speed, want in ((40, True), (30, True), (29, False), (32, False), (34.9, False), (35, True), (32, True)):
        fly(d, speed=speed, n=2)
        res.check((line(d) is not None) == want, "%s kt: %s" % (speed, "path" if want else "none"))
    # through the real socket: the path moves with each fix
    t = time.time()
    d.srv.push("/situation", dict(d.srv.situation, GPSLastFixSinceMidnightUTC=CLOCK[0] + 0.2, GPSLastGroundTrackTime="fix pushed", GPSLatitude=45.0, GPSLongitude=9.0, GPSGroundSpeed=120.0, GPSTrueCourse=0.0, GPSFixQuality=2))
    try:
        d.page.wait("(l => l && Math.abs(l[0][0] - 45) < 0.001)(%s)" % LINE, timeout=3, label="moved")
        moved = time.time() - t
    except TimeoutError:
        moved = 99
    res.check(moved < 1, "a new fix from the daemon moves the path within 1 s", moved)


# Covers: RB-HLR-SIT-255
def check_setting(d, res):
    open_map(d, 0)
    fly(d)
    res.check(line(d) is None, "0 minutes: no path")
    open_map(d, None)
    fly(d)
    res.check(near(ends(d), (2, 0)), "a daemon that does not know the setting: 1 minute", ends(d))
    d.page.send("Network.enable")
    d.page.send("Network.setBlockedURLs", urls=["*/getSettings*"])
    open_map(d, "none")
    fly(d)
    res.check(d.page.eval(SCOPE + ".projectionMinutes") is None and line(d) is None, "the daemon does not answer: no path, it could be switched off")
    d.srv.settings["Projection_Minutes"] = 2
    d.page.send("Network.setBlockedURLs", urls=[])
    d.page.wait(SCOPE + ".projectionMinutes === 2", timeout=8, label="asked again")
    fly(d)
    res.check(near(ends(d), (4, 0)), "it answers later: the path, 2 minutes", ends(d))
    open_map(d, 20)
    fly(d)
    res.check(near(ends(d), (40, 0)), "20 minutes", ends(d))


# Covers: RB-HLR-SIT-257
def check_marks(d, res):
    open_map(d, 10)
    fly(d, track=90)
    count_styles = "(l => l.getStyleFunction()(l.getSource().getFeatures()[0], %s.map.getView().getResolution()).length)(%s)" % (SCOPE, LAYER)
    zoom(d, 10)
    styles = d.page.eval(count_styles)
    d.shot("map_projection_marks")
    res.check(styles == 2 + 20 + 1, "zoomed in: ten marks and the minutes at the end", styles)
    zoom(d, 7)
    styles = d.page.eval(count_styles)
    res.check(styles == 2, "zoomed out: marks closer than 12 px are left out", styles)


def own_symbol(d):
    """[file, turned by]. The place is the centre of the symbol: a pin stood on it, and hid the path."""
    return d.page.eval("""(() => { const l = %s.gpsLayer, s = l.getStyle(), f = l.getSource().getFeatures()[0]; const i = (f.getStyle() || s).getImage();
        if (!i) return null;
        return [i.getSrc().split('/').pop(), Math.round((i.getRotation() * 180 / Math.PI + 360) %% 360)]; })()""" % SCOPE)


# Covers: RB-HLR-SIT-258
def check_own(d, res):
    open_map(d, 1)
    for track in (0, 90, 213):
        fly(d, n=3, track=track)
        res.check(own_symbol(d) == ["own.svg", track], "own symbol: an aircraft turned to %d" % track, own_symbol(d))
    fly(d, n=3, speed=10, track=45)
    res.check(own_symbol(d) == ["own.svg", 45] and line(d) is None, "own symbol: turned when it taxies too, where there is no path", own_symbol(d))
    fly(d, n=3, speed=2, track=45)
    res.check(own_symbol(d) == ["own-nodirection.svg", 0], "own symbol: standing: the receiver has no track: a ring", own_symbol(d))
    fly(d, n=3, track=90)
    fly(d, n=1, track=90, fix=0)
    res.check(own_symbol(d) == ["own-nodirection.svg", 0], "own symbol: no fix: a ring at once", own_symbol(d))
    fly(d, n=3, track=90)
    before = own_symbol(d)
    d.page.pump(3.8)
    res.check(before == ["own.svg", 90] and own_symbol(d) == ["own-nodirection.svg", 0], "own symbol: no new fix for 3 s: a ring", (before, own_symbol(d)))
    fly(d, n=3, track=90)
    d.page.eval("(v => { v.cancelAnimations(); v.setCenter(ol.proj.fromLonLat([10.0, 44.0])); v.setZoom(12); })(%s.map.getView())" % SCOPE)
    d.page.pump(0.8)
    fly(d, n=2, track=90)
    d.page.pump(0.3)
    w, _, rgb = _png_rgb(d.shot("map_own_symbol"))
    x, y = [int(v) for v in pixel(d, (44.0, 10.0))]
    seen = [list(rgb[(q * w + p) * 3:(q * w + p) * 3 + 3]) for p, q in ((x, y), (x - 8, y), (x - 1, y - 10), (x - 1, y + 10))]    # flies east: its tail and its wings
    res.check(all(max(abs(a - b) for a, b in zip(c, (0, 255, 255))) < 40 for c in seen), "own symbol: cyan, its centre on the own position", seen)


# Covers: RB-HLR-SIT-256, RB-HLR-SIT-257
def check_layer(d, res):
    open_map(d, 1)
    order = d.page.eval("(z => [z('Glide range'), z('My path'), z('Aircraft trails 5NM'), z('Aircraft symbols')])(t => %s.map.getLayers().getArray().find(l => l.get('title') === t).getZIndex())" % SCOPE)
    fly(d)
    own = d.page.eval(SCOPE + ".gpsLayer.getZIndex()")
    res.check(order == sorted(order) and len(set(order)) == 4 and order[1] < own < order[2], "above the glide range, below the own symbol, and that below the trails and the targets", (order, own))
    names = d.page.eval("(p => { document.querySelector('.layer-switcher button').click(); return document.querySelector('.layer-switcher').innerText; })()")
    res.check("My path" in names, "it is in the list of layers", names)
    d.page.eval(LAYER + ".setVisible(false)")
    res.check(d.page.eval(SAVED) == "false", "switched off: remembered")
    d.page.goto(d.srv.url + "/RB-01/index.html#/home")
    d.page.wait("!!window.situation", timeout=20, label="page")
    open_map(d, 1)
    res.check(d.page.eval(LAYER + ".getVisible()") is False, "off after a reload")
    d.page.eval(LAYER + ".setVisible(true)")


# Covers: RB-HLR-SIT-255
def check_settings(d, res):
    d.srv.settings["Projection_Minutes"] = 1
    d.show("addons/settings", VIEW + ".addonSettingsTabs", timeout=25)
    tab(d, "Hardware")
    before = count(d, "/setSettings")
    for bad in (21, -1, 1.5):
        set_input(d, "hardware.Projection_Minutes", bad)
        res.check(blocked(d)[0], "settings: %s minutes blocks Save" % bad, blocked(d))
    set_input(d, "hardware.Projection_Minutes", 10)
    save(d)
    body = posts(d, "/setSettings", before)
    res.check(any(b.get("Projection_Minutes") == 10 for b in body), "settings: 10 minutes are sent as a number", body)


def main():
    if subprocess.run(["node", os.path.join(HERE, "projection_check.js")], stdout=subprocess.DEVNULL).returncode:
        print("  projection_check.js fails: run it alone")
    res = Result()
    d = Display(window="1024,768")
    d.srv.rest["/addons"] = d.srv.rest["/addons"] + [ADDON]
    with d:
        d.page.wait("window.aircraftData !== undefined && !!angular.element(document.body).injector().get('$state').get('settings')", timeout=25, label="addon registered")
        for part in sys.argv[1:] or ["line", "fix", "setting", "marks", "own", "layer", "settings"]:
            globals()["check_" + part](d, res)
        res.check(not d.js_errors(), "no JS errors", d.js_errors()[:2])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
