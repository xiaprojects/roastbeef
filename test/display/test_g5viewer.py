"""The vertical speed of the G5 Viewer addon (#/addons/G5Viewer).

The page has to follow the variometer: the barometric rate while the barometer is current
and gives one, else the GPS rate, else no value. It used to read BaroVerticalSpeed whatever
its age, so a barometer that had stopped froze it, and to show 0 without any source.

The addon draws on a canvas, so the suite records the text it draws. It is not in the
fixture's /addons: the suite adds it.
"""

import sys

import keypadtest as kt
from plates import Display, Result

ADDON = {"controller": "G5ViewerCtrl", "hash": "/addons/G5Viewer", "html": "addons/G5Viewer.html",
         "js": "addons/js/G5Viewer.js", "name": "G5Viewer"}
STOPPED = "0001-01-01T05:00:00.000Z"
# The barometer climbs at 750 ft/min and the GPS at 11 ft/s = 660: the value tells the
# source, and neither is a number of the altitude tape
FRAME = dict(GPSAltitudeMSL=1000.0, BaroPressureAltitude=1000.0, BaroVerticalSpeed=750.0, GPSVerticalSpeed=11.0,
             GPSFixQuality=1, BaroSourceType=1, GPSGroundSpeed=90.0, GPSTrueCourse=123.0,
             BaroLastMeasurementTime=None)

# Each draw starts with a fillRect of the whole page, which empties the list
RECORD = """(() => {
    const p = CanvasRenderingContext2D.prototype, text = p.fillText, rect = p.fillRect;
    window.drawnText = [];
    p.fillRect = function (x, y, w, h) { if (x === 0 && y === 0 && w > 400 && h > 300) window.drawnText = [];
                                         return rect.apply(this, arguments); };
    p.fillText = function (s) { window.drawnText.push((this.fillStyle == "#ff2020" ? "red " : "") + s);
                               return text.apply(this, arguments); };
})()"""


def drawn(d, frames=3, **over):
    d.fly(frames=frames, interval=0.25, **dict(FRAME, **over))
    d.page.pump(0.4)
    return d.page.eval("window.drawnText")


# Covers: RB-HLR-ALT-200
def check_pfd(d, res):
    t = drawn(d)
    res.check("750" in t, "attitude page, the barometer runs: its rate", t[-12:])
    t = drawn(d, frames=8, BaroLastMeasurementTime=STOPPED)
    res.check("660" in t and "750" not in t, "it stops: the GPS rate, not the last barometric one", t[-12:])
    t = drawn(d, BaroSourceType=3)
    res.check("660" in t and "750" not in t, "a $PGRMZ barometer gives no rate: the GPS one", t[-12:])
    t = drawn(d, BaroSourceType=0, GPSFixQuality=0)
    res.check("red ---" in t and "750" not in t and "660" not in t, "no source: --- in red and no value", t[-12:])


# Covers: RB-HLR-ALT-200
def check_hsi(d, res):
    d.page.click("#addonG5Canvas")
    d.page.pump(0.3)
    t = drawn(d)
    res.check("VS 750" in t, "HSI page, the barometer runs: its rate", t[-12:])
    t = drawn(d, frames=8, BaroLastMeasurementTime=STOPPED)
    res.check("VS 660" in t, "it stops: the GPS rate", t[-12:])
    t = drawn(d, BaroSourceType=0, GPSFixQuality=0)
    res.check(not [s for s in t if s.startswith("VS")], "no source: no vertical speed", t[-12:])


def main():
    res = Result()
    d = Display()
    d.srv.rest["/addons"] = list(d.srv.rest["/addons"]) + [ADDON]
    with d:
        d.page.wait("""(() => { const i = angular.element(document.body).injector();
                                return !!i && !!i.get('$state').get('G5Viewer'); })()""", timeout=15, label="addon")
        d.page.eval(RECORD)
        kt.route(d, "addons/G5Viewer", "#addonG5Canvas")
        check_pfd(d, res)
        check_hsi(d, res)
        errs = d.js_errors()
        res.check(not errs, "no JS errors", errs[:2])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
