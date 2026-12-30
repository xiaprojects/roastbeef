# Sensor chip support: evaluation of the received list and plan

What is supported now, with chip IDs and addresses, is in
[supported-sensor-chips.md](../hardware/supported-sensor-chips.md). The owner's decisions
are at the end.

## Build status (2026-12-09, #215)

Phases 1 to 3 are built. The new drivers are tested on scripted I²C buses against the
datasheets' worked examples where there is one (MS5611, BMP180, AN520 CRC); none has run
on real hardware. `GOWORK=off make check` is green.

| Chip / board | Status | Where |
|---|---|---|
| MS5611, GY-63 | built | `sensors/ms5611.go`, detected last in `initPressureSensor` |
| BMI160 | built | BMX160 driver accepts chip ID `0xD1` |
| BMI270 | `0x69` added | `NewBMI270At` |
| BMI088, BMI055 | built | `sensors/bmi08x.go` |
| BMM150 | built, standalone and in the BMX160 | `sensors/bmm150/` (compensation), `sensors/mag_bmm150.go`; the BMX160 read path was a stub, now reads and compensates |
| ICM-42688-P | built | `sensors/icm42688.go` |
| QMI8658A / QMI8658C (not on the list) | built 2026-12-19 from the datasheets, scripted bus only; not run on hardware | `sensors/qmi8658.go` |
| LSM6DSO, LIS3MDL, LPS22DF (not on the list; the Pololu AltIMU-10 v6 set) | built 2026-12-23 from the datasheets, scripted bus only; not run on hardware. LSM6DSO32 reads half the acceleration and cannot be told apart | `sensors/lsm6dso.go`, `sensors/mag_lis3mdl.go`, `sensors/lps22df.go` |
| BMP085 | built (also BMP180) | `sensors/bmp180.go` |
| BMP388/390 at `0x77` (not on the list) | fixed: opened at the address that answered | `NewBMP388At` |
| GY-85 | magnetometer optional; identifies all chips before writing | `sensors/gy85.go` |
| ITG3205 + ADXL345 on separate boards | built through the GY-85 driver, ITG at `0x68`/`0x69`, ADXL345 at `0x53`/`0x1D` | `sensors/gy85.go` |
| QMC5883L, MMC5883MA (and HMC5883L, QMC5883P) | built, paired with any IMU without a magnetometer | `sensors/mag*.go`, `sensors/composite.go` |
| ICM-20948 | gyro and accelerometer unchanged (already supported). Magnetometer (AK09916) read, in µT, from the first release with the new goflying drivers (xiaprojects/goflying#13, after goflying v1.2.2); earlier drivers left it off. Not yet checked on hardware | `sensors/icm20948.go` |
| MPU-9250 / 9255 magnetometer (AK8963) | in µT on the accelerometer's axes from the same release; needs the identity mapping and a new calibration ([sensors.md](../hardware/sensors.md#known-board-orientations)). Not yet checked on hardware | `sensors/mpu9250.go` |
| BME680 | unchanged; BME280 humidity now used too | `sensors/bmp280.go`, `main/humidity.go` |
| ENS160 | unchanged (already supported) | – |
| GY-45, MMA8451, ADXL345 without a gyro | **postponed** | see below |
| ICM-20948 / MPU family at `0x69` | built 2026-12-10 on goflying v1.2.1 (`NewMPU9250At`, `NewICM20948At`); `detectIMU` no longer refuses them; not run on hardware | `sensors/mpu9250.go`, `sensors/icm20948.go`, `main/sensors.go` |
| BHI260 | skipped (owner) | – |

**Postponed: accelerometer-only chips.** Without a gyro there is no attitude, and the
daemon has no mode that runs the G-meter while flagging the attitude invalid. Feeding a
zero gyro into the AHRS would draw a level horizon in a coordinated turn. That would be
an invalid quantity shown as a measurement (RB-SYS-ATT-060). Supporting them needs a
G-meter-only path in `sensorAttitudeSender`, which is a design change for the owner to
decide on.

**Seen while building, fixed the same day:** the per-axis 5 µT deadband of
`magSampleUsable` dropped 26 % of headings in level flight for the drivers that report µT.
It is replaced by `main/maggate.go`: a sample that is not a field, a stuck axis or frozen
sample, and a spike in the field magnitude are rejected (RB-HLR-ATT-310, -312, -314).

## Summary of the evaluation

| # | Chip / board | Kind | Status before the build | Why / what is missing | Plan phase | Effort |
|---|---|---|---|---|---|---|
| 1 | **MS5611** | baro | ❌ not supported | No driver. Sits at `0x76`/`0x77` like the Bosch baros, but has commands and no chip ID: the Bosch probe passes it by and the BMP280 driver refuses it | 2 | M |
| 2 | **GY-63** | baro board (MS5611) | ❌ not supported | Same as MS5611 | 2 | (with 1) |
| 3 | **BMI160** | gyro + accel | ❌ not supported | The BMX160 driver uses the BMI160 register map but accepts only chip ID `0xD8`. A BMI160 answers `0xD1` | 1 | S |
| 4 | **BMI270** | gyro + accel | ✅ supported | `0x68` only, no magnetometer | 1 (add `0x69`) | XS |
| 5 | **BMI088** | gyro + accel, two dies | ❌ not supported | Gyro answers `0x0F` at `0x68`/`0x69`, accel `0x1E` at `0x18`/`0x19`; neither is probed | 2 | M |
| 6 | **BMM150** | magnetometer | ❌ standalone / ⚠️ in BMX160 | No standalone driver and no way to pair a separate magnetometer with an IMU. Inside the BMX160 it is turned off (`enableMag=false`) | 1 (BMX160), 3 | S / M |
| 7 | **ICM-42688-P** | gyro + accel | ❌ not supported | WHO_AM_I `0x47` in reg `0x75` is not in the MPU list, so the log says "Could not identify IMU" | 2 | M |
| 8 | **BMP085** | baro | ❌ not supported | Chip ID `0x55` at `0x77`; the goflying BMP280 driver refuses it. A BMP085/BMP180 driver already exists in the embd dependency (`embd/sensor/bmp180`), used only by `test/bmp180_read.go` | 1 | S |
| 9 | **GY-85** | 9-axis board | ⚠️ partly supported | Supported only with a **QMC5883P** magnetometer at `0x2C`. Boards with an HMC5883L (`0x1E`) or QMC5883L (`0x0D`) do not start at all, gyro included | 1, 3 | S |
| 10 | **GY-45** | accel board (MMA8452Q) | ❌ not supported | Accelerometer only, no gyro: it cannot provide attitude | 4 (G-meter only) or out | S |
| 11 | **ITG3205** | gyro | ⚠️ only inside GY-85 | On its own it is taken for a GY-85 (ID `0x69`) and fails when the ADXL345 and magnetometer are missing | 3 | S |
| 12 | **ADXL345** | accel | ⚠️ only inside GY-85 | Accelerometer only. Same address as the ENS160 default (`0x53`): the two cannot share a bus unless the ENS160 is moved to `0x52` | 3 (with ITG3205) | S |
| 13 | **MMA8451** | accel | ❌ not supported | Accelerometer only, no gyro | 4 (G-meter only) or out | S |
| 14 | **QMC5883L** | magnetometer | ❌ not supported | The GY-85 driver expects the QMC5883P; the L has another address (`0x0D`) and register map | 3 | S |
| 15 | **MMC5883MA** | magnetometer | ❌ not supported | No driver (`0x30`, product ID `0x0C` in reg `0x2F`); needs SET/RESET handling | 3 | M |
| 16 | **BMI055** | gyro + accel, two dies | ❌ not supported | Same gyro as the BMI088 (`0x0F`); accel answers `0xFA` at `0x18`/`0x19` | 2 (with 5) | S after 5 |
| 17 | **ICM-20948** | 9-axis | ✅ supported | Its magnetometer (AK09916) was thought to be read, but the driver left it off. Read from the release with the new goflying drivers, see the build status above | – | – |
| 18 | **BHI260** | sensor hub with own fusion | ❌ not supported | Needs a Bosch firmware image uploaded at every boot; its default address `0x28` is the MS4525DO pitot sensor's | out (see below) | L |
| 19 | **BME680** | baro + humidity + gas | ✅ supported | BME688 too, but not its gas part: Bosch's driver switches that on with another bit, reads it from other registers and uses another formula when variant ID (`0xF0`) is 1. Ours treats it as a BME680 (found 2026-12-30, read in the code, not tried) | – | – |
| 20 | **ENS160** | air quality | ✅ supported | Not AHRS or baro: air-quality addon and alerts, see [sensors.md](../hardware/sensors.md#air-quality-sensor) | – | – |

Totals: 4 supported (BMI270, ICM-20948, BME680, ENS160), 4 partly (GY-85, ITG3205,
ADXL345, BMM150), 12 not supported. Effort: XS < ½ day, S ≈ 1 day, M 2–4 days,
L > 1 week, each with tests on a fake bus. Bench time with the real board is extra, and
the boards have to be bought.

## Two gaps behind most of the list

1. **One chip per role.** `initIMU` expects gyro, accel and (optionally) magnetometer
   from a single chip at `0x68`. Only the GY-85 driver combines three chips, and it
   needs all three. ITG3205, ADXL345, BMM150, QMC5883L and MMC5883MA only make sense
   once separate chips can be combined.
2. **Only one address per role.** IMUs are probed at `0x68` only and the BMP388/390
   driver opens `0x76` only, so a board strapped to the other address is missed.

## Phase 1 – quick wins with code that already exists

| Change | Chips | Notes |
|---|---|---|
| Accept chip ID `0xD1` in the BMX160 driver, magnetometer off | BMI160 | Check that the init sequence does not touch the BMM150 when `enableMag` is false |
| Probe the IMUs at `0x69` too | BMI270, BMI160, MPU family | `0x69` is also the ITG3205's ID value, not its address: no clash |
| Open the BMP388/390 at the address that answered | BMP388/390 at `0x77` | Bug fix, not on the list |
| BMP085/BMP180 driver from `embd/sensor/bmp180` | BMP085 | Chip ID `0x55` in reg `0xD0`. Wrap it as a `PressureReader`; check its oversampling and how it reports errors |
| Try `enableMag=true` on the BMX160 | BMM150 (inside BMX160) | Needs a bench check that the heading is usable; it was probably turned off for a reason nobody wrote down |
| GY-85 starts without its magnetometer | GY-85 with HMC5883L/QMC5883L | Attitude with no magnetic heading instead of no IMU at all. The magnetometer drivers come in phase 3 |

## Phase 2 – new single-chip drivers

| Driver | Chips | Detection | Notes |
|---|---|---|---|
| `sensors/ms5611.go` | MS5611, GY-63 | After the Bosch paths fail: reset `0x1E`, read PROM `0xA0`–`0xAE`, accept only if the CRC-4 matches | Resolution about 10 cm. Second-order temperature compensation from the datasheet. Conversions take up to 9 ms each and D1/D2 alternate, so the driver runs its own loop |
| `sensors/icm42688.go` | ICM-42688-P | `0x47` in reg `0x75` at `0x68`/`0x69` | Low noise, often used in flight controllers. Configure the anti-alias filter; register banks |
| `sensors/bmi08x.go` | BMI088, BMI055 | Gyro `0x0F` in reg `0x00` at `0x68`/`0x69`, **confirmed** by the accel at `0x18`/`0x19`: `0x1E` → BMI088, `0xFA` → BMI055 | One gyro driver for both. The BMI088 accel needs its power-on sequence (`ACC_PWR_CTRL`). Its vibration rejection is a good match for a piston engine |

Recommended order: MS5611 (it has the most boards on the market), then ICM-42688-P,
then BMI088/BMI055.

## Phase 3 – composite IMU and external magnetometers

- A `MagReader` interface in `sensors/` and a `CompositeIMU` that satisfies the existing
  `IMUReader` from a gyro+accel source plus an optional `MagReader`. The AHRS loop and
  the magnetometer calibration in `main/sensors.go` keep their single `IMUReader`.
- Magnetometer drivers, probed only when the IMU has none of its own:
  - QMC5883L: `0x0D`, ID `0xFF` in reg `0x0D`
  - HMC5883L: `0x1E`, ID `"H43"` in regs `0x0A`–`0x0C` (not on the list, but on many GY-85 boards)
  - MMC5883MA: `0x30`, product ID `0x0C` in reg `0x2F`; SET/RESET before measuring to remove offset
  - BMM150: `0x10`–`0x13`, ID `0x32` in reg `0x40` after power-on in `0x4B`; Bosch trim compensation
  - QMC5883P: move it out of `gy85.go` into the same set
- The GY-85 driver becomes ITG3205 + ADXL345 + any magnetometer. With the same parts,
  an ITG3205 + ADXL345 pair on separate boards works too.
- **Magnetometer alignment:** a separate magnetometer board can be mounted rotated from
  the IMU. Its axis mapping must be a setting of its own next to the IMU orientation;
  see the board-orientation table in [sensors.md](../hardware/sensors.md#known-board-orientations).
  This is the part that needs the most bench and flight checking.

## Phase 4 – accelerometer-only chips (GY-45, MMA8451, ADXL345 alone)

Without a gyro there is no attitude. They could feed only the G-meter. That needs a
separate accelerometer-only path in the daemon, which does not exist today. Recommendation:
**do not support** them unless there is a concrete use for a G-meter-only installation.

## Out of scope: BHI260

The BHI260AP runs its own fusion on a Cortex-M0 and needs a Bosch firmware image
(the BHY2 firmware) uploaded through its host interface at every power-up. Its licence
terms for redistribution in this image are unknown. Its attitude would bypass our AHRS
engines, so it would be a new attitude source next to INTERNAL/NETWORK/RB-SERIAL rather
than an IMU. Its default address `0x28` is the MS4525DO pitot sensor's address (the
alternative is `0x29`). Recommendation: **do not support** unless there is a specific
product reason.

## Detection risks to handle

- **Register `0x00` on an MPU-6050 is not a chip ID.** It holds factory gyro trim bits and can be
  any value. Today's checks for `0x24` (BMI270) and `0x69` (GY-85) in that register run
  before the MPU check. Each new ID added there (`0xD1` BMI160, `0x0F` BMI08x) adds
  another chance of taking an MPU-6050 for something else. New IDs must be confirmed by a
  second check (BMI08x: the accel at `0x18`/`0x19`; BMI160: a second register), or the
  MPU reg `0x75` check must run first.
- **MS5611 vs Bosch baros at `0x76`/`0x77`:** the Bosch probe reads register `0x00`,
  which on an MS5611 is the "ADC read" command. That is harmless, but MS5611 detection
  must come after the Bosch paths and rely on the PROM CRC.
- **`0x53`:** ADXL345 vs ENS160. The ENS160 driver writes nothing before its ID matches,
  so the ADXL345 is not disturbed. But two chips at one address do not work: move the
  ENS160 to `0x52` (ADDR pin low).
- **`0x28`:** BHI260 vs MS4525DO, if the BHI260 is ever taken up.

## Tests for each chip

- Unit tests on a fake I²C bus, as for the AHT20 and ENS160: detection with the right
  ID, no detection and **no writes** for a foreign chip at the same address, and
  conversion against datasheet examples (MS5611 and BMM150 publish worked examples).
- Bench: the real board on the bench RB-01, `IMUConnected`/`BMPConnected` in
  `/getStatus`, attitude at rest and on tilts of known angles, and baro altitude against
  the BMP388/BMP280 that is already fitted.
- A flight check before a chip is called supported for attitude.

## Owner decisions (2026-12-09)

1. **Support every chip on the list.** RB kits go to builders, who pick the boards, so
   order follows effort and risk, not sales.
2. **A chip that turns out incompatible or troublesome is postponed**, not dropped. At
   the end, such chips get a configuration flag that enables that specific chip (off by
   default), so autodetection stays safe for everybody else.
3. **BHI260: skip.**
4. **Every supported chip runs with all its features on.** BMX160 magnetometer on, and
   the same for any other driver that leaves a sensor of its chip unused.
