#!/usr/bin/env python3
"""The V-speeds of aircraft.json on every speed indication, and the arcs made from them.

js/vspeeds.js has the arithmetic, checked without a browser in vspeeds_check.js. Here the pages:

    gauge      the tick of each V-speed is where the needle points at that speed, on three dials
               and in three units; no letters touch each other, the speed, or leave the circle
    tapes      attitude plate and G5 viewer: the letters are level with the pointer when the speed
               is that V-speed, on an airspeed and on a ground speed; red starts at Vne
    3D view    a moving scale with the arc colours, only with a V-speed and a fix; the label is GS
    settings   the list, what blocks Save, and the button that fills the arcs
    without    an aircraft.json with no vSpeeds shows what it showed before

The speeds here are invented, of no aircraft.
"""

import copy
import json
import os
import subprocess
import sys

from plates import Display, Result, _png_rgb
from test_g5viewer import ADDON as G5
from test_settings import ADDON, SCOPE, VIEW, badge, blocked, count, posts, press, save, set_input_nth, tab

HERE = os.path.dirname(os.path.abspath(__file__))
PROFILE = json.load(open(os.path.join(HERE, "../../web/settings/aircraft.json")))
KT = {"speed": "KT", "speedConversionFromKmh": {"multiply": 0.5399568, "sum": 0}}
KMH = {"speed": "KMH", "speedConversionFromKmh": {"multiply": 1, "sum": 0}}
MPH = {"speed": "MPH", "speedConversionFromKmh": {"multiply": 0.6213712, "sum": 0}}
SPEEDS = {"Vs0": 50, "Vs": 60, "Vmc": 66, "Vr": 70, "Vx": 78, "Vy": 90, "Vfe": 96, "Va": 125, "Vno": 150, "Vne": 190}
RED = "rgb(255, 0, 0)"


def profile(speeds=SPEEDS, units=KT, dial=(0, 200, 0, 330), glide=84, arcs=None):
    p = copy.deepcopy(PROFILE)
    p["units"].update(units)
    p["GPSGroundSpeed"]["unit"] = units["speed"]
    p["bestGlide"]["speedKt"] = glide
    p["vSpeeds"] = [{"name": n, "kt": kt, "show": True} for n, kt in speeds.items()] + [{"name": "Vg", "show": True}]
    p["GPSGroundSpeed"].update(minSpeed=dial[0], maxSpeed=dial[1], startSpeedDegree=dial[2], endSpeedDegree=dial[3])
    if arcs is not None:
        p["GPSGroundSpeed"]["arcs"] = arcs
    return p


def use(d, p, plate, ready):
    """The page with this profile, as after a start: fill = the arcs of the button."""
    d.page.eval("window.location.hash = '#/home'")
    d.page.pump(0.4)
    d.page.eval("window.aircraftData = %s" % json.dumps(p))
    d.show(plate, ready)


def filled(d, p):
    p["GPSGroundSpeed"]["arcs"] = d.page.eval("vSpeedArcs(%s).arcs" % json.dumps(p))
    return p


SEQ = [0]


def speed(d, gs, ias=0.0, fix=2, wait=1.4):
    SEQ[0] += 1
    d.fly(frames=2, interval=0.2, TestSeq=SEQ[0], GPSGroundSpeed=gs, IndicatedAirSpeed=ias, GPSFixQuality=fix, AHRSPitch=0.0,
          AHRSRoll=0.0, GPSLatitude=44.88, GPSLongitude=10.0, GPSAltitudeMSL=3500.0, GPSTrueCourse=100.0)
    d.page.wait("window.situation.TestSeq === %d" % SEQ[0], timeout=30, label="frame")
    d.page.pump(wait)  # the tape eases for 1 s


def size(d, w, h):
    d.page.send("Emulation.setDeviceMetricsOverride", width=w, height=h, deviceScaleFactor=1, mobile=False)
    d.page.pump(0.6)


TICKS = """(function () {
    // where the tick and the needle point, from what is on the screen, deg clockwise from the top
    const V = '[ui-view] .speed ';
    const turn = e => { const m = new DOMMatrix(getComputedStyle(e).transform); return Math.atan2(m.b, m.a) * 180 / Math.PI; };
    const out = {};
    document.querySelectorAll(V + '.speed-vtick').forEach(e => { out[angular.element(e).scope().tick.name] = turn(e); });
    return {ticks: out, needle: turn(document.querySelector(V + '.speed-fi_needle')) - 90,
            source: document.querySelector(V + '.speed-label').textContent};
})()"""


# Covers: RB-HLR-SPD-290
def check_gauge(d, res):
    for units, dial in ((KT, (0, 200, 0, 330)), (KMH, (40, 240, 0, 300)), (MPH, (50, 400, 0, 350))):
        use(d, profile(units=units, dial=dial), "speed", "[ui-view] .speed-vtick")
        factor = 1.852 * units["speedConversionFromKmh"]["multiply"]
        worst, seen = 0.0, []
        for name in ("Vs", "Vr", "Vg", "Va", "Vne"):
            kt = SPEEDS.get(name, 84)
            speed(d, 20.0, kt, wait=0.4)
            g = d.page.eval(TICKS)
            inside = dial[0] <= kt * factor <= dial[1]
            if inside != (name in g["ticks"]):
                worst = 999
            if inside:
                seen.append(name)
                worst = max(worst, abs((g["ticks"][name] - g["needle"] + 180) % 360 - 180))
        res.check(worst <= 1.0 and len(seen) >= 3, "dial %s %s: each tick is where the needle points at that speed" % (dial, units["speed"]),
                  "worst %.2f deg, %s" % (worst, seen))
        res.check(g["source"] == "IAS", "on an airspeed")
    use(d, profile(), "speed", "[ui-view] .speed-vtick")
    speed(d, 90.0, wait=0.4)
    g = d.page.eval(TICKS)
    res.check(g["source"] == "GS" and len(g["ticks"]) == 11 and abs((g["ticks"]["Vy"] - g["needle"] + 180) % 360 - 180) <= 1, "on a ground speed they stay, and the label says GS", g)


BOXES = """(function (sel) {
    return Array.from(document.querySelectorAll(sel)).filter(e => e.textContent.trim() || e.dataset.box).map(e => {
        const range = document.createRange(); range.selectNodeContents(e);
        const r = range.getBoundingClientRect(); return [e.textContent.trim(), r.left, r.top, r.right, r.bottom]; });
})(%s)"""


def boxes(d, sel):
    return d.page.eval(BOXES % json.dumps(sel))


def touch(a, b, slack=1.5):
    return min(a[3], b[3]) - max(a[1], b[1]) > slack and min(a[4], b[4]) - max(a[2], b[2]) > slack


# Covers: RB-HLR-SPD-290
def check_gauge_letters(d, res):
    names = sorted("S0 S MC R X Y FE A NO NE G".split())
    for w, h in ((480, 480), (800, 480), (1024, 600), (1280, 800)):
        size(d, w, h)
        p = profile()
        d.page.goto(d.srv.url + "/RB-01/index.html#/home")
        d.page.wait("window.aircraftData !== undefined", timeout=20, label="profile")
        use(d, filled(d, p), "speed", "[ui-view] .speed-vtick")
        speed(d, 20.0, 188.0, wait=0.5)
        letters = boxes(d, "[ui-view] .speed-vletters")
        texts = sorted("/".join(b[0] for b in letters).split("/"))
        res.check(texts == names, "%dx%d: the letters of all eleven, Vr too" % (w, h), texts)
        others = boxes(d, "[ui-view] .speed-value, [ui-view] .speed-label, [ui-view] .speed-unit")
        # the box of the readout is taller than its digits: judge the digits
        others = [[o[0], o[1], o[2] + 0.12 * (o[4] - o[2]), o[3], o[4] - 0.12 * (o[4] - o[2])] for o in others]
        bad = [(a[0], b[0]) for i, a in enumerate(letters) for b in letters[i + 1:] + others if touch(a, b)]
        res.check(not bad, "%dx%d: they touch neither each other nor the speed and its label" % (w, h), bad)
        dial = d.page.eval("(r => [r.left + r.width / 2, r.top + r.height / 2, r.width / 2])(document.querySelector('[ui-view] .speed').getBoundingClientRect())")
        far = max(((x - dial[0]) ** 2 + (y - dial[1]) ** 2) ** 0.5 for b in letters for x in (b[1], b[3]) for y in (b[2], b[4]))
        res.check(far <= dial[2], "%dx%d: inside the round dial" % (w, h), (far, dial))
        d.shot("vspeeds_speed_%dx%d" % (w, h))
    size(d, 1024, 768)


TAPE = """(function () {
    const mid = e => { const r = e.getBoundingClientRect(); return r.top + r.height / 2; };
    const out = {};
    document.querySelectorAll('[ui-view] .attitude-vspeed').forEach(e => { if (e.textContent) out[e.textContent] = mid(e); });
    const plate = document.querySelector('[ui-view] .attitude-ladder-window').getBoundingClientRect();
    return {marks: out, shown: parseInt(document.querySelector('[ui-view] .attitude-speed').innerText), pointer: plate.top + plate.height / 2, unit: 0.6 * Math.min(plate.width, plate.height) / 100,
            source: document.querySelector('[ui-view] .attitude-speed-source').innerText};
})()"""


# Covers: RB-HLR-SPD-300
def check_attitude(d, res):
    for units, by in ((KT, "ias"), (KMH, "gs"), (MPH, "ias")):
        use(d, profile(units=units), "attitude", "[ui-view] .attitude-vspeed")
        worst = {}
        for name in ("Vr", "Vy", "Vne"):
            kt = SPEEDS[name]
            speed(d, *((30.0, float(kt)) if by == "ias" else (float(kt), 0.0)))
            t = d.page.eval(TAPE)
            worst[name] = round((t["marks"].get(name[1:].upper(), 9999) - t["pointer"]) / t["unit"], 2)
        res.check(all(abs(v) <= 1 for v in worst.values()) and ("GS" if by == "gs" else "IAS") in t["source"],
                  "attitude tape, %s, %s: the letters are level with the pointer at their speed" % (units["speed"], by.upper()), worst)
    use(d, profile({"Vs": 60, "Vne": 230}, KMH), "attitude", "[ui-view] .attitude-vspeed")
    speed(d, 60.0)
    t = d.page.eval(TAPE)
    res.check(sorted(t["marks"]) == ["G", "S"], "a V-speed over the end of the tape (426 of 400) has no mark, the others stay", t["marks"])


def red_edge(d, x, y0, y1):
    """The lowest red pixel down column x of the screen between y0 and y1."""
    w, _, rgb = _png_rgb(d.shot("vspeeds_edge"))
    red = [y for y in range(int(y0), int(y1)) if rgb[(y * w + int(x)) * 3] > 200 and rgb[(y * w + int(x)) * 3 + 1] < 60 and rgb[(y * w + int(x)) * 3 + 2] < 60]
    return max(red) + 1 if red else None


# Covers: RB-HLR-SPD-300
def check_red(d, res):
    """Red never starts above Vne. Until 2026-12-30 it could start 5 units late: at 183, only from 185."""
    size(d, 1024, 768)
    for vne in (183, 190, 187):
        use(d, filled(d, profile(dict(SPEEDS, Vne=vne))), "attitude", "[ui-view] .attitude-vspeed")
        speed(d, 30.0, float(vne) - 12)
        t = d.page.eval(TAPE)
        r = d.page.eval("(r => [r.left, r.right])(document.querySelector('[ui-view] .attitude-left-bar-ias').getBoundingClientRect())")
        edge = red_edge(d, r[0] + 2, t["pointer"] - 25 * t["unit"], t["pointer"])
        at = None if edge is None else t["shown"] + (t["pointer"] - edge) / t["unit"]
        res.check(at is not None and abs(at - vne) <= 0.4, "Vne %d: the red of the attitude tape starts there" % vne, at)
    # The thin arc of the flaps, from Vs to Vfe, is not a colour of the tape
    cells = d.page.eval("Array.from(document.querySelectorAll('[ui-view] .attitude-left-bar-slider')).filter(e => e.querySelector('.attitude-left-bar-ias'))"
                        ".map(e => [parseInt(e.textContent), getComputedStyle(e.querySelector('.attitude-left-bar-ias')).backgroundColor])")
    green = [v for v, c in cells if c == "rgb(0, 255, 0)"]
    res.check(min(green) == 70 and max(green) == 150, "the thin arc does not change the colours: green from Vs to Vno", (min(green), max(green)))


G5_HOOK = """(function () {
    if (window.__g5) return; window.__g5 = {};
    const P = CanvasRenderingContext2D.prototype, f = P.fillText;
    P.fillText = function (s, x, y) { const m = this.getTransform(); window.__g5[s] = [m.a * x + m.e, m.d * y + m.f, m.d]; return f.apply(this, arguments); };
})()"""


# Covers: RB-HLR-SPD-300
def check_g5(d, res):
    d.page.eval(G5_HOOK)
    for units, by in ((KT, "ias"), (KMH, "gs")):
        use(d, filled(d, profile(units=units)), "addons/G5Viewer", "[ui-view] canvas")
        worst = {}
        for name in ("Vr", "Vy", "Vne"):
            kt = SPEEDS[name]
            d.page.eval("window.__g5 = {}")
            speed(d, *((30.0, float(kt)) if by == "ias" else (float(kt), 0.0)), wait=2.0)
            drawn = d.page.eval("window.__g5")
            value = str(round(kt * 1.852 * units["speedConversionFromKmh"]["multiply"]))
            letters = name[1:].upper()
            # the readout is at the pointer's height; the tape is 5 px or 2.6 px a unit
            worst[name] = round(abs(drawn[letters][1] - drawn[value][1]) / drawn[letters][2], 1) if letters in drawn and value in drawn else sorted(drawn)
        res.check(all(isinstance(v, float) and v <= (4.8 if units is KT else 2.6) for v in worst.values()),
                  "G5 viewer, %s, %s: the letters are level with the readout at their speed" % (units["speed"], by.upper()), worst)
    d.shot("vspeeds_g5")
    bands = d.page.eval("vSpeedBands(window.aircraftData.GPSGroundSpeed.arcs).map(b => [b.color, b.from])")
    res.check([b[0] for b in bands] == ["#ffffff", "#00ff00", "#ffff00", "#ff0000"], "the thin arc is not a band of its tape", bands)


SCALE = """(function () {
    const s = document.querySelector('.SynthView-speed-scale');
    const unit = document.querySelector('.SynthView-side-left > div').textContent;
    const left = document.querySelector('.SynthView-side-left');
    if (!s) return {shown: false, unit: unit, failed: left.classList.contains('attitude-fail-text')};
    const mid = e => { const r = e.getBoundingClientRect(); return r.top + r.height / 2; };
    const marks = {}; s.querySelectorAll('.SynthView-vspeed').forEach(e => { if (e.textContent) marks[e.textContent] = mid(e); });
    const c = mid(s.querySelector('.SynthView-speed-pointer')), box = left.getBoundingClientRect(), b = s.querySelector('.SynthView-speed-bands').getBoundingClientRect();
    return {shown: true, unit: unit, marks: marks, pointer: c, readout: box.top + box.height / 2, per: b.height / 100, free: b.left - box.right,
            colours: Array.from(s.querySelectorAll('.SynthView-speed-bands > div')).map(e => getComputedStyle(e).backgroundColor)};
})()"""


# Covers: RB-HLR-SPD-310, RB-HLR-SPD-320
def check_synthview(d, res):
    use(d, filled(d, profile()), "synthview", "#synthviewFrame")
    worst = {}
    for name in ("Vr", "Vy", "Vne"):
        speed(d, float(SPEEDS[name]), 120.0, wait=0.6)
        s = d.page.eval(SCALE)
        worst[name] = round((s["marks"].get(name[1:].upper(), 9999) - s["pointer"]) / s["per"], 2) if s["shown"] else None
    res.check(all(v is not None and abs(v) <= 1 for v in worst.values()), "synthetic view: the letters are level at their ground speed", worst)
    res.check(abs(s["pointer"] - s["readout"]) <= 2 and s["free"] > 0, "level with the readout, and right of it", s)
    res.check(s["unit"] == "GS KT", "the speed is labelled GS, with its unit, also with an airspeed board", s["unit"])
    res.check("NE" in s["marks"] and "NO" in s["marks"] and "A" not in s["marks"] and RED in s["colours"],
              "50 units up and down, no more, with the arc colours", s)
    speed(d, 90.0, wait=0.6)
    d.shot("vspeeds_synthview_1024x768")
    speed(d, 90.0, fix=0, wait=0.6)
    s = d.page.eval(SCALE)
    res.check(not s["shown"] and s["unit"] == "GS KT" and s["failed"], "no fix: no scale, and the speed is marked failed as before", s)
    use(d, dict(profile(), vSpeeds=[]), "synthview", "#synthviewFrame")
    speed(d, 90.0, wait=0.6)
    s = d.page.eval(SCALE)
    res.check(not s["shown"] and s["unit"] == "GS KT", "no V-speeds: no scale, GS all the same", s)


# Covers: RB-HLR-SPD-280, RB-HLR-SPD-350
def check_without(d, res):
    marks = "document.querySelectorAll('[ui-view] .speed-vtick, [ui-view] .speed-vletters, [ui-view] .attitude-vspeed').length"
    for what, value in (("missing", None), ("not a list", "Vs"), ("empty", []), ("unusable", [{"name": "Vs", "kt": "60"}, None, 7, {"name": "Vno", "kt": 401}, {}])):
        p = profile()
        p["vSpeeds"] = value
        if value is None:
            del p["vSpeeds"]
        for plate, root in (("speed", "[ui-view] .speed"), ("attitude", "[ui-view] .attitude-left-bar"), ("sixpack", "[ui-view] .speed")):
            use(d, p, plate, root)
            speed(d, 90.0, wait=0.3)
            res.check(d.page.eval(marks) == 0, "vSpeeds %s: the %s page has no mark" % (what, plate))
    p = profile()
    p["vSpeeds"].insert(0, {"name": "Bad", "kt": None, "show": True})
    use(d, p, "sixpack", "[ui-view] .speed-vtick")
    res.check(d.page.eval("document.querySelectorAll('[ui-view] .speed-vtick').length") == 11, "one unusable is left out, the others stay, and the six-pack has them")
    speed(d, 90.0)
    d.shot("vspeeds_sixpack")


# Covers: RB-HLR-SPD-300, RB-HLR-SPD-310
def check_sizes(d, res):
    """Attitude plate and synthetic view on the panels: the letters cover nothing that is read."""
    close = profile(dict(SPEEDS, Vx=88))    # beside Vy
    for w, h in ((480, 480), (800, 480), (1024, 600), (1280, 800)):
        size(d, w, h)
        for plate, root, letters, others in (
                ("attitude", "[ui-view] .attitude-vspeed", "[ui-view] .attitude-vspeed", "[ui-view] .attitude-speed, [ui-view] .attitude-speed-source, [ui-view] .attitude-selalt-value"),
                ("synthview", "#synthviewFrame", ".SynthView-vspeed", ".SynthView-side-left, .SynthView-side-left > div")):
            use(d, filled(d, copy.deepcopy(close)), plate, root)
            speed(d, 104.0, 104.0 if plate == "attitude" else 0.0)
            speed(d, 86.0, 86.0 if plate == "attitude" else 0.0)
            a, b = boxes(d, letters), boxes(d, others)
            if (w, h) == (480, 480):    # a round panel
                a = [x for x in a if all((cx - 240) ** 2 + (cy - 240) ** 2 <= 240 ** 2 for cx in (x[1], x[3]) for cy in (x[2], x[4]))]
            texts = "/".join(x[0] for x in a).split("/")
            res.check(all(t in texts for t in ("S", "R", "X", "Y", "FE")), "%dx%d %s: Vs, Vr, Vx, Vy and Vfe can be read at 86 kt" % (w, h, plate), texts)
            bad = [(x[0], y[0]) for i, x in enumerate(a) for y in a[i + 1:] + b if touch(x, y)]
            res.check(not bad, "%dx%d %s: the letters touch neither each other nor the speed" % (w, h, plate), bad)
            d.shot("vspeeds_%s_%dx%d" % (plate, w, h))
    size(d, 1024, 768)


def rows(d):
    return d.page.eval("JSON.parse(JSON.stringify(%s.aircraft.vSpeeds.map(v => ({name: v.name, kt: v.kt, show: v.show}))))" % SCOPE)


# Covers: RB-HLR-SPD-280, RB-HLR-SPD-330, RB-HLR-SPD-340
def check_settings(d, res):
    d.show("addons/settings", VIEW + ".addonSettingsTabs", timeout=25)
    d.page.wait(SCOPE + ".aircraft !== null", timeout=15, label="aircraft.json")
    tab(d, "Aircraft")
    res.check(rows(d) == [] and badge(d) != "MODIFIED", "the delivered profile has none, and opening the page changes nothing", badge(d))
    before = count(d, "/settings/aircraft.json")
    d.page.eval(SCOPE + ".aircraft.units.speed = 'KT'; " + SCOPE + ".aircraft.units.speedConversionFromKmh = {multiply: 0.5399568, sum: 0}; "
                + SCOPE + ".$apply()")
    hint = lambda: d.page.eval("document.querySelector('.addonSettingsFill .addonSettingsHint').textContent")
    old = d.page.eval("JSON.stringify(%s.aircraft.GPSGroundSpeed.arcs)" % SCOPE)
    arcs = lambda: d.page.eval("JSON.stringify(%s.aircraft.GPSGroundSpeed.arcs)" % SCOPE)
    fill = lambda what="fillArcs": (d.page.eval("document.getElementById('%s').click()" % what), d.page.pump(0.4))
    fill()
    res.check("Vs, Vno, Vne" in hint() and arcs() == old, "the button does nothing without Vs, Vno and Vne, and says so", hint())

    order = ["Vs0", "Vs", "Vr", "Vfe", "Vno", "Vne"]
    for name in order:
        press(d, "+ " + name)
    res.check(blocked(d)[0] and "Vs0: from 20 to 400 kt" in blocked(d)[1], "a name without a speed blocks Save", blocked(d))
    for i, name in enumerate(order):
        set_input_nth(d, "v.kt", SPEEDS[name], i)
    press(d, "+ Vg")
    res.check(blocked(d)[0] is False and rows(d)[-1]["name"] == "Vg", "a good list can be saved", blocked(d))
    for i, bad, word in ((1, 19, "from 20 to 400"), (1, 45, "Vs0 must be below Vs"), (4, 195, "Vno must be below Vne"), (3, 55, "Vs must be below Vfe")):
        set_input_nth(d, "v.kt", bad, i)
        now = blocked(d)
        res.check(now[0] and word in now[1] and word in hint(), "%s at %d: Save and the button are blocked, with the reason" % (order[i], bad), (now, hint()))
        set_input_nth(d, "v.kt", SPEEDS[order[i]], i)
    set_input_nth(d, "v.name", "Vs0", 1)
    res.check(blocked(d)[0] and "twice" in blocked(d)[1], "a name that is there twice blocks Save", blocked(d))
    set_input_nth(d, "v.name", "", 1)
    res.check(blocked(d)[0] and "name of 1 to 4" in blocked(d)[1], "no name blocks Save", blocked(d))
    set_input_nth(d, "v.name", "Vs", 1)

    set_dial = "%s.aircraft.GPSGroundSpeed" % SCOPE
    d.page.eval("Object.assign(%s, {minSpeed: 0, maxSpeed: 200, startSpeedDegree: 0, endSpeedDegree: 300}); %s.$apply()" % (set_dial, SCOPE))
    old = arcs()
    fill()
    res.check(arcs() == old and "Replace the" in d.page.eval("document.querySelector('.addonSettingsFill').textContent"), "the button asks first")
    fill("fillArcsNo")
    res.check(arcs() == old, "Keep keeps the arcs")
    fill()
    fill("fillArcsYes")
    got = [(a["color"], a["startDegree"], a["sizeDegree"], a["threshold"]) for a in json.loads(arcs())]
    res.check(got == [("#ffffff", "75deg", "15deg", 50), ("#00ff00", "90deg", "135deg", 60), ("#ffff00", "225deg", "60deg", 150),
                      ("#ff0000", "285deg", "5deg", 190), ("#ffffff", "90deg", "54deg", 60)], "Replace writes the five arcs, by hand 1.5 deg a knot", got)
    res.check(count(d, "/settings/aircraft.json") == before, "nothing is posted before Save")
    d.page.eval("document.querySelector('.addonSettingsVSpeeds').scrollIntoView()")
    d.shot("vspeeds_settings")
    name = d.page.eval(SCOPE + ".aircraft.name")
    save(d)
    body = posts(d, "/settings/aircraft.json", before)[-1]
    res.check([(v["name"], v.get("kt")) for v in body["vSpeeds"]] == [(n, SPEEDS[n]) for n in order] + [("Vg", None)] and "kt" not in body["vSpeeds"][-1],
              "Save writes them as numbers, Vg with no speed of its own", body["vSpeeds"])
    res.check(body["name"] == name and body["bestGlide"] == PROFILE["bestGlide"] and len(body["GPSGroundSpeed"]["arcs"]) == 5, "the rest of the profile is untouched")
    d.show("speed", "[ui-view] .speed-vtick")
    thin = d.page.eval("document.querySelectorAll('[ui-view] .arc').length + ' ' + document.querySelectorAll('[ui-view] .speed-arc-thin').length")
    res.check(thin == "5 1", "the gauge shows them at once, without a reload", thin)


def main():
    if subprocess.run(["node", os.path.join(HERE, "vspeeds_check.js")], stdout=subprocess.DEVNULL).returncode:
        print("  vspeeds_check.js fails: run it alone")
    res = Result()
    parts = sys.argv[1:] or ["gauge", "gauge_letters", "attitude", "red", "g5", "synthview", "sizes", "without", "settings"]
    d = Display(window="1024,768")
    d.srv.rest["/addons"] = d.srv.rest["/addons"] + [ADDON, G5]
    with d:
        d.page.wait("window.aircraftData !== undefined && !!angular.element(document.body).injector().get('$state').get('settings')",
                    timeout=25, label="addon registered")
        for part in parts:
            globals()["check_" + part](d, res)
        res.check(not d.js_errors(), "no JS errors", d.js_errors()[:2])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
