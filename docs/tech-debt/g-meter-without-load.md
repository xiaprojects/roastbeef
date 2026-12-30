# G-meter without a load factor

**Status:** found on 2026-12-30 with #287, by reading the code. Nothing here is corrected yet, and none of it was seen on a unit.

When no source gives the load factor (IMU lost, or not ready yet), the daemon sends 3276.7, which means "not available". Since #287
the maximum and the minimum handle it. These do not:

| Where | What it does | Should do |
|---|---|---|
| G-meter page, value and needle (`SixPackInstruments.js`, `SixPackInstrumentGmetergauge`) | Writes `3276.7` and turns the needle to a meaningless place on the scale | Show `--` and no needle, as the speed and heading gauges do |
| G-meter buzzer (`servicebuzzer.js` `beepWithGLoadFactor`, called by the page and by `servicesituation.js`) | Computes a tone for 3276.7 g | Stay silent |
| Minimum equal to exactly 0 g (`updateGLoadExtremesLocked`) | Reads 0 as "no minimum yet", so the next load factor replaces it | Use only "not available" for that |
| GPX export, `<gload>` and `<orient>` | Write 3276.7 | Leave them out, as `compass_head` |

The failure of the source itself is alerted, so the pilot is told. The page should agree with it.
