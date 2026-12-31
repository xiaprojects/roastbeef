#!/usr/bin/env python3
"""A VOR receiver that has died (RB-VOR-IF v2.6, 3.17 and 4.2), and the words on the ILS page.

rb-vor changes vorheartbeat every 2 s while a channel is selected. A receiver that was killed leaves
its last values on the bridge: a localizer on course is then a centred bar that nobody measures.
"""

import sys

from plates import Display, Result
from test_vor_gs import DIAMOND, ils
from test_vor_loc import BAR, SCOPE, SHOWS, boot, vor

LEFT = "document.querySelector('[ui-view] .addonVorLabelTopLeft').innerText"
# The lines of text of a label, as boxes
BOXES = """(q => { const r = document.createRange(); r.selectNodeContents(document.querySelector(q));
    return [...r.getClientRects()].filter(b => b.width > 1).map(b => [b.left, b.top, b.right, b.bottom]); })('[ui-view] .addonVor%s')"""


class Receiver:
    def __init__(self, d):
        self.d, self.n = d, 997      # it wraps in this test

    def send(self, values, beat=True, wait=0.3):
        if beat:
            self.n = (self.n + 1) % 1000
        self.d.srv.push("/bridge/float/ws", dict(values, vorheartbeat=self.n))
        self.d.page.pump(wait)
        self.d.page.eval(SCOPE + ".$apply()")

    def quiet(self, values, seconds):
        """The bridge goes on for another sender: the same values and the same beat."""
        for i in range(int(seconds / 0.5)):
            self.send(dict(values, ias_mps=40 + i), beat=False, wait=0.5)


def sees(d):
    return (d.page.eval(SHOWS)[0], d.page.eval(BAR)["drawn"], any(x["drawn"] for x in d.page.eval(DIAMOND)),
            d.page.eval(SCOPE + ".HSI.showCourse"))


# Covers: RB-HLR-DSP-201
def check_beat(d, res, label):
    rx = Receiver(d)
    both = ils(False, 0, locdev=0, gsdev=0)
    # Steady for 8 s: nothing changes but the beat
    for values, want, what in ((both, ("LOC", True, True, True), "an ILS on course"),
                               (vor(), ("FIX", False, False, True), "a steady VOR")):
        seen = set()
        for _ in range(4):
            rx.send(values, wait=2.0)
            seen.add(sees(d))
        res.check(seen == {want}, "%-9s %s, only the beat changes: it stays" % (label, what), seen)
    # Killed. VOR, both halves, and one half on a shared dongle
    for values, live, dead in ((vor(), "FIX", ("NO DATA", False, False, False)),
                               (both, "LOC", ("NO DATA", False, False, True)),
                               (ils(True, 1, gsdev=0), "GS", ("NO DATA", False, False, True))):
        rx.send(values)
        rx.quiet(values, 4.5)
        res.check(sees(d)[0] == live, "%-9s %s, 5 s without a beat: it stays" % (label, live), sees(d))
        rx.quiet(values, 2.5)
        left = d.page.eval(LEFT)
        res.check(sees(d) == dead and left.count("--") == 3, "%-9s %s, 7 s without a beat: NO DATA, no bar, no marker, no values" % (label, live),
                  (sees(d), left))
        rx.send(values)
        res.check(sees(d)[0] == live and "--" not in d.page.eval(LEFT), "%-9s it beats again: %s" % (label, live), sees(d))
    # A dongle that is missing is not a dead receiver
    for _ in range(4):
        rx.send(vor(status=1), wait=2.0)
    res.check(sees(d)[0] == "NO SIGNAL", "%-9s no signal, but it beats: NO SIGNAL" % label, sees(d))
    rx.quiet(vor(status=1), 7)
    res.check(sees(d)[0] == "NO DATA", "%-9s no signal and no beat: NO DATA" % label, sees(d))
    # Nothing selected: it does not beat, and that is OFF
    off = vor(status=0, khz=0)
    rx.send(off, beat=False)
    rx.quiet(off, 7)
    res.check(sees(d)[0] == "OFF", "%-9s nothing selected, no beat: OFF" % label, sees(d))
    rx.send(vor(status=2), beat=False)
    res.check(sees(d)[0] == "TUNING", "%-9s a channel is selected and its first beat comes later: TUNING, no flash of NO DATA" % label, sees(d))


def check_words(d, res, label):
    """Every ILS of the list: the name and the channel stay off the values, and off the notice."""
    rx, bad = Receiver(d), []
    for name, freq in d.page.eval("%s.vorList.filter(%s.isLocalizer).map(e => [e.name, e.freq])" % (SCOPE, SCOPE)):
        d.page.eval("(s => { const e = s.vorList.find(v => v.name === %r && v.freq == %s); s.setFrequency(e.freq, e.name, e); })(%s)" % (name, freq, SCOPE))
        rx.send(dict(ils(False, 0), vorfreq=freq, locfreqactive=round(freq * 1000)), wait=0.05)
        d.page.pump(0.05)
        d.page.eval(SCOPE + ".$apply()")
        shown = d.page.eval(SCOPE + ".items.locname")
        right = d.page.eval(BOXES % "LabelTopRight")
        for other in ("LabelTopLeft", "LocNotice", "LabelTopCenter"):
            if any(min(a[2], b[2]) - max(a[0], b[0]) > 1 and min(a[3], b[3]) - max(a[1], b[1]) > 1
                   for a in right for b in d.page.eval(BOXES % other)):
                bad.append((name, other))
        if shown != name:
            bad.append((name, shown))
    res.check(not bad, "%-9s no ILS name covers the values, the status or the notice" % label, bad[:4])


def main():
    res = Result()
    sizes = [tuple(map(int, s.split("x"))) for s in sys.argv[1:]] or [(480, 480), (1024, 600)]
    for width, height in sizes:
        with Display() as d:
            boot(d, width, height)
            label = "%dx%d" % (width, height)
            check_words(d, res, label)
            check_beat(d, res, label)
            res.check(not d.js_errors(), "%-9s no errors" % label, d.js_errors()[:2])
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
