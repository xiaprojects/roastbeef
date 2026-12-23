#!/usr/bin/env python3
"""The home page's GPS tile: satellites tracked/seen, red until a 3D fix.

The tile used to show the satellites in solution on a green background whatever the fix.
It now shows GPS_satellites_tracked/GPS_satellites_seen from the status and is red until
a 3D fix: GGA quality 1 (GPS) or 2 (SBAS), and no GSA saying 2D (GPSFixMode 2, see
RB-HLR-SIT-160). Quality 6, dead reckoning, is not a fix.
"""

import sys

from plates import Display, Result

BASE = dict(GPSLatitude=43.248316, GPSLongitude=12.268159, GPSTrueCourse=358.1, GPSGroundSpeed=116,
            GPSAltitudeMSL=3500)
# The value cell next to the GPS label on the routed home page
TILE = """(() => {
    const row = [...document.querySelectorAll('[ui-view] .aircraft-item-container-right > div')]
        .find(r => r.querySelector('.aircraft-item')?.textContent.trim() == 'GPS');
    const value = row && row.querySelector('.aircraft-item-value');
    return value ? [value.textContent.trim(), getComputedStyle(value).backgroundColor] : null;
})()"""
RED = "rgb(255, 0, 0)"
GREEN = "rgb(0, 124, 0)"


def push(d, seconds, situation, status):
    d.srv.status.update(status)
    for _ in range(int(seconds / 0.4)):
        d.srv.push_situation(**dict(BASE, **situation))
        d.srv.push("/status", d.srv.status)
        d.page.pump(0.4)


def main():
    res = Result()
    sats = dict(GPS_satellites_tracked=14, GPS_satellites_seen=9, GPS_satellites_locked=7)
    with Display(window="1024,600", situation=dict(BASE, GPSFixQuality=0, GPSFixMode=0)) as d:
        d.show("aircraft")
        cases = [
            ("no fix", dict(GPSFixQuality=0, GPSFixMode=0), RED),
            ("GGA fix, GSA says 2D", dict(GPSFixQuality=1, GPSFixMode=2), RED),
            ("dead reckoning", dict(GPSFixQuality=6, GPSFixMode=3), RED),
            ("3D fix", dict(GPSFixQuality=1, GPSFixMode=3), GREEN),
            ("3D fix + SBAS", dict(GPSFixQuality=2, GPSFixMode=3), GREEN),
            ("GGA fix, no GSA yet", dict(GPSFixQuality=1, GPSFixMode=0), GREEN),
            ("fix lost again", dict(GPSFixQuality=0, GPSFixMode=3), RED),
        ]
        for name, situation, colour in cases:
            push(d, 1.2, situation, sats)
            tile = d.page.eval(TILE)
            res.check(tile is not None and tile[1] == colour, "%s: tile %s" % (name, "red" if colour == RED else "green"), tile)
        res.check(tile is not None and tile[0] == "14/9", "the tile shows tracked/seen", tile)
        push(d, 1.2, dict(GPSFixQuality=1, GPSFixMode=3), dict(GPS_satellites_tracked=21, GPS_satellites_seen=12))
        tile = d.page.eval(TILE)
        res.check(tile is not None and tile[0] == "21/12", "and follows the status", tile)
        errors = d.js_errors()
        res.check(not errors, "no JS error", errors[:3])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
