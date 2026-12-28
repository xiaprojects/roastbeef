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
 * gnssdiag.js: GNSS diagnostics. One word for the state of the receiver and why, then the
 * satellites on a sky map, their signals, a list, every number of the solution and
 * the trend since the page was opened. Display only: it changes nothing.
 *
 * Everything comes from what the daemon already publishes:
 *   StatusUpdated        the /status websocket (servicestatus.js): receiver found, its
 *                        type, the solution, the uptime clock the ages are read on; the GNSS_
 *                        fields: interference, antenna, spoofing, integrity, firmware, which
 *                        only a u-blox receiver reports (main/gnssdiag.go)
 *   window.situation     the /situation websocket (servicesituation.js): fix, accuracy, DOP
 *   /getSatellites       polled once a second while the page is open
 *   /getSettings         read once: is the GPS switched on
 *
 * The daemon keeps the last position, DOP and satellites when the receiver goes silent.
 * They are shown only while they are current: "--" and an empty sky otherwise.
 */

angular.module('appControllers').controller('GnssdiagCtrl', GnssdiagCtrl);

const GNSSDIAG_REFRESH_MS = 1000;
const GNSSDIAG_STATUS_TIMEOUT_MS = 5000;   // /status comes once a second
const GNSSDIAG_STALE_MS = 3000;            // isGPSValid, main/gps.go: no fix for 3 s is no fix
const GNSSDIAG_POOR_ACCURACY_M = 30;       // isGPSGroundTrackValid, main/gps.go: track unusable from here
const GNSSDIAG_POOR_HDOP = 5;
// Mean C/N0 of the four strongest satellites, dB-Hz. Rules of thumb for an antenna with a
// clear sky, not figures from a receiver's data sheet.
const GNSSDIAG_SIGNAL_GOOD = 40, GNSSDIAG_SIGNAL_FAIR = 30;
const GNSSDIAG_TRACK_MIN_KT = 3;           // main/gps.go updates the track only above this speed
const GNSSDIAG_REPORT_MS = 10000;          // the GNSS_ fields: polled every 2 s, main/gnssdiag.go
// Narrow-band interference, 0-255: docs/hardware/gps-authenticity.md, quiet below 50, something
// is interfering above 100
const GNSSDIAG_CW_QUIET = 50, GNSSDIAG_CW_STRONG = 100;
const GNSSDIAG_SPOOFING_PROTOCOL = 18;     // older receivers have no spoofing detector
const GNSSDIAG_TREND_MS = 10 * 60 * 1000;
const GNSSDIAG_VIEWS = ["SKY", "SIGNAL", "LIST", "DATA", "TREND"];

// The first letter of SatelliteID (main/gps.go), in the order they are shown.
const GNSSDIAG_SYSTEMS = {
    G: { name: "GPS", color: "#4aa8ff" },
    R: { name: "GLONASS", color: "#ff6060" },
    E: { name: "Galileo", color: "#40d878" },
    B: { name: "BeiDou", color: "#ffa030" },
    S: { name: "SBAS", color: "#c880ff" },
    Q: { name: "QZSS", color: "#30d8d8" },
    U: { name: "Unknown", color: "#aaaaaa" }
};

// The lower nibble of GPS_detected_type, as addons/js/sensors.js names it.
const GNSSDIAG_RECEIVERS = {
    1: "Generic GPS", 2: "Prolific USB-serial", 3: "OGN Tracker", 4: "u-blox", 5: "u-blox 10",
    7: "u-blox 6/7", 8: "u-blox 8", 9: "u-blox 9", 10: "USB/Serial IN", 11: "SoftRF Dongle",
    12: "Network", 13: "SoftRF", 15: "GxAirCom"
};
const GNSSDIAG_FIX = { 0: "No fix", 1: "3D", 2: "3D + SBAS", 6: "Dead reckoning" };

const GNSSDIAG_GO_ZERO_MS = Date.parse("0001-01-01T00:00:00Z"); // Go's zero time.Time: "never"

// gnssdiagAge is the age in ms of a timestamp on the daemon's uptime clock, -1 for never or not known.
function gnssdiagAge(stamp, now) {
    const t = Date.parse(stamp);
    return !isFinite(t) || t === GNSSDIAG_GO_ZERO_MS || !isFinite(now) ? -1 : Math.max(0, now - t);
}

// gnssdiagSatellites turns the /getSatellites map into a list: used first, then by system and number.
function gnssdiagSatellites(map) {
    const order = Object.keys(GNSSDIAG_SYSTEMS);
    return Object.keys(map || {}).map(function (key) {
        const s = map[key];
        const id = s.SatelliteID || key;
        const letter = GNSSDIAG_SYSTEMS[id[0]] ? id[0] : "U";
        const received = s.Signal > 0;
        // The daemon writes -999 for an angle the receiver did not send, -99 for no signal.
        const placed = s.Elevation >= -90 && s.Azimuth >= 0;
        return {
            id: id, key: letter, number: parseInt(id.slice(1), 10) || 0,
            system: GNSSDIAG_SYSTEMS[letter].name, color: GNSSDIAG_SYSTEMS[letter].color,
            elevation: s.Elevation, azimuth: s.Azimuth, placed: placed,
            signal: received ? s.Signal : 0, received: received, used: !!s.InSolution,
            elevationText: s.Elevation >= -90 ? s.Elevation + "°" : "--",
            azimuthText: s.Azimuth >= 0 ? s.Azimuth + "°" : "--",
            signalText: received ? String(s.Signal) : "--",
            state: s.InSolution ? "used" : received ? "received" : "no signal"
        };
    }).sort(function (a, b) {
        return (b.used - a.used) || (order.indexOf(a.key) - order.indexOf(b.key)) || (a.number - b.number);
    });
}

// gnssdiagSystems counts the satellites used and received per constellation.
function gnssdiagSystems(sats) {
    return Object.keys(GNSSDIAG_SYSTEMS).map(function (key) {
        const own = sats.filter(function (s) { return s.key == key; });
        return {
            key: key, name: GNSSDIAG_SYSTEMS[key].name, color: GNSSDIAG_SYSTEMS[key].color, total: own.length,
            used: own.filter(function (s) { return s.used; }).length,
            seen: own.filter(function (s) { return s.received; }).length
        };
    }).filter(function (s) { return s.total > 0; });
}

// gnssdiagSignalMean is the mean C/N0 of the four strongest satellites, NaN with fewer than four.
function gnssdiagSignalMean(sats) {
    const top = sats.map(function (s) { return s.signal; }).filter(function (v) { return v > 0; })
        .sort(function (a, b) { return b - a; }).slice(0, 4);
    return top.length < 4 ? NaN : top.reduce(function (a, b) { return a + b; }, 0) / 4;
}

function gnssdiagSignal(mean) {
    if (!isFinite(mean)) return { cls: "gnssdiagBad", text: "fewer than 4 satellites received" };
    const value = ", " + mean.toFixed(0) + " dB-Hz (4 strongest)";
    if (mean >= GNSSDIAG_SIGNAL_GOOD) return { cls: "gnssdiagGood", text: "good" + value };
    if (mean >= GNSSDIAG_SIGNAL_FAIR) return { cls: "gnssdiagFair", text: "fair" + value };
    return { cls: "gnssdiagBad", text: "weak" + value };
}

// gnssdiagVdop: PDOP² = HDOP² + VDOP². The daemon publishes the first two only.
function gnssdiagVdop(pdop, hdop) {
    return hdop > 0 && pdop >= hdop ? Math.sqrt(pdop * pdop - hdop * hdop) : NaN;
}

// gnssdiagReported: an age the daemon publishes, recent enough for the values that go with it.
function gnssdiagReported(age) {
    return age >= 0 && age <= GNSSDIAG_REPORT_MS;
}

/**
 * gnssdiagVerdict is the state of the GPS in one word and the reason. current: the receiver is
 * talking, so its satellites may be shown; fix: the position may be shown.
 */
function gnssdiagVerdict(set, st, sit, age, sats) {
    function v(state, text, reason, current, fix) {
        return { state: state, text: text, reason: reason, current: !!current, fix: !!fix };
    }
    if (set && set.GPS_Enabled === false) return v("off", "OFF", "GPS_Enabled is off in the settings");
    if (!st) return v("fail", "NO DATA", "no status from the daemon");
    const backup = st.GPS_Source == "RB-SERIAL"; // main/gpsbackup.go: the position is the remote device's
    if (!st.GPS_connected && !backup) return v("fail", "NOT FOUND", "no GNSS receiver connected");
    if (age < 0) return v("fail", "NO DATA", "receiver found, nothing received yet");
    if (age > GNSSDIAG_STALE_MS) return v("fail", "STALE", "receiver silent for " + Math.round(age / 1000) + " s");

    // What makes the position itself doubtful, or explains why there is none, comes first.
    const positioned = !!sit.GPSFixQuality;
    // The reports are about the own receiver: they say nothing of a position from the backup.
    const rf = !backup && gnssdiagReported(st.GNSS_RF_AgeMs), nav = !backup && gnssdiagReported(st.GNSS_Status_AgeMs);
    if (nav && st.GNSS_Spoofing >= 2) return v("fail", "SPOOFING", "false satellite signals indicated: do not trust the position", true, positioned);
    if (rf && st.GNSS_Antenna == 3) return v("fail", "ANTENNA", "antenna short circuit", true, positioned);
    if (rf && st.GNSS_Antenna == 4) return v("fail", "ANTENNA", "antenna not connected", true, positioned);
    if (rf && st.GNSS_Jamming == 3) return v("fail", "JAMMED", "interference, no reliable fix", true, positioned);
    if (rf && st.GNSS_Jamming == 2) return v("warn", "INTERFERENCE", "interference visible, the fix still holds", true, positioned);

    const received = sats.filter(function (s) { return s.received; }).length;
    const used = sats.filter(function (s) { return s.used; }).length;
    if (!sit.GPSFixQuality) {
        return v("warn", "NO FIX", received < 4 ? received + " satellites received, 4 needed"
            : received + " satellites received, waiting for a fix", true);
    }
    const accuracy = sit.GPSHorizontalAccuracy;
    if (sit.GPSFixQuality == 6) return v("warn", "DEAD RECKONING", "position estimated without satellites", true, true);
    if (!(accuracy < GNSSDIAG_POOR_ACCURACY_M)) {
        return v("warn", "POOR", "accuracy ±" + Math.round(accuracy) + " m, ground track not usable", true, true);
    }
    if (sit.GPSHDOP > GNSSDIAG_POOR_HDOP) {
        return v("warn", "POOR", "satellites badly placed, HDOP " + sit.GPSHDOP.toFixed(1), true, true);
    }
    const mean = gnssdiagSignalMean(sats);
    if (mean < GNSSDIAG_SIGNAL_FAIR) {
        return v("warn", "WEAK", "signals " + mean.toFixed(0) + " dB-Hz: check antenna and sky view", true, true);
    }
    return v("ok", backup ? "BACKUP" : "OK", (GNSSDIAG_FIX[sit.GPSFixQuality] || "Fix") + " · " + used + " of " + received + " used · ±"
        + accuracy.toFixed(1) + " m", true, true);
}

// gnssdiagData is the DATA view: groups of name and value. A value that is not current is "--".
function gnssdiagData(st, sit, verdict, age) {
    const NA = "--";
    function num(ok, value, digits, unit) {
        return ok && typeof value === "number" && isFinite(value) ? value.toFixed(digits) + unit : NA;
    }
    function row(k, value, cls) { return { k: k, v: value, cls: cls || "" }; }
    const fix = verdict.fix, cur = verdict.current;
    const hAcc = sit.GPSHorizontalAccuracy, vAcc = sit.GPSVerticalAccuracy;
    const time = new Date(sit.GPSTime);
    const timeOk = cur && isFinite(time) && time.getUTCFullYear() >= 2000;
    const moving = fix && sit.GPSGroundSpeed > GNSSDIAG_TRACK_MIN_KT;
    const type = st ? (st.GPS_detected_type || 0) : 0;
    const s = cur && st ? st : {};
    const rf = gnssdiagReported(s.GNSS_RF_AgeMs), nav = gnssdiagReported(s.GNSS_Status_AgeMs);
    const raim = gnssdiagReported(s.GNSS_RAIM_AgeMs);
    function word(ok, value, words, classes) {
        return [ok ? words[value] || "Unknown" : NA, ok && classes ? classes[value] : ""];
    }
    const jam = word(rf, s.GNSS_Jamming, ["Not checked", "None", "Visible, fix OK", "Critical"], ["", "gnssdiagGood", "gnssdiagFair", "gnssdiagBad"]);
    const ant = word(rf, s.GNSS_Antenna, ["Starting", "Not known", "OK", "SHORT", "OPEN"], ["", "", "gnssdiagGood", "gnssdiagBad", "gnssdiagBad"]);
    const power = word(rf, s.GNSS_AntennaPower, ["Off", "On", "Not known"]);
    const spoof = parseFloat(s.GNSS_Protocol) < GNSSDIAG_SPOOFING_PROTOCOL ? ["Not supported", ""]
        : word(nav, s.GNSS_Spoofing, ["Not checked", "None", "INDICATED", "INDICATED"], ["", "gnssdiagGood", "gnssdiagBad", "gnssdiagBad"]);
    const cw = s.GNSS_JammingCW;
    const check = !raim ? [NA, ""] : s.GNSS_RAIM_FailedSat ? ["Faulty " + s.GNSS_RAIM_FailedSat, "gnssdiagFair"]
        : s.GNSS_RAIM_ErrorH >= 0 ? ["Passed", "gnssdiagGood"] : ["Not possible", "gnssdiagFair"];
    const checked = raim && s.GNSS_RAIM_ErrorH >= 0;
    // While the remote device gives the position, these are still about RB-01's own receiver.
    const own = s.GPS_Source == "RB-SERIAL" ? " (own GPS)" : "";
    return [
        { name: "Fix", rows: [
            row("Type", cur ? GNSSDIAG_FIX[sit.GPSFixQuality] || "Unknown" : NA),
            row("Horizontal", fix && hAcc < 10000 ? "±" + hAcc.toFixed(1) + " m" : NA),
            row("Vertical", fix && vAcc < 10000 ? "±" + vAcc.toFixed(1) + " m" : NA),
            row("HDOP", num(fix && sit.GPSHDOP > 0, sit.GPSHDOP, 1, "")),
            row("VDOP", num(fix, gnssdiagVdop(sit.GPSPDOP, sit.GPSHDOP), 1, "")),
            row("PDOP", num(fix && sit.GPSPDOP > 0, sit.GPSPDOP, 1, "")),
            row("NACp", fix ? sit.GPSNACp + " of 11" : NA)] },
        { name: "Position", rows: [
            row("Latitude", num(fix, sit.GPSLatitude, 5, "°")),
            row("Longitude", num(fix, sit.GPSLongitude, 5, "°")),
            row("Altitude MSL", num(fix, sit.GPSAltitudeMSL, 0, " ft")),
            row("Ellipsoid", num(fix, sit.GPSHeightAboveEllipsoid, 0, " ft")),
            row("Geoid sep.", num(fix, sit.GPSGeoidSep, 0, " ft"))] },
        { name: "Motion and time", rows: [
            row("Ground speed", num(fix, sit.GPSGroundSpeed, 1, " kt")),
            row("Track true", num(moving, sit.GPSTrueCourse, 0, "°")),
            row("Vertical", num(fix, sit.GPSVerticalSpeed * 60, 0, " ft/min")), // ft/s
            row("UTC", timeOk ? time.toISOString().slice(11, 19) : NA),
            row("Date", timeOk ? time.toISOString().slice(0, 10) : NA)] },
        { name: "Interference" + own, rows: [
            row("Jamming", jam[0], jam[1]),
            row("Narrow-band", rf ? cw + " of 255" : NA, !rf ? "" : cw > GNSSDIAG_CW_STRONG ? "gnssdiagBad" : cw >= GNSSDIAG_CW_QUIET ? "gnssdiagFair" : "gnssdiagGood"),
            row("Noise", rf ? String(s.GNSS_Noise) : NA),
            row("Gain (AGC)", rf ? Math.round(s.GNSS_AGC / 8191 * 100) + " %" : NA),
            row("Spoofing", spoof[0], spoof[1]),
            row("Antenna", ant[0], ant[1]),
            row("Antenna power", power[0])] },
        { name: "Integrity" + own, rows: [
            row("RAIM check", check[0], check[1]),
            row("Error horiz. 1σ", num(checked, s.GNSS_RAIM_ErrorH, 1, " m")),
            row("Error vert. 1σ", num(checked, s.GNSS_RAIM_ErrorV, 1, " m"))] },
        { name: "Receiver", rows: [
            row("Position from", !fix ? NA : st && st.GPS_Source == "RB-SERIAL" ? "Backup" : "Own GPS"),
            row("Backup", !st || !st.GPS_Backup_Device ? "Off" : st.GPS_Backup_Ready ? "Ready" : "Not ready",
                st && st.GPS_Backup_Device ? st.GPS_Backup_Ready ? "gnssdiagGood" : "gnssdiagFair" : ""),
            row("Type", st && st.GPS_connected ? GNSSDIAG_RECEIVERS[type & 0x0f] || "Unknown" : NA),
            row("Tracked", cur ? String(sit.GPSSatellitesTracked) : NA),
            row("Fix rate", num(fix && sit.GPSPositionSampleRate > 0, sit.GPSPositionSampleRate, 1, " Hz")),
            row("Last data", age < 0 ? NA : (age / 1000).toFixed(1) + " s ago", age > GNSSDIAG_STALE_MS ? "gnssdiagBad" : "")]
            .concat(s.GNSS_Firmware ? [row("Firmware", s.GNSS_Firmware), row("Protocol", s.GNSS_Protocol || NA)] : [])
            .concat(s.GNSS_Module ? [row("Module", s.GNSS_Module)] : [])
            .concat(nav && s.GNSS_FirstFixMs > 0 ? [row("First fix after", (s.GNSS_FirstFixMs / 1000).toFixed(0) + " s")] : [])
            .concat(st && st.GPS_NetworkRemoteIp ? [row("Address", st.GPS_NetworkRemoteIp)] : []) }
    ];
}

// gnssdiagCanvas sizes a canvas to its box, in CSS pixels, and clears it. null while it is hidden.
function gnssdiagCanvas(id) {
    const canvas = document.querySelector("[ui-view] #" + id);
    if (!canvas) return null;
    const w = canvas.parentElement.clientWidth, h = canvas.parentElement.clientHeight;
    if (w < 20 || h < 20) return null;
    const ratio = window.devicePixelRatio || 1;
    canvas.width = Math.round(w * ratio);
    canvas.height = Math.round(h * ratio);
    canvas.style.width = w + "px";
    canvas.style.height = h + "px";
    const ctx = canvas.getContext("2d");
    ctx.scale(ratio, ratio);
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    return { ctx: ctx, w: w, h: h, font: Math.max(10, Math.min(window.innerWidth, window.innerHeight) * 0.024) };
}

// gnssdiagDrawSky: north up, the zenith in the centre, the horizon on the rim. track: degrees true or null.
function gnssdiagDrawSky(sats, track) {
    const c = gnssdiagCanvas("addonGnssdiagSkyCanvas");
    if (!c) return;
    const ctx = c.ctx, cx = c.w / 2, cy = c.h / 2;
    const dot = c.font * 0.95;
    const R = Math.min(c.w, c.h) / 2 - c.font * 1.4;
    function at(elevation, azimuth) {
        const r = (90 - Math.max(0, elevation)) / 90 * R, a = azimuth * Math.PI / 180;
        return [cx + r * Math.sin(a), cy - r * Math.cos(a)];
    }
    ctx.strokeStyle = "#555";
    for (let a = 0; a < 180; a += 45) {
        ctx.beginPath();
        ctx.moveTo.apply(ctx, at(0, a));
        ctx.lineTo.apply(ctx, at(0, a + 180));
        ctx.stroke();
    }
    ctx.font = c.font * 0.85 + "px sans-serif";
    [0, 30, 60].forEach(function (el) {
        ctx.strokeStyle = el ? "#555" : "#aaa";
        ctx.beginPath();
        ctx.arc(cx, cy, (90 - el) / 90 * R, 0, 2 * Math.PI);
        ctx.stroke();
        if (el) {
            const p = at(el, 22);
            ctx.fillStyle = "#999";
            ctx.fillText(el + "°", p[0], p[1]);
        }
    });
    ctx.font = "bold " + c.font + "px sans-serif";
    ctx.fillStyle = "#fff";
    ["N", "E", "S", "W"].forEach(function (name, i) {
        const a = i * Math.PI / 2, r = R + c.font * 0.8;
        ctx.fillText(name, cx + r * Math.sin(a), cy - r * Math.cos(a));
    });
    if (track !== null) { // where the aircraft is going: a triangle on the rim
        ctx.save();
        ctx.translate(cx, cy);
        ctx.rotate(track * Math.PI / 180);
        ctx.fillStyle = "#ff00ff";
        ctx.beginPath();
        ctx.moveTo(0, -R - c.font * 0.4);
        ctx.lineTo(-c.font * 0.6, -R + c.font * 0.8);
        ctx.lineTo(c.font * 0.6, -R + c.font * 0.8);
        ctx.fill();
        ctx.restore();
    }
    // The used ones last, on top.
    sats.filter(function (s) { return s.placed; }).reverse().forEach(function (s) {
        const p = at(s.elevation, s.azimuth);
        ctx.globalAlpha = s.received ? 1 : 0.6;
        ctx.beginPath();
        ctx.arc(p[0], p[1], dot, 0, 2 * Math.PI);
        ctx.fillStyle = s.used ? s.color : "#000";
        ctx.fill();
        ctx.strokeStyle = s.color;
        ctx.lineWidth = 1.5;
        ctx.setLineDash(s.received ? [] : [2, 2]);
        ctx.stroke();
        ctx.setLineDash([]);
        ctx.font = "bold " + c.font * 0.75 + "px sans-serif";
        ctx.fillStyle = s.used ? "#000" : s.color;
        ctx.fillText(s.id, p[0], p[1]);
        ctx.globalAlpha = 1;
    });
    ctx.lineWidth = 1;
}

// gnssdiagDrawSignals: a bar per received satellite, C/N0 in dB-Hz, solid when used.
function gnssdiagDrawSignals(sats) {
    const c = gnssdiagCanvas("addonGnssdiagSignalCanvas");
    if (!c) return;
    const ctx = c.ctx;
    const bars = sats.filter(function (s) { return s.received; });
    const left = c.font * 1.8, top = c.font, bottom = c.h - c.font * 2.4;
    const max = Math.max(55, Math.max.apply(null, bars.map(function (s) { return s.signal; }).concat(0)) + 5);
    function y(v) { return bottom - v / max * (bottom - top); }
    ctx.font = c.font * 0.85 + "px sans-serif";
    for (let v = 0; v <= max; v += 10) {
        ctx.strokeStyle = v == GNSSDIAG_SIGNAL_GOOD ? "#00a000" : v == GNSSDIAG_SIGNAL_FAIR ? "#a0a000" : "#333";
        ctx.beginPath();
        ctx.moveTo(left, y(v));
        ctx.lineTo(c.w, y(v));
        ctx.stroke();
        ctx.fillStyle = "#999";
        ctx.fillText(v, left / 2, y(v));
    }
    if (!bars.length) {
        ctx.fillStyle = "#999";
        ctx.font = c.font * 1.2 + "px sans-serif";
        ctx.fillText("No signals", c.w / 2, c.h / 2);
        return;
    }
    const step = Math.min((c.w - left) / bars.length, c.font * 4);
    const size = Math.min(c.font * 0.85, step * 0.8);
    bars.forEach(function (s, i) {
        const x = left + (i + 0.5) * step, w = step * 0.7;
        ctx.fillStyle = s.used ? s.color : "#000";
        ctx.strokeStyle = s.color;
        ctx.fillRect(x - w / 2, y(s.signal), w, bottom - y(s.signal));
        ctx.strokeRect(x - w / 2, y(s.signal), w, bottom - y(s.signal));
        ctx.font = size + "px sans-serif";
        ctx.fillStyle = "#fff";
        if (step > size * 1.3) ctx.fillText(s.signal, x, y(s.signal) - size * 0.7);
        ctx.save(); // the names upright, so forty of them still fit
        ctx.translate(x, bottom + c.font * 0.3);
        ctx.rotate(-Math.PI / 2);
        ctx.textAlign = "right";
        ctx.fillStyle = s.used ? "#fff" : "#999";
        ctx.fillText(s.id, 0, 0);
        ctx.restore();
    });
}

// gnssdiagDrawTrend: four strips since the first sample, from one minute wide up to ten. A missing value breaks the line.
function gnssdiagDrawTrend(samples, now) {
    const c = gnssdiagCanvas("addonGnssdiagTrendCanvas");
    if (!c) return;
    const ctx = c.ctx;
    const strips = [
        { name: "Satellites used", field: "used", color: "#4aa8ff", unit: "", digits: 0, min: 10 },
        { name: "Accuracy ±m", field: "accuracy", color: "#ffff00", unit: " m", digits: 1, min: 5 },
        { name: "Signal, 4 strongest", field: "signal", color: "#40d878", unit: " dB-Hz", digits: 0, min: 50 },
        { name: "Narrow-band interference", field: "cw", color: "#ff8080", unit: "", digits: 0, min: 255 }
    ];
    const left = c.font * 2, axis = c.font * 1.4;
    const H = (c.h - axis) / strips.length;
    const span = Math.min(GNSSDIAG_TREND_MS, Math.max(60000, samples.length ? now - samples[0].t : 0));
    function x(t) { return c.w - (now - t) / span * (c.w - left); }
    strips.forEach(function (s, n) {
        const top = n * H + c.font * 1.5, bottom = (n + 1) * H - 4;
        const values = samples.map(function (p) { return p[s.field]; }).filter(isFinite);
        const max = Math.max.apply(null, values.concat(s.min));
        function y(v) { return bottom - v / max * (bottom - top); }
        ctx.strokeStyle = "#444";
        ctx.strokeRect(left, top, c.w - left - 1, bottom - top);
        ctx.font = c.font * 0.85 + "px sans-serif";
        ctx.fillStyle = "#999";
        ctx.textAlign = "right";
        ctx.fillText(max.toFixed(0), left - 4, top + c.font * 0.4);
        ctx.fillText("0", left - 4, bottom - c.font * 0.4);
        ctx.textAlign = "left";
        ctx.fillStyle = s.color;
        const last = samples.length ? samples[samples.length - 1][s.field] : NaN;
        ctx.fillText(s.name + ": " + (isFinite(last) ? last.toFixed(s.digits) + s.unit : "--"), left, top - c.font * 0.7);
        ctx.strokeStyle = s.color;
        ctx.lineWidth = 2;
        ctx.beginPath();
        let pen = false;
        samples.forEach(function (p) {
            if (!isFinite(p[s.field])) { pen = false; return; }
            ctx[pen ? "lineTo" : "moveTo"](x(p.t), y(p[s.field]));
            pen = true;
        });
        ctx.stroke();
        ctx.lineWidth = 1;
    });
    ctx.fillStyle = "#999";
    ctx.textAlign = "left";
    ctx.fillText("-" + (span / 60000).toFixed(span % 60000 ? 1 : 0) + " min", left, c.h - axis / 2);
    ctx.textAlign = "right";
    ctx.fillText("now", c.w, c.h - axis / 2);
}

function GnssdiagCtrl($rootScope, $scope, $state, $http, $interval, $timeout) {

    const name = "gnssdiag";
    $scope.keypadFocus = new KeypadFocus($scope, $state, name);

    $scope.views = GNSSDIAG_VIEWS;
    $scope.view = GNSSDIAG_VIEWS[0];
    $scope.usedOnly = false;
    $scope.verdict = { state: "off", text: "", reason: "Waiting for the daemon status" };
    $scope.losses = 0;

    const openedAt = Date.now();
    let settings = null;
    let status = null, statusAt = 0, uptime = NaN;
    let satellites = [], asking = false, satellitesAt = 0;
    const samples = [];
    let hadFix = false;

    function poll() {
        if (asking) return;
        asking = true;
        $http.get(URL_HOST_PROTOCOL + URL_HOST_BASE + "/getSatellites", { params: { "_": Date.now() }, timeout: 3000 })
            .then(function (response) {
                satellites = gnssdiagSatellites(response.data);
                satellitesAt = Date.now();
            }, function () { })
            .finally(function () { asking = false; });
    }

    function shown(sats) {
        return $scope.usedOnly ? sats.filter(function (s) { return s.used; }) : sats;
    }

    function draw() {
        const sit = window.situation || {};
        const sats = $scope.list || [];
        if ($scope.view == "SKY") {
            gnssdiagDrawSky(sats, $scope.verdict.fix && sit.GPSGroundSpeed > GNSSDIAG_TRACK_MIN_KT ? sit.GPSTrueCourse : null);
        } else if ($scope.view == "SIGNAL") gnssdiagDrawSignals(sats);
        else if ($scope.view == "TREND") gnssdiagDrawTrend(samples, Date.now());
    }

    function refresh() {
        const now = Date.now();
        const fresh = status && now - statusAt < GNSSDIAG_STATUS_TIMEOUT_MS ? status : null;
        if (!fresh && now - openedAt < GNSSDIAG_STATUS_TIMEOUT_MS) return; // still waiting for the first one
        const sit = window.situation || {};
        const age = gnssdiagAge(sit.GPSLastValidNMEAMessageTime, uptime + (now - statusAt));
        const known = now - satellitesAt < GNSSDIAG_STATUS_TIMEOUT_MS ? satellites : [];
        const verdict = gnssdiagVerdict(settings, fresh, sit, age, known);
        const sats = verdict.current ? known : [];
        const mean = gnssdiagSignalMean(sats);

        $scope.verdict = verdict;
        $scope.list = shown(sats);
        $scope.systems = gnssdiagSystems(sats);
        $scope.unplaced = $scope.list.filter(function (s) { return !s.placed; }).length;
        $scope.signal = gnssdiagSignal(mean);
        $scope.data = gnssdiagData(fresh, sit, verdict, age);
        $scope.nmea = verdict.current ? sit.GPSLastValidNMEAMessage : "";
        const fix = $scope.data[0].rows;
        $scope.key = [fix[1], fix[2], fix[3], fix[4],
            { k: "Signal", v: isFinite(mean) ? mean.toFixed(0) + " dB-Hz" : "--", cls: $scope.signal.cls }];

        if (hadFix && !verdict.fix) $scope.losses++;
        hadFix = verdict.fix;
        samples.push({
            t: now,
            used: sats.filter(function (s) { return s.used; }).length,
            accuracy: verdict.fix && sit.GPSHorizontalAccuracy < 10000 ? sit.GPSHorizontalAccuracy : NaN,
            signal: mean,
            cw: verdict.current && gnssdiagReported(fresh.GNSS_RF_AgeMs) ? fresh.GNSS_JammingCW : NaN
        });
        while (samples.length && now - samples[0].t > GNSSDIAG_TREND_MS) samples.shift();
        draw();
    }

    $scope.setView = function (v) {
        $scope.view = v;
        $timeout(draw); // once the view has its size
    };
    $scope.toggleUsed = function () {
        $scope.usedOnly = !$scope.usedOnly;
        refresh();
    };

    $http.get(URL_SETTINGS_GET, { params: { "_": Date.now() } }).then(function (response) {
        settings = response.data || {};
    }, function () { });

    function onStatus(e) {
        const first = status === null;
        status = e.detail || {};
        statusAt = Date.now();
        uptime = Date.parse(status.UptimeClock);
        if (first) $timeout(refresh);
    }
    addEventListener("StatusUpdated", onStatus);
    addEventListener("resize", draw);

    poll();
    const ticker = $interval(function () { poll(); refresh(); }, GNSSDIAG_REFRESH_MS);

    $state.get(name).onEnter = function () {
        console.log("onEnter" + name);
    };
    $state.get(name).onExit = function () {
        console.log("onExit" + name);
        $interval.cancel(ticker);
    };
    $scope.$on("$destroy", function () {
        $interval.cancel(ticker);
        removeEventListener("StatusUpdated", onStatus);
        removeEventListener("resize", draw);
    });
}
