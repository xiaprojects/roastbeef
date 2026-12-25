/**
 * This file is part of RB.
 *
 * Copyright (C) 2024 XIAPROJECTS SRL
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
 */

AlertsService.prototype = {
    constructor: AlertsService,
};

// Alerts WebSockets
var URL_ALERTS_WS = WS_HOST_PROTOCOL + URL_HOST_BASE + "/alerts";
// The whole list as /getAlerts answers it, on connect and on every change
var URL_ALERTS_LIST_WS = WS_HOST_PROTOCOL + URL_HOST_BASE + "/alerts/ws";

// Every balloon closes by itself after this time
const ALERT_BALLOON_SECONDS = 10;
// A long title shrinks down to this size before the ellipsis cuts it
const ALERT_BALLOON_MIN_FONT_PX = 18;
// The Icon of the mapping by severity: a balloon never covers a more severe one
const ALERT_BALLOON_SEVERITY = ["info", "warning", "danger"];
// The alerts socket carries only new alerts: the state of an alert comes on the list socket
// A socket that closes is opened again after this time
const ALERTS_RECONNECT_SECONDS = 1;
// An alert coming back replays the alarm only if it was inactive for this long
// An engine rule at the edge of a band comes back every few seconds
var ALERT_REPLAY_CLEAR_SECONDS = 60;
// An alerts socket that closes means no alert can reach the pilot any more: that is an avionics failure
// EVENT_TYPE_SYSTEM_DANGER, and the row to use if the mapping never came because the daemon is gone
const AVIONICS_MALFUNCTION_TYPE = 3;
const AVIONICS_MALFUNCTION_TITLE = "AVIONICS MALFUNCTION";
const AVIONICS_MALFUNCTION_ROW = { Text: "Danger", Icon: "danger", Sound: "danger" };

/**
 * AlertsService Service Class
 * Loaded by main.js
 * This Service will connect the WebSocket and wait for events to arrive, on arrival it play sounds, lit the bell and show the balloon
 */
function AlertsService($scope, $http) {
    $scope.alertsMapping = {}; // Translations and other usefull stuff for rendering

    // Load Mapping configuration
    if ($scope.alertsMapping === undefined || Object.keys($scope.alertsMapping).length == 0) {
        $http.get(URL_ALERTSMAPPING_GET).then(function (response) {
            var mapping = angular.fromJson(response.data);
            $scope.alertsMapping = mapping;
        });
    }

    $scope.goToAlerts = function () {
        document.location="#/alerts";
    }

    /**
     * alertMappingRow: the row of an event type
     * A language can be shorter than the enumeration, and the severity shall not depend on the language
     * @param {*} alertType - Enumerate, it is an array balanced with enumeration starting from 0
     * @returns The row, undefined if no language has it
     */
    function alertMappingRow(alertType) {
        var rows = $scope.alertsMapping[navigator.language || navigator.userLanguage];
        if (rows === undefined || rows[alertType] === undefined) {
            // Fallback to English
            rows = $scope.alertsMapping["en-US"];
        }
        return rows === undefined ? undefined : rows[alertType];
    }
    // The top bar colours its ALERTS lamp with the severity the balloon uses
    $scope.alertMappingRow = alertMappingRow;

    var alertBalloon = null; // The element on screen, alertsModal is in index.html
    var alertBalloonTimer = null;

    function hideAlertBalloon() {
        clearTimeout(alertBalloonTimer);
        if (alertBalloon !== null) {
            alertBalloon.remove();
            alertBalloon = null;
        }
    }

    /**
     * showAlertBalloon: one line, colored by severity in alerts.css, closed by the timer or by a click
     * @param {*} alertTitle - Title of the alert, if any
     * @param {*} row - Row of the mapping, undefined if the event type is unknown
     * @param {*} sticky - True: no timer, it stays until a click or until the cause is gone, and no other balloon covers it
     */
    function showAlertBalloon(alertTitle, row, sticky) {
        var severity = row !== undefined ? row.Icon : "warning";
        if (alertBalloon !== null && !sticky && alertBalloon.dataset.sticky === "true") {
            return;
        }
        if (alertBalloon !== null
            && ALERT_BALLOON_SEVERITY.indexOf(alertBalloon.dataset.severity) > ALERT_BALLOON_SEVERITY.indexOf(severity)) {
            return;
        }
        hideAlertBalloon();
        alertBalloon = document.createElement("div");
        alertBalloon.className = "alertsballoon " + severity;
        alertBalloon.dataset.severity = severity;
        alertBalloon.dataset.sticky = sticky ? "true" : "false";
        alertBalloon.textContent = alertTitle || (row !== undefined ? row.Text : "") || "Alert";
        alertBalloon.onclick = hideAlertBalloon;
        document.getElementById("alertsModal").appendChild(alertBalloon);

        var fontSize = parseFloat(getComputedStyle(alertBalloon).fontSize);
        while (alertBalloon.scrollWidth > alertBalloon.clientWidth && fontSize > ALERT_BALLOON_MIN_FONT_PX) {
            fontSize -= 2;
            alertBalloon.style.fontSize = fontSize + "px";
        }

        if (!sticky) {
            alertBalloonTimer = setTimeout(hideAlertBalloon, ALERT_BALLOON_SECONDS * 1000);
        }
    }

    /**
     * pushAlert: System Wide Function to Push Alerts
     * @param {*} alertType - Enumerate to fetch the Audio to be played
     * @param {*} alertTitle - Title of the balloon to be displayed
     * @param {*} newUrl - Future implemetantion, if any redirect the user to the scree, useful for EMS and Dangerous things
     * @param {*} tts - The alert's Tts, the text a voice client (rbvoice) speaks; "" or absent: nobody speaks it
     * @param {*} daemonPlays - The alert's DaemonPlays: true when the daemon plays its sound on the aircraft's audio
     */
    $scope.pushAlert = function (alertType, alertTitle, newUrl, tts, daemonPlays) {
        raiseAlert(alertMappingRow(alertType), alertTitle, false, tts, daemonPlays);

        // Goto Page
        if(newUrl !== undefined && newUrl.length>0){
            document.location = newUrl;
        }
    }

    /**
     * voiceSpeaksAlerts: the last bridge map says that rbvoice speaks the alerts
     * voice_tts is 1 while it does, 0 when its speech is off or failed. An rbvoice from before that
     * key speaks, and is known by its voice_wakeword. False with neither key: nobody speaks
     * It is the last known state: it stays 1 when rbvoice crashes
     */
    var voiceSpeaksAlerts = false;
    function voiceBridgeReceived(bridge) {
        if (bridge === undefined || bridge === null) {
            return;
        }
        voiceSpeaksAlerts = typeof bridge.voice_tts === "number"
            ? bridge.voice_tts >= 0.5
            : typeof bridge.voice_wakeword === "number";
    }
    addEventListener("BridgeUpdated", function (event) {
        voiceBridgeReceived(event.detail);
    });

    /**
     * readVoiceBridge: the bridge socket says nothing on connect, and a restarted daemon has lost the map
     * Until the answer, and without one, the sounds are played
     */
    function readVoiceBridge() {
        voiceSpeaksAlerts = false;
        $http.get(URL_BRIDGE_FLOAT_SET).then(function (response) {
            voiceBridgeReceived(angular.fromJson(response.data));
        }, function (response) {
            // nobody is known to speak
        });
    }

    /**
     * alertSoundWanted: this browser plays the alert's sound
     * One speaker per alert (RB-HLR-ALR-350): while rbvoice is known to speak, the sound of an alert
     * with a Tts is played only if this browser also asks for it with
     * Display_Audio_Alerts_WithTts_Enabled (off by default)
     * A terrain alert the daemon plays on the aircraft's audio (DaemonPlays) is never played
     * here, so that two speakers never play it out of step (TER-500)
     * @param {*} tts - The alert's Tts, "" or absent when nobody speaks it
     * @param {*} daemonPlays - The alert's DaemonPlays, absent from an older daemon
     */
    function alertSoundWanted(tts, daemonPlays) {
        if (localDisplayGetFlag("Display_Audio_Alerts_Enabled") != "true" || daemonPlays === true) {
            return false;
        }
        if (typeof tts === "string" && tts.length > 0 && voiceSpeaksAlerts) {
            return localDisplayGetFlag("Display_Audio_Alerts_WithTts_Enabled") == "true";
        }
        return true;
    }

    /**
     * alertGroupWanted: a grouped row (a callout) is wanted on this display
     * The row's Group names a Switchboard display toggle (SWITCHBOARD_DISPLAY_TOGGLES in
     * switchboard.js), a missing key reads as on. A row without Group is always wanted.
     * RB-HLR-ALR-370, docs/tech-debt/radar-altimeter.md step 2a
     * @param {*} row - Row of the mapping
     */
    function alertGroupWanted(row) {
        if (row === undefined || typeof row.Group !== "string" || row.Group.length == 0) {
            return true;
        }
        if (typeof SWITCHBOARD_DISPLAY_TOGGLES === "undefined" || SWITCHBOARD_DISPLAY_TOGGLES[row.Group] === undefined) {
            return localDisplayGetFlag(row.Group) != "false";
        }
        return localDisplayGetFlag(SWITCHBOARD_DISPLAY_TOGGLES[row.Group].key) != "false";
    }

    var playingUngrouped = false; // the audioproxy plays the sound of an alert with no Group

    /**
     * raiseAlert: sound, bell and balloon of one alert
     * A grouped row (a callout, RB-HLR-ALR-370) plays only while its display flag is on, never
     * cuts the sound of an alert with no Group, lights no bell and shows no balloon
     * @param {*} row - Row of the mapping, undefined if the event type is unknown
     * @param {*} alertTitle - Title of the balloon to be displayed
     * @param {*} sticky - True: the balloon stays, see showAlertBalloon
     * @param {*} tts - The alert's Tts: when not empty rbvoice speaks the alert, see alertSoundWanted
     * @param {*} daemonPlays - The alert's DaemonPlays: the daemon plays it, see alertSoundWanted
     */
    function raiseAlert(row, alertTitle, sticky, tts, daemonPlays) {
        var grouped = row !== undefined && typeof row.Group === "string" && row.Group.length > 0;
        if (row !== undefined && row.Sound !== undefined && row.Sound.length > 0) {
            // AudioProxy HTML Item is in index.html
            var proxy = document.getElementById("audioproxy");
            if (proxy === undefined
            || proxy === false
            || proxy == null
            || !alertSoundWanted(tts, daemonPlays)
            || !alertGroupWanted(row)
            || (grouped && playingUngrouped && !proxy.paused && !proxy.ended)){
                // DOM is not ready, Audio in not enabled on the browser (ex.:Round display),
                // the callout is off here, or a callout would cut an alarm
            }
            else {
            playingUngrouped = !grouped;
            proxy.autoplay = true;
            proxy.src = "sounds/" + row.Sound + ".mp3";
            proxy.load();
            }
        }
        if (grouped) {
            return;
        }
        // Turn on the bell
        $scope.alarmIsLit = true;

        showAlertBalloon(alertTitle, row, sticky);
    }

    var alertsLinksOpen = {}; // socket name to true while it is open
    var avionicsMalfunction = false; // raised, and not yet cleared by both sockets opening again
    var pageUnloading = false; // leaving the page closes the sockets too, that is no failure
    window.addEventListener("beforeunload", function () { pageUnloading = true; });
    window.addEventListener("pagehide", function () { pageUnloading = true; });

    /**
     * alertsLinkOpened: both alert sockets open again clear the malfunction balloon
     * @param {*} name - "alerts" or "list"
     */
    function alertsLinkOpened(name) {
        alertsLinksOpen[name] = true;
        if (name === "alerts") {
            readVoiceBridge();
        }
        if (avionicsMalfunction && alertsLinksOpen.alerts && alertsLinksOpen.list) {
            avionicsMalfunction = false;
            if (alertBalloon !== null && alertBalloon.dataset.sticky === "true") {
                hideAlertBalloon();
            }
        }
    }

    /**
     * alertsLinkClosed: an open alert socket that closes raises the red AVIONICS MALFUNCTION at once
     * Once per outage: the reconnection attempts that fail never opened, so they raise nothing
     * @param {*} name - "alerts" or "list"
     */
    function alertsLinkClosed(name) {
        var wasOpen = alertsLinksOpen[name] === true;
        alertsLinksOpen[name] = false;
        if (!wasOpen || avionicsMalfunction || pageUnloading) {
            return;
        }
        avionicsMalfunction = true;
        // The close comes outside any digest, the bell needs one
        $scope.$applyAsync(function () {
            raiseAlert(alertMappingRow(AVIONICS_MALFUNCTION_TYPE) || AVIONICS_MALFUNCTION_ROW, AVIONICS_MALFUNCTION_TITLE, true);
        });
    }

    var alertStates = null; // Id to {active, clearedAt}, null until the first answer
    // Id to true for the alerts raised, or raised again, since the pilot last saw the alerts page
    var alertsUnseen = {};
    var alertsOnScreen = false; // The alerts page is open: whatever comes is seen

    /**
     * alertsSeen: the alerts page opens (true) or closes (false); opening it sees every alert
     * @param {*} onScreen - True while the alerts page is shown
     */
    $scope.alertsSeen = function (onScreen) {
        alertsOnScreen = onScreen === true;
        if (alertsOnScreen) {
            alertsUnseen = {};
        }
    };

    /**
     * alertUnseen: the alert came, or came back, after the pilot last opened the alerts page
     * @param {*} alert - An alert of the list
     */
    $scope.alertUnseen = function (alert) {
        return alert !== undefined && alert !== null && alertsUnseen[alert.Id] === true;
    };

    /**
     * followAlerts: compare the list with the previous one and replay the alarm of an alert coming back
     * The first answer only records the state, and a new Id has already been announced by the socket
     * @param {*} list - Alerts as /alerts/ws sends them, an older daemon has no Id
     */
    function followAlerts(list) {
        var now = Date.now();
        var states = {};
        var unseen = {};
        list.forEach(function (alert) {
            if (alert.Id === undefined) {
                return;
            }
            var state = { active: alert.Active === true, clearedAt: now };
            var known = alertStates === null ? undefined : alertStates[alert.Id];
            // New, or active again: unseen until the alerts page is opened
            if (!alertsOnScreen && (alertsUnseen[alert.Id] === true || known === undefined
                || (state.active && !known.active))) {
                unseen[alert.Id] = true;
            }
            if (known !== undefined && known.active === state.active) {
                state.clearedAt = known.clearedAt;
            }
            else if (known !== undefined && state.active
                && now - known.clearedAt >= ALERT_REPLAY_CLEAR_SECONDS * 1000) {
                $scope.pushAlert(alert.Type, alert.Title, "", alert.Tts, alert.DaemonPlays);
            }
            states[alert.Id] = state;
        });
        alertStates = states;
        alertsUnseen = unseen;
    }

    /**
     * connectList: the state of the alerts for every page, plates listen to AlertsUpdated
     * The daemon sends the list on connect, so a reconnection catches up by itself
     */
    function connectList() {
        var listSocket = new WebSocket(URL_ALERTS_LIST_WS);

        listSocket.onopen = function (msg) {
            alertsLinkOpened("list");
        };

        listSocket.onclose = function (msg) {
            alertsLinkClosed("list");
            setTimeout(connectList, ALERTS_RECONNECT_SECONDS * 1000);
        };

        listSocket.onmessage = function (msg) {
            var list = JSON.parse(msg.data);
            if (!Array.isArray(list)) {
                return; // a list the daemon could not marshal
            }
            // Inside this digest: a listener shall not call $apply
            $scope.$apply(function () {
                // The last list, for a top bar shown after it came
                $scope.alertsList = list;
                followAlerts(list);
                const proxy = new CustomEvent("AlertsUpdated", { detail: list });
                dispatchEvent(proxy);
            });
        };
    }

    function connect($scope) {
        if (($scope === undefined) || ($scope === null))
            return; // we are getting called once after clicking away from the gps page

        if (($scope.alertsSocket === undefined) || ($scope.alertsSocket === null)) {
            alertsSocket = new WebSocket(URL_ALERTS_WS);
            $scope.alertsSocket = alertsSocket; // store socket in scope for enter/exit usage
        }


        $scope.alertsSocket.onopen = function (msg) {
            alertsLinkOpened("alerts");
        };

        $scope.alertsSocket.onclose = function (msg) {
            alertsLinkClosed("alerts");

            delete $scope.alertsSocket;
            setTimeout(function () { connect($scope); }, 1000);
        };

        $scope.alertsSocket.onerror = function (msg) {
        };

        $scope.alertsSocket.onmessage = function (msg) {
            if (($scope === undefined) || ($scope === null))
                return; // we are getting called once after clicking away from the page
            var k = JSON.parse(msg.data);
            $scope.pushAlert(k.Type, k.Title, "", k.Tts, k.DaemonPlays);
            // Angular UI Updated, due to background WebSocket
            $scope.$apply()
        };
    }

    // Service Startup...
    $scope.alarmIsLit = false;
    connect($scope);
    connectList();
}