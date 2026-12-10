// Cross-check of the weather addon's decoder (WxDecode in web/RB-01/addons/js/weather.js)
// against the provider's own decoded fields of the same reports (test/display/fixtures/wx/*.json, recorded
// from aviationweather.gov). Plain JS so test_weather_addon.py runs it in the page and node can
// run it alone: node test/display/wxcrosscheck.js
// Returns a list of failures, empty when every report agrees.

function wxCrossCheck(WxDecode, metars, tafs) {
    const fails = [];
    const SM = 1609.344;
    function fail(id, what, got, want) {
        fails.push(id + ": " + what + " got " + JSON.stringify(got) + " want " + JSON.stringify(want));
    }
    function visAgrees(ours, theirs) {
        if (theirs === null || theirs === undefined || theirs === "") return true;
        if (ours === null) return false;
        if (typeof theirs === "string" && /\+$/.test(theirs)) return ours >= parseFloat(theirs) * SM - 5;
        const sm = parseFloat(theirs);
        // The provider converts metres to SM and rounds: allow its rounding
        return Math.abs(ours / SM - sm) <= Math.max(0.13, sm * 0.07);
    }
    // The provider splits "-RADZ" into "-RA -DZ"
    function splitWeather(list) {
        const out = [];
        list.forEach(function (w) {
            if (w.phenomena.length <= 2 || w.descriptor) { out.push(w.code); return; }
            for (let k = 0; k < w.phenomena.length; k += 2) out.push(w.intensity + w.phenomena.substr(k, 2));
        });
        return out.join(" ");
    }
    function cloudsAgree(id, ours, theirs, label) {
        // The provider drops a layer whose base was not observed (BKN///); we keep it
        ours = ours.filter(function (c) { return c.baseFt !== null; });
        const want = (theirs || []).filter(function (c) { return /^(FEW|SCT|BKN|OVC)$/.test(c.cover); });
        if (ours.length != want.length) {
            fail(id, label + " cloud layers", ours.map(function (c) { return c.cover + c.baseFt; }),
                want.map(function (c) { return c.cover + c.base; }));
            return;
        }
        ours.forEach(function (c, k) {
            if (c.cover != want[k].cover || (want[k].base !== null && want[k].base !== undefined && c.baseFt !== want[k].base)) {
                fail(id, label + " cloud " + k, c.cover + c.baseFt, want[k].cover + want[k].base);
            }
        });
    }
    function windAgrees(id, w, o, label) {
        if (o.wdir === null || o.wdir === undefined) return;
        if (!w) { fail(id, label + " wind", null, o.wdir + "/" + o.wspd); return; }
        if (o.wdir === "VRB") {
            if (!w.variable) fail(id, label + " wind VRB", w.dirDeg, "VRB");
        } else if (w.dirDeg !== o.wdir) {
            fail(id, label + " wind dir", w.dirDeg, o.wdir);
        }
        if (o.wspd !== null && o.wspd !== undefined && w.speedKt !== o.wspd) fail(id, label + " wind speed", w.speedKt, o.wspd);
        if (o.wgst && w.gustKt !== o.wgst) fail(id, label + " gust", w.gustKt, o.wgst);
    }

    metars.forEach(function (o) {
        const id = o.icaoId;
        const m = WxDecode.metar(o.rawOb);
        if (m.station !== id) fail(id, "station", m.station, id);
        if (m.notDecoded.length) fail(id, "not decoded", m.notDecoded, []);
        if (o.temp !== null && o.temp !== undefined && m.tempC !== Math.round(o.temp)) fail(id, "temp", m.tempC, o.temp);
        if (o.dewp !== null && o.dewp !== undefined && m.dewC !== Math.round(o.dewp)) fail(id, "dew point", m.dewC, o.dewp);
        if (o.altim && Math.abs(m.qnhHpa - o.altim) > 1) fail(id, "QNH", m.qnhHpa, o.altim);
        windAgrees(id, m.wind, o, "METAR");
        if (!visAgrees(m.visibility ? m.visibility.m : null, o.visib)) fail(id, "visibility m", m.visibility && m.visibility.m, o.visib);
        cloudsAgree(id, m.clouds, o.clouds, "METAR");
    });

    tafs.forEach(function (o) {
        const id = o.icaoId;
        const t = WxDecode.taf(o.rawTAF);
        if (t.station !== id) fail(id, "TAF station", t.station, id);
        if (t.notDecoded.length) fail(id, "TAF not decoded", t.notDecoded, []);
        if (t.periods.length != o.fcsts.length) {
            fail(id, "TAF periods", t.periods.map(function (p) { return p.kind; }), o.fcsts.map(function (f) { return f.fcstChange; }));
            return;
        }
        const ref = new Date(o.validTimeFrom * 1000);
        const vf = WxDecode.dayTime(t.validFrom, ref);
        if (!vf || vf.getTime() / 1000 !== o.validTimeFrom) fail(id, "TAF valid from", vf, new Date(o.validTimeFrom * 1000));
        const timeline = WxDecode.tafTimeline(t, ref);
        t.periods.forEach(function (raw, k) {
            const f = o.fcsts[k];
            // The provider restates in a BECMG what it leaves unchanged, as our timeline does;
            // a TEMPO or PROB it gives as written, so compare those with the group itself
            const p = timeline[k].possible ? raw
                : Object.assign({}, timeline[k].elements, { kind: raw.kind, probability: raw.probability, from: raw.from });
            const label = "TAF " + k + " " + p.kind;
            const want = f.fcstChange === null ? (k == 0 ? "BASE" : "PROB") : f.fcstChange;
            const kind = p.kind == "PROB TEMPO" ? "TEMPO" : p.kind;
            if (kind != want) fail(id, label + " kind", p.kind, f.fcstChange);
            if ((f.probability || null) !== p.probability) fail(id, label + " probability", p.probability, f.probability);
            const from = WxDecode.dayTime(p.from, ref);
            if (!from || from.getTime() / 1000 !== f.timeFrom) fail(id, label + " from", from, new Date(f.timeFrom * 1000));
            windAgrees(id, p.wind, f, label);
            if (f.visib !== "" && f.visib !== null && !visAgrees(p.visibility ? p.visibility.m : null, f.visib)) {
                fail(id, label + " visibility", p.visibility && p.visibility.m, f.visib);
            }
            cloudsAgree(id, p.clouds, f.clouds, label);
            const wx = splitWeather(p.weather);
            if ((f.wxString || "") !== wx && !(wx === "" && f.wxString === "NSW")) fail(id, label + " weather", wx, f.wxString);
        });
    });
    return fails;
}

// The hand-written cases of fixtures/wx/hand.json: each expect key is a dotted path into
// the decoded object ("rvr.0.runway"), plus the derived "ceiling", "category", "weatherBits".
function wxHandCheck(WxDecode, cases) {
    const fails = [];
    function get(obj, path) {
        return path.split(".").reduce(function (o, k) {
            return o === null || o === undefined ? undefined : o[k];
        }, obj);
    }
    function iso(d) { return d ? d.toISOString().replace(".000Z", "Z") : d; }
    function same(a, b) { return JSON.stringify(a) === JSON.stringify(b); }
    function expectAll(label, obj, expect) {
        Object.keys(expect || {}).forEach(function (k) {
            const got = get(obj, k);
            if (!same(got === undefined ? null : got, expect[k])) {
                fails.push(label + ": " + k + " got " + JSON.stringify(got) + " want " + JSON.stringify(expect[k]));
            }
        });
    }
    cases.forEach(function (c, n) {
        const label = "case " + n + " (" + (c.why || c.metar || c.taf || "") + ")";
        if (c.metar !== undefined) {
            const m = WxDecode.metar(c.metar);
            m.ceiling = m.cavok ? null : WxDecode.ceilingFt(m);
            m.category = WxDecode.category(m.visibility ? m.visibility.m : null, m.ceiling);
            m.weatherBits = WxDecode.weatherBits(m);
            expectAll(label, m, c.expect);
        } else if (c.taf !== undefined) {
            const t = WxDecode.taf(c.taf);
            const ref = new Date(c.ref);
            expectAll(label, t, c.expect);
            if (c.timeline) {
                const tl = WxDecode.tafTimeline(t, ref);
                Object.keys(c.timeline).forEach(function (k) {
                    const parts = k.split(".");
                    const got = iso(tl[+parts[0]] && tl[+parts[0]][parts[1]]);
                    const want = iso(new Date(c.timeline[k]));
                    if (got !== want) fails.push(label + ": timeline " + k + " got " + got + " want " + want);
                });
            }
            if (c.worst) {
                const w = WxDecode.tafWorst(t, new Date(c.worst.from), new Date(c.worst.to));
                expectAll(label + " worst", w, c.worst.expect);
            }
        } else if (c.dayTime) {
            const got = iso(WxDecode.dayTime(c.dayTime, new Date(c.ref)));
            if (got !== iso(new Date(c.want))) fails.push(label + ": dayTime got " + got + " want " + c.want);
        } else if (c.stationCode !== undefined) {
            const got = WxDecode.stationCode(c.stationCode);
            if (got !== c.want || Math.fround(got) !== got) fails.push(label + ": stationCode " + c.stationCode + " got " + got);
        } else if (c.category) {
            const got = WxDecode.category(c.category[0], c.category[1]);
            if (got !== c.want) fails.push(label + ": category " + JSON.stringify(c.category) + " got " + got + " want " + c.want);
        }
    });
    return fails;
}

if (typeof module !== "undefined" && require.main === module) {
    const fs = require("fs");
    const path = require("path");
    const root = path.join(__dirname, "..", "..");
    const src = fs.readFileSync(path.join(root, "web/RB-01/addons/js/weather.js"), "utf8");
    const WxDecode = new Function(src.split("// The page")[0] + "\nreturn WxDecode;")();
    const dir = path.join(__dirname, "fixtures", "wx");
    const read = function (f) { return JSON.parse(fs.readFileSync(path.join(dir, f), "utf8")); };
    const metars = read("metar-italy.json").concat(read("metar-world.json"));
    const tafs = read("taf-world.json");
    const hand = read("hand.json");
    const fails = wxCrossCheck(WxDecode, metars, tafs).concat(wxHandCheck(WxDecode, hand));
    fails.forEach(function (f) { console.log(f); });
    console.log(metars.length + " METARs, " + tafs.length + " TAFs, " + hand.length + " hand cases: " + fails.length + " failures");
    process.exit(fails.length ? 1 : 0);
}
