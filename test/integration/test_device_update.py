#!/usr/bin/env python3
"""The update of an RB-11 over USB from RB-01's own page, end to end (no root, no hardware):

    python3 test_device_update.py       about two minutes after the build

The real daemon and a real headless browser on the OTA page. RB-Cloud, esptool, an RB-11 knob and
an RB-12 are simulated: esptool writes a file as the flash, and the RB-11 says the version that is
in it. The daemon is built with another place for rb-cloud.json, so the one of this computer is
not read, and the first esptool in its PATH is the simulated one.
"""

import hashlib
import http.server
import io
import json
import os
import shutil
import signal
import socket
import struct
import sys
import tarfile
import tempfile
import threading
import time
import urllib.error
import urllib.request

from test_display_commands import RB12, Chrome, Port, prepare, start

IMAGE = "RB-11-C3-KNOB"
HELLO = "RBDSP,11,,%s,,A1B2C3D4E5F8,,,120,1,,,,,,1,0,esp32c3," + IMAGE
SECRET = "token-of-the-unit"
SETTINGS = 0x200000  # behind the firmware, as in partitions.csv of the RB-11
TABLE = 0x8000

ESPTOOL = """#!/usr/bin/env python3
import glob, os, sys, time
sys.argv[1:3] == ["--port", %(port)r] or sys.exit("another port: %%s" %% sys.argv)
command, args = sys.argv[3], sys.argv[4:]
with open(%(calls)r, "a") as fh:
    fh.write(command + "\\n")
for _ in range(20):
    time.sleep(0.1)
    for fd in glob.glob("/proc/[0-9]*/fd/*"):
        try:
            os.readlink(fd) != %(port)r or sys.exit("the port is open in " + fd)
        except OSError:
            pass
with open(%(flash)r, "r+b") as flash:
    if command == "read_flash":
        flash.seek(int(args[0], 0))
        open(args[2], "wb").write(flash.read(int(args[1], 0)))
    elif command == "write_flash":
        for at, name in zip(args[::2], args[1::2]):
            flash.seek(int(at, 0))
            flash.write(open(name, "rb").read())
"""


def firmware(version, settings=SETTINGS):
    """A merged image: the partition table with its MD5, and the version at 0x10000."""
    rows = b"".join(b"\xaa\x50" + bytes(kind) + struct.pack("<II", at, size) + bytes(20)
                    for kind, at, size in (((0, 0), 0x10000, 0x1F0000), ((1, 2), settings, 0x6000)))
    table = rows + b"\xeb\xeb" + b"\xff" * 14 + hashlib.md5(rows).digest()
    image = bytearray(b"N" * 0x20123)
    image[TABLE:TABLE + 0xC00] = table.ljust(0xC00, b"\xff")
    image[0x10000:0x10008] = version.encode().ljust(8, b"\0")
    return bytes(image)


def package(image):
    out = io.BytesIO()
    with tarfile.open(fileobj=out, mode="w:gz") as tar:
        info = tarfile.TarInfo("firmware.bin")
        info.size = len(image)
        tar.addfile(info, io.BytesIO(image))
    return out.getvalue()


class Cloud(http.server.BaseHTTPRequestHandler):
    """RB-Cloud. packages: model -> [(file, version number, content, MD5)]"""

    packages, bad = {}, []

    def do_GET(self):
        path, _, query = self.path.partition("?")
        parts = path.strip("/").split("/")
        if query != "Authorization=" + SECRET or parts[:2] != ["updates", "UNIT"]:
            self.bad.append(self.path)
            return self.send_error(403)
        rows = self.packages.get(parts[2], [])
        if len(parts) == 3:
            body = json.dumps([{"file": f, "version": n, "component": "firmware", "md5sum": m, "size": len(c)} for f, n, c, m in rows]).encode()
        else:
            body = next((c for f, _, c, _ in rows if [f, "download"] == parts[3:]), None)
            if body is None:
                return self.send_error(404)
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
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

    good = {v: firmware(v) for v in ("0.0.1", "0.0.2")}
    moved = firmware("0.0.3", settings=0x210000)

    def row(file, content, md5=None):
        return file, int(file.split("-")[-2]), content, md5 or hashlib.md5(content).hexdigest()

    new, old = IMAGE + "-2-20261230", IMAGE + "-1-20261229"
    Cloud.packages = {"RB-11": [row(old, package(good["0.0.1"])), row(new, package(good["0.0.2"])),
                                row("RB-11-C3-EMS-K9-9-20261230", package(b"another image")), row("RB-11-C3-KNOB-TTL-9-20261230", package(b"another image")),
                                row(IMAGE + "-3-20261230", package(good["0.0.2"]), "0" * 32), row(IMAGE + "-4-20261230", package(moved))],
                      "RB-02": [row("RB-02-9-20261230", package(b"another product"))]}
    tmp = tempfile.mkdtemp(prefix="update-", dir=os.environ.get("UPDATE_TMP"))
    flash_path, calls_path, cloud_json = (os.path.join(tmp, n) for n in ("flash", "calls", "rb-cloud.json"))

    def flash():
        with open(flash_path, "rb") as fh:
            return fh.read()

    def calls():
        with open(calls_path) as fh:
            return fh.read().split()

    settings = b"compass calibration" * 1000
    with open(flash_path, "wb") as fh:
        fh.write(good["0.0.1"].ljust(SETTINGS, b"\xff") + settings.ljust(0x20000, b"\xff"))
    open(calls_path, "w").close()
    cloud = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Cloud)
    threading.Thread(target=cloud.serve_forever, daemon=True).start()
    with open(cloud_json, "w") as fh:
        json.dump({"device_id": "UNIT", "base_url": "http://127.0.0.1:%d" % cloud.server_port, "authorization": SECRET}, fh)

    class Knob(Port):
        """It says the version that is in the flash."""

        hello = property(lambda self: HELLO % flash()[0x10000:0x10008].rstrip(b"\0").decode(), lambda self, value: None)

    knob, rb12, daemon, page = Knob(""), Port(RB12), None, None
    os.mkdir(os.path.join(tmp, "bin"))
    with open(os.path.join(tmp, "bin", "esptool"), "w") as fh:
        fh.write(ESPTOOL % {"port": knob.device, "calls": calls_path, "flash": flash_path})
    os.chmod(os.path.join(tmp, "bin", "esptool"), 0o755)
    try:
        prepare(tmp, {"ControlSerialDevices": [{"Device": knob.device}, {"Device": rb12.device}]}, "-ldflags", "-X main.otaConfigPath=" + cloud_json
                + " -X main.stratuxVersion=v9.8.7 -X main.stratuxBuild=0123abc-dirty")
        knob.start()
        rb12.start()
        daemon, base = start(tmp, PATH=os.path.join(tmp, "bin") + ":" + os.environ["PATH"])

        def get(path):
            with urllib.request.urlopen(base + path, timeout=5) as r:
                return json.load(r)

        def install(**request):
            """The API without the page: the HTTP status."""
            body = json.dumps(dict({"model": "RB-11", "device": knob.device}, **request)).encode()
            try:
                with urllib.request.urlopen(base + "/updates/remote/install", body, timeout=5) as r:
                    return r.status
            except urllib.error.HTTPError as e:
                return e.code

        def until(test, timeout):
            end = time.monotonic() + timeout
            while time.monotonic() < end:
                try:
                    if test():
                        return True
                except OSError:
                    pass
                time.sleep(0.1)
            return False

        def device(version):
            return lambda: any(d["device"] == knob.device and d["available"] and d["version"] == version for d in get("/devices"))

        check(until(lambda: device("0.0.1")() and any(d["product"] == 12 and d["available"] for d in get("/devices")), 40),
              "RB-01 knows the RB-11 with 0.0.1 and the RB-12", None)

        page = Chrome.launch(window="1024,768")
        page.goto(base + "/RB-01/index.html#/ota")
        view = "document.querySelector('[ui-view] %s')"

        def press(selector, text=""):
            """A real press on the button, in the middle of the page, if it is what is there."""
            find = "[...document.querySelectorAll('[ui-view] %s')].find(e => e.offsetParent && e.innerText.includes(%s))" % (selector, json.dumps(text))
            page.wait("!!(%s) && !(%s).disabled" % (find, find), timeout=30, label=selector)
            page.eval("(%s).scrollIntoView({block: 'center'})" % find)
            page.pump(0.3)
            box = page.eval("(() => { const e = %s, r = e.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;"
                            " return {x: x, y: y, hit: e.contains(document.elementFromPoint(x, y))}; })()" % find)
            if not box["hit"]:
                raise RuntimeError("%s %s is covered" % (selector, text))
            for kind in ("mousePressed", "mouseReleased"):
                page.send("Input.dispatchMouseEvent", type=kind, x=box["x"], y=box["y"], button="left", clickCount=1)

        def text(selector):
            return page.eval("%s?.innerText || ''" % (view % selector))

        # Covers: RB-HLR-SYS-010
        def test_version():
            status = get("/getStatus")
            check([status["Version"], status["Build"]] == ["v9.8.7", "0123abc-dirty"], "/getStatus has the version and the build of the daemon", status)
            check(until(lambda: "v9.8.7" in text("#otaCurrentVersion") and "0123abc-dirty" in page.eval("document.querySelector('[ui-view]').innerText"), 10),
                  "and the OTA page shows them", text("#otaCurrentVersion"))

        test_version()

        def offers():
            """The rows of AUTO: [[device and reason, [packages]], ...]"""
            return page.eval("[...document.querySelectorAll('[ui-view] .otaRemoteOffer')].map(e => [e.innerText, "
                             "[...e.querySelectorAll('.otaRemoteMatch')].map(m => m.innerText.replace('INSTALL', '').trim())])")

        def offer(name):
            return next((o for o in offers() if name in o[0]), ["", None])

        def auto():
            """AUTO, read again."""
            press("#otaRemoteManual", "MANUAL")
            press("#otaRemoteManual", "AUTO")
            page.wait("document.querySelectorAll('[ui-view] .otaRemoteOffer').length == 2 && !document.querySelector('[ui-view] #otaRemoteEmpty').offsetParent",
                      timeout=15, label="AUTO")

        def ended(state, words, timeout=30):
            return until(lambda: state + ":" in text("#otaRemoteStatus") and words in text("#otaRemoteStatus"), timeout)

        # ---- AUTO --------------------------------------------------------------------
        page.wait("document.querySelectorAll('[ui-view] .otaRemoteOffer').length == 2", timeout=40, label="AUTO")
        want = [IMAGE + "-4-20261230", IMAGE + "-3-20261230", new]
        check(offer(IMAGE)[1] == want, "AUTO: only the newer packages of this image, the newest first", offers())
        check(offer("RB-12")[1] == [] and "no updates for this product" in offer("RB-12")[0], "AUTO: nothing for the RB-12, and why", offers())
        check(install(file="RB-11-C3-EMS-K9-9-20261230") == 409 and install(file=old) == 409, "the API refuses another image and the same version", None)
        check(install(file=new, device="/dev/null") == 404, "the API refuses a port that is not in the settings", None)
        check(calls() == [], "nothing was started by it", calls())

        before = flash()
        press(".otaRemoteMatch button")
        page.wait(view % "#otaRemoteConfirm" + ".offsetParent !== null", timeout=5, label="the question")
        press("#otaRemoteCancel")
        time.sleep(1)
        check(calls() == [] and get("/updates/remote/status")["state"] == "idle", "CANCEL starts nothing", calls())

        # ---- 0.0.1 to 0.0.2 -------------------------------------------------------------
        find = "[...document.querySelectorAll('[ui-view] .otaRemoteMatch')].find(e => e.innerText.includes('%s')).querySelector('button').id = 'thisOne'"
        page.eval(find % new)
        heard = len(knob.lines)
        press("#thisOne")
        press("#otaRemoteConfirmInstall")
        check(until(lambda: "running" in text("#otaRemoteStatus"), 10), "the page shows that it runs", text("#otaRemoteStatus"))
        check(install(file=new) == 409, "a second install is refused meanwhile", None)
        check(ended("done", "written and verified"), "0.0.2 is written and verified", text("#otaRemoteStatus"))
        after = flash()
        check(calls() == ["read_flash", "write_flash"], "the place of the settings is read before the write", calls())
        check(after[:len(good["0.0.2"])] == good["0.0.2"] and after[SETTINGS:] == before[SETTINGS:], "the flash is the new image, with the settings of before", None)
        check(until(device("0.0.2"), 15), "the port is used again, and the RB-11 says 0.0.2", get("/devices"))
        check(until(lambda: "0.0.2" in offer(IMAGE)[0] and new not in (offer(IMAGE)[1] or [new]), 25), "the page shows 0.0.2 by itself, and no longer offers it", offers())

        # ---- a damaged package, then settings in another place ----------------------------
        before = flash()
        page.eval(find % (IMAGE + "-3-20261230"))
        press("#thisOne")
        press("#otaRemoteConfirmInstall")
        check(ended("failed", "wrong MD5") and flash() == before and len(calls()) == 2, "a damaged package: refused before esptool", text("#otaRemoteStatus"))
        auto()
        page.eval(find % (IMAGE + "-4-20261230"))
        press("#thisOne")
        press("#otaRemoteConfirmInstall")
        check(ended("failed", "Nothing was written") and flash() == before and calls()[2:] == ["read_flash"],
              "settings that cannot be kept: nothing is written, the page asks", (text("#otaRemoteStatus"), calls()))
        press("#otaRemoteEraseCancel")
        time.sleep(1)
        check(flash() == before and len(calls()) == 3, "CANCEL there writes nothing", calls())

        # ---- MANUAL: back to 0.0.1 ----------------------------------------------------------
        press("#otaRemoteManual", "MANUAL")
        page.wait("document.querySelectorAll('[ui-view] .otaRemoteUpdate').length == 7", timeout=15, label="all the packages")
        check(True, "MANUAL shows all 7 packages")
        page.eval("[...document.querySelectorAll('[ui-view] .otaRemoteUpdate')].find(e => e.innerText.includes('%s')).querySelector('button').id = 'back'" % old)
        press("#back")
        page.wait("document.querySelectorAll('[ui-view] #otaRemoteDevice option').length == 3", timeout=5, label="the devices")
        page.eval("(() => { const s = %s; s.selectedIndex = [...s.options].findIndex(o => o.text.includes(%s)); s.dispatchEvent(new Event('change')); })()"
                  % (view % "#otaRemoteDevice", json.dumps(IMAGE)))
        page.pump(0.3)
        check("does not match" in text("#otaRemoteConfirm") and "own risk" in text("#otaRemoteConfirm"), "an older one: it does not match, at your own risk", text("#otaRemoteConfirm"))
        press("#otaRemoteConfirmInstall")
        check(ended("done", "written and verified"), "0.0.1 is written again", text("#otaRemoteStatus"))
        after = flash()
        check(after[:len(good["0.0.1"])] == good["0.0.1"] and after[SETTINGS:] == before[SETTINGS:], "with the settings of before", None)
        check(until(device("0.0.1"), 15), "and the RB-11 says 0.0.1", get("/devices"))

        with open(os.path.join(tmp, "daemon.log"), errors="replace") as fh:
            log = fh.read()
        check(SECRET not in log and "Firmware:" in log, "the token of the unit is not in the log", None)
        check(not Cloud.bad, "every question to RB-Cloud was for this unit", Cloud.bad[:3])
        check(all(line.startswith("$RBCMD") is False for _, line in knob.lines[heard:]), "the RB-11 was sent no command", knob.lines[heard:][:3])
        errors = [e for e in page.errors if "TypeError" in str(e)]
        check(not errors, "no error in the page", errors[:2])
    finally:
        if page:
            page.close()
        knob.halt.set()
        rb12.halt.set()
        cloud.shutdown()
        if daemon:
            if daemon.poll() is None:
                os.killpg(daemon.pid, signal.SIGKILL)
            daemon.wait()
            if failed or sys.exc_info()[0]:
                with open(os.path.join(tmp, "daemon.log"), errors="replace") as fh:
                    print("--- end of the daemon log\n" + "".join(fh.readlines()[-25:]))
        shutil.rmtree(tmp, ignore_errors=True)
    print("\n%s" % ("%d FAILED" % len(failed) if failed else "all passed"))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
