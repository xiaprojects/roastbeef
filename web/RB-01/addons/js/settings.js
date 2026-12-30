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

 * This source is part of the project RB:
 * 01 -> Display with Synthetic vision, Autopilot and ADSB
 * 02 -> Display with SixPack
 * 03 -> Display with Autopilot, ADSB, Radio, Flight Computer
 * 04 -> Display with EMS: Engine monitoring system
 * 05 -> Display with Stratux BLE Traffic
 * 06 -> Display with Android 6.25" 7" 8" 10" 10.2"
 * 07 -> Display with Stratux BLE Traffic composed by RB-05 + RB-03 in the same box
 * 08 -> Voice Recognition Box with LLM and Natural speaking and Voice Recorder
 *
 * Community edition will be free for all builders and personal use as defined by the licensing model
 * Dual licensing for commercial agreement is available
 * Please join Discord community
 *
 *
 * Settings addon: forms for the JSON files under settings/ the HMI loads on boot.
 *
 *   aircraft.json  the aircraft profile (serviceaircraft.js -> window.aircraftData):
 *                  registration and pilot, the pilot's display units with their
 *                  conversion factors (js/global.js), the GPS speed gauge
 *                  (SixPackInstruments.js), and bestGlide, the parameters of the
 *                  glide range on the map and the synthetic view (js/glidereach.js,
 *                  docs/glide-range.md).
 *   ems.json       the engine gauges, {widgets: [...]}, drawn by plates/ems.html
 *                  on the EMS page and in the sidebar (main.js loads it into
 *                  MainCtrl's $scope.EMS).
 *   navigation.json the plate order the knob rotates through, one list per
 *                  display shape (services/servicekeypad.js).
 *   keypad.json    key names -> knob functions, and direct keys -> plates
 *                  (services/servicekeypad.js).
 *   Autopilot_HomeWaypoint  not a file: the Bring Me Home target in stratux.conf,
 *                  read from /getSettings and written with /setSettings
 *                  (plates/js/autopilot.js reads it on entry).
 *
 * Sections that are not files but stratux.conf, read from /getSettings and
 * written with /setSettings; only the keys that changed are posted, coerced to
 * the types managementinterface.go asserts (a wrong type panics the request):
 *   Autopilot      Autopilot_HomeWaypoint, the Bring Me Home target
 *                  (plates/js/autopilot.js reads it on entry).
 *   AHRS           IMUMapping, which axis of the IMU chip points to the nose
 *                  ([forward, 0], forward = +-1 X, +-2 Y, +-3 Z, see
 *                  makeOrientationQuaternion in main/sensors.go; the daemon
 *                  re-levels the AHRS when it changes), the G meter limits and
 *                  the pressure altitude offset. Magnetometer shows what is
 *                  stored and sets MagAxisMappingX/Y/Z by hand, as right
 *                  angles; the three rows are posted together (setMagAxisMapping,
 *                  main/magswing.go). Attitude Trim is not saved
 *                  with the form: each press is a POST /trimAHRS
 *                  (main/ahrstrim.go), refused in flight. The installation
 *                  offsets of the compared sources (Quorum_Offsets) can be
 *                  filled from a flight log: GET /quorum/offsets
 *                  (main/quorumoffsets.go). Connected Devices shows the RB-02
 *                  or RB-11 on each serial port, from GET /devices
 *                  (main/rbdsp.go), every 5 s while the section is open.
 *   Receiver       ownship Mode S codes, watch list, PPM, dump1090 gain, the
 *                  bearingless target circle, the traffic source in the
 *                  callsign, and the serial outputs (one post per port).
 *   Hardware       the receivers, sensors and features the daemon runs, and the
 *                  terrain function (Terrain_*, main/terrain.go).
 *   Switchboard    Switches, the tiles of plates/switchboard.html: name, type
 *                  (Command run by the daemon, or Display toggle run by the
 *                  browser) and the command or toggle; posted as a whole list.
 *
 * Two sections are neither a file nor stratux.conf, but this browser's
 * localStorage, so each display has its own:
 *   Audio          this display's sound switches, localStorage flags
 *                  (Display_Audio_*), the same ones the Switchboard's display
 *                  toggles flip in flight (plates/js/switchboard.js).
 *   Display        the attitude indicator's sky, ground and symbol colours,
 *                  a template or custom (Display_Attitude_Colors, JSON; the
 *                  templates and the apply are in js/global.js).
 *
 * One section is a status with its own small editor, not a file:
 *   Cloud          GET /cloud/status (main/cloud.go): what
 *                  /boot/firmware/rb/rb-cloud.json holds (device id, server,
 *                  the token's claims, never the token) and whether RB-Cloud
 *                  answers with that device's flight list, as the uploader
 *                  asks it. Checked again on every visit to the tab.
 *                  POST /cloud/config writes the aircraft name and a pasted
 *                  device token (empty keeps the current one); the daemon
 *                  refuses a token that cannot work and answers the status.
 *                  GET /cloud/flights (main/cloudflights.go) lists the
 *                  flight logs with their upload switch; POST /cloud/flights
 *                  {name, upload} flips one (a .noupload marker file), and
 *                  POST /setSettings {"CloudUpload_Auto": bool} decides
 *                  whether new logs upload by themselves.
 *   Storage        GET /storage/status (main/storage.go): size and free space
 *                  of each storage device, and what the radio recordings
 *                  (/var/log/playback/*.wav) and the flight logs
 *                  (/var/log/*.sqlite) take. Two buttons delete them, each
 *                  after a second tap: POST /storage/clean/playback and
 *                  POST /storage/clean/flightlogs (the log being written is
 *                  kept). Read again on every visit to the tab.
 *
 * The speed gauge and every EMS widget share the same shape (label, unit,
 * min/max, scale sweep in degrees, coloured arcs), so one editor serves both;
 * the EMS-only fields are the sensor key (`source`), where the gauge is shown
 * (`displayInSidebar`) and the tick-label decimals/multiplier (`ceil`/`scale`).
 *
 * Each file is read with GET /settings/<name>.json and written back with
 * POST /settings/<name>.json (managementinterface.go). Runtime fields the
 * plates keep in the same objects (speed, raw, speedDegree, speedTicks) are
 * carried through untouched so a save round-trips the file.
 *
 * Test with:
 * curl "http://localhost/settings/aircraft.json"
 * curl "http://localhost/settings/ems.json" -X POST -d @web/settings/ems.json
 * curl "http://localhost/setSettings" -X POST -d '{"Autopilot_HomeWaypoint":{"Lat":41.95,"Lon":12.5,"Ele":0,"Cmt":"Home"}}'
 * curl "http://localhost/setSettings" -X POST -d '{"IMUMapping":[2,0]}'
 * curl "http://localhost/setSettings" -X POST -d '{"PPM":0,"WatchList":"LIRU LIRA"}'
 * curl "http://localhost/cloud/status"
 * curl "http://localhost/cloud/config" -X POST -d '{"device_id":"X-ABCD","authorization":"DEMO"}'
 * curl "http://localhost/cloud/flights"
 * curl "http://localhost/cloud/flights" -X POST -d '{"name":"flightlog-20261223101500.0042.sqlite","upload":false}'
 * curl "http://localhost/setSettings" -X POST -d '{"CloudUpload_Auto":false}'
 * curl "http://localhost/storage/status"
 * curl "http://localhost/storage/clean/playback" -X POST
 * curl "http://localhost/storage/clean/flightlogs" -X POST
 *
*/

angular.module('appControllers').controller('SettingsCtrl', SettingsCtrl);

var URL_AIRCRAFT_SETTINGS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/settings/aircraft.json";
var URL_EMS_SETTINGS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/settings/ems.json";
var URL_NAVIGATION_SETTINGS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/settings/navigation.json";
var URL_KEYPAD_SETTINGS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/settings/keypad.json";
var URL_CALIBRATE_AIRSPEED = URL_HOST_PROTOCOL + URL_HOST_BASE + "/calibrateAirspeed";
var URL_TRIM_AHRS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/trimAHRS";
var URL_QUORUM_OFFSETS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/quorum/offsets";
var URL_DEVICES = URL_HOST_PROTOCOL + URL_HOST_BASE + "/devices";
var DEVICES_POLL_MS = 5000;
var URL_CLOUD_STATUS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/cloud/status";
var URL_CLOUD_CONFIG = URL_HOST_PROTOCOL + URL_HOST_BASE + "/cloud/config";
var URL_CLOUD_FLIGHTS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/cloud/flights";
var URL_STORAGE_STATUS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/storage/status";
var URL_STORAGE_CLEAN = {
    recordings: URL_HOST_PROTOCOL + URL_HOST_BASE + "/storage/clean/playback",
    flightLogs: URL_HOST_PROTOCOL + URL_HOST_BASE + "/storage/clean/flightlogs"
};
// A first tap on a delete button arms it for this long
var STORAGE_CONFIRM_MS = 5000;
// URL_SETTINGS_GET / URL_SETTINGS_SET come from js/global.js

// How /setSettings type-asserts each stratux.conf key (handleSettingsSetRequest
// in managementinterface.go): a wrong type panics the request, so every value
// is coerced before it is posted. Keys not listed are posted as they are.
var SETTINGS_CONF_TYPES = {
    bool: [
        "EstimateBearinglessDist", "DisplayTrafficSource",
        "GPS_Enabled", "UAT_Enabled", "ES_Enabled", "OGN_Enabled", "AIS_Enabled", "APRS_Enabled",
        "IMU_Sensor_Enabled", "BMP_Sensor_Enabled", "MS4525DO_Enabled", "Ping_Enabled", "Pong_Enabled", "OGNI2CTXEnabled",
        "Camera_Enabled", "Audio_Enabled", "Alerts_Tts", "Autopilot_Enabled", "AutopilotUdp_Enabled",
        "Keypad_Enabled", "Radio_Enabled", "EMS_Enabled", "SwitchBoard_Enabled",
        "Terrain_Enabled", "Terrain_Alerts_Enabled", "Callouts_Enabled", "GPS_Backup_RBSerial"
    ],
    int: ["PPM", "AltitudeOffset", "PWMDutyMin", "AutopilotUdp_Port", "Terrain_Alerts_MinSpeedKmh", "Projection_Minutes", "AttitudeSerialInBaud",
        "GPS_Backup_StartDelaySec"],
    float: ["Dump1090Gain", "AirspeedScale", "AirspeedZeroOffset",
        "Quorum_PitchDeg", "Quorum_RollDeg", "Quorum_HeadingDeg", "Quorum_AltitudeFt",
        "Quorum_AirspeedKt", "Quorum_AirspeedMinKt", "Quorum_SetSec", "Quorum_ClearSec"],
    string: ["OwnshipModeS", "WatchList", "GLimits", "AttitudeSerialInDevice", "Callouts_SpeedSource"]
};

// Callouts_SpeedSource values, as calloutSpeedSourceValid in main/ems.go
var CALLOUTS_SPEED_SOURCES = ["IAS", "IAS_GPS", "GPS"];

// AirspeedScale bounds, as validAirspeedScale in main/airspeed.go
var AIRSPEED_SCALE_MIN = 0.5;
var AIRSPEED_SCALE_MAX = 1.5;
// Terrain_Alerts_MinSpeedKmh bounds, as TERRAIN_SPEED_SETTING_MAX_KMH in main/terrain.go
var TERRAIN_MIN_SPEED_MAX_KMH = 500;
// Projection_Minutes bounds, as projectionMinutesMax in main/projection.go
var PROJECTION_MINUTES_MAX = 20;
// POST /calibrateAirspeed averages 2 s of samples before it saves the offset
var AIRSPEED_ZERO_WAIT_MS = 2600;

function SettingsCtrl($rootScope, $scope, $state, $http, $interval, $q, $timeout) {

    const name = "settings";
    const controllerName = String(name).charAt(0).toLocaleUpperCase() + String(name).slice(1) + "Ctrl";

    $state.get(name).onEnter = function () {
        console.log("onEnter" + name);
    };

    $state.get(name).onExit = function () {
        console.log("onExit" + name);
    };

    console.log("Controller " + name);

    // The keypad is off on this page until the pilot leaves it: a USB keyboard types into the
    // fields, never a knob or swipe key (services/servicekeypad.js, keypadDisable)
    if (typeof $scope.keypadDisable === "function") {
        $scope.keypadDisable($scope);
    }

    // One section per file: $scope[section] is the object being edited (null
    // until loaded) and state[section] tracks it against the last copy known
    // to match the file, to flag pending edits.
    $scope.tabs = [
        { id: "aircraft", label: "Aircraft" },
        { id: "ems", label: "EMS" },
        { id: "autopilot", label: "Autopilot" },
        { id: "ahrs", label: "AHRS" },
        { id: "receiver", label: "Receiver" },
        { id: "hardware", label: "Hardware" },
        { id: "switchboard", label: "Switchboard" },
        { id: "audio", label: "Audio" },
        { id: "display", label: "Display" },
        { id: "navigation", label: "Navigation" },
        { id: "keypad", label: "Keypad" },
        { id: "cloud", label: "Cloud" },
        { id: "storage", label: "Storage" }
    ];
    $scope.section = "aircraft";
    $scope.state = {};
    $scope.tabs.forEach(function (tab) {
        $scope[tab.id] = null;
        $scope.state[tab.id] = { saved: null, saveStatus: "", saveError: "", loadError: "" };
    });
    // The last stratux.conf from /getSettings, for the fields that depend on
    // another setting (the altitude offset only applies with a baro sensor).
    $scope.conf = {};
    // The gauge in the editor: the speed gauge, or the selected EMS widget.
    $scope.gauge = null;
    $scope.selectedWidget = 0;
    // Editor choices bound from inside ng-if blocks, kept in an object so the
    // child scopes write through to this one.
    $scope.edit = {
        showJson: false,
        navigationList: "navigationSort",
        navigationAdd: "",
        directKeyMap: "directKey",
        directKeyAdd: { key: "", href: "" }
    };

    // Display unit choices: picking one fills in the conversion factors the
    // HMI applies to km/h, meters and °C (see pilotDisplayed* in js/global.js).
    $scope.unitPresets = {
        speed: [
            { label: "KMH", multiply: 1, sum: 0 },
            { label: "KT", multiply: 0.539957, sum: 0 },
            { label: "MPH", multiply: 0.621371, sum: 0 }
        ],
        altimeter: [
            { label: "feet", multiply: 3.28084, sum: 0 },
            { label: "meters", multiply: 1, sum: 0 }
        ],
        temperatures: [
            { label: "°C", multiply: 1, sum: 0 },
            { label: "°F", multiply: 1.8, sum: 32 }
        ]
    };
    const unitConversionKey = {
        speed: "speedConversionFromKmh",
        altimeter: "altimeterConversionFromMeters",
        temperatures: "temperatureConversionFromC"
    };

    // The sensor keys the daemon publishes on /ems (main/ems.go), lower case as
    // the stream has them; a file may name others, they are added on load.
    $scope.emsSources = [
        "enginerpm", "manifoldpressure", "oiltemperature", "oilpressure", "coolanttemperature",
        "outsidetemperature", "fuelpressure", "fuel1", "fuel2", "fuel", "fuelremaining",
        "batteryvoltage", "alternatorout", "amps",
        "cht1", "cht2", "cht3", "cht4", "egt1", "egt2", "egt3", "egt4"
    ];
    // What a gauge's Unit may say, by the source that feeds it. The unit is a
    // label, not a conversion: EMS values are drawn as the sender posts them,
    // except temperatures, which ems.json keeps in °C and the HMI converts and
    // relabels to Units > Temperatures (js/global.js emsApplyPilotUnits). The
    // speed gauge is likewise relabelled to Units > Speed (SixPackInstruments.js).
    const emsUnitChoices = [
        { match: /^(oiltemperature|coolanttemperature|outsidetemperature|cht\d+|egt\d+)$/, units: ["°C"] },
        { match: /^enginerpm$/, units: ["RPM", "100rpm"] },
        { match: /^manifoldpressure$/, units: ["inHg", "mmHg", "hPa", "kPa"] },
        { match: /pressure$/, units: ["PSI", "bar", "kPa"] },
        { match: /^fuel(\d+|remaining)?$/, units: ["LT", "GAL", "%"] },
        { match: /^batteryvoltage$/, units: ["Volt"] },
        { match: /^alternatorout$/, units: ["Volt", "AMPS"] },
        { match: /^amps$/, units: ["AMPS"] }
    ];
    // A source no rule knows can carry any of the units above.
    const emsAnyUnit = emsUnitChoices.reduce(function (all, rule) {
        rule.units.forEach(function (u) {
            if (all.indexOf(u) < 0) {
                all.push(u);
            }
        });
        return all;
    }, []);
    function unitsForSource(source) {
        const key = String(source || "").toLowerCase();
        const rule = emsUnitChoices.find(function (r) { return r.match.test(key); });
        return rule ? rule.units : emsAnyUnit;
    }
    // The picker's choices for the gauge being edited, always including the
    // unit it already has so a hand-edited file is shown as it is. Cached per
    // key so ng-options sees the same array on every digest.
    const gaugeUnitCache = {};
    $scope.gaugeUnits = function () {
        const gauge = $scope.gauge;
        if (!gauge) {
            return [];
        }
        const base = $scope.section == "aircraft"
            ? $scope.unitPresets.speed.map(function (u) { return u.label; })
            : unitsForSource(gauge.source);
        const current = gauge.unit === undefined || gauge.unit === null ? "" : String(gauge.unit);
        const key = $scope.section + "|" + base.join("|") + "|" + current;
        if (gaugeUnitCache[key] === undefined) {
            gaugeUnitCache[key] = (current === "" || base.indexOf(current) >= 0) ? base : base.concat([current]);
        }
        return gaugeUnitCache[key];
    };
    $scope.gaugeUnitHint = function () {
        if (!$scope.gauge) {
            return "";
        }
        if ($scope.section == "aircraft") {
            return "shown in Units > Speed";
        }
        if (emsUnitChoices[0].match.test(String($scope.gauge.source || "").toLowerCase())) {
            return "°C in the file, shown in Units > Temperatures";
        }
        return "label only, no conversion";
    };
    // A new source keeps the unit when it still fits, else takes its first one.
    $scope.gaugeSourceChanged = function () {
        const gauge = $scope.gauge;
        if (!gauge) {
            return;
        }
        const units = unitsForSource(gauge.source);
        if (units.indexOf(gauge.unit) < 0) {
            gauge.unit = units[0];
        }
    };
    $scope.placements = [
        { value: true, label: "Sidebar" },
        { value: false, label: "EMS page" }
    ];

    // A gauge with one white arc over the whole sweep, to start from.
    function defaultGauge(label, unit, min, max, startDegree, endDegree) {
        return {
            "startSpeedDegree": startDegree, "endSpeedDegree": endDegree, "label": label, "unit": unit,
            "speed": 0, "minSpeed": min, "maxSpeed": max, "backgroundColor": "#000000", "speedDegree": "45deg",
            "arcs": [
                { "color": "#ffffff", "sizeDegree": (endDegree - startDegree) + "deg", "startDegree": startDegree + "deg", "threshold": min, "backgroundColor": "#333333" }
            ],
            "speedTicks": []
        };
    }

    // Fill in whatever a hand-edited file may lack so every ng-model has a
    // home, and make sure the current unit labels are selectable even when
    // they are not one of the presets.
    function normalizeAircraft(db) {
        if (db.units === undefined || db.units === null) {
            db.units = {};
        }
        Object.keys(unitConversionKey).forEach(function (kind) {
            const key = unitConversionKey[kind];
            if (db.units[key] === undefined || db.units[key] === null) {
                db.units[key] = { multiply: 1, sum: 0 };
            }
            if (db.units[kind] === undefined || db.units[kind] === null) {
                db.units[kind] = $scope.unitPresets[kind][0].label;
            }
            const known = $scope.unitPresets[kind].some(function (u) { return u.label == db.units[kind]; });
            if (!known) {
                $scope.unitPresets[kind].push({
                    label: db.units[kind],
                    multiply: db.units[key].multiply,
                    sum: db.units[key].sum
                });
            }
        });
        if (db.GPSGroundSpeed === undefined || db.GPSGroundSpeed === null) {
            db.GPSGroundSpeed = defaultGauge("GPS SPEED", db.units.speed, 0, 330, 0, 330);
            db.GPSGroundSpeed.raw = -1;
            db.GPSGroundSpeed.sensorType = "GPSGroundSpeed";
        }
        if (!Array.isArray(db.GPSGroundSpeed.arcs)) {
            db.GPSGroundSpeed.arcs = [];
        }
        // Best glide: a key the file lacks gets the default the glide range
        // already uses for it (GLIDE_DEFAULTS, js/glidereach.js), so the form shows
        // what is drawn. A value out of range is kept, for validate to name it.
        if (db.bestGlide === undefined || db.bestGlide === null || typeof db.bestGlide !== "object") {
            db.bestGlide = {};
        }
        Object.keys(GLIDE_DEFAULTS).forEach(function (key) {
            const value = db.bestGlide[key];
            if (value === undefined || value === null || value === "") {
                db.bestGlide[key] = GLIDE_DEFAULTS[key];
            }
        });
        // V-speeds: only what the form can show; a value out of range is kept, for validate
        db.vSpeeds = (Array.isArray(db.vSpeeds) ? db.vSpeeds : []).filter(function (v) {
            return v !== null && typeof v === "object" && !Array.isArray(v);
        });
        db.vSpeeds.forEach(function (v) { v.show = v.show !== false; });
        return db;
    }

    // Best glide: the ranges the glide range accepts (js/glidereach.js), so the
    // form refuses what the map would silently replace with a default.
    $scope.glideLimits = GLIDE_LIMITS;
    const glideLabels = { glideRatio: "Glide ratio", speedKt: "Best glide speed", clearanceAglFt: "Terrain clearance" };
    function validateAircraft(obj) {
        const glide = obj.bestGlide || {};
        for (const key in GLIDE_LIMITS) {
            const value = glide[key];
            const limits = GLIDE_LIMITS[key];
            if (typeof value !== "number" || !isFinite(value) || value < limits[0] || value > limits[1]) {
                return glideLabels[key] + ": from " + limits[0] + " to " + limits[1] + ".";
            }
        }
        return vSpeedProblem(obj);
    }

    // V-speeds (js/vspeeds.js), all on the profile being edited
    $scope.vSpeedLimits = VSPEED_LIMITS;
    $scope.vSpeedIsGlide = vSpeedIsGlide;
    $scope.vSpeedShown = function (v) {
        const kt = vSpeedKt(v, $scope.aircraft);
        return kt === null ? "" : Math.round(vSpeedToDisplay(kt, $scope.aircraft));
    };
    $scope.vSpeedsToAdd = function () {
        const have = $scope.aircraft.vSpeeds.map(function (v) { return String(v.name).toLowerCase(); });
        return VSPEED_NAMES.filter(function (name) { return have.indexOf(name.toLowerCase()) < 0; });
    };
    $scope.addVSpeed = function (name) {
        const entry = { name: name, show: true };
        if (!vSpeedIsGlide(entry)) {
            entry.kt = null;
        }
        $scope.aircraft.vSpeeds.push(entry);
    };
    $scope.removeVSpeed = function (index) {
        $scope.aircraft.vSpeeds.splice(index, 1);
    };
    // The arcs of the speed gauge from them; nothing is stored before Save
    $scope.fillArcsReason = function () {
        return $scope.aircraft ? vSpeedArcs($scope.aircraft).reason : "";
    };
    $scope.fillAsk = { open: false };
    $scope.fillArcs = function (confirmed) {
        const result = vSpeedArcs($scope.aircraft);
        const gauge = $scope.aircraft.GPSGroundSpeed;
        $scope.fillAsk.open = result.arcs !== null && gauge.arcs.length > 0 && confirmed !== true;
        if (result.arcs !== null && !$scope.fillAsk.open) {
            gauge.arcs = result.arcs;
        }
    };
    // The speed and the clearance in the pilot's display units, when those are
    // not knots and feet already
    $scope.glideSpeedHint = function () {
        const kt = $scope.aircraft && $scope.aircraft.bestGlide ? $scope.aircraft.bestGlide.speedKt : null;
        const unit = $scope.aircraft && $scope.aircraft.units ? $scope.aircraft.units.speed : "";
        if (typeof kt !== "number" || !isFinite(kt) || /^kts?$/i.test(String(unit))) {
            return "";
        }
        const c = $scope.aircraft.units.speedConversionFromKmh || {};
        return " (" + Math.round(kt * 1.852 * (c.multiply ?? 1) + (c.sum ?? 0)) + " " + unit + ")";
    };
    $scope.glideClearanceHint = function () {
        const ft = $scope.aircraft && $scope.aircraft.bestGlide ? $scope.aircraft.bestGlide.clearanceAglFt : null;
        const unit = $scope.aircraft && $scope.aircraft.units ? String($scope.aircraft.units.altimeter || "") : "";
        if (typeof ft !== "number" || !isFinite(ft) || /^f(ee)?t$/i.test(unit)) {
            return "";
        }
        return " (" + Math.round(ft * 0.3048) + " m)";
    };

    function normalizeEms(db) {
        if (!Array.isArray(db.widgets)) {
            db.widgets = [];
        }
        db.widgets.forEach(function (widget) {
            if (!Array.isArray(widget.arcs)) {
                widget.arcs = [];
            }
            if (widget.displayInSidebar !== true) {
                widget.displayInSidebar = false;
            }
            if (widget.ceil === undefined || widget.ceil === null) {
                widget.ceil = 0;
            }
            if (widget.scale === undefined || widget.scale === null) {
                widget.scale = 1;
            }
            if (widget.source === undefined || widget.source === null) {
                widget.source = $scope.emsSources[0];
            }
            if ($scope.emsSources.indexOf(widget.source) < 0) {
                $scope.emsSources.push(widget.source);
            }
        });
        return db;
    }

    // Other plates read the aircraft profile from here on controller entry.
    function applyAircraftLive(db) {
        window.aircraftData = db;
        // The EMS dials carry the temperature unit that was picked, so a change
        // of unit has to redraw them (js/global.js emsApplyPilotUnits).
        var owner = emsOwnerScope();
        if (owner && typeof emsApplyPilotUnits === "function") {
            emsApplyPilotUnits(owner.EMS);
        }
    }

    // The scope that owns the EMS widgets the page and the sidebar draw:
    // MainCtrl, somewhere up from this addon.
    function emsOwnerScope() {
        var owner = $scope.$parent;
        while (owner && !Object.prototype.hasOwnProperty.call(owner, "EMS")) {
            owner = owner.$parent;
        }
        return owner;
    }

    // The EMS page and sidebar draw MainCtrl's $scope.EMS, which main.js filled
    // from ems.json on boot: refresh it the same way so the change shows
    // without a reload.
    function applyEmsLive(db) {
        var owner = emsOwnerScope();
        if (!owner || typeof createProgressiveTicksForRoundInstrument !== "function") {
            return;
        }
        var widgets = angular.copy(db.widgets);
        widgets.forEach(function (widget) {
            widget.speedTicks = createProgressiveTicksForRoundInstrument(widget.maxSpeed, widget.minSpeed,
                widget.endSpeedDegree, widget.startSpeedDegree, 9, widget.ceil, widget.scale);
            widget.arcs.forEach(function (arc) {
                arc.activeColor = arc.color;
            });
        });
        // The file is edited in degrees C; the dials are drawn in the pilot's unit.
        if (typeof emsApplyPilotUnits === "function") {
            emsApplyPilotUnits(widgets);
        }
        owner.EMS = widgets;
    }

    // Every plate the router knows, addons included, for the navigation and
    // direct key pickers; hashes a file names that are not routed are added on
    // load so the selects still show them.
    $scope.plates = $state.get().filter(function (s) {
        return s.name && s.url;
    }).map(function (s) {
        return { hash: "#" + s.url, name: s.name };
    }).sort(function (a, b) {
        return a.name == "home" ? -1 : b.name == "home" ? 1 : a.name.localeCompare(b.name);
    });

    function knownPlate(hash) {
        if (typeof hash !== "string" || hash.length == 0) {
            return;
        }
        if (!$scope.plates.some(function (p) { return p.hash == hash; })) {
            $scope.plates.push({ hash: hash, name: hash });
        }
    }

    $scope.plateName = function (hash) {
        const plate = $scope.plates.find(function (p) { return p.hash == hash; });
        return plate ? plate.name : hash;
    };

    // ---- stratux.conf sections: a section is a list of keys picked out of
    // /getSettings; Save posts the ones that changed, coerced to the type the
    // daemon asserts, and takes the daemon's answer (the full settings) as the
    // new truth, so what it normalized (upper-cased codes, ...) shows at once.
    function confType(key) {
        var found = "raw";
        Object.keys(SETTINGS_CONF_TYPES).forEach(function (type) {
            if (SETTINGS_CONF_TYPES[type].indexOf(key) >= 0) {
                found = type;
            }
        });
        return found;
    }

    function coerce(key, value) {
        switch (confType(key)) {
            case "bool":
                return value === true;
            case "int":
                return Math.round(Number(value)) || 0;
            case "float":
                return Number(value) || 0;
            case "string":
                return (value === undefined || value === null) ? "" : String(value);
            default:
                return value;
        }
    }

    // keys   what to read out of /getSettings and post back
    // opts   normalize(obj, db)        after the keys are copied in
    //        serialize(body, obj, saved)  last word on what is posted
    //        skip                      keys the form edits but never posts alone
    //        extraPosts(obj, saved)    bodies to post before the main one
    //        validate(obj)             why Save is blocked, or ""
    function confSection(keys, opts) {
        opts = opts || {};
        return {
            getUrl: URL_SETTINGS_GET, postUrl: URL_SETTINGS_SET, name: "stratux.conf",
            conf: true, keys: keys,
            normalize: function (db) {
                var obj = {};
                keys.forEach(function (key) {
                    obj[key] = coerce(key, angular.copy(db[key]));
                });
                if (opts.normalize) {
                    opts.normalize(obj, db);
                }
                return obj;
            },
            serialize: function (obj, saved) {
                var body = {};
                keys.forEach(function (key) {
                    if (opts.skip && opts.skip.indexOf(key) >= 0) {
                        return;
                    }
                    if (saved === null || saved === undefined || !angular.equals(obj[key], saved[key])) {
                        body[key] = coerce(key, obj[key]);
                    }
                });
                if (opts.serialize) {
                    opts.serialize(body, obj, saved);
                }
                return angular.toJson(body);
            },
            extraPosts: opts.extraPosts,
            // An input whose value fails its type or its min/max leaves the
            // model undefined (Angular's validators): posting that would write
            // a coerced 0, so block Save until the field reads back a number.
            validate: function (obj) {
                var bad = "";
                keys.forEach(function (key) {
                    const type = confType(key);
                    if (!bad && (type == "int" || type == "float") && !isFinite(obj[key])) {
                        bad = key;
                    }
                });
                if (bad !== "") {
                    return bad + ": not a number, or outside the allowed range.";
                }
                return opts.validate ? opts.validate(obj) : "";
            },
            applyLive: function () { }
        };
    }

    // ---- Autopilot: the home waypoint out of the daemon settings
    function normalizeAutopilot(db) {
        const home = db.Autopilot_HomeWaypoint || {};
        return {
            Autopilot_HomeWaypoint: {
                Lat: Number(home.Lat) || 0,
                Lon: Number(home.Lon) || 0,
                Ele: Math.round(Number(home.Ele) || 0),
                Cmt: typeof home.Cmt === "string" ? home.Cmt : "Home"
            }
        };
    }

    // /setSettings asserts the four fields and their types without checking
    // (managementinterface.go), so never post an empty input through.
    function serializeAutopilot(obj) {
        const home = obj.Autopilot_HomeWaypoint;
        return angular.toJson({
            Autopilot_HomeWaypoint: {
                Lat: Number(home.Lat) || 0,
                Lon: Number(home.Lon) || 0,
                Ele: Math.round(Number(home.Ele) || 0),
                Cmt: (home.Cmt || "Home").toString()
            }
        });
    }

    $scope.hasGpsFix = function () {
        return window.situation !== undefined && window.situation.GPSFixQuality > 0;
    };

    $scope.useCurrentPosition = function () {
        if (!$scope.hasGpsFix() || $scope.autopilot === null) {
            return;
        }
        const home = $scope.autopilot.Autopilot_HomeWaypoint;
        home.Lat = Number(window.situation.GPSLatitude.toFixed(6));
        home.Lon = Number(window.situation.GPSLongitude.toFixed(6));
        home.Ele = Math.round(window.situation.GPSAltitudeMSL); // already feet MSL
    };

    // ---- AHRS: the sensor board's forward axis (IMUMapping[0], see
    // makeOrientationQuaternion in main/sensors.go: +-1 X, +-2 Y, +-3 Z).
    $scope.imuAxes = [
        { value: -1, label: "-X toward nose (Stratux default)" },
        { value: 1, label: "+X toward nose" },
        { value: 2, label: "+Y toward nose (RY836AI)" },
        { value: -2, label: "-Y toward nose" },
        { value: 3, label: "+Z toward nose" },
        { value: -3, label: "-Z toward nose" }
    ];

    // ---- Magnetometer: MagAxisMappingX/Y/Z, a row per IMU axis. By hand each row is one
    // magnetometer axis; axes found by RB-01 may be turned by any angle, then the choices
    // read "as found" and a Save leaves the rows alone.
    $scope.magAxisChoices = [{ value: "", label: "as found" }].concat(["X", "Y", "Z"].reduce(function (list, a) {
        return list.concat([{ value: "+" + a, label: "+" + a }, { value: "-" + a, label: "\u2212" + a }]);
    }, []));
    $scope.magPage = $state.get("magnetometer") !== null;
    $scope.magChip = null; // /status Mag_Chip, once a second

    function magRow(axis) {
        return ["X", "Y", "Z"].map(function (a) { return axis.charAt(1) != a ? 0 : axis.charAt(0) == "-" ? -1 : 1; });
    }
    function magDeterminant(r) {
        return r[0][0] * (r[1][1] * r[2][2] - r[1][2] * r[2][1]) - r[0][1] * (r[1][0] * r[2][2] - r[1][2] * r[2][0]) +
            r[0][2] * (r[1][0] * r[2][1] - r[1][1] * r[2][0]);
    }
    // The stored rows as the daemon uses them (all zero: identity), or null
    function magRows(db) {
        const rows = ["X", "Y", "Z"].map(function (a) { return db ? db["MagAxisMapping" + a] : null; });
        if (!rows.every(function (r) { return Array.isArray(r) && r.length == 3 && r.every(isFinite); })) {
            return null;
        }
        return rows.every(function (r) { return r.every(function (v) { return v === 0; }); }) ? [[1, 0, 0], [0, 1, 0], [0, 0, 1]] : rows;
    }
    // The nearest right-angle axes and how many degrees the rows are turned from them
    function magNearest(rows) {
        let best = null;
        const choices = $scope.magAxisChoices.slice(1).map(function (c) { return c.value; });
        choices.forEach(function (x) { choices.forEach(function (y) { choices.forEach(function (z) {
            const m = [x, y, z].map(magRow);
            if (magDeterminant(m) != 1) {
                return;
            }
            let trace = 0;
            for (let i = 0; i < 9; i++) {
                trace += m[Math.floor(i / 3)][i % 3] * rows[Math.floor(i / 3)][i % 3];
            }
            if (best === null || trace > best.trace) {
                best = { axes: [x, y, z], trace: trace };
            }
        }); }); });
        best.degrees = Math.acos(Math.max(-1, Math.min(1, (best.trace - 1) / 2))) * 180 / Math.PI;
        return best;
    }
    function magAxesOf(db) {
        const rows = magRows(db);
        if (rows === null) {
            return ["", "", ""];
        }
        const near = magNearest(rows);
        return near.degrees < 0.5 ? near.axes : ["", "", ""];
    }
    $scope.magAxesText = function () {
        const rows = magRows($scope.conf);
        if (rows === null) {
            return "not known";
        }
        const from = { discovered: "found by RB-01", manual: "set by hand" }[$scope.conf.MagAxisMappingSource] || "never checked on this unit";
        if (Math.abs(magDeterminant(rows) - 1) > 0.01) {
            return "not usable, " + from + ": the compass takes +X +Y +Z";
        }
        const near = magNearest(rows);
        return near.axes.join(" ").replace(/-/g, "\u2212") + (near.degrees < 0.5 ? "" : " turned " + near.degrees.toFixed(0) + "\u00b0") + ", " + from;
    };
    $scope.magChipText = function () {
        return $scope.magChip === null ? "waiting for the status" : $scope.magChip || "none found";
    };
    $scope.magCalibrationText = function () {
        const m = $scope.conf ? $scope.conf.MagCalibration : null;
        if (!m) {
            return "not known";
        }
        if (!(m.MagMaxX > m.MagMinX && m.MagMaxY > m.MagMinY && m.MagMaxZ > m.MagMinZ)) {
            return "none: no magnetic heading";
        }
        const at = $scope.conf.MagCalibrated || {};
        const dated = typeof at.Time === "string" && at.Time > "2000";
        return (dated ? at.Time.slice(0, 16).replace("T", " ") + " UTC" + (at.TimeFromGPS ? "" : " (clock not set by GPS)") : "stored, no date") +
            (m.AutoCal || m.Calibrating ? ", AUTOCAL on" : "");
    };
    $scope.magOffsetText = function () {
        const m = $scope.conf ? $scope.conf.MagCalibration : null;
        return m && isFinite(m.Offset) ? m.Offset + "\u00b0" : "not known";
    };

    // Two numbers separated by a space, as the web UI's gLimitsInput validates.
    const RE_GLIMITS = /^([-+]?[0-9]*\.?[0-9]+( [-+]?[0-9]*\.?[0-9]+)*|)$/;

    // The attitude source priority (AttitudeSourcePriority, main/attitudesource.go): the
    // form edits six slots, the post sends the list without the empty ones. Each serial
    // device is a source of its own, SERIAL:<device> (main/remotesensor.go): the devices
    // offered are those the daemon reads (/status RemoteSensors), those configured here,
    // and those already in the list.
    // AttitudeSerialInBaud bounds, as handleSettingsSetRequest
    const ATTITUDE_SERIAL_BAUD_MIN = 1200;
    const ATTITUDE_SERIAL_BAUD_MAX = 4000000;
    const ATTITUDE_SLOTS = 6;
    const ATTITUDE_BASE_SOURCES = [
        { value: "", label: "None" },
        { value: "INTERNAL", label: "Internal IMU" },
        { value: "NETWORK", label: "Network (EFIS)" },
        { value: "RB-SERIAL", label: "RB-02 serial" }
    ];
    const SERIAL_PREFIX = "SERIAL:";
    $scope.attitudeSources = ATTITUDE_BASE_SOURCES.slice();
    $scope.attitudeSlots = [];
    for (let i = 0; i < ATTITUDE_SLOTS; i++) {
        $scope.attitudeSlots.push(i);
    }
    $scope.slotLabel = function (slot) {
        return ["1st", "2nd", "3rd"][slot] || (slot + 1) + "th";
    };
    $scope.remoteSensors = []; // /status RemoteSensors, once a second
    $scope.airspeedSource = "";

    function knownSource(name) {
        return typeof name == "string" && (name.indexOf(SERIAL_PREFIX) == 0 ||
            ATTITUDE_BASE_SOURCES.some(function (s) { return s.value == name; }));
    }

    // The choices of the slots: the base sources, then one per serial device.
    function refreshAttitudeSources() {
        const devices = [];
        const add = function (dev) {
            if (typeof dev == "string" && dev.indexOf("/") == 0 && devices.indexOf(dev) < 0) {
                devices.push(dev);
            }
        };
        $scope.remoteSensors.forEach(function (r) { add(r.Device); });
        if ($scope.ahrs) {
            (Array.isArray($scope.ahrs.RemoteSensorDevices) ? $scope.ahrs.RemoteSensorDevices : []).forEach(function (d) { add(d.Device); });
            (Array.isArray($scope.ahrs.AttitudeSourcePriority) ? $scope.ahrs.AttitudeSourcePriority : []).forEach(function (name) {
                if (typeof name == "string" && name.indexOf(SERIAL_PREFIX) == 0) {
                    add(name.slice(SERIAL_PREFIX.length));
                }
            });
        }
        const sources = ATTITUDE_BASE_SOURCES.concat(devices.map(function (dev) {
            return { value: SERIAL_PREFIX + dev, label: "Device " + dev };
        }));
        if (!angular.equals(sources, $scope.attitudeSources)) {
            $scope.attitudeSources = sources;
        }
    }

    function attitudeSlots(list) {
        const slots = [];
        for (let i = 0; i < ATTITUDE_SLOTS; i++) {
            slots.push("");
        }
        (Array.isArray(list) ? list : []).forEach(function (name) {
            const free = slots.indexOf("");
            if (free >= 0 && slots.indexOf(name) < 0 && knownSource(name)) {
                slots[free] = name;
            }
        });
        if (slots.indexOf("") == 0) {
            slots[0] = "INTERNAL"; // the daemon's default
        }
        return slots;
    }

    // The serial inputs, live: what each sends now (letters H horizon, L load and slip,
    // T turn rate, M magnetic heading, B barometer, A airspeed, O outside air
    // temperature), from the /status websocket (servicestatus.js).
    function onStatus(ev) {
        const st = ev.detail || {};
        $scope.$applyAsync(function () {
            $scope.remoteSensors = Array.isArray(st.RemoteSensors) ? st.RemoteSensors : [];
            $scope.airspeedSource = st.Airspeed_Source || "";
            $scope.knobs = Array.isArray(st.ControlDevices) ? st.ControlDevices : [];
            $scope.gpsBackup = { device: st.GPS_Backup_Device || "", ready: st.GPS_Backup_Ready === true,
                used: st.GPS_Source == "RB-SERIAL" };
            $scope.magChip = typeof st.Mag_Chip === "string" ? st.Mag_Chip : null;
            refreshAttitudeSources();
        });
    }
    addEventListener("StatusUpdated", onStatus);
    // A device typed in Remote Sensors becomes a choice of the slots at once.
    $scope.$watch("ahrs.RemoteSensorDevices", refreshAttitudeSources, true);
    $scope.$watch("ahrs.AttitudeSourcePriority", refreshAttitudeSources, true);
    $scope.$on("$destroy", function () {
        removeEventListener("StatusUpdated", onStatus);
    });
    $scope.remoteSensorAge = function (r) {
        return r.AgeMs < 0 ? "never" : (r.AgeMs / 1000).toFixed(1) + " s";
    };
    // The GNSS backup as the daemon has it now (main/gpsbackup.go), not the unsaved switch.
    $scope.gpsBackupState = function () {
        const b = $scope.gpsBackup;
        if (!b || b.device == "") {
            return "position from the remote device when the own GPS has no fix";
        }
        return b.device + ": " + (b.used ? "in use now" : b.ready ? "ready" : "not ready, no 3D fix from it");
    };
    $scope.addRemoteSensor = function () {
        $scope.ahrs.RemoteSensorDevices.push({ Device: "", Baud: 115200 });
    };
    $scope.removeRemoteSensor = function (i) {
        $scope.ahrs.RemoteSensorDevices.splice(i, 1);
    };

    // ---- Knobs and RB-12 (main/controlport.go). The names of the USB ports are asked for when
    // the pilot adds one: those in /dev/serial/by-id stay the same in another socket.
    $scope.knobs = [];       // /status ControlDevices, once a second
    $scope.serialPorts = [];
    $scope.addKnob = function () {
        $scope.ahrs.ControlSerialDevices.push({ Device: "", Baud: 115200 });
        $http.get(URL_DEVICES + "/ports").then(function (response) {
            $scope.serialPorts = Array.isArray(response.data) ? response.data : [];
        }, function () { });
    };
    $scope.removeKnob = function (i) {
        $scope.ahrs.ControlSerialDevices.splice(i, 1);
    };
    $scope.knobState = function (knob) {
        const s = $scope.knobs.find(function (k) { return k.Device == String(knob.Device || "").trim(); });
        if (!s) {
            return "device, baud";
        }
        if (s.Opened) {
            return s.AgeMs < 0 ? "open, nothing heard yet: turn it" : "open, last heard " + (s.AgeMs / 1000).toFixed(0) + " s ago";
        }
        return s.UsedBy ? "not opened, port used by: " + s.UsedBy : "not plugged in";
    };

    // ---- Connected Devices: what each serial port's device says it is, GET /devices. A
    // daemon without it, or no answer, leaves the list empty and the panel hidden.
    $scope.serialDevices = [];
    var devicesBusy = false;
    $scope.deviceProduct = function (product) {
        return "RB-" + (product < 10 ? "0" : "") + product;
    };
    function readDevices() {
        if ($scope.section != "ahrs" || devicesBusy) {
            return;
        }
        devicesBusy = true;
        $http.get(URL_DEVICES, { params: { "_": Date.now() }, timeout: DEVICES_POLL_MS }).then(function (response) {
            $scope.serialDevices = Array.isArray(response.data) ? response.data : [];
        }, function () {
            $scope.serialDevices = [];
        }).finally(function () {
            devicesBusy = false;
        });
    }
    const devicesTimer = $interval(readDevices, DEVICES_POLL_MS);
    $scope.$on("$destroy", function () {
        $interval.cancel(devicesTimer);
    });

    // The serial output ports set to parse $RBATT (InputProtocol 1): the other input of
    // RB-02 serial, in place of the RB-02 device (attitudeSerialInputs,
    // main/attitudesource.go). Taken from the Receiver section as saved, i.e. as the daemon
    // has them, not from unsaved edits there.
    function rbattSerialOutputs() {
        const saved = $scope.state.receiver ? $scope.state.receiver.saved : null;
        if (!saved || !Array.isArray(saved.SerialOutputs)) {
            return [];
        }
        return saved.SerialOutputs.filter(function (out) {
            return Number(out.InputProtocol) == 1;
        }).map(function (out) { return out.DeviceString; });
    }
    $scope.rbattSerialOutputs = rbattSerialOutputs;

    // The comparison thresholds and their defaults, as quorumSettings in main/quorumsettings.go
    const QUORUM_DEFAULTS = {
        Quorum_PitchDeg: 5, Quorum_RollDeg: 6, Quorum_HeadingDeg: 6, Quorum_AltitudeFt: 200,
        Quorum_AirspeedKt: 10, Quorum_AirspeedMinKt: 35, Quorum_SetSec: 2, Quorum_ClearSec: 5
    };
    const QUORUM_KEYS = Object.keys(QUORUM_DEFAULTS);

    // The installation offset of each source (Quorum_Offsets): the form has a row for every
    // source of the priority list, the post only those with a value. Limits as
    // validQuorumOffsets in main/quorumsettings.go, which refuses the whole list beyond them.
    $scope.offsetFields = [
        { key: "Pitch", label: "Pitch \u00b0", max: 30 }, { key: "Roll", label: "Roll \u00b0", max: 30 },
        { key: "Heading", label: "Heading \u00b0", max: 180 }, { key: "AltitudeFt", label: "Altitude ft", max: 2000 },
        { key: "AirspeedKt", label: "Airspeed kt", max: 50 }
    ];
    function offsetIsSet(o) {
        return $scope.offsetFields.some(function (f) { return o[f.key] !== 0 && o[f.key] !== null; });
    }
    function offsetRow(source) {
        return { Source: source, Roll: 0, Pitch: 0, Heading: 0, AltitudeFt: 0, AirspeedKt: 0 };
    }
    function offsetRows(list, priority) {
        const rows = [];
        priority.concat(list.filter(offsetIsSet).map(function (o) { return o.Source; })).forEach(function (name) {
            if (name != "" && !rows.some(function (o) { return o.Source == name; })) {
                rows.push(list.find(function (o) { return o.Source == name; }) || offsetRow(name));
            }
        });
        return rows;
    }
    function offsetsPosted(list) {
        return list.filter(offsetIsSet).map(function (o) {
            const out = { Source: o.Source };
            $scope.offsetFields.forEach(function (f) { out[f.key] = Number(o[f.key]) || 0; });
            return out;
        });
    }
    $scope.sourceLabel = function (name) {
        const known = $scope.attitudeSources.find(function (s) { return s.value == name; });
        return known ? known.label : name;
    };
    $scope.offsetMeasure = { reference: "", picked: false, busy: false, lines: [] };
    $scope.$watch("ahrs.AttitudeSourcePriority", function (priority) {
        if (!Array.isArray(priority)) {
            return;
        }
        const rows = offsetRows($scope.ahrs.Quorum_Offsets, priority);
        if (!angular.equals(rows, $scope.ahrs.Quorum_Offsets)) {
            $scope.ahrs.Quorum_Offsets = rows;
        }
        // The EFIS when listed, until the pilot picks another
        if (!$scope.offsetMeasure.picked || !rows.some(function (o) { return o.Source == $scope.offsetMeasure.reference; })) {
            const efis = rows.some(function (o) { return o.Source == "NETWORK"; });
            $scope.offsetMeasure.reference = efis ? "NETWORK" : rows.length > 0 ? rows[0].Source : "";
        }
    }, true);
    $scope.measureOffsets = function () {
        const m = $scope.offsetMeasure;
        if (m.busy) {
            return;
        }
        m.busy = true;
        m.lines = ["Reading the flight log\u2026"];
        $http.get(URL_QUORUM_OFFSETS, { params: { reference: m.reference, "_": Date.now() } }).then(function (response) {
            const got = angular.fromJson(response.data);
            const sources = got.Sources || [];
            m.busy = false;
            m.lines = [(sources.length > 0 ? "Filled from " : "Nothing usable in ") + got.Log + (sources.length > 0 ? ", not saved yet:" : ":")];
            const rows = $scope.ahrs.Quorum_Offsets;
            const row = function (source) {
                let o = rows.find(function (r) { return r.Source == source; });
                if (!o) {
                    o = offsetRow(source);
                    rows.push(o);
                }
                return o;
            };
            sources.forEach(function (s) {
                $scope.offsetFields.forEach(function (f) {
                    if (typeof s[f.key] == "number") {
                        row(s.Source)[f.key] = s[f.key];
                        row(got.Reference)[f.key] = 0; // the others were measured against it as it reads
                    }
                });
                m.lines.push($scope.sourceLabel(s.Source) + ": " + Math.round(s.Samples / 60) + " min of level flight");
            });
            (got.Refused || []).forEach(function (why) { m.lines.push("Left out, " + why); });
        }, function (response) {
            m.busy = false;
            m.lines = ["Not measured: " + (typeof response.data === "string" && response.data.trim() !== "" ?
                response.data.trim() : "HTTP " + response.status) + "."];
        });
    };

    const SERIAL_LISTS = ["RemoteSensorDevices", "ControlSerialDevices"];
    const ahrsSection = confSection(["IMUMapping", "GLimits", "AltitudeOffset",
        "AttitudeSourcePriority", "AttitudeSerialInDevice", "AttitudeSerialInBaud",
        "RemoteSensorDevices", "ControlSerialDevices", "GPS_Backup_RBSerial", "GPS_Backup_StartDelaySec", "Quorum_Offsets"].concat(QUORUM_KEYS), {
        normalize: function (obj, db) {
            obj.MagAxes = magAxesOf(db);
            obj.MagAxesFound = obj.MagAxes[0] == ""; // turned: not one of the choices
            var forward = Array.isArray(obj.IMUMapping) ? parseInt(obj.IMUMapping[0]) : 0;
            if (isNaN(forward) || forward == 0 || forward < -3 || forward > 3) {
                forward = -1; // what the daemon assumes when unset
            }
            obj.IMUMapping = [forward, 0];
            obj.AttitudeSourcePriority = attitudeSlots(obj.AttitudeSourcePriority);
            if (!(obj.AttitudeSerialInBaud > 0)) {
                obj.AttitudeSerialInBaud = 115200; // what the daemon assumes when unset
            }
            if (db.GPS_Backup_StartDelaySec === undefined) {
                obj.GPS_Backup_StartDelaySec = 10; // a daemon older than the page
            }
            QUORUM_KEYS.forEach(function (key) {
                if (!(obj[key] > 0)) {
                    obj[key] = QUORUM_DEFAULTS[key]; // what the daemon assumes when unset
                }
            });
            SERIAL_LISTS.forEach(function (key) {
                obj[key] = (Array.isArray(obj[key]) ? obj[key] : []).map(function (d) {
                    return { Device: String(d.Device || ""), Baud: d.Baud > 0 ? Number(d.Baud) : 115200 };
                });
            });
            obj.Quorum_Offsets = offsetRows((Array.isArray(obj.Quorum_Offsets) ? obj.Quorum_Offsets : []).map(function (o) {
                const row = offsetRow(o.Source);
                $scope.offsetFields.forEach(function (f) { row[f.key] = Number(o[f.key]) || 0; });
                return row;
            }), obj.AttitudeSourcePriority);
        },
        serialize: function (body, obj, saved) {
            if (obj.MagAxes[0] != "" && !(saved && angular.equals(obj.MagAxes, saved.MagAxes))) {
                ["X", "Y", "Z"].forEach(function (a, i) { body["MagAxisMapping" + a] = magRow(obj.MagAxes[i]); });
            }
            if (body.Quorum_Offsets !== undefined) {
                body.Quorum_Offsets = offsetsPosted(obj.Quorum_Offsets);
                if (saved && angular.equals(body.Quorum_Offsets, offsetsPosted(saved.Quorum_Offsets))) {
                    delete body.Quorum_Offsets; // only the rows changed, with the priority list
                }
            }
            if (body.AttitudeSourcePriority !== undefined) {
                body.AttitudeSourcePriority = obj.AttitudeSourcePriority.filter(function (name) { return name != ""; });
            }
            SERIAL_LISTS.forEach(function (key) {
                if (body[key] !== undefined) {
                    body[key] = obj[key].map(function (d) {
                        return { Device: d.Device.trim(), Baud: Number(d.Baud) };
                    }).filter(function (d) { return d.Device != ""; });
                }
            });
        },
        validate: function (obj) {
            if (!RE_GLIMITS.test(obj.GLimits)) {
                return "G limits: numbers separated by a space, e.g. -1.76 4.4";
            }
            const unset = obj.MagAxes.filter(function (a) { return a == ""; }).length;
            if (unset > 0 && !(unset == 3 && obj.MagAxesFound)) {
                return "Magnetometer: choose an axis for all three.";
            }
            if (unset == 0) {
                const det = magDeterminant(obj.MagAxes.map(magRow));
                if (det == 0) {
                    return "Magnetometer: an axis is used twice.";
                }
                if (det < 0) {
                    return "Magnetometer: these axes are a mirror image, which no board can be. One sign is wrong.";
                }
            }
            const named = obj.AttitudeSourcePriority.filter(function (name) { return name != ""; });
            if (named.length == 0) {
                return "Attitude sources: choose at least one.";
            }
            if (named.some(function (name, i) { return named.indexOf(name) != i; })) {
                return "Attitude sources: a source can only be listed once.";
            }
            const device = obj.AttitudeSerialInDevice.trim();
            const ports = rbattSerialOutputs();
            const remote = obj.RemoteSensorDevices.filter(function (d) { return d.Device.trim() != ""; });
            if (named.indexOf("RB-SERIAL") >= 0 && device == "" && ports.length == 0 && remote.length == 0) {
                return "Attitude sources: RB-02 serial needs an input: its device, e.g. /dev/ttyACM2, " +
                    "or a serial output set to Input: $RBATT (Receiver).";
            }
            if (device != "" && ports.indexOf(device) >= 0) {
                return "RB-02 device: " + device + " is already read as the $RBATT input of a serial output; leave the device empty.";
            }
            if (obj.AttitudeSerialInBaud < ATTITUDE_SERIAL_BAUD_MIN || obj.AttitudeSerialInBaud > ATTITUDE_SERIAL_BAUD_MAX) {
                return "RB-02 baud: " + ATTITUDE_SERIAL_BAUD_MIN + " to " + ATTITUDE_SERIAL_BAUD_MAX + ".";
            }
            for (let i = 0; i < remote.length; i++) {
                const d = remote[i];
                if (d.Device.trim().indexOf("/") != 0) {
                    return "Remote sensor devices: " + d.Device + " is not a device path, e.g. /dev/ttyACM3.";
                }
                if (!(d.Baud >= ATTITUDE_SERIAL_BAUD_MIN && d.Baud <= ATTITUDE_SERIAL_BAUD_MAX)) {
                    return "Remote sensor devices: baud " + ATTITUDE_SERIAL_BAUD_MIN + " to " + ATTITUDE_SERIAL_BAUD_MAX + ".";
                }
                if (remote.some(function (o, j) { return j < i && o.Device.trim() == d.Device.trim(); })) {
                    return "Remote sensor devices: " + d.Device + " is listed twice.";
                }
                if (ports.indexOf(d.Device.trim()) >= 0) {
                    return "Remote sensor devices: " + d.Device + " is already read as the $RBATT input of a serial output.";
                }
            }
            const knobs = obj.ControlSerialDevices.filter(function (d) { return d.Device.trim() != ""; });
            for (let i = 0; i < knobs.length; i++) {
                const name = knobs[i].Device.trim();
                const same = function (d) { return d.Device.trim() == name; };
                if (name.indexOf("/") != 0) {
                    return "Knobs: " + name + " is not a device path, e.g. /dev/ttyACM3.";
                }
                if (!(knobs[i].Baud >= ATTITUDE_SERIAL_BAUD_MIN && knobs[i].Baud <= ATTITUDE_SERIAL_BAUD_MAX)) {
                    return "Knobs: baud " + ATTITUDE_SERIAL_BAUD_MIN + " to " + ATTITUDE_SERIAL_BAUD_MAX + ".";
                }
                if (knobs.findIndex(same) != i) {
                    return "Knobs: " + name + " is listed twice.";
                }
                // The daemon compares the real ports too, and says so in the row (knobState)
                if (name == device || remote.some(same) || ports.indexOf(name) >= 0) {
                    return "Knobs: " + name + " is already read as a sensor.";
                }
            }
            for (const o of obj.Quorum_Offsets) {
                for (const f of $scope.offsetFields) {
                    if (o[f.key] === undefined) { // Angular's min and max
                        return "Installation offsets: " + $scope.sourceLabel(o.Source) + ", " + f.label + ": within \u00b1" + f.max + ".";
                    }
                }
            }
            for (let i = 0; i < QUORUM_KEYS.length; i++) {
                if (!(obj[QUORUM_KEYS[i]] > 0)) {
                    return "Sensor comparison: " + QUORUM_KEYS[i] + " must be more than 0.";
                }
            }
            return "";
        }
    });

    // ---- Receiver: ownship, traffic and the serial outputs
    $scope.dump1090Gains = [0.9, 1.4, 2.7, 3.7, 7.7, 8.7, 12.5, 14.4, 15.7, 16.6, 19.7, 20.7, 22.9, 25.4,
        28.0, 29.7, 32.8, 33.8, 36.4, 37.2, 38.6, 40.2, 42.1, 43.4, 43.9, 44.5, 48.0, 49.6];
    $scope.serialBauds = [1200, 4800, 9600, 19200, 38400, 57200, 115200];
    // What a serial output port parses from what it receives (InputProtocol).
    $scope.serialInputProtocols = [
        { value: 0, label: "Input: none" },
        { value: 1, label: "Input: $RBATT (sensor data and messages)" },
        { value: 2, label: "Input: messages only (displays)" }
    ];
    $scope.serialCapabilities = [
        { value: 0, label: "Disabled" },
        { value: 1, label: "GDL90" },
        { value: 2, label: "AHRS FFSIM" },
        { value: 4, label: "AHRS GDL90" },
        { value: 8, label: "FLARM NMEA (default)" },
        { value: 64, label: "FLARM NMEA 9600 (no RB slave sentences)" },
        { value: 16, label: "FFSIM" }
    ];

    const RE_HEX_CODES = /^$|^([0-9A-Fa-f]{6},?)*$/;
    const RE_WATCHLIST = /^([A-Za-z0-9]{4}( [A-Za-z0-9]{4})*|)$/;

    const receiverSection = confSection([
        "OwnshipModeS", "WatchList", "PPM", "Dump1090Gain", "EstimateBearinglessDist", "DisplayTrafficSource",
        "SerialOutputs"
    ], {
        skip: ["SerialOutputs"],
        normalize: function (obj, db) {
            // The daemon keeps the outputs in a map keyed by device; edit them
            // as a list, in a stable order so a save can diff them.
            obj.SerialOutputs = [];
            if (db.SerialOutputs !== undefined && db.SerialOutputs !== null) {
                Object.keys(db.SerialOutputs).sort().forEach(function (dev) {
                    const out = db.SerialOutputs[dev];
                    obj.SerialOutputs.push({
                        DeviceString: out.DeviceString || dev,
                        Baud: Number(out.Baud) || 38400,
                        Capability: Number(out.Capability) || 0,
                        DumpFile: out.DumpFile || "",
                        InputProtocol: Number(out.InputProtocol) || 0
                    });
                });
            }
            obj.OwnshipModeS = obj.OwnshipModeS.toUpperCase();
            obj.WatchList = obj.WatchList.toUpperCase();
            if ($scope.dump1090Gains.indexOf(obj.Dump1090Gain) < 0) {
                $scope.dump1090Gains.push(obj.Dump1090Gain);
                $scope.dump1090Gains.sort(function (a, b) { return a - b; });
            }
        },
        serialize: function (body) {
            // The daemon upper-cases these itself; do it here too so the value
            // that was compared against the file is the value that was posted.
            if (body.OwnshipModeS !== undefined) {
                body.OwnshipModeS = body.OwnshipModeS.toUpperCase();
            }
            if (body.WatchList !== undefined) {
                body.WatchList = body.WatchList.toUpperCase();
            }
        },
        // /setSettings takes one serial port per request, as "SerialOutput";
        // only the ports the daemon listed are ever posted (posting an unknown
        // device panics the handler on a daemon with no serial outputs).
        extraPosts: function (obj, saved) {
            var posts = [];
            obj.SerialOutputs.forEach(function (out, index) {
                const before = (saved && saved.SerialOutputs) ? saved.SerialOutputs[index] : null;
                if (before === null || before === undefined || !angular.equals(out, before)) {
                    posts.push(angular.toJson({ SerialOutput: {
                        DeviceString: out.DeviceString,
                        Baud: Number(out.Baud),
                        Capability: Number(out.Capability),
                        DumpFile: out.DumpFile.trim(),
                        InputProtocol: Number(out.InputProtocol)
                    } }));
                }
            });
            return posts;
        },
        validate: function (obj) {
            if (!RE_HEX_CODES.test(obj.OwnshipModeS)) {
                return "Ownship codes: 6 hex digits each, comma separated.";
            }
            if (!RE_WATCHLIST.test(obj.WatchList)) {
                return "Watch list: 4 character identifiers separated by spaces.";
            }
            // The daemon refuses a relative path (dump off), so ask for a full one here.
            const badDump = obj.SerialOutputs.find(function (out) {
                const path = out.DumpFile.trim();
                return path !== "" && path.charAt(0) !== "/";
            });
            if (badDump !== undefined) {
                return badDump.DeviceString + " dump file: a full path starting with /, or empty for off.";
            }
            return "";
        }
    });

    // ---- Hardware: the receivers, sensors and features the daemon runs
    const hardwareSection = confSection([
        "GPS_Enabled", "UAT_Enabled", "ES_Enabled", "OGN_Enabled", "AIS_Enabled", "APRS_Enabled",
        "IMU_Sensor_Enabled", "BMP_Sensor_Enabled", "MS4525DO_Enabled", "AirspeedScale", "AirspeedZeroOffset",
        "PWMDutyMin", "Ping_Enabled", "Pong_Enabled",
        "OGNI2CTXEnabled", "Camera_Enabled", "Audio_Enabled", "Alerts_Tts", "Autopilot_Enabled", "AutopilotUdp_Enabled",
        "AutopilotUdp_Port", "Keypad_Enabled", "Radio_Enabled", "EMS_Enabled", "SwitchBoard_Enabled",
        "Terrain_Enabled", "Terrain_Alerts_Enabled", "Terrain_Alerts_MinSpeedKmh", "Projection_Minutes",
        "Callouts_Enabled", "Callouts_SpeedSource"
    ], {
        // The zero offset is measured by the daemon (Zero Airspeed below), never typed
        skip: ["AirspeedZeroOffset"],
        normalize: function (obj, db) {
            // A daemon older than the setting has no AirspeedScale: it means 1
            if (!(Number(db.AirspeedScale) > 0)) {
                obj.AirspeedScale = 1;
            }
            // Nor the projected path: 1 minute
            if (db.Projection_Minutes === undefined) {
                obj.Projection_Minutes = 1;
            }
            // Nor the callouts: on, on the IAS, as the daemon's defaults
            if (db.Callouts_Enabled === undefined) {
                obj.Callouts_Enabled = true;
            }
            if (CALLOUTS_SPEED_SOURCES.indexOf(db.Callouts_SpeedSource) < 0) {
                obj.Callouts_SpeedSource = "IAS";
            }
        },
        validate: function (obj) {
            // The daemon refuses a factor outside this range (validAirspeedScale, main/airspeed.go)
            if (obj.AirspeedScale < AIRSPEED_SCALE_MIN || obj.AirspeedScale > AIRSPEED_SCALE_MAX) {
                return "Airspeed scale: " + AIRSPEED_SCALE_MIN + " to " + AIRSPEED_SCALE_MAX + " (1 = no correction).";
            }
            if (obj.PWMDutyMin < 0 || obj.PWMDutyMin > 100) {
                return "Minimum fan duty cycle: 0 to 100 %.";
            }
            if (obj.AutopilotUdp_Port < 1 || obj.AutopilotUdp_Port > 65535) {
                return "Autopilot UDP port: 1 to 65535.";
            }
            // The daemon refuses a speed outside 0..500 km/h (managementinterface.go)
            if (obj.Terrain_Alerts_MinSpeedKmh < 0 || obj.Terrain_Alerts_MinSpeedKmh > TERRAIN_MIN_SPEED_MAX_KMH) {
                return "Terrain minimum ground speed: 0 to " + TERRAIN_MIN_SPEED_MAX_KMH + " km/h (0 = 45 kt).";
            }
            if (!(Number.isInteger(obj.Projection_Minutes) && obj.Projection_Minutes >= 0 && obj.Projection_Minutes <= PROJECTION_MINUTES_MAX)) {
                return "Projected path: 0 to " + PROJECTION_MINUTES_MAX + " whole minutes (0 = none).";
            }
            if (CALLOUTS_SPEED_SOURCES.indexOf(obj.Callouts_SpeedSource) < 0) {
                return "Callout speed: IAS, IAS then GPS, or GPS.";
            }
            return "";
        }
    });

    // ---- Zero Airspeed: POST /calibrateAirspeed averages 2 s of pitot pressure
    // into AirspeedZeroOffset (main/airspeed.go); the daemon refuses it (409) with
    // no sensor or while the GPS says the aircraft moves. The new offset is read
    // back once the 2 s are over and taken as saved, so the page stays unmodified.
    $scope.airspeedZero = { status: "", message: "" };
    $scope.zeroAirspeed = function () {
        if ($scope.airspeedZero.status == "zeroing") {
            return;
        }
        $scope.airspeedZero = { status: "zeroing", message: "Zeroing: keep the aircraft still…" };
        $http.post(URL_CALIBRATE_AIRSPEED, "").then(function () {
            return $timeout(function () {}, AIRSPEED_ZERO_WAIT_MS).then(function () {
                return $http.get(URL_SETTINGS_GET, { params: { "_": Date.now() } });
            });
        }).then(function (response) {
            const db = angular.fromJson(response.data) || {};
            const offset = Number(db.AirspeedZeroOffset) || 0;
            if ($scope.hardware) {
                $scope.hardware.AirspeedZeroOffset = offset;
            }
            if ($scope.state.hardware && $scope.state.hardware.saved) {
                $scope.state.hardware.saved.AirspeedZeroOffset = offset;
            }
            $scope.airspeedZero = { status: "done", message: "Zeroed: offset " + offset.toFixed(1) + " Pa." };
        }, function (response) {
            const reason = typeof response.data === "string" && response.data.trim() !== "" ?
                response.data.trim() : "HTTP " + response.status;
            $scope.airspeedZero = { status: "error", message: "Zero failed: " + reason + "." };
        });
    };

    // ---- Attitude Trim: POST /trimAHRS turns the cage by one step and answers the
    // total since the last cage; the daemon refuses it (409) unless on the ground.
    $scope.trimAxes = [{ key: "Pitch", index: 0, label: "Pitch" }, { key: "Roll", index: 1, label: "Roll" }];
    $scope.trimSteps = [{ deg: -1, label: "\u22121" }, { deg: -0.1, label: "\u22120.1" },
        { deg: 0.1, label: "+0.1" }, { deg: 1, label: "+1" }];
    $scope.ahrsTrim = { busy: false, message: "", total: null };
    let trimSituation = null, trimSituationAt = 0;

    function trimDegrees(v) {
        return (v > 0 ? "+" : v < 0 ? "\u2212" : "") + Math.abs(v).toFixed(1) + "\u00b0";
    }
    $scope.trimShown = function (axis) {
        const v = trimSituation === null ? NaN : Number(trimSituation["AHRS" + axis.key]);
        return Math.abs(v) <= 180 ? trimDegrees(v) : "\u2013";
    };
    $scope.trimTotal = function (axis) {
        const saved = $scope.conf && Array.isArray($scope.conf.AHRSTrim) ? $scope.conf.AHRSTrim[axis.index] : 0;
        return trimDegrees($scope.ahrsTrim.total ? $scope.ahrsTrim.total[axis.key] : Number(saved) || 0);
    };
    $scope.trimOtherSource = function () {
        const source = trimSituation === null ? "" : trimSituation.AHRSSource;
        return source && source !== "INTERNAL" ? source : "";
    };
    $scope.trimAHRS = function (axis, deg) {
        if ($scope.ahrsTrim.busy) {
            return;
        }
        $scope.ahrsTrim.busy = true;
        $http.post(URL_TRIM_AHRS + "?" + axis.key.toLowerCase() + "=" + deg, "").then(function (response) {
            $scope.ahrsTrim = { busy: false, message: "", total: angular.fromJson(response.data) };
        }, function (response) {
            const reason = typeof response.data === "string" && response.data.trim() !== "" ?
                response.data.trim() : "HTTP " + response.status;
            $scope.ahrsTrim.busy = false;
            $scope.ahrsTrim.message = "Not trimmed: " + reason + ".";
        });
    };
    // The attitude beside the buttons, twice a second and only while they are shown.
    function trimSituationUpdated(event) {
        if ($scope.section == "ahrs" && Date.now() - trimSituationAt >= 500) {
            trimSituationAt = Date.now();
            trimSituation = event.detail;
            $scope.$evalAsync();
        }
    }
    addEventListener("SituationUpdated", trimSituationUpdated);
    $scope.$on("$destroy", function () {
        removeEventListener("SituationUpdated", trimSituationUpdated);
    });

    // ---- Navigation: one plate list per display shape
    $scope.displayShape = typeof whichKeywordIsForThisDisplay === "function" ? whichKeywordIsForThisDisplay() : "";
    $scope.navigationLists = [
        { key: "navigationSort", label: "Default" },
        { key: "navigationSortSquare", label: "Square" },
        { key: "navigationSortLandscape", label: "Landscape" },
        { key: "navigationSortPortrait", label: "Portrait" }
    ];
    function normalizeNavigation(db) {
        $scope.navigationLists.forEach(function (list) {
            if (db[list.key] === undefined || db[list.key] === null) {
                db[list.key] = [];
            }
            if (Array.isArray(db[list.key])) {
                db[list.key].forEach(knownPlate);
            }
        });
        // Open on the list this display actually uses
        if ($scope.displayShape && Array.isArray(db["navigationSort" + $scope.displayShape])) {
            $scope.edit.navigationList = "navigationSort" + $scope.displayShape;
        }
        return db;
    }

    // What the keys walk while navigation.json is empty or broken (#241), for every shape, so that Save repairs the file
    function builtInNavigation() {
        const db = {};
        $scope.navigationLists.forEach(function (list) {
            db[list.key] = angular.copy(KEYPAD_NAVIGATION_DEFAULT);
        });
        return db;
    }

    $scope.navigationEntries = function () {
        if ($scope.navigation === null) {
            return null;
        }
        const list = $scope.navigation[$scope.edit.navigationList];
        return Array.isArray(list) ? list : null;
    };

    $scope.navigationListLabel = function () {
        const list = $scope.navigationLists.find(function (l) { return l.key == $scope.edit.navigationList; });
        return (list ? list.label : $scope.edit.navigationList) + (list && list.label == $scope.displayShape ? " (this display)" : "");
    };

    $scope.addNavigation = function () {
        const entries = $scope.navigationEntries();
        if (entries === null || !$scope.edit.navigationAdd) {
            return;
        }
        entries.push($scope.edit.navigationAdd);
    };

    $scope.moveNavigation = function (index, delta) {
        const entries = $scope.navigationEntries();
        const to = index + delta;
        if (entries === null || to < 0 || to >= entries.length) {
            return;
        }
        entries[index] = entries.splice(to, 1, entries[index])[0];
    };

    $scope.removeNavigation = function (index) {
        const entries = $scope.navigationEntries();
        if (entries !== null) {
            entries.splice(index, 1);
        }
    };

    // The knob service keeps the list for this display on MainCtrl.
    function applyNavigationLive(db) {
        var owner = $scope.$parent;
        while (owner && !Object.prototype.hasOwnProperty.call(owner, "keypadSettingsNavigation")) {
            owner = owner.$parent;
        }
        if (!owner) {
            return;
        }
        const list = db["navigationSort" + $scope.displayShape];
        owner.keypadSettingsNavigation = Array.isArray(list) ? list : db.navigationSort;
    }

    // ---- Keypad: key names to functions, and direct keys to plates
    $scope.keypadFunctions = [
        { key: "KEYPAD_MAPPING_PREV", label: "Previous", hint: "knob left, to the plate" },
        { key: "KEYPAD_MAPPING_TAP", label: "Tap", hint: "knob press, to the plate" },
        { key: "KEYPAD_MAPPING_NEXT", label: "Next", hint: "knob right, to the plate" },
        { key: "SwipeLeft", label: "Swipe Left", hint: "previous plate in the list" },
        { key: "SwipeRight", label: "Swipe Right", hint: "next plate in the list" }
    ];
    $scope.keypadText = {};
    $scope.directKeyMaps = [
        { key: "directKey", label: "Default" },
        { key: "directKeySquare", label: "Square" },
        { key: "directKeyLandscape", label: "Landscape" },
        { key: "directKeyPortrait", label: "Portrait" }
    ];
    function normalizeKeypad(db) {
        if (db.keypad === undefined || db.keypad === null) {
            db.keypad = {};
        }
        $scope.keypadFunctions.forEach(function (fn) {
            if (!Array.isArray(db.keypad[fn.key])) {
                db.keypad[fn.key] = [];
            }
            $scope.keypadText[fn.key] = db.keypad[fn.key].join(", ");
        });
        if (db.keypad.directKey === undefined || db.keypad.directKey === null) {
            db.keypad.directKey = {};
        }
        $scope.directKeyMaps.forEach(function (map) {
            const entries = db.keypad[map.key];
            if (entries !== undefined && entries !== null) {
                Object.keys(entries).forEach(function (key) {
                    knownPlate(entries[key] ? entries[key].href : undefined);
                });
            }
        });
        // Runtime cache the knob service adds to its copy; never in the file.
        delete db.keypad.cacheFunctions;
        return db;
    }

    // The text inputs hold the comma separated lists; the arrays are the model.
    $scope.parseKeypadText = function (fn) {
        $scope.keypad.keypad[fn] = ($scope.keypadText[fn] || "").split(",").map(function (k) {
            return k.trim();
        }).filter(function (k) {
            return k.length > 0;
        });
    };

    $scope.directKeyEntries = function () {
        if ($scope.keypad === null) {
            return null;
        }
        const entries = $scope.keypad.keypad[$scope.edit.directKeyMap];
        return (entries !== undefined && entries !== null && typeof entries === "object") ? entries : null;
    };

    $scope.directKeyEntriesCount = function () {
        const entries = $scope.directKeyEntries();
        return entries === null ? 0 : Object.keys(entries).length;
    };

    $scope.directKeyMapLabel = function () {
        const map = $scope.directKeyMaps.find(function (m) { return m.key == $scope.edit.directKeyMap; });
        return "Direct keys: " + (map ? map.label : $scope.edit.directKeyMap) + (map && map.label == $scope.displayShape ? " (this display)" : "");
    };

    $scope.addDirectKey = function () {
        const key = ($scope.edit.directKeyAdd.key || "").trim();
        if (key.length == 0 || !$scope.edit.directKeyAdd.href || $scope.keypad === null) {
            return;
        }
        if ($scope.directKeyEntries() === null) {
            $scope.keypad.keypad[$scope.edit.directKeyMap] = {};
        }
        $scope.keypad.keypad[$scope.edit.directKeyMap][key] = { href: $scope.edit.directKeyAdd.href };
        $scope.edit.directKeyAdd.key = "";
    };

    $scope.removeDirectKey = function (key) {
        const entries = $scope.directKeyEntries();
        if (entries !== null) {
            delete entries[key];
        }
    };

    // The knob service reads its mappings from MainCtrl; a fresh copy drops
    // its cached key->function table so it is rebuilt from the new lists.
    function applyKeypadLive(db) {
        var owner = $scope.$parent;
        while (owner && !Object.prototype.hasOwnProperty.call(owner, "keypadSettings")) {
            owner = owner.$parent;
        }
        if (owner) {
            owner.keypadSettings = angular.copy(db.keypad);
        }
    }

    // ---- Audio: the display's own sound switches. Not stratux.conf: flags in
    // this browser's localStorage, "true"/"false", read by the services
    // (servicebuzzer.js, servicesituation.js, servicealerts.js) and toggled in
    // flight by the Switchboard's display toggles (plates/js/switchboard.js,
    // switchBoardHelperToggle), which name them by `toggle`.
    $scope.audioFlags = [
        { key: "Display_Audio_Enabled", toggle: "AUDIO_STATUS", label: "Beeper",
            hint: "the tone generator; off keeps it silent" },
        { key: "Display_Audio_GLoad_Enabled", toggle: "AUDIO_STATUS_GMETER", label: "G-Load Tones",
            hint: "beeps with the G load on every page, needs the Beeper" },
        { key: "Display_Audio_Alerts_Enabled", toggle: "AUDIO_STATUS_ALARMS", label: "Alert Sounds",
            hint: "the sound of each alert (alertsMapping.json)" },
        // One speaker per alert (RB-HLR-ALR-350):
        // off, an alert rbvoice speaks (Tts not empty) plays no sound here
        { key: "Display_Audio_Alerts_WithTts_Enabled", toggle: "AUDIO_STATUS_ALARMS_TTS", label: "Alert Sounds with Voice",
            hint: "also the sound of an alert rbvoice speaks, needs Alert Sounds" },
        // The spoken callouts (docs/tech-debt/spoken-callouts.md): on until turned
        // off, a flag never written reads as on (defaultOn, as the Switchboard)
        { key: "Display_Audio_UnusualAttitude_Enabled", toggle: "AUDIO_STATUS_UNUSUALATTITUDE", label: "Unusual Attitude",
            hint: "bank angle callout", defaultOn: true },
        { key: "Display_Audio_Agl_Enabled", toggle: "AUDIO_STATUS_AGL", label: "Altitude Callouts",
            hint: "500 / 1000 ft, selected altitude, altitude deviation", defaultOn: true },
        { key: "Display_Audio_AircraftLimits_Enabled", toggle: "AUDIO_STATUS_AIRCRAFTLIMITS", label: "Aircraft Limits",
            hint: "VNO, VNE and low speed callouts", defaultOn: true }
    ];
    // The volume servicebuzzer.js gives the beeper at boot when it is on.
    const BEEPER_VOLUME = 75;

    const audioSection = {
        local: true, name: "this display (browser storage)",
        load: function () {
            var obj = {};
            $scope.audioFlags.forEach(function (flag) {
                const value = localDisplayGetFlag(flag.key);
                obj[flag.key] = flag.defaultOn === true ? value != "false" : value == "true";
            });
            return obj;
        },
        store: function (obj) {
            $scope.audioFlags.forEach(function (flag) {
                window.localStorage.setItem(flag.key, obj[flag.key] === true ? "true" : "false");
            });
        },
        normalize: function (db) { return db; },
        serialize: angular.toJson,
        // The beeper's volume is only read at boot: set it now so the switch
        // takes effect without a reload. The other two flags are read per event.
        applyLive: function (obj) {
            if (window.gMeterBuzzerPlayer && typeof window.gMeterBuzzerPlayer.setVolumeTo === "function") {
                window.gMeterBuzzerPlayer.setVolumeTo(obj.Display_Audio_Enabled === true ? BEEPER_VOLUME : 0);
            }
        }
    };

    // ---- Display: this display's name (services/servicedisplay.js), which voice
    // commands and the displays addon call it by, and the attitude indicator's
    // colours, from a template or by hand (ATTITUDE_COLOR_TEMPLATES in
    // js/global.js). Saving repaints every attitude ball at once; a colour
    // edited by hand makes it "custom".
    $scope.attitudeTemplates = ATTITUDE_COLOR_TEMPLATES;
    $scope.attitudeColorFields = [
        { key: "sky", label: "Sky" },
        { key: "ground", label: "Ground" },
        { key: "symbol", label: "Aircraft Symbol" }
    ];

    $scope.pickAttitudeTemplate = function (template) {
        $scope.display.template = template.id;
        $scope.display.sky = template.sky;
        $scope.display.ground = template.ground;
        $scope.display.symbol = template.symbol;
    };

    $scope.attitudeColorEdited = function () {
        const d = $scope.display;
        const same = ATTITUDE_COLOR_TEMPLATES.find(function (t) {
            return t.sky == d.sky.toLowerCase() && t.ground == d.ground.toLowerCase() && t.symbol == d.symbol.toLowerCase();
        });
        d.template = same ? same.id : "custom";
    };

    // The other default displays, asked for when the pilot opens the section: they move too
    $scope.otherDefaults = "";
    $scope.$watch("section", function (section) {
        if (section != "display") {
            return;
        }
        $http.get(URL_HOST_PROTOCOL + URL_HOST_BASE + "/display").then(function (response) {
            const list = response.data || {};
            const names = Object.keys(list).filter(function (id) {
                return id != displayIdGet() && list[id].default === true && list[id].ageMs < 25000;
            }).map(function (id) { return list[id].name || "a display with no name"; });
            $scope.otherDefaults = names.length == 0 ? "" :
                "Also default: " + names.join(", ") + ". " + (names.length == 1 ? "Both" : "All") + " will move.";
        }, function () {
            $scope.otherDefaults = "";
        });
    });

    const displaySection = {
        local: true, name: "this display (browser storage)",
        load: function () {
            return angular.extend({ displayName: displayNameGet(), displayDefault: displayDefaultGet() }, attitudeColorsLoad());
        },
        store: function (obj) {
            displayNameStore(obj.displayName);
            displayDefaultStore(obj.displayDefault);
            attitudeColorsStore(obj);
        },
        normalize: function (db) { return db; },
        serialize: angular.toJson,
        applyLive: function () {
            attitudeColorsApply(attitudeColorsLoad());
        }
    };

    // ---- Switchboard: the tiles of plates/switchboard.html, stratux.conf
    // "Switches". /setSettings rebuilds the list from Name, Uri and Type only,
    // asserting each type (a missing or wrong one panics the request), and
    // resets the run status, so only those three are edited and posted.
    // Types: main/switchboard.go SW_TYPE_*; the daemon runs only Command, a
    // Display toggle is run by the browser (switchBoardHelperToggle).
    $scope.switchTypes = [
        { value: 0, label: "Disabled", hint: "shown, does nothing" },
        { value: 2, label: "Command", hint: "a bash command line the daemon runs" },
        { value: 5, label: "Display toggle", hint: "turns one of this display's Audio switches on and off" }
    ];
    $scope.edit.selectedSwitch = 0;

    function cleanSwitch(item) {
        return {
            Name: (item.Name === undefined || item.Name === null) ? "" : String(item.Name),
            Type: parseInt(item.Type) || 0,
            Uri: (item.Uri === undefined || item.Uri === null) ? "" : String(item.Uri)
        };
    }

    const switchboardSection = confSection(["Switches"], {
        normalize: function (obj, db) {
            obj.Switches = Array.isArray(db.Switches) ? db.Switches.map(cleanSwitch) : [];
            obj.Switches.forEach(function (item) {
                if (!$scope.switchTypes.some(function (t) { return t.value == item.Type; })) {
                    $scope.switchTypes.push({ value: item.Type, label: "Type " + item.Type, hint: "not run by RB-01" });
                }
            });
        },
        // The whole list or nothing: the daemon replaces it in one go.
        serialize: function (body, obj) {
            if (body.Switches !== undefined) {
                body.Switches = obj.Switches.map(cleanSwitch);
            }
        },
        validate: function (obj) {
            var why = "";
            obj.Switches.forEach(function (item, index) {
                if (why !== "") {
                    return;
                }
                if (String(item.Name || "").trim() === "") {
                    why = "Switch " + (index + 1) + ": the name is empty.";
                } else if (parseInt(item.Type) !== 0 && String(item.Uri || "").trim() === "") {
                    why = "Switch " + (index + 1) + " (" + item.Name + "): the " +
                        (parseInt(item.Type) == 5 ? "display toggle" : "command") + " is empty.";
                }
            });
            return why;
        }
    });

    $scope.switchItem = function () {
        if ($scope.switchboard === null) {
            return null;
        }
        const list = $scope.switchboard.Switches;
        if ($scope.edit.selectedSwitch >= list.length) {
            $scope.edit.selectedSwitch = list.length - 1;
        }
        if ($scope.edit.selectedSwitch < 0) {
            $scope.edit.selectedSwitch = 0;
        }
        return list.length > 0 ? list[$scope.edit.selectedSwitch] : null;
    };

    $scope.selectSwitch = function (index) {
        $scope.edit.selectedSwitch = index;
    };

    $scope.addSwitch = function () {
        $scope.switchboard.Switches.push({ Name: "NEW", Type: 2, Uri: "" });
        $scope.edit.selectedSwitch = $scope.switchboard.Switches.length - 1;
    };

    $scope.duplicateSwitch = function () {
        const item = $scope.switchItem();
        if (item === null) {
            return;
        }
        $scope.switchboard.Switches.splice($scope.edit.selectedSwitch + 1, 0, cleanSwitch(item));
        $scope.edit.selectedSwitch++;
    };

    $scope.removeSwitch = function () {
        if ($scope.switchItem() === null) {
            return;
        }
        $scope.switchboard.Switches.splice($scope.edit.selectedSwitch, 1);
        $scope.switchItem();
    };

    $scope.moveSwitch = function (delta) {
        const list = $scope.switchboard.Switches;
        const from = $scope.edit.selectedSwitch;
        const to = from + delta;
        if (to < 0 || to >= list.length) {
            return;
        }
        list[from] = list.splice(to, 1, list[from])[0];
        $scope.edit.selectedSwitch = to;
    };

    // A display toggle names an Audio switch; a command is typed. Changing the
    // type swaps one for the other instead of leaving a mismatched Uri behind.
    $scope.switchTypeChanged = function () {
        const item = $scope.switchItem();
        if (item === null) {
            return;
        }
        item.Type = parseInt(item.Type) || 0;
        const isToggle = $scope.audioFlags.some(function (f) { return f.toggle == item.Uri; });
        if (item.Type == 5 && !isToggle) {
            item.Uri = $scope.audioFlags[0].toggle;
        } else if (item.Type != 5 && isToggle) {
            item.Uri = "";
        }
    };

    // The toggles a Display toggle can name, keeping one this RB-01 does not
    // know. Cached per extra entry: ng-options needs the same objects on every
    // digest, or it never settles ($rootScope:infdig).
    const switchToggleCache = {};
    $scope.switchToggles = function () {
        const item = $scope.switchItem();
        const known = $scope.audioFlags.some(function (f) { return item && f.toggle == item.Uri; });
        const extra = (item && item.Uri && !known) ? item.Uri : "";
        if (switchToggleCache[extra] === undefined) {
            const list = $scope.audioFlags.map(function (f) { return { value: f.toggle, label: f.label }; });
            if (extra !== "") {
                list.push({ value: extra, label: extra + " (unknown)" });
            }
            switchToggleCache[extra] = list;
        }
        return switchToggleCache[extra];
    };

    $scope.switchTypeLabel = function (type) {
        const found = $scope.switchTypes.find(function (t) { return t.value == type; });
        return found ? found.label : "Type " + type;
    };

    $scope.switchTypeHint = function () {
        const item = $scope.switchItem();
        const found = item ? $scope.switchTypes.find(function (t) { return t.value == item.Type; }) : null;
        return found ? found.hint : "";
    };

    $scope.switchAction = function (item) {
        if (parseInt(item.Type) == 5) {
            const flag = $scope.audioFlags.find(function (f) { return f.toggle == item.Uri; });
            return flag ? "Audio: " + flag.label : item.Uri;
        }
        return item.Uri;
    };

    // Cloud: read-only, the daemon re-reads rb-cloud.json and asks RB-Cloud on
    // every GET, so a reload is the connection check.
    const cloudSection = {
        // lazy: not fetched with the others, the check can take 10 s of network
        getUrl: URL_CLOUD_STATUS, name: "rb-cloud.json", readOnly: true, lazy: true,
        normalize: function (db) {
            db.placeholders = db.placeholders || [];
            // The editor starts from the file's aircraft, not the template's
            if ($scope.cloudEdit.deviceId === null) {
                $scope.cloudEdit.deviceId = db.placeholders.indexOf("device_id") < 0 ? (db.deviceId || "") : "";
            }
            return db;
        },
        applyLive: function () { }
    };

    // The aircraft name and token editor. The token is write-only: the page
    // never holds the current one, so an empty box keeps it.
    $scope.cloudEdit = { deviceId: null, token: "", status: "", error: "" };

    // The file has a token worth keeping: Save may leave the box empty.
    $scope.cloudHasToken = function () {
        const c = $scope.cloud;
        return !!(c && c.token && c.placeholders.indexOf("authorization") < 0);
    };

    $scope.cloudEditChanged = function () {
        const e = $scope.cloudEdit;
        const c = $scope.cloud;
        if (e.status == "saving") {
            return false;
        }
        return e.token.trim() !== "" || (c !== null && (e.deviceId || "").trim() !== (c.deviceId || ""));
    };

    $scope.cloudEditTyped = function () {
        if ($scope.cloudEdit.status != "saving") {
            $scope.cloudEdit.status = "";
            $scope.cloudEdit.error = "";
        }
    };

    $scope.saveCloud = function () {
        const e = $scope.cloudEdit;
        e.status = "saving";
        e.error = "";
        $scope.state.cloud.checking = true;
        const body = { device_id: (e.deviceId || "").trim(), authorization: e.token };
        $http.post(URL_CLOUD_CONFIG, angular.toJson(body)).then(function (response) {
            e.token = "";
            e.deviceId = body.device_id;
            e.status = "saved";
            applyLoaded("cloud", angular.fromJson(response.data));
        }, function (response) {
            const data = response.data && typeof response.data === "object" ? response.data : {};
            e.status = "error";
            e.error = data.error || ("Save failed (HTTP " + response.status + ")");
            $scope.state.cloud.checking = false;
        });
    };

    $scope.cloudTime = function (unix) {
        if (!unix) {
            return "";
        }
        return new Date(unix * 1000).toISOString().slice(0, 16).replace("T", " ") + " UTC";
    };

    // Whole days until the token expires, negative once it has.
    $scope.cloudTokenDays = function () {
        const token = $scope.cloud ? $scope.cloud.token : null;
        if (!token || !token.expires) {
            return null;
        }
        return Math.floor((token.expires * 1000 - Date.now()) / 86400000);
    };

    // One word for the heading: CONNECTED, NOT CONNECTED, NOT CONFIGURED.
    $scope.cloudVerdict = function () {
        const c = $scope.cloud;
        if (!c) {
            return "";
        }
        if (c.connected) {
            return "connected";
        }
        return c.checked ? "failed" : "unconfigured";
    };

    $scope.checkCloud = function () {
        $scope.state.cloud.checking = true;
        $scope.reload("cloud");
        $scope.loadCloudFlights();
    };

    // Which flight logs go to RB-Cloud: GET/POST /cloud/flights, answered
    // locally, so it shows even with RB-Cloud out of reach.
    // {auto, flights: [{name, bytes, modified, upload, inUse}]}, error, busy
    $scope.cloudFlights = { auto: true, flights: [], error: "", busy: false };

    function applyCloudFlights(response) {
        const db = angular.fromJson(response.data) || {};
        $scope.cloudFlights.auto = db.auto !== false;
        $scope.cloudFlights.flights = db.flights || [];
        $scope.cloudFlights.error = "";
        $scope.cloudFlights.busy = false;
    }

    function cloudFlightsFailed(what) {
        return function (response) {
            const data = response.data && typeof response.data === "object" ? response.data : {};
            $scope.cloudFlights.error = what + ": " + (data.error || "HTTP " + response.status);
            $scope.cloudFlights.busy = false;
        };
    }

    $scope.loadCloudFlights = function () {
        $http.get(URL_CLOUD_FLIGHTS, { params: { "_": Date.now() } })
            .then(applyCloudFlights, cloudFlightsFailed("Cannot list the flight logs"));
    };

    // The switch shows the new state at once; the answer (or a reload) corrects it.
    // ui-switch runs ng-change outside a digest and $http only sends from one:
    // $evalAsync starts it.
    $scope.setCloudFlightUpload = function (flight) {
        $scope.$evalAsync(function () { postCloudFlightUpload(flight); });
    };

    function postCloudFlightUpload(flight) {
        $scope.cloudFlights.busy = true;
        $http.post(URL_CLOUD_FLIGHTS, angular.toJson({ name: flight.name, upload: flight.upload }))
            .then(applyCloudFlights, function (response) {
                cloudFlightsFailed("Not changed")(response);
                $scope.loadCloudFlights();
            });
    }

    $scope.setCloudUploadAuto = function () {
        $scope.$evalAsync(postCloudUploadAuto);
    };

    function postCloudUploadAuto() {
        const auto = $scope.cloudFlights.auto === true;
        $scope.cloudFlights.busy = true;
        $http.post(URL_SETTINGS_SET, angular.toJson({ CloudUpload_Auto: auto })).then(function () {
            $scope.cloudFlights.busy = false;
            if ($scope.conf) {
                $scope.conf.CloudUpload_Auto = auto;
            }
            $scope.loadCloudFlights();
        }, function (response) {
            cloudFlightsFailed("Not saved")(response);
            $scope.loadCloudFlights();
        });
    }

    $scope.cloudFlightTime = function (flight) {
        // flightlog-YYYYMMDDhhmmss.NNNN.sqlite: the system clock when the log started
        const m = /^flightlog-(\d{4})(\d{2})(\d{2})(\d{2})(\d{2})(\d{2})\./.exec(flight.name);
        if (m) {
            return m[1] + "-" + m[2] + "-" + m[3] + " " + m[4] + ":" + m[5];
        }
        return flight.name;
    };

    // Storage: read-only, the daemon reads the mounts and folders on every GET.
    const storageSection = {
        getUrl: URL_STORAGE_STATUS, name: "Storage", readOnly: true, lazy: true,
        normalize: function (db) {
            db.devices = db.devices || [];
            db.devices.forEach(function (d) {
                d.holds = d.holds || [];
            });
            return db;
        },
        applyLive: function () { }
    };

    // The folders the Storage tab can empty, keys of /storage/status
    $scope.storageFolders = [
        { id: "recordings", title: "Radio Recordings", what: "recordings",
            hint: "The WAV files the radio records into /var/log/playback, played back from the Radio plate." },
        { id: "flightLogs", title: "Flight Logs", what: "flight logs",
            hint: "The flight logs in /var/log: the logbook, replays and the last known position before a GPS fix. " +
                "Logs not yet uploaded to RB-Cloud are lost. The log being written is kept." }
    ];

    // Per folder (recordings, flightLogs): "" | "armed" | "deleting" | "done" | "error"
    $scope.storageClean = {
        recordings: { status: "", message: "" },
        flightLogs: { status: "", message: "" }
    };
    var storageDisarm = {};

    $scope.formatBytes = function (bytes) {
        if (bytes === undefined || bytes === null) {
            return "";
        }
        const units = ["B", "KB", "MB", "GB", "TB"];
        var v = bytes;
        var i = 0;
        while (v >= 1024 && i < units.length - 1) {
            v /= 1024;
            i++;
        }
        return (i == 0 || v >= 100 ? v.toFixed(0) : v.toFixed(1)) + " " + units[i];
    };

    $scope.storageUsedPercent = function (d) {
        return d.totalBytes > 0 ? Math.min(100, Math.round(100 * d.usedBytes / d.totalBytes)) : 0;
    };

    $scope.storageKindLabel = {
        sd: "SD card", usb: "USB", nvme: "NVMe", disk: "Disk", ram: "RAM", other: ""
    };

    $scope.storageHoldsLabel = function (d) {
        const names = { logs: "logs", recordings: "radio recordings", flightlogs: "flight logs" };
        return d.holds.map(function (h) { return names[h] || h; }).join(", ");
    };

    $scope.checkStorage = function () {
        $scope.state.storage.checking = true;
        $scope.reload("storage");
    };

    // First tap arms the button, the second within STORAGE_CONFIRM_MS deletes.
    $scope.cleanStorage = function (folder) {
        const c = $scope.storageClean[folder];
        if (c.status == "deleting") {
            return;
        }
        if (c.status != "armed") {
            c.status = "armed";
            c.message = "";
            $timeout.cancel(storageDisarm[folder]);
            storageDisarm[folder] = $timeout(function () {
                if (c.status == "armed") {
                    c.status = "";
                }
            }, STORAGE_CONFIRM_MS);
            return;
        }
        $timeout.cancel(storageDisarm[folder]);
        c.status = "deleting";
        $http.post(URL_STORAGE_CLEAN[folder], "").then(function (response) {
            const res = angular.fromJson(response.data);
            c.status = res.errors && res.errors.length ? "error" : "done";
            c.message = "Deleted " + res.deleted + " file" + (res.deleted == 1 ? "" : "s") +
                ", freed " + $scope.formatBytes(res.freedBytes) +
                (res.skipped && res.skipped.length ? "; kept the log being written" : "") +
                (res.errors && res.errors.length ? "; " + res.errors.length + " could not be deleted: " + res.errors[0] : "");
            applyLoaded("storage", res.status);
        }, function (response) {
            c.status = "error";
            c.message = "Delete failed (HTTP " + response.status + ")";
        });
    };

    $scope.cancelCleanStorage = function (folder) {
        $timeout.cancel(storageDisarm[folder]);
        $scope.storageClean[folder].status = "";
    };

    const files = {
        aircraft: { getUrl: URL_AIRCRAFT_SETTINGS, postUrl: URL_AIRCRAFT_SETTINGS, name: "aircraft.json",
            normalize: normalizeAircraft, serialize: angular.toJson, applyLive: applyAircraftLive,
            validate: validateAircraft },
        ems: { getUrl: URL_EMS_SETTINGS, postUrl: URL_EMS_SETTINGS, name: "ems.json",
            normalize: normalizeEms, serialize: angular.toJson, applyLive: applyEmsLive },
        autopilot: { getUrl: URL_SETTINGS_GET, postUrl: URL_SETTINGS_SET, name: "stratux.conf", conf: true,
            keys: ["Autopilot_HomeWaypoint"], normalize: normalizeAutopilot, serialize: serializeAutopilot,
            applyLive: function () { },
            validate: function (obj) {
                const home = obj.Autopilot_HomeWaypoint;
                if (home.Lat === null || home.Lon === null || !isFinite(home.Lat) || !isFinite(home.Lon)) {
                    return "Latitude and longitude are required.";
                }
                if (!isFinite(home.Ele)) {
                    return "Elevation: not a number.";
                }
                return "";
            } },
        ahrs: ahrsSection,
        receiver: receiverSection,
        hardware: hardwareSection,
        switchboard: switchboardSection,
        audio: audioSection,
        display: displaySection,
        navigation: { getUrl: URL_NAVIGATION_SETTINGS, postUrl: URL_NAVIGATION_SETTINGS, name: "navigation.json",
            normalize: normalizeNavigation, serialize: angular.toJson, applyLive: applyNavigationLive, builtIn: builtInNavigation },
        keypad: { getUrl: URL_KEYPAD_SETTINGS, postUrl: URL_KEYPAD_SETTINGS, name: "keypad.json",
            normalize: normalizeKeypad, serialize: angular.toJson, applyLive: applyKeypadLive },
        cloud: cloudSection,
        storage: storageSection
    };

    $scope.file = function () {
        return $scope[$scope.section];
    };

    $scope.fileName = function () {
        return files[$scope.section].name;
    };

    // A status section has nothing to save.
    $scope.fileReadOnly = function () {
        return files[$scope.section].readOnly === true;
    };

    // What Save would post, for the preview.
    $scope.filePreview = function () {
        const file = $scope.file();
        return file === null ? null :
            angular.fromJson(files[$scope.section].serialize(file, $scope.state[$scope.section].saved));
    };

    // Point the editor at the section's gauge, keeping the EMS selection valid.
    function refreshGauge() {
        if ($scope.section == "aircraft") {
            $scope.gauge = $scope.aircraft ? $scope.aircraft.GPSGroundSpeed : null;
            return;
        }
        if ($scope.section != "ems") {
            $scope.gauge = null;
            return;
        }
        const widgets = $scope.ems ? $scope.ems.widgets : [];
        if ($scope.selectedWidget >= widgets.length) {
            $scope.selectedWidget = widgets.length - 1;
        }
        if ($scope.selectedWidget < 0) {
            $scope.selectedWidget = 0;
        }
        $scope.gauge = widgets.length > 0 ? widgets[$scope.selectedWidget] : null;
    }

    $scope.setSection = function (section) {
        $scope.section = section;
        $scope.edit.showJson = false;
        refreshGauge();
        if (section == "cloud") {
            $scope.checkCloud();
        }
        if (section == "storage") {
            $scope.checkStorage();
        }
        if (section == "ahrs") {
            readDevices();
        }
    };

    // Why the current section cannot be saved as it stands, or "".
    $scope.saveBlocked = function () {
        const file = files[$scope.section];
        const obj = $scope[$scope.section];
        if (obj === null || !file.validate) {
            return "";
        }
        return file.validate(obj) || "";
    };

    $scope.selectWidget = function (index) {
        $scope.selectedWidget = index;
        refreshGauge();
    };

    $scope.addWidget = function () {
        const widget = defaultGauge("NEW", "", 0, 100, 225, 495);
        widget.ceil = 0;
        widget.scale = 1;
        widget.displayInSidebar = false;
        widget.source = $scope.emsSources[0];
        widget.unit = unitsForSource(widget.source)[0];
        $scope.ems.widgets.push(widget);
        $scope.selectWidget($scope.ems.widgets.length - 1);
    };

    $scope.duplicateWidget = function () {
        if ($scope.gauge === null) {
            return;
        }
        $scope.ems.widgets.splice($scope.selectedWidget + 1, 0, angular.copy($scope.gauge));
        $scope.selectWidget($scope.selectedWidget + 1);
    };

    $scope.removeWidget = function () {
        if ($scope.gauge === null) {
            return;
        }
        $scope.ems.widgets.splice($scope.selectedWidget, 1);
        refreshGauge();
    };

    $scope.moveWidget = function (delta) {
        const widgets = $scope.ems.widgets;
        const to = $scope.selectedWidget + delta;
        if (to < 0 || to >= widgets.length) {
            return;
        }
        widgets[$scope.selectedWidget] = widgets.splice(to, 1, widgets[$scope.selectedWidget])[0];
        $scope.selectWidget(to);
    };

    $scope.applyUnitPreset = function (kind) {
        const label = $scope.aircraft.units[kind];
        const preset = $scope.unitPresets[kind].find(function (u) { return u.label == label; });
        if (preset === undefined) {
            return;
        }
        $scope.aircraft.units[unitConversionKey[kind]] = { multiply: preset.multiply, sum: preset.sum };
    };

    // Arc angles are stored as CSS rotations ("45deg"); expose them to the
    // number inputs as plain degrees (ng-model-options getterSetter).
    $scope.degreeField = function (arc, key) {
        return function (value) {
            if (arguments.length > 0) {
                arc[key] = ((value === null || value === undefined || isNaN(value)) ? 0 : Math.round(value)) + "deg";
                return;
            }
            const degrees = parseInt(arc[key]);
            return isNaN(degrees) ? 0 : degrees;
        };
    };

    $scope.addArc = function () {
        const arcs = $scope.gauge.arcs;
        var start = $scope.gauge.startSpeedDegree || 0;
        var threshold = $scope.gauge.minSpeed || 0;
        if (arcs.length > 0) {
            const last = arcs[arcs.length - 1];
            start = (parseInt(last.startDegree) || 0) + (parseInt(last.sizeDegree) || 0);
            threshold = last.threshold;
        }
        arcs.push({
            "color": "#ffffff",
            "sizeDegree": "30deg",
            "startDegree": start + "deg",
            "threshold": threshold,
            "backgroundColor": "#333333"
        });
    };

    $scope.removeArc = function (index) {
        $scope.gauge.arcs.splice(index, 1);
    };

    // Take a freshly loaded (or just saved) document as the section's truth.
    function applyLoaded(section, db) {
        const file = files[section];
        const state = $scope.state[section];
        if (file.conf) {
            $scope.conf = db;
        }
        $scope[section] = file.normalize(db);
        state.saved = angular.copy($scope[section]);
        state.saveStatus = "";
        state.loadError = "";
        state.checking = false;
        refreshGauge();
    }

    function loadFailed(section, message) {
        $scope[section] = null;
        $scope.state[section].loadError = message;
        $scope.state[section].checking = false;
        refreshGauge();
    }

    // The file is there but has nothing to edit: its built-in content where it has one, not yet saved.
    function loadEmpty(section) {
        const file = files[section];
        if (!file.builtIn) {
            loadFailed(section, file.name + " is empty or broken");
            return;
        }
        applyLoaded(section, file.builtIn());
        $scope.state[section].saveStatus = "error";
        $scope.state[section].saveError = file.name + " is empty or broken: this is the built-in content, Save writes it";
    }

    // Fetch one URL and hand the document to every section that reads it, so
    // the stratux.conf sections share a single /getSettings.
    function fetch(url, sections) {
        // Bypass the static server's max-age so a fresh save is visible.
        return $http.get(url, { params: { "_": Date.now() } }).then(function (response) {
            var db = response.data === "" ? null : angular.fromJson(response.data);
            sections.forEach(function (section) {
                if (db === undefined || db === null || Object.keys(db).length == 0) {
                    loadEmpty(section);
                } else {
                    applyLoaded(section, angular.copy(db));
                }
            });
        }, function (response) {
            sections.forEach(function (section) {
                if (response.status === undefined) { // an answer, but not JSON
                    loadEmpty(section);
                    return;
                }
                loadFailed(section, "Cannot load " + files[section].name + " (HTTP " + response.status + ")");
            });
        });
    }

    // A local section is read from this browser, not fetched.
    function loadLocal(section) {
        try {
            applyLoaded(section, files[section].load());
        } catch (e) {
            loadFailed(section, "Cannot read " + files[section].name + ": " + e);
        }
    }

    $scope.reload = function (section) {
        const state = $scope.state[section];
        state.loadError = "";
        state.saveError = "";
        if (files[section].local) {
            loadLocal(section);
            return;
        }
        fetch(files[section].getUrl, [section]);
    };

    function reloadAll() {
        var byUrl = {};
        Object.keys(files).forEach(function (section) {
            if (files[section].local) {
                loadLocal(section);
                return;
            }
            if (files[section].lazy) {
                return;
            }
            const url = files[section].getUrl;
            byUrl[url] = (byUrl[url] || []).concat([section]);
        });
        Object.keys(byUrl).forEach(function (url) {
            fetch(url, byUrl[url]);
        });
    }

    $scope.save = function (section) {
        const file = files[section];
        const state = $scope.state[section];
        state.saveStatus = "saving";
        state.saveError = "";
        if (file.local) {
            try {
                file.store($scope[section]);
            } catch (e) {
                state.saveStatus = "error";
                state.saveError = "Save failed: " + e;
                return;
            }
            state.saved = angular.copy($scope[section]);
            state.saveStatus = "saved";
            file.applyLive($scope[section]);
            return;
        }
        // angular.toJson drops the $$hashKey ng-repeat adds to the arrays.
        const body = file.serialize($scope[section], state.saved);
        const extras = file.extraPosts ? file.extraPosts($scope[section], state.saved) : [];
        if (file.conf && extras.length == 0 && body == "{}") {
            state.saveStatus = "saved"; // nothing changed: no need to write settings
            return;
        }
        var chain = $q.when();
        extras.forEach(function (extra) {
            chain = chain.then(function () { return $http.post(file.postUrl, extra); });
        });
        chain.then(function () {
            return $http.post(file.postUrl, body);
        }).then(function (response) {
            const data = angular.fromJson(response.data);
            if (file.conf && data && typeof data === "object" &&
                    file.keys.some(function (key) { return key in data; })) {
                // /setSettings answers with the settings as the daemon holds
                // them now: take that, so what it normalized shows at once.
                applyLoaded(section, data);
            } else {
                if (file.conf) {
                    // Show what was actually posted, not what was typed.
                    angular.extend($scope[section], angular.fromJson(body));
                }
                state.saved = angular.copy($scope[section]);
            }
            state.saveStatus = "saved";
            file.applyLive(angular.fromJson(body));
        }, function (response) {
            state.saveStatus = "error";
            state.saveError = "Save failed (HTTP " + response.status + ")";
        });
    };

    Object.keys(files).forEach(function (section) {
        $scope.$watch(section, function (current) {
            const state = $scope.state[section];
            if (current === null || state.saved === null || state.saveStatus == "saving") {
                return;
            }
            if (!angular.equals(current, state.saved)) {
                state.saveStatus = "modified";
            } else if (state.saveStatus == "modified") {
                state.saveStatus = "";
            }
        }, true);
    });

    reloadAll();
};
