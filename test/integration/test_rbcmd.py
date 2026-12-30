#!/usr/bin/env python3
"""A command to an RB device over HTTP and its answer (RBP-008), end to end (no root, no hardware):

    python3 test_rbcmd.py       about 10 s after the build

The real daemon, and an RB-02, an RB-04 and an RB-11 of rbdevice.py on ports that RB-01 reads. A
serial output has a fixed name in /dev, made by root only: main/rbcmd_rest_test.go has those.
"""

import json
import os
import signal
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

from rbdevice import Device
from test_display_commands import prepare, start

failed = checks = 0


def check(what, ok, detail=""):
    global failed, checks
    checks += 1
    failed += not ok
    print("%s  %s%s" % ("ok  " if ok else "FAIL", what, "" if ok else "   " + str(detail)[:400]), flush=True)
    return ok


def until(seconds, ask):
    """What ask gives as soon as it is true, or at the end."""
    end = time.monotonic() + seconds
    while True:
        try:
            got = ask()
        except OSError:
            got = None
        if got or time.monotonic() > end:
            return got
        time.sleep(0.1)


def call(url, body=None, **header):
    """(status, answer)"""
    data = None if body is None else json.dumps(body).encode()
    header = dict({"Content-Type": "application/json"}, **header)
    try:
        with urllib.request.urlopen(urllib.request.Request(url, data, header), timeout=5) as r:
            return r.status, json.load(r)
    except urllib.error.HTTPError as e:
        with e:
            return e.code, json.load(e)


class Sensor(Device):
    """RB-01 opens the port of a sensor only if no other program has it open: this end is closed."""

    def __init__(self, *a, **k):
        super().__init__(*a, **k)
        os.close(self.slave)
        self.slave = os.open(os.devnull, os.O_RDONLY)

    def run(self):
        while not self.halt.is_set():
            try:
                super().run()
            except OSError:  # RB-01 has not opened it
                time.sleep(0.05)


def main():
    with tempfile.TemporaryDirectory(prefix="rbcmd") as tmp:
        rb02 = Sensor("rb02", period=2)
        rb04 = Sensor("rb04", period=2)
        rb11 = Sensor("rb11", period=2)
        devices = [rb02, rb04, rb11]
        prepare(tmp, {
            "AttitudeSerialInDevice": rb02.device,
            "RemoteSensorDevices": [{"Device": rb04.device}, {"Device": rb11.device}],
            "RBCMD_Devices": {rb04.device: "RB-11 engine"},
        })
        for d in devices:
            d.start()
        daemon, url = start(tmp)
        log = os.path.join(tmp, "daemon.log")
        try:
            run(url, rb02, rb04, rb11, log)
        finally:
            os.killpg(daemon.pid, signal.SIGTERM)
            try:
                daemon.wait(15)
            except subprocess.TimeoutExpired:
                os.killpg(daemon.pid, signal.SIGKILL)
                daemon.wait()
            for d in devices:
                d.stop()
            if failed:
                print("".join(open(log, errors="replace").readlines()[-30:]))
    print("\n%d checks, %d failed" % (checks, failed))
    return failed


def commands(device):
    return [line for line, _ in device.received if line.startswith("$RBCMD")]


def run(url, rb02, rb04, rb11, log):
    def targets():
        status, answer = call(url + "/rbcmd/targets")
        return {t["id"]: t for t in answer} if status == 200 else {}

    def ready():
        t = targets()
        return t if len(t) == 3 and all(x["open"] for x in t.values()) and "LIGHT" in t[rb02.device]["offer"] \
            and "MAGCAL,GROUND" in t[rb11.device]["offer"] else None

    t = until(40, ready) or targets()
    if not check("the three ports are open, with the commands of their devices", ready(), t):
        return
    check("their answers are read, and the model set for one is kept", all(x["readBack"] for x in t.values())
          and t[rb04.device]["model"] == "RB-11 engine", t)
    status, catalogue = call(url + "/rbcmd/catalogue")
    check("the catalogue has its commands", status == 200 and any(c["name"] == "LIGHT" for c in catalogue["commands"]))

    def send(device, line, **more):
        time.sleep(0.3)
        return call(url + "/rbcmd", dict({"target": device.device, "line": line}, **more))

    def result(answer, seconds=4):
        """The entry of the history when it is final."""
        def ask():
            found = [h for h in call(url + "/rbcmd/history?since=%d" % (answer["id"] - 1))[1] if h["id"] == answer["id"]]
            return found[0] if found and found[0]["result"] != "sent" else None
        return until(seconds, ask) or {}

    status, answer = send(rb02, "LIGHT,60")
    check("LIGHT to the RB-02 is written", status == 200 and answer["line"] == "$RBCMD,LIGHT,60*02" and answer["result"] == "sent", answer)
    check("and confirmed", result(answer).get("result") == "confirmed", result(answer))
    check("the RB-02 obeyed it, once", [r for r in rb02.received if "RBCMD" in r[0]] == [("$RBCMD,LIGHT,60*02", "obeyed")], commands(rb02))
    check("no other device got it", not commands(rb04) and not commands(rb11), (commands(rb04), commands(rb11)))

    status, answer = send(rb11, "CAGE")
    check("CAGE to the RB-11 is to be confirmed by the pilot", status == 409 and answer["reason"] and not commands(rb11), answer)
    status, answer = send(rb11, "CAGE", confirmed=True)
    check("then it is written to the port that RB-01 reads, and confirmed", status == 200 and result(answer).get("result") == "confirmed", answer)
    check("the RB-11 is still read", "MAGCAL,GROUND" in targets()[rb11.device]["offer"])

    rb11.refuse = ("ATT", "not steady")
    status, answer = send(rb11, "CAGE", confirmed=True)
    got = until(3, lambda: (lambda r: r if r.get("answers") else None)(result(answer))) or {}
    check("a refusal by the device: understood, with its reason", got.get("result") == "confirmed" and got["answers"] == ["ATT: not steady"], got)

    status, answer = send(rb04, "EMSBAR,CHT,40,280,65,224,260", confirmed=True)
    check("a gauge of the RB-04", status == 200 and result(answer).get("result") == "confirmed" and commands(rb04) == [answer["line"]], answer)

    rb02.confirm = False
    status, answer = send(rb02, "LIGHT,50")
    check("no answer in 2 s: the history says so", result(answer).get("result") == "no answer", result(answer))
    time.sleep(2)
    check("and it is not sent again", commands(rb02).count(answer["line"]) == 1, commands(rb02))
    rb02.confirm = True

    n = len(commands(rb02))
    check("a value out of its limits is refused", send(rb02, "LIGHT,101")[0] == 422)
    check("an unknown port", call(url + "/rbcmd", {"target": "/dev/none", "line": "CAGE"})[0] == 404)
    time.sleep(0.3)
    check("a page of another site", call(url + "/rbcmd", {"target": rb02.device, "line": "LIGHT,60"}, Origin="http://example.com")[0] == 403)
    check("a form", call(url + "/rbcmd", {"target": rb02.device, "line": "LIGHT,60"}, **{"Content-Type": "text/plain"})[0] == 422)
    check("none of them is written", len(commands(rb02)) == n, commands(rb02))

    serial = "A1B2C3D4E5F6"
    status, answer = send(rb11, "RESET,ALL," + serial, confirmed=True)
    entry = result(answer)
    check("RESET with the serial number of the device", status == 200 and entry.get("result") == "confirmed" and rb11.received[-1][0] == answer["line"], entry)
    shown = json.dumps(call(url + "/rbcmd/history")[1])
    with open(log, errors="replace") as fh:
        lines = [x for x in fh if "rbcmd:" in x]
    check("the serial number is cut in the history and the daemon log", serial not in shown + "".join(lines) and "...E5F6" in shown and any("...E5F6" in x for x in lines), lines)


if __name__ == "__main__":
    sys.exit(1 if main() else 0)
