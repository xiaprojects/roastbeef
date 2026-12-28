# Supported AHRS and barometric chips

The I²C chips the daemon recognises for attitude (AHRS IMU), magnetic heading
(magnetometer) and pressure altitude (barometer), and how it tells them apart. Taken from
the detection code in `main/sensors.go` (`initIMU`, `detectIMU`, `initPressureSensor`) and
the drivers in `sensors/`, as of 2026-12-09. Calibration, orientation, magnetometer
alignment and the humidity, air-quality and pitot sensors are in [sensors.md](sensors.md).
Which chips are still to come, and why, is in
[sensor-chip-support.md](../tech-debt/sensor-chip-support.md).

> **Status 2026-12-09:** the chips marked *new* were added from the datasheets and are
> tested against scripted I²C buses only. None of them has run on real hardware yet.
> A 0-5 star reliability vote for each chip and the recommended combinations are in
> [Reliability rating for builders](#reliability-rating-for-builders).

> **MPU-9250/9255 and ICM-20948 magnetometers:** from the first release with the new goflying
> drivers (xiaprojects/goflying#13, after goflying v1.2.2) both are read in µT, on the
> accelerometer's axes. Before that, the ICM-20948's AK09916 was not read and the AK8963's
> values were wrong. The new drivers are not yet checked on real hardware. A unit that is
> updated needs a new axis mapping and a new calibration: see
> [sensors.md](sensors.md#known-board-orientations).

## Where the daemon looks

- **Bus:** I²C bus 1, then bus 0 if bus 1 finds nothing.
- **When:** every ~4 s while a sensor is missing (`pollSensors`), so a chip connected
  after boot is found without a restart.
- **Settings:** `IMU_Sensor_Enabled` and `BMP_Sensor_Enabled`. Status in `/getStatus`:
  `IMUConnected`, `BMPConnected`.
- **One of each:** the first IMU and the first barometer that match are used. Two IMUs or
  two barometers on one bus are not combined. The one combination made is an IMU without
  a magnetometer with a standalone magnetometer (below).
- **All features on:** every chip runs every sensor it has: the BMX160's magnetometer, the
  BME280's and BME680's humidity, the die temperature of every IMU.

## AHRS / IMU chips

Probed at **`0x68`**, then **`0x69`** (AD0/SDO high), for every chip below. The ICM-20948
and the MPU family take `0x69` since goflying v1.2.1. The QMI8658 and the LSM6DSO share
addresses of their own, `0x6B` and `0x6A`, probed last; no other chip is looked for there.

| Chip | Board names | Gyro + accel | Magnetometer | Chip ID | Addresses | Driver |
|---|---|---|---|---|---|---|
| **ICM-20948** (TDK InvenSense) | SparkFun / Adafruit ICM-20948 | yes | AK09916 inside, read from the release with the new drivers | `0xEA` in reg `0x00` | `0x68`, `0x69` | `sensors/icm20948.go` |
| **MPU-9250** | GY-9250, GY-91 | yes | AK8963 inside | `0x71` in reg `0x75` | `0x68`, `0x69` | `sensors/mpu9250.go` |
| **MPU-9255** | GY-9255 | yes | AK8963 inside | `0x73` in reg `0x75` | `0x68`, `0x69` | `sensors/mpu9250.go` |
| **MPU-6500** | GY-6500, some GY-91 | yes | none: standalone one if found | `0x70` in reg `0x75` | `0x68`, `0x69` | `sensors/mpu9250.go` |
| **MPU-6000 / 6050 / 9150** | GY-521 (6050) | yes | 9150: AK8975, not verified; standalone one if found | `0x68` in reg `0x75` | `0x68`, `0x69` | `sensors/mpu9250.go` |
| Unknown MPU clone | recent GY-91 batches | yes | standalone one if found, else the driver's AK8963 attempt | `0x75` in reg `0x75` | `0x68`, `0x69` | `sensors/mpu9250.go` |
| **BMX160** (Bosch) | DFRobot BMX160 | yes | BMM150 inside, **read** *(new)* | `0xD8` in reg `0x00` | `0x68`, `0x69` | `sensors/bmx160.go`, `sensors/bmx160/` |
| **BMI160** (Bosch) *new* | GY-BMI160 | yes | none: standalone one if found | `0xD1` in reg `0x00` | `0x68`, `0x69` | BMX160 driver |
| **BMI270** (Bosch) | Pimoroni / Waveshare BMI270 | yes | none: standalone one if found | `0x24` in reg `0x00` | `0x68`, `0x69` | `sensors/bmi270.go` |
| **ICM-42688-P** (TDK) *new* | ICM-42688-P breakouts | yes | none: standalone one if found | `0x47` in reg `0x75` | `0x68`, `0x69` | `sensors/icm42688.go` |
| **BMI088** (Bosch) *new* | BMI088 breakouts | yes, two dies | none: standalone one if found | gyro `0x0F` in reg `0x00`, accel `0x1E` at `0x18`/`0x19` | gyro `0x68`, `0x69` | `sensors/bmi08x.go` |
| **BMI055** (Bosch) *new* | BMI055 breakouts | yes, two dies | none: standalone one if found | gyro `0x0F`, accel `0xFA` at `0x18`/`0x19` | gyro `0x68`, `0x69` | `sensors/bmi08x.go` |
| **QMI8658A / QMI8658C** (QST) *new 2026-12-19* | QMI8658 breakouts | yes | none: standalone one if found | `0x05` in reg `0x00`, revision `0x7x` (or `0x68`) in reg `0x01` | `0x6B` (SA0 low), `0x6A` (SA0 high or open) | `sensors/qmi8658.go` |
| **LSM6DSO / LSM6DSOX** (ST) *new 2026-12-23* | Pololu AltIMU-10 v6, MinIMU-9 v6, LSM6DSO breakouts | yes | none: standalone one if found (the Pololu boards carry a LIS3MDL) | `0x6C` in reg `0x0F` | `0x6B` (SA0 high, Pololu default), `0x6A` (SA0 low) | `sensors/lsm6dso.go` |
| **GY-85** / **ITG-3200, ITG-3205** + **ADXL345** | GY-85, or separate boards | yes | the board's QMC5883P; without it a standalone one *(new)* | ITG `0x68`/`0x69` in reg `0x00`, ADXL345 `0xE5` | ITG `0x68`, `0x69`; ADXL345 `0x53`, `0x1D` *(new)* | `sensors/gy85.go` |

### Detection order

At each address, `0x68` then `0x69`:

1. Reg `0x00`: `0x24` → BMI270; `0x68`/`0x69` → GY-85 (needs the ADXL345 too).
2. Same register: `0xD8` → BMX160; `0xEA` → ICM-20948.
3. Reg `0x75`: `0x71`, `0x73`, `0x70`, `0x68`, `0x75` → MPU-9250 driver; `0x47` → ICM-42688-P.
4. Reg `0x00` again, for IDs an MPU-6050 could also read there (it holds trim bits, not an
   ID): `0xD1` → BMI160; `0x0F` → BMI088/BMI055, confirmed by the accelerometer.
5. Otherwise the log says `Could not identify IMU at 0x68. reg0x00=…, reg0x75=…`.

Then, at `0x6B` and `0x6A`: reg `0x00` `0x05` → QMI8658. `0x05` is a weak ID, and battery
chargers (BQ25895) use `0x6B` too, so the revision register must fit before anything is
written. An unknown revision is refused and logged with its value. Otherwise reg `0x0F`
`0x6C` → LSM6DSO (an LSM6DSO reads `0x00` in reg `0x00`, so it never looks like a QMI8658).

**LSM6DSO32:** it answers `0x6C` too, but its accelerometer ranges are twice as wide for
the same setting, so it would read half the acceleration (0.5 g at rest). Its registers
cannot tell it apart: don't fit one. The LSM6DSOX is the same as the LSM6DSO for what is
used here. The driver runs the accelerometer at 104 Hz through its LPF2 at 10 Hz and the
gyro at 26 Hz, where its filter is 8.3 Hz: both under the Nyquist limit of the 20 Hz poll.

New chip IDs are added after the existing ones, so hardware already in the field keeps
its detection order. Drivers whose chip has two parts (GY-85, BMI08x) identify every part
before writing to any.

## Standalone magnetometers *(new)*

Looked for only when the IMU has no magnetometer that is read (the "standalone one if
found" rows above). The first that answers is paired with the IMU (`CompositeIMU`): gyro
and accelerometer from the IMU, field from the magnetometer. Its mounting relative to the
IMU is the existing **MagAxisMapping** setting
([sensors.md](sensors.md#magnetometer-alignment)). If none answers, the IMU gives
attitude without magnetic heading. Each driver reads its chip ID first and writes nothing
to a chip that is not its own.

| Chip | Board names | Address | Identification | Output | Driver |
|---|---|---|---|---|---|
| **QMC5883P** (QST) | newer GY-271 | `0x2C` | `0x80` in reg `0x00` | ±8 G, 50 Hz | `sensors/mag_qmc5883.go` |
| **QMC5883L** (QST) | most "HMC5883L" / GY-271 boards | `0x0D` | `0xFF` in reg `0x0D` and SET/RESET period ≤ `0x01` | ±8 G, 50 Hz | `sensors/mag_qmc5883.go` |
| **HMC5883L** (Honeywell) | original GY-271, early GY-85 | `0x1E` | `"H43"` in regs `0x0A`–`0x0C` | ±1.3 Ga, 30 Hz, 8-sample average | `sensors/mag_hmc5883l.go` |
| **MMC5883MA** (MEMSIC) | MMC5883MA breakouts | `0x30` | `0x0C` in reg `0x2F` | ±8 G, measured on demand, SET pulse every 600 samples | `sensors/mag_mmc5883ma.go` |
| **BMM150** (Bosch) | BMM150 breakouts | `0x10`–`0x13` | `0x32` in reg `0x40` once powered | regular preset, 20 Hz, Bosch trim compensation | `sensors/mag_bmm150.go`, `sensors/bmm150/` |
| **LIS3MDL** (ST) *new 2026-12-23* | Pololu AltIMU-10 v6, MinIMU-9 v6, LIS3MDL breakouts | `0x1E` (SA1 high, Pololu default), `0x1C` | `0x3D` in reg `0x0F` | ±4 G, 80 Hz, ultra-high-performance on all axes | `sensors/mag_lis3mdl.go` |

They are tried in the order of the table. The LIS3MDL comes after the HMC5883L, which
shares `0x1E`: the HMC5883L probe reads `0x0A`–`0x0C`, which on a LIS3MDL is never "H43".

Fields are in µT, like the BMX160 driver and, from the release with the new goflying drivers,
the MPU and ICM-20948 ones. The GY-85's own QMC5883P stays in mGauss, as before.

A suspended BMM150 reads `0x00` in both its power and chip ID registers. Only a chip that
reads zero in both is powered to look for the ID, and its power register is written back
if the ID is wrong.

## Barometric pressure chips

| Chip | Measures | I²C address | Chip ID | Driver |
|---|---|---|---|---|
| **BMP388** (Bosch) | pressure, temperature | `0x76`, `0x77` *(new)* | `0x50` in reg `0x00` | `sensors/bmp388.go`, `sensors/bmp388/` |
| **BMP390** (Bosch) | pressure, temperature | `0x76`, `0x77` *(new)* | `0x60` in reg `0x00` | same as BMP388 |
| **BME680 / BME688** (Bosch) | pressure, temperature, humidity, gas | `0x76` or `0x77` | `0x61` in reg `0xD0` | `sensors/bme680.go` |
| **BMP280** (Bosch) | pressure, temperature | `0x76` or `0x77` | `0x58` in reg `0xD0` (`0x56`, `0x57` samples too) | `sensors/bmp280.go` (goflying `bmp280`) |
| **BME280** (Bosch) | pressure, temperature, humidity *(humidity used: new)* | `0x76` or `0x77` | `0x60` in reg `0xD0` | same as BMP280 |
| **BMP085 / BMP180** (Bosch) *new* | pressure, temperature | `0x77` | `0x55` in reg `0xD0` | `sensors/bmp180.go` |
| **BMP580 / BMP581** (Bosch) | pressure, temperature | `0x46` or `0x47` | `0x50` in reg `0x01` | `sensors/bmp5xx.go`, `sensors/bmp5xx/` |
| **BMP585 / BMP587** (Bosch) | pressure, temperature | `0x46` or `0x47` | `0x51` in reg `0x01` | same as BMP580 |
| **MS5611** (TE) *new*, on the **GY-63** | pressure, temperature | `0x77`, `0x76` | none: the CRC-4 of its PROM | `sensors/ms5611.go` |
| **LPS22DF** (ST) *new 2026-12-23* | pressure, temperature | `0x5D` (SA0 high, Pololu default), `0x5C` | `0xB4` in reg `0x0F` | `sensors/lps22df.go` |

### Detection order

1. Read reg `0x00` at `0x76`, or at `0x77` if `0x76` does not answer.
   `0x50` or `0x60` → BMP388/390 driver, at the address that answered.
2. Any other answer: read reg `0xD0` (at `0x77`, then `0x76`). `0x61` → BME680;
   `0x55` → BMP085/BMP180. Anything else → BMP280/BME280 driver, which checks the chip ID
   itself and tries `0x76`, then `0x77`.
3. If none of those started: BMP58x at `0x46`, then `0x47`.
4. Last: MS5611 at `0x77`, then `0x76`. It is accepted only if its PROM's CRC matches and
   no coefficient reads all zeros or all ones. Before that, it receives PROM read
   commands only, which a Bosch chip at the same address sees as register reads.
5. Then LPS22DF at `0x5D`, then `0x5C`, addresses no other barometer uses. The LPS22HB
   (`0xB1`) and LPS22HH (`0xB3`) have other registers and are not taken.

### Notes

- **"using BMP-280" in the log** only means "a chip at `0x76`/`0x77` that is not a
  BMP388/390, BME680 or BMP180". The goflying driver then refuses a chip ID it does not
  know. With an MS5611 fitted the log shows it before "MS5611 detected".
- **BMP58x and MS5611 are tried last** on purpose, so existing hardware keeps its order.
- **Humidity:** the BME680 and BME280 measure it, and it takes precedence. Otherwise an
  AHT20/AHT21/AHT25 at `0x38` supplies it (see [sensors.md](sensors.md#humidity-sensor)).
- **Resolution:** MS5611 at OSR 4096 and BMP180 at oversampling 3 (8 samples), LPS22DF
  at 25 Hz with a 16-sample average, each read every 100 ms like the other barometers. An
  LPS22DF that stops producing measurements goes stale after 1 s (RB-HLR-ALT-038).
- **Plausibility:** whatever the chip, a pressure outside the equipment's envelope (the
  BMP388's lower limit, about 30 000 ft, up to the highest altimeter setting) is rejected
  (`plausiblePressure`, `baroAltitudeImplausible` in `main/sensors.go`).

## Reliability rating for builders

A vote from 0 to 5 stars for each chip in an aircraft AHRS: how well the chip holds its
bias and scale through temperature and engine vibration, whether genuine parts can still
be bought, and how common clones and relabelled boards are. Written 2026-12-10.

**What the stars are.** They are an assessment from each chip's datasheet class, its
production status and the board market. They are **not** a measurement on RB hardware.
The **RB evidence** column says separately what has actually run. As of 2026-12-10 only the
**GY-85 + BMP280** pair on the test aircraft has flown. Every chip marked *new* above has passed
scripted-bus tests only. A high star count does not make a chip proven in RB.

| Stars | Meaning |
|---|---|
| ★★★★★ | Current part, designed for vehicles or drones, genuine boards easy to buy. First choice. |
| ★★★★☆ | Good current part with one known weakness. |
| ★★★☆☆ | Usable. Older design, a compromise in mounting, or limited supply. |
| ★★☆☆☆ | End of life or mostly sold as clones. Keep it if fitted, don't choose it for a new build. |
| ★☆☆☆☆ | Works, but don't buy it. |
| ☆☆☆☆☆ | Gives no attitude, or not supported. |

### Gyro + accelerometer (IMU)

| Chip | Vote | Why | RB evidence |
|---|---|---|---|
| **ICM-42688-P** | ★★★★★ | Lowest gyro noise on the list (about 2.8 mdps/√Hz typical), low bias drift with temperature, programmable anti-alias filter. Current part, the common choice in drone flight controllers. | *new*: scripted bus only |
| **BMI088** | ★★★★★ | Bosch's IMU for drones: built to reject vibration, accelerometer up to ±24 g. Gyro noise is higher than the ICM-42688-P (about 14 mdps/√Hz), but it keeps its bias under vibration. Best match for a piston engine. Two dies, so more wiring. | *new*: scripted bus only |
| **BMI270** | ★★★★☆ | Current, low noise. Made for wearables, not vibration. The driver uploads an 8 KB configuration at every start, one more step that can fail. No magnetometer. | **bench 2026-12-14: working**; no flight record |
| **ICM-20948** | ★★★☆☆ | Genuine TDK part, successor of the MPU-9250. Its magnetometer (AK09916) is in the IMU package, so the IMU has to go where the magnetometer is happy, away from panel currents and steel. That compromise usually costs both of them. | supported before 12-09; no flight record |
| **BMX160** | ★★★☆☆ | BMI160 with a BMM150 inside: the same placement compromise as the ICM-20948. Hard to find. | gyro/accel older; magnetometer read path *new* (was a stub) |
| **QMI8658A / QMI8658C** | ★★★☆☆ | Current, cheap and easy to buy. Low gyro noise on paper (about 13 mdps/√Hz), but wide factory tolerances (gyro offset ±10 °/s, accelerometer offset ±100 mg and gain ±6 %) and an accelerometer offset drift of ±1 mg/°C: calibrate the gyro and cage it warm. Made for consumer devices, no vibration rating. | *new 2026-12-19*: scripted bus only in RB-01. It is the on-board IMU of the RB-02, with its own driver |
| **LSM6DSO / LSM6DSOX** | ★★★★☆ | Current ST part, gyro noise about 3.8 mdps/√Hz, low bias drift with temperature, easy to buy genuine on Pololu boards (AltIMU-10 v6 brings the LIS3MDL and LPS22DF with it). Made for phones and wearables, no vibration rating. The look-alike LSM6DSO32 is not usable (see above). | *new 2026-12-23*: scripted bus only |
| **BMI160** | ★★★☆☆ | Decent older Bosch part, replaced by the BMI270. | *new*; **bench 2026-12-14: working** |
| **BMI055** | ★★★☆☆ | Older two-die Bosch part. Same gyro family as the BMI088, but a 12-bit accelerometer. | *new*: scripted bus only |
| **MPU-9250 / MPU-9255** | ★★☆☆☆ | End of life at TDK. Most boards sold today are clones or relabelled parts, which is why the driver has to accept the `0x70` and `0x75` IDs. | supported for years (Stratux heritage); **bench 2026-12-14: GY-91 working**; no RB flight record in the repo |
| **MPU-6500** | ★★☆☆☆ | Same situation as the MPU-9250, and no magnetometer. | as MPU-9250 |
| **MPU-6000 / 6050 / 9150** | ★★☆☆☆ | End of life. Large gyro zero-rate offset against temperature. GY-521 boards are almost all clones. | as MPU-9250 |
| Unknown MPU clone (`0x75`) | ★☆☆☆☆ | Nobody knows what die is inside, so its datasheet is unknown. | runs through the MPU driver |
| **GY-85**: ITG-3205 + ADXL345 | ★★☆☆☆ | 2010-era parts, the ITG-3205 is end of life. On the test aircraft the ADXL345 had to be fitted for −81 mg zero offset and 0.960 gain, and internal pitch still reads 4.4° nose-low against the external unit in cruise ([the test aircraft notes](#rb-evidence-from-i-rvdx)). | **flown on the test aircraft** (logs 2026-10 to 2026-12); quirks known; **bench 2026-12-14: working** |
| GY-45 (MMA8452Q), MMA8451, ADXL345 alone | ☆☆☆☆☆ | Accelerometer only: no attitude is possible. | postponed (not supported) |
| BHI260 | ☆☆☆☆☆ | Not supported, by decision. | – |

### Magnetometer

| Chip | Vote | Why | RB evidence |
|---|---|---|---|
| **MMC5883MA** (standalone) | ★★★★☆ | AMR sensor with SET/RESET: the driver flips the sensing element to cancel offset and its temperature drift, the main source of heading error. Not ★5 only because MEMSIC boards are less common. | *new*: scripted bus only |
| **LIS3MDL** (standalone) | ★★★★☆ | Current ST part, run in its lowest-noise (ultra-high-performance) mode, genuine on Pololu boards. No SET/RESET pulse in the driver, so its offset drift with temperature is left to the calibration. | *new 2026-12-23*: scripted bus only |
| **QMC5883P** (GY-85 board, standalone) | ★★★☆☆ | Current QST part. On the test aircraft the compass was clean to ±3-4° once calibrated in flight. The spikes seen on 2026-11-28 came from bus corruption, not from the chip. | **flown on the test aircraft** |
| **BMM150** (standalone or in BMX160) | ★★★☆☆ | Bosch Hall sensor: noisier than AMR, needs trim compensation (done in the driver). | *new*: scripted bus only |
| **AK09916** (in ICM-20948) | ★★★☆☆ | Good sensor. Rated down for the shared placement described under ICM-20948. | not read before the new goflying drivers; not yet checked on hardware with them; no flight record |
| **QMC5883L** | ★★☆☆☆ | Low-cost HMC5883L replacement, often sold labelled "HMC5883L". Larger temperature drift. | *new*: scripted bus only |
| **HMC5883L** | ★★☆☆☆ | Good genuine chip, but Honeywell discontinued it: almost every board sold under this name carries a QMC5883L. | *new*: scripted bus only |
| **AK8963** (in MPU-9250/9255) | ★★☆☆☆ | Follows the MPU-9250: end of life, clones, shared placement. | as MPU-9250; bench 2026-12-14: GY-91 heading working **with the old driver**; not yet checked on hardware with the new one |

Whatever chip is used, magnetic heading depends more on **where** the sensor sits than on
the chip. On the test aircraft, comparing the ground and in-flight calibrations of 2026-10-25 showed
an onboard field of about 20 µT on the ground, larger than any chip difference in this
table. A standalone magnetometer can be put away from the panel, the battery and
steel. That is the main reason to pair a ★5 IMU with a separate magnetometer.

### Barometer

| Chip | Vote | Why | RB evidence |
|---|---|---|---|
| **BMP390** | ★★★★★ | Bosch's improved BMP388, about ±3 Pa relative accuracy (≈ 25 cm), low drift. | no flight record |
| **BMP580 / 581 / 585 / 587** | ★★★★★ | Newest Bosch line, lowest noise. Tried last in detection. | driver older than 12-09; no flight record |
| **BMP388** | ★★★★☆ | About ±8 Pa relative (≈ 0.7 m). Its lower limit sets the plausibility floor near 30 000 ft. | no flight record |
| **MS5611** (GY-63) | ★★★★☆ | The classic flight-controller baro, about 10 cm resolution. Two weaknesses: the die is sensitive to light and to direct airflow, so it needs foam and a cover, and fake MS5611 chips are common on cheap GY-63 boards. | *new*; **bench 2026-12-14: GY-63 working** |
| **LPS22DF** | ★★★★☆ | Current ST part, low noise with averaging; accuracy class close to the BMP388 on paper, not compared in RB. Smaller community track record than the Bosch parts. | *new 2026-12-23*: scripted bus only |
| **BMP280** | ★★★☆☆ | Older part, about ±12 Pa relative (≈ 1 m). Many "BME280" boards are BMP280s. On the test aircraft a bus fault once made its reset value read as 9389 ft (rejected since 2026-11-28). | **flown on the test aircraft** |
| **BME280** | ★★★☆☆ | Same baro as the BMP280, with humidity. | no flight record |
| **BME680 / BME688** | ★★★☆☆ | Same baro class. The gas heater warms the die, which spoils temperature and humidity but not pressure. Choose it for air quality, not for altitude. | supported before 12-09; no flight record |
| **BMP085 / BMP180** | ★☆☆☆☆ | End of life (BMP085 replaced by BMP180, BMP180 by BMP280). Slow and noisy compared to the rest. | *new*: scripted bus only |

### Cabin air (gas)

| Chip | Vote | Why | RB evidence |
|---|---|---|---|
| **ENS160** (“ENS160 + AHT21” board) | ★★★★☆ | Current ScioSense part, four heated plates and an on-chip algorithm that gives AQI, TVOC and eCO2 once a second; the AHT21 on the same board feeds it temperature and humidity. Good at catching fuel vapour, smoke and stale air. Its weakness: readings are relative to the air it has learned as clean, eCO2 is estimated from VOCs, and it does **not** measure CO. A new chip needs over an hour of continuous running before its first `normal` reading ([sensors.md](sensors.md#alarms-ems-probes-and-rbvoice-aircraft-rulesjson)). | **bench 2026-12-14: working**, start-up ended after 71 min |
| **BME680 / BME688** (gas part) | ★★☆☆☆ | One heated plate and no open on-chip algorithm: RB reads a raw gas resistance and the CO EST gauge only estimates from it. Fine as a trend, not as a warning. | supported before 12-09; no flight record |

### Recommended combinations

| Goal | IMU | Magnetometer | Barometer |
|---|---|---|---|
| **Best (piston engine)** | BMI088 | MMC5883MA, own board away from the panel | BMP390 or BMP581 |
| **Best (smooth installation, lowest noise)** | ICM-42688-P | MMC5883MA, own board | BMP390 or BMP581 |
| **Budget** | ICM-42688-P | QMC5883P (GY-271 newer) | BMP388 or MS5611 |
| **Proven in RB today** | GY-85 | its QMC5883P | BMP280 |
| Avoid for new builds | MPU-xxxx, unknown clones, GY-85 parts | HMC5883L-labelled boards | BMP085/180 |

The best combinations above are made only of *new* drivers. Before one flies as the
primary attitude source, it needs the bench check and the flight check from
[sensor-chip-support.md](../tech-debt/sensor-chip-support.md#tests-for-each-chip):
attitude at rest and at known tilts, baro altitude against a fitted reference, then
one flight compared against an independent reference, as the test aircraft does with its external
ADAHRS. A separate magnetometer also needs its **MagAxisMapping** set and an in-flight
calibration.

### Beyond the chip

- **Board quality matters as much as the chip.** Buy from a vendor who names the chip and
  ships genuine parts. A relabelled or clone die makes every rating above meaningless.
- **Wiring and power.** On the test aircraft the I²C1 bus hung ("SDA stuck at low") and took the IMU,
  the baro and SPI0 down together (flights of 2026-11-28 and 2026-12-06). No chip choice
  fixes that. Use short, twisted I²C runs, a clean 3.3 V feed and solid mounting.
- **Mounting.** Mount the IMU rigidly on the airframe, near the CG if possible, never on
  an instrument panel that flexes. The barometer belongs on the static port, or inside the
  box away from cabin air vents.

### RB evidence from the test aircraft

- GY-85 accelerometer: −81 mg zero offset and 0.960 gain, fitted on the 2026-10-17
  aerobatic flights; `AccelGain` and the static cage set 2026-10-23.
- Internal pitch is 4.4° nose-low against the external ADAHRS in level cruise
  (2026-10-25), after the cage.
- QMC5883P compass clean to ±3-4° (2026-11-28) apart from spikes from the corrupted bus.
- BMP280 reset value read as 9389 ft after a bus glitch (2026-11-28), now rejected.

## Not supported

- **Accelerometer-only chips** (GY-45 / MMA8452Q, MMA8451, an ADXL345 without a gyro):
  postponed, see [sensor-chip-support.md](../tech-debt/sensor-chip-support.md).
- **BHI260:** not supported, by decision.

## Attitude that does not come from a chip

The internal AHRS (any IMU above) is the `INTERNAL` attitude source. The daemon can also
take attitude from an RB-02 over the network (`NETWORK`) or over a serial line as
`$RBATT` (`RB-SERIAL`), chosen by `AttitudeSourcePriority`; see `main/attitudesource.go`
and [attitude-source-priority.md](../tech-debt/attitude-source-priority.md).

## Adding a chip

Add the chip-ID branch in `detectIMU` or `initPressureSensor` (`main/sensors.go`), or a
detector in `magDetectors` (`sensors/mag.go`), and a driver in `sensors/` that implements
`IMUReader` (`sensors/imu.go`, plus `MagnetometerPresence` if it may have no
magnetometer), `PressureReader` (`sensors/pressure.go`) or `MagReader`. Identify the chip
before writing to it. Put new chip-ID checks after the existing ones, and update this
table. Driver tests go on the scripted register bus in `sensors/regbus_test.go`.
