"""The selected altitude (altitude bug) on the attitude plate.

docs/tech-debt/voice-alerts.md step 4b: the pilot sets an altitude the ALTSEL callout of
main/callouts.go compares with the indicated altitude. The plate (SixPackInstrumentAttitude in
plates/js/SixPackInstruments.js) shows it as a magenta bug on the altitude tape and as a
value above the tape; services/servicesituation.js keeps it on the daemon's float bridge
as selected_altitude_ft (0 = off), so every display shows the same one.

    knob    PREV / NEXT -100 / +100 ft, TAP on at the present altitude, or off
    touch   - and + beside the value, the value itself as TAP
    bridge  a change is posted once the knob stops; a value another display posts shows
    bug     on the tape's scale, 0.3cqmin a foot; parked hollow at 30cqmin past the scale
    reach   the three controls can be pressed at every panel size (clear of the east
            FAB, which covers 35 to 60 % of the height) and are on the round panel's glass
    sixpack the ball inside the six-pack has none of it, and the knob leaves it alone

Real key presses go through services/servicekeypad.js ("1" PREV, "2" TAP, "3" NEXT).
"""

import json
import math
import sys

from plates import Display, Result

PREV, TAP, NEXT = "1", "2", "3"
PX = 4
PANELS = [(480, 480), (800, 480), (1024, 600), (1280, 800), (1920, 1080)]
ROUND_RADIUS = 240

# 3500 ft on 1013.25 (AUTO QNH with the GPS altitude equal to the baro one)
LEVEL = {"GPSFixQuality": 2, "GPSLatitude": 44.88, "GPSLongitude": 10.0,
         "GPSAltitudeMSL": 3500.0, "BaroPressureAltitude": 3500.0, "BaroSourceType": 1,
         "AHRSPitch": 0.0, "AHRSRoll": 0.0, "GPSTrueCourse": 100.0, "GPSGroundSpeed": 100.0,
         "GPSVerticalSpeed": 0.0, "BaroVerticalSpeed": 0.0, "IndicatedAirSpeed": 100.0}

READ = """(() => {
    const v = document.querySelector('[ui-view] #attitude-selalt-value');
    if (!v) return null;
    const b = document.querySelector('[ui-view] .attitude-selalt-bug');
    const plate = document.querySelector('[ui-view] .attitude-rollpitch').getBoundingClientRect();
    const cqmin = document.querySelector('[ui-view] .attitude-left-bar-slider').offsetHeight / 6;
    let bug = null;
    if (b) {
        const r = b.getBoundingClientRect();
        bug = {mid: r.top + r.height / 2, parked: b.classList.contains('attitude-selalt-bug-parked')};
    }
    return {text: v.textContent.trim(), off: v.classList.contains('attitude-selalt-off'),
            bug: bug, pointer: plate.top + plate.height / 2, cqmin: cqmin};
})()"""

CONTROLS = """[...document.querySelectorAll('[ui-view] .attitude-selalt > div')].map(e => {
    const r = e.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2;
    return {id: e.id, left: r.left, top: r.top, right: r.right, bottom: r.bottom,
            reached: document.elementFromPoint(x, y) === e};
})"""

BRIDGE = """dispatchEvent(new CustomEvent("BridgeUpdated", {detail: %s}))"""


def fly(d, seq, frames=4):
    d.fly(frames=frames, interval=0.3, **dict(LEVEL, TestSeq=seq))
    d.page.wait("window.situation.TestSeq === %d" % seq, timeout=10, label="frame %d" % seq)
    d.page.pump(0.8)  # the tape eases over 1 s, the bug over 0.3 s


def read(d):
    d.page.pump(0.5)
    return d.page.eval(READ)


def posts(d, since):
    """selected_altitude_ft values posted to the bridge since index `since`."""
    out = []
    for path, body in d.srv.posted[since:]:
        if path == "/bridge/float":
            try:
                v = json.loads(body)
            except ValueError:
                continue
            if "selected_altitude_ft" in v:
                out.append(v["selected_altitude_ft"])
    return out


def check_knob(d, res):
    s = read(d)
    res.check(s and s["text"] == "----" and s["off"] and s["bug"] is None,
              "starts off: ---- in grey, no bug", s)
    n = len(d.srv.posted)
    d.key(TAP)
    s = read(d)
    res.check(s["text"] == "3500" and not s["off"], "TAP: on at the present altitude", s)
    res.check(posts(d, n) == [3500], "posted to the bridge as selected_altitude_ft", posts(d, n))
    if s["bug"]:
        res.check(abs(s["bug"]["mid"] - s["pointer"]) <= PX and not s["bug"]["parked"],
                  "the bug sits on the pointer line, filled", s["bug"])
    else:
        res.check(False, "the bug is drawn")

    n = len(d.srv.posted)
    for _ in range(3):
        d.key(NEXT, settle=0.05)
    s = read(d)
    res.check(s["text"] == "3800", "NEXT three times: 3800", s["text"])
    res.check(posts(d, n) == [3800], "a fast knob posts only where it stops", posts(d, n))
    res.check(s["bug"] and s["bug"]["parked"]
              and abs((s["pointer"] - s["bug"]["mid"]) - 30 * s["cqmin"]) <= PX,
              "300 ft above, off the tape: parked hollow at the top end", s["bug"])

    d.key(PREV)
    s = read(d)
    res.check(s["text"] == "3700", "PREV: 3700", s["text"])
    for _ in range(2):
        d.key(PREV, settle=0.05)
    d.key(PREV)
    s = read(d)
    res.check(s["text"] == "3400", "PREV three more: 3400", s["text"])
    if s["bug"]:
        res.check(not s["bug"]["parked"]
                  and abs((s["bug"]["mid"] - s["pointer"]) - 100 * 0.3 * s["cqmin"]) <= PX,
                  "100 ft below: on the tape, 30cqmin under the pointer", s["bug"])

    n = len(d.srv.posted)
    d.key(TAP)
    s = read(d)
    res.check(s["text"] == "----" and s["bug"] is None, "TAP again: off", s)
    res.check(posts(d, n) == [0], "off is posted as 0", posts(d, n))


def check_touch(d, res):
    n = len(d.srv.posted)
    d.click_expr("selAltTap()")
    d.page.pump(0.2)
    d.click_expr("selAltStep(1)")
    d.page.pump(0.2)
    d.click_expr("selAltStep(1)")
    s = read(d)
    res.check(s["text"] == "3700", "touch: the value sets 3500, + twice 3700", s["text"])
    d.click_expr("selAltStep(-1)")
    s = read(d)
    res.check(s["text"] == "3600", "touch: - gives 3600", s["text"])
    res.check(posts(d, n)[-1:] == [3600], "the last value is posted", posts(d, n))


def check_other_display(d, res):
    d.page.eval(BRIDGE % json.dumps({"qnh": 1013.25, "selected_altitude_ft": 5000}))
    fly(d, 30, frames=2)
    s = read(d)
    res.check(s["text"] == "5000", "a value another display posts shows here", s["text"])
    d.page.eval(BRIDGE % json.dumps({"qnh": 1013.25}))
    fly(d, 31, frames=2)
    s = read(d)
    res.check(s["text"] == "----", "gone from the bridge: off", s["text"])


def check_reachable(res):
    for width, height in PANELS:
        with Display() as d:
            d.page.send("Emulation.setDeviceMetricsOverride", width=width, height=height,
                        deviceScaleFactor=1, mobile=False)
            d.page.goto(d.srv.url + "/RB-01/index.html#/attitude")
            d.page.wait("!!document.querySelector('#attitude-selalt-value')", timeout=25, label="plate")
            fly(d, 1)
            for c in d.page.eval(CONTROLS):
                label = "%dx%d %s" % (width, height, c["id"].replace("attitude-selalt-", ""))
                res.check(c["reached"], "%-24s can be pressed" % label)
                if width == height:
                    far = max(math.hypot(x - width / 2, y - height / 2)
                              for x in (c["left"], c["right"]) for y in (c["top"], c["bottom"]))
                    res.check(far <= ROUND_RADIUS, "%-24s is on the glass" % label,
                              "%.0f px from the centre" % far)
            if width in (480, 1024):
                d.key(TAP)
                d.key(NEXT)
                d.page.pump(0.6)
                d.shot("selected_altitude_%dx%d" % (width, height))


def main():
    res = Result()
    with Display() as d:
        d.show("attitude", "#attitude-rollpitch")
        fly(d, 1)
        check_knob(d, res)
        check_touch(d, res)
        check_other_display(d, res)

        d.show("sixpack", None)
        fly(d, 40, frames=2)
        n = len(d.srv.posted)
        for key in (PREV, TAP, NEXT):
            d.key(key, settle=0.1)
        d.page.pump(0.5)
        res.check(d.page.eval("document.querySelectorAll('.attitude-selalt, .attitude-selalt-bug').length") == 0,
                  "no selected altitude on the six-pack ball")
        res.check(posts(d, n) == [], "the knob on the six-pack sets nothing", posts(d, n))

        errs = d.js_errors()
        res.check(not errs, "no JS errors", errs[:1])
    check_reachable(res)

    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
