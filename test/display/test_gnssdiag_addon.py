"""The GNSS diagnostics addon (#/addons/gnssdiag): the state of the receiver in one word, the sky map, the signals,
the satellite list, the numbers and the trend.

The satellites are the snapshot of the real aircraft (25 tracked, 16 received, 13 used); the
/status and /situation streams come from the sensors suite's daemon stand-in (Feeder), with
fresh stamps on the uptime clock. Checks each verdict (OK, NO FIX, POOR, WEAK, DEAD RECKONING,
STALE, NOT FOUND, OFF, INTERFERENCE, JAMMED, ANTENNA, SPOOFING), that nothing old is shown once the receiver is silent, the pixels of
the sky map at a satellite's azimuth and elevation, the knob, and on every panel that the text
is on the glass and every button takes a press at its corners.
The addon is not in the fixture's /addons: the suite adds it. Screenshots: shots/gnssdiag_*.png.
"""

import copy
import math
import sys

import keypadtest as kt
from plates import Result
from test_sensors_addon import Feeder

READY = "[ui-view] .addonGnssdiagView .addonGnssdiagTab"
ADDON = {"controller": "GnssdiagCtrl", "hash": "/addons/gnssdiag", "html": "addons/gnssdiag.html",
         "js": "addons/js/gnssdiag.js", "name": "gnssdiag"}
VIEWS = ["SKY", "SIGNAL", "LIST", "DATA", "TREND"]
STATUS = {"Version": "test", "GPS_connected": True, "GPS_detected_type": 0x18, "GPS_NetworkRemoteIp": "",
          # the RB-01's own receiver (docs/hardware/gps-authenticity.md), jamming monitor on
          "GNSS_Firmware": "2.01 (75331)", "GNSS_Hardware": "00080000", "GNSS_Module": "", "GNSS_Protocol": "15.00",
          "GNSS_RF_AgeMs": 900, "GNSS_Jamming": 1, "GNSS_JammingCW": 49, "GNSS_Noise": 85, "GNSS_AGC": 2808,
          "GNSS_Antenna": 2, "GNSS_AntennaPower": 1, "GNSS_Status_AgeMs": 900, "GNSS_Spoofing": 0, "GNSS_FirstFixMs": 28500,
          "GNSS_RAIM_AgeMs": 400, "GNSS_RAIM_ErrorH": 2.1, "GNSS_RAIM_ErrorV": 3.2, "GNSS_RAIM_FailedSat": ""}
SITUATION = {
    "GPSFixQuality": 2, "GPSHorizontalAccuracy": 2.4, "GPSVerticalAccuracy": 2.8, "GPSHDOP": 0.8, "GPSPDOP": 1.7,
    "GPSNACp": 11, "GPSLatitude": 43.104656, "GPSLongitude": 12.2511215, "GPSAltitudeMSL": 762.8,
    "GPSHeightAboveEllipsoid": 907.8, "GPSGeoidSep": 145.0, "GPSGroundSpeed": 95.0, "GPSTrueCourse": 90.0,
    "GPSVerticalSpeed": 5.0, "GPSTime": "2026-09-12T17:30:01.68Z", "GPSPositionSampleRate": 10.0,
    "GPSSatellitesTracked": 25, "GPSLastValidNMEAMessage": "$GNGST,173001.60,35,,,,0.93,0.74,1.4*41",
}

HEAD = """[document.querySelector('[ui-view] .addonGnssdiagVerdict').textContent.trim(),
           document.querySelector('[ui-view] .addonGnssdiagReason').textContent.trim()]"""
ROWS = """[...document.querySelectorAll('[ui-view] .addonGnssdiagRow:not(.addonGnssdiagRowHead)')]
          .map(r => [...r.children].map(c => c.textContent.trim()))"""
PAIRS = """Object.fromEntries([...document.querySelectorAll('[ui-view] .addonGnssdiagGroup')].flatMap(g =>
    [...g.querySelectorAll('.addonGnssdiagPair')].map(p =>
        [g.querySelector('.addonGnssdiagGroupName').textContent + '/' + p.children[0].textContent, p.children[1].textContent])))"""
SYSTEMS = "[...document.querySelectorAll('[ui-view] .addonGnssdiagSystem')].map(e => e.textContent.replace(/\\s+/g, ' ').trim())"
# How many pixels of the sky canvas are not black, and the colour at an azimuth and elevation
# (a little off the centre, beside the satellite's name)
SKY_PIXEL = """((az, el) => {
    const c = document.querySelector('[ui-view] #addonGnssdiagSkyCanvas'), k = window.devicePixelRatio || 1;
    const font = Math.max(10, Math.min(innerWidth, innerHeight) * 0.024);
    const w = c.width / k, h = c.height / k, R = Math.min(w, h) / 2 - font * 1.4, r = (90 - el) / 90 * R, a = az * Math.PI / 180;
    const x = w / 2 + r * Math.sin(a), y = h / 2 - r * Math.cos(a) - font * 0.65;
    return [...c.getContext('2d').getImageData(Math.round(x * k), Math.round(y * k), 1, 1).data].slice(0, 3); })(%s, %s)"""
INK = """(id => { const c = document.querySelector('[ui-view] #' + id);
    if (!c.offsetWidth) return 0;
    const d = c.getContext('2d').getImageData(0, 0, c.width, c.height).data;
    let n = 0; for (let i = 0; i < d.length; i += 4) if (d[i] + d[i + 1] + d[i + 2] > 60) n++; return n; })('%s')"""
# The box of each text as drawn, cut to the area that scrolls
TEXTS = """(() => { const out = [];
    const view = document.querySelector('[ui-view] .addonGnssdiagView');
    const walk = document.createTreeWalker(view, NodeFilter.SHOW_TEXT);
    while (walk.nextNode()) {
        const t = walk.currentNode; if (!t.textContent.trim() || !t.parentElement.offsetParent) continue;
        const range = document.createRange(); range.selectNodeContents(t);
        for (const b of range.getClientRects()) {
            let l = b.left, r = b.right, top = b.top, bottom = b.bottom;
            for (let e = t.parentElement; e && e !== view; e = e.parentElement) {
                if (getComputedStyle(e).overflowX === 'visible' && getComputedStyle(e).overflowY === 'visible') continue;
                const c = e.getBoundingClientRect();
                l = Math.max(l, c.left); r = Math.min(r, c.right); top = Math.max(top, c.top); bottom = Math.min(bottom, c.bottom);
            }
            if (r - l > 1 && bottom - top > 1) out.push([t.textContent.trim(), l, r, top, bottom]);
        }
    } return out; })()"""
# The buttons whose corners another element would take the press of
BLOCKED = """[...document.querySelectorAll('[ui-view] .addonGnssdiagTab')].flatMap(b => {
    const r = b.getBoundingClientRect();
    return [[r.left + 4, r.top + 4], [r.right - 4, r.top + 4], [r.left + 4, r.bottom - 4], [r.right - 4, r.bottom - 4]]
        .filter(p => document.elementFromPoint(p[0], p[1]) !== b)
        .map(p => [b.textContent, Math.round(p[0]), Math.round(p[1])]); })"""
# Room above the title, and between its second row and the buttons: by the height its text
# needs, because a header too low for both rows squeezes that row instead of overflowing
HEAD_ROOM = """(() => { const q = s => document.querySelector('[ui-view] .addonGnssdiag' + s), top = e => e.getBoundingClientRect().top;
    return [top(q('Verdict')), top(q('Tabs')) - top(q('Reason')) - q('Reason').scrollHeight,
            q('Reason').clientHeight - q('Reason').scrollHeight]; })()"""
CORNERS = """[...document.querySelectorAll('[ui-view] .addonGnssdiagTab')].map(b => { const r = b.getBoundingClientRect();
    return [b.textContent, r.left, r.right, r.top, r.bottom]; })"""


def setup(d):
    d.srv.rest["/addons"] = d.srv.rest["/addons"] + [ADDON]
    d.srv.settings = dict(d.srv.settings, GPS_Enabled=True)
    d.srv.status = copy.deepcopy(STATUS)
    d.srv.situation.update(copy.deepcopy(SITUATION))


def wait_head(d, res, word, reason, label):
    """The verdict and reason the page settles on."""
    try:
        d.page.wait("(h => h[0] == %r && h[1].indexOf(%r) >= 0)(%s)" % ("GNSS " + word, reason, HEAD), timeout=9, label=label)
        ok = True
    except Exception:
        ok = False
    res.check(ok, label, d.page.eval(HEAD))


def show(d, view):
    d.page.click("[ui-view] .addonGnssdiagTab:nth-of-type(%d)" % (VIEWS.index(view) + 1))
    d.page.wait("document.querySelector('[ui-view] .addonGnssdiagTabOn').textContent == '%s'" % view, timeout=5, label=view)
    d.page.pump(0.2)


def ready(d):
    d.page.wait("""(() => { const i = angular.element(document.body).injector();
                            return !!i && !!i.get('$state').get('gnssdiag'); })()""", timeout=15, label="addon")
    kt.route(d, "addons/gnssdiag", READY)
    d.page.wait("document.querySelector('[ui-view] .addonGnssdiagReason').textContent.indexOf('used') > 0", timeout=10, label="first data")


def check_glass(d, res, label, width, height, boxes):
    off = []
    for text, l, r, top, bottom in boxes:
        if width == height:
            if any(math.hypot(x - width / 2, y - height / 2) > kt.ROUND_RADIUS + 1 for x in (l, r) for y in (top, bottom)):
                off.append((text[:24], round(l), round(r), round(top), round(bottom)))
        elif l < -1 or top < -1 or r > width + 1 or bottom > height + 1:
            off.append((text[:24], round(l), round(r), round(top), round(bottom)))
    res.check(not off, "%dx%d: %s on the glass" % (width, height, label), off[:4])


def check_page(d, res, feed, satellites):
    wait_head(d, res, "OK", "3D + SBAS · 13 of 16 used · ±2.4 m", "working: OK, with the fix, the satellites and the accuracy")
    systems = d.page.eval(SYSTEMS)
    want = {}
    names = {"G": "GPS", "R": "GLONASS", "E": "Galileo", "B": "BeiDou", "S": "SBAS", "Q": "QZSS"}
    for s in satellites.values():
        c = want.setdefault(names[s["SatelliteID"][0]], [0, 0])
        c[0] += s["InSolution"]
        c[1] += s["Signal"] > 0
    res.check(systems == ["%s %d/%d" % (n, *want[n]) for n in names.values() if n in want],
              "used and received satellites per constellation", systems)

    # G12: azimuth 256, elevation 59, used; G19: azimuth 69, elevation 44, not received
    res.check(d.page.eval(SKY_PIXEL % (256, 59)) == [74, 168, 255], "a used satellite is a filled dot at its place in the sky",
              d.page.eval(SKY_PIXEL % (256, 59)))
    res.check(sum(d.page.eval(SKY_PIXEL % (69, 44))) < 60, "one not in use is hollow", d.page.eval(SKY_PIXEL % (69, 44)))

    show(d, "SIGNAL")
    res.check(d.page.eval(INK % "addonGnssdiagSignalCanvas") > 2000, "the signal bars are drawn")
    show(d, "LIST")
    rows = d.page.eval(ROWS)
    used = [r[-1] == "used" for r in rows]
    res.check(len(rows) == len(satellites) and used == sorted(used, reverse=True),
              "every satellite is listed, the used ones first", (len(rows), rows[:2]))
    by = {r[0]: r for r in rows}
    res.check(by["G12"][1:] == ["GPS", "59°", "256°", "31", "used"] and by["G19"][1:] == ["GPS", "44°", "69°", "--", "no signal"],
              "a row: system, elevation, azimuth, signal, state", (by["G12"], by["G19"]))
    d.page.click("[ui-view] .addonGnssdiagFilter")
    d.page.wait("(%s).length == 13" % ROWS, timeout=5, label="filtered")
    res.check(all(r[-1] == "used" for r in d.page.eval(ROWS)), "USED leaves only the satellites in the solution")
    d.page.click("[ui-view] .addonGnssdiagFilter")

    show(d, "DATA")
    p = d.page.eval(PAIRS)
    want = {"Fix/VDOP": "1.5", "Fix/HDOP": "0.8", "Fix/NACp": "11 of 11", "Position/Latitude": "43.10466°",
            "Position/Geoid sep.": "145 ft", "Motion and time/Vertical": "300 ft/min", "Motion and time/Track true": "90°",
            "Motion and time/UTC": "17:30:01", "Receiver/Type": "u-blox 8", "Receiver/Fix rate": "10.0 Hz",
            "Interference/Jamming": "None", "Interference/Narrow-band": "49 of 255", "Interference/Gain (AGC)": "34 %",
            "Interference/Spoofing": "Not supported", "Interference/Antenna": "OK", "Integrity/RAIM check": "Passed",
            "Integrity/Error horiz. 1σ": "2.1 m", "Receiver/Firmware": "2.01 (75331)", "Receiver/First fix after": "29 s"}
    res.check({k: p.get(k) for k in want} == want, "the numbers, VDOP from PDOP and HDOP", {k: p.get(k) for k in want})

    # What the receiver reports about itself
    for change, word, reason, pair, text in (
            ({"GNSS_Jamming": 2}, "INTERFERENCE", "still holds", "Interference/Jamming", "Visible, fix OK"),
            ({"GNSS_Jamming": 3}, "JAMMED", "no reliable fix", "Interference/Jamming", "Critical"),
            ({"GNSS_Jamming": 1, "GNSS_Antenna": 4}, "ANTENNA", "not connected", "Interference/Antenna", "OPEN"),
            ({"GNSS_Antenna": 3}, "ANTENNA", "short circuit", "Interference/Antenna", "SHORT"),
            ({"GNSS_Antenna": 2, "GNSS_Protocol": "18.00", "GNSS_Spoofing": 2}, "SPOOFING", "do not trust", "Interference/Spoofing", "INDICATED"),
            ({"GNSS_Protocol": "15.00", "GNSS_Spoofing": 0, "GNSS_RAIM_FailedSat": "G3"}, "OK", "used", "Integrity/RAIM check", "Faulty G3"),
            ({"GNSS_RAIM_FailedSat": "", "GNSS_RAIM_ErrorH": -1, "GNSS_RAIM_ErrorV": -1}, "OK", "used", "Integrity/RAIM check", "Not possible"),
            ({"GNSS_RAIM_ErrorH": 2.1, "GNSS_RAIM_ErrorV": 3.2, "GNSS_RF_AgeMs": 15000, "GNSS_Jamming": 3}, "OK", "used", "Interference/Jamming", "--")):
        feed.update(status=change)
        wait_head(d, res, word, reason, "%s, %s: %s" % (word, pair, text))
        try:
            d.page.wait("(%s)[%r] == %r" % (PAIRS, pair, text), timeout=5, label=pair)
        except Exception:
            res.check(False, "%s reads %s" % (pair, text), d.page.eval(PAIRS).get(pair))
    old = {k: v for k, v in STATUS.items() if not k.startswith("GNSS_")}
    feed.update(replace_status=old)
    d.page.wait("(%s)['Interference/Spoofing'] == '--'" % PAIRS, timeout=5, label="no reports")
    wait_head(d, res, "OK", "used", "a daemon or receiver without these reports: still OK")
    p = d.page.eval(PAIRS)
    res.check({v for k, v in p.items() if k.startswith(("Interference/", "Integrity/"))} == {"--"},
              "and they read --, not good", {k: v for k, v in p.items() if k.startswith(("Interf", "Integ"))})
    feed.update(replace_status=copy.deepcopy(STATUS))

    # Every state, worst last
    for change, word, reason in (
            ({"GPSHorizontalAccuracy": 85.0}, "POOR", "±85 m"),
            ({"GPSHorizontalAccuracy": 2.4, "GPSHDOP": 7.5, "GPSPDOP": 9.0}, "POOR", "HDOP 7.5"),
            ({"GPSHDOP": 0.8, "GPSPDOP": 1.7, "GPSFixQuality": 6}, "DEAD RECKONING", "without satellites"),
            ({"GPSFixQuality": 0, "GPSHorizontalAccuracy": 999999}, "NO FIX", "16 satellites received")):
        feed.update(situation=change)
        wait_head(d, res, word, reason, "%s: %s" % (word, reason))
    p = d.page.eval(PAIRS)
    res.check([p[k] for k in ("Position/Latitude", "Fix/HDOP", "Fix/Horizontal", "Motion and time/Ground speed")] == ["--"] * 4,
              "no fix: the last position and DOP the daemon keeps are not shown", p)
    feed.update(situation=SITUATION)
    weak = copy.deepcopy(satellites)
    for s in weak.values():
        s["Signal"] = min(s["Signal"], 24)
    d.srv.rest["/getSatellites"] = weak
    wait_head(d, res, "WEAK", "24 dB-Hz", "weak signals point at the antenna")
    d.srv.rest["/getSatellites"] = satellites
    wait_head(d, res, "OK", "13 of 16", "and back to OK")
    show(d, "TREND")
    res.check(d.page.eval(INK % "addonGnssdiagTrendCanvas") > 500
              and "fix lost 1×" in d.page.eval("document.querySelector('[ui-view] .addonGnssdiagView').innerText"),
              "the trend is drawn and counts the lost fix")

    show(d, "LIST")
    feed.update(ages={"GPSLastValidNMEAMessageTime": 7})
    wait_head(d, res, "STALE", "silent for", "a silent receiver is STALE")
    res.check(d.page.eval(ROWS) == [], "and its last satellites are not shown", d.page.eval(ROWS)[:2])
    feed.update(status={"GPS_connected": False})
    wait_head(d, res, "NOT FOUND", "no GNSS receiver", "no receiver: NOT FOUND")
    feed.update(status={"GPS_connected": True}, ages={"GPSLastValidNMEAMessageTime": 0.1})
    wait_head(d, res, "OK", "13 of 16", "a receiver that comes back")

    # The remote device gives the position (main/gpsbackup.go): said so, and a fault of the own receiver is not one of the position.
    feed.update(status={"GPS_connected": False, "GPS_Source": "RB-SERIAL", "GPS_Backup_Device": "/dev/ttyACM2",
                        "GPS_Backup_Ready": True, "GNSS_Antenna": 4})
    wait_head(d, res, "BACKUP", "13 of 16", "the backup in use, own antenna open")
    show(d, "DATA")
    p = d.page.eval(PAIRS)
    res.check(p.get("Receiver/Position from") == "Backup" and p.get("Receiver/Backup") == "Ready"
              and p.get("Interference (own GPS)/Antenna") == "OPEN", "DATA names the receiver, and whose faults these are", p)
    feed.update(replace_status=copy.deepcopy(STATUS))
    wait_head(d, res, "OK", "13 of 16", "and back on the own GPS")
    show(d, "LIST")

    # The knob: the buttons, then the rows
    stops = d.page.eval(kt.STOPS)
    res.check(stops[:6] == VIEWS + ["used only"] and len(stops) == 6 + len(satellites), "the knob reaches the buttons and every row", stops[:8])
    kt.go_to(d, VIEWS.index("DATA"))
    d.key(kt.TAP)
    d.page.wait("document.querySelector('[ui-view] .addonGnssdiagTabOn').textContent == 'DATA'", timeout=5, label="knob DATA")
    res.check(True, "a TAP on DATA opens it")
    off = d.page.eval("gnssdiagVerdict({GPS_Enabled: false}, {GPS_connected: true}, {}, 0, []).text")
    res.check(off == "OFF", "a GPS switched off in the settings is OFF, not a failure", off)
    errs = kt.errors(d, "gnssdiag")
    res.check(not errs, "no JS error", errs[:3])


def main():
    res = Result()
    for n, (width, height) in enumerate([(1024, 600)] + [p for p in kt.PANELS if p != (1024, 600)] + [(1920, 1080)]):
        d = kt.boot((width, height), setup)
        satellites = d.srv.rest["/getSatellites"]
        feed = Feeder(d)
        feed.ages = {"GPSLastValidNMEAMessageTime": 0.1}
        feed.start()
        try:
            ready(d)
            blocked = d.page.eval(BLOCKED)
            res.check(not blocked, "%dx%d: every button takes a press at its corners" % (width, height), blocked[:4])
            room = d.page.eval(HEAD_ROOM)
            res.check(min(room) >= 0, "%dx%d: both rows of the title are whole and clear of the buttons" % (width, height), room)
            check_glass(d, res, "the buttons", width, height, d.page.eval(CORNERS))
            # the navigation buttons fade for 10 s (css/style.css fadeBackground): end it now
            d.page.eval("document.getAnimations().forEach(a => { try { a.finish(); } catch (e) {} }); true")
            for view in VIEWS:
                show(d, view)
                check_glass(d, res, view, width, height, d.page.eval(TEXTS))
                d.shot("gnssdiag_%dx%d_%s" % (width, height, view.lower()))
                if view == "DATA":
                    reach = d.page.eval("""(() => { const s = document.querySelector('[ui-view] .addonGnssdiagScroll');
                        const wide = s.scrollWidth - s.clientWidth; s.scrollTop = s.scrollHeight;
                        const b = s.getBoundingClientRect(), n = s.querySelector('.addonGnssdiagNmea').getBoundingClientRect();
                        return [wide, n.bottom <= b.bottom + 1 && n.left >= b.left]; })()""")
                    res.check(reach == [0, True], "%dx%d: DATA scrolls down to its last line, not sideways" % (width, height), reach)
                    d.shot("gnssdiag_%dx%d_data_bottom" % (width, height))
            if n == 0:
                show(d, "SKY")
                check_page(d, res, feed, satellites)
        finally:
            feed.close()
            kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
