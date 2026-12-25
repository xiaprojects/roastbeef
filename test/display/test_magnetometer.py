"""The calibration on the magnetometer addon (addons/js/magnetometer.js).

The daemon decides (POST /magnetometer/calibrate, main/magcalibration.go): the page asks for
start, store, cancel, autocal-on and autocal-off, draws the state the situation feed gives and
shows the reason of a refusal. Without a magnetic heading the readout is "---" in red under a
red X. The fixture answers as the daemon does and the situation is sent by the test.
"""

import json
import sys
import time

import keypadtest as kt
from plates import Result
from test_keypad_magnetometer import ready, setup as addon

INVALID = 3276.7
FULL = {"MagMinX": -40, "MagMaxX": 50, "MagMinY": -40, "MagMaxY": 50, "MagMinZ": -40, "MagMaxZ": 50,
        "X": 20, "Y": -15, "Z": 40, "Heading": 0, "Offset": 3, "Calibrating": False, "AutoCal": False}
EMPTY = dict(FULL, MagMinX=99999, MagMaxX=-99999, MagMinY=99999, MagMaxY=-99999, MagMinZ=99999, MagMaxZ=-99999)
REFUSED = "not stored: axis Z moved too little"

FEED = """(function(){
  if (!window.__real) { window.__real = window.dispatchEvent; window.dispatchEvent = function(e) {
    return e.type == 'SituationUpdated' && !e.__test ? true : window.__real.call(window, e); }; }
  var e = new CustomEvent('SituationUpdated', {detail: Object.assign({}, window.situation, %s)});
  e.__test = true; window.dispatchEvent(e);
  return true;
})()"""

SEEN = """(function(){
  var v = document.querySelector('[ui-view] .addonMagView'), h = v.querySelector('.addonMagHeading');
  return JSON.stringify({
    buttons: Array.from(v.querySelectorAll('.addonMagButton')).map(e => e.textContent.trim()),
    heading: h.textContent.trim(), color: getComputedStyle(h).color,
    cross: h.querySelectorAll('.attitude-fail-x').length,
    hint: v.querySelector('.addonMagLabelBottom').textContent.trim()
  });
})()"""


def feed(d, heading, mag):
    d.page.eval(FEED % json.dumps({"AHRSMagHeading": heading, "Magnetometer": mag}))
    # The page writes its text at 4 Hz
    time.sleep(0.3)
    d.page.eval(FEED % json.dumps({"AHRSMagHeading": heading, "Magnetometer": mag}))
    time.sleep(0.2)
    return json.loads(d.page.eval(SEEN))


def press(d, label):
    d.page.eval("""(function(){ var b = Array.from(document.querySelectorAll('[ui-view] .addonMagButton'))
        .find(e => e.textContent.trim() == %s); b.click(); return true; })()""" % json.dumps(label))
    time.sleep(0.4)


def actions(d):
    return [json.loads(b)["Action"] for p, b in d.srv.posted if p.split("?")[0] == "/magnetometer/calibrate"]


# Covers: RB-HLR-HDG-100, RB-HLR-HDG-110
def check_calibration(d, res):
    """CALIBRATE, STOP & STORE, CANCEL and AUTOCAL, and the heading that is not there meanwhile."""
    ready(d)
    s = feed(d, INVALID, EMPTY)
    res.check(s["heading"].startswith("---") and s["cross"] == 2 and s["color"] == "rgb(255, 0, 0)",
              "no calibration: --- in red under a red X", s)
    res.check("CALIBRATE" in s["buttons"] and "CANCEL" not in s["buttons"], "nothing to cancel yet", s["buttons"])

    # The trap this replaces: AUTOCAL on, and the first button read STOP & STORE
    s = feed(d, 123.4, dict(FULL, AutoCal=True))
    res.check(s["heading"].startswith("123") and s["cross"] == 0, "calibrated: the heading, no X", s)
    res.check("CALIBRATE" in s["buttons"] and "AUTOCAL ON" in s["buttons"] and "STOP & STORE" not in s["buttons"],
              "AUTOCAL on still offers CALIBRATE", s["buttons"])
    press(d, "CALIBRATE")
    res.check(actions(d) == ["start"], "CALIBRATE asks for a start", actions(d))
    s = feed(d, INVALID, dict(EMPTY, Calibrating=True))
    res.check("STOP & STORE" in s["buttons"] and "CANCEL" in s["buttons"]
              and not any(b.startswith("AUTOCAL") for b in s["buttons"]),
              "collecting: STOP & STORE and CANCEL, no AUTOCAL", s["buttons"])
    res.check(s["cross"] == 2 and s["heading"].startswith("---"), "collecting: no heading", s)

    press(d, "STOP & STORE")
    s = feed(d, INVALID, dict(EMPTY, Calibrating=True))
    res.check(s["hint"] == REFUSED, "a refusal shows the daemon's reason", s["hint"])
    press(d, "CANCEL")
    d.swept = True
    press(d, "STOP & STORE")
    s = feed(d, INVALID, dict(EMPTY, Calibrating=True))
    res.check(s["hint"] == "calibration stored", "a good one says so", s["hint"])
    feed(d, 100, FULL)
    press(d, "AUTOCAL OFF")
    feed(d, 100, dict(FULL, AutoCal=True))
    press(d, "AUTOCAL ON")
    res.check(actions(d) == ["start", "store", "cancel", "store", "autocal-on", "autocal-off"],
              "every button asks for its action", actions(d))
    writes = [p for p, _ in d.srv.posted if p.split("?")[0] == "/magnetometer"]
    res.check(writes == [], "and none writes the envelope itself", writes)
    res.check(not kt.errors(d, "magnetometer"), "no JS error", kt.errors(d, "magnetometer")[:3])


def main():
    res = Result()

    def setup(d):
        addon(d)

        def calibrate(body):
            if json.loads(body)["Action"] == "store" and not getattr(d, "swept", False):
                return REFUSED, 409
            return {}, 200
        d.srv.post_rest["/magnetometer/calibrate"] = calibrate

    d = kt.boot(setup=setup)
    try:
        check_calibration(d, res)
    finally:
        kt.close(d)
    for width, height in kt.PANELS:
        d = kt.boot((width, height), setup)
        try:
            ready(d)
            feed(d, INVALID, dict(EMPTY, Calibrating=True))
            kt.check_glass(d, res, "magnetometer collecting", width, height)
            d.shot("magnetometer-collecting-%dx%d" % (width, height))
        finally:
            kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
