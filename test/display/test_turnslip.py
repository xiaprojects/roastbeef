"""Turn & Slip plate: the turn coordinator's wing against the "2 MIN." mark.

Standard rate (3 deg/s) puts the wing on the 2 MIN mark of TurnSlip.png, which
was measured from the artwork at 18.8 deg about the airplane's pivot. The scale
is linear and pegs at twice standard rate; an unknown or Invalid turn rate
(3276.7) leaves the wings level. The wing follows the turn rate on its own:
the slip stays constant through the whole run, which the old plate ignored
(it redrew only when the slip changed). The pivot is the dial's own centre,
54.27 % down the face (260.5 of 480 px), so level wings sit on the level marks.
"""

import math
import sys
import time

from plates import Display, Result

MARK = 18.8   # deg, TurnSlip.png's 2 MIN mark about the pivot

ANGLE = """(() => {
    const el = document.querySelector('[ui-view] .turnslip-aircraft');
    if (!el) return null;
    const m = getComputedStyle(el).transform;
    if (!m || m === 'none') return 0;
    const v = m.match(/matrix\\(([^)]+)\\)/)[1].split(',').map(Number);
    return Math.atan2(v[1], v[0]) * 180 / Math.PI;
})()"""

PIVOT = """(() => {
    const face = document.querySelector('[ui-view] .turnslip').getBoundingClientRect();
    const el = document.querySelector('[ui-view] .turnslip-aircraft');
    const t = el.style.transform; el.style.transform = 'none';
    const r = el.getBoundingClientRect(); el.style.transform = t;
    return [(r.left + r.width / 2 - face.left) / face.width,
            (r.top + r.height / 2 - face.top) / face.height];
})()"""


def main():
    res = Result()
    with Display() as d:
        d.show("turnslip", "[ui-view] .turnslip-aircraft")

        x, y = d.page.eval(PIVOT)
        res.check(abs(x - 0.5) < 0.002 and abs(y - 0.5427) < 0.002,
                  "airplane pivot on the dial's centre (50 %, 54.27 %)",
                  "%.4f, %.4f" % (x, y))

        for rate, want, what in [
            (3.0, MARK, "standard rate right on the 2 MIN mark"),
            (0.0, 0.0, "no turn: wings level"),
            (-3.0, -MARK, "standard rate left on the 2 MIN mark"),
            (1.5, MARK / 2, "half standard rate: half way"),
            (6.0, 2 * MARK, "twice standard rate"),
            (10.0, 2 * MARK, "pegged at twice standard rate (right)"),
            (-10.0, -2 * MARK, "pegged at twice standard rate (left)"),
            (3276.7, 0.0, "Invalid turn rate: wings level"),
        ]:
            # servicesituation.js passes a change of the turn rate alone once a second: keep
            # sending, as the daemon does, until it is drawn
            deadline = time.time() + 5
            got = None
            while (got is None or abs(got - want) >= 0.05) and time.time() < deadline:
                d.fly(frames=2, interval=0.2, AHRSTurnRate=rate, AHRSSlipSkid=1.0)
                got = d.page.eval(ANGLE)
            res.check(got is not None and abs(got - want) < 0.05,
                      "%s (%g deg/s)" % (what, rate),
                      "rotated %s deg, want %.2f" % (got, want))
            if rate == 3.0:
                d.shot("turnslip_standard_right")

        errs = d.js_errors()
        res.check(not errs, "no JS errors on the turn & slip plate", errs[:1])

    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
