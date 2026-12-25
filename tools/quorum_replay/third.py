#!/usr/bin/env python3
"""The vote with a third source: the two recorded ones plus a simulated one (SIM).

    S=<dir of extract.py, after stats.py -write-bias>; T=<new dir>
    python3 -I tools/quorum_replay/third.py -write $S $T      # <flight>-good.csv, <flight>-bad.csv
    GOWORK=off go run ./tools/quorum_replay/vote $T           # as logged
    GOWORK=off go run ./tools/quorum_replay/vote -unbias $T   # each flight's own offsets
    ... vote -offsets fixed $T; ... vote -offsets others $T   # one set; from the other days
    python3 -I tools/quorum_replay/third.py $T                # the report

SIM is the EFIS (NET) interpolated to the row's time plus its own error: noise, and a bias that
wanders slowly. So it follows the EFIS: when INT or SER disagrees with NET, SIM sides with NET.
"good": SIM is healthy all the time; the real sources and their real faults are under test.
"bad":  every 4 minutes SIM fails for 60 s (step, frozen, drift in turn); SIM is under test,
        and whether a real source is blamed for it.
Horizon and Baro only: no recording has a second independent heading or airspeed.
"""
import csv
import math
import os
import random
import shutil
import sys
from datetime import datetime, timezone

FAULT_EVERY, FAULT_LEN, FAULTS = 240, 60, ('step', 'frozen', 'drift')
STEP_ROLL, STEP_FT = 20.0, 600.0
DRIFT_DPS, DRIFT_FPS = 0.3, 15.0
MARGIN = 15  # s after a fault in which its isolation may still stand
# The known faults of the real sources (stats.py FAULTS and DEGRADED), UTC: not nuisances.
REAL = {
    'Horizon': {'20261212b': [('14:04:50', '14:06:00')], '20261212c': [('14:51:53', '14:52:50')],
                '20261206a': [('10:22:00', '10:37:00')], '20261128a': [('12:02:00', '12:13:40')],
                '20261128b': [('14:35:00', '14:38:20')]},
    'Baro': {'20261212a': [('10:56:00', '11:12:00')], '20261206a': [('10:22:00', '10:53:00')],
             '20261206b': [('14:30:00', '15:26:00')], '20261128a': [('12:02:00', '12:13:40')],
             '20261128b': [('14:35:00', '14:38:20')]},
}


def f(r, k):
    return float(r[k]) if r.get(k) not in (None, '') else None


def wrap180(a):
    return (a + 180.0) % 360.0 - 180.0


def interpolate(rows, key, angle):
    """NET's value at each row's own time, from its samples at t - net_age_s."""
    pts = []
    for r in rows:
        v = f(r, key)
        if v is not None:
            t = f(r, 't') - (f(r, 'net_age_s') or 0)
            if not pts or t > pts[-1][0] + 0.05:
                pts.append((t, v))
    out, j = [], 0
    for r in rows:
        t = f(r, 't')
        while j + 1 < len(pts) and pts[j + 1][0] <= t:
            j += 1
        v = None
        if f(r, key) is not None and pts and pts[j][0] <= t:
            v = pts[j][1]
            if j + 1 < len(pts) and pts[j + 1][0] - pts[j][0] < 3:
                d = pts[j + 1][1] - v
                v += (wrap180(d) if angle else d) * (t - pts[j][0]) / (pts[j + 1][0] - pts[j][0])
        out.append(v)
    return out


def write(src, dst):
    os.makedirs(dst, exist_ok=True)
    for name in sorted(os.listdir(src)):
        if name.count('.') != 1 or not name.endswith('.csv'):
            continue
        flight = name[:-4]
        rows = list(csv.DictReader(open(os.path.join(src, name))))
        rnd = random.Random(flight)
        roll, pitch, alt = (interpolate(rows, k, k != 'net_palt_ft') for k in ('net_roll', 'net_pitch', 'net_palt_ft'))
        t0 = f(rows[0], 't')
        for kind in ('good', 'bad'):
            b = [0.0, 0.0, 0.0]
            held, was = None, None
            for i, r in enumerate(rows):
                b = [0.995 * b[0] + rnd.gauss(0, 0.08), 0.995 * b[1] + rnd.gauss(0, 0.08), 0.995 * b[2] + rnd.gauss(0, 2.5)]
                s = [None if v is None else v + b[k] + rnd.gauss(0, (0.3, 0.3, 5)[k]) for k, v in enumerate((roll[i], pitch[i], alt[i]))]
                n, into = divmod(f(r, 't') - t0, FAULT_EVERY)
                fault = FAULTS[int(n) % 3] if kind == 'bad' and into >= FAULT_EVERY - FAULT_LEN else ''
                into -= FAULT_EVERY - FAULT_LEN
                if fault and fault != was:
                    held = list(s)
                was = fault
                if fault == 'step':
                    s = [s[0] and s[0] + STEP_ROLL, s[1], s[2] and s[2] + STEP_FT]
                elif fault == 'frozen':
                    s = [None if v is None else h for v, h in zip(s, held)]
                elif fault == 'drift':
                    s = [s[0] and s[0] + DRIFT_DPS * into, s[1], s[2] and s[2] + DRIFT_FPS * into]
                r['sim_roll'], r['sim_pitch'], r['sim_palt_ft'] = ('' if v is None else '%.3f' % v for v in s)
                r['sim_fault'] = fault
            out = os.path.join(dst, '%s-%s.csv' % (flight, kind))
            with open(out, 'w', newline='') as fh:
                w = csv.DictWriter(fh, list(rows[0]))
                w.writeheader()
                w.writerows(rows)
            for x in ('.bias.csv', '.fixed.csv', '.others.csv'):
                shutil.copy(os.path.join(src, flight + x), out[:-4] + x)


def regime(r):
    ro, pi, tr = f(r, 'net_roll'), f(r, 'net_pitch'), f(r, 'gps_turn_dps')
    if ro is None:
        return 'cruise'
    if abs(ro) > 60 or abs(pi) > 30:
        return 'aerobatic'
    return 'turn' if abs(ro) > 15 or (tr is not None and abs(tr) > 3) else 'cruise'


def in_real_fault(func, flight, t):
    day = datetime.fromtimestamp(t, timezone.utc).strftime('%Y-%m-%d ')
    for a, b in REAL[func].get(flight, []):
        a, b = (datetime.strptime(day + x + ' +0000', '%Y-%m-%d %H:%M:%S %z').timestamp() for x in (a, b))
        if a - 60 <= t <= b + 60:
            return True
    return False


def report(d):
    for suffix, title in (('vote', 'as logged'), ('vote-unbiased', "each flight's own offsets"),
                          ('vote-fixed', 'one set of offsets'), ('vote-others', 'offsets from the other days')):
        if not any(n.endswith('.%s.csv' % suffix) for n in os.listdir(d)):
            continue
        print('\n## %s\n' % title)
        for func in ('Horizon', 'Baro'):
            rows3, starts, regimes, dropped = 0, {}, {}, {}
            faults = {}
            for name in sorted(os.listdir(d)):
                if not name.endswith('.%s.csv' % suffix):
                    continue
                flight, kind = name.split('.')[0].rsplit('-', 1)
                series = {r['t']: r for r in csv.DictReader(open(os.path.join(d, '%s-%s.csv' % (flight, kind))))}
                before, episode = set(), {}
                for v in csv.DictReader(open(os.path.join(d, name))):
                    if v['function'] != func:
                        continue
                    t, r = float(v['t']), series.get('%.2f' % float(v['t']))
                    now = set(v['isolated'].split('+')) - {''}
                    fresh, before = now - before, now
                    if r is None or (f(r, 'gs_kt') or 0) < 40 or int(v['voting']) < 3:
                        continue
                    if kind == 'good':
                        if in_real_fault(func, flight, t):
                            continue
                        rows3 += 1
                        reg = regime(r)
                        regimes[reg] = regimes.get(reg, 0) + 1
                        for s in fresh:
                            starts[(s, reg)] = starts.get((s, reg), 0) + 1
                        for s in now:
                            col = s.lower() + ('_roll' if func == 'Horizon' else '_palt_ft')
                            if f(r, col) is None:
                                continue  # a source that died while isolated stays so: it is silent
                            dropped[s] = dropped.get(s, 0) + 1
                    elif r['sim_fault']:
                        key = (flight, int((t - float(next(iter(series.values()))['t'])) // FAULT_EVERY))
                        e = faults.setdefault(key, {'kind': r['sim_fault'], 't0': t, 'caught': None, 'blamed': set(), 'n': 0,
                                                    'real': in_real_fault(func, flight, t), 'had': set(now)})
                        e['n'] += 1
                        if 'SIM' in now and e['caught'] is None:
                            e['caught'] = t - e['t0']
                        e['blamed'] |= fresh - {'SIM'}
            print('%s, third source healthy: %.2f h airborne with three voting, known faults left out' % (func, rows3 / 3600))
            for reg in ('cruise', 'turn', 'aerobatic'):
                h = regimes.get(reg, 0) / 3600
                if h:
                    print('  %-9s %.2f h: isolations %s' % (reg, h, ', '.join('%s %d (%.1f/h)' % (s, n, n / h)
                          for (s, g), n in sorted(starts.items()) if g == reg) or 'none'))
            print('  time isolated: %s' % (', '.join('%s %.1f %%' % (s, 100 * n / max(1, rows3)) for s, n in sorted(dropped.items())) or 'none'))
            print('%s, third source failing:' % func)
            for kind in FAULTS:
                es = [e for e in faults.values() if e['kind'] == kind and not e['real'] and e['n'] >= 40 and 'SIM' not in e['had']]
                got = sorted(e['caught'] for e in es if e['caught'] is not None)
                print('  %-6s %d of %d isolated%s; a real source isolated during it: %d' % (kind, len(got), len(es),
                      ', after %.0f s median, %.0f s at most' % (got[len(got) // 2], got[-1]) if got else '',
                      sum(1 for e in es if e['blamed'])))


if __name__ == '__main__':
    if len(sys.argv) == 4 and sys.argv[1] == '-write':
        write(sys.argv[2], sys.argv[3])
    elif len(sys.argv) == 2:
        report(sys.argv[1])
    else:
        sys.exit(__doc__)
