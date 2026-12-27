"""The vertical speed strip on the attitude plate.

A magenta bar growing from a zero line at mid strip, up for a climb and down for
a sink, full scale at the same +/-2000 fpm as the variometer gauge, with the
digits riding the tip of the bar and blanked near zero the way a PFD blanks them.
The needle of the round gauge stops at full scale like the bar.

Measured on the rendered rectangles rather than on the bound style, so the test
covers the CSS as well as the arithmetic: the bar has to end up on the right side
of the zero line, the right length, and inside the strip.

And the source of the rate, BARO or GPS, on the strip and on the round gauge: the label
belongs to the value drawn, there is none without a value, and a barometer that gives no
rate ($PGRMZ) is not a source.
"""


import json
import sys

from plates import Display, Result

PX = 4  # rounding and border slack, in pixels

VSI_JS = """(function () {
    var s = document.querySelector('.attitude-vsi');
    if (!s) return {shown: false};
    var sr = s.getBoundingClientRect();
    var b = s.querySelector('.attitude-vsi-bar').getBoundingClientRect();
    var z = s.querySelector('.attitude-vsi-zero').getBoundingClientRect();
    var v = s.querySelector('.attitude-vsi-value');
    var vr = v ? v.getBoundingClientRect() : null;
    return {
        shown: true,
        zero: Math.round(z.top),
        half: Math.round(sr.height / 2),
        top: Math.round(sr.top),
        barTop: Math.round(b.top),
        barBottom: Math.round(b.bottom),
        barHeight: Math.round(b.height),
        inside: b.left >= sr.left - 1 && b.right <= sr.right + 1,
        digits: v ? v.innerText.trim() : "",
        digitsMid: vr ? Math.round(vr.top + vr.height / 2) : null
    };
})()"""

LEVEL = {"GPSAltitudeMSL": 3500.0, "BaroPressureAltitude": 3500.0,
         "GPSFixQuality": 2, "AHRSPitch": 2.0, "AHRSRoll": 0.0,
         "BaroSourceType": 1, "GPSVerticalSpeed": 0.0}


def at_vs(d, seq, vs, **extra):
    """Fly at a vertical speed and read the strip once the bar has eased into place."""
    frame = dict(LEVEL, TestSeq=seq, BaroVerticalSpeed=vs)
    frame.update(extra)
    d.fly(frames=4, interval=0.25, **frame)
    d.page.wait("window.situation.TestSeq === %d" % seq, timeout=10,
                label="vs %.0f published" % vs)
    d.page.pump(1.0)  # the bar transitions over 0.4s
    return d.page.eval(VSI_JS)


# Covers: RB-HLR-ALT-200
def check_gps_rate(d, res):
    """No baro fitted: the GPS rate is the only one there is, and it arrives in feet
    per second."""
    s = at_vs(d, 8, 0.0, BaroSourceType=0, GPSVerticalSpeed=10.0)
    res.check(s["digits"] == "+600",
              "without a baro the GPS rate drives the strip", s["digits"])
    res.check(abs(s["barBottom"] - s["zero"]) <= PX and s["barTop"] < s["zero"],
              "and it draws the same way up", s)
    s = at_vs(d, 20, 750.0, BaroSourceType=1, GPSVerticalSpeed=10.0)
    res.check(s["digits"] == "+750", "with a baro the baro rate drives it, not the GPS", s["digits"])


SOURCE_JS = """(function () {
    var strip = document.querySelector('[ui-view] .attitude-vsi');
    var root = strip || document.querySelector('[ui-view] .variometer');
    var l = root.querySelector(strip ? '.attitude-vsi-source' : '.variometer-source');
    var v = root.querySelector('.attitude-vsi-value');
    var n = root.querySelector('.variometer-fi_needle');
    return {label: l ? l.textContent.trim() : null, digits: v ? v.textContent.trim() : "",
            needle: n ? parseFloat(n.style.transform.replace('rotate(', '')) : null,
            failed: !!root.querySelector('.attitude-fail')};
})()"""

STOPPED = "0001-01-01T05:00:00.000Z"
# The barometer climbs at 750 ft/min and the GPS at 10 ft/s = 600: the value tells the source
CASES = [
    ("the unit's sensor", dict(BaroSourceType=1), "BARO"),
    ("an OGN tracker", dict(BaroSourceType=2), "BARO"),
    ("the EFIS over the network", dict(BaroSourceType=5), "BARO"),
    ("an RB-02", dict(BaroSourceType=6), "BARO"),
    ("a $PGRMZ barometer, which has no rate", dict(BaroSourceType=3), "GPS"),
    ("the ADS-B estimate", dict(BaroSourceType=4), "GPS"),
    ("no barometer", dict(BaroSourceType=0), "GPS"),
    ("$PGRMZ and no fix", dict(BaroSourceType=3, GPSFixQuality=0), None),
    ("no barometer and no fix", dict(BaroSourceType=0, GPSFixQuality=0), None),
]
DIGITS = {"BARO": "+750", "GPS": "+600", None: "---"}
DEGREES = {"BARO": 67.5, "GPS": 54.0}


def frame(d, seq, frames=3, **over):
    now = dict(LEVEL, BaroVerticalSpeed=750.0, GPSVerticalSpeed=10.0, BaroLastMeasurementTime=None, TestSeq=seq)
    now.update(over)
    d.fly(frames=frames, interval=0.25, **now)
    d.page.wait("window.situation.TestSeq === %d" % seq, timeout=10, label="frame %d" % seq)
    d.page.pump(0.3)
    return d.page.eval(SOURCE_JS)


# Covers: RB-HLR-ALT-200, RB-HLR-ALT-280
def check_source_label(d, res, plate, ready):
    d.show(plate, ready)
    seq = 100
    for what, over, source in CASES:
        seq += 1
        s = frame(d, seq, **over)
        value = s["digits"] == DIGITS[source] if plate == "attitude" else (
            s["failed"] if source is None else not s["failed"] and abs(s["needle"] - DEGREES[source]) < 0.1)
        res.check(s["label"] == source and value,
                  "%s, %s: %s" % (plate, what, source or "failed, with no label"), s)
    # The barometer stops in flight, and comes back
    s = frame(d, 120, frames=8, BaroSourceType=1, BaroLastMeasurementTime=STOPPED)
    res.check(s["label"] == "GPS", "%s, the barometer stops: the label turns to GPS" % plate, s)
    s = frame(d, 121, BaroSourceType=1)
    res.check(s["label"] == "BARO", "%s, it runs again: BARO" % plate, s)


# Past full scale the round gauge's needle must not go on into the other half of the dial,
# where +3000 fpm would read as -1000 (#269)
# Covers: RB-HLR-ALT-290
def check_needle_stops(d, res):
    d.show("variometer", "[ui-view] .variometer")
    for i, (fpm, want) in enumerate(((0, 0), (1000, 90), (-1000, -90), (2000, 180), (-2000, -180),
                                     (2500, 180), (3000, 180), (-3000, -180), (6000, 180))):
        s = frame(d, 140 + i, BaroSourceType=1, BaroVerticalSpeed=float(fpm))
        res.check(abs(s["needle"] - want) < 0.1 and s["label"] == "BARO" and not s["failed"],
                  "the gauge at %+d fpm: the needle at %+d degrees" % (fpm, want), s)
    # The GPS rate, 50 ft/s = 3000 fpm, takes the same stop
    s = frame(d, 150, BaroSourceType=0, GPSVerticalSpeed=50.0)
    res.check(abs(s["needle"] - 180) < 0.1 and s["label"] == "GPS", "and with the GPS rate", s)


# In level flight the strip has no digits: the label must still say where the zero comes from
# Covers: RB-HLR-ALT-280
def check_label_when_level(d, res):
    d.show("attitude", ".attitude-vsi")
    s = frame(d, 130, BaroSourceType=0, GPSVerticalSpeed=0.0)
    res.check(s["digits"] == "" and s["label"] == "GPS", "level flight keeps the label", s)


# Where the label is: [on the screen, inside the inscribed circle, what it overlaps, text px]
PLACE_JS = """(function (label, others) {
    var r = document.querySelector('[ui-view] ' + label).getBoundingClientRect();
    var w = innerWidth, h = innerHeight, R = Math.min(w, h) / 2;
    var far = Math.max.apply(null, [[r.left, r.top], [r.right, r.top], [r.left, r.bottom], [r.right, r.bottom]]
        .map(function (p) { return Math.hypot(p[0] - w / 2, p[1] - h / 2); }));
    var hit = [];
    others.forEach(function (sel) {
        document.querySelectorAll('[ui-view] ' + sel).forEach(function (e) {
            var o = e.getBoundingClientRect();
            if (o.width && o.left < r.right && o.right > r.left && o.top < r.bottom && o.bottom > r.top) hit.push(sel);
        });
    });
    return {screen: r.width > 0 && r.left >= 0 && r.top >= 0 && r.right <= w && r.bottom <= h,
            circle: far <= R, hit: hit, height: Math.round(r.height)};
})(%s, %s)"""
NEIGHBOURS = [".attitude-vsi-tick", ".attitude-vsi-bar", ".attitude-vsi-value", ".attitude-altimeter",
              ".attitude-qnh", ".attitude-heading", ".attitude-heading-source", ".attitude-wind",
              ".attitude-selalt", ".attitude-trend", ".attitude-turnrate-tick", ".attitude-symbol"]


# Covers: RB-HLR-ALT-280
def check_label_place(d, res):
    for w, h in ((480, 480), (800, 480), (1024, 600), (1280, 800), (1920, 1080)):
        d.page.send("Emulation.setDeviceMetricsOverride", width=w, height=h, deviceScaleFactor=1, mobile=False)
        d.page.goto(d.srv.url + "/RB-01/index.html")
        d.page.wait("typeof angular !== 'undefined'", timeout=25, label="angular")
        for plate, ready, label, others in (
                ("attitude", ".attitude-vsi", ".attitude-vsi-source", NEIGHBOURS),
                ("variometer", "[ui-view] .variometer", ".variometer-source", [])):
            d.show(plate, ready)
            # Full scale down: the digits are at the label's end of the strip
            frame(d, 200, BaroSourceType=1, BaroVerticalSpeed=-2500.0)
            d.page.pump(0.6)
            p = d.page.eval(PLACE_JS % (json.dumps(label), json.dumps(others)))
            res.check(p["screen"] and not p["hit"] and p["height"] >= 12 and (p["circle"] or w != h),
                      "%s at %dx%d: the label covers nothing%s" % (
                          plate, w, h, ", inside the round panel" if w == h else ""), p)
            d.shot("vsi_source_%s_%d" % (plate, w))


def main():
    res = Result()
    with Display() as d:
        d.show("attitude", "#attitude-rollpitch")

        # 750 fpm up: the bar stands on the zero line and reaches 3/8 of the way
        # to the top of the strip, with the digits at its tip
        s = at_vs(d, 1, 750.0)
        res.check(s["shown"] and s["inside"], "the strip is on the attitude plate", s)
        res.check(abs(s["barBottom"] - s["zero"]) <= PX and s["barTop"] < s["zero"],
                  "a climb draws the bar above the zero line", s)
        res.check(abs(s["barHeight"] - 0.375 * s["half"]) <= PX,
                  "750 of 2000 fpm is 3/8 of half the strip",
                  "%d px of %d" % (s["barHeight"], s["half"]))
        res.check(s["digits"] == "+750", "the digits read the climb", s["digits"])
        res.check(abs(s["digitsMid"] - s["barTop"]) <= PX + 2,
                  "the digits ride the tip of the bar",
                  "%s vs %s" % (s["digitsMid"], s["barTop"]))

        # 1500 fpm down: the other way, same arithmetic
        s = at_vs(d, 2, -1500.0)
        res.check(abs(s["barTop"] - s["zero"]) <= PX and s["barBottom"] > s["zero"],
                  "a sink draws the bar below the zero line", s)
        res.check(abs(s["barHeight"] - 0.75 * s["half"]) <= PX,
                  "1500 of 2000 fpm is 3/4 of half the strip",
                  "%d px of %d" % (s["barHeight"], s["half"]))
        res.check(s["digits"] == "-1500", "the digits read the sink", s["digits"])
        res.check(abs(s["digitsMid"] - s["barBottom"]) <= PX + 2,
                  "the digits ride the tip of the bar")

        # Level: a bare scale, no number twitching around zero
        s = at_vs(d, 3, 20.0)
        res.check(s["digits"] == "" and s["barHeight"] <= PX,
                  "level flight leaves the scale bare", s)
        res.check(at_vs(d, 4, -90.0)["digits"] == "",
                  "and so does anything under 100 fpm")

        # Past full scale the bar pegs, but the digits still tell the truth
        s = at_vs(d, 5, 3200.0)
        res.check(abs(s["barHeight"] - s["half"]) <= PX
                  and abs(s["barTop"] - s["top"]) <= PX,
                  "the bar pegs at full scale", s)
        res.check(s["digits"] == "+3200", "the digits keep reading past full scale",
                  s["digits"])

        # Digits are rounded, so the last 50 fpm of baro noise cannot flicker them
        res.check(at_vs(d, 6, 735.0)["digits"] == "+750", "735 fpm reads +750")
        res.check(at_vs(d, 7, 724.0)["digits"] == "+700", "724 fpm reads +700")

        check_gps_rate(d, res)

        # Same gate as the other tapes: the six-pack ball is too small for it
        d.show("sixpack", None)
        d.fly(frames=3, interval=0.25, TestSeq=9, BaroVerticalSpeed=750.0, **LEVEL)
        d.page.wait("window.situation.TestSeq === 9", timeout=10, label="sixpack frame")
        res.check(d.page.eval("document.querySelectorAll('.attitude-vsi').length") == 0,
                  "the strip stays off the six-pack ball, like the other tapes")

        check_source_label(d, res, "attitude", ".attitude-vsi")
        check_source_label(d, res, "variometer", "[ui-view] .variometer")
        check_needle_stops(d, res)
        check_label_when_level(d, res)
        check_label_place(d, res)

        errs = d.js_errors()
        res.check(not errs, "no JS errors across the variometer run", errs[:1])

    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
