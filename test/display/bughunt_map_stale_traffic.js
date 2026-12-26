// Symptom: on the map a target that is no longer heard fades for 15 s, then comes back at full
// strength and stays so until it is 59 s old: the stale target looks like a fresh one.
// Cause: web/RB-01/plates/js/map.js:45 and :443, opacity = 1 - Age / 15, negative from 15 s, while isTrafficAged
// (js/main.js craftService) removes it at 59 s (js/global.js:49). The canvas ignores a negative globalAlpha
// (HTML standard: values outside 0 to 1 are ignored), so OpenLayers draws the icon with alpha 1.
// Authority: RB-SYS-TRF-020 "Stale traffic is not presented as current".
// Issue: #270
// Run: node test/display/bughunt_map_stale_traffic.js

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

// OpenLayers as far as the map plate uses it: every class and function answers, and the icon
// keeps the opacity it is given
function anything() {
    const f = function () { return p; };
    const p = new Proxy(f, {
        get(t, k) { return k === Symbol.toPrimitive ? () => 0 : k === "then" ? undefined : k === "length" ? 0 : k === Symbol.iterator ? function* () { } : p; },
        construct() { return p; }, set() { return true; }
    });
    return p;
}
class Icon { constructor(o) { this.opacity = o.opacity; } setOpacity(v) { this.opacity = v; } setRotation() { } }
class Style { constructor(o) { this.text = o.text; } getImage() { return this.image; } setImage(i) { this.image = i; } getText() { return { setText() { } }; } }
class Feature { setStyle(s) { this.style = s; } getStyle() { return this.style; } getGeometry() { return { setCoordinates() { } }; } }
const stubStyle = new Proxy({ Icon: Icon, Style: Style }, { get(t, k) { return t[k] || anything(); } });
page.ol = new Proxy({ style: stubStyle, Feature: Feature }, { get(t, k) { return t[k] || anything(); } });
page.document = { getElementById() { return null; }, createElement() { return anything(); }, head: { appendChild() { } } };
page.navigator = {};
page.LayerSwitcher = anything();
let now = 1700000000000;
page.Date = class extends Date {
    constructor(...a) { if (a.length) super(...a); else super(now); }
    static now() { return now; }
};
// craftService as main.js registers it
let craftFactory = null;
const module_ = new Proxy({}, { get(t, k) { return (name, f) => { if (name === "craftService") craftFactory = f; return module_; }; } });
page.angular.module = () => module_;
load("js/global.js");
load("js/main.js");
load("js/glidereach.js");
load("js/keypadfocus.js");
load("plates/js/map.js");
const craftService = new craftFactory();

const scope = newScope({});
state.current = { controller: "MapCtrl", name: "map" };
page.MapCtrl({}, scope, state, http, interval, craftService);
scope.onMessage({ detail: { Icao_addr: 0x300001, Addr_type: 0, TargetType: 1, Emitter_category: 1, Position_valid: true, Lat: 45, Lng: 11, Alt: 3000, Track: 90, Speed: 100, Speed_valid: true, Tail: "TEST", Age: 0.1, Last_source: 1 } });

const fails = [];
let last = 1;
for (let age = 1; age < 59 && scope.aircraft.length; age++) {
    now += 1000;
    scope.update();
    if (!scope.aircraft.length) break;
    const given = scope.aircraft[0].marker.getStyle().getImage().opacity;
    const drawn = given >= 0 && given <= 1 ? given : 1;   // what a canvas does with it
    if (drawn > last) {
        fails.push("traffic not heard for " + scope.aircraft[0].Age.toFixed(0) + " s: opacity " + given.toFixed(2) + ", drawn at " + drawn + " after " + last.toFixed(2) + " one second before");
        break;
    }
    last = drawn;
}

if (fails.length) {
    fails.forEach((f) => console.log("FAIL " + f));
    process.exit(1);
}
console.log("PASS");
