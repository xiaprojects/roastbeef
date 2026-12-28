"""The voice plate on the knob helper, through the real key paths.

docs/tech-debt/keypad-page-navigation.md 3.4: PUSH TO TALK, WAKE WORD, then Enable Audio;
TAP is a touch on the button. The name of the display is shown, not set: Settings > Display does.
PUSH TO TALK is red and does nothing while no voice recognition runs (rb-platform RBP-001-30).
"""

import sys

import keypadtest as kt
from plates import Result

READY = "[ui-view] [data-keypad]"
STORE = "[localStorage.getItem('displayName'), localStorage.getItem('Display_Audio_Enabled')]"
NAME = "document.querySelector('[ui-view] .voiceDisplayName').textContent.replace(/\\s+/g, ' ').trim()"
WANT = ["PUSH TO TALK", "WAKE WORD ON", "Enable Audio"]
BRIDGE_ON = {"voice_recognition": 1, "voice_tts": 1, "voice_wakeword": 1, "voice_trigger": 0}
BUTTONS = """[...document.querySelectorAll('[ui-view] [data-keypad]')].slice(0, 2)
    .map(e => [e.textContent.trim(), ['btn-danger', 'btn-primary', 'btn-success', 'btn-info', 'btn-default']
        .filter(c => e.classList.contains(c)).join(' ')])"""
RED = [["PUSH TO TALK", "btn-danger"], ["WAKE WORD OFF", "btn-default"]]
READY_TO_TALK = [["PUSH TO TALK", "btn-primary"], ["WAKE WORD ON", "btn-info"]]


def recognition_on(d):
    d.srv.rest["/bridge/float"] = dict(BRIDGE_ON)


def check_push_to_talk(res):
    """Red and dead while nobody listens, as before otherwise: the bridge at load, then its socket."""
    for label, bridge, want, posts in (
            ("recognition on", BRIDGE_ON, READY_TO_TALK, 2),
            ("recognition off", dict(BRIDGE_ON, voice_recognition=0, voice_wakeword=0), RED, 0),
            ("recognition off, a press left on the bridge",
             dict(BRIDGE_ON, voice_recognition=0, voice_trigger=1), RED, 0),
            ("an rbvoice from before the key", {"voice_wakeword": 1, "voice_trigger": 0}, READY_TO_TALK, 2),
            ("no rbvoice", {}, RED, 0)):
        d = kt.boot(setup=lambda d: d.srv.rest.update({"/bridge/float": dict(bridge)}))
        try:
            kt.route(d, "voice", READY, len(WANT))
            got = d.page.eval(BUTTONS)
            res.check(got == want, "%s: the two buttons" % label, got)
            d.page.eval("""window.voicePosts = 0; (() => { const send = XMLHttpRequest.prototype.send;
                XMLHttpRequest.prototype.send = function (b) { if (b) window.voicePosts++; return send.call(this, b); }; })()""")
            for n in (0, 1):
                d.page.eval("document.querySelectorAll('[ui-view] [data-keypad]')[%d].click()" % n)
            d.page.pump(0.3)
            got = d.page.eval("window.voicePosts")
            res.check(got == posts, "%s: a press writes to the bridge %d times" % (label, posts), got)
            if label == "recognition on":
                for value, colour in ((0, "btn-danger"), (1, "btn-primary")):
                    d.srv.push("/bridge/float/ws", dict(BRIDGE_ON, voice_recognition=value))
                    d.page.pump(0.4)
                    got = d.page.eval(BUTTONS)[0]
                    res.check(got == ["PUSH TO TALK", colour],
                              "voice_recognition turns %d with the page open" % value, got)
            res.check(not kt.errors(d, "voice"), "%s: no JS error" % label, kt.errors(d, "voice")[:3])
        finally:
            kt.close(d)


def main():
    res = Result()
    check_push_to_talk(res)
    d = kt.boot(setup=recognition_on)
    try:
        d.page.eval("localStorage.removeItem('displayName'); localStorage.removeItem('Display_Audio_Enabled')")
        kt.route(d, "voice", READY, len(WANT))
        kt.check_entry(d, res, "voice", lambda: d.page.eval(STORE))
        kt.check_walk(d, res, "voice", WANT, plate="voice")
        kt.check_socket(d, res, "voice")
        got = d.page.eval(NAME)
        res.check(got == "This display has no name: it obeys every voice command", "no name: the page says it", got)
        kt.go_to(d, 2)
        d.key(kt.TAP)
        res.check(d.page.eval(STORE)[1] == "true", "TAP on Enable Audio enables it", d.page.eval(STORE))
        res.check(d.page.eval(STORE)[0] is None, "no control of the page sets a name", d.page.eval(STORE))
        d.page.eval("localStorage.setItem('displayName', 'Tablet sx')")
        d.show("emsegt", None)
        kt.route(d, "voice", READY, len(WANT))
        res.check(d.page.eval(NAME) == "This display: Tablet sx", "with a name: the page shows it", d.page.eval(NAME))
        kt.check_return(d, res, "voice", "voice", READY)
        res.check(not kt.errors(d, "voice"), "no JS error", kt.errors(d, "voice")[:3])
        d.page.eval("localStorage.removeItem('displayName')")
    finally:
        kt.close(d)
    for width, height in kt.PANELS:
        d = kt.boot((width, height), setup=recognition_on)
        try:
            kt.route(d, "voice", READY, len(WANT))
            kt.check_glass(d, res, "voice", width, height)
        finally:
            kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
