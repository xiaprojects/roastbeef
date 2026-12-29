#!/usr/bin/env python3
"""Traffic that is no longer heard fades out on the map and does not come back.

Until 2026-12-29 the opacity was 1 - Age / 15, negative from 15 s while the target stayed
until 59 s. A canvas ignores a negative opacity, so the oldest targets were drawn at full
strength (#270).

    fade     one second at a time to 58 s: the opacity set is within 0..1 and never grows,
             and so is the one drawn, read back from the map's canvas
    heard    a new report brings the target back to full strength
    removed  the target is gone past TRAFFIC_MAX_AGE_SECONDS
    AIS      a vessel keeps full strength, and stays longer
"""

import sys

from plates import Display, Result
from test_map_terrain import SCOPE

# One target in the middle of a map with nothing else on it; the page's clock is the test's.
SETUP = """(() => {
    const s = %s;
    const real = Date.now.bind(Date), start = real();
    window.testSeconds = 0;
    Date.now = () => start + window.testSeconds * 1000;
    s.map.getLayers().forEach(l => l.setVisible(l.getSource && l.getSource() === s.aircraftSymbols));
    s.map.getView().setCenter(ol.proj.fromLonLat([11, 45]));
    s.map.getView().setZoom(12);
    window.hear = (more) => s.onMessage({detail: target(more)});
    const target = (more) => Object.assign({Icao_addr: 0x300001, Addr_type: 0, TargetType: 1,
        Emitter_category: 1, SurfaceVehicleType: 0, Position_valid: true, Lat: 45, Lng: 11, Alt: 3000, Track: 90, Speed: 100,
        Speed_valid: true, Tail: '', Reg: '', Age: 0.1, Last_source: 1}, more);
})()""" % SCOPE

# [age, opacity set, opacity drawn], or null when the target is gone
LOOK = """((seconds) => {
    const s = %s;
    window.testSeconds = seconds;
    s.update();
    const a = s.aircraft.find(a => a.Icao_addr === 0x300001);
    if (!a) return null;
    a.marker.getStyle().getText().setText('');
    s.aircraftSymbols.changed();
    s.map.renderSync();
    const p = s.map.getPixelFromCoordinate(ol.proj.fromLonLat([11, 45]));
    let drawn = 0;
    for (const c of document.querySelectorAll('#map_display .ol-layer canvas, #map_display canvas.ol-layer')) {
        const k = c.width / s.map.getSize()[0];
        const d = c.getContext('2d').getImageData((p[0] - 16) * k, (p[1] - 16) * k, 32 * k, 32 * k).data;
        for (let i = 3; i < d.length; i += 4) drawn = Math.max(drawn, d[i] / 255);
    }
    return [a.Age, a.marker.getStyle().getImage().getOpacity(), drawn];
})(%r)"""


def look(d, seconds):
    return d.page.eval(LOOK % (SCOPE, seconds))


# Covers: RB-HLR-TRF-350
def check_fades(d, res):
    d.show("map", "#map_display")
    d.page.wait("!!%s && !!%s.map" % (SCOPE, SCOPE), timeout=25, label="map")
    d.page.pump(1.5)
    d.page.eval(SETUP)
    d.page.eval("hear({})")
    look(d, 0)
    d.page.pump(1.0)          # the icon loads
    first = look(d, 0)
    res.check(first and first[1] > 0.95 and first[2] > 0.9, "a target just heard is at full strength", first)

    seen = [first] + [look(d, s) for s in range(1, 59)]
    res.check(all(seen), "the target is on the map until 58 s", seen.index(None) if None in seen else None)
    seen = [s for s in seen if s]
    wrong = [s for s in seen if not 0 <= s[1] <= 1]
    res.check(not wrong, "the opacity stays within 0..1", wrong[:1])
    for k, what in ((1, "set"), (2, "drawn")):
        grows = [(a, b) for a, b in zip(seen, seen[1:]) if b[k] > a[k] + 0.005]
        res.check(not grows, "the opacity %s never grows while it is not heard" % what, grows[:1])
    res.check(seen and seen[-1][2] < 0.1, "hardly visible before it is removed", seen[-1:])

    d.page.eval("hear({Age: 0.2})")
    again = look(d, 58)
    res.check(again and again[1] > 0.95 and again[2] > 0.9, "heard again, full strength again", again)
    res.check(look(d, 58 + 60) is None, "gone once older than the limit")

    d.page.eval("hear({TargetType: TARGET_TYPE_AIS, Last_source: 8, SurfaceVehicleType: 70})")
    look(d, 118)
    d.page.pump(1.0)
    vessel = look(d, 118 + 600)
    res.check(vessel and vessel[1] == 1 and vessel[2] > 0.9, "an AIS vessel keeps full strength for 10 min", vessel)
    res.check(look(d, 118 + 901) is None, "an AIS vessel is gone after 15 min")


def main():
    res = Result()
    with Display() as d:
        check_fades(d, res)
        res.check(not d.js_errors(), "no JS errors", d.js_errors()[:1])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
