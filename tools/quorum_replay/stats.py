#!/usr/bin/env python3
"""Pairwise source statistics for the sensor quorum, without the vote.

Plan: docs/tech-debt/sensor-quorum.md §5.3, T1, T2, T4. Reads the CSVs written by extract.py
and prints Markdown tables (pasted into README.md).

Usage: stats.py [-write-bias] DIR   (DIR holds <flight>.csv from extract.py)
  -write-bias  also write DIR/<flight>.bias.csv (alignment offsets for vote -unbias / -offsets, with <flight>.fixed.csv and .others.csv)
If DIR holds <flight>.vote.csv / .vote-unbiased.csv (tools/quorum_replay/vote), the vote is reported too.
"""
import csv
import glob
import math
import os
import statistics
import sys
from datetime import datetime, timezone

# §3.3 defaults (Quorum_* settings)
TH = {'horizon': 6.0, 'pitch': 5.0, 'heading': 6.0, 'baro': 200.0}
SET_S, CLEAR_S = 2.0, 5.0
GAP_S = 3.0  # a gap in a pair's samples longer than this restarts the debounce


def f(r, k):
    v = r.get(k, '')
    return float(v) if v not in ('', None) else None


def wrap180(a):
    return (a + 180.0) % 360.0 - 180.0


def down(roll, pitch):
    p, q = math.radians(pitch), math.radians(roll)
    return (-math.sin(p), math.sin(q) * math.cos(p), math.cos(q) * math.cos(p))


def down_angle(r1, p1, r2, p2):
    a, b = down(r1, p1), down(r2, p2)
    d = max(-1.0, min(1.0, sum(x * y for x, y in zip(a, b))))
    return math.degrees(math.acos(d))


# ---------------------------------------------------------------- regimes
def regime(r):
    gs = f(r, 'gs_kt') or 0.0
    if gs < 40:
        return 'ground'
    roll = f(r, 'net_roll')
    pitch = f(r, 'net_pitch')
    if roll is None:
        roll, pitch = f(r, 'int_roll'), f(r, 'int_pitch')
    if roll is None:
        roll, pitch = f(r, 'ser_roll'), f(r, 'ser_pitch')
    r['_ref_roll'], r['_ref_pitch'] = roll, pitch
    if roll is not None and (abs(roll) > 60 or abs(pitch) > 30):
        return 'aerobatic'
    tr = f(r, 'gps_turn_dps')
    if (roll is not None and abs(roll) > 15) or (tr is not None and abs(tr) > 3):
        return 'turn'
    return 'cruise'


def assign_regimes(rows):
    for r in rows:
        r['_reg'] = regime(r)
    # 10 s either side of an aerobatic row is aerobatic too (recoveries)
    aer = [float(r['t']) for r in rows if r['_reg'] == 'aerobatic']
    j = 0
    for r in rows:
        t = float(r['t'])
        while j < len(aer) and aer[j] < t - 10:
            j += 1
        if r['_reg'] in ('turn', 'cruise') and j < len(aer) and abs(aer[j] - t) <= 10:
            r['_reg'] = 'aerobatic'


# ---------------------------------------------------------------- pairs
def latency_allowance(r):
    """|rate| x |age difference|, the §3.3 latency term (NET vs the published source)."""
    rates = [abs(f(r, k) or 0.0) for k in ('net_roll_rate', 'net_pitch_rate')]
    na, aa = f(r, 'net_age_s'), f(r, 'att_age_s')
    if na is None:
        return 0.0
    dt = abs(na - (aa if aa is not None and 0 <= aa < 5 else 0.0))
    return max(rates) * dt


def pair_value(r, pair):
    """(signed diff, compared magnitude, threshold exceeded raw, exceeded with latency term)."""
    kind, a, b = pair
    if kind == 'horizon':
        ra, pa, rb, pb = f(r, a + '_roll'), f(r, a + '_pitch'), f(r, b + '_roll'), f(r, b + '_pitch')
        if None in (ra, pa, rb, pb):
            return None
        ang = down_angle(ra, pa, rb, pb)
        dp = pa - pb
        lat = latency_allowance(r)
        raw = ang > TH['horizon'] or abs(dp) > TH['pitch']
        withlat = ang > TH['horizon'] + lat or abs(dp) > TH['pitch'] + lat
        return dp, ang, raw, withlat, wrap180(ra - rb)
    if kind == 'heading':
        ha, hb = f(r, a), f(r, b)
        if ha is None or hb is None:
            return None
        d = wrap180(ha - hb)
        lat = abs(f(r, 'net_turn_rate') or 0.0) * abs(f(r, 'net_age_s') or 0.0)
        return d, abs(d), abs(d) > TH['heading'], abs(d) > TH['heading'] + lat, None
    if kind == 'baro':
        ha, hb = f(r, a), f(r, b)
        if ha is None or hb is None:
            return None
        d = ha - hb
        return d, abs(d), abs(d) > TH['baro'], abs(d) > TH['baro'], None
    raise ValueError(kind)


PAIRS = [
    ('horizon', 'int', 'net'),
    ('horizon', 'ser', 'net'),
    ('heading', 'int_mag', 'net_hdg'),
    ('baro', 'int_palt_ft', 'net_palt_ft'),
    ('baro', 'ser_palt_ft', 'net_palt_ft'),
    ('baro', 'est_palt_ft', 'net_palt_ft'),
]


def pname(p):
    n = {'int': 'INT', 'ser': 'SER', 'net': 'NET', 'int_mag': 'INT mag', 'net_hdg': 'NET hdg',
         'int_palt_ft': 'INT BMP', 'ser_palt_ft': 'SER baro', 'net_palt_ft': 'NET', 'est_palt_ft': 'ADS-B est'}
    return '%s %s-%s' % (p[0], n[p[1]], n[p[2]])


def debounce(samples, key):
    """samples: [(t, exceeded)] -> list of (set time, clear time) miscompare events, SET_S/CLEAR_S.
    The set time is when the miscompare would be annunciated: SET_S after the first exceeding row."""
    events, state, since, start, last_t = [], False, None, None, None
    for t, ex in samples:
        if last_t is not None and t - last_t > GAP_S:
            if state:
                events.append((start, last_t))
            state, since = False, None
        last_t = t
        if not state:
            if ex:
                since = since if since is not None else t
                if t - since >= SET_S:
                    state, start, since = True, t, None
            else:
                since = None
        else:
            if not ex:
                since = since if since is not None else t
                if t - since >= CLEAR_S:
                    events.append((start, t))
                    state, since = False, None
            else:
                since = None
    if state:
        events.append((start, last_t))
    return events


def pct(xs, q):
    if not xs:
        return None
    xs = sorted(xs)
    return xs[min(len(xs) - 1, int(q * len(xs)))]


def fmt(v, d=1):
    return '—' if v is None else ('%.*f' % (d, v))


def utc(t):
    return datetime.fromtimestamp(t, timezone.utc).strftime('%H:%M:%S')


# ---------------------------------------------------------------- reports
def load(d):
    flights = {}
    for path in sorted(glob.glob(os.path.join(d, '*.csv'))):
        if os.path.basename(path).count('.') > 1:
            continue
        rows = list(csv.DictReader(open(path)))
        assign_regimes(rows)
        flights[os.path.basename(path)[:-4]] = rows
    return flights


def report_sources(flights):
    print('### Sources logged (airborne rows, GS > 40 kt)\n')
    keys = [('int_roll', 'INT att'), ('int_mag', 'INT mag'), ('ser_roll', 'SER att'), ('net_roll', 'NET att'),
            ('net_hdg', 'NET hdg'), ('int_palt_ft', 'INT BMP'), ('ser_palt_ft', 'SER baro'),
            ('est_palt_ft', 'ADS-B est'), ('net_palt_ft', 'NET baro'), ('net_ias_kt', 'NET IAS'),
            ('gps_bank', 'GPS bank')]
    print('| Flight | Airborne | UTC | ' + ' | '.join(k[1] for k in keys) + ' |')
    print('|---|---|---|' + '---|' * len(keys))
    for fl, rows in flights.items():
        air = [r for r in rows if r['_reg'] != 'ground']
        if not air:
            continue
        span = '%s-%s' % (air[0]['utc'], air[-1]['utc'])
        print('| %s | %d | %s | ' % (fl, len(air), span) +
              ' | '.join(str(sum(1 for r in air if r[k] != '')) for k in (x[0] for x in keys)) + ' |')
    print()


# Known-degraded periods outside the fault list: excluded from the nuisance statistics only.
DEGRADED = [
    ('20261206a', '10:22:00', '10:37:00'),   # I2C1 failing: IMU read errors, corrupted mag
    ('20261128a', '12:02:00', '12:13:40'),   # SDA stuck warnings, mag spikes
    ('20261128b', '14:35:00', '14:38:20'),   # BMP reset to bus hang
]
MARGIN_S = 60


def mark_faults(flights):
    """r['_fault'][kind] = True inside a known fault or degraded window of that kind (+-MARGIN_S)."""
    for fl, rows in flights.items():
        if not rows:
            continue
        day = float(rows[0]['t'])
        wins = [(secs(day, s) - MARGIN_S, secs(day, e) + MARGIN_S, kind)
                for f_, _, s, e, kind, *_ in FAULTS if f_ == fl]
        wins += [(secs(day, s) - MARGIN_S, secs(day, e) + MARGIN_S, k)
                 for f_, s, e in DEGRADED if f_ == fl for k in ('horizon', 'heading', 'baro')]
        for r in rows:
            t = float(r['t'])
            r['_fault'] = {k for a, b, k in wins if a <= t <= b}


def cruise_bias(rows, pair):
    """Median signed difference (pitch for the horizon) in clean cruise: the alignment offset."""
    xs = [v[0] for r in rows if r['_reg'] == 'cruise' and pair[0] not in r['_fault']
          for v in [pair_value(r, pair)] if v is not None]
    xr = [v[4] for r in rows if r['_reg'] == 'cruise' and pair[0] not in r['_fault']
          for v in [pair_value(r, pair)] if v is not None and v[4] is not None]
    return (statistics.median(xs) if xs else 0.0), (statistics.median(xr) if xr else 0.0), len(xs)


def exceeded_unbiased(r, pair, bias):
    v = pair_value(r, pair)
    if v is None:
        return None
    if pair[0] == 'horizon':
        ra, pa = f(r, pair[1] + '_roll'), f(r, pair[1] + '_pitch') - bias
        rb, pb = f(r, pair[2] + '_roll'), f(r, pair[2] + '_pitch')
        ang = down_angle(ra, pa, rb, pb)
        lat = latency_allowance(r)
        return ang > TH['horizon'] + lat or abs(pa - pb) > TH['pitch'] + lat
    if pair[0] == 'heading':
        lat = abs(f(r, 'net_turn_rate') or 0.0) * abs(f(r, 'net_age_s') or 0.0)
        return abs(wrap180(v[0] - bias)) > TH['heading'] + lat
    return abs(v[0] - bias) > TH['baro']


def report_bias(flights):
    print('### Alignment offsets (clean cruise medians, per flight)\n')
    print('| Pair | Flight | Rows | Pitch / value | Roll |')
    print('|---|---|---|---|---|')
    for pair in PAIRS:
        for fl, rows in flights.items():
            b, br, n = cruise_bias(rows, pair)
            if n:
                print('| %s | %s | %d | %s | %s |' % (pname(pair), fl, n, fmt(b), fmt(br) if pair[0] == 'horizon' else '—'))
    print()


def report_pairs(flights):
    print('### Pairwise differences per regime (all flights, known fault and degraded windows excluded)\n')
    print('Horizon: "angle" is the down-vector angle (threshold 6°), pitch threshold 5°. "bias" is the median '
          'signed difference (pitch for the horizon). Events: debounced miscompares (set 2 s, clear 5 s), raw and '
          'with the latency term; "unbiased" removes each flight\'s clean-cruise median first and keeps the latency term. '
          'Events/h uses the unbiased count.\n')
    print('| Pair | Regime | Rows | Bias | p50 abs | p95 abs | Max abs | % over | Events | Events +lat | Events unbiased | Events/h |')
    print('|---|---|---|---|---|---|---|---|---|---|---|---|')
    for pair in PAIRS:
        for reg in ('ground', 'cruise', 'turn', 'aerobatic'):
            n = 0
            signed, mags, over = [], [], 0
            ev = evl = evu = 0
            hours = 0.0
            for fl, rows in flights.items():
                vals = [(r, pair_value(r, pair)) for r in rows]
                vals = [(r, v) for r, v in vals if v is not None]
                if not vals:
                    continue
                bias = cruise_bias(rows, pair)[0]
                sel = [(r, v) for r, v in vals if r['_reg'] == reg and pair[0] not in r['_fault']]
                if not sel:
                    continue
                n += len(sel)
                hours += len(sel) / 3600.0  # ~1 Hz rows
                for r, v in sel:
                    signed.append(v[0])
                    mags.append(v[1])
                    over += v[2]
                ts = [(float(r['t']), v[2]) for r, v in sel]
                ev += len(debounce(ts, 0))
                evl += len(debounce([(float(r['t']), v[3]) for r, v in sel], 0))
                evu += len(debounce([(float(r['t']), exceeded_unbiased(r, pair, bias)) for r, v in sel], 0))
            if n == 0:
                continue
            print('| %s | %s | %d | %s | %s | %s | %s | %.1f | %d | %d | %d | %s |' % (
                pname(pair), reg, n, fmt(statistics.median(signed)), fmt(pct(mags, .5)), fmt(pct(mags, .95)),
                fmt(max(mags)), 100.0 * over / n, ev, evl, evu, fmt(evu / hours if hours > 0.05 else None)))
    print()


# Known faults: (flight, label, start, end, kind, bad, good, gps reference column)
FAULTS = [
    ('20261212b', '12-12 L2 NET heading wrong (no RB mag)', '14:04:04', '14:11:23', 'heading', 'net_hdg', None, 'gps_trk'),
    ('20261212c', '12-12 L3 NET heading wrong (no RB mag)', '14:51:31', '15:04:42', 'heading', 'net_hdg', None, 'gps_trk'),
    ('20261212b', '12-12 L2 RB-02 aerobatics divergence', '14:04:50', '14:06:00', 'horizon', 'ser', 'net', None),
    ('20261212c', '12-12 L3 RB-02 wingover 14:52:06', '14:51:53', '14:52:16', 'horizon', 'ser', 'net', None),
    ('20261212c', '12-12 L3 RB-02 wrong after return', '14:52:17', '14:52:50', 'horizon', 'ser', 'net', None),
    ('20261212a', '12-12 L1 BMP frozen', '10:56:00', '11:12:00', 'baro', 'int_palt_ft', 'net_palt_ft', 'gps_alt_ft'),
    ('20261206a', '12-06 F1 internal attitude wrong, valid', '10:23:30', '10:28:20', 'horizon', 'int', 'net', None),
    ('20261206a', '12-06 F1 BMP frozen 5184 ft', '10:36:00', '10:53:00', 'baro', 'int_palt_ft', 'net_palt_ft', 'gps_alt_ft'),
    ('20261206b', '12-06 F2 BMP frozen 2798 ft', '14:30:00', '15:26:00', 'baro', 'int_palt_ft', 'net_palt_ft', 'gps_alt_ft'),
    ('20261128b', '11-28 F2 BMP reset, roll -163°', '14:35:01', '14:35:30', 'horizon', 'int', 'net', None),
    ('20261128b', '11-28 F2 BMP reset, 9389 ft', '14:35:01', '14:35:30', 'baro', 'int_palt_ft', 'net_palt_ft', 'gps_alt_ft'),
    ('20261128a', '11-28 F1 mag spikes', '12:10:20', '12:13:35', 'heading', 'int_mag', 'net_hdg', 'gps_trk'),
]


def secs(day_t, hhmmss):
    d = datetime.fromtimestamp(day_t, timezone.utc).replace(hour=0, minute=0, second=0, microsecond=0)
    h, m, s = map(int, hhmmss.split(':'))
    return d.timestamp() + h * 3600 + m * 60 + s


def gps_ref(r, kind, src):
    """|source - GPS reference| for T1; None when the reference is not usable."""
    if kind == 'horizon':
        b, a = f(r, 'gps_bank'), f(r, 'gps_fpa')
        roll, pitch = f(r, src + '_roll'), f(r, src + '_pitch')
        if None in (b, a, roll, pitch):
            return None
        return down_angle(roll, pitch, b, a)
    if kind == 'heading':
        t, h = f(r, 'gps_trk'), f(r, src)
        if t is None or h is None or (f(r, 'gs_kt') or 0) < 40:
            return None
        return abs(wrap180(h - t))
    if kind == 'baro':
        g, h = f(r, 'gps_alt_ft'), f(r, src)
        if g is None or h is None or r.get('_gps_off') is None:
            return None
        return abs(h - (g - r['_gps_off']))


def set_gps_offsets(flights):
    """Baro T1: GPS MSL minus pressure altitude, fixed from the first 120 airborne rows where every
    baro source present agrees within 200 ft (as an AutoQNH set after takeoff, then held)."""
    for fl, rows in flights.items():
        offs = []
        for r in rows:
            if r['_reg'] == 'ground':
                continue
            hs = [f(r, k) for k in ('int_palt_ft', 'ser_palt_ft', 'est_palt_ft', 'net_palt_ft')]
            hs = [h for h in hs if h is not None]
            g = f(r, 'gps_alt_ft')
            if g is None or not hs or max(hs) - min(hs) > 200:
                continue
            offs.append(g - statistics.mean(hs))
            if len(offs) >= 120:
                break
        off = statistics.median(offs) if offs else None
        for r in rows:
            r['_gps_off'] = off


def report_faults(flights):
    print('### Known faults\n')
    print('Detection: first debounced miscompare of the bad source against the good one after the window start. '
          'T1: rows in the window where a GPS reference is closer to the good source than to the bad '
          '(horizon: bank from GPS turn rate + flight path angle; heading: GPS track; baro: GPS MSL altitude).\n')
    print('| Fault | Rows | Max diff | Rows over thr | Detected after | T1 right / wrong / unusable | Bad vs GPS p50 |')
    print('|---|---|---|---|---|---|---|')
    for fl, label, s, e, kind, bad, good, ref in FAULTS:
        rows = flights.get(fl, [])
        if not rows:
            continue
        t0 = secs(float(rows[0]['t']), s)
        t1 = secs(float(rows[0]['t']), e)
        win = [r for r in rows if t0 - 10 <= float(r['t']) <= t1]
        samples_pre = None
        diffs, samples = [], []
        right = wrong = unusable = 0
        badref = []
        for r in list(win):
            if good:
                v = pair_value(r, (kind, bad, good))
                if v is not None:
                    samples.append((float(r['t']), v[2]))
                    if float(r['t']) >= t0:
                        diffs.append(v[1])
            if float(r['t']) < t0:
                win.remove(r)
                continue
            gb = gps_ref(r, kind, bad)
            gg = gps_ref(r, kind, good) if good else None
            if gb is not None:
                badref.append(gb)
            if gb is None or (good and gg is None):
                unusable += 1
            elif good:
                if gg < gb:
                    right += 1
                else:
                    wrong += 1
            else:
                # single source: does GPS say it is wrong (beyond the threshold, 30° for track vs heading)?
                lim = 30.0 if kind == 'heading' else (TH['horizon'] if kind == 'horizon' else 1000.0)
                if gb > lim:
                    right += 1
                else:
                    wrong += 1
        ev = debounce(samples, 0) if samples else []
        det = ('%.0f s (%s)' % (ev[0][0] - t0, utc(ev[0][0])) if ev and ev[0][0] >= t0 else
               'before the window (%s)' % utc(ev[0][0]) if ev else ('no compare' if not samples else 'not detected'))
        print('| %s | %d | %s | %d | %s | %d / %d / %d | %s |' % (
            label, len(win), fmt(max(diffs)) if diffs else '—', sum(x for t, x in samples if t >= t0), det,
            right, wrong, unusable, fmt(pct(badref, .5))))
    print()


def report_drift(flights):
    """T4: slope of the bias-corrected difference over the 60 s before the debounced set."""
    print('### T4: how the faults grew (bias-corrected difference)\n')
    print('| Fault | Difference 60 s / 10 s before the set | Slope over those 60 s | Shape |')
    print('|---|---|---|---|')
    for fl, label, s_, e, kind, bad, good, ref in FAULTS:
        if not good:
            continue
        rows = flights.get(fl, [])
        day = float(rows[0]['t'])
        pair = (kind, bad, good)
        bias = cruise_bias(rows, pair)[0]
        t0, t1 = secs(day, s_) - 120, secs(day, e)
        pts = []
        for r in rows:
            t = float(r['t'])
            if t0 <= t <= t1:
                v = pair_value(r, pair)
                if v is not None:
                    d = abs(v[0] - bias) if kind != 'horizon' else v[1]
                    pts.append((t, d, exceeded_unbiased(r, pair, bias)))
        ev = [e_ for e_ in debounce([(t, x) for t, _, x in pts], 0) if e_[0] >= secs(day, s_) - 10]
        if not ev:
            print('| %s | — | — | not detected |' % label)
            continue
        tset = ev[0][0]
        fit = [(t, d) for t, d, _ in pts if tset - 60 <= t < tset]
        before = lambda dt: next((d for t, d in reversed(fit) if t <= tset - dt), None)
        if len(fit) < 10:
            print('| %s | — | — | gap or step |' % label)
            continue
        mt = statistics.mean(t for t, _ in fit)
        md = statistics.mean(d for _, d in fit)
        den = sum((t - mt) ** 2 for t, _ in fit)
        slope = sum((t - mt) * (d - md) for t, d in fit) / den if den else 0.0
        b60, b10 = before(55), before(10)
        shape = 'step' if (b10 is not None and b10 < 0.5 * (TH['baro'] if kind == 'baro' else TH['horizon'])) else 'growing'
        print('| %s | %s / %s | %s per s | %s |' % (label, fmt(b60), fmt(b10), fmt(slope, 3), shape))
    print()


VOTE_SLOTS = {'horizon': {'int': 'INT', 'ser': 'SER'}, 'heading': {'int_mag': 'INT'},
              'baro': {'int_palt_ft': 'INT', 'ser_palt_ft': 'SER', 'est_palt_ft': 'EST'}}
VOTE_FUNC = {'horizon': 'Horizon', 'heading': 'Heading', 'baro': 'Baro'}


def write_bias(d, flights):
    """The offsets to take off each source, against NET (clean-cruise medians), in three sets:
    .bias.csv   the flight's own: the best possible, but the unit cannot know it in advance;
    .fixed.csv  one set for every flight: what Quorum_Offsets can hold;
    .others.csv the same from the other days only: what a set measured before would have done.
    A day's flights share the installation, so .others.csv leaves the whole day out."""
    own, sets = {}, {}
    for fl, rows in flights.items():
        for pair in PAIRS:
            b, br, n = cruise_bias(rows, pair)
            if n >= 60:
                own[fl, pair] = (b, br, n)

    def middle(pair, use):
        # Each flight counts once, however long it was.
        xs = [own[fl, pair] for fl in flights if use(fl) and (fl, pair) in own]
        return (statistics.median(x[0] for x in xs), statistics.median(x[1] for x in xs)) if xs else None
    for fl in flights:
        sets['bias', fl] = {p: own[fl, p][:2] for p in PAIRS if (fl, p) in own}
        sets['fixed', fl] = {p: middle(p, lambda x: True) for p in PAIRS}
        sets['others', fl] = {p: middle(p, lambda x: x[:8] != fl[:8]) for p in PAIRS}
    for (name, fl), offs in sets.items():
        with open(os.path.join(d, '%s.%s.csv' % (fl, name)), 'w', newline='') as fh:
            w = csv.writer(fh)
            w.writerow(['function', 'slot', 'offset'])
            for pair, o in offs.items():
                if o is None:
                    continue
                func, slot = VOTE_FUNC[pair[0]], VOTE_SLOTS[pair[0]][pair[1]]
                w.writerow([func, slot, '%.3f' % o[0]])
                if func == 'Horizon':
                    w.writerow(['HorizonRoll', slot, '%.3f' % o[1]])
    print('## Best offsets against the EFIS (clean cruise medians)\n')
    print('| Pair | Flight | Rows | Pitch / value | Roll |\n|---|---|---|---|---|')
    for pair in PAIRS:
        for fl in flights:
            if (fl, pair) in own:
                b, br, n = own[fl, pair]
                print('| %s | %s | %d | %+.1f | %s |' % (' '.join(pair[:2]), fl, n, b, '%+.1f' % br if pair[0] == 'horizon' else ''))
        m = middle(pair, lambda x: True)
        if m:
            print('| %s | **all flights** | | **%+.1f** | %s |' % (' '.join(pair[:2]), m[0], '**%+.1f**' % m[1] if pair[0] == 'horizon' else ''))
    print()


def report_vote(d, flights):
    for suffix, title in (('vote', 'as logged'), ('vote-unbiased', 'alignment offsets removed')):
        paths = {fl: os.path.join(d, '%s.%s.csv' % (fl, suffix)) for fl in flights}
        if not all(os.path.exists(p) for p in paths.values()):
            continue
        print('### Vote (quorum package), %s\n' % title)
        print('Airborne rows outside the known fault and degraded windows. An episode is an entry into '
              'MISCOMPARE or ISOLATED.\n')
        print('| Function | Airborne h compared | Rows OK | Rows MISCOMPARE | Rows ISOLATED | Episodes | Episodes/h |')
        print('|---|---|---|---|---|---|---|')
        per = {}
        for fl, rows in flights.items():
            byt = {r['t']: r for r in rows}
            prev = {}
            for v in csv.DictReader(open(paths[fl])):
                r = byt.get(v['t'])
                fn = v['function']
                kind = fn.lower()
                if r is None or r['_reg'] == 'ground' or kind in r['_fault'] or v['state'] == 'NO COMP':
                    prev[fn] = None
                    continue
                st = per.setdefault(fn, {'n': 0, 'OK': 0, 'MISCOMPARE': 0, 'ISOLATED': 0, 'ep': 0})
                st['n'] += 1
                st[v['state']] = st.get(v['state'], 0) + 1
                bad = v['state'] in ('MISCOMPARE', 'ISOLATED')
                if bad and prev.get(fn) not in ('MISCOMPARE', 'ISOLATED'):
                    st['ep'] += 1
                prev[fn] = v['state']
        for fn, st in per.items():
            h = st['n'] / 3600.0
            print('| %s | %.2f | %d | %d | %d | %d | %s |' % (fn, h, st['OK'], st['MISCOMPARE'], st['ISOLATED'],
                                                         st['ep'], fmt(st['ep'] / h if h > 0.05 else None)))
        print()
        print('| Fault | First MISCOMPARE/ISOLATED in the window | Rows bad / compared |')
        print('|---|---|---|')
        for fl, label, s_, e, kind, bad, good, ref in FAULTS:
            rows = flights[fl]
            day = float(rows[0]['t'])
            t0, t1 = secs(day, s_), secs(day, e)
            first, nb, nc, pre = None, 0, 0, None
            for v in csv.DictReader(open(paths[fl])):
                t = float(v['t'])
                if v['function'].lower() != kind:
                    continue
                if t < t0:
                    pre = v['state']
                    continue
                if t > t1:
                    break
                if v['state'] == 'NO COMP':
                    continue
                nc += 1
                if v['state'] in ('MISCOMPARE', 'ISOLATED'):
                    nb += 1
                    if first is None:
                        first = t
            if first is None:
                det = 'no compare' if nc == 0 else 'not detected'
            elif first == t0 or pre in ('MISCOMPARE', 'ISOLATED') and first - t0 < 2:
                det = 'already set at the start (%s)' % utc(first)
            else:
                det = '%.0f s (%s)' % (first - t0, utc(first))
            print('| %s | %s | %d / %d |' % (label, det, nb, nc))
        print()


def main():
    args = [a for a in sys.argv[1:] if not a.startswith('-')]
    d = args[0] if args else '.'
    flights = load(d)
    mark_faults(flights)
    set_gps_offsets(flights)
    report_sources(flights)
    report_bias(flights)
    report_pairs(flights)
    report_faults(flights)
    report_drift(flights)
    report_vote(d, flights)
    if '-write-bias' in sys.argv:
        write_bias(d, flights)


if __name__ == '__main__':
    main()
