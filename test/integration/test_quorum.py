"""The sensor quorum (main/quorum.go) in the real daemon, on three pseudo-terminals with a
simulated RB-11 on each (no root, no hardware).

A simulated GPS receiver gives the fix that starts the flight log. The three nodes send $RBATT
and $RBAIR at 10 Hz and agree for the 30 s a new source settles; then the first, the one
shown, reads 20 deg more roll. Checks that it is isolated and the attitude moves to the second,
that /getStatus and GET /quorum say so, that the alert is silent, and that the SQLite flight
log tells the whole story; then measures the installation offsets on that log.

    python3 test_quorum.py       (about 2 min after the build)
"""

import json
import os
import pty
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

from test_gnssdiag import ROOT, Receiver, nmea


class Node(threading.Thread):
    """An RB-11 with every function, on the master side of a pseudo-terminal."""

    def __init__(self):
        super().__init__(daemon=True)
        self.master, self.slave = pty.openpty()
        tty.setraw(self.slave)
        os.set_blocking(self.master, False)
        self.device = os.ttyname(self.slave)
        self.roll = 2.0
        self.bad_checksum = False
        self.halt = threading.Event()

    def run(self):
        n = 0
        while not self.halt.wait(0.1):
            n += 1
            w = (0, 0.1, 0.2, 0.1)[n % 4]
            out = nmea("RBATT,%.2f,%.2f,0,1,0,0,0,0,0,,,,,,,%.2f,,0.5" % (self.roll + w, 3 + w, 90 + w))
            out += nmea("RBAIR,26.8154,,,0,%.1f,," % (185.2 + w))
            if self.bad_checksum:
                out += b"$RBATT,1,2,3*00\r\n"
                self.bad_checksum = False
            try:
                os.write(self.master, out)
            except BlockingIOError:
                pass  # nobody reading


def main():
    failed = []

    def check(ok, label, detail=""):
        print("  %s %s%s" % ("PASS" if ok else "FAIL", label, "" if ok else "  [%s]" % (detail,)))
        if not ok:
            failed.append(label)

    tmp = tempfile.mkdtemp(prefix="quorum-", dir=os.environ.get("QUORUM_TMP"))
    env = dict(os.environ, GOWORK="off", LIBRARY_PATH=ROOT, CGO_CFLAGS_ALLOW="-L" + ROOT)
    binary = os.path.join(tmp, "stratuxrun")
    subprocess.run(["go", "build", "-o", binary, "./main/"], cwd=ROOT, env=env, check=True)
    os.makedirs(os.path.join(tmp, "web", "settings"))
    gps, nodes = Receiver(), [Node() for _ in range(3)]
    names = ["SERIAL:" + n.device for n in nodes]
    with open(os.path.join(tmp, ".stratux.conf"), "w") as fh:
        json.dump({"GPS_Enabled": True, "GpsManualConfig": True, "GpsManualChip": "ublox8", "GpsManualDevice": gps.device,
                   "GpsManualTargetBaud": 115200, "UAT_Enabled": False, "ES_Enabled": False, "OGN_Enabled": False,
                   "AIS_Enabled": False, "IMU_Sensor_Enabled": False, "BMP_Sensor_Enabled": False, "Audio_Enabled": False,
                   "AttitudeSourcePriority": names, "RemoteSensorDevices": [{"Device": n.device} for n in nodes],
                   "ReplayLog": True, "ReplayLogPath": tmp}, fh)
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    log_path = os.path.join(tmp, "daemon.log")

    def get(path):
        with urllib.request.urlopen("http://127.0.0.1:%d%s" % (port, path), timeout=3) as r:
            return json.load(r)

    def wait(test, timeout, path="/getStatus"):
        """The first answer `test` accepts, or the last one seen."""
        last, end = {}, time.monotonic() + timeout
        while time.monotonic() < end and daemon.poll() is None:
            try:
                last = get(path)
                if test(last):
                    break
            except OSError:
                pass
            time.sleep(0.2)
        return last

    def rows(sql):
        found = []
        for name in os.listdir(tmp):
            if name.startswith("flightlog-") and name.endswith(".sqlite"):
                db = sqlite3.connect("file:%s?mode=ro" % os.path.join(tmp, name), uri=True, timeout=5)
                try:
                    found += db.execute(sql).fetchall()
                except sqlite3.OperationalError:
                    pass  # not written yet
                finally:
                    db.close()
        return found

    for t in [gps] + nodes:
        t.start()
    with open(log_path, "wb") as log:
        daemon = subprocess.Popen([binary, "-port", str(port)], cwd=tmp, stdout=log, stderr=log, start_new_session=True,
                                  env=dict(os.environ, HOME=tmp, LD_LIBRARY_PATH=ROOT))
    try:
        st = wait(lambda s: s["Quorum"]["Horizon"]["State"] == 1, 60)
        q = st.get("Quorum", {})
        check(all(q[f]["State"] == 1 and q[f]["Voting"] == 3 and q[f]["Source"] == names[0]
                  for f in ("Horizon", "Heading", "Baro", "Airspeed")) and q["SelfTest"] == 1,
              "three nodes that agree: every function OK on the first, self-test passed", q)

        nodes[0].roll += 20
        nodes[1].bad_checksum = True
        t0 = time.monotonic()
        st = wait(lambda s: s["Attitude_Active"] == names[1], 10)
        took = time.monotonic() - t0
        check(st["Attitude_Active"] == names[1] and 1.8 < took < 5, "the node 20 deg off is left after 2 s", (st["Attitude_Active"], took))
        st = wait(lambda s: s["Quorum"]["Horizon"]["Isolated"] == names[0], 5)
        q = st["Quorum"]
        check(q["Horizon"]["State"] == 2 and q["Horizon"]["Isolated"] == names[0] and q["Baro"]["Source"] == names[0]
              and q["Baro"]["State"] == 1, "isolated for the attitude only: its barometer stays in use", q)
        roll = get("/getSituation")["AHRSRoll"]
        check(abs(roll - 2) < 0.5, "the roll shown is the second's", roll)
        detail = get("/quorum")["Functions"][0]
        first = detail["Sources"][1] if detail["Sources"][0]["Source"] != names[0] else detail["Sources"][0]
        check(first["Source"] == names[0] and first["Isolated"] and first["NearestRatio"] > 1 and abs(first["Roll"] - 22) < 0.5,
              "GET /quorum has the reading that was refused", detail)
        listed = wait(lambda a: any("DISAGREES" in x["Title"] for x in a), 5, "/getAlerts")
        mine = [a for a in listed if "DISAGREES" in a["Title"]]
        check([a["Title"] for a in mine] == [nodes[0].device + " ATT DISAGREES - NOT USED"] and mine[0]["Tts"] == "",
              "one silent alert names the device", mine)

        # The log is written every 10 s.
        story = "select min(q.id), q.StateText, q.Isolated, q.Source from quorum q where q.Function = 'Horizon' group by q.StateText, q.Source order by 1"
        wait(lambda s: any(r[1] == "ISOLATED" and r[3] == names[1] for r in rows(story)), 20)
        got = [r[1:] for r in rows(story)]
        check(("OK", "", names[0]) in got and got[-1] == ("ISOLATED", names[0], names[1]), "the flight log tells the story in order", got)
        refused = rows("select Source, round(avg(Roll)), min(NearestRatio) > 1 from quorum_source where Function = 'Horizon' and Isolated group by Source")
        check(refused == [(names[0], 22.0, 1)], "with what the refused node read", refused)
        steps = rows("select max(Steps) - min(Steps), count(*), max(StepMicros) from quorum where Function = 'Horizon' and Paired = 3")[0]
        check(4 <= steps[0] / max(1, steps[1] - 1) <= 6, "a row a second, 5 votes in each", steps)
        dev = rows("select Device, max(Rejected), max(Sentences) > 100 from remote_sensor group by Device")
        check(sorted(dev) == sorted((n.device, int(n is nodes[1]), 1) for n in nodes), "each device's sentences, and the bad one", dev)
        # A minute of level flight at 95 kt in the log being written: the offsets can be measured.
        got = wait(lambda m: m["Sources"], 90, "/quorum/offsets?reference=" + names[1])
        by = {s["Source"]: s for s in got.get("Sources", [])}
        check(sorted(by) == sorted([names[0], names[2]]) and abs(by[names[0]]["Roll"] - 20) < 0.2 and by[names[2]]["Roll"] == 0
              and all(s["Pitch"] == 0 and s["AltitudeFt"] == 0 and s["Samples"] >= 60 for s in by.values()),
              "GET /quorum/offsets measures the nodes on the open log", got)
        print("  (slowest vote on this machine: %d us)" % steps[2])
    finally:
        if daemon.poll() is None:
            os.killpg(daemon.pid, signal.SIGKILL)
        daemon.wait()
        for t in [gps] + nodes:
            t.halt.set()
            t.join(2)
        if failed:
            with open(log_path, errors="replace") as fh:
                print("--- end of the daemon log\n" + "".join(fh.readlines()[-25:]))
        shutil.rmtree(tmp, ignore_errors=True)
    print("\n%s" % ("%d FAILED" % len(failed) if failed else "all passed"))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
