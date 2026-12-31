"""The 3D synthetic view without WebGL, without terrain and without airfields.

The pilot reads why there is no terrain, the speed and the altitude stay, nothing throws,
a failed load is tried again at a limited rate, and the page works again when the cause is gone.
"""

import sys
import time

from plates import Display, Result

HERE = {"GPSLatitude": 44.88, "GPSLongitude": 10.00, "GPSAltitudeMSL": 4000.0,
        "GPSTrueCourse": 0.0, "GPSGroundSpeed": 110.0}
OFF_GRID = dict(HERE, GPSLatitude=-45.0, GPSLongitude=100.0)
TRAFFIC = {"Icao_addr": 0x4CA123, "Tail": "", "Lat": 44.92, "Lng": 10.03, "Alt": 5000,
           "Position_valid": True, "Speed": 120, "Speed_valid": True, "Track": 90,
           "Emitter_category": 1}

# WebGL off and on, requests that fail by name, and a clock that can be moved on
HOOK = """(() => {
    const get = HTMLCanvasElement.prototype.getContext;
    window.__noWebgl = false;
    HTMLCanvasElement.prototype.getContext = function (kind, ...rest) {
        if (window.__noWebgl && /webgl/.test(kind)) return null;
        const context = get.call(this, kind, ...rest);
        if (/webgl/.test(kind)) window.__gl = context;
        return context;
    };
    const load = window.fetch;
    window.__fail = []; window.__asked = {};
    window.fetch = function (url, ...rest) {
        const name = String(url).split('/').pop();
        window.__asked[name] = (window.__asked[name] || 0) + 1;
        if (window.__fail.includes(name)) return Promise.resolve(new Response('', {status: 404}));
        return load.call(window, url, ...rest);
    };
    const now = Date.now;
    window.__later = 0;
    Date.now = () => now() + window.__later;
})()"""

FAULT = "(document.querySelector('.SynthView-fault') || {textContent: ''}).textContent"
READOUTS = """['left', 'right'].map(s => {
    const e = document.querySelector('.SynthView-side-' + s);
    return e && e.offsetParent !== null ? e.textContent.trim().split(/\\s+/)[0] : null; })"""
CANVAS = "document.querySelectorAll('#synthviewFrame canvas').length"
SCOPE = "angular.element(document.querySelector('#synthviewFrame')).scope()"
# The aircraft in the scene: the own one, and the traffic
MODELS = SCOPE + """.resources.items.filter(i => i.airfieldKey == null && i.reference != null).length"""
AIRFIELDS = SCOPE + ".resources.items.filter(i => i.airfieldKey != null).length"

# What the renderer and the loads log on purpose; all else is a script error
EXPECTED = ("THREE.WebGLRenderer", "Error fetching data", "Error moving the terrain", "404")


def script_errors(d):
    return [e for e in d.js_errors() if not any(t in e for t in EXPECTED)]


def enter(d, fail=(), webgl=True, at=HERE):
    """A fresh display on the 3D view, its faults set before the page opens."""
    d.page.wait("typeof THREE !== 'undefined'", timeout=25, label="three.js")
    d.page.eval(HOOK)
    d.page.eval("window.__noWebgl = %s; window.__fail = %s" % ("false" if webgl else "true", list(fail)))
    d.show("synthview", "#synthviewFrame", timeout=25)
    d.fly(frames=4, interval=0.3, **at)


def until(d, expression, at=HERE, timeout=60):
    """Push situations until it is true. The terrain alone takes 15 s on a busy machine."""
    end = time.time() + timeout
    while time.time() < end:
        d.fly(frames=1, interval=0.2, **at)
        if d.page.eval(expression):
            return True
    return False


def later(d, seconds):
    d.page.eval("window.__later += %d" % (seconds * 1000))


# Covers: RB-HLR-SVS-010, RB-HLR-SVS-020, RB-HLR-SVS-030
def check_no_webgl(res):
    with Display(situation=HERE) as d:
        enter(d, webgl=False)
        res.check(d.page.eval(FAULT) == "3D VIEW NOT AVAILABLE: NO WEBGL",
                  "no WebGL: the pilot reads why", d.page.eval(FAULT))
        first = d.page.eval(READOUTS)
        d.fly(frames=2, **dict(HERE, GPSGroundSpeed=60.0, GPSAltitudeMSL=2000.0))
        second = d.page.eval(READOUTS)
        res.check(all(v and v.isdigit() for v in first + second) and
                  first[0] != second[0] and first[1] != second[1],
                  "no WebGL: the speed and the altitude stay live", "%s %s" % (first, second))
        d.keypad("KEYPAD_MAPPING_NEXT")
        res.check(d.page.eval(SCOPE + ".remote.reset") is False,
                  "no WebGL: the knob does not hide the attitude")
        d.shot("synthview_no_webgl")
        d.show("radar", None, timeout=20)
        d.page.eval("window.__noWebgl = false")
        d.show("synthview", "#synthviewFrame", timeout=25)
        res.check(until(d, CANVAS + " == 1 && " + FAULT + " == ''"),
                  "WebGL back: leaving and coming back shows the view")
        res.check(until(d, MODELS + " == 1"), "WebGL back: the aircraft is drawn")

        # The browser takes the context away while the view is on screen, then gives it back
        d.page.eval("window.__lose = window.__gl.getExtension('WEBGL_lose_context'); window.__lose.loseContext()")
        res.check(until(d, FAULT + ".includes('NO WEBGL')"), "context lost: the pilot reads it")
        d.shot("synthview_context_lost")
        d.page.eval("window.__lose.restoreContext()")
        res.check(until(d, FAULT + " == ''"), "context back: the text goes")
        res.check(not script_errors(d), "no WebGL: no script error", script_errors(d)[:2])


# Covers: RB-HLR-SVS-010, RB-HLR-SVS-030
def check_load_fails(res, name):
    with Display(situation=HERE) as d:
        enter(d, fail=[name])
        res.check(until(d, FAULT + " == 'TERRAIN NOT LOADED, TRYING AGAIN'"),
                  "%s fails: the pilot reads it" % name, d.page.eval(FAULT))
        res.check(d.page.eval(CANVAS) == 0, "%s fails: no scene without terrain" % name)
        asked = d.page.eval("window.__asked['%s']" % name)
        d.fly(frames=8, interval=0.2, **HERE)
        res.check(d.page.eval("window.__asked['%s']" % name) == asked,
                  "%s fails: not asked again at every situation" % name)
        d.keypad("KEYPAD_MAPPING_NEXT")
        res.check(d.page.eval(SCOPE + ".remote.reset") is False,
                  "%s fails: the knob does not hide the attitude" % name)
        d.page.eval("window.__fail = []")
        later(d, 31)
        res.check(until(d, CANVAS + " == 1 && " + FAULT + " == ''") and until(d, MODELS + " == 1"),
                  "%s back: the view builds without leaving the page" % name)
        res.check(not script_errors(d), "%s fails: no script error" % name, script_errors(d)[:2])


# Covers: RB-HLR-SVS-010, RB-HLR-SVS-030
def check_off_the_grid(res):
    with Display(situation=OFF_GRID) as d:
        enter(d, at=OFF_GRID)
        res.check(until(d, FAULT + " == 'NO TERRAIN DATA HERE'", at=OFF_GRID),
                  "off the grid: the pilot reads it", d.page.eval(FAULT))
        d.shot("synthview_no_terrain")
        later(d, 31)
        res.check(until(d, CANVAS + " == 1 && " + FAULT + " == ''"), "back on the grid: the view builds")
        # And with the view built, out again
        res.check(until(d, FAULT + " == 'NO TERRAIN DATA HERE'", at=OFF_GRID),
                  "off the grid again: the pilot reads it", d.page.eval(FAULT))
        res.check(until(d, FAULT + " == ''"), "on the grid again: the text goes")
        res.check(not script_errors(d), "off the grid: no script error", script_errors(d)[:2])


def no_airfields(res):
    with Display(situation=HERE) as d:
        enter(d, fail=["db.airfields.json"])
        res.check(until(d, MODELS + " == 1"), "no airfields: the own aircraft is drawn")
        d.srv.push("/traffic", dict(TRAFFIC))
        res.check(until(d, MODELS + " == 2", timeout=20), "no airfields: the traffic is drawn")
        res.check(d.page.eval(FAULT) == "", "no airfields: no text, the terrain is there")
        asked = d.page.eval("window.__asked['db.airfields.json']")
        d.fly(frames=8, interval=0.2, **HERE)
        res.check(d.page.eval("window.__asked['db.airfields.json']") == asked,
                  "no airfields: not asked again at every situation")
        d.page.eval("window.__fail = []")
        later(d, 31)
        res.check(until(d, AIRFIELDS + " > 0"), "airfields back: they are drawn")
        res.check(not script_errors(d), "no airfields: no script error", script_errors(d)[:2])


def main():
    res = Result()
    for step in (check_no_webgl, lambda r: check_load_fails(r, "synthview.json"),
                 lambda r: check_load_fails(r, "elevations.json"), check_off_the_grid, no_airfields):
        try:
            step(res)
        except Exception as e:   # one broken scene must not hide the others
            res.check(False, "the scene ran to its end", "%s: %s" % (type(e).__name__, str(e)[:160]))
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
