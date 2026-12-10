"""Speed and altitude trend vectors on the attitude plate.

A magenta bar on each tape from the pointer line to the value six seconds ahead
at the present rate (trendVector, updateSpeedTrend, updateAltitudeTrend in
plates/js/SixPackInstruments.js):

    speed      the rate of the displayed speed, smoothed (createRateFilter), on
               the inner edge of the speed tape; blank under 2 units in 6 s
    altitude   the vertical speed over 6 s, the same barometric rate as the VSI
               strip, on the altitude tape; blank under 100 fpm like the VSI digits
    tape       the tip points at the predicted value on the tape itself
    pegged     past 30cqmin the bar stops with an arrowhead
    gates      no altitude vector while the barometer is not current; no speed
               vector on a ground speed without a fix
    six-pack   never on the six-pack ball

Measured on the rendered rectangles against the tapes' own labels.
"""

import sys

from plates import Display, Result

PX = 4  # rounding, border and transition slack, in pixels

LEVEL = {"GPSFixQuality": 2, "GPSLatitude": 44.88, "GPSLongitude": 10.0,
         "GPSAltitudeMSL": 3500.0, "BaroPressureAltitude": 3500.0, "BaroSourceType": 1,
         "AHRSPitch": 0.0, "AHRSRoll": 0.0, "GPSTrueCourse": 100.0, "GPSGroundSpeed": 100.0,
         "GPSVerticalSpeed": 0.0, "BaroVerticalSpeed": 0.0, "IndicatedAirSpeed": 100.0}

PROBE = """(function () {
    function bar(sel) {
        var b = document.querySelector('[ui-view] ' + sel);
        if (!b) return null;
        var r = b.getBoundingClientRect();
        return {top: r.top, bottom: r.bottom, left: r.left, right: r.right,
                pegged: b.classList.contains('attitude-trend-pegged'),
                down: b.classList.contains('attitude-trend-down')};
    }
    // The pointer line is mid plate: the horizon's box at pitch 0 (LEVEL)
    var plate = document.querySelector('[ui-view] .attitude-rollpitch').getBoundingClientRect();
    // A tape slider is 6cqmin tall
    var cqmin = document.querySelector('[ui-view] .attitude-left-bar-slider').offsetHeight / 6;
    var s = angular.element(document.querySelector('[ui-view] .attitude-speed')).scope();
    return {speed: bar('.attitude-speed-trend'), altitude: bar('.attitude-altitude-trend'),
            pointer: plate.top + plate.height / 2, cqmin: cqmin, height: plate.height,
            speedChange: s.SpeedTrend.valid ? parseFloat(s.SpeedTrend.height) / 0.6 : 0,
            altitudeTape: (function () {
                var out = {};
                document.querySelectorAll('[ui-view] .attitude-left-bar-slider').forEach(function (e) {
                    var d = e.querySelectorAll('div');
                    if (d.length == 2 && /^\\d+$/.test(d[0].innerText) && /^\\d\\d$/.test(d[1].innerText)) {
                        var r = e.getBoundingClientRect();
                        out[d[0].innerText + d[1].innerText] = r.top + r.height / 2;
                    }
                });
                return out;
            })()};
})()"""

# The altitude tape eases over 1 s, the bars over 0.3-0.4 s
SETTLE = 1.6


def fly(d, seq, frames=10, **extra):
    frame = dict(LEVEL, TestSeq=seq)
    frame.update(extra)
    d.fly(frames=frames, interval=0.3, **frame)
    d.page.wait("window.situation.TestSeq === %d" % seq, timeout=10, label="frame %d" % seq)
    d.page.pump(SETTLE)
    return d.page.eval(PROBE)


def ramp(d, seq, kt_per_s, seconds=8.0):
    """Accelerate (or slow down) on the airspeed for a while; probe at the end."""
    step = kt_per_s * 0.3
    n = int(seconds / 0.3)
    start = LEVEL["IndicatedAirSpeed"]
    d.fly(frames=n, interval=0.3, **dict(LEVEL, TestSeq=seq, IndicatedAirSpeed=(start, step)))
    d.page.wait("window.situation.TestSeq === %d" % seq, timeout=10, label="ramp %d" % seq)
    d.page.pump(0.6)  # no frame comes meanwhile, so the bar finishes its transition
    return d.page.eval(PROBE)


# Covers: RB-HLR-SPD-240
def check_speed(d, res):
    unit = d.page.eval("pilotDisplayedSpeedFromKT(1)")
    s = fly(d, 1)
    res.check(s["speed"] is None, "a steady airspeed leaves the speed tape bare", s["speed"])

    # 2 kt/s for 8 s: 12 kt in 6 s, in the pilot's unit
    want = 2.0 * 6 * unit
    s = ramp(d, 2, 2.0)
    res.check(s["speed"] is not None and not s["speed"]["down"],
              "accelerating: a bar on the speed tape", s["speed"])
    if s["speed"]:
        res.check(abs(s["speed"]["bottom"] - s["pointer"]) <= PX,
                  "it stands on the pointer line", "%.1f vs %.1f" % (s["speed"]["bottom"], s["pointer"]))
        res.check(abs(s["speedChange"] - want) <= 0.25 * want,
                  "it reaches the speed six seconds ahead (damped, within 25 %)",
                  "%.1f vs %.1f units" % (s["speedChange"], want))
        length = s["pointer"] - s["speed"]["top"]
        res.check(abs(length - 0.6 * s["speedChange"] * s["cqmin"]) <= PX,
                  "on the tape's scale, 0.6cqmin a unit",
                  "%.1f px for %.1f units" % (length, s["speedChange"]))

    s = ramp(d, 3, -2.0)
    res.check(s["speed"] is not None and s["speed"]["down"]
              and abs(s["speed"]["top"] - s["pointer"]) <= PX,
              "slowing down: the bar hangs under the pointer line", s["speed"])

    # 6 kt/s is 36 kt in 6 s, past the 30cqmin of the vector at any unit
    s = ramp(d, 4, 6.0, seconds=6.0)
    res.check(s["speed"] is not None and s["speed"]["pegged"],
              "past full scale the bar pegs with an arrowhead", s["speed"])
    if s["speed"]:
        res.check(abs((s["pointer"] - s["speed"]["top"]) - 30 * s["cqmin"]) <= PX,
                  "and stops at 30cqmin", s["pointer"] - s["speed"]["top"])


# Covers: RB-HLR-SPD-250
def check_speed_gate(d, res):
    s = ramp(d, 5, 2.0)
    res.check(s["speed"] is not None, "a bar while accelerating on the airspeed")
    # No airspeed, no fix: the ground speed is failed and so is its trend
    s = fly(d, 6, frames=6, IndicatedAirSpeed=0.0, GPSFixQuality=0, GPSGroundSpeed=(100.0, 1.0))
    res.check(s["speed"] is None, "a ground speed without a fix has no trend", s["speed"])


# Covers: RB-HLR-ALT-210
def check_altitude(d, res):
    s = fly(d, 10, BaroVerticalSpeed=50.0)
    res.check(s["altitude"] is None, "50 fpm: a bare altitude tape, like the VSI digits", s["altitude"])

    # 600 fpm down for six seconds is 60 ft: 3500 -> 3440, a label on the tape
    s = fly(d, 11, BaroVerticalSpeed=-600.0)
    a = s["altitude"]
    res.check(a is not None and a["down"], "descending: a bar on the altitude tape", a)
    if a:
        res.check(abs(a["top"] - s["pointer"]) <= PX, "hanging from the pointer line",
                  "%.1f vs %.1f" % (a["top"], s["pointer"]))
        tape = s["altitudeTape"]
        res.check("3440" in tape and abs(a["bottom"] - tape["3440"]) <= PX,
                  "its tip points at 3440 ft on the tape", "%.1f vs %s" % (a["bottom"], tape.get("3440")))
    s = fly(d, 12, BaroVerticalSpeed=400.0)
    a = s["altitude"]
    res.check(a is not None and not a["down"] and abs(a["bottom"] - s["pointer"]) <= PX
              and abs(a["top"] - s["altitudeTape"].get("3540", -1e9)) <= PX,
              "climbing 400 fpm: up from the pointer line to 3540 ft", a)

    s = fly(d, 13, BaroVerticalSpeed=-1500.0)
    a = s["altitude"]
    res.check(a is not None and a["pegged"] and abs((a["bottom"] - a["top"]) - 30 * s["cqmin"]) <= PX,
              "1500 fpm down is past full scale: 30cqmin and an arrowhead", a)


# Covers: RB-HLR-ALT-220
def check_altitude_gate(d, res):
    s = fly(d, 14, BaroVerticalSpeed=-600.0)
    res.check(s["altitude"] is not None, "a bar with the barometer current")
    # A barometer that has stopped: the tape reads --- and its trend goes with it,
    # even though the GPS still gives the VSI strip a rate
    s = fly(d, 15, BaroVerticalSpeed=-600.0, GPSVerticalSpeed=-10.0,
            BaroLastMeasurementTime="2020-01-01T00:00:00Z")
    res.check(s["altitude"] is None, "the barometer not current: no altitude trend", s["altitude"])
    fly(d, 16, frames=4, BaroLastMeasurementTime=None)


def main():
    res = Result()
    with Display() as d:
        d.show("attitude", "#attitude-rollpitch")
        check_speed(d, res)
        check_speed_gate(d, res)
        check_altitude(d, res)
        check_altitude_gate(d, res)

        d.show("sixpack", None)
        d.fly(frames=6, interval=0.3, **dict(LEVEL, TestSeq=20, BaroVerticalSpeed=-600.0))
        d.page.wait("window.situation.TestSeq === 20", timeout=10, label="sixpack frame")
        res.check(d.page.eval("document.querySelectorAll('.attitude-trend').length") == 0,
                  "no trend vectors on the six-pack ball")

        d.show("attitude", "#attitude-rollpitch")
        for w, h in ((480, 480), (1024, 600)):
            d.page.send("Emulation.setDeviceMetricsOverride", width=w, height=h,
                        deviceScaleFactor=1, mobile=False)
            d.page.goto(d.srv.url + "/RB-01/index.html#/attitude")
            d.page.wait("!!document.querySelector('#attitude-rollpitch')", timeout=25, label="plate")
            s = ramp(d, 100 + w, 3.0, seconds=6.0)
            fly(d, 200 + w, frames=1, BaroVerticalSpeed=-700.0, IndicatedAirSpeed=118.0)
            d.shot("trend_attitude_%dx%d" % (w, h))
            if w == h:
                # Round panel: both vectors at their full length stay inside the circle
                half = 30 * s["cqmin"]
                for name, box in (("speed", s["speed"]),):
                    if box:
                        for y in (s["pointer"] - half, s["pointer"] + half):
                            dx = max(abs(box["left"] - w / 2), abs(box["right"] - w / 2))
                            res.check(dx ** 2 + (y - h / 2) ** 2 < (w / 2) ** 2,
                                      "480x480: the %s vector's full length is inside the circle" % name)
                p = fly(d, 300, frames=4, BaroVerticalSpeed=-1500.0)
                a = p["altitude"]
                res.check(a is not None, "480x480: the altitude vector is drawn")
                if a:
                    for y in (a["top"], a["bottom"]):
                        dx = max(abs(a["left"] - w / 2), abs(a["right"] - w / 2))
                        res.check(dx ** 2 + (y - h / 2) ** 2 < (w / 2) ** 2,
                                  "480x480: the pegged altitude vector is inside the circle")

        errs = d.js_errors()
        res.check(not errs, "no JS errors across the trend run", errs[:1])

    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
