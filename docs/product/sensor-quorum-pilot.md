# Sensor cross-check and backup sources (pilot features)

Written for RB-01 owners and pilots: text for the website and the source for the Pilot's
Manual (`../rb-manuals/RB-01/A-pilot-manual`, chapters 5, 11, 12 and appendix A), where the
rb-manuals session merges it. Design and references: [../tech-debt/sensor-quorum.md](../tech-debt/sensor-quorum.md).

> [!IMPORTANT]
> **Status, 2026-12-24: built, not released.** The cross-check and the removal of a wrong
> source work in the software but have not been on the bench with real RB-11 units nor flown.
> The instruments do not show the labels yet: a difference is a silent entry in the Alerts
> page and a line in Addons, Sensors. Labels, thresholds and settings below can change before
> release. Do not put this text in a released manual until the feature ships.

| Part | Status |
|---|---|
| Backup when a source **stops** (internal, CAN EFIS, one RB-02/RB-11 on USB) | Available today (Settings → AHRS, attitude source priority) |
| Each RB-11 as its own source, chosen by its `/dev` device | Built, not flown |
| Cross-check, shown in Addons, Sensors and in the flight log | Built, not flown |
| Cross-check labels on the instruments: `MISCOMP`, `NO COMP`, `ON <source>` | Planned |
| Automatic removal of a wrong source (three or more sources) | Built, not flown |
| Adjustable thresholds | Built, not flown |
| Comparator self-test at start-up (`COMP FAIL`) | Built, not flown |

---

## Website summary

**Sensor cross-check.** RB-01 can take attitude, heading, altitude and airspeed from more
than one place: its own sensors, a CAN EFIS, and small RB-11 remote sensor units on USB.
It compares them all the time.

- **Two sources:** if they disagree, RB-01 tells you (`MISCOMP`). It does not guess which
  one is right.
- **Three or more:** when one source disagrees with all the others, RB-01 stops using it
  and shows which source it uses instead (`ON ACM2`).
- **Pick your backups:** plug in an RB-11 and it shows up as a backup for exactly what it
  measures: a magnetometer, a barometer, an AHRS, an airspeed sensor, or all of them.
- **Familiar words:** the labels are the ones used on certified glass cockpits (`MISCOMP`,
  `NO COMP`), in amber and white.

RB-01 is supplementary VFR equipment. The cross-check helps you notice a wrong sensor
sooner. It does not replace the aircraft's required instruments.

---

## 1. What the cross-check does

RB-01 shows each instrument from one **source**, the first working one in your priority
list. With the cross-check, RB-01 also compares every other working source for the same
instrument:

| Instrument | Compared | Default limit |
|---|---|---|
| Attitude | pitch and roll | 5° pitch, 6° roll |
| Heading | magnetic heading | 6° (see 4) |
| Altimeter | pressure altitude | 200 ft |
| Airspeed | indicated airspeed | 10 kt, not compared below 35 kt |

A difference must last 2 seconds before RB-01 reports it, and it clears after 5 seconds of
agreement. Short differences in fast manoeuvres are not reported.

What RB-01 does with the result depends on how many sources work at that moment:

| Working sources | What RB-01 can do |
|---|---|
| 1 | Nothing to compare. `NO COMP` (if you set up a second source and it is missing) |
| 2 | Tell you when they disagree: `MISCOMP`. It **cannot** tell which one is wrong, so it keeps showing the source at the top of your list |
| 3 or more | Find the one that disagrees with all the others, stop using it, and switch to the next source in your list: `ON <source>`. If no majority agrees, `MISCOMP` |

The value on the display is always the value of one real source. RB-01 never shows an
average.

## 2. Installations

| Installation | Sources | What you get |
|---|---|---|
| **A** RB-01 alone (internal AHRS, magnetometer, barometer) | 1 per instrument | Backup when nothing else is fitted: none. No cross-check. The internal sensors share one bus and one power supply, so they count as **one** source |
| **B** RB-01 + CAN EFIS (through the CAN bridge) | 2 for attitude, heading, altitude | Backup when one stops. `MISCOMP` when they disagree |
| **C** RB-01 (+ CAN EFIS) + RB-11 units | 3 or more where units overlap | Backup, `MISCOMP`, and automatic removal of a wrong source |

RB-11 units and what each one adds:

| RB-11 unit | Measures | Backup and cross-check for |
|---|---|---|
| MAG | magnetic field | Heading |
| AHRS | attitude, G, turn rate | Attitude (needs a GPS fix for pitch and roll), G-meter, turn rate |
| BARO | static pressure | Altimeter, vertical speed |
| AIR | airspeed (pitot), outside air temperature | Airspeed |
| ALL | AHRS + magnetometer + barometer | Attitude, heading, altimeter |

An ALL unit counts as one source for each instrument. Its sensors share one power supply and
one cable, so if the unit fails, all its instruments go together.

## 3. Adding an RB-11 and choosing it as backup

1. Connect the RB-11 to a USB port of RB-01. It appears as a device such as `/dev/ttyACM2`.
2. Open **Settings → AHRS**. The table of sources lists each device with what it sends now:
   attitude, G and turn, heading, barometer, airspeed. A unit shows only what it is sending at
   that moment. An AHRS unit without a GPS fix shows no attitude until it has one.
3. Put the sources in the order you want in the priority list. For each instrument RB-01
   uses the first working source that measures it, and skips the ones that do not. One list
   serves attitude, heading, altimeter and airspeed.
4. Check on the ground that each instrument shows the source you expect and no `MISCOMP`
   (away from hangar steel, which disturbs magnetometers).

> [!NOTE]
> The device name comes from the order in which the units are found. If two units **of the
> same kind** are fitted, they can swap names after a restart or after unplugging one. Check
> the order in Settings → AHRS after any change to the USB wiring. Units of different kinds
> are told apart by what they send.

## 4. Annunciations

Labels follow the words used on certified glass cockpits. On the 480×480 round display the
instrument shows the short form inside its own dial. The *Alerts* page shows the full text.

| Label (short form) | Colour / alert | Meaning | Action |
|---|---|---|---|
| `ATT MISCOMP` (`MISCOMP` in the attitude dial) | amber, `warning` | Two attitude sources disagree, or no majority agrees | Cross-check with the approved instruments and the outside view. Disregard RB-01 attitude if in doubt. Report after landing |
| `HDG MISCOMP` (`MISCOMP` in the heading dial) | amber, `warning` | Heading sources disagree | Use the approved compass. Change the heading source if one is clearly wrong (section 5.5). Steel structures on the ground can cause it |
| `ALT MISCOMP` (`MISCOMP` in the altimeter) | amber, `warning` | Altitude sources disagree | Use the approved altimeter |
| `IAS MISCOMP` (`MISCOMP` in the airspeed dial) | amber, `warning` | Airspeed sources disagree | Use the approved airspeed indicator |
| `ATT NO COMP`, `HDG NO COMP`, `ALT NO COMP`, `IAS NO COMP` (`NO COMP`) | white, `info` | Only one working source: nothing to compare with | The instrument still works, unchecked. Cross-check with the approved instruments more often |
| `ON <source>` e.g. `ON ACM2`, `ON CAN`, `ON INT` | amber, `warning` | A source disagreed with all others and is no longer used. The alert says which: `<source> <instrument> DISAGREES - NOT USED` | Continue, cross-checking. Report the source after landing |
| `COMP FAIL` | amber, `warning` | The cross-check failed its start-up test. Differences will **not** be reported | Fly without the cross-check. Report after landing |
| Red cross, `ATTITUDE FAIL` (unchanged) | red | No working source | Chapter 12, as today |

Source short names: `INT` internal sensors, `CAN` the CAN EFIS, `ACM2` the RB-11 on
`/dev/ttyACM2`.

## 5. Settings

Adjustable in Settings → AHRS. A missing or zero value means the default.

| Setting | Default | What it changes |
|---|---|---|
| `Quorum_PitchDeg` | 5° | Attitude limit, pitch |
| `Quorum_RollDeg` | 6° | Attitude limit, roll |
| `Quorum_HeadingDeg` | 6° | Heading limit |
| `Quorum_AltitudeFt` | 200 ft | Altitude limit |
| `Quorum_AirspeedKt` | 10 kt | Airspeed limit |
| `Quorum_AirspeedMinKt` | 35 kt | Below this on both sources airspeed is not compared |
| `Quorum_SetSec` | 2 s | How long a difference lasts before it is reported |
| `Quorum_ClearSec` | 5 s | How long the sources must agree before the report clears |

Open in the design, to be decided after test flights: a heading limit that grows with bank
and waits longer, as the FAA guidance for heading comparators describes (6° plus half the
bank, alert after 60 s); whether the cross-check pauses in aerobatic manoeuvres; a warning
for a slow drift that stays under the limit.

> [!CAUTION]
> Wider limits mean fewer nuisance reports and later detection. Do not widen them to silence
> a `MISCOMP` you have not explained.

## 6. Limitations

- RB-01 is supplementary equipment for day and night VFR. The approved instruments remain
  the reference (chapter 2).
- With **two** sources RB-01 cannot say which one is wrong. Only the pilot can decide.
- Errors that hit every source the same way are **not** detected: a blocked static port
  (all barometers), the aircraft's own magnetic field (all magnetometers), a wrong
  installation angle copied to every unit.
- A slow drift can stay under the limit for a long time before it is reported.
- A MAG unit uses RB-01's attitude to work out its heading. In a turn, a wrong RB-01 attitude
  makes the MAG heading wrong too.
- No cross-check during the first 30 seconds after a source starts.
- Sources on the same USB hub or the same power supply can fail together.
- Device names can swap after a restart or a replug for two units of the same kind (3).
- Aerobatics: not evaluated, as for the attitude indicator (2.1).
