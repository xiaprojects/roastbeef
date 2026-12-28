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
 * sensors.js: the enabled sensors, the attitude source in use and the others,
 * and what each SDR band receives, for checking an installation. One line per
 * sensor: is it enabled, which chip was found, is it still delivering.
 *
 * Every state is decided here, from what the app already holds:
 *   StatusUpdated        the /status websocket (servicestatus.js), once a second;
 *                        the sensor health fields come from publishSensorHealth
 *                        (main/sensors.go): chips, ages, magnetometer verdict,
 *                        SDR dongles, EMS feed, attitude sources
 *   window.situation     the /situation websocket (servicesituation.js)
 *   /getSettings         read once when the page opens: what is switched on
 *   /getEMS              read once when the page opens, then the EMSUpdated events
 *                        (serviceems.js), which carry only what changed
 *   /quorum              polled once a second while the page is open: the sources compared
 *                        with each other (main/quorum.go), for the Cross-check group
 * Rebuilt once a second while the page is open. Display only: it changes
 * nothing and raises no alert.
 */

angular.module('appControllers').controller('SensorsCtrl', SensorsCtrl);

const SENSORS_REFRESH_MS = 1000;
// Ages shorter than this are not printed: a working sensor shows its reading only.
const SENSORS_AGE_SHOWN_MS = 2000;
// How long to wait for a /status carrying the health fields before naming an old daemon.
const SENSORS_OLD_DAEMON_MS = 5000;

// How long each sensor may stay silent before it reads as stopped. Each is a few of
// its own sample periods, so one late sample does not flash a failure.
const SENSORS_STALE_MS = {
    gps: 3000,         // NMEA arrives at 1-10 Hz
    imu: 1000,         // read at 20-50 Hz
    mag: 2000,         // magGate's frozen-sample limit
    baro: 2000,        // read at 10 Hz
    pitot: 3000,       // airspeedSender outputs at 2 Hz
    airquality: 10000  // as the airquality addon
};
const SENSORS_EMS_FEED_TIMEOUT_MS = 5000;     // EMS_FEED_TIMEOUT, main/ems.go
const SENSORS_OAT_MIN = -60, SENSORS_OAT_MAX = 60; // icingOATMin/Max, main/icing.go: outside, a broken probe
const SENSORS_BARO_TYPE_BMP280 = 1;            // BARO_TYPE_BMP280, main/gps.go: the unit's own barometer

// The lower nibble of GPS_detected_type, as web/plates/js/status.js names it.
const SENSORS_GPS_TYPES = {
    1: "Generic GPS", 2: "Prolific USB-serial", 3: "OGN Tracker", 4: "u-blox", 5: "u-blox 10",
    7: "u-blox 6/7", 8: "u-blox 8", 9: "u-blox 9", 10: "USB/Serial IN", 11: "SoftRF Dongle",
    12: "Network", 13: "SoftRF", 15: "GxAirCom"
};

// The attitude sources (main/attitudesource.go), in a fixed order.
const SENSORS_ATT_SOURCES = [
    { src: "INTERNAL", id: "att-internal", name: "INTERNAL (own IMU)" },
    { src: "NETWORK", id: "att-network", name: "NETWORK (EFIS via bridge)" },
    { src: "RB-SERIAL", id: "att-rbserial", name: "RB-SERIAL (RB-02 $RBATT)" }
];

const SENSORS_SERIAL_PREFIX = "SERIAL:"; // one serial device as a source, main/remotesensor.go

// The functions of GET /quorum: the name, the label of the annunciations and the unit.
const SENSORS_QUORUM_FUNCTIONS = {
    Horizon: { name: "Attitude", label: "ATT", unit: "°" },
    Heading: { name: "Heading", label: "HDG", unit: "°" },
    Baro: { name: "Altitude", label: "ALT", unit: " ft" },
    Airspeed: { name: "Airspeed", label: "IAS", unit: " kt" }
};
const SENSORS_QUORUM_STOPPED_MS = 3000; // it votes 5 times a second
const SENSORS_DEVICE_SILENT_MS = 3000;  // remoteCapWindow, main/remotesensor.go

const SENSORS_GROUP = { sensors: "Sensors", attitude: "Attitude", quorum: "Cross-check", inputs: "Serial inputs", receivers: "Receivers" };

// Go's zero time.Time: "never" in the situation's timestamps.

// sensorsParseGoTime reads a Go time (RFC 3339, up to nanoseconds) to ms, NaN if it is not one.
function sensorsParseGoTime(s) {
    if (typeof s !== "string") return NaN;
    const m = /^(\d{4})-(\d\d)-(\d\d)T(\d\d):(\d\d):(\d\d)(?:\.(\d+))?(Z|[+-]\d\d:\d\d)$/.exec(s);
    if (!m) return NaN;
    const ms = m[7] ? Number((m[7] + "00").slice(0, 3)) : 0;
    // Date.UTC maps years 0-99 to 1900-1999: set the year afterwards.
    const d = new Date(Date.UTC(2000, Number(m[2]) - 1, Number(m[3]), Number(m[4]), Number(m[5]), Number(m[6]), ms));
    d.setUTCFullYear(Number(m[1]));
    let t = d.getTime();
    if (m[8] != "Z") {
        const sign = m[8][0] == "-" ? -1 : 1;
        t -= sign * (Number(m[8].slice(1, 3)) * 60 + Number(m[8].slice(4, 6))) * 60000;
    }
    return t;
}

// sensorsNormalizePriority is normalizeAttitudePriority (main/attitudesource.go).
function sensorsNormalizePriority(list) {
    const known = SENSORS_ATT_SOURCES.map(function (s) { return s.src; });
    const out = [];
    (Array.isArray(list) ? list : []).forEach(function (n) {
        n = String(n).trim();
        if (n.toUpperCase().indexOf(SENSORS_SERIAL_PREFIX) == 0) {
            n = SENSORS_SERIAL_PREFIX + n.slice(SENSORS_SERIAL_PREFIX.length).trim(); // a path keeps its case
            if (n.charAt(SENSORS_SERIAL_PREFIX.length) == "/" && out.indexOf(n) < 0) out.push(n);
            return;
        }
        n = n.toUpperCase();
        if (known.indexOf(n) >= 0 && out.indexOf(n) < 0) out.push(n);
    });
    return out.length ? out : ["INTERNAL"];
}

// Go's zero time.Time: "never" in the situation's timestamps.
const SENSORS_GO_ZERO_MS = sensorsParseGoTime("0001-01-01T00:00:00Z");

function sensorsOrdinal(i) {
    return ["1st", "2nd", "3rd"][i] || (i + 1) + "th";
}

// sensorsAge is an age in ms, -1 for never or not known.
function sensorsAge(ms) {
    return (typeof ms === "number" && isFinite(ms) && ms >= 0) ? ms : -1;
}

function sensorsLine(id, name, enabled) {
    return { Id: id, Name: name, Chip: "", Enabled: enabled, State: "", Text: "", Reason: "", Reading: "", AgeMs: -1 };
}

function sensorsOff(id, name, setting) {
    const s = sensorsLine(id, name, false);
    s.State = "off"; s.Text = "OFF"; s.Reason = setting + " is off";
    return s;
}

// sensorsStale sets s to OK, or to a failure when the last sample is older than limit.
function sensorsStale(s, age, limit) {
    s.AgeMs = age;
    if (age < 0) { s.State = "fail"; s.Text = "NO DATA"; s.Reason = "found, no sample yet"; }
    else if (age > limit) { s.State = "fail"; s.Text = "STALE"; s.Reason = "no new sample"; }
    else { s.State = "ok"; s.Text = "OK"; }
}

/**
 * sensorsBuild turns settings, status and situation into the lines of the page, in a
 * fixed order, disabled sensors included (Enabled false) so the page can name them.
 * situationAge(field) is the age in ms of one of the situation's timestamps, -1 for never.
 * quorum and quorumStoppedMs as in sensorsQuorum.
 */
function sensorsBuild(set, st, sit, ems, situationAge, quorum, quorumStoppedMs) {
    const out = [];
    const f1 = function (v) { return Number(v || 0).toFixed(1); };
    const f0 = function (v) { return Number(v || 0).toFixed(0); };

    // GPS
    if (!set.GPS_Enabled) out.push(sensorsOff("gps", "GPS", "GPS_Enabled"));
    else {
        const s = sensorsLine("gps", "GPS", true);
        const backup = st.GPS_Source == "RB-SERIAL"; // main/gpsbackup.go: the position is the remote device's
        if (!st.GPS_connected && !backup) { s.State = "fail"; s.Text = "NOT FOUND"; s.Reason = "no GPS receiver connected"; }
        else {
            s.Chip = backup ? "Backup, " + st.GPS_Backup_Device
                : SENSORS_GPS_TYPES[(st.GPS_detected_type || 0) & 0x0f] || "";
            sensorsStale(s, situationAge("GPSLastValidNMEAMessageTime"), SENSORS_STALE_MS.gps);
            if (s.State == "ok" && !sit.GPSFixQuality) {
                s.State = "warn"; s.Text = "NO FIX"; s.Reason = (sit.GPSSatellites || 0) + " satellites in use";
            } else if (s.State == "ok") {
                s.Reading = st.GPS_solution + ", " + (sit.GPSSatellites || 0) + " sats, ±" + f1(sit.GPSHorizontalAccuracy) + " m";
            }
        }
        out.push(s);
    }

    // IMU and its magnetometer
    if (!set.IMU_Sensor_Enabled) {
        out.push(sensorsOff("imu", "IMU (attitude)", "IMU_Sensor_Enabled"));
        out.push(sensorsOff("mag", "Magnetometer", "IMU_Sensor_Enabled"));
    } else {
        const s = sensorsLine("imu", "IMU (attitude)", true);
        const m = sensorsLine("mag", "Magnetometer", true);
        if (!st.IMUConnected) {
            s.State = "fail"; s.Text = "NOT FOUND"; s.Reason = "no IMU answers on I2C";
            m.State = "warn"; m.Text = "NO IMU"; m.Reason = "read through the IMU";
        } else {
            s.Chip = st.IMU_Chip || "";
            sensorsStale(s, sensorsAge(st.IMU_AgeMs), SENSORS_STALE_MS.imu);
            if (s.State == "ok") s.Reading = "die " + f1(sit.AHRSTemperature) + " °C";
            if (!st.Mag_Chip) {
                m.State = "absent"; m.Text = "NOT FITTED"; m.Reason = "the IMU has none and none answers on I2C";
            } else {
                m.Chip = st.Mag_Chip;
                sensorsStale(m, sensorsAge(st.Mag_AgeMs), SENSORS_STALE_MS.mag);
                if (m.State != "ok" && st.Mag_Fault) { m.Text = "FAULT"; m.Reason = st.Mag_Fault; }
                if (m.State == "ok") {
                    if (sit.MagBody && sit.MagBody.Valid) m.Reading = "heading " + f0(sit.AHRSMagHeading) + "°";
                    else { m.State = "warn"; m.Text = "NOT CALIBRATED"; m.Reason = "no calibration applied, no magnetic heading"; }
                }
            }
        }
        out.push(s, m);
    }

    // Barometer, and the humidity and gas sensors that ride on its switch
    if (!set.BMP_Sensor_Enabled) {
        out.push(sensorsOff("baro", "Barometer", "BMP_Sensor_Enabled"));
        out.push(sensorsOff("humidity", "Humidity", "BMP_Sensor_Enabled"));
        out.push(sensorsOff("airquality", "Air quality", "BMP_Sensor_Enabled"));
    } else {
        const s = sensorsLine("baro", "Barometer", true);
        if (!st.BMPConnected) { s.State = "fail"; s.Text = "NOT FOUND"; s.Reason = "no barometer answers on I2C"; }
        else {
            s.Chip = st.Baro_Chip || "";
            // Only the unit's own sensor: an OGN tracker or $PGRMZ stamps the same field.
            const age = sit.BaroSourceType == SENSORS_BARO_TYPE_BMP280 ? situationAge("BaroLastMeasurementTime") : -1;
            sensorsStale(s, age, SENSORS_STALE_MS.baro);
            if (s.State == "ok") s.Reading = f0(sit.BaroPressureAltitude) + " ft PA, " + f1(sit.BaroTemperature) + " °C";
        }
        out.push(s);

        // The BME280 and BME680 measure humidity themselves (baroMeasuresHumidity, main/humidity.go).
        const baroHumidity = !!st.BMPConnected && /^BME(280|680)/.test(st.Baro_Chip || "");
        const h = sensorsLine("humidity", "Humidity", true);
        if (st.HumidityConnected) { h.Chip = "AHT20"; h.State = "ok"; h.Text = "OK"; }
        else if (baroHumidity) { h.Chip = st.Baro_Chip; h.State = "ok"; h.Text = "OK"; }
        else { h.State = "absent"; h.Text = "NOT FITTED"; h.Reason = "optional: no AHT20 and the barometer has none"; }
        if (h.State == "ok") h.Reading = f0(sit.BaroHumidity) + " % RH";
        out.push(h);

        const a = sensorsLine("airquality", "Air quality", true);
        if (!st.AirQualityConnected) { a.State = "absent"; a.Text = "NOT FITTED"; a.Reason = "optional: no ENS160 answers on I2C"; }
        else {
            a.Chip = "ENS160";
            sensorsStale(a, situationAge("AirQualityLastMeasurementTime"), SENSORS_STALE_MS.airquality);
            if (a.State == "ok") {
                const v = sit.AirQualityValidity;
                if (v == "normal") a.Reading = "AQI " + (sit.AirQualityIndex || 0) + ", eCO₂ " + (sit.AirQualityECO2 || 0) + " ppm";
                else if (v == "warm-up" || v == "start-up") { a.State = "warn"; a.Text = "WARM-UP"; a.Reason = v; }
                else { a.State = "fail"; a.Text = "INVALID"; a.Reason = "the sensor reports its output invalid"; }
            }
        }
        out.push(a);
    }

    // Pitot
    if (!set.MS4525DO_Enabled) out.push(sensorsOff("pitot", "Airspeed (pitot)", "MS4525DO_Enabled"));
    else {
        const s = sensorsLine("pitot", "Airspeed (pitot)", true);
        if (!st.AirspeedConnected) { s.State = "fail"; s.Text = "NOT FOUND"; s.Reason = "no MS4525DO answers on I2C"; }
        else {
            s.Chip = "MS4525DO";
            sensorsStale(s, situationAge("PitotLastMeasurementTime"), SENSORS_STALE_MS.pitot);
            if (s.State == "ok") s.Reading = f0(sit.IndicatedAirSpeed) + " kt IAS, " + f0(sit.PitotPressure) + " Pa";
        }
        out.push(s);
    }

    // Outside air temperature and the engine monitor: frames from rb-ems over POST /setEMS.
    // A probe sent on change only says nothing of its own age: once posted it reads as
    // present for as long as the EMS feed lives (ems.senderValue has the same limit).
    const emsAge = sensorsAge(st.EMS_AgeMs);
    const emsLive = emsAge >= 0 && emsAge < SENSORS_EMS_FEED_TIMEOUT_MS;
    if (!set.EMS_Enabled) {
        out.push(sensorsOff("oat", "Outside air temp", "EMS_Enabled"));
        out.push(sensorsOff("ems", "Engine monitor", "EMS_Enabled"));
    } else {
        const o = sensorsLine("oat", "Outside air temp", true);
        o.Chip = "EMS outsidetemperature";
        const oat = Number(ems.outsidetemperature);
        if (!emsLive) { o.State = "fail"; o.Text = "NO DATA"; o.Reason = "it comes with the EMS frames, and none are arriving"; }
        else if (!st.EMS_OAT_Received) { o.State = "absent"; o.Text = "NOT SENT"; o.Reason = "the EMS sender posts no outsidetemperature"; }
        else if (!(oat >= SENSORS_OAT_MIN && oat <= SENSORS_OAT_MAX)) {
            o.State = "fail"; o.Text = "BROKEN PROBE";
            o.Reason = f0(oat) + " °C is outside " + SENSORS_OAT_MIN + ".." + SENSORS_OAT_MAX + " °C: open thermocouple?";
        } else { o.State = "ok"; o.Text = "OK"; o.Reading = f1(oat) + " °C"; }
        out.push(o);

        const e = sensorsLine("ems", "Engine monitor", true);
        e.Chip = "POST /setEMS"; e.AgeMs = emsAge;
        if (emsAge < 0) { e.State = "fail"; e.Text = "NO DATA"; e.Reason = "no EMS frame since start"; }
        else if (!emsLive) { e.State = "fail"; e.Text = "STALE"; e.Reason = "the EMS frames have stopped"; }
        else { e.State = "ok"; e.Text = "OK"; }
        out.push(e);
    }
    out.forEach(function (l) { l.Group = SENSORS_GROUP.sensors; });

    sensorsAttitude(set, st, sit).forEach(function (l) { out.push(l); });
    sensorsQuorum(st, quorum, quorumStoppedMs).forEach(function (l) { out.push(l); });

    // Serial inputs: present only when a device is configured
    function serialIn(id, name, setting, device, connected, receiving, reading) {
        if (!device) return sensorsOff(id, name, setting);
        const s = sensorsLine(id, name, true);
        s.Chip = device;
        if (!connected) { s.State = "fail"; s.Text = "NOT FOUND"; s.Reason = device + " cannot be opened"; }
        else if (!receiving) { s.State = "fail"; s.Text = "NO DATA"; s.Reason = "open, no valid sentence lately"; }
        else { s.State = "ok"; s.Text = "OK"; s.Reading = reading; }
        return s;
    }
    [serialIn("flarm", "FLARM in", "FlarmSerialInDevice", set.FlarmSerialInDevice,
        st.FLARM_In_connected, st.FLARM_In_receiving, (st.FLARM_In_targets || 0) + " aircraft received"),
     serialIn("attitudein", "Attitude in (RB-02)", "AttitudeSerialInDevice", set.AttitudeSerialInDevice,
        st.AttitudeSerialIn_connected, st.AttitudeSerialIn_receiving, "")
    ].forEach(function (l) { l.Group = SENSORS_GROUP.inputs; out.push(l); });

    // Receivers: the UAT radio stands in for a 978 dongle.
    const uatDongle = st.UAT_Dongle || (st.UATRadio_connected ? "UATRadio" : "");
    out.push(
        sensorsReceiver("es", "1090 ES (ADS-B)", "ES_Enabled", "dump1090", set.ES_Enabled, st.ES_Dongle, true,
            st.ES_messages_last_minute, st.ES_messages_total, st.ES_traffic_targets_tracking, "", st.Devices),
        sensorsReceiver("uat", "978 UAT", "UAT_Enabled", "", set.UAT_Enabled, uatDongle, true,
            st.UAT_messages_last_minute, st.UAT_messages_total, st.UAT_traffic_targets_tracking, "", st.Devices),
        sensorsReceiver("ogn", "868 OGN/FLARM", "OGN_Enabled", "ogn-rx-eu", set.OGN_Enabled, st.OGN_Dongle, st.OGN_connected,
            st.OGN_messages_last_minute, st.OGN_messages_total, 0, "noise " + f1(st.OGN_noise_db) + " dB", st.Devices),
        sensorsReceiver("ais", "162 AIS", "AIS_Enabled", "rtl_ais", set.AIS_Enabled, st.AIS_Dongle, st.AIS_connected,
            st.AIS_messages_last_minute, st.AIS_messages_total, 0, "", st.Devices));
    return out;
}

// sensorsAttitude is the AHRS in use, then each source: in use, standby, not working,
// or delivering without being in AttitudeSourcePriority.
function sensorsAttitude(set, st, sit) {
    const priority = sensorsNormalizePriority(set.AttitudeSourcePriority);
    const healthy = st.Attitude_Healthy || {};
    const active = st.Attitude_Active || "";
    const outvoted = sensorsWords(((st.Quorum || {}).Horizon || {}).Isolated);
    const calibrating = ((sit.AHRSStatus || 0) & (1 << 3)) != 0; // updateAHRSStatus, main/sensors.go
    const engine = set.AHRSEngine || "simple";
    const g = SENSORS_GROUP.attitude;

    const a = sensorsLine("ahrs", "AHRS in use", true);
    a.Group = g;
    a.Reading = "order " + priority.join(" > ");
    if (!active && calibrating) { a.State = "warn"; a.Text = "CALIBRATING"; a.Reason = "the internal AHRS is calibrating, keep still"; }
    else if (!active) { a.State = "fail"; a.Text = "NONE"; a.Reason = "no attitude source is working: no attitude"; }
    else if (active != priority[0]) {
        a.Chip = active; a.State = "warn"; a.Text = "BACKUP";
        a.Reason = priority[0] + (outvoted.indexOf(priority[0]) >= 0 ? " disagrees with the others" : " is not working") + ", on the " + sensorsOrdinal(priority.indexOf(active)) + " source";
    } else { a.Chip = active; a.State = "ok"; a.Text = "OK"; }
    if (active == "INTERNAL") a.Chip += ", " + engine + " engine";
    const out = [a];

    // The load factor, turn rate and magnetic heading each have their own source
    // (attitudeSourceStep, main/attitudesource.go). An older daemon does not say.
    if (st.Attitude_LoadSource !== undefined) {
        const f = sensorsLine("attfuncs", "Other sources", true);
        f.Group = g;
        const src = [st.Attitude_LoadSource, st.Attitude_TurnSource, st.Attitude_HeadingSource];
        f.Reading = "G " + (src[0] || "none") + ", turn " + (src[1] || "none") + ", heading " + (src[2] || "none");
        if (src.some(function (n) { return n && n != "INTERNAL"; })) { f.State = "warn"; f.Text = "BACKUP"; f.Reason = ""; }
        else if (src.every(function (n) { return n; })) { f.State = "ok"; f.Text = "OK"; }
        else { f.State = "warn"; f.Text = "PARTIAL"; }
        out.push(f);
    }

    // Each serial device of the list is a source of its own. RB-SERIAL is another name for
    // one of them: not listed, it would only repeat it.
    const serial = priority.filter(function (n) { return n.indexOf(SENSORS_SERIAL_PREFIX) == 0; });
    const sources = SENSORS_ATT_SOURCES.filter(function (l) {
        return l.src != "RB-SERIAL" || !serial.length || priority.indexOf(l.src) >= 0;
    }).concat(serial.map(function (n) {
        return { src: n, id: "att-" + n, name: n.slice(SENSORS_SERIAL_PREFIX.length) };
    }));
    sources.forEach(function (l) {
        const pos = priority.indexOf(l.src);
        const listed = pos >= 0;
        const ok = !!healthy[l.src];
        const s = sensorsLine(l.id, l.name, listed || ok);
        s.Group = g;
        if (listed) s.Chip = sensorsOrdinal(pos) + " in priority";
        if (l.src == "INTERNAL") {
            s.AgeMs = sensorsAge(st.Attitude_InternalAgeMs);
            if (listed) s.Chip += ", " + engine + " engine";
        }
        if (!listed && !ok) {
            const off = sensorsLine(l.id, l.name, false);
            off.Group = g; off.State = "off"; off.Text = "OFF"; off.Reason = "not in AttitudeSourcePriority";
            out.push(off);
            return;
        }
        if (!listed) { s.State = "absent"; s.Text = "NOT LISTED"; s.Reason = "delivering, but not in AttitudeSourcePriority"; }
        else if (outvoted.indexOf(l.src) >= 0) { s.State = "fail"; s.Text = "NOT USED"; s.Reason = "disagrees with the other sources"; }
        else if (ok && active == l.src) { s.State = "ok"; s.Text = "IN USE"; }
        else if (ok) { s.State = "ok"; s.Text = "STANDBY"; }
        else if (sensorsNeverSent(st, l.src, "H")) { s.State = "absent"; s.Text = "NO ATTITUDE"; s.Reason = "the device sends none, only other functions"; }
        else {
            s.State = "fail"; s.Text = "NOT WORKING";
            if (l.src == "INTERNAL") {
                s.Reason = "no valid attitude" + (s.AgeMs < 0 ? " since start" : "");
                if (calibrating) { s.State = "warn"; s.Text = "CALIBRATING"; s.Reason = "the gyro is calibrating, keep still"; }
            } else if (l.src == "NETWORK") s.Reason = "no roll_deg and pitch_deg on /bridge/float";
            else s.Reason = st.AttitudeSerialIn_receiving ? "$RBATT without roll and pitch: no GNSS fix on the sender" : "no valid $RBATT";
        }
        // The bridge keeps no receive time: a frozen EFIS looks healthy (owner, 2026-12-07).
        if (l.src == "NETWORK" && ok) s.Reading = "freshness not checked: the bridge keeps no time";
        out.push(s);
    });
    return out;
}

// sensorsWords splits a list of source names: "" is none.
function sensorsWords(s) {
    return String(s || "").split(" ").filter(function (n) { return n; });
}

// sensorsNeverSent: the serial source src has sent data, but never the function letter
// (capLetters, main/remotesensor.go).
function sensorsNeverSent(st, src, letter) {
    return (st.RemoteSensors || []).some(function (r) {
        return r.Source == src && r.Ever && r.Ever.indexOf(letter) < 0;
    });
}

/**
 * sensorsQuorum is the Cross-check group: the comparator itself, what it finds for each
 * function, then each source it is given. quorum is the last GET /quorum, null for a daemon
 * without it; stoppedMs is for how long its vote counter has not moved.
 */
function sensorsQuorum(st, quorum, stoppedMs) {
    if (!quorum) return [];
    const functions = quorum.Functions || [];
    const devices = st.RemoteSensors || [];
    const out = [];
    const line = function (id, name) {
        const s = sensorsLine("quorum-" + id, name, true);
        s.Group = SENSORS_GROUP.quorum;
        out.push(s);
        return s;
    };

    // The sources by name, each with its row in every function, and the devices that
    // have sent nothing to compare yet.
    const names = [];
    const bySource = {};
    functions.forEach(function (f) {
        (f.Sources || []).forEach(function (r) {
            if (!bySource[r.Source]) { bySource[r.Source] = []; names.push(r.Source); }
            bySource[r.Source].push(r);
        });
    });
    devices.forEach(function (d) {
        if (!bySource[d.Source]) { bySource[d.Source] = []; names.push(d.Source); }
    });

    const c = line("comparator", "Comparator");
    const selfTest = functions.length ? functions[0].SelfTest : 0;
    if (!functions.length) { c.State = "warn"; c.Text = "NOT STARTED"; c.Reason = "no vote yet"; }
    else if (stoppedMs > SENSORS_QUORUM_STOPPED_MS) { c.State = "fail"; c.Text = "STOPPED"; c.Reason = "it no longer votes"; c.AgeMs = stoppedMs; }
    else if (selfTest == 2) { c.State = "fail"; c.Text = "COMP FAIL"; c.Reason = "the power-up test failed: differences may not be reported"; }
    else if (names.length < 2) { c.State = "absent"; c.Text = "NO COMP"; c.Reason = "one source only, nothing to compare it with"; }
    else { c.State = "ok"; c.Text = "OK"; c.Reading = (selfTest == 1 ? "power-up test passed, " : "") + names.length + " sources"; }
    if (names.length < 2) return out;

    functions.forEach(function (f) {
        const d = SENSORS_QUORUM_FUNCTIONS[f.Function];
        if (!d || !f.Paired) return;
        const s = line(f.Function, d.name);
        s.Chip = f.Source ? "from " + sensorsSourceName(f.Source) : "no source";
        const votes = f.Voting + " of " + f.Paired + " voting";
        const diff = "largest difference " + f.MaxDiff.toFixed(f.MaxDiff < 10 ? 1 : 0) + d.unit + ", " + Math.round(f.MaxRatio * 100) + " % of the limit";
        s.Reading = votes + ", " + diff;
        if (f.State == 3) { s.State = "warn"; s.Text = "MISCOMP"; s.Reason = "the sources disagree: " + diff; }
        else if (f.Isolated) {
            s.State = "warn"; s.Text = "ISOLATED";
            s.Reason = sensorsWords(f.Isolated).map(sensorsSourceName).join(", ") + " disagrees, not used. " + votes;
        }
        else if (f.State == 1) { s.State = "ok"; s.Text = "OK"; }
        else if (f.Paired < 2) { s.State = "absent"; s.Text = "NO COMP"; s.Reason = "one source only"; }
        else { s.State = "warn"; s.Text = "NO COMP"; s.Reason = votes; }
    });

    names.forEach(function (n) {
        const rows = bySource[n];
        const s = line(n, sensorsSourceName(n));
        const device = devices.filter(function (d) { return d.Source == n; })[0];
        const having = function (test) {
            return rows.filter(test).map(function (r) { return SENSORS_QUORUM_FUNCTIONS[r.Function].label; }).join(" ");
        };
        const status = function (word) { return having(function (r) { return r.Status == word; }); };
        const used = having(function (r) { return r.InUse; });
        if (used) s.Chip = "shown for " + used;
        const isolated = having(function (r) { return r.Isolated; });
        const silent = status("NO DATA");
        const parts = [["votes", status("VOTING")], ["waits", status("SETTLING")], ["held in the bank", status("HELD")],
            ["no data", silent], ["not compared", status("NOT COMPARED")]]
            .filter(function (p) { return p[1]; }).map(function (p) { return p[0] + " " + p[1]; });
        if (device && device.Rejected) parts.push(device.Rejected + " bad of " + (device.Sentences + device.Rejected) + " sentences");
        s.Reading = parts.join(", ");
        if (device && !device.Opened) { s.State = "fail"; s.Text = "NOT FOUND"; s.Reason = "the device cannot be opened"; }
        else if (device && !(device.AgeMs >= 0 && device.AgeMs < SENSORS_DEVICE_SILENT_MS)) {
            s.State = "fail"; s.Text = "NO DATA"; s.AgeMs = device.AgeMs;
            s.Reason = device.AgeMs < 0 ? "open, no valid sentence since start" : "the sentences have stopped";
        }
        else if (isolated) {
            s.State = "fail"; s.Text = "NOT USED";
            s.Reason = isolated + (having(function (r) { return r.Frozen; }) ? " frozen" : " disagrees with the others") + (s.Reading ? "; " + s.Reading : "");
        }
        else if (!rows.length) { s.State = "absent"; s.Text = "NOT COMPARED"; s.Reason = "not in AttitudeSourcePriority, or nothing to compare in what it sends"; }
        else if (silent) { s.State = "warn"; s.Text = "PARTIAL"; }
        else if (status("SETTLING")) { s.State = "warn"; s.Text = "SETTLING"; }
        else { s.State = "ok"; s.Text = "OK"; }
    });
    return out;
}

// sensorsSourceName is a source as the page prints it: a serial device by its path.
function sensorsSourceName(n) {
    return n.indexOf(SENSORS_SERIAL_PREFIX) == 0 ? n.slice(SENSORS_SERIAL_PREFIX.length) : n;
}

// sensorsReceiver is one SDR band: is a dongle assigned, is its decoder running, does
// anything come in. Silence is yellow, not red: no traffic in range reads the same.
function sensorsReceiver(id, name, setting, decoder, enabled, dongle, running, perMinute, total, targets, extra, sdrCount) {
    if (!enabled) {
        const off = sensorsOff(id, name, setting);
        off.Group = SENSORS_GROUP.receivers;
        return off;
    }
    const s = sensorsLine(id, name, true);
    s.Group = SENSORS_GROUP.receivers;
    s.Chip = dongle || "";
    perMinute = perMinute || 0;
    let counters = perMinute + " msg/min";
    if (targets > 0) counters += ", " + targets + " aircraft";
    counters += ", " + (total || 0) + " total";
    if (extra) counters += ", " + extra;
    if (!dongle) { s.State = "fail"; s.Text = "NOT FOUND"; s.Reason = "no dongle assigned to the band (" + (sdrCount || 0) + " SDR seen)"; }
    else if (!running) { s.State = "fail"; s.Text = "NOT RUNNING"; s.Reason = decoder + " is not connected"; }
    else if (perMinute == 0) {
        s.State = "warn"; s.Text = "SILENT"; s.Reason = "nothing in the last minute: no traffic in range, or the antenna";
        s.Reading = counters;
    } else { s.State = "ok"; s.Text = "OK"; s.Reading = counters; }
    return s;
}

function SensorsCtrl($rootScope, $scope, $state, $http, $interval) {

    const name = "sensors";

    // Nothing to operate: the knob only moves between pages.
    $scope.keypadFocus = new KeypadFocus($scope, $state, name);

    $scope.groups = [];
    $scope.disabled = [];
    $scope.devices = []; // the serial sensor devices, /status RemoteSensors, as Settings > AHRS lists them
    $scope.deviceAge = function (d) {
        return d.AgeMs < 0 ? "never" : (d.AgeMs / 1000).toFixed(1) + " s";
    };
    $scope.summary = "";
    $scope.error = "";
    $scope.loaded = false;

    let settings = null;
    let status = null; // the last /status, from the StatusUpdated events
    const ems = {}; // the last EMS values, for the outside air temperature
    const openedAt = Date.now();
    // The daemon's uptime clock now: the last /status's UptimeClock plus the time since it
    // arrived. The situation's timestamps are on that clock.
    let uptime = NaN, uptimeAt = 0;

    function ageText(ms) {
        if (ms < SENSORS_AGE_SHOWN_MS) return "";
        const s = Math.round(ms / 1000);
        return s < 120 ? s + " s ago" : Math.round(s / 60) + " min ago";
    }

    function daemonNow() {
        return isFinite(uptime) ? uptime + (Date.now() - uptimeAt) : NaN;
    }

    function show(lines) {
        const groups = [];
        const disabled = [];
        const count = { ok: 0, warn: 0, fail: 0 };
        lines.forEach(function (l) {
            if (!l.Enabled) {
                disabled.push(l.Name);
                return;
            }
            l.Age = l.AgeMs >= 0 ? ageText(l.AgeMs) : "";
            if (count.hasOwnProperty(l.State)) count[l.State]++;
            const g = groups.length ? groups[groups.length - 1] : null;
            if (g && g.name == l.Group) g.lines.push(l);
            else groups.push({ name: l.Group || "", lines: [l] });
        });
        $scope.groups = groups;
        $scope.disabled = disabled;
        const parts = [count.ok + " working"];
        if (count.warn) parts.push(count.warn + " not ready");
        if (count.fail) parts.push(count.fail + " failed");
        $scope.summary = parts.join(" · ");
        $scope.error = "";
        $scope.loaded = true;
    }

    function refresh() {
        if (!settings) return;
        const st = status || {};
        // An older daemon publishes no health fields.
        if (!st.hasOwnProperty("Attitude_Healthy")) {
            $scope.error = Date.now() - openedAt < SENSORS_OLD_DAEMON_MS
                ? "Waiting for the daemon status"
                : "This daemon does not report sensor health: update RB-01";
            return;
        }
        $scope.devices = Array.isArray(st.RemoteSensors) ? st.RemoteSensors : [];
        const sit = window.situation || {};
        const now = daemonNow();
        function situationAge(field) {
            const t = sensorsParseGoTime(sit[field]);
            if (!isFinite(t) || t === SENSORS_GO_ZERO_MS || !isFinite(now)) return -1;
            return Math.max(0, now - t);
        }
        show(sensorsBuild(settings, st, sit, ems, situationAge, quorum, quorumStepsAt ? Date.now() - quorumStepsAt : 0));
    }

    // The last GET /quorum, and when its vote counter last moved. A daemon without it
    // answers 404 once and is not asked again.
    let quorum = null, quorumSteps = -1, quorumStepsAt = 0;
    let quorumAsking = false, quorumAbsent = false;
    function askQuorum() {
        if (quorumAsking || quorumAbsent) return;
        quorumAsking = true;
        $http.get(URL_HOST_PROTOCOL + URL_HOST_BASE + "/quorum", { params: { "_": Date.now() } }).then(function (response) {
            quorumAsking = false;
            if (!response.data || !Array.isArray(response.data.Functions)) { quorumAbsent = true; return; }
            quorum = response.data;
            const steps = quorum.Functions.length ? quorum.Functions[0].Steps : -1;
            if (steps != quorumSteps) { quorumSteps = steps; quorumStepsAt = Date.now(); }
        }, function (response) {
            quorumAsking = false;
            if (response.status == 404) quorumAbsent = true;
        });
    }
    askQuorum();

    $http.get(URL_SETTINGS_GET, { params: { "_": Date.now() } }).then(function (response) {
        settings = response.data || {};
        refresh();
    }, function (response) {
        $scope.error = "No settings from the daemon (HTTP " + response.status + ")";
    });

    $http.get(URL_HOST_PROTOCOL + URL_HOST_BASE + "/getEMS", { params: { "_": Date.now() } }).then(function (response) {
        Object.assign(ems, response.data || {}, ems); // an event that came first wins
    }, function () { });
    function onEMS(e) {
        Object.assign(ems, e.detail || {});
    }
    addEventListener("EMSUpdated", onEMS);
    function onStatus(e) {
        status = e.detail || {};
        uptime = sensorsParseGoTime(status.UptimeClock);
        uptimeAt = Date.now();
    }
    addEventListener("StatusUpdated", onStatus);

    const ticker = $interval(function () { refresh(); askQuorum(); }, SENSORS_REFRESH_MS);

    $state.get(name).onEnter = function () {
        console.log("onEnter" + name);
    };
    $state.get(name).onExit = function () {
        console.log("onExit" + name);
        $interval.cancel(ticker);
    };
    $scope.$on("$destroy", function () {
        $interval.cancel(ticker);
        removeEventListener("EMSUpdated", onEMS);
        removeEventListener("StatusUpdated", onStatus);
    });
}
