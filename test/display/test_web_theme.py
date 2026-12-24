"""The theme of the old web UI (/index.html, not RB-01): each browser keeps its own choice.

Checks that a browser with nothing stored is dark even when the daemon's settings say
otherwise (an old one still sends DarkMode), that the switch in Settings changes the theme at
once, survives a reload and posts nothing, that a second browser is not affected, and that
the RB-01 display ignores the choice (#247, docs/tech-debt/day-night-mode.md).
"""

import sys

from plates import Display, Result

DARK = ("(document.getElementById('themeStylesheet').getAttribute('href') || '')"
        ".endsWith('dark-mode.css')")
SWITCH = "ui-switch[ng-model=DarkMode]"
STORED = "localStorage.getItem('DarkMode')"


def open_page(d, hash_="#/settings"):
    d.page.goto("about:blank")
    d.page.goto(d.srv.url + "/index.html" + hash_)
    d.page.wait("!!document.querySelector('%s')" % SWITCH, timeout=20, label="theme switch")
    d.page.pump(0.5)


def switch_on(d):
    return d.page.eval("document.querySelector('%s').classList.contains('active')" % SWITCH)


def press(d):
    d.page.eval("document.querySelector('%s').scrollIntoView({block: 'center'})" % SWITCH)
    d.page.pump(0.2)
    d.page.click(SWITCH)
    d.page.pump(0.5)


def main():
    res = Result()
    with Display() as d:
        d.srv.settings["DarkMode"] = False      # what an old daemon may still send
        open_page(d)
        res.check(d.page.eval(STORED) is None and d.page.eval(DARK) and switch_on(d),
                  "nothing stored: dark, whatever the daemon says")

        d.srv.posted.clear()
        press(d)
        res.check(not d.page.eval(DARK) and not switch_on(d), "the switch turns the theme light at once")
        res.check(d.page.eval(STORED) == "false", "the choice is stored in this browser")
        res.check(not [p for p in d.srv.posted if p[0].startswith("/setSettings")],
                  "nothing is posted to the daemon", d.srv.posted)

        open_page(d)
        res.check(not d.page.eval(DARK) and not switch_on(d), "still light after a reload")

        d.page.goto(d.srv.url + "/RB-01/index.html")
        d.page.wait("typeof angular !== 'undefined'", timeout=20)
        res.check(d.page.eval("getComputedStyle(document.querySelector('.app-body')).backgroundColor")
                  == "rgb(0, 0, 0)", "RB-01 stays black with the light theme stored")

        open_page(d)
        press(d)
        res.check(d.page.eval(DARK) and switch_on(d) and d.page.eval(STORED) == "true",
                  "the switch turns it dark again")
        press(d)                                # leave this browser light

    with Display() as other:
        open_page(other)
        res.check(other.page.eval(DARK), "another browser is still dark")

    print("%d/%d" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
