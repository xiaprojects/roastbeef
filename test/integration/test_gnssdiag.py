"""The u-blox diagnostics (main/gnssdiag.go) in the real daemon, on a pseudo-terminal with a
simulated receiver (no root, no hardware).

The receiver is strict, as the M8 is: it sends UBX only after CFG-PRT has switched UBX output
on, reports jamming only after CFG-ITFM has enabled the monitor, and GBS only after CFG-MSG.
It sends NMEA at 10 Hz and puts each UBX answer right before the next sentence, with no line
break. Checks that the diagnostics reach /getStatus, that the NMEA loses nothing (no invalid
sentence in the log, position and 10 Hz rate kept), that a receiver which stops answering keeps
its position while the reports grow old, and that the SQLite flight log holds the reports and a
short burst of interference, which raises a silent alert.

    python3 test_gnssdiag.py
"""

import json
import math
import os
import pty
import select
import shutil
import signal
import socket
import sqlite3
import struct
import subprocess
import sys
import tempfile
import threading
import time
import tty
import urllib.request

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))


def ubx(cls, mid, payload=b""):
    body = struct.pack("<BBH", cls, mid, len(payload)) + payload
    a = b = 0
    for c in body:
        a = (a + c) & 255
        b = (b + a) & 255
    return b"\xb5\x62" + body + bytes((a, b))


def nmea(body):
    s = 0
    for c in body.encode():
        s ^= c
    return ("$%s*%02X\r\n" % (body, s)).encode()


class Receiver(threading.Thread):
    """A u-blox M8, protocol 15.00, on the master side of a pseudo-terminal."""

    def __init__(self):
        super().__init__(daemon=True)
        self.master, self.slave = pty.openpty()  # the slave stays open here: the daemon closes and reopens it
        tty.setraw(self.slave)
        os.set_blocking(self.master, False)
        self.device = os.ttyname(self.slave)
        self.ubx_out = self.monitor = self.gbs = False
        self.answering = True
        self.jamming = 1
        self.halt = threading.Event()
        self.polled = []

    def take(self, cls, mid, p):
        """One message from the daemon; returns what the receiver answers."""
        if (cls, mid) == (0x06, 0x00) and len(p) == 20:
            self.ubx_out = bool(p[14] & 1)
        elif (cls, mid) == (0x06, 0x39) and len(p) == 8:
            self.monitor = bool(p[3] & 0x80)
        elif (cls, mid) == (0x06, 0x01) and p[:2] == b"\xf0\x09":
            self.gbs = p[3] > 0
        if cls == 0x06:
            return ubx(0x05, 0x01, bytes((cls, mid))) if self.ubx_out else b""
        if p or not self.ubx_out or not self.answering:
            return b""
        self.polled.append((cls, mid))
        if (cls, mid) == (0x0A, 0x04):
            text = [b"PROTVER 15.00", b"GPS;SBAS;GLO;BDS;QZSS"]
            return ubx(cls, mid, b"2.01 (75331)".ljust(30, b"\0") + b"00080000".ljust(10, b"\0")
                       + b"".join(t.ljust(30, b"\0") for t in text))
        if (cls, mid) == (0x0A, 0x09):
            hw = bytearray(60)
            # pin masks that hold a newline and a "$": they must not reach the NMEA parser
            hw[0:4] = b"\n$\r\n"
            struct.pack_into("<HHBBB", hw, 16, 85, 2808, 2, 1, (self.jamming if self.monitor else 0) << 2)
            hw[45] = 49
            return ubx(cls, mid, bytes(hw))
        if (cls, mid) == (0x01, 0x03):
            return ubx(cls, mid, struct.pack("<IBBBBII", 0, 3, 0x0D, 0, 0, 28500, 60000))
        return b""

    def run(self):
        pending, answers, n, due = b"", b"", 0, time.monotonic()
        while not self.halt.is_set():
            if select.select([self.master], [], [], max(0, due - time.monotonic()))[0]:
                pending += os.read(self.master, 4096)
                while len(pending) >= 8 and (i := pending.find(b"\xb5\x62")) >= 0:
                    pending = pending[i:]
                    size = 8 + struct.unpack_from("<H", pending, 4)[0] if len(pending) >= 8 else 8
                    if len(pending) < size:
                        break
                    answers += self.take(pending[2], pending[3], pending[6:size - 2])
                    pending = pending[size:]
            if time.monotonic() < due:
                continue
            due += 0.1
            n += 1
            now = time.time()
            t = time.strftime("%H%M%S", time.gmtime(now)) + ".%d0" % (now % 1 * 10)
            d = time.strftime("%d%m%y", time.gmtime(now))
            out = answers + nmea("GNRMC,%s,A,4306.27936,N,01215.06729,E,95.0,90.0,%s,,,A" % (t, d))
            out += nmea("GNGGA,%s,4306.27936,N,01215.06729,E,1,12,0.80,232.5,M,44.2,M,," % t)
            if self.gbs and n % 10 == 0:
                out += nmea("GNGBS,%s,1.6,1.4,3.2,,,,,," % t)
            answers = b""
            try:
                os.write(self.master, out)
            except BlockingIOError:
                pass  # nobody reading: lost on the wire


def main():
    failed = []

    def check(ok, label, detail=""):
        print("  %s %s%s" % ("PASS" if ok else "FAIL", label, "" if ok else "  [%s]" % (detail,)))
        if not ok:
            failed.append(label)

    tmp = tempfile.mkdtemp(prefix="gnssdiag-", dir=os.environ.get("GNSSDIAG_TMP"))
    env = dict(os.environ, GOWORK="off", LIBRARY_PATH=ROOT, CGO_CFLAGS_ALLOW="-L" + ROOT)
    binary = os.path.join(tmp, "stratuxrun")
    subprocess.run(["go", "build", "-o", binary, "./main/"], cwd=ROOT, env=env, check=True)
    os.makedirs(os.path.join(tmp, "web", "settings"))
    receiver = Receiver()
    with open(os.path.join(tmp, ".stratux.conf"), "w") as fh:
        json.dump({"GPS_Enabled": True, "GpsManualConfig": True, "GpsManualChip": "ublox8", "GpsManualDevice": receiver.device,
                   "GpsManualTargetBaud": 115200, "UAT_Enabled": False, "ES_Enabled": False, "OGN_Enabled": False,
                   "AIS_Enabled": False, "IMU_Sensor_Enabled": False, "BMP_Sensor_Enabled": False, "Audio_Enabled": False,
                   "ReplayLog": True, "ReplayLogPath": tmp}, fh)
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    log_path = os.path.join(tmp, "daemon.log")

    def get(path):
        with urllib.request.urlopen("http://127.0.0.1:%d%s" % (port, path), timeout=3) as r:
            return json.load(r)

    def wait(test, timeout):
        """The first /getStatus `test` accepts, or the last one seen."""
        last, end = {}, time.monotonic() + timeout
        while time.monotonic() < end and daemon.poll() is None:
            try:
                last = get("/getStatus")
                if test(last):
                    break
            except OSError:
                pass
            time.sleep(0.2)
        return last

    receiver.start()
    with open(log_path, "wb") as log:
        daemon = subprocess.Popen([binary, "-port", str(port)], cwd=tmp, stdout=log, stderr=log, start_new_session=True,
                                  env=dict(os.environ, HOME=tmp, LD_LIBRARY_PATH=ROOT))
    try:
        st = wait(lambda s: s["GNSS_RF_AgeMs"] >= 0 and s["GNSS_RAIM_AgeMs"] >= 0 and s["GNSS_Protocol"], 45)
        check(receiver.ubx_out and receiver.monitor and receiver.gbs, "the daemon switches on UBX output, the jamming monitor and GBS",
              (receiver.ubx_out, receiver.monitor, receiver.gbs))
        want = {"GNSS_Firmware": "2.01 (75331)", "GNSS_Hardware": "00080000", "GNSS_Protocol": "15.00", "GNSS_Jamming": 1,
                "GNSS_JammingCW": 49, "GNSS_Noise": 85, "GNSS_AGC": 2808, "GNSS_Antenna": 2, "GNSS_AntennaPower": 1,
                "GNSS_Spoofing": 0, "GNSS_FirstFixMs": 28500, "GNSS_RAIM_FailedSat": ""}
        got = {k: st.get(k) for k in want}
        check(got == want, "the receiver's reports reach /getStatus", got)
        check(math.isclose(st.get("GNSS_RAIM_ErrorH", 0), math.hypot(1.6, 1.4), abs_tol=0.01), "and the GBS error", st.get("GNSS_RAIM_ErrorH"))

        def damaged():
            with open(log_path, errors="replace") as fh:
                return [line for line in fh if "Invalid NMEA" in line]
        at_start = len(damaged())  # the half sentence under way when the port is opened

        # Several polls later: still fed, and not one sentence damaged by the answers in between
        seen = len(receiver.polled)
        wait(lambda s: len(receiver.polled) >= seen + 6, 15)
        st, sit = get("/getStatus"), get("/getSituation")
        check(len(receiver.polled) >= seen + 6 and 0 <= st["GNSS_RF_AgeMs"] < 4000, "it goes on polling", (len(receiver.polled) - seen, st["GNSS_RF_AgeMs"]))
        check(receiver.polled.count((0x0A, 0x04)) <= 2, "the version is asked only until it is known", receiver.polled.count((0x0A, 0x04)))
        check(abs(sit["GPSLatitude"] - (43 + 6.27936 / 60)) < 1e-4 and sit["GPSFixQuality"] == 1, "the position is the receiver's", sit["GPSLatitude"])
        # The rate is a mean over the last 299 samples, about 15 s: at first it still holds the
        # 3 s gap of the port being reopened. It only settles at 10 if no fix is lost.
        rates = [sit["GPSPositionSampleRate"]]
        end = time.monotonic() + 40
        while abs(rates[-1] - 10) > 0.2 and time.monotonic() < end:
            time.sleep(0.5)
            rates.append(get("/getSituation")["GPSPositionSampleRate"])
        check(abs(rates[-1] - 10) <= 0.2, "at its 10 Hz", [round(r, 1) for r in rates[::8]])
        bad = damaged()[at_start:]
        check(not bad, "no NMEA sentence was damaged", bad[:3])

        # A burst shorter than the 30 s between two rows of the status table
        def listed():
            return [a for a in get("/getAlerts") if a["Title"] == "GNSS interference"]

        receiver.jamming = 2
        wait(lambda s: listed(), 10)
        receiver.jamming = 1
        burst = listed()
        check(len(burst) == 1 and burst[0]["Tts"] == "", "a burst of interference raises one silent alert", burst)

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

        status_sql = ("select GNSS_Protocol, GNSS_Jamming, GNSS_JammingCW, GNSS_Noise, GNSS_AGC, GNSS_Antenna, "
                      "round(GNSS_RAIM_ErrorV, 1) from status where GNSS_RF_AgeMs >= 0")
        alerts_sql = "select Event, Title from alerts where Title like 'GNSS%'"
        wait(lambda s: rows(status_sql) and rows(alerts_sql), 60)
        got = rows(status_sql)
        check(got and got[0][0] == "15.00" and got[0][2:] == (49, 85, 2808, 2, 3.2), "the flight log's status table holds the reports", got[:2])
        check(rows(alerts_sql) == [("raise", "GNSS interference")], "and its alerts table the burst", rows(alerts_sql))

        receiver.answering = False
        st = wait(lambda s: s["GNSS_RF_AgeMs"] > 4500, 15)
        check(st["GNSS_RF_AgeMs"] > 4500 and st["GPS_connected"] and get("/getSituation")["GPSFixQuality"] == 1,
              "a receiver that stops answering keeps its position, its reports grow old", st.get("GNSS_RF_AgeMs"))
    finally:
        if daemon.poll() is None:
            os.killpg(daemon.pid, signal.SIGKILL)
        daemon.wait()
        receiver.halt.set()
        receiver.join(2)
        if failed:
            with open(log_path, errors="replace") as fh:
                print("--- end of the daemon log\n" + "".join(fh.readlines()[-25:]))
        shutil.rmtree(tmp, ignore_errors=True)
    print("\n%s" % ("%d FAILED" % len(failed) if failed else "all passed"))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
