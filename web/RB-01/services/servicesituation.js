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
    servicesituation.js: spread situation across screens without websocket subscription everytime
    Features:
        - Websocket connects and receive
        - Max, Min
        - Threshold to avoid cpu consumption
        - Wind estimate (WindSpeed, WindDirection, WindValid, WindSource), see windestimator.js
        - Magnetic variation at the aircraft (MagneticVariation, MagneticVariationValid,
          MagneticVariationExpired), see variation.js
*/


SituationService.prototype = {
    constructor: SituationService,
};



/**
 * SituationService Service Class
 * Loaded by main.js
 * This Service will connect the WebSocket and wait for events to arrive, spreads if threshold
 */
function SituationService($scope, $http) {
    function connect($scope) {
        if (($scope === undefined) || ($scope === null))
            return; // we are getting called once after clicking away from the gps page

        if (($scope.situationSocket === undefined) || ($scope.situationSocket === null)) {
            situationSocket = new WebSocket(URL_GPS_WS);
            $scope.situationSocket = situationSocket; // store socket in scope for enter/exit usage
        }


        $scope.situationSocket.onopen = function (msg) {
        };

        $scope.situationSocket.onclose = function (msg) {
            bridgeQNHReset();
            bridgeWindReset();
            baroReset();
            delete $scope.situationSocket;
            setTimeout(function () { connect($scope); }, 1000);
        };

        $scope.situationSocket.onerror = function (msg) {
        };

        $scope.situationByPilot = {
            QNH: 1013.25,
            AutoQNH: true,
            // The altitude bug, feet on the altimeter's QNH; 0 = off. Not kept across
            // a reboot, like the QNH (owner decision 2026-11-24), but kept when only
            // this socket reconnects
            SelectedAltitudeFt: $scope.situationByPilot ? $scope.situationByPilot.SelectedAltitudeFt : 0
        };

        function situationUpdatedByPilot(event) {
            Object.keys(event.detail).forEach(element => {
                $scope.situationByPilot[element] = event.detail[element];
            });
            // RB-Addons: a knob turn is a real, pilot-set QNH; publish it without
            // waiting for the next situation frame. The AUTO button carries no QNH
            // key, so its recomputed value is published by onmessageTick instead.
            if (event.detail.hasOwnProperty("QNH")) {
                bridgeQNHValid = true;
                bridgeQNHAuto = 0;
                bridgeQNHPublish($scope.situationByPilot.QNH);
            }
            if (event.detail.hasOwnProperty("SelectedAltitudeFt")) {
                bridgeSelectedAltitudePublish($scope.situationByPilot.SelectedAltitudeFt);
            }
            // Trigger the update
            $scope.sendSituationTimer = 0;
        }

        addEventListener("SituationUpdatedByPilot", situationUpdatedByPilot);

        // The selected altitude lives on the daemon's bridge, so every display shows
        // the one the pilot set on any of them, and the ALTSEL callout reads it
        // (main/ems.go). A display that starts, or a daemon that restarted, takes
        // what the bridge holds; missing there is off.
        function bridgeUpdated(event) {
            var value = event.detail ? event.detail[BRIDGE_SELECTED_ALTITUDE_KEY] : undefined;
            value = typeof value === "number" && isFinite(value) && value > 0 ? value : 0;
            if (bridgeSelectedAltitudeTimer !== null) {
                return; // our own change is on its way: do not step back to the old one
            }
            if (value !== $scope.situationByPilot.SelectedAltitudeFt) {
                $scope.situationByPilot.SelectedAltitudeFt = value;
                $scope.sendSituationTimer = 0;
            }
        }
        addEventListener("BridgeUpdated", bridgeUpdated);
        // The bridge socket sends only on a change: read what it holds now
        $http.get(URL_BRIDGE_FLOAT_SET).then(function (response) {
            if (response.data !== null && typeof response.data === "object") {
                bridgeUpdated({ detail: response.data });
            }
        }, function (response) {
        });

        $scope.sendSituationTimer = 0;
        $scope.sendSituationBusy = false;
        $scope.situationSocket.onmessage = function (msg) {
            if (($scope === undefined) || ($scope === null))
                return; // we are getting called once after clicking away from the page
            var situation = angular.fromJson(msg.data);

            var now = Date.now();
            if ($scope.sendSituationBusy == false && (now - $scope.sendSituationTimer >= 100 || now - $scope.sendSituationTimer < 0)) {
                $scope.sendSituationBusy = true;
                $scope.sendSituationTimer = now;
                requestAnimationFrame(() => {
                    $scope.sendSituationBusy = false;
                    $scope.situationSocket.onmessageTick(situation);    
                });
            }
        };

        $scope.lastUpdateTime = 0;
        $scope.situationSocket.onmessageTick = function (situation) {
            // Every frame, not only the published ones: the estimator keeps its
            // own one-per-second samples on the GPS clock
            situationVariation(situation);
            // Every frame too: a barometer that stopped is seen from the frames
            // that keep arriving with its old time stamp
            situationBaro(situation, Date.now());
            windEstimator.observe(situation);

            // Filter to avoid blow up CPU
            const oldSituation = window.situation;
            const newSituation = situation;
            const ahrsThreshold = 1;
            const altitudeThreshold = 50 / 3.2808;
            // A barometer going stale, or coming back, is published at once rather
            // than with the next 1 s refresh
            const requireRefresh = globalCompareSituationsIfNeedRefresh(oldSituation, newSituation, ahrsThreshold, altitudeThreshold)
                || oldSituation.BaroStatus !== newSituation.BaroStatus;
            var now = Date.now();
            if (requireRefresh == true || now - $scope.lastUpdateTime >= 1000) {
                $scope.lastUpdateTime = now;
                // RB-Addons
                if (
                    situation.BaroValid === true
                    &&
                    situation.GPSFixQuality > 0
                    &&
                    $scope.situationByPilot.AutoQNH == true
                    &&
                    situation.hasOwnProperty("BaroVerticalSpeed") && Math.abs(situation.BaroVerticalSpeed) < 200
                ) {
                    var altitudeVsMillibar = 27 + situation.GPSAltitudeMSL / 1500;
                    var a = (situation.BaroPressureAltitude / altitudeVsMillibar).toFixed(0);
                    var b = (situation.GPSAltitudeMSL / altitudeVsMillibar).toFixed(0);
                    var c = (b - a);
                    situation.QNH = 1013.25 + c;
                    $scope.situationByPilot.QNH = situation.QNH;
                    bridgeQNHValid = true;
                    bridgeQNHAuto = 1;
                }
                else {
                    situation.QNH = $scope.situationByPilot.QNH;
                }
                // Wind calculation
                situationWind(situation);
                // Speed source for the plates
                situationSpeed(situation);
                situation.AutoQNH = $scope.situationByPilot.AutoQNH;
                situation.SelectedAltitudeFt = $scope.situationByPilot.SelectedAltitudeFt;
                // RB-Addons: share the QNH in use with 3rd party addons
                bridgeQNHPublish(situation.QNH);


                window.situation = situation;
                const proxy = new CustomEvent("SituationUpdated", { detail: situation });
                dispatchEvent(proxy);

            }
            // GMeter Buzzer Play
            // TODO: flight test and configuration switch
            // Temporary  moved inside the G-Meter
            if(localDisplayGetFlag("Display_Audio_GLoad_Enabled") == "true") {
                window.gMeterBuzzerPlayer.beepWithGLoadFactor(situation.AHRSGLoad);
            }
        };
    }

    // Is the barometric altitude current, and does it come from a barometer?
    // RB-HLR-ALT-070 and RB-HLR-ALT-130. The daemon stamps every measurement on
    // its own uptime clock (BaroLastMeasurementTime) and names the source
    // (BaroSourceType: 1 the unit's own sensor, 2 an OGN tracker, 3 $PGRMZ from
    // a SoftRF or FLARM, 4 estimated from nearby ADS-B traffic, 5 the EFIS air
    // data over CAN, 6 an RB-02 $RBAIR: the backup barometers of the attitude
    // source list, main/barosource.go). The stamp cannot
    // be compared with the browser's clock, so a barometer that stopped is one
    // whose stamp has not changed for BARO_STALE_MS of browser time: 1 s for the
    // unit's sensor, read at 10 Hz, 3 s for the NMEA ones, which send at 1 Hz (the
    // GPS currency limit for the same reason, RB-HLR-SIT-070). The EFIS one is
    // written at 10 Hz by the daemon; the RB-02 sends at 10 Hz over a console
    // that can hold a sentence back, so 2 s.
    //   BaroStatus  "ok"     current, from a barometer
    //               "stale"  a barometer that has stopped (or is rejecting its
    //                        readings, RB-HLR-ALT-030/035): BARO FAIL
    //               "none"   no barometer, or only the ADS-B estimate: NO BARO
    //   BaroValid   BaroStatus == "ok"
    var BARO_STALE_MS = { 1: 1000, 2: 3000, 3: 3000, 5: 1000, 6: 2000 };
    var BARO_ZERO_TIME = "0001-01-01T00:00:00Z"; // Go's zero time: never measured
    var baroStamp = null;
    var baroStampSeenAt = 0;

    function baroReset() {
        baroStamp = null;
        baroStampSeenAt = 0;
    }

    function situationBaro(situation, now) {
        const stamp = situation.BaroLastMeasurementTime;
        if (stamp !== baroStamp) {
            baroStamp = stamp;
            baroStampSeenAt = now;
        }
        const limit = BARO_STALE_MS[situation.BaroSourceType];
        if (limit === undefined || typeof stamp !== "string" || stamp === "" || stamp === BARO_ZERO_TIME) {
            situation.BaroStatus = "none";
        }
        else if (now - baroStampSeenAt > limit || !isFinite(situation.BaroPressureAltitude)) {
            situation.BaroStatus = "stale";
        }
        else {
            situation.BaroStatus = "ok";
        }
        situation.BaroValid = situation.BaroStatus == "ok";
    }

    // RB-Addons: publish the QNH in use on the addons bridge, so 3rd party addons
    // and external probes can read it from GET /bridge/float or /bridge/float/ws.
    // autoqnh is the provenance of the value: 1 = derived by the auto branch,
    // 0 = dialled by the pilot. It is not situationByPilot.AutoQNH, which only
    // says the pilot has not overridden.
    // One hPa of auto QNH is only ~27ft of GPS altitude, which is inside normal
    // GPS vertical noise, so the value dithers between two steps whenever it sits
    // on a rounding boundary. Every accepted POST makes the daemon re-broadcast
    // the whole bridge map to every websocket client, so a plain change detector
    // is not enough on its own.
    var BRIDGE_QNH_MIN_INTERVAL = 2000;
    var bridgeQNHValid = false;
    var bridgeQNHAuto = 0;
    var bridgeQNHSent = null;
    var bridgeQNHSentAuto = null;
    var bridgeQNHPending = null;
    var bridgeQNHPendingAuto = 0;
    var bridgeQNHLastPost = 0;
    var bridgeQNHTimer = null;

    function bridgeQNHReset() {
        // The daemon keeps the bridge map in RAM only, so a restart wipes it and
        // drops this socket: forget what we sent and republish once the altimeter
        // has a real QNH again.
        bridgeQNHValid = false;
        bridgeQNHSent = null;
        bridgeQNHSentAuto = null;
        bridgeQNHPending = null;
        if (bridgeQNHTimer !== null) {
            clearTimeout(bridgeQNHTimer);
            bridgeQNHTimer = null;
        }
    }

    function bridgeQNHPublish(qnh) {
        // Never the 1013.25 initialiser, and never a NaN: JSON.stringify writes
        // NaN as null and the daemon would decode it as a QNH of 0
        if (bridgeQNHValid == false || typeof qnh !== "number" || isFinite(qnh) == false)
            return;
        if (qnh === bridgeQNHSent && bridgeQNHAuto === bridgeQNHSentAuto) {
            bridgeQNHPending = null; // dithered back to what the daemon already has
            return;
        }
        bridgeQNHPending = qnh;
        bridgeQNHPendingAuto = bridgeQNHAuto;
        bridgeQNHFlush();
    }

    function bridgeQNHFlush() {
        if (bridgeQNHPending === null)
            return;
        var now = Date.now();
        var elapsed = now - bridgeQNHLastPost;
        if (elapsed >= 0 && elapsed < BRIDGE_QNH_MIN_INTERVAL) {
            if (bridgeQNHTimer === null) {
                bridgeQNHTimer = setTimeout(function () {
                    bridgeQNHTimer = null;
                    bridgeQNHFlush();
                }, BRIDGE_QNH_MIN_INTERVAL - elapsed);
            }
            return; // the trailing flush sends the settled value
        }
        var qnh = bridgeQNHPending;
        var auto = bridgeQNHPendingAuto;
        bridgeQNHPending = null;
        bridgeQNHSent = qnh;
        bridgeQNHSentAuto = auto;
        bridgeQNHLastPost = now;
        var msg = JSON.stringify({ "qnh": qnh, "autoqnh": auto });
        $http.post(URL_BRIDGE_FLOAT_SET, msg).
            then(function (response) {
            }, function (response) {
                // Let the next update retry, unless something newer went out already
                if (bridgeQNHSent === qnh && bridgeQNHSentAuto === auto)
                    bridgeQNHSent = null;
            });
    }

    // The altitude bug on the bridge, as selected_altitude_ft (0 = off): the ALTSEL
    // callout of main/ems.go reads it. A knob turned fast sends only where it stops.
    var BRIDGE_SELECTED_ALTITUDE_KEY = "selected_altitude_ft";
    var BRIDGE_SELECTED_ALTITUDE_DELAY = 300; // ms after the last step
    var bridgeSelectedAltitudeTimer = null;

    function bridgeSelectedAltitudePublish(value) {
        if (bridgeSelectedAltitudeTimer !== null) {
            clearTimeout(bridgeSelectedAltitudeTimer);
        }
        bridgeSelectedAltitudeTimer = setTimeout(function () {
            var msg = {};
            msg[BRIDGE_SELECTED_ALTITUDE_KEY] = value;
            $http.post(URL_BRIDGE_FLOAT_SET, JSON.stringify(msg)).
                then(function (response) {
                    bridgeSelectedAltitudeTimer = null;
                }, function (response) {
                    bridgeSelectedAltitudeTimer = null;
                });
        }, BRIDGE_SELECTED_ALTITUDE_DELAY);
    }

    // Wind estimate, from windestimator.js (fed by onmessageTick):
    //   "tas": airspeed + GPS fit over a course change, no heading involved,
    //          held through straight flight (15 min / 2000 ft);
    //   "ias": otherwise the compass triangle, airspeed along AHRSMagHeading,
    //          averaged over 45 s of steady flight, turns left out;
    //   "gs":  the same with the ground speed standing in for a missing airspeed.
    // AHRSMagHeading is magnetic; the triangle turns it true with the variation
    // (situationVariation). Where none is known it is taken as true, which is
    // what the magnetometer addon's OFFSET FROM GPS TRACK makes it there.
    // IndicatedAirSpeed comes from an external board in knots, like GPSGroundSpeed.
    // WindDirection is where the wind blows FROM, true, like a METAR. The four
    // fields are written on every frame so a consumer never reads a stale estimate.
    var windEstimator = new WindEstimator();
    window.windEstimator = windEstimator; // diagnostics: tasScale, fit
    function situationWind(situation) {
        var wind = windEstimator.estimate(situation);
        situation.WindValid = wind.valid;
        situation.WindSpeed = wind.speed;
        situation.WindDirection = wind.direction;
        situation.WindSource = wind.source;
        bridgeWindPublish(wind);
    }

    // RB-Addons: publish the wind estimate on the addons bridge, the same way as
    // the QNH, so the daemon logs it (bridgefloat table, on change only) and 3rd
    // party addons read it from GET /bridge/float or /bridge/float/ws:
    //   windvalid     1 = estimate in use, 0 = none
    //   windspeed     knots, whole
    //   winddirection degrees true the wind blows FROM, whole, 0..359
    //   windsource    1 = "tas", 2 = "ias", 3 = "gs", 0 = none
    // Without an estimate only windvalid and windsource go out: the last speed and
    // direction stay in the map, read them together with windvalid.
    // Rounded to whole units so the change detector does not post the noise of
    // the averaging, and throttled like the QNH because every accepted POST makes
    // the daemon re-broadcast the whole bridge map.
    var BRIDGE_WIND_MIN_INTERVAL = 2000;
    var BRIDGE_WIND_SOURCES = { "tas": 1, "ias": 2, "gs": 3 };
    var bridgeWindSent = null;    // JSON of the last accepted or in-flight POST
    var bridgeWindPending = null; // values waiting for the interval to pass
    var bridgeWindLastPost = 0;
    var bridgeWindTimer = null;

    function bridgeWindReset() {
        // Same as bridgeQNHReset(): a daemon restart wipes the bridge map
        bridgeWindSent = null;
        bridgeWindPending = null;
        if (bridgeWindTimer !== null) {
            clearTimeout(bridgeWindTimer);
            bridgeWindTimer = null;
        }
    }

    function bridgeWindPublish(wind) {
        var values;
        if (wind.valid === true && isFinite(wind.speed) && isFinite(wind.direction)) {
            values = {
                "windvalid": 1,
                "windspeed": Math.round(wind.speed),
                "winddirection": Math.round(wind.direction) % 360,
                "windsource": BRIDGE_WIND_SOURCES[wind.source] || 0
            };
        }
        else {
            values = { "windvalid": 0, "windsource": 0 };
        }
        if (JSON.stringify(values) === bridgeWindSent) {
            bridgeWindPending = null; // back to what the daemon already has
            return;
        }
        bridgeWindPending = values;
        bridgeWindFlush();
    }

    function bridgeWindFlush() {
        if (bridgeWindPending === null)
            return;
        var now = Date.now();
        var elapsed = now - bridgeWindLastPost;
        if (elapsed >= 0 && elapsed < BRIDGE_WIND_MIN_INTERVAL) {
            if (bridgeWindTimer === null) {
                bridgeWindTimer = setTimeout(function () {
                    bridgeWindTimer = null;
                    bridgeWindFlush();
                }, BRIDGE_WIND_MIN_INTERVAL - elapsed);
            }
            return; // the trailing flush sends the settled value
        }
        var msg = JSON.stringify(bridgeWindPending);
        bridgeWindPending = null;
        bridgeWindSent = msg;
        bridgeWindLastPost = now;
        $http.post(URL_BRIDGE_FLOAT_SET, msg).
            then(function (response) {
            }, function (response) {
                // Let the next update retry, unless something newer went out already
                if (bridgeWindSent === msg)
                    bridgeWindSent = null;
            });
    }

    // Magnetic variation at the aircraft from /settings/deviation.json, East
    // positive: true = magnetic + MagneticVariation. From the position the
    // daemon reports, a fix or the last known one, and the GPS date.
    // MagneticVariationValid is false (and the value 0) outside the grid or
    // until the grid has loaded; MagneticVariationExpired flags a date outside
    // the model's validity, where the value is extrapolated.
    var magneticVariation = new MagneticVariation();
    window.magneticVariation = magneticVariation; // diagnostics
    magneticVariation.load();
    function situationVariation(situation) {
        var v = magneticVariation.at(situation.GPSLatitude, situation.GPSLongitude,
            magneticVariationYear(situation));
        situation.MagneticVariation = v.variation;
        situation.MagneticVariationValid = v.valid;
        situation.MagneticVariationExpired = v.expired;
    }

    // The speed a pilot reads, resolved once for every plate: the external
    // airspeed board when it reports one, the GPS ground speed otherwise, both
    // in knots. SpeedSource names which ("IAS" or "GS") so a plate can
    // annunciate it: ground speed read as airspeed is FHA-SPD-2. Same IAS test
    // as situationWind, so the two never disagree on the source.
    function situationSpeed(situation) {
        var gs = situation.GPSGroundSpeed;
        var ias = situation.IndicatedAirSpeed ?? 0;
        if (isFinite(ias) && ias > 0) {
            situation.SpeedKt = ias;
            situation.SpeedSource = "IAS";
        }
        else {
            situation.SpeedKt = isFinite(gs) ? gs : 0;
            situation.SpeedSource = "GS";
        }
    }

    // Last Situation, shared out-of-angular to avoid angular triggers
    // Moved in global.js window.situation = {};
    connect($scope);
    if(false){
        var simulatorSeed = 0;
        // Demo purposes
        window.setInterval(() => {
            var situation = {
                "GPSLastFixSinceMidnightUTC": 32304.2,
                "GPSLatitude": 43.0,
                "GPSLongitude": 12.0,
                "GPSFixQuality": 1,
                "GPSHeightAboveEllipsoid": 1057.4148,
                "GPSGeoidSep": 145.34122,
                "GPSSatellites": 8,
                "GPSSatellitesTracked": 12,
                "GPSSatellitesSeen": 10,
                "GPSHorizontalAccuracy": 5.4,
                "GPSNACp": 10,
                "GPSAltitudeMSL": 912.07355,
                "GPSVerticalAccuracy": 10.700001,
                "GPSVerticalSpeed": 0,
                "GPSLastFixLocalTime": "0001-01-01T00:49:25.51Z",
                "GPSTrueCourse": 48.3,
                "GPSTurnRate": 0,
                "GPSGroundSpeed": 0,
                "GPSLastGroundTrackTime": "0001-01-01T00:49:25.51Z",
                "GPSTime": "2023-12-31T08:58:24.3Z",
                "GPSLastGPSTimeStratuxTime": "0001-01-01T00:49:25.51Z",
                "GPSLastValidNMEAMessageTime": "0001-01-01T00:49:25.51Z",
                "GPSLastValidNMEAMessage": "$GPGGA,085824.20,4311.12143,N,01208.18939,E,1,08,1.08,278.0,M,44.3,M,,*51",
                "GPSPositionSampleRate": 9.99973784244331,
                "BaroTemperature": 29.04,
                "BaroPressureAltitude": 776.60333,
                "BaroVerticalSpeed": -1.2355082,
                "BaroLastMeasurementTime": "0001-01-01T00:49:25.52Z",
                "BaroSourceType": 1,
                "AHRSPitch": 0,
                "AHRSRoll": 0,
                "AHRSGyroHeading": 3276.7,
                "AHRSMagHeading": 332.9175199350767,
                "AHRSSlipSkid": 78.88479760867865,
                "AHRSTurnRate": 3276.7,
                "AHRSGLoad": 0.10920454632244811,
                "AHRSGLoadMin": 0.10626655052683534,
                "AHRSGLoadMax": 0.1099768285851461,
                "AHRSLastAttitudeTime": "0001-01-01T00:49:25.51Z",
                "AHRSStatus": 7,
                "QNH": 1013
            };
    
    
             if (situation.hasOwnProperty("BaroPressureAltitude")) {
                var altitudeVsMillibar = 8 / 0.3048;
                var a = (situation.BaroPressureAltitude / altitudeVsMillibar).toFixed(0);
                var b = (situation.GPSAltitudeMSL / altitudeVsMillibar).toFixed(0);
                var c = (b - a);
                situation.QNH = 1013 + c;
            }
            else {
                situation.QNH = 1013;
            }
    
    
            const radians = simulatorSeed * Math.PI / 180;
    
            situation.BaroVerticalSpeed = Math.sin(radians) * 2000.0;
            //situation.GPSAltitudeMSL = 5000 + Math.sin(radians) * 5000.0;
            situation.GPSAltitudeMSL = Math.sin(radians) * 1000.0 + 2000;
            situation.AHRSGLoad = Math.sin(radians) * 4.0 + 1.0;
            situation.AHRSRoll = Math.sin(radians) * 90.0;
            situation.AHRSGyroHeading = Math.sin(radians) * 360.0;
            situation.GPSGroundSpeed = 180+Math.sin(radians) * 180.0;
            situation.AHRSTurnRate = Math.sin(radians) * 45.0
            situation.AHRSSlipSkid = Math.sin(radians) * 15.0
            
    
            simulatorSeed++;

            $scope.situationSocket.onmessage({data:situation})
    
        }, 100);
    }
}