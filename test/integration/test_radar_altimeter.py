#!/usr/bin/env python3
"""End to end: recorded approaches through the real stratuxrun and the radar altimeter addon.

For each window of a recorded flight (test-data/<day>/flightlog-*.sqlite), a fresh
stratuxrun is started normally (not -trace, which skips the alert function) with its own
speaker on and a null ALSA device. The window's fixes are rebuilt as GGA/RMC/GST
(replay.nmea_sentences, bit-identical to the recorded fix) and written into the daemon's
NMEA input, TCP :30011, at the recorded pace. The addon from ../rb-radar-altimeter runs on
its gps_field source against that daemon. What the test reads:

  ws /alerts        every alert the daemon raised, with its Type and Tts
  GET /getAlerts    the list, which must hold no callout (RB-HLR-ALR-360)
  aplay             each execve of /usr/bin/aplay, under strace, with the .wav it plays

and it checks, per window: callouts only in a landing window, in descending order, each
height at most once, every one with Tts "" (the recorded voice), none in /getAlerts, and
the Pi playing each one's .wav.

GPS heights: at touchdown the recorded fixes put the aircraft 40 ft below to 35 ft above
the field (docs/tech-debt/radar-altimeter.md section 11), so the 10 and 20 ft calls are not
required here; that is what the radar is for.

Local only, like test_vor_radio.py: needs Go, ../rb-radar-altimeter, Python 3 with
python3-aiohttp and python3-websockets, and strace (optional: without it the aplay check
is skipped). TCP :30011 must be free. About 4 minutes per window.

    python3 test_radar_altimeter.py                    # every window below
    python3 test_radar_altimeter.py montemelino        # one window, by name
"""

import json
import os
import shutil
import socket
import sqlite3
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import replay  # noqa: E402  (nmea_sentences, SocketReader, build, free_port, go_time)

REPO = replay.REPO
ADDON = os.path.abspath(os.environ.get("RALT_ADDON", os.path.join(REPO, "..", "rb-radar-altimeter")))
NMEA_IN = 30011

# name: (log, first fix, last fix, landing expected) in GPSLastFixSinceMidnightUTC seconds.
# The landings were found by a scan of every log (GS > 45 kt then < 30 kt near a field).
WINDOWS = {
    "montemelino": ("20261212/flightlog-20261212144812.0199.sqlite", 54293 - 210, 54293 + 25, True),
    "delfina": ("20261212/flightlog-20261212104837.0205.sqlite", 40424 - 210, 40424 + 25, True),
    "foligno": ("20261212/flightlog-20261212140030.0192.sqlite", 51093 - 210, 51093 + 25, True),
    # Aerobatics over Foligno, 1500-3000 ft above the field and slow at the top of each figure
    "aerobatics": ("20261121/flightlog-20261121104724.0447.sqlite", 39490, 39760, False),
}

HEIGHTS = [500, 200, 100, 50, 40, 30, 20, 10]
REQUIRED = [200, 100, 50]   # what GPS heights must give on every landing

# GPS_Enabled off: the serial GPS reader would open a receiver plugged into the dev box
# (/dev/ublox7) and its live fix would win over the replay. The NMEA input on :30011 is
# read whatever GPS_Enabled says (network.go handleNmeaInConnection).
SETTINGS = dict(replay.SETTINGS, Audio_Enabled=True, Alerts_Tts=True, ES_Enabled=False, GPS_Enabled=False)


def fixes(log, first, last):
    path = os.path.join(replay.TEST_DATA, log)
    db = sqlite3.connect("file:%s?mode=ro&immutable=1" % path, uri=True)
    db.row_factory = sqlite3.Row
    out, seen = [], set()
    for row in db.execute("SELECT * FROM mySituation WHERE GPSFixQuality > 0 ORDER BY id"):
        t = row["GPSLastFixSinceMidnightUTC"]
        if not first <= t <= last or t in seen:
            continue
        seen.add(t)
        fix = {k: row[k] for k in replay.SITUATION_FIELDS}
        out.append((t, replay.nmea_sentences(fix, replay.go_time(row["GPSTime"]).strftime("%d%m%y"))))
    return out


def feed(sentences, stop):
    """Writes the window into :30011 at the recorded pace."""
    sock = socket.create_connection(("127.0.0.1", NMEA_IN), timeout=5)
    start_wall, start_fix = time.monotonic(), sentences[0][0]
    for t, lines in sentences:
        delay = (t - start_fix) - (time.monotonic() - start_wall)
        if delay > 0 and stop.wait(delay):
            break
        sock.sendall("".join(l + "\r\n" for l in lines).encode())
    sock.close()


def addon_config(work, port):
    """The addon's own example config with the URLs moved to this daemon and gps_field."""
    src = os.path.join(ADDON, "config", "rb-radar-altimeter.json")
    with open(src) as fp:
        cfg = json.load(fp)
    host = "127.0.0.1:%d" % port

    def move(node):
        for k, v in list(node.items()):
            if isinstance(v, dict):
                move(v)
            elif isinstance(v, str) and ("192.168.10.1" in v or "127.0.0.1" in v):
                node[k] = v.replace("192.168.10.1", host).replace("127.0.0.1/", host + "/") \
                           .replace("127.0.0.1:80/", host + "/")
    move(cfg)
    cfg.setdefault("sensor", {})["source"] = "gps_field"
    path = os.path.join(work, "rb-radar-altimeter.json")
    with open(path, "w") as fp:
        json.dump(cfg, fp, indent=1)
    return path


def addon_command(config, port):
    """How ../rb-radar-altimeter starts from its checkout (--bridge moves every RB-01 URL to
    this daemon): RALT_CMD overrides it, with {config} and {base}."""
    template = os.environ.get("RALT_CMD", "python3 -m rbradaraltimeter --config {config} --bridge {base}")
    return template.format(config=config, base="http://127.0.0.1:%d" % port).split()


def mapping_types():
    with open(os.path.join(REPO, "web", "settings", "alertsMapping.json")) as fp:
        rows = json.load(fp)["en-US"]
    return {i: r["Id"] for i, r in enumerate(rows)}


def run_window(name, binary, res):
    log, first, last, landing = WINDOWS[name]
    sentences = fixes(log, first, last)
    work = tempfile.mkdtemp(prefix="rb-ralt-")
    procs = []
    try:
        home = os.path.join(work, "home")
        os.makedirs(home)
        with open(os.path.join(home, ".stratux.conf"), "w") as fp:
            json.dump(SETTINGS, fp)
        alsa = os.path.join(work, "asound.conf")
        with open(alsa, "w") as fp:
            fp.write("pcm.!default { type null }\nctl.!default { type hw card 0 }\n")
        port = replay.free_port()
        env = dict(os.environ, HOME=home, LD_LIBRARY_PATH=REPO, ALSA_CONFIG_PATH=alsa)
        web = os.path.join(work, "web")  # a copy: the daemon writes into web/settings
        shutil.copytree(os.path.join(REPO, "web"), web, symlinks=True,
                        ignore=shutil.ignore_patterns("synthview", "glb", "databases"))
        os.symlink(os.path.join(REPO, "web", "settings", "databases"), os.path.join(web, "settings", "databases"))
        shutil.copy(binary, os.path.join(work, "stratuxrun"))
        cmd = [os.path.join(work, "stratuxrun"), "-port", str(port)]
        strace_log = os.path.join(work, "strace.log")
        if shutil.which("strace"):
            cmd = ["strace", "-f", "-qq", "-s", "300", "-e", "trace=execve", "-o", strace_log] + cmd
        dlog = open(os.path.join(work, "stratuxrun.log"), "wb")
        daemon = subprocess.Popen(cmd, cwd=work, env=env, stdout=dlog, stderr=subprocess.STDOUT,
                                  start_new_session=True)
        procs.append(daemon)
        deadline = time.monotonic() + 30
        while True:
            try:
                urllib.request.urlopen("http://127.0.0.1:%d/getStatus" % port, timeout=1).read()
                break
            except OSError:
                if daemon.poll() is not None or time.monotonic() > deadline:
                    raise RuntimeError("stratuxrun did not serve on :%d" % port)
                time.sleep(0.2)
        alerts = replay.SocketReader(port, "/alerts")
        alog = open(os.path.join(work, "addon.log"), "wb")
        addon = subprocess.Popen(addon_command(addon_config(work, port), port), cwd=os.path.join(ADDON, "python"),
                                 stdout=alog, stderr=subprocess.STDOUT, start_new_session=True)
        procs.append(addon)
        stop = threading.Event()
        feed(sentences, stop)
        time.sleep(3)
        listed = json.loads(urllib.request.urlopen("http://127.0.0.1:%d/getAlerts" % port, timeout=3).read())
        situation = json.loads(urllib.request.urlopen("http://127.0.0.1:%d/getSituation" % port, timeout=3).read())
    finally:
        for p in reversed(procs):
            if p.poll() is None:
                os.killpg(p.pid, 15)
                try:
                    p.wait(5)
                except subprocess.TimeoutExpired:
                    os.killpg(p.pid, 9)
    names = mapping_types()
    raised = [json.loads(payload) for _, payload in alerts.frames]
    calls = [(names.get(a["Type"], "?"), a.get("Tts")) for a in raised
             if names.get(a["Type"], "").startswith("EVENT_TYPE_RALT_")]
    heights = [int(n.rsplit("_", 1)[1]) for n, _ in calls if n.rsplit("_", 1)[1].isdigit()]
    print("  %s: %d fixes, callouts %s" % (name, len(sentences), heights or "none"))
    # The fix has gone stale by now (quality 0): its time says the daemon took the replay
    res(abs(situation.get("GPSLastFixSinceMidnightUTC", 0) - last) < 30,
        "%s: the daemon followed the replayed fixes" % name,
        (situation.get("GPSFixQuality"), situation.get("GPSLastFixSinceMidnightUTC")))
    if landing:
        res(all(h in heights for h in REQUIRED), "%s: %s called" % (name, REQUIRED), heights)
        res(heights == sorted(heights, reverse=True), "%s: in descending order" % name, heights)
        res(len(heights) == len(set(heights)), "%s: each height once" % name, heights)
    else:
        res(not calls, "%s: no callout outside a landing" % name, calls)
    res(all(tts == "" for _, tts in calls), "%s: every callout has Tts \"\" (recorded voice)" % name, calls)
    res(not [a for a in listed if names.get(a["Type"], "").startswith("EVENT_TYPE_RALT_") and
             names.get(a["Type"]) != "EVENT_TYPE_RALT_FAIL"],
        "%s: no callout in /getAlerts" % name, len(listed))
    if os.path.exists(strace_log):
        with open(strace_log) as fp:
            played = [l for l in fp if "aplay" in l and "EVENT_TYPE_RALT_" in l and "execve(" in l]
        res(len(played) >= len(calls), "%s: the Pi played every callout (%d aplay)" % (name, len(played)),
            (len(played), len(calls)))
    keep = os.environ.get("RALT_KEEP")
    if keep:
        shutil.copytree(work, os.path.join(keep, name), dirs_exist_ok=True)
    shutil.rmtree(work, ignore_errors=True)
    return heights


def main(argv):
    if not os.path.isdir(ADDON):
        print("SKIP: %s not found" % ADDON)
        return 0
    if replay.port_in_use(NMEA_IN):
        print("SKIP: TCP :%d is taken (another stratuxrun?)" % NMEA_IN)
        return 0
    names = argv or list(WINDOWS)
    failed, total = [], [0]

    def res(ok, what, detail=None):
        total[0] += 1
        print("    %s %s%s" % ("PASS" if ok else "FAIL", what, "" if ok else "  %r" % (detail,)))
        if not ok:
            failed.append(what)
    build_dir = tempfile.mkdtemp(prefix="rb-ralt-build-")
    try:
        binary = replay.build(build_dir)
        for name in names:
            run_window(name, binary, res)
    finally:
        shutil.rmtree(build_dir, ignore_errors=True)
    print("\n%d/%d checks passed" % (total[0] - len(failed), total[0]))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
