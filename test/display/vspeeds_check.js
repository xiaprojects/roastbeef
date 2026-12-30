// The pure functions of js/vspeeds.js, with no browser: node test/display/vspeeds_check.js
// The expected numbers are written out here, not computed with the same formulas.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const WEB = process.env.RB_WEB || path.join(__dirname, "../../web");
const S = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(WEB, "RB-01/js/vspeeds.js"), "utf8"), S);

let checks = 0, failed = 0;
function check(ok, what, detail) {
    checks++;
    failed += !ok;
    console.log("  " + (ok ? "PASS " : "FAIL ") + what + (ok ? "" : "  [" + JSON.stringify(detail) + "]"));
}
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const near = (a, b, tol) => typeof a === "number" && Math.abs(a - b) <= tol;
const v = (name, kt, show) => ({ name: name, kt: kt, show: show !== false });
const KMH = 1, KT = 0.5399568, MPH = 0.6213712;

// Invented speeds, of no aircraft
const LIST = [v("Vs0", 50), v("Vs", 60), v("Vr", 65), v("Vx", 75), v("Vy", 90), v("Va", 120), v("Vfe", 96), v("Vno", 150), v("Vne", 190)];
function aircraft(vSpeeds, multiply, dial) {
    dial = dial || [0, 400, 0, 330];
    return { units: { speedConversionFromKmh: { multiply: multiply || KT, sum: 0 } }, bestGlide: { speedKt: 80 }, vSpeeds: vSpeeds,
             GPSGroundSpeed: { minSpeed: dial[0], maxSpeed: dial[1], startSpeedDegree: dial[2], endSpeedDegree: dial[3] } };
}

// Covers: RB-HLR-SPD-280, RB-HLR-SPD-350
function check_list() {
    for (const [unit, m, want] of [["KMH", KMH, 185.2], ["KT", KT, 100], ["MPH", MPH, 115.08]])
        check(near(S.vSpeedList(aircraft([v("Vy", 100)], m))[0].value, want, 0.05), "100 kt in " + unit + " is " + want);
    for (const [what, list] of [["missing", undefined], ["null", null], ["a text", "Vs"], ["an object", {}], ["empty", []]])
        check(same(S.vSpeedList(aircraft(list)), []), "a list that is " + what + " gives nothing");
    check(same(S.vSpeedList(null), []) && same(S.vSpeedDial(undefined).labels, []), "no profile gives nothing");
    const bad = [v("A", "90"), v("B", null), v("C", 0), v("D", 19), v("E", 401), v("F", NaN), v("G", Infinity), v("", 90), v("Vlong", 90),
                 v(7, 90), null, "Vs", 12, { kt: 90 }];
    check(same(S.vSpeedList(aircraft([v("Vs", 60)].concat(bad, [v("Vne", 190)]))).map(x => x.name), ["Vs", "Vne"]),
          "unusable ones are left out, the others stay");
    check(same(S.vSpeedList(aircraft([v("Lo", 20), v("Hi", 400)])).map(x => x.name), ["Lo", "Hi"]), "20 and 400 kt are in");
    check(same(S.vSpeedList(aircraft([v("Vs", 60, false), v("Vy", 90)])).map(x => x.name), ["Vy"]), "one that is off is not drawn");
    check(same(S.vSpeedList(aircraft(LIST)).map(x => x.text), ["S0", "S", "R", "X", "Y", "FE", "A", "NO", "NE"]), "letters without the V, slowest first, Vr too");
    check(S.vSpeedLetters("FLAP") === "FLAP" && S.vSpeedLetters("V") === "V", "a free name stays as it is");
    const glide = aircraft([{ name: "Vg", kt: 33, show: true }]);
    check(S.vSpeedList(glide)[0].kt === 80, "Vg is the best glide speed, never one of its own");
    glide.bestGlide.speedKt = 301;
    check(same(S.vSpeedList(glide), []), "Vg is left out when best glide has no usable speed");
    delete glide.bestGlide;
    check(same(S.vSpeedList(glide), []), "and when it has none: no default is drawn");
}

// Covers: RB-HLR-SPD-290
function check_dial() {
    for (const [dial, value, want] of [[[0, 200, 0, 330], 100, 165], [[40, 240, 0, 300], 90, 75], [[50, 400, 0, 350], 85, 35], [[0, 200, 30, 330], 0, 30]])
        check(near(S.vSpeedAngle(value, aircraft([], KT, dial).GPSGroundSpeed), want, 1e-6), value + " on a dial " + dial + " is at " + want + " deg");
    let d = S.vSpeedDial(aircraft([v("Lo", 30), v("Vy", 90), v("Hi", 260)], KT, [40, 240, 0, 300]));
    check(same(d.ticks.map(t => t.name), ["Vy"]) && same(d.labels.map(l => l.text), ["Y"]), "below and above the dial: no mark", d);
    d = S.vSpeedDial(aircraft([v("Vx", 80), v("Vy", 80)]));
    check(d.ticks.length === 2 && same(d.labels.map(l => l.text), ["X/Y"]), "two equal speeds share one label", d);
    d = S.vSpeedDial(aircraft([v("Vx", 80), v("Vy", 81)], KT, [0, 200, 0, 330]));
    check(d.ticks.length === 2 && d.labels.length === 2, "two 1 kt apart: a label each", d.labels);
    // Every place on the dial, five speeds close together: every name is there once, no two labels touch
    // createProgressiveTicksForRoundInstrument: the gauge's own numbers, every 30 deg
    const numbers = [];
    for (let a = 0; a <= 330; a += 30)
        numbers.push({ speed: "" + Math.round(a / 330 * 400), left: (45 + 40 * Math.sin(a * Math.PI / 180)) + "%", top: (46 - 40 * Math.cos(a * Math.PI / 180)) + "%" });
    function round(names, gap) {    // the cluster at every place on the dial
        const bad = [], labels = [];
        for (let s = 21; s + gap * (names.length - 1) <= 400; s += 1) {
            d = S.vSpeedDial(aircraft(names.map((n, i) => v(n, s + gap * i))), numbers);
            const L = d.labels, text = L.map(l => l.text).join("/").split("/");
            labels.push(L.length);
            if (d.ticks.length !== names.length || !same(text, names.map(S.vSpeedLetters))) bad.push("lost or out of order at " + s + ": " + text);
            if (L.some(a => L.some(b => a !== b && Math.abs(a.x - b.x) < 0.65 * 4.6 * (a.text.length + b.text.length) / 2 && Math.abs(a.y - b.y) < 4.6)))
                bad.push("touch at " + s);
            if (L.some(l => Math.hypot(l.x - 50, l.y - 50) > 41)) bad.push("on the ring at " + s);
            if (L.some(l => Math.abs(l.x - 50) < 29 && Math.abs(l.y - 48) < 13.5)) bad.push("on the speed at " + s);
        }
        return { bad: bad, least: Math.min(...labels) };
    }
    let got = round(["Vs", "Vx", "Vy"], 8);
    check(got.bad.length === 0 && got.least >= 2, "three speeds 8 kt apart, all round the dial: in order, none touching, none on the speed", got);
    got = round(["Vs0", "Vs", "Vr", "Vx", "Vy", "Vyse", "Vfe", "Va", "Vno", "Vne"], 12);
    check(got.bad.length === 0, "ten speeds 12 kt apart: the same", got.bad.slice(0, 3));
    got = round(["Vs0", "Vmc", "Vyse", "Vfe", "Vne"], 3);
    check(got.bad.length === 0, "five speeds 3 kt apart: the same", got.bad.slice(0, 3));
    check(same(S.vSpeedDial(aircraft([v("Vy", 80)], KT, [100, 100, 0, 330])).ticks, []), "a dial with no range: nothing");
}

// Covers: RB-HLR-SPD-300, RB-HLR-SPD-310
function check_tape() {
    let t = S.vSpeedTape(aircraft([v("Vs", 60), v("Vx", 75), v("Vy", 78), v("Vr", 100)]), 6, 3);
    check(same(t.map(m => [m.text, m.column]), [["S", 0], ["X", 0], ["Y", 1], ["R", 0]]), "close ones go to the next column", t);
    t = S.vSpeedTape(aircraft([v("Vx", 75), v("Vy", 75)]), 6, 3);
    check(same(t.map(m => m.text), ["X/Y", ""]) && t[1].value === t[0].value, "equal ones share a label, each keeps its mark", t);
    t = S.vSpeedTape(aircraft([70, 71, 72, 73].map((k, i) => v("V" + i, k))), 6, 3);
    check(same(t.map(m => m.text), ["0", "1", "2/3", ""]), "a fourth close one shares the last label", t);
    const arcs = [{ color: "#ffffff", threshold: 50 }, { color: "#00ff00", threshold: 60 }, { color: "#ffff00", threshold: 150 },
                  { color: "#ff0000", threshold: 187 }, { color: "#ffffff", threshold: 60, thin: true, thresholdEnd: 95 }];
    check(same(S.vSpeedBands(arcs).map(b => [b.from, b.to]), [[50, 60], [60, 150], [150, 187], [187, 1187]]), "the thin arc is no band and ends none", S.vSpeedBands(arcs));
    check(S.vSpeedCell(70, 10, arcs, "x") === "#00ff00" && S.vSpeedCell(60, 10, arcs, "x") === "#ffffff" && S.vSpeedCell(50, 10, arcs, "x") === "x",
          "a cell has one colour, as before, and the thin arc does not change it");
    check(S.vSpeedCell(190, 10, arcs, "x") === "linear-gradient(to top, #ffff00 20.0%, #ff0000 20.0%)", "red starts at 187 in the cell 185 to 195", S.vSpeedCell(190, 10, arcs, "x"));
    arcs[3].threshold = 183;
    check(S.vSpeedCell(180, 10, arcs, "x") === "linear-gradient(to top, #ffff00 80.0%, #ff0000 80.0%)" && S.vSpeedCell(190, 10, arcs, "x") === "#ff0000",
          "at 183 in the cell 175 to 185, where it was yellow up to 185");
    check(S.vSpeedCell(70, 10, [], "x") === "x" && S.vSpeedCell(70, 10, undefined, "x") === "x", "no arcs: no colour");
}

// Covers: RB-HLR-SPD-330
function check_arcs() {
    const got = S.vSpeedArcs(aircraft(LIST, KT, [0, 200, 0, 300]));   // 1.5 deg a knot
    const row = a => [a.color, a.startDegree, a.sizeDegree, a.threshold, a.thin === true, a.thresholdEnd];
    check(got.reason === "" && same(got.arcs.map(row), [["#ffffff", "75deg", "15deg", 50, false, undefined], ["#00ff00", "90deg", "135deg", 60, false, undefined],
        ["#ffff00", "225deg", "60deg", 150, false, undefined], ["#ff0000", "285deg", "5deg", 190, false, undefined], ["#ffffff", "90deg", "54deg", 60, true, 96]]),
        "the five arcs, degrees and thresholds of the same speeds", got);
    const kmh = S.vSpeedArcs(aircraft(LIST, KMH, [0, 400, 0, 300])).arcs;
    check(kmh[1].threshold === 111.1 && kmh[1].startDegree === "83deg", "in km/h both follow the unit", kmh[1]);
    for (const n of ["Vs0", "Vfe"]) {
        const a = S.vSpeedArcs(aircraft(LIST.filter(x => x.name !== n))).arcs;
        check(a.length === 3 && !a.some(x => x.color === "#ffffff"), "without " + n + ": no white arc");
    }
    const small = S.vSpeedArcs(aircraft(LIST, KT, [80, 160, 0, 320])).arcs;
    check(same(small.map(a => [a.startDegree, a.sizeDegree]), [["0deg", "0deg"], ["0deg", "280deg"], ["280deg", "40deg"], ["320deg", "0deg"], ["0deg", "64deg"]])
        && small[3].threshold === 190, "speeds outside the dial: the arcs end at the dial, the thresholds stay", small);
    check(S.vSpeedArcs(aircraft(LIST.map(x => v(x.name, x.kt, false)))).arcs.length === 5, "a speed that is not shown still makes the arcs");
}

// Covers: RB-HLR-SPD-340
function check_reasons() {
    for (const n of ["Vs", "Vno", "Vne"]) {
        const r = S.vSpeedArcs(aircraft(LIST.filter(x => x.name !== n)));
        check(r.arcs === null && r.reason === "The arcs need " + n + ".", "no arcs without " + n, r);
    }
    check(S.vSpeedProblem(aircraft(LIST)) === "" && S.vSpeedProblem(aircraft([])) === "" && S.vSpeedProblem(aircraft(undefined)) === "", "a good list, an empty one and none can be saved");
    check(S.vSpeedProblem(aircraft([v("Vx", 75), v("Vy", 75)])) === "", "Vx may be equal to Vy");
    check(S.vSpeedProblem(aircraft([v("Vr", 30), v("Vs", 60), v("Vyse", 25), v("Vmc", 390)])) === "", "Vr, Vyse and Vmc: only the range");
    for (const [what, list, word] of [["no name", [v("", 60)], "name"], ["a name of 5", [v("Vlong", 60)], "name"], ["twice the same", [v("Vs", 60), v("VS", 61)], "twice"],
        ["19 kt", [v("Vs", 19)], "20 to 400"], ["401 kt", [v("Vne", 401)], "20 to 400"], ["no speed", [{ name: "Vs" }], "20 to 400"], ["a text", [v("Vs", "60")], "20 to 400"],
        ["Vs0 over Vs", [v("Vs0", 61), v("Vs", 60)], "Vs0 must be below Vs"], ["Vno at Vne", [v("Vno", 150), v("Vne", 150)], "Vno must be below Vne"],
        ["Vs over Vne, none between", [v("Vs", 200), v("Vne", 190)], "Vs must be below Vne"], ["Vfe under Vs", [v("Vs", 60), v("Vfe", 55)], "Vs must be below Vfe"],
        ["Va over Vne", [v("Va", 195), v("Vne", 190)], "Va must be below Vne"], ["Vx over Vy", [v("Vx", 76), v("Vy", 75)], "Vx must be at most Vy"]]) {
        const p = S.vSpeedProblem(aircraft(list));
        check(p.indexOf(word) >= 0, what + ": refused, with the reason", p);
    }
}

check_list();
check_dial();
check_tape();
check_arcs();
check_reasons();
console.log("\n" + (checks - failed) + "/" + checks + " checks passed");
process.exit(failed ? 1 : 0);
