"""Synthetic vision: terrain, traffic and the autopilot guidance tunnel."""

import json
import math
import sys
import time

from plates import Display, Result
from test_guidance import HOOK

# North-bound climb, then a right turn east.
ROUTE = [
    {"Lat": 44.90, "Lon": 10.00, "Ele": 3000, "Status": 2, "Cmt": "A"},
    {"Lat": 45.10, "Lon": 10.00, "Ele": 4500, "Status": 1, "Cmt": "B"},
    {"Lat": 45.10, "Lon": 10.25, "Ele": 4500, "Status": 0, "Cmt": "C"},
]

START = {"GPSLatitude": 44.88, "GPSLongitude": 10.00,
         "GPSAltitudeMSL": 4000.0, "GPSTrueCourse": 0.0, "GPSGroundSpeed": 110.0}

FRAME_PROBE = """(() => {
    const s = window.__rbScene; if (!s) return null;
    const f = []; s.traverse(o => { if (o.userData && o.userData.rbGuidance) f.push(o); });
    if (!f.length) return {count: 0};
    const m = f[0];
    return {
        count: f.length,
        geometry: m.geometry.type,
        color: '#' + m.material.color.getHexString(),
        opacity: m.material.opacity,
        depthWrite: m.material.depthWrite,
        renderOrder: m.renderOrder,
        finite: f.every(x => isFinite(x.position.x) && isFinite(x.position.y)
                             && isFinite(x.position.z)),
        sharedGeometry: f.every(x => x.geometry === m.geometry),
        sharedMaterial: f.every(x => x.material === m.material),
        climbs: f[f.length-1].position.y > f[0].position.y
    };
})()"""


# Level at 1000 ft from A, then 3 degrees down to B, which has no altitude, and on to
# the ground at C: no floor above the terrain, and no other angle in between.
DESCENT = [
    {"Lat": 45.02, "Lon": 10.00, "Ele": 1000, "Status": 2, "Cmt": "A"},
    {"Lat": 45.06, "Lon": 10.00, "Ele": 0, "Status": 1, "Cmt": "B"},
    {"Lat": 45.06, "Lon": 10.03, "Ele": 150, "Status": 0, "Cmt": "C"},
]

# Frame positions, and what one metre of height and the waypoints are in the scene
DESCENT_PROBE = """(() => {
    const sc = angular.element(document.querySelector('#synthviewFrame')).scope();
    const f = []; window.__rbScene.traverse(o => { if (o.userData && o.userData.rbGuidance) f.push(o); });
    const at = %s.map(w => window.__rbTerrain.plan(w.Lat, w.Lon).map(v => v * window.__rbSetup.cellSize));
    return {frames: f.map(o => [o.position.x, o.position.y, o.position.z]), at: at,
            metre: sc.remote.rendering ? sc.remote.rendering.sceneY(1) : null};
})()"""


def descent_errors(probe, route, angle=3.0):
    """Metres each frame is off the path: level at A's altitude, then down to C's altitude."""
    k, ft = math.tan(math.radians(angle)), 0.3048
    leg = [math.hypot((b["Lat"] - a["Lat"]) * 111195.0,
                      (b["Lon"] - a["Lon"]) * 111195.0 * math.cos(math.radians(a["Lat"])))
           for a, b in zip(route, route[1:])]
    a, b, c = probe["at"]
    errors, heights = [], []
    for x, y, z in probe["frames"]:
        first = abs(x - b[0]) < 1.0 and (z - b[1]) * (a[1] - b[1]) >= 0
        left = (leg[1] + leg[0] * math.hypot(x - b[0], z - b[1]) / math.hypot(a[0] - b[0], a[1] - b[1])) if first \
            else leg[1] * math.hypot(x - c[0], z - c[1]) / math.hypot(b[0] - c[0], b[1] - c[1])
        want = min(route[0]["Ele"] * ft, route[2]["Ele"] * ft + left * k)
        heights.append(y / probe["metre"])
        errors.append(abs(heights[-1] - want))
    return errors, heights


def enter_synthview(d):
    """The scene is built on plate entry, so instrument before navigating."""
    d.page.wait("typeof THREE !== 'undefined'", timeout=25, label="three.js")
    d.instrument_three()
    d.show("synthview", "#synthviewFrame", timeout=25)
    d.fly(frames=8, interval=0.4, GPSLatitude=(44.88, 0.002), **{
        k: v for k, v in START.items() if k != "GPSLatitude"})
    return d


# Covers: RB-HLR-NAV-060
def check_descent(d, res):
    # The descent: the path the daemon steers to, exactly (vnavRouteTarget)
    built = d.page.eval("window.__rbTunnelGroups")
    d.page.eval(HOOK)
    d.srv.route = [dict(w) for w in DESCENT]
    d.srv.push_autopilot(Active=True, To={k: DESCENT[1][k] for k in ("Lat", "Lon", "Ele", "Cmt")})
    d.fly(frames=3, interval=0.3, **START)
    d.page.wait("window.__rbTunnelGroups > %d && !!window.__rbSetup" % built, timeout=15, label="descent")
    errors, heights = descent_errors(d.page.eval(DESCENT_PROBE % json.dumps(DESCENT)), DESCENT)
    res.check(len(errors) > 10 and max(errors) < 5, "descent drawn level, then 3 degrees to the point",
              "%d frames, %.1f m off at most" % (len(errors), max(errors or [-1])))
    res.check(abs(max(heights) - 304.8) < 1 and min(heights) < 90, "no floor above the terrain",
              "%.0f m down to %.0f m" % (max(heights), min(heights)))
    d.shot("synthview_descent")


def main():
    res = Result()
    with Display(route=ROUTE, situation=START) as d:
        res.check(d.srv.wait_for_client("/situation"), "UI opened /situation")
        enter_synthview(d)

        res.check(d.page.eval("!!document.querySelector('#synthviewFrame canvas')"),
                  "WebGL canvas created")

        d.page.wait("window.__rbTunnelGroups > 0", timeout=25, label="tunnel built")
        f = d.page.eval(FRAME_PROBE)

        res.check(f and f["count"] > 3, "tunnel built from GET /autopilot",
                  "frames=%s" % (f and f["count"]))
        res.check(f["geometry"] == "ShapeGeometry", "frames are ShapeGeometry")
        res.check(f["color"] == "#ff00ff", "frames are magenta", f["color"])
        res.check(f["depthWrite"] is False, "depthWrite off so the tunnel blends")
        res.check(f["renderOrder"] == 1, "renderOrder set above the terrain")
        res.check(f["finite"], "no NaN positions (frustum culling intact)")
        res.check(f["sharedGeometry"] and f["sharedMaterial"],
                  "geometry and material are shared, not per frame")
        res.check(f["climbs"], "tunnel follows the climb profile")
        d.shot("synthview_tunnel")

        # Waypoint sequencing must drop the leg just flown
        before = d.page.eval("window.__rbTunnelGroups")
        d.srv.route = [dict(w) for w in ROUTE]
        d.srv.route[1]["Status"] = 2
        d.srv.route[2]["Status"] = 1
        d.srv.push_autopilot(Active=True,
                             To={"Lat": 45.10, "Lon": 10.25, "Ele": 4500, "Cmt": "C"})
        time.sleep(1.5)
        d.page.pump(1.0)
        after = d.page.eval("window.__rbTunnelGroups")
        res.check(after > before, "WaypointChanged rebuilds the tunnel",
                  "%s -> %s" % (before, after))

        # ... but an unchanged plan must not churn
        settled = d.page.eval("window.__rbTunnelGroups")
        d.srv.push_autopilot(Active=True,
                             To={"Lat": 45.10, "Lon": 10.25, "Ele": 4500, "Cmt": "C"})
        time.sleep(1.5)
        d.page.pump(0.5)
        res.check(d.page.eval("window.__rbTunnelGroups") == settled,
                  "identical plan does not rebuild")

        check_descent(d, res)

        # An empty flight plan must clear the tunnel, not throw
        d.srv.route = []
        d.srv.push_autopilot(Active=False,
                             To={"Lat": 0, "Lon": 0, "Ele": 0, "Cmt": ""})
        time.sleep(1.5)
        d.page.pump(0.5)
        empty = d.page.eval(FRAME_PROBE)
        res.check(empty is None or empty["count"] == 0,
                  "empty flight plan clears the tunnel",
                  "frames=%s" % (empty and empty["count"]))

        # Leaving and re-entering must not leak scene objects
        d.show("radar", None, timeout=20)
        time.sleep(0.5)
        d.show("synthview", "#synthviewFrame", timeout=25)
        d.fly(frames=4, interval=0.3, **START)
        res.check(not d.js_errors(), "no JS errors on the synthview plate",
                  d.js_errors()[:1])

        res.check(not d.srv.missing, "no missing assets",
                  sorted(set(d.srv.missing))[:3])

    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
