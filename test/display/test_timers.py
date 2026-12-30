"""The timers plate shows a stopped timer at the value it was stopped at (issue #281).

The clock of the page is moved forward, so that 25 minutes take a second. Every list is pushed on
/timers/ws as the daemon does after each change of any timer.
"""

import json
import re
import sys

import keypadtest as kt
from plates import Result

READY = "[ui-view] #timer_create"
CLOCK = """(() => {
    const Real = Date;
    window.clockOffset = 0;
    window.Date = class extends Real {
        constructor(...a) { if (a.length) super(...a); else super(Real.now() + window.clockOffset * 1000); }
        static now() { return Real.now() + window.clockOffset * 1000; }
    };
})()"""
SCOPE = "angular.element(document.querySelector('[ui-view] #timer_create')).scope()"


def timer(countdown):
    return {"CountDown": countdown, "Epoch": 0, "Status": False, "Fired": False}


def text(d, n):
    return d.page.eval("document.querySelector('[ui-view] #timer_%d .panel-body > div').textContent.trim()" % n)


def red(d, n):
    return d.page.eval("!!document.querySelector('[ui-view] #timer_%d .timerTriggered')" % n)


def seconds(s):
    return int(s[:-3]) * 60 + int(s[-2:])


def push(d):
    """The daemon's list, on /timers/ws."""
    d.srv.push("/timers/ws", d.srv.rest["/timers"])
    d.page.pump(0.3)


def press(d, n, action):
    """A touch; the fake daemon stores what the page posts and sends the list back."""
    count = len(d.srv.posted)
    d.page.eval("document.querySelector('[ui-view] [data-keypad-name=\"Timer %d %s\"]').click()" % (n + 1, action))
    for _ in range(20):
        d.page.pump(0.1)
        if len(d.srv.posted) > count:
            break
    for path, body in d.srv.posted[count:]:
        if re.sub("/+", "/", path) == "/timers" and body:
            for i, t in json.loads(body).items():
                d.srv.rest["/timers"][int(i)] = {k: t[k] for k in timer(0)}
    push(d)


def later(d, s):
    d.page.eval("window.clockOffset += %d" % s)
    d.page.pump(1.3)  # one tick of the page


def main():
    res = Result()
    d = kt.boot(setup=lambda d: d.srv.rest.update({"/timers": [timer(0), timer(1200), timer(0)]}))
    try:
        d.page.eval(CLOCK)
        kt.route(d, "timers", READY)
        d.page.wait("document.querySelectorAll('[ui-view] [id^=timer_] .fa-trash').length == 3", timeout=10, label="timers")

        held = {}
        for n, what, low, high in ((0, "chronometer", 90, 95), (1, "20 min countdown", 1105, 1110)):
            press(d, n, "START")
            later(d, 90)
            running = seconds(text(d, n))
            res.check(low <= running <= high, "%s: runs while started" % what, text(d, n))
            press(d, n, "STOP")
            held[n] = text(d, n)
            res.check(abs(seconds(held[n]) - running) <= 1, "%s: STOP holds the value" % what, (running, held[n]))
        later(d, 1500)
        push(d)  # any other timer changed
        res.check({n: text(d, n) for n in held} == held, "25 min later both still show it", (held, text(d, 0), text(d, 1)))
        res.check(not red(d, 1), "the stopped countdown is not red")

        press(d, 0, "START")
        res.check(seconds(text(d, 0)) <= 2, "START begins again from zero, as before", text(d, 0))
        press(d, 0, "STOP")

        # A timer above is deleted: the held value goes with its own timer
        before = text(d, 1)
        del d.srv.rest["/timers"][0]
        push(d)
        res.check(text(d, 0) == before, "a deleted timer does not leave its value to the next one", (before, text(d, 0)))
        res.check(text(d, 1) == "00:00", "nor to the one after that", text(d, 1))

        # A page opened after the STOP does not know the value: the whole countdown, not 00:00
        d.show("alerts", "[ui-view]", timeout=25)
        kt.route(d, "timers", READY)
        d.page.pump(0.5)
        res.check(text(d, 0) == "20:00" and not red(d, 0), "a page opened later shows the whole countdown", text(d, 0))

        # A countdown that ends still fires
        press(d, 0, "START")
        later(d, 1201)
        res.check(red(d, 0), "a running countdown turns red at its end", text(d, 0))
        d.srv.rest["/timers"][0]["Fired"] = True
        push(d)
        res.check(red(d, 0), "and stays red with the daemon's list")
        press(d, 0, "STOP")
        res.check(not red(d, 0), "STOP clears the red")
        res.check(not kt.errors(d, "timers"), "no JS error", kt.errors(d, "timers")[:3])
    finally:
        kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
