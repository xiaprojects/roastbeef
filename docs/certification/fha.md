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
| FHA-SPD-2 | Speed | HMI: ground speed read as airspeed (by design) | approach, slow flight, strong wind | With a 20 kt headwind the gauge under-reads IAS by 20 kt; with a tailwind it over-reads — a pilot flying the coloured arcs on approach could stall. | **Major** | The colour arcs invite an IAS reading. Mitigation: label the gauge **GS** unambiguously; do not draw Vs/Vso arcs unless an airspeed source exists; briefing (A4). | D | Gauge shall be labelled "GS"; arcs disabled unless `sensorType` is an airspeed. |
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
| FHA-TRF-2 | Traffic display | Ghost / wrong position / wrong altitude target | Minor–Major | D | Evasive manoeuvre against a ghost; Mode-S distance estimation is a known approximation. |
| FHA-EMS-1 | Engine display (supplemental) | HMI on a parameter the pilot acts on (CHT, oil pressure, fuel) | Major (Minor if required engine instruments remain, A1) | D | Data arrives from an external probe over `/bridge`; the source's own assurance matters. |
| FHA-SVS-1 | Synthetic vision | Misleading terrain | Major | D | Depends on terrain data quality (DO-200B/DO-276, roadmap Step 9.2). Second baseline. |
| FHA-NAV-1 | HSI / VOR / map | Wrong course guidance | Minor–Major | D | Advisory VFR navigation; second baseline. |
| FHA-WX-1 | Weather (FIS-B) | Stale or wrong product | Minor | D/E | Advisory; product age must be shown. |
| FHA-AP-1 | Autopilot guidance out (`$GPRMB`) | Wrong steering command to a coupled autopilot | Major (Hazardous with a full-authority AP) | C/D | **Scoped out** of the first baseline (A5). |
| FHA-CMD-1 | Commands to RB devices (`$RBCMD`), not built yet | A command changes a stored correction in flight, and the attitude, heading or altitude that every display uses is wrong, also after a power cycle | Major (**proposed, for the owner's review**) | D | RB-01 has no limit by speed or flight state (RB-HLR-CMD-040; RBP-009 will add one). Mitigations: the pilot confirms the exact line, the device keeps its own checks, network clients are refused; the flight log row comes with the sender. |
| FHA-SW-1 | GPIO switchboard | Uncommanded switching of an aircraft load | Major | C/D | **Scoped out** (A5). |
| FHA-SYS-1 | Whole unit | Loss of all functions (power, SD card, crash, reboot) | Minor | — | Required instruments remain; boot time and behaviour on power interruption are derived requirements. |
| FHA-SYS-2 | Whole unit | Interference with other aircraft systems (RF emission, Wi-Fi, power transients) | Major | — | DO-160 §16/§17/§21, roadmap Step 8. |
| FHA-SYS-3 | Whole unit | Distraction / excessive workload (unreadable display, spurious alerts) | Minor | — | Human-factors review of alerts and night mode. |
| FHA-E-1 | Checklist, timers, camera, voice, radio remote, OTA UI, addons, X-Plane, CoT, charts, export | Any | No safety effect | E | Must be shown not to interfere with the core (partitioning, roadmap Step 7). |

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
| RB-SYS-SPD-030 | Airspeed limit markings are not drawn on a ground speed | Reduces FHA-SPD-2: takes the stricter answer to item 2 below. **Not met** — the arcs are drawn on ground speed too (RB-HLR-SPD-220, open). |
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
| RB-HLR-ALT-230 | The same 6 s altitude trend beside the synthetic view's GPS altitude readout | Covered by FHA-VSI-1 (Minor): the VSI rate, gone without a fix. |

## 5. Items to resolve in the review

1. Confirm A2 (VFR only) is acceptable to the target market; if any customer will use the
   attitude display in IMC, FHA-ATT-2/3 become Hazardous and the core becomes DAL C.
2. Decide whether FHA-SPD-2 is mitigated by labelling alone or by removing the airspeed
   look (arcs) from a ground-speed gauge.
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
