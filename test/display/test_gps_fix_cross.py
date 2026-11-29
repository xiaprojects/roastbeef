#!/usr/bin/env python3
"""The NO GPS FIX cross goes as soon as the fix comes, without changing page.

On the 2026-11-28 flight the cross stayed up after the fix and went only when the pilot
changed page. The six-pack's instruments are embedded copies fed by the page through
pointer.updateSituation(), and only the routed copy's own listener set gpsNoFix, so they
kept the cross of a boot without a fix. Also hardened: radar.js set gpsNoFix without
starting a digest, and hsi.js skipped its digest whenever one was running. Each plate is
opened without a fix, then the fix comes with nothing else happening on the page: every
cross must be gone within 2 s, and come back when the fix is lost.
"""

import sys

from plates import Display, Result

BASE = dict(GPSLatitude=43.248316, GPSLongitude=12.268159, GPSTrueCourse=358.1, GPSGroundSpeed=116,
            GPSAltitudeMSL=3500)
# The NO GPS FIX labels on the routed plate (an ATTITUDE FAIL one has the same class)
CROSSES = """[...document.querySelectorAll('[ui-view] .attitude-fail-label')]
    .filter(e => e.textContent.trim() == 'NO GPS FIX' && e.getClientRects().length).length"""
PLATES = ["sixpack", "attitude", "radar", "hsi", "map"]


def push(d, fix, seconds):
    for _ in range(int(seconds / 0.4)):
        d.srv.push_situation(**dict(BASE, GPSFixQuality=fix))
        d.page.pump(0.4)


def main():
    res = Result()
    for plate in PLATES:
        with Display(window="1024,600", situation=dict(BASE, GPSFixQuality=0)) as d:
            d.show(plate)
            push(d, 0, 2)
            up = d.page.eval(CROSSES)
            res.check(up > 0, "%s: the cross is up without a fix" % plate, up)
            push(d, 1, 2)
            left = d.page.eval(CROSSES)
            res.check(left == 0, "%s: and gone within 2 s of the fix, on the same page" % plate, left)
            push(d, 0, 2)
            res.check(d.page.eval(CROSSES) == up, "%s: and back when the fix is lost" % plate)
            errors = d.js_errors()
            res.check(not errors, "%s: no JS error" % plate, errors[:3])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
