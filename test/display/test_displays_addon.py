"""The displays addon (#/addons/displays): the connected displays and the remote control.

The list is GET /display, answered here from a table of displays plus this browser's own
heartbeat. Checks each row, the marks (this display, a name used twice, silent, on Settings), the
selection that never moves by itself, each message sent to PUT /remote/voice, the two traps of
docs/tech-debt/connected-displays.md section 6, the knob, and that every control is on the glass
and takes a press at each panel size.
"""

import json
import sys

import keypadtest as kt
from plates import Result

ADDON = {"controller": "DisplaysCtrl", "hash": "/addons/displays", "html": "addons/displays.html",
         "js": "addons/js/displays.js", "name": "displays"}
READY = "[ui-view] .addonDisplaysRow"
ROWS = """[...document.querySelectorAll('[ui-view] .addonDisplaysRow')].map(e => ({
    text: e.textContent.replace(/\\s+/g, ' ').trim(), selected: e.classList.contains('addonDisplaysSelected'),
    silent: e.classList.contains('addonDisplaysSilent')}))"""
ENABLED = """[...document.querySelectorAll('[ui-view] .addonDisplaysKeys [data-keypad]')].map(e => !e.disabled)"""
RESULT = "document.querySelector('[ui-view] .addonDisplaysResult').textContent.trim()"
SCREENS = ["speed", "synthview", "airfields", "autopilot", "timers", "radio", "ems", "checklist", "voice", "map",
           "radar", "altimeter", "turnslip", "attitude", "gmeter", "resources", "heading", "variometer"]


def display(name, page="#/map", age=2000, **more):
    return dict({"name": name, "width": 1024, "height": 600, "audio": False, "audioAlerts": True, "page": page,
                 "panels": [], "address": "192.168.10.21", "ageMs": age}, **more)


def boot(others, size=(1280, 1000)):
    table = dict(others)

    def setup(d):
        d.srv.rest["/addons"] = d.srv.rest["/addons"] + [ADDON]
        d.srv.rest["/display"] = lambda: dict(d.srv.displays(), **table)
    d = kt.boot(size, setup=setup)
    d.table = table
    d.page.wait("""(() => { const i = angular.element(document.body).injector();
                            return !!i && !!i.get('$state').get('displays'); })()""", timeout=15, label="addon")
    kt.route(d, "addons/displays", READY)
    d.page.wait("document.querySelectorAll('%s').length == %d" % (READY, len(others) + 1), timeout=10, label="rows")
    return d


def select(d, text):
    d.page.eval("[...document.querySelectorAll('%s')].find(e => e.textContent.includes(%s)).click()"
                % (READY, json.dumps(text)))
    d.page.pump(0.2)


def press(d, name):
    d.page.eval("document.querySelector('[ui-view] .addonDisplaysKeys [data-keypad-name=%s]').click()" % name)
    d.page.pump(0.3)


def sent(d):
    return [json.loads(body) for path, body in d.srv.posted if path == "/remote/voice"]


def check_list(d, res):
    rows = d.page.eval(ROWS)
    text = [r["text"] for r in rows]
    own = [t for t in text if "THIS DISPLAY" in t]
    res.check(len(own) == 1 and "addons/displays" in own[0] and "1280x1000" in own[0], "this display is marked", own)
    tablet = [t for t in text if t.startswith("tablet")]
    res.check(len(tablet) == 1 and all(w in tablet[0] for w in
              ("192.168.10.21", "1024x600", "beeper off", "alert sounds on", "open: left, top", "map")),
              "a row: address, size, sound, panels, page", tablet)
    res.check(sum("SAME NAME TWICE" in t for t in text) == 2 and all("primario" in t.lower() for t in text if "TWICE" in t),
              "a name used twice is marked on both", text)
    res.check([r["silent"] for r in rows if r["text"].startswith("old")] == [True]
              and sum(r["silent"] for r in rows) == 1, "only the one silent for 30 s is grey", rows)
    res.check(any("on Settings: does not take commands" in t for t in text if t.startswith("setup")), "Settings is said", text)
    res.check(not any(r["selected"] for r in rows) and d.page.eval(ENABLED) == [False] * 5,
              "nothing selected: every command is off", d.page.eval(ENABLED))
    got = d.page.eval("[...document.querySelector('[ui-view] .addonDisplaysKeys select').options].map(o => o.text)")
    res.check(got == SCREENS, "the screens voice knows, no letter and no media key", got)
    d.shot("displays_list")


def check_send(d, res):
    select(d, "tablet")
    res.check(d.page.eval(ENABLED) == [True] * 5, "a selected display takes every command", d.page.eval(ENABLED))
    for name in ("left", "push", "right", "show"):
        press(d, name)
    base = {"target": "tablet", "targetId": "t1", "status": 0}
    want = [dict(base, source="remote", key=k) for k in ("1", "2", "3")] + [dict(base, source="voice", key="map")]
    res.check(sent(d) == want, "each button sends its message", sent(d))
    res.check(d.page.eval(RESULT) == "Show map sent to tablet", "and says what was sent", d.page.eval(RESULT))
    select(d, "setup")
    res.check(d.page.eval(ENABLED) == [False] * 5, "a display on Settings: every command is off", d.page.eval(ENABLED))
    select(d, "THIS DISPLAY")
    res.check(d.page.eval(ENABLED) == [False] * 3 + [True] * 2,
              "a display on this page: no knob key, screens only", d.page.eval(ENABLED))
    select(d, "home")          # this browser has no name either
    press(d, "push")
    res.check((sent(d)[-1]["target"], sent(d)[-1]["targetId"]) == ("", "n1"), "one with no name is reached by its id", sent(d)[-1])


def check_leaving(d, res):
    select(d, "tablet")
    n = len(sent(d))
    del d.table["t1"]
    d.page.pump(2.6)
    rows = d.page.eval(ROWS)
    res.check(not any(r["selected"] for r in rows) and d.page.eval(ENABLED) == [False] * 5,
              "the selected display leaves: nothing is selected", rows)
    press(d, "push")
    res.check(len(sent(d)) == n, "and nothing can be sent", sent(d)[n:])
    d.table["t1"] = display("tablet")
    d.page.pump(2.6)
    res.check(not any(r["selected"] for r in d.page.eval(ROWS)), "it comes back unselected", d.page.eval(ROWS))


# Covers: RB-HLR-DSP-080
def check_loop(d, res):
    """A knob key from the addon does nothing here; a real keypad's still does."""
    own = d.srv.heartbeats[-1][1]["id"]
    kt.first(d)
    before = kt.focus(d).get("index")
    d.srv.push("/keypad", {"source": "remote", "target": "", "targetId": own, "key": "3", "status": 0})
    d.page.pump(0.4)
    res.check(kt.focus(d).get("index") == before, "a remote knob key does nothing on this page", kt.focus(d))
    d.ws_key("3")
    res.check(kt.focus(d).get("index") == before + 1, "the keypad of the Pi still moves the knob", kt.focus(d))
    d.srv.push("/keypad", {"source": "voice", "target": "", "targetId": own, "key": "radar", "status": 0})
    d.page.pump(0.6)
    res.check(d.hash().split("?")[0] == "#/radar", "a screen still opens", d.hash())
    d.srv.push("/keypad", {"source": "remote", "target": "", "targetId": own, "key": "a", "status": 0})
    d.page.pump(0.6)
    res.check(d.hash().split("?")[0] != "#/radar", "a remote key works on another page", d.hash())


OTHERS = {
    "t1": display("tablet", panels=["left", "top"]), "p1": display("primario"), "p2": display("Primario", "#/radar"),
    "o1": display("old", age=30000), "s1": display("setup", "#/addons/settings"), "n1": display("", "#/"),
}

# Every control: its middle and its text's corners take the press, nothing lies over them
REACH = """(() => { const out = []; const W = innerWidth, H = innerHeight, round = W == H && W <= 512;
    document.querySelectorAll('[ui-view] .addonDisplaysKeys [data-keypad]').forEach(e => {
        const r = e.getBoundingClientRect();
        [[.5,.5],[.05,.1],[.95,.1],[.05,.9],[.95,.9]].forEach(([fx, fy]) => {
            const x = r.left + r.width * fx, y = r.top + r.height * fy;
            const hit = document.elementFromPoint(x, y);
            if (!hit || !(hit === e || e.contains(hit)) || (round && Math.hypot(x - W/2, y - H/2) > W/2))
                out.push([e.getAttribute('data-keypad-name'), Math.round(x), Math.round(y), hit && hit.className]);
        });
    }); return out; })()"""


def main():
    res = Result()
    d = boot(OTHERS)
    try:
        check_list(d, res)
        check_send(d, res)
        check_leaving(d, res)
        select(d, "tablet")
        kt.check_walk(d, res, "displays", plate="addons/displays")
        check_loop(d, res)
        res.check(not kt.errors(d, "displays"), "no JS error", kt.errors(d, "displays")[:3])
    finally:
        kt.close(d)
    for width, height in kt.PANELS + [(1920, 1080)]:
        d = boot(OTHERS, (width, height))
        try:
            select(d, "tablet")
            bad = d.page.eval(REACH)
            res.check(not bad, "%dx%d: every control takes a press" % (width, height), bad[:4])
            kt.check_glass(d, res, "displays", width, height)
            d.shot("displays_%dx%d" % (width, height))
        finally:
            kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
