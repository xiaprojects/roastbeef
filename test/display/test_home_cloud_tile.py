#!/usr/bin/env python3
"""The home page's Cloud tile: MANUAL in orange while flight logs do not upload by themselves.

CloudUpload_Auto off (Settings > Cloud > Upload New Flights, main/cloudflights.go) gives every
new flight log a .noupload marker, so the pilot picks which flights go to RB-Cloud. The tile
then reads MANUAL on orange whatever the uploader reports; with it on, the tile follows the
uploader's clouduploaded count: OK on green, OFFLINE on red.
"""

import sys

from plates import Display, Result

# The value cell next to the Cloud label on the routed home page
TILE = """(() => {
    const row = [...document.querySelectorAll('[ui-view] .aircraft-item-container-right > div')]
        .find(r => r.querySelector('.aircraft-item')?.textContent.trim() == 'Cloud');
    const value = row && row.querySelector('.aircraft-item-value');
    return value ? [value.textContent.trim(), getComputedStyle(value).backgroundColor] : null;
})()"""
RED = "rgb(255, 0, 0)"
GREEN = "rgb(0, 124, 0)"
ORANGE = "rgb(255, 124, 0)"


def run(res, auto, cases):
    with Display(window="1024,600") as d:
        d.srv.settings["CloudUpload_Auto"] = auto     # read by the home page when it opens
        d.show("aircraft")
        d.page.pump(0.6)
        for name, uploaded, want in cases:
            if uploaded is not None:
                d.srv.push("/ems", {"clouduploaded": uploaded})
                d.page.pump(0.6)
            tile = d.page.eval(TILE)
            res.check(tile == want, "auto %s, %s: %s" % ("on" if auto else "off", name, want[0]), tile)
        errors = d.js_errors()
        res.check(not errors, "no JS error", errors[:3])


def main():
    res = Result()
    run(res, True, [
        ("nothing reported yet", None, ["OFFLINE", RED]),
        ("uploaded", 3, ["OK", GREEN]),
        ("nothing uploaded", 0, ["OFFLINE", RED]),
    ])
    run(res, False, [
        ("nothing reported yet", None, ["MANUAL", ORANGE]),
        ("uploaded", 3, ["MANUAL", ORANGE]),
        ("nothing uploaded", 0, ["MANUAL", ORANGE]),
    ])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
