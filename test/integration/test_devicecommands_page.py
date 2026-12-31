#!/usr/bin/env python3
"""The commands page (#/addons/devicecommands) on the real daemon, with an RB-02 and an RB-11 of rbdevice.py:

    python3 test_devicecommands_page.py       about 40 s after the build. Needs Chromium, no root, no hardware

What the page does with each answer is in test/display/test_devicecommands.py, with a made-up daemon. This one
shows that both sides speak of the same interface.
"""

import json
import os
import signal
import subprocess
import sys
import tempfile

import test_rbcmd as rbcmd
from test_display_commands import Chrome, prepare, start
from test_rbcmd import Sensor, check, commands

VIEW = "document.querySelector('[ui-view] .addonCommandsView')"
KEY = "document.querySelector('[ui-view] [data-keypad-name=%s]')"


def run(url, rb02, rb11):
    page = Chrome.launch(window="1024,768")
    try:
        def press(name, wait=0.7):
            key = KEY % json.dumps(name)
            page.wait("!!%s && !%s.disabled" % (key, key), timeout=20, label=name)
            page.eval(key + ".click()")
            page.pump(wait)

        def shows(words, seconds=6):
            try:
                page.wait("%s.innerText.includes(%s)" % (VIEW, json.dumps(words)), timeout=seconds, label=words)
                return True
            except Exception:
                return False

        def text():
            return page.eval(VIEW + ".innerText")

        page.goto(url + "/RB-01/index.html")
        page.wait("""typeof angular !== 'undefined' && !!angular.element(document.body).injector() &&
                     !!angular.element(document.body).injector().get('$state').get('devicecommands')""", timeout=25, label="addon")
        page.eval("location.hash = '#/addons/devicecommands'")
        page.wait("!!" + VIEW, timeout=20, label="page")
        if not check("both devices are listed", shows("RB-02", 40) and shows("RB-11", 10), text()):
            return
        press(rb02.device)
        press("LIGHT")
        page.eval("angular.element(%s).scope().form.fields[0].value = '60'" % (KEY % '"percent"'))
        press("send")
        check("LIGHT goes to the RB-02 and is understood", shows("The device understood it") and commands(rb02) == ["$RBCMD,LIGHT,60*02"],
              (text(), commands(rb02)))
        press("back")
        press("back")
        press(rb11.device)
        press("CAGE")
        check("CAGE: the question of the daemon, with the line", shows("SEND IT") and "$RBCMD,CAGE*" in text() and rb11.device in text()
              and "calibrates itself" in text() and not commands(rb11), text())
        press("cancel")
        check("CANCEL writes nothing", not commands(rb11), commands(rb11))
        rb11.refuse = ("ATT", "not steady")
        press("CAGE")
        press("confirm")
        check("SEND IT writes it once, and the answer of the device is shown", shows("ATT: not steady") and len(commands(rb11)) == 1,
              (text(), commands(rb11)))
        press("CAGE")
        rb11.stop()     # its port closes, or its hello runs out after 30 s
        check("the device goes while the question is open: it closes by itself, nothing is sent",
              shows("Nothing was sent", 45) and len(commands(rb11)) == 1, (text(), commands(rb11)))
    finally:
        page.close()


def main():
    with tempfile.TemporaryDirectory(prefix="rbpage") as tmp:
        rb02, rb11 = Sensor("rb02", period=2), Sensor("rb11", period=2)
        prepare(tmp, {"AttitudeSerialInDevice": rb02.device, "RemoteSensorDevices": [{"Device": rb11.device}]})
        rb02.start()
        rb11.start()
        daemon, url = start(tmp)
        try:
            run(url, rb02, rb11)
        finally:
            os.killpg(daemon.pid, signal.SIGTERM)
            try:
                daemon.wait(15)
            except subprocess.TimeoutExpired:
                os.killpg(daemon.pid, signal.SIGKILL)
                daemon.wait()
            rb02.stop()
            if rbcmd.failed:
                print("".join(open(os.path.join(tmp, "daemon.log"), errors="replace").readlines()[-20:]))
    print("\n%d checks, %d failed" % (rbcmd.checks, rbcmd.failed))
    return rbcmd.failed


if __name__ == "__main__":
    sys.exit(main())
