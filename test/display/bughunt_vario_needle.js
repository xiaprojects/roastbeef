// Symptom: in a climb above +2000 fpm the needle of the variometer gauge goes past full scale
// and round into the descent half: +3000 fpm is drawn at 270 degrees, where -1000 fpm is.
// Cause: web/RB-01/plates/js/SixPackInstruments.js:1232, SixPackInstrumentVariometer: fpm / 2000 * 180
// with no limit. The attitude strip and the G5 viewer stop at 2000 fpm.
// Authority: test/display/test_variometer.py header ("full scale at the same +/-2000 fpm as the
// variometer gauge", the strip pegs there); RB-HLR-ALT-200 (one vertical speed on both).
// Issue: #269
// Run: node test/display/bughunt_vario_needle.js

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

const scope = newScope({});
page.SixPackInstrumentVariometer({}, scope, state, http, interval);
function needle(fpm) {
    scope.updateSituation({ BaroValid: true, BaroSourceType: 1, BaroVerticalSpeed: fpm, GPSFixQuality: 1, GPSVerticalSpeed: fpm / 60 });
    return parseFloat(scope.Variometer.varioDegree);
}

const fails = [];
[[1000, 90], [-1000, -90], [2000, 180]].forEach(([fpm, want]) => {
    if (needle(fpm) !== want) fails.push("needle at " + fpm + " fpm: " + needle(fpm) + " deg, want " + want);
});
// From the zero mark a climb turns the needle clockwise, up to 180 deg; past it is the descent half
[2500, 3000, -3000].forEach((fpm) => {
    const got = needle(fpm);
    if (Math.abs(got) > 180) {
        const turned = ((got % 360) + 540) % 360 - 180;
        fails.push("needle at " + fpm + " fpm: " + got + " deg, past the 2000 fpm full scale: it reads " + turned / 180 * 2000 + " fpm");
    }
});

if (fails.length) {
    fails.forEach((f) => console.log("FAIL " + f));
    process.exit(1);
}
console.log("PASS");
