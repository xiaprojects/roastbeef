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

    airfields.js
*/

angular.module('appControllers').controller('AirfieldsCtrl', AirfieldsCtrl); // get the main module controllers set
AirfieldsCtrl.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval']; // Inject my dependencies


var URL_AUTOPILOT_GET = URL_HOST_PROTOCOL + URL_HOST_BASE + "/autopilot";
var URL_AUTOPILOT_SET = URL_HOST_PROTOCOL + URL_HOST_BASE + "/autopilot";
var URL_AIRFIELDS_GET = URL_HOST_PROTOCOL + URL_HOST_BASE + "/settings/db.airfields.json";

var WAYPOINT_STATUS_PATH = 0;       // On the way
var WAYPOINT_STATUS_TARGET = 1;     // Next target
var WAYPOINT_STATUS_PAST = 2;       // Past

// create our controller function with all necessary logic
function AirfieldsCtrl($rootScope, $scope, $state, $http, $interval) {

    /*
    $scope.noSleep = new NoSleep();
    */

    /*****************************************************
     * Sample Data and Defaults
     */


    // Airfields management
    $scope.airfieldsSortByDistance = true;
    $scope.airfields = [
    ];
    $scope.allAirfields = [];   // the whole of db.airfields.json; the list shows 50 or the reachable ones

    // GLIDE: only the airfields a best-glide descent reaches from here, engine out, best first
    // (the highest arrival above the field), with the arrival height in place of the time.
    // The same judgement as the glide range on the map, along the track to each field
    // (glideFieldsInReach, js/glidereach.js; docs/glide-range.md). Recomputed once a second
    // while shown; remembered on this display.
    var AIRFIELDS_GLIDE_SAVED = "stratux.airfields.glide";
    var AIRFIELDS_GLIDE_RECOMPUTE_MS = 1000;
    $scope.airfieldsGlide = localStorage.getItem(AIRFIELDS_GLIDE_SAVED) === "true";
    $scope.glideStatus = null;      // why the glide list is empty: off, nofix, nogrid, low, none
    $scope.glideAltitudeUnit = "ft";
    $scope.glideGrid = null;        // the terrain window, globalTerrainGrid.data (js/global.js)
    var glideComputedAt = 0;

    $scope.situation = window.situation;
    $scope.GPSGroundSpeedReference = GROUND_SPEED_REFERENCE_KT;
    $scope.gpx = { "routes": [] };



    $scope.calcRouting = function (currentTrk, currentAltitude, destElevantion, lat1, lon1, lat2, lon2) {
        var trk = bearing(lon1, lat1, lon2, lat2)
        var newTo = {
            Lon: lon1,
            Lat: lat1,
            trk: trk,
            Ele: destElevantion,
            xtrk: currentTrk - trk,
            hsi: 0,
            dele: destElevantion - currentAltitude,
            dist: distance(lon1, lat1, lon2, lat2) / 1.852
        };
        newTo.hsi = newTo.dist * Math.tan(toRadians(newTo.xtrk));
        if (newTo.dist == 0 || newTo.dele == 0) {
            newTo.slope = 0;
        }
        else {
            // 1925
            var delemeters = (newTo.dele / 32.8084);
            var distmeters = (1.852 * newTo.dist);
            newTo.slope = delemeters / distmeters;
        }
        if (newTo.slope > 99) {
            newTo.slope = 99;
        }
        else
            if (newTo.slope < -99) {
                newTo.slope = -99;
            }


        if (newTo.xtrk > 180) {
            newTo.xtrk = newTo.xtrk - 360;
        }
        if (newTo.xtrk < -180) {
            newTo.xtrk = newTo.xtrk + 360;
        }


        newTo.time = minutesToFly(newTo.dist, $scope.GPSGroundSpeedReference);
        newTo.ete = textBySeconds(newTo.time);
        newTo.ata = textBySeconds(newTo.time + new Date().getHours() * 60 + new Date().getMinutes())



        return newTo;
    }


    $scope.directToNearest = function () {
        var minDistance = 99999999;
        var lastPoint = $scope.directTo;
        var lastTo = $scope.to;
        var lastX = 0;
        var lastY = 0;
        for (var x = 0; x < $scope.gpx.routes.length; x++) {
            for (var y = 0; y < $scope.gpx.routes[x].points.length; y++) {
                var point = $scope.gpx.routes[x].points[y];
                if (point.Status == WAYPOINT_STATUS_PAST) {
                    continue;
                }
                var to = $scope.calcRouting(
                    $scope.situation.GPSTrueCourse - $scope.overrideHSI,
                    $scope.situation.BaroPressureAltitude,
                    point.Ele,
                    $scope.situation.GPSLatitude,
                    $scope.situation.GPSLongitude,
                    point.Lat,
                    point.Lon
                );
                if (minDistance > to.dist) {
                    minDistance = to.dist;
                    lastPoint = point;
                    lastTo = to;
                    lastX = x;
                    lastY = y;
                }
            }
        }
        if (lastPoint.Lat != $scope.directTo.Lat) {
            // Uprade to new point
            $scope.directToWaypoint(lastX, lastY);
        }
    }
    $scope.calculateDistanceFromAirfields = function (airfields) {
            airfields = airfields || $scope.airfields;
            for (var y = 0; y < airfields.length; y++) {
                var orig = {
                    Ele:$scope.situation.GPSAltitudeMSL,
                    Lat:$scope.situation.GPSLatitude,
                    Lon:$scope.situation.GPSLongitude
                }
                var point = airfields[y];
                var routing = $scope.calcRouting(
                    0,
                    orig.Ele,
                    point.Ele,
                    orig.Lat,
                    orig.Lon,
                    point.Lat,
                    point.Lon
                )

                airfields[y].trk = routing.trk;
                airfields[y].dist = routing.dist;
                if ($scope.situation.GPSGroundSpeed > 10) {
                    $scope.GPSGroundSpeedReference = $scope.situation.GPSGroundSpeed;
                }
                else {
                }
                airfields[y].time = minutesToFly(airfields[y].dist, $scope.GPSGroundSpeedReference);
            }
    }


    $scope.reindex = function () {
        // Calc distance and intermediate track
        for (var x = 0; x < $scope.gpx.routes.length; x++) {
            var time = 0;
            var dist = 0;
            for (var y = 0; y < $scope.gpx.routes[x].points.length; y++) {
                var orig = {
                    Ele:$scope.situation.GPSAltitudeMSL,
                    Lat:$scope.situation.GPSLatitude,
                    Lon:$scope.situation.GPSLongitude
                }
                if(y>0) {
                    orig = $scope.gpx.routes[x].points[y - 1];
                }
                var point = $scope.gpx.routes[x].points[y];
                var routing = $scope.calcRouting(
                    0,
                    orig.Ele,
                    point.Ele,
                    orig.Lat,
                    orig.Lon,
                    point.Lat,
                    point.Lon
                )

                $scope.gpx.routes[x].points[y].trk = routing.trk;
                $scope.gpx.routes[x].points[y].dist = routing.dist;
                if ($scope.situation.GPSGroundSpeed > 10) {
                    $scope.GPSGroundSpeedReference = $scope.situation.GPSGroundSpeed;
                }
                else {
                    /*
                    $scope.gpx.routes[x].points[y].time = 0;
                    $scope.gpx.routes[x].points[y].ete = 0;
                    $scope.gpx.routes[x].points[y].ata = 0;
                    */
                }
                $scope.gpx.routes[x].points[y].time = minutesToFly($scope.gpx.routes[x].points[y].dist, $scope.GPSGroundSpeedReference);
                $scope.gpx.routes[x].points[y].ete = textBySeconds($scope.gpx.routes[x].points[y].time);
                $scope.gpx.routes[x].points[y].ata = textBySeconds($scope.gpx.routes[x].points[y].time + new Date().getHours() * 60 + new Date().getMinutes())

                time += $scope.gpx.routes[x].points[y].time;
                dist += $scope.gpx.routes[x].points[y].dist;
            }
            $scope.gpx.routes[x].dist = dist;
            $scope.gpx.routes[x].time = time;
        }

        // Assign index for HTML
        for (var x = 0; x < $scope.gpx.routes.length; x++) {
            for (var y = 0; y < $scope.gpx.routes[x].points.length; y++) {
                $scope.gpx.routes[x].points[y].index = y;
                if ($scope.gpx.routes[x].points[y].Status == WAYPOINT_STATUS_PATH) {
                    $scope.gpx.routes[x].points[y].style = "";
                }
                if ($scope.gpx.routes[x].points[y].Status == WAYPOINT_STATUS_TARGET) {
                    $scope.gpx.routes[x].points[y].style = "background-color:#4cd964;";
                    $scope.directTo = $scope.gpx.routes[x].points[y];
                }
                if ($scope.gpx.routes[x].points[y].Status == WAYPOINT_STATUS_PAST) {
                    $scope.gpx.routes[x].points[y].style = "background-color:lightgray;";
                }
            }
            $scope.gpx.routes[x].index = x;
        }
    }
    $scope.gpxImportData = function (gpxParserInstance) {

        // Multi routing will be managed in the future: Client side is ready, Server side requires some ehancements
        $scope.gpx.routes = [];

        for (var x = 0; x < gpxParserInstance.routes.length; x++) {
            var route = {
                "points": [],
                "index": $scope.gpx.routes.length,
                "Cmt": gpxParserInstance.routes[x].cmt ? gpxParserInstance.routes[x].cmt : gpxParserInstance.routes[x].name,
                "name": gpxParserInstance.routes[x].name,
                "desc": gpxParserInstance.routes[x].desc ? gpxParserInstance.routes[x].desc : "",
                "time": 0,
                "dist": 0
            }

            for (var y = 0; y < gpxParserInstance.routes[x].points.length; y++) {
                var point = {
                    "trk": 0,
                    "dist": 0,
                    "slope": 0,
                    "ete": 0,
                    "ata": 0,
                    "className": "keypadSelectedNo",
                    "time": 0,
                    "Status": gpxParserInstance.routes[x].points[y].Status ? gpxParserInstance.routes[x].points[y].Status : 0,
                    "Lat": gpxParserInstance.routes[x].points[y].lat ? gpxParserInstance.routes[x].points[y].lat : gpxParserInstance.routes[x].points[y].Lat,
                    "Lon": gpxParserInstance.routes[x].points[y].lon ? gpxParserInstance.routes[x].points[y].lon : gpxParserInstance.routes[x].points[y].Lon,
                    "Ele": parseInt(((gpxParserInstance.routes[x].points[y].ele ? gpxParserInstance.routes[x].points[y].ele * 3.28084 : gpxParserInstance.routes[x].points[y].Ele))),
                    "Cmt": gpxParserInstance.routes[x].points[y].cmt ? gpxParserInstance.routes[x].points[y].cmt : (gpxParserInstance.routes[x].points[y].Cmt ? gpxParserInstance.routes[x].points[y].Cmt : gpxParserInstance.routes[x].points[y].name),
                    "name": gpxParserInstance.routes[x].points[y].name ? gpxParserInstance.routes[x].points[y].name : "",
                    "desc": gpxParserInstance.routes[x].points[y].desc ? gpxParserInstance.routes[x].points[y].desc : "",
                    "index": route.points.length
                }
                route.points.push(point);
            }
            $scope.gpx.routes.push(route);
        }
        $scope.reindex();
    }

    
    $scope.uploadWaypoints = function () {
        if ($scope.gpx.routes.length > 0) {
            $scope.engageAutopilot($scope.gpx.routes[0].points);        
        }
    }

    $scope.engageAutopilot = function (points) {
        if (points.length > 0) {
            var msg = JSON.stringify(points);
            $http.post(URL_AUTOPILOT_SET, msg).then(function (response) {
                // if the upload is positive, check for TARGET, if there is any, Start() navigation
                var foundTarget = -1;
                for (var x = 0; x < $scope.gpx.routes.length; x++) {
                    for (var y = 0; y < $scope.gpx.routes[x].points.length; y++) {
                        if ($scope.gpx.routes[x].points[y].Status == WAYPOINT_STATUS_TARGET) {
                            foundTarget = y;
                        }
                    }
                }
                if (foundTarget >= 0) {
                    $http.put(URL_AUTOPILOT_SET, "").then(function (response) {
                    });
                }
                else {
                    $scope.autopilotStop();
                }
            });
        }
    }

    $scope.directToAirfield = function(point) {
        if (point == null) return; // knob tapped before an airfield is selected
        point.Status = WAYPOINT_STATUS_TARGET
        // db.airfields.json stores Ele in metres; a route waypoint's Ele is feet
        // (Waypoint.Ele in main/autopilot.go). 0 stays 0, "no altitude".
        var target = Object.assign({}, point, { Ele: Math.round((Number(point.Ele) || 0) * 3.28084) });
        $scope.gpxImportData({
            "routes": [{
                "points": [  {
                    "Lat": $scope.situation.GPSLatitude,
                    "Lon": $scope.situation.GPSLongitude,
                    "Ele": $scope.situation.BaroPressureAltitude,
                    "Status": WAYPOINT_STATUS_PAST,
                    "Cmt": "Current Position"
                 },  target],
                "index": 0,
                "Cmt": point.Cmt,
                "name": point.Cmt,
                "desc": point.Cmt,
                "time": 0,
                "dist": 0
            }]
        });
        $scope.uploadWaypoints();
        // Autoselect the HSI
        window.setTimeout(()=>{
            document.location="#/hsi"
        },500);
        

    }


    /*****************************************************
     *  Controller routines
     */
    $state.get('airfields').onEnter = function () {
        // everything gets handled correctly by the controller
    };

    $state.get('airfields').onExit = function () {
		removeEventListener("SituationUpdated", situationUpdated);
		removeEventListener("SituationUpdated", glideSituationUpdated);
    };


    // The knob: the sort toggle, then each airfield row; TAP on a row sets a direct-to it, as a
    // touch does. No row has the focus on entry, so a stray press flies nowhere
    // (docs/tech-debt/keypad-page-navigation.md, phase 5)
    $scope.keypadFocus = new KeypadFocus($scope, $state, "airfields");

    /*****************************************************
     * Replicate the AHRS
     */
    // GPS/AHRS Controller tasks go here

    /*****************************************************
     * Situation Update
     */
   
    /*****************************************************
    * Init
    */


    //$scope.tickForAll();

    // GPS Controller tasks

    function formatAirfieldNameByItem(element) {
        var Cmt = "";
        Cmt += (element.name === undefined ? "" : element.name);
        Cmt += (element.local_code === undefined ? "" : ", " + element.local_code);
        Cmt += (element.gps_code === undefined ? "" : ", " + element.gps_code);
        return Cmt;
    }

    function calculateQFU(element) {
        var QFU = "";
        if (element.QFU !== undefined && element.QFU != "") {
            var heading10 = parseInt(element.QFU);
            if (heading10 > 18) {
                QFU = "" + (heading10 - 18) + "/" + heading10;
            }
            else {
                QFU = "" + (heading10) + "/" + (heading10 + 18);
            }
        }
        return QFU;
    }

    $scope.airfieldsToggleGlide = function () {
        $scope.airfieldsGlide = !$scope.airfieldsGlide;
        localStorage.setItem(AIRFIELDS_GLIDE_SAVED, $scope.airfieldsGlide ? "true" : "false");
        $scope.airfieldsShow();
    };

    $scope.glideStatusText = function () {
        switch ($scope.glideStatus) {
            case "off": return "Glide help is off: Settings, Aircraft, Best Glide";
            case "nofix": return "No GPS fix: glide reach unknown";
            case "nogrid": return "No terrain data: glide reach unknown";
            case "low": return "Below the glide clearance: no airfield in reach";
            case "none": return "NO AIRFIELD IN GLIDE REACH";
        }
        return "Computing glide reach";
    };

    // The list on show: the reachable airfields in GLIDE, otherwise the first 50 by distance or name
    $scope.airfieldsShow = function () {
        if ($scope.airfieldsGlide) {
            $scope.airfieldsGlideUpdate(true);
            return;
        }
        $scope.calculateDistanceFromAirfields($scope.allAirfields);
        var list = $scope.allAirfields.slice();
        if ($scope.airfieldsSortByDistance == true) {
            list.sort((a, b) => a.dist - b.dist);
        } else {
            list.sort((a, b) => a.Cmt.localeCompare(b.Cmt));
        }
        // Trim the list to the first 50 results
        list = list.slice(0, 50);
        for (var x = 0; x < list.length; x++) {
            list[x].index = x;
        }
        $scope.airfields = list;
    };

    function glideList(situation, params) {
        var wind = (params.useWind && situation.WindValid) ? { from: situation.WindDirection, speed: situation.WindSpeed } : null;
        var reach = glideFieldsInReach($scope.glideGrid, situation.GPSLatitude, situation.GPSLongitude,
            situation.GPSAltitudeMSL, params, wind, $scope.allAirfields);
        if (reach.status != "ok") {
            $scope.glideStatus = reach.status;
            return [];
        }
        $scope.glideStatus = reach.fields.length ? null : "none";
        if (situation.GPSGroundSpeed > 10) {
            $scope.GPSGroundSpeedReference = situation.GPSGroundSpeed;
        }
        return reach.fields.map(function (r, x) {
            var point = r.field;
            point.trk = r.trackDeg;
            point.dist = r.distM / 1852;
            point.time = minutesToFly(point.dist, $scope.GPSGroundSpeedReference);
            point.glideArrival = pilotDisplayedAltitudeFromMeters(r.arrivalAglFt * 0.3048);
            point.index = x;
            return point;
        });
    }

    // force: now, whatever the time of the last one (a toggle, a new terrain window)
    $scope.airfieldsGlideUpdate = function (force) {
        var now = Date.now();
        if (!force && now - glideComputedAt < AIRFIELDS_GLIDE_RECOMPUTE_MS) {
            return;
        }
        glideComputedAt = now;
        var unit = String(window.aircraftData?.units?.altimeter ?? "meters").toLowerCase();
        $scope.glideAltitudeUnit = unit.startsWith("f") ? "ft" : "m";
        var s = $scope.situation;
        var params = glideParameters(window.aircraftData);
        if (!params.enabled) {
            $scope.glideStatus = "off";
            $scope.airfields = [];
            return;
        }
        if (!s || !(s.GPSFixQuality > 0)) {
            $scope.glideStatus = "nofix";
            $scope.airfields = [];
            return;
        }
        $scope.airfields = glideList(s, params);
        // Asking on every update is what moves the window as the aircraft flies on
        globalLoadTerrainGrid(s.GPSLatitude, s.GPSLongitude).then(function (grid) {
            if (grid === $scope.glideGrid || !$scope.airfieldsGlide) {
                return;
            }
            $scope.glideGrid = grid;
            $scope.airfields = glideList($scope.situation, glideParameters(window.aircraftData));
            $scope.$applyAsync();
        }).catch(function (error) {
            console.warn("Airfields glide reach: no terrain", error);
        });
    };

    $scope.airfieldsReload = function () {
        $http.get(URL_AIRFIELDS_GET).then(function (response) {
            var status = angular.fromJson(response.data);
            if (status.length > 0) {
                $scope.allAirfields = [];
                status.forEach(element => {
                    element.Cmt = formatAirfieldNameByItem(element);
                    element.QFU = calculateQFU(element);
                    $scope.allAirfields.push(element);
                });
                $scope.airfieldsShow();
            }
    });        
    }
    // Try to wait for situation update, this will allow to calculate also the first point
    function situationUpdated(event) {

		if (($scope === undefined) || ($scope === null) || $state.current.controller != 'AirfieldsCtrl') {
			removeEventListener("SituationUpdated", situationUpdated);
			return; // we are getting called once after clicking away from the status page
		}

        $scope.situation = event.detail;
        
        $scope.airfieldsReload();

        removeEventListener("SituationUpdated", situationUpdated);
	}

    addEventListener("SituationUpdated", situationUpdated);

    // GLIDE follows the aircraft: the list is recomputed at most once a second
    function glideSituationUpdated(event) {
        if (($scope === undefined) || ($scope === null) || $state.current.controller != 'AirfieldsCtrl') {
            removeEventListener("SituationUpdated", glideSituationUpdated);
            return;
        }
        $scope.situation = event.detail;
        if (!$scope.airfieldsGlide || $scope.allAirfields.length == 0) {
            return;
        }
        var before = glideComputedAt;
        $scope.airfieldsGlideUpdate(false);
        if (glideComputedAt != before) {
            $scope.$applyAsync();
        }
    }
    addEventListener("SituationUpdated", glideSituationUpdated);

}

