# Sensor quorum: compare three sources, isolate the wrong one, back up per function

Status: **plan, 2026-12-23.** Owner decisions recorded in §8 the same day; open technical
points in §10. Phases 1-4 of §7 built (1-3 2026-12-23, 4 2026-12-24); not on hardware, not
flown.

Builds on [attitude-source-priority.md](attitude-source-priority.md) (fail-over when a source
**stops**, §9 there puts "a source that is **wrong**" out of scope) and on RB-11 PLAN Phase 7
(`../rb-remote-sensor/docs/PLAN.md` 7.1, 7.2, 7.4). This document is that missing part.

Goal: RB-01 takes up to three or more sources for each function (horizon, heading, baro,
airspeed), and

1. tells the pilot when they **disagree** (miscompare), not only when one stops;
2. with three or more valid sources, finds the one that is wrong and stops using it;
3. accepts each RB-11 as its own source, named by its `/dev/...` device, and offers it as a
   backup for whatever it is sending right now.

---

## 1. Certification terms and requirements

What the GA and (E)TSO world calls these things, and what it asks for. The aim is to use the
same words in requirements, alerts and the manual, so a reviewer (DER/CVE) reads them as
intended. Paid documents were not read here; where a number comes from a manufacturer manual
rather than a standard, it says so.

### 1.1 Terms

| Term | Meaning, and how it applies here |
|---|---|
| **Redundancy** (dual, triplex) | More than one source for one function. Two sources (dual) can detect a disagreement; only three (triplex) can say which one is wrong. |
| **Quorum / voting / majority** | Deciding from three or more sources. **Mid-value select (MVS)** picks the middle value of three; it masks one wrong source without having to detect it. |
| **Comparator monitor** | A function that compares two sources and raises a **miscompare** when they differ by more than a threshold for more than a time. The usual GA glass-cockpit form (§1.3). |
| **Miscompare** vs **No compare** | Miscompare: the sources disagree. No compare (Garmin: "NO COMP"): there are not enough valid sources to compare. Two different annunciations. |
| **Isolation** | Identifying the faulty source (needs three) and removing it from use. |
| **Reversion / reversionary source** | Switching the display to another source after a failure. What `AttitudeSourcePriority` already does on a stop. |
| **Fail-safe / fail-passive / fail-operational** | After one failure the system: is safe but may stop (fail-safe); stops without a wrong output (fail-passive); keeps working (fail-operational, needs triplex or a monitored dual). |
| **Hazardously misleading information (HMI)** | A wrong value shown with no indication. The failure the quorum exists to turn into an annunciated one ([fha.md](../certification/fha.md) FHA-ATT-3). |
| **Annunciation** | Telling the crew about the failure. NORSEE §1.5: *"The system status (operation or failure) should be conveyed to the pilot."* |
| **Independence** | Sources whose failures do not share a cause. A vote only helps between independent sources. |
| **Common cause / common mode failure** | One cause takes out several sources: same power, bus, USB hub, cable, firmware, static port, magnetic disturbance. ARP4761A **Common Cause Analysis (CCA)** = Zonal Safety Analysis (ZSA) + Particular Risks Analysis (PRA) + Common Mode Analysis (CMA). |
| **Dissimilarity** | Sources built differently (other chip, other firmware, other principle) so one design error does not hit all. Internal IMU vs RB-11 vs CAN EFIS is partly dissimilar. |
| **Latent failure** | A failure that shows nothing until a second one happens, e.g. a comparator that no longer compares. Needs a periodic or power-up test (**built-in test, BIT**). |
| **Exposure time** | How long a latent failure can stay hidden. Sets the BIT interval. |
| **Integrity / continuity / availability** | Probability the output is not misleading / stays available through the flight / is there at the start. The quorum raises integrity; extra sources raise availability. |
| **Coverage** | The fraction of failures a monitor detects. Slow drifts and frozen values are the low-coverage cases (§3.6). |
| **Nuisance alert** | A miscompare with no real fault. Measured per flight hour on recorded flights (§5.3). |

### 1.2 Documents and what they ask

| Document | Asks for | Relevance |
|---|---|---|
| AC 23.1309-1E / AMC 23.1309, ASTM F3230 | Failure classification, probabilities per class, single failure must not be catastrophic, latent failures limited | The FHA rows; triplex lets a Major "misleading attitude" become a Minor "annunciated loss" |
| ARP4754B, ARP4761A (incl. CCA) | System development, FHA/PSSA/SSA, independence claims backed by CCA | Each claimed "independent" voter needs a written CCA line (§2.4) |
| DO-178C | Software assurance at the DAL from the FHA | The voter is in `stratuxrun`, same DAL as the display ([roadmap](../certification/roadmap.md) Step 7) |
| DO-160G | Environment, incl. magnetic effect, power input | A USB-powered RB-11 shares the 5 V supply; power-input tests prove or not independence |
| TSO-C201 (non-gimballed attitude, heading, turn and slip) with RTCA DO-334 (strapdown AHRS MOPS) | Accuracy, dynamic limits, failure flags for AHRS equipment | An RB-11 AHRS node would be measured against these if ever certified; it does not ask for voting |
| TSO-C4c attitude, C6e magnetic heading, C3e turn and slip, C10b altimeter, C8e VSI, C2d airspeed, C106 air data computer | Minimum performance per instrument | Already in the roadmap's standards table; each defines "invalid", which our validity rules (§3.2) should match |
| AC 20-181 | Airworthiness approval of AHRS under TSO-C201 | How an AHRS is installed and checked, incl. heading |
| PS-AIR-21.8-1602 (NORSEE) | Non-required safety equipment: status conveyed to the pilot | RB-01's current route; the miscompare annunciation is how the quorum meets it |

Not confirmed: which DO-334 revision TSO-C201 currently references.

### 1.3 Industry comparator thresholds (reference, not a standard)

Garmin G1000 / G500 pilot's guides publish their miscompare thresholds. They are the best
public starting point and match what pilots already know:

| Function | Miscompare when the difference is | Inhibit |
|---|---|---|
| Pitch | > 5° | |
| Roll | > 6° | |
| Heading | > 6° | |
| Altitude | > 200 ft | |
| Airspeed | > 10 kt (one revision: > 15 kt above 35 kt, > 10 kt above 80 kt; later: 10 kt / 7 kt) | both below 35 kt |

The same manuals warn that metal hangars cause nuisance heading miscompares on the ground.
Use these as the defaults in §3.3 and tune them on recorded flights (§5.3).

### 1.4 Requirements this plan will add (draft, `RB-HLR-QRM-xxx`)

Form as in [standards/requirements.md](../certification/standards/requirements.md).
Numbers are placeholders until §8 is answered.

| ID | Requirement |
|---|---|
| QRM-010 | Each RB-11 device is a separate source, identified by its device path. |
| QRM-020 | A source offers a function only while it sends valid data for it (capability, §2.3). |
| QRM-030 | With two valid sources for a function, a difference above the threshold for longer than the set time raises the amber `<function> MISCOMP` annunciation (§1.5). |
| QRM-040 | With three or more valid sources, a source that disagrees with all others while they agree among themselves is isolated, not used for that function, and the source in use is annunciated as `ON <source>` (§1.5). |
| QRM-050 | An isolated source returns only after it agrees for the return time (10 s, as the priority rule). |
| QRM-060 | With fewer than two valid sources, the function shows the white `NO COMP` advisory, not a miscompare. |
| QRM-070 | The displayed value is always one real source's value, never a blend. |
| QRM-080 | The comparator is tested at power-up with an injected difference; a failed test is annunciated as `COMP FAIL`. |
| QRM-090 | Every miscompare and isolation is logged with the sources and differences. |
| QRM-100 | The quorum adds no data to the 10 Hz `/situation` stream. |

### 1.5 Annunciation wording

Owner decision 7 (§8): words from FAA references where they define them, otherwise from
published avionics manuals, cited. Researched 2026-12-23 from the FAA PDFs themselves (links
in Sources).

**What the FAA documents say.** None of the FAA handbooks used in flight schools uses the
word "miscompare". They describe a *failure*, not a disagreement:

- FAA-H-8083-6 Advanced Avionics Handbook (2009), p. 2-4: *"Manufacturers typically use a bold
  red "X" over, or in place of, the inoperative instruments and provide annunciator messages
  about failed systems."* Figure 2-8, "A PFD indicating a failed AHRS", shows `ATTITUDE FAIL`
  / `REFER TO BACKUP GAUGES`. FAA-H-8083-15B Instrument Flying Handbook shows the same
  `ATTITUDE FAIL` on its PFD figures (ch. 5 and 7).
- FAA-H-8083-15B and -6 use **cross-check** only for the pilot's instrument scan, not for a
  machine comparison. FAA-H-8083-25 and -3 were not searched (Part 61 airmanship handbooks,
  no glass-cockpit failure section expected); open.
- AC 23.1311-1C (2011), §8.8.4 **"Comparator Monitor"** (p. 23-24): the only FAA text found
  that defines a comparator alert for GA, for heading:
  *"(1) 6 degrees in stabilized level flight. (2) 6 degrees plus one half of the bank angle;
  or (3) 12 degrees with a bank angle greater than 6 degrees. (4) The alert function can be
  disabled at a bank angle greater than 20 degrees. (5) An alert is provided if the condition
  exceeds 60 seconds, but it allows two minutes for a turn error, as stated in the TSO."*
  §8.3.2 b asks for *"An AHRS with appropriate comparator or monitor of equivalent
  performance"*; §8.3.1 for dual AHRS *"with comparators"*.
- AC 23.1311-1C §22.2 Table 4 (p. 46): **"Cautions, abnormal sources — Amber/Yellow"**.
  §22.7 (p. 47-48): red for warnings needing immediate action, *"amber for the cautionary
  annunciation for abnormal operating conditions when immediate pilot awareness is required"*,
  *"white or another unique color for advisory annunciations"*. §22.8: list every
  annunciation message in the flight manual.
- AC 25-11B (2014), Part 25 guidance used here by analogy:
  §4.2.1.3 *"Detected by the system (for example, flagged or comparator alert)"*;
  §4.2.2.2 standby instruments as an *"Independent third source of information to resolve
  inconsistencies between primary instruments"*;
  §4.6.4 erroneous information removed or an *"X"* placed through it so it *"will not be used
  by the flightcrew"*;
  §4.6.5 the means that indicates erroneous information *"should be independent of the failure
  mechanism"*;
  §6.2.1.7 *"Failure flags should be presented in the location of the information they
  reference or replace"*;
  §6.5.2.1 *"Automatic switching of sensor data to the display system is recommended"*;
  §6.5.2.6 *"An alert should be given when the information presented to the flightcrew is no
  longer meeting the required integrity level, in particular when there is a single sensor or
  loss of independence."*
- AC 20-181 (2014) and AC 23.1309-1E: no comparator or miscompare wording. AC 20-181 §5.1.5
  asks that an AHRS annunciation be *"clear, unambiguous, timely and attention getting"* and
  shown *"only ... while the condition exists"*. The TSOs (C4c, C6e, C201) were not read; the
  labels are not TSO text.

**Where the FAA gives no words, the published manuals do.** Garmin uses the same two words in
every current product, so pilots trained on glass cockpits already know them:

- Garmin AXIS Pilot's Guide 190-03123-01 Rev B, "AHRS Alerts": the discrepancy *"is
  annunciated as a 'MISCOMP' (miscompare) in amber"* for attitude, heading, airspeed and
  altitude; *"If not enough sensor data is available to make a comparison, it will be
  annunciated as a 'NO COMP' (no compare) displayed in white"*; an alternate source in use
  shows *"'ON AHRS2' and 'ON ADC2'"*.
- Garmin G1000 Pilot's Guide, comparator window text: `ALT MISCOMP`, `IAS MISCOMP`,
  `HDG MISCOMP`, `PIT MISCOMP`, `ROL MISCOMP`, each with a `NO COMP` form. The G500H shows a
  pitch-and-roll miscompare as `ATTITUDE MISCOMP`.

**Labels for RB-01.**

| Condition | Label (full) | Short form, 480×480 round panel | Colour | Traced to |
|---|---|---|---|---|
| Attitude sources disagree (2 sources, or no majority) | `ATT MISCOMP` | `MISCOMP` in the attitude plate | amber | Garmin MISCOMP (AXIS, G500H "ATTITUDE MISCOMP"); amber: AC 23.1311-1C §22.7, Table 4 |
| Heading sources disagree | `HDG MISCOMP` | `MISCOMP` in the heading plate | amber | Garmin G1000 `HDG MISCOMP`; AC 23.1311-1C §8.8.4 "Comparator Monitor" |
| Altitude sources disagree | `ALT MISCOMP` | `MISCOMP` in the altimeter | amber | Garmin G1000 `ALT MISCOMP` |
| Airspeed sources disagree | `IAS MISCOMP` | `MISCOMP` in the airspeed plate | amber | Garmin G1000 `IAS MISCOMP` |
| Fewer than two valid sources | `ATT NO COMP`, `HDG NO COMP`, `ALT NO COMP`, `IAS NO COMP` | `NO COMP` in the plate | white | Garmin `NO COMP`; white advisory: AC 23.1311-1C §22.7; alert on single sensor: AC 25-11B §6.5.2.6 |
| One source outvoted and dropped, display moved to another | `ON <source>` (e.g. `ON ACM2`, `ON CAN`, `ON INT`) plus the message `<source> <function> DISAGREES - NOT USED` | `ON ACM2` in the plate | amber | Garmin `ON AHRS2` / `ON ADC2`; "abnormal sources" amber: AC 23.1311-1C Table 4; removal: AC 25-11B §4.6.4 |
| Comparator power-up self-test failed | `COMP FAIL` | `COMP FAIL` | amber | **No FAA or Garmin wording found**: RB's own, built on the NO COMP pattern |
| Function lost (no valid source) | existing red X / `ATTITUDE FAIL` style, unchanged | unchanged | red | FAA-H-8083-6 p. 2-4 and Figure 2-8 |

Notes:

- `ATT` is one label for pitch and roll, because the horizon vote compares the two together
  (§3.3). The G1000 splits them as `PIT` / `ROL`; the G500H and AXIS do not.
- **Round 480×480 panel:** the plate already says which instrument it is, so the plate shows
  only `MISCOMP`, `NO COMP` or `ON <source>`, in the plate itself, as AC 25-11B §6.2.1.7 asks
  ("in the location of the information they reference"). The full label goes in the alert
  list and the log. Source short names are at most 4 characters (`INT`, `CAN`, `ACM2`) so
  `ON ACM2` fits inside the circle; the full `/dev` path is on the alert and the settings page.
- `NO COMP` is an advisory, shown while the condition lasts (AC 20-181 §5.1.5), never a
  caution. With architecture A it is permanent, so it is shown only when a second source was
  configured (listed in the priority) and is missing. Owner to confirm at display time.
- The flight manual lists every label (AC 23.1311-1C §22.8): see
  [../product/sensor-quorum-pilot.md](../product/sensor-quorum-pilot.md).

**What this changes in the plan.** The FAA heading criteria (AC 23.1311-1C §8.8.4) differ from
the Garmin-derived defaults in §3.3 and from the T2 candidates in §10:

| Plan today | AC 23.1311-1C §8.8.4 |
|---|---|
| Heading threshold fixed 6° | 6° level; 6° + ½ bank, or 12° above 6° bank |
| `Quorum_SetSec` 2 s for every function | heading alert after **60 s**, 2 min for a turn error |
| T2 candidate: heading inhibit above 30° bank | the alert *may* be disabled above **20°** bank |

The FAA text is written for two slaved heading systems on IFR aircraft and is an acceptable
means, not a limit. Proposal for the owner: give heading its own settings
(`Quorum_HeadingBankFactor` 0.5, `Quorum_HeadingSetSec` 60) defaulting to the AC values, and
keep 2 s for attitude, altitude and airspeed, where no FAA time is given. AC 25-11B §4.6.5
also bears on the CCA (§2.4): the vote runs in the same `stratuxrun` process that computes the
internal attitude, so a fault in that process can corrupt both the internal source and its
monitor.

---

## 2. Architecture: sources, devices and capabilities

### 2.1 What exists today

- Functions already pick their source separately (§13 of the attitude doc): horizon,
  load, turn rate, heading; the barometer follows the same list (§12).
- `INTERNAL` = IMU + magnetometer + BMP on I2C; `NETWORK` = CAN EFIS through mag-can-bridge;
  `RB-SERIAL` = **one** source fed by `AttitudeSerialInDevice` plus every serial output with
  `InputProtocol` 1. Two RB-11 on it interleave as if they were one (RB-11 protocol.md).
- Gaps listed by RB-11: baro-only node raises `attitude-serial-feed`; `$RBAIR` field 5
  (airspeed) is not read; switching is on stop only.

### 2.2 The three architectures

| | Sources per function | What the quorum can do |
|---|---|---|
| **A** Internal MAG + BARO + AHRS | 1 each | Nothing to compare. Status "no compare". The internal parts share I2C1 and power: the 2026-12-06 flight lost IMU, BMP and the SPI EGT together. Internal counts as **one** voter. |
| **B** A + external CAN device (`NETWORK`) | 2 for horizon, heading, baro | Miscompare only. No automatic choice: with two, nobody knows which is right. |
| **C** A (+ B) + RB-11 nodes | 3 or more where nodes overlap | Isolation and automatic backup per function. |

RB-11 variants, and the functions each one can vote on:

| RB-11 variant | Sends | Horizon | Load / turn | Heading | Baro | Airspeed / OAT |
|---|---|---|---|---|---|---|
| MAG only | `$RBATT` fields 13-15 (RB-HLR-ATT-480) | | | yes (see §3.5) | | |
| AHRS only | `$RBATT` 1-12, 17-18 (roll/pitch need a GNSS fix) | yes | yes | | | |
| BARO only | `$RBAIR` 1, 4 | | | | yes | |
| AIR only | `$RBAIR` 5 (pitot), 3 (OAT) | | | | | yes, needs PLAN 7.4 |
| ALL (MAG + BARO + AHRS) | `$RBATT` + `$RBAIR` | yes | yes | yes | yes | if fitted |

An ALL node is one voter per function, but its functions share power, bus and firmware:
a common cause between its horizon and its heading, not between it and RB-01.

### 2.3 One source per device, capabilities from the data

- **Name:** a source is `SERIAL:<device>`, e.g. `SERIAL:/dev/ttyACM2`: the device path as
  configured, nothing more (owner, 2026-12-23: simplest mode). The path is what the owner sees
  and selects. `/dev/ttyACMn` moves with enumeration order; stable names are open point T3.
- **Inputs:** a new list `RemoteSensorDevices` (path + baud), plus the serial outputs with
  `InputProtocol` 1, which become sources of their own. One reader goroutine per device, as
  today's `attitudeSerialReader`, writing into a per-device record instead of the globals.
- **Capability = what it sent in the last 3 s,** per function, from the fields present and
  valid (empty field = not offered, as now). Nothing to configure: plug in a MAG-only node
  and it appears as a heading source; when its fix-dependent roll and pitch go empty, it
  stops offering the horizon. The record also keeps "ever offered" so a source that drops a
  function is reported as lost, not forgotten.
- **Selection list:** keep one list, `AttitudeSourcePriority`, now holding device entries:
  `INTERNAL, NETWORK, SERIAL:/dev/rb11-a4cf12, SERIAL:/dev/rb11-77b0e1`. Each function takes
  the first healthy entry **that offers it** and skips the rest. That keeps the owner's
  "baro uses the same priority as the AHRS" and needs no second list. `RB-SERIAL` stays as an
  alias for `SERIAL:<AttitudeSerialInDevice>`, so existing `stratux.conf` files load unchanged.
- **Settings page (AHRS tab):** a table of detected devices with their live capabilities
  (H, L, T, M, B, A), last sentence age and the priority order. "Selected as backup for what
  it is currently exposing" = the row shows only the functions it sends now.
- The `attitude-serial-feed` alert becomes per device and per function: a BARO-only node no
  longer raises it for missing `$RBATT`.

### 2.4 Independence notes for the CCA

| Shared item | Sources affected | Note |
|---|---|---|
| I2C1 bus and 3.3 V on RB-01 | internal IMU, mag, BMP | One voter, never three |
| Tail USB hub with its 12→5 V supply (the test aircraft) | every RB-11 on that hub, the VOR dongle | Two RB-11 on one hub are not independent for power loss; spread them or accept it in writing |
| Static port | internal BMP (cabin), RB-11 baro, EFIS | A blocked static fools all; GPS altitude is the only dissimilar check (§3.4) |
| Airframe magnetic field | every magnetometer | A common error, not detectable by voting between magnetometers |
| Attitude used to tilt-compensate a remote MAG vector | remote heading depends on RB-01's horizon | §3.5 |

---

## 3. Algorithm

### 3.1 Loop

One quorum step at **5 Hz** inside the existing `attitudeSourceStep` loop, on the latest
sample of each source. No new goroutine, no allocation (fixed arrays of at most 8 sources
per function).

```
for each function F in {horizon, heading, baro, airspeed}:
    V = sources offering F, fresh and valid (3.2)
    if len(V) < 2:  state[F] = NO_COMP;           continue
    d[i][j] = distance(V[i], V[j])  for every pair  (3.3)
    exceed[i][j] = d[i][j] > threshold(F, i, j)
    if len(V) == 2: debounce(exceed[0][1]) -> MISCOMPARE or OK
    else:           vote(V, exceed)                (3.4)
    hand the isolated set to source selection as "unhealthy for F"
```

The quorum does not pick the displayed source. It only marks sources unhealthy; the existing
priority selection (1 s to leave, 10 s to return) does the switch. One switching mechanism,
already tested.

### 3.2 Validity before voting

A source votes for F only if:

- its last sample for F is younger than the limit (horizon 0.5 s, heading 1 s, baro 2 s,
  airspeed 2 s; RB-11 sends at 10 Hz);
- the fields are in range (existing `parseRBATT` limits) and present (empty = no vote);
- it is not flagged by itself: `$RBDIA` level 2 for that component, a "No compare" from the
  CAN `ahrs_flags` once the bridge carries them;
- for internal: the existing `isAHRSValid()` and stale-BMP checks pass.

### 3.3 Distance and threshold

| Function | Distance | Default threshold |
|---|---|---|
| Horizon | **angle between the two "down" vectors** built from roll and pitch, plus a separate pitch difference | 6° (roll), 5° (pitch) |
| Heading | shortest angular difference, both magnetic with the same offset | 6° |
| Baro | pressure altitude difference (QNH cancels) | 200 ft |
| Airspeed | IAS difference | 10 kt, inhibited below 35 kt on both |
| Load / turn | not voted, follow the horizon's source (as today) | — |

The thresholds are settings (owner, 2026-12-23), defaults from §1.3, in `stratux.conf`,
`/setSettings` and the AHRS tab. A missing or zero value means the default.

| Setting | Default | Unit |
|---|---|---|
| `Quorum_PitchDeg` | 5 | deg |
| `Quorum_RollDeg` | 6 | deg (down-vector angle) |
| `Quorum_HeadingDeg` | 6 | deg |
| `Quorum_AltitudeFt` | 200 | ft |
| `Quorum_AirspeedKt` | 10 | kt |
| `Quorum_AirspeedMinKt` | 35 | kt, below it on both sources no airspeed compare |
| `Quorum_SetSec` | 2 | s of continuous disagreement before a miscompare |
| `Quorum_ClearSec` | 5 | s of continuous agreement before it clears |

- The down-vector angle has no gimbal problem, so the horizon vote keeps working through
  the test aircraft's aerobatics where roll is undefined near ±90° pitch.
- **Latency term:** threshold + |rate| × |age difference| between the two samples, so a 10 Hz
  RB-11 against the internal 20 Hz AHRS does not miscompare in a 90°/s roll.
- **Installation offsets first** (replay, 2026-12-23, `tools/quorum_replay/README.md`): in
  level flight the internal AHRS reads 2.3-5.0° nose-low against the EFIS and RB-02 4.2-5.2°,
  right on the 5° pitch threshold (27-42 % of level flight over it as logged, about 1 alert per
  flight once each flight's offset is removed). Each source gets a configured constant offset
  (pitch, roll, heading, altitude) applied before the distance, default 0. Never learned
  automatically: that would hide a real drift.
- **A short gap does not restart the 30 s settle:** on 12-12 a source that came back wrong
  after a 1-3 s gap stayed unchecked for the whole 33 s fault.
- **Debounce:** set after 2 s continuous, clear after 5 s continuous agreement.
- **Inhibits:** airspeed below `Quorum_AirspeedMinKt`; everything during the first 30 s after
  a source starts (filter settling). The flight-regime inhibits (heading in steep bank or on
  the ground, horizon beyond 3 g or below 0 g) are open point T2: built switchable, off by
  default, decided after the owner's test flights.

### 3.4 Vote with three or more

For each source *i*, count the others it disagrees with.

- **One outlier:** *i* disagrees with every other source, and the others agree among
  themselves → isolate *i* for F. Annunciate "`<source>` `<function>` disagrees".
- **No majority** (e.g. all three pairwise apart, or 2 against 2): isolate nobody, raise
  MISCOMPARE for F. The pilot decides; the priority source stays.
- **Mid-value** is used only to report "which value the majority sees" in the log and on the
  diagnostics page; the display always shows one real source (QRM-070).
- With two sources there is no tie-breaker: miscompare only (owner, 2026-12-23). A GPS
  cross-check is open point T1.

### 3.5 Heading from a MAG-only node

A MAG-only node sends a raw vector; RB-01 tilts it with the roll and pitch **in use**
(RB-HLR-ATT-480). If the internal horizon is wrong, the remote heading inherits the error,
so the two headings are not independent. Rule: a remote heading made with the internal
attitude does not vote against the internal heading while the bank is above 10°. Wings
level, the tilt term is small and the vote is fair. Nodes with their own AHRS (ALL variant)
are not affected.

### 3.6 Failures a comparator misses

| Failure | Why it is hard | Plan |
|---|---|---|
| Slow drift (0.1°/s) | Stays under 6° for a minute | Accept the detection time; log the trend of each pairwise difference. A drift alert is open point T4 |
| Frozen value with fresh timestamps | Passes the freshness check | Frozen detector: a source whose value moves < 0.05° while the others move > 2° over 5 s is invalid |
| Common-mode error | All sources wrong together | Not detectable by voting; CCA and GPS cross-check only |
| Sign or axis swap (installation) | Agrees wings level | Detected in the first turn; also a ground installation check in the settings page |

---

## 4. Code layout

| File | Content |
|---|---|
| `main/remotesensor.go` (new) | Per-device reader, record, capabilities; replaces the RB-SERIAL globals; `$RBAIR` field 5 and 3 |
| `quorum/quorum.go` (new package `github.com/xiaprojects/roastbeef/quorum`) | Pure functions: distance, threshold, debounce, vote. No globals; clock and config passed in, so it is testable alone and reusable by the replay tool |
| `quorum/quorum_test.go` (new) | §5.1, §5.2, benchmark |
| `tools/quorum_replay/` (new) | §5.3 |
| `main/attitudesource.go`, `main/barosource.go` | Source entries become `INTERNAL`/`NETWORK`/`SERIAL:<dev>`; health map takes the quorum's isolated set |
| `main/quorum.go` | Collects the samples, runs the vote, hands the isolated set to the selection, publishes and logs |
| `main/gen_gdl90.go` | `RemoteSensorDevices`, `globalStatus.Quorum` (§6) |
| `main/managementinterface.go` | Settings keys, `GET /quorum` |
| `web/plates/settings.html`, `settings.js` | Device table on the AHRS tab |
| `docs/integration/slave-nmea-display-format.md` | Several inputs, one per device; loopback caveat per device |
| `docs/hardware/` | udev rule for RB-11 by serial number |

---

## 5. Testing plan

### 5.1 Unit (`go test`, in `make check`)

- Distance: heading wrap at 0/360, down-vector angle at ±90° pitch and inverted flight.
- Threshold with the latency term; inhibits at each boundary.
- Debounce with a fake clock: 1.9 s no alert, 2.1 s alert, clear only after 5 s.
- Vote tables: 3 agree; 1 outlier per position; no majority; 4 sources with 2 vs 2; a source
  dropping out mid-miscompare (3 → 2 → back to 3).
- Capability: MAG-only, AHRS-only (with and without roll/pitch), BARO-only, AIR-only, ALL;
  the list skips entries that do not offer a function.
- Settings migration: old `RB-SERIAL` + `AttitudeSerialInDevice` load as `SERIAL:<dev>`.

### 5.2 Property and fault injection

A generator feeds three synthetic sources from one true trajectory (level, turns, loops,
rolls) with noise. Properties:

- Noise within the threshold: **no** miscompare, ever (fuzzed seeds).
- One source with a step error above threshold + margin: isolated within 2 s + one step,
  and the displayed source is never the faulty one after that.
- Two faulty sources: never isolates a good one silently (MISCOMPARE instead).

Fault catalogue, each a test case: bias step, slow drift, frozen value, noise burst, sign
flip, axis swap, 500 ms latency on one source, dropout and return, bus-corruption spikes like
the 2026-11-28 magnetometer, hangar magnetic disturbance on the ground.

### 5.3 Replay on real flights (the evidence)

Run `quorum.go` offline (`tools/quorum_replay`) over datalogs that already hold several
sources:

| Flight | Sources | Known fault the vote should catch |
|---|---|---|
| 2026-12-12 | internal, NETWORK (G5), RB-02 | NETWORK heading 60-160° wrong; RB-02 wrong 35 s after aerobatics |
| 2026-12-06 | internal, EFIS | I2C BMP frozen (leg 1) |
| 2026-11-28 | internal, EFIS | BMP reset → roll −163°; mag spikes 12:10-12:13 |
| 2026-10-25 | internal + INS prototype | Kalman pitch drift in cruise |

Report per flight: miscompares per hour (nuisance rate), detection time of each known
fault, isolations. The thresholds in §3.3 are tuned here, then fixed. Target to agree: no
nuisance miscompare in cruise, fewer than 1 per hour including aerobatics.

### 5.4 Daemon and display

- `test/integration/test_quorum.py`, after `daemon-local-run`: three pseudo-terminals
  (`socat`) as `SERIAL:` devices sending `$RBATT`/`$RBAIR` variants; checks `/status`,
  `/quorum`, alerts, and the switch through the priority list.
- `test/display/test_quorum_annunciation.py`: the miscompare and no-compare labels on the
  attitude, heading, altimeter and airspeed plates at 480×480 (round) and 1024×600.
- BIT test: power-up injected difference is detected and logged.

### 5.5 Bench and flight

- Bench: two or three real RB-11 variants on USB; unplug, replug, hub power loss, swapped
  device names; CPU before/after (§6.4).
- Flight: quorum on, annunciations **silent** (logged alerts, as gnssdiag), owner reviews
  after landing. Annunciation to the pilot only after the replay and silent flights agree.

### 5.6 Flight review from the SQLite log

Since 2026-12-24 each flight log has three tables more, written once a second
(`main/quorum.go` `logQuorum`, joined on `timestamp_id` like the others):

| Table | A row is | Columns |
|---|---|---|
| `quorum` | one function | `Function`, `State` (0 no compare, 1 OK, 2 isolated, 3 miscompare), `StateText`, `Paired`, `Voting`, `Source` (shown), `Isolated`, `MaxDiff`, `MaxRatio` (difference / limit), `PeakDiff`, `PeakRatio` (largest since the last row), `Mid`, `SelfTest`, `Steps`, `StepMicros` |
| `quorum_source` | one source of one function | `Function`, `Source`, `Status` (`VOTING`, `SETTLING`, `HELD`, `NO DATA`, `NOT COMPARED`), `InUse`, `Isolated`, `Frozen`, `Outlier`, `AgeMs`, `Roll`, `Pitch`, `Value` (as read, no offset), `Nearest`, `NearestRatio` (above 1: far from every other source) |
| `remote_sensor` | one serial device | `Device`, `Source`, `Opened`, `Offers`, `Ever`, `AgeMs`, `Sentences`, `Rejected` (bad checksum) |

A function with fewer than two sources has one row a minute and one per change. About 16 rows a
second with three sources of everything.

**Did it work?** `SelfTest` 1, `Steps` growing by 5 a second, and the time in each state:

```sql
SELECT Function, StateText, COUNT(*) AS seconds, MIN(Voting), MAX(Voting), ROUND(MAX(PeakRatio), 2) AS worst,
       MAX(StepMicros) FROM quorum WHERE Paired > 1 GROUP BY Function, StateText;
SELECT (MAX(Steps) - MIN(Steps)) * 1.0 / (COUNT(*) - 1) AS votes_per_row, MIN(SelfTest)
       FROM quorum WHERE Function = 'Baro' AND Paired > 1;   -- 5 and 1; one start of the daemon
```

**When, and who?** Every second a source was refused or alone, with what it read:

```sql
SELECT t.PreferredTime_value, s.Function, s.Source, s.Status, s.Isolated, s.Frozen, s.AgeMs,
       s.Roll, s.Pitch, s.Value, ROUND(s.NearestRatio, 1) AS off
FROM quorum_source s JOIN timestamp t ON t.id = s.timestamp_id
WHERE s.Isolated OR s.NearestRatio > 1 ORDER BY s.id;
```

**Is a link bad?** Lost sentences and gaps per device, and how long each source did not vote:

```sql
SELECT Device, MAX(Sentences), MAX(Rejected), MAX(AgeMs), SUM(NOT Opened) FROM remote_sensor GROUP BY Device;
SELECT Function, Source, Status, COUNT(*) FROM quorum_source GROUP BY Function, Source, Status;
```

**Which offset does a source need?** Settings > AHRS > Installation Offsets measures it on the
unit (`GET /quorum/offsets`, the median over level flight). By hand: the mean difference from the source to align with, in
calm level flight; put it in `Quorum_Offsets` for `s.Source` if `r.Source` is right:

```sql
SELECT s.Source, ROUND(AVG(s.Pitch - r.Pitch), 1) AS pitch, ROUND(AVG(s.Roll - r.Roll), 1) AS roll, COUNT(*)
FROM quorum_source s JOIN quorum_source r ON r.timestamp_id = s.timestamp_id AND r.Function = s.Function
WHERE s.Function = 'Horizon' AND r.Source = 'NETWORK' AND s.Source <> r.Source
  AND s.Status = 'VOTING' AND r.Status = 'VOTING' AND ABS(r.Roll) < 5 GROUP BY s.Source;
```

### 5.7 Replay with a simulated third source, and the best offsets, 2026-12-24

No recording has three sources, so `tools/quorum_replay/third.py` adds a simulated one to the nine
recorded flights: the EFIS plus noise and a wandering bias. Results in
[the tool's README](../../tools/quorum_replay/README.md) §6.

**The offsets for the test aircraft**, the median difference from the EFIS in clean cruise, every flight
counted once:

| `Quorum_Offsets` source | `Pitch` | `Roll` | `AltitudeFt` | From |
|---|---|---|---|---|
| `INTERNAL` | -3.8 (-5.0 to -2.3) | +0.1 | +70 (+46 to +92) | 10-25, 11-28 |
| `RB-SERIAL` (RB-02) | -4.8 (-5.2 to -4.2) | -1.1 | +39 (+31 to +46) | 12-12 only |

- They align the sources **with the EFIS**, not with the truth.
- With this one set, a healthy third source and no known fault, the internal horizon is isolated
  5.0 % of the time against 25.4 % without, and the RB-02 3.9 % against 16.1 %. It is as good as
  each flight's own offsets. All 65 injected faults of the third source are isolated, and no real
  source is blamed.
- Offsets taken from the **other days** give the internal horizon 5.2 %: measuring once is enough
  until the next cage or trim. The RB-02 has one day only, so this check says nothing about it.
- The ADS-B altitude estimate has no stable offset (-66, +60, +181 ft): give it none.
- What is left is in turns, where the offsets do not help: internal 14 and RB-02 19 isolations an
  hour, on 1 Hz data.

---

## 6. Showing it on the web without more CPU

### 6.1 Where the cost is today

- `/status` websocket: `json.Marshal(&globalStatus)` **once per client per second**.
- `/situation` websocket: `json.Marshal(&mySituation)` **once per client every 100 ms**. This
  is the expensive one; the quorum adds nothing to it (QRM-100).

### 6.2 What to send

1. **Summary in `globalStatus` (1 Hz, already sent):** one small struct per function:

   ```json
   "Quorum": {
     "Horizon":  {"State": 2, "Valid": 3, "Isolated": "SERIAL:/dev/rb11-a4cf12"},
     "Heading":  {"State": 1, "Valid": 2, "Isolated": ""},
     "Baro":     {"State": 0, "Valid": 1, "Isolated": ""},
     "Airspeed": {"State": 0, "Valid": 0, "Isolated": ""}
   }
   ```

   State 0 no compare, 1 OK, 2 isolated, 3 miscompare. About 250 bytes; enough for every
   annunciation on every plate. The sensors addon already reads `/status` health fields
   (StatusUpdated event), so it needs no new transport.
2. **Alerts** through the existing alert system (miscompare, isolation, BIT): they already
   reach the HMI, rbvoice and the log.
3. **Detail only on demand:** `GET /quorum` returns per-source values, ages, capabilities and
   pairwise differences. Only the diagnostics page polls it, at 1 Hz, while it is open. No new
   websocket; no cost when nobody looks.

### 6.3 Making `/status` cheaper while adding to it

Marshal `globalStatus` **once per second** into a shared byte slice and have every client
write that slice, instead of one marshal per client. With the kiosk plus a phone or two,
this saves more than the quorum struct adds. (The same trick for `/situation` is the bigger
win, separate change.)

### 6.4 Proof

On the bench RB-01 (`bench-rb01`): `pprof` CPU profile and websocket bytes/s with the kiosk
and one extra client, before and after, five minutes each. Pass: no measurable increase of
`stratuxrun` CPU; the quorum step itself under 50 µs per 5 Hz tick on the Pi 5 (benchmark in
`quorum_test.go`).

---

## 7. Order of work

1. **Per-device sources** (§2.3) with capabilities, no vote yet. Fixes "two nodes
   interleave", BARO-only feed alert, reads `$RBAIR` 5. Useful alone.
2. **`quorum.go` + unit/property tests** (§5.1, §5.2), pure code.
3. **Replay tool and tuning** on the four flights (§5.3). Thresholds fixed here.
4. **Wire into selection** (isolated = unhealthy), `/status` summary, `GET /quorum`, silent
   alerts (§6). Integration test.
5. **Silent flights**, review.
6. **Annunciations on the plates**, BIT, requirements QRM-xxx with Covers tags, FHA update.

Progress 2026-12-23 (uncommitted, `GOWORK=off make check` green, no bench, not flown):
phase 1 built (`main/remotesensor.go`, `main/quorumsettings.go`, `requirements/RB-HLR-QRM.md`,
attitude doc §14); phase 2 built (`quorum/`, 23 tests, ~7 µs per step on x86, offsets and
`GapSec` from the replay); phase 3 started (`tools/quorum_replay/`, pairs only: no recording
holds three sources).

Progress 2026-12-24: phase 4 built, `main/quorum.go`.

- The vote runs at 5 Hz in `attitudeSourceManager`; the isolated sources are unhealthy for the
  horizon, heading, barometer and airspeed selections. No switch turns it off: with fewer than
  three listed sources it never changes a source.
- `/status` `Quorum`, `GET /quorum`, silent alerts, the three log tables of §5.6, and the
  Cross-check group of the RB-01 sensors addon (`#/addons/sensors`): the comparator, each
  function, each paired source and its link.
- `Quorum_Offsets`, the installation offset per source (`/setSettings`, or Settings > AHRS >
  Installation Offsets, which can also measure it from the last flight log, `main/quorumoffsets.go`). The values for the test aircraft are in §5.7.
- The power-up self-test (QRM-080), from phase 6, because the flight review needs it.
- Three choices made while building (the first two confirmed by the owner, §8): an isolated source stays unused
  even when it is the only one left (QRM-050); the EFIS heading is logged, never compared (T5);
  the EFIS values are fresh for 2 s, by their frame counters, because the bridge posts at 1 Hz.
- `quorum/` was missing from `make check`; added.

Not done from §6: one `/status` marshal for all clients (§6.3) and the Pi 5 measurement (§6.4).
`StepMicros` in the log gives the slowest vote on the real unit. Next: bench with real RB-11s,
then phase 5, the silent flights.

RB-11 side (in `../rb-remote-sensor`, by its session): MAG-only sentence without an IMU
(PLAN 7.6), heading offset in the vector (7.7), unique USB serial for the udev rule.

---

## 8. Owner decisions, 2026-12-23

1. **The quorum may switch.** With three or more sources it isolates the wrong one and the
   priority selection moves the display off it, without the pilot.
2. **Two sources: miscompare only**, no tie-breaker. The GPS cross-check stays open (T1).
3. **Thresholds from the Garmin values, as settings** (§3.3), tuned on replay.
4. **Flight-regime inhibits: open** (T2). The owner tests in flight, then decides.
5. **Device names: the plain `/dev/...` path.** udev names are open for the future (T3).
6. **Slow-drift alert: open** (T4), same as 4.
7. **Annunciation wording from FAA references** (handbooks, ACs) where they define one;
   where they do not, from published avionics manuals, each cited. §1.5.

2026-12-24:

8. **An isolated source stays unused even when it is the only one left.**
9. **The EFIS heading is logged, never compared** (T5).
10. **Heading keeps 6° for 2 s**, not the AC 23.1311-1C §8.8.4 criteria (§1.5).

## 9. Out of scope

- Blending sources (averaging, a federated filter). The quorum selects, it does not blend.
- A horizon computed in RB-01 from RB-11 raw accel/gyro (owner decision 2026-12-19).
- Voting load factor, slip and turn rate: they follow the horizon's source.
- Changes in mag-can-bridge (`ahrs_flags`) and RB-02/RB-09 firmware, beyond the requests
  listed in §7.

## 10. Open technical points

### T1. Breaking a two-source tie

With two sources a miscompare cannot say which is wrong. Candidate references, none voting
today:

- Baro: GPS MSL altitude. Geometric and pressure altitude part with temperature (about 4 ft
  per 1000 ft per °C off ISA) and with the QNH, so only a gross difference (> 1000 ft) could
  point at one source.
- Horizon: bank from GPS turn rate and ground speed in steady coordinated turns
  (tan φ = V·ω/g), pitch from flight path angle plus a typical angle of attack. Wrong in
  slips, gusts and aerobatics; the INS prototype (goflying `ins-ahrs`) does this better.
- Heading: GPS track plus the wind estimate, only with a wind known within a few knots.

First replay numbers (2026-12-23, two-source rows only, `tools/quorum_replay/README.md`):
GPS altitude with a takeoff-fixed offset sided with the good baro in 94-100 % of fault rows;
heading vs GPS track > 30° flagged the 12-12 EFIS heading error on every row (the only check
that saw it) but is useless for small errors (crab angle); bank from turn rate is right in
steady flight, weak in aerobatics (33 right / 13 wrong).

To measure on the replays (§5.3) before anything is proposed: how often each reference would
have picked the right source on the 12-12 and 11-28 faults, and how often the wrong one.

### T2. Comparing through aerobatics and on the ground

Candidates, each a switch defaulting off until the owner's flights:

| Inhibit | Reason | Cost |
|---|---|---|
| Heading while bank > 30° | Tilt compensation errors grow with bank; §3.5 dependency | No heading check in turns |
| Heading on the ground below 30 kt | Hangar steel (Garmin note) | No check during taxi |
| Horizon beyond 3 g or below 0 g | Filters differ most under high load | No check in the manoeuvre where an IMU fails most |
| Wider limits instead of inhibits | Keeps checking with fewer nuisances | Slower detection |

The replay tool reports the nuisance rate per regime (cruise, turn, aerobatic, ground) so
the owner's flight tests have numbers to compare against.

### T3. Stable device names (udev)

`/dev/ttyACMn` follows enumeration order. Two nodes of different variants are told apart by
what they send, so a swap changes nothing for them. Two nodes of the **same** variant swap
places in the priority list after a reboot or a replug. Future fix: a udev rule matching the
ESP32-C3's USB serial number (its MAC), `SYMLINK+="rb11-%s{serial}"`, which also has to
take `303a:1001` away from the GPS rule in `debian/10-stratux.rules`. Owner's rule to write.

### T4. Slow-drift alert

A drift of 0.1°/s takes about a minute to cross 6°. Option: track each pairwise difference
with a 60 s linear fit and alert when the slope × 60 s plus the current difference passes
the threshold. The replay of the 10-25 Kalman pitch drift gives the first numbers.

### T5. The EFIS heading as a source

On the test aircraft the heading of `NETWORK` is RB-01's own magnetometer, sent to the EFIS by
mag-can-bridge and back, so it is not independent (`tools/quorum_replay/README.md`), and
RB-01 cannot tell. An EFIS with its own magnetometer would be a good third voter. If one is
fitted, this needs a setting that says so.

### T6. Fine trim of the internal attitude

**Built 2026-12-24** on the owner's request: `POST /trimAHRS`, `main/ahrstrim.go`, and the
Attitude Trim panel in the RB-01 settings (AHRS), ±0.1° and ±1° (RB-HLR-ATT-560, -570). Ground
only, no limit on the total because a tailwheel aircraft stands at 10° and more, cleared by the
next cage, logged. It changes the attitude shown, so after a trim of +x the source's
`Quorum_Offsets` pitch goes up by x too. **Take the trim from steady cruise**: on the test aircraft the
internal pitch is 1-4° below the EFIS parked and 3-6° below in cruise (§5.7), so matching the
two on the ground leaves an error in flight.

## Sources

- Garmin comparator thresholds: G1000 pilot's guide, [comparator annunciations](https://www.manualslib.com/manual/1449658/Garmin-G1000.html?page=85),
  [message advisories](https://www.manualslib.com/manual/1543167/Garmin-G1000.html?page=81),
  [G500 table](https://www.manualslib.com/manual/1598197/Garmin-G500.html?page=78).
- [FAA AC 20-181](https://www.faa.gov/documentLibrary/media/Advisory_Circular/AC_20-181.pdf)
  (AHRS approval under TSO-C201);
  [RTCA DO-334](https://standards.globalspec.com/std/1538865/rtca-do-334) (strapdown AHRS MOPS).
- The other documents: as cited in [avionics-standards-open-source.md](avionics-standards-open-source.md)
  and the [roadmap](../certification/roadmap.md) standards table, not re-read for this plan.
- Annunciation wording (§1.5), read 2026-12-23:
  [AC 23.1311-1C](https://www.faa.gov/sites/faa.gov/files/2022-11/AC23.1311-1C.pdf) §8.3, §8.8.4, §22.2, §22.7, §22.8;
  [AC 25-11B](https://www.faa.gov/documentLibrary/media/Advisory_Circular/AC_25-11B.pdf) §4.2, §4.6, §6.2.1.7, §6.5.2;
  [AC 20-181](https://www.faa.gov/documentLibrary/media/Advisory_Circular/AC_20-181.pdf) §5.1.5;
  [AC 23.1309-1E](https://www.faa.gov/documentLibrary/media/Advisory_Circular/AC_23_1309-1E.pdf) (no comparator wording);
  [FAA-H-8083-6 Advanced Avionics Handbook](https://www.govinfo.gov/content/pkg/GOVPUB-TD4-PURL-gpo46261/pdf/GOVPUB-TD4-PURL-gpo46261.pdf) p. 2-4, Figure 2-8 (GovInfo copy);
  [FAA-H-8083-15B Instrument Flying Handbook](https://www.faa.gov/sites/faa.gov/files/pilots/FAA-H-8083-15B.pdf);
  [Garmin AXIS Pilot's Guide, AHRS Alerts](https://www8.garmin.com/manuals/webhelp/GUID-7317DC85-4516-4684-BBAF-FD7BE84D5E86/EN-US/GUID-54E0B6F9-0E09-40D1-8DD3-E83286F739D8.html) (190-03123-01 Rev B);
  [G1000 comparator annunciations](https://www.manualslib.com/manual/1449658/Garmin-G1000.html?page=85).
  Not read: FAA-H-8083-25 PHAK, FAA-H-8083-3 AFH, the TSOs.
