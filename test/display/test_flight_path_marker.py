"""The flight path marker (FPM): where the aircraft is going, not where it points.

On the attitude plate a green ring with wings and a tail sits the flight path
angle, atan(GPS vertical speed / GPS ground speed), above the horizon and the
drift angle, GPS track less true heading (magnetometer heading + variation),
right of the centre. It rides a frame that moves and rolls as the horizon does
(fpmAngles and updateFlightPathMarker in plates/js/SixPackInstruments.js).

    conformal    the horizon moves k px per degree of pitch; the marker sits
                 gamma * k above it and drift * k across, so level flight puts it
                 on the horizon line at any bank
    bank         rolled, the marker turns with the horizon about its centre
    limits       past 20 deg of drift or 25 deg off the aircraft symbol it stops
                 at the edge and turns grey
    gates        no fix, an attitude failure or under 30 kt of ground speed (35 kt
                 to come back): no marker
    no heading   invalid AHRSMagHeading or no variation: the flight path angle
                 alone, centred across, no wings, a dashed ring
    six-pack     never on the six-pack ball
    synthview    a sprite at the tip of the aircraft's own predicted path, hidden
                 without a fix or below the same speed gate

Measured on the rendered rectangles, so the CSS (the cqh offsets inside the
rotated frame) is covered as well as the arithmetic.
"""

import math
import sys

from plates import Display, Result

PX = 3  # rounding and border slack, in pixels
KT_FTS = 1.68781

LEVEL = {"GPSFixQuality": 2, "GPSLatitude": 44.88, "GPSLongitude": 10.0,
         "GPSAltitudeMSL": 3500.0, "BaroPressureAltitude": 3500.0, "BaroSourceType": 1,
         "AHRSPitch": 0.0, "AHRSRoll": 0.0, "AHRSStatus": 0,
         "GPSTrueCourse": 100.0, "AHRSMagHeading": 96.0, "GPSGroundSpeed": 100.0,
         "GPSVerticalSpeed": 0.0, "BaroVerticalSpeed": 0.0}

PROBE = """(function () {
    var f = document.querySelector('[ui-view] .attitude-fpm-frame');
    var t = document.querySelector('[ui-view] .attitude-rollpitch-terrain').getBoundingClientRect();
    var out = {shown: !!f, horizon: t.top, variation: window.situation.MagneticVariation,
               variationValid: window.situation.MagneticVariationValid};
    if (!f) return out;
    var fr = f.getBoundingClientRect();
    var m = f.querySelector('.attitude-fpm');
    var r = f.querySelector('.attitude-fpm-ring').getBoundingClientRect();
    var s = angular.element(f).scope();
    out.centre = [fr.left + fr.width / 2, fr.top + fr.height / 2];
    out.k = f.offsetHeight / 100;
    out.ring = [r.left + r.width / 2, r.top + r.height / 2];
    out.x = parseFloat(s.FPM.x);
    out.y = parseFloat(s.FPM.y);
    out.limited = m.classList.contains('attitude-fpm-limited');
    return out;
})()"""


def fly(d, seq, seconds=3.0, **extra):
    """Hold a situation long enough for the 1 s damping to settle, then probe."""
    frame = dict(LEVEL, TestSeq=seq)
    frame.update(extra)
    d.fly(frames=int(seconds / 0.3), interval=0.3, **frame)
    d.page.wait("window.situation.TestSeq === %d" % seq, timeout=10, label="frame %d" % seq)
    d.page.pump(0.6)  # the marker eases over 0.2 s
    return d.page.eval(PROBE)


def gamma_of(vs_fts, gs_kt):
    return math.degrees(math.atan2(vs_fts, gs_kt * KT_FTS))


def heading_for_drift(d, drift):
    """The magnetic heading that leaves `drift` between the track and the true heading."""
    v = d.page.eval("window.situation.MagneticVariation")
    return LEVEL["GPSTrueCourse"] - drift - v


def expected_ring(p, drift, gamma, roll):
    """Frame centre + R(-roll) . (drift k, -gamma k), CSS rotate(-roll) clockwise positive."""
    a = math.radians(-roll)
    x, y = drift * p["k"], -gamma * p["k"]
    return (p["centre"][0] + x * math.cos(a) - y * math.sin(a),
            p["centre"][1] + x * math.sin(a) + y * math.cos(a))


def near(a, b, tol=PX):
    return abs(a[0] - b[0]) <= tol and abs(a[1] - b[1]) <= tol


# Covers: RB-HLR-ATT-500
def check_conformal(d, res):
    """The marker shares the horizon's scale: k px per degree of pitch."""
    h0 = fly(d, 1, AHRSMagHeading=heading_for_drift(d, 0.0))
    res.check(h0["variationValid"] is True, "the variation is known at 44.88N 10E", h0["variationValid"])
    res.check(h0["shown"], "level at 100 kt with a heading: the marker is shown", h0)
    if not h0["shown"]:
        return
    res.check(near(h0["ring"], h0["centre"]) and abs(h0["ring"][1] - h0["horizon"]) <= PX,
              "level flight, no drift: the marker sits on the horizon, mid plate",
              "ring %s horizon y %.1f" % (h0["ring"], h0["horizon"]))
    h10 = fly(d, 2, AHRSPitch=10.0, AHRSMagHeading=heading_for_drift(d, 0.0))
    k = (h10["horizon"] - h0["horizon"]) / 10.0
    res.check(abs(k - h10["k"]) <= 0.05, "the horizon moves 1cqh per degree, the marker's scale",
              "%.2f px/deg vs %.2f" % (k, h10["k"]))
    res.check(abs(h10["ring"][1] - h10["horizon"]) <= PX,
              "pitched 10 deg up in level flight the marker stays on the horizon, under the symbol",
              "ring y %.1f horizon %.1f" % (h10["ring"][1], h10["horizon"]))
    # A 1000 fpm climb at 100 kt: about 5.6 deg above the horizon
    vs = 1000.0 / 60.0
    g = gamma_of(vs, 100.0)
    p = fly(d, 3, AHRSPitch=8.0, GPSVerticalSpeed=vs, AHRSMagHeading=heading_for_drift(d, 0.0))
    res.check(abs(p["y"] - g) < 0.1, "the flight path angle is atan(VS / GS)", "%.2f vs %.2f" % (p["y"], g))
    res.check(abs((p["horizon"] - p["ring"][1]) - g * k) <= PX,
              "climbing, the marker is gamma degrees above the horizon on the pitch scale",
              "%.1f px vs %.1f" % (p["horizon"] - p["ring"][1], g * k))


# Covers: RB-HLR-ATT-500
def check_drift_and_bank(d, res):
    """Crab 6 deg right in a 15 deg bank, descending: the marker turns with the horizon."""
    vs = -500.0 / 60.0
    g = gamma_of(vs, 100.0)
    p = fly(d, 4, AHRSPitch=3.0, AHRSRoll=15.0, GPSVerticalSpeed=vs,
            AHRSMagHeading=heading_for_drift(d, 6.0))
    res.check(abs(p["x"] - 6.0) < 0.1, "the drift is the track less the true heading",
              "%.2f deg" % p["x"])
    want = expected_ring(p, 6.0, g, 15.0)
    res.check(near(p["ring"], want), "rolled 15 deg, the marker is turned with the horizon",
              "ring %s want %s" % (["%.1f" % v for v in p["ring"]], ["%.1f" % v for v in want]))
    res.check(not p["limited"], "inside the limits it is green, not held")
    left = fly(d, 5, AHRSMagHeading=heading_for_drift(d, -8.0))
    res.check(left["ring"][0] < left["centre"][0] - 7 * left["k"],
              "a track left of the nose puts the marker left", left["ring"])


# Covers: RB-HLR-ATT-510
def check_limits(d, res):
    p = fly(d, 6, AHRSMagHeading=heading_for_drift(d, 32.0))
    res.check(abs(p["x"] - 20.0) < 0.01 and p["limited"],
              "32 deg of drift holds the marker at 20 deg, grey", p)
    p = fly(d, 7, AHRSPitch=20.0, GPSVerticalSpeed=-1000.0 / 60.0,
            AHRSMagHeading=heading_for_drift(d, 0.0))
    res.check(abs(p["y"] - (20.0 - 25.0)) < 0.01 and p["limited"],
              "a steep descent nose high is held 25 deg under the symbol, grey", p)


# Covers: RB-HLR-ATT-520
def check_gates(d, res):
    hdg = heading_for_drift(d, 0.0)
    res.check(fly(d, 8, AHRSMagHeading=hdg)["shown"], "shown before each gate")
    res.check(not fly(d, 10, AHRSMagHeading=hdg, AHRSPitch=3276.7, AHRSRoll=3276.7)["shown"],
              "an attitude failure takes the marker away with the horizon")
    res.check(not fly(d, 11, AHRSMagHeading=hdg, GPSFixQuality=0)["shown"],
              "no GPS fix: no marker")
    res.check(fly(d, 12, AHRSMagHeading=hdg)["shown"], "back with the fix")
    res.check(fly(d, 13, AHRSMagHeading=hdg, GPSGroundSpeed=32.0)["shown"],
              "slowing to 32 kt keeps it (5 kt band above 30)")
    res.check(not fly(d, 14, AHRSMagHeading=hdg, GPSGroundSpeed=28.0)["shown"],
              "under 30 kt it goes: taxi speeds")
    res.check(not fly(d, 15, AHRSMagHeading=hdg, GPSGroundSpeed=33.0)["shown"],
              "and 33 kt does not bring it back")
    res.check(fly(d, 16, AHRSMagHeading=hdg, GPSGroundSpeed=36.0)["shown"],
              "36 kt does")


SV = "angular.element(document.getElementById('synthviewFrame')).scope()"
SV_PROBE = """(s => {
    const r = s.remote.rendering, f = r.fpm, it = s.resources.items[0];
    const p = it.referenceTubeFront;
    var tip = null;
    if (p && p.visible) {
        const a = new THREE.Vector3(0, 1, 0).applyQuaternion(p.quaternion).multiplyScalar(p.scale.y / 2);
        tip = [p.position.x + a.x, p.position.y + a.y, p.position.z + a.z];
    }
    return {visible: f.visible, pos: [f.position.x, f.position.y, f.position.z], tip: tip,
            depthTest: f.material.depthTest, inScene: f.parent === r.scene};
})(%s)""" % SV


NODRIFT = """(function () {
    var m = document.querySelector('[ui-view] .attitude-fpm');
    var w = m.querySelector('.attitude-fpm-wing-left');
    return {nodrift: m.classList.contains('attitude-fpm-nodrift'),
            wings: getComputedStyle(w).display,
            ring: getComputedStyle(m.querySelector('.attitude-fpm-ring')).borderTopStyle};
})()"""


# Covers: RB-HLR-ATT-540
def check_no_heading(d, res):
    """No heading: the flight path angle alone, centred, and marked as such."""
    p = fly(d, 18, AHRSMagHeading=heading_for_drift(d, 8.0))
    res.check(p["shown"] and abs(p["x"] - 8.0) < 0.2, "with a heading the drift is shown", p.get("x"))
    look = d.page.eval(NODRIFT)
    res.check(not look["nodrift"] and look["wings"] != "none" and look["ring"] == "solid",
              "with a heading: wings and a solid ring", look)
    vs = 700.0 / 60.0
    g = gamma_of(vs, 100.0)
    p = fly(d, 19, AHRSMagHeading=3276.7, AHRSPitch=4.0, GPSVerticalSpeed=vs)
    res.check(p["shown"], "no heading (AHRSMagHeading invalid): the marker stays, vertical only", p)
    if not p["shown"]:
        return
    res.check(p["x"] == 0 and abs(p["ring"][0] - p["centre"][0]) <= PX,
              "centred across: no drift is claimed", "x %s ring %s centre %s" % (p["x"], p["ring"], p["centre"]))
    res.check(abs(p["y"] - g) < 0.1 and abs((p["horizon"] - p["ring"][1]) - g * p["k"]) <= PX,
              "still the flight path angle above the horizon", "%.2f vs %.2f" % (p["y"], g))
    look = d.page.eval(NODRIFT)
    res.check(look["nodrift"] and look["wings"] == "none" and look["ring"] == "dashed",
              "drawn without wings and with a dashed ring, so drift is visibly not shown", look)
    # No variation is the same case: fpmAngles straight, as the grid cannot be emptied here
    a = d.page.eval("fpmAngles({GPSFixQuality: 2, GPSTrueCourse: 100, GPSVerticalSpeed: 0, "
                    "GPSGroundSpeed: 100, AHRSMagHeading: 90, MagneticVariationValid: false})")
    res.check(a["valid"] and a["driftValid"] is False and a["drift"] == 0,
              "no magnetic variation: vertical only as well", a)
    p = fly(d, 20, AHRSMagHeading=heading_for_drift(d, 8.0))
    look = d.page.eval(NODRIFT)
    res.check(p["shown"] and not look["nodrift"] and abs(p["x"] - 8.0) < 2.0,
              "the heading back: the drift and the wings come back", p.get("x"))


# Covers: RB-HLR-ATT-530
def check_synthview(res):
    start = dict(LEVEL, GPSAltitudeMSL=4000.0, GPSVerticalSpeed=-800.0 / 60.0, GPSGroundSpeed=110.0)
    with Display(situation=start) as d:
        d.page.ws.sock.settimeout(120)
        d.page.wait("typeof THREE !== 'undefined'", timeout=25, label="three.js")
        d.show("synthview", "#synthviewFrame", timeout=25)
        d.fly(frames=8, interval=0.4, **start)
        d.page.wait("(s => s && s.resources && s.resources.setup.unitsPerMeter > 0"
                    " && s.resources.items[0].reference != null)(%s)" % SV,
                    timeout=60, label="terrain and model loaded")
        d.fly(frames=4, interval=0.4, **start)
        p = d.page.eval(SV_PROBE)
        res.check(p["inScene"] and p["visible"], "synthview: the marker is in the scene and shown", p)
        res.check(p["tip"] is not None and all(abs(a - b) < 0.5 for a, b in zip(p["pos"], p["tip"])),
                  "synthview: it sits at the tip of the aircraft's predicted path",
                  "%s vs %s" % (p["pos"], p["tip"]))
        res.check(p["depthTest"] is False, "synthview: drawn over the terrain, never hidden by it")
        d.fly(frames=4, interval=0.4, **dict(start, GPSGroundSpeed=20.0))
        res.check(not d.page.eval(SV_PROBE)["visible"], "synthview: under 30 kt no marker")
        d.fly(frames=4, interval=0.4, **dict(start, GPSFixQuality=0))
        res.check(not d.page.eval(SV_PROBE)["visible"], "synthview: no fix, no marker")
        # The attitude overlay over the scene uses the camera's scale, not 1 %/deg
        res.check(d.page.eval("document.querySelectorAll('.attitude-fpm-frame').length") == 0,
                  "synthview: the attitude overlay draws no second marker")
        errs = d.js_errors()
        res.check(not errs, "no JS errors on the synthetic view", errs[:1])
        d.fly(frames=6, interval=0.4, **start)
        d.shot("fpm_synthview")


def main():
    res = Result()
    with Display() as d:
        d.show("attitude", "#attitude-rollpitch")
        check_conformal(d, res)
        check_drift_and_bank(d, res)
        check_limits(d, res)
        check_gates(d, res)
        check_no_heading(d, res)

        # Same gate as the tapes: the six-pack ball is too small for it
        d.show("sixpack", None)
        fly(d, 17, AHRSMagHeading=heading_for_drift(d, 0.0))
        res.check(d.page.eval("document.querySelectorAll('.attitude-fpm-frame').length") == 0,
                  "the marker stays off the six-pack ball")

        # Panel screenshots for a look at the placement
        d.show("attitude", "#attitude-rollpitch")
        for w, h in ((480, 480), (1024, 600)):
            d.page.send("Emulation.setDeviceMetricsOverride", width=w, height=h,
                        deviceScaleFactor=1, mobile=False)
            d.page.goto(d.srv.url + "/RB-01/index.html#/attitude")
            d.page.wait("!!document.querySelector('#attitude-rollpitch')", timeout=25, label="plate")
            p = fly(d, 100 + w, AHRSPitch=4.0, AHRSRoll=-20.0, GPSVerticalSpeed=-6.0,
                    AHRSMagHeading=heading_for_drift(d, 5.0))
            res.check(p["shown"], "%dx%d: the marker is drawn" % (w, h))
            if w == h and p["shown"]:
                r = math.hypot(p["ring"][0] - w / 2, p["ring"][1] - h / 2)
                res.check(r < w / 2 - 40, "480x480: well inside the round panel", "%.0f px off centre" % r)
            d.shot("fpm_attitude_%dx%d" % (w, h))

        errs = d.js_errors()
        res.check(not errs, "no JS errors across the attitude run", errs[:1])

    check_synthview(res)

    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
