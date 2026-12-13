/**
 * This file is part of RB.
 *
 * Copyright (C) 2023 XIAPROJECTS SRL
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

    hsi.js
*/

// HSI values for the DOM in css/Hsi.css and the markup of plates/hsi.html, synthview.html,
// autopilot.html and addons/vor.html. No DOM code here: hosts keep the result on $scope.HSI
// and the markup binds it, like $scope.Altimeter. Geometry of the old SVG.js drawing: a
// viewbox of 280 units, so 1 unit = 100/280 cqw.

// Compass card: a tick every 5 degrees, long ones every 15, none under the letters
const HSI_TICKS = [];   // {deg, big}  - deg % 90 != 0
for (let deg = 0; deg < 360; deg += 5) {
    if (deg % 90 == 0) continue;
    HSI_TICKS.push({ deg: deg, big: deg % 15 == 0 });
}
// N E S W at 0/90/180/270, 3 6 12 15 21 24 30 33 on the 30 degree steps between
const HSI_LABELS = [
    { deg: 0, text: "N", cardinal: true }, { deg: 30, text: "3", cardinal: false },
    { deg: 60, text: "6", cardinal: false }, { deg: 90, text: "E", cardinal: true },
    { deg: 120, text: "12", cardinal: false }, { deg: 150, text: "15", cardinal: false },
    { deg: 180, text: "S", cardinal: true }, { deg: 210, text: "21", cardinal: false },
    { deg: 240, text: "24", cardinal: false }, { deg: 270, text: "W", cardinal: true },
    { deg: 300, text: "30", cardinal: false }, { deg: 330, text: "33", cardinal: false }
];
const HSI_UNIT_CQW = 100 / 280;

// showGs / showCdi: the VOR addon parks the GS diamonds and the CDI bar when there is no
// usable signal; the GPS hosts (hsiShowNav) park them with no valid solution. gsActive: a
// vertical signal is being shown, it gates the small labels, which read gsLabel ("GS" for
// the VOR addon, "VNAV" for GPS). showCourse: the course pointer, hidden with no solution.
// nav: the GPS hosts' annunciators (hsiShowNav); null for the VOR addon, whose markup has none
function hsiCreate(foregroundColor) {
    return { fg: foregroundColor, ticks: HSI_TICKS, labels: HSI_LABELS,
             sides: ["left", "right"], gsDots: [-4, -3, -2, -1, 0, 1, 2, 3, 4],
             courseDots: [-3, -2, -1, 0, 1, 2, 3],
             showGs: true, showCdi: true, showCourse: true, gsActive: false, gsLabel: "GS",
             nav: null,
             card: "0deg", course: "0deg", bug: "0deg", cdi: "0cqw", gs: "0cqw" };
}

/*
 * GPS navigation on the HSI (docs/tech-debt/hsi-autopilot-ux.md, phase Z): every GPS host
 * (plates/hsi.html, the synthview HSI, plates/autopilot.html) draws the DAEMON's solution,
 * the one the G5 and the autopilot receive as $GPRMB / $GPBOD / $PGRMH, from the /autopilot
 * socket (services/serviceautopilot.js keeps the latest status in window.autopilotLast).
 */
const HSI_CDI_FULL_SCALE_NM = 2;      // D1: en-route, the third dot
const HSI_VNAV_FULL_SCALE_FT = 500;   // D2: the fourth dot, 125 ft a dot
const HSI_NAV_STALE_MS = 3000;        // D4: the daemon sends once a second
const HSI_EARTH_RADIUS_NM = 6371008.8 / 1852;   // main/autopilot.go EARTH_RADIUS_METERS

function hsiWrap360(deg) { return ((deg % 360) + 360) % 360; }
function hsiWrap180(deg) { return hsiWrap360(deg + 180) - 180; }

// One formatter for coordinates on the plates: 4 decimals (about 10 m), "---" for none
function navFormatCoord(value) {
    const v = Number(value);
    return (value === null || value === undefined || value === "" || !isFinite(v)) ? "---" : v.toFixed(4);
}

// A whole number with a true minus sign (U+2212), "---" for none: GRAD \u22126 %
function navFormatSigned(value) {
    const v = Math.round(Number(value));
    if (value === null || value === undefined || value === "" || !isFinite(v)) return "---";
    return (v < 0 ? "\u2212" : "") + Math.abs(v);
}

// A course as the pilot reads it: 3 digits, 360 for north
function navFormatCourse(deg) {
    let c = Math.round(hsiWrap360(Number(deg)));
    if (c == 0) c = 360;
    return ("00" + c).slice(-3) + "\u00b0";
}

/**
 * The navigation solution to draw, from the daemon's status. Pure: no DOM, no clock.
 * @param last {status, at}: the latest /autopilot status and Date.now() when it arrived
 * @param situation the latest /situation (GPSFixQuality)
 * @param now Date.now()
 * @param obsOffset the knob's override, degrees added to the leg course (D3: display-only OBS)
 * @returns {valid, flag, source, course, legCourse, xtkNM, toFrom, vnavActive, vnavFt,
 *          ageS, obs, wpt, distNM, bearing}; xtkNM is + when the aircraft is RIGHT of course
 *          (steer left), as crossTrackNM in main/autopilot.go; flag says why it is not valid
 */
function hsiNavFromAutopilot(last, situation, now, obsOffset) {
    const nav = { valid: false, flag: "NO NAV", source: "GPS", course: null, legCourse: null,
                  xtkNM: 0, toFrom: "", vnavActive: false, vnavFt: null, ageS: null,
                  obs: false, wpt: "", distNM: null, bearing: null };
    if (!(situation && situation.GPSFixQuality > 0)) {
        // the daemon stops computing without a fix and keeps sending the last solution
        nav.flag = "NO GPS";
        return nav;
    }
    const status = last ? last.status : null;
    if (!status) return nav;
    // An external device's $GPRMB (UDP NMEA forwarder), passed through to the G5 and the
    // autopilot: the same solution, from EasyVFR instead of RB's own route
    if (status.External === true) nav.source = "EXT";
    nav.ageS = (now - last.at) / 1000;
    if (!(now - last.at <= HSI_NAV_STALE_MS)) {
        nav.flag = "NAV ---";
        return nav;
    }
    const g = status.GPRMB || {};
    if (status.Active !== true || g.Status !== "A") return nav;
    const num = function (v) { return (v === null || v === undefined || v === "") ? NaN : Number(v); };
    const leg = num(g.LegCourse), xtk = num(g.XTRKDistance), dist = num(g.Distance), brg = num(g.TrueBearing);
    if (![leg, xtk, dist, brg].every(isFinite)) return nav;

    nav.valid = true;
    nav.flag = "";
    nav.legCourse = hsiWrap360(leg);
    nav.course = nav.legCourse;
    nav.distNM = dist;
    nav.bearing = hsiWrap360(brg);
    nav.wpt = (status.To && status.To.Cmt) || "";
    // Steer is the way to turn: R = the aircraft is left of course
    nav.xtkNM = g.Steer === "R" ? -Math.abs(xtk) : Math.abs(xtk);
    const offset = Number(obsOffset) || 0;
    if (offset != 0) {
        // OBS: a course through the active waypoint. The aircraft lies at bearing + 180
        // from the waypoint; the cross-track is from that line, + right of it.
        nav.obs = true;
        nav.course = hsiWrap360(nav.legCourse + offset);
        const angular = dist / HSI_EARTH_RADIUS_NM;
        const off = (nav.bearing + 180 - nav.course) * Math.PI / 180;
        nav.xtkNM = Math.asin(Math.sin(angular) * Math.sin(off)) * HSI_EARTH_RADIUS_NM;
    }
    // Past the waypoint the bearing to it points back against the course
    nav.toFrom = Math.abs(hsiWrap180(nav.bearing - nav.course)) > 90 ? "FROM" : "TO";
    const v = g.Vnav;
    if (v && v.Active === true && isFinite(num(v.ErrorFt))) {
        nav.vnavActive = true;
        nav.vnavFt = num(v.ErrorFt);   // + above the path
    }
    return nav;
}

/**
 * Draw a solution from hsiNavFromAutopilot on an HSI made by hsiCreate. The card is
 * track-up (D5): `track` is GPSTrueCourse. Needle: full scale (third dot) at
 * HSI_CDI_FULL_SCALE_NM, pegged beyond. Vertical: VNAV only, full scale (fourth dot) at
 * HSI_VNAV_FULL_SCALE_FT, the diamond below the centre when the aircraft is above the path.
 */
function hsiShowNav(HSI, nav, track) {
    track = Number(track);
    if (!isFinite(track)) track = 0;
    HSI.showCdi = nav.valid;
    HSI.showCourse = nav.valid;
    HSI.showGs = nav.valid && nav.vnavActive;
    // The VNAV label is an annunciator inside the ring (vnav below), not the scale
    // columns' labels: those sit in the square's corners, outside a round panel
    HSI.gsActive = false;
    HSI.gsLabel = "VNAV";
    HSI.nav = {
        source: nav.source,
        cardMode: "TRK UP",
        flag: nav.flag,
        scale: nav.valid ? "\u00b1" + HSI_CDI_FULL_SCALE_NM + " NM" : "",
        toFrom: nav.valid ? nav.toFrom : "",
        vnav: HSI.showGs,
        obs: nav.valid && nav.obs ? "OBS " + navFormatCourse(nav.course) : "",
        xtkNM: nav.xtkNM, vnavFt: nav.vnavFt
    };
    const vertical = nav.valid ? nav.xtkNM / HSI_CDI_FULL_SCALE_NM * 6 : 0;
    let gs = HSI.showGs ? -nav.vnavFt / HSI_VNAV_FULL_SCALE_FT * 12 : 0;
    gs = Math.max(-12, Math.min(12, gs));
    hsiUpdate(HSI, track, nav.valid ? track - nav.course : 0, vertical, 0, gs);
}

// Same arguments, order and clamps as the SVG.js renderer this replaced, minus its
// unused `item`
function hsiUpdate(HSI, outer, center, vertical, radial, glideSlope) {
    const num = function (v) { v = Number(v); return isFinite(v) ? v : 0; };
    vertical = Math.max(-6, Math.min(6, num(vertical)));
    glideSlope = Math.max(-15, Math.min(15, num(glideSlope)));
    HSI.card = (-num(outer)) + "deg";
    HSI.course = (-num(center)) + "deg";
    HSI.bug = num(radial) + "deg";
    HSI.cdi = (-vertical * 12.5 * HSI_UNIT_CQW) + "cqw";
    HSI.gs = (-glideSlope * 25 / 3 * HSI_UNIT_CQW) + "cqw";
}

angular.module('appControllers').controller('HSICtrl', HSICtrl); // get the main module controllers set
HSICtrl.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval']; // Inject my dependencies

// create our controller function with all necessary logic
// The HSI plate and the synthview HSI: the daemon's GPS navigation solution (hsiNavFromAutopilot),
// on a track-up card. The knob turns a display-only OBS (D3), 5 degrees a click.
function HSICtrl($rootScope, $scope, $state, $http, $interval) {
    $scope.name="HSICtrl";
    $scope.controllerName = $scope.name;
    $scope.foregroundColor = "#ffffff"
    $scope.HSI = hsiCreate($scope.foregroundColor);
    $scope.init = function (controllerName,foregroundColor) {
        $scope.controllerName = controllerName;
        $scope.foregroundColor = foregroundColor;
        $scope.HSI.fg = foregroundColor;
    }
    $scope.overrideHSI = 0;
    $scope.situation = window.situation || {};
    $scope.gpsNoFix = !(window.situation?.GPSFixQuality > 0);

    // Navigation solution -> instrument. Cheap: called on every status, every second and
    // on the knob, so a stale status parks the needle without any new frame.
    $scope.renderNav = function () {
        $scope.nav = hsiNavFromAutopilot(window.autopilotLast, $scope.situation, Date.now(), $scope.overrideHSI);
        hsiShowNav($scope.HSI, $scope.nav, $scope.situation.GPSTrueCourse);
    };

    /*****************************************************
     * Situation Update
     */

    addEventListener("SituationUpdated", SituationUpdated);
    $scope.hsiDataRequestedRefresh = 0;
    function SituationUpdated(event) {
        if (($scope === undefined) || ($scope === null) || ($state.current.controller != $scope.controllerName)) {
            removeEventListener("SituationUpdated", SituationUpdated);
            return; // we are getting called once after clicking away from the status page
        }

        const noFix = !(event.detail.GPSFixQuality > 0);
        if (noFix !== $scope.gpsNoFix) {
            $scope.gpsNoFix = noFix;
            $scope.situation = event.detail;
            $scope.renderNav();
            // Not skipped while a digest runs: that one may be past this scope
            // already, and the cross would stay up until the next one.
            $scope.$applyAsync();
        }
        if($scope.situation.GPSTrueCourse == event.detail.GPSTrueCourse) {
            $scope.situation = event.detail;
            return;
        }
        var now = Date.now();
        if (now - $scope.hsiDataRequestedRefresh < 1000) {
            return;
        }
        $scope.hsiDataRequestedRefresh = now;

        $scope.loadSituationInHSI(event.detail);
        if (!$scope.$root.$$phase) $scope.$apply(); // the DOM is bound: digest
    }

    // The daemon's status, once a second while its autopilot setting is on
    addEventListener("AutopilotUpdated", autopilotUpdated);
    function autopilotUpdated() {
        if (($scope === undefined) || ($scope === null) || ($state.current.controller != $scope.controllerName)) {
            removeEventListener("AutopilotUpdated", autopilotUpdated);
            return;
        }
        $scope.renderNav();
        $scope.$applyAsync();
    }
    // Stale (D4) is a status that stops coming: look again every second, and digest
    // only when the instrument's state changed
    const staleTimer = $interval(function () {
        const before = $scope.nav ? $scope.nav.flag : null;
        $scope.renderNav();
        if ($scope.nav.flag !== before) $scope.$applyAsync();
    }, 1000, 0, false);
    $scope.$on("$destroy", function () {
        $interval.cancel(staleTimer);
        removeEventListener("AutopilotUpdated", autopilotUpdated);
    });

    $state.get('hsi').onEnter = function () {
        // everything gets handled correctly by the controller
    };

    $state.get('hsi').onExit = function () {
        removeEventListener("keypad", keypadEventListener);
        removeEventListener("SituationUpdated", SituationUpdated);
        removeEventListener("AutopilotUpdated", autopilotUpdated);
    };

    $scope.loadSituationInHSI = function (situation) { // mySituation
        $scope.situation = situation;
        $scope.renderNav();
    }
    $scope.renderNav();


    // Keypad Listener with supported keys
    function keypadEventListener(event) {
        if (($scope === undefined) || ($scope === null) || ($state.current.controller != $scope.controllerName)) {
            removeEventListener("keypad", keypadEventListener);
            return; // we are getting called once after clicking away from the status page
        }

        // TODO: Keypad mixing with other screen to add a flag
        if($scope.name !=  $scope.controllerName)
        {
            removeEventListener("keypad", keypadEventListener);
            return; // we are getting called once after clicking away from the status page
        }


        if ($scope.keypadKnobTimerRemovePopup === undefined) {
        }
        else {
            // user is changing screen
            return;
        }

        switch (event.key) {

            case KEYPAD_MAPPING_PREV:

                $scope.overrideHSI = $scope.overrideHSI - 5;
                break;
            case KEYPAD_MAPPING_TAP:
                $scope.overrideHSI = 0;
                break;
            case KEYPAD_MAPPING_NEXT:
                $scope.overrideHSI = $scope.overrideHSI + 5;
                break;
        }
        $scope.renderNav();
        $scope.$apply();
    }

    addEventListener("keypad", keypadEventListener);
}
