/**
 * This file is part of RB.
 *
 * Copyright (C) 2026 XIAPROJECTS SRL
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published
 * by the Free Software Foundation, version 3.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.


    projection.js: where the aircraft will be from now until the projection
    time, if it keeps its present ground speed and turn rate (RBP-017).

    The turn rate comes from the GPS track of the fixes of the last 5 s. Not
    from GPSTurnRate, which is 0 while an IMU is connected. The path is curved
    from 2.0 deg/s until the turn is below 1.0 deg/s, and ends after one full
    turn. There is none without a current fix or on the ground.

    What it does not know: wind in the turn, terrain, airspace, traffic,
    altitude. No alert, guidance or voice uses it. docs/projected-path.md.

    Pure: no Angular, no DOM, no OpenLayers, no clock of its own ("now" is a
    parameter, in ms). The map (plates/js/map.js) draws it, and the radar
    (plates/js/radar.js) the part of the traffic.
*/

const PROJECTION_WINDOW_S = 5;          // the fixes that give the turn rate
const PROJECTION_MIN_FIXES = 3;         // fewer: straight
const PROJECTION_CURVED_DEG_S = 2.0;    // curved from here,
const PROJECTION_STRAIGHT_DEG_S = 1.0;  // straight again below this
const PROJECTION_SLOW_KT = 30;          // no path below this,
const PROJECTION_FAST_KT = 35;          // and again from here
const PROJECTION_OLD_MS = 3000;         // the last fix is older: no path
const PROJECTION_STILL_KT = 3;          // the daemon keeps the last track up to here (main/gps.go)
const PROJECTION_STEP_DEG = 5;          // of turn, between two points
const PROJECTION_MAX_MINUTES = 20;

// Projection_Minutes of /getSettings: a daemon that does not know it means 1
function projectionMinutes(settings) {
    const m = settings ? settings.Projection_Minutes : undefined;
    return Number.isInteger(m) && m >= 0 && m <= PROJECTION_MAX_MINUTES ? m : 1;
}

function projectionCreate() {
    return { fixes: [], curved: false, slow: false, receivedAt: null, trackTime: null };
}

// The difference of two tracks, -180 to 180 deg, + to the right
function projectionTurn(from, to) {
    return ((to - from) % 360 + 540) % 360 - 180;
}

// Turn rate, deg/s, + to the right: the slope of the line nearest to the tracks of the fixes
function projectionRate(fixes) {
    if (fixes.length < PROJECTION_MIN_FIXES)
        return 0;
    const tracks = [0];
    for (let i = 1; i < fixes.length; i++)
        tracks.push(tracks[i - 1] + projectionTurn(fixes[i - 1].track, fixes[i].track));
    const mean = (list) => list.reduce((a, b) => a + b, 0) / list.length;
    const times = fixes.map((f) => f.time - fixes[0].time);
    const t0 = mean(times), y0 = mean(tracks);
    let top = 0, bottom = 0;
    times.forEach((t, i) => {
        top += (t - t0) * (tracks[i] - y0);
        bottom += (t - t0) * (t - t0);
    });
    return bottom > 0 ? top / bottom : 0;
}

// One situation of the daemon. The same fix comes many times: it counts once. A receiver can send the
// position of a fix before its track (GGA, RMC): the fix counts when GPSLastGroundTrackTime says that
// its track has come. Without that field each message counts, with the last track of the fix.
function projectionFix(state, situation, now) {
    const time = situation.GPSLastFixSinceMidnightUTC, track = situation.GPSTrueCourse, speed = situation.GPSGroundSpeed;
    if (!(situation.GPSFixQuality > 0) || ![time, track, speed, situation.GPSLatitude, situation.GPSLongitude].every(Number.isFinite)) {
        state.fixes = [];
        state.curved = false;
        state.receivedAt = null;
        return;
    }
    const trackTime = situation.GPSLastGroundTrackTime;
    if (trackTime && trackTime === state.trackTime)
        return;
    state.trackTime = trackTime;
    const last = state.fixes[state.fixes.length - 1];
    const fix = { time: time, track: track, speed: speed, lat: situation.GPSLatitude, lon: situation.GPSLongitude };
    if (last) {
        while (fix.time < last.time - 43200)    // midnight
            fix.time += 86400;
        const gap = fix.time - last.time;
        if (gap === 0) {
            state.fixes[state.fixes.length - 1] = fix;
        } else {
            if (gap < 0 || gap * 1000 > PROJECTION_OLD_MS) {    // another receiver, or a hole
                state.fixes = [];
                state.curved = false;
            }
            state.fixes.push(fix);
            state.receivedAt = now;
        }
    } else {
        state.fixes.push(fix);  // it can be an old one, repeated: receivedAt waits for the next
    }
    state.fixes = state.fixes.filter((f) => fix.time - f.time <= PROJECTION_WINDOW_S);
    const rate = Math.abs(projectionRate(state.fixes));
    state.curved = rate >= (state.curved ? PROJECTION_STRAIGHT_DEG_S : PROJECTION_CURVED_DEG_S);
    state.slow = speed < (state.slow ? PROJECTION_FAST_KT : PROJECTION_SLOW_KT);
}

// The present track of the aircraft, or null: no current fix, or it stands still
function projectionTrack(state, now) {
    const fix = state.fixes[state.fixes.length - 1];
    if (!fix || state.receivedAt === null || now - state.receivedAt >= PROJECTION_OLD_MS || !(fix.speed > PROJECTION_STILL_KT))
        return null;
    return fix.track;
}

// North and east of the aircraft after t seconds, in NM. rate in deg/s, 0 = straight
function projectionOffset(speedKt, trackDeg, rate, t) {
    const v = speedKt / 3600, x = trackDeg * Math.PI / 180, w = rate * Math.PI / 180;
    if (w === 0)
        return [v * t * Math.cos(x), v * t * Math.sin(x)];
    return [v / w * (Math.sin(x + w * t) - Math.sin(x)), v / w * (Math.cos(x) - Math.cos(x + w * t))];
}

// A point north and east of another, NM, on the sphere with 1 NM = 1 minute of arc
function projectionPlace(lat, lon, offset) {
    const r = Math.PI / 180, d = Math.hypot(offset[0], offset[1]) / 60 * r, b = Math.atan2(offset[1], offset[0]);
    const s = Math.sin(lat * r) * Math.cos(d) + Math.cos(lat * r) * Math.sin(d) * Math.cos(b);
    return [Math.asin(s) / r,
            lon + Math.atan2(Math.sin(b) * Math.sin(d) * Math.cos(lat * r), Math.cos(d) - Math.sin(lat * r) * s) / r];
}

// The path, or null for none:
//   points   [lat, lon], the first is the aircraft
//   marks    one for each minute reached: {minute, at: [lat, lon], track}
//   whole    false when it ends after one full turn, before the projection time
//   minuteNm the distance flown in a minute
function projectionPath(state, now, minutes) {
    const fix = state.fixes[state.fixes.length - 1];
    if (!fix || state.receivedAt === null || now - state.receivedAt >= PROJECTION_OLD_MS || state.slow || !(minutes > 0))
        return null;
    const rate = state.curved ? projectionRate(state.fixes) : 0;
    const turnS = rate === 0 ? Infinity : 360 / Math.abs(rate);
    const end = Math.min(minutes * 60, turnS);
    const steps = Math.max(1, Math.ceil(rate === 0 ? minutes : end * Math.abs(rate) / PROJECTION_STEP_DEG));
    const at = (t) => projectionPlace(fix.lat, fix.lon, projectionOffset(fix.speed, fix.track, rate, t));
    const points = [], marks = [];
    for (let i = 0; i <= steps; i++)
        points.push(at(end * i / steps));
    for (let m = 1; m * 60 <= end; m++)
        marks.push({ minute: m, at: at(m * 60), track: fix.track + rate * m * 60 });
    return { points: points, marks: marks, whole: end === minutes * 60, rate: rate, minuteNm: fix.speed / 60 };
}

// ---- the traffic: straight, at the speed and track the target reports ----

const PROJECTION_TARGET_OLD_MS = 6000;  // the last position or speed is older: no path (as RB-HLR-TRF-150)

// When the last report of a target was heard, on the clock of "now". last is what this function gave
// for the message before, if any. A message sent between two cycles of the daemon repeats the Age of
// the last cycle: then Last_seen says if the target has reported again.
// The speed and the track come in messages of their own and can stop alone: Last_speed is on the clock
// of Last_seen. Without it speedAt is NaN, and there is no path.
function projectionReport(target, now, last) {
    let at = now - target.Age * 1000;
    if (last && target.Age === last.age && target.Last_seen !== undefined)
        at = target.Last_seen === last.seen ? last.at : now;
    const behind = Math.max(0, Date.parse(target.Last_seen) - Date.parse(target.Last_speed));
    return { age: target.Age, seen: target.Last_seen, at: at, speedAt: at - behind };
}

// Whether Track is the direction of the target, 0 north included. A daemon from before Track_valid does not
// say: then the track counts as long as the speed does.
function trafficTrackKnown(target) {
    return target.Track_valid === undefined ? target.Speed_valid !== false : target.Track_valid;
}

// North and east of the target at the end of its path, in NM, or null for no path.
// target is the message of /traffic or /radar as received, report what projectionReport gave for it,
// null when its position is no longer valid.
function projectionTarget(target, report, now, minutes) {
    if (!report || !(minutes > 0) || !(now - report.at < PROJECTION_TARGET_OLD_MS) || !(now - report.speedAt < PROJECTION_TARGET_OLD_MS))
        return null;
    if (!target.Position_valid || !target.Speed_valid || !trafficTrackKnown(target) || target.OnGround || target.TargetType === TARGET_TYPE_AIS)
        return null;
    if (![target.Lat, target.Lng, target.Track, target.Speed].every(Number.isFinite) || !(target.Speed > 0))
        return null;
    return projectionOffset(target.Speed, target.Track, 0, minutes * 60);
}

// The end of a line from a point inside a circle around 0,0, cut where it leaves the circle
function projectionCut(from, to, radius) {
    if (Math.hypot(to[0], to[1]) <= radius)
        return to;
    const dx = to[0] - from[0], dy = to[1] - from[1];
    const a = dx * dx + dy * dy, b = from[0] * dx + from[1] * dy, c = from[0] * from[0] + from[1] * from[1] - radius * radius;
    const k = Math.max(0, (Math.sqrt(Math.max(0, b * b - a * c)) - b) / a);
    return [from[0] + k * dx, from[1] + k * dy];
}
