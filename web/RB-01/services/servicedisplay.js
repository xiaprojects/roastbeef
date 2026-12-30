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
 *
 * servicedisplay.js: what this display is, told to RB-01.
 *
 * A heartbeat on the /keypad socket every 10 s, and within 1 s of a change: name, size, sound,
 * page and open panels. The daemon lists the displays it heard in the last minute at GET /display
 * (main/displays.go), for the displays addon. docs/tech-debt/connected-displays.md
 *
 * The name and the id are in this browser's localStorage: each display has its own. Two tabs of
 * one browser share them and count as one display.
 */

const DISPLAY_NAME_KEY = "displayName";
const DISPLAY_ID_KEY = "displayId";
const DISPLAY_DEFAULT_KEY = "displayDefault";
const DISPLAY_NAME_MAX = 32;            // characters, as main/displays.go
const DISPLAY_HEARTBEAT_SECONDS = 10;
const DISPLAY_ADDON_PAGE = "#/addons/displays";

// The name voice commands call this display by, "" if it has none
function displayNameGet() {
    const name = localDisplayGetFlag(DISPLAY_NAME_KEY);
    return name === false ? "" : name;
}

function displayNameStore(name) {
    name = String(name === undefined || name === null ? "" : name).trim().slice(0, DISPLAY_NAME_MAX);
    if (name === "") {
        window.localStorage.removeItem(DISPLAY_NAME_KEY);
    } else {
        window.localStorage.setItem(DISPLAY_NAME_KEY, name);
    }
}

// A knob or an RB-12 on a serial port of RB-01 works the default displays (main/displaycmd.go).
// Off until the pilot switches it on in the settings of this display
function displayDefaultGet() {
    return localDisplayGetFlag(DISPLAY_DEFAULT_KEY) === "true";
}

function displayDefaultStore(on) {
    if (on === true) {
        window.localStorage.setItem(DISPLAY_DEFAULT_KEY, "true");
    } else {
        window.localStorage.removeItem(DISPLAY_DEFAULT_KEY);
    }
}

// Made once. crypto.randomUUID() needs https, and RB-01 is served over http
function displayIdGet() {
    var id = localDisplayGetFlag(DISPLAY_ID_KEY);
    if (id === false || id === "") {
        id = Array.from(crypto.getRandomValues(new Uint8Array(8)), function (n) {
            return n.toString(16).padStart(2, "0");
        }).join("");
        window.localStorage.setItem(DISPLAY_ID_KEY, id);
    }
    return id;
}

// The page without its ?uiSidebarLeft=true, as the navigation list names it
function displayPage() {
    return document.location.hash.split("?")[0] || "#/";
}

/**
 * displayIsTarget: is this message of the /keypad socket for this display?
 * targetId is one display, whatever the names. target is a name: a display with no name, and a
 * message with no target, match everything.
 */
function displayIsTarget(message) {
    if (message.targetId) {
        return message.targetId === displayIdGet();
    }
    const name = displayNameGet().trim().toLowerCase();
    if (!message.target || name === "") {
        return true;
    }
    return String(message.target).trim().toLowerCase() === name;
}

DisplayService.prototype = {
    constructor: DisplayService,
};

/**
 * DisplayService Service Class
 * Loaded by main.js, after the bars: it reads barsAllowed, uiSidebarTop and uiSidebarBottom
 */
function DisplayService($scope) {
    function heartbeat() {
        const panels = [];
        if ($scope.Ui.isActive("uiSidebarLeft")) { panels.push("left"); }
        if ($scope.Ui.isActive("uiSidebarRight")) { panels.push("right"); }
        if ($scope.barsAllowed && $scope.uiSidebarTop) { panels.push("top"); }
        if ($scope.barsAllowed && $scope.uiSidebarBottom) { panels.push("bottom"); }
        return JSON.stringify({
            "type": "heartbeat",
            "id": displayIdGet(),
            "name": displayNameGet(),
            "width": window.innerWidth,
            "height": window.innerHeight,
            "audio": localDisplayGetFlag("Display_Audio_Enabled") == "true",
            "audioAlerts": localDisplayGetFlag("Display_Audio_Alerts_Enabled") == "true",
            "page": displayPage(),
            "panels": panels,
            "default": displayDefaultGet()
        });
    }

    var lastFrame = null;
    var lastSocket = null;
    var lastTime = 0;
    // One look a second finds every change, whoever made it, and limits the frames to one a second
    setInterval(function () {
        const socket = $scope.keypadSocket;     // servicekeypad.js makes a new one after each loss
        if (!socket || socket.readyState !== 1) {
            return; // nothing is queued: the next socket starts with a fresh one
        }
        const frame = heartbeat();
        const now = performance.now();
        if (socket === lastSocket && frame === lastFrame && now - lastTime < (DISPLAY_HEARTBEAT_SECONDS - 0.5) * 1000) {
            return;
        }
        socket.send(frame);
        lastFrame = frame;
        lastSocket = socket;
        lastTime = now;
    }, 1000);
}
