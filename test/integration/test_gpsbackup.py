"""The GNSS backup (main/gpsbackup.go) in the real daemon (no root).

The own GPS is a TCP client of port 30011, near 43 N 12 E. The backup is an RB-11 on a
pseudo-terminal, near 45.5 N 9 E, or a real one:

    python3 test_gpsbackup.py                          simulated node, about a minute after the build
    python3 test_gpsbackup.py --device /dev/ttyACM0    a real RB-11 whose image sends GNSS

Starts without an own GPS, connects it, loses it by silence and by disconnection, and reads
the position ten times a second all along: it must always be of the receiver GPSSource names.
SKIPs if port 30011 is taken, it is fixed.
"""

import argparse
import json
import os
import pty
import re
import shutil
import signal
import socket
import sqlite3
import subprocess
import sys
import tempfile
import threading
import time
import tty
import urllib.request

from test_gnssdiag import ROOT, nmea

OWN = (43.0, 12.0)


def gnss(lat, lon, speed=95.0):
    now = time.time()
    t = time.strftime("%H%M%S.00", time.gmtime(now))
    d = time.strftime("%d%m%y", time.gmtime(now))
    pos = "%02d%07.4f,N,%03d%07.4f,E" % (int(lat), lat % 1 * 60, int(lon), lon % 1 * 60)
    return (nmea("GNRMC,%s,A,%s,%.1f,90.0,%s,,,A" % (t, pos, speed, d))
            + nmea("GNGGA,%s,%s,1,09,0.92,152.4,M,47.0,M,," % (t, pos))
            + nmea("GNGSA,A,3,02,05,07,09,13,15,20,24,29,,,,1.70,0.92,1.43"))


class Node(threading.Thread):
    """An RB-11 GNSS-TTL on the master side of a pseudo-terminal."""

    def __init__(self):
        super().__init__(daemon=True)
        self.master, self.slave = pty.openpty()
        tty.setraw(self.slave)
        os.set_blocking(self.master, False)
        self.device = os.ttyname(self.slave)
        self.halt = threading.Event()

    def run(self):
        while not self.halt.wait(0.5):
            try:
                os.write(self.master, nmea("RBDSP,11,,1.0,,A1B2C3D4E5F6,,,120,1,,,,,,1,2AF0,esp32c3,RB-11-C3-GY91-GNSS-TTL")
                         + gnss(45.5, 9.0))
            except BlockingIOError:
                pass  # nobody reading


class OwnGPS(threading.Thread):
    """The own GPS, over TCP. talking False: connected and silent."""

    def __init__(self):
        super().__init__(daemon=True)
        self.sock = socket.create_connection(("127.0.0.1", 30011), timeout=3)
        self.talking = True
        self.halt = threading.Event()

    def run(self):
        while not self.halt.wait(0.2):
            if self.talking:
                self.sock.sendall(gnss(*OWN))
        self.sock.close()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--device", help="a real RB-11 in place of the simulated one")
    args = parser.parse_args()
    with socket.socket() as s:
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        try:
            s.bind(("", 30011))
        except OSError:
            print("  SKIP: TCP port 30011 is taken, another daemon?")
            return 0
    failed = []

    def check(ok, label, detail=""):
        print("  %s %s%s" % ("PASS" if ok else "FAIL", label, "" if ok else "  [%s]" % (detail,)), flush=True)
        if not ok:
            failed.append(label)

    tmp = tempfile.mkdtemp(prefix="gpsbackup-", dir=os.environ.get("GPSBACKUP_TMP"))
    env = dict(os.environ, GOWORK="off", LIBRARY_PATH=ROOT, CGO_CFLAGS_ALLOW="-L" + ROOT)
    binary = os.path.join(tmp, "stratuxrun")
    subprocess.run(["go", "build", "-race", "-o", binary, "./main/"], cwd=ROOT, env=env, check=True)
    os.makedirs(os.path.join(tmp, "web", "settings"))
    node = None if args.device else Node()
    device = args.device or node.device
    with open(os.path.join(tmp, ".stratux.conf"), "w") as fh:
        json.dump({"GPS_Enabled": True, "GPS_Backup_RBSerial": True, "AttitudeSerialInDevice": device,
                   "UAT_Enabled": False, "ES_Enabled": False, "OGN_Enabled": False, "AIS_Enabled": False,
                   "IMU_Sensor_Enabled": False, "BMP_Sensor_Enabled": False, "Audio_Enabled": False,
                   "ReplayLog": True, "ReplayLogPath": tmp}, fh)
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    log_path = os.path.join(tmp, "daemon.log")

    def get(path):
        with urllib.request.urlopen("http://127.0.0.1:%d%s" % (port, path), timeout=3) as r:
            return json.load(r)

    seen, mixed, stop = [], [], threading.Event()

    def watch():
        while not stop.wait(0.1):
            try:
                s = get("/getSituation")
            except (OSError, ValueError):
                continue
            if s["GPSFixQuality"] == 0 or not s["GPSSource"]:
                continue
            own_place = abs(s["GPSLatitude"] - OWN[0]) < 0.01 and abs(s["GPSLongitude"] - OWN[1]) < 0.01
            seen.append((time.monotonic(), s["GPSSource"]))
            if own_place != (s["GPSSource"] == "OWN"):
                mixed.append((s["GPSSource"], s["GPSLatitude"], s["GPSLongitude"]))

    def wait(test, timeout):
        """The first /getStatus `test` accepts, or the last one seen, and the seconds it took."""
        last, t0 = {"GPS_Source": None}, time.monotonic()
        while time.monotonic() < t0 + timeout and daemon.poll() is None:
            try:
                last = get("/getStatus")
                if test(last):
                    break
            except OSError:
                pass
            time.sleep(0.1)
        return last, time.monotonic() - t0

    def source(name):
        return lambda s: s["GPS_Source"] == name

    def gps_alerts():
        return [a["Title"] for a in get("/getAlerts") if "GPS" in a["Title"]]

    if node:
        node.start()
    own = None
    with open(log_path, "wb") as log:
        daemon = subprocess.Popen([binary, "-port", str(port)], cwd=tmp, stdout=log, stderr=log, start_new_session=True,
                                  env=dict(os.environ, HOME=tmp, LD_LIBRARY_PATH=ROOT, GORACE="log_path=" + os.path.join(tmp, "race")))
    watcher = threading.Thread(target=watch, daemon=True)
    watcher.start()
    try:
        st, _ = wait(source("RB-SERIAL"), 40)
        check(st["GPS_Source"] == "RB-SERIAL" and st["GPS_Backup_Ready"] and st["GPS_Backup_Device"] == device
              and not st["GPS_connected"], "no own GPS: the position is the RB-11's", {k: v for k, v in st.items() if k.startswith("GPS_")})
        check(st["Uptime"] >= 10000, "not before 10 s after start (at %.1f s)" % (st["Uptime"] / 1000), st["Uptime"])
        sit = get("/getSituation")
        print("       %.5f %.5f, %.0f ft, %.0f kt, %d satellites, %s" % (sit["GPSLatitude"], sit["GPSLongitude"], sit["GPSAltitudeMSL"],
              sit["GPSGroundSpeed"], sit["GPSSatellites"], st["GPS_solution"]))

        own = OwnGPS()
        own.start()
        st, took = wait(source("OWN"), 20)
        check(st["GPS_Source"] == "OWN" and 9 < took < 13, "own GPS connected: used after 10 s (%.1f s)" % took, (st["GPS_Source"], took))

        for label, lose in (("silent", lambda: setattr(own, "talking", False)), ("disconnected", own.halt.set)):
            time.sleep(1)
            if label == "disconnected":
                own.talking = True
                wait(source("OWN"), 20)
                time.sleep(1)
            lost = time.monotonic()
            lose()
            st, took = wait(source("RB-SERIAL"), 10)
            gap = min((t for t, s in seen if t > lost and s == "RB-SERIAL"), default=float("inf")) - lost
            check(st["GPS_Source"] == "RB-SERIAL" and gap < 4.5, "own GPS %s: the RB-11 takes over (first position %.1f s later)" % (label, gap),
                  (st["GPS_Source"], gap))
        time.sleep(5)
        check(gps_alerts() == [], "no alert", gps_alerts())

        if node:
            node.halt.set()
            st, took = wait(source(""), 10)
            check(st["GPS_Source"] == "" and not st["GPS_Backup_Ready"], "both lost: no position (%.1f s)" % took, st["GPS_Source"])
            end = time.monotonic() + 8
            while time.monotonic() < end and not gps_alerts():
                time.sleep(0.2)
            check(gps_alerts() == ["GPS fix lost"], "and now GPS fix lost", gps_alerts())
        check(len(seen) > 100 and not mixed, "%d positions read, each of the receiver it names" % len(seen), mixed[:3])

        def logged():
            names = set()
            for name in os.listdir(tmp):
                if name.startswith("flightlog-") and name.endswith(".sqlite"):
                    db = sqlite3.connect("file:%s?mode=ro" % os.path.join(tmp, name), uri=True, timeout=5)
                    try:
                        names |= {r[0] for r in db.execute("select distinct GPSSource from mySituation")}
                    except sqlite3.OperationalError:
                        pass  # not written yet
                    finally:
                        db.close()
            return names
        end = time.monotonic() + 15
        while time.monotonic() < end and not {"OWN", "RB-SERIAL"} <= logged():
            time.sleep(1)
        check({"OWN", "RB-SERIAL"} <= logged(), "the flight log names the receiver", logged())
        reports = []
        for name in os.listdir(tmp):
            if name.startswith("race."):
                with open(os.path.join(tmp, name), errors="replace") as fh:
                    reports += [r for r in fh.read().split("==================") if "DATA RACE" in r]
        # The daemon reads globalStatus and mySituation without locks all over (issue #313): only a
        # race with its two accesses inside gpsbackup.go would be of the backup's own state.
        tops = []
        for r in reports:
            files = re.findall(r"by [^\n]*:\n  [^\n]+\n\s+\S+/(\w+\.go):(\d+)", r)
            tops.append([f for f, _ in files[:2]])
        mine = [r for r, t in zip(reports, tops) if t == ["gpsbackup.go"] * 2]
        check(reports and not mine, "no data race in the backup's own state (%d reports in the daemon)" % len(reports),
              mine[0][:2000] if mine else "the race detector reported nothing at all")
    finally:
        stop.set()
        if own:
            own.halt.set()
        if node:
            node.halt.set()
        if daemon.poll() is None:
            os.killpg(daemon.pid, signal.SIGKILL)
        daemon.wait()
        if failed:
            with open(log_path, errors="replace") as fh:
                print("--- end of the daemon log\n" + "".join(fh.readlines()[-25:]))
        shutil.rmtree(tmp, ignore_errors=True)
    print("\n%s" % ("%d FAILED" % len(failed) if failed else "all passed"))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
