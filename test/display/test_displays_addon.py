"""The displays addon (#/addons/displays): the connected displays and the remote control.

The list is GET /display, answered here from a table of displays plus this browser's own
heartbeat. Checks the tabs, the marks (this display, a name used twice, silent, on Settings), the
selection that never moves by itself, each message sent to PUT /remote/voice, the page awaited,
confirmed, undone or never opened, the two traps of docs/tech-debt/connected-displays.md section
6, the knob, and that every key is large, on the glass and takes a press at each panel size.
"""

import json
import sys

import keypadtest as kt
from plates import Result

ADDON = {"controller": "DisplaysCtrl", "hash": "/addons/displays", "html": "addons/displays.html",
         "js": "addons/js/displays.js", "name": "displays"}
READY = "[ui-view] .addonDisplaysView"
SC = "angular.element(document.querySelector('[ui-view] .addonDisplaysView')).scope()"
TABS = """[...document.querySelectorAll('[ui-view] .addonDisplaysTab')].map(e => ({
    text: e.textContent.replace(/\\s+/g, ' ').trim(), selected: e.classList.contains('addonDisplaysSelected'),
    silent: e.classList.contains('addonDisplaysSilent')}))"""
KEYS = ["page-left", "page-right", "left", "push", "right", "screens", "undo", "close"]
NOW = """['.addonDisplaysPage', '.addonDisplaysNote', '[data-keypad-name=page-left]', '[data-keypad-name=page-right]',
    '[data-keypad-name=undo] small'].map(q => ((document.querySelector('[ui-view] ' + q) || {}).textContent || '').trim())"""
SCREENS = ["speed", "synthview", "airfields", "autopilot", "timers", "radio", "ems", "checklist", "voice", "map",
           "radar", "altimeter", "turnslip", "attitude", "gmeter", "resources", "heading", "variometer"]


def display(name, page="#/map", age=2000, **more):
    return dict({"name": name, "width": 1024, "height": 600, "audio": False, "audioAlerts": True, "page": page,
                 "panels": [], "address": "192.168.10.21", "ageMs": age}, **more)


def boot(others, size=(1024, 600)):
    table = dict(others)

    def setup(d):
        d.srv.rest["/addons"] = d.srv.rest["/addons"] + [ADDON]
        d.srv.rest["/display"] = lambda: dict(d.srv.displays(), **table)
    d = kt.boot(size, setup=setup)
    d.table = table
    d.page.wait("""(() => { const i = angular.element(document.body).injector();
                            return !!i && !!i.get('$state').get('displays'); })()""", timeout=15, label="addon")
    kt.route(d, "addons/displays", READY)
    d.page.wait(SC + ".rows.length == %d" % (len(others) + 1), timeout=10, label="rows")
    return d


def press(d, name, wait=0.45):
    """The key a finger touches at its middle: whatever lies over it would take the press."""
    d.page.click("[ui-view] [data-keypad-name=%s]" % name)
    d.page.pump(wait)


def tabs(d):
    """Every tab, with the MORE key."""
    seen = []
    while True:
        new = d.page.eval(TABS)
        if seen and new[0] in seen:
            return seen
        seen += new
        if not d.page.eval("!!document.querySelector('[ui-view] [data-keypad-name=more]')"):
            return seen
        press(d, "more", 0.1)


def select(d, text):
    for _ in range(8):
        if d.page.eval("""(() => { const e = [...document.querySelectorAll('[ui-view] .addonDisplaysTab')]
                .find(e => e.textContent.replace(/\\s+/g, ' ').includes(%s)); if (e) e.click(); return !!e; })()""" % json.dumps(text)):
            d.page.pump(0.2)
            return
        press(d, "more", 0.1)
    raise AssertionError("no tab " + text)


def enabled(d):
    return d.page.eval("%s.filter(n => { const e = document.querySelector('[ui-view] [data-keypad-name=' + n + ']'); return e && !e.disabled; })"
                       % json.dumps(KEYS))


def sent(d):
    return [json.loads(body) for path, body in d.srv.posted if path == "/remote/voice"]


def check_list(d, res):
    res.check(enabled(d) == ["close"] and d.page.eval(NOW)[1] == "Select a display", "nothing selected: only CLOSE", enabled(d))
    rows = tabs(d)
    text = [r["text"] for r in rows]
    res.check(len(rows) == 7, "MORE goes through every display", text)
    res.check("THIS DISPLAY" in text[-1] and sum("THIS DISPLAY" in t for t in text) == 1, "this display is marked, and last", text)
    res.check([t for t in text if "192.168.10.21" in t] == [t for t in text if t.lower().startswith("primario") or
              (t.startswith("no name") and "THIS" not in t)], "the address tells apart equal and missing names", text)
    res.check([r["text"] for r in rows if r["silent"]] == [t for t in text if t.startswith("old")],
              "only the one silent for 30 s is grey", rows)
    res.check(not any(r["selected"] for r in rows), "nothing is selected by itself", rows)


def check_send(d, res):
    select(d, "tablet")
    detail = d.page.eval("document.querySelector('[ui-view] .addonDisplaysDetail').textContent.replace(/\\s+/g, ' ').trim()")
    res.check(all(w in detail for w in ("192.168.10.21", "1024x600", "beeper off", "alert sounds on", "open: left, top")),
              "the selected one: address, size, sound, panels", detail)
    res.check(enabled(d) == [k for k in KEYS if k != "undo"], "it takes every key, nothing to undo yet", enabled(d))
    now = d.page.eval(NOW)
    res.check(now[0] == "MAP" and now[2:4] == ["VOICE", "RADAR"], "the page keys name their page", now)
    for name in ("left", "push", "right"):
        press(d, name)
    base = {"target": "tablet", "targetId": "t1", "status": 0}
    res.check(sent(d) == [dict(base, source="remote", key=k) for k in ("1", "2", "3")], "the knob keys", sent(d))

    # One page right; the finger bounces
    n = len(sent(d))
    d.page.eval("(() => { const b = document.querySelector('[ui-view] [data-keypad-name=page-right]'); b.click(); b.click(); })()")
    d.page.pump(0.45)
    res.check(sent(d)[n:] == [dict(base, source="remote", key="AudioVolumeDown")], "PAGE right, one message for a bounced press", sent(d)[n:])
    now = d.page.eval(NOW)
    res.check(now[0] == "RADAR" and "waiting" in now[1] and now[2:] == ["MAP", "HOME", "to MAP"],
              "the page asked for waits for the display, its neighbours are ready", now)
    press(d, "page-right")
    res.check(d.page.eval(NOW)[0] == "HOME" and "waiting" in d.page.eval(NOW)[1], "a second page without waiting for the first", d.page.eval(NOW))
    d.table["t1"] = display("tablet", "#/")
    d.page.pump(1.2)
    now = d.page.eval(NOW)
    res.check(now[0] == "HOME" and now[1].startswith("Shown now") and now[4] == "to RADAR", "the display reports it: confirmed", now)
    press(d, "undo")
    res.check(sent(d)[-1] == dict(base, source="remote", key="radar"), "UNDO asks for the page before", sent(d)[-1])
    d.table["t1"] = display("tablet", "#/radar")
    d.page.pump(1.2)
    res.check(d.page.eval(NOW)[0] == "RADAR" and "undo" not in enabled(d), "and is used once", d.page.eval(NOW))
    press(d, "page-left")
    d.table["t1"] = display("tablet", "#/timers")
    d.page.pump(5.6)
    now = d.page.eval(NOW)
    res.check(now[:2] == ["TIMERS", "MAP did not open"] and "undo" not in enabled(d), "another page came: said, no undo", now)

    press(d, "screens")
    got = d.page.eval("[...document.querySelectorAll('[ui-view] .addonDisplaysScreens [data-keypad]')].map(e => e.dataset.keypadName)")
    res.check(got == SCREENS + ["cancel"], "the screens voice knows, no letter and no media key", got)
    d.shot("displays_screens")
    n = len(sent(d))
    press(d, "cancel")
    res.check(len(sent(d)) == n and "screens" in enabled(d), "CANCEL sends nothing", sent(d)[n:])
    press(d, "screens")
    press(d, "speed")
    res.check(sent(d)[n:] == [dict(base, source="voice", key="speed")] and d.page.eval(NOW)[0] == "SIXPACK",
              "a screen: the message of voice, the page of that display's shape", (sent(d)[n:], d.page.eval(NOW)))

    select(d, "setup")
    res.check(enabled(d) == ["close"] and "On Settings" in d.page.eval(NOW)[1], "a display on Settings takes no command", enabled(d))
    select(d, "THIS DISPLAY")
    res.check(enabled(d) == ["screens", "close"], "a display on this page: screens only", enabled(d))
    select(d, "no name HOME")
    press(d, "push")
    res.check((sent(d)[-1]["target"], sent(d)[-1]["targetId"]) == ("", "n1"), "one with no name is reached by its id", sent(d)[-1])


def check_leaving(d, res):
    d.table["t1"] = display("tablet")
    select(d, "tablet")
    del d.table["t1"]
    d.page.pump(2.6)
    res.check(d.page.eval(SC + ".selectedId") is None and enabled(d) == ["close"], "the selected display leaves: nothing is selected", enabled(d))
    d.table["t1"] = display("tablet")
    d.page.pump(2.6)
    res.check(d.page.eval(SC + ".selectedId") is None, "it comes back unselected")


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
    d.srv.push("/keypad", {"source": "device", "target": "", "targetId": own, "key": "3", "status": 0})
    d.page.pump(0.4)
    res.check(kt.focus(d).get("index") == before + 2, "and so does a knob on a serial port", kt.focus(d))
    d.srv.push("/keypad", {"source": "voice", "target": "", "targetId": own, "key": "radar", "status": 0})
    d.page.pump(0.6)
    res.check(d.hash().split("?")[0] == "#/radar", "a screen still opens", d.hash())
    pages = d.page.eval("angular.element(document.body).scope().keypadSettingsNavigation")
    at = pages.index("#/radar")
    for key, page, label in (("AudioVolumeUp", pages[at - 1], "left"), ("AudioVolumeDown", "#/radar", "right")):
        d.srv.push("/keypad", {"source": "remote", "target": "", "targetId": own, "key": key, "status": 0})
        d.page.pump(0.6)
        res.check(d.hash().split("?")[0] == page, "PAGE %s changes the page of the other display" % label, d.hash())


OTHERS = {
    "t1": display("tablet", panels=["left", "top"]), "p1": display("primario"), "p2": display("Primario", "#/radar"),
    "o1": display("old", age=30000), "s1": display("setup", "#/addons/settings"), "n1": display("", "#/"),
}

# Every key: its middle and the corners of its text take the press, nothing lies over them, and on
# the round panel they are on the glass. small: narrower or lower than 15 mm on a 7 inch 1024x600
REACH = """(() => { const out = []; const W = innerWidth, H = innerHeight, round = W == H && W <= 512;
    document.querySelectorAll('[ui-view] [data-keypad]').forEach(e => {
        const r = e.getBoundingClientRect(), name = e.dataset.keypadName;
        const at = [[r.left + r.width / 2, r.top + r.height / 2]];
        e.querySelectorAll('b, small, i').forEach(t => { const q = t.getBoundingClientRect();
            if (q.width) [[q.left, q.top], [q.right, q.top], [q.left, q.bottom], [q.right, q.bottom]].forEach(c => at.push(c));
            if (t.scrollWidth > t.clientWidth + 1 && !e.classList.contains('addonDisplaysTab')) out.push([name, 'text cut']); });
        at.forEach(([x, y]) => { const hit = document.elementFromPoint(x, y);
            if (!hit || !(hit === e || e.contains(hit)) || (round && Math.hypot(x - W/2, y - H/2) > W/2))
                out.push([name, Math.round(x), Math.round(y), hit && hit.className]); });
        if (r.width < W * %s || r.height < Math.min(W, H) * %s) out.push([name, 'small', Math.round(r.width), Math.round(r.height)]);
    }); return out; })()"""


def check_size(size, res):
    width, height = size
    d = boot(OTHERS, size)
    try:
        limits = (0.098, 0.16)
        if width != height:
            select(d, "tablet")
        else:
            while d.page.eval(SC + ".selectedId") != "t1":
                press(d, "display", 0.1)
        for view in ("keys", "screens"):
            if view == "screens":
                press(d, "screens")
            bad = d.page.eval(REACH % limits)
            res.check(not bad, "%dx%d %s: every key takes a press" % (width, height, view), bad[:4])
            if view == "keys" or width == height:   # nothing scrolls: the reach above covers the rest
                kt.check_glass(d, res, "displays " + view, width, height)
            d.shot("displays_%dx%d%s" % (width, height, "" if view == "keys" else "_screens"))
        if width == height:
            press(d, "down")
            press(d, "show")
            res.check(sent(d)[-1]["key"] == SCREENS[1], "the wheel opens the screen in the middle", sent(d)[-1])
        else:
            press(d, "cancel")
        press(d, "close")
        d.page.pump(0.5)
        arrows = d.page.eval("[...document.querySelectorAll('.app > .fabNavigation')].filter(e => e.offsetParent !== null).length")
        res.check(d.hash().split("?")[0] == "#/addons" and arrows == (4 if height > 480 else 2),
                  "%dx%d: CLOSE leaves, the arrows are back" % (width, height), (d.hash(), arrows))
    finally:
        kt.close(d)


def main():
    res = Result()
    d = boot(OTHERS)
    try:
        arrows = d.page.eval("[...document.querySelectorAll('.app > .fabNavigation')].filter(e => e.offsetParent !== null).length")
        res.check(arrows == 0, "no navigation arrow over the keys", arrows)
        check_list(d, res)
        check_send(d, res)
        check_leaving(d, res)
        select(d, "tablet")
        kt.check_walk(d, res, "displays", plate="addons/displays")
        check_loop(d, res)
        res.check(not kt.errors(d, "displays"), "no JS error", kt.errors(d, "displays")[:3])
    finally:
        kt.close(d)
    for size in kt.PANELS + [(1920, 1080), (800, 1280)]:
        check_size(size, res)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
