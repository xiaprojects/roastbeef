#!/usr/bin/env python3
"""Remote commands with a real RB-11 flight simulator board (RBP-008, RBP-009). Optional, never in CI:

    RB11_PORT=/dev/ttyACM0 python3 test_rb11_board.py                  13 to 26 minutes. Needs Chromium
    RB11_SIM=../../../rb-remote-sensor/build/host-tests/rb11_sim python3 test_rb11_board.py    the same, no board

Without one of them it is skipped. The board must have the image RB-11-C3-SIM-BENCH, which flies a circuit of
12 min 18 s and starts again; with any other image the test sends nothing. The real daemon runs with settings and
data of its own in a temporary folder, no upload, and cannot set the clock of this computer.

It sends only what the board does not store: CAGE, ATTRATE,10 (the rate of its power-on), MAGALIGN on the ground,
which the board refuses, CALIBRATION, a line that no device knows, and a RESET with the serial number of another
device, which it ignores. Its calibration is read at the start and at the end, and must be the same.
"""

import json
import os
import re
import signal
import sqlite3
import subprocess
import sys
import tempfile
import threading
import time

import test_rbcmd as rbcmd
from test_devicecommands_page import KEY, VIEW
from test_display_commands import Chrome, prepare, start
from test_rbcmd import call, check, until

IMAGE = "RB-11-C3-SIM-BENCH"
LAP = 738            # seconds. Its GNSS time is the time since power-on, so it says where the flight is
TAXI, STOP = 109, 723  # 20 km/h from TAXI, for 10 s; it stands from STOP to 97 s after the next start
OTHER_SERIAL = "A1B2C3D4E5F6"


class Bench:
    def __init__(self, url, port):
        self.url, self.port = url, port

    def situation(self):
        return call(self.url + "/getSituation")[1]

    def phase(self):
        """Seconds in the circuit, None without a fix."""
        s = self.situation()
        m = re.search(r"T(\d\d):(\d\d):(\d\d)", s["GPSTime"])
        if not m or s["GPSFixQuality"] == 0:
            return None
        return (int(m[1]) * 3600 + int(m[2]) * 60 + int(m[3])) % LAP

    def wait_phase(self, what, low, high):
        """Until the circuit is between low and high; low may be greater, over the end of the lap."""
        def there():
            p = self.phase()
            return p is not None and (low <= p < high if low < high else p >= low or p < high)
        print("....  waiting for: " + what, flush=True)
        return until(LAP + 60, there)

    def send(self, line, **more):
        time.sleep(0.4)
        return call(self.url + "/rbcmd", dict({"target": self.port, "line": line}, **more))

    def history(self, since=0):
        return call(self.url + "/rbcmd/history?since=%d" % since)[1]

    def last(self):
        return max([h["id"] for h in self.history()], default=0)

    def result(self, answer, answers=0):
        """The entry when it is final and has that many answers, or as it is after 5 s."""
        def entry():
            return next((h for h in self.history() if h["id"] == answer.get("id")), {})

        def final():
            e = entry()
            return e if e.get("result") not in (None, "sent") and len(e["answers"]) >= answers else None
        return until(5, final) or entry()

    def calibration(self):
        status, answer = self.send("CALIBRATION")
        return sorted(self.result(answer, 2).get("answers", [])) if status == 200 else answer


class Page:
    def __init__(self, url):
        self.page = Chrome.launch(window="1024,768")
        self.page.goto(url + "/RB-01/index.html")
        self.page.wait("""typeof angular !== 'undefined' && !!angular.element(document.body).injector() &&
                          !!angular.element(document.body).injector().get('$state').get('devicecommands')""", timeout=25, label="addon")
        self.page.eval("location.hash = '#/addons/devicecommands'")
        self.page.wait("!!" + VIEW, timeout=20, label="page")

    def press(self, name):
        key = KEY % json.dumps(name)
        self.page.wait("!!%s && !%s.disabled" % (key, key), timeout=20, label=name)
        self.page.eval(key + ".click()")
        self.page.pump(0.7)

    def has(self, name):
        return self.page.eval("!!" + KEY % json.dumps(name))

    def text(self):
        return self.page.eval(VIEW + ".innerText")

    def shows(self, words, seconds=6):
        try:
            self.page.wait("%s.innerText.includes(%s)" % (VIEW, json.dumps(words)), timeout=seconds, label=words)
            return True
        except Exception:
            return False


def logged(tmp):
    """The commands in the flight log, None while it is not open."""
    found = None
    for name in os.listdir(tmp):
        if name.startswith("flightlog-") and name.endswith(".sqlite"):
            db = sqlite3.connect("file:%s?mode=ro" % os.path.join(tmp, name), uri=True, timeout=5)
            try:
                found = (found or []) + [r[0] for r in db.execute("select Title from alerts where Event = 'rbcmd'")]
            except sqlite3.OperationalError:
                pass  # not written yet
            finally:
                db.close()
    return found


def on_the_ground(b, page):
    sit = b.situation()
    check("parked, by the GNSS of the board", sit["GPSGroundSpeed"] <= 5, sit["GPSGroundSpeed"])

    asked = b.last()
    status, answer = b.send("CAGE")
    check("CAGE: the pilot is asked first", status == 409 and answer["reason"] and not b.history(asked), answer)
    status, answer = b.send("CAGE", confirmed=True)
    check("CAGE is understood by the board", status == 200 and b.result(answer).get("result") == "confirmed", b.result(answer))

    status, answer = b.send("MAGALIGN", confirmed=True)
    got = b.result(answer, 1)
    check("MAGALIGN: understood, and the board says why not", status == 200 and got.get("result") == "confirmed" and got["answers"], got)
    print("      the board: %s" % got.get("answers"))

    status, answer = b.send("BENCH,1")
    check("a free line: asked first", status == 409, answer)
    status, answer = b.send("BENCH,1", confirmed=True)
    check("then written; the board does not know it", status == 200 and b.result(answer).get("result") == "no answer", b.result(answer))

    # Two programs, the same command, the same moment
    time.sleep(0.4)
    before, gate, got = b.last(), threading.Barrier(2), []

    def one():
        gate.wait()
        got.append(call(b.url + "/rbcmd", {"target": b.port, "line": "ATTRATE,10", "confirmed": True})[0])
    both = [threading.Thread(target=one) for _ in range(2)]
    for t in both:
        t.start()
    for t in both:
        t.join()
    time.sleep(1)
    new = b.history(before)
    check("two programs at once: one is written, the other refused", sorted(got) == [200, 429] and len(new) == 1
          and new[0]["result"] == "confirmed", (got, new))

    page.press("CAGE")
    check("the page asks, with the line", page.shows("SEND IT") and "$RBCMD,CAGE*" in page.text(), page.text())
    before = b.last()
    page.press("confirm")
    check("SEND IT: the page says that the board understood it", page.shows("The device understood it") and len(b.history(before)) == 1,
          (page.text(), b.history(before)))

    status, answer = b.send("RESET,ALL," + OTHER_SERIAL)
    check("RESET with the serial number of another device is refused", status == 422, answer)
    status, answer = b.send("RESET,ALL," + OTHER_SERIAL, raw=True, confirmed=True)
    check("sent all the same, the board ignores it", status == 200 and b.result(answer).get("result") == "no answer", (answer, b.result(answer)))
    check("still parked: the checks above were on the ground", b.situation()["GPSGroundSpeed"] <= 5, b.phase())


def moving(b, where):
    sit, before = b.situation(), b.last()
    print("      %s: %.0f kt, second %s of the circuit" % (where, sit["GPSGroundSpeed"], b.phase()), flush=True)
    check(where + ": it moves", sit["GPSGroundSpeed"] > 5, sit["GPSGroundSpeed"])
    for line in ("CAGE", "BENCH,1"):
        status, answer = b.send(line, confirmed=True)
        check("%s: %s is refused with the reason" % (where, line), status == 403 and "on the ground only: the aircraft is moving at" in answer["reason"], answer)
    print("      the reason: %s" % answer.get("reason"))
    check(where + ": nothing was written", not b.history(before), b.history(before))
    status, answer = b.send("ATTRATE,10", confirmed=True)
    check(where + ": ATTRATE passes and is understood", status == 200 and b.result(answer).get("result") == "confirmed", (answer, b.result(answer)))


def run(url, port, tmp, image):
    b = Bench(url, port)

    def board():
        found = [d for d in call(url + "/devices")[1] if d["device"] == port]
        return found[0] if found and found[0]["source"] == "hello" else None
    d = until(40, board)
    if not check("the board says hello", d, call(url + "/devices")):
        return
    print("      version %s, groups %s, protocol %s, %s, %s" % (d["version"], d["groups"], d["protocol"], d["chip"], d["image"]))
    if not check("it is the simulator: " + (image or "rb11_sim"), d["image"] == image and d["product"] == 11, d):
        return
    check("with its version, its serial number and the groups of both models", d["version"] and d["serial"] and d["groups"] == "3BF0", d)
    offer = until(5, lambda: next(t for t in call(url + "/rbcmd/targets")[1] if t["id"] == port)["offer"]) or []
    check("the commands of a sensor and of an engine node are offered", {"CAGE", "ATTRATE", "MAGALIGN", "CALIBRATION", "TCCAL"} <= set(offer), offer)
    check("LIGHT and SCR are not: it is no display", not {"LIGHT", "SCR"} & set(offer), offer)

    page = Page(url)
    try:
        check("the page lists the board", page.shows("RB-11", 20), page.text())
        page.press(port)
        check("the page offers the same", page.has("CAGE") and page.has("ATTRATE") and not page.has("LIGHT"), page.text())

        check("its place in the circuit is known", until(40, lambda: b.phase() is not None), b.situation()["GPSTime"])
        # RB-01 opens it with the first fix: a command sent before is in the daemon log only
        check("the flight log is open", until(20, lambda: logged(tmp) is not None))
        before_all = b.calibration()
        if not check("its calibration is read before anything else is sent", len(before_all) == 2, before_all):
            return
        print("      %s" % before_all)
        if not check("it is parked", b.wait_phase("the board parked", STOP + 3, 30)):
            return
        on_the_ground(b, page)

        b.wait_phase("taxi", TAXI + 1, TAXI + 5)
        moving(b, "taxi")
        b.wait_phase("cruise", 300, 500)
        moving(b, "in flight")
        calibration = b.calibration()
        check("CALIBRATION, a reading command, passes in flight, and is the same", calibration == before_all, calibration)
        before = b.last()
        if not page.has("CAGE"):
            page.press("back")
        page.press("CAGE")
        check("the page shows the refusal", page.shows("on the ground only") and not b.history(before), page.text())

        b.wait_phase("landed and stopped", STOP + 3, 30)
        status, answer = b.send("CAGE", confirmed=True)
        check("after the landing CAGE is accepted again", status == 200 and b.result(answer).get("result") == "confirmed", (answer, b.result(answer)))
        after = b.calibration()
        check("the board has the calibration it had", after == before_all, (before_all, after))
    finally:
        page.page.close()

    shown = json.dumps(b.history())
    log = "".join(x for x in open(os.path.join(tmp, "daemon.log"), errors="replace") if "rbcmd:" in x)
    check("the serial number is cut in the history and the daemon log", OTHER_SERIAL not in shown + log and "...E5F6" in shown and "...E5F6" in log, log)

    written = len(b.history())
    until(60, lambda: len(logged(tmp) or []) >= written)
    got = logged(tmp) or []
    check("the flight log has one row for each command written, the serial number cut", len(got) == written
          and OTHER_SERIAL not in "".join(got) and any("$RBCMD,RESET,ALL,...E5F6*" in r for r in got), (written, got))


def main():
    port, sim = os.environ.get("RB11_PORT"), os.environ.get("RB11_SIM")
    if not port and not sim:
        print("  SKIP: RB11_PORT is not set, the port of an RB-11 with the image " + IMAGE)
        return 0
    with tempfile.TemporaryDirectory(prefix="rb11board") as tmp:
        node = daemon = None
        try:
            os.mkdir(os.path.join(tmp, "bin"))
            with open(os.path.join(tmp, "bin", "date"), "w") as fh:  # the daemon sets the clock with it
                fh.write("#!/bin/sh\nexit 1\n")
            os.chmod(os.path.join(tmp, "bin", "date"), 0o755)
            settings = {"GPS_Enabled": True, "GPS_Backup_RBSerial": True, "GPS_Backup_StartDelaySec": 1,
                        "ReplayLog": True, "ReplayLogPath": tmp}
            prepare(tmp, settings)
            if not port:
                node = subprocess.Popen([os.path.abspath(sim), "--flight"], cwd=tmp, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
                port = node.stdout.readline().strip()
            conf = os.path.join(tmp, ".stratux.conf")
            with open(conf) as fh:
                settings = dict(json.load(fh), AttitudeSerialInDevice=port)
            with open(conf, "w") as fh:
                json.dump(settings, fh)
            daemon, url = start(tmp, PATH=os.path.join(tmp, "bin") + ":" + os.environ["PATH"])
            run(url, port, tmp, "" if node else IMAGE)  # rb11_sim gives no image name
        finally:
            if daemon:
                os.killpg(daemon.pid, signal.SIGTERM)
                try:
                    daemon.wait(15)
                except subprocess.TimeoutExpired:
                    os.killpg(daemon.pid, signal.SIGKILL)
                    daemon.wait()
                if rbcmd.failed:
                    print("".join(open(os.path.join(tmp, "daemon.log"), errors="replace").readlines()[-30:]))
            if node:
                node.kill()
                node.wait()
    print("\n%d checks, %d failed" % (rbcmd.checks, rbcmd.failed))
    return 1 if rbcmd.failed else 0


if __name__ == "__main__":
    sys.exit(main())
