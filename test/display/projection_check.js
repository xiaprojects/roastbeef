// The projected path (web/RB-01/js/projection.js) without a browser: node projection_check.js
// The table is that of RBP-017, the same that RB-02 is tested with.
// Covers: RB-HLR-SIT-250, RB-HLR-SIT-251, RB-HLR-SIT-252, RB-HLR-SIT-253, RB-HLR-SIT-254
// Covers: RB-HLR-TRF-360, RB-HLR-TRF-361, RB-HLR-TRF-362
const fs = require("fs"), path = require("path"), vm = require("vm");
vm.runInThisContext(fs.readFileSync(path.join(__dirname, "../../web/RB-01/js/projection.js"), "utf8"));
globalThis.TARGET_TYPE_AIS = 5;   // js/global.js
let passed = 0, failed = 0;
function check(ok, label, detail) {
    ok ? passed++ : failed++;
    console.log((ok ? "  PASS " : "  FAIL ") + label + (ok ? "" : "  " + JSON.stringify(detail)));
}
const near = (a, b, by) => Math.abs(a - b) <= by;
const situation = (t, track, speed, more) => Object.assign({ GPSLastFixSinceMidnightUTC: t, GPSTrueCourse: ((track % 360) + 360) % 360, GPSGroundSpeed: speed,
    GPSFixQuality: 1, GPSLatitude: 44, GPSLongitude: 10, GPSTurnRate: 0 }, more);
// A flight: n fixes, step s apart, turning at rate; the state and the clock at the last one
function fly(rate, o) {
    o = Object.assign({ n: 26, step: .2, t: 40000, track: 0, speed: 120, lat: 44, state: projectionCreate(), now: 1e6 }, o);
    for (let i = 0; i < o.n; i++) {
        o.now += o.step * 1000;
        projectionFix(o.state, situation((o.t + i * o.step) % 86400, o.track - rate * (o.n - 1 - i) * o.step, o.speed, { GPSLatitude: o.lat }), o.now);
    }
    return o;
}
const pathOf = (o, minutes) => projectionPath(o.state, o.now, minutes === undefined ? 1 : minutes);
// North and east of the aircraft in NM, by the formula of another book: haversine and bearing
function offset(a, b) {
    const r = Math.PI / 180, dl = (b[1] - a[1]) * r, p = a[0] * r, q = b[0] * r;
    const h = Math.sin((q - p) / 2) ** 2 + Math.cos(p) * Math.cos(q) * Math.sin(dl / 2) ** 2, d = 2 * Math.asin(Math.sqrt(h)) / r * 60;
    const c = Math.atan2(Math.sin(dl) * Math.cos(q), Math.cos(p) * Math.sin(q) - Math.sin(p) * Math.cos(q) * Math.cos(dl));
    return [d * Math.cos(c), d * Math.sin(c)];
}

for (const lat of [0, 44, -33])
    for (const [track, rate, minutes, n, e] of [[0, 0, 10, 20, 0], [90, 0, 10, 0, 20], [0, 3, 1, 0, 1.273], [0, -3, 1, 0, -1.273]]) {
        const p = pathOf(fly(rate, { track: track, lat: lat }), minutes), got = offset(p.points[0], p.points[p.points.length - 1]);
        check(near(got[0], n, .01) && near(got[1], e, .01) && p.whole, `lat ${lat}, 120 kt, ${track} deg, ${rate} deg/s, ${minutes} min: ${n} N ${e} E`, got);
    }
for (const side of [1, -1]) {
    const o = projectionOffset(120, 0, 3 * side, 30);
    check(near(o[0], .637, .001) && near(o[1], .637 * side, .001), `30 s at ${3 * side} deg/s: 0.637 N ${.637 * side} E`, o);
}
let p = pathOf(fly(3), 10), last = p.points[p.points.length - 1];
check(!p.whole && near(offset(p.points[0], last)[0], 0, .001) && near(offset(p.points[0], last)[1], 0, .001) && p.marks.length === 2 && p.points.length === 73,
    "3 deg/s for 10 min: one full turn, back at the aircraft, two minute marks, a point each 5 deg", [p.whole, p.marks.length, p.points.length]);
check(pathOf(fly(0), 10).marks.map((m) => m.minute).join() === "1,2,3,4,5,6,7,8,9,10", "a mark at each minute of a straight path");

// curved and straight: 2.0 and 1.0
for (const [rates, curved] of [[[1.9], false], [[2.05], true], [[-2.05], true], [[2.5, 1.2], true], [[2.5, .9], false], [[.9, 1.5], false], [[2.5, .9, 1.5], false]]) {
    let o = { track: 0 };
    rates.forEach((r, i) => { o = fly(r, Object.assign({}, o, { t: 40000 + i * 10, track: o.track + (i ? r * 10 : 0), n: 50, state: i ? o.state : projectionCreate() })); });
    const q = pathOf(o);
    check(q && (q.rate !== 0) === curved, `${rates.join(" then ")} deg/s: ${curved ? "curved" : "straight"}`, q && q.rate);
}
// the fixes
check(near(pathOf(fly(3, { track: 7 })).rate, 3, .01) && near(pathOf(fly(-3, { track: 353 })).rate, -3, .01), "across north, both ways");
const night = fly(3, { t: 86397 });
check(near(pathOf(night).rate, 3, .01) && night.state.fixes.length > 20, "across midnight: the fixes before it still count", night.state.fixes.length);
check(pathOf(fly(3, { n: 2, step: 1 })).rate === 0 && pathOf(fly(3, { n: 3, step: 1 })).rate !== 0, "two fixes: straight; three: curved");
let o = fly(3, { n: 2, step: 1 });
for (let i = 0; i < 10; i++) projectionFix(o.state, situation(40001, 0, 120), o.now + i);
check(o.state.fixes.length === 2 && pathOf(o).rate === 0, "the same fix ten times more counts once", o.state.fixes.length);
o = projectionCreate();     // the position first, the track of the same fix in the next message
for (let i = 0; i < 6; i++) { projectionFix(o, situation(100 + i, 3 * (i - 1), 120), i * 1000); projectionFix(o, situation(100 + i, 3 * i, 120), i * 1000 + 50); }
check(near(projectionRate(o.fixes), 3, .001) && near(projectionPath(o, 5100, 1).marks[0].track, 15 + 180, .1), "a fix in two messages: its last track counts");
// GGA then RMC, as a receiver sends them: the time and the position of a fix come before its track
function sentences(rates, each) {
    const s = projectionCreate();
    let track = 0;
    rates.forEach((r, i) => {
        const old = track;
        track += r;
        [[old, i - 1], [track, i]].forEach(([c, stamp], k) => {
            projectionFix(s, situation(100 + i, c, 120, { GPSLastGroundTrackTime: `0001-01-01T00:01:${String(stamp + 1).padStart(2, "0")}Z` }), i * 1000 + k * 50);
            each(i, projectionPath(s, i * 1000 + k * 50, 1));
        });
    });
}
let rates = [];
sentences(Array(20).fill(3), (i, q) => { if (i >= 5) rates.push(q.rate); });
check(rates.every((r) => near(r, 3, .001)), "GGA then RMC, a steady turn of 3 deg/s: the same rate at each message", rates.slice(0, 4));
rates = [];
sentences(Array(15).fill(3).concat(Array(25).fill(1.15)), (i, q) => { if (i >= 22) rates.push(q.rate); });
check(rates.every((r) => near(r, 1.15, .001)), "GGA then RMC, a turn that eases to 1.15 deg/s stays curved", rates.slice(0, 4));
o = projectionCreate();     // the track stops, the position goes on
for (let i = 0; i < 9; i++) projectionFix(o, situation(100 + i, 0, 120, { GPSLastGroundTrackTime: "t" + Math.min(i, 4) }), i * 1000);
check(!projectionPath(o, 8000, 1), "positions without a new track for 3 s: no path");
o = fly(3); const before = o.state.fixes.length;
projectionFix(o.state, situation(40050, 0, 120), o.now + 45000);
check(before > 20 && o.state.fixes.length === 1 && pathOf(Object.assign(o, { now: o.now + 45000 })).rate === 0, "after a hole the turn starts again");
o = fly(3); projectionFix(o.state, situation(39000, 0, 120), o.now);
check(o.state.fixes.length === 1, "a clock that goes back, another receiver: the turn starts again");
// none
o = fly(0);
check(projectionPath(o.state, o.now + 2999, 1) && !projectionPath(o.state, o.now + 3000, 1), "the last fix is 3 s old: no path");
for (let i = 1; i <= 40; i++) projectionFix(o.state, situation(40005, 0, 120), o.now + i * 100);
check(!projectionPath(o.state, o.now + 4000, 1), "an old fix that is repeated does not become new");
o = projectionCreate(); projectionFix(o, situation(40000, 0, 120), 0);
check(!projectionPath(o, 0, 1), "the first fix can be an old one: no path until the next");
for (const bad of [{ GPSFixQuality: 0 }, { GPSTrueCourse: NaN }, { GPSGroundSpeed: undefined }, { GPSLatitude: null }]) {
    o = fly(0); projectionFix(o.state, situation(40010, 0, 120, bad), o.now);
    check(!pathOf(o), "no path with " + JSON.stringify(Object.keys(bad)[0]) + " not usable");
}
const speeds = (list) => { const s = projectionCreate(); list.forEach((v, i) => projectionFix(s, situation(100 + i, 0, v), i * 1000)); return !!projectionPath(s, (list.length - 1) * 1000, 1); };
check(speeds([40, 32]) && speeds([40, 30]) && !speeds([40, 29]) && !speeds([40, 29, 32, 34.9]) && speeds([40, 29, 35]) && speeds([40, 29, 35, 31]), "29 / 30 / 32 / 35 kt both ways");
check(!pathOf(fly(0), 0) && pathOf(fly(0), 20), "0 minutes: no path; 20: a path");
check([undefined, 0, 1, 20, 21, -1, 1.5, "3", null].map((m) => projectionMinutes({ Projection_Minutes: m })).join() === "1,0,1,20,1,1,1,1,1" && projectionMinutes(null) === 1,
    "the setting: a whole number from 0 to 20, else 1");

// Covers: RB-HLR-SIT-258
{ const s = projectionCreate(), at = (t, more) => projectionFix(s, Object.assign({ GPSFixQuality: 1, GPSLastFixSinceMidnightUTC: t, GPSTrueCourse: 0, GPSGroundSpeed: 120, GPSLatitude: 44, GPSLongitude: 10 }, more), t * 1000);
  check(projectionTrack(s, 0) === null, "no fix yet: no track");
  at(1); at(2);
  check(projectionTrack(s, 2000) === 0 && projectionTrack(s, 4900) === 0 && projectionTrack(s, 5000) === null, "a track of 0 is one, until the fix is 3 s old");
  at(3, { GPSGroundSpeed: 3 });
  check(projectionTrack(s, 3000) === null, "3 kt: none");
  at(4, { GPSGroundSpeed: 3.1, GPSTrueCourse: 213 });
  check(projectionTrack(s, 4000) === 213, "above: the track");
  at(5, { GPSFixQuality: 0 });
  check(projectionTrack(s, 5000) === null, "no fix: none"); }

// the traffic
const clock = (s) => "0001-01-01T00:" + new Date(s * 1000).toISOString().slice(14, 23) + "456789Z";   // stratuxClock, as Go writes it
const target = (more) => Object.assign({ Position_valid: true, Speed_valid: true, Track_valid: true, OnGround: false, TargetType: 1, Lat: 44, Lng: 10, Track: 0, Speed: 120, Age: .5, Last_seen: clock(100), Last_speed: clock(100) }, more);
const targetEnd = (more, minutes, age) => { const t = target(more); return projectionTarget(t, projectionReport(t, 1e6, null), 1e6 + (age || 0) * 1000, minutes === undefined ? 1 : minutes); };
for (const [track, speed, minutes, n, e] of [[0, 120, 1, 2, 0], [90, 450, 1, 0, 7.5], [213, 97, 10, -13.558, -8.805]]) {
    const got = targetEnd({ Track: track, Speed: speed }, minutes);
    check(near(got[0], n, .001) && near(got[1], e, .001), `a target at ${speed} kt, track ${track}, ${minutes} min: ${n} N ${e} E`, got);
}
check(targetEnd({ TurnRate: 3 })[1] === 0, "a target that turns: straight");
for (const bad of [{ Position_valid: false }, { Speed_valid: false }, { Track_valid: false }, { OnGround: true }, { TargetType: 5 }, { Track: undefined }, { Speed: undefined }, { Speed: 0 }, { Lat: null }, { Age: undefined }, { Age: 6 }])
    check(targetEnd(bad) === null, "no path of a target with " + JSON.stringify(bad) + " " + Object.keys(bad)[0]);
check(targetEnd({ Age: 5 }) && targetEnd({ Age: 5.9 }) && targetEnd({ Age: 1 }, 1, 4.9) && !targetEnd({ Age: 1 }, 1, 5), "heard 5 s ago: a path; 6 s, by the message or by the time since: none");
check(targetEnd({ Track_valid: undefined }), "a daemon that does not know Track_valid: a path");
check(!targetEnd({}, 0) && !targetEnd({}, null) && !projectionTarget(target(), null, 0, 1), "0 minutes, a setting not read, a position no longer valid: none");
check(targetEnd({ Last_speed: clock(95.6) }) && !targetEnd({ Last_speed: clock(94.5) }) && !targetEnd({ Last_speed: clock(40) }), "a fresh position with a speed 4.9 s old: a path; 6 s, 60 s: none");
check(targetEnd({ Last_speed: clock(97) }, 1, 2.4) && !targetEnd({ Last_speed: clock(97) }, 1, 2.5), "the speed gets older with the time since the message");
check(targetEnd({ Last_speed: clock(101) }), "a speed newer than the position: a path");
check([undefined, null, "", "0001-01-01T00:00:00Z"].every((t) => targetEnd({ Last_speed: t }) === null), "a source that does not say when the speed came: none");
let heard = projectionReport(target({ Age: 5 }), 10000, null);
heard = projectionReport(target({ Age: 5 }), 10900, heard);
check(heard.at === 5000, "a message with the Age of the last cycle and no new report does not make the target younger", heard);
heard = projectionReport(target({ Age: 5, Last_seen: clock(105) }), 11000, heard);
check(heard.at === 11000, "a new report with the Age of the last cycle: heard now", heard);
heard = projectionReport(target({ Age: 2.1, Last_seen: clock(105) }), 13200, heard);
check(near(heard.at, 11100, .001), "the next cycle: the Age it says", heard);
const cut = (a, b) => projectionCut(a, b, 200).map((v) => +v.toFixed(3)).join();
check(cut([0, 0], [150, 0]) === "150,0" && cut([0, 0], [0, 900]) === "0,200" && cut([120, 0], [120, -500]) === "120,-160" && cut([200, 0], [300, 0]) === "200,0" && cut([-190, 0], [900, 0]) === "200,0",
    "a line is cut where it leaves the circle", [cut([120, 0], [120, -500]), cut([200, 0], [300, 0])]);
console.log(`\n${passed}/${passed + failed} checks passed`);
process.exit(failed ? 1 : 0);
