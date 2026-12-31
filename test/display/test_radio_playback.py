"""The recordings on the radio page: the 20 newest of the radio and of the microphone, newest first, and
the list follows the folder. Issue #210."""

import sys

import keypadtest as kt
from plates import Result

ROWS = """[...document.querySelectorAll('[ui-view] tr[id^=radio_playback_]')].map(e =>
    [angular.element(e).scope().playback.Name, e.children[2].textContent.trim()])"""


def recording(minute, prefix="radio", size=30000):
    name = "%s_20261117_10%02d00_121500000.mp3" % (prefix, minute)
    return {"Name": name, "Source": "RTL", "Path": "/playback/" + name, "Size": size,
            "ModTime": "2026-11-17T10:%02d:00+01:00" % minute, "Frequency": ""}


def shown(d, items):
    """The rows for a list the daemon sends, in the order of the names, as it does."""
    d.srv.set_rest("/playback", sorted(items, key=lambda p: p["Name"]))
    d.page.pump(0.7)
    return d.page.eval(ROWS)


def names(items):
    return [p["Name"] for p in items]


def main():
    res = Result()
    mixed = [recording(n, "vrin" if n % 3 else "radio") for n in range(25)]

    def setup(d):
        d.srv.rest["/playback"] = sorted(mixed, key=lambda p: p["Name"])
        d.srv.rest["/playback/"] = d.srv.rest["/playback"]

    d = kt.boot((1280, 1000), setup=setup)
    try:
        d.show("radio", "[ui-view] tr[id^=radio_playback_]")
        d.page.pump(0.5)
        rows = d.page.eval(ROWS)
        res.check([r[0] for r in rows] == names(mixed[:4:-1]), "the 20 newest of both, the newest first", rows)
        few = [recording(n) for n in range(3)]
        rows = shown(d, few)
        res.check([r[0] for r in rows] == names(few[::-1]), "a shorter list", rows)
        few = few[1:] + [recording(30)]
        rows = shown(d, few)
        res.check([r[0] for r in rows] == names(few[::-1]), "one deleted and one new: the new one is shown", rows)
        few[-1]["Size"] = 90000
        rows = shown(d, few)
        res.check(rows[0][1] == "30s", "a recording that goes on: its new length", rows)
        for _ in range(12):
            d.key(kt.NEXT, settle=0.03)
        rows = shown(d, [])
        res.check(rows == [], "all deleted: an empty list", rows)
        d.key(kt.NEXT)
        d.key(kt.PREV)
        rows = shown(d, few)
        res.check(len(rows) == 3, "and the next ones come", rows)
        res.check(not kt.errors(d, "radio"), "no JS error", kt.errors(d, "radio")[:3])
    finally:
        kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
