#!/usr/bin/env python3
"""The radar page shows the range and the altitude band the daemon filters at.

The daemon sends the radar only the traffic within 1.3 x RadarRange and RadarLimits. Until
2026-12-29 the page opened with 10 NM and 2000 ft whatever was saved, so with 2 NM saved it
claimed 10 NM and the traffic between was missing without a sign (#271).

    saved     every entry shows the saved limits; a change on the page is there on the next entry
    unknown   while /getSettings has not answered, or fails: '---', no traffic, the buttons save
              nothing; it is asked again until it answers
    late      an answer that comes after the daemon's own message or a button changes nothing
"""

import json
import re
import sys
import time

from plates import Display, Result

LABELS = """['.radar-range', '.radar-altband'].map(c =>
    document.querySelector('[ui-view] ' + c).textContent.trim())"""
TARGETS = "document.querySelectorAll('[ui-view] .radar-target').length"
RADAR = "[ui-view] .radar-range"

# Every GET of the settings waits for the test's answer: held[n].ok(data) or held[n].fail()
HOLD = """(() => {
    const http = angular.element(document.body).injector().get('$http'), get = http.get;
    window.held = [];
    http.get = (url, ...more) => !/getSettings/.test(url) ? get(url, ...more) :
        new Promise((ok, fail) => held.push({ok: (data) => ok({data: data}), fail: () => fail({status: 500})}));
})()"""


def labels(d):
    return d.page.eval(LABELS)


def saves(d):
    return [json.loads(body) for path, body in d.srv.posted
            if re.sub("/+", "/", path.split("?")[0]) == "/setSettings"]


def aircraft(d, icao=0x300001):
    """1.2 NM north of own ship, at its altitude."""
    sit = d.srv.situation
    now = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    d.page.pump(1.1)          # the page takes own position once a second
    d.srv.push_situation()
    d.page.pump(0.3)
    own = d.page.eval("angular.element(document.querySelector('%s')).scope().BaroAltitude" % RADAR)
    d.srv.push("/radar", {"Icao_addr": icao, "TargetType": 1, "Position_valid": True, "Tail": "TEST",
                          "Lat": sit["GPSLatitude"] + 0.02, "Lng": sit["GPSLongitude"],
                          "Alt": float(own), "Speed_valid": True, "Speed": 100, "Track": 90,
                          "Vvel": 0, "SignalLevel": -10, "DistanceEstimated": 0, "Distance": 2222,
                          "Timestamp": now, "Last_seen": now, "Last_alt": now})
    d.page.pump(0.5)


# Covers: RB-HLR-TRF-215
def check_saved(d, res):
    d.show("radar", RADAR)
    d.page.pump(0.5)
    res.check(labels(d) == ["2 nm", "±500ft"], "saved 2 NM and 500 ft: the page opens with them", labels(d))
    aircraft(d)
    res.check(d.page.eval(TARGETS) == 1, "traffic at 1.2 NM is drawn", d.page.eval(TARGETS))
    d.page.eval("document.querySelector('[ui-view] .radar-zoomout').click()")
    d.page.pump(0.4)
    res.check(labels(d)[0] == "5 nm" and saves(d)[-1] == {"RadarLimits": 500, "RadarRange": 5},
              "Ra+ changes the page and the daemon", (labels(d), saves(d)[-1:]))
    d.show("speed")
    d.show("radar", RADAR)
    d.page.pump(0.5)
    res.check(labels(d) == ["5 nm", "±500ft"], "and the next entry has the new range", labels(d))


# Covers: RB-HLR-TRF-215
def check_unknown(d, res):
    d.show("speed")
    d.page.eval(HOLD)
    d.show("radar", RADAR)
    d.page.pump(0.3)
    asked = d.page.eval("held.length")
    res.check(asked >= 1 and labels(d) == ["--- nm", "±---ft"], "no answer yet: no limits claimed", (asked, labels(d)))
    aircraft(d)
    res.check(d.page.eval(TARGETS) == 0, "no answer yet: no traffic drawn", d.page.eval(TARGETS))
    before = len(saves(d))
    for b in ("zoomin", "zoomout", "altmore", "altless"):
        d.page.eval("document.querySelector('[ui-view] .radar-%s').click()" % b)
    d.page.pump(0.3)
    res.check(len(saves(d)) == before and labels(d) == ["--- nm", "±---ft"], "no answer yet: the buttons save nothing",
              saves(d)[before:])

    d.page.eval("held.splice(0).forEach(h => h.fail())")
    d.page.pump(1.5)
    res.check(d.page.eval("held.length") == asked and labels(d)[0] == "--- nm", "it failed: asked again, still no limits",
              (d.page.eval("held.length"), labels(d)))
    d.page.eval("held.splice(0).forEach(h => h.ok({}))")
    d.page.pump(1.5)
    res.check(d.page.eval("held.length") == asked and labels(d)[0] == "--- nm", "an answer without the limits: the same",
              (d.page.eval("held.length"), labels(d)))
    d.page.eval("held.splice(0).forEach(h => h.ok({RadarRange: 40, RadarLimits: 50000}))")
    d.page.pump(0.4)
    res.check(labels(d) == ["40 nm", "±50000ft"], "it answered: the limits", labels(d))
    aircraft(d)
    res.check(d.page.eval(TARGETS) == 1, "and the traffic", d.page.eval(TARGETS))


# Covers: RB-HLR-TRF-215
def check_late(d, res):
    d.show("speed")
    d.show("radar", RADAR)
    d.page.pump(0.3)
    d.srv.push("/radar", {"RadarRange": 10, "RadarLimits": 2000})
    d.page.pump(0.3)
    res.check(labels(d) == ["10 nm", "±2000ft"], "the daemon's own message sets the limits first", labels(d))
    d.page.eval("document.querySelector('[ui-view] .radar-zoomout').click()")
    d.page.eval("held.splice(0).forEach(h => h.ok({RadarRange: 2, RadarLimits: 500}))")
    d.page.pump(0.4)
    res.check(labels(d) == ["20 nm", "±2000ft"], "a late answer does not undo the range just pressed", labels(d))

    # Left before the answer: nothing goes on asking
    d.show("speed")
    d.page.eval("held.splice(0)")
    d.show("radar", RADAR)
    d.page.pump(0.3)
    d.show("speed")
    d.page.pump(0.3)
    d.page.eval("held.splice(0).forEach(h => h.fail())")
    d.page.pump(1.5)
    res.check(d.page.eval("held.length") <= 1, "after leaving the page it no longer asks", d.page.eval("held.length"))


def main():
    res = Result()
    d = Display(window="1280,800")
    d.srv.settings["RadarRange"] = 2
    d.srv.settings["RadarLimits"] = 500
    with d:
        d.srv.wait_for_client("/radar")
        check_saved(d, res)
        check_unknown(d, res)
        check_late(d, res)
        res.check(not d.js_errors(), "no JS errors", d.js_errors()[:1])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
