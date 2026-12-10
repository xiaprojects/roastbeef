#!/usr/bin/env python3
"""Marketing screenshots of the RB-01 features that come after release 2.4.2.

Not a test: it drives the same fake backend as the display suites and builds each
scene the way that feature's suite does, but at exact panel geometries and 2x pixel
density, with the navigation buttons faded out. Before each frame it checks that the
feature is really drawn, so a broken scene stops the run and never yields an empty
picture.

    RB_SHOTS=/some/dir ./marketing_upcoming.py [scene ...]

Scenes (all by default): attitude, synthview, glide, weather, sensors.
Writes into $RB_SHOTS (default shots/marketing/upcoming):
  <scene>_panel*.png     1280x800 @2x (2560x1600), the rectangular RB-01 panel
  <scene>_round*.png     720x720 @2x (1440x1440), the round RB-01 panel
  captions.json          file -> feature, caption and the suite that covers it

The scenes are staged (fixed situations, recorded METARs moved to "now"), not
recorded in flight. Each one's suite proves that the display draws it right:
test_flight_path_marker.py, test_trend_vectors.py, test_pitch_ladder.py,
test_airfields_glide.py, test_weather_addon.py, test_sensors_addon.py.
"""

import copy
import json
import os
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
os.environ.setdefault("RB_SHOTS", os.path.join(HERE, "shots", "marketing", "upcoming"))

from plates import Display, SHOTS        # noqa: E402
import keypadtest as kt                  # noqa: E402

SCALE = 2
PANEL = (1280, 800)
ROUND = (720, 720)
FADE = 10.5     # the navigation buttons fade out over 10 s (css/style.css fadeBackground)

CAPTIONS = {}


class SceneError(Exception):
    pass


def need(cond, what):
    if not cond:
        raise SceneError(what)


def boot(size, setup=None, situation=None):
    """A booted display at an exact viewport and SCALE pixel density."""
    d = Display(situation=situation) if situation else Display()
    if setup:
        setup(d)
    d.__enter__()
    d.page.send("Emulation.setDeviceMetricsOverride", width=size[0], height=size[1],
                deviceScaleFactor=SCALE, mobile=False)
    d.page.goto(d.srv.url + "/RB-01/index.html")   # MainCtrl reads innerHeight once
    d.page.wait("typeof angular !== 'undefined'", timeout=25, label="angular")
    d.booted = time.time()
    return d


def faded(d):
    """Wait out the navigation buttons' fade, counted from the boot."""
    left = FADE - (time.time() - d.booted)
    if left > 0:
        d.page.pump(left)


def shot(d, name, feature, caption, suite):
    faded(d)
    path = d.shot(name)
    CAPTIONS[os.path.basename(path)] = {"feature": feature, "caption": caption, "suite": suite,
                                        "size": "%dx%d @%dx" % (d.size[0], d.size[1], SCALE)}
    print("  wrote %s" % path)
    return path


def errors_free(d, label):
    errs = d.js_errors()
    need(not errs, "%s: JS errors %s" % (label, errs[:2]))


# -- attitude: flight path marker, trend vectors, rolling pitch ladder -----------------

BASE = {"GPSFixQuality": 2, "GPSLatitude": 44.88, "GPSLongitude": 10.0, "BaroSourceType": 1,
        "AHRSStatus": 0, "GPSTrueCourse": 100.0}

# A climbing left turn out of the circuit with a crosswind, still accelerating;
# then a descending right turn on the way down, slowing.
CLIMB = dict(BASE, AHRSPitch=7.0, AHRSRoll=-18.0, GPSGroundSpeed=88.0, GPSVerticalSpeed=750.0 / 60,
             BaroVerticalSpeed=750.0, ias=(82.0, 0.45), alt=(2400.0, 750.0 * 0.3 / 60), drift=6.0)
# -1000 fpm, not less: between about -400 and -700 fpm the VS digits ride over the QNH box
# on the 1280x800 panel (a layout issue of the plate, reported, not staged around here).
DESCENT = dict(BASE, AHRSPitch=-3.5, AHRSRoll=14.0, GPSGroundSpeed=112.0, GPSVerticalSpeed=-1000.0 / 60,
               BaroVerticalSpeed=-1000.0, ias=(118.0, -0.35), alt=(4300.0, -1000.0 * 0.3 / 60), drift=-4.0)

ATT_PROBE = """(() => {
    const q = s => document.querySelector('[ui-view] ' + s);
    const shown = e => !!e && e.offsetParent !== null && e.getBoundingClientRect().height > 0;
    return {fpm: shown(q('.attitude-fpm-frame')),
            trends: [...document.querySelectorAll('[ui-view] .attitude-trend')].filter(shown).length,
            rungs: document.querySelectorAll('[ui-view] .attitude-ladder *').length};
})()"""


GPS_CLOCK = [36000.0]   # the GPS clock the frames carry (s since midnight); the wind runs on it


def fly_scene(d, scene, frames=24):
    """A steady wings-level leg first, so js/windestimator.js holds a wind (45 s of
    data time, sent faster than real time), then the scene's attitude while the
    airspeed and altitude ramp, as in flight."""
    s = dict(scene)
    ias, alt, drift = s.pop("ias"), s.pop("alt"), s.pop("drift")
    variation = d.page.eval("window.situation.MagneticVariation") or 0.0
    s["AHRSMagHeading"] = s["GPSTrueCourse"] - drift - variation
    steady = dict(s, AHRSPitch=0.0, AHRSRoll=0.0, GPSVerticalSpeed=0.0, BaroVerticalSpeed=0.0,
                  IndicatedAirSpeed=ias[0], BaroPressureAltitude=alt[0], GPSAltitudeMSL=alt[0] + 150.0)
    for _ in range(60):
        GPS_CLOCK[0] += 1.0
        d.srv.push_situation(GPSLastFixSinceMidnightUTC=GPS_CLOCK[0], **steady)
        d.page.pump(0.12)
    need(d.page.eval("window.situation.WindValid") is True, "no wind estimate after the steady leg")
    d.fly(frames=frames, interval=0.3, IndicatedAirSpeed=ias, BaroPressureAltitude=alt,
          GPSAltitudeMSL=(alt[0] + 150.0, alt[1]), GPSLastFixSinceMidnightUTC=(GPS_CLOCK[0] + 0.3, 0.3), **s)
    GPS_CLOCK[0] += 0.3 * frames
    d.page.pump(0.6)
    need(d.page.eval("window.situation.WindValid") is True, "the wind estimate was lost in the turn")


def attitude():
    for size, kind in ((ROUND, "round"), (PANEL, "panel")):
        d = boot(size)
        d.size = size
        try:
            d.show("attitude", "#attitude-rollpitch", timeout=25)
            for name, scene, caption in (
                    ("climb", CLIMB, "Climbing turn with a crosswind: the flight path marker shows where the "
                                     "aircraft is really going, the magenta trend vectors where speed and "
                                     "altitude will be in 6 seconds"),
                    ("descent", DESCENT, "Descending turn at 1000 fpm, slowing down: the trend vectors point down both tapes, "
                                         "the pitch ladder rolls with the horizon on a true 1 %/deg scale")):
                fly_scene(d, scene)
                p = d.page.eval(ATT_PROBE)
                need(p["fpm"], "attitude %s: no flight path marker (%s)" % (name, p))
                need(p["trends"] >= 2, "attitude %s: the trend vectors are not both drawn (%s)" % (name, p))
                shot(d, "attitude_%s_%s" % (kind, name), "Flight path marker, trend vectors, pitch ladder",
                     caption, "test_flight_path_marker.py, test_trend_vectors.py, test_pitch_ladder.py")
            errors_free(d, "attitude")
        finally:
            d.__exit__(None, None, None)


# -- synthetic vision: the flight path marker at the tip of the predicted path ----------

SV = "angular.element(document.querySelector('#synthviewFrame')).scope()"


def synthview():
    start = dict(BASE, GPSAltitudeMSL=4000.0, BaroPressureAltitude=3850.0, GPSVerticalSpeed=-800.0 / 60,
                 GPSGroundSpeed=110.0, IndicatedAirSpeed=105.0, AHRSPitch=-1.5, AHRSRoll=8.0,
                 AHRSMagHeading=96.0)
    d = boot(PANEL, situation=start)
    d.size = PANEL
    try:
        d.page.ws.sock.settimeout(120)     # WebGL without a GPU
        d.page.wait("typeof THREE !== 'undefined'", timeout=25, label="three.js")
        d.show("synthview", "#synthviewFrame", timeout=25)
        d.fly(frames=8, interval=0.4, **start)
        d.page.wait("(s => s && s.resources && s.resources.setup.unitsPerMeter > 0"
                    " && s.resources.items[0].reference != null)(%s)" % SV,
                    timeout=90, label="terrain and model loaded")
        d.fly(frames=10, interval=0.4, **start)
        faded(d)
        d.fly(frames=4, interval=0.4, **start)
        shot(d, "synthview_panel_fpm", "Flight path marker in synthetic vision",
             "Synthetic vision: the flight path marker rides the tip of the aircraft's predicted path, "
             "drawn over the terrain", "test_flight_path_marker.py")
        errors_free(d, "synthview")
    finally:
        d.__exit__(None, None, None)


# -- engine-out glide help on the airfields plate --------------------------------------

def glide():
    from test_airfields_glide import PLATE, READY, ROWS, TOGGLE, VERCELLI, fly
    for size, kind in ((PANEL, "panel"), (ROUND, "round")):
        d = boot(size)
        d.size = size
        try:
            d.page.eval("localStorage.removeItem('stratux.airfields.glide')")
            kt.route(d, "airfields", READY)
            lat, lon, alt = VERCELLI
            fly(d, lat, lon, alt, wait="document.querySelectorAll('[ui-view] tr[id^=line_0_]').length > 3")
            d.page.click(TOGGLE)
            ok = fly(d, lat, lon, alt, wait="(s => s && s.glideGrid && s.glideStatus === null)(%s)" % PLATE,
                     timeout=40)
            rows = d.page.eval(ROWS)
            need(ok and len(rows) >= 3, "glide: the GLIDE list did not fill (%s)" % rows)
            fly(d, lat, lon, alt, timeout=max(0.4, FADE - (time.time() - d.booted)))
            shot(d, "glide_%s_airfields" % kind, "Engine-out glide help",
                 "Engine out at 8,000 ft over Vercelli: GLIDE lists the airfields in reach over the real terrain "
                 "and wind, best arrival height first; one tap sets a direct-to", "test_airfields_glide.py")
            d.page.eval("localStorage.removeItem('stratux.airfields.glide')")
            errors_free(d, "glide")
        finally:
            d.__exit__(None, None, None)


# -- METAR / TAF weather addon ----------------------------------------------------------

def weather():
    import test_weather_addon as wx
    for size, kind in ((PANEL, "panel"), (ROUND, "round")):
        d = boot(size, wx.setup)
        d.size = size
        try:
            wx.ready(d)
            wx.click(d, ".addonWxChip", "200 km")
            d.page.pump(0.8)
            need(len(d.page.eval(wx.ROWS)) >= 3, "weather: the station list is empty")
            shot(d, "weather_%s_list" % kind, "METAR / TAF weather",
                 "Weather around the aircraft: every METAR within 200 km decoded on the panel, flight category "
                 "at a glance", "test_weather_addon.py")
            wx.click(d, ".addonWxRow", "LIRZ")
            d.page.wait("!!document.querySelector('[ui-view] .addonWxTafRow')", timeout=10, label="detail with its TAF")
            d.page.pump(0.5)
            shot(d, "weather_%s_detail" % kind, "METAR / TAF weather",
                 "One station in plain words: wind, clouds, QNH, the runways and the TAF periods",
                 "test_weather_addon.py")
            errors_free(d, "weather")
        finally:
            d.__exit__(None, None, None)


# -- sensors status addon ---------------------------------------------------------------

HEALTHY_STATUS = {"Mag_AgeMs": 20, "Mag_Fault": "", "Attitude_Active": "INTERNAL",
                  "Attitude_Healthy": {"INTERNAL": True, "NETWORK": False, "RB-SERIAL": True},
                  "Attitude_InternalAgeMs": 20, "OGN_messages_last_minute": 38, "OGN_messages_total": 912}
HEALTHY_SITUATION = {"MagBody": {"Valid": True}, "AirQualityValidity": "normal", "AirQualityIndex": 1,
                     "AirQualityECO2": 640}


def sensors():
    import test_sensors_addon as sa

    def healthy(d):
        sa.setup(d)
        d.srv.status.update(copy.deepcopy(HEALTHY_STATUS))
        d.srv.situation.update(copy.deepcopy(HEALTHY_SITUATION))

    scenes = (
        ("healthy", healthy, "Every sensor, receiver and attitude source of the installation on one page, "
                             "each with its own reading and a clear OK"),
        ("failover", sa.setup, "A failing IMU and a faulty magnetometer are named with the reason; the display "
                               "has already moved to the backup attitude source (RB-02)"),
    )
    for size, kind in ((PANEL, "panel"), (ROUND, "round")):
        for name, setup, caption in scenes:
            d = boot(size, setup)
            d.size = size
            feed = sa.Feeder(d).start()
            try:
                sa.ready(d)
                rows = d.page.eval(sa.ROWS)
                need(len(rows) >= 10, "sensors %s: only %d rows" % (name, len(rows)))
                texts = [r["text"] for r in rows]
                if name == "healthy":
                    bad = [(r["name"], r["text"]) for r in rows if "-fail" in r["cls"] or "-warn" in r["cls"]]
                    need(not bad, "sensors healthy: rows not OK %s" % bad)
                else:
                    need("BACKUP" in texts, "sensors failover: no BACKUP row (%s)" % texts)
                    # The story is the attitude source: scroll its group to the top of the list
                    d.page.eval("""(() => { const l = document.querySelector('[ui-view] .addonSensorsList');
                        const g = [...l.querySelectorAll('.addonSensorsGroup')].find(e => e.textContent.trim() == 'Attitude');
                        l.scrollTop += g.getBoundingClientRect().top - l.getBoundingClientRect().top; })()""")
                    d.page.pump(0.4)
                shot(d, "sensors_%s_%s" % (kind, name), "Sensor status", caption, "test_sensors_addon.py")
                errors_free(d, "sensors")
            finally:
                feed.close()
                d.__exit__(None, None, None)


SCENES = {"attitude": attitude, "synthview": synthview, "glide": glide, "weather": weather, "sensors": sensors}


def main(argv):
    names = [a for a in argv if not a.startswith("-")] or list(SCENES)
    unknown = [n for n in names if n not in SCENES]
    if unknown:
        print("unknown scene(s) %s; choose from %s" % (unknown, ", ".join(SCENES)))
        return 2
    failed = []
    for name in names:
        print("\n\033[1m=== %s ===\033[0m" % name)
        try:
            SCENES[name]()
        except Exception as e:   # one broken scene must not cost the others
            print("  SCENE FAILED: %s: %s" % (type(e).__name__, e))
            failed.append(name)

    os.makedirs(SHOTS, exist_ok=True)
    path = os.path.join(SHOTS, "captions.json")
    old = {}
    if os.path.exists(path):
        with open(path) as fh:
            old = json.load(fh)
    old.update(CAPTIONS)
    with open(path, "w") as fh:
        json.dump(old, fh, indent=1, sort_keys=True, ensure_ascii=False)
    for tmp in ("_settle_a.png", "_settle_b.png"):
        if os.path.exists(os.path.join(SHOTS, tmp)):
            os.remove(os.path.join(SHOTS, tmp))
    print("\n%d frames, %s" % (len(CAPTIONS), path))
    if failed:
        print("FAILED scenes: %s" % ", ".join(failed))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
