#!/usr/bin/env python3
"""Extract time-aligned per-source series from RB-01 datalogs for the sensor quorum replay.

Plan: docs/tech-debt/sensor-quorum.md §5.3. One output row per logged mySituation row (~1 Hz).
Only what the recording holds is written; a source that was not logged stays empty. No source
is reconstructed.

Sources, per row:
  INT  internal IMU attitude/mag heading: AHRSStatus bit 1 set (IMU in use) and AHRSSource
       empty or INTERNAL. Without bit 1 the daemon wrote a GPS pseudo-attitude (11-28) or the
       value of another source: not internal.
  SER  RB-02 $RBATT: AHRSSource == RB-SERIAL (only while it was the published source).
  NET  EFIS on CAN via mag-can-bridge (bridgefloat): roll_deg, pitch_deg, heading_deg,
       press_alt_m, ias_mps. Always logged, independent of the published source.
  GPS  GPS track, MSL altitude, ground speed; bank and flight path angle derived from them.
Baro: BMP (BaroSourceType 1) -> INT, ADS-B estimate (4) -> EST, RB-02 $RBAIR (6) -> SER.
Airspeed: IndicatedAirSpeed is the EFIS ias_mps relayed by /bridge/float (no pitot on the test aircraft),
so only NET has an airspeed.

Usage: extract.py OUTDIR  (writes OUTDIR/<flight>.csv for every flight in FLIGHTS)
Data: test-data/ (git-ignored), opened read-only (immutable=1).
"""
import csv
import math
import os
import sqlite3
import sys
from datetime import datetime, timezone

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', '..', 'test-data')

# flight label -> datalog files holding its airborne legs
FLIGHTS = {
    '20261025a': ['flightlog-20261025101548.0171.sqlite'],
    '20261025b': ['flightlog-20261025133703.0927.sqlite'],
    '20261128a': ['20261128/flightlog-20261128115049.0608.sqlite'],
    '20261128b': ['20261128/flightlog-20261128142220.0165.sqlite'],
    '20261206a': ['20261206/flightlog-20261206101302.0338.sqlite',
                  '20261206/flightlog-20261206102855.0140.sqlite',
                  '20261206/flightlog-20261206105435.0769.sqlite'],
    '20261206b': ['20261206/flightlog-20261206142449.0703.sqlite'],
    '20261212a': ['20261212/flightlog-20261212104837.0205.sqlite'],
    '20261212b': ['20261212/flightlog-20261212140030.0192.sqlite'],
    '20261212c': ['20261212/flightlog-20261212144812.0199.sqlite'],
}

INVALID = 3276.7
FT = 3.28084
KT = 1.94384

COLUMNS = ['t', 'utc', 'file', 'gs_kt', 'gps_fix', 'gps_trk', 'gps_alt_ft', 'gps_vs_fpm',
           'gps_turn_dps', 'gps_bank', 'gps_fpa',
           'pub_src', 'att_age_s',
           'int_roll', 'int_pitch', 'int_mag',
           'ser_roll', 'ser_pitch', 'ser_yaw',
           'net_roll', 'net_pitch', 'net_hdg', 'net_palt_ft', 'net_ias_kt', 'net_tas_kt',
           'net_roll_rate', 'net_pitch_rate', 'net_turn_rate', 'net_flags', 'net_magtx_valid',
           'net_age_s',
           'baro_type', 'int_palt_ft', 'ser_palt_ft', 'est_palt_ft']

BF_KEYS = ['roll_deg', 'pitch_deg', 'heading_deg', 'press_alt_m', 'ias_mps', 'tas_mps',
           'roll_rate_dps', 'pitch_rate_dps', 'turn_rate_dps', 'ahrs_flags', 'mag_tx_valid']


def parse_utc(s):
    """'2026-12-12 14:08:57.88 +0000 UTC' -> epoch seconds; None for the zero time."""
    if not s or s.startswith('0001-'):
        return None
    d, tm = s.split(' ')[0:2]
    if '.' in tm:
        tm, frac = tm.split('.')
        frac = float('0.' + frac)
    else:
        frac = 0.0
    dt = datetime.strptime(d + ' ' + tm, '%Y-%m-%d %H:%M:%S').replace(tzinfo=timezone.utc)
    return dt.timestamp() + frac


def parse_clock(s):
    """Stratux clock '0001-01-01 00:09:00.11 +0000 UTC' -> seconds since start."""
    if not s or not s.startswith('0001-01-'):
        return None
    day = int(s[8:10]) - 1
    h, m, sec = s.split(' ')[1].split(':')
    return day * 86400 + int(h) * 3600 + int(m) * 60 + float(sec)


def wrap180(a):
    return (a + 180.0) % 360.0 - 180.0


def num(v):
    return None if v is None or v == INVALID else float(v)


def open_ro(path):
    uri = 'file:%s?immutable=1' % path
    return sqlite3.connect(uri, uri=True)


def bridge_series(c, ts):
    """name -> sorted list of (t, value) from bridgefloat."""
    out = {k: [] for k in BF_KEYS}
    q = "select timestamp_id, SensorName, SensorValue from bridgefloat where SensorName in (%s) order by id" % \
        ','.join('?' * len(BF_KEYS))
    for tid, name, val in c.execute(q, BF_KEYS):
        t = ts.get(tid)
        if t is not None:
            out[name].append((t, val))
    for k in out:
        out[k].sort()
    return out


class Cursor:
    """Latest value at or before t, walking forward."""

    def __init__(self, series):
        self.s, self.i = series, -1

    def at(self, t, max_age):
        s = self.s
        while self.i + 1 < len(s) and s[self.i + 1][0] <= t:
            self.i += 1
        if self.i < 0 or t - s[self.i][0] > max_age:
            return None, None
        return s[self.i][1], t - s[self.i][0]


def extract_file(path):
    c = open_ro(path)
    ts, clk = {}, {}
    for tid, sc, pt in c.execute("select id, StratuxClock_value, PreferredTime_value from timestamp"):
        ts[tid] = parse_utc(pt)
        clk[tid] = parse_clock(sc)
    cols = {r[1] for r in c.execute("pragma table_info(mySituation)")}
    has_src = 'AHRSSource' in cols
    has_baro_type = 'BaroSourceType' in cols
    bf = bridge_series(c, ts)
    cur = {k: Cursor(v) for k, v in bf.items()}
    q = ("select timestamp_id, GPSGroundSpeed, GPSFixQuality, GPSTrueCourse, GPSAltitudeMSL, GPSVerticalSpeed, "
         "AHRSPitch, AHRSRoll, AHRSGyroHeading, AHRSMagHeading, AHRSStatus, AHRSLastAttitudeTime, "
         "BaroPressureAltitude, %s, %s from mySituation order by id") % (
        'BaroSourceType' if has_baro_type else '1', 'AHRSSource' if has_src else "''")
    rows = []
    prev = None
    for (tid, gs, fix, trk, alt, vs, pitch, roll, gyro, mag, status, atime, palt, btype, src) in c.execute(q):
        t = ts.get(tid)
        if t is None:
            continue
        r = dict.fromkeys(COLUMNS)
        r['t'] = '%.2f' % t
        r['utc'] = datetime.fromtimestamp(t, timezone.utc).strftime('%H:%M:%S')
        r['file'] = os.path.basename(path)
        r['gs_kt'], r['gps_fix'] = gs, fix
        r['gps_trk'], r['gps_alt_ft'], r['gps_vs_fpm'] = trk, alt, (vs * 60.0 if vs is not None else None)
        r['baro_type'] = btype
        r['pub_src'] = src or ('INTERNAL' if (status or 0) & 2 else '')
        a = parse_clock(atime)
        if a is not None and clk.get(tid) is not None:
            r['att_age_s'] = round(clk[tid] - a, 2)
        imu = bool((status or 0) & 2) and src in ('', 'INTERNAL', None)
        if imu and num(roll) is not None and num(pitch) is not None:
            r['int_roll'], r['int_pitch'] = roll, pitch
            if num(mag) is not None:
                r['int_mag'] = mag % 360.0
        if src == 'RB-SERIAL' and num(roll) is not None and num(pitch) is not None:
            r['ser_roll'], r['ser_pitch'] = roll, pitch
            if num(gyro) is not None:
                r['ser_yaw'] = gyro % 360.0
        if num(palt) is not None and palt != 0:
            if btype == 1:
                r['int_palt_ft'] = palt
            elif btype == 6:
                r['ser_palt_ft'] = palt
            elif btype == 4:
                r['est_palt_ft'] = palt
        # NETWORK: attitude must be fresh (1.5 s; the bridge posts about 1 Hz)
        v = {k: cur[k].at(t, 1.5 if k not in ('ahrs_flags', 'mag_tx_valid') else 30.0) for k in BF_KEYS}
        if v['roll_deg'][0] is not None and v['pitch_deg'][0] is not None:
            r['net_roll'], r['net_pitch'] = v['roll_deg'][0], v['pitch_deg'][0]
            r['net_age_s'] = round(v['roll_deg'][1], 2)
        if v['heading_deg'][0] is not None:
            r['net_hdg'] = v['heading_deg'][0] % 360.0
        if v['press_alt_m'][0] is not None:
            r['net_palt_ft'] = v['press_alt_m'][0] * FT
        if v['ias_mps'][0] is not None:
            r['net_ias_kt'] = v['ias_mps'][0] * KT
        if v['tas_mps'][0] is not None:
            r['net_tas_kt'] = v['tas_mps'][0] * KT
        r['net_roll_rate'] = v['roll_rate_dps'][0]
        r['net_pitch_rate'] = v['pitch_rate_dps'][0]
        r['net_turn_rate'] = v['turn_rate_dps'][0]
        r['net_flags'] = v['ahrs_flags'][0]
        r['net_magtx_valid'] = v['mag_tx_valid'][0]
        # GPS-derived turn rate, bank and flight path angle
        if fix and gs and gs > 40 and prev and prev[1] and prev[1] > 40 and 0.3 < t - prev[0] < 3.0:
            w = wrap180(trk - prev[2]) / (t - prev[0])
            r['gps_turn_dps'] = round(w, 2)
            vel = (r['net_tas_kt'] or gs) / KT
            r['gps_bank'] = round(math.degrees(math.atan(vel * math.radians(w) / 9.80665)), 2)
            r['gps_fpa'] = round(math.degrees(math.atan2(vs * 0.3048, gs / KT)), 2) if vs is not None else None
        if fix:
            prev = (t, gs, trk)
        rows.append(r)
    return rows


def main():
    out = sys.argv[1] if len(sys.argv) > 1 else '.'
    os.makedirs(out, exist_ok=True)
    for flight, files in FLIGHTS.items():
        rows = []
        for f in files:
            rows += extract_file(os.path.join(ROOT, f))
        rows.sort(key=lambda r: float(r['t']))
        with open(os.path.join(out, flight + '.csv'), 'w', newline='') as fh:
            w = csv.DictWriter(fh, COLUMNS)
            w.writeheader()
            for r in rows:
                w.writerow({k: ('' if r[k] is None else r[k]) for k in COLUMNS})
        print(flight, len(rows), 'rows')


if __name__ == '__main__':
    main()
