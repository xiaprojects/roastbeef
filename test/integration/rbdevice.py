#!/usr/bin/env python3
"""A pretend RB-02, RB-04, RB-09 or RB-11 on a pseudo-terminal, for tests without hardware: it
says hello ($RBDSP), confirms the commands it obeys ($RBCMD, $RBDIA) and drops the others in
silence.

    python3 rbdevice.py --model rb02      prints /dev/pts/7: put it in the settings of RB-01

Tests use the class Device. The behaviour is that of rb-platform docs/remote-commands.md. The
commands and their limits are written here by hand, and are not taken from RB-01: two sides
that share a mistake would agree.
"""

import argparse
import collections
import os
import pty
import re
import select
import signal
import sys
import threading
import time
import tty

LINE_MAX = 80        # characters from the "$", 82 with CR LF
TEXT_MAX = 62        # characters of the text of a $RBDIA
HELLO_PERIOD = 10.0  # seconds


def nmea(body):
    s = 0
    for c in body.encode("latin-1"):
        s ^= c
    return "$%s*%02X" % (body, s)


# ---- the values of a command -------------------------------------------------

def number(s, low, high):
    """The number, or None: [-]digits[.digits], 12 characters at most, inside the limits."""
    if len(s) > 12 or not re.fullmatch(r"-?[0-9]+(\.[0-9]+)?", s):
        return None
    return float(s) if low <= float(s) <= high else None


def whole(s, low, high):
    return None if "." in s else number(s, low, high)


def numbers(low, high, count=1, read=number):
    return lambda v: len(v) == count and all(read(s, low, high) is not None for s in v)


def wholes(low, high, count=1):
    return numbers(low, high, count, whole)


def words(*allowed):
    return lambda v: len(v) == 1 and v[0] in allowed


def nothing(v):
    return not v


def screen(v):
    return len(v) == 1 and re.fullmatch("[A-Z]{3}", v[0]) is not None


def in_order(n):
    return None not in n and sorted(n) == n


def arc(v):
    """degree start, end, speed start, end, white, green, yellow, red"""
    if len(v) != 8:
        return False
    n = [whole(s, 0, 400 if k in (2, 3) else 360) for k, s in enumerate(v)]
    return None not in n and n[1] - n[0] >= 30 and n[3] - n[2] >= 20 and in_order(n[4:]) and n[5] >= 15


def ems_bar(v):
    """CHT or EGT, bottom, top, green, yellow, red"""
    if len(v) != 6 or v[0] not in ("CHT", "EGT"):
        return False
    bottom, top, green, yellow, red = [whole(s, 0, 400 if v[0] == "CHT" else 1000) for s in v[1:]]
    return in_order([bottom, green, yellow, red, top]) and top - bottom >= 40


def tc_cal(v):
    return (len(v) == 3 and re.fullmatch("(EGT|CHT)[1-4]|OAT", v[0]) is not None
            and number(v[1], 0.5, 1.5) is not None and number(v[2], -100, 100) is not None)


def calibration(v, count, limit):
    """The numbers of CALIBRATION=1;2;3, or None"""
    if len(v) != 1 or not v[0].startswith("CALIBRATION="):
        return None
    n = [number(s, -limit, limit) for s in v[0][len("CALIBRATION="):].split(";")]
    return n if len(n) == count and None not in n else None


def mag_write(v):
    n = calibration(v, 7, 4912)
    return n is not None and n[6] in (0, 1) and all((5 if n[6] else 10) <= x <= 120 for x in n[3:6])


def axis_write(v):
    n = calibration(v, 8, 180)
    return n is not None and all(x in (-3, -2, -1, 1, 2, 3) for x in n[:6]) and abs(n[6]) <= 50


# ---- what each product obeys, with protocol version 1 --------------------------

DISPLAY = {
    "SCR": screen,
    "LIGHT": wholes(0, 100),
}
RB09 = dict(
    DISPLAY,
    UNITSPD=words("KT", "KMH"),
    UNITQNH=words("HPA", "INHG"),
    ARC=arc,
    HDG=words("MAG", "TRK", "GYR"),
    NMEAOUT=wholes(0, 1),
)
RB02 = dict(  # without a compass: group COMPASS is not in its hello
    RB09,
    QNH=numbers(850, 1100),
    QNHAUTO=wholes(0, 1),
    CAGE=nothing,
    PANEL=numbers(-64, 64, 3),
)
RB04 = dict(DISPLAY, EMSBAR=ems_bar)
RB11 = {
    "CAGE": nothing,
    "PANEL": wholes(-64, 64, 3),
    "FILT": wholes(0, 25, 3),
    "GPSCOMP": wholes(0, 1),
    "MAGCAL": words("START", "GROUND", "LEVEL", "ACCEPT", "CANCEL", "RESET"),
    "MAGMOUNT": wholes(0, 47),
    "MAGSWING": words("START", "MARK"),
    "MAGOFS": numbers(-180, 180),
    "MAGVAR": numbers(-90, 90),
    "MAGDIP": numbers(-85, 85),
    "MAGFILT": wholes(0, 20),
    "MAGALIGN": nothing,
    "BAROADJ": wholes(-500, 500),
    "IASZERO": nothing,
    "IASFILT": wholes(0, 25),
    "ATTRATE": wholes(2, 100),
    "CALIBRATION": nothing,
    "MAG": mag_write,
    "AXIS": axis_write,
    "RESET": lambda v: v == ["ALL", "A1B2C3D4E5F6"],
}
RB11_EMS = {
    "TCCAL": tc_cal,
    "RESET": lambda v: v == ["ALL", "A1B2C3D4E5F7"],
}

# The hello of each model, "%d" where the uptime goes, that uptime at the start, and what it
# obeys. The lines are those of rb-platform docs/rbp-008/interfaces.md, which has none for an
# RB-09. The serial numbers are invented.
MODELS = {
    "rb02": ("RBDSP,2,28,1.7.5,TMIAGU,F412FA9C1E20,0,0,%d,1,12.31,ATT,7,183420,29812,1,21F,esp32s3,"
             "RB-02-TOUCH-30hz-USB-2.8-20MHz", 3600, RB02),
    "rb02-174": ("RBDSP,2,28,1.7.4,TMI,F412FA9C1E20,0,0,%d,1,12.31,ATT,7,183420,29812", 3600, {}),
    "rb04": ("RBDSP,4,28,1.7.5,TUE,F412FA9C1E21,0,0,%d,1,12.31,EMS,0,183420,29812,1,1001,esp32s3,"
             "RB-04-TOUCH-30hz-EMS-USB-2.8-20MHz", 3600, RB04),
    "rb09": ("RBDSP,9,28,1.7.5,TU,F412FA9C1E22,0,0,%d,1,12.31,ATT,0,183420,29812,1,20D,esp32s3,"
             "RB-09-TOUCH-30hz-USB-2.8-20MHz", 3600, RB09),
    "rb11": ("RBDSP,11,,1.0,,A1B2C3D4E5F6,,,%d,1,,,,,,1,2AF0,esp32c3,RB-11-C3-GY91-GNSS-USB", 120, RB11),
    "rb11-ems": ("RBDSP,11,,1.0,,A1B2C3D4E5F7,,,%d,1,,,,,,1,3000,esp32c3,RB-11-C3-EMS-K9", 120, RB11_EMS),
}
CALIBRATION_ANSWER = ("RBDIA,0,MAG,CALIBRATION=-3.70;24.40;-20.70;33.10;30.80;34.50;0",
                      "RBDIA,0,AXIS,CALIBRATION=1;2;3;2;1;-3;0.00;0.00")


def clean(text):
    """The text a device sends back: "," is ";", and what a sentence cannot carry is a space."""
    return "".join(";" if c == "," else " " if c in "$*!\\^~" or not " " <= c <= "~" else c for c in text[:TEXT_MAX])


def parse(line, commands):
    """The name of the command in a received line, or None: a line is obeyed whole or not at all."""
    m = re.fullmatch(r"\$RBCMD,([ -)+-~]*)\*([0-9A-Fa-f]{2})", line)
    if m is None or len(line) > LINE_MAX or nmea("RBCMD," + m[1])[-2:] != m[2].upper():
        return None
    name, *values = m[1].split(",")
    return name if name in commands and commands[name](values) else None


class Device(threading.Thread):
    """The device, on the master side of a pseudo-terminal. RB-01 opens `device`.

    model       a key of MODELS
    hello       False: it never says hello
    confirm     False: it obeys, and says nothing
    delay       seconds before each answer
    refuse      (component, reason): it confirms a command, then says why it does not do it
    noise       log text in front of its lines, and now and then a line with a wrong checksum
    period      seconds between two hellos
    show        called with (line, verdict) for each line received

    `received` keeps the same pairs. The verdict is "obeyed", "refused" or "dropped"."""

    def __init__(self, model, hello=True, confirm=True, delay=0.0, refuse=None, noise=False, period=HELLO_PERIOD, show=None):
        super().__init__(daemon=True)
        self.model = model
        self.body, self.uptime, self.commands = MODELS[model]
        self.hello, self.confirm, self.delay, self.refuse = hello, confirm, delay, refuse
        self.noise, self.period, self.show = noise, period, show
        self.received = []
        self.answers = collections.deque()  # (when, sentence), in the order of the commands
        self.left = b""                     # the end of a line that the port did not take yet
        self.lost = 0                       # writes that found the port full
        self.lines = 0
        self.halt = threading.Event()
        self.master, self.slave = pty.openpty()  # the slave stays open: RB-01 closes and reopens it
        tty.setraw(self.slave)
        os.set_blocking(self.master, False)
        self.device = os.ttyname(self.slave)

    def write(self, data):
        """Never waits: with nobody reading, a new line is lost whole, as on the USB port of a device."""
        if self.left and data:
            self.lost += 1
        out = self.left or data
        try:
            self.left = out[os.write(self.master, out):] if out else b""
        except BlockingIOError:
            self.lost += not self.left

    def send(self, sentence):
        out = sentence + "\r\n"
        if self.noise:
            self.lines += 1
            out = "I (%d) RB: loop " % (self.lines * 1000) + out
            if self.lines % 3 == 0:
                bad = sentence[:-2] + "%02X" % (int(sentence[-2:], 16) ^ 0x55)
                out = bad + "\r\n" + out
        self.write(out.encode())

    def take(self, line, now):
        """One received line, without its line ending."""
        if self.model == "rb09":  # it prints back each line
            self.write((line + "\r\n").encode("latin-1"))
        line = line[max(line.rfind("$"), 0):]  # something else can run into the sentence
        name = parse(line, self.commands)
        verdict = "dropped" if name is None else "refused" if self.refuse else "obeyed"
        if name is not None and self.confirm:
            answers = ["RBDIA,0,SYS," + clean(line)]
            if self.refuse:
                answers.append("RBDIA,1,%s,%s" % tuple(clean(t) for t in self.refuse))
            elif name == "CALIBRATION":
                answers += CALIBRATION_ANSWER
            self.answers.extend((now + self.delay, nmea(a)) for a in answers)
        self.received.append((line, verdict))
        if self.show:
            self.show(line, verdict)

    def run(self):
        start = hello = attitude = time.monotonic()
        pending = b""
        while not self.halt.is_set():
            if select.select([self.master], [], [], 0.02)[0]:
                pending += os.read(self.master, 4096)
                *lines, pending = re.split(rb"[\r\n]+", pending)
                pending = pending[-4096:]
                for line in lines:
                    if line:
                        self.take(line.decode("latin-1"), time.monotonic())
            now = time.monotonic()
            self.write(b"")
            while self.answers and self.answers[0][0] <= now:
                self.send(self.answers.popleft()[1])
            if self.hello and now >= hello:
                hello += self.period
                self.send(nmea(self.body % (self.uptime + int(now - start))))
            if self.model == "rb11" and now >= attitude:
                attitude += 1
                self.send(nmea("RBATT,2.00,3.00,0,0,0,1,0,0,0,,,,,,,90.00,,0.5"))

    def stop(self):
        """Ends the thread and closes the port."""
        self.halt.set()
        if self.is_alive():
            self.join(2)
        os.close(self.slave)
        os.close(self.master)


def refusal(text):
    component, comma, reason = text.partition(",")
    if not component or not reason:
        raise argparse.ArgumentTypeError('write it as "MAG,no compass chip"')
    return component, reason


def main():
    p = argparse.ArgumentParser(description="A pretend RB device on a pseudo-terminal. Ctrl-C ends it.")
    p.add_argument("--model", choices=list(MODELS), default="rb02")
    p.add_argument("--silent", action="store_true", help="no hello")
    p.add_argument("--no-confirm", action="store_true", help="obeys, and does not say so")
    p.add_argument("--delay", type=float, default=0, metavar="S", help="seconds before each answer")
    p.add_argument("--refuse", type=refusal, metavar='"MAG,no compass chip"', help="confirms, then says why not")
    p.add_argument("--noise", action="store_true", help="log text in front of its lines, and some wrong checksums")
    p.add_argument("--period", type=float, default=HELLO_PERIOD, metavar="S", help="seconds between two hellos")
    a = p.parse_args()
    if a.delay < 0 or a.period <= 0:
        p.error("--delay cannot be negative, and --period must be more than 0")
    device = Device(a.model, not a.silent, not a.no_confirm, a.delay, a.refuse, a.noise, a.period,
                    lambda line, verdict: print("%-8s %s" % (verdict, clean_print(line)), flush=True))
    signal.signal(signal.SIGTERM, lambda *_: device.halt.set())
    print(device.device, flush=True)
    device.start()
    try:
        while device.is_alive():
            device.join(0.2)
    except KeyboardInterrupt:
        pass
    device.stop()


def clean_print(line):
    return "".join(c if " " <= c <= "~" else "?" for c in line)


if __name__ == "__main__":
    sys.exit(main())
