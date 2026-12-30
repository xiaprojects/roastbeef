#!/usr/bin/env python3
"""The synthetic view's camera locked to the aircraft (synthview.json cameraLockedToAircraft).

Pilot's request after the 2026-11-28 flight: the own aircraft stays still on the glass and
the terrain moves. With the flag on, the camera rides behind the aircraft with its heading,
pitch and roll (docs/tech-debt/synthview-terrain-rendering.md section 6b):

- the model's nose and tail land on the same pixels level, banked 30 degrees, pitched
  10 degrees up and 10 down, and in a turn;
- the horizon banks instead: the camera's roll is the aircraft's;
- an attitude marked not available (the IMU lost) is drawn level;
- with the flag off (the default) the camera stays as it was: it never pitches, so the
  model moves on the screen when the aircraft pitches.
"""

import json
import os
import sys

from plates import Display, Result

HERE = os.path.dirname(os.path.abspath(__file__))
W, H = 1024, 600
BASE = dict(GPSLatitude=43.248316, GPSLongitude=12.268159, GPSTrueCourse=358.1, GPSGroundSpeed=116,
            GPSFixQuality=1, GPSAltitudeMSL=3500, AHRSPitch=0.0, AHRSRoll=0.0)
INVALID = 3276.7  # ahrs.Invalid
SCOPE = "angular.element(document.querySelector('#synthviewFrame')).scope()"

# Screen pixels of two points of the own aircraft model: its centre and a point one model
# length ahead along its own axis, through the camera
MODEL = """(() => {
    const s = %s, R = s.remote.rendering, item = s.resources ? s.resources.items[0] : null;
    const scene = item && item.reference ? item.reference.scene : null;
    if (!scene) return null;
    scene.updateMatrixWorld(true); R.camera.updateMatrixWorld(true);
    // one length for every pose: a world bounding box grows as the model turns
    if (!window.__modelSize) window.__modelSize = new THREE.Box3().setFromObject(scene).getSize(new THREE.Vector3()).length();
    const size = window.__modelSize;
    const centre = scene.getWorldPosition(new THREE.Vector3()), q = scene.getWorldQuaternion(new THREE.Quaternion());
    const along = (x, y, z) => new THREE.Vector3(x * size, y * size, z * size).applyQuaternion(q).add(centre);
    const px = v => { const p = v.clone().project(R.camera); return [(p.x + 1) * %d / 2, (1 - p.y) * %d / 2]; };
    // the centre, a wingtip, the top of the fin and the nose: the model's three axes
    return {centre: px(centre), wing: px(along(0.5, 0, 0)), fin: px(along(0, 0.5, 0)), nose: px(along(0, 0, 0.5)),
            cameraRoll: R.camera.rotation.z * 180 / Math.PI,
            cameraPitch: R.camera.rotation.x * 180 / Math.PI};
})()""" % (SCOPE, W, H)


def synthview_json(locked):
    with open(os.path.join(HERE, "..", "..", "web", "settings", "synthview.json")) as f:
        setup = json.load(f)
    setup["cameraLockedToAircraft"] = locked
    # The camera is lifted over the ground under it (test_synthview_terrain.py). With a coarse
    # grid it rides kilometres behind, so nose up it would be lifted: here only the lock counts
    setup["cameraClearanceMeters"] = -1e6
    return setup


def pose(d, **attitude):
    s = dict(BASE, **attitude)
    for _ in range(4):
        d.srv.push_situation(**s)
        d.page.pump(0.4)
    d.page.eval("new Promise(r => requestAnimationFrame(() => requestAnimationFrame(() => r(true))))",
                await_promise=True)
    return d.page.eval(MODEL)


def open_view(locked):
    d = Display(window="%d,%d" % (W, H), situation=BASE,
                settings_overrides={"/settings/synthview.json": synthview_json(locked)})
    return d


def start(d):
    d.page.ws.sock.settimeout(120)
    d.page.send("Emulation.setDeviceMetricsOverride", width=W, height=H, deviceScaleFactor=1, mobile=False)
    d.page.pump(0.5)
    d.page.wait("typeof THREE !== 'undefined'", timeout=25, label="three.js")
    d.show("synthview", "#synthviewFrame", timeout=25)
    for _ in range(150):
        d.srv.push_situation(**BASE)
        d.page.pump(0.4)
        if d.page.eval("(() => { const s = %s; return !!(s.resources && s.resources.items[0].reference); })()" % SCOPE):
            return True
    return False


def moved(a, b):
    return max(abs(a[k][i] - b[k][i]) for k in ("centre", "wing", "fin", "nose") for i in (0, 1))


def main():
    res = Result()
    with open_view(True) as d:
        if not res.check(start(d), "locked: the own aircraft model is loaded"):
            return 1
        level = pose(d)
        for name, att in (("banked 30 right", dict(AHRSRoll=30.0)), ("banked 30 left", dict(AHRSRoll=-30.0)),
                          ("10 nose up", dict(AHRSPitch=10.0)), ("10 nose down", dict(AHRSPitch=-10.0)),
                          ("climbing turn, 45 bank, 8 up, track 270", dict(AHRSRoll=45.0, AHRSPitch=8.0, GPSTrueCourse=270.0))):
            p = pose(d, **att)
            res.check(p is not None and moved(level, p) < 2, "locked, %s: the aircraft stays on the same pixels" % name,
                      {"level": level, "now": p})
            if "AHRSRoll" in att:
                res.check(abs(p["cameraRoll"] + att["AHRSRoll"]) < 0.5, "locked, %s: the horizon banks instead" % name,
                          round(p["cameraRoll"], 1))
        p = pose(d, AHRSPitch=INVALID, AHRSRoll=INVALID)
        res.check(p is not None and abs(p["cameraRoll"]) < 0.01 and abs(p["cameraPitch"]) < 0.01 and moved(level, p) < 2,
                  "locked, no attitude (IMU lost): camera and aircraft are drawn level", p)
        errors = d.js_errors()
        res.check(not errors, "locked: no JS error", errors[:3])

    with open_view(False) as d:
        if not res.check(start(d), "default: the own aircraft model is loaded"):
            return 1
        level = pose(d)
        p = pose(d, AHRSPitch=10.0)
        res.check(abs(p["cameraPitch"]) < 0.5 and moved(level, p) > 5,
                  "default: unchanged, the camera does not pitch and the aircraft moves on the screen",
                  {"level": level, "now": p})
        errors = d.js_errors()
        res.check(not errors, "default: no JS error", errors[:3])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
