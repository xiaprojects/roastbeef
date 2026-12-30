"""The pretend device of rbdevice.py, against the lines of rb-platform docs/rbp-008/interfaces.md
and docs/remote-commands.md. No daemon and no hardware.

    python3 test_rbdevice.py       (about 15 s)
"""

import os
import re
import select
import signal
import subprocess
import sys
import time

from rbdevice import Device, nmea

HERE = os.path.dirname(os.path.abspath(__file__))

# interfaces.md, section A, with the uptime taken out
HELLO = {
    "rb02": "$RBDSP,2,28,1.7.5,TMIAGU,F412FA9C1E20,0,0,3600,1,12.31,ATT,7,183420,29812,1,21F,esp32s3,RB-02-TOUCH-30hz-USB-2.8-20MHz*7C",
    "rb02-174": "$RBDSP,2,28,1.7.4,TMI,F412FA9C1E20,0,0,3600,1,12.31,ATT,7,183420,29812*26",
    "rb04": "$RBDSP,4,28,1.7.5,TUE,F412FA9C1E21,0,0,3600,1,12.31,EMS,0,183420,29812,1,1001,esp32s3,RB-04-TOUCH-30hz-EMS-USB-2.8-20MHz*14",
    "rb11": "$RBDSP,11,,1.0,,A1B2C3D4E5F6,,,120,1,,,,,,1,2AF0,esp32c3,RB-11-C3-GY91-GNSS-USB*6F",
    "rb11-ems": "$RBDSP,11,,1.0,,A1B2C3D4E5F7,,,120,1,,,,,,1,3000,esp32c3,RB-11-C3-EMS-K9*37",
}

# Lines of the two documents, and others at and beyond each limit: (command, obeyed)
LINES = {
    "rb02": [
        ("LIGHT,60", 1), ("LIGHT,0", 1), ("LIGHT,100", 1), ("LIGHT,101", 0), ("LIGHT,-1", 0), ("LIGHT,60.5", 0), ("LIGHT,", 0),
        ("LIGHT", 0), ("LIGHT,60,1", 0), ("LIGHT, 60", 0), ("LIGHT,+60", 0), ("light,60", 0), ("SCR,ATT", 1), ("SCR,ATTI", 0),
        ("SCR,at1", 0), ("UNITSPD,KT", 1), ("UNITSPD,MPH", 0), ("UNITQNH,INHG", 1), ("QNH,1013.2", 1), ("QNH,850", 1),
        ("QNH,849.9", 0), ("QNH,1100", 1), ("QNH,1100.1", 0), ("QNH,nan", 0), ("QNHAUTO,1", 1), ("QNHAUTO,2", 0),
        ("HDG,TRK", 1), ("HDG,GPS", 0), ("CAGE", 1), ("CAGE,1", 0), ("PANEL,1.5,-64,64", 1), ("PANEL,1,2", 0), ("PANEL,65,0,0", 0),
        ("NMEAOUT,1", 1), ("ARC,0,300,0,200,0,45,180,270", 1), ("ARC,0,29,0,200,0,45,180,270", 0),
        ("ARC,0,300,0,19,0,45,180,270", 0), ("ARC,0,300,0,200,0,14,180,270", 0), ("ARC,0,300,0,200,0,45,30,270", 0),
        ("ARC,0,300,0,401,0,45,180,270", 0), ("MAGCAL,GROUND", 0), ("EMSBAR,CHT,40,280,65,224,260", 0), ("SCRDEF,ATT", 0), ("", 0),
    ],
    "rb02-174": [("LIGHT,60", 0), ("CAGE", 0)],
    "rb04": [
        ("LIGHT,60", 1), ("SCR,EMS", 1), ("QNH,1013", 0), ("HDG,TRK", 0), ("EMSBAR,CHT,40,280,65,224,260", 1),
        ("EMSBAR,CHT,40,170,40,150,135", 0), ("EMSBAR,EGT,400,950,400,850,880", 1), ("EMSBAR,CHT,0,401,0,1,2", 0),
        ("EMSBAR,CHT,100,139,100,110,120", 0), ("EMSBAR,OIL,40,280,65,224,260", 0), ("EMSNUM,OILP,25,55,95,95", 0),
    ],
    "rb09": [("LIGHT,60", 1), ("HDG,MAG", 1), ("QNH,1013", 0), ("CAGE", 0)],
    "rb11": [
        ("MAGCAL,GROUND", 1), ("MAGCAL,RESET", 1), ("MAGCAL,AGAIN", 0), ("CAGE", 1), ("PANEL,1,-2,3", 1), ("PANEL,1.5,-2,3", 0),
        ("FILT,0,25,3", 1), ("FILT,0,26,3", 0), ("MAGMOUNT,47", 1), ("MAGMOUNT,48", 0), ("MAGOFS,-180", 1), ("MAGVAR,90.1", 0),
        ("MAGDIP,-60.5", 1), ("MAGSWING,MARK", 1), ("MAGFILT,21", 0), ("MAGALIGN", 1), ("BAROADJ,-500", 1), ("BAROADJ,501", 0),
        ("IASZERO", 1), ("IASFILT,25", 1), ("GPSCOMP,0", 1), ("ATTRATE,100", 1), ("ATTRATE,1", 0), ("LIGHT,60", 0),
        ("MAG,CALIBRATION=-3.70;24.40;-20.70;33.10;30.80;34.50;0", 1), ("MAG,CALIBRATION=-3.70;24.40;-20.70;9;30.80;34.50;0", 0),
        ("MAG,CALIBRATION=", 0), ("AXIS,CALIBRATION=1;2;3;2;1;-3;0.00;0.00", 1), ("AXIS,CALIBRATION=1;2;4;2;1;-3;0.00;0.00", 0),
        ("GPSBAUD,9600", 0), ("RESET,ALL,A1B2C3D4E5F6", 1), ("RESET,ALL,A1B2C3D4E5F7", 0), ("RESET,ALL", 0), ("TCCAL,EGT1,1,0", 0),
    ],
    "rb11-ems": [
        ("TCCAL,EGT4,1.02,-3.5", 1), ("TCCAL,OAT,1,0", 1), ("TCCAL,CHT5,1,0", 0), ("TCCAL,EGT1,1.6,0", 0), ("TCCAL,EGT1,1,101", 0),
        ("RESET,ALL,A1B2C3D4E5F7", 1), ("CAGE", 0),
    ],
}


class Port:
    """A device, and RB-01's end of its port."""

    def __init__(self, model, **options):
        self.dev = Device(model, **options)
        self.fd = os.open(self.dev.device, os.O_RDWR | os.O_NOCTTY | os.O_NONBLOCK)
        self.rest = b""
        self.dev.start()

    def __enter__(self):
        return self

    def __exit__(self, *_):
        os.close(self.fd)
        self.dev.stop()

    def lines(self, seconds, enough=None):
        """[(when, line)] of the next seconds, or until `enough` of them are there."""
        got, end = [], time.monotonic() + seconds
        while (left := end - time.monotonic()) > 0 and (enough is None or len(got) < enough):
            if select.select([self.fd], [], [], left)[0]:
                self.rest += os.read(self.fd, 4096)
                *whole, self.rest = self.rest.split(b"\r\n")
                got += [(time.monotonic(), w.decode()) for w in whole]
        return got

    def ask(self, line, seconds=1.0, enough=None):
        os.write(self.fd, (line + "\r\n").encode())
        return [text for _, text in self.lines(seconds, enough)]


def good(line):
    return re.fullmatch(r"\$[^*]*\*[0-9A-F]{2}", line) is not None and nmea(line[1:-3]) == line


def no_uptime(line):
    f = line[:-3].split(",")
    return f[:8] + f[9:]


def main():
    failed = []

    def check(ok, label, detail=""):
        print("  %s %s%s" % ("PASS" if ok else "FAIL", label, "" if ok else "  [%s]" % (detail,)))
        if not ok:
            failed.append(label)

    for model, want in HELLO.items():
        with Port(model) as p:
            got = [t for _, t in p.lines(1, 1)]
            check(got[:1] == [want], "%s: its hello is the one of interfaces.md" % model, got)
    with Port("rb09") as p:
        got = [t for _, t in p.lines(1, 1)]
        check(len(got) == 1 and good(got[0]) and got[0].startswith("$RBDSP,9,28,") and got[0].split(",")[16] == "20D",
              "rb09: product 9 with its own groups", got)
    check(Device("rb02").period == 10, "10 s between two hellos")
    with Port("rb02", period=0.4) as p:
        got = p.lines(1.5)
        gaps = [b[0] - a[0] for a, b in zip(got, got[1:])]
        check(len(got) == 4 and all(0.3 < g < 0.5 for g in gaps) and {tuple(no_uptime(t)) for _, t in got} == {tuple(no_uptime(HELLO["rb02"]))},
              "a shorter period, always the same hello", (gaps, got))

    for model, lines in LINES.items():
        with Port(model, hello=False) as p:
            wrong = []
            for command, obeyed in lines:
                line = nmea("RBCMD," + command)
                os.write(p.fd, (line + "\r\n").encode())
                end = time.monotonic() + 2
                while (not p.dev.received or p.dev.received[-1][0] != line) and time.monotonic() < end:
                    time.sleep(0.005)
                if p.dev.received[-1:] != [(line, "obeyed" if obeyed else "dropped")]:
                    wrong.append((command, p.dev.received[-1:]))
            confirmed = [t for _, t in p.lines(0.3) if t.startswith("$RBDIA,0,SYS,")]
            want = [nmea("RBDIA,0,SYS," + nmea("RBCMD," + c).replace(",", ";").replace("$", " ").replace("*", " ")[:62])
                    for c, obeyed in lines if obeyed]
            check(not wrong and confirmed == want, "%s: %d lines, the good ones confirmed, silence for the others" % (model, len(lines)),
                  (wrong, confirmed, want))

    with Port("rb02", hello=False) as p:
        got = p.ask("$RBCMD,LIGHT,60*02", 1, 1)
        check(got == ["$RBDIA,0,SYS, RBCMD;LIGHT;60 02*19"], "the confirmation of interfaces.md", got)
        for bad, why in (("$RBCMD,LIGHT,60*03", "wrong checksum"), ("$RBCMD,LIGHT,60", "no checksum"), ("$RBCMD,LIGHT,101*34", "out of range"),
                         (nmea("RBCMD,DANCE"), "unknown name"), (nmea("RBCMD,LIGHT," + "0" * 70 + "60"), "longer than 82 characters"),
                         ("$RBDSP,1,,v2.4.3,,,,,5400,,,,,,,1,0,,*25", "the hello of RB-01"), ("LIGHT,60", "not a sentence")):
            got = p.ask(bad, 0.2)
            check(got == [] and p.dev.received[-1] == (bad, "dropped"), "silence: " + why, (got, p.dev.received[-1]))
        got = p.ask("log text $RBCMD,LIGHT,60*02", 1, 1)
        check(got == ["$RBDIA,0,SYS, RBCMD;LIGHT;60 02*19"], "a command behind other text is taken", got)
        os.write(p.fd, b"$RBCMD,LIG")
        time.sleep(0.1)
        got = p.ask("HT,60*02", 1, 1)
        check(got == ["$RBDIA,0,SYS, RBCMD;LIGHT;60 02*19"], "a command in two pieces is taken", got)

    with Port("rb02", hello=False, confirm=False) as p:
        got = p.ask("$RBCMD,LIGHT,60*02", 0.4)
        check(got == [] and p.dev.received == [("$RBCMD,LIGHT,60*02", "obeyed")], "--no-confirm: obeyed, no answer", got)
    with Port("rb02", hello=False, delay=0.6) as p:
        start = time.monotonic()
        os.write(p.fd, b"$RBCMD,LIGHT,60*02\r\n" + nmea("RBCMD,CAGE").encode() + b"\r\n")
        got = p.lines(2, 2)
        check(len(got) == 2 and 0.55 < got[0][0] - start < 0.9 and "LIGHT" in got[0][1] and "CAGE" in got[1][1],
              "--delay: the answers come late, in order", (start, got))
    with Port("rb11", hello=False, refuse=("MAG", "no compass chip")) as p:
        got = [t for t in p.ask("$RBCMD,MAGCAL,GROUND*5A", 0.5) if "RBATT" not in t]
        check(got == ["$RBDIA,0,SYS, RBCMD;MAGCAL;GROUND 5A" + nmea("RBDIA,0,SYS, RBCMD;MAGCAL;GROUND 5A")[-3:], "$RBDIA,1,MAG,no compass chip*69"]
              and p.dev.received[-1][1] == "refused", "--refuse: confirmed, then why not", (got, p.dev.received))
        got = [t for t in p.ask("$RBCMD,LIGHT,60*02", 0.3) if "RBATT" not in t]
        check(got == [], "--refuse: silence for what it does not know", got)
    with Port("rb02", noise=True, period=0.1) as p:
        got = [t for _, t in p.lines(1.05)]
        behind = [t[t.rindex("$"):] for t in got if not t.startswith("$")]
        bad = [t for t in got if t.startswith("$")]
        check(len(behind) >= 8 and all(good(t) for t in behind) and len(bad) >= 2 and not any(good(t) for t in bad),
              "--noise: text in front of good lines, and some wrong checksums", got)
    with Port("rb02", hello=False) as p:
        check(p.lines(0.5) == [], "--silent: no hello")

    with Port("rb09", hello=False) as p:
        got = p.ask("$RBCMD,LIGHT,60*02", 0.3) + p.ask("$RBDSP,1,,v2.4.3,,,,,5400,,,,,,,1,0,,*25", 0.3)
        check(got == ["$RBCMD,LIGHT,60*02", "$RBDIA,0,SYS, RBCMD;LIGHT;60 02*19", "$RBDSP,1,,v2.4.3,,,,,5400,,,,,,,1,0,,*25"],
              "rb09 prints back each line", got)
    with Port("rb11", hello=False) as p:
        got = p.lines(2.5)
        check(len(got) == 3 and all(good(t) and t.startswith("$RBATT,") for _, t in got), "rb11: one $RBATT a second", got)
        got = [t for t in p.ask(nmea("RBCMD,CALIBRATION"), 0.4) if "RBATT" not in t]
        back = [nmea("RBCMD," + t[len("$RBDIA,0,"):-3]) for t in got[1:]]
        for line in back:
            p.ask(line, 0.1)
        check(len(got) == 3 and all(good(t) for t in got) and [r for r in p.dev.received if r[0] in back] == [(b, "obeyed") for b in back],
              "rb11: the calibration it sends can be written back", (got, p.dev.received))

    # Nobody reads: more answers than the port can hold, every command still taken, and it ends when told.
    dev = Device("rb09", hello=False)
    dev.start()
    fd = os.open(dev.device, os.O_WRONLY | os.O_NOCTTY)
    for _ in range(3000):
        os.write(fd, b"$RBCMD,LIGHT,60*02\r\n")
    end = time.monotonic() + 5
    while len(dev.received) < 3000 and time.monotonic() < end:
        time.sleep(0.01)
    start, alive = time.monotonic(), dev.is_alive()
    os.close(fd)
    dev.stop()
    check(alive and dev.lost > 0 and dev.received == [("$RBCMD,LIGHT,60*02", "obeyed")] * 3000 and time.monotonic() - start < 1
          and not dev.is_alive(), "nobody reads: it does not block, and it ends when told", (alive, dev.lost, len(dev.received)))

    # The program
    run = subprocess.Popen([sys.executable, os.path.join(HERE, "rbdevice.py"), "--model", "rb04", "--silent"],
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    path = run.stdout.readline().strip()
    fd = os.open(path, os.O_RDWR | os.O_NOCTTY)
    os.write(fd, b"$RBCMD,LIGHT,60*02\r\n$RBCMD,LIGHT,101*34\r\n")
    got = [run.stdout.readline().strip(), run.stdout.readline().strip()]
    run.send_signal(signal.SIGTERM)
    try:
        errors, code = run.communicate(timeout=5)[1], run.returncode
    except subprocess.TimeoutExpired:
        run.kill()
        errors, code = "did not end", None
    os.close(fd)
    check(path.startswith("/dev/pts/") and got == ["obeyed   $RBCMD,LIGHT,60*02", "dropped  $RBCMD,LIGHT,101*34"] and code == 0 and errors == "",
          "the program prints its port and each line, and ends when told", (path, got, code, errors))
    bad = subprocess.run([sys.executable, os.path.join(HERE, "rbdevice.py"), "--refuse", "MAG"], capture_output=True, text=True)
    check(bad.returncode == 2 and "no compass chip" in bad.stderr, "--refuse without a reason is an error", bad.stderr)

    print("\n%s" % ("%d FAILED" % len(failed) if failed else "all passed"))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
