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
 * the names are. A page asked for is shown grey until the display itself reports it.
 * docs/tech-debt/connected-displays.md
 */

angular.module('appControllers').controller('DisplaysCtrl', DisplaysCtrl);

const DISPLAYS_URL = URL_HOST_PROTOCOL + URL_HOST_BASE + "/display";
const DISPLAYS_REMOTE_URL = URL_HOST_PROTOCOL + URL_HOST_BASE + "/remote/voice";
const DISPLAYS_NAVIGATION_URL = "/settings/navigation.json";
const DISPLAYS_TICK_MS = 500;       // the list is asked at each tick while a page is awaited
const DISPLAYS_REFRESH_TICKS = 4;   // and every 2 s otherwise
const DISPLAYS_ANSWER_MS = 5000;    // a display tells its new page within 1 s
const DISPLAYS_BOUNCE_MS = 400;     // a finger that bounces asks for one page, not two
const DISPLAYS_TABS = 3;
// Pages and screen words whose own name reads badly on a key
const DISPLAYS_LABELS = {
    "synthview": "3D", "emsegt": "EGT", "gmetergauge": "G METER", "gmeter": "G METER",
    "turnslip": "TURN SLIP", "switchboard": "SWITCH"
};
const DISPLAYS_SILENT_MS = 25000;   // two heartbeats missed: grey
const DISPLAYS_LOST_MS = 60000;     // as displayTimeout of main/displays.go
const DISPLAYS_SETTINGS_PAGE = "#/addons/settings";

// "map" for "#/map", "home" for "#/"
function displaysPageName(page) {
    return String(page || "").replace(/^#\//, "") || "home";
}

function displaysLabel(word) {
    return DISPLAYS_LABELS.hasOwnProperty(word) ? DISPLAYS_LABELS[word] : word.toUpperCase();
}

// As whichKeywordIsForThisDisplay of js/global.js, for a display of this size
function displaysShape(width, height) {
    return width > height * 1.1 ? "Landscape" : (height > width * 1.1 ? "Portrait" : "Square");
}

/**
 * displaysNeighbour: the page a swipe opens on a display, as keypadSwipe of servicekeypad.js; ""
 * if it opens none
 * @param {string[]} list - the display's navigation list
 */
function displaysNeighbour(list, page, swipe) {
    if (!Array.isArray(list) || list.length == 0) {
        return "";
    }
    const at = list.indexOf(page);
    if (at < 0) {
        return list[0];
    }
    return list[(at + (swipe == SwipeLeft ? list.length - 1 : 1)) % list.length];
}

// The page a direct key opens on a display of this shape, as directKeyHref of servicekeypad.js
function displaysHref(settings, key, shape) {
    const generic = (settings.directKey || {})[key] || {};
    const shaped = (settings["directKey" + shape] || {})[key] || {};
    return shaped.href || generic.href || "";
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
 * displaysRows: the list as shown, by name and then by id so that it does not jump, this display last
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
            page: info.page || "#/",
            label: displaysLabel(displaysPageName(info.page)),
            shape: displaysShape(info.width, info.height),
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
        return (a.own - b.own) || a.name.localeCompare(b.name) || (a.id < b.id ? -1 : 1);
    });
}

function DisplaysCtrl($rootScope, $scope, $state, $http, $interval) {

    const name = "displays";
    console.log("Controller " + name);

    $scope.rows = [];
    $scope.tabs = [];
    $scope.loaded = false;
    $scope.error = "";
    $scope.selectedId = null;
    $scope.selected = null;
    $scope.choosing = false;    // the screens are on the panel in place of the keys
    $scope.round = displaysShape(window.innerWidth, window.innerHeight) == "Square" && window.innerHeight <= 512;
    // $scope.keypadSettings is MainCtrl's, kept up to date by the settings page
    $scope.screens = displaysScreens($scope.keypadSettings).map(function (word) {
        return { word: word, label: displaysLabel(word) };
    });

    const known = {};
    var navigation = {};
    var group = 0;              // the displays on the tabs, when there are more than DISPLAYS_TABS
    var wheel = 0;
    var awaited = null;         // { page, until }: the page asked for and not yet reported
    var back = null;            // { from, to, key }: the last change of page and the key that undoes it
    var message = { text: "", error: false };
    var lastPress = -Infinity;

    function forget() {
        awaited = null;
        back = null;
        message = { text: "", error: false };
    }

    // The page the next key acts on: the one asked for, before the display reports it
    function pageOf(row) {
        return awaited ? awaited.page : row.page;
    }

    function navigationOf(row) {
        return navigation["navigationSort" + row.shape] || navigation.navigationSort;
    }

    function noteNow() {
        const row = $scope.selected;
        if ($scope.error || message.text) {
            return $scope.error ? { text: $scope.error, error: true } : message;
        }
        if (row === null) {
            return { text: $scope.rows.length ? "Select a display" : ($scope.loaded ? "No display is connected" : ""), error: false };
        }
        if (awaited) {
            return { text: "Sent, waiting for the display", error: false };
        }
        if (row.onSettings) {
            return { text: "On Settings: takes no command", error: false };
        }
        if (row.onDisplays) {
            return { text: "On this same page: SCREENS only", error: false };
        }
        return { text: "Shown now, " + row.seconds + " s ago", error: false };
    }

    function redraw() {
        const now = performance.now();
        Object.keys(known).forEach(function (id) {
            if (now - known[id].heard > DISPLAYS_LOST_MS) {
                delete known[id];
            }
        });
        $scope.rows = displaysRows(known, now, displayIdGet());
        if ($scope.rows.length <= DISPLAYS_TABS) {
            $scope.tabs = $scope.rows;
        } else {
            const each = DISPLAYS_TABS - 1; // the last place is for MORE
            group = group % Math.ceil($scope.rows.length / each);
            $scope.tabs = $scope.rows.slice(group * each, (group + 1) * each);
        }
        const row = $scope.rows.find(function (one) { return one.id === $scope.selectedId; }) || null;
        $scope.selected = row;
        if (row === null) {
            $scope.selectedId = null; // it left: nothing is selected, not the next one
            $scope.choosing = false;
            forget();
        } else if (awaited && row.page === awaited.page) {
            awaited = null;
        } else if (awaited && now > awaited.until) {
            message = { text: displaysLabel(displaysPageName(awaited.page)) + " did not open", error: true };
            awaited = null;
        }
        $scope.waiting = awaited !== null;
        $scope.pageNow = $scope.pageLeft = $scope.pageRight = $scope.undoTo = "";
        if (row !== null) {
            const page = pageOf(row);
            $scope.pageNow = displaysLabel(displaysPageName(page));
            if ($scope.canPress()) {
                const left = displaysNeighbour(navigationOf(row), page, SwipeLeft);
                const right = displaysNeighbour(navigationOf(row), page, SwipeRight);
                $scope.pageLeft = left && displaysLabel(displaysPageName(left));
                $scope.pageRight = right && displaysLabel(displaysPageName(right));
                // Not once somebody has moved that display to another page
                $scope.undoTo = back && back.to === page ? displaysLabel(displaysPageName(back.from)) : "";
            }
        }
        $scope.note = noteNow();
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
        forget();
        redraw();
    };

    // The round panel has one key for them all
    $scope.another = function () {
        const at = $scope.rows.findIndex(function (row) { return row.id === $scope.selectedId; });
        $scope.select($scope.rows[(at + 1) % $scope.rows.length]);
    };

    $scope.more = function () {
        group++;
        redraw();
    };

    $scope.title = function (row) {
        return row.name || "no name";
    };

    $scope.canPress = function () {
        return $scope.selected !== null && !$scope.selected.onSettings && !$scope.selected.onDisplays;
    };

    $scope.canShow = function () {
        return $scope.selected !== null && !$scope.selected.onSettings && $scope.screens.length > 0;
    };

    function bounced() {
        const now = performance.now();
        if (now - lastPress < DISPLAYS_BOUNCE_MS) {
            return true;
        }
        lastPress = now;
        return false;
    }

    function send(source, key, label) {
        const target = $scope.selected;
        $http.put(DISPLAYS_REMOTE_URL, JSON.stringify({
            "source": source, "target": target.name, "targetId": target.id, "key": key, "status": 0
        })).catch(function () {
            if ($scope.selectedId === target.id) {
                forget();
                message = { text: label + " not sent: RB-01 does not answer", error: true };
                redraw();
            }
        });
    }

    // The first key mapped to this function, null if none
    function keyFor(f) {
        const keys = ($scope.keypadSettings || {})[f];
        return Array.isArray(keys) && keys.length > 0 ? keys[0] : null;
    }

    /**
     * changePage: sends a key that opens a page and awaits that page
     * @param {string} swipeBack - the function that goes back, "" if only a direct key can
     */
    function changePage(source, key, page, swipeBack) {
        const row = $scope.selected;
        const from = pageOf(row);
        const settings = $scope.keypadSettings || {};
        const direct = Object.keys(settings.directKey || {}).find(function (word) {
            return displaysHref(settings, word, row.shape) === from;
        });
        const undoKey = direct || (swipeBack && keyFor(swipeBack));
        message = { text: "", error: false };
        awaited = page === row.page ? null : { page: page, until: performance.now() + DISPLAYS_ANSWER_MS };
        back = undoKey && page !== from ? { from: from, to: page, key: undoKey } : null;
        send(source, key, displaysLabel(displaysPageName(page)));
        redraw();
    }

    // The previous or the next page of the display's own navigation list
    $scope.turnPage = function (swipe) {
        const key = keyFor(swipe);
        if (!$scope.canPress() || key === null || bounced()) {
            return;
        }
        const list = navigationOf($scope.selected);
        const from = pageOf($scope.selected);
        const page = displaysNeighbour(list, from, swipe);
        if (page === "") {
            message = { text: "This display has no list of pages", error: true };
            redraw();
            return;
        }
        changePage("remote", key, page, list.indexOf(from) < 0 ? "" : (swipe == SwipeLeft ? SwipeRight : SwipeLeft));
    };

    $scope.undo = function () {
        if (!$scope.undoTo || bounced()) {
            return;
        }
        changePage("remote", back.key, back.from, "");
        back = null;
        redraw();
    };

    // A knob key: KEYPAD_MAPPING_PREV, _TAP or _NEXT. What it does is up to the page over there
    $scope.press = function (f, label) {
        const key = keyFor(f);
        if (!$scope.canPress() || key === null || (f == KEYPAD_MAPPING_TAP && bounced())) {
            return;
        }
        message = { text: label + " sent", error: false };
        send("remote", key, label);
        redraw();
    };

    $scope.choose = function (open) {
        if (open && (!$scope.canShow() || bounced())) {
            return;
        }
        $scope.choosing = open;
    };

    // The message rbvoice sends for "show <screen>"
    $scope.show = function (screen) {
        if (!$scope.canShow() || bounced()) {
            return;
        }
        $scope.choosing = false;
        changePage("voice", screen.word, displaysHref($scope.keypadSettings, screen.word, $scope.selected.shape), "");
    };

    $scope.wheelAt = function (offset) {
        const n = $scope.screens.length;
        return $scope.screens[(wheel + offset + n) % n];
    };
    $scope.turnWheel = function (direction) {
        const n = $scope.screens.length;
        wheel = (wheel + direction + n) % n;
    };

    $scope.close = function () {
        document.location = "#/addons";
    };

    $scope.keypadFocus = new KeypadFocus($scope, $state, name);

    $http.get(DISPLAYS_NAVIGATION_URL).then(function (response) {
        navigation = angular.fromJson(response.data) || {};
        redraw();
    });

    var ticks = 0;
    const timer = $interval(function () {
        ticks++;
        if (awaited || ticks % DISPLAYS_REFRESH_TICKS == 0) {
            refresh();
        }
    }, DISPLAYS_TICK_MS, 0, false);
    $scope.$on("$destroy", function () {
        $interval.cancel(timer);
    });
    redraw();
    refresh();
}
