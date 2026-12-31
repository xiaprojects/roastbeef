"""The time to waypoints and airfields, on the Autopilot and Airfields pages (#280).

Until 2026-12-30 nautical miles were multiplied by 1.852 and divided by knots: every time was
1.852 times too long, 90 minutes for a route of 49, while the bottom bar was right.

- the route: each leg and the total, with the route and the times of the issue;
- the airfields of both pages: the minutes agree with the distance in the same row;
- the destination and the bottom bar give the same time;
- before a ground speed above 10 kt is known the times are those of 108 kt (200 km/h).
"""

import datetime
import sys

import keypadtest as kt
from plates import Result

# Issue #280: the aircraft at 48.42, 11.22 with 98 kt
POSITION = dict(GPSLatitude=48.42, GPSLongitude=11.22, GPSFixQuality=1, GPSTrueCourse=0)
SPEED = 98
LEGS = [(48.35, 11.10, 4), (48.55, 11.45, 11), (48.80, 11.40, 9), (48.95, 11.05, 10), (48.60, 10.80, 14)]
TOTAL_MINUTES, TOTAL_NM = 49, 79.6

AUTOPILOT = "[ui-view] tr[id^=line_0_]"
SCOPE = "angular.element(document.querySelector('%s')).scope()"
# [minutes, NM] of each row as the page shows them
CELLS = "[...document.querySelectorAll('%s')].map(e => [2, 3].map(i => parseFloat(e.cells[i].textContent)))"
FIELDS = "[...document.querySelectorAll('[ui-view] tr[id^=line_0_]')].map(e => e.cells[3].textContent.trim().split('/').map(parseFloat))"


def setup(d):
    d.srv.route = [{"Lat": lat, "Lon": lon, "Ele": 1500, "Status": 0, "Cmt": "WP%d" % n}
                   for n, (lat, lon, _) in enumerate(LEGS)]


def push(d, speed, times=4):
    for _ in range(times):
        d.srv.push_situation(GPSGroundSpeed=speed, **POSITION)
        d.page.pump(0.4)


def show(d, plate, speed):
    """The page entered with a situation at this speed already received."""
    d.show("emsegt", None)
    d.srv.wait_for_client("/situation", timeout=10)
    push(d, speed)
    d.show(plate, None)
    d.srv.wait_for_client("/situation", timeout=10)
    for _ in range(20):    # the airfields page fills its list from the situations that come
        push(d, speed, 1)
        if d.page.eval("document.querySelectorAll('%s').length > 3" % AUTOPILOT):
            break
    push(d, speed)


def agree(rows, speed):
    """The rows whose minutes are not those of their distance (shown with one decimal) at speed."""
    return [r for r in rows if abs(r[0] - r[1] * 60 / speed) > 0.6]


# Covers: RB-HLR-NAV-070
def check_route(d, res, legs, total, label):
    d.page.eval(SCOPE % AUTOPILOT + ".$root.$$phase || " + SCOPE % AUTOPILOT + ".reindex()")
    d.page.eval(SCOPE % AUTOPILOT + ".$apply()")
    rows = d.page.eval(CELLS % AUTOPILOT)
    res.check([r[0] for r in rows] == legs, "%s: the legs take %s minutes" % (label, legs), rows)
    route = d.page.eval("(r => [r.time, r.dist])(" + SCOPE % AUTOPILOT + ".gpx.routes[0])")
    res.check(round(route[0]) == total and round(route[1], 1) == TOTAL_NM,
              "%s: the route takes %d minutes for %.1f NM" % (label, total, TOTAL_NM), route)


def main():
    res = Result()
    d = kt.boot(setup=setup)
    try:
        # On the ground first: no speed above 10 kt was ever seen
        show(d, "autopilot", 0)
        check_route(d, res, [4, 10, 8, 9, 13], 44, "on the ground, 108 kt")
        show(d, "airfields", 0)
        rows = d.page.eval(FIELDS)
        res.check(len(rows) > 3 and not agree(rows, 108), "airfields page, on the ground: %d times of 108 kt" % len(rows),
                  agree(rows, 108)[:3] or rows[:3])

        show(d, "autopilot", SPEED)
        check_route(d, res, [m for _, _, m in LEGS], TOTAL_MINUTES, "98 kt")
        rows = d.page.eval(CELLS % "[ui-view] tr[id^=airfield_]")
        res.check(len(rows) > 3 and not agree(rows, SPEED), "autopilot page: the times of %d airfields" % len(rows),
                  agree(rows, SPEED)[:3] or rows[:3])
        # The destination of the page (calcRouting) and the bottom bar, for the same leg
        ete, bar, nm = d.page.eval("""(() => {
            const to = %s.calcRouting(0, 0, 0, 48.42, 11.22, 49.42, 11.22);
            const now = Date.UTC(2026, 0, 1, 12, 0, 0);
            return [to.ete, bottomBarEta({ Active: true, GPRMB: { Status: 'A', Knots: %d, Distance: to.dist } }, now), to.dist];
        })()""" % (SCOPE % AUTOPILOT, SPEED))
        minutes = nm * 60 / SPEED
        want = (datetime.datetime(2026, 1, 1, 12) + datetime.timedelta(minutes=minutes)).strftime("%H:%M")
        res.check(ete == "00:%02d" % round(minutes) and bar == want,
                  "the destination and the bottom bar agree: %.0f minutes for %.1f NM" % (minutes, nm), (ete, bar, want))

        show(d, "airfields", SPEED)
        rows = d.page.eval(FIELDS)
        res.check(len(rows) > 3 and not agree(rows, SPEED), "airfields page: the times of %d airfields" % len(rows),
                  agree(rows, SPEED)[:3] or rows[:3])
        res.check(not kt.errors(d, "airfields"), "no JS error", kt.errors(d, "airfields")[:3])
    finally:
        kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
