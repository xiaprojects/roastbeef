// Symptom: with an airspeed range whose span is not equal to the sweep in degrees (0 to 200 kt over
// 330 degrees) the needle of the speed gauge does not point at the number printed on the dial:
// 100 kt is drawn where the dial says about 36.
// Cause: web/RB-01/plates/js/SixPackInstruments.js:224 and :230, SixPackInstrumentSpeed: ratio is speed per
// degree and the needle multiplies by it instead of dividing (the G-meter in the same file divides).
// The shipped aircraft.json (50 to 400 over 350 degrees, ratio 1) hides it.
// Authority: arithmetic, the needle against the dial's own ticks (createProgressiveTicksForRoundInstrument).
// Issue: #276
// Run: node test/display/bughunt_speed_needle.js

const fs = require("fs");
const path = require("path");
const vm = require("vm");

const web = path.join(__dirname, "..", "..", "web", "RB-01");
const listeners = {};
const page = {
    console: { log() { }, error() { }, warn() { } },
    setTimeout() { return 0; }, clearTimeout() { }, setInterval() { return 0; }, clearInterval() { },
    addEventListener(type, fn) { (listeners[type] = listeners[type] || []).push(fn); },
    removeEventListener(type, fn) { listeners[type] = (listeners[type] || []).filter((f) => f !== fn); },
    dispatchEvent(event) { (listeners[event.type] || []).slice().forEach((f) => f(event)); },
    CustomEvent: function (type, init) { this.type = type; this.detail = init && init.detail; },
    localStorage: { getItem() { return null; }, setItem() { }, removeItem() { } },
    document: { getElementById() { return null; }, createElement() { return {}; }, head: { appendChild() { } } },
    angular: {
        module() { const m = { controller() { return m; }, service() { return m; }, factory() { return m; }, config() { return m; }, run() { return m; }, directive() { return m; }, filter() { return m; } }; return m; },
        fromJson(v) { return typeof v === "string" ? JSON.parse(v) : v; },
        toJson(v) { return JSON.stringify(v); }
    },
    location: { protocol: "http:", host: "test", hostname: "test", hash: "" }
};
page.window = page;
vm.createContext(page);
function load(file) {
    vm.runInContext(fs.readFileSync(path.join(web, file), "utf8"), page, { filename: file });
}
function newScope(parent) {
    return {
        $parent: parent, $root: {}, $on() { }, $watch() { }, $apply(f) { if (f) f(); },
        $applyAsync(f) { if (f) f(); }, $evalAsync(f) { if (f) f(); }
    };
}
const state = { current: { controller: "", name: "" }, states: {}, get(name) { return this.states[name] = this.states[name] || {}; } };
const http = {
    // A request the test does not answer stays pending
    get() { return new Promise(() => { }); }, post() { return new Promise(() => { }); }, put() { return new Promise(() => { }); }
};
const interval = Object.assign(() => 0, { cancel() { } });

load("js/global.js");
load("plates/js/SixPackInstruments.js");

const units = JSON.parse(fs.readFileSync(path.join(web, "..", "settings", "aircraft.json"), "utf8")).units;
units.speed = "KT";
units.speedConversionFromKmh = { multiply: 1 / 1.852, sum: 0 };

const fails = [];
function check(min, max, start, end) {
    page.aircraftData = { units: units, GPSGroundSpeed: { startSpeedDegree: start, endSpeedDegree: end, minSpeed: min, maxSpeed: max, unit: "KT", arcs: [] } };
    const scope = newScope({});
    page.SixPackInstrumentSpeed({}, scope, state, http, interval);
    scope.Speed.speedTicks.forEach((tick) => {
        scope.updateSituation({ SpeedKt: Number(tick.speed), SpeedSource: "IAS" });
        const got = parseFloat(scope.Speed.speedDegree) - 90;  // the needle's picture points left at 0
        // the dial rounds its numbers to whole units and its angles down to whole degrees
        if (Math.abs(got - tick.degree) > 3) {
            fails.push("dial " + min + "-" + max + " kt over " + (end - start) + " deg: at " + tick.speed + " kt the needle is at " + got.toFixed(0) + " deg, the number at " + tick.degree + " deg");
        }
    });
}
check(50, 400, 0, 350);   // the shipped range
check(0, 200, 0, 330);    // a 200 kt aircraft

if (fails.length) {
    fails.forEach((f) => console.log("FAIL " + f));
    process.exit(1);
}
console.log("PASS");
