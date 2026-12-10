"""Speed and altitude trend vectors on the synthetic view.

The synthetic view has no tapes, only the GPS ground speed and GPS altitude
readouts at the sides (plates/synthview.html). Each carries a magenta bar on its
inner edge from its middle to the value six seconds ahead, at the attitude
plate's tape scale (updateTrendVectors in plates/js/synthview.js, trendVector in
plates/js/SixPackInstruments.js):

    speed      the rate of the ground speed shown, smoothed; 0.6cqmin a unit;
               blank under 2 units in 6 s
    altitude   the VSI's vertical speed over 6 s; 0.3cqmin a foot; blank under
               100 fpm
    pegged     past 30cqmin the bar stops with an arrowhead
    gate       no fix: neither vector (both readouts are GPS)
    round      on the 480 panel both vectors at full length stay in the circle
"""

import sys

from plates import Display, Result

PX = 4  # rounding, border and transition slack, in pixels

LEVEL = {"GPSFixQuality": 2, "GPSLatitude": 44.88, "GPSLongitude": 10.0,
         "GPSAltitudeMSL": 3500.0, "BaroPressureAltitude": 3500.0, "BaroSourceType": 1,
         "AHRSPitch": 0.0, "AHRSRoll": 0.0, "GPSTrueCourse": 100.0, "GPSGroundSpeed": 100.0,
         "GPSVerticalSpeed": 0.0, "BaroVerticalSpeed": 0.0}

SV = "angular.element(document.getElementById('synthviewFrame')).scope()"

PROBE = """(function () {
    function box(e) {
        var r = e.getBoundingClientRect();
        return {top: r.top, bottom: r.bottom, left: r.left, right: r.right};
    }
    function side(cls) {
        var readout = document.querySelector('[ui-view] .' + cls);
        var b = readout.querySelector('.SynthView-trend');
        var out = {readout: box(readout), bar: null};
        out.mid = (out.readout.top + out.readout.bottom) / 2;
        if (b) {
            out.bar = box(b);
            out.bar.pegged = b.classList.contains('attitude-trend-pegged');
            out.bar.down = b.classList.contains('attitude-trend-down');
        }
        return out;
    }
    var left = document.querySelector('[ui-view] .SynthView-side-left');
    var s = %s;
    return {speed: side('SynthView-side-left'), altitude: side('SynthView-side-right'),
            // the readouts are 10cqmin
            cqmin: parseFloat(getComputedStyle(left).fontSize) / 10,
            speedChange: s.SpeedTrend.valid ? parseFloat(s.SpeedTrend.height) / 0.6 : 0};
})()""" % SV

SETTLE = 0.8  # the bars ease over 0.3 s


def fly(d, seq, frames=6, **extra):
    frame = dict(LEVEL, TestSeq=seq)
    frame.update(extra)
    d.fly(frames=frames, interval=0.3, **frame)
    d.page.wait("window.situation.TestSeq === %d" % seq, timeout=10, label="frame %d" % seq)
    d.page.pump(SETTLE)
    return d.page.eval(PROBE)


def ramp(d, seq, kt_per_s, seconds=8.0, **extra):
    """Change the ground speed steadily for a while; probe at the end."""
    n = int(seconds / 0.3)
    frame = dict(LEVEL, TestSeq=seq, GPSGroundSpeed=(LEVEL["GPSGroundSpeed"], kt_per_s * 0.3))
    frame.update(extra)
    d.fly(frames=n, interval=0.3, **frame)
    d.page.wait("window.situation.TestSeq === %d" % seq, timeout=10, label="ramp %d" % seq)
    d.page.pump(0.6)
    return d.page.eval(PROBE)


# Covers: RB-HLR-SPD-260
def check_speed(d, res):
    unit = d.page.eval("pilotDisplayedSpeedFromKT(1)")
    s = fly(d, 1)
    res.check(s["speed"]["bar"] is None and s["altitude"]["bar"] is None,
              "steady: both readouts bare", s)

    want = 2.0 * 6 * unit
    s = ramp(d, 2, 2.0)
    b = s["speed"]["bar"]
    res.check(b is not None and not b["down"], "accelerating: a bar beside the ground speed", b)
    if b:
        res.check(abs(b["bottom"] - s["speed"]["mid"]) <= PX,
                  "it stands on the readout's middle", "%.1f vs %.1f" % (b["bottom"], s["speed"]["mid"]))
        res.check(b["left"] >= s["speed"]["readout"]["right"] - 1,
                  "inboard of the digits", "%.1f vs %.1f" % (b["left"], s["speed"]["readout"]["right"]))
        res.check(abs(s["speedChange"] - want) <= 0.25 * want,
                  "it is the speed change over six seconds (damped, within 25 %)",
                  "%.1f vs %.1f units" % (s["speedChange"], want))
        res.check(abs((b["bottom"] - b["top"]) - 0.6 * s["speedChange"] * s["cqmin"]) <= PX,
                  "at the attitude tape's scale, 0.6cqmin a unit",
                  "%.1f px for %.1f units" % (b["bottom"] - b["top"], s["speedChange"]))

    s = ramp(d, 3, -2.0)
    b = s["speed"]["bar"]
    res.check(b is not None and b["down"] and abs(b["top"] - s["speed"]["mid"]) <= PX,
              "slowing down: the bar hangs under the middle", b)

    s = ramp(d, 4, 6.0, seconds=6.0)
    b = s["speed"]["bar"]
    res.check(b is not None and b["pegged"] and abs((b["bottom"] - b["top"]) - 30 * s["cqmin"]) <= PX,
              "past full scale: 30cqmin and an arrowhead", b)


# Covers: RB-HLR-ALT-230
def check_altitude(d, res):
    s = fly(d, 10, BaroVerticalSpeed=50.0)
    res.check(s["altitude"]["bar"] is None, "50 fpm: the altitude readout bare", s["altitude"]["bar"])

    s = fly(d, 11, BaroVerticalSpeed=-600.0)
    b = s["altitude"]["bar"]
    res.check(b is not None and b["down"], "descending: a bar beside the altitude", b)
    if b:
        res.check(abs(b["top"] - s["altitude"]["mid"]) <= PX, "hanging from the readout's middle",
                  "%.1f vs %.1f" % (b["top"], s["altitude"]["mid"]))
        res.check(b["right"] <= s["altitude"]["readout"]["left"] + 1, "inboard of the digits",
                  "%.1f vs %.1f" % (b["right"], s["altitude"]["readout"]["left"]))
        # 600 fpm for 6 s is 60 ft, at 0.3cqmin a foot
        res.check(abs((b["bottom"] - b["top"]) - 18 * s["cqmin"]) <= PX,
                  "60 ft in six seconds is 18cqmin, as on the attitude tape", b["bottom"] - b["top"])

    s = fly(d, 12, BaroVerticalSpeed=400.0)
    b = s["altitude"]["bar"]
    res.check(b is not None and not b["down"] and abs(b["bottom"] - s["altitude"]["mid"]) <= PX,
              "climbing: up from the middle", b)

    s = fly(d, 13, BaroVerticalSpeed=-1500.0)
    b = s["altitude"]["bar"]
    res.check(b is not None and b["pegged"] and abs((b["bottom"] - b["top"]) - 30 * s["cqmin"]) <= PX,
              "1500 fpm down: 30cqmin and an arrowhead", b)

    # The barometer not current: the VSI falls back to the GPS rate, and so does the vector
    s = fly(d, 14, BaroVerticalSpeed=0.0, GPSVerticalSpeed=-10.0,
            BaroLastMeasurementTime="2020-01-01T00:00:00Z")
    b = s["altitude"]["bar"]
    res.check(b is not None and b["down"], "no barometer: the GPS vertical speed drives it", b)
    fly(d, 15, frames=4, BaroLastMeasurementTime=None)


# Covers: RB-HLR-SPD-260, RB-HLR-ALT-230
def check_gate(d, res):
    s = ramp(d, 20, 2.0, BaroVerticalSpeed=-600.0)
    res.check(s["speed"]["bar"] is not None and s["altitude"]["bar"] is not None,
              "both vectors with a fix")
    s = fly(d, 21, GPSFixQuality=0, BaroVerticalSpeed=-600.0, GPSGroundSpeed=(100.0, 1.0))
    res.check(s["speed"]["bar"] is None and s["altitude"]["bar"] is None,
              "no fix: neither vector", s)


def main():
    res = Result()
    with Display(situation=LEVEL) as d:
        d.page.ws.sock.settimeout(120)
        d.page.wait("typeof THREE !== 'undefined'", timeout=25, label="three.js")
        d.show("synthview", "#synthviewFrame", timeout=25)
        check_speed(d, res)
        check_altitude(d, res)
        check_gate(d, res)

        for w, h in ((480, 480), (1024, 600)):
            d.page.send("Emulation.setDeviceMetricsOverride", width=w, height=h,
                        deviceScaleFactor=1, mobile=False)
            d.page.goto(d.srv.url + "/RB-01/index.html#/synthview")
            d.page.wait("!!document.querySelector('#synthviewFrame')", timeout=25, label="synthview")
            s = ramp(d, 100 + w, 6.0, seconds=6.0, BaroVerticalSpeed=-1500.0)
            d.shot("trend_synthview_%dx%d" % (w, h))
            if w == h:
                for name in ("speed", "altitude"):
                    b = s[name]["bar"]
                    res.check(b is not None, "480x480: the %s vector is drawn" % name)
                    if b:
                        inside = all((x - w / 2) ** 2 + (y - h / 2) ** 2 < (w / 2) ** 2
                                     for x in (b["left"], b["right"]) for y in (b["top"], b["bottom"]))
                        res.check(inside, "480x480: the pegged %s vector is inside the circle" % name, b)

        errs = d.js_errors()
        res.check(not errs, "no JS errors across the run", errs[:1])

    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
