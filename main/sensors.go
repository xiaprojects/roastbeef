/*
This file is part of RB.

	Copyright (C) 2026 XIAPROJECTS SRL

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as published
by the Free Software Foundation, version 3.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

This source is part of the project RB:
01 -> Display with Synthetic vision, Autopilot and ADSB
02 -> Display with SixPack
03 -> Display with Autopilot, ADSB, Radio, Flight Computer
04 -> Display with EMS: Engine monitoring system
05 -> Display with Stratux BLE Traffic
06 -> Display with Android 6.25" 7" 8" 10" 10.2"
07 -> Display with Stratux BLE Traffic composed by RB-05 + RB-03 in the same box

Community edition will be free for all builders and personal use as defined by the licensing model
Dual licensing for commercial agreement is available
Please join Discord community
*/
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaprojects/roastbeef/sensors/bmp388"

	"github.com/kidoman/embd"
	_ "github.com/kidoman/embd/host/all"
	"github.com/ricochet2200/go-disk-usage/du"
	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/goflying/ahrsweb"
	"github.com/xiaprojects/roastbeef/common"
	"github.com/xiaprojects/roastbeef/sensors"
	"github.com/xiaprojects/roastbeef/quorum"
)

const (
	numRetries uint8 = 50
	// magFailReads unusable magnetometer samples in a row (1 s at 20 Hz), after
	// the magnetometer has given a usable one, raise mag-sensor-read.
	magFailReads = 20
	calCLimit    = 0.20
	// calWindow is how long a gyro calibration or a cage averages the IMU:
	// a single sample of a GY-85 gyro scatters by 2-2.5 deg/s with the engine
	// running.
	calWindow = 5 * time.Second
	// calMaxTries bounds the retries when the averaged reading fails the
	// calCLimit/calDLimit sanity gates; the attitude is not updated meanwhile.
	calMaxTries = 4
	// restOffsetLimit is the largest zero offset the cage accepts when it
	// re-solves the gravity axis from "1 g at rest", g. The ADXL345 datasheet
	// allows up to 0.25 g on Z; beyond that the reading is not at rest or the
	// stored gains are wrong.
	restOffsetLimit = 0.3
	// restOffsetWarn is the change of that offset since the last cage above
	// which a re-mount or a fault is suspected, g.
	restOffsetWarn = 0.02
	calDLimit        = 15.0

	// WHO_AM_I values to differentiate between the different IMUs.
	MPUREG_WHO_AM_I             = 0x75
	MPUREG_WHO_AM_I_VAL         = 0x71             // Expected value.
	MPUREG_WHO_AM_I_VAL_9255    = 0x73             // Expected value for MPU9255, seems to be compatible to 9250
	MPUREG_WHO_AM_I_VAL_6500    = 0x70             // Expected value for MPU6500, seems to be same as 9250 but without magnetometer
	MPUREG_WHO_AM_I_VAL_60X0    = 0x68             // Expected value for MPU6000 and MPU6050 (and MPU9150)
	MPUREG_WHO_AM_I_VAL_UNKNOWN = 0x75             // Unknown MPU found on recent batch of gy91 boards see discussion 182
	ICMREG_WHO_AM_I             = 0x00             // Shared by the ICM-20948 and BMX160 (chip ID in register 0x00).
	ICMREG_WHO_AM_I_VAL         = 0xEA             // Expected value for ICM-20948.
	MPUREG_WHO_AM_I_VAL_GY85	= 0x69
	MPUREG_WHO_AM_I_VAL_BMI270	= 0x24
	BMXREG_WHO_AM_I_VAL         = 0xD8             // Expected value for BMX160.
	BMXREG_WHO_AM_I_VAL_BMI160  = 0xD1             // Expected value for BMI160 (BMX160 without the magnetometer).
	PRESSURE_WHO_AM_I           = bmp388.RegChipId // Expected address for bosch pressure sensors bmpXXX.
)

var (
	i2cbus           embd.I2CBus
	i2cbus0          embd.I2CBus
	myPressureReader sensors.PressureReader
	myIMUReader      sensors.IMUReader
	cal              chan (string)
	analysisLogger   *ahrs.AHRSLogger
	ahrsCalibrating  bool
	logMap           map[string]interface{}
)

func initI2CSensors() {
	defer func() {
		if err := recover(); err != nil {
			// still want to update status in case external GPS delivers pressure data (OGN Tracker, SoftRF with BMP)
			// This usually happens on X86, where there is no embd supported I2C
			fmt.Println("Panic during i2c initialization!")
			go updateAHRSStatus()
		}
	}()
	embd.SetHost(embd.HostRPi, 3)
	i2cbus = embd.NewI2CBus(1)
	i2cbus0 = embd.NewI2CBus(0)
	go pollSensors()
	go sensorAttitudeSender()
	go updateAHRSStatus()
}

func pollSensors() {
	timer := time.NewTicker(4 * time.Second)
	for {
		<-timer.C

		// If it's not currently connected, try connecting to pressure sensor
		if globalSettings.BMP_Sensor_Enabled && !globalStatus.BMPConnected {
			log.Printf("Attempting to connect to pressure sensor...\n")
			globalStatus.BMPConnected = initPressureSensor(i2cbus) // I2C temperature and pressure altitude.
			if(globalStatus.BMPConnected == false) {
				globalStatus.BMPConnected = initPressureSensor(i2cbus0) // I2C temperature and pressure altitude.
			}
			go tempAndPressureSender()
		}

		// If it's not currently connected, try connecting to IMU
		if globalSettings.IMU_Sensor_Enabled && !globalStatus.IMUConnected {
			globalStatus.IMUConnected = initIMU(i2cbus) // I2C accel/gyro/mag.
			if(globalStatus.IMUConnected == false) {
				globalStatus.IMUConnected = initIMU(i2cbus0) // I2C accel/gyro/mag.
			}
		}

		// If it's not currently connected, try connecting to the pitot sensor
		// (main/airspeed.go).
		if globalSettings.MS4525DO_Enabled && !globalStatus.AirspeedConnected {
			pollAirspeedSensor()
		}

		// The AHT20 humidity sensor (main/humidity.go) rides on the baro
		// switch: it ships on the same breakout as a BMP280.
		if globalSettings.BMP_Sensor_Enabled && !globalStatus.HumidityConnected {
			pollHumiditySensor()
		}

		// The ENS160 gas sensor (main/airquality.go), on the same switch: it
		// ships on a breakout with an AHT21, which compensates it.
		if globalSettings.BMP_Sensor_Enabled && !globalStatus.AirQualityConnected {
			pollAirQualitySensor()
		}
	}
}

func initPressureSensor(i2cbus embd.I2CBus) (ok bool) {

	addr := byte(0x76)
	v, err := i2cbus.ReadByteFromReg(addr, PRESSURE_WHO_AM_I)

	if err != nil {
		addr = 0x77
		v, err = i2cbus.ReadByteFromReg(addr, PRESSURE_WHO_AM_I)
	}
	if err == nil {
		if v == bmp388.ChipId || v == bmp388.ChipId390 {
			log.Printf("BMP-388 detected at 0x%02x", addr)
			bmp, err := sensors.NewBMP388At(&i2cbus, addr)
			if err == nil {
				myPressureReader = bmp
				globalStatus.Baro_Chip = fmt.Sprintf("BMP388/390 at 0x%02x", addr)
				return true
			}
		} else {
			v, err = i2cbus.ReadByteFromReg(0x77, sensors.BME680_REG_CHIP_ID)
			if err != nil {
				v, err = i2cbus.ReadByteFromReg(0x76, sensors.BME680_REG_CHIP_ID)
			}
			if v == sensors.BME680_CHIP_ID_VAL {
				// Try BME680 first (new sensor)
				if bme, err := sensors.NewBME680(&i2cbus, 100*time.Millisecond); err == nil {
					log.Printf("BME680 detected")
					myPressureReader = bme
					globalStatus.Baro_Chip = "BME680"
					return true
				}
			} else if v == sensors.BMP180_CHIP_ID {
				if bmp, err := sensors.NewBMP180(&i2cbus); err == nil {
					log.Printf("BMP085/BMP180 detected")
					myPressureReader = bmp
					globalStatus.Baro_Chip = "BMP085/BMP180"
					return true
				} else {
					log.Printf("BMP085/BMP180: %s", err)
				}
			} else {
				log.Printf("using BMP-280")
				bmp, err := sensors.NewBMP280(&i2cbus, 100*time.Millisecond)
				if err == nil {
					globalStatus.Baro_Chip = "BMP280"
					if bmp.HasHumidity() {
						log.Printf("BME280 detected: humidity from the barometer")
						globalStatus.Baro_Chip = "BME280"
					}
					myPressureReader = bmp
					return true
				}
			}
		}
	} else {
		log.Printf("Error identifying BMP: %s\n", err.Error())
	}

	// Try BMP58x sensors after the existing BMP388/BMP280 paths so current
	// Stratux hardware keeps its previous detection precedence.
	bmp58x, err := sensors.NewBMP5XX(&i2cbus)
	if err == nil {
		log.Printf("BMP-58x detected")
		myPressureReader = bmp58x
		globalStatus.Baro_Chip = "BMP58x"
		return true
	}

	// The MS5611 last: it has no chip ID, only a PROM whose CRC identifies it,
	// and the Bosch paths above only read registers of a chip that is not theirs.
	ms5611, err := sensors.NewMS5611(&i2cbus)
	if err == nil {
		log.Printf("MS5611 detected")
		myPressureReader = ms5611
		globalStatus.Baro_Chip = "MS5611"
		return true
	}

	// The LPS22DF has addresses of its own, 0x5D and 0x5C.
	lps22df, err := sensors.NewLPS22DF(&i2cbus)
	if err == nil {
		log.Printf("LPS22DF detected")
		myPressureReader = lps22df
		globalStatus.Baro_Chip = "LPS22DF"
		return true
	}

	return false
}

// The static pressures a barometer can read in this equipment's envelope, hPa: the
// BMP388's lower limit, about 30 000 ft, and the highest altimeter setting the pilot can
// dial. Anything else - a negative pressure from a driver's sign or overflow error, a NaN
// - is a failed read, and the last good altitude stands (RB-HLR-ALT-035).
const (
	baroMinHPa = 300.0
	baroMaxHPa = 1100.0
)

// The plausibility gates on a pressure altitude (RB-HLR-ALT-030, RB-HLR-ALT-032).
//
// baroGPSMaxDiffFt: pressure altitude and GPS altitude differ by the altimeter setting
// (27 ft/hPa: 950..1050 hPa is -1700..+1000 ft) plus the temperature error (ISA-30 C at
// 10 000 ft is about -1200 ft), so a working sensor stays inside 3000 ft. The 2026-11-28
// flight's reset BMP280 read 4933 ft off and passed the old 5000 ft limit for 10 s.
//
// baroMaxRateFpm: no aircraft this equipment flies in climbs or dives at 30 000 ft/min
// (500 ft/s); a step beyond that since the last accepted altitude, plus
// baroStepSlackFt for noise, is a fault - that 4900 ft jump came in 0.1 s. The allowance
// grows with the time since the last accepted altitude, so a sensor that recovers is
// taken back without a reconnect.
const (
	baroMaxAltitudeFt = 70000.0
	baroGPSMaxDiffFt  = 3000.0
	baroMaxRateFpm    = 30000.0
	baroStepSlackFt   = 50.0
)

// baroAltitudeImplausible says why alt, ft, cannot be a pressure altitude, or "" when
// it can. gpsAlt is used while gpsValid; prevAlt, the last accepted altitude, while
// sincePrev, the time since it was read, is above zero.
func baroAltitudeImplausible(alt float64, gpsValid bool, gpsAlt float64, prevAlt float64, sincePrev time.Duration) string {
	if alt > baroMaxAltitudeFt {
		return fmt.Sprintf("above %.0f'", baroMaxAltitudeFt)
	}
	if gpsValid && math.Abs(gpsAlt-alt) > baroGPSMaxDiffFt {
		return fmt.Sprintf("%.0f' from the GPS altitude", math.Abs(gpsAlt-alt))
	}
	if sincePrev > 0 {
		step := math.Abs(alt - prevAlt)
		if step > baroMaxRateFpm/60*sincePrev.Seconds()+baroStepSlackFt {
			return fmt.Sprintf("jumped %.0f' in %.1f s", step, sincePrev.Seconds())
		}
	}
	return ""
}

// isFinite reports whether v is a number: not NaN, not an infinity.
func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// plausiblePressure reports whether p, hPa, can be a static pressure; NaN cannot.
func plausiblePressure(p float64) bool {
	return p >= baroMinHPa && p <= baroMaxHPa
}

func tempAndPressureSender() {
	var (
		temp     float64
		press    float64
		altLast  = -9999.9
		altitude float64
		err      error
		dt       = 0.1
		failNum  uint8
		// The last accepted altitude and when it was read, for the step gate
		// (RB-HLR-ALT-032); goodAt is zero until the first one.
		goodAlt float64
		goodAt  time.Time
		// ownVs is this sensor's vertical speed, ft/min, kept while a backup barometer
		// supplies the situation.
		ownVs float32
	)
	mySituation.muBaro.Lock()
	ownVs = mySituation.BaroVerticalSpeed
	mySituation.muBaro.Unlock()

	// Initialize variables for rate of climb calc
	u := 5 / (5 + float32(dt)) // Use 5 sec decay time for rate of climb, slightly faster than typical VSI

	timer := time.NewTicker(time.Duration(1000*dt) * time.Millisecond)
	for globalSettings.BMP_Sensor_Enabled && globalStatus.BMPConnected {
		<-timer.C

		// Read temperature and pressure altitude.
		temp, err = myPressureReader.Temperature()
		if err != nil {
			addSingleSystemErrorf("pressure-sensor-temp-read", "AHRS Error: Couldn't read temperature from sensor: %s", err)
		}
		press, err = myPressureReader.Pressure()
		if err == nil && press != 0 && !plausiblePressure(press) {
			// A NaN would reach /situation, where encoding/json refuses it and every
			// frame goes out empty: the whole display would freeze (RB-HLR-ALT-035).
			err = fmt.Errorf("pressure %v hPa outside %g..%g hPa", press, baroMinHPa, baroMaxHPa)
		}
		if press == 0 || err != nil {
			// Whatever comes next starts the vertical speed afresh: the EWMA below
			// assumes one 0.1 s read between two altitudes.
			altLast = -9999.9
			if err != nil {
				addSingleSystemErrorf("pressure-sensor-pressure-read", "AHRS Error: Couldn't read pressure from sensor: %s", err)
			}
			failNum++
			if failNum > numRetries {
				//				log.Printf("AHRS Error: Couldn't read pressure from sensor %d times, closing BMP: %s", failNum, err)
				myPressureReader.Close()
				globalStatus.BMPConnected = false // Try reconnecting a little later
				errStr := "Pressure is 0"
				if err != nil {
					errStr = err.Error()
				}
				addSingleSystemErrorf("pressure-sensor-pressure-read", "AHRS Error: Couldn't read pressure from sensor: %s", errStr)
				break
			}
			continue
		}
		failNum = 0 // numRetries counts failures in a row, as for the IMU and the pitot

		if h, ok := myPressureReader.(sensors.HumidityReader); ok && h.HasHumidity() {
			hum, humError := h.Humidity()
			if humError == nil {
				mySituation.BaroHumidity = float32(hum)
			}
		}
		if proInterface, ok := myPressureReader.(sensors.AirReader); ok {
			gas, gasError := proInterface.GasResistance()
			if gasError == nil {
				mySituation.BaroGasResistance = float32(gas)
			}
			coPpm, coError := proInterface.COppm()
			if coError == nil {
				mySituation.BaroPpm = float32(coPpm)
			}
		}

		altitude = common.CalcAltitude(press, globalSettings.AltitudeOffset)
		gpsValid := isGPSValid() && mySituation.GPSAltitudeMSL != 0
		var sinceGood time.Duration
		if !goodAt.IsZero() {
			sinceGood = stratuxClock.Since(goodAt)
		}
		if why := baroAltitudeImplausible(altitude, gpsValid, float64(mySituation.GPSAltitudeMSL), goodAlt, sinceGood); why != "" {
			addSingleSystemErrorf("BaroBroken", "Barometric altitude %d' out of expected range (%s). Ignoring. Pressure sensor potentially broken.", int32(altitude), why)
			altLast = -9999.9
			continue
		}
		goodAlt, goodAt = altitude, stratuxClock.Time

		if altLast < -2000 {
			altLast = altitude // Initialize
		}
		// Assuming timer is reasonably accurate, use a regular ewma. Kept here, so the
		// rate is continuous whichever source the situation shows.
		ownVs = u*ownVs + (1-u)*float32(altitude-altLast)/(float32(dt)/60)

		// Update the Situation data, unless a backup barometer (NETWORK, RB-SERIAL)
		// supplies it (barosource.go, RB-HLR-ALT-240). The health stamp is always set.
		mySituation.muBaro.Lock()
		internalBaroTime, internalBaroAltitude = stratuxClock.Time, altitude
		mySituation.BaroTemperature = float32(temp)
		if !baroBackupActiveLocked() && !quorumIsolated(quorum.Baro, ATT_SRC_INTERNAL) {
			mySituation.BaroLastMeasurementTime = stratuxClock.Time
			mySituation.BaroPressureAltitude = float32(altitude)
			mySituation.BaroVerticalSpeed = ownVs
			mySituation.BaroSourceType = BARO_TYPE_BMP280
		}
		mySituation.muBaro.Unlock()
		altLast = altitude
	}
	//mySituation.BaroPressureAltitude = 99999
	//mySituation.BaroVerticalSpeed = 99999
}

// imuAddrs are the IMU addresses: AD0/SDO low, then high, then the two of the
// QMI8658 and LSM6DSO, the only chips looked for there.
var imuAddrs = []byte{0x68, 0x69, sensors.QMI8658_ADDR_SA0_LOW, sensors.QMI8658_ADDR_SA0_HIGH}

func initIMU(i2cbus embd.I2CBus) (ok bool) {
	for _, addr := range imuAddrs {
		imu, name, hasMag := detectIMU(&i2cbus, addr)
		if imu == nil {
			continue
		}
		magName := ""
		if hasMag {
			magName = "built into " + name
		} else {
			// An IMU without a magnetometer of its own takes a standalone one
			// if there is one on the bus (RB-01 kits: GY-271, BMM150, ...).
			if mag, err := sensors.DetectMagnetometer(&i2cbus); err == nil {
				log.Printf("IMU %s paired with magnetometer %s\n", name, mag.Name())
				imu = sensors.NewCompositeIMU(imu, mag)
				magName = mag.Name()
			} else {
				log.Printf("IMU %s: no magnetometer of its own and none on the bus\n", name)
			}
		}
		myIMUReader = imu
		globalStatus.IMU_Chip = fmt.Sprintf("%s at 0x%02x", name, addr)
		globalStatus.Mag_Chip = magName
		return true
	}
	return false
}

// detectIMU identifies and starts the IMU at addr. hasMag is false for a chip
// set without a magnetometer that is read, or one whose own is not certain
// (MPU-6500/6050, unknown MPU), so that initIMU looks for a standalone one.
// New chip IDs go after the existing ones, so the hardware already in the
// field keeps its detection order.
func detectIMU(i2cbus *embd.I2CBus, addr byte) (imu sensors.IMUReader, name string, hasMag bool) {
	// Check if the chip is the ICM-20948 or MPU-9250.
	v, err := (*i2cbus).ReadByteFromReg(addr, ICMREG_WHO_AM_I)
	if err != nil {
		if addr == imuAddrs[0] {
			log.Printf("Error identifying IMU: %s\n", err.Error())
		}
		return nil, "", false
	}

	if addr == sensors.QMI8658_ADDR_SA0_LOW || addr == sensors.QMI8658_ADDR_SA0_HIGH {
		// The QMI8658 has its ID in register 0x00, where the LSM6DSO reads 0x00
		// (FUNC_CFG_ACCESS); the LSM6DSO has its own in 0x0F.
		if v == sensors.QMI8658_WHO_AM_I_VAL {
			imu, err := sensors.NewQMI8658(i2cbus, addr)
			if err != nil {
				log.Printf("Error initializing QMI8658: %s\n", err.Error())
				return nil, "", false
			}
			log.Printf("QMI8658 detected at 0x%02x.\n", addr)
			return imu, "QMI8658", false
		}
		if id, err := (*i2cbus).ReadByteFromReg(addr, sensors.LSM6DSO_WHO_AM_I_REG); err == nil && id == sensors.LSM6DSO_WHO_AM_I_VAL {
			imu, err := sensors.NewLSM6DSO(i2cbus, addr)
			if err != nil {
				log.Printf("Error initializing LSM6DSO: %s\n", err.Error())
				return nil, "", false
			}
			log.Printf("LSM6DSO detected at 0x%02x.\n", addr)
			return imu, "LSM6DSO", false
		}
		log.Printf("Could not identify IMU at 0x%02x. reg0x00=%02x: not a QMI8658 or LSM6DSO.\n", addr, v)
		return nil, "", false
	}

	if v == MPUREG_WHO_AM_I_VAL_BMI270 {
		log.Printf("MPU detected (%02x).\n", v)
		imu, err := sensors.NewBMI270At(i2cbus, addr)
		if err == nil {
			return imu, "BMI270", false
		} else {
			log.Printf("Error identifying IMU: %s\n", err.Error())
		}
	}

	if sensors.IsITG3200ID(v) {
		log.Printf("MPU detected (%02x).\n", v)
		imu, err := sensors.NewGY85At(i2cbus, addr)
		if err == nil {
			return imu, "GY-85 (ITG-3200/3205 + ADXL345)", imu.HasMagnetometer()
		} else {
			log.Printf("Error identifying IMU: %s\n", err.Error())
		}
	}

	// The ICM-20948 and BMX160 both report their chip ID in register 0x00 (at
	// I2C address 0x68), distinguished by value; the MPU-9250 family reports
	// its ID in a different register (0x75). Check register 0x00 first, then
	// fall back to the MPU register.
	icmBmxID := v // 0x00, shared by ICM-20948 and BMX160

	switch icmBmxID {
	case BMXREG_WHO_AM_I_VAL:
		log.Println("BMX160 detected.")
		imu, err := sensors.NewBMX160At(i2cbus, addr)
		if err != nil {
			log.Printf("Error initializing BMX160: %s\n", err.Error())
			return nil, "", false
		}
		return imu, "BMX160", imu.HasMagnetometer()
	case ICMREG_WHO_AM_I_VAL:
		log.Printf("ICM-20948 detected at 0x%02x.\n", addr)
		imu, err := sensors.NewICM20948At(i2cbus, addr)
		if err != nil {
			log.Printf("Error initializing ICM-20948: %s\n", err.Error())
			return nil, "", false
		}
		return imu, "ICM-20948", true
	}

	// Fall back to the MPU-9250 family, which uses a different WHO_AM_I register.
	mpuID, err := (*i2cbus).ReadByteFromReg(addr, MPUREG_WHO_AM_I) // 0x75
	if err != nil {
		log.Printf("Error identifying IMU: %s\n", err.Error())
		return nil, "", false
	}

	switch mpuID {
	case MPUREG_WHO_AM_I_VAL, MPUREG_WHO_AM_I_VAL_9255, MPUREG_WHO_AM_I_VAL_6500,
		MPUREG_WHO_AM_I_VAL_60X0, MPUREG_WHO_AM_I_VAL_UNKNOWN:
		log.Printf("MPU detected (%02x) at 0x%02x.\n", mpuID, addr)
		imu, err := sensors.NewMPU9250At(i2cbus, addr)
		if err != nil {
			log.Printf("Error initializing MPU: %s\n", err.Error())
			return nil, "", false
		}
		// The MPU-9250/9255 carry an AK8963; the others may have nothing.
		return imu, fmt.Sprintf("MPU (%02x)", mpuID), mpuID == MPUREG_WHO_AM_I_VAL || mpuID == MPUREG_WHO_AM_I_VAL_9255
	case sensors.ICM42688_WHO_AM_I_VAL:
		log.Printf("ICM-42688-P detected at 0x%02x.\n", addr)
		imu, err := sensors.NewICM42688(i2cbus, addr)
		if err != nil {
			log.Printf("Error initializing ICM-42688-P: %s\n", err.Error())
			return nil, "", false
		}
		return imu, "ICM-42688-P", false
	}

	// Chip IDs in register 0x00 that an MPU-6050 could also read there (it
	// holds trim bits): checked only after the MPU register said it is not
	// one, and each driver confirms its chip before writing.
	switch icmBmxID {
	case BMXREG_WHO_AM_I_VAL_BMI160:
		log.Printf("BMI160 detected at 0x%02x.\n", addr)
		imu, err := sensors.NewBMX160At(i2cbus, addr)
		if err != nil {
			log.Printf("Error initializing BMI160: %s\n", err.Error())
			return nil, "", false
		}
		return imu, "BMI160", false
	case sensors.BMI08X_GYRO_CHIP_ID:
		imu, err := sensors.NewBMI08x(i2cbus, addr)
		if err != nil {
			log.Printf("Error initializing BMI088/BMI055: %s\n", err.Error())
			return nil, "", false
		}
		log.Printf("%s detected at 0x%02x.\n", imu.Name(), addr)
		return imu, imu.Name(), false
	}

	log.Printf("Could not identify IMU at 0x%02x. reg0x00=%02x, reg0x75=%02x.\n", addr, icmBmxID, mpuID)
	return nil, "", false
}


// lastIMUReadTime is the stratux clock of the last good IMU read, for the stats log.
// AHRSLastAttitudeTime is not: the GPS attitude of an installation without an IMU
// stamps it too.
var lastIMUReadTime time.Time

// magHealth is the magGate verdict of the last IMU read, which mySituation does not
// keep, for the sensors addon (publishSensorHealth).
var magHealth struct {
	sync.Mutex
	lastGood time.Time // stratux clock of the last sample magGate accepted
	why      string    // why the last sample was refused, "" if accepted
}

// noteMagSample records the magnetometer verdict of one good IMU read.
func noteMagSample(t time.Time, ok bool, why string) {
	magHealth.Lock()
	defer magHealth.Unlock()
	if ok {
		magHealth.lastGood, magHealth.why = t, ""
	} else {
		magHealth.why = why
	}
}

// resetMagHealth forgets the last connection's verdicts: a new one may be a different chip.
func resetMagHealth() {
	magHealth.Lock()
	defer magHealth.Unlock()
	magHealth.lastGood, magHealth.why = time.Time{}, ""
}

// ageMsOrNever is the stratux-clock age of t in ms, -1 for a zero t (never).
func ageMsOrNever(t time.Time) int64 {
	if t.IsZero() {
		return -1
	}
	return stratuxClock.Since(t).Milliseconds()
}

// publishSensorHealth copies into globalStatus what the RB-01 sensors addon
// (web/RB-01/addons/js/sensors.js) needs and no other field carries: sample ages,
// the magnetometer verdict, the EMS feed and the attitude sources. The addon decides
// every state from those and the rest of /status, /situation and /getSettings.
// Called once a second by updateStatus.
func publishSensorHealth() {
	globalStatus.IMU_AgeMs = ageMsOrNever(lastIMUReadTime) // written unlocked by the IMU loop, as the stats log reads it

	magHealth.Lock()
	globalStatus.Mag_AgeMs = ageMsOrNever(magHealth.lastGood)
	globalStatus.Mag_Fault = magHealth.why
	magHealth.Unlock()

	globalStatus.EMS_AgeMs = -1
	if ems.emsDataMutex != nil {
		ems.emsDataMutex.Lock()
		if !ems.lastFrame.IsZero() {
			globalStatus.EMS_AgeMs = time.Since(ems.lastFrame).Milliseconds() // wall clock, as ems.go stamps it
		}
		globalStatus.EMS_OAT_Received = ems.emsReceived["outsidetemperature"]
		ems.emsDataMutex.Unlock()
	}

	// Every source, listed in AttitudeSourcePriority or not, so the page can tell a
	// source that delivers without being listed. attitudeSourceHealth takes muAttitude.
	// Each serial input is there as SERIAL:<device> too (main/remotesensor.go).
	names := []string{ATT_SRC_INTERNAL, ATT_SRC_NETWORK, ATT_SRC_RBSERIAL}
	for _, dev := range attitudeSerialInputs() {
		names = append(names, serialSourceName(dev))
	}
	healthy := attitudeSourceHealth(names, stratuxClock.Time)
	mySituation.muAttitude.Lock()
	active, load, turn, heading := activeAttitudeSource, activeLoadSource, activeTurnSource, activeHeadingSource
	internalAge := ageMsOrNever(internalAttitudeTime)
	mySituation.muAttitude.Unlock()
	globalStatus.Attitude_Healthy = healthy
	globalStatus.Attitude_Active = active
	globalStatus.Attitude_LoadSource = load
	globalStatus.Attitude_TurnSource = turn
	globalStatus.Attitude_HeadingSource = heading
	globalStatus.Attitude_InternalAgeMs = internalAge
}

// invalidateIMUOutputs is invalidateAttitudeLocked plus the magnetometer: used when
// there is no IMU to read, at start, when the IMU is given up on and when it is switched
// off. On 2026-11-28 the IMU died in flight and the attitude, heading and G kept their
// last values for 17 minutes, MagBody included, so the EFIS fed by mag-can-bridge showed
// a frozen heading as valid.
//
// What a backup is the source of (main/attitudesource.go) stays as it is. Without that, the
// IMU dropping out would blank a backup already in use.
func invalidateIMUOutputs() {
	mySituation.muAttitude.Lock()
	invalidateAttitudeLocked()
	mySituation.muAttitude.Unlock()
	MagnetometerDataMutex.Lock()
	mySituation.MagBody.Valid = false
	MagnetometerDataMutex.Unlock()
}

// baroRateCurrent reports whether BaroVerticalSpeed is the internal barometer's and
// current, so the AHRS may take it as the vertical speed. A rejected or stopped sensor
// leaves the last value standing (7760 ft/min for the rest of the 2026-11-28 flight).
func baroRateCurrent() bool {
	mySituation.muBaro.Lock()
	defer mySituation.muBaro.Unlock()
	return globalSettings.BMP_Sensor_Enabled && globalStatus.BMPConnected &&
		mySituation.BaroSourceType == BARO_TYPE_BMP280 &&
		!mySituation.BaroLastMeasurementTime.IsZero() &&
		stratuxClock.Since(mySituation.BaroLastMeasurementTime) < time.Second
}

func sensorAttitudeSender() {
	var (
		t                    time.Time
		roll, pitch, heading float64
		mpuError, magError   error
		failNum              uint8
		// The magnetometer health, for mag-sensor-read: magSeen once it has given
		// a usable sample this run, so an IMU with no magnetometer never alerts.
		magSeen bool
		magBad  int
		// magCheck decides whether each magnetometer sample is a field.
		magCheck magGate
		// magFirst: the next accepted sample is the first of this connection. The low
		// pass starts from it, not from the X, Y, Z of the settings, which would drag
		// the envelope of a calibration started right after.
		magFirst bool
		// imu-read is up, raised when the IMU was given up on.
		imuAlerted bool
		// imuRead: the loop has read the IMU since its outputs were last invalidated.
		imuRead bool
	)

	// Until the IMU gives a first attitude there is none: zero values would draw
	// a level attitude, valid to look at (RB-HLR-ATT-380).
	invalidateIMUOutputs()

	engine := globalSettings.AHRSEngine
	s := newAHRS(engine)
	var kfield kalmanField
	m := ahrs.NewMeasurement()
	cal = make(chan (string), 1)

	// Set up loggers for analysis
	ahrswebListener, err := ahrsweb.NewKalmanListener()
	if err != nil {
		// addSingleSystemErrorf("ahrs-web-start", "AHRS Info: couldn't start ahrswebListener: %s\n", err.Error())
	} else {
		defer ahrswebListener.Close()
	}

	// Need a sampling freq faster than 10Hz
	timer := time.NewTicker(50 * time.Millisecond) // ~20Hz update.
	for {
		// Set sensor gyro calibrations
		if c, d := &globalSettings.C, &globalSettings.D; d[0]*d[0]+d[1]*d[1]+d[2]*d[2] > 0 {
			s.SetCalibrations(c, d)
			// log.Printf("AHRS Info: IMU Calibrations read from settings: accel %6f %6f %6f; gyro %6f %6f %6f\n",
			//	c[0], c[1], c[2], d[0], d[1], d[2])
		} else {
			// Do an initial calibration
			select { // Don't block if cal isn't receiving: only need one calibration in the queue at a time.
			case cal <- "cal":
			default:
			}
		}

		// Set sensor quaternion
		if f := &globalSettings.SensorQuaternion; f[0]*f[0]+f[1]*f[1]+f[2]*f[2]+f[3]*f[3] > 0 {
			s.SetSensorQuaternion(f)
		} else {
			select { // Don't block if cal isn't receiving: only need one calibration in the queue at a time.
			case cal <- "level":
			default:
			}
		}

		// Derive the magnetometer quaternion if it is still unset. It hangs off
		// the sensor quaternion, so it can only be built once that exists; the
		// "level" branch below rebuilds it whenever the AHRS is caged.
		if !common.QuaternionIsSet(globalSettings.MagSensorQuaternion) &&
			common.QuaternionIsSet(globalSettings.SensorQuaternion) {
			globalSettings.MagSensorQuaternion = makeMagOrientationQuaternion()
			log.Printf("AHRS Info: Magnetometer aligned to quaternion %v\n", globalSettings.MagSensorQuaternion)
			saveSettings()
		}

		if imuAlerted && !globalSettings.IMU_Sensor_Enabled {
			// Turned off in the settings: not a failure any more.
			removeSingleSystemError("imu-read")
			imuAlerted = false
		}

		failNum = 0
		magCheck = magGate{} // a new connection may be a different magnetometer
		magFirst = true
		resetMagHealth()     // and the sensors addon must not show the old one's verdicts
		<-timer.C
		time.Sleep(950 * time.Millisecond)
		for globalSettings.IMU_Sensor_Enabled && globalStatus.IMUConnected {
			imuRead = true
			<-timer.C

			// Switched from the UI: build the other engine and go round the
			// outer loop so it gets the calibrations and the cage.
			if globalSettings.AHRSEngine != engine {
				engine = globalSettings.AHRSEngine
				s = newAHRS(engine)
				kfield = kalmanField{}
				log.Printf("AHRS Info: engine %q\n", engine)
				break
			}

			// Process calibration and level requests
			select {
			case action := <-cal:
				log.Printf("AHRS Info: cal received action %s\n", action)
				ahrsCalibrating = true
				// "level [pitch roll]": the attitude the aircraft is at, deg;
				// level when absent (CageAHRSAt).
				var cagePitch, cageRoll float64
				if f := strings.Fields(action); len(f) == 3 && f[0] == "level" {
					cagePitch, _ = strconv.ParseFloat(f[1], 64)
					cageRoll, _ = strconv.ParseFloat(f[2], 64)
				}
				myIMUReader.Read() // Clear out the averages
				var (
					nTries uint8
					cc, dd float64
				)
				for (math.Abs(cc-1) > calCLimit || dd > calDLimit) && nTries < calMaxTries {
					st, err := calSample(timer)
					nTries++
					if err != nil {
						log.Printf("AHRS Info: IMU calibration attempt #%d: %s\n", nTries, err)
						continue
					}
					d1, d2, d3 := st.D[0], st.D[1], st.D[2]
					c1, c2, c3 := st.C[0], st.C[1], st.C[2]
					cc = math.Sqrt(c1*c1 + c2*c2 + c3*c3)
					dd = math.Sqrt(d1*d1 + d2*d2 + d3*d3)
					log.Printf("AHRS Info: IMU calibration attempt #%d: %d samples over %v, |a| %.4f g, |gyro| %.3f deg/s, sd accel %.4f %.4f %.4f g, sd gyro %.3f %.3f %.3f deg/s\n",
						nTries, st.N, calWindow, cc, dd, st.CSD[0], st.CSD[1], st.CSD[2], st.DSD[0], st.DSD[1], st.DSD[2])
					if math.Abs(cc-1) > calCLimit || dd > calDLimit {
						continue // implausible reading: try again
					}
					if strings.Contains(action, "cal") { // Calibrate gyros
						globalSettings.D = [3]float64{d1, d2, d3}
						globalSettings.GyroCalibrated = newCalibrationRecord(st.Temp, st.TempOK)
						s.SetCalibrations(nil, &globalSettings.D)
						log.Printf("AHRS Info: IMU gyro calibration: %3f %3f %3f\n", d1, d2, d3)
					}
					if strings.Contains(action, "level") { // Calibrate accel / level
						// The aircraft is at rest, so the corrected reading
						// must be 1 g: re-solve the offset of the axis carrying
						// gravity, then cage on the corrected reading.
						if axis, off, err := accelRestOffset(st.C); err != nil {
							log.Printf("AHRS Warning: accelerometer offset not updated: %s\n", err)
						} else {
							old := globalSettings.AccelOffset[axis]
							globalSettings.AccelOffset[axis] = off
							log.Printf("AHRS Info: accelerometer axis %d offset %+.4f -> %+.4f g (1 g at rest)\n", axis, old, off)
							if old != 0 && math.Abs(off-old) > restOffsetWarn {
								log.Printf("AHRS Warning: accelerometer axis %d offset moved %+.0f mg since the last cage: re-mounted, or not at rest?\n", axis, (off-old)*1000)
							}
						}
						globalSettings.C = accelCorrect(st.C)
						globalSettings.AccelCalibrated = newCalibrationRecord(st.Temp, st.TempOK)
						s.SetCalibrations(&globalSettings.C, nil)
						globalSettings.SensorQuaternion = *makeOrientationQuaternion(globalSettings.C, cagePitch, cageRoll)
						globalSettings.AHRSTrim = [2]float64{}
						s.SetSensorQuaternion(&globalSettings.SensorQuaternion)
						globalSettings.MagSensorQuaternion = makeMagOrientationQuaternion()
						s.Reset()
						log.Printf("AHRS Info: IMU accel calibration: raw %.4f %.4f %.4f -> corrected %.4f %.4f %.4f g\n",
							c1, c2, c3, globalSettings.C[0], globalSettings.C[1], globalSettings.C[2])
						log.Printf("AHRS Info: Caged at pitch %.1f roll %.1f deg to quaternion %v\n", cagePitch, cageRoll, globalSettings.SensorQuaternion)
						log.Printf("AHRS Info: Magnetometer aligned to quaternion %v\n", globalSettings.MagSensorQuaternion)
					}
					saveSettings()
				}
				ahrsCalibrating = false
				<-timer.C // Make sure we get data for the actual algorithm
			case trim := <-ahrsTrims: // POST /trimAHRS, ahrstrim.go
				total := applyAHRSTrim(trim.pitch, trim.roll)
				s.SetSensorQuaternion(&globalSettings.SensorQuaternion)
				// No s.Reset(): the Simple engine restarts level and creeps back, so on a
				// tailwheel aircraft each 0.1 deg would throw the horizon off by 10.
				trim.done <- total
			default:
			}

			// Make the IMU sensor measurements.
			t = stratuxClock.Time
			m.T = float64(t.UnixNano()/1000) / 1e6
			_, m.B1, m.B2, m.B3, m.A1, m.A2, m.A3, m.M1, m.M2, m.M3, mpuError, magError = myIMUReader.Read()
			// The AHRS gets the calibrated accelerometer; mySituation keeps
			// the raw one below, so a calibration can be refitted from a log.
			rawA := [3]float64{m.A1, m.A2, m.A3}
			corrA := accelCorrect(rawA)
			m.A1, m.A2, m.A3 = corrA[0], corrA[1], corrA[2]
			m.SValid = mpuError == nil
			m.MValid = magError == nil
			if mpuError != nil {
				log.Printf("AHRS Gyro/Accel Error: %s\n", mpuError)
				// No sample this time, so no magnetometer either: an external
				// display fed MagBody must not take the last one as current.
				MagnetometerDataMutex.Lock()
				mySituation.MagBody.Valid = false
				MagnetometerDataMutex.Unlock()
				failNum++
				if failNum > numRetries {
					log.Printf("AHRS Gyro/Accel Error: failed to read %d times, restarting: %s\n",
						failNum-1, mpuError)
					myIMUReader.Close()
					globalStatus.IMUConnected = false
					// Nothing measures the attitude any more: every display shows its
					// failure flag rather than the last values, frozen (RB-HLR-ATT-380).
					invalidateIMUOutputs()
					// The attitude function has failed: say so (RB-HLR-ALR-150).
					addSingleSystemErrorf("imu-read", "AHRS Error: the IMU stopped answering, attitude lost: %s", mpuError)
					imuAlerted = true
				}
				continue
			}
			if imuAlerted {
				// Cleared on the first good read after the reconnect (RB-HLR-ALR-160).
				removeSingleSystemError("imu-read")
				imuAlerted = false
			}
			failNum = 0
			lastIMUReadTime = stratuxClock.Time
			// RB-HLR-ATT-310/312/314: not a field, a stuck or frozen sensor, a spike.
			magOK, magWhy := false, ""
			if magError == nil {
				norm, calibrated := magGateNorm(m.M1, m.M2, m.M3)
				magOK, magWhy = magCheck.check([3]float64{m.M1, m.M2, m.M3}, norm, calibrated)
			} else {
				magWhy = magError.Error()
			}
			noteMagSample(lastIMUReadTime, magOK, magWhy) // the sensors addon (publishSensorHealth)
			if magOK {
				if magBad >= magFailReads {
					removeSingleSystemError("mag-sensor-read")
				}
				magSeen, magBad = true, 0
			} else if magSeen {
				why := magWhy
				if magError != nil {
					why = magError.Error()
				}
				if magBad++; magBad == magFailReads {
					addSingleSystemErrorf("mag-sensor-read", "AHRS Error: the magnetometer stopped giving a usable field, its heading is lost: %s", why)
				}
			}
			if magError != nil {
				if globalSettings.DEBUG {
					log.Printf("AHRS Magnetometer Error, not using for this run: %s\n", magError)
				}
				m.MValid = false
			} else if !magOK {
				// Clear MValid so the AHRS does not fuse it either: it is set
				// from magError alone above.
				if globalSettings.DEBUG {
					log.Printf("AHRS Magnetometer sample rejected: %s\n", magWhy)
				}
				m.MValid = false
			} else {
				MagnetometerDataMutex.Lock()
				magnetometerLpf := 7
				if magFirst {
					magnetometerLpf, magFirst = 0, false
				}
				magnetometerLpfd := magnetometerLpf + 1
				mySituation.Magnetometer.X = (mySituation.Magnetometer.X*float64(magnetometerLpf) + m.M1) / float64(magnetometerLpfd)
				mySituation.Magnetometer.Y = (mySituation.Magnetometer.Y*float64(magnetometerLpf) + m.M2) / float64(magnetometerLpfd)
				mySituation.Magnetometer.Z = (mySituation.Magnetometer.Z*float64(magnetometerLpf) + m.M3) / float64(magnetometerLpfd)

				if mySituation.Magnetometer.Calibrating {
					magCalReadings.Add([3]float64{mySituation.Magnetometer.X, mySituation.Magnetometer.Y, mySituation.Magnetometer.Z})
				}
				if mySituation.Magnetometer.Calibrating || mySituation.Magnetometer.AutoCal {
					if(mySituation.Magnetometer.MagMaxX<mySituation.Magnetometer.X){
						mySituation.Magnetometer.MagMaxX=mySituation.Magnetometer.X
					}
					if(mySituation.Magnetometer.MagMaxY<mySituation.Magnetometer.Y){
						mySituation.Magnetometer.MagMaxY=mySituation.Magnetometer.Y
					}
					if(mySituation.Magnetometer.MagMaxZ<mySituation.Magnetometer.Z){
						mySituation.Magnetometer.MagMaxZ=mySituation.Magnetometer.Z
					}
					if(mySituation.Magnetometer.MagMinX>mySituation.Magnetometer.X){
						mySituation.Magnetometer.MagMinX=mySituation.Magnetometer.X
					}
					if(mySituation.Magnetometer.MagMinY>mySituation.Magnetometer.Y){
						mySituation.Magnetometer.MagMinY=mySituation.Magnetometer.Y
					}
					if(mySituation.Magnetometer.MagMinZ>mySituation.Magnetometer.Z){
						mySituation.Magnetometer.MagMinZ=mySituation.Magnetometer.Z
					}
				}
				mySituation.MagBody = magBodyField()
				MagnetometerDataMutex.Unlock()
			}
			if !m.MValid {
				MagnetometerDataMutex.Lock()
				mySituation.MagBody.Valid = false
				MagnetometerDataMutex.Unlock()
			}

			// Make the GPS measurements.
			m.TW = float64(mySituation.GPSLastGroundTrackTime.UnixNano()/1000) / 1e6
			m.WValid = isGPSGroundTrackValid()
			if m.WValid {
				m.W1 = mySituation.GPSGroundSpeed * math.Sin(float64(mySituation.GPSTrueCourse)*ahrs.Deg)
				m.W2 = mySituation.GPSGroundSpeed * math.Cos(float64(mySituation.GPSTrueCourse)*ahrs.Deg)
				if baroRateCurrent() {
					m.W3 = float64(mySituation.BaroVerticalSpeed * 60 / 6076.12)
				} else {
					m.W3 = float64(mySituation.GPSVerticalSpeed) * 3600 / 6076.12
				}
			}
			// The compass below wants the raw sample; the Kalman engine wants
			// the calibrated field in uT, referenced to the local field.
			magRaw := [3]float64{m.M1, m.M2, m.M3}
			magUsable := m.MValid // of the compass: kalmanMagnetometer below has its own conditions
			magSwing.sample(t, [3]float64{m.B1, m.B2, m.B3}, corrA, magRaw, magUsable) // axis discovery, when one is on
			if engine == "kalman" && m.MValid {
				ok := false
				if field, known := kfield.update(s); known {
					m.M1, m.M2, m.M3, ok = kalmanMagnetometer(m.M1, m.M2, m.M3, field)
				}
				m.MValid = ok
			}

			// Run the AHRS calculations.
			s.Compute(m)

			// If we have valid AHRS info, then update mySituation.
			mySituation.muAttitude.Lock()
			// IMU die temperature, logged for gyro drift analysis.
			if t, ok := myIMUReader.(sensors.IMUTemperature); ok {
				mySituation.AHRSTemperature = t.Temperature()
			}
			// Raw accelerometer (g) and gyro (deg/s) of this sample, as the
			// driver delivers them: chip frame, gyro before the AHRS subtracts
			// D. Written whether or not the attitude is valid, so the log keeps
			// the sensor data exactly when the AHRS is struggling.
			mySituation.AHRSAccX = rawA[0]
			mySituation.AHRSAccY = rawA[1]
			mySituation.AHRSAccZ = rawA[2]
			mySituation.AHRSGyroX = m.B1
			mySituation.AHRSGyroY = m.B2
			mySituation.AHRSGyroZ = m.B3
			// Only the source of a function writes its fields (main/attitudesource.go):
			// this loop when INTERNAL is it. MagBody stays this sensor's whatever the
			// source.
			internalActive := attitudeSourceIs(ATT_SRC_INTERNAL)
			internalReports := internalOwnsAttitudeLocked()
			if s.Valid() {
				roll, pitch, heading = s.RollPitchHeading()
				internalAttitudeTime = t
				internalRoll, internalPitch = roll/ahrs.Deg, pitch/ahrs.Deg
				if internalActive {
					mySituation.AHRSRoll = roll / ahrs.Deg
					mySituation.AHRSPitch = pitch / ahrs.Deg
					mySituation.AHRSGyroHeading = heading
					if !isAHRSInvalidValue(heading) {
						mySituation.AHRSGyroHeading /= ahrs.Deg
					}
				}
				// Hold the previous heading when the sample is unusable, rather
				// than feeding a rejected vector into the smoother.
				if magUsable {
					MagnetometerDataMutex.Lock()
					if mySituation.MagBody.Valid {
					magHeading := HeadingFromMag(pitch/ahrs.Deg,
						roll/ahrs.Deg,
						magRaw[0],
						magRaw[1],
						magRaw[2],
						mySituation.Magnetometer.MagMinX,mySituation.Magnetometer.MagMaxX,
						mySituation.Magnetometer.MagMinY,mySituation.Magnetometer.MagMaxY,
						mySituation.Magnetometer.MagMinZ,mySituation.Magnetometer.MagMaxZ,
						mySituation.Magnetometer.Offset,
						true,
						internalMagHeading)
					mySituation.Magnetometer.Heading = magHeading
					setInternalHeadingLocked(magHeading, true, t)
					} else {
						// No calibration, or one in progress (RB-HLR-HDG-090)
						mySituation.Magnetometer.Heading = ahrs.Invalid
						invalidateInternalHeadingLocked()
					}
					MagnetometerDataMutex.Unlock()
				} else if magBad >= magFailReads {
					// mag-sensor-read is up: the held heading is no longer one.
					invalidateInternalHeadingLocked()
				}
				if activeLoadSource == ATT_SRC_INTERNAL {
					mySituation.AHRSSlipSkid = s.SlipSkid()
					mySituation.AHRSGLoad = s.GLoad()
					updateGLoadExtremesLocked(mySituation.AHRSGLoad)
				}
				if activeTurnSource == ATT_SRC_INTERNAL {
					mySituation.AHRSTurnRate = s.RateOfTurn()
				}
				if internalActive {
					mySituation.AHRSLastAttitudeTime = t
				}
			} else {
				invalidateAttitudeLocked()
				// The Simple AHRS is invalid only when its arithmetic broke and
				// it needs restarting; the Kalman filter is invalid while it is
				// still converging and has to be left running.
				if engine != "kalman" {
					s.Reset()
				}
			}
			mySituation.muAttitude.Unlock()

			// Send whether or not valid - the function will invalidate the values as
			// appropriate. Not while a backup is the source: it sends its own.
			if internalReports {
				makeAHRSGDL90Report()
				makeAHRSSimReport()
				makeAHRSLevilReport()
			}

			// Send to AHRS debugging server.
			if ahrswebListener != nil {
				if err = ahrswebListener.Send(s.GetState(), m); err != nil {
					log.Printf("AHRS Error: couldn't write to ahrsweb: %s\n", err)
					ahrswebListener = nil
				}
			}

			// Log it to csv for later analysis.
			if globalSettings.AHRSLog && du.NewDiskUsage("/").Usage() < 0.95 {
				// Start a recording only with a GPS fix: by then the system
				// clock, which names the file and fills Timestamp, has been set
				// from the GPS (the Pi has no RTC).  A fix lost later does not
				// stop it.
				if analysisLogger == nil && isGPSValid() {
					analysisFilename := fmt.Sprintf("sensors_%s.csv", time.Now().Format("20060102_150405"))
					logMap = s.GetLogMap()
					updateExtraLogging()
					analysisLogger = ahrs.NewAHRSLogger(filepath.Join(logDirf, analysisFilename), logMap)
				}

				if analysisLogger != nil {
					updateExtraLogging()
					analysisLogger.Log()
				}
			} else {
				analysisLogger = nil
			}
		}

		if imuRead && !(globalSettings.IMU_Sensor_Enabled && globalStatus.IMUConnected) {
			// Switched off in the settings, or lost: its last values are not current (#286).
			// Here and not in the settings handler, because a read may still be under way
			// there. Once and not at each turn: without an IMU gpsAttitudeSender may write
			// the attitude.
			imuRead = false
			invalidateIMUOutputs()
		}
	}
}

// CalibrationRecord tells when a calibration was taken and at what IMU die
// temperature, so that a stale one - taken cold and used warm, see the gyro
// zero-rate drift - can be recognised.  The zero value means "never".
type CalibrationRecord struct {
	Time time.Time // UTC, from the system clock
	// TimeFromGPS is whether the system clock had been set from GPS when Time
	// was taken.  The Pi has no RTC: without a fix since boot (e.g. indoors)
	// the clock is the last shutdown time plus uptime and Time can be off by
	// days.
	TimeFromGPS bool
	// Temperature is the IMU die temperature in degC (AHRSTemperature), or nil
	// when there was no IMU reporting one.  For the magnetometer record it is
	// still the IMU die on the same board: the magnetometer has no sensor.
	Temperature *float64
}

// String gives the record a column in the datalog settings table.
func (r CalibrationRecord) String() string {
	b, err := json.Marshal(r)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// newCalibrationRecord stamps a calibration taken now at die temperature
// temp; ok false records the temperature as unknown.
func newCalibrationRecord(temp float64, ok bool) CalibrationRecord {
	r := CalibrationRecord{Time: time.Now().UTC(), TimeFromGPS: stratuxClock.HasRealTimeReference()}
	if ok {
		r.Temperature = &temp
	}
	return r
}

// imuTemperature returns the IMU die temperature from the AHRS loop's last
// sample, for callers on other goroutines (the HTTP handlers).
func imuTemperature() (float64, bool) {
	if !globalStatus.IMUConnected {
		return 0, false
	}
	if _, ok := myIMUReader.(sensors.IMUTemperature); !ok {
		return 0, false
	}
	mySituation.muAttitude.Lock()
	defer mySituation.muAttitude.Unlock()
	// Zero is the field's initial value: no sample has been taken yet.
	return mySituation.AHRSTemperature, mySituation.AHRSTemperature != 0
}

// kalmanMagBiasSigma is the prior on the Kalman engine's magnetometer bias,
// uT.  The hard iron is removed by the /magnetometer envelope before the
// sample reaches the filter, so what is left is the calibration's residual;
// a 20 degree heading error is 8 uT, so this is what lets the magnetometer
// carry heading at all.
const kalmanMagBiasSigma = 3.0

// kalmanConfig is the Kalman engine's configuration, the local field aside
// (kalmanField). goflying's own GyroSigma and MagSigma defaults, its tuning for
// aerobatic figures, stand.
func kalmanConfig() map[string]float64 {
	return map[string]float64{
		"MagBiasSigma": kalmanMagBiasSigma,
		// Roll and pitch known to this many degrees (1 sigma) count as a
		// usable attitude, as the Simple AHRS, which never gates, is.
		"MaxAttitudeSigma": 10,
	}
}

// newAHRS returns the attitude engine AHRSEngine selects: goflying's Simple
// AHRS, or its Kalman filter, which also fuses the magnetometer (see
// kalmanMagnetometer and kalmanField).
func newAHRS(engine string) ahrs.AHRSProvider {
	/* To be Flight tested before releasing, as the Kalman engine is not yet fully tuned for the RB IMU.
	if engine == "kalman" {
		k := ahrs.NewKalmanAHRS()
		k.SetConfig(kalmanConfig())
		return k
	}
	*/
	return ahrs.NewSimpleAHRS()
}

// kalmanField keeps the Kalman engine referenced to the local geomagnetic
// field: MagField/MagDip from the settings, or the World Magnetic Model at
// the GPS position, followed as the aircraft moves.
type kalmanField struct {
	field, dip float64 // as last handed to the filter
}

// update returns the field magnitude the magnetometer sample is to be scaled
// to, or known=false while there is neither a setting nor a fix to estimate
// it from.  The filter is reconfigured in place when the reference moves.
func (k *kalmanField) update(s ahrs.AHRSProvider) (field float64, known bool) {
	f, d := globalSettings.MagField, globalSettings.MagDip
	if f <= 0 || d == 0 {
		if !isGPSValid() {
			return 0, false
		}
		var ok bool
		if f, d, ok = localMagField(mySituation.GPSLatitude, mySituation.GPSLongitude); !ok {
			return 0, false
		}
	}
	if math.Abs(f-k.field) > 0.5 || math.Abs(d-k.dip) > 0.5 {
		if k.field == 0 {
			log.Printf("AHRS Info: Kalman engine referenced to a %.1f uT field dipping %.0f deg\n", f, d)
		}
		k.field, k.dip = f, d
		s.SetConfig(map[string]float64{"MagField": f, "MagDip": d})
	}
	return f, true
}

// magBodyField puts the smoothed situation vector through RB-01's own compass
// calibration (envelope + MagSensorQuaternion) into the body frame, scaled to
// the local field: MagField, else the World Magnetic Model at the GPS fix, else a
// nominal 50 uT (the magnitude does not move the heading). The heading Offset
// is not applied. Call with MagnetometerDataMutex held.
func magBodyField() MagBodyData {
	md := mySituation.Magnetometer
	field := globalSettings.MagField
	if field <= 0 {
		field = 50.0
		if isGPSValid() {
			if f, _, ok := localMagField(mySituation.GPSLatitude, mySituation.GPSLongitude); ok {
				field = f
			}
		}
	}
	if !md.calibrated() {
		return MagBodyData{} // RB-HLR-HDG-090
	}
	x, y, z, ok := common.BodyFieldFromMag(md.X, md.Y, md.Z,
		md.MagMinX, md.MagMaxX, md.MagMinY, md.MagMaxY, md.MagMinZ, md.MagMaxZ,
		globalSettings.MagSensorQuaternion, field)
	return MagBodyData{X: x, Y: y, Z: z, Valid: ok}
}

// kalmanMagnetometer turns a raw magnetometer sample into what the Kalman
// engine expects: the calibrated field, scaled to the local magnitude in uT,
// in the accelerometer chip frame, so that the sensor quaternion applies to
// it as it does to the gyro and accelerometer.  ok is false while the
// magnetometer is uncalibrated or its alignment unknown; the filter then
// runs without it.
func kalmanMagnetometer(m1, m2, m3, field float64) (x, y, z float64, ok bool) {
	if !common.QuaternionIsSet(globalSettings.MagSensorQuaternion) ||
		!common.QuaternionIsSet(globalSettings.SensorQuaternion) {
		return 0, 0, 0, false
	}
	MagnetometerDataMutex.Lock()
	md := mySituation.Magnetometer
	MagnetometerDataMutex.Unlock()
	if !md.settled() {
		return 0, 0, 0, false
	}
	cx, cy, cz := common.CalibrateFromMag(m1, m2, m3,
		md.MagMinX, md.MagMaxX, md.MagMinY, md.MagMaxY, md.MagMinZ, md.MagMaxZ, true)
	// MagSensorQuaternion = SensorQuaternion (x) q_axis: take SensorQuaternion
	// back off to land in the accelerometer chip frame.
	q := common.QuaternionUnit(common.QuaternionProduct(
		common.QuaternionConjugate(common.QuaternionUnit(globalSettings.SensorQuaternion)),
		globalSettings.MagSensorQuaternion))
	x, y, z = common.QuaternionRotateVector(q, cx, cy, cz)
	return x * field, y * field, z * field, true
}

func updateExtraLogging() {
	// Wall-clock time of the row, Unix seconds UTC to the microsecond.
	logMap["Timestamp"] = float64(time.Now().UnixNano()/1000) / 1e6
	logMap["GPSNACp"] = float64(mySituation.GPSNACp)
	logMap["GPSTrueCourse"] = mySituation.GPSTrueCourse
	logMap["GPSVerticalAccuracy"] = mySituation.GPSVerticalAccuracy
	logMap["GPSHorizontalAccuracy"] = mySituation.GPSHorizontalAccuracy
	logMap["GPSLatitude"] = mySituation.GPSLatitude
	logMap["GPSLongitude"] = mySituation.GPSLongitude
	if !mySituation.GPSTime.IsZero() {
		logMap["GPSTime"] = float64(mySituation.GPSTime.UTC().Unix())
	} else {
		logMap["GPSTime"] = 0.0
	}
	logMap["GPSLastFixTimeSinceMidnight"] = float64(mySituation.GPSLastFixSinceMidnightUTC)
	logMap["GPSAltitudeMSL"] = mySituation.GPSAltitudeMSL
	logMap["GPSFixQuality"] = float64(mySituation.GPSFixQuality)
	logMap["BaroPressureAltitude"] = float64(mySituation.BaroPressureAltitude)
	logMap["BaroVerticalSpeed"] = float64(mySituation.BaroVerticalSpeed)
}

// makeOrientationQuaternion returns the sensor quaternion that maps g, the
// accelerometer reading at rest, onto the gravity reaction of an aircraft at
// the given attitude (deg; 0, 0 = level), with the IMUMapping forward axis
// kept as close to the nose as the tilt allows.
func makeOrientationQuaternion(g [3]float64, pitchDeg, rollDeg float64) (f *[4]float64) {
	if globalSettings.IMUMapping[0] == 0 { // if unset, default to some standard orientation
		globalSettings.IMUMapping[0] = -1 // +2 for RY836AI
	}

	// This is the "forward direction" chosen during the orientation process.
	var x *[3]float64 = new([3]float64)
	if globalSettings.IMUMapping[0] < 0 {
		x[-globalSettings.IMUMapping[0]-1] = -1
	} else {
		x[+globalSettings.IMUMapping[0]-1] = +1
	}

	// Normalize the gravity vector to be 1 G.
	z, _ := ahrs.MakeUnitVector(g)

	// The specific force an accelerometer at rest reads, in goflying's body
	// frame (x nose, y left wing, z up), for pitch nose-up and roll right
	// wing down: up, tilted forward by the pitch and toward the raised left
	// wing by the roll.
	th, ph := pitchDeg*ahrs.Deg, rollDeg*ahrs.Deg
	up := [3]float64{math.Sin(th), math.Sin(ph) * math.Cos(th), math.Cos(ph) * math.Cos(th)}

	rotmat, _ := ahrs.MakeHardSoftRotationMatrix(*z, *x, up, [3]float64{1, 0, 0})
	// Not ahrs.RotationMatrixToQuaternion: it divides by sqrt(1+trace)/2,
	// which is 0 for the 180-degree turn a flat board with the default
	// IMUMapping (-1, forward = -X) needs - NaN - and returns a quaternion
	// short of unit length near it, which the AHRS does not renormalise.
	q := common.QuaternionUnit(common.RotationMatrixToQuaternion(*rotmat))
	f = &q
	return
}

// calStats is the IMU averaged over a calibration window.
type calStats struct {
	D, C     [3]float64 // mean gyro, deg/s, and raw accelerometer, g
	DSD, CSD [3]float64 // their per-axis standard deviations
	Temp     float64    // mean IMU die temperature, degC
	TempOK   bool       // whether the IMU reports one
	N        int        // samples read
}

// calSample averages the IMU over calWindow, read at the AHRS rate, so that
// a calibration rests on ~100 samples instead of one. The drivers that
// already average between reads (MPU-9250, ICM-20948, BMX160) simply get
// averaged further.
func calSample(timer *time.Ticker) (st calStats, err error) {
	var sd, sc, sdd, scc [3]float64
	var sT float64
	nT := 0
	tc, hasT := myIMUReader.(sensors.IMUTemperature)
	for deadline := time.Now().Add(calWindow); time.Now().Before(deadline); {
		<-timer.C
		_, d1, d2, d3, c1, c2, c3, _, _, _, e, _ := myIMUReader.Read()
		if e != nil {
			continue
		}
		d := [3]float64{d1, d2, d3}
		c := [3]float64{c1, c2, c3}
		for i := 0; i < 3; i++ {
			sd[i] += d[i]
			sdd[i] += d[i] * d[i]
			sc[i] += c[i]
			scc[i] += c[i] * c[i]
		}
		if hasT {
			sT += tc.Temperature()
			nT++
		}
		st.N++
	}
	// At the 20 Hz AHRS rate the window holds 100 samples; half is plenty.
	if want := int(calWindow / (50 * time.Millisecond)); st.N < want/2 {
		return st, fmt.Errorf("only %d good IMU samples in %v", st.N, calWindow)
	}
	n := float64(st.N)
	for i := 0; i < 3; i++ {
		st.D[i], st.C[i] = sd[i]/n, sc[i]/n
		st.DSD[i] = math.Sqrt(math.Max(0, sdd[i]/n-st.D[i]*st.D[i]))
		st.CSD[i] = math.Sqrt(math.Max(0, scc[i]/n-st.C[i]*st.C[i]))
	}
	if nT > 0 {
		st.Temp, st.TempOK = sT/float64(nT), true
	}
	return st, nil
}

// accelGain returns the stored gain of accelerometer axis i; zero - a
// stratux.conf from before the setting existed - reads as 1.
func accelGain(i int) float64 {
	if g := globalSettings.AccelGain[i]; g != 0 {
		return g
	}
	return 1
}

// accelCorrect applies the accelerometer calibration, AccelGain and
// AccelOffset, to a raw sample: (raw - offset) / gain per axis, in the
// driver's frame. The default (0 gain, 0 offset) leaves the sample as is.
func accelCorrect(a [3]float64) (c [3]float64) {
	for i := 0; i < 3; i++ {
		c[i] = (a[i] - globalSettings.AccelOffset[i]) / accelGain(i)
	}
	return
}

// accelRestOffset returns the zero offset of the accelerometer axis that
// carries gravity at rest, solved so that the corrected reading a is exactly
// 1 g, the gains and the other two offsets held. One attitude cannot tell a
// gain from an offset, but at rest that axis is close to vertical, so the
// constraint fixes its offset almost one for one - and that is the offset
// that drifts (temperature, re-mounting) while the gains stay put. Without a
// gain from a flight fit, the gain stays 1 and the G-meter error drops from
// the ~8 % a divide-by-|C| gives to ~3 % (the test aircraft, 2026-10-17 flights).
func accelRestOffset(a [3]float64) (axis int, offset float64, err error) {
	for i := 1; i < 3; i++ {
		if math.Abs(a[i]) > math.Abs(a[axis]) {
			axis = i
		}
	}
	rest := 1.0
	for i := 0; i < 3; i++ {
		if i != axis {
			c := (a[i] - globalSettings.AccelOffset[i]) / accelGain(i)
			rest -= c * c
		}
	}
	if rest <= 0 {
		return axis, 0, fmt.Errorf("the other axes already read %.3f g", math.Sqrt(1-rest))
	}
	offset = a[axis] - math.Copysign(accelGain(axis)*math.Sqrt(rest), a[axis])
	if math.Abs(offset) > restOffsetLimit {
		return axis, offset, fmt.Errorf("axis %d would need %+.3f g, more than %.2f g: not at rest, or wrong AccelGain", axis, offset, restOffsetLimit)
	}
	return axis, offset, nil
}

// makeMagOrientationQuaternion composes the magnetometer alignment out of the
// two rotations that separate the magnetometer die from the aircraft:
//
//	MagSensorQuaternion = SensorQuaternion (x) qAxis
//
//	qAxis            magnetometer die -> accelerometer die (how the part is laid out)
//	SensorQuaternion accelerometer die -> aircraft body    (how the board is mounted)
//
// qAxis comes from the MagAxisMapping rows - a signed axis permutation or any
// proper rotation, e.g. the one fitted from a flight; all-zero rows mean
// identity. Because the result hangs off SensorQuaternion, caging the AHRS
// realigns the compass too, and the rows are what persists across cages.
func makeMagOrientationQuaternion() [4]float64 {
	// Nothing to hang off yet: stay unset so it is derived after the cage.
	if !common.QuaternionIsSet(globalSettings.SensorQuaternion) {
		return [4]float64{0, 0, 0, 0}
	}

	axis := [4]float64{1, 0, 0, 0} // identity

	mx := globalSettings.MagAxisMappingX
	my := globalSettings.MagAxisMappingY
	mz := globalSettings.MagAxisMappingZ

	if mx != [3]float64{} || my != [3]float64{} || mz != [3]float64{} {
		if q, ok := common.MagAxisMappingToQuaternion(mx, my, mz); ok {
			axis = q
			log.Printf("AHRS Info: magnetometer die orientation quaternion %v\n", axis)
		} else {
			log.Printf("AHRS Error: MagAxisMapping %v %v %v is not a rotation "+
				"(a reflection or a scale has no quaternion); using identity\n", mx, my, mz)
		}
	}

	return common.QuaternionUnit(
		common.QuaternionProduct(globalSettings.SensorQuaternion, axis))
}

// This is used in the orientation process where the user specifies the forward and up directions.
func getMinAccelDirection() (i int, err error) {
	_, _, _, _, a1, a2, a3, _, _, _, err, _ := myIMUReader.ReadOne()
	if err != nil {
		return
	}
	log.Printf("AHRS Info: sensor orientation accels %1.3f %1.3f %1.3f\n", a1, a2, a3)
	switch {
	case math.Abs(a1) > math.Abs(a2) && math.Abs(a1) > math.Abs(a3):
		if a1 > 0 {
			i = 1
		} else {
			i = -1
		}
	case math.Abs(a2) > math.Abs(a3) && math.Abs(a2) > math.Abs(a1):
		if a2 > 0 {
			i = 2
		} else {
			i = -2
		}
	case math.Abs(a3) > math.Abs(a1) && math.Abs(a3) > math.Abs(a2):
		if a3 > 0 {
			i = 3
		} else {
			i = -3
		}
	default:
		err = fmt.Errorf("couldn't determine biggest accel from %1.3f %1.3f %1.3f", a1, a2, a3)
	}

	return
}

// CageAHRS sends a signal to the AHRSProvider that it should recalibrate and reset its level orientation.
func CageAHRS() {
	CageAHRSAt(0, 0)
}

// CageAHRSAt cages the AHRS with the aircraft at rest at the given attitude,
// deg (pitch nose up, roll right wing down): a tailwheel aircraft can be caged
// in the hangar at its ground attitude instead of with the tail raised.
func CageAHRSAt(pitch, roll float64) {
	cal <- fmt.Sprintf("level %.3f %.3f", pitch, roll)
}

// CageAHRS sends a signal to the AHRSProvider that it should recalibrate and reset its level orientation.
func CalibrateAHRS() {
	cal <- "cal"
}

// ResetAHRSGLoad resets the min and max to the current G load value, or to none while there
// is no load factor: then they start with the next one.
func ResetAHRSGLoad() {
	mySituation.muAttitude.Lock()
	defer mySituation.muAttitude.Unlock()
	if isAHRSInvalidValue(mySituation.AHRSGLoad) {
		resetGLoadExtremesLocked()
		return
	}
	mySituation.AHRSGLoadMax = mySituation.AHRSGLoad
	mySituation.AHRSGLoadMin = mySituation.AHRSGLoad
}

func updateAHRSStatus() {
	var (
		msg    uint8
		imu    bool
		ticker *time.Ticker
	)

	ticker = time.NewTicker(250 * time.Millisecond)

	for {
		<-ticker.C
		msg = 0

		// GPS ground track valid?
		if isGPSGroundTrackValid() {
			msg++
		}
		// IMU is being used
		imu = globalSettings.IMU_Sensor_Enabled && globalStatus.IMUConnected
		if imu {
			msg += 1 << 1
		}
		// BMP is being used
		if (globalSettings.BMP_Sensor_Enabled && globalStatus.BMPConnected) || isTempPressValid() {
			msg += 1 << 2
		}
		// IMU is doing a calibration
		if ahrsCalibrating {
			msg += 1 << 3
		}
		// Logging to csv
		if imu && analysisLogger != nil {
			msg += 1 << 4
		}
		// The attitude is the GPS estimate of an installation without an IMU
		if !globalSettings.IMU_Sensor_Enabled && !gpsAttitudeTime.IsZero() &&
			stratuxClock.Since(gpsAttitudeTime) < time.Second {
			msg += 1 << 5
		}
		mySituation.AHRSStatus = msg
	}
}

func isAHRSInvalidValue(val float64) bool {
	return math.Abs(val-ahrs.Invalid) < 0.01
}
