// Symptom: with the radar range saved as 2 NM (or 40) and the altitude band as 500 ft, the radar page
// opened from the menu says 10 NM and 2000 ft; the daemon goes on filtering at the saved limits, so
// traffic at 3 to 10 NM is missing from a plate that says it shows 10 NM.
// Cause: web/RB-01/plates/js/radar.js:113 and :115, the fixed start values. The daemon sends the saved limits only
// when the /radar socket opens (main/managementinterface.go handleRadarWS), which RadarService does once at
// boot, before the page has a controller to hear them; nobody keeps them and the page never asks.
// Authority: RB-HLR-TRF-210 (the display is limited to RadarRange and RadarLimits), onSettingsMessage().
// Issue: #271
// Run: node test/display/bughunt_radar_limits.js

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

const SAVED = { RadarRange: 2, RadarLimits: 500 };
const sockets = [];
page.WebSocket = function (url) { this.url = url; sockets.push(this); };
load("js/global.js");
load("services/serviceradar.js");
page.URL_SETTINGS_GET = "http://test/getSettings";
page.URL_SETTINGS_SET = "http://test/setSettings";
load("plates/js/radar.js");
http.get = (url) => Promise.resolve({ data: /getSettings/.test(url) ? Object.assign({}, SAVED) : {} });

const main = newScope(null);
const fails = [];
(async function () {
    // Boot on the home page: the service connects and the daemon answers with the settings
    page.RadarService(main, http);
    sockets[0].onmessage({ data: JSON.stringify(SAVED) });
    // The pilot opens the radar page
    state.current = { controller: "RadarCtrl", name: "radar" };
    const scope = newScope(newScope(main));
    page.RadarCtrl({}, scope, state, http, interval, () => { });
    await new Promise((r) => setImmediate(r));
    if (scope.DisplayRadius !== SAVED.RadarRange) {
        fails.push("the radar page shows a range of " + scope.DisplayRadius + " NM, the daemon filters at the saved " + SAVED.RadarRange + " NM");
    }
    if (scope.AltDiffThreshold * 100 !== SAVED.RadarLimits) {
        fails.push("the radar page shows a band of " + scope.AltDiffThreshold * 100 + " ft, the daemon filters at the saved " + SAVED.RadarLimits + " ft");
    }
    report();
})();

function report() {
    if (fails.length) {
        fails.forEach((f) => console.log("FAIL " + f));
        process.exit(1);
    }
    console.log("PASS");
}
