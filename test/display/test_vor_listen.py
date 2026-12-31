#!/usr/bin/env python3
"""Listening to the VOR (RBP-003, RB-VOR-IF v2.5): the switch and the published identifier.

The switch is there only for a receiver that sends voraudioactive, with a VOR tuned. It shows what
the receiver says, not what was pressed. The page shows the published identifier in letters and
Morse, and never says that the station is identified: the pilot compares.
"""

import math
import re
import sys

from plates import Display, Result
from test_vor import PANELS, ROUND_RADIUS, boot, posted

BOX = "[ui-view] .addonVorIdent"
BUTTON = "[ui-view] .addonVorListen"
SCOPE = "angular.element(document.querySelector('[ui-view] .addonVorSquare')).scope()"
TEXT = "(e => e ? e.innerText.trim() : null)(document.querySelector('%s'))"
ROWS = "Array.from(document.querySelectorAll('[ui-view] .addonVorIdentRow')).map(e => e.innerText.trim())"
# Each corner of the switch: what is there, and how far it is from the middle of the panel
CORNERS = """(() => { const b = document.querySelector('%s'), r = b.getBoundingClientRect();
    return [[r.left + 2, r.top + 2], [r.right - 2, r.top + 2], [r.left + 2, r.bottom - 2], [r.right - 2, r.bottom - 2]]
        .map(([x, y]) => ({x, y, reached: b.contains(document.elementFromPoint(x, y))})); })()""" % BUTTON
# The box of the switch and the identifiers, and the text beside it that it must not cover
ROOM = """(() => { const b = document.querySelector('%s').getBoundingClientRect(), out = [];
    document.querySelectorAll('[ui-view] .addonVorLabelTopLeft, [ui-view] .addonVorLabelTopRight, [ui-view] .addonVorLabelTopCenter').forEach(e => {
        const range = document.createRange(); range.selectNodeContents(e);
        Array.from(range.getClientRects()).forEach(r => { if (r.width > 1 && Math.min(r.right, b.right) - Math.max(r.left, b.left) > 1
            && Math.min(r.bottom, b.bottom) - Math.max(r.top, b.top) > 1) out.push([r.left, r.top, r.right, r.bottom]); }); });
    return {covers: out, box: [b.left, b.top, b.right, b.bottom]}; })()""" % BOX
CLAIMS = re.compile(r"identified|verified|confirmed|ident ok|valid|correct|match", re.I)
WORDS = {0: "LISTEN", 1: "LISTENING", 2: "VOICE ON", 3: "WAITING", 4: "NO SOUND"}


def vor(khz=113200, status=5, snr=40, **more):
    return dict({"vorfreq": khz / 1000, "vorfreqactive": khz, "vorradial": 120, "vorsnr": snr, "voram": 30, "vorsub": 29, "vorstatus": status}, **more)


def frame(d, wait=0.5, **values):
    d.srv.push("/bridge/float/ws", values)
    d.page.pump(wait)
    d.page.eval(SCOPE + ".$apply()")


def click(d):
    before = len(posted(d))
    r = d.page.eval("(r => [r.left + r.width / 2, r.top + r.height / 2])(document.querySelector('%s').getBoundingClientRect())" % BUTTON)
    for kind in ("mousePressed", "mouseReleased"):
        d.page.send("Input.dispatchMouseEvent", type=kind, x=r[0], y=r[1], button="left", clickCount=1)
    d.page.pump(0.5)
    return posted(d)[before:]


# Covers: RB-HLR-DSP-210
def check_switch(d, res, label, seen):
    """RBP-003-10."""
    text = lambda: d.page.eval(TEXT % BUTTON)
    frame(d, **vor())
    res.check(text() is None and len(d.page.eval(ROWS)) == 1, "%-9s a receiver that sends no voraudioactive: no switch, the identifier is there" % label)
    frame(d, **vor(voraudioactive=0))
    corners = d.page.eval(CORNERS)
    res.check(text() == "LISTEN" and all(c["reached"] for c in corners), "%-9s the switch, and every corner can be pressed" % label, (text(), corners))
    if label == "480x480":
        far = max(math.hypot(c["x"] - 240, c["y"] - 240) for c in corners)
        res.check(far <= ROUND_RADIUS, "%-9s it is on the glass" % label, far)
    res.check(click(d) == [{"voraudio": 1}] and text() == "LISTEN", "%-9s a press asks for the sound, and shows nothing before the receiver answers" % label, text())
    frame(d, **vor(voraudioactive=1, voraudio=1))
    res.check(text() == "LISTENING" and click(d) == [{"voraudio": 0}], "%-9s the receiver plays; a press asks to stop" % label, text())
    d.shot("vor_listen_%s" % label)
    # The head goes round the centre with the course. Its triangle is the outer half (Hsi.css):
    # that part tells the direction, and no word or switch may cover it
    r = d.page.eval("""(() => { const c = document.querySelector('#vorHSI .hsi-course'), was = c.style.transform; c.style.transform = 'none';
        const s = document.querySelector('#vorHSI').getBoundingClientRect(), x = s.left + s.width / 2, y = s.top + s.height / 2;
        const a = document.querySelector('#vorHSI .hsi-arrow').getBoundingClientRect(), head = y - (a.top + a.bottom) / 2, tail = y - a.bottom; c.style.transform = was;
        const b = document.querySelector('%s').getBoundingClientRect(), i = document.querySelector('%s').getBoundingClientRect();
        const w = document.querySelector('[ui-view] .addonVorLabelTopCenter').getBoundingClientRect();
        const far = r => Math.max(...[r.left, r.right].flatMap(p => [r.top, r.bottom].map(q => Math.hypot(p - x, q - y))));
        return {head: head, tail: tail, button: far(b), word: far(w), ident: i.bottom - y}; })()""" % (BUTTON, BOX))
    res.check(max(r["button"], r["word"]) <= r["head"] and r["ident"] <= r["tail"], "%-9s the point of the course pointer never goes behind the word or the switch" % label, r)


# Covers: RB-HLR-DSP-210, RB-HLR-DSP-220
def check_states(d, res, label, seen):
    """RBP-003-10, RBP-003-50."""
    for value, word in WORDS.items():
        frame(d, **vor(voraudioactive=value, snr=41 + value))
        now = d.page.eval(TEXT % BUTTON)
        seen.append(d.page.eval("document.querySelector('[ui-view]').innerText"))
        res.check(now == word and d.page.eval(SCOPE + ".vorShown()") == 5, "%-9s voraudioactive %d: %s, and the bearing stays" % (label, value, word), now)
    frame(d, **{"vorfreq": 109.9, "vorfreqactive": 0, "vorstatus": 0, "locfreqactive": 109900, "locstatus": 5, "voraudioactive": 0})
    res.check(d.page.eval(TEXT % BOX) is None, "%-9s a localizer: no switch and no VOR identifier" % label)
    seen.append(d.page.eval("document.querySelector('[ui-view]').innerText"))
    frame(d, **vor(khz=0, status=0, voraudioactive=0))
    res.check(d.page.eval(TEXT % BOX) is None, "%-9s off: no switch and no identifier" % label)
    seen.append(d.page.eval("document.querySelector('[ui-view]').innerText"))


# Covers: RB-HLR-DSP-215
def check_ident(d, res, label, seen):
    """RBP-003-40."""
    frame(d, **vor(khz=116400, voraudioactive=0))
    res.check(d.page.eval(ROWS) == ["AVI .- ...- ..", "BAR -... .- .-."], "%-9s a shared channel, nothing picked: both identifiers" % label, d.page.eval(ROWS))
    room = d.page.eval(ROOM)
    b, far = room["box"], 0
    if label == "480x480":
        far = max(math.hypot(x - 240, y - 240) for x in (b[0], b[2]) for y in (b[1], b[3]))
    res.check(not room["covers"] and far <= ROUND_RADIUS, "%-9s with two identifiers it covers no value and stays on the glass" % label, (room, far))
    d.shot("vor_listen_two_%s" % label)
    for name, khz, row in (("Bari", 116400, "BAR -... .- .-."), ("Pisa", 112100, "PIS .--. .. ...")):
        d.page.eval("(s => { const e = s.vorList.find(v => v.name === '%s' && v.freq == %s); s.setFrequency(e.freq, e.name, e); s.$apply(); })(%s)" % (name, khz / 1000, SCOPE))
        frame(d, **vor(khz=khz, voraudioactive=0))
        res.check(d.page.eval(ROWS) == [row], "%-9s %s picked: its own identifier" % (label, name), d.page.eval(ROWS))
    frame(d, **vor(khz=113950, voraudioactive=0))
    res.check(d.page.eval(ROWS) == [], "%-9s a channel that is not in the list: no identifier" % label, d.page.eval(ROWS))


# Covers: RB-HLR-DSP-210
def check_stopped(d, res, label, seen):
    """RBP-003-10: a receiver that was killed leaves its last values on the bridge."""
    frame(d, **vor(voraudioactive=1))
    d.page.pump(7.2)    # longer than the limit of RB-HLR-DSP-200
    now = d.page.eval(TEXT % BUTTON)
    seen.append(d.page.eval("document.querySelector('[ui-view]').innerText"))
    res.check(now == "NO DATA", "%-9s the receiver stops: it does not go on saying LISTENING" % label, now)
    frame(d, **vor(voraudioactive=1, snr=44))
    res.check(d.page.eval(TEXT % BUTTON) == "LISTENING", "%-9s it measures again: LISTENING" % label)


def main():
    res = Result()
    for width, height in PANELS:
        with Display() as d:
            label, seen = "%dx%d" % (width, height), []
            boot(d, width, height)
            for check in (check_switch, check_states, check_ident, check_stopped) if width < 1000 else (check_switch, check_states):
                check(d, res, label, seen)
            claims = [m.group(0) for t in seen for m in CLAIMS.finditer(t)]
            res.check(seen and not claims, "%-9s no word says that the station is identified" % label, claims)
            res.check(not d.js_errors(), "%-9s no errors" % label, d.js_errors()[:2])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
