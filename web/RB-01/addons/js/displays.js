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
 * displays.js: the displays connected to this RB-01, and a remote control for one of them.
 *
 * The list is GET /display (main/displays.go): every display sends a heartbeat (services/
 * servicedisplay.js) and stays listed for a minute after its last one. The commands go through
 * PUT /remote/voice with the targetId of the selected display, so only that one acts, whatever
 * the names are. The page never says a command worked: the new page comes back in the list.
 * docs/tech-debt/connected-displays.md
 */

angular.module('appControllers').controller('DisplaysCtrl', DisplaysCtrl);

const DISPLAYS_URL = URL_HOST_PROTOCOL + URL_HOST_BASE + "/display";
const DISPLAYS_REMOTE_URL = URL_HOST_PROTOCOL + URL_HOST_BASE + "/remote/voice";
const DISPLAYS_REFRESH_MS = 2000;
const DISPLAYS_SILENT_MS = 25000;   // two heartbeats missed: grey
const DISPLAYS_LOST_MS = 60000;     // as displayTimeout of main/displays.go
const DISPLAYS_SETTINGS_PAGE = "#/addons/settings";

// "map" for "#/map", "home" for "#/"
function displaysPageName(page) {
    return String(page || "").replace(/^#\//, "") || "home";
}

/**
 * displaysScreens: the words of the direct keys that name a screen, those rbvoice sends. The
 * single letters and the media keys of a keypad are not screens
 * @param {Object} settings - the "keypad" object of settings/keypad.json
 */
function displaysScreens(settings) {
    return Object.keys((settings || {}).directKey || {}).filter(function (key) {
        return /^[a-z]{3,}$/.test(key);
    });
}

/**
 * displaysRows: the list as shown, by name and then by id so that it does not jump
 * @param {Object} known - id -> { info, heard }: the last answer about each display and, on this
 *                         browser's clock, when RB-01 heard it
 */
function displaysRows(known, now, ownId) {
    const ids = Object.keys(known);
    const names = {};
    ids.forEach(function (id) {
        const name = known[id].info.name.trim().toLowerCase();
        names[name] = (names[name] || 0) + 1;
    });
    return ids.map(function (id) {
        const info = known[id].info;
        const age = Math.max(0, now - known[id].heard);
        return {
            id: id,
            name: info.name,
            address: info.address,
            size: info.width + "x" + info.height,
            audio: info.audio,
            audioAlerts: info.audioAlerts,
            page: displaysPageName(info.page),
            panels: (info.panels || []).join(", "),
            seconds: Math.round(age / 1000),
            silent: age > DISPLAYS_SILENT_MS,
            own: id === ownId,
            twice: info.name.trim() !== "" && names[info.name.trim().toLowerCase()] > 1,
            // The keypad is off on the settings page, and this page takes no remote knob key
            onSettings: info.page === DISPLAYS_SETTINGS_PAGE,
            onDisplays: info.page === DISPLAY_ADDON_PAGE
        };
    }).sort(function (a, b) {
        return a.name.localeCompare(b.name) || (a.id < b.id ? -1 : 1);
    });
}

function DisplaysCtrl($rootScope, $scope, $state, $http, $interval) {

    const name = "displays";
    console.log("Controller " + name);

    $scope.rows = [];
    $scope.loaded = false;
    $scope.error = "";
    $scope.selectedId = null;
    $scope.selected = null;
    $scope.sent = "";
    $scope.sentError = "";
    // $scope.keypadSettings is MainCtrl's, kept up to date by the settings page
    $scope.screens = displaysScreens($scope.keypadSettings);
    $scope.command = { screen: $scope.screens.indexOf("map") >= 0 ? "map" : $scope.screens[0] };

    const known = {};

    function redraw() {
        const now = performance.now();
        Object.keys(known).forEach(function (id) {
            if (now - known[id].heard > DISPLAYS_LOST_MS) {
                delete known[id];
            }
        });
        $scope.rows = displaysRows(known, now, displayIdGet());
        $scope.selected = $scope.rows.find(function (row) { return row.id === $scope.selectedId; }) || null;
        if ($scope.selected === null) {
            $scope.selectedId = null; // it left: nothing is selected, not the next one
        }
    }

    var asking = false;
    function refresh() {
        if (asking) {
            return;
        }
        asking = true;
        $http.get(DISPLAYS_URL, { timeout: 5000 }).then(function (response) {
            const list = angular.fromJson(response.data);
            const now = performance.now();
            Object.keys(known).forEach(function (id) {
                if (!list.hasOwnProperty(id)) {
                    delete known[id];
                }
            });
            Object.keys(list).forEach(function (id) {
                known[id] = { info: list[id], heard: now - list[id].ageMs };
            });
            $scope.error = "";
            $scope.loaded = true;
        }).catch(function () {
            $scope.error = "RB-01 does not answer: this list is getting old";
        }).finally(function () {
            asking = false;
            redraw();
        });
    }

    $scope.select = function (row) {
        $scope.selectedId = row.id;
        $scope.sent = "";
        $scope.sentError = "";
        redraw();
    };

    $scope.title = function (row) {
        return row.name || "no name";
    };

    $scope.canPress = function () {
        return $scope.selected !== null && !$scope.selected.onSettings && !$scope.selected.onDisplays;
    };

    $scope.canShow = function () {
        return $scope.selected !== null && !$scope.selected.onSettings && !!$scope.command.screen;
    };

    function send(source, key, label) {
        const target = $scope.selected;
        $scope.sent = "";
        $scope.sentError = "";
        $http.put(DISPLAYS_REMOTE_URL, JSON.stringify({
            "source": source, "target": target.name, "targetId": target.id, "key": key, "status": 0
        })).then(function () {
            $scope.sent = label + " sent to " + $scope.title(target);
        }, function () {
            $scope.sentError = label + " not sent: RB-01 does not answer";
        });
    }

    /**
     * press: a knob key, as the keypad gives it
     * @param {*} f - KEYPAD_MAPPING_PREV, _TAP or _NEXT; the key sent is the first one mapped to it
     */
    $scope.press = function (f, label) {
        const keys = ($scope.keypadSettings || {})[f];
        if (!$scope.canPress() || !Array.isArray(keys) || keys.length == 0) {
            return;
        }
        send("remote", keys[0], label);
    };

    // The message rbvoice sends for "show <screen>"
    $scope.show = function () {
        if ($scope.canShow()) {
            send("voice", $scope.command.screen, "Show " + $scope.command.screen);
        }
    };

    $scope.keypadFocus = new KeypadFocus($scope, $state, name);

    const timer = $interval(refresh, DISPLAYS_REFRESH_MS);
    $scope.$on("$destroy", function () {
        $interval.cancel(timer);
    });
    refresh();
}
