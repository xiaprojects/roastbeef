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
 * Community edition will be free for all builders and personal use as defined by the licensing model
 * Dual licensing for commercial agreement is available
 * Please join Discord community
 *
*/

angular.module('appControllers').controller('OtaCtrl', OtaCtrl);

var URL_OTA_REMOTE_GET = URL_HOST_PROTOCOL + URL_HOST_BASE + "/updates/available";
// The packages RB-Cloud has for the product ?model=, not compared with what is installed
var URL_OTA_MODEL_GET = URL_HOST_PROTOCOL + URL_HOST_BASE + "/updates/remote?model=";
// The packages that match each connected device: main/firmwarematch.go
var URL_OTA_MODEL_MATCHES = URL_HOST_PROTOCOL + URL_HOST_BASE + "/updates/remote/matches";
// Install one of them on a device connected by USB, and how it goes: main/firmware.go
var URL_OTA_MODEL_INSTALL = URL_HOST_PROTOCOL + URL_HOST_BASE + "/updates/remote/install";
var URL_OTA_MODEL_STATUS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/updates/remote/status";
var URL_OTA_DEVICES = URL_HOST_PROTOCOL + URL_HOST_BASE + "/devices";
var URL_OTA_REMOTE_POST = URL_HOST_PROTOCOL + URL_HOST_BASE + "/updates/install";



function OtaCtrl($rootScope, $scope, $state, $http, $interval) {

    const name = "ota";

    $state.get(name).onEnter = function () {
        console.log("onEnter" + name);
    };

    $state.get(name).onExit = function () {
        console.log("onExit" + name);
    };

    console.log("Controller " + name);


    $scope.updates = [];
    $scope.updateAvailable = false;
    $scope.currentVersion = "";
    $scope.currentBuild = "";

    // The installed software version, to compare with the manual: Version is the git tag,
    // Build the commit (with -dirty for a modified build). URL_STATUS_GET: services/servicestatus.js
    $http.get(URL_STATUS_GET).then(function (response) {
        var status = angular.fromJson(response.data);
        if (status === undefined || status === null) {
            return;
        }
        $scope.currentVersion = status.Version || "";
        $scope.currentBuild = status.Build || "";
    });


    $http.get(URL_OTA_REMOTE_GET).then(function (response) {
        var db = angular.fromJson(response.data);
        if (db === undefined || Object.keys(db).length == 0) {
            return;
        }
        $scope.updates = db;

        var updatesCount = 0;
        db.forEach(element => {
            if (element.version > element.installed) {
                updatesCount++;
            }
        });

        const key = "ota";
        if (updatesCount > 0) {
            $scope.updateAvailable = true;
        } else {
            $scope.updateAvailable = false;
        }

    });

    // The RB devices connected by USB have their own packages on RB-Cloud. The page opens in AUTO:
    // for each device only the packages that match it, or why there is none. MANUAL has every
    // package, for any device, at the user's risk. In both the user installs and confirms
    // (docs/tech-debt/usb-firmware-update.md, 12.8 and 12.9)
    const REMOTE_MODELS = ["RB-02", "RB-04", "RB-05", "RB-07", "RB-09", "RB-11"];
    $scope.remoteManual = false;
    $scope.remoteOffers = [];
    $scope.remoteUpdates = [];
    $scope.remoteUpdatesLoading = 0;
    function remoteLoad(url, then) {
        $scope.remoteUpdatesLoading++;
        $http.get(url).then(function (response) {
            then(angular.fromJson(response.data) || []);
        }).finally(function () {
            $scope.remoteUpdatesLoading--;
        });
    }
    function remoteOffersLoad() {
        remoteLoad(URL_OTA_MODEL_MATCHES, function (offers) {
            $scope.remoteOffers = offers;
        });
    }
    $scope.remoteManualToggle = function () {
        $scope.remoteManual = !$scope.remoteManual;
        $scope.pendingRemote = null;
        if (!$scope.remoteManual) {
            remoteOffersLoad();
            return;
        }
        $scope.remoteUpdates = [];
        REMOTE_MODELS.forEach(function (model) {
            remoteLoad(URL_OTA_MODEL_GET + encodeURIComponent(model), function (updates) {
                if ($scope.remoteUpdates.some(function (u) { return u.model == model; })) {
                    return; // MANUAL pressed again before the first answer
                }
                updates.forEach(function (update) {
                    update.model = model;
                    $scope.remoteUpdates.push(update);
                });
            });
        });
    };
    remoteOffersLoad();

    $scope.remoteDevices = [];
    $scope.remote = { device: null };
    $scope.pendingRemote = null;
    $scope.remoteStatus = {};
    $scope.remoteDeviceName = function (d) {
        return d.device + " - " + (d.available ? (d.image || "RB-" + d.product) + " " + d.version : "not answering");
    };
    // offer: the device of a match, in AUTO; none in MANUAL, where the user selects it
    $scope.installRemote = function (update, offer) {
        $scope.pendingRemote = { update: update, model: offer ? offer.model : update.model, offer: offer || null };
        $scope.remote.device = offer ? offer.device : null;
        if (offer) {
            return;
        }
        $http.get(URL_OTA_DEVICES).then(function (response) {
            $scope.remoteDevices = angular.fromJson(response.data) || [];
        });
    };
    $scope.cancelRemote = function () {
        $scope.pendingRemote = null;
    };
    // The selected device is not one that the package matches
    $scope.remoteNoMatch = function () {
        const pending = $scope.pendingRemote;
        return !!pending && !!$scope.remote.device && !$scope.remoteOffers.some(function (offer) {
            return offer.device == $scope.remote.device
                && offer.packages.some(function (p) { return p.file == pending.update.file; });
        });
    };
    $scope.confirmRemote = function () {
        const pending = $scope.pendingRemote;
        const device = $scope.remote.device;
        if (!pending || !device) {
            return;
        }
        $scope.pendingRemote = null;
        remoteInstallSend({ model: pending.model, file: pending.update.file, device: device, manual: !pending.offer, erase: false });
    };
    // RB-01 wrote nothing because it cannot keep the settings of the device (firmwaresettings.go):
    // the user can send the same install again and accept that they are lost
    $scope.remoteEraseAsk = function () {
        const sent = $scope.remoteSent, status = $scope.remoteStatus;
        return !!sent && !$scope.pendingRemote && status.state == "failed" && !!status.erase
            && status.file == sent.file && status.device == sent.device;
    };
    $scope.confirmRemoteErase = function () {
        if ($scope.remoteEraseAsk()) {
            remoteInstallSend(Object.assign({}, $scope.remoteSent, { erase: true }));
        }
    };
    $scope.cancelRemoteErase = function () {
        $scope.remoteSent = null;
    };
    $scope.remoteSent = null;
    function remoteInstallSend(request) {
        $scope.remoteSent = request;
        $scope.remoteStatus = {}; // a second press on ERASE sends nothing
        $http.post(URL_OTA_MODEL_INSTALL, JSON.stringify(request)).then(remoteStatusPoll, function (response) {
            $scope.remoteStatus = { state: "failed", message: response.data || "RB-01 does not answer", file: request.file, device: request.device };
        });
    }
    // Once when the page opens, for an install started before; then every second while one runs
    const REMOTE_HELLO_MS = 15000;
    var remoteStatusTimer = null;
    var remoteOffersTimer = null;
    function remoteStatusStop() {
        $interval.cancel(remoteStatusTimer);
        remoteStatusTimer = null;
    }
    function remoteStatusPoll() {
        $http.get(URL_OTA_MODEL_STATUS).then(function (response) {
            $scope.remoteStatus = angular.fromJson(response.data) || {};
            if ($scope.remoteStatus.state != "running") {
                if (remoteStatusTimer && !$scope.$$destroyed) {
                    // just ended: the device says its new version within 10 s of its start
                    remoteOffersTimer = $interval(remoteOffersLoad, REMOTE_HELLO_MS, 1);
                }
                remoteStatusStop();
            } else if (!remoteStatusTimer && !$scope.$$destroyed) {
                remoteStatusTimer = $interval(remoteStatusPoll, 1000);
            }
        });
    }
    remoteStatusPoll();
    $scope.$on('$destroy', function () {
        remoteStatusStop();
        $interval.cancel(remoteOffersTimer);
    });

    // No install while moving: above 10 km/h GPS ground speed the INSTALL and UPDATE buttons
    // are disabled. GPSGroundSpeed is in knots. Without a fix the speed is unknown and the
    // install stays allowed (a hangar with no sky view)
    const OTA_MAX_GROUND_SPEED_KT = 10 / 1.852;
    $scope.otaMoving = false;
    $scope.otaGroundSpeedKmh = 0;
    function otaSpeedCheck(situation) {
        const moving = !!situation && situation.GPSFixQuality > 0
            && situation.GPSGroundSpeed > OTA_MAX_GROUND_SPEED_KT;
        $scope.otaGroundSpeedKmh = moving ? Math.round(situation.GPSGroundSpeed * 1.852) : 0;
        if (moving) {
            // the confirmation of a pending install is withdrawn as well
            $scope.pendingUpdate = null;
        }
        $scope.otaMoving = moving;
    }
    otaSpeedCheck(window.situation);
    function situationUpdated(event) {
        const wasMoving = $scope.otaMoving;
        const wasKmh = $scope.otaGroundSpeedKmh;
        otaSpeedCheck(event.detail);
        if (wasMoving != $scope.otaMoving || wasKmh != $scope.otaGroundSpeedKmh) {
            $scope.$applyAsync();
        }
    }
    addEventListener("SituationUpdated", situationUpdated);
    $scope.$on('$destroy', function () {
        removeEventListener("SituationUpdated", situationUpdated);
    });

    // INSTALL and UPDATE ask first: the press opens the confirmation, CONFIRM sends it
    $scope.pendingUpdate = null;
    $scope.installUpdate = function (element) {
        if ($scope.otaMoving || !(element.version > element.installed)) {
            return;
        }
        $scope.pendingUpdate = element;
    };
    $scope.cancelInstall = function () {
        $scope.pendingUpdate = null;
    };
    $scope.confirmInstall = function () {
        const element = $scope.pendingUpdate;
        $scope.pendingUpdate = null;
        if (!element || $scope.otaMoving || !(element.version > element.installed)) {
            return;
        }
        $http.post(URL_OTA_REMOTE_POST, JSON.stringify(element)).then(function (response) {
            document.location = "#/";
        });
    };
    // Addons Module Navigation, shared with the addons page: plates/js/addons.js
    addonsListLoad($scope, $http);

    // The knob: each addon row, TAP opens it as START does. INSTALL and UPDATE are not stops,
    // a stray press must not start an install. Open question for the owner in
    // docs/tech-debt/keypad-page-navigation.md (Status, ota)
    $scope.keypadFocus = new KeypadFocus($scope, $state, name);
};
