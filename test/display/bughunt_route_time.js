// Symptom: in flight the minutes to every waypoint and airfield (autopilot and airfields pages) are
// 1.852 times too long: 60 NM at 120 kt reads 56 minutes, not 30.
// Cause: web/RB-01/plates/js/autopilot.js:218, :415, :457 and airfields.js:124, :195, :237, :483: NM x 1.852 = km is
// divided by GPSGroundSpeedReference, which :411 / :448 / airfields.js:191 set to GPSGroundSpeed, in knots.
// Authority: arithmetic; GPSGroundSpeed is in knots (main/gps.go, "knots"); the bottom bar ETA
// (bottom.js) divides the distance in NM by the knots.
// Issue: #280
// Run: node test/display/bughunt_route_time.js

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
load("js/glidereach.js");
load("js/keypadfocus.js");
load("plates/js/SixPackInstruments.js");
load("plates/js/hsi.js");

const fails = [];
// One degree of latitude with the plates' own 6371 km earth: 60.04 NM, 30.0 minutes at 120 kt
const airfield = () => ({ Lat: 46, Lon: 11, Ele: 0, Cmt: "ONE DEGREE NORTH", name: "ONE DEGREE NORTH" });
page.situation = { GPSFixQuality: 1, GPSLatitude: 45, GPSLongitude: 11, GPSAltitudeMSL: 1000, GPSGroundSpeed: 120, GPSTrueCourse: 0 };
[["autopilot", "AutopilotCtrl"], ["airfields", "AirfieldsCtrl"]].forEach(([plate, ctrl]) => {
    load("plates/js/" + plate + ".js");
    const scope = newScope({});
    state.current = { controller: ctrl, name: plate };
    page[ctrl]({}, scope, state, http, interval);
    scope.situation = page.situation;
    scope.gpx = { routes: [{ points: [airfield()] }] };
    scope.reindex();
    const point = scope.gpx.routes[0].points[0];
    if (Math.abs(point.time - 30) > 1) {
        fails.push(plate + ": " + point.dist.toFixed(1) + " NM at 120 kt takes " + point.time.toFixed(1) + " min, want 30.0");
    }
});

if (fails.length) {
    fails.forEach((f) => console.log("FAIL " + f));
    process.exit(1);
}
console.log("PASS");
