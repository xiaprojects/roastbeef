#!/usr/bin/env python3
"""A knob and an RB-12 work the displays (RBP-015), end to end (no root, no hardware):

    python3 test_display_commands.py       about two minutes after the build

The real daemon, two real headless browsers on the RB-01 pages, and an RB-11 knob and an RB-12 on
pseudo-terminals. The lines are those of rb-platform docs/display-control/interfaces.md, made
here by hand. A browser that is stopped (SIGSTOP) is a display whose Wi-Fi went off.
"""

import json
import os
import pty
import re
import select
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(HERE))
sys.path.insert(0, os.path.join(HERE, "..", "display"))

from cdp import Chrome  # noqa: E402
from rbdevice import nmea  # noqa: E402

KNOB = "RBDSP,11,,1.2,,A1B2C3D4E5F8,,,120,1,,,,,,1,0,esp32c3,RB-11-C3-KNOB"
RB12 = "RBDSP,12,28,1.8.0,TU,F412FA9C1E22,0,0,3600,1,12.31,REM,0,183420,29812,1,0,esp32s3,RB-12-TOUCH-30hz-USB-2.8-20MHz"


class Port(threading.Thread):
    """A device that says hello every 10 s and keeps the lines it gets, with their time."""

    def __init__(self, hello):
        super().__init__(daemon=True)
        self.hello, self.lines, self.halt = hello, [], threading.Event()
        # The other end is left closed: RB-01 does not open a port that another program has open
        self.master, slave = pty.openpty()
        self.device = os.ttyname(slave)
        os.close(slave)

    def run(self):
        rest, hello = b"", None
        poll = select.poll()
        poll.register(self.master, select.POLLIN)
        while not self.halt.is_set():
            events = dict(poll.poll(20)).get(self.master, 0)
            if events & select.POLLHUP:  # RB-01 has not opened it
                hello = None
                time.sleep(0.02)
                continue
            if hello is None:
                hello = time.monotonic() + 0.5
            if time.monotonic() >= hello:
                hello = time.monotonic() + 10
                self.send(nmea(self.hello))
            if events & select.POLLIN:
                rest += os.read(self.master, 4096)
                *lines, rest = rest.split(b"\r\n")
                self.lines += [(time.monotonic(), line.decode("latin-1")) for line in lines]

    def send(self, line):
        os.write(self.master, (line + "\r\n").encode("latin-1"))

    def lists(self):
        """Every complete list of the displays: (when, [[name, screen, default], ...])."""
        out, rows = [], []
        for when, line in list(self.lines):
            m = re.fullmatch(r"\$RBSTA,DSP,(\d+),(\d+),([^,]*),([^,]*),([^,]*)\*[0-9A-F]{2}", line)
            if not m or nmea(line[1:-3]) != line:
                continue
            number, many = int(m[1]), int(m[2])
            rows = (rows if number > 1 else []) + ([[m[3], m[4], m[5]]] if many else [])
            if number == many:
                out.append((when, rows))
        return out


def prepare(tmp, settings, *flags):
    """The daemon, its settings and a copy of the pages in tmp: it writes in them."""
    env = dict(os.environ, GOWORK="off", LIBRARY_PATH=ROOT, CGO_CFLAGS_ALLOW="-L" + ROOT)
    subprocess.run(["go", "build", *flags, "-o", os.path.join(tmp, "stratuxrun"), "./main/"], cwd=ROOT, env=env, check=True)
    for name in subprocess.run(["git", "ls-files", "-z", "web"], cwd=ROOT, capture_output=True, text=True).stdout.split("\0"):
        if name and os.path.isfile(os.path.join(ROOT, name)):
            os.makedirs(os.path.join(tmp, os.path.dirname(name)), exist_ok=True)
            shutil.copy(os.path.join(ROOT, name), os.path.join(tmp, name))
    # The GPS off: the daemon must not look for one on the ports of this computer
    with open(os.path.join(tmp, ".stratux.conf"), "w") as fh:
        json.dump(dict({"GPS_Enabled": False, "UAT_Enabled": False, "ES_Enabled": False, "OGN_Enabled": False,
                        "AIS_Enabled": False, "IMU_Sensor_Enabled": False, "BMP_Sensor_Enabled": False,
                        "Audio_Enabled": False}, **settings), fh)


def start(tmp, **env):
    """The daemon on a free port: (process, http address). The log is daemon.log."""
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    with open(os.path.join(tmp, "daemon.log"), "wb") as log:
        daemon = subprocess.Popen([os.path.join(tmp, "stratuxrun"), "-port", str(port)], cwd=tmp, stdout=log, stderr=log,
                                  start_new_session=True, env=dict(os.environ, HOME=tmp, LD_LIBRARY_PATH=ROOT, **env))
    return daemon, "http://127.0.0.1:%d" % port


def family(pid):
    """The process and all its descendants."""
    parents = {}
    for line in subprocess.run(["ps", "-eo", "pid=,ppid="], capture_output=True, text=True).stdout.splitlines():
        child, parent = map(int, line.split())
        parents.setdefault(parent, []).append(child)
    out = [pid]
    for p in out:
        out += parents.get(p, [])
    return out


class Screen:
    """A browser on the RB-01 pages: one display."""

    def __init__(self, base, name="", default=False):
        self.page = Chrome.launch(window="1024,768")
        self.page.goto(base + "/RB-01/index.html")
        self.set(name, default)
        self.page.goto(base + "/RB-01/index.html#/timers")
        self.page.wait("typeof angular !== 'undefined' && !!angular.element(document.body).scope()?.keypadSettings?.directKey?.A",
                       timeout=40, label="the pages")

    def set(self, name, default=False):
        self.page.eval("localStorage.setItem('displayName', %s); localStorage.%s" % (
            json.dumps(name), "setItem('displayDefault', 'true')" if default else "removeItem('displayDefault')"))

    def at(self):
        return self.page.eval("location.hash.split('?')[0]")

    def go(self, page):
        self.page.eval("location.hash = %s" % json.dumps(page))

    def freeze(self, on):
        for pid in family(self.page.proc.pid):
            try:
                os.kill(pid, signal.SIGSTOP if on else signal.SIGCONT)
            except ProcessLookupError:
                pass


def main():
    for port in (2000, 30011):
        with socket.socket() as s:
            s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            try:
                s.bind(("", port))
            except OSError:
                print("  SKIP: TCP port %d is taken, another daemon?" % port)
                return 0
    failed = []

    def check(ok, label, detail=""):
        print("  %s %s%s" % ("PASS" if ok else "FAIL", label, "" if ok else "  [%s]" % (detail,)), flush=True)
        if not ok:
            failed.append(label)

    tmp = tempfile.mkdtemp(prefix="displays-", dir=os.environ.get("DISPLAYS_TMP"))
    log_path = os.path.join(tmp, "daemon.log")
    daemon, knob, rb12, screens = None, Port(KNOB), Port(RB12), []
    try:
        prepare(tmp, {"ControlSerialDevices": [{"Device": knob.device}, {"Device": rb12.device}]})
        knob.start()
        rb12.start()
        daemon, base = start(tmp)

        def get(path):
            with urllib.request.urlopen(base + path, timeout=3) as r:
                return json.load(r)

        def until(test, timeout):
            """The seconds until `test` is true, None if it does not become so."""
            start = time.monotonic()
            while time.monotonic() < start + timeout:
                try:
                    if test():
                        return time.monotonic() - start
                except OSError:
                    pass
                time.sleep(0.02)
            return None

        def last():
            lists = rb12.lists()
            return lists[-1][1] if lists else None

        def names():
            return sorted(row[0] for row in last() or [])

        # ---- the list ----------------------------------------------------------
        check(until(lambda: last() == [], 40) is not None, "no display yet: the RB-12 is told that there is none", last())
        until(lambda: len(rb12.lists()) >= 4, 10)
        times = [when for when, _ in rb12.lists()]
        gaps = [round(b - a, 2) for a, b in zip(times, times[1:])]
        check(gaps and all(1.7 <= g <= 2.6 for g in gaps), "then every 2 s", gaps)

        screens.append(Screen(base, "primario", True))
        one = screens[0]
        until(lambda: any(d["name"] == "primario" for d in get("/display").values()), 20)
        took = until(lambda: ["primario", "CLK", "1"] in (last() or []), 5)
        check(took is not None and took < 0.5, "a display connects: in the list within 500 ms", (took, last()))
        screens.append(Screen(base, "Cabina, è"))
        two = screens[1]
        check(until(lambda: last() == [["Cabina_ _", "CLK", "0"], ["primario", "CLK", "1"]], 15) is not None,
              "a second one, with a comma and an accent in its name", last())

        def pages(want, timeout=2.0):
            """Both displays, when they are where they should be, or after the timeout."""
            until(lambda: [one.at(), two.at()] == want, timeout)
            time.sleep(0.4)  # and the other one stays
            return [one.at(), two.at()]

        def reset():
            one.go("#/timers")
            two.go("#/timers")
            time.sleep(0.5)

        # ---- the commands --------------------------------------------------------
        for label, port, body, want in (
                ("the knob, button B, no name", knob, "RBCMD,NAV,,B", ["#/radar", "#/timers"]),
                ("the RB-12, SHOW with no name", rb12, "RBCMD,SHOW,,MAP", ["#/map", "#/timers"]),
                ("NAV with the name of the other one", rb12, "RBCMD,NAV,Cabina_ _,B", ["#/timers", "#/radar"]),
                ("SHOW with its name", rb12, "RBCMD,SHOW,Cabina_ _,AFD", ["#/timers", "#/airfields"]),
                ("SHOW with the name of the default one, in capitals", rb12, "RBCMD,SHOW,PRIMARIO,COM", ["#/radio", "#/timers"]),
                ("a name that is not connected", rb12, "RBCMD,SHOW,secondario,MAP", ["#/timers", "#/timers"]),
                ("a key that does not exist", knob, "RBCMD,NAV,,E", ["#/timers", "#/timers"])):
            reset()
            port.send(nmea(body))
            got = pages(want)
            check(got == want, "%s: %s" % (label, " and ".join(want)), got)
        reset()
        knob.send(nmea("RBCMD,NAV,,B")[:-2] + "00")
        check(pages(["#/timers"] * 2) == ["#/timers"] * 2, "a wrong checksum: nothing moves", [one.at(), two.at()])

        line = (nmea("RBCMD,NAV,,B") + "\r\n" + nmea("RBCMD,SHOW,,MAP") + "\r\n").encode()
        for port in (2000, 30011):
            with socket.create_connection(("127.0.0.1", port), timeout=3) as s:
                s.sendall(line)
                time.sleep(0.5)
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
            for port in (4000, 8087, 10110, 30011, 49002):
                try:
                    s.sendto(line, ("127.0.0.1", port))
                except ConnectionRefusedError:
                    pass
        got = pages(["#/timers"] * 2, 0.5)
        check(got == ["#/timers"] * 2, "the same lines on TCP 2000 and 30011 and on UDP: nothing moves", got)

        # ---- two with one name -----------------------------------------------------
        two.set("Primario")
        check(until(lambda: names() == ["Primario", "primario"], 5) is not None, "two with one name: two lines", last())
        rb12.send(nmea("RBCMD,SHOW,primario,RDR"))
        got = pages(["#/radar", "#/radar"])
        check(got == ["#/radar", "#/radar"], "a command to that name works both", got)
        two.set("tablet")
        until(lambda: names() == ["primario", "tablet"], 5)

        # ---- one goes silent and comes back ------------------------------------------
        reset()
        two.freeze(True)
        ages = lambda: {d["name"]: d["ageMs"] for d in get("/display").values()}
        since = time.monotonic() - ages()["tablet"] / 1000
        rb12.send(nmea("RBCMD,SHOW,primario,MAP"))
        check(until(lambda: one.at() == "#/map", 3) is not None, "one display frozen: the other one still obeys", one.at())
        gone = until(lambda: names() == ["primario"], 40)
        age = time.monotonic() - since
        check(gone is not None and 24.8 <= age <= 26, "silent: out of the list after 25 s (%.1f s)" % age, last())
        rb12.send(nmea("RBCMD,SHOW,tablet,MAP"))
        time.sleep(1)
        two.freeze(False)
        back = until(lambda: names() == ["primario", "tablet"], 20)
        check(back is not None, "it comes back: in the list again (%.1f s)" % (back or -1), last())
        time.sleep(1)
        check(two.at() == "#/timers", "what was sent to it while it was out of the list does not arrive later", two.at())
        rb12.send(nmea("RBCMD,SHOW,tablet,RDR"))
        check(until(lambda: two.at() == "#/radar", 3) is not None, "and it obeys again", two.at())

        check(not knob.lines, "the knob was sent nothing", knob.lines[:3])
        errors = [e for s in screens for e in s.page.errors if "exception" in str(e).lower() or "TypeError" in str(e)]
        check(not errors, "no error in the pages", errors[:2])
    finally:
        for s in screens:
            s.freeze(False)
            s.page.close()
        knob.halt.set()
        rb12.halt.set()
        if daemon:
            if daemon.poll() is None:
                os.killpg(daemon.pid, signal.SIGKILL)
            daemon.wait()
        if failed and os.path.exists(log_path):
            with open(log_path, errors="replace") as fh:
                print("--- end of the daemon log\n" + "".join(fh.readlines()[-25:]))
        shutil.rmtree(tmp, ignore_errors=True)
    print("\n%s" % ("%d FAILED" % len(failed) if failed else "all passed"))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
