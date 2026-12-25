"""The calibration on the magnetometer addon (addons/js/magnetometer.js).

The daemon decides (POST /magnetometer/calibrate, main/magcalibration.go): the page asks for
start, store, cancel, autocal-on and autocal-off, draws the state the situation feed gives and
shows the reason of a refusal. Without a magnetic heading the readout is "---" in red under a
red X. The fixture answers as the daemon does and the situation is sent by the test.

DISCOVER AXES (POST /magnetometer/swing, main/magswing.go): the page leads through the four
points, shows what the daemon says and stores only with APPLY. `Swing` stands in for the daemon.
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
REFUSED = "not stored: the movement does not show every axis: make one full circle level, one banked 45 deg to the right and one to the left"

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


SWING = """(function(){
  var v = document.querySelector('[ui-view] .addonMagView'), t = (s) => { var e = v.querySelector(s); return e ? e.textContent.trim() : null; };
  return JSON.stringify({
    open: !!v.querySelector('.addonMagSwing'), step: t('.addonMagSwingStep'), help: t('.addonMagSwingHelp'),
    reason: t('.addonMagSwingReason'), heading: t('.addonMagHeading'), hint: t('.addonMagLabelBottom'),
    points: Array.from(v.querySelectorAll('.addonMagSwingPoint')).map(e => e.textContent.replace(/\\s+/g, ' ').trim()),
    buttons: Array.from(v.querySelectorAll('.addonMagButton')).map(e => e.textContent.trim())
  });
})()"""
# The corners of the discovery's texts outside the glass (the circle on a square panel) or under the toolbar
OUTSIDE = """(function(round){
  var bar = document.querySelector('[ui-view] .addonMagToolbar').getBoundingClientRect(), out = [];
  document.querySelectorAll('[ui-view] .addonMagSwingStep, [ui-view] .addonMagSwingHelp, [ui-view] .addonMagSwingPoint, [ui-view] .addonMagSwingReason').forEach(e => {
    var range = document.createRange(); range.selectNodeContents(e);
    Array.from(range.getClientRects()).forEach(b => [[b.left, b.top], [b.right, b.top], [b.left, b.bottom], [b.right, b.bottom]].forEach(c => {
      var off = round ? Math.hypot(c[0] - innerWidth / 2, c[1] - innerHeight / 2) > innerWidth / 2 : c[0] < 0 || c[1] < 0 || c[0] > innerWidth || c[1] > innerHeight;
      if (off || c[1] > bar.top + 1) { out.push(e.className + ' ' + c.map(Math.round)); }
    }));
  });
  return out.slice(0, 4);
})(%s)"""
# The same for the hint, which is under the toolbar on a wide panel
HINT_OUTSIDE = OUTSIDE.replace("[ui-view] .addonMagSwingStep, ", "[ui-view] .addonMagLabelBottom, ").replace("|| c[1] > bar.top + 1", "")
TOO_FEW = "not started: the magnetometer is not calibrated"
SHORT_TURN = "east: turned 40\u00b0 since the last point, 90\u00b0 right needed"


class Swing:
    """The daemon's side of a discovery, with its refusals set by the test."""
    NAMES = ("north", "east", "south", "west")

    def __init__(self, d):
        self.d, self.log, self.refuse = d, [], ""
        self.reset(False)
        d.srv.post_rest["/magnetometer/swing"] = self.post

    def reset(self, active):
        self.active, self.taken, self.result, self.reason, self.turned, self.holding = active, 0, None, "", 0, False
        self.publish()

    def publish(self):
        state = {"Active": self.active, "Holding": self.holding, "Turned": self.turned, "Result": self.result, "Reason": self.reason,
                 "Next": self.NAMES[self.taken] if self.active and self.taken < 4 else "",
                 "Points": [{"Name": n, "Taken": i < self.taken, "Pitch": 0, "Roll": 0, "Turn": 0} for i, n in enumerate(self.NAMES)]}
        self.d.srv.rest["/magnetometer/swing"] = state
        return state

    def post(self, body):
        action = json.loads(body)["Action"]
        self.log.append(action)
        if self.refuse:
            self.reason, self.refuse = self.refuse, ""
            self.publish()
            return self.reason, 409
        self.reason = ""
        if action in ("start", "cancel", "apply"):
            self.reset(action == "start")
        elif action == "mark":
            self.taken += 1
            self.turned = 0
        elif action == "finish":
            self.result = {"Rows": [[0, 1, 0], [-1, 0, 0], [0, 0, 1]], "SkewDeg": -4.2, "DipDeg": 60.4,
                           "Deviation": [1.2, -2.6, 0.1, 1.4], "ErrDeg": 2.6}
        return self.publish(), 200


def swing(d, settle=0.8):
    """What the discovery view shows, after the page asked for the state again."""
    d.page.pump(settle)
    return json.loads(d.page.eval(SWING))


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


# Covers: RB-HLR-HDG-140
def check_discovery(d, res):
    """DISCOVER AXES: the four points, a refusal, the result, APPLY, CANCEL and a running one."""
    ready(d)
    sw = Swing(d)
    feed(d, 123.4, FULL)
    sw.refuse = TOO_FEW
    press(d, "DISCOVER AXES")
    s = swing(d)
    res.check(not s["open"] and s["hint"] == TOO_FEW, "a start refused: the reason, and the view stays closed", s)

    press(d, "DISCOVER AXES")
    s = swing(d)
    res.check(s["open"] and s["step"] == "Point to magnetic north" and s["points"] == ["N-", "E-", "S-", "W-"],
              "started: asks for magnetic north", s)
    res.check(s["buttons"] == ["MARK NORTH", "START AGAIN", "CANCEL"], "with its own buttons only", s["buttons"])
    feed_heading = json.loads(d.page.eval(SWING))["heading"]
    res.check(feed_heading is None, "no magnetic heading meanwhile: it uses the old axes", feed_heading)

    press(d, "MARK NORTH")
    sw.turned = 40.4
    sw.publish()
    s = swing(d)
    res.check(s["points"][0] == "NOK" and s["step"] == "Point to magnetic east" and "turned 40\u00b0 right" in s["help"],
              "north taken: asks for east and counts the turn", s)
    sw.turned = -30
    sw.publish()
    s = swing(d)
    res.check("turned 30\u00b0 LEFT" in s["help"], "a turn the wrong way is said", s["help"])
    sw.refuse = SHORT_TURN
    press(d, "MARK EAST")
    s = swing(d)
    res.check(s["reason"] == SHORT_TURN and "MARK EAST" in s["buttons"], "a point refused: the reason, and it can be taken again", s)
    sw.holding = True
    sw.publish()
    s = swing(d)
    res.check(s["step"] == "Hold still" and "HOLD STILL" in s["buttons"], "a point being taken elsewhere: hold still", s)
    sw.holding = False
    sw.publish()
    s = swing(d)
    res.check("MARK EAST" in s["buttons"], "and when it is over the button is back", s["buttons"])

    press(d, "MARK EAST")
    s = swing(d)
    res.check(s["reason"] is None and "FINISH" in s["buttons"] and "APPLY" not in s["buttons"], "two points are enough to finish", s)
    press(d, "MARK SOUTH")
    press(d, "MARK WEST")
    s = swing(d)
    res.check(sw.log[-2:] == ["mark", "finish"], "the fourth point finishes by itself", sw.log)
    res.check(s["points"] == ["N+1\u00b0", "E\u22123\u00b0", "S0\u00b0", "W+1\u00b0"] and "largest error 3\u00b0" in s["help"]
              and "until APPLY" in s["help"], "the result: the error of each point, nothing stored yet", s)
    res.check(s["buttons"] == ["APPLY", "START AGAIN", "CANCEL"] and "apply" not in sw.log, "stored only with APPLY", s["buttons"])
    d.shot("magnetometer-discovery-result")
    press(d, "APPLY")
    s = swing(d)
    res.check(sw.log[-1] == "apply" and not s["open"] and "check the heading" in s["hint"] and s["heading"] is not None,
              "APPLY stores, closes and asks for a compass check", s)

    # Left and entered again, the discovery goes on: the daemon has it
    press(d, "DISCOVER AXES")
    press(d, "MARK NORTH")
    d.show("emsegt", None)
    asked = len(sw.log)
    ready(d, 3)
    s = swing(d)
    res.check(s["open"] and s["step"] == "Point to magnetic east" and len(sw.log) == asked, "a running discovery is taken up again", s)
    sw.active, sw.reason = False, "ended: the calibration changed"
    sw.publish()
    s = swing(d)
    res.check(s["reason"] == sw.reason and s["buttons"] == ["START AGAIN", "CANCEL"], "one the daemon ended says why", s)
    press(d, "CANCEL")
    s = swing(d)
    res.check(sw.log[-1] == "cancel" and not s["open"] and "as before" in s["hint"], "CANCEL goes back, the axes as before", s)
    res.check(not kt.errors(d, "magnetometer"), "no JS error in the discovery", kt.errors(d, "magnetometer")[:3])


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
        check_discovery(d, res)
    finally:
        kt.close(d)
    for width, height in kt.PANELS:
        d = kt.boot((width, height), setup)
        try:
            ready(d)
            feed(d, INVALID, dict(EMPTY, Calibrating=True))
            kt.check_glass(d, res, "magnetometer collecting", width, height)
            d.shot("magnetometer-collecting-%dx%d" % (width, height))
            press(d, "STOP & STORE")
            s = feed(d, INVALID, dict(EMPTY, Calibrating=True))
            out = d.page.eval(HINT_OUTSIDE % json.dumps(width == height))
            res.check(s["hint"] == REFUSED and out == [], "refused %dx%d: the reason is on the glass" % (width, height), (s["hint"], out))
            d.shot("magnetometer-refused-%dx%d" % (width, height))
            feed(d, 100, FULL)
            sw = Swing(d)
            press(d, "DISCOVER AXES")
            press(d, "MARK NORTH")
            press(d, "MARK EAST")
            sw.reason = SHORT_TURN.replace("east", "south")
            sw.publish()
            d.page.pump(0.8)
            kt.check_glass(d, res, "magnetometer discovery", width, height)
            out = d.page.eval(OUTSIDE % json.dumps(width == height))
            res.check(out == [], "discovery %dx%d: its text is on the glass, clear of the buttons" % (width, height), out)
            d.shot("magnetometer-discovery-%dx%d" % (width, height))
        finally:
            kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
