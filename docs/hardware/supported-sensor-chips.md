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
and the MPU family take `0x69` since goflying v1.2.1.

| Chip | Board names | Gyro + accel | Magnetometer | Chip ID | Addresses | Driver |
|---|---|---|---|---|---|---|
| **ICM-20948** (TDK InvenSense) | SparkFun / Adafruit ICM-20948 | yes | AK09916 inside | `0xEA` in reg `0x00` | `0x68`, `0x69` | `sensors/icm20948.go` |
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
| **GY-85** / **ITG-3200, ITG-3205** + **ADXL345** | GY-85, or separate boards | yes | the board's QMC5883P; without it a standalone one *(new)* | ITG `0x68`/`0x69` in reg `0x00`, ADXL345 `0xE5` | ITG `0x68`, `0x69`; ADXL345 `0x53`, `0x1D` *(new)* | `sensors/gy85.go` |

### Detection order

At each address, `0x68` then `0x69`:

1. Reg `0x00`: `0x24` → BMI270; `0x68`/`0x69` → GY-85 (needs the ADXL345 too).
2. Same register: `0xD8` → BMX160; `0xEA` → ICM-20948.
3. Reg `0x75`: `0x71`, `0x73`, `0x70`, `0x68`, `0x75` → MPU-9250 driver; `0x47` → ICM-42688-P.
4. Reg `0x00` again, for IDs an MPU-6050 could also read there (it holds trim bits, not an
   ID): `0xD1` → BMI160; `0x0F` → BMI088/BMI055, confirmed by the accelerometer.
5. Otherwise the log says `Could not identify IMU at 0x68. reg0x00=…, reg0x75=…`.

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

Fields are in µT, like the MPU, ICM-20948 and BMX160 drivers. The GY-85's own QMC5883P
stays in mGauss, as before.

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

### Notes

- **"using BMP-280" in the log** only means "a chip at `0x76`/`0x77` that is not a
  BMP388/390, BME680 or BMP180". The goflying driver then refuses a chip ID it does not
  know. With an MS5611 fitted the log shows it before "MS5611 detected".
- **BMP58x and MS5611 are tried last** on purpose, so existing hardware keeps its order.
- **Humidity:** the BME680 and BME280 measure it, and it takes precedence. Otherwise an
  AHT20/AHT21/AHT25 at `0x38` supplies it (see [sensors.md](sensors.md#humidity-sensor)).
- **Resolution:** MS5611 at OSR 4096 and BMP180 at oversampling 3 (8 samples), each read
  every 100 ms like the other barometers.
- **Plausibility:** whatever the chip, a pressure outside the equipment's envelope (the
  BMP388's lower limit, about 30 000 ft, up to the highest altimeter setting) is rejected
  (`plausiblePressure`, `baroAltitudeImplausible` in `main/sensors.go`).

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
