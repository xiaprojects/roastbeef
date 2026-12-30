"""The attitude plate's pitch ladder: on the horizon's scale, and rolling with it.

The horizon moves 1 % of the plate's height for each degree of pitch, and the
aircraft symbol sits at mid plate. The ladder must use the same scale, so the
rung for the present pitch sits on the aircraft symbol and the flight path marker
reads true against the numbers. It must also turn with the horizon in roll.
Until 2026-12-09 the ladder was an image (AttitudePitch.png) drawn at about
0.73 % a degree that did not roll: it read about 1.4 times the pitch.

    scale   pixels: pitched up 10 deg, the white rungs above the symbol are at
            mid plate - (L - 10) * k for L = 15, 20, 25 (k = height / 100). This
            check reads the screenshot, so it judges the old image ladder too
    labels  the major rungs read 10, 20, ... both sides, below the horizon as well
    roll    banked 30 deg, each rung's centre is turned with the horizon about
            its centre, and the rung is tilted 30 deg
    range   25 deg of pitch and 100 deg of bank, either way, are shown (SAE AS396B 4.3.1)
    banked  pitch and bank together: the symbol is as many degrees from the horizon, at right
            angles to it, as the pitch. Until 2026-12-30 it read pitch x cos(bank)
    clip    the ladder shows only inside a window round the symbol, so it never
            runs over the roll scale or the tapes
    overlay none on the synthetic view's overlay, which has its own camera scale
"""

import math
import sys

from plates import Display, Result, _png_rgb

PX = 3

LEVEL = {"GPSFixQuality": 2, "GPSLatitude": 44.88, "GPSLongitude": 10.0,
         "GPSAltitudeMSL": 3500.0, "BaroPressureAltitude": 3500.0, "BaroSourceType": 1,
         "AHRSPitch": 0.0, "AHRSRoll": 0.0, "AHRSStatus": 0,
         # Under the 30 kt gate: no flight path marker in the way of the pixels
         "GPSTrueCourse": 100.0, "AHRSMagHeading": 96.0, "GPSGroundSpeed": 0.0,
         "GPSVerticalSpeed": 0.0, "BaroVerticalSpeed": 0.0}

GEOMETRY = """(function () {
    var h = document.querySelector('[ui-view] .attitude-rollpitch-terrain').getBoundingClientRect();
    var p = document.querySelector('[ui-view] .attitude-rollpitch');
    var pr = p.getBoundingClientRect();
    var rungs = [];
    document.querySelectorAll('[ui-view] .attitude-ladder-rung').forEach(function (r) {
        var b = r.getBoundingClientRect();
        var labels = Array.prototype.map.call(r.querySelectorAll('.attitude-ladder-label'),
                                              function (e) { return e.innerText.trim(); });
        var m = new DOMMatrix(getComputedStyle(r.parentElement).transform);
        rungs.push({deg: parseFloat(r.getAttribute('data-deg')), labels: labels,
                    centre: [b.left + b.width / 2, b.top + b.height / 2],
                    major: r.classList.contains('attitude-ladder-rung-major'),
                    angle: Math.atan2(m.b, m.a) * 180 / Math.PI});
    });
    return {centre: [pr.left + pr.width / 2, pr.top + pr.height / 2], k: p.offsetHeight / 100,
            height: p.offsetHeight, top: pr.top, horizon: h.top, rungs: rungs};
})()"""


def fly(d, seq, **extra):
    frame = dict(LEVEL, TestSeq=seq)
    frame.update(extra)
    d.fly(frames=4, interval=0.3, **frame)
    d.page.wait("window.situation.TestSeq === %d" % seq, timeout=10, label="frame %d" % seq)
    d.page.pump(0.6)
    return d.page.eval(GEOMETRY)


def white_rows(path, x, y0, y1):
    """Centres of the runs of near-white pixels down column x between y0 and y1."""
    w, h, rgb = _png_rgb(path)
    rows = []
    for y in range(max(0, y0), min(h, y1)):
        i = (y * w + x) * 3
        r, g, b = rgb[i], rgb[i + 1], rgb[i + 2]
        rows.append(r > 225 and g > 225 and b > 225)
    runs, start = [], None
    for i, white in enumerate(rows + [False]):
        if white and start is None:
            start = i
        elif not white and start is not None:
            runs.append(y0 + (start + i - 1) / 2.0)
            start = None
    return runs


# Covers: RB-HLR-ATT-550
def check_scale(d, res):
    """Read off the screenshot: the old image ladder fails this, the new one passes."""
    symbol = fly(d, 1)["centre"][1]  # the plate's element moves with pitch: level, it is at the symbol
    g = fly(d, 10, AHRSPitch=10.0)
    path = d.shot("ladder_scale")
    cx, cy, k = int(g["centre"][0]), symbol, g["k"]
    # Two columns, either side of the centre and clear of the symbol's centre dot,
    # inside even the short 5 deg rungs
    for x in (cx - 12, cx + 12):
        runs = white_rows(path, x, int(cy - 18 * k), int(cy - 3 * k))
        for L in (15, 20, 25):
            want = cy - (L - 10) * k
            hit = [r for r in runs if abs(r - want) <= PX]
            res.check(bool(hit), "pitch 10: the %d deg rung is %d deg above the symbol (column %d)"
                      % (L, L - 10, x), "want y %.1f, white rows at %s" % (want, runs))


# Covers: RB-HLR-ATT-550
def check_labels_and_roll(d, res):
    g = fly(d, 2)
    majors = {r["deg"]: r["labels"] for r in g["rungs"] if r["major"]}
    res.check(majors.get(10) == ["10", "10"] and majors.get(-20) == ["20", "20"],
              "major rungs read their pitch both sides, below the horizon too", majors)
    res.check(all(r["deg"] % 5 == 0 and r["deg"] != 0 for r in g["rungs"]) and len(g["rungs"]) > 10,
              "a rung every 5 deg, none on the horizon line", len(g["rungs"]))
    res.check(abs(g["horizon"] - g["centre"][1]) <= 1, "level: the horizon is mid plate")

    g = fly(d, 3, AHRSPitch=5.0, AHRSRoll=30.0)
    k, (hx, hy) = g["k"], g["centre"]
    a = math.radians(-30.0)
    worst, seen = 0.0, 0
    for r in g["rungs"]:
        if r["deg"] not in (-10, 10, 20):
            continue
        seen += 1
        x, y = 0.0, -r["deg"] * k
        want = (hx + x * math.cos(a) - y * math.sin(a), hy + x * math.sin(a) + y * math.cos(a))
        worst = max(worst, abs(r["centre"][0] - want[0]), abs(r["centre"][1] - want[1]))
    res.check(seen == 3 and worst <= PX, "banked 30 deg: the rungs turn with the horizon about its centre",
              "worst %.1f px" % worst)
    angles = {round(r["angle"]) for r in g["rungs"]}
    res.check(bool(g["rungs"]) and angles == {-30}, "and the ladder is tilted with it", angles)


# Covers: RB-HLR-ATT-550
def check_range(d, res):
    """The range of indication of SAE AS396B 4.3.1 (TSO-C4c, ETSO-C4c), pitch and bank one at a
    time. The two together: check_banked()."""
    symbol = fly(d, 19)["centre"]
    for i, (pitch, roll) in enumerate(((25, 0), (-25, 0), (0, 100), (0, -100))):
        g = fly(d, 20 + i, AHRSPitch=float(pitch), AHRSRoll=float(roll))
        rung = next((r for r in g["rungs"] if r["deg"] == pitch), None)
        turned = {round(r["angle"]) for r in g["rungs"]} == {-roll}
        there = not pitch or math.dist(rung["centre"], symbol) <= PX  # the rung of the pitch is on the symbol
        res.check(turned and there, "pitch %d, bank %d: the ladder shows it" % (pitch, roll), (rung, symbol))


HORIZON = """(function () {
    // Two points of the horizon line on the screen: the terrain's top edge, or the ladder's 0 deg
    function at(e, x, y) {
        var m = new DOMMatrix(getComputedStyle(e).transform);
        var w = e.offsetWidth, h = e.offsetHeight;
        var host = e.offsetParent.getBoundingClientRect();
        var q = m.transformPoint(new DOMPoint(x - w / 2, y - h / 2));
        return [host.left + e.offsetLeft + w / 2 + q.x, host.top + e.offsetTop + h / 2 + q.y];
    }
    var out = {};
    [['horizon', '.attitude-rollpitch'], ['ladder', '.attitude-ladder'], ['marker', '.attitude-fpm-frame']]
        .forEach(function (n) {
            var e = document.querySelector('[ui-view] ' + n[1]);
            if (!e) return;
            var w = e.offsetWidth, h = e.offsetHeight;
            out[n[0]] = [at(e, 0, h / 2), at(e, w, h / 2), at(e, w / 2, 0)];
            out.k = h / 100;
        });
    return out;
})()"""


OVER_CORNERS = ("document.querySelectorAll('body *').forEach(e => {"
                "if (!e.closest('.attitude-rollpitch') && !e.querySelector('.attitude-rollpitch'))"
                " e.style.visibility = '%s'})")


def shown_pitch(line, symbol, k):
    """Degrees from the horizon to the symbol, at right angles; positive on the sky's side."""
    (ax, ay), (bx, by), up = line
    nx, ny = -(by - ay), bx - ax
    size = math.hypot(nx, ny)
    if (up[0] - ax) * nx + (up[1] - ay) * ny < 0:
        nx, ny = -nx, -ny
    return ((symbol[0] - ax) * nx + (symbol[1] - ay) * ny) / size / k


# Covers: RB-HLR-ATT-550, RB-HLR-ATT-500
def check_banked(d, res):
    symbol = fly(d, 39)["centre"]
    cases = [(p, b) for p in (10, -10) for b in (0, 30, -45, 60, 90, 150)] + [(25, 60), (-25, -60)]
    for i, (pitch, bank) in enumerate(cases):
        # 100 kt, so that the flight path marker is drawn and its frame is judged too
        fly(d, 40 + i, AHRSPitch=float(pitch), AHRSRoll=float(bank), GPSGroundSpeed=100.0)
        g = d.page.eval(HORIZON)
        read = {n: round(shown_pitch(g[n], symbol, g["k"]), 1) for n in ("horizon", "ladder", "marker") if n in g}
        res.check(len(read) == 3 and all(abs(v - pitch) <= 0.3 for v in read.values()),
                  "pitch %d in a bank of %d: horizon, ladder and marker show %d" % (pitch, bank, pitch), read)
    # The same on the pixels, with nothing of the page's own geometry: straight up the plate at 45 deg
    # of bank and 10 deg of pitch the horizon is 10 / cos(45) deg of the scale under the symbol
    fly(d, 60, AHRSPitch=10.0, AHRSRoll=45.0)
    hide = ("document.querySelectorAll('[ui-view] .attitude-ladder-window, [ui-view] .attitude-center')"
            ".forEach(e => e.style.visibility = '%s')")
    d.page.eval(hide % "hidden")
    d.page.pump(0.3)
    path = d.shot("ladder_banked")
    d.page.eval(hide % "")
    k = g["k"]
    runs = white_rows(path, int(symbol[0]), int(symbol[1] + 3 * k), int(symbol[1] + 25 * k))
    want = symbol[1] + 10 / math.cos(math.radians(45)) * k
    res.check(any(abs(r - want) <= PX for r in runs), "screenshot: pitch 10, bank 45, the horizon line is where it belongs",
              "want y %.1f, white rows at %s" % (want, runs))


# Covers: RB-HLR-ATT-550
def check_corners(d, res, shape):
    """Sky or ground to every corner, on wide and on tall panels: none left black."""
    for i, (pitch, bank) in enumerate(((0, 0), (10, 45), (25, 60), (-25, -60), (-10, 120), (0, 90), (60, 45))):
        fly(d, 200 + i, AHRSPitch=float(pitch), AHRSRoll=float(bank))
        d.page.eval(OVER_CORNERS % "hidden")
        d.page.pump(0.3)
        path = d.shot("ladder_corners")
        d.page.eval(OVER_CORNERS % "")
        w, h, rgb = _png_rgb(path)
        dark = [(x, y) for x in (2, w // 2, w - 3) for y in (2, h // 2, h - 3) if sum(rgb[(y * w + x) * 3:][:3]) < 60]
        res.check(not dark, "%s, pitch %d, bank %d: sky or ground out to the corners" % (shape, pitch, bank), dark)


# Covers: RB-HLR-ATT-550
def check_clip(d, res):
    g = fly(d, 4, AHRSPitch=0.0)
    clip = d.page.eval("(e => e ? getComputedStyle(e).clipPath : '')"
                       "(document.querySelector('[ui-view] .attitude-ladder-clip'))")
    res.check(clip.startswith("circle("), "the ladder is clipped to a circle round the symbol", clip)
    # The roll scale's zero index, the roll pointer and the slip/skid bar are
    # white too and sit on this column at about 40 deg: hide them for the shot,
    # only the ladder is judged
    hide = ("document.querySelectorAll('[ui-view] .attitude-roll, [ui-view] .attitude-center, "
            "[ui-view] .attitude-slipskid')"
            ".forEach(e => e.style.visibility = '%s')")
    d.page.eval(hide % "hidden")
    d.page.pump(0.3)
    path = d.shot("ladder_clip")
    d.page.eval(hide % "")
    cx, cy, k = int(g["centre"][0]), g["top"] + g["height"] / 2.0, g["k"]
    # The 40 deg rung exists but is outside the window: no white where it would be
    runs = white_rows(path, cx - 12, int(cy - 42 * k), int(cy - 38 * k))
    res.check(not runs, "a rung 40 deg away is outside the window, not drawn", runs)


def main():
    res = Result()
    with Display() as d:
        d.show("attitude", "#attitude-rollpitch")
        check_scale(d, res)
        check_labels_and_roll(d, res)
        check_range(d, res)
        check_banked(d, res)
        check_corners(d, res, "1024x625")
        check_clip(d, res)

        for w, h in ((480, 480), (1024, 600)):
            d.page.send("Emulation.setDeviceMetricsOverride", width=w, height=h,
                        deviceScaleFactor=1, mobile=False)
            d.page.goto(d.srv.url + "/RB-01/index.html#/attitude")
            d.page.wait("!!document.querySelector('#attitude-rollpitch')", timeout=25, label="plate")
            g = fly(d, 100 + w, AHRSPitch=8.0, AHRSRoll=-20.0, GPSGroundSpeed=100.0,
                    GPSVerticalSpeed=3.0)
            res.check(len(g["rungs"]) > 10, "%dx%d: the ladder is drawn" % (w, h))
            d.shot("ladder_attitude_%dx%d" % (w, h))

        for w, h in ((600, 1024), (400, 880)):
            d.page.send("Emulation.setDeviceMetricsOverride", width=w, height=h,
                        deviceScaleFactor=1, mobile=False)
            d.page.goto(d.srv.url + "/RB-01/index.html#/attitude")
            d.page.wait("!!document.querySelector('#attitude-rollpitch')", timeout=25, label="plate")
            check_corners(d, res, "%dx%d" % (w, h))
        d.page.send("Emulation.clearDeviceMetricsOverride")

        d.show("sixpack", None)
        d.page.pump(1.0)
        res.check(d.page.eval("document.querySelectorAll('.attitude-ladder-rung').length") > 0,
                  "the six-pack ball keeps its ladder")
        errs = d.js_errors()
        res.check(not errs, "no JS errors across the ladder run", errs[:1])

    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
