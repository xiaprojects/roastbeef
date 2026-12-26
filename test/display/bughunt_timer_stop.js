// Symptom: STOP on a chronometer that ran 90 s shows 00:00 at once, and the stopped timer then jumps
// at every later change of any timer; a stopped countdown keeps losing time and turns red.
// Cause: web/RB-01/plates/js/timers.js:100, timerStart writes Epoch = now on STOP as well, and applyTimers
// (called for every /timers/ws list) computes a stopped timer from Epoch and the clock (timerElaborate).
// Authority: STOP freezes a timer: tick() leaves a stopped timer alone, and the daemon never fires one
// (main/timers.go fireDue() wants Status).
// Issue: #281
// Run: node test/display/bughunt_timer_stop.js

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

let now = 1700000000;
page.Date = class extends Date {
    constructor(...a) { if (a.length) super(...a); else super(now * 1000); }
    static now() { return now * 1000; }
};
load("js/global.js");
load("js/keypadfocus.js");
load("services/servicealerts.js");
load("plates/js/timers.js");

// The daemon: stores what the plate posts and sends the whole list back (main/timers.go)
const daemon = [{ Epoch: 0, CountDown: 0, Status: false, Fired: false }, { Epoch: 0, CountDown: 1200, Status: false, Fired: false }];
function broadcast() {
    page.dispatchEvent(new page.CustomEvent("TimersUpdated", { detail: JSON.parse(JSON.stringify(daemon)) }));
}
http.post = function (url, body) {
    Object.entries(JSON.parse(body)).forEach(([id, t]) => {
        ["Epoch", "CountDown", "Status", "Fired"].forEach((k) => { daemon[id][k] = t[k]; });
    });
    return new Promise(() => { });
};
const scope = newScope({});
scope.timersList = JSON.parse(JSON.stringify(daemon));
page.setInterval = () => 1;
page.TimersCtrl({}, scope, state, http, interval);
function run(seconds) {
    for (let i = 0; i < seconds; i++) { now++; scope.tick(); }
}

const fails = [];
[0, 1].forEach((id) => {
    const what = id == 0 ? "chronometer" : "20 min countdown";
    scope.timerStart(scope.timers[id]);
    broadcast();
    run(90);
    const atStop = scope.timers[id].text;
    scope.timerStart(scope.timers[id]);     // STOP
    broadcast();
    if (scope.timers[id].text != atStop) {
        fails.push(what + " stopped at " + atStop + ": shows " + scope.timers[id].text + " after STOP");
    }
    run(1500);
    broadcast();                            // any other timer changed 25 min later
    if (scope.timers[id].text != atStop || scope.timers[id].triggered != "") {
        fails.push(what + " stopped at " + atStop + ": 25 min later shows " + scope.timers[id].text + (scope.timers[id].triggered ? " in red" : ""));
    }
});

if (fails.length) {
    fails.forEach((f) => console.log("FAIL " + f));
    process.exit(1);
}
console.log("PASS");
