# Our attitude against SAE AS396B (TSO-C4c, ETSO-C4c)

Written 2026-12-30. AS396B (1958) is the standard for bank and pitch instruments that FAA TSO-C4c and
ETSO-C4c name, and its text is printed in TSO-C4c. It was written for a gyroscope, with no computer or GPS.
This page compares RB-01 with it. It is **no compliance statement**: RB-01 is not built, tested or approved to it.

**How:** by simulation, with the attitude engine of the release (the Simple AHRS), the board mounting of the test
aircraft and **perfect sensors** (`main/as396b_test.go`), and the real attitude page in a browser
(`test/display/test_pitch_ladder.py`). A limit missed here is missed in the aircraft too. A limit met here must still be
shown with the unit: noise, gyro drift, vibration and temperature are not in it.

## Result

| § | Item | Limit | RB-01, simulated | |
|---|---|---|---|---|
| 4.5 | Error from a coordinated turn of 180° in 1 minute at 156 kt (23° of bank) | 3° | **0.7°** rolling in and out, 0.2° in the turn, **with a GPS fix** | met with a fix |
| 4.5 | The same with no GPS fix | 3° | The horizon levels in the turn: 23°: the error grows to the bank angle (RB-HLR-ATT-350, open; FHA-ATT-2). Without a fix the attitude outputs are marked not current (RB-HLR-ATT-210) | **not met** |
| 4.1 | Operable after 360° in bank and in pitch | no figure | After a roll 0.9° from 10 s on. After a loop up to 27° in the first 5 s, 3.5° from 10 s on, 0.1° from 30 s on | met, but see below |
| 4.3.1 | Range shown | ±25° pitch, ±100° bank | Both shown. Together: 25° of pitch at 60° of bank, 10° at 150° | met |
| 4.2 | Bank and pitch shown in their true relation to the horizon | – | Within 0.3° up to 150° of bank. Too small in a bank until 2026-12-30, see below | met |
| 4.3.2 | Bank marks at 30° | – | 10, 20, 30, 45 and 60° | met |
| 6.2 | After 30 minutes of swinging ±7.5° about each axis | 1° | 0.13° at once, 0.0° after 5 s | met |
| 6.3 | 180° of azimuth in 10 s on a level table | below 1° | 0.0° | met |
| 6.1 | Ready after power on | 3 minutes | Not measured on a unit | open |
| 4.4, 4.6 | Supply ±15 %; not enough power is shown in a positive way | – | No aircraft supply is designed yet. A unit with no power is dark | open |
| 4.7 | No caging by accident | – | Caging is done in the settings; in flight it is not prevented here (not examined) | open |
| 3.3.1, 7.1, 7.2 | Works from −30 to +50 °C (heated area) | – | The Pi 5 starts at 0 °C ([platform-assessment.md](hardware/platform-assessment.md)) | **not met** |
| 3.3.2–3.5, 6.4, 7.3–7.6 | Humidity, vibration, altitude, interference, insulation, magnetic effect | – | Laboratory work, roadmap Step 8 | open |

## What the comparison found

### 1. In a bank the attitude page showed too little pitch (corrected 2026-12-30, issue #387)

The horizon, the pitch ladder and the flight path marker were moved down the screen by the pitch, and not at right angles to the horizon. So they read
pitch × cos(bank) at the aircraft symbol. Measured in the browser, before and after the correction:

| Pitch | Bank | Before | Now |
|---|---|---|---|
| 10° | 0° | 10.0° | 10.0° |
| 10° | 30° | 8.7° | 10.0° |
| 10° | 45° | 7.1° | 10.0° |
| 10° | 60° | 5.0° | 10.0° |
| 25° | 60° | 12.5° | 25.0° |
| 10° | 90° | 0.0° | 10.0° |
| 10° | 150° | −8.7° | 10.0° |

It touched FHA-ATT-2, RB-SYS-ATT-030 (1° up to 45° of bank) and RB-HLR-ATT-550. The published numbers (`/situation`, GDL90, `$RBATT`) were always right.
Checked in the browser, not on a unit or in flight. Releases before the correction have the fault.

### 2. The turn limit depends on the GPS

Known: RB-HLR-ATT-350, which is open. The instrument of 1958 needed no GPS. Where a standard "equivalent to ETSO-C4c" is asked for, this is the
first question.

### 3. After a loop the horizon needs up to 30 s

Within the standard, which gives no time. The limitation for aerobatics (RB-SYS-ATT-030) stays.

RB-02 and RB-11 have their own attitude engine and need the same comparison in their repositories.
