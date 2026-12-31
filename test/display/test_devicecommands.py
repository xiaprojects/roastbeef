"""The devicecommands addon (#/addons/devicecommands): commands to the RB devices (RBP-008).

The catalogue is the real one of the daemon (main/rbcmd_catalogue.json); the ports, the history
and the answers to POST /rbcmd are made up here, as rb-platform docs/rbp-008/interfaces.md E.
Checks what each device is offered, the values, the question before a command, the words of each
result, a device that leaves while the question is open, and the way with the knob only.

Parts, to run side by side: test_devicecommands.py [offer|send|results|knob|panels]
"""

import json
import os
import sys
import time

import keypadtest as kt
from plates import Result

ADDON = {"controller": "DevicecommandsCtrl", "hash": "/addons/devicecommands", "html": "addons/devicecommands.html",
         "js": "addons/js/devicecommands.js", "name": "devicecommands"}
READY = "[ui-view] .addonCommandsView"
SC = "angular.element(document.querySelector('[ui-view] .addonCommandsView')).scope()"
with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "../../main/rbcmd_catalogue.json")) as fh:
    CATALOGUE = json.load(fh)
RB02, SENSOR, ENGINE, SILENT, NONE = "/dev/rb02", "/dev/sensor", "/dev/engine", "/dev/silent", "/dev/none"
HTML = "<img src=x onerror=window.hacked=1><b class=injected>x</b>"


def key(entry):
    return ",".join([entry["name"]] + entry.get("fixed", []))


class Daemon:
    """Its ports and commands: what the page sees through /rbcmd and /devices."""

    def __init__(self):
        self.ports = {}
        self.models = {}
        self.history = []
        self.refuse = None      # (status, body) for the next POSTs
        self.result = "confirmed"
        self.answers = []
        self.gets = 0
        self.delay = 0      # s, before a POST is answered
        self.port(RB02, 2, "21F", serial="F412FA9C1E20")
        self.port(SENSOR, 11, "2AF0", serial="A1B2C3D4E5F6")
        self.port(ENGINE, 11, "3000", serial="A1B2C3D4E5F7")
        self.port(NONE, 2, "0", serial="000000000001")
        self.port(SILENT, 0, "0", available=False, readBack=False)

    def port(self, dev, product, groups, available=True, serial="", **more):
        self.ports[dev] = {"product": product, "groups": groups, "available": available, "serial": serial,
                           "version": "1.7.5" if available else "", "open": True, "held": False, "readBack": True, **more}

    def offer(self, dev):
        p = self.ports[dev]
        product, groups = p["product"], int(p["groups"], 16)
        if not p["available"]:
            model = [m for m in CATALOGUE["models"] if m["id"] == self.models.get(dev)]
            product, groups = (model[0]["product"], int(model[0]["groups"], 16)) if model else (0, 0)
        return [key(e) for e in CATALOGUE["commands"]
                if e["since"].get(str(product)) == 1 and groups & CATALOGUE["groups"][e["group"]]]

    def targets(self):
        self.gets += 1
        return [{"id": d, "label": "Serial output " + d, "open": p["open"], "held": p["held"], "readBack": p["readBack"],
                 "model": self.models.get(d, ""), "offer": self.offer(d)} for d, p in sorted(self.ports.items())]

    def devices(self):
        return [{"device": d, "available": p["available"], "source": "hello" if p["available"] else "none",
                 "ageMs": 3100 if p["available"] else -1, "product": p["product"], "version": p["version"], "serial": p["serial"],
                 "features": "", "protocol": 1 if p["available"] else 0, "groups": p["groups"], "chip": "", "image": ""}
                for d, p in sorted(self.ports.items())]

    def post(self, body):
        time.sleep(self.delay)
        if self.refuse:
            return self.refuse[1], self.refuse[0]
        req = json.loads(body)
        text = req.get("line") or ",".join([req["name"]] + req["values"])
        line = "$RBCMD," + text + "*00"
        entry = [e for e in CATALOGUE["commands"] if (text + ",").startswith(key(e) + ",")]
        cls = entry[0]["class"] if entry else "CUSTOM"
        if cls not in "AG" and not req.get("confirmed"):
            return {"line": line, "class": cls, "reason": "Send %s to the device? The heading can be wrong." % line}, 409
        self.history.append({"id": len(self.history) + 1, "time": "2026-12-31T10:00:00Z", "target": req["target"], "line": line,
                             "class": cls, "result": self.result, "reason": "", "answers": list(self.answers)})
        return {"id": len(self.history), "line": line, "class": cls, "result": "sent"}, 200

    def settings(self, body):
        self.models = json.loads(body).get("RBCMD_Devices", self.models)
        return {}, 200


def boot(size=(1024, 600), off=None):
    daemon = Daemon()

    def setup(d):
        d.srv.rest["/addons"] = d.srv.rest["/addons"] + [ADDON]
        d.srv.rest["/devices"] = daemon.devices
        if off is not None:
            if off != 404:
                d.srv.rest.update({"/rbcmd/" + p: ({"reason": "Commands are switched off in the settings."}, off)
                                   for p in ("catalogue", "targets", "history")})
        else:
            d.srv.rest.update({"/rbcmd/catalogue": CATALOGUE, "/rbcmd/targets": daemon.targets,
                               "/rbcmd/history": lambda: daemon.history})
        d.srv.post_rest["/rbcmd"] = daemon.post
        d.srv.post_rest["/setSettings"] = daemon.settings
    d = kt.boot(size, setup=setup)
    d.daemon = daemon
    d.page.wait("""(() => { const i = angular.element(document.body).injector();
                            return !!i && !!i.get('$state').get('devicecommands'); })()""", timeout=15, label="addon")
    kt.route(d, "addons/devicecommands", READY)
    if off is None:
        d.page.wait(SC + ".targets.length == 5", timeout=10, label="ports")
    return d


def button(name):
    return "[ui-view] [data-keypad-name=%s]" % json.dumps(name)


def press(d, name, wait=0.6):
    """A finger on the middle of the key, once it is on the glass."""
    q = button(name)
    d.page.wait("!!document.querySelector(%s)" % json.dumps(q), timeout=5, label=name)
    d.page.eval("document.querySelector(%s).scrollIntoView({block: 'center', behavior: 'instant'})" % json.dumps(q))
    d.page.pump(0.05)
    d.page.click(q)
    d.page.pump(wait)


def device(d, dev):
    while view(d) != "devices":
        press(d, "back", 0.1)
    press(d, dev, 0.2)


def view(d):
    return d.page.eval(SC + ".view")


def text(d, q=".addonCommandsView"):
    return d.page.eval("[...document.querySelectorAll('[ui-view] %s')].map(e => e.innerText.replace(/\\s+/g, ' ').trim()).join(' | ')" % q)


def status(d):
    return text(d, ".addonCommandsStatus")


def commands(d):
    """The commands on the page, as the names of their keys."""
    names = d.page.eval("[...document.querySelectorAll('[ui-view] [data-keypad]')].map(e => e.dataset.keypadName)")
    return [n for n in names if n not in ("back", "free line", "history") and not n.startswith("model ")]


def type_value(d, field, value):
    press(d, field, 0.1)
    d.page.eval("(() => { const e = document.querySelector('[ui-view] .addonCommandsInput'); e.value = %s; e.dispatchEvent(new Event('input')); })()"
                % json.dumps(value))
    press(d, "ok", 0.1)


def sent(d):
    return [json.loads(body) for path, body in d.srv.posted if path == "/rbcmd"]


def sendable(d):
    return d.page.eval("!document.querySelector(%s).disabled" % json.dumps(button("send")))


# Covers: RB-HLR-CMD-140
def check_offer(res):
    d = boot()
    try:
        rows = text(d)
        res.check("RB-02" in rows and "RB-11" in rows and "Not available" in rows and "F412FA9C1E20" in rows, "each port with its device", rows)
        res.check("does not read this port" in rows, "a port that is not read says so", rows)
        seen = {}
        for dev in (RB02, SENSOR, ENGINE, NONE):
            device(d, dev)
            seen[dev] = commands(d)
            res.check(sorted(seen[dev]) == sorted(d.daemon.offer(dev)), "%s: the commands it obeys, no other" % dev, seen[dev])
        res.check("LIGHT" in seen[RB02] and "LIGHT" not in seen[SENSOR] and "MAGCAL,START" in seen[SENSOR]
                  and "MAGCAL,START" not in seen[RB02] and "TCCAL" in seen[ENGINE] and "CAGE" not in seen[ENGINE],
                  "an RB-02, a sensor and an engine node differ", seen)
        res.check(seen[NONE] == [] and "does not say that it obeys any" in text(d) and d.page.eval("!!document.querySelector(%s)" % json.dumps(button("free line"))),
                  "groups 0: none, only the free line", text(d))
        device(d, SENSOR)
        res.check("keeps a good one by itself" in text(d), "the compass of an RB-11: kept without ACCEPT", text(d))
        d.daemon.port(RB02, 2, "23F", serial="F412FA9C1E20")
        d.page.pump(1.3)
        device(d, RB02)
        res.check("Without ACCEPT the new one is lost" in text(d), "the compass of an RB-02: lost without ACCEPT", text(d))
        d.shot("devicecommands_commands")

        d.daemon.models = {"/dev/other": "RB-02"}
        d.srv.settings["RBCMD_Devices"] = dict(d.daemon.models)
        device(d, SILENT)
        res.check(commands(d) == [] and "Choose its model" in text(d), "no hello: a choice of model", text(d))
        press(d, "model RB-11 engine")
        res.check(d.daemon.models == {"/dev/other": "RB-02", SILENT: "RB-11 engine"} and "TCCAL" in commands(d),
                  "the model is stored with those of the other ports, and its commands come", (d.daemon.models, commands(d)))
        d.daemon.ports[RB02]["held"], d.daemon.ports[SENSOR]["open"] = True, False
        d.page.pump(1.3)
        press(d, "back")
        rows = text(d)
        res.check("firmware install has this port" in rows and "port is closed" in rows, "held and closed ports say so", rows)
        d.shot("devicecommands_devices")

        gets = d.daemon.gets
        d.page.pump(2.2)
        res.check(d.daemon.gets > gets, "the page asks once a second", (gets, d.daemon.gets))
        press(d, "back")
        d.page.pump(0.5)
        gets = d.daemon.gets
        d.page.pump(2.5)
        res.check(d.hash().split("?")[0] == "#/addons" and d.daemon.gets == gets, "CLOSE leaves, and the questions stop",
                  (d.hash(), gets, d.daemon.gets))
        res.check(not kt.errors(d, "devicecommands"), "no JS error", kt.errors(d, "devicecommands")[:3])
    finally:
        kt.close(d)
    for off, words in ((403, "Commands are switched off in the settings."), (404, "This RB-01 software cannot send commands")):
        d = boot(off=off)
        try:
            d.page.pump(0.5)
            res.check(words in text(d) and d.page.eval("document.querySelectorAll('[ui-view] [data-keypad]').length") == 1,
                      "%d: the page says why there are no commands" % off, text(d))
        finally:
            kt.close(d)


def ask(d, name="CAGE"):
    """Down to the question, past the time in which a second press is not taken."""
    press(d, name)
    d.page.wait(SC + ".view == 'ask'", timeout=5, label="question")
    d.page.pump(0.5)


# Covers: RB-HLR-CMD-140, RB-HLR-CMD-150
def check_send(res):
    d = boot()
    try:
        device(d, RB02)
        press(d, "LIGHT")
        res.check(not sendable(d), "no value: it cannot be sent")
        for value, why in (("101", "from 0 to 100"), ("-1", "from 0 to 100"), ("6.5", "whole number"), ("x", "a number")):
            type_value(d, "percent", value)
            press(d, "send")
            res.check(not sendable(d) and why in text(d) and sent(d) == [], "LIGHT %s cannot be sent, and says why" % value, text(d))
        type_value(d, "percent", "60")
        d.shot("devicecommands_values")
        press(d, "send")
        res.check(sent(d) == [{"target": RB02, "name": "LIGHT", "values": ["60"]}], "a value inside goes once", sent(d))
        res.check("The device understood it" in status(d) and "Done" not in text(d), "confirmed: understood, and not done", status(d))
        press(d, "back")
        press(d, "UNITSPD")
        press(d, "unit KMH")
        press(d, "send")
        res.check(sent(d)[-1] == {"target": RB02, "name": "UNITSPD", "values": ["KMH"]}, "a value of a list", sent(d)[-1])
        press(d, "back")

        n = len(sent(d))
        ask(d)
        q = text(d, ".addonCommandsAsk")
        res.check(all(w in q for w in ("Serial output " + RB02, "$RBCMD,CAGE*00", "The heading can be wrong.")),
                  "the question: port, line and what can go wrong", q)
        d.shot("devicecommands_ask")
        press(d, "cancel")
        res.check(len(sent(d)) == n + 1 and "confirmed" not in sent(d)[-1] and "nothing was sent" in status(d), "CANCEL sends nothing", sent(d)[n:])
        n = len(sent(d))
        d.daemon.delay = 0.7    # slower than the time of a double press
        press(d, "CAGE", 0)
        d.page.wait(SC + ".view == 'ask'", timeout=5, label="question")
        d.daemon.delay = 0
        d.page.eval("document.querySelector(%s).click()" % json.dumps(button("confirm")))
        d.page.pump(0.6)
        res.check(len(sent(d)) == n + 1 and view(d) == "ask", "the second half of a double press does not answer the question", sent(d)[n:])
        d.page.eval("(() => { const b = document.querySelector(%s); b.click(); b.click(); })()" % json.dumps(button("confirm")))
        d.page.pump(1.0)
        res.check(sent(d)[n + 1:] == [{"target": RB02, "name": "CAGE", "values": [], "confirmed": True}],
                  "one confirmation sends once, also on a double press", sent(d)[n + 1:])

        # The device leaves, or is another one, while the question is open
        for what, change in (("leaves", {"available": False, "product": 0, "groups": "0", "serial": "", "version": ""}),
                             ("is another one", {"serial": "F412FA9C1E99"}), ("port closes", {"open": False})):
            before = dict(d.daemon.ports[RB02])
            ask(d)
            n = len(sent(d))
            d.daemon.ports[RB02].update(change)
            d.page.eval("(() => { const b = document.querySelector(%s); b.click(); })()" % json.dumps(button("confirm")))
            d.page.pump(1.3)
            res.check(view(d) == "commands" and len(sent(d)) == n and "changed or is gone. Nothing was sent" in status(d),
                      "the device %s as the pilot confirms: closed, nothing sent" % what, (view(d), sent(d)[n:], status(d)))
            d.daemon.ports[RB02] = before
            d.page.pump(1.3)
        ask(d)
        n = len(sent(d))
        gone = d.daemon.ports.pop(RB02)
        d.page.pump(1.5)
        res.check(view(d) == "devices" and len(sent(d)) == n and "Nothing was sent" in text(d), "the port goes: closed by itself", text(d))
        d.daemon.ports[RB02] = gone
        d.page.pump(1.3)

        res.check(not kt.errors(d, "devicecommands"), "no JS error", kt.errors(d, "devicecommands")[:3])
    finally:
        kt.close(d)


# Covers: RB-HLR-CMD-140, RB-HLR-CMD-150
def check_results(res):
    d = boot()
    try:
        device(d, SENSOR)
        press(d, "free line")
        type_value(d, "Line", "FOO,1")
        press(d, "send")
        d.page.pump(0.5)
        press(d, "confirm", 1.0)
        res.check(sent(d)[-1] == {"target": SENSOR, "line": "FOO,1", "confirmed": True}, "a free line goes the same way", sent(d)[-1])
        press(d, "back")
        device(d, ENGINE)

        for result, words in (("sent", "Sent, waiting for the device"), ("no answer", "No answer: it may or may not have acted. Look at the device."),
                              ("not readable", "Sent. This port cannot answer."), ("failed", "Not sent"), ("confirmed", "The device understood it")):
            d.daemon.result = result
            d.daemon.answers = ["SYS: " + HTML] if result == "confirmed" else []
            press(d, "free line")
            type_value(d, "Line", "FOO,2")
            press(d, "send")
            d.page.pump(0.5)
            press(d, "confirm", 1.0)
            res.check(words in status(d), "%s: its words" % result, status(d))
            press(d, "back")
        res.check(HTML in status(d) and not d.page.eval("!!document.querySelector('[ui-view] .injected') || !!window.hacked"),
                  "HTML from a device is text", status(d))
        press(d, "history")
        rows = d.page.eval("[...document.querySelectorAll('[ui-view] .addonCommandsRecord')].map(e => e.innerText)")
        res.check(len(rows) == len(d.daemon.history) and "The device understood it" in rows[0] and "FOO,1" in rows[-1] and SENSOR in rows[-1],
                  "the history: every command, the newest first", rows)
        d.shot("devicecommands_history")
        press(d, "back")

        for code, reason in ((403, "only from the screen"), (404, "not in the settings"), (422, "is not valid"),
                             (429, "Too fast"), (503, "This port is closed.")):
            d.daemon.refuse = (code, {"reason": reason + " <i>%d</i>" % code})
            press(d, "free line")
            type_value(d, "Line", "FOO,3")
            press(d, "send")
            res.check(reason + " <i>%d</i>" % code in status(d), "%d shows its reason" % code, status(d))
            press(d, "back")
        res.check(not kt.errors(d, "devicecommands"), "no JS error", kt.errors(d, "devicecommands")[:3])
    finally:
        kt.close(d)


def turn_to(d, name):
    """The knob onto a stop, from wherever it is."""
    names = kt.stops(d)
    here = kt.focus(d).get("index", -1)
    steps = names.index(name) - here
    for _ in range(abs(steps)):
        d.key(kt.NEXT if steps > 0 else kt.PREV, settle=0.03)
    d.page.pump(0.15)
    assert kt.lit(d) == [name], (name, kt.lit(d))


def tap(d, name, wait=0.6):
    turn_to(d, name)
    d.key(kt.TAP)
    d.page.pump(wait)


# Covers: RB-HLR-CMD-140
def check_knob(res):
    d = boot()
    try:
        kt.check_entry(d, res, "devicecommands", lambda: (view(d), len(sent(d))))
        kt.check_walk(d, res, "devices", want=["back"] + sorted(d.daemon.ports), plate="addons/devicecommands")
        kt.check_socket(d, res, "devices")
        tap(d, SENSOR)
        kt.check_walk(d, res, "commands", plate="addons/devicecommands")
        tap(d, "MAGOFS")
        tap(d, "degrees")
        for k in ("-", "1", "2", ".", "5"):
            tap(d, "key " + k, 0.05)
        tap(d, "key 7", 0.05)
        tap(d, "delete", 0.05)
        tap(d, "ok")
        tap(d, "send")
        res.check(view(d) == "ask" and kt.lit(d) == ["cancel"], "the question opens on CANCEL", (view(d), kt.lit(d)))
        d.key(kt.TAP)
        d.page.pump(0.6)
        res.check(view(d) == "values" and len(sent(d)) == 1, "a TAP there sends nothing", sent(d))
        tap(d, "send")
        d.page.pump(0.3)
        tap(d, "confirm", 1.0)
        res.check(sent(d)[-1] == {"target": SENSOR, "name": "MAGOFS", "values": ["-12.5"], "confirmed": True}, "the whole way with the knob only", sent(d))
        res.check("The device understood it" in status(d), "and its result", status(d))
        tap(d, "back")
        tap(d, "history")
        res.check(kt.stops(d) == ["back", "command 1"], "the history can be walked", kt.stops(d))
        kt.check_return(d, res, "devicecommands", "addons/devicecommands", READY)
        res.check(not kt.errors(d, "devicecommands"), "no JS error", kt.errors(d, "devicecommands")[:3])
    finally:
        kt.close(d)


# Every key, brought to the middle: its centre takes the press, and is inside the circle on the round
# panel. Its text is not cut
REACH = """(() => { const out = []; const W = innerWidth, H = innerHeight, round = W == H && W <= 512;
    document.querySelectorAll('[ui-view] [data-keypad]').forEach(e => {
        e.scrollIntoView({block: 'center', behavior: 'instant'});
        const r = e.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2, name = e.dataset.keypadName;
        const hit = document.elementFromPoint(x, y);
        if (!hit || !(hit === e || e.contains(hit))) out.push([name, 'covered', Math.round(x), Math.round(y), hit && hit.className]);
        if (round && [r.left, r.right].some(c => Math.hypot(c - W / 2, y - H / 2) > W / 2)) out.push([name, 'off the circle', Math.round(y)]);
        if (e.scrollWidth > e.clientWidth + 1 || r.left < 0 || r.right > W) out.push([name, 'cut']);
        if (r.height < 40) out.push([name, 'small', Math.round(r.height)]);
    }); return out; })()"""


# Covers: RB-HLR-CMD-140
def check_panels(res):
    for width, height in kt.PANELS:
        d = boot((width, height))
        try:
            label = "%dx%d" % (width, height)
            steps = [("devices", None), ("commands", SENSOR), ("values", "PANEL"), ("text", "roll")]
            for name, step in steps + [("ask", "CAGE")]:
                if name == "ask":
                    press(d, "ok")
                    press(d, "back")
                    ask(d)
                elif step:
                    press(d, step)
                bad = d.page.eval(REACH)
                res.check(view(d) == name and not bad, "%s %s: every key takes a press" % (label, name), (view(d), bad[:4]))
                if name in ("devices", "ask"):
                    kt.check_glass(d, res, "devicecommands " + name, width, height)
                d.page.eval("document.querySelector('[ui-view] .addonCommandsView').scrollIntoView()")
                d.shot("devicecommands_%s_%s" % (label, name))
            visible = d.page.eval("""(() => { const H = innerHeight; const line = document.querySelector('[ui-view] .addonCommandsAsk .addonCommandsLine');
                const key = document.querySelector('[ui-view] [data-keypad-name=confirm]'); key.scrollIntoView({block: 'nearest'});
                return line.getBoundingClientRect().top >= 0 && key.getBoundingClientRect().bottom <= H; })()""")
            res.check(visible, "%s: the line and SEND IT are on the glass together" % label)
        finally:
            kt.close(d)


PARTS = {"offer": check_offer, "send": check_send, "results": check_results, "knob": check_knob, "panels": check_panels}


def main():
    res = Result()
    for name in sys.argv[1:] or PARTS:
        start = time.time()
        PARTS[name](res)
        print("-- %s: %.0f s" % (name, time.time() - start))
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
