# RB-02 magnetic compass: port plan

**Status:** plan written 2026-12-13, **built in rb-esp** (RB-02 firmware, rb-esp #146 and #148,
committed from 2026-12-13); its `docs/compass-calibration.md` lists what is not verified on hardware. This file and the fixtures in [`rb02-compass-port/`](rb02-compass-port/) were the
brief for that work. Chip choice: [supported-sensor-chips.md](../hardware/supported-sensor-chips.md)
(roastbeef).

Related rb-esp plans: `docs/tech-debt/rb02-rbatt-yaw-reference.md` (a referenced heading
in `$RBATT`) and `docs/tech-debt/rb02-gps-track-yaw-aiding.md` (GPS track learns the gyro
yaw bias). A magnetometer gives the first one a real heading source. This plan does not
put the magnetometer inside the Madgwick filter. It computes a separate tilt-compensated
heading, as RB-01 does.

## Goal

The RB-02 gets a magnetic heading from an external I2C magnetometer. The TRK screen lets
the pilot choose between **MAG**, **TRK** (GPS track) and **GYR** (directional gyro) by
tapping the middle. Settings get a compass section with a calibration button and
diagnostic numbers. All the logic is tested on the host from RB-01 flight recordings,
without hardware.

## Chip

| | Chip | Address | Chip ID | Why |
|---|---|---|---|---|
| **First choice** | MEMSIC **MMC5883MA** | `0x30` | `0x0C` in reg `0x2F` | AMR with SET/RESET (offset and temperature drift cancelled). ★4 in roastbeef |
| **Second (proven)** | QST **QMC5883P** (newer GY-271) | `0x2C` | `0x80` in reg `0x00` | The only magnetometer flown in RB: the test aircraft ±3-4° once calibrated in flight. ★3 |

Neither address clashes with the RB-02 bus: QMI8658 `0x6A/0x6B`, BMP280 `0x76/0x77`,
AXP2101 `0x34`, TCA9554 `0x20`, CH32V003 `0x24`, SC16IS750 `0x4D`, MS4525DO `0x28`, touch
controllers. The roastbeef Go drivers are the reference for register sequences:
`sensors/mag_mmc5883ma.go` (scripted bus only, never on hardware) and
`sensors/mag_qmc5883.go`. More chips (BMM150 `0x10-0x13`, QMC5883L `0x0D`) can be added later as
more driver files, with no change to the core.

**Placement.** The chip goes on its own breakout, on a short cable (tens of cm), away from
the display backlight, panel steel and avionics wiring. A long plain-I2C run is fragile.
On the test aircraft an I2C hang took the IMU and the barometer down together (2026-11-28,
2026-12-06), so a magnetometer that does not answer must never block the bus the QMI8658
uses: bounded timeouts, and give up after N failures.

## 1. TRK screen: MAG / TRK / GYR

Today (`main/RB/RB02.c`, `case RB02_TAB_TRK`) the card shows GPS track when
`Operative_GPS` and speed > 5 km/h, otherwise the gyro. The label reads "GPS TRACK" or
"GYRO". N/S taps move `AttitudeYawCorrection` by ±10°. The centre tap opens
`lv_att_reset_msgbox()`.

New behaviour:

- **Centre tap cycles the source:** MAG → TRK → GYR → MAG. The knob press on NONTOUCH
  builds maps to the centre, so it gets the same behaviour.
- **Label** in the existing `Screen_Track_TrackSource`: `MAG`, `GPS TRACK`, `GYRO`.
- **MAG:** the tilt-compensated magnetic heading from the compass core. With no chip, or
  no calibration, or a heading that is not valid at the moment, the number shows `---`
  and the label shows the reason, for example `MAG NO CHIP`, `MAG NOT CAL`, `MAG INVALID`.
  The card does not move.
- **TRK:** GPS track, as today, while GPS is valid and speed > 5 km/h. Otherwise `---`
  with `GPS TRACK NO FIX` or `GPS TRACK SLOW`. No automatic fall-back to the gyro: the
  pilot chose TRK.
- **GYR:** the directional gyro, `-AttitudeYaw + AttitudeYawCorrection`. When GYR is
  entered, the correction is set so that the card **continues from the value shown
  last**, with no jump. N/S ±10° stays, and only acts in GYR.
- The selection is **stored in NVS** and restored at boot. Default: MAG if a chip was
  detected at boot, otherwise TRK.
- **Open point for the owner:** the centre tap opens the attitude reset dialog today. It
  moves (long press on the centre? or attitude screen only?).
- Note: TRK is true and MAG is magnetic. The RB-02 has no variation model, so the two
  differ by the local variation (+3.8° at LIRZ). The labels say which one is shown.

The screen logic (source state machine, label text, the no-jump rule for GYR) lives in a
pure function in a new file (for example `main/RB/RB02_HeadingSource.c`), so the host
tests can drive it without LVGL.

## 2. Chip-agnostic code, one file per chip

```
main/Magnetometer/
  RB_Mag.h              interface: rb_mag_driver_t { name, addr, probe(), init(), read(µT x,y,z), sample_hz }
  RB_MagRegistry.c      list of drivers, probe order, chosen driver at boot
  mag_mmc5883ma.c       MMC5883MA only (SET/RESET every N samples)
  mag_qmc5883p.c        QMC5883P only
main/RB/RB02_Compass.c  core: calibration apply, axis mapping, tilt compensation,
                        sample gate, smoothing, heading valid flag. No I2C, no LVGL.
```

- A driver knows only its chip: probe by chip ID (read-only, no writes before the ID
  matches), init, read in **µT in the chip's own frame**. Every driver returns the same
  units and the same frame convention. Adding a chip means adding one file and one
  registry line.
- The core works only on µT vectors, so it compiles on the host unchanged.
- I2C goes through the existing `I2C_Read`/`I2C_Write` (`main/I2C_Driver/`), with a short
  timeout. After a number of consecutive read failures the driver is marked lost and
  probed again every few seconds, and the heading goes invalid.
- Read rate 20-50 Hz from the existing attitude loop (`Driver_Attitude_Loop`), or from its
  own task if the bus timing needs it. Measure on the bench.
- Build switch `RB_ENABLE_MAG` in the BuildMachine templates that have TRK (start with
  `RB-02-*-GPS-2.8` and `*-TRK-2.8`).

### Heading maths (port of roastbeef `common/magnetometer.go`)

1. Calibrate: `c = (raw - offset) / scale` per axis (hard iron, diagonal soft iron),
   then normalise to unit length.
2. Rotate into the aircraft body frame with a 3×3 mounting matrix (chip frame to body
   frame, FRD: X forward, Y right wing, Z down).
3. Tilt compensation with the RB-02 pitch and roll (nose up +, right wing down +):
   `fwd = x cosθ + y sinθ sinφ + z sinθ cosφ`, `right = y cosφ - z sinφ`,
   `heading = atan2(-right, fwd)`, plus the heading offset, normalised to 0-360.
   The minus sign matters: without it east and west swap (a bug RB-01 had).
4. Smoothing: exponential on the shortest angular difference.

### Sample gate (port of roastbeef `main/maggate.go`, RB-HLR-ATT-310/312/314)

- Stuck axis: one axis unchanged for 60 new samples, or the whole vector frozen for 40
  reads → invalid.
- Magnitude outside 0.5-1.5× its 30 s mean (the calibrated magnitude once calibrated) →
  sample dropped. Re-seed after 200 drops.
- A dropped sample holds the last heading. Too many in a row → heading invalid.

## 3. Calibration instructions (to write in the rb-esp manual)

What RB-01 learned on the test aircraft (roastbeef memory, 2026-10-25):
- **Min/max in flight fails.** Normal turns never reach the X/Y extremes at 59° dip, so the
  centres were 50-70 mG off and the heading 23-35° wrong.
- **A ground circle fails.** A field from something on board (about 20 µT toward the
  right wing, present only when parked) put a ground calibration 24 ± 11° off in flight.
- **A least-squares fit on in-flight data works:** within ±3-5° at every heading.

So the RB-02 calibration is an **in-flight fit, not min/max**:

1. Fly in smooth air, VMC, with the autopilot off. Leave the radios, the transponder and
   the electrical load in their normal cruise state.
2. Settings → Compass → **CALIBRATE**. The RB-02 starts collecting (it shows coverage %
   and a sample count).
3. Fly a full 360° turn left at about 30° bank, then a full 360° turn right at 30° bank.
   Add gentle pitch changes (±10°) during the turns.
4. When coverage reaches the threshold (say 80 % of heading sectors, both bank
   directions), the RB-02 fits offset and scale (6-parameter axis-aligned ellipsoid,
   least squares) and shows the fit residual. Too high a residual → **REJECT**, and the
   old calibration stays.
5. **Accept** stores the result in NVS. Cancel keeps the old one.
6. **Heading offset:** in straight level flight in calm wind, **ALIGN TO GPS** sets the
   offset so that MAG = GPS track − variation (the variation is typed in once, as a
   setting). Or set it by hand against a known runway heading.
7. Never calibrate parked or taxiing.

Mounting: the board orientation relative to the aircraft is chosen from the 24 right-angle
orientations ("chip X points: fwd/aft/left/right/up/down", then "chip Z points…"). That is
enough for a breakout on a bracket. A finer alignment comes out in the heading offset.

## 4. Settings: Compass section

On the setup screen (`main/RB/RB02_Setup.c`), only with `RB_ENABLE_MAG`:

- **Chip:** name and address (`MMC5883MA @0x30`), or `NO CHIP`; read errors since boot.
- **Raw field:** x, y, z in µT (chip frame), and |B| in µT. About 46 µT is expected in
  Italy: a much lower or higher value means a wrong scale or a nearby magnet.
- **Calibration:** offsets x/y/z, scales x/y/z, fit residual %, date of the calibration
  (or `NOT CALIBRATED`).
- **Heading:** MAG heading now, pitch/roll used, gate drops (count), valid/invalid.
- **Buttons:** CALIBRATE (step 3), ALIGN TO GPS, RESET CALIBRATION, MOUNTING (the 24
  orientations), offset +1/−1.
- The numbers update at 2-5 Hz while the section is open.

## 5. Test data from RB-01 (no hardware needed)

[`rb02-compass-port/fixtures/`](rb02-compass-port/fixtures/) holds three test aircraft flights.
Columns:

| Column | Meaning |
|---|---|
| `t_utc` | GPS time, 1 Hz |
| `pitch_deg`, `roll_deg` | RB-01 AHRS (nose up +, right wing down +). RB pitch reads about 4° low in cruise (known test aircraft quirk) |
| `mx`, `my`, `mz` | QMC5883P (GY-85) in the **chip frame**, smoothed by a 7/8 EWMA at 20 Hz, about mG (|B| ≈ 470 = 47 µT) |
| `rb01_heading_deg` | magnetic heading the pilot saw (smoothed, computed from unsmoothed samples) |
| `gps_track_true_deg`, `gs_kt` | GPS |
| `turn_rate_dps`, `g_load` | RB-01 AHRS; `3276.70` = invalid |
| `ref_heading_deg` | **golden value**: roastbeef `common.HeadingFromMagQ` run on this row's `mx,my,mz,pitch,roll` with the calibration below, no smoothing |

Calibration for all three files (test aircraft calibration "A", live since 2026-10-25):

- Envelope: X [−487, 349], Y [−310, 683], Z [−637, 377] → offset = (min+max)/2,
  scale = (max−min)/2.
- Offset: −4°.
- Chip → body, already combined with the RB-01 cage:
  `body_FRD = diag(1, −1, −1) · R · c`, with
  ```
  R = [ 0.048448, -0.955330,  0.291543 ]
      [ 0.997775,  0.032908, -0.057976 ]
      [ 0.045792,  0.293704,  0.954799 ]
  ```
  (from `MagAxisMapping` rows and `SensorQuaternion` in `test-data/20261114/stratux.conf`).

| File | Rows | What is in it | Level cruise ref vs (track − 3.8°) |
|---|---|---|---|
| `mag_20261114_leg1.csv` | 980 | 10:40-10:56Z, E/SE, turns | −7.9 ± 5.0° (wind crab included) |
| `mag_20261114_leg2.csv` | 663 | 12:08-12:19Z, NW cruise | −0.4 ± 5.2° |
| `mag_20261128_flight.csv` | 1806 | 11:51-12:21Z, includes **I2C bus corruption 12:10-12:13**: one-second heading jumps of ±27-43° in level flight (12:10:23, 12:10:50-54, 12:11:23-24, 12:11:56, 12:12:24, 12:13:24-25; rb-esp counted 25 corrupted rows). **From 12:13:25.68Z to the end (467 rows) mag and attitude are frozen**: the bus hung for good | −6.4 ± 21° (the spikes) |

The track comparison includes wind crab: it is a plausibility check, not a truth.
`extract_mag_fixture.py` (sqlite → CSV) and `ref_heading.go.txt` (the golden column) are
there to make more fixtures.

### Host tests to write (rb-esp `test/host`, Unity, new `test_compass`)

1. **Algorithm golden:** for every row, the core with the calibration above gives
   `ref_heading_deg` within 0.1° (float vs double).
2. **East-west:** a synthetic field for each of N/E/S/W gives 0/90/180/270 (catches the
   atan2 sign).
3. **Calibration fit:** feed one file with an offset added (for example +80 mG on X) and a
   wrong starting calibration; the fit recovers the offsets within a few counts, and level
   cruise vs track stays within the table values ± 2°.
4. **Gate:** on `mag_20261128_flight.csv` with a sample-level replay, the 12:10-12:13
   spikes do not move the smoothed heading more than X°. Decide X from the data. The
   fixture is 1 Hz EWMA output, so a test may need to inject the raw spikes itself.
5. **Stuck/frozen:** a synthetic frozen vector and a stuck axis → invalid after 40/60
   samples.
6. **TRK screen state machine:** centre tap cycles MAG→TRK→GYR, no chip shows `---` and
   the reason, entering GYR does not jump the card, the choice round-trips through
   (fake) NVS.
7. **Driver parsing:** each chip file on a fake I2C (scripted register reads, as
   `test/host/sim/fake_qmi8658.c`): probe by ID, byte order, sign, µT scaling, SET/RESET
   on the MMC5883MA.

## Out of scope

- The magnetometer in the Madgwick filter (9-axis). Later, after the heading is proven in
  flight.
- Sending MAG heading in `$RBATT` field 3 to RB-01: decide with
  `rb02-rbatt-yaw-reference.md` once MAG is flown.
- Variation model on the RB-02.
- Hardware run and flight: the owner does it.
