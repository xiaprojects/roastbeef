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
 * Features:
 * - Weather service: one path for every source of weather text.
 *
 * The daemon's /weather websocket carries each text report in the FIS-B shape
 * Stratux always used ({Type, Location, Time, Data, LocaltimeReceived}), from the
 * UAT uplink (Source "UAT") and from every answer of the internet proxy
 * /wx/metar and /wx/taf (main/wx.go, Source "aviationweather.gov", with the
 * station's Lat, Lon, Elev in m, Name and ObsTime in Unix s added). A page asks for
 * internet weather with request() and hears the answer here, like FIS-B; a new
 * source only has to send the same message.
 *
 * Kept: the latest report of each kind and station in window.weatherReports,
 * keyed "METAR LIRZ" (SPECI replaces METAR), "TAF LIRZ" (TAF.AMD replaces TAF),
 * or "<Type> <Location>" for the other types. A new or changed report fires
 * "WeatherUpdated" with { key, report }; the same report again fires nothing.
 *
 * Console, for debugging from the logs: "WXREQ" for each request and its answer,
 * "WXWS" for each new or changed report heard on the socket.
 */

WeatherService.prototype = {
    constructor: WeatherService,
};

var URL_WEATHER_WS = WS_HOST_PROTOCOL + URL_HOST_BASE + "/weather";
var URL_WEATHER_WX = URL_HOST_PROTOCOL + URL_HOST_BASE + "/wx/";
const WEATHER_MAX_REPORTS = 500;

window.weatherReports = window.weatherReports || {};

// The kind of report a message replaces: an observation, a forecast, or its own type
function weatherReportKind(type) {
    if (type == "METAR" || type == "SPECI") return "METAR";
    if (type == "TAF" || String(type).indexOf("TAF.") == 0) return "TAF";
    return type;
}

// The whole report text back from the FIS-B fields: "METAR LIRZ 091950Z ...",
// "TAF AMD LIRZ 091700Z ...". The decoder in the pages works on this text.
function weatherRawText(m) {
    const type = String(m.Type || "").replace(".", " ");
    return [type, m.Location, m.Time, m.Data].filter(function (x) { return x; }).join(" ");
}

/**
 * WeatherService Service Class
 * Loaded by main.js
 * Listens to /weather, keeps the latest reports, spreads the changes.
 */
function WeatherService($scope, $http) {

    function store(m) {
        if (!m || !m.Type || !m.Location) return;
        const key = weatherReportKind(m.Type) + " " + m.Location;
        const old = window.weatherReports[key];
        if (old && old.Type == m.Type && old.Time == m.Time && old.Data == m.Data && (old.ObsTime || 0) == (m.ObsTime || 0)) {
            // The same report: keep the newest position and name, say nothing
            if (m.Lat !== undefined) { old.Lat = m.Lat; old.Lon = m.Lon; old.Elev = m.Elev; }
            if (m.Name) old.Name = m.Name;
            return;
        }
        m.receivedAt = Date.now();
        window.weatherReports[key] = m;
        const keys = Object.keys(window.weatherReports);
        if (keys.length > WEATHER_MAX_REPORTS) {
            keys.sort(function (a, b) { return window.weatherReports[a].receivedAt - window.weatherReports[b].receivedAt; });
            keys.slice(0, keys.length - WEATHER_MAX_REPORTS).forEach(function (k) { delete window.weatherReports[k]; });
        }
        console.log("WXWS " + (old ? "changed " : "new ") + (m.Source || "?") + " " + weatherRawText(m));
        dispatchEvent(new CustomEvent("WeatherUpdated", { detail: { key: key, report: m } }));
    }

    function connect($scope) {
        if (($scope === undefined) || ($scope === null))
            return;

        if (($scope.weatherSocket === undefined) || ($scope.weatherSocket === null)) {
            $scope.weatherSocket = new WebSocket(URL_WEATHER_WS);
        }

        $scope.weatherSocket.onopen = function (msg) {
        };

        $scope.weatherSocket.onclose = function (msg) {
            delete $scope.weatherSocket;
            setTimeout(function () { connect($scope); }, 1000);
        };

        $scope.weatherSocket.onerror = function (msg) {
        };

        $scope.weatherSocket.onmessage = function (msg) {
            let m = null;
            try {
                m = JSON.parse(msg.data);
            } catch (e) {
                console.log("WXWS not JSON: " + String(msg.data).slice(0, 200));
                return;
            }
            store(m);
        };
    }

    /**
     * Ask the daemon for internet weather: product "metar", "taf" or "stationinfo",
     * params { ids } or { bbox } as main/wx.go takes them. The METARs and TAFs of the
     * answer also arrive on /weather; the promise is the $http answer, for its status
     * headers (X-WX-Age, X-WX-Offline), errors and station info.
     */
    this.request = function (product, params) {
        const p = Object.assign({}, params || {});
        const what = product + "?" + Object.keys(p).map(function (k) { return k + "=" + p[k]; }).join("&");
        p["_"] = Date.now(); // the page's cache buster, main/wx.go ignores it
        console.log("WXREQ GET /wx/" + what);
        const answer = $http.get(URL_WEATHER_WX + product, { params: p });
        // The log on a branch of its own: the caller handles the answer and the failure
        answer.then(function (response) {
            const h = response.headers ? response.headers() : {};
            console.log("WXREQ /wx/" + what + ": " + response.status + ", " +
                (Array.isArray(response.data) ? response.data.length : 0) + " reports, age " + h["x-wx-age"] +
                " s" + (h["x-wx-offline"] == "1" ? ", OFFLINE" : ""));
        }, function (response) {
            console.log("WXREQ /wx/" + what + ": failed " + response.status + " " +
                ((response.data && response.data.Error) || ""));
        });
        return answer;
    };

    // The reports kept, optionally of one kind ("METAR", "TAF", ...)
    this.reports = function (kind) {
        return Object.keys(window.weatherReports).map(function (k) { return window.weatherReports[k]; })
            .filter(function (m) { return !kind || weatherReportKind(m.Type) == kind; });
    };

    window.weatherService = this;
    connect($scope);
}
