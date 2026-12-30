"""The OTA plate on the knob helper, through the real key paths.

docs/tech-debt/keypad-page-navigation.md 3.4: each addon row is a stop, TAP opens the addon as
its START does. INSTALL and UPDATE are not stops: touch asks for a confirmation, and the
plan leaves a knob confirmation to the owner, so a stray press cannot start an install.

The device section opens in AUTO: for each device the packages that match it, or why there is
none (GET /updates/remote/matches). MANUAL lists every package of GET /updates/remote?model= and
installs one on the device the user selects. Both ask for a confirmation (main/firmware.go).
"""

import json
import sys

import keypadtest as kt
from plates import Result

READY = "[ui-view] [data-keypad]"
UPDATES = [{"component": "rb-vor", "version": 3, "installed": 2}, {"component": "rb-ems", "version": 1, "installed": -1}]
REMOTE = [{"component": "firmware", "version": 9, "file": "firmware-9-20261201", "md5sum": "a", "size": 1},
          {"component": "firmware", "version": 10, "file": "firmware-10-20261220", "md5sum": "b", "size": 1}]
DEVICES = [{"device": "/dev/serialout_nmea0", "available": False, "product": 0, "version": "", "image": ""},
           {"device": "/dev/ttyACM0", "available": True, "product": 11, "version": "1.0", "image": "RB-11-C3-SIM-BENCH"}]
MODELS = ["RB-02", "RB-04", "RB-05", "RB-07", "RB-09", "RB-11"]
IMAGE = "RB-02-TOUCH-30hz-GPS-2.8-20MHz"
OFFERS = [{"device": "/dev/serialout_nmea0", "image": IMAGE, "version": "1.7.4", "model": "RB-02", "reason": "",
           "packages": [{"component": IMAGE, "version": 180, "file": IMAGE + "-180-20270301"},
                        {"component": IMAGE, "version": 175, "file": IMAGE + "-175-20270115"}]},
          {"device": "/dev/ttyACM0", "image": "RB-11-C3-SIM-BENCH", "version": "1.0", "model": "RB-11", "packages": [],
           "reason": "The version of the device cannot be compared."}]
SECTION = "document.querySelector('[ui-view] #otaRemoteUpdates')"


def setup(d):
    d.srv.rest["/updates/available"] = UPDATES
    d.srv.rest["/updates/remote"] = []
    d.srv.rest["/updates/remote?model=RB-11"] = REMOTE
    d.srv.rest["/updates/remote/matches"] = OFFERS
    d.srv.rest["/devices"] = DEVICES


def manual(d):
    d.page.wait("document.querySelectorAll('[ui-view] .otaRemoteOffer').length == 2", timeout=10, label="AUTO")
    d.page.eval("document.querySelector('[ui-view] #otaRemoteManual').click()")


# Covers: RB-HLR-FWU-300
def check_erase(d, res, shown, click, sent):
    """RB-01 cannot keep the settings: the page asks again, and only ERASE AND INSTALL sends it."""
    def status(**more):
        d.srv.rest["/updates/remote/status"] = dict({"state": "failed", "message": "Nothing was written", "device": "/dev/serialout_nmea0",
                                                     "file": OFFERS[0]["packages"][0]["file"], "log": "esptool", "erase": True}, **more)
    d.srv.posted.clear()
    status(erase=False)
    click(".otaRemoteMatch button")
    click("#otaRemoteConfirmInstall")
    d.page.wait("document.querySelector('[ui-view] #otaRemoteStatus').innerText.includes('Nothing was written')", timeout=5, label="failed")
    res.check(not shown("otaRemoteErase"), "erase: another failure does not offer to erase the settings")
    status()
    click(".otaRemoteMatch button")
    click("#otaRemoteConfirmInstall")
    d.page.wait("document.querySelector('[ui-view] #otaRemoteErase').offsetParent !== null", timeout=5, label="asks")
    text = d.page.eval("document.querySelector('[ui-view] #otaRemoteStatus').innerText")
    res.check("can be erased" in text and "compass" in text and "Only on the ground" in text, "erase: says what can be lost, and on the ground", text)
    d.page.eval(SECTION + ".scrollIntoView({block: 'center'})")
    d.shot("ota_erase")
    click("#otaRemoteEraseCancel")
    d.page.pump(0.3)
    res.check(not shown("otaRemoteErase") and [b["erase"] for b in sent()] == [False, False], "erase: CANCEL sends nothing", sent())
    click(".otaRemoteMatch button")
    click("#otaRemoteConfirmInstall")
    d.page.wait("document.querySelector('[ui-view] #otaRemoteErase').offsetParent !== null", timeout=5, label="asks again")
    status(state="done", message="written and verified", erase=False)
    d.page.eval("(() => { const b = document.querySelector('[ui-view] #otaRemoteEraseInstall'); b.click(); b.click(); })()")
    d.page.wait("document.querySelector('[ui-view] #otaRemoteStatus').innerText.includes('written and verified')", timeout=5, label="done")
    last = sent()
    res.check([b["erase"] for b in last] == [False, False, False, True] and dict(last[3], erase=False) == last[2],
              "erase: ERASE AND INSTALL sends the same install once, with erase", last)
    res.check(not shown("otaRemoteErase"), "erase: nothing more to accept after it")
    d.srv.rest["/updates/remote/status"] = {"state": "idle"}
    d.show("emsegt", None)
    kt.route(d, "ota", READY)


# Covers: RB-HLR-FWU-180, RB-HLR-FWU-620, RB-HLR-FWU-720
def check_auto(d, res):
    """AUTO first: each device with its matches or the reason; INSTALL asks, CONFIRM sends."""
    ev = d.page.eval
    shown = lambda i: ev("document.querySelector('[ui-view] #%s').offsetParent !== null" % i)
    click = lambda sel: ev("document.querySelector('[ui-view] %s').click()" % sel)
    sent = lambda: [json.loads(b) for p, b in d.srv.posted if p == "/updates/remote/install"]
    asked = lambda: ev("performance.getEntriesByType('resource').map(e => e.name).filter(n => n.includes('/updates/remote?')).map(n => n.split('=')[1])")
    d.page.wait("document.querySelectorAll('[ui-view] .otaRemoteOffer').length == 2", timeout=10, label="AUTO")
    text = ev("[...document.querySelectorAll('[ui-view] .otaRemoteOffer')].map(e => e.innerText)")
    res.check(IMAGE in text[0] and "1.7.4" in text[0] and "/dev/serialout_nmea0" in text[0], "AUTO: the device, its image and version", text[0])
    files = ev("[...document.querySelectorAll('[ui-view] .otaRemoteMatch')].map(e => e.innerText.replace('INSTALL', '').trim())")
    res.check(files == [p["file"] for p in OFFERS[0]["packages"]], "AUTO: only the packages that match, newest first", files)
    res.check("cannot be compared" in text[1] and "INSTALL" not in text[1], "AUTO: no match says why, with no INSTALL", text[1])
    res.check(not shown("otaRemoteEmpty") and not asked() and ev(SECTION + ".querySelector('table').offsetParent === null"),
              "AUTO: the full list is neither shown nor asked for", asked())
    res.check(not sent(), "AUTO: opening the page starts nothing", sent())
    click(".otaRemoteMatch button")
    panel = ev("document.querySelector('[ui-view] #otaRemoteConfirm').innerText")
    res.check(shown("otaRemoteConfirm") and OFFERS[0]["packages"][0]["file"] in panel and "/dev/serialout_nmea0" in panel,
              "AUTO: the confirmation names the package and the device", panel)
    res.check("Only on the ground" in panel and "settings of the device are kept" in panel and "own risk" not in panel and "does not match" not in panel
              and not shown("otaRemoteDevice"), "AUTO: on the ground, the settings are kept; no device to select", panel)
    click("#otaRemoteCancel")
    res.check(not shown("otaRemoteConfirm") and not sent(), "AUTO: CANCEL sends nothing", sent())
    click(".otaRemoteMatch button")
    click("#otaRemoteConfirmInstall")
    d.page.pump(0.5)
    res.check(sent() == [{"model": "RB-02", "file": OFFERS[0]["packages"][0]["file"], "device": "/dev/serialout_nmea0", "manual": False, "erase": False}],
              "AUTO: CONFIRM sends the package once, not as manual", sent())
    check_erase(d, res, shown, click, sent)
    d.srv.posted.clear()


# Covers: RB-HLR-FWU-180, RB-HLR-FWU-600
def check_install(d, res):
    """INSTALL asks for the device and a confirmation; only CONFIRM with a device sends it."""
    ev = d.page.eval
    shown = lambda i: ev("document.querySelector('[ui-view] #%s').offsetParent !== null" % i)
    click = lambda sel: ev("document.querySelector('[ui-view] %s').click()" % sel)
    sent = lambda: [b for p, b in d.srv.posted if p == "/updates/remote/install"]
    res.check(not shown("otaRemoteConfirm") and not shown("otaRemoteStatus"), "install: nothing shown before the press")
    click(".otaRemoteUpdate button")
    d.page.wait("document.querySelectorAll('[ui-view] #otaRemoteDevice option').length == 3", timeout=5, label="devices")
    names = ev("[...document.querySelectorAll('[ui-view] #otaRemoteDevice option')].map(o => o.textContent.trim())")
    res.check(names[1:] == ["/dev/serialout_nmea0 - not answering", "/dev/ttyACM0 - RB-11-C3-SIM-BENCH 1.0"], "install: the devices, a silent one too", names)
    colors = ev("['#otaRemoteDevice', '#otaRemoteDevice option'].map(s => getComputedStyle(document.querySelector('[ui-view] ' + s))).map(c => [c.color, c.backgroundColor])")
    res.check(colors == [["rgb(255, 255, 255)", "rgb(0, 0, 0)"], ["rgb(255, 255, 255)", "rgba(0, 0, 0, 0)"]], "install: the device list is white on black", colors)
    res.check("own risk" in ev("document.querySelector('[ui-view] #otaRemoteConfirm').innerText"), "install: says it is not checked")
    res.check(not shown("otaRemoteNoMatch") and shown("otaRemoteKeep"), "install: no device yet, and the settings are kept")
    res.check(ev("document.querySelector('[ui-view] #otaRemoteConfirmInstall').disabled"), "install: no CONFIRM without a device")
    click("#otaRemoteCancel")
    res.check(not shown("otaRemoteConfirm") and not sent(), "install: CANCEL sends nothing", sent())
    click(".otaRemoteUpdate button")
    ev("(() => { const s = document.querySelector('[ui-view] #otaRemoteDevice'); s.selectedIndex = 2; s.dispatchEvent(new Event('change')); })()")
    d.srv.rest["/updates/remote/status"] = {"state": "running", "message": "writing", "device": "/dev/ttyACM0", "file": "firmware-10-20261220", "log": ""}
    res.check(shown("otaRemoteNoMatch"), "install: a package that does not match the selected device says so")
    click("#otaRemoteConfirmInstall")
    d.page.wait("document.querySelector('[ui-view] #otaRemoteStatus').innerText.includes('running: writing')", timeout=5, label="running")
    res.check([json.loads(b) for b in sent()] == [{"model": "RB-11", "file": "firmware-10-20261220", "device": "/dev/ttyACM0", "manual": True, "erase": False}],
              "install: package, model and device are sent once", sent())
    res.check(ev("[...document.querySelectorAll('[ui-view] .otaRemoteUpdate button')].every(b => b.disabled)"), "install: one at a time")
    d.srv.rest["/updates/remote/status"] = {"state": "failed", "message": "esptool: exit status 2", "device": "/dev/ttyACM0", "file": "firmware-10-20261220", "log": "No serial data"}
    d.page.wait("document.querySelector('[ui-view] #otaRemoteStatus').innerText.includes('No serial data')", timeout=5, label="failed")
    res.check(ev("[...document.querySelectorAll('[ui-view] .otaRemoteUpdate button')].every(b => !b.disabled)"), "install: a failure can be tried again")
    d.srv.rest["/updates/remote/status"] = {"state": "idle"}


def check_remote(d, res):
    """MANUAL: every package, newest first by number, asked by model."""
    manual(d)
    d.page.wait("document.querySelectorAll('[ui-view] .otaRemoteUpdate').length == 2", timeout=10, label="RB-11 updates")
    rows = d.page.eval("[...document.querySelectorAll('[ui-view] .otaRemoteUpdate')].map(r => [...r.cells].map(c => c.textContent.trim()))")
    res.check(rows == [["RB-11 firmware", "10", "INSTALL", "firmware-10-20261220"], ["RB-11 firmware", "9", "INSTALL", "firmware-9-20261201"]],
              "RB-11: component, version, action and package, newest first", rows)
    res.check(d.page.eval("document.querySelectorAll('[ui-view] .otaRemoteOffer').length") == 0, "MANUAL: the matches are not shown with the full list")
    asked = d.page.eval("performance.getEntriesByType('resource').map(e => e.name).filter(n => n.includes('/updates/remote?'))")
    res.check(sorted(a.split("=")[1] for a in asked) == MODELS, "MANUAL: every product is asked for, once", asked)
    res.check(d.page.eval(SECTION + ".querySelectorAll('[data-keypad]').length") == 0, "RB-11: INSTALL is not a stop")
    res.check(d.page.eval(SECTION + ".querySelector('#otaRemoteEmpty').offsetParent === null"), "RB-11: no empty message over a list")
    check_install(d, res)
    d.srv.rest["/updates/remote?model=RB-11"] = []
    d.show("emsegt", None)
    kt.route(d, "ota", READY)
    d.page.wait("document.querySelectorAll('[ui-view] .otaRemoteOffer').length == 2", timeout=10, label="AUTO again")
    res.check(d.page.eval("document.querySelector('[ui-view] #otaRemoteManual').textContent") == "MANUAL", "the page opens in AUTO also after MANUAL was used")
    manual(d)
    d.page.wait(SECTION + ".innerText.includes('No updates found')", timeout=10, label="empty RB-11 list")
    res.check(d.page.eval(SECTION + ".querySelector('table').offsetParent === null"), "RB-11: an empty list says so, with no table")
    d.srv.rest["/updates/remote?model=RB-11"] = REMOTE


def main():
    res = Result()
    d = kt.boot(setup=setup)
    try:
        kt.route(d, "ota", READY)
        d.page.wait("document.querySelectorAll('[ui-view] button[ng-click^=installUpdate]').length > 0", timeout=10, label="updates")
        names = kt.stops(d)
        addons = d.page.eval("angular.element(document.querySelector('%s')).scope().addons.map(a => [a.name, a.hash])" % READY)
        res.check(names == [a[0] for a in addons] and len(names) > 0, "one stop per addon row", (names, addons))
        res.check(d.page.eval("[...document.querySelectorAll('[ui-view] button[ng-click^=installUpdate]')].every(e => !e.hasAttribute('data-keypad'))"),
                  "INSTALL and UPDATE are not stops")
        check_auto(d, res)
        check_remote(d, res)
        kt.check_entry(d, res, "ota", d.hash)
        kt.check_walk(d, res, "ota", plate="ota")
        kt.check_socket(d, res, "ota")
        before = len(d.srv.posted)
        for _ in range(len(names) + 2):
            d.key(kt.NEXT, settle=0.03)
        res.check(not [p for p, _ in d.srv.posted[before:] if "ota" in p.lower() or "update" in p.lower()],
                  "turning past the last addon reaches no update", d.srv.posted[-3:])
        kt.go_to(d, len(names) - 1)
        d.key(kt.TAP, settle=0.6)
        res.check(d.hash() == "#" + addons[-1][1], "TAP opens the addon, as START does", (d.hash(), addons[-1]))
        res.check(not kt.errors(d, "ota"), "no JS error", kt.errors(d, "ota")[:3])
    finally:
        kt.close(d)
    for width, height in kt.PANELS:
        d = kt.boot((width, height), setup)
        try:
            kt.route(d, "ota", READY)
            kt.check_glass(d, res, "ota", width, height)
            d.page.wait("document.querySelectorAll('[ui-view] .otaRemoteOffer').length == 2", timeout=10, label="AUTO")
            d.page.eval(SECTION + ".scrollIntoView({block: 'center'})")
            over = d.page.eval("[...document.querySelectorAll('[ui-view] .otaRemoteOffer')].map(e => e.scrollWidth - e.clientWidth)")
            res.check(max(over) <= 0, "AUTO %dx%d: the devices fit the section" % (width, height), over)
            d.shot("ota_auto_%dx%d" % (width, height))
            manual(d)
            d.page.wait("document.querySelectorAll('[ui-view] .otaRemoteUpdate').length == 2", timeout=10, label="RB-11 updates")
            d.page.eval(SECTION + ".scrollIntoView({block: 'center'})")
            wide = d.page.eval("(() => { const t = %s.querySelector('table'); return [t.scrollWidth, t.parentElement.clientWidth]; })()" % SECTION)
            res.check(wide[0] <= wide[1], "RB-11 %dx%d: the table fits its section" % (width, height), wide)
            if width == height:
                far = d.page.eval("""(() => {
                    const row = [...document.querySelectorAll('[ui-view] .otaRemoteUpdate')].pop();
                    row.scrollIntoView({block: 'center'});
                    return Math.max(...[...row.cells].map(c => {
                        const range = document.createRange(); range.selectNodeContents(c);
                        const r = range.getBoundingClientRect();
                        return Math.max(...[r.left, r.right].map(x => Math.max(...[r.top, r.bottom].map(y => Math.hypot(x - %d, y - %d)))));
                    }));
                })()""" % (width / 2, height / 2))
                res.check(far <= kt.ROUND_RADIUS, "RB-11 %dx%d: the last row scrolls into the round glass" % (width, height), far)
        finally:
            kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
