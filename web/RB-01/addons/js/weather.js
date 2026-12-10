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
 * weather.js: METAR and TAF. The stations near the aircraft or found by a
 * search, each report decoded, the runway wind components, a ground check of
 * the OAT probe against the nearest METAR, and the decoded reference station
 * posted to /bridge/float so the flight log keeps it.
 * Plan and requirements: docs/tech-debt/metar-taf.md (WX-nnn).
 *
 * Owner decisions 2026-12-09: everything but the fetch is here, the decoder
 * included (WxDecode below: pure functions, no Angular, no DOM, so it can move
 * to Go after testing); the raw reports go to the browser console, not to a
 * table; the OAT check is a status on this page only, no alert, nothing posted.
 * The daemon only fetches (main/wx.go, GET /wx/metar|taf|stationinfo).
 *
 * One path for every source (2026-12-10): the page asks for internet weather
 * through weatherService.request() and builds its list from the reports the
 * service keeps from the /weather websocket (services/serviceweather.js), in the
 * FIS-B shape the UAT uplink also sends. Each /wx answer comes back there, so
 * UAT METARs and TAFs, and any later source sending the same message, show
 * here too. A report without a position (UAT) takes it from db.airfields.json.
 */

// ===========================================================================
// WxDecode: raw METAR / TAF text to plain objects. Units as reported in
// aviation: wind kt, visibility m, heights ft, temperatures °C, QNH hPa.
// ===========================================================================

const WxDecode = (function () {

    const KT_PER_MPS = 1.94384;
    const KT_PER_KMH = 0.539957;
    const M_PER_SM = 1609.344;
    const VIS_UNLIMITED_M = 10000; // 9999 and CAVOK: 10 km or more

    const DESCRIPTORS = { MI: "shallow", PR: "partial", BC: "patches of", DR: "low drifting", BL: "blowing",
        SH: "showers of", TS: "thunderstorm", FZ: "freezing" };
    const PHENOMENA = { DZ: "drizzle", RA: "rain", SN: "snow", SG: "snow grains", IC: "ice crystals",
        PL: "ice pellets", GR: "hail", GS: "small hail", UP: "unknown precipitation", BR: "mist", FG: "fog",
        FU: "smoke", VA: "volcanic ash", DU: "dust", SA: "sand", HZ: "haze", PY: "spray", PO: "dust whirls",
        SQ: "squalls", FC: "funnel cloud", SS: "sandstorm", DS: "duststorm" };
    const COVERS = { FEW: "few", SCT: "scattered", BKN: "broken", OVC: "overcast" };

    const RE_WIND = /^(\d{3}|VRB|\/\/\/)(\d{2,3}|\/\/)(?:G(\d{2,3}))?(KT|MPS|KMH)$/;
    const RE_WIND_VAR = /^(\d{3})V(\d{3})$/;
    const RE_VIS_M = /^(\d{4})(NDV)?$/;
    const RE_VIS_MIN = /^(\d{4})(N|NE|E|SE|S|SW|W|NW)$/;
    const RE_VIS_SM = /^(P|M)?(?:(\d+)|(\d+)\/(\d+))SM$/;
    const RE_RVR = /^R(\d{2}[LCR]?)\/([PM]?\d{4})(?:V([PM]?\d{4}))?(FT)?([UDN])?$/;
    const RE_WX = /^(-|\+|VC)?(MI|PR|BC|DR|BL|SH|TS|FZ)?((?:DZ|RA|SN|SG|IC|PL|GR|GS|UP|BR|FG|FU|VA|DU|SA|HZ|PY|PO|SQ|FC|SS|DS)*)$/;
    const RE_CLOUD = /^(FEW|SCT|BKN|OVC)(\d{3}|\/\/\/)(CB|TCU|\/\/\/)?$/;
    const RE_VV = /^VV(\d{3}|\/\/\/)$/;
    const RE_TEMP = /^(M?\d{2}|\/\/)\/(M?\d{2}|\/\/)?$/;
    const RE_QNH = /^Q(\d{4}|\/\/\/\/)$/;
    const RE_ALT = /^A(\d{4})$/;
    const RE_TIME = /^(\d{2})(\d{2})(\d{2})Z$/;
    const RE_STATION = /^[A-Z][A-Z0-9]{3}$/;
    const RE_TREND_TIME = /^(FM|TL|AT)(\d{2})(\d{2})$/;
    const RE_RWY_STATE = /^R\d{2}[LCR]?\/(?:[0-9\/]{6}|CLRD\d{2})$/;
    const RE_PERIOD = /^(\d{2})(\d{2})\/(\d{2})(\d{2})$/;
    const RE_FM = /^FM(\d{2})(\d{2})(\d{2})$/;
    const RE_PROB = /^PROB(\d{2})$/;
    const RE_TXTN = /^(TX|TN)(M?\d{2})\/(\d{2})(\d{2})Z$/;

    function signed(s) {
        return s.charAt(0) == "M" ? -parseInt(s.substr(1), 10) : parseInt(s, 10);
    }

    function newElements() {
        return { wind: null, visibility: null, weather: [], clouds: [], vvFt: null, cavok: false,
            nsc: false, nsw: false, tokens: [] };
    }

    function weatherText(m) {
        const parts = [];
        if (m[1] == "-") parts.push("light");
        if (m[1] == "+") parts.push("heavy");
        let phen = [];
        for (let k = 0; k < m[3].length; k += 2) phen.push(PHENOMENA[m[3].substr(k, 2)]);
        if (m[2] == "TS" && phen.length) parts.push("thunderstorm with");
        else if (m[2] == "SH" && !phen.length) parts.push("showers");
        else if (m[2]) parts.push(DESCRIPTORS[m[2]]);
        parts.push(phen.join(" and "));
        if (m[1] == "VC") parts.push("in the vicinity");
        return parts.join(" ").replace(/\s+/g, " ").trim();
    }

    // One element common to METAR, its trends and TAF groups; returns how many tokens it
    // used (0 = not an element). Visibility in statute miles may take two tokens: "1 1/2SM".
    function element(tokens, i, e) {
        const t = tokens[i];
        let m;
        if ((m = RE_WIND.exec(t))) {
            const unit = m[4] == "MPS" ? KT_PER_MPS : (m[4] == "KMH" ? KT_PER_KMH : 1);
            const speed = m[2] == "//" ? null : Math.round(parseInt(m[2], 10) * unit);
            e.wind = { dirDeg: /^\d{3}$/.test(m[1]) ? parseInt(m[1], 10) : null, variable: m[1] == "VRB",
                speedKt: speed, gustKt: m[3] ? Math.round(parseInt(m[3], 10) * unit) : null,
                calm: speed === 0 && m[1] == "000", fromDeg: null, toDeg: null };
            return 1;
        }
        if ((m = RE_WIND_VAR.exec(t)) && e.wind) {
            e.wind.fromDeg = parseInt(m[1], 10);
            e.wind.toDeg = parseInt(m[2], 10);
            return 1;
        }
        if (t == "CAVOK") {
            e.cavok = true;
            e.visibility = { m: VIS_UNLIMITED_M, plus: true };
            return 1;
        }
        if ((m = RE_VIS_M.exec(t))) {
            const v = parseInt(m[1], 10);
            e.visibility = { m: v == 9999 ? VIS_UNLIMITED_M : v, plus: v == 9999 };
            return 1;
        }
        if ((m = RE_VIS_MIN.exec(t)) && e.visibility) {
            e.visibility.minM = parseInt(m[1], 10);
            e.visibility.minDir = m[2];
            return 1;
        }
        if (/^\d$/.test(t) && i + 1 < tokens.length && (m = /^(\d)\/(\d{1,2})SM$/.exec(tokens[i + 1]))) {
            e.visibility = { m: Math.round((parseInt(t, 10) + m[1] / m[2]) * M_PER_SM), sm: true };
            return 2;
        }
        if ((m = RE_VIS_SM.exec(t))) {
            const sm = m[2] !== undefined ? parseInt(m[2], 10) : m[3] / m[4];
            e.visibility = { m: Math.round(sm * M_PER_SM), sm: true, plus: m[1] == "P", minus: m[1] == "M" };
            return 1;
        }
        if ((m = RE_CLOUD.exec(t))) {
            e.clouds.push({ cover: m[1], baseFt: m[2] == "///" ? null : parseInt(m[2], 10) * 100,
                type: m[3] && m[3] != "///" ? m[3] : null });
            return 1;
        }
        if ((m = RE_VV.exec(t))) {
            e.vvFt = m[1] == "///" ? null : parseInt(m[1], 10) * 100;
            e.vvGiven = true;
            return 1;
        }
        if (t == "NSC" || t == "NCD" || t == "SKC" || t == "CLR") {
            e.nsc = true;
            return 1;
        }
        if (t == "NSW") {
            e.nsw = true;
            return 1;
        }
        if (/^\/+$/.test(t)) return 1; // visibility, weather or cloud not observed (AUTO): ////, //, /////////
        if ((m = RE_WX.exec(t)) && (m[2] || m[3])) {
            e.weather.push({ code: t, intensity: m[1] || "", descriptor: m[2] || "", phenomena: m[3],
                text: weatherText(m) });
            return 1;
        }
        return 0;
    }

    function tokenize(raw) {
        return String(raw || "").replace(/=+\s*$/, "").trim().split(/\s+/).filter(function (t) { return t; });
    }

    function metar(raw) {
        const tokens = tokenize(raw);
        const r = { raw: String(raw || "").trim(), type: "METAR", station: null, day: null, hour: null,
            minute: null, auto: false, cor: false, nil: false, rvr: [], tempC: null, dewC: null,
            qnhHpa: null, recent: [], windShear: [], runwayState: [], trend: [], remarks: "",
            notDecoded: [] };
        Object.assign(r, newElements());
        let i = 0;
        if (tokens[i] == "METAR" || tokens[i] == "SPECI") r.type = tokens[i++];
        if (tokens[i] == "COR") { r.cor = true; i++; }
        if (RE_STATION.test(tokens[i] || "")) r.station = tokens[i++];
        let m;
        if ((m = RE_TIME.exec(tokens[i] || ""))) {
            r.day = +m[1]; r.hour = +m[2]; r.minute = +m[3];
            i++;
        }
        let target = r; // the body, then the trend group being read
        for (; i < tokens.length; i++) {
            const t = tokens[i];
            if (t == "RMK") {
                r.remarks = tokens.slice(i + 1).join(" ");
                break;
            }
            if (t == "NOSIG") {
                r.trend.push(Object.assign(newElements(), { kind: "NOSIG" }));
                target = r;
                continue;
            }
            if (t == "BECMG" || t == "TEMPO") {
                target = Object.assign(newElements(), { kind: t, times: [] });
                r.trend.push(target);
                continue;
            }
            if (target !== r) {
                if ((m = RE_TREND_TIME.exec(t))) {
                    target.times.push({ kind: m[1], hour: +m[2], minute: +m[3] });
                    target.tokens.push(t);
                    continue;
                }
                const used = element(tokens, i, target);
                if (used) {
                    target.tokens.push.apply(target.tokens, tokens.slice(i, i + used));
                    i += used - 1;
                } else {
                    r.notDecoded.push(t);
                }
                continue;
            }
            if (t == "NIL") { r.nil = true; continue; }
            if (t == "AUTO") { r.auto = true; continue; }
            if (t == "COR") { r.cor = true; continue; }
            if ((m = RE_RVR.exec(t))) {
                r.rvr.push({ runway: m[1], text: t.substr(t.indexOf("/") + 1) });
                continue;
            }
            if (RE_RWY_STATE.test(t)) { r.runwayState.push(t); continue; }
            if ((m = RE_TEMP.exec(t))) {
                r.tempC = m[1] == "//" ? null : signed(m[1]);
                r.dewC = !m[2] || m[2] == "//" ? null : signed(m[2]);
                continue;
            }
            if ((m = RE_QNH.exec(t))) {
                r.qnhHpa = m[1] == "////" ? null : parseInt(m[1], 10);
                continue;
            }
            if ((m = RE_ALT.exec(t))) {
                r.qnhHpa = Math.round(parseInt(m[1], 10) / 100 * 33.8639);
                continue;
            }
            if (/^RE[A-Z]{2,8}$/.test(t)) { r.recent.push(t.substr(2)); continue; }
            if (t == "WS") {
                // WS R23, WS RWY23, WS ALL RWY
                const parts = [t];
                while (i + 1 < tokens.length && /^(R\d{2}[LCR]?|RWY\d{2}[LCR]?|ALL|RWY)$/.test(tokens[i + 1])) {
                    parts.push(tokens[++i]);
                }
                r.windShear.push(parts.join(" "));
                continue;
            }
            const used = element(tokens, i, r);
            if (used) {
                i += used - 1;
                continue;
            }
            r.notDecoded.push(t);
        }
        return r;
    }

    function taf(raw) {
        const tokens = tokenize(raw);
        const r = { raw: String(raw || "").trim(), station: null, amended: false, corrected: false,
            issued: null, validFrom: null, validTo: null, nil: false, cancelled: false, periods: [],
            maxTemp: null, minTemp: null, notDecoded: [] };
        let i = 0;
        if (tokens[i] == "TAF") i++;
        while (tokens[i] == "AMD" || tokens[i] == "COR") {
            if (tokens[i] == "AMD") r.amended = true; else r.corrected = true;
            i++;
        }
        if (RE_STATION.test(tokens[i] || "")) r.station = tokens[i++];
        let m;
        if ((m = RE_TIME.exec(tokens[i] || ""))) {
            r.issued = { day: +m[1], hour: +m[2], minute: +m[3] };
            i++;
        }
        if (tokens[i] == "NIL") { r.nil = true; return r; }
        if ((m = RE_PERIOD.exec(tokens[i] || ""))) {
            r.validFrom = { day: +m[1], hour: +m[2], minute: 0 };
            r.validTo = { day: +m[3], hour: +m[4], minute: 0 };
            i++;
        }
        let period = Object.assign(newElements(), { kind: "BASE", probability: null,
            from: r.validFrom, to: r.validTo });
        r.periods.push(period);
        for (; i < tokens.length; i++) {
            const t = tokens[i];
            if (t == "CNL") { r.cancelled = true; continue; }
            if (t == "RMK") break;
            if ((m = RE_FM.exec(t))) {
                period = Object.assign(newElements(), { kind: "FM", probability: null,
                    from: { day: +m[1], hour: +m[2], minute: +m[3] }, to: r.validTo });
                period.tokens.push(t);
                r.periods.push(period);
                continue;
            }
            if (t == "BECMG" || t == "TEMPO" || (m = RE_PROB.exec(t))) {
                const prob = m && RE_PROB.test(t) ? parseInt(m[1], 10) : null;
                let kind = prob !== null ? "PROB" : t;
                const used = [t];
                if (prob !== null && tokens[i + 1] == "TEMPO") {
                    kind = "PROB TEMPO";
                    used.push(tokens[++i]);
                }
                period = Object.assign(newElements(), { kind: kind, probability: prob, from: null, to: null });
                if ((m = RE_PERIOD.exec(tokens[i + 1] || ""))) {
                    period.from = { day: +m[1], hour: +m[2], minute: 0 };
                    period.to = { day: +m[3], hour: +m[4], minute: 0 };
                    used.push(tokens[++i]);
                }
                period.tokens = used;
                r.periods.push(period);
                continue;
            }
            if ((m = RE_TXTN.exec(t))) {
                const v = { tempC: signed(m[2]), day: +m[3], hour: +m[4] };
                if (m[1] == "TX") r.maxTemp = v; else r.minTemp = v;
                continue;
            }
            const used = element(tokens, i, period);
            if (used) {
                period.tokens.push.apply(period.tokens, tokens.slice(i, i + used));
                i += used - 1;
                continue;
            }
            r.notDecoded.push(t);
        }
        return r;
    }

    // ---- derived values ------------------------------------------------

    // The lowest broken or overcast layer, or the vertical visibility; null = no ceiling.
    function ceilingFt(e) {
        let ceil = null;
        (e.clouds || []).forEach(function (c) {
            if ((c.cover == "BKN" || c.cover == "OVC") && c.baseFt !== null && (ceil === null || c.baseFt < ceil)) {
                ceil = c.baseFt;
            }
        });
        if (e.vvFt !== null && e.vvFt !== undefined && (ceil === null || e.vvFt < ceil)) ceil = e.vvFt;
        return ceil;
    }

    // WX-013: FAA thresholds by default (owner question Q3 open). 1 VFR, 2 MVFR, 3 IFR, 4 LIFR.
    // Visibility below visM is the category. A report in SM is decoded to whole metres
    // ("3SM" = 4828 m, under 3 x 1609.344), so the limits sit a metre lower; MVFR includes
    // 3000 ft and 5 SM themselves.
    const CATEGORY_DEFAULT = [
        { cat: 4, ceilFt: 500, visM: 1 * M_PER_SM - 1 },
        { cat: 3, ceilFt: 1000, visM: 3 * M_PER_SM - 1 },
        { cat: 2, ceilFt: 3000.5, visM: 5 * M_PER_SM + 0.5 }
    ];
    const CATEGORY_NAMES = ["", "VFR", "MVFR", "IFR", "LIFR"];

    function category(visM, ceilFt, table) {
        if ((visM === null || visM === undefined) && (ceilFt === null || ceilFt === undefined)) return 0;
        table = table || CATEGORY_DEFAULT;
        for (let k = 0; k < table.length; k++) {
            const row = table[k];
            if ((ceilFt !== null && ceilFt !== undefined && ceilFt < row.ceilFt) ||
                (visM !== null && visM !== undefined && visM < row.visM)) {
                return row.cat;
            }
        }
        return 1;
    }

    // The weather bit field of the bridge (metar-taf.md §6).
    function weatherBits(e) {
        let bits = 0;
        (e.weather || []).forEach(function (w) {
            const p = w.phenomena || "";
            if (/RA|DZ/.test(p)) bits |= 1;
            if (/SN|SG|PL|GR|GS|IC/.test(p)) bits |= 2;
            if (w.descriptor == "TS") bits |= 4;
            if (/FG|BR/.test(p)) bits |= 8;
            if (w.descriptor == "FZ") bits |= 16;
            if (w.descriptor == "SH") bits |= 32;
            if (w.intensity == "+") bits |= 128;
        });
        (e.clouds || []).forEach(function (c) { if (c.type) bits |= 64; });
        return bits;
    }

    // A DDHHMM group as a UTC Date, in the month that puts it nearest the reference time.
    function dayTime(group, ref) {
        if (!group) return null;
        let best = null;
        for (let dm = -1; dm <= 1; dm++) {
            const d = new Date(Date.UTC(ref.getUTCFullYear(), ref.getUTCMonth() + dm, group.day,
                group.hour, group.minute || 0));
            if (d.getUTCDate() != group.day && group.hour != 24) continue; // 31 in a 30-day month
            if (best === null || Math.abs(d - ref) < Math.abs(best - ref)) best = d;
        }
        return best;
    }

    function merge(base, change) {
        const out = Object.assign(newElements(), base);
        out.weather = base.weather.slice();
        out.clouds = base.clouds.slice();
        if (change.wind) out.wind = change.wind;
        if (change.cavok) {
            out.cavok = true;
            out.visibility = change.visibility;
            out.clouds = [];
            out.vvFt = null;
            out.weather = [];
        } else if (change.visibility) {
            out.visibility = change.visibility;
            out.cavok = false;
        }
        if (change.weather.length) out.weather = change.weather.slice();
        if (change.nsw) out.weather = [];
        if (change.clouds.length || change.nsc || change.vvGiven) {
            out.clouds = change.clouds.slice();
            out.vvFt = change.vvFt;
            if (change.clouds.length || change.nsc) out.vvFt = change.vvGiven ? change.vvFt : null;
            out.cavok = false;
        }
        return out;
    }

    // The TAF periods as times, each with the conditions in force in it: FM restates
    // everything, BECMG changes what it names from its start (taken at the start: the
    // pessimistic end for a worsening), TEMPO and PROB are possible on top of what prevails.
    function tafTimeline(t, ref) {
        const out = [];
        let prevailing = null;
        t.periods.forEach(function (p) {
            const from = dayTime(p.from, ref);
            const to = dayTime(p.to, ref);
            if (p.kind == "BASE" || p.kind == "FM") {
                prevailing = p;
                out.push({ kind: p.kind, from: from, to: to, elements: p, tokens: p.tokens, possible: false });
            } else if (p.kind == "BECMG") {
                prevailing = merge(prevailing || newElements(), p);
                out.push({ kind: p.kind, from: from, to: to, elements: prevailing, tokens: p.tokens, possible: false });
            } else {
                out.push({ kind: p.kind, probability: p.probability, from: from, to: to,
                    elements: merge(prevailing || newElements(), p), tokens: p.tokens, possible: true });
            }
        });
        // A prevailing period ends where the next prevailing one starts
        for (let k = 0; k < out.length; k++) {
            if (out[k].possible) continue;
            for (let n = k + 1; n < out.length; n++) {
                if ((out[n].kind == "FM" || out[n].kind == "BECMG") && out[n].from && out[k].from &&
                    out[n].from > out[k].from) {
                    out[k].until = out[n].from;
                    break;
                }
            }
            if (!out[k].until) out[k].until = dayTime(t.validTo, ref);
        }
        return out;
    }

    // WX-015: the worst of every group in force between from and to.
    function tafWorst(t, from, to, table) {
        const lines = tafTimeline(t, from);
        const w = { visM: null, ceilFt: null, windKt: null, gustKt: null, bits: 0, cat: 0, worst: null };
        lines.forEach(function (l) {
            const start = l.from;
            const end = l.possible ? l.to : (l.until || l.to);
            if (!start || !end || end <= from || start >= to) return;
            const e = l.elements;
            const vis = e.visibility ? e.visibility.m : null;
            const ceil = e.cavok ? null : ceilingFt(e);
            if (vis !== null && (w.visM === null || vis < w.visM)) w.visM = vis;
            if (ceil !== null && (w.ceilFt === null || ceil < w.ceilFt)) w.ceilFt = ceil;
            if (e.wind && e.wind.speedKt !== null && (w.windKt === null || e.wind.speedKt > w.windKt)) w.windKt = e.wind.speedKt;
            if (e.wind && e.wind.gustKt !== null && (w.gustKt === null || e.wind.gustKt > w.gustKt)) w.gustKt = e.wind.gustKt;
            w.bits |= weatherBits(e);
            const c = category(vis, ceil, table);
            if (c > w.cat) { // a tie keeps the earlier group
                w.cat = c;
                w.worst = l;
            }
        });
        return w;
    }

    // Station ids in base 36 for the float bridge: exact in float32 up to "ZZZZ".
    function stationCode(id) {
        if (!id || !/^[A-Z0-9]{1,4}$/.test(id)) return 0;
        return parseInt(id, 36);
    }

    return { metar: metar, taf: taf, ceilingFt: ceilingFt, category: category, categoryName: function (c) { return CATEGORY_NAMES[c] || ""; },
        weatherBits: weatherBits, dayTime: dayTime, tafTimeline: tafTimeline, tafWorst: tafWorst,
        stationCode: stationCode, VIS_UNLIMITED_M: VIS_UNLIMITED_M, COVERS: COVERS };
})();

// ===========================================================================
// The page
// ===========================================================================

angular.module('appControllers').controller('WeatherCtrl', WeatherCtrl);

const WX_AIRFIELDS_URL = URL_HOST_PROTOCOL + URL_HOST_BASE + "/settings/db.airfields.json";
const WX_BRIDGE_URL = URL_HOST_PROTOCOL + URL_HOST_BASE + "/bridge/float";
const WX_EMS_URL = URL_HOST_PROTOCOL + URL_HOST_BASE + "/getEMS";
const WX_REFRESH_MS = 60000;             // WX-044
const WX_RADII_KM = [25, 50, 100, 200];
const WX_REFERENCE_MAX_KM = 50;          // automatic reference station
const WX_REFERENCE_HYSTERESIS_KM = 5;
const WX_TAF_WINDOW_H = 3;               // WX-015, owner question Q5
const WX_MAX_BBOX_DEG = 6;               // main/wx.go wxMaxBBoxDegrees
const WX_PIN_KEY = "wx.reference";
const WX_AGE_AMBER_MIN = 60;
const WX_AGE_RED_MIN = 120;

// The OAT ground check (metar-taf.md §7). Constants until ground runs tune them.
const WX_OAT = {
    groundSpeedKt: 30,       // C1
    stationKm: 30,           // C2
    stationElevM: 300,       // C2
    metarAgeMin: 75,         // C3
    emsFreshMs: 10000,       // C4
    oatMinC: -60, oatMaxC: 60,
    engineRunMs: 120000,     // C5
    taxiKt: 5,               // C5
    lapseCPerKm: 6.5,
    windowMs: 60000,         // median of the last minute
    passC: 3, checkC: 5
};
const WX_FT_PER_M = 3.28084;

function WeatherCtrl($rootScope, $scope, $state, $http, $interval) {

    const name = "weather";
    const controllerName = "WeatherCtrl";

    $scope.radii = WX_RADII_KM;
    $scope.radius = 100;
    $scope.stations = [];           // nearby, nearest first
    $scope.search = { text: "", results: [] };
    $scope.detail = null;           // the station open
    $scope.showRaw = false;
    $scope.status = { offline: false, ageS: null, error: "", loading: false, position: "" };
    $scope.reference = null;        // { id, distKm, pinned }
    $scope.pinned = localStorage.getItem(WX_PIN_KEY) || "";
    $scope.oat = { visible: false };

    let situation = {};
    let ems = {};
    let emsAt = 0;
    let airfields = [];
    let tafs = {};                  // id -> { icaoId, rawTAF } from the reports kept
    let pendingOpen = "";           // a searched station, opened when its METAR arrives
    let requestedPin = "";          // the pinned station already asked for by id
    let rebuildTimer = null;
    let lastPosted = "";
    const logged = {};              // WX-022: raw text already printed
    let oatSamples = [];            // [t, °C]
    let engineSince = 0;

    // The knob: chips, rows and buttons are stops; BACK in the detail returns to the list.
    $scope.keypadFocus = new KeypadFocus($scope, $state, name);

    // ---- helpers -------------------------------------------------------

    function position() {
        const lat = situation.GPSLatitude, lon = situation.GPSLongitude;
        if (typeof lat !== "number" || typeof lon !== "number" || (lat == 0 && lon == 0)) return null;
        return { lat: lat, lon: lon, fix: situation.GPSFixQuality > 0 };
    }

    // WX-006: whole degrees, outward, at most 6 a side.
    function bbox(pos, radiusKm) {
        const dLat = radiusKm / 111.2;
        const dLon = radiusKm / (111.2 * Math.max(0.1, Math.cos(pos.lat * Math.PI / 180)));
        let b = [Math.floor(pos.lat - dLat), Math.floor(pos.lon - dLon), Math.ceil(pos.lat + dLat), Math.ceil(pos.lon + dLon)];
        if (b[2] == b[0]) b[2]++;
        if (b[3] == b[1]) b[3]++;
        if (b[2] - b[0] > WX_MAX_BBOX_DEG) { b[0] = Math.floor(pos.lat) - 3; b[2] = b[0] + WX_MAX_BBOX_DEG; }
        if (b[3] - b[1] > WX_MAX_BBOX_DEG) { b[1] = Math.floor(pos.lon) - 3; b[3] = b[1] + WX_MAX_BBOX_DEG; }
        b[0] = Math.max(-90, b[0]); b[2] = Math.min(90, b[2]);
        b[1] = Math.max(-180, b[1]); b[3] = Math.min(180, b[3]);
        return b.join(",");
    }

    function temp(c) {
        if (c === null || c === undefined) return "--";
        return Math.round(pilotDisplayedTemperaturesFromCelsius(c)) + " " + pilotTemperatureUnit();
    }
    $scope.temp = temp;

    function visText(v) {
        if (!v) return "--";
        if (v.m >= WxDecode.VIS_UNLIMITED_M) return "10 km+";
        if (v.m >= 5000) return Math.round(v.m / 1000) + " km";
        return v.m + " m";
    }

    function windText(w) {
        if (!w) return "--";
        if (w.calm) return "calm";
        let s = (w.variable ? "VRB" : (w.dirDeg === null ? "///" : ("00" + w.dirDeg).slice(-3) + "°")) + " " +
            (w.speedKt === null ? "//" : w.speedKt) + " kt";
        if (w.gustKt) s += " G" + w.gustKt;
        if (w.fromDeg !== null) s += " (" + w.fromDeg + "°-" + w.toDeg + "°)";
        return s;
    }

    function cloudsText(e) {
        if (e.cavok) return "CAVOK";
        const parts = (e.clouds || []).map(function (c) {
            return c.cover + (c.baseFt === null ? " ///" : " " + c.baseFt + " ft") + (c.type ? " " + c.type : "");
        });
        if (e.vvFt !== null && e.vvFt !== undefined) parts.push("VV " + e.vvFt + " ft");
        if (!parts.length) return e.nsc ? "no significant cloud" : "--";
        return parts.join(", ");
    }

    function weatherText(e) {
        if (e.nsw) return "no significant weather";
        return (e.weather || []).map(function (w) { return w.text; }).join(", ");
    }

    function ageMin(obsTimeS) {
        return obsTimeS ? Math.max(0, Math.round((Date.now() / 1000 - obsTimeS) / 60)) : null;
    }

    function ageClass(min) {
        if (min === null) return "";
        return min > WX_AGE_RED_MIN ? "wxAgeRed" : (min > WX_AGE_AMBER_MIN ? "wxAgeAmber" : "");
    }

    function hhmm(d) {
        return d ? ("0" + d.getUTCHours()).slice(-2) + ("0" + d.getUTCMinutes()).slice(-2) + "Z" : "";
    }

    // A TAF time as DDHH, as the TAF writes it: "18-18Z" alone is ambiguous over 24 h
    function hh(d) {
        return d ? ("0" + d.getUTCDate()).slice(-2) + ("0" + d.getUTCHours()).slice(-2) : "";
    }

    // WX-022: each raw report once on the console, for the logs.
    function logRaw(kind, id, raw) {
        if (!raw || logged[raw]) return;
        logged[raw] = true;
        console.log("WX " + kind + " " + id + " " + new Date().toISOString() + " " + raw.replace(/\s+/g, " "));
    }

    // One station of the list from the provider's METAR object and our decode.
    function station(o, pos) {
        const m = WxDecode.metar(o.rawOb || "");
        const ceil = m.cavok ? null : WxDecode.ceilingFt(m);
        const vis = m.visibility ? m.visibility.m : null;
        const cat = WxDecode.category(vis, ceil);
        const s = {
            id: o.icaoId, name: o.name || o.icaoId, lat: o.lat, lon: o.lon, elevM: o.elev,
            obsTime: o.obsTime, metar: m, provider: o, ceilFt: ceil, visM: vis, cat: cat,
            catName: WxDecode.categoryName(cat), distKm: null, bearing: null
        };
        if (pos && typeof o.lat === "number") {
            s.distKm = distance(pos.lon, pos.lat, o.lon, o.lat);
            s.bearing = Math.round(bearing(pos.lon, pos.lat, o.lon, o.lat));
        }
        s.ageMin = ageMin(o.obsTime);
        s.ageClass = ageClass(s.ageMin);
        s.windText = windText(m.wind);
        s.visText = visText(m.visibility);
        s.ceilText = m.cavok ? "CAVOK" : (ceil === null ? "no ceiling" : ceil + " ft");
        s.tempText = temp(m.tempC);
        s.qnhText = m.qnhHpa ? m.qnhHpa + " hPa" : "";
        logRaw("METAR", s.id, o.rawOb);
        return s;
    }

    // ---- the reports kept by serviceweather.js --------------------------

    function weather() {
        return window.weatherService;
    }

    // A /weather report as the provider object station() reads. Position, name and
    // elevation come with an internet report; for a UAT one from db.airfields.json.
    function fromReport(m) {
        const a = (typeof m.Lat !== "number" || typeof m.Elev !== "number") ? airfieldOf(m.Location) : null;
        let obsTime = m.ObsTime || null;
        if (!obsTime && /^\d{6}Z$/.test(m.Time || "")) {
            const d = WxDecode.dayTime({ day: +m.Time.substr(0, 2), hour: +m.Time.substr(2, 2), minute: +m.Time.substr(4, 2) }, new Date());
            obsTime = d ? Math.round(d.getTime() / 1000) : null;
        }
        return {
            icaoId: m.Location, name: m.Name || (a && a.name) || m.Location,
            lat: typeof m.Lat === "number" ? m.Lat : (a ? a.Lat : undefined),
            lon: typeof m.Lon === "number" ? m.Lon : (a ? a.Lon : undefined),
            elev: typeof m.Elev === "number" ? m.Elev : (a && typeof a.Ele === "number" ? a.Ele : undefined),
            obsTime: obsTime, rawOb: weatherRawText(m), source: m.Source
        };
    }

    function keptMetar(id) {
        const m = window.weatherReports && window.weatherReports["METAR " + id];
        return m ? station(fromReport(m), position()) : null;
    }

    // The list, the TAFs, the reference and the detail from the reports kept
    function rebuild() {
        const svc = weather();
        if (!svc) return;
        tafs = {};
        svc.reports("TAF").forEach(function (m) {
            const t = { icaoId: m.Location, rawTAF: weatherRawText(m) };
            tafs[m.Location] = t;
            logRaw("TAF", m.Location, t.rawTAF);
        });
        const pos = position();
        if (pos) {
            const list = svc.reports("METAR")
                .map(function (m) { return station(fromReport(m), pos); })
                .filter(function (s) { return s.distKm !== null && s.distKm <= $scope.radius; });
            list.sort(function (a, b) { return a.distKm - b.distKm; });
            $scope.stations = list;
        }
        chooseReference();
        decorateTafs();
        openPending();
        publish();
    }

    // Many reports arrive together (one per station of a bbox): one rebuild for them
    function onWeather() {
        if (!$scope || $state.current.controller != controllerName) {
            removeEventListener("WeatherUpdated", onWeather);
            return;
        }
        if (rebuildTimer) return;
        rebuildTimer = setTimeout(function () {
            rebuildTimer = null;
            $scope.$evalAsync(rebuild);
        }, 150);
    }

    function openPending() {
        if (!pendingOpen) return;
        const s = keptMetar(pendingOpen);
        if (!s) return;
        pendingOpen = "";
        $scope.showRaw = false;
        openDetail(s);
    }

    // ---- fetching ------------------------------------------------------

    function readStatus(response) {
        const h = response.headers ? response.headers() : {};
        $scope.status.offline = h["x-wx-offline"] == "1";
        $scope.status.ageS = h["x-wx-age"] !== undefined ? parseInt(h["x-wx-age"], 10) : null;
    }

    function failed(response) {
        $scope.status.loading = false;
        const offline = response.headers && response.headers()["x-wx-offline"] == "1";
        $scope.status.offline = offline || response.status <= 0;
        if (response.status == 404) $scope.status.error = "This daemon has no /wx: update RB-01";
        else if (response.status == 503 && offline) $scope.status.error = "No internet: no weather received yet";
        else $scope.status.error = (response.data && response.data.Error) || ("No answer (HTTP " + response.status + ")");
        // WX-043: the list already shown stays, with its age
    }

    // The TAFs arrive on /weather like the METARs
    function loadTafs(ids) {
        if (!ids.length || !weather()) return;
        weather().request("taf", { ids: ids.slice(0, 20).join(",") }).then(rebuild, function () { /* the METARs are enough to show */ });
    }

    function tafOf(id) {
        const t = tafs[id];
        if (!t) return null;
        const decoded = WxDecode.taf(t.rawTAF || "");
        return { provider: t, decoded: decoded };
    }

    function decorateTafs() {
        $scope.stations.forEach(function (s) { s.hasTaf = !!tafs[s.id]; });
        if ($scope.detail) {
            const id = $scope.detail.station.id;
            openDetail($scope.stations.find(function (s) { return s.id == id; }) || keptMetar(id) || $scope.detail.station);
        }
    }

    function refresh() {
        const pos = position();
        if (!pos) {
            $scope.status.position = "No position yet";
            return;
        }
        $scope.status.position = pos.fix ? "GPS position" : "Last known position";
        if (!weather()) return;
        requestedPin = "";
        $scope.status.loading = true;
        weather().request("metar", { bbox: bbox(pos, $scope.radius) }).then(function (response) {
            $scope.status.loading = false;
            $scope.status.error = "";
            readStatus(response);
            // The reports come on /weather; the answer only says which TAFs to ask for
            const ids = (Array.isArray(response.data) ? response.data : [])
                .filter(function (o) { return typeof o.lat === "number" && distance(pos.lon, pos.lat, o.lon, o.lat) <= $scope.radius; })
                .map(function (o) { return o.icaoId; });
            rebuild();
            loadTafs(ids);
        }, failed);
    }

    // ---- reference station (§6) ----------------------------------------

    function chooseReference() {
        const list = $scope.stations;
        if ($scope.pinned) {
            const p = list.find(function (s) { return s.id == $scope.pinned; });
            const kept = p || keptMetar($scope.pinned);
            if (kept) {
                $scope.reference = { station: kept, pinned: true };
            }
            if (!p && requestedPin != $scope.pinned && weather()) {
                // Pinned but not in the radius: ask for it by id, once a refresh; it arrives on /weather
                requestedPin = $scope.pinned;
                weather().request("metar", { ids: $scope.pinned }).then(rebuild, function () { });
                loadTafs([$scope.pinned]);
            }
            return;
        }
        const near = list.find(function (s) { return s.distKm <= WX_REFERENCE_MAX_KM; });
        if (!near) {
            $scope.reference = null;
            return;
        }
        const cur = $scope.reference && !$scope.reference.pinned
            ? list.find(function (s) { return s.id == $scope.reference.station.id; }) : null;
        if (cur && cur.distKm <= WX_REFERENCE_MAX_KM && near.distKm > cur.distKm - WX_REFERENCE_HYSTERESIS_KM) {
            $scope.reference = { station: cur, pinned: false };
        } else {
            $scope.reference = { station: near, pinned: false };
        }
    }

    $scope.pin = function (s) {
        $scope.pinned = ($scope.pinned == s.id) ? "" : s.id;
        if ($scope.pinned) localStorage.setItem(WX_PIN_KEY, $scope.pinned);
        else localStorage.removeItem(WX_PIN_KEY);
        chooseReference();
        publish();
    };

    // ---- the float bridge (§6, WX-020, WX-021) --------------------------

    function bridgeValues() {
        const ref = $scope.reference && $scope.reference.station;
        if (!ref) return null;
        const m = ref.metar;
        const w = m.wind;
        const v = {
            wx_station: WxDecode.stationCode(ref.id),
            wx_station_elev_m: typeof ref.elevM === "number" ? ref.elevM : -999,
            wx_metar_obs: m.day !== null ? m.day * 10000 + m.hour * 100 + m.minute : 0,
            wx_metar_wdir: !w ? -999 : (w.calm ? -2 : (w.variable ? -1 : (w.dirDeg === null ? -999 : w.dirDeg))),
            wx_metar_wspd_kt: w && w.speedKt !== null ? w.speedKt : -999,
            wx_metar_wgst_kt: w && w.gustKt ? w.gustKt : 0,
            wx_metar_vis_m: ref.visM !== null ? ref.visM : -999,
            wx_metar_ceil_ft: ref.ceilFt !== null ? ref.ceilFt : -1,
            wx_metar_temp_c: m.tempC !== null ? m.tempC : -999,
            wx_metar_dewp_c: m.dewC !== null ? m.dewC : -999,
            wx_metar_qnh_hpa: m.qnhHpa !== null ? m.qnhHpa : -999,
            wx_metar_cat: ref.cat,
            wx_metar_wx: WxDecode.weatherBits(m),
            wx_taf_valid_to: 0,
            wx_taf_worst_vis_m: -999, wx_taf_worst_ceil_ft: -1, wx_taf_worst_wspd_kt: -999,
            wx_taf_worst_wgst_kt: 0, wx_taf_worst_wx: 0, wx_taf_worst_cat: 0
        };
        const t = tafOf(ref.id);
        if (t && t.decoded.validTo) {
            const now = new Date();
            const worst = WxDecode.tafWorst(t.decoded, now, new Date(now.getTime() + WX_TAF_WINDOW_H * 3600000));
            v.wx_taf_valid_to = t.decoded.validTo.day * 100 + t.decoded.validTo.hour;
            v.wx_taf_worst_vis_m = worst.visM !== null ? worst.visM : -999;
            v.wx_taf_worst_ceil_ft = worst.ceilFt !== null ? worst.ceilFt : -1;
            v.wx_taf_worst_wspd_kt = worst.windKt !== null ? worst.windKt : -999;
            v.wx_taf_worst_wgst_kt = worst.gustKt || 0;
            v.wx_taf_worst_wx = worst.bits;
            v.wx_taf_worst_cat = worst.cat;
        }
        return v;
    }

    function publish() {
        const v = bridgeValues();
        if (!v) return;
        const key = JSON.stringify(v);
        if (key == lastPosted) return; // WX-020: an unchanged report is not posted again
        lastPosted = key;
        const ref = $scope.reference.station;
        v.wx_station_dist_km = ref.distKm !== null ? Math.round(ref.distKm * 10) / 10 : -999;
        $http.post(WX_BRIDGE_URL, v).then(function () { }, function () { lastPosted = ""; });
    }

    // ---- search --------------------------------------------------------

    $scope.searchChanged = function () {
        const q = ($scope.search.text || "").trim().toUpperCase();
        if (q.length < 2) {
            $scope.search.results = [];
            return;
        }
        const hits = airfields.filter(function (a) {
            const id = (a.icao_code || a.gps_code || a.ident || "").toUpperCase();
            return /^[A-Z]{4}$/.test(id) && (id.indexOf(q) == 0 || (a.name || "").toUpperCase().indexOf(q) >= 0);
        }).slice(0, 8).map(function (a) {
            return { id: (a.icao_code || a.gps_code || a.ident).toUpperCase(), name: a.name };
        });
        if (/^[A-Z0-9]{4}$/.test(q) && !hits.some(function (h) { return h.id == q; })) {
            hits.unshift({ id: q, name: "Station " + q });
        }
        $scope.search.results = hits;
    };

    $scope.openSearch = function (hit) {
        $scope.search.results = [];
        $scope.search.text = hit.id;
        if (!weather()) return;
        pendingOpen = hit.id;
        weather().request("metar", { ids: hit.id }).then(function (response) {
            readStatus(response);
            if (!(Array.isArray(response.data) ? response.data : []).length) {
                pendingOpen = "";
                $scope.status.error = hit.id + ": no METAR";
                return;
            }
            $scope.status.error = "";
            loadTafs([hit.id]);
            openPending(); // or when its report arrives on /weather
        }, function (response) {
            pendingOpen = "";
            failed(response);
        });
    };

    // ---- detail --------------------------------------------------------

    function airfieldOf(id) {
        return airfields.find(function (a) {
            return (a.icao_code || a.gps_code || a.ident || "").toUpperCase() == id;
        });
    }

    // Head and crosswind for both ends of the runway in db.airfields.json (heading, true).
    function runways(s) {
        const a = airfieldOf(s.id);
        const w = s.metar.wind;
        if (!a || typeof a.heading !== "number" || !w || w.speedKt === null) return [];
        return [a.heading, (a.heading + 180) % 360].map(function (h) {
            const num = Math.round(h / 10) || 36;
            const row = { name: ("0" + num).slice(-2), headingDeg: h };
            if (w.calm || w.speedKt === 0) {
                row.text = "calm";
                return row;
            }
            if (w.dirDeg === null) {
                row.text = "variable " + w.speedKt + " kt";
                return row;
            }
            const a2 = (w.dirDeg - h) * Math.PI / 180;
            const head = Math.round(w.speedKt * Math.cos(a2));
            const cross = Math.round(w.speedKt * Math.sin(a2));
            row.head = head;
            row.cross = cross;
            row.text = (head >= 0 ? "head " + head : "tail " + (-head)) + " kt, cross " + Math.abs(cross) + " kt " +
                (cross > 0 ? "from right" : (cross < 0 ? "from left" : ""));
            if (w.gustKt) row.text += ", gust cross " + Math.abs(Math.round(w.gustKt * Math.sin(a2))) + " kt";
            return row;
        });
    }

    function tafRows(t) {
        if (!t) return [];
        const ref = new Date();
        return WxDecode.tafTimeline(t.decoded, ref).map(function (l) {
            const e = l.elements;
            const vis = e.visibility ? e.visibility.m : null;
            const ceil = e.cavok ? null : WxDecode.ceilingFt(e);
            const cat = WxDecode.category(vis, ceil);
            const end = l.possible ? l.to : (l.until || l.to);
            const label = l.kind == "PROB" || l.kind == "PROB TEMPO" ? "PROB" + l.probability + (l.kind == "PROB TEMPO" ? " TEMPO" : "") : l.kind;
            return {
                label: label, time: (l.kind == "FM" ? "from " + hh(l.from) + hhmm(l.from).slice(2) : hh(l.from) + "-" + hh(end) + "Z"),
                cat: cat, catName: WxDecode.categoryName(cat), possible: l.possible,
                text: [windText(e.wind), visText(e.visibility), weatherText(e), cloudsText(e)]
                    .filter(function (x) { return x && x != "--"; }).join(" · ")
            };
        });
    }

    // The one line on top: now, and the worst of the next hours (WX-015).
    function summary(s, t) {
        let line = "Now " + (s.catName || "?") + (s.ceilFt !== null ? " (ceiling " + s.ceilFt + " ft)" : "");
        const wx = weatherText(s.metar);
        if (wx) line += ", " + wx;
        if (t) {
            const now = new Date();
            const worst = WxDecode.tafWorst(t.decoded, now, new Date(now.getTime() + WX_TAF_WINDOW_H * 3600000));
            if (worst.worst && worst.cat > 0) {
                const l = worst.worst;
                const end = l.possible ? l.to : (l.until || l.to);
                line += ". Next " + WX_TAF_WINDOW_H + " h: " + WxDecode.categoryName(worst.cat);
                if (l.kind != "BASE") line += " " + l.kind.replace("PROB", "PROB" + (l.probability || "")) + " " + hh(l.from) + "-" + hh(end) + "Z";
                if (l.tokens && l.tokens.length) line += " " + l.tokens.filter(function (x) { return !/^\d{4}\/\d{4}$|^BECMG$|^TEMPO$|^PROB\d\d$|^FM\d{6}$/.test(x); }).join(" ");
            }
        } else {
            line += ". No TAF";
        }
        return line;
    }

    function openDetail(s) {
        const t = tafOf(s.id);
        const m = s.metar;
        const rows = [
            { k: "Observed", v: (m.day !== null ? ("0" + m.day).slice(-2) + ("0" + m.hour).slice(-2) + ("0" + m.minute).slice(-2) + "Z" : "--") +
                (s.ageMin !== null ? " (" + s.ageMin + " min ago)" : "") + (m.auto ? " AUTO" : "") + (m.type == "SPECI" ? " SPECI" : ""),
                cls: s.ageClass },
            { k: "Wind", v: windText(m.wind) },
            { k: "Visibility", v: visText(m.visibility) + (m.visibility && m.visibility.minM ? ", min " + m.visibility.minM + " m " + m.visibility.minDir : "") },
            { k: "Weather", v: weatherText(m) || "none reported" },
            { k: "Clouds", v: cloudsText(m) },
            { k: "Ceiling", v: s.ceilText },
            { k: "Temp / dew", v: temp(m.tempC) + " / " + temp(m.dewC) },
            { k: "QNH", v: m.qnhHpa ? m.qnhHpa + " hPa" : "--" }
        ];
        if (m.rvr.length) rows.push({ k: "RVR", v: m.rvr.map(function (r) { return r.runway + " " + r.text; }).join(", ") });
        if (m.recent.length) rows.push({ k: "Recent", v: m.recent.join(", ") });
        if (m.windShear.length) rows.push({ k: "Wind shear", v: m.windShear.join(", "), cls: "wxAgeRed" });
        m.trend.forEach(function (tr) {
            rows.push({ k: "Trend", v: tr.kind == "NOSIG" ? "no significant change" : tr.kind + " " + tr.tokens.join(" ") });
        });
        if (m.remarks) rows.push({ k: "Remarks", v: m.remarks });
        if (m.notDecoded.length) rows.push({ k: "Not decoded", v: m.notDecoded.join(" "), cls: "wxAgeAmber" }); // WX-012
        $scope.detail = {
            station: s, rows: rows, runways: runways(s), taf: tafRows(t), tafRaw: t ? t.provider.rawTAF : "",
            tafNotDecoded: t ? t.decoded.notDecoded.join(" ") : "", summary: summary(s, t),
            distText: s.distKm !== null ? Math.round(s.distKm) + " km, " + s.bearing + "°" : ""
        };
    }

    $scope.open = function (s) { openDetail(s); $scope.showRaw = false; };
    $scope.back = function () { $scope.detail = null; };
    $scope.toggleRaw = function () { $scope.showRaw = !$scope.showRaw; };
    $scope.setRadius = function (r) {
        $scope.radius = r;
        refresh();
    };

    // ---- the OAT ground check (§7): a status on this page only ----------

    function median(values) {
        const v = values.slice().sort(function (a, b) { return a - b; });
        const n = v.length;
        return n % 2 ? v[(n - 1) / 2] : (v[n / 2 - 1] + v[n / 2]) / 2;
    }

    function oatCheck(now) {
        const o = { visible: false };
        const gs = situation.GPSGroundSpeed;
        const fix = situation.GPSFixQuality > 0;
        if (fix && typeof gs === "number" && gs >= WX_OAT.groundSpeedKt) return o; // in flight: no card
        o.visible = true;
        const oat = ems.outsidetemperature;
        const oatOk = typeof oat === "number" && now - emsAt < WX_OAT.emsFreshMs && oat >= WX_OAT.oatMinC && oat <= WX_OAT.oatMaxC;
        if (oatOk) {
            oatSamples.push([now, oat]);
        }
        oatSamples = oatSamples.filter(function (s) { return now - s[0] <= WX_OAT.windowMs; });
        const rpm = ems.enginerpm;
        if (typeof rpm === "number" && rpm > 0 && now - emsAt < WX_OAT.emsFreshMs) {
            if (!engineSince) engineSince = now;
        } else {
            engineSince = 0;
        }
        o.probe = oatOk ? temp(oat) : "--";
        const ref = $scope.reference && $scope.reference.station;
        o.station = ref ? ref.id : "";
        // C1 to C4: without them there is nothing to compare
        if (!fix) { o.reason = "No GPS fix"; return o; }
        if (!oatOk) { o.reason = typeof oat === "number" ? "OAT not received in the last 10 s or out of range" : "No OAT from the EMS"; return o; }
        if (!ref) { o.reason = "No METAR station within " + WX_REFERENCE_MAX_KM + " km"; return o; }
        // Distance from where the aircraft is now, not from when the list was fetched
        const pos = position();
        const distKm = pos && typeof ref.lat === "number" ? distance(pos.lon, pos.lat, ref.lon, ref.lat) : null;
        if (distKm === null || distKm > WX_OAT.stationKm) { o.reason = ref.id + " is " + Math.round(distKm) + " km away (max " + WX_OAT.stationKm + ")"; return o; }
        const altM = (situation.GPSAltitudeMSL || 0) / WX_FT_PER_M; // GPSAltitudeMSL is feet
        if (typeof ref.elevM !== "number" || Math.abs(altM - ref.elevM) > WX_OAT.stationElevM) { o.reason = ref.id + " elevation differs by more than " + WX_OAT.stationElevM + " m"; return o; }
        if (ref.ageMin === null || ref.ageMin > WX_OAT.metarAgeMin) { o.reason = ref.id + " METAR older than " + WX_OAT.metarAgeMin + " min"; return o; }
        if (ref.metar.tempC === null) { o.reason = ref.id + " METAR has no temperature"; return o; }
        const expected = ref.metar.tempC - WX_OAT.lapseCPerKm * (altM - ref.elevM) / 1000;
        const delta = median(oatSamples.map(function (s) { return s[1]; })) - expected;
        o.expected = temp(expected);
        // A difference in the pilot's unit, without the °F offset
        const ratio = window.aircraftData?.units?.temperatureConversionFromC?.multiply ?? 1;
        o.delta = (delta >= 0 ? "+" : "−") + Math.abs(delta * ratio).toFixed(1) + " " + pilotTemperatureUnit();
        o.deltaC = delta;
        // C5: airflow over the probe
        const airflow = (engineSince && now - engineSince >= WX_OAT.engineRunMs) || gs > WX_OAT.taxiKt;
        if (!airflow) {
            o.state = "soak";
            o.text = "Engine off: probe heat-soaked";
            return o;
        }
        const a = Math.abs(delta);
        o.state = a <= WX_OAT.passC ? "pass" : (a <= WX_OAT.checkC ? "check" : "fail");
        o.text = o.state == "pass" ? "OAT agrees with " + ref.id
            : (o.state == "check" ? "Check: OAT differs from " + ref.id : "OAT probe disagrees with " + ref.id);
        return o;
    }

    // ---- wiring --------------------------------------------------------

    $http.get(WX_AIRFIELDS_URL).then(function (response) {
        airfields = Array.isArray(response.data) ? response.data : [];
        rebuild(); // reports without a position (UAT) take it from here
    }, function () { });

    $http.get(WX_EMS_URL).then(function (response) {
        if (response.data && typeof response.data === "object") {
            ems = response.data;
            emsAt = Date.now();
        }
    }, function () { });

    function onSituation(event) {
        if (!$scope || $state.current.controller != controllerName) {
            removeEventListener("SituationUpdated", onSituation);
            return;
        }
        const first = !position();
        situation = event.detail || {};
        if (first && position()) $scope.$evalAsync(refresh);
    }

    function onEms(event) {
        if (!$scope || $state.current.controller != controllerName) {
            removeEventListener("EMSUpdated", onEms);
            return;
        }
        // The EMS stream sends partial maps: keep the last value of each key
        Object.assign(ems, event.detail || {});
        emsAt = Date.now();
    }

    const ticker = $interval(function () {
        const now = Date.now();
        $scope.oat = oatCheck(now);
        $scope.stations.forEach(function (s) {
            s.ageMin = ageMin(s.obsTime);
            s.ageClass = ageClass(s.ageMin);
        });
    }, 1000);
    const refresher = $interval(refresh, WX_REFRESH_MS);

    function stop() {
        removeEventListener("SituationUpdated", onSituation);
        removeEventListener("EMSUpdated", onEms);
        removeEventListener("WeatherUpdated", onWeather);
        if (rebuildTimer) clearTimeout(rebuildTimer);
        rebuildTimer = null;
        $interval.cancel(ticker);
        $interval.cancel(refresher);
    }

    $state.get(name).onEnter = function () {
        console.log("onEnter" + name);
    };
    $state.get(name).onExit = function () {
        console.log("onExit" + name);
        stop();
    };
    $scope.$on("$destroy", stop);

    addEventListener("SituationUpdated", onSituation);
    addEventListener("EMSUpdated", onEms);
    addEventListener("WeatherUpdated", onWeather);
    if (window.situation) situation = window.situation; // not always there: the first frame starts it
    rebuild();  // what is already kept shows at once, the request refreshes it
    refresh();
}
