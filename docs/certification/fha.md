# Preliminary Functional Hazard Assessment (FHA) — RB-01

Roadmap Step 3 (`docs/certification/roadmap.md`). ARP4761-style, aircraft-level effects.
**Preliminary**: written by the developers from the code as it is; to be reviewed with a
DER/CVE before it is used to fix DALs. The six PFD instruments and the G-meter are filled
in; the remaining functions have skeleton rows.

Status: draft 2026-09-14.

## 1. Installation assumptions

The classifications below hold only under these assumptions. They become limitations in
the installation manual (roadmap Step 10.4).

| # | Assumption |
|---|---|
| A1 | RB-01 is **supplemental, non-required** equipment. The aircraft's required flight, navigation and engine instruments remain installed and are the primary reference. |
| A2 | Day/night **VFR** operation. The RB-01 is not an approved reference for flight in IMC. |
| A3 | Aircraft class: microlight / ultralight, experimental, or CS-23 / Part 23 Level 1–2 (small, low-speed, single-pilot). |
| A4 | The pilot receives a briefing (manual) on what each display shows — in particular that **"speed" is GPS ground speed, not indicated airspeed**. |
| A5 | No output of the RB-01 is connected to a flight-control system (autopilot servos) or to aircraft electrical loads in the certified configuration (GPIO switchboard and autopilot guidance disabled — roadmap Step 3.2). |
| A6 | Traffic and weather information is advisory ("see and avoid" remains the pilot's responsibility). |
| A7 | The **engine page is supplemental only**: RB-01 (and the engine monitor that feeds it) replaces none of the engine instruments the aircraft is required to have, and the pilot does not set or limit the engine from it alone. No CS-STAN claim is made for it. |

Two facts from the hardware assessment
([hardware/platform-assessment.md](hardware/platform-assessment.md)) shape every row below:

- **The platform's own failure rate leaves no room for a Major failure condition that depends on
  the platform working.** The closest published figure for this class of board is the
  Compute Module 5's ground-mobile MTBF of 16 000 h ≈ **6 × 10⁻⁵ failures per hour**, for the
  computer alone: no display, sensors, power supply or software. The limit for a Major
  condition depends on the class of aeroplane (AC 23.1309-1E, figure 2; an order of magnitude,
  its note 1):

  | Class, typical aeroplane | Major, per flight hour | 6 × 10⁻⁵ is |
  |---|---|---|
  | I: single reciprocating engine, 6,000 lb or less | below 10⁻⁴ | inside, with less than a factor of two left for all the rest |
  | II: more engines or a turbine, 6,000 lb or less; III and IV | below 10⁻⁵ | about six times over |

  The safety case therefore only closes if every credible platform failure produces **loss,
  annunciated** (Minor), never silent misleading information. Microlights and homebuilts are in
  none of these classes; class I is used for them here.
- **Annunciation is a regulatory requirement on the chosen route, not a nicety.** NORSEE
  policy §1.5: *"The system status (that is, operation or failure) should be conveyed to the
  pilot/flightcrew."* That is the hook for FHA-ATT-3 / FHA-ALT-3 below, and the reason the
  missing stale-data flag is the highest-value fix in this document.

Method: ARP4761 in style. The standards EASA accepts for small aeroplanes (CS-23 Issue 5 of the
AMC/GM, AMC1 23.2510) are ASTM **F3230-25** for the safety assessment, or **F3309-24a**, its simplified
form, with **F3233-23b** for the instruments. None of the three has been read yet (they are sold by
ASTM): which of the two fits, and what it changes in this table, is open (§5 item 4).

Severity scale (AC 23.1309-1E / AMC 23.1309): **No safety effect · Minor · Major ·
Hazardous · Catastrophic**. Proposed DAL per AC 23.1309-1E Class I–II mapping:
Major → D, Hazardous → C, Catastrophic → C (Class I) / B (Class III).

Failure-condition types used: **Loss** (blank, frozen with an indication, red X);
**HMI** = hazardously misleading information (wrong value, no indication); **Frozen**
(stale value with no indication — a subtype of HMI); **Delayed** (latency above what the
pilot can perceive as current).

## 2. Functional hazard table — PFD instruments

Sources (from `web/RB-01/plates/js/SixPackInstruments.js` and `main/sensors.go`):

| Instrument | Displayed quantity | Sensor / source |
|---|---|---|
| Attitude | `AHRSPitch`, `AHRSRoll` | IMU (ICM-20948 / MPU-9250 family) via AHRS fusion |
| Speed | `IndicatedAirSpeed` labelled `IAS` when a pitot sensor reports one (> 0), else `GPSGroundSpeed` labelled `GS`, on an airspeed-style gauge with per-aircraft colour arcs | MS4525DO pitot-static sensor (zeroed by `POST /calibrateAirspeed`), GPS |
| Altimeter | `BaroPressureAltitude + 27·(QNH − 1013.25)`; `AutoQNH` derives QNH from GPS altitude; `GPSAltitudeMSL` also shown | Baro (BMP388/280) + pilot QNH or GPS |
| Variometer | `BaroVerticalSpeed` | Baro, differentiated |
| Turn / slip | `AHRSTurnRate`, `AHRSSlipSkid` | IMU gyro + accelerometer |
| Heading | `GPSTrueCourse` while `GPSFixQuality > 0`, else `AHRSGyroHeading`; `AHRSMagHeading` optional | GPS, gyro, magnetometer |
| G-meter | `AHRSGLoad` (+ min/max) | IMU accelerometer |

| ID | Function | Failure condition | Phase | Effect on aircraft / crew | Severity | Rationale and mitigations | DAL | Derived requirement candidates |
|---|---|---|---|---|---|---|---|---|
| FHA-ATT-1 | Attitude | Loss (blank / red X) | all | Pilot reverts to required instruments or outside horizon (A1, A2). Slight increase in workload. | Minor | Annunciated loss; VFR. | E→D | Loss shall be annunciated within 1 s (no stale picture). |
| FHA-ATT-2 | Attitude | HMI: wrong pitch/roll, no indication | all, worst in reduced visibility | Pilot may follow a wrong horizon; in VMC contradicted by the outside view and the required instruments; in marginal VMC / night could induce an unusual attitude. | **Major** (Hazardous if A2 is violated) | Under A1/A2 the pilot has an independent reference. Mitigation: IMU self-test, plausibility check vs GPS track rate and vs gravity vector, sensor-invalid sentinel (`3276.7`) rendered as a flag, not as 3276°. | **D** (C if used in IMC) | AHRS invalid sentinel → red X. Roll/pitch plausibility monitor. Attitude update ≥ 10 Hz, latency ≤ 200 ms. |
| FHA-ATT-3 | Attitude | Frozen (stale value) | all | As ATT-2 but more insidious: the picture looks valid. | **Major** | HMI today keeps the last frame with no timeout. Mitigation: stale-data flag when no `/situation` frame for > 1 s; watchdog on the sensor loop. | D | Stale-data flag ≤ 1 s end-to-end (sensor → daemon → HMI). |
| FHA-SPD-1 | Speed | Loss | all | Pilot uses the required ASI. | Minor | — | E→D | Loss annunciated. |
| FHA-SPD-2 | Speed | HMI: ground speed read as airspeed (by design) | approach, slow flight, strong wind | With a 20 kt headwind the gauge under-reads IAS by 20 kt; with a tailwind it over-reads — a pilot flying the coloured arcs on approach could stall. | **Major** | The colour arcs invite an IAS reading, and since 2026-12-30 the V-speeds do too. Mitigation: label every speed **GS** unambiguously; briefing (A4). The arcs and letters stay on a ground speed (function owner, 2026-12-29, §5 item 2). | D | Every displayed speed shall be labelled "GS" or "IAS". |
| FHA-SPD-3 | Speed | HMI: wrong GPS speed, no indication | all | As SPD-2, less likely (GPS speed is robust). | Major | GPS fix quality gating; stale flag. | D | Speed blanked when `GPSFixQuality == 0` or fix age > 2 s. |
| FHA-SPD-4 | Speed | HMI: wrong or frozen IAS from the pitot sensor (unzeroed or drifted offset, blocked/iced pitot or static line, sensor hung on stale data, reboot in flight) | approach, slow flight | As SPD-2 but labelled `IAS`, which the pilot trusts more: a 34 Pa unzeroed offset reads 15 kt on the ground and ~0.5 kt at 100 kt; a blocked pitot freezes or decays the reading; a hung sensor freezes it. | **Major** | The daemon zeroes the airspeed (→ `GS` fallback, annunciated) 1 s after the sensor stops answering (I²C errors, a fault status, or 1 s of stale data), and takes the magnitude so a reversed tube cannot read 0 in flight. The zero offset is persisted, set only at a GPS standstill, and a 10 Pa deadband absorbs its drift. No plausibility check against ground speed yet. | D | IAS blanked (0) within 2 s of sensor loss; zero offset only settable stationary; flag IAS vs GS disagreement > 30 kt outside a plausible wind (derived-requirement candidate). |
| FHA-ALT-1 | Altimeter | Loss | all | Pilot uses the required altimeter. | Minor | — | E→D | Loss annunciated. |
| FHA-ALT-2 | Altimeter | HMI: wrong altitude, no indication (baro fault, wrong QNH, AutoQNH from a poor GPS fix) | cruise, approach, in controlled airspace | Pilot may fly a wrong level; airspace infringement, terrain margin reduced at night. Required altimeter remains (A1). | **Major** | AutoQNH silently replaces the pilot's setting with a GPS-derived one; the source in use must be visible. Baro range/rate plausibility; compare with GPS altitude and flag > 300 ft disagreement. **Cross-check as built (2026-11-25):** with AUTO off, the altimeter plate prints the GPS altitude under the barometric needles, so the pilot can compare them; no automatic flag exists, and with AUTO on the two agree by construction (item 5). The altimeter is crossed out BARO FAIL or NO BARO when the barometer stops or is absent (RB-HLR-ALT-070, -130). | D | Show QNH source (SET / AUTO); flag baro-vs-GPS disagreement; reject pressure ≤ 0 or out of 300–1100 hPa (see `CalcAltitude` test note). |
| FHA-ALT-3 | Altimeter | Frozen | all | As ALT-2. | Major | Stale flag. | D | Stale-data flag ≤ 1 s. |
| FHA-VSI-1 | Variometer | Loss / HMI | climb, descent, approach | Pilot uses the required VSI; trend misread is a workload issue. | Minor | Cross-checked by altimeter trend. | E→D | — |
| FHA-TRN-1 | Turn / slip | Loss / HMI | turns, all | Uncoordinated flight not shown; a wrong turn indicator in reduced visibility contributes to disorientation. | Minor (Major under A2 violation) | Required turn coordinator/ball remains. | E→D | Invalid sentinel → flag. |
| FHA-HDG-1 | Heading | Loss | all | Pilot uses the required compass. | Minor | — | E→D | Loss annunciated. |
| FHA-HDG-2 | Heading | HMI: source substitution without indication (GPS track ↔ gyro heading ↔ mag heading) | all; worst in crosswind or stationary | Track and heading differ by the drift angle; on the ground GPS track is meaningless. A silent switch to gyro heading (unslaved, drifts) after GPS loss gives a slowly wrong heading. | **Major** | The HMI shows `sourceName` (GPS/GYRO) — keep it prominent; gyro-only heading must be time-limited and flagged. | D | Heading source always displayed; gyro-only heading flagged after 60 s; on the ground (GS < 5 kt) show "---" for GPS track. |
| FHA-G-1 | G-meter | Loss / HMI | manoeuvring | Structural limit exceedance not shown or falsely shown. | Minor | Advisory; pilot feels G. | E | — |

## 3. Functional hazard table — other functions (skeleton)

| ID | Function | Failure condition | Severity (expected) | DAL | Notes |
|---|---|---|---|---|---|
| FHA-ALR-1 | Alerts (stale data, sensor loss, limits, traffic) | Alert missing / false / late | Major / Minor | D | The alert function is what turns several HMI rows above from Major into Minor; it inherits their DAL. Audio path (`alert.wav`, voice) included. |
| FHA-TRF-1 | Traffic display | Missing target | Minor (A6) | D | See-and-avoid remains; TSO-C195b class of function if ever ETSO'd. |
| FHA-TRF-2 | Traffic display | Ghost / wrong position / wrong altitude target | Major (**proposed, for the owner's review**; was Minor–Major, §3.1) | D | Evasive manoeuvre against a ghost; Mode-S distance estimation is a known approximation. Ships (AIS) are targets too: between two reports they are moved on with their turn rate (RB-HLR-TRF-420), and one that turns without a turn indicator goes straight on until the next report. |
| FHA-TRF-3 | Projected paths of the traffic on the moving map and the radar (RBP-017), on by default, built, not flown | A line shows a target going where it is not, or lines that do not cross are read as a separation, no indication | Major (confirmed by the owner, 2026-12-30) | D | The pilot can turn towards the target. Known causes: a target that turns or changes speed, a wrong track. It says nothing about altitude. The line goes when the last position or the last speed is 6 s old; no alert, guidance or voice uses it; the manual says that it shows no conflict. |
| FHA-EMS-1 | Engine display (supplemental) | HMI on a parameter the pilot acts on (CHT, oil pressure, fuel) | Major; for fuel, oil and hydraulic pressure also when the required engine instruments remain (**proposed, for the owner's review**, §3.1). Other parameters: Minor if they remain, A1 | D | Data arrives from an external probe over `/bridge`; the source's own assurance matters. |
| FHA-SVS-1 | Synthetic vision | Misleading terrain | Major | D | Depends on terrain data quality (DO-200B/DO-276, roadmap Step 9.2). Second baseline. |
| FHA-SVS-2 | Synthetic vision | No terrain in the 3D view, or the view stops | Minor (**proposed, for the owner's review**) | D | The pilot has the horizon and the other instruments (A1). The page says why (RB-HLR-SVS-010) and keeps speed and altitude. Terrain that is missing **without** a text would be FHA-SVS-1. |
| FHA-TER-1 | Terrain alerts (`main/terrain.go`), on by default | No alert, or a late one, when the predicted path meets terrain | Minor (**proposed, for the owner's review**; Class C of ETSO-C151d, §3.1) | D | VFR: the pilot looks out (A2), and the alert is not a reason to fly closer. Known causes: the grid can read a summit up to 755 ft low; it has no masts, cables or wind turbines; no alert below 45 kt (default), nor within 2 NM and 500 ft of a field; it needs a GPS fix. The state is in `/status` and an alert says once per flight that the function is unavailable, but no instrument shows it. No sound comes from the unit's speaker while `Audio_Enabled` is off, the default; the display plays its own copy. |
| FHA-TER-2 | Terrain alerts | An alert with no terrain in the way | Minor (**proposed, for the owner's review**; Class C) | D | An unexpected pull-up, and alerts the pilot learns to ignore. On the replayed flights about one warning an hour, aerobatics left out. Two evaluations in a row, one alert per episode; the minimum speed can be raised, and the function can be turned off only in the settings, not from the alert. |
| FHA-RAL-1 | Height callouts from a radar altimeter (addon) | A callout at a wrong height, none, or late | Minor by day, Major at night (**proposed, for the owner's review**) | D | ETSO-C87a gives no class: "depends on the intended use". By day the pilot judges the flare by eye. At night or over smooth water the voice can be the only cue. The sensor is not chosen yet: the validation source is the GPS, which in the tests was −38 to +35 ft at touchdown and must not be used for landing. A failed source is spoken; an alarm is never covered by a callout (RB-HLR-ALR-370). |
| FHA-RAL-2 | Traffic pattern page of the same addon | Wrong field or runway chosen, wrong distance or height | Minor (**proposed, for the owner's review**) | D | Advisory in VFR. Its button sends a three-point circuit to the autopilot function: the guidance that follows is FHA-AP-2. |
| FHA-NAV-1 | HSI / VOR / map | Wrong course guidance | Minor–Major | D | Advisory VFR navigation; second baseline. |
| FHA-NAV-2 | Moving map | The own aircraft is drawn at a wrong position, no indication | Major (**proposed, for the owner's review**, §3.1) | D | Until 2026-12-30 part of FHA-NAV-1. The pilot looks out of the window in VFR (A2), but terrain, airspace and traffic are read against this symbol. |
| FHA-NAV-3 | Projected path on the moving map (RBP-017), on by default, built, not flown | The line shows a path that the aircraft will not fly, no indication | Major (confirmed by the owner, 2026-12-30) | D | It is read against terrain and airspace. Known causes: wind in a turn, a turn that starts or ends (a few seconds late), a wrong GPS track. The manual says that it is a projection and no guidance; no alert or guidance uses it; it is removed without a current fix. |
| FHA-NAV-4 | Times to waypoints and airfields | A wrong time, no indication | Minor (**proposed, for the owner's review**) | D | Used for planning, and the fuel is judged with it. The time is distance by present ground speed: it does not know the wind on the next legs. The required fuel quantity indicator and the clock remain (A1). |
| FHA-WX-1 | Weather (FIS-B) | Stale or wrong product | Minor | D/E | Advisory; product age must be shown. |
| FHA-AP-1 | Autopilot guidance out (`$GPRMB`) | Wrong steering command to a coupled autopilot | Major (Hazardous with a full-authority AP) | C/D | **Scoped out** of the first baseline (A5). |
| FHA-AP-2 | Descent guidance down to 0 ft (rectangles, HSI, `$PGRMH` to a coupled autopilot; #317), built, not flown | The guided path goes through terrain or an obstacle, or the height is wrong near the ground | Major when shown to the pilot; Hazardous when a coupled autopilot flies it (**proposed, for the owner's review**) | C/D | Every destination gets a 3° path to its elevation, from any direction. **There is no terrain check along it**: in the simulation 21 % of direct-to paths from 10 NM out crossed terrain, and obstacles are not in the data. The terrain alerts are independent of the path, but silent within 2 NM and 500 ft of a field. The guidance accepts a GPS accuracy of 30 m. Mitigation: VFR, the pilot looks out (A2). The autopilot output is **scoped out** (A5); the guidance on the displays is not. Requirements: RB-HLR-NAV-010 to -060; **none asks for a terrain check**, which is not built (`docs/tech-debt/autopilot-terrain-agl.md`). |
| FHA-GNS-1 | GNSS backup from the `RB-SERIAL` device (#316), off by default, built, not flown | The backup's position or speed is wrong: position, ground speed, track, and with them the attitude of RB-01 **and** of the device, are wrong together, so comparing the two attitudes shows nothing | Major (**proposed, for the owner's review**) | D | One position under two attitudes (RB-HLR-SIT-190, §5 item 8). The pilot gets no message when the backup takes over, by the owner's decision; the settings page shows it. Mitigations: used only without an own fix, with a 3D fix younger than 3 s (RB-HLR-SIT-170); return to the own GPS after 10 s of fix (RB-HLR-SIT-180); one receiver at a time. No check of the distance between the two receivers. |
| FHA-CMD-1 | Commands to RB devices (`$RBCMD`), built with the page `#/addons/devicecommands`, not flown | A command changes a stored correction in flight, and the attitude, heading or altitude that every display uses is wrong, also after a power cycle | Major (**proposed, for the owner's review**) | D | Since 2026-12-31 RB-01 refuses these commands while the aircraft moves (RB-HLR-CMD-170 to -200). **What remains:** a wrong correction stored on the ground and flown; a compass calibration accepted in flight; a unit that starts again in flight, until its first GPS fix or airspeed. Mitigations: the pilot confirms the exact line, the device keeps its own checks, network clients are refused; the flight log has a row for each command. |
| FHA-DSP-1 | Displays worked from a knob, an RB-12, a tablet or the voice | A page changes, or covers an instrument, when the pilot does not expect it | Minor (**proposed, for the owner's review**) | D | The instrument is one press away and the required instruments remain (A1). Mitigations: names, one default display chosen by the pilot, old and bad keys dropped (RB-HLR-DSP-040 to -170). |
| FHA-FWU-1 | Firmware install on an RB device over USB | A wrong or half-written image: the device stays dark or gives wrong data. Or an install in flight: its attitude, air and engine data stop | Major (**proposed, for the owner's review**) | D | A dark device is a loss, annunciated (FHA-ATT-1, Minor); an image that runs and is wrong is not. Mitigations: matching of image and number, confirmation, warning to do it on the ground. RB-01 does not check that it is on the ground. |
| FHA-FWU-2 | Update of RB-01 itself from RB-Cloud | An update in flight: every display of RB-01 has no data until the daemon starts again. Or a wrong or half-installed package: the unit does not start, or gives wrong data | Major (**proposed, for the owner's review**) | D | Until 2026-12-31 only under FHA-E-1, as a page without safety effect. The loss alone is Minor (FHA-SYS-1); a package that runs and is wrong is not. Mitigations: the page asks, and does not install while the aircraft moves; checksum; names checked. **Not there:** a check in the daemon that it is on the ground, and a way back to the previous version (`docs/tech-debt/ota-improvements.md`, O1 and O4). |
| FHA-CMD-2 | RB-02 worked from a phone over Bluetooth (RBP-014), planned, nothing built | A phone changes the altimeter setting, the page, the mounting correction or the compass calibration of a flight instrument in flight, by mistake or by somebody else's hand | Major (**proposed, for the owner's review**) | D | As FHA-CMD-1, but the command does not pass through RB-01, so none of its checks apply. Planned mitigations, all in RB-02 and the apps: pairing with digits shown on the instrument, the device's own checks, a question before each correction, nothing sent again. The row belongs to the hazard assessment of RB-02, still to be written, and is here until then. |
| FHA-SW-1 | GPIO switchboard | Uncommanded switching of an aircraft load | Major | C/D | **Scoped out** (A5). |
| FHA-SYS-1 | Whole unit | Loss of all functions (power, SD card, crash, reboot) | Minor | — | Required instruments remain; boot time and behaviour on power interruption are derived requirements. |
| FHA-SYS-2 | Whole unit | Interference with other aircraft systems (RF emission, Wi-Fi, power transients) | Major | — | DO-160 §16/§17/§21, roadmap Step 8. |
| FHA-SYS-3 | Whole unit | Distraction / excessive workload (unreadable display, spurious alerts) | Minor | — | Human-factors review of alerts and night mode. |
| FHA-E-1 | Checklist, timers, camera, voice, radio remote, OTA UI, addons, X-Plane, CoT, charts, export | Any | No safety effect | E | Must be shown not to interfere with the core (partitioning, roadmap Step 7). |

### 3.1 The classes the ETSOs give

Read on 2026-12-30 in the texts of CS-ETSO, §3.2.1 of each. They are the classes of an article that asks for that
ETSO; RB-01 holds none and is supplemental (A1). They are used here as a second opinion: where ours was
lower, the higher class is **proposed for the owner's review**, and nothing is decided.

| Function | ETSO | Class it gives | Our rows | Result |
|---|---|---|---|---|
| Traffic, ADS-B in | C195b | misleading, in the air or above 80 kt on the ground: **Major**; slower on the ground: Minor; loss: Minor | TRF-1 Minor, TRF-2 Minor–Major | **TRF-2: Major proposed** |
| Moving map | C165b | wrong own position in flight: **Major** | NAV-1 Minor–Major, for map and course together | **new row NAV-2, Major proposed** |
| Fuel, oil and hydraulic pressure | C47a A1 | any failure: **Major** | EMS-1 Major, or Minor with the required instruments | **EMS-1: Major proposed for these pressures** |
| Direction (magnetic, gyro stabilised) | C6e | any failure: **Major** | HDG-2 Major, HDG-1 (loss) Minor | HDG-2 agrees. HDG-1 is lower: kept, because the loss is annunciated and the required compass remains. To confirm in the review |
| Vertical speed | C8e | any failure: Minor | VSI-1 Minor | agrees |
| Turn and slip | C3e | misleading or loss: Minor | TRN-1 Minor | agrees |
| Terrain alerts | C151d | Class C: Minor; Class A and B: false, missing or misleading: Major | TER-1, TER-2 Minor | agrees, if the target is Class C, as proposed. No Class C is claimed: its functions were not compared one by one |
| Attitude sensor, display, altimeter | C201, C113b, C10c | none in the text: it refers to CS-ETSO, Subpart A, 2.4 | ATT, ALT | our assessment decides |
| Temperature, fuel flow | C43d, C44c A1 | none in the text, the same reference | EMS-1 | our assessment decides |
| Radio altimeter; fuel and oil quantity | C87a; C55a A1 | "depends on the intended use"; by the assessment of the installation | RAL-1; EMS-1 | our assessment decides |
| Attitude indicator, airspeed, VOR, localizer, glide slope | C4c, C2d, 2C40c, 2C36f, 2C34f | no class stated | ATT, SPD, NAV-1 | our assessment decides |

**"Supplemental only" (A7) and the Major class of the pressures do not contradict each other.** A7 says what the page may be used
for, and what stays in the aircraft; the class says how bad a wrong value is. With the required instruments in place a wrong value is
normally Minor, and that is our class for the other engine parameters. For fuel, oil and hydraulic pressure ETSO-C47a A1 gives Major with no
exception, so Major is proposed there: a pilot may shut down or keep an engine on that one value before looking at the second
instrument. If the review does not take the proposal, the pressures go back to Minor under A7. The DAL is D in both cases, and A7 stays.

No DAL changes: a Major row is D already. What a Major class adds is the failure limit of §1 and the need
to annunciate every wrong value.

## 4. Derived requirements fed back from the software requirements

DO-178C requires derived requirements — those with no parent above them, i.e. design
decisions the FHA could not have anticipated — to be given back to the safety assessment.
This section is that feedback loop; `scripts/trace.py` reports any derived requirement in
`requirements/` that is not named here.

| Requirement | Decision | Effect on the hazard analysis |
|---|---|---|
| RB-SYS-SYS-010 | The equipment performs no function on which continued safe flight and landing depends | Not a new failure condition — it is the assumption (A1) every row above is classified under. Verified by analysis, i.e. by this document. |
| RB-SYS-SYS-020 | Every displayed quantity is annunciated invalid or non-current within 1 s | Reduces severity: it is the mitigation that keeps FHA-ATT-3, FHA-ALT-3, FHA-HDG-2 and FHA-TRF-2 at Major rather than Hazardous, and the reason the platform's ~6 × 10⁻⁵/h failure rate is tolerable. No new failure condition; its own failure is FHA-ALR-1. |
| RB-SYS-SYS-030 | A failure outside the certified core cannot stop the core functions | Reduces severity: without it every Level E function inherits the core's DAL. Its own failure mode (interference) is FHA-E-1. |
| RB-SYS-SYS-040 | Installed software version and build are readable without disassembly | No safety effect in flight. Supports configuration control and field problem reporting (`scmp.md` §5); a wrong answer could mislead maintenance, which is a Minor, ground-only condition. |
| RB-SYS-ATT-030 | Indicated pitch and roll are within 1° in coordinated flight up to 45° of bank | Bounds FHA-ATT-2 by saying what "wrong attitude" means. The number is the equipment's measured behaviour, not a requirement from a standard, and the envelope it is claimed over excludes the aerobatic attitudes actually flown on the development aircraft — so the limitation belongs in the installation manual and the number belongs on the review agenda. |
| RB-SYS-ATT-050 | The installer establishes the mounting orientation on the aircraft, by caging | Reduces FHA-ATT-2: without it a board mounted any way but the one the software assumes gives a permanently wrong horizon. Its own failure mode — a cage taken at the wrong attitude or while the aircraft is not at rest — is a permanent attitude error of the same class, mitigated by RB-HLR-ATT-100 refusing an implausible reading and by the cage being a ground action the pilot can repeat. |
| RB-SYS-ATT-070 | Attitude output conforms to the GDL90 Stratux and ForeFlight AHRS message definitions | No new failure condition. Non-conformance manifests as an EFB drawing the wrong attitude or none, which is FHA-ATT-1/FHA-ATT-2 on the client side. |
| RB-SYS-TRF-050 | Traffic output conforms to the GDL90 ICD and the FLARM NMEA definition | No new failure condition. Non-conformance manifests as the EFB mis-drawing or dropping targets, already covered by FHA-TRF-1 (missing target) and FHA-TRF-2 (misleading target). |
| RB-SYS-ALR-040 | The alerts the equipment raised are retained and readable for the rest of the flight | No new failure condition in flight. It is the mitigation for the start-up window of RB-HLR-ALR-030 — a failure found before the alert function came up is otherwise unrecorded — and the only in-service record of what the equipment noticed, which is what `scmp.md` §5 problem reporting draws on. Its own failure modes are unbounded growth (RB-HLR-ALR-220, open) and an alert whose age cannot be read (RB-HLR-ALR-250, open). |
| RB-HLR-ALR-030 | An alert raised before the alert function is initialised is discarded | **Candidate new failure condition, bounded.** The alert function starts after the management interface and after `sdrInit()`, so a failure detected during start-up is reported to a function that cannot record it and the alert is lost — silently, which is the FHA-ALR-1 failure mode. The window is start-up only and the condition that caused it is usually still present afterwards (the sensor is still missing, and RB-HLR-ALR-140 raises the alert on the next report). To decide at review: start the alert function first, or accept the window and say so in the installation manual. |
| RB-HLR-ALR-040 | Start-up raises an alert | No safety effect of its own. It is the evidence that distinguishes an empty alert list from a list emptied by an in-flight restart (FHA-SYS-2), so it supports rather than creates a condition. |
| RB-HLR-ALR-180 | An event type with no sound named in the mapping is silent | Bounds FHA-SYS-3 (spurious or distracting alerts) by making "this one makes no noise" a property of a data file rather than of the code. The same property makes it a field-changeable control over which failures are audible, with no record that it changed: the mapping file belongs under configuration control, which is a `scmp.md` action, not a design change. |
| RB-HLR-ALR-340 | The sounds are played from the folder the settings name, and a folder that is missing at start-up is reported | **Candidate new failure condition, bounded.** A wrong folder silences the aural annunciation with the alert still on the display, the condition of FHA-ALR-1. Bounded by refusing such a folder at `/setSettings` and reporting one missing at start-up. A folder that exists but lacks a sound is not detected. The setting can be changed in the field, like the mapping file of RB-HLR-ALR-180, and belongs under the same configuration control. |
| RB-HLR-ALR-350 | The display plays no sound for an alert a voice client is known to speak, unless set to | Reduces FHA-SYS-3: two speakers on one alert overlap and neither is understood. **Candidate new failure condition, bounded.** With the voice client crashed, or not wired to the audio, an alert with a `Tts` is silent on the display too, the condition of FHA-ALR-1, with the alert still on the display. Bounded by the per-display flag that plays the sound as well, and by `Alerts_Tts` off giving every alert an empty `Tts`. A voice that is off, failed or not installed is known from the bridge, and the sound plays; a crashed one keeps its last state there. |
| RB-HLR-ALR-360 | A callout (a row marked `Transient`) is annunciated and written to the flight log, but not kept in the alert list | Reduces FHA-ALR-1 for the other alerts: without it the radar altimeter callouts of ten circuits would push an engine alarm out of the 100 retained alerts (RB-HLR-ALR-220). **Candidate new failure condition, bounded.** A row wrongly marked `Transient` would make a real alert vanish from the list once its balloon goes. Bounded by `TestEveryCalloutRowNamesAKnownDisplayFlagInEveryLanguage` and by the mapping's configuration control (RB-HLR-ALR-180). |
| RB-HLR-ALR-370 | A callout plays only with its display flag on, lights no bell, shows no balloon and never interrupts an alarm | Reduces FHA-SYS-3: a height callout cannot cover "terrain, pull up" or an engine alarm. **Candidate new failure condition, bounded.** A display with the flag off is silent for every callout of its group; the flag defaults to on and is shown in Settings › Audio and on the Switchboard (`AUD AGL`). The Pi's own speaker ignores the flag. |
| RB-HLR-ALR-220 | At most `EVENT_MAX_QUEUE` alerts are retained, oldest discarded first | Covered by FHA-SYS-1 (loss of the unit) as a resource limit, not a new condition. Implemented 2026-11-11 in `pushEvent()`, verified by `TestRetainedAlertListIsBounded`; RB-HLR-ALR-210, which let anything on the aircraft's network add undefined types to it, closed the day before. |
| RB-HLR-ATT-025 | The raw accelerometer and gyro samples are recorded whether or not the attitude is valid | No effect in flight: a recording, not an indication. It exists so a calibration can be refitted from a logged flight, and is most useful exactly when the attitude was wrong. |
| RB-HLR-ATT-030 | With no IMU, pitch and roll are derived from GPS track and speed changes | **Candidate new failure condition.** The GPS-derived values are published in the same `/situation` fields as the IMU's and drawn on the same horizon; only bit 1 of `AHRSStatus` distinguishes them, and the FHA's attitude rows were written for an inertial source. A GPS-derived attitude is a lagged inference from the flight path, not a measurement of the aircraft's attitude, so FHA-ATT-2 applies to it with a far higher likelihood. To decide at review: annunciate the substitution on the display, or exclude the GPS-derived attitude from the certified configuration. |
| RB-HLR-ATT-360 | The attitude engine is the one named by the `AHRSEngine` setting | Covered by FHA-ATT-2 and FHA-ATT-1: the wrong engine is a wrong or absent attitude. **The code does not implement it** — the Kalman branch is commented out, so every setting value yields the Simple AHRS, and selecting `kalman` additionally suppresses the engine restart in the loop's recovery branch. Open problem report. |
| RB-HLR-ATT-370 | The fusion filter holds the vertical within 7° through the aerobatic figures flown on the development aircraft and is never valid more than 10° in error | Bounds FHA-ATT-2 for the Kalman engine over the envelope RB-SYS-ATT-030 leaves out; no new failure condition. The numbers are simulated with perfect sensors plus a margin, so the hazard it bounds is only bounded once a flight against an independent reference confirms them; until then the Kalman branch stays out (RB-HLR-ATT-360) and aerobatic attitudes remain an installation-manual limitation of the shipped Simple AHRS, which the same simulation shows 7–49° out through the figures. |
| RB-HLR-TRF-040 | Ambiguous UAT address qualifier 2 is resolved to ADS-R using NIC ≥ 7 and emitter category | Covered by FHA-TRF-2: a wrong resolution mislabels a target's type, not its position. The label is advisory; no new condition. |
| RB-HLR-TRF-160 | A dead-reckoned position is discarded once the last real report is 25 s old | Bounds FHA-TRF-2: the limit is what stops an extrapolated target drifting indefinitely from the truth. The value has no source in a standard and is the one to challenge in review — at 120 kt, 25 s is 0.8 NM of accumulated error before the target disappears. |
| RB-HLR-TRF-230 | One bearingless target may be drawn as eight GDL90 targets on a circle | **New failure condition, accepted.** It deliberately presents a false traffic picture — eight aircraft where there is one — to work around EFBs that cannot draw a range ring. Mitigated by being off by default (`EstimateBearinglessDist`) and by the eight targets carrying the callsign "MODE S". Classified with FHA-TRF-2 as Minor under assumption A6; worth a human-factors opinion at the DER review. |
| RB-HLR-TRF-135 | A report carrying the ownship address, horizontally co-located, is ownship within ±2000 ft of own altitude and traffic beyond it | **New failure condition, accepted, and it replaced a worse one.** The 500 ft vertical agreement check was removed in `3d02953c` because the aircraft's own transponder loopback failed it during aerobatics, so the equipment passed its own return on as traffic and raised a FLARM collision warning about the aircraft itself — FHA-TRF-2 with the pilot's own aircraft as the phantom, in the manoeuvre where a false warning costs most. With no check, a different aircraft carrying an ownship address was suppressed at any altitude, so `30b79a7e` restored it for GA integration (#127) and the limit is now ±2000 ft, measured on 30 recorded flights: 1193 ft of altitude change inside the 25 s a stale altitude can last, 170 ft of fresh disagreement, and one corrupt reply of 1414 ft in 488. Both failures remain, each smaller. FHA-TRF-1 (missing target): a different aircraft, carrying an address on the ownship list, horizontally within the plausibility radius and within 2000 ft, is suppressed. FHA-TRF-2: the aircraft's own return more than 2000 ft out, in practice a corrupt reply, is passed on as traffic until the next good one. The number is fitted to the development aircraft, and a bound that grows with the age of the altitude would be tighter; until then this is the mitigation on record and the review should see it. |
| RB-HLR-TRF-330 | Transmitted target count is limited to what an EFB can process | Covered by FHA-TRF-1 (missing target): the limit trades completeness for the client staying alive. **The code does not appear to implement it** — open problem report. |
| RB-HLR-TRF-360 | The projected path of a target: straight, at its reported speed and track | **New failure condition FHA-TRF-3** (Major). A target in a turn is shown going straight. |
| RB-HLR-TRF-362 | The same on the radar, cut at the outer ring | Covered by FHA-TRF-3. A line that ends at the ring does not say how far it goes on. |
| RB-HLR-TRF-365 | The trail of a target is grey dots, its path a line in its colour | Reduces FHA-TRF-3: a trail read as a path shows the target going back where it came from. |
| RB-HLR-TRF-363 | A layer of the map that can be switched off | No new condition: nothing else uses the paths. The radar has no switch. |
| RB-HLR-TRF-381 | The vertical speed of a target ends 6 s after its last report | Reduces FHA-TRF-2: no climb is shown or continued with an old rate. After it the outputs send 0, which an EFB cannot tell from level flight. |
| RB-SYS-ALT-010 | The barometric altitude is the ISA pressure altitude of the measured static pressure, corrected for the altimeter setting | Defines "correct" for FHA-ALT-2; no new failure condition. The sensor's own accuracy is a hardware property for roadmap Step 8. One finding sits under it: the display applies the setting at a constant 27 ft/hPa and reads high away from 1013 hPa — 64 ft at 950 hPa, 371 ft at the 850 hPa limit (RB-HLR-ALT-080, open). |
| RB-SYS-ALT-030 | The altimeter setting and whether the pilot or the equipment set it are shown with the altitude | Reduces FHA-ALT-2: it is the mitigation the row names ("the source in use must be visible"). Met on the altimeter plate (RB-HLR-ALT-090). |
| RB-SYS-ALT-040 | No altitude derived from the GPS or from other aircraft is presented as barometric | Reduces FHA-ALT-2. Met since 2026-11-25: the ADS-B estimate reads NO BARO (RB-HLR-ALT-130) and the attitude plate's altitude box is the barometric altitude (RB-HLR-ALT-140); both were drawing a non-barometric altitude as one before. |
| RB-HLR-ALT-040 | The barometric vertical speed is smoothed with a 5 s time constant | Covered by FHA-VSI-1 (Minor): a lag the pilot sees, about a third of the rate 2 s into a climb. No new condition. |
| RB-HLR-ALT-050 | A barometer that fails 50 reads in a row is closed and searched for again | No new condition; a recovery strategy. While it is closed the daemon leaves the last altitude standing; the display crosses it out BARO FAIL within 1 s (RB-HLR-ALT-070). |
| RB-HLR-ALT-110 | While AUTO is selected the altimeter setting is re-derived from the GPS altitude, in whole hectopascals | **Candidate new failure condition.** In level flight with AUTO on (the default at every start-up) the altimeter reads the GPS altitude to within about 27 ft and can never disagree with it, so FHA-ALT-2's proposed mitigation — flag a baro-vs-GPS disagreement — cannot work while AUTO is on, and a GPS altitude error becomes an altimeter error. The cross-check is available with AUTO off (the GPS altitude is printed on the altimeter plate). A maximum range of validity is proposed in item 5 below. |
| RB-HLR-ALT-120 | AUTO derives only with a fix and while the barometric vertical speed is under 200 ft/min | Bounds RB-HLR-ALT-110: the setting does not chase a climb or descent, and stops changing when the fix is lost. The gate does not look at the GPS's vertical accuracy, which is FHA-ALT-2's "AutoQNH from a poor GPS fix". |
| RB-HLR-ALT-200 | Without a current barometer the vertical speed indications are driven by the GPS vertical speed, and marked failed with neither | Covered by FHA-VSI-1 (Minor). The substitution is annunciated by the `BARO` / `GPS` label of RB-HLR-ALT-280 (since #259); the GPS rate is noisier and is computed over 2 s of fixes (RB-HLR-SIT-120). It also means a stopped barometer never freezes the vertical speed. A `$PGRMZ` barometer, which gives no rate, is not a source (since #259; it showed 0 or an old rate). |
| RB-HLR-ALT-280 | The vertical speed indications name the source of the value, `BARO` or `GPS` | Covered by FHA-VSI-1 (Minor). A mitigation of the substitution of RB-HLR-ALT-200. A wrong label would credit one source with the other's lag or noise; value and label are returned together by one function, so they cannot come from two decisions. |
| RB-HLR-ALT-290 | The vertical speed indications stop at ±2000 ft/min, on the side of the real value | Covered by FHA-VSI-1 (Minor). Without the stop the gauge drew a climb of 3000 ft/min as a descent of 1000 (#269); it does not say by how much the rate is past full scale, the strip's digits do. |
| RB-SYS-SPD-010 | The indicated airspeed is the ISA calibrated airspeed of the measured pitot pressure, corrected for position error | Defines "correct" for FHA-SPD-4; no new failure condition. |
| RB-SYS-SPD-020 | Every displayed speed is labelled IAS or GS | Reduces FHA-SPD-2: the labelling half of its mitigation. Met on the gauge, the attitude tape and the top bar (RB-HLR-SPD-210). |
| RB-SYS-SPD-030 | Withdrawn 2026-12-29: airspeed limit markings are not drawn on a ground speed | It took the stricter answer to item 2 below. The function owner chose the label alone, so FHA-SPD-2 is reduced by RB-SYS-SPD-020 only. |
| RB-HLR-SPD-030 | Below 10 Pa (about 8 kt) the airspeed is 0, and the display shows the ground speed | No new condition while the label switches with it (RB-HLR-SPD-200). It is the reason a slow-flight airspeed under 8 kt is never shown, which matters for nothing this equipment is used for. |
| RB-SYS-HDG-010 | Every heading indication names its source | Reduces FHA-HDG-2: it is the mitigation the row names. Met on the heading plate (RB-HLR-HDG-010) and, since 2026-11-25, on the attitude plate, whose box is the GPS track only, labelled TRK (RB-HLR-HDG-070). |
| RB-SYS-HDG-030 | The GPS track is not presented as a heading below 5 kt | Reduces FHA-HDG-2 on the ground. Met on the heading plate. The attitude plate shows the track held from the last movement, by the owner's decision of 2026-11-25, labelled TRK so it presents a track rather than a heading (RB-HLR-HDG-080 withdrawn). **Accepted:** on the ground the box shows the direction last moved in, which after a turn onto the runway is the taxiway's. |
| RB-SYS-SIT-010 | The situation is the position, altitude, ground speed and track the receiver reported | Defines the function; no new condition. Its two deliberate exceptions are the derived requirements below. |
| RB-SYS-SIT-040 | Position accuracy is never reported better than the receiver's | Bounds FHA-TRF-2 on the EFB side: an overstated NACp would let an EFB trust the ownship position more than it should. No new condition. |
| RB-HLR-SIT-050 | Below 3 kt the track is held at its last value | **Candidate new failure condition, bounded.** On the ground the "track" is the direction of the last movement, not the aircraft's. Harmless where the track is not drawn as a heading below 5 kt (the heading plate), and labelled TRK on the attitude plate, where it is kept by the owner's decision (RB-SYS-HDG-030). |
| RB-HLR-SIT-110 | VTG sentences are not used | Reduces FHA-ATT-2: VTG's duplicate velocity stamp made the Simple AHRS show 0.75 of the bank in steady turns on 2026-11-20. No new condition. |
| RB-HLR-SIT-120 | The GPS vertical speed is the slope of 2 s of GGA altitudes | No new condition; it feeds the vertical speed indication on a unit with no barometer (FHA-VSI-1, Minor) and the AHRS's vertical velocity there. |
| RB-HLR-SIT-150 | The PDOP and HDOP of each GSA with a fix are reported | No new condition: they are shown only on the web UI's GNSS diagnostic page and feed no function. An old value is kept on an empty field and after the fix is lost, next to the fix quality that says so. |
| RB-HLR-SIT-160 | The GSA solution type, 2D or 3D, is reported | No new condition: it only colours the GPS tile of the home page, red until a 3D fix, and feeds no function. A stale 3D after the fix is lost sits next to GGA quality 0, which keeps the tile red. |
| RB-HLR-ATT-500 | A flight path marker on the attitude plate: GPS flight path angle above the horizon, drift (track less true heading) across, on the horizon's pitch scale | **New cue, no new failure condition beyond FHA-ATT-2/3 and FHA-HDG-2**: a wrong attitude moves it with the horizon, a wrong heading shifts it sideways. Supplemental, VFR (A1, A2). Without a heading it shows the flight path angle only, centred, without wings and with a dashed ring (RB-HLR-ATT-540), so it never claims a drift it does not know. The pitch ladder mismatch found while building it (ladder at about 0.73 % a degree against the horizon's 1 %, not rolling: pitch over-read about 1.4 times, an FHA-ATT-2 indication) is **closed 2026-12-09**: the ladder is redrawn on the horizon's scale and rolls with it (RB-HLR-ATT-550). |
| RB-HLR-ATT-510 | The marker is held 20° either side and 25° above or below the symbol, and greyed there | Bounds RB-HLR-ATT-500: a held marker is not where the aircraft goes, and is marked. No new condition. |
| RB-HLR-ATT-530 | The synthetic view draws the marker at the tip of the 60 s predicted path, over the terrain | No new condition: the same GPS path the predicted-path tube already draws, with a symbol at its end. In the scene's height scale (verticalExaggeration) the marker's angle to the camera is exaggerated with the terrain, so it is read against the terrain, not as an angle. |
| RB-HLR-SPD-240 | A 6 s speed trend vector on the attitude plate's speed tape | No new condition: a misleading trend is a workload issue under FHA-SPD-2/3/4, labelled with the speed it is the trend of (RB-HLR-SPD-210). |
| RB-HLR-ALT-210 | A 6 s altitude trend vector on the attitude plate's altitude tape, from the VSI rate | Covered by FHA-VSI-1 (Minor): the same rate as the VSI strip, drawn against the tape. |
| RB-HLR-SPD-260 | The same 6 s speed trend beside the synthetic view's ground speed readout | No new condition: as RB-HLR-SPD-240, the trend of the GPS ground speed shown beside it, gone without a fix. |
| RB-HLR-SPD-270 | The speed gauge needle matches the dial's configured range and sweep and stops at its ends | Covered by FHA-SPD-3 and FHA-SPD-4 (Major). Until #276 any dial whose range did not equal its sweep drew the needle at the wrong mark without a sign, and had no upper stop past maxSpeed; the digits keep the real speed. |
| RB-HLR-SPD-280, RB-HLR-SPD-350 | V-speeds in `aircraft.json`; an unusable one is left out | No new condition: a mark that is missing is a workload issue. The delivered list is empty, so no aircraft shows speeds that are not its own. |
| RB-HLR-SPD-290, RB-HLR-SPD-300, RB-HLR-SPD-310 | The letters of the V-speeds on the gauge, the tapes and beside the synthetic view's speed | A mark in the wrong place misleads near the stall or Vne: under FHA-SPD-4 on an airspeed, FHA-SPD-2 on a ground speed (Major). Each display is tested against what the needle or the pointer shows, in three units. |
| RB-HLR-SPD-330 | The arcs are made from the V-speeds, on request | Reduces a wrong arc typed by hand: degrees and thresholds are of the same speeds. The arcs are old after a change of a speed, the unit or the dial until the button is pressed again; the page says so. |
| RB-HLR-SPD-340 | Wrong V-speeds are refused, with the reason | Reduces a typing error. A wrong speed in the right order is not found: the pilot compares with the flight manual. |
| RB-HLR-ALT-230 | The same 6 s altitude trend beside the synthetic view's GPS altitude readout | Covered by FHA-VSI-1 (Minor): the VSI rate, gone without a fix. |
| RB-HLR-SYS-010 | The version and the build of the running daemon are in `/getStatus` and on the OTA page | No safety effect in flight. The first detailed requirement of RB-SYS-SYS-040: a problem report without the build cannot be assigned to a configuration. |
| RB-HLR-ATT-410 | The horizon goes back up the source list only after 10 s of continuous health | Reduces FHA-SYS-3 and FHA-ATT-2: a source that comes and goes does not move the horizon several times a second. For up to 10 s a recovered better source is not used. No new condition. |
| RB-HLR-ATT-430 | `$RBATT` is used only whole, with a valid checksum and every value in range | Reduces FHA-ATT-2: a damaged sentence gives no attitude. A wrong value inside the range is not seen here: that is what the comparison of the sources is for (RB-HLR-QRM-030). |
| RB-HLR-ATT-440 | The attitude of `NETWORK` (the EFIS) counts as healthy while it is present and in range, with no check of its age | **Candidate new failure condition.** A frozen EFIS or a dead bridge looks like a steady attitude, with no sign: FHA-ATT-3 (Major). Bounded only where three sources are compared: one that does not move while the others do is isolated (RB-HLR-QRM-040). To decide at review: give each value of the bridge a receive time, or keep `NETWORK` out of the certified configuration. |
| RB-HLR-ATT-460 | The load factor minimum and maximum are kept across a change of source | Covered by FHA-G-1 (Minor): an extreme can come from a source no longer in use. Losing the extremes at a change would hide an exceedance. |
| RB-HLR-ATT-470 | Load factor with slip, and turn rate, can come from another source than the horizon | Covered by FHA-TRN-1 and FHA-G-1 (Minor). The horizon and the ball can then be of two devices, mounted differently. Without this rule both would be lost while an RB-11 has no GNSS fix. |
| RB-HLR-ATT-480 | The magnetometer of a remote device replaces the internal one when that gives no heading | Covered by FHA-HDG-2 (Major). The two can differ by their installation error, so the heading can step at the change. It is a backup only, by the owner's decision, until a flight has compared them. |
| RB-HLR-ATT-580 | The heading of the EFIS is used only while it agrees with the GPS track in level flight | Reduces FHA-HDG-2: a wrong heading of more than 45° is taken out after 5 s of level flight, and none is shown before the first 10 s that agree. What is left: an error under 45°, and one in a turn. A right heading is lost while the compass bridge says that it sends no compass: the display then uses the GPS track. |
| RB-HLR-ALT-240 | The altimeter takes the first healthy barometer of the source list | Covered by FHA-ALT-2 (Major): barometers on different static sources differ, so the altitude can step at a change. Bounded by the alert of RB-HLR-ALT-270 and by the comparison of the altitudes (RB-HLR-QRM-030). |
| RB-HLR-ALT-250 | The altitude of the EFIS is used only while its frame counter moves | Reduces FHA-ALT-3: a dead bridge cannot leave a frozen altitude for more than 3 s. That is longer than the 1 s of RB-SYS-SYS-020. The attitude of the same source has no such check (RB-HLR-ATT-440). |
| RB-HLR-ALT-260 | The pressure in `$RBAIR` gives an altitude only inside its limits, without the offset of the own sensor | Covered by FHA-ALT-2. The offset belongs to the internal sensor: on another one it would be an error. |
| RB-HLR-ALT-270 | A backup barometer in use is alerted | Reduces FHA-ALT-2: it is the sign of the change of RB-HLR-ALT-240. If the alert does not come, that is FHA-ALR-1. |
| RB-HLR-SIT-190 | The position is that of one receiver at a time, and what was computed over several fixes is discarded at a change | Reduces FHA-ATT-2: two receivers mixed would read as a turn and a climb, and the AHRS uses both. **Candidate new failure condition:** with the backup on, RB-01 and the RB-11 correct their attitudes with the same position, so a wrong one makes both wrong together, and the comparison does not see it. The pilot gets no message that the backup is in use (owner's decision). |
| RB-HLR-SIT-200 | A port read as a remote sensor is not opened as the GPS, and the backup sets the clock only when the own GPS has never given the time | Reduces FHA-ATT-1 and FHA-SPD-1: two readers of one port lose sentences of both. A wrong clock touches the flight log and the time shown, no flight value. |
| RB-HLR-SIT-220 | Each group of a situation message is values written together | Reduces FHA-ATT-2: no pitch of one sample with the roll of the next. No new condition. |
| RB-HLR-SIT-230 | A client that does not read never holds up a sensor | Reduces FHA-ATT-1 and FHA-ATT-3 on all the other displays. The client that does not read is late or loses frames; its own stale-data flag covers that. |
| RB-HLR-SIT-250 | The projected path: present speed and turn kept | **New failure condition FHA-NAV-3** (Major). It does not know wind, terrain, airspace or traffic. |
| RB-HLR-SIT-251 | Its turn rate comes from the GPS track of the last 5 s | Covered by FHA-NAV-3: the line follows a turn a few seconds late. A fix that is repeated cannot hide or make a turn. |
| RB-HLR-SIT-252 | Curved from 2.0°/s until below 1.0°/s | Covered by FHA-NAV-3: in a turn slower than 2.0°/s the line is straight. Lower limits made it bend without a turn, and a pilot learns to ignore that. |
| RB-HLR-SIT-253 | It ends after one full turn | No new condition. |
| RB-HLR-SIT-254 | None without a fix, with a fix 3 s old, or slow | Reduces FHA-NAV-3 and FHA-NAV-2: the line goes when the position stops. The own symbol stays, as before. |
| RB-HLR-SIT-255 | The projection time, 0 to 20 minutes | Covered by FHA-NAV-3: the longer the time, the less likely that speed and turn stay. |
| RB-HLR-SIT-256 | A layer that can be switched off | No new condition: nothing else uses the path. |
| RB-HLR-SIT-257 | A mark each minute | No new condition. |
| RB-HLR-QRM-010 | Each serial device is a source of its own, named by its path | Reduces FHA-ATT-2: two devices can no longer mix their values. **Candidate new failure condition, bounded:** after a change of USB sockets the same path can be another device. Bounded by the comparison and by the identity shown in the settings (RB-HLR-CMD-130). Names that stay with the device are open (`sensor-quorum.md`, T3). |
| RB-HLR-QRM-020 | A device supplies a function only while it sends valid data for it, and one that stops is alerted | Reduces FHA-ATT-3, FHA-ALT-3 and FHA-HDG-2. The horizon leaves a silent device after about 1.1 s (RB-HLR-ATT-390, -400); the alert that names the device comes after 3 s. |
| RB-HLR-QRM-030 | Two sources that disagree give a silent MISCOMP alert, and the source in use stays | Reduces FHA-ATT-2, FHA-ALT-2 and FHA-HDG-2 from no indication to an indicated doubt; it does not say which one is wrong. The alert makes no sound, so it depends on the pilot looking at the alerts (FHA-ALR-1). |
| RB-HLR-QRM-040 | With three or more sources, the one that differs from the majority is not used | Reduces FHA-ATT-2/3, FHA-ALT-2/3 and FHA-HDG-2. **Candidate new failure condition, bounded:** two sources wrong in the same way outvote the right one. That needs a common cause: the same filter in RB-02 and RB-11, the same position (RB-HLR-SIT-190), the same static line. Load factor and turn rate are not voted. |
| RB-HLR-QRM-050 | An isolated source comes back only after 10 s of agreement, and is not used as the last one left | Turns FHA-ATT-2 (Major) into FHA-ATT-1 (Minor): no indication in place of one shown to be wrong. The cost is availability: a right source isolated by mistake is missing for about 20 s. |
| RB-HLR-QRM-060 | With fewer than two valid sources the state is "no compare" | Reduces FHA-ATT-2: the lack of a comparison is not read as an agreement. No new condition. |
| RB-HLR-QRM-070 | The value shown is that of one source, never a mean | Reduces FHA-ATT-2: a mean would mix a wrong value into a right one with no sign. No new condition. |
| RB-HLR-QRM-080 | The comparator is tested at each start, and a failure is alerted | Covers a hidden failure of RB-HLR-QRM-030 and -040. It proves the code with the default thresholds, not the thresholds set nor the sources. |
| RB-HLR-QRM-090 | The flight log has what each source gave and what the comparison decided | No effect in flight: a recording. It is the evidence for the thresholds. |
| RB-HLR-QRM-100 | Installation offsets are proposed from a flight, and set only by the pilot | **Candidate new failure condition, bounded.** An offset is taken off before the comparison, so a wrong one hides a wrong source (FHA-ATT-2 with no miscompare). Bounded by the refusal of a difference that is not steady, and by the pilot, who must accept each value. |
| RB-HLR-CMD-010 | A command goes to one serial port, and one that has waited more than 2 s is dropped | Reduces FHA-CMD-1: no other device gets it, and none acts on it late. A port that takes nothing holds up no other sensor. |
| RB-HLR-CMD-020 | A command that comes in is sent to no output | Reduces FHA-CMD-1: RB-01 passes on only the sentences meant for it. |
| RB-HLR-CMD-030 | Only a well-formed command line is made | Reduces FHA-CMD-1: a device never gets half a command or two in one line. |
| RB-HLR-CMD-040 | A command with a risk goes only after a question with the exact line and what can go wrong | Reduces FHA-CMD-1. A pilot used to the question can confirm without reading it. |
| RB-HLR-CMD-050 | A client of the network sends no command unless it is allowed, and never `RESET` or `OFF` | Reduces FHA-CMD-1. It prevents accidents; the security assessment (roadmap Step 9) is still to be done. |
| RB-HLR-CMD-060 | Each command sent is in the flight log, with its port and whether it came from the screen or the network | Reduces FHA-CMD-1: after a flight with a wrong attitude or heading, the log says if a command changed a correction. |
| RB-HLR-CMD-070 | A command that is not in the catalogue always needs the confirmation of the pilot | Reduces FHA-CMD-1. RB-01 cannot say what such a command does: the confirmation is all there is. |
| RB-HLR-CMD-080 | A command is "confirmed" only if the device sent it back, and is never sent again by itself | Reduces FHA-CMD-1: a command that was lost is not shown as done. "Confirmed" is understood, not done. |
| RB-HLR-CMD-090 | The identity of a device comes from its hello | Reduces FHA-CMD-1 and the wrong file of a firmware install: the commands and packages offered are those of the device. A device known only from its start texts is marked. |
| RB-HLR-CMD-100 | RB-01 says its own hello on its serial outputs only | No new condition. A line that no display draws. |
| RB-HLR-CMD-110 | A port read for messages only gives no flight data | Reduces FHA-ATT-2: a display that prints back what it receives would else be a second source that always agrees with the first. |
| RB-HLR-CMD-120 | Only the commands that the device obeys are offered | Reduces FHA-CMD-1. With a wrong model set by hand, commands that the device ignores are offered. |
| RB-HLR-CMD-130 | The settings show which device is on each port | No new condition. It is how a wrong device on a path is found (RB-HLR-QRM-010). |
| RB-HLR-CMD-140 | The page offers only what the device obeys, asks with the port, the line and what can go wrong, and drops the question when the device changes | Reduces FHA-CMD-1: a command chosen for one device is not sent to another one plugged in its place. A device exchanged in the 30 s before its hello runs out, by one that says nothing, is not seen. |
| RB-HLR-CMD-150 | The page says "understood", not "done", and "may or may not have acted" without an answer | Reduces FHA-CMD-1: the pilot looks at the device in place of trusting the page. |
| RB-HLR-CMD-160 | An engine value that no sender has sent in the last 5 s is an empty field for the other displays | Reduces a wrong engine indication on an RB-02 or RB-04: neither a 0 nor an old value looks measured. A sender that repeats a steady value less often than every 5 s loses it on those displays, not on RB-01. |
| RB-HLR-CMD-170 | While the aircraft moves, no correction, procedure, link change, reset or free line | Reduces FHA-CMD-1: it removes the change of a correction in flight. If the rule is wrong, a command is refused on the ground: the pilot reads why. |
| RB-HLR-CMD-180 | Display commands, altimeter setting, reading, `ATTRATE` and the compass calibration go also while moving | Covered by FHA-CMD-1 for the compass: `MAGCAL,ACCEPT` stores a calibration in flight, after the question. A dark screen (`LIGHT,0`) or a wrong altimeter setting on a display is possible, as with its own buttons. |
| RB-HLR-CMD-190 | Moving is over 5 kt, over 30 kt of airspeed, or a fix lost while moving; with no fix and no airspeed it is not | Covered by FHA-CMD-1: after a restart in flight nothing is refused until the first fix or airspeed. |
| RB-HLR-CMD-200 | The speed is checked at each request and again before the write | Reduces FHA-CMD-1: a question left open on the ground is not a way past the check. For up to 2 s a line can wait in the queue of its port. |
| RB-HLR-DSP-200 | A VOR course pointer only for a usable radial that changed in the last 6 s | Reduces FHA-NAV-1. For up to 6 s after a receiver stops, its last bearing is shown as current. It was 4 s until 2026-12-30: a healthy receiver was silent for up to 4.0 s, so a good bearing could blink, and a pilot learns to ignore a flag that blinks. |
| RB-HLR-DSP-201 | NO DATA, and no pointer, bar or marker, 6 s after the last heartbeat of the VOR receiver | Reduces FHA-NAV-1: a bar left in the centre by a dead receiver looks like an aircraft on course. For up to 6 s it is still shown. An older receiver sends no heartbeat: then only the VOR pointer is covered (RB-HLR-DSP-200). |
| RB-HLR-DSP-010 | Every connected display is listed by its identifier | No new condition: a list. |
| RB-HLR-DSP-020 | A display silent for 60 s leaves the list | No new condition. For up to 60 s a display that is gone is still listed, with its age. |
| RB-HLR-DSP-030 | A message that is not a good heartbeat is ignored, and at most 32 displays are listed | Bounds FHA-SYS-1: a client cannot fill the memory, nor close the socket of the keys. |
| RB-HLR-DSP-040 | A command for one display acts on that one only | Reduces FHA-DSP-1. |
| RB-HLR-DSP-050 | A display says every 10 s that it is there | No new condition. A display hidden in the browser can leave the list, and then gets no command. |
| RB-HLR-DSP-060 | The pilot gives the display its name, kept in that display | No new condition. Two displays with one name both obey (RB-HLR-DSP-170). |
| RB-HLR-DSP-070 | A display with a name ignores commands for another name; one without a name obeys all | Reduces FHA-DSP-1 for displays that have a name. A display without one still changes page on a command meant for another. |
| RB-HLR-DSP-080 | The remote control page ignores its own keys | Reduces FHA-SYS-3: without it one press repeats without end. |
| RB-HLR-DSP-120 | A key of a knob works the displays set as default, and does not hold up the port | Covered by FHA-DSP-1. The attitude can come on the same port: a press is lost before the attitude is late. |
| RB-HLR-DSP-122 | The pilot sets which display is the default, off until then | Reduces FHA-DSP-1: no display is worked by a knob before the pilot has said so. |
| RB-HLR-DSP-125 | A bad or old key, or one that does not come from a serial input, is dropped | Reduces FHA-DSP-1. The port and the second after its opening are checked, not who turned the knob. |
| RB-HLR-DSP-130 | The port of a knob stays open while it is silent | No new condition. A knob that has failed looks like one nobody turns: the touch screen remains. |
| RB-HLR-DSP-135 | A knob is never a source of flight data nor the GPS | Reduces FHA-ATT-2 and FHA-SPD-3. |
| RB-HLR-DSP-140 | A port has one reader, and the settings say which | Reduces FHA-ATT-1 and FHA-SPD-1: a sensor or GPS set as a knob by mistake stays with its function. |
| RB-HLR-DSP-150 | A screen is opened by its code, through the mapping of the keys | Covered by FHA-DSP-1. The mapping is a file that can be changed: a code then opens another page. |
| RB-HLR-DSP-160 | An RB-12 gets the list of the displays, and a port that does not take it holds up nothing | No new condition. With more than 8 displays, some are not in the list. |
| RB-HLR-DSP-165 | A display silent for 25 s gets no command and is not in the list of the RB-12 | Reduces FHA-DSP-1: a command is not kept for a display that comes back later. |
| RB-HLR-DSP-170 | A command with a name is for that name only, and for none if there is no such display | Reduces FHA-DSP-1. |
| RB-HLR-DSP-180 | Without a usable `navigation.json`, the page keys walk a built-in list | Reduces FHA-DSP-1: an instrument stays one key away. The order is not the pilot's. |
| RB-HLR-SYS-020 | A save that is cut short leaves the previous settings | Reduces FHA-SYS-1 and FHA-ATT-2: with an empty `stratux.conf` the unit starts with the default settings, without the mounting correction. |
| RB-HLR-SYS-040 | An update starts only with names of the known form | Reduces FHA-FWU-2. A package with a good name and a wrong content is still installed. |
| RB-HLR-FWU-100 | The package chosen is written whole to the device chosen, or nothing is written | Covered by FHA-FWU-1. The MD5 finds a damaged file, not a wrong choice. |
| RB-HLR-FWU-180 | The user confirms the device and the package, after the warning to do it on the ground | Reduces FHA-FWU-1. It is the only barrier against an install in flight: RB-01 does not check that it is on the ground (owner's decision). |
| RB-HLR-FWU-220 | RB-01 does not open the port of a device during its install | Reduces FHA-FWU-1: a second reader would break the write. The device gives no data meanwhile. |
| RB-HLR-FWU-240 | A port still in use is not written | Reduces FHA-FWU-1. |
| RB-HLR-FWU-300 | The settings and calibrations of the device are kept, or the user is asked first | Reduces FHA-ATT-2 and FHA-HDG-2 after an update: a device without its calibration gives a wrong attitude or heading. When the user accepts the loss, the device must be calibrated again. |
| RB-HLR-FWU-380 | The port is used again after every install | Reduces FHA-ATT-1: a failed install does not take the port away until the next start. |
| RB-HLR-FWU-560 | Only a version `N.N.N` has a number to compare | Reduces FHA-FWU-1: a development build is never taken for older or newer. |
| RB-HLR-FWU-580 | The name of a package tells its image and number | Covered by FHA-FWU-1. The name is trusted: a package with a wrong name is a wrong image. |
| RB-HLR-FWU-600 | Only the same image with a higher number is a match | Reduces FHA-FWU-1: the main barrier against a wrong image. MANUAL goes past it, after its own warning. |
| RB-HLR-FWU-620 | The page opens in AUTO | Reduces FHA-FWU-1. |
| RB-HLR-FWU-720 | AUTO offers only the matches, says why there is none, and installs nothing by itself | Reduces FHA-FWU-1. |
| RB-HLR-DSP-210 | A switch to listen to the VOR, showing what the receiver reports | No new condition. "LISTENING" with no sound would mislead, so the state is the receiver's own and becomes NO DATA when it stops. |
| RB-HLR-DSP-215 | The published identifier of the VOR in letters and Morse | Reduces FHA-NAV-1, a needle steady on the wrong station. A wrong identifier in the station list would work against it: with a shared channel and no choice both are shown. |
| RB-HLR-DSP-220 | No word says that the station is identified | Reduces FHA-NAV-1: an identification claimed by the system could be believed. |
| RB-HLR-DSP-205 | The name, course and variation are those of the station the pilot chose, also on a shared channel | Reduces FHA-NAV-1: 14 VOR and 15 ILS channels of the list have more than one station. The choice is lost when the page is loaded again: the page then cannot tell which one it is. |
| RB-HLR-NAV-010 | One descent path at the set angle, down to the destination | Covered by FHA-AP-2: it is the function of that row. It leads to the ground without a look at terrain or obstacles. |
| RB-HLR-NAV-020 | No vertical guidance to a point without an altitude; 0 ft means "not known" | Reduces FHA-AP-2: no descent to sea level over high ground. A wrong altitude other than 0 in a route is followed. |
| RB-HLR-NAV-030 | No guidance too slow, too far, below the end, or with a GPS vertical accuracy worse than 30 m | Reduces FHA-AP-2. An error of 30 m, about 100 ft, is accepted down to the ground: the value is open for the owner's review. |
| RB-HLR-NAV-040 | Never a climb | Covered by FHA-AP-2: below the path there is no command to climb back, only the negative error. |
| RB-HLR-NAV-050 | No vertical guidance after an external navigator is lost | Reduces FHA-AP-2: that navigator gives no altitude for its destination. |
| RB-HLR-NAV-060 | The frames are the path that is sent | Reduces FHA-AP-2: the pilot can see the path meet the terrain, as far as the terrain data are right (FHA-SVS-1). |
| RB-HLR-NAV-070 | Times by the present ground speed, 108 kt before the first flight speed | **New failure condition FHA-NAV-4** (Minor proposed). On the ground a slower aircraft reads times that are too short. |
| RB-HLR-SVS-030 | The 3D view draws again by itself, and asks for a failed file at most every 30 s | Reduces FHA-SVS-2. The limit protects the daemon from requests at every position. |
| RB-HLR-TRF-410 | An AIS receiver program that ended is started again after 5 s | Reduces FHA-TRF-1 for ships. Its loss is not announced to the pilot. |
| RB-HLR-TRF-420 | The turn rate of a ship has its sign and is in degrees per second; no number when the ship gives none | Reduces FHA-TRF-2: until 2026-12-31 a turning ship was moved on in a wrong direction. Not derived, listed for the ships. |
| RB-HLR-SIT-270 | The GPS chip set by hand decides the configuration | Covered by FHA-NAV-2: with a wrong chip the receiver can stay at its own rate, slower than the one RB-01 asks for. |

## 5. Items to resolve in the review

1. Confirm A2 (VFR only) is acceptable to the target market; if any customer will use the
   attitude display in IMC, FHA-ATT-2/3 become Hazardous and the core becomes DAL C.
2. FHA-SPD-2, ground speed read as airspeed. **Decided by the function owner on 2026-12-29: the label `GS` alone; the arcs and the V-speeds stay on a ground speed.** The risk that
   remains, for the review: with 20 kt of tailwind the marks look right while the airspeed is 20 kt lower, near the stall as well. Nothing else than the label says so, and
   an aircraft without a pitot sensor shows it on every flight. The manual says that there the marks do not apply.
3. The alert function (FHA-ALR-1) is the linchpin of most mitigations. It now has its own
   requirements (`requirements/RB-HLR-ALR.md`), and specifying it against the code found
   that it does not yet carry the weight this document puts on it: of 26 requirements,
   nine were open findings (eight since 2026-11-27). Two are decisions for this review rather than defects to fix —
   **(a)** an equipment-level failure is annunciated by a sound that is off or
   un-autoplayable by default and by a 10 s balloon, then only by a page the pilot must
   choose, with no master caution
   (RB-HLR-ALR-190, RB-HLR-ALR-230): every Minor classification above that reads "loss is
   annunciated" depends on this path, so it has to be agreed or fixed before the severities
   stand; **(b)** a failure that recovers and recurs is annunciated once only, for thirteen
   of the fifteen failure identifiers (RB-HLR-ALR-160), which is the intermittent-sensor
   case FHA-ALT-3 and FHA-SPD-4 are about.
   **Closed 2026-11-27:** a third finding, that a core function's failure did not name
   the function (RB-HLR-ALR-150), was worse than recorded — losing the IMU, the
   magnetometer or the FLARM feed raised no alert at all. Each now raises an alert
   naming its function, cleared when the failure goes. (a) and (b) stand.
4. Agree the DAL mapping table with the DER/CVE (Class I/II vs the post-2017 Part 23
   Level 1–4 / ASTM F3230 language), and whether the simplified assessment of ASTM F3309 is enough.
5. **AUTO altimeter setting, on by default.** RB-HLR-ALT-110 and RB-HLR-ALT-120 specify
   what the display does: at every start-up the altimeter setting is derived from the GPS,
   and re-derived on every frame while the aircraft is level, so in cruise the altimeter
   is the GPS altitude to within one hectopascal. Decide whether that is the intended
   function — a reasonable one for a VFR microlight — and if it is, rewrite FHA-ALT-2's
   mitigation, because a baro-vs-GPS disagreement flag can never fire while AUTO is on.
   If it is not, AUTO should derive once (on the ground, or on request) and then hold.
   **Documented 2026-11-25:** the baro-vs-GPS cross-check is available with AUTO off — the
   altimeter plate prints the GPS altitude under the barometric needles — and is not
   available, by construction, with AUTO on.
   **Proposed maximum range of validity for AUTO** (not built; for the owner's decision):
   (a) *value* — accept a derived setting only between 950 and 1050 hPa; outside it, hold
   the last one and show AUTO in amber, because a QNH that far out at a microlight field is
   a GPS or barometer fault, not weather;
   (b) *source quality* — derive only from a 3D fix with a vertical accuracy of 10 m
   (about 1 hPa) or better, which closes FHA-ALT-2's "AutoQNH from a poor GPS fix";
   (c) *rate* — move the derived setting by at most 1 hPa per minute: real QNH changes by
   a few hectopascals a day, so anything faster is a GPS altitude error;
   (d) *time and distance* — derive on the ground before take-off and hold the setting in
   flight, as a pilot sets the field QNH; treat it as valid for 60 min or 50 NM from where
   it was derived (the life and extent of a regional QNH), after which AUTO turns amber and
   asks for the ATIS or regional QNH. (d) is the change that makes the disagreement flag
   meaningful again, because an in-flight GPS error no longer moves the setting.
6. ~~**The display does not read the barometer's time stamp or source.**~~ Closed
   2026-11-25: a frozen altimeter (RB-HLR-ALT-070), an ADS-B estimate drawn as a barometric
   altitude (RB-HLR-ALT-130), the attitude plate's GPS altitude beside the setting
   (RB-HLR-ALT-140) and its unlabelled heading source (RB-HLR-HDG-070) are fixed. Left for
   the review: the 3 s limit for the 1 Hz NMEA barometers, against RB-SYS-SYS-020's 1 s.
7. **One bad barometer read can freeze every instrument.** A negative pressure becomes a
   NaN altitude, `encoding/json` refuses to encode it, and the `/situation` socket sends
   empty frames from then on, so the whole display — attitude included — holds its last
   picture with nothing marked failed (RB-HLR-ALT-035). This is FHA-ATT-3 for the whole
   unit from a single sensor value. **Fixed 2026-11-25** for the barometer and the two NMEA
   barometers (and a crash on a short `$POGNB` found on the way). Any other NaN in the
   situation still empties the stream; a sanitising encoder in `handleSituationWS()` is the
   remaining candidate problem report.
8. **The derived requirements fed back on 2026-12-30** (62, §4) name five candidate failure conditions to
   decide on: the attitude of `NETWORK` has no check of its age (RB-HLR-ATT-440); one position under two
   attitudes with the GNSS backup on (RB-HLR-SIT-190); sources that fail together outvote the right one (RB-HLR-QRM-040);
   a USB path that becomes another device (RB-HLR-QRM-010); an offset that hides a wrong source (RB-HLR-QRM-100).
   FHA-DSP-1 and FHA-FWU-1 are new rows with a proposed severity.
9. **Terrain alerts and radar altimeter** (FHA-TER-1, -2, FHA-RAL-1, -2, written 2026-12-30). Neither function has software requirements
   here: the terrain alerts have their own list (`docs/tech-debt/terrain-alerts.md`, TER-nnn), which is not in `requirements/`.
   To decide: Class C as the target; whether "unavailable", spoken and shown once per flight, is enough when no instrument shows the state;
   whether the callouts may be used at night before the sensor is chosen and flown.
10. **Written on 2026-12-31 for the changes merged on 12-29 to 12-31.** New rows with a proposed severity: FHA-NAV-4 (times), FHA-SVS-2 (the
   3D view without terrain), FHA-FWU-2 (update of RB-01 itself, until now only under FHA-E-1). To decide: whether `$RPYL` may go on carrying the GPS track
   in the place of a missing heading, with no sign for the EFB (RB-HLR-ATT-590, FHA-HDG-2); whether 30 m of GPS vertical accuracy is
   good enough for the last 300 ft of a descent (RB-HLR-NAV-030, FHA-AP-2).
