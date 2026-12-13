#!/usr/bin/env python3
"""Every GPS HSI draws the daemon's navigation solution (docs/tech-debt/hsi-autopilot-ux.md, phase Z).

The HSI plate (#/hsi), the HSI of the autopilot plate (#/autopilot) and the synthview HSI all
draw what main/autopilot.go broadcasts on /autopilot - the solution the G5 and the autopilot
receive as $GPRMB / $GPBOD / $PGRMH - through one function, hsiNavFromAutopilot() in
plates/js/hsi.js, and hsiShowNav() to put it on the instrument:

- Z1 course = GPRMB.LegCourse; cross-track = XTRKDistance signed by Steer (R = the aircraft is
  left of course); valid only while Active, with a fix, and with a status younger than 3 s (D4);
- Z2 the needle on a stated scale: full scale (the third dot) is 2 NM (D1), pegged beyond;
  with no solution the needle and the course pointer are parked and a flag says why;
- Z3 TO / FROM from the bearing to the waypoint against the course;
- Z4 the vertical scale only from VNAV: GPRMB.Vnav.ErrorFt, 500 ft full scale (D2), the
  diamond below the centre when above the path, labelled VNAV, hidden without VNAV;
- Z5 GPS, TRK UP, the scale and OBS on the instrument, inside the circle at 480 round;
- Z6 the knob's override radial is a display-only OBS through the active waypoint (D3);
- Z7 the Destination panel: 4-decimal coordinates, the waypoint's name, labelled figures;
- Z8 the standalone simulator (simulator.html) flies a route as the daemon does.

The VOR addon also uses hsiUpdate() and is covered by test_vor_hsi.py, unchanged.
"""

import json
import math
import re
import sys

import keypadtest as kt
from plates import Result

LEG = 33.0          # the leg course, degrees true
TRACK = 33.0        # the aircraft flies the leg: the course pointer points straight up
SITUATION = dict(GPSLatitude=43.6, GPSLongitude=10.3, GPSFixQuality=1, GPSTrueCourse=TRACK,
                 GPSGroundSpeed=110, GPSAltitudeMSL=4500, BaroPressureAltitude=4500)
PANELS = [(480, 480), (800, 480), (1024, 600), (1280, 800), (1920, 1080)]

# The routed plate's HSI and its scope
HSI = "document.querySelector('[ui-view] #hsi')"
SCOPE = "angular.element(%s).scope()" % HSI


def status(xtk=0.0, steer="L", active=True, bearing=LEG, leg=LEG, dist=12.0, vnav=None, cmt="LIRP", external=False):
    """An /autopilot status as main/autopilot.go sends it."""
    return {"Active": active, "External": external,
            "To": {"Lat": 43.68, "Lon": 10.39, "Ele": 0, "Status": 1, "Cmt": cmt},
            "GPRMB": {"Status": "A" if active else "V", "XTRKDistance": xtk, "Steer": steer,
                      "WaypointStart": "000", "WaypointDest": "001", "Lat": 43.68, "Lon": 10.39,
                      "Distance": dist, "TrueBearing": bearing, "Knots": 110, "Arrived": "V",
                      "LegCourse": leg, "NextLegTrue": 0, "HasNextLeg": False, "IsLastWaypoint": True,
                      "Vnav": vnav or {"Active": False, "ErrorFt": None, "VsToTargetFpm": None,
                                       "VsToWptFpm": None}}}


def push(d, **kw):
    d.srv.push_situation(**SITUATION)
    d.srv.push_autopilot(**status(**kw))
    d.page.pump(0.6)


GEOMETRY = """(() => {
    const h = %s; if (!h) return null;
    const r = h.getBoundingClientRect();
    const shown = e => !!e && e.getClientRects().length > 0 && getComputedStyle(e).display != 'none';
    const centre = e => { const b = e.getBoundingClientRect(); return [b.left + b.width / 2, b.top + b.height / 2]; };
    const cdi = h.querySelector('.hsi-cdi'), arrow = h.querySelector('.hsi-arrow');
    const diamond = h.querySelector('.hsi-gs-left .hsi-gs-diamond');
    const text = sel => { const e = h.querySelector(sel); return shown(e) ? e.textContent.replace(/\\s+/g, ' ').trim() : ''; };
    const gsLabel = h.querySelector('.hsi-nav-vnav');
    return {pitch: r.width * 0.08929, cx: r.left + r.width / 2, cy: r.top + r.height / 2,
            cdi: shown(cdi) ? centre(cdi)[0] - (r.left + r.width / 2) : null,
            arrow: shown(arrow), diamond: shown(diamond) ? centre(diamond)[1] - (r.top + r.height / 2) : null,
            gsLabel: shown(gsLabel) ? gsLabel.textContent.trim() : '',
            source: text('.hsi-nav-source'), mode: text('.hsi-nav-mode'), scale: text('.hsi-nav-scale'),
            toFrom: text('.hsi-nav-tofrom'), obs: text('.hsi-nav-obs'), flag: text('.hsi-nav-flag'),
            course: %s.HSI.course};
})()"""


def geometry(d):
    return d.page.eval(GEOMETRY % (HSI, SCOPE))


def dots(g, key):
    return None if g[key] is None else round(g[key] / g["pitch"], 2)


# -- Z1: the pure function ---------------------------------------------------------------
PURE = """(() => {
    const st = %s, fix = {GPSFixQuality: 1}, now = 100000;
    const last = (s, age) => ({status: s, at: now - (age || 0)});
    const n = (s, age, sit, obs) => hsiNavFromAutopilot(last(s, age), sit || fix, now, obs || 0);
    return {
        left: n(st.left), right: n(st.right), inactive: n(st.inactive), warn: n(st.warn),
        fresh: n(st.left, 2900), stale: n(st.left, 3100), none: hsiNavFromAutopilot(null, fix, now, 0),
        nofix: n(st.left, 0, {GPSFixQuality: 0}), to: n(st.to), from: n(st.from), abeam: n(st.abeam),
        obs: n(st.onleg, 0, fix, 10), vnav: n(st.vnav), novnav: n(st.left), oldDaemon: n(st.old),
        coord: [navFormatCoord(43.708000000000006), navFormatCoord(null), navFormatCoord(-0.00001)],
        course: [navFormatCourse(0), navFormatCourse(5.4), navFormatCourse(-33)]
    };
})()"""


def pure_checks(d, res):
    st = {"left": status(1.0, "L"), "right": status(1.0, "R"), "inactive": status(active=False),
          "warn": dict(status(), GPRMB=dict(status()["GPRMB"], Status="V")),
          "to": status(bearing=LEG + 85), "from": status(bearing=LEG + 180), "abeam": status(bearing=LEG + 95),
          "onleg": status(0.0, bearing=0.0, leg=0.0, dist=10.0),
          "vnav": status(vnav={"Active": True, "ErrorFt": 250, "VsToTargetFpm": -500, "VsToWptFpm": -400}),
          "old": dict(status(), GPRMB={k: v for k, v in status()["GPRMB"].items() if k != "LegCourse"})}
    p = d.page.eval(PURE % json.dumps(st))
    res.check(p["left"]["valid"] and p["left"]["xtkNM"] == 1.0 and p["left"]["course"] == LEG
              and p["right"]["xtkNM"] == -1.0,
              "Z1 course = LegCourse; Steer L = right of course (+), R = left of course (-)",
              (p["left"]["xtkNM"], p["right"]["xtkNM"], p["left"]["course"]))
    res.check(not p["inactive"]["valid"] and p["inactive"]["flag"] == "NO NAV"
              and not p["warn"]["valid"] and not p["none"]["valid"] and p["none"]["flag"] == "NO NAV",
              "Z1 not Active, GPRMB status V or no status at all: NO NAV",
              (p["inactive"]["flag"], p["warn"]["flag"], p["none"]["flag"]))
    res.check(p["fresh"]["valid"] and not p["stale"]["valid"] and p["stale"]["flag"] == "NAV ---",
              "Z1 D4: valid at 2.9 s, NAV --- at 3.1 s", (p["fresh"]["flag"], p["stale"]["flag"]))
    res.check(not p["nofix"]["valid"] and p["nofix"]["flag"] == "NO GPS",
              "Z1 no GPS fix: not valid, even with a fresh status (the daemon keeps the last one)",
              p["nofix"]["flag"])
    res.check(not p["oldDaemon"]["valid"], "Z1 a status without LegCourse (an older daemon) draws nothing")
    res.check(p["to"]["toFrom"] == "TO" and p["abeam"]["toFrom"] == "FROM" and p["from"]["toFrom"] == "FROM",
              "Z3 TO within 90 degrees of the course, FROM beyond",
              (p["to"]["toFrom"], p["abeam"]["toFrom"], p["from"]["toFrom"]))
    # On the leg 000, 10 NM south of the waypoint; OBS 010 through the waypoint runs a little
    # west of the aircraft: it is right of the OBS line by 10 sin(10) = 1.74 NM
    o = p["obs"]
    res.check(o["obs"] and o["course"] == 10 and abs(o["xtkNM"] - 1.736) < 0.01 and o["toFrom"] == "TO",
              "Z6 OBS +10: course 010 through the waypoint, cross-track from that line", (o["course"], o["xtkNM"]))
    res.check(p["vnav"]["vnavActive"] and p["vnav"]["vnavFt"] == 250 and not p["novnav"]["vnavActive"],
              "Z4 VNAV only when Vnav.Active, ErrorFt + above the path", (p["vnav"]["vnavFt"], p["novnav"]["vnavActive"]))
    res.check(p["coord"] == ["43.7080", "---", "-0.0000"] and p["course"] == ["360°", "005°", "327°"],
              "Z7 one formatter: 4 decimals, courses in 3 digits", (p["coord"], p["course"]))


# -- Z2 to Z6 on a plate -----------------------------------------------------------------
def instrument_checks(d, res, label, knob_step):
    push(d, xtk=0.0)
    g = geometry(d)
    res.check(g and g["flag"] == "" and dots(g, "cdi") == 0 and g["arrow"] and g["course"] == "0deg",
              "%s Z2 on the leg: needle centred, pointer on the leg course" % label, g and (g["flag"], dots(g, "cdi"), g["course"]))
    want = [(1.0, "L", -1.5), (2.0, "L", -3.0), (5.0, "L", -3.0), (2.0, "R", 3.0), (0.5, "R", 0.75)]
    got = []
    for xtk, steer, _ in want:
        push(d, xtk=xtk, steer=steer)
        got.append(dots(geometry(d), "cdi"))
    res.check(all(abs(a - w[2]) < 0.05 for a, w in zip(got, want)),
              "%s Z2 needle: 1 NM right = 1.5 dots left, 2 NM full scale (3 dots), pegged beyond, left of course mirrored" % label,
              got)
    push(d, xtk=1.0, steer="L", leg=LEG + 20, bearing=LEG + 20)
    g = geometry(d)
    res.check(g["course"] == "20deg", "%s Z2 the pointer reads the leg course on the track-up card" % label, g["course"])
    push(d, active=False)
    g = geometry(d)
    res.check(g["flag"] == "NO NAV" and g["cdi"] is None and not g["arrow"] and g["scale"] == "",
              "%s Z2 no active leg: needle and pointer parked, NO NAV" % label, (g["flag"], g["cdi"], g["arrow"]))
    push(d, xtk=0.3)
    d.page.pump(4.0)     # nothing more from the daemon
    g = geometry(d)
    res.check(g["flag"] == "NAV ---" and g["cdi"] is None and not g["arrow"],
              "%s Z2 D4: 3 s without a status parks it, NAV ---" % label, (g["flag"], g["cdi"]))
    push(d, xtk=0.0, bearing=LEG)
    to = geometry(d)["toFrom"]
    push(d, xtk=0.0, bearing=LEG + 180)
    res.check(to == "TO" and geometry(d)["toFrom"] == "FROM", "%s Z3 TO, then FROM past the waypoint" % label,
              (to, geometry(d)["toFrom"]))
    push(d)
    g = geometry(d)
    res.check(g["diamond"] is None and g["gsLabel"] == "", "%s Z4 no VNAV: no diamond, no label" % label,
              (g["diamond"], g["gsLabel"]))
    seen = []
    for err in (250, -500, 900):
        push(d, vnav={"Active": True, "ErrorFt": err, "VsToTargetFpm": -500, "VsToWptFpm": -400})
        seen.append(dots(geometry(d), "diamond"))
    g = geometry(d)
    res.check([round(s, 1) for s in seen] == [2.0, -4.0, 4.0] and g["gsLabel"] == "VNAV",
              "%s Z4 VNAV: 250 ft above = 2 dots below centre, 500 ft below = full scale up, pegged" % label,
              (seen, g["gsLabel"]))
    push(d)
    g = geometry(d)
    res.check(g["source"] == "GPS" and g["mode"] == "TRK UP" and g["scale"] == "±2 NM" and g["obs"] == "",
              "%s Z5 GPS, TRK UP and the scale on the instrument" % label, (g["source"], g["mode"], g["scale"]))
    # An external $GPRMB (UDP NMEA forwarder, flight-20261212 item 2): drawn the same way,
    # source EXT; nothing about a heading or the attitude source is needed
    push(d, xtk=1.0, steer="L", external=True)
    g = geometry(d)
    res.check(g["source"] == "EXT" and g["flag"] == "" and abs(dots(g, "cdi") + 1.5) < 0.05 and g["arrow"],
              "%s external guidance: needle and pointer drawn, source EXT" % label, (g["source"], g["flag"], dots(g, "cdi")))
    # Z6: the knob (the autopilot plate needs a TAP on the HSI stop first)
    knob_step(d)
    push(d)
    g = geometry(d)
    off = d.page.eval(SCOPE + ".overrideHSI")
    res.check(off != 0 and g["obs"].startswith("OBS %03d" % ((LEG + off) % 360)) and "G5: LEG" in g["obs"]
              and g["course"] == "%gdeg" % (-(TRACK - (LEG + off))),
              "%s Z6 the knob: OBS %+d, the pointer on it, labelled with the G5's leg" % (label, off), (off, g["obs"], g["course"]))


def hsi_knob(d):
    d.key(kt.NEXT, settle=0.2)


def autopilot_knob(d):
    kt.first(d)
    d.key(kt.TAP, settle=0.2)
    for _ in range(3):
        d.key(kt.NEXT, settle=0.1)


VNAV_ON = {"Active": True, "ErrorFt": 250, "VsToTargetFpm": -500, "VsToWptFpm": -400}

# The VNAV annunciator against the instrument box, its circle and the viewport
CLIP = """(() => {
    const h = document.querySelector('[ui-view] #hsi'), e = h && h.querySelector('.hsi-nav-vnav');
    if (!e || !e.getClientRects().length) return null;
    const r = e.getBoundingClientRect(), b = h.getBoundingClientRect(), out = [];
    if (r.left < b.left || r.right > b.right || r.top < b.top || r.bottom > b.bottom) out.push('instrument box');
    if (r.left < 0 || r.top < 0 || r.right > innerWidth || r.bottom > innerHeight) out.push('viewport');
    const cx = b.left + b.width / 2, cy = b.top + b.height / 2, R = b.width / 2;
    for (const [x, y] of [[r.left, r.top], [r.right, r.top], [r.left, r.bottom], [r.right, r.bottom]])
        if (Math.hypot(x - cx, y - cy) > R) out.push('circle');
    if (e.scrollWidth > e.clientWidth + 1) out.push('text overflow');
    return {text: e.textContent.trim(), out: out, box: [Math.round(r.left), Math.round(r.top), Math.round(r.width)]};
})()"""

# The Destination figures: rows they fill, items broken across lines, gaps on a row
DEST_LAYOUT = """(() => {
    const items = [...document.querySelectorAll('[ui-view] #dest_line .dest-item')].filter(e => e.getClientRects().length);
    const rows = new Set(items.map(e => Math.round(e.getBoundingClientRect().top / 4)));
    const broken = items.filter(e => e.getClientRects().length > 1).map(e => e.textContent.trim());
    let minGap = 999;
    for (let i = 1; i < items.length; i++) {
        const a = items[i - 1].getBoundingClientRect(), b = items[i].getBoundingClientRect();
        if (Math.abs(a.top - b.top) < 4) minGap = Math.min(minGap, b.left - a.right);
    }
    return {rows: rows.size, broken: broken, minGap: Math.round(minGap), n: items.length};
})()"""

ROUND = """(() => {
    const out = [];
    document.querySelectorAll('[ui-view] .hsi-nav > div').forEach(e => {
        if (!e.getClientRects().length || getComputedStyle(e).display == 'none') return;
        const r = e.getBoundingClientRect();
        for (const [x, y] of [[r.left, r.top], [r.right, r.top], [r.left, r.bottom], [r.right, r.bottom]])
            if (Math.hypot(x - 240, y - 240) > 240) out.push(e.className + ' ' + Math.round(Math.hypot(x - 240, y - 240)));
    });
    return out;
})()"""

FLOATS = r"""[...document.querySelectorAll('[ui-view]')].map(v => v.innerText).join(' ').match(/\d+\.\d{5,}/g) || []"""


def setup_route(d):
    d.srv.route = [{"Lat": 43.6, "Lon": 10.3, "Ele": 0, "Status": 2, "Cmt": "Current Position"},
                   {"Lat": 43.68, "Lon": 10.39, "Ele": 10, "Status": 1, "Cmt": "LIRP PISA"}]


def plate_suite(res, plate, ready, knob):
    for w, h in PANELS:
        d = kt.boot((w, h), setup=setup_route)
        label = "%s %dx%d" % (plate, w, h)
        try:
            kt.route(d, plate, ready)
            d.srv.wait_for_client("/autopilot", timeout=10)
            d.srv.push_situation(**dict(SITUATION, GPSLatitude=43.708000000000006, GPSLongitude=10.300000000000004))
            push(d, xtk=0.4)
            if plate == "hsi" and (w, h) == (480, 480):
                pure_checks(d, res)
            if (w, h) in ((480, 480), (1280, 800)):
                instrument_checks(d, res, label, knob)
            if (w, h) == (480, 480):
                push(d, vnav=VNAV_ON)     # the knob is still on OBS: every label is up
                out = d.page.eval(ROUND)
                res.check(not out, "%s Z5 every label inside the round panel" % label, out)
            push(d, vnav=VNAV_ON)
            clip = d.page.eval(CLIP)
            res.check(clip and clip["text"] == "VNAV" and not clip["out"],
                      "%s Z4 the VNAV label is whole: inside the instrument, its circle and the viewport" % label, clip)
            if plate == "autopilot":
                lay = d.page.eval(DEST_LAYOUT)
                res.check(lay["rows"] <= 2 and not lay["broken"] and lay["minGap"] >= 6,
                          "%s Z7 Destination figures: at most two rows, none broken, spaced" % label, lay)
            if plate == "autopilot":
                for _ in range(10):     # until the frame is drawn (the plate digests per frame)
                    d.srv.push_situation(**dict(SITUATION, GPSLatitude=43.708000000000006, GPSLongitude=10.300000000000004))
                    d.page.pump(0.5)
                    if "43.7080" in d.page.eval("document.querySelector('[ui-view] #dest_panel').innerText"):
                        break
                floats = d.page.eval(FLOATS)
                wpt = d.page.eval("(document.querySelector('[ui-view] #dest_wpt') || {}).textContent")
                text = d.page.eval("document.querySelector('[ui-view] #dest_panel').innerText")
                res.check(not floats and (wpt or "").strip() == "LIRP PISA"
                          and "Δ ALT" in text and re.search(r"GRAD\s+(\u2212?\d+|---)\s+%", text) and "43.7080" in text,
                          "%s Z7 Destination: 4 decimals, the waypoint's name, labelled figures" % label,
                          (floats[:3], wpt, text[:120]))
            res.check(not kt.errors(d, plate), "%s no JS error" % label, kt.errors(d, plate)[:3])
        finally:
            kt.close(d)


# WCAG contrast of the text on its backing plate, the plate laid over white (a bright sky,
# the worst case for light text): at least 3:1, the large-text minimum
LEGIBLE = """(() => [...document.querySelectorAll('[ui-view] #hsi .hsi-nav > div')]
    .filter(e => e.getClientRects().length && getComputedStyle(e).display != 'none')
    .map(e => {
        const cs = getComputedStyle(e), rgb = s => (s.match(/[\\d.]+/g) || []).map(Number);
        const c = rgb(cs.color), b = rgb(cs.backgroundColor), a = b.length > 3 ? b[3] : 1;
        const over = b.slice(0, 3).map(v => v * a + 255 * (1 - a));
        const lin = v => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); };
        const L = v => 0.2126 * lin(v[0]) + 0.7152 * lin(v[1]) + 0.0722 * lin(v[2]);
        const hi = Math.max(L(c), L(over)), lo = Math.min(L(c), L(over));
        return {cls: e.className.split(' ')[0], contrast: Math.round((hi + 0.05) / (lo + 0.05) * 10) / 10, alpha: a};
    }))()"""


def synthview_suite(res):
    d = kt.boot((1920, 1080))
    try:
        d.page.ws.sock.settimeout(120)
        kt.route(d, "synthview", "[ui-view] #hsi")
        d.srv.wait_for_client("/autopilot", timeout=10)
        push(d, xtk=1.0, steer="L")
        d.page.wait("%s && %s.HSI.nav && %s.HSI.nav.flag === ''" % (HSI, SCOPE, SCOPE), timeout=20, label="synthview HSI")
        g = geometry(d)
        res.check(g["source"] == "GPS" and abs(dots(g, "cdi") + 1.5) < 0.05 and g["mode"] == "TRK UP",
                  "synthview 1920x1080: the same solution, 1 NM right = 1.5 dots left", (g["source"], dots(g, "cdi")))
        push(d, active=False)
        g = geometry(d)
        res.check(g["flag"] == "NO NAV" and g["cdi"] is None, "synthview: NO NAV parks it", (g["flag"], g["cdi"]))
        push(d, xtk=1.0, steer="L", vnav=VNAV_ON)
        leg = d.page.eval(LEGIBLE)
        res.check(leg and len(leg) >= 5 and all(l["contrast"] >= 3 for l in leg),
                  "synthview: every annunciator on a backing plate, 3:1 or better even over a white sky", leg)
        res.check(not kt.errors(d, "synthview"), "synthview no JS error", kt.errors(d, "synthview")[:3])
    finally:
        kt.close(d)


# -- Z8: the standalone simulator --------------------------------------------------------
SIM_ROUTE = """(() => {
    const s = window.situation || {};
    if (!(s.GPSFixQuality > 0)) return null;
    // a waypoint 20 NM ahead of the track, from a point 1 NM to the left of the aircraft
    const r = Math.PI / 180, t = (s.GPSTrueCourse || 0) * r, c = Math.cos(s.GPSLatitude * r);
    const at = (nm, brg) => ({Lat: s.GPSLatitude + nm / 60 * Math.cos(brg), Lon: s.GPSLongitude + nm / 60 * Math.sin(brg) / c});
    const o = at(1, t - Math.PI / 2), w = at(20, t);
    const route = [Object.assign(o, {Ele: 0, Status: 2, Cmt: "ORIGIN"}), Object.assign(w, {Ele: 0, Status: 1, Cmt: "AHEAD"})];
    return fetch('/autopilot', {method: 'POST', body: JSON.stringify(route)})
        .then(() => fetch('/autopilot', {method: 'PUT', body: ''})).then(() => true);
})()"""


def simulator_suite(res):
    d = kt.boot((1280, 800))
    try:
        d.page.goto(d.srv.url + "/RB-01/simulator.html#/hsi")
        d.page.wait("typeof angular !== 'undefined' && !!%s" % HSI, timeout=30, label="simulator HSI")
        d.page.wait("window.situation && window.situation.GPSFixQuality > 0", timeout=30, label="simulator fix")
        d.page.pump(2.5)
        flag = d.page.eval(SCOPE + ".HSI.nav.flag")
        res.check(flag == "NO NAV", "simulator: no route flown, NO NAV (the status still comes every second)", flag)
        res.check(d.page.eval(SIM_ROUTE, await_promise=True), "simulator: a route posted and started")
        d.page.pump(2.5)
        a = d.page.eval("[%s.HSI.nav.flag, %s.nav.xtkNM, %s.nav.distNM]" % (SCOPE, SCOPE, SCOPE))
        d.page.pump(3.0)
        b = d.page.eval("[%s.HSI.nav.flag, %s.nav.xtkNM, %s.nav.distNM]" % (SCOPE, SCOPE, SCOPE))
        res.check(a[0] == "" and b[0] == "" and a[1] is not None and 0.5 < a[1] < 1.5 and a[2] != b[2],
                  "simulator: the leg solution flies, about 1 NM right of the line, the distance moving", (a, b))
        res.check(not d.js_errors(), "simulator no JS error", d.js_errors()[:3])
    finally:
        kt.close(d)


def main():
    res = Result()
    only = sys.argv[1:]
    if not only or "hsi" in only:
        plate_suite(res, "hsi", "[ui-view] #hsi", hsi_knob)
    if not only or "autopilot" in only:
        plate_suite(res, "autopilot", "[ui-view] #hsi_panel", autopilot_knob)
    if not only or "synthview" in only:
        synthview_suite(res)
    if not only or "simulator" in only:
        simulator_suite(res)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
