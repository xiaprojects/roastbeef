"""The sensors addon (#/addons/sensors): the enabled sensors, the attitude source in use and
the others, and the SDR receivers, and whether each one works.

The page decides every state itself (web/RB-01/addons/js/sensors.js) from the /status and
/situation streams, /getSettings and /getEMS; the daemon only publishes the health fields
of /status (publishSensorHealth, main/sensors.go). A feeder thread plays the daemon: it
pushes both streams twice a second with fresh uptime-clock stamps, as the daemon does.
Checks that the page lists the enabled lines in order, under a header per group, with the
state's colour, names the disabled ones in the footer, counts working / not ready / failed,
follows a change, reads a stopped sensor as STALE, and says so when the daemon publishes no
health fields (an older image). Checks that the rows and the footer stay on the glass (inside
the circle on the round 480x480 panel, inside the plate elsewhere) and that there is no JS
error. The Cross-check group (GET /quorum, main/quorum.go) is checked on its own: the
comparator, each function, each source. Screenshots go to shots/sensors_*.png.
The addon is not in the fixture's /addons: the suite adds it.
"""

import copy
import math
import sys
import threading
import time

import keypadtest as kt
from plates import Result

READY = "[ui-view] .addonSensorsView .addonSensorsRow"
ADDON = {"controller": "SensorsCtrl", "hash": "/addons/sensors", "html": "addons/sensors.html",
         "js": "addons/js/sensors.js", "name": "sensors"}

S, A, I, R = "Sensors", "Attitude", "Serial inputs", "Receivers"
Q = "Cross-check"

# A test-aircraft-like installation.
SETTINGS = {
    "GPS_Enabled": True, "IMU_Sensor_Enabled": True, "BMP_Sensor_Enabled": True, "MS4525DO_Enabled": False,
    "EMS_Enabled": True, "FlarmSerialInDevice": "/dev/ttyACM1", "AttitudeSerialInDevice": "",
    "AttitudeSourcePriority": ["INTERNAL", "RB-SERIAL"], "AHRSEngine": "",
    "ES_Enabled": True, "UAT_Enabled": False, "OGN_Enabled": True, "AIS_Enabled": False,
}
STATUS = {
    "Version": "test", "Devices": 2,
    "GPS_connected": True, "GPS_detected_type": 0x18, "GPS_solution": "3D GPS + SBAS",
    "IMUConnected": True, "IMU_Chip": "ICM-20948 at 0x68", "IMU_AgeMs": 20,
    "Mag_Chip": "built into ICM-20948", "Mag_AgeMs": 5000, "Mag_Fault": "axis Y stuck",
    "BMPConnected": True, "Baro_Chip": "BMP280", "HumidityConnected": False, "AirQualityConnected": True,
    "AirspeedConnected": False,
    "EMS_AgeMs": 300, "EMS_OAT_Received": True,
    "Attitude_Active": "RB-SERIAL", "Attitude_Healthy": {"INTERNAL": False, "NETWORK": False, "RB-SERIAL": True},
    "Attitude_InternalAgeMs": 4000,
    "Attitude_LoadSource": "RB-SERIAL", "Attitude_TurnSource": "RB-SERIAL", "Attitude_HeadingSource": "",
    "FLARM_In_connected": True, "FLARM_In_receiving": True, "FLARM_In_targets": 3,
    "AttitudeSerialIn_connected": False, "AttitudeSerialIn_receiving": True,
    "ES_Dongle": "SDR stratux:1090", "ES_messages_last_minute": 247, "ES_messages_total": 371,
    "ES_traffic_targets_tracking": 1,
    "UAT_Dongle": "", "UATRadio_connected": False,
    "OGN_Dongle": "SDR stratux:868", "OGN_connected": True, "OGN_messages_last_minute": 0,
    "OGN_messages_total": 0, "OGN_noise_db": 0,
    "AIS_Dongle": "", "AIS_connected": False,
}
SITUATION = {
    "GPSFixQuality": 2, "GPSSatellites": 14, "GPSHorizontalAccuracy": 2.4, "AHRSTemperature": 31.0,
    "AHRSMagHeading": 271, "MagBody": {"Valid": False}, "AHRSStatus": 0,
    "BaroSourceType": 1, "BaroPressureAltitude": 546, "BaroTemperature": 35.1, "BaroHumidity": 0,
    "AirQualityValidity": "warm-up", "AirQualityIndex": 0, "AirQualityECO2": 0,
}
# The situation's timestamps the feeder stamps, and how old each sample is (s).
STAMPED = {"GPSLastValidNMEAMessageTime": 0.1, "BaroLastMeasurementTime": 0.1,
           "AirQualityLastMeasurementTime": 0.9, "PitotLastMeasurementTime": None}
EMS = {"outsidetemperature": 12.5}

# The enabled lines, in the order of sensorsBuild, and the disabled ones for the footer.
WANT = ["GPS", "IMU (attitude)", "Magnetometer", "Barometer", "Humidity", "Air quality", "Outside air temp",
        "Engine monitor", "AHRS in use", "Other sources", "INTERNAL (own IMU)", "RB-SERIAL (RB-02 $RBATT)", "FLARM in",
        "1090 ES (ADS-B)", "868 OGN/FLARM"]
OFF = "Off: Airspeed (pitot), NETWORK (EFIS via bridge), Attitude in (RB-02), 978 UAT, 162 AIS"


# Three sources compared: the internal sensors outvoted for the attitude, an RB-11 with all
# functions, a barometer-only one, and one configured but silent.
RB11, BARO11, DEAD11 = "SERIAL:/dev/ttyACM2", "SERIAL:/dev/ttyACM3", "SERIAL:/dev/ttyACM4"


def q_source(function, source, status="VOTING", **kw):
    return dict({"Function": function, "Source": source, "Status": status, "InUse": False, "Isolated": False, "Frozen": False,
                 "Outlier": False, "AgeMs": 60, "Roll": 0, "Pitch": 0, "Value": 0, "Nearest": 0, "NearestRatio": 0}, **kw)


def q_function(function, state, sources, **kw):
    votes = len([s for s in sources if s["Status"] == "VOTING"])
    return dict({"Function": function, "State": state, "StateText": "", "Paired": len([s for s in sources if s["Status"] != "NOT COMPARED"]),
                 "Voting": votes, "Source": next((s["Source"] for s in sources if s["InUse"]), ""),
                 "Isolated": " ".join(s["Source"] for s in sources if s["Isolated"]), "MaxDiff": 0, "MaxRatio": 0,
                 "PeakDiff": 0, "PeakRatio": 0, "Mid": "", "SelfTest": 1, "Steps": 100, "StepMicros": 50, "Sources": sources}, **kw)


def quorum():
    return {"Functions": [
        q_function("Horizon", 2, [q_source("Horizon", "INTERNAL", Isolated=True), q_source("Horizon", "NETWORK"),
                                  q_source("Horizon", RB11, InUse=True)], MaxDiff=14.2, MaxRatio=2.4),
        q_function("Heading", 0, [q_source("Heading", "INTERNAL", InUse=True), q_source("Heading", "NETWORK", "NOT COMPARED"),
                                  q_source("Heading", RB11, "NO DATA")]),
        q_function("Baro", 1, [q_source("Baro", "INTERNAL", InUse=True), q_source("Baro", "NETWORK"), q_source("Baro", RB11),
                               q_source("Baro", BARO11)], MaxDiff=48, MaxRatio=0.24),
        q_function("Airspeed", 3, [q_source("Airspeed", "NETWORK", InUse=True), q_source("Airspeed", RB11)], MaxDiff=17, MaxRatio=1.7),
    ]}


def remote(source, offers, **kw):
    return dict({"Device": source[7:], "Source": source, "Opened": True, "Offers": offers, "Ever": offers, "AgeMs": 80,
                 "Sentences": 1200, "Rejected": 0}, **kw)


class Feeder:
    """Plays the daemon: /status once a second carries UptimeClock, /situation its sample
    stamps on the same clock (Go's year 1, an hour in so it is never Go's zero time).
    STAMPED ages are kept as set; None is never ("0001-01-01T00:00:00Z")."""

    def __init__(self, d):
        self.d = d
        self.lock = threading.Lock()
        self.ages = dict(STAMPED)
        self.t0 = time.monotonic()
        self.stop = threading.Event()
        self.thread = threading.Thread(target=self.run, daemon=True)

    def stamp(self, age):
        if age is None:
            return "0001-01-01T00:00:00Z"
        t = 3600 + time.monotonic() - self.t0 - age
        return "0001-01-01T%02d:%02d:%06.3fZ" % (t // 3600, t % 3600 // 60, t % 60)

    def tick(self):
        with self.lock:
            self.d.srv.status["UptimeClock"] = self.stamp(0)
            for field, age in self.ages.items():
                self.d.srv.situation[field] = self.stamp(age)
            status, situation = copy.deepcopy(self.d.srv.status), copy.deepcopy(self.d.srv.situation)
        self.d.srv.push("/status", status)
        self.d.srv.push("/situation", situation)

    def run(self):
        while not self.stop.wait(0.5):
            self.tick()

    def start(self):
        self.tick()
        self.thread.start()
        return self

    def update(self, status=None, situation=None, ages=None, replace_status=None):
        with self.lock:
            if replace_status is not None:
                self.d.srv.status = replace_status
            self.d.srv.status.update(status or {})
            self.d.srv.situation.update(situation or {})
            self.ages.update(ages or {})

    def close(self):
        self.stop.set()


ROWS = """[...document.querySelectorAll('[ui-view] .addonSensorsRow')].map(r => ({
    cls: r.className,
    name: r.querySelector('.addonSensorsName').textContent.trim(),
    detail: r.querySelector('.addonSensorsDetail').textContent.trim(),
    text: r.querySelector('.addonSensorsText').textContent.trim(),
    dot: getComputedStyle(r.querySelector('.addonSensorsDot')).backgroundColor }))"""
# textContent, not innerText: the CSS upper-cases the headers
GROUPS = "[...document.querySelectorAll('[ui-view] .addonSensorsGroup')].map(e => e.textContent.trim())"
# {group: [[name, state word, detail], ...]}
BY_GROUP = """Object.fromEntries([...document.querySelectorAll('[ui-view] .addonSensorsSection:not(.addonSensorsDevices)')].map(g => [
    g.querySelector('.addonSensorsGroup').textContent.trim(),
    [...g.querySelectorAll('.addonSensorsRow')].map(r => ['Name', 'Text', 'Detail'].map(
        c => r.querySelector('.addonSensors' + c).textContent.trim()))]))"""
FOOTER = "document.querySelector('[ui-view] .addonSensorsFooter').innerText.trim()"
# The text of each row (name, detail, state word) and the footer lines, as boxes
BOXES = """[...document.querySelectorAll('[ui-view] .addonSensorsName, [ui-view] .addonSensorsDetail,'
          + ' [ui-view] .addonSensorsText, [ui-view] .addonSensorsFooter > div')]
           .filter(e => e.textContent.trim() != '')
           .map(e => { const b = e.getBoundingClientRect();
                       return {c: e.className, l: b.left, r: b.right, top: b.top, bottom: b.bottom}; })"""
LIST_BOX = """(() => { const b = document.querySelector('[ui-view] .addonSensorsList').getBoundingClientRect();
                       return {top: b.top, bottom: b.bottom}; })()"""


def setup(d):
    d.srv.rest["/addons"] = d.srv.rest["/addons"] + [ADDON]
    d.srv.settings = copy.deepcopy(SETTINGS)
    d.srv.status = copy.deepcopy(STATUS)
    d.srv.situation.update(copy.deepcopy(SITUATION))
    d.srv.rest["/getEMS"] = copy.deepcopy(EMS)


def ready(d):
    d.page.wait("""(() => { const i = angular.element(document.body).injector();
                            return !!i && !!i.get('$state').get('sensors'); })()""", timeout=15, label="addon")
    kt.route(d, "addons/sensors", READY)
    d.page.pump(0.5)


def check_glass(d, res, width, height):
    """Every visible text box inside the round glass, or inside the plate. On the round panel
    only the rows the list shows count: the others are scrolled out of it."""
    lst = d.page.eval(LIST_BOX)
    off = []
    for b in d.page.eval(BOXES):
        if "addonSensorsFooter" not in b["c"] and (b["bottom"] <= lst["top"] or b["top"] >= lst["bottom"]):
            continue  # scrolled out of the list
        top, bottom = max(b["top"], lst["top"]) if "Footer" not in b["c"] else b["top"], b["bottom"]
        if "Footer" not in b["c"]:
            bottom = min(bottom, lst["bottom"])
        if width == height:
            for x in (b["l"], b["r"]):
                for y in (top, bottom):
                    if math.hypot(x - width / 2, y - height / 2) > kt.ROUND_RADIUS:
                        off.append((b["c"], round(x), round(y)))
        elif top < 0 or bottom > height + 1 or b["l"] < 0 or b["r"] > width + 1:
            off.append((b["c"], round(b["l"]), round(top), round(b["r"]), round(bottom)))
    res.check(not off, "sensors %dx%d: every text is on the glass" % (width, height), off[:4])


def by_name(rows):
    return {r["name"].split(" · ")[0]: r for r in rows}


def main():
    res = Result()
    d = kt.boot((1024, 600), setup)
    feed = Feeder(d).start()
    try:
        ready(d)
        rows = d.page.eval(ROWS)
        names = [r["name"].split(" · ")[0] for r in rows]
        res.check(names == WANT, "the enabled sensors only, in order", names)
        groups = d.page.eval(GROUPS)
        res.check(groups == [S, A, I, R], "a header per group, in order", groups)
        by = by_name(rows)
        res.check(by["AHRS in use"]["name"] == "AHRS in use · RB-SERIAL" and by["AHRS in use"]["text"] == "BACKUP"
                  and by["AHRS in use"]["dot"] == "rgb(255, 255, 0)"
                  and by["AHRS in use"]["detail"] == "INTERNAL is not working, on the 2nd source",
                  "the AHRS in use, yellow on a backup source", by["AHRS in use"])
        res.check(by["Other sources"]["text"] == "BACKUP" and by["Other sources"]["dot"] == "rgb(255, 255, 0)"
                  and by["Other sources"]["detail"] == "G RB-SERIAL, turn RB-SERIAL, heading none",
                  "where G, turn rate and heading come from", by["Other sources"])
        res.check(by["INTERNAL (own IMU)"]["text"] == "NOT WORKING"
                  and by["INTERNAL (own IMU)"]["name"] == "INTERNAL (own IMU) · 1st in priority, simple engine"
                  and by["INTERNAL (own IMU)"]["detail"] == "no valid attitude · 4 s ago"
                  and by["RB-SERIAL (RB-02 $RBATT)"]["text"] == "IN USE",
                  "each listed source: not working with why, in use",
                  [by["INTERNAL (own IMU)"], by["RB-SERIAL (RB-02 $RBATT)"]])
        res.check(by["1090 ES (ADS-B)"]["detail"] == "247 msg/min, 1 aircraft, 371 total"
                  and by["1090 ES (ADS-B)"]["name"] == "1090 ES (ADS-B) · SDR stratux:1090"
                  and by["868 OGN/FLARM"]["text"] == "SILENT",
                  "receiver counters and dongle, a silent band in yellow", [by["1090 ES (ADS-B)"], by["868 OGN/FLARM"]])
        res.check(by["Outside air temp"]["detail"] == "12.5 °C", "OAT reading from /getEMS", by["Outside air temp"])
        res.check(by["GPS"]["name"] == "GPS · u-blox 8" and by["GPS"]["text"] == "OK"
                  and by["GPS"]["dot"] == "rgb(0, 255, 0)" and by["GPS"]["detail"] == "3D GPS + SBAS, 14 sats, ±2.4 m",
                  "working: chip, green OK, the reading, no age", by["GPS"])
        res.check(by["Barometer"]["detail"] == "546 ft PA, 35.1 °C" and by["IMU (attitude)"]["detail"] == "die 31.0 °C",
                  "barometer and IMU readings", [by["Barometer"], by["IMU (attitude)"]])
        res.check(by["Magnetometer"]["text"] == "FAULT" and by["Magnetometer"]["dot"] == "rgb(255, 0, 0)"
                  and by["Magnetometer"]["detail"] == "axis Y stuck · 5 s ago",
                  "failed: red, the reason and how long ago", by["Magnetometer"])
        res.check(by["Air quality"]["dot"] == "rgb(255, 255, 0)" and by["Air quality"]["text"] == "WARM-UP",
                  "not ready: yellow", by["Air quality"])
        res.check("addonSensorsState-absent" in by["Humidity"]["cls"] and by["Humidity"]["text"] == "NOT FITTED",
                  "optional hardware not fitted: dimmed, not red", by["Humidity"])
        foot = d.page.eval(FOOTER)
        res.check("8 working · 4 not ready · 2 failed" in foot and OFF in foot,
                  "footer: the counts and the disabled sensors", foot)
        d.shot("sensors_mixed")
        d.page.eval("(() => { const l = document.querySelector('[ui-view] .addonSensorsList'); l.scrollTop = l.scrollHeight; })()")
        d.page.pump(0.3)
        d.shot("sensors_mixed_bottom")

        # The magnetometer comes back, calibrated: the next status shows it.
        feed.update(status={"Mag_AgeMs": 20, "Mag_Fault": ""}, situation={"MagBody": {"Valid": True}})
        d.page.wait("[...document.querySelectorAll('[ui-view] .addonSensorsText')].map(e => e.textContent.trim())[2] == 'OK'",
                    timeout=5, label="mag OK")
        by = by_name(d.page.eval(ROWS))
        foot = d.page.eval(FOOTER)
        res.check("9 working · 4 not ready · 1 failed" in foot and by["Magnetometer"]["detail"] == "heading 271°",
                  "a recovery shows on the next status", [foot, by["Magnetometer"]])

        # The GPS stops: its last NMEA stamp no longer moves on the daemon's clock.
        feed.update(ages={"GPSLastValidNMEAMessageTime": 7})
        d.page.wait("[...document.querySelectorAll('[ui-view] .addonSensorsText')].map(e => e.textContent.trim())[0] == 'STALE'",
                    timeout=5, label="GPS stale")
        gps = by_name(d.page.eval(ROWS))["GPS"]
        res.check(gps["detail"] in ("no new sample · 7 s ago", "no new sample · 8 s ago") and gps["dot"] == "rgb(255, 0, 0)",
                  "a stopped GPS reads STALE, red, with its age", gps)
        feed.update(ages={"GPSLastValidNMEAMessageTime": 0.1})

        # The own GPS is unplugged and the remote device gives the position (main/gpsbackup.go).
        feed.update(status={"GPS_connected": False, "GPS_Source": "RB-SERIAL", "GPS_Backup_Device": "/dev/ttyACM2"})
        d.page.wait("document.querySelector('[ui-view] .addonSensorsList').textContent.includes('Backup, /dev/ttyACM2')", timeout=5, label="GPS backup")
        gps = by_name(d.page.eval(ROWS))["GPS"]
        res.check(gps["text"] == "OK" and gps["dot"] != "rgb(255, 0, 0)", "the backup GPS in use reads OK and is named", gps)
        feed.update(status={"GPS_connected": True, "GPS_Source": "OWN", "GPS_Backup_Device": ""})

        # The sources compared with each other, from GET /quorum.
        res.check(Q not in d.page.eval(GROUPS), "no Cross-check group on a daemon without GET /quorum", d.page.eval(GROUPS))
        d.srv.settings["AttitudeSourcePriority"] = ["INTERNAL", "NETWORK", RB11, BARO11, DEAD11]
        d.srv.rest["/quorum"] = quorum()
        feed.update(status={
            "Attitude_Active": RB11, "Attitude_Healthy": {"INTERNAL": True, "NETWORK": True, "RB-SERIAL": True, RB11: True,
                                                          BARO11: False, DEAD11: False},
            "Quorum": {"Horizon": {"State": 2, "Isolated": "INTERNAL"}},
            "RemoteSensors": [remote(RB11, "HLTBA", Ever="HLTMBA", Rejected=3), remote(BARO11, "B"),
                              remote(DEAD11, "", AgeMs=-1, Sentences=0)]})
        d.page.eval("location.reload()")
        ready(d)
        stop = threading.Event()

        def votes():  # the daemon votes on: the counter moves
            while not stop.wait(0.3):
                for f in d.srv.rest["/quorum"]["Functions"]:
                    f["Steps"] += 2
        threading.Thread(target=votes, daemon=True).start()
        d.page.wait("(%s).indexOf('%s') >= 0" % (GROUPS, Q), timeout=8, label="cross-check")
        rows = d.page.eval("(%s).filter(r => r.text)" % ROWS)
        cross = [r for r in rows if r["name"].split(" · ")[0] in ("Comparator", "Attitude", "Heading", "Altitude", "Airspeed")]
        got = {r["name"]: (r["text"], r["detail"]) for r in cross}
        res.check(got == {
            "Comparator": ("OK", "power-up test passed, 5 sources"),
            "Attitude · from /dev/ttyACM2": ("ISOLATED", "INTERNAL disagrees, not used. 3 of 3 voting"),
            "Heading · from INTERNAL": ("NO COMP", "1 of 2 voting"),
            "Altitude · from INTERNAL": ("OK", "4 of 4 voting, largest difference 48 ft, 24 % of the limit"),
            "Airspeed · from NETWORK": ("MISCOMP", "the sources disagree: largest difference 17 kt, 170 % of the limit"),
        }, "the comparator and each function", got)
        groups = d.page.eval(BY_GROUP)
        got = {r[0]: tuple(r[1:]) for r in groups[Q][5:]}
        res.check(got == {
            "INTERNAL · shown for HDG ALT": ("NOT USED", "ATT disagrees with the others; votes ATT HDG ALT"),
            "NETWORK · shown for IAS": ("OK", "votes ATT ALT IAS, not compared HDG"),
            "/dev/ttyACM2 · shown for ATT": ("PARTIAL", "votes ATT ALT IAS, no data HDG, 3 bad of 1203 sentences"),
            "/dev/ttyACM3": ("OK", "votes ALT"),
            "/dev/ttyACM4": ("NO DATA", "open, no valid sentence since start"),
        }, "each paired source: what it votes on, outvoted, bad sentences, silent", got)
        table = d.page.eval("[...document.querySelectorAll('[ui-view] .addonSensorsDevices tr')].slice(1).map("
                            "r => [...r.cells].map(c => c.textContent.trim()))")
        res.check(table == [["/dev/ttyACM2", "HLTBA", "HLTMBA", "0.1 s", "3"], ["/dev/ttyACM3", "B", "B", "0.1 s", "0"],
                            ["/dev/ttyACM4", "-", "-", "never", "0"]],
                  "the serial devices: what each sends now, has sent, how long ago, bad sentences", table)
        got = {r[0].split(" · ")[0]: r[1] for r in groups[A]}
        res.check(got == {"AHRS in use": "BACKUP", "Other sources": "BACKUP", "INTERNAL (own IMU)": "NOT USED",
                          "NETWORK (EFIS via bridge)": "STANDBY", "/dev/ttyACM2": "IN USE", "/dev/ttyACM3": "NO ATTITUDE",
                          "/dev/ttyACM4": "NOT WORKING"},
                  "the attitude group lists each serial device once, and names the outvoted source", got)
        d.page.eval("[...document.querySelectorAll('[ui-view] .addonSensorsGroup')].filter(e => e.textContent.trim() == '%s')[0].scrollIntoView()" % Q)
        d.page.pump(0.3)
        d.shot("sensors_cross_check")
        d.page.eval("document.querySelector('[ui-view] .addonSensorsDevices').scrollIntoView({block: 'end'})")
        d.page.pump(0.3)
        d.shot("sensors_devices")
        d.srv.rest["/quorum"]["Functions"][0]["SelfTest"] = 2
        d.page.wait("(%s)['%s'][0][1] == 'COMP FAIL'" % (BY_GROUP, Q), timeout=5, label="self-test failed")
        stop.set()
        d.page.wait("(%s)['%s'][0][1] == 'STOPPED'" % (BY_GROUP, Q), timeout=8, label="votes stopped")
        res.check(True, "a failed power-up test and a comparator that stops voting are named")

        # An older daemon: no health fields in /status.
        old = {k: v for k, v in STATUS.items() if not k.startswith(("Attitude_", "IMU_", "Mag_", "Baro_", "EMS_"))}
        feed.update(replace_status=old)
        d.page.wait("document.querySelector('[ui-view] .addonSensorsError') != null", timeout=5, label="old daemon")
        foot = d.page.eval(FOOTER)
        res.check("This daemon does not report sensor health" in foot,
                  "a daemon without the health fields is named, not a wrong list", foot)
        d.shot("sensors_old_daemon")
        errs = kt.errors(d, "sensors")
        res.check(not errs, "no JS error", errs[:3])
    finally:
        feed.close()
        kt.close(d)

    for width, height in kt.PANELS:
        d = kt.boot((width, height), setup)
        feed = Feeder(d).start()
        try:
            ready(d)
            check_glass(d, res, width, height)
            feed.update(status={"RemoteSensors": [remote(RB11, "HLTBA", Ever="HLTMBAO", Rejected=1234), remote(BARO11, "B", Opened=False)]})
            d.page.wait("document.querySelector('[ui-view] .addonSensorsDevices') != null", timeout=5, label="devices")
            wide = d.page.eval("""(() => { const l = document.querySelector('[ui-view] .addonSensorsList');
                const t = document.querySelector('[ui-view] .addonSensorsDevices table');
                l.scrollTop = l.scrollHeight; return [t.scrollWidth, l.clientWidth, l.scrollWidth]; })()""")
            res.check(wide[0] <= wide[1] and wide[2] <= wide[1], "sensors %dx%d: the device table fits the width" % (width, height), wide)
            d.page.pump(0.3)
            d.shot("sensors_devices_%dx%d" % (width, height))
            time.sleep(10)  # the navigation buttons fade out (css/style.css fadeBackground)
            d.shot("sensors_%dx%d" % (width, height))
        finally:
            feed.close()
            kt.close(d)
    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())
