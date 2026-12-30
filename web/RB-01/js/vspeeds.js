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

    vspeeds.js: the V-speeds of aircraft.json: which are usable, where they go
    on a dial and on a tape, the check of the list, and the coloured arcs that
    follow from them. docs/v-speeds.md.

    "vSpeeds": [ { "name": "Vs", "kt": 60, "show": true }, { "name": "Vg", "show": true } ]

    Speeds are knots IAS in the file, like bestGlide.speedKt. Vg has none of its
    own: it is bestGlide.speedKt. Everything here takes the aircraft profile, so
    the settings page works on the one being edited, not on the saved one.

    Pure: no Angular, no DOM.
*/

var VSPEED_NAMES = ["Vs0", "Vs", "Vmc", "Vr", "Vx", "Vy", "Vyse", "Vg", "Va", "Vfe", "Vno", "Vne"];
var VSPEED_LIMITS = [20, 400];          // kt
var VSPEED_GLIDE_LIMITS = [20, 300];    // kt, GLIDE_LIMITS.speedKt of js/glidereach.js
var VSPEED_NAME_MAX = 4;
// Each chain must rise; "<=" where two may be equal. A missing speed is passed over.
var VSPEED_ORDER = [["Vs0", "Vs", "Vno", "Vne"], ["Vs", "Vfe", "Vne"], ["Vs", "Va", "Vne"], ["Vs", "Vx", "<=", "Vy", "Vne"]];
var VSPEED_COLORS = { vne: "#ff0000", vyse: "#40a0ff" };
var VSPEED_RED_MARK_DEG = 5;

function vSpeedNumber(value, limits) {
    return typeof value === "number" && isFinite(value) && value >= limits[0] && value <= limits[1] ? value : null;
}

function vSpeedName(entry) {
    var name = entry && typeof entry === "object" && typeof entry.name === "string" ? entry.name.trim() : "";
    return name.length >= 1 && name.length <= VSPEED_NAME_MAX ? name : "";
}

function vSpeedIsGlide(entry) {
    return vSpeedName(entry).toLowerCase() === "vg";
}

// The knots of an entry, null when they cannot be used. No default for best glide: a
// speed that nobody typed is not a speed of this aircraft.
function vSpeedKt(entry, aircraft) {
    if (vSpeedIsGlide(entry))
        return vSpeedNumber(aircraft && aircraft.bestGlide ? aircraft.bestGlide.speedKt : null, VSPEED_GLIDE_LIMITS);
    return vSpeedNumber(entry ? entry.kt : null, VSPEED_LIMITS);
}

// Knots in the unit of the display, with the factor alone, as the needle and the tapes
// do it (pilotDisplayedSpeedFromKT, js/global.js)
function vSpeedToDisplay(kt, aircraft) {
    var c = aircraft && aircraft.units ? aircraft.units.speedConversionFromKmh : null;
    var multiply = c && typeof c.multiply === "number" && isFinite(c.multiply) ? c.multiply : 1;
    return kt * 1.852 * multiply;
}

// Vne -> NE; a free name stays as it is
function vSpeedLetters(name) {
    return /^v./i.test(name) ? name.slice(1).toUpperCase() : name;
}

// The usable V-speeds, slowest first: {name, text, kt, value (unit of the display), color}.
// all: also the ones that are not shown.
function vSpeedList(aircraft, all) {
    var out = [];
    var list = aircraft && Array.isArray(aircraft.vSpeeds) ? aircraft.vSpeeds : [];
    for (var i = 0; i < list.length; i++) {
        var name = vSpeedName(list[i]), kt = vSpeedKt(list[i], aircraft);
        if (name === "" || kt === null || (!all && list[i].show === false))
            continue;
        out.push({ name: name, text: vSpeedLetters(name), kt: kt, value: vSpeedToDisplay(kt, aircraft),
                   color: VSPEED_COLORS[name.toLowerCase()] || "#ffffff" });
    }
    return out.sort(function (a, b) { return a.value - b.value; });
}

function vSpeedFind(aircraft, name) {
    var list = vSpeedList(aircraft, true);
    for (var i = 0; i < list.length; i++) {
        if (list[i].name.toLowerCase() === name.toLowerCase())
            return list[i];
    }
    return null;
}

// Why the list cannot be saved, "" when it can
function vSpeedProblem(aircraft) {
    var list = aircraft && Array.isArray(aircraft.vSpeeds) ? aircraft.vSpeeds : [];
    var seen = {};
    for (var i = 0; i < list.length; i++) {
        var name = vSpeedName(list[i]);
        if (name === "")
            return "V-speed " + (i + 1) + ": a name of 1 to " + VSPEED_NAME_MAX + " characters.";
        var key = "v-" + name.toLowerCase();
        if (seen[key])
            return "V-speeds: " + name + " is there twice.";
        seen[key] = true;
        if (!vSpeedIsGlide(list[i]) && vSpeedKt(list[i], aircraft) === null)
            return name + ": from " + VSPEED_LIMITS[0] + " to " + VSPEED_LIMITS[1] + " kt.";
    }
    for (var c = 0; c < VSPEED_ORDER.length; c++) {
        var last = null, equal = false;
        for (var j = 0; j < VSPEED_ORDER[c].length; j++) {
            if (VSPEED_ORDER[c][j] === "<=") {
                equal = true;
                continue;
            }
            var v = vSpeedFind(aircraft, VSPEED_ORDER[c][j]);
            if (v !== null) {
                if (last !== null && (equal ? v.kt < last.kt : v.kt <= last.kt))
                    return "V-speeds: " + last.name + " must be " + (equal ? "at most " : "below ") + v.name + ".";
                last = v;
            }
            equal = false;
        }
    }
    return "";
}

// ---- The round gauge

// Degrees of a speed on the dial, clockwise from the top, as the needle points; null
// outside the dial
function vSpeedAngle(value, gauge) {
    var min = Number(gauge.minSpeed), max = Number(gauge.maxSpeed);
    var start = Number(gauge.startSpeedDegree), end = Number(gauge.endSpeedDegree);
    if (!(max > min) || !isFinite(start) || !isFinite(end) || !(value >= min && value <= max))
        return null;
    return start + (value - min) * (end - start) / (max - min);
}

function vSpeedJoin(a, b) {
    return { text: a.text + "/" + b.text, color: a.color === b.color ? a.color
        : a.color === VSPEED_COLORS.vne || b.color === VSPEED_COLORS.vne ? VSPEED_COLORS.vne : "#ffffff" };
}

// Percent of the dial's width: the boxes that the letters must not touch
var VSPEED_DIAL_FONT = 4.6;
var VSPEED_DIAL_ROWS = [39.5, 33, 27];      // distances from the centre, in the order they are tried
var VSPEED_DIAL_SLIDE = [0, 3, -3, 6, -6, 9, -9, 12, -12, 15, 18, 21, 24, 27];    // and degrees along the ring: the tick stays
var VSPEED_DIAL_VALUE = { x: 50, y: 48, w: 58, h: 27 };
var VSPEED_DIAL_NAMES = { x: 50, y: 75, w: 26, h: 18 };     // GS or IAS, and the unit

function vSpeedTouch(a, b) {
    return Math.abs(a.x - b.x) < (a.w + b.w) / 2 && Math.abs(a.y - b.y) < (a.h + b.h) / 2;
}

// What to draw on the dial: ticks {angle, color, name} on the ring, each at its speed, and
// labels {text, color, x, y, line} inside it, in percent of the dial; line: from the tick to
// letters that are not beside it, else null. numbers: the gauge's own
// speedTicks. Letters that would touch go to another row, or slide
// along the ring; with no room, two share a label.
function vSpeedDial(aircraft, numbers) {
    var gauge = aircraft && aircraft.GPSGroundSpeed;
    var out = { ticks: [], labels: [] };
    if (!gauge)
        return out;
    var alone = [];
    vSpeedList(aircraft).forEach(function (v) {
        var angle = vSpeedAngle(v.value, gauge);
        if (angle === null)
            return;
        out.ticks.push({ angle: angle, color: v.color, name: v.name });
        var last = alone[alone.length - 1];
        if (last && Math.abs(last.last - angle) < 0.5) {
            var joined = vSpeedJoin(last, v);
            last.text = joined.text;
            last.color = joined.color;
            last.last = angle;
        } else {
            alone.push({ text: v.text, color: v.color, first: angle, last: angle });
        }
    });
    var groups, taken, readouts = [VSPEED_DIAL_VALUE, VSPEED_DIAL_NAMES];
    var all = readouts.concat((numbers || []).map(function (n) {
        var w = String(n.speed).length * 3.4;
        return { x: parseFloat(n.left) + w / 2, y: parseFloat(n.top) + 3, w: w, h: 5.5 };
    }));
    function place() {
        var placed = [], before = -Infinity;      // the letters stay in the order of their ticks
        for (var i = 0; i < groups.length; i++) {
            var box = null;
            for (var t = 0; t < VSPEED_DIAL_SLIDE.length * VSPEED_DIAL_ROWS.length && box === null; t++) {
                var r = t % VSPEED_DIAL_ROWS.length;
                var degree = (groups[i].first + groups[i].last) / 2 + VSPEED_DIAL_SLIDE[(t - r) / VSPEED_DIAL_ROWS.length];
                if (degree < before)
                    continue;
                var angle = degree * Math.PI / 180;
                var b = { x: 50 + VSPEED_DIAL_ROWS[r] * Math.sin(angle), y: 50 - VSPEED_DIAL_ROWS[r] * Math.cos(angle),
                          w: groups[i].text.length * VSPEED_DIAL_FONT * 0.7 + 0.6, h: VSPEED_DIAL_FONT + 0.6,
                          text: groups[i].text, color: groups[i].color, degree: degree };
                if (!taken.concat(placed).some(function (o) { return vSpeedTouch(o, b); }))
                    box = b;
            }
            if (box === null)
                return i;
            placed.push(box);
            before = box.degree;
        }
        out.labels = placed.map(function (b, i) {
            var tick = (groups[i].first + groups[i].last) / 2 * Math.PI / 180;
            var x = 50 + 43 * Math.sin(tick), y = 50 - 43 * Math.cos(tick);
            var beside = Math.abs(x - b.x) < b.w / 2 + 2 && Math.abs(y - b.y) < b.h / 2 + 2;
            return { text: b.text, color: b.color, x: b.x, y: b.y, line: beside ? null : { x: x, y: y } };
        });
        return -1;
    }
    // With too many in one place the letters cover a number of the dial: never the speed,
    // and none is lost
    [all, readouts].some(function (boxes) {
        taken = boxes;
        groups = alone.slice();
        for (var stuck = place(); stuck >= 0 && groups.length > 1; stuck = place()) {
            // the nearer neighbour takes it in
            var a = stuck > 0 && (stuck === groups.length - 1
                || groups[stuck].first - groups[stuck - 1].last <= groups[stuck + 1].first - groups[stuck].last) ? stuck - 1 : stuck;
            var j = vSpeedJoin(groups[a], groups[a + 1]);
            groups.splice(a, 2, { text: j.text, color: j.color, first: groups[a].first, last: groups[a + 1].last });
        }
        return stuck < 0;
    });
    return out;
}

// ---- The tapes

// Marks of a tape, slowest first: {value, text, color, column}. gap: units that one line of
// letters takes. Closer ones go to the next column; equal ones, and those after the last
// column, share a label. text is "" for a speed whose letters are in the label before it.
function vSpeedTape(aircraft, gap, columns) {
    var free = [], label = null;
    return vSpeedList(aircraft).map(function (v) {
        var mark = { value: v.value, text: v.text, color: v.color, column: 0 };
        while (mark.column < columns && free[mark.column] !== undefined && v.value - free[mark.column] < gap)
            mark.column++;
        if (label !== null && (mark.column === columns || v.value - label.value < 0.5)) {
            var j = vSpeedJoin(label, mark);
            label.text = j.text;
            label.color = j.color;
            mark.text = "";
            return mark;
        }
        free[mark.column] = v.value;
        label = mark;
        return mark;
    });
}

// The arcs that colour a tape: not the thin ones, which lie over another
function vSpeedFullArcs(arcs) {
    return (Array.isArray(arcs) ? arcs : []).filter(function (arc) { return arc && arc.thin !== true; });
}

// The bands of a tape, {from, to, color}: each arc runs from its threshold to the next one.
// Black arcs are "no band"; the blue one of the delivered file is a mark of the dial.
function vSpeedBands(arcs) {
    var full = vSpeedFullArcs(arcs), out = [];
    for (var i = 0; i < full.length; i++) {
        var from = Number(full[i].threshold);
        var to = i + 1 < full.length ? Number(full[i + 1].threshold) : from + 1000;
        var color = String(full[i].color || "").toLowerCase();
        if (!isFinite(from) || color === "#000000" || color === "#0000ff")
            continue;
        out.push({ from: from, to: to, color: color });
    }
    return out;
}

// The colour of the attitude tape's cell for value, which covers half a step each way: one
// colour a cell, but the last arc (never exceed) starts exactly at its threshold.
function vSpeedCell(value, step, arcs, none) {
    var full = vSpeedFullArcs(arcs), last = full[full.length - 1];
    function colour(list) {
        for (var i = list.length - 1; i >= 0; i--) {
            if (value > list[i].threshold)
                return list[i].color;
        }
        return none;
    }
    var part = last ? (Number(last.threshold) - (value - step / 2)) / step : NaN;
    if (!(part > 0 && part < 1))
        return colour(full);
    var edge = (part * 100).toFixed(1) + "%";
    return "linear-gradient(to top, " + colour(full.slice(0, -1)) + " " + edge + ", " + last.color + " " + edge + ")";
}

// ---- The arcs of the speed gauge

// {arcs, reason}: the arcs of the round gauge from the V-speeds, or why not. Degrees and
// thresholds are of the same speeds; an arc that leaves the dial ends with it.
function vSpeedArcs(aircraft) {
    var gauge = aircraft && aircraft.GPSGroundSpeed;
    var problem = vSpeedProblem(aircraft);
    if (problem !== "")
        return { arcs: null, reason: problem };
    var missing = ["Vs", "Vno", "Vne"].filter(function (n) { return vSpeedFind(aircraft, n) === null; });
    if (missing.length > 0)
        return { arcs: null, reason: "The arcs need " + missing.join(", ") + "." };
    if (!gauge || vSpeedAngle(Number(gauge.minSpeed), gauge) === null)
        return { arcs: null, reason: "The arcs need a gauge with its maximum above its minimum." };
    var at = {};
    ["Vs0", "Vs", "Vfe", "Vno", "Vne"].forEach(function (n) {
        var v = vSpeedFind(aircraft, n);
        at[n] = v ? v.value : null;
    });
    function degree(value) {
        return Math.round(vSpeedAngle(Math.max(gauge.minSpeed, Math.min(gauge.maxSpeed, value)), gauge));
    }
    function units(value) {
        return Math.round(value * 10) / 10;
    }
    function arc(color, background, from, to) {
        return { color: color, backgroundColor: background, startDegree: degree(from) + "deg",
                 sizeDegree: (degree(to) - degree(from)) + "deg", threshold: units(from) };
    }
    var flaps = at.Vs0 !== null && at.Vfe !== null, arcs = [];
    if (flaps)
        arcs.push(arc("#ffffff", "#333333", at.Vs0, at.Vs));
    arcs.push(arc("#00ff00", "#00aa00", at.Vs, at.Vno));
    arcs.push(arc("#ffff00", "#aaaa00", at.Vno, at.Vne));
    var red = arc("#ff0000", "#aa0000", at.Vne, at.Vne);
    if (at.Vne >= gauge.minSpeed && at.Vne <= gauge.maxSpeed)
        red.sizeDegree = VSPEED_RED_MARK_DEG + "deg";
    arcs.push(red);
    if (flaps) {
        var thin = arc("#ffffff", "#333333", at.Vs, at.Vfe);
        thin.thin = true;
        thin.thresholdEnd = units(at.Vfe);
        arcs.push(thin);
    }
    return { arcs: arcs, reason: "" };
}
