"""What a display tells RB-01, and which messages of the /keypad socket it obeys.

services/servicedisplay.js sends a heartbeat every 10 s and within about 1 s of a change; the
daemon lists it at GET /display (main/displays.go). services/servicekeypad.js asks it whether a
key or a voice command is for this display. docs/tech-debt/connected-displays.md
"""

import json
import os
import sys
import time

import keypadtest as kt
from plates import Result

UI = "angular.element(document.body).scope()"


def frames(d):
    return list(d.srv.heartbeats)


def last(d, wait=1.7):
    d.page.pump(wait)
    return d.srv.heartbeats[-1][1]


def store(d, key, value):
    d.page.eval("localStorage.removeItem('%s')" % key if value is None
                else "localStorage.setItem('%s', '%s')" % (key, value))


# Covers: RB-HLR-DSP-050
def check_heartbeat(d, res):
    d.page.eval("window.location.hash = '#/timers'")
    f = last(d)
    res.check(set(f) == {"type", "id", "name", "width", "height", "audio", "audioAlerts", "page", "panels", "default"},
              "the heartbeat has every field", sorted(f))
    res.check(f["type"] == "heartbeat" and len(f["id"]) == 16 and f["name"] == "", "its id, and no name yet", f)
    res.check([f["width"], f["height"]] == d.page.eval("[window.innerWidth, window.innerHeight]"), "its size", f)
    res.check(f["page"] == "#/timers", "its page, a change is sent at once", f["page"])
    for key, field in (("Display_Audio_Enabled", "audio"), ("Display_Audio_Alerts_Enabled", "audioAlerts")):
        got = []
        for value in ("true", "false"):
            store(d, key, value)
            got.append(last(d)[field])
        res.check(got == [True, False], "%s follows %s" % (field, key), got)
    store(d, "displayName", "primario")
    res.check(last(d)["name"] == "primario", "its name", frames(d)[-1][1]["name"])
    for script, want in (("toggleBar('top')", ["top"]), ("togglePanel('uiSidebarRight')", ["right", "top"]),
                         ("toggleBar('bottom')", ["right", "top", "bottom"]),
                         ("togglePanel('uiSidebarLeft')", ["left", "right", "top", "bottom"])):
        d.page.eval("%s.$apply('%s')" % (UI, script.replace("'", "\\'")))
        got = last(d)
        res.check(got["panels"] == want and got["page"] == "#/timers", "after %s: open panels %s" % (script, want), got)
    for script in ("togglePanel('uiSidebarRight')", "togglePanel('uiSidebarLeft')", "toggleBar('top')", "toggleBar('bottom')"):
        d.page.eval("%s.$apply('%s')" % (UI, script.replace("'", "\\'")))
    res.check(last(d)["panels"] == [], "all closed again", frames(d)[-1][1]["panels"])
    off = last(d)["default"]
    store(d, "displayDefault", "true")
    on = last(d)["default"]
    store(d, "displayDefault", None)
    res.check([off, on, last(d)["default"]] == [False, True, False], "the default for a knob: off until switched on", (off, on))
    known = d.srv.displays()
    res.check(list(known) == [f["id"]], "one id for the whole session", list(known))


# Covers: RB-HLR-DSP-050
def check_period(d, res):
    """With nothing changing, one every 10 s; one timer only, also after a lost socket."""
    d.page.eval("%s.keypadSocket.close()" % UI)
    n = len(frames(d))
    deadline = time.time() + 6
    while len(frames(d)) == n and time.time() < deadline:
        d.page.pump(0.1)
    res.check(len(frames(d)) == n + 1, "a new socket starts with a heartbeat", len(frames(d)) - n)
    d.page.pump(22)
    times = [t for t, _ in frames(d)[n:]]
    gaps = [round(b - a, 1) for a, b in zip(times, times[1:])]
    res.check(len(gaps) == 2 and all(9 <= g <= 11.5 for g in gaps), "then one every 10 s", gaps)


# Covers: RB-HLR-DSP-040, RB-HLR-DSP-070
def check_filter(d, res):
    own = d.srv.heartbeats[-1][1]["id"]

    def obeys(name, start="#/timers", **message):
        store(d, "displayName", name)
        d.page.eval("window.location.hash = %r" % start)
        d.page.pump(0.4)
        d.srv.push("/keypad", dict({"source": "voice", "key": "map", "status": 0}, **message))
        d.page.pump(0.4)
        return d.hash().split("?")[0] == "#/map"

    for name, message, want in (
            (None, {"target": ""}, True), (None, {"target": "secondario"}, True),
            ("primario", {"target": "primario"}, True), ("primario", {"target": "secondario"}, False),
            ("primario", {"target": ""}, True), ("primario", {}, True), ("primario", {"target": "computer"}, False),
            (" Tablet SX", {"target": "tablet sx"}, True),
            ("primario", {"target": "", "targetId": own}, True), ("primario", {"target": "x", "targetId": own}, True),
            ("primario", {"target": "primario", "targetId": "other"}, False),
            (None, {"target": "", "targetId": "other"}, False)):
        got = obeys(name, **message)
        res.check(got == want, "named %r, message %s: %s" % (name, message, "obeyed" if want else "ignored"), got)

    # Nothing of a message for another display reaches the voice page either
    d.page.eval("window.heard = 0; addEventListener('voice', () => window.heard++)")
    obeys("primario", target="primario", targetId="other")
    quiet = d.page.eval("window.heard")
    obeys("primario", target="secondario")
    res.check([quiet, d.page.eval("window.heard")] == [0, 1],
              "the voice event: not for another id, still for another name", (quiet, d.page.eval("window.heard")))
    store(d, "displayName", None)


# Covers: RB-HLR-DSP-120
def check_device_keys(d, res):
    """The keys of a knob on a serial port, as main/displaycmd.go sends them."""
    own = d.srv.heartbeats[-1][1]["id"]

    def press(key, start, wait=0.5, target=own):
        d.page.eval("window.location.hash = %r" % start)
        d.page.pump(0.6)
        d.srv.push("/keypad", {"source": "device", "target": "", "targetId": target, "key": key, "in": "", "out": "", "status": 0})
        d.page.pump(wait)
        return d.hash().split("?")[0]

    for key, page in (("A", "#/"), ("B", "#/radar"), ("C", "#/airfields"), ("D", "#/timers")):
        got = press(key, "#/timers")
        res.check(got == page, "key %s on the timers page: %s" % (key, page), got)
    res.check(press("B", "#/timers", target="other") == "#/timers", "a key for another display does nothing here")
    d.page.eval("window.turned = []; addEventListener('keypad', e => window.turned.push(e.key))")
    for key in "132":
        press(key, "#/timers")
    got = d.page.eval("window.turned")
    res.check(got == ["KEYPAD_MAPPING_PREV", "KEYPAD_MAPPING_NEXT", "KEYPAD_MAPPING_TAP"],
              "left, right and push are those of the USB knob", got)


# Covers: RB-HLR-DSP-150
def check_show(d, res):
    """The 16 screens of $RBCMD,SHOW as words of settings/keypad.json, on a display of each shape."""
    own = d.srv.heartbeats[-1][1]["id"]
    with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "web", "settings", "keypad.json")) as fh:
        keypad = json.load(fh)["keypad"]
    words = ["A", "attitude", "speed", "altimeter", "turnslip", "heading", "variometer", "gmeter", "map", "radar", "timers",
             "checklist", "ems", "synthview", "airfields", "radio"]

    def send(word):
        d.srv.push("/keypad", {"source": "device", "target": "", "targetId": own, "key": word, "in": "", "out": "", "status": 0})
        d.page.pump(0.5)
        return d.hash().split("?")[0]

    for shape, size in (("Landscape", (1024, 600)), ("Portrait", (600, 1024)), ("Square", (480, 480))):
        d.page.send("Emulation.setDeviceMetricsOverride", width=size[0], height=size[1], deviceScaleFactor=1, mobile=False)
        wrong = []
        for word in words:
            d.page.eval("window.location.hash = '#/voice'")
            d.page.pump(0.4)
            want = keypad.get("directKey" + shape, {}).get(word, keypad["directKey"][word])["href"]
            got = send(word)
            if got != want:
                wrong.append((word, got, want))
        res.check(not wrong, "%s: each of the 16 screens opens" % shape, wrong)
    d.page.eval("window.location.hash = '#/timers'")
    d.page.pump(0.4)
    pages = d.page.eval("%s.keypadSettingsNavigation" % UI)
    at = pages.index("#/timers")
    got = [send("a"), send("b")]
    res.check(got == [pages[at - 1], "#/timers"], "the page keys of an RB-12: the page before, the page after", got)


def main():
    res = Result()
    d = kt.boot()
    try:
        d.srv.wait_for_client("/keypad", timeout=10)
        check_heartbeat(d, res)
        check_filter(d, res)
        check_device_keys(d, res)
        check_show(d, res)
        check_period(d, res)
        res.check(not kt.errors(d, "timers"), "no JS error", kt.errors(d, "timers")[:3])
    finally:
        kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
