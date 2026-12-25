#!/usr/bin/env python3
"""The Stratux web interface (web/plates, not the RB-01 display): the Spoken Alerts (TTS)
switch on the settings page posts Alerts_Tts, and the weather page asks the daemon for the
METARs and TAFs of the watch list (/wx/*, main/wx.go) and shows what comes back on /weather.
"""

import json
import sys

from cdp import Chrome
from plates import WEB, Result
from rbserver import FakeStratux

METAR = [{"icaoId": "LIRZ", "obsTime": 1, "rawOb": "METAR LIRZ 251250Z 04005KT 9999 FEW030 05/03 Q1021"}]
TAF = [{"icaoId": "LIRZ", "rawTAF": "TAF LIRZ 251100Z 2512/2612 04008KT 9999 SCT030"}]


def asked(page):
    """The /wx requests the page has made, by its own resource timings."""
    return page.eval("performance.getEntriesByType('resource').map(e => e.name).filter(n => n.indexOf('/wx/') >= 0)")


def weather(srv, page, watch):
    srv.settings["WatchList"] = watch
    page.goto("about:blank")
    page.goto(srv.url + "/index.html#/weather")
    page.wait("!!document.querySelector('[ui-view], ui-view') && document.body.innerText.indexOf('Connected') >= 0",
              label="weather page")
    page.pump(1.5)
    return asked(page)


def main():
    r = Result()
    srv = FakeStratux(WEB)
    srv.settings["Alerts_Tts"] = True
    srv.rest["/wx/metar"], srv.rest["/wx/taf"] = METAR, TAF
    srv.start()
    page = Chrome.launch(window="1024,768")
    try:
        page.goto(srv.url + "/index.html#/settings")
        switch = "[ng-model=\"Alerts_Tts\"], [ng-model='Alerts_Tts']"
        page.wait("!!document.querySelector(%s)" % json.dumps(switch), label="the switch")
        page.pump(1.0)
        on = "angular.element(document.querySelector(%s)).scope().$eval('Alerts_Tts')" % json.dumps(switch)
        r.check(page.eval(on) is True, "the switch shows the daemon's Alerts_Tts")
        page.eval("document.querySelector(%s).scrollIntoView({block: 'center'})" % json.dumps(switch))
        page.pump(0.3)
        page.click(switch.split(",")[0])
        page.pump(1.0)
        sent = [json.loads(b) for p, b in srv.posted if p.startswith("/setSettings")]
        r.check({"Alerts_Tts": False} in sent, "a press posts Alerts_Tts off", sent)

        got = weather(srv, page, "lirz, limc bad!x")
        r.check(any("/wx/metar?" in u for u in got) and any("/wx/taf?" in u for u in got),
                "the weather page asks for METARs and TAFs", got)
        r.check(got and all("LIRZ" in u and "LIMC" in u and "BAD" not in u for u in got),
                "of the watch list, in capitals, without what is no station")
        r.check("04005KT" in page.eval("document.body.innerText"), "a report that comes back is shown")

        r.check(weather(srv, page, "") == [], "an empty watch list asks for nothing")
        del srv.rest["/wx/metar"], srv.rest["/wx/taf"]
        weather(srv, page, "LIRZ")
        r.check("Connected" in page.eval("document.body.innerText"), "a daemon without /wx: the page still works")
    finally:
        page.close()
        srv.stop()
    print("\n%d/%d checks passed" % (len(r.checks) - len(r.failed), len(r.checks)))
    return 1 if r.failed else 0


if __name__ == "__main__":
    sys.exit(main())
