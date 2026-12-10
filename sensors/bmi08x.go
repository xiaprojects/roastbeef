package sensors

import (
	"fmt"
	"time"

	"github.com/kidoman/embd"
)

// Bosch BMI088 and BMI055: a gyro die and an accelerometer die in one package,
// each with its own I2C address. The gyro is the same on both (chip ID 0x0F);
// the accelerometer tells them apart.
const (
	BMI08X_GYRO_CHIP_ID = 0x0F // register 0x00 of the gyro, both chips
	BMI088_ACC_CHIP_ID  = 0x1E // register 0x00 of the BMI088 accelerometer
	BMI055_ACC_CHIP_ID  = 0xFA // register 0x00 of the BMI055 accelerometer

	bmi08xGyroRegRate   = 0x02 // X, Y, Z little-endian
	bmi08xGyroRegRange  = 0x0F
	bmi08xGyroRegBW     = 0x10
	bmi08xGyroRegLPM1   = 0x11
	bmi08xGyroRegReset  = 0x14
	bmi08xSoftReset     = 0xB6
	bmi08xGyroRange500  = 0x02
	bmi08xGyroBW100Hz12 = 0x05 // 100 Hz output, 12 Hz filter bandwidth

	bmi088AccRegData    = 0x12 // X, Y, Z little-endian, 16 bit
	bmi088AccRegTempMSB = 0x22
	bmi088AccRegConf    = 0x40
	bmi088AccRegRange   = 0x41
	bmi088AccRegPwrConf = 0x7C
	bmi088AccRegPwrCtrl = 0x7D
	bmi088AccRegReset   = 0x7E
	bmi088AccConf50Hz   = 0x09<<4 | 0x07 // OSR2, 50 Hz: about 9 Hz bandwidth
	bmi088AccRange12g   = 0x02
	bmi088AccOn         = 0x04
	bmi088AccActive     = 0x00

	bmi055AccRegData  = 0x02 // X, Y, Z 12 bit left-aligned, little-endian
	bmi055AccRegTemp  = 0x08
	bmi055AccRegRange = 0x0F
	bmi055AccRegBW    = 0x10
	bmi055AccRegLPW   = 0x11
	bmi055AccRegReset = 0x14
	bmi055AccRange8g  = 0x08
	bmi055AccBW7Hz8   = 0x08 // 7.81 Hz bandwidth
)

// Accelerometer addresses of both chips: SDO1 low, then high.
var bmi08xAccAddrs = []byte{0x18, 0x19}

// BMI08x is a BMI088 or BMI055, polled by the AHRS loop.
type BMI08x struct {
	bus       *embd.I2CBus
	gyroAddr  byte
	accAddr   byte
	bmi088    bool    // false: BMI055
	gyroScale float64 // deg/s per LSB
	accScale  float64 // g per LSB
	lastRead  time.Time
	lastTemp  float64
}

// NewBMI08x identifies and starts a BMI088 or BMI055 whose gyro is at gyroAddr
// (0x68 or 0x69). Both dies are identified before anything is written, so an
// MPU-6050 whose register 0x00 happens to read 0x0F is left alone.
func NewBMI08x(i2cbus *embd.I2CBus, gyroAddr byte) (*BMI08x, error) {
	b := *i2cbus
	id, err := b.ReadByteFromReg(gyroAddr, 0x00)
	if err != nil {
		return nil, err
	}
	if id != BMI08X_GYRO_CHIP_ID {
		return nil, fmt.Errorf("BMI08x: gyro chip ID 0x%02x at 0x%02x, want 0x%02x", id, gyroAddr, BMI08X_GYRO_CHIP_ID)
	}
	m := &BMI08x{bus: i2cbus, gyroAddr: gyroAddr, lastRead: time.Now()}
	for _, a := range bmi08xAccAddrs {
		accID, err := b.ReadByteFromReg(a, 0x00)
		if err != nil {
			continue
		}
		switch accID {
		case BMI088_ACC_CHIP_ID:
			m.accAddr, m.bmi088 = a, true
		case BMI055_ACC_CHIP_ID:
			m.accAddr = a
		default:
			continue
		}
		break
	}
	if m.accAddr == 0 {
		return nil, fmt.Errorf("BMI08x: gyro at 0x%02x but no BMI088/BMI055 accelerometer at 0x18 or 0x19", gyroAddr)
	}

	// Gyro: reset, normal mode, +/-500 deg/s, 100 Hz with a 12 Hz filter.
	if err := b.WriteByteToReg(gyroAddr, bmi08xGyroRegReset, bmi08xSoftReset); err != nil {
		return nil, err
	}
	time.Sleep(35 * time.Millisecond) // 30 ms after a soft reset
	for _, w := range [][2]byte{{bmi08xGyroRegLPM1, 0x00}, {bmi08xGyroRegRange, bmi08xGyroRange500}, {bmi08xGyroRegBW, bmi08xGyroBW100Hz12}} {
		if err := b.WriteByteToReg(gyroAddr, w[0], w[1]); err != nil {
			return nil, err
		}
	}
	if m.bmi088 {
		m.gyroScale = 500.0 / 32768.0
		if err := m.startBMI088Acc(); err != nil {
			return nil, err
		}
	} else {
		m.gyroScale = 1 / 65.6
		if err := m.startBMI055Acc(); err != nil {
			return nil, err
		}
	}
	time.Sleep(50 * time.Millisecond)
	return m, nil
}

// startBMI088Acc: the accelerometer powers up suspended and must be switched
// on with ACC_PWR_CTRL before it measures.
func (m *BMI08x) startBMI088Acc() error {
	b := *m.bus
	if err := b.WriteByteToReg(m.accAddr, bmi088AccRegReset, bmi08xSoftReset); err != nil {
		return err
	}
	time.Sleep(2 * time.Millisecond)
	steps := []struct {
		reg, v byte
		wait   time.Duration
	}{
		{bmi088AccRegPwrConf, bmi088AccActive, 5 * time.Millisecond},
		{bmi088AccRegPwrCtrl, bmi088AccOn, 5 * time.Millisecond},
		{bmi088AccRegConf, bmi088AccConf50Hz, time.Millisecond},
		{bmi088AccRegRange, bmi088AccRange12g, time.Millisecond},
	}
	for _, s := range steps {
		if err := b.WriteByteToReg(m.accAddr, s.reg, s.v); err != nil {
			return err
		}
		time.Sleep(s.wait)
	}
	// 2^(range+1) * 1.5 g full scale over 32768 counts.
	m.accScale = 12.0 / 32768.0
	return nil
}

func (m *BMI08x) startBMI055Acc() error {
	b := *m.bus
	if err := b.WriteByteToReg(m.accAddr, bmi055AccRegReset, bmi08xSoftReset); err != nil {
		return err
	}
	time.Sleep(3 * time.Millisecond) // 1.8 ms after a soft reset
	for _, w := range [][2]byte{{bmi055AccRegLPW, 0x00}, {bmi055AccRegRange, bmi055AccRange8g}, {bmi055AccRegBW, bmi055AccBW7Hz8}} {
		if err := b.WriteByteToReg(m.accAddr, w[0], w[1]); err != nil {
			return err
		}
	}
	m.accScale = 0.00391 // 3.91 mg/LSB at +/-8 g, 12 bit
	return nil
}

func (m *BMI08x) sample() (gx, gy, gz, ax, ay, az float64, err error) {
	b := *m.bus
	g := make([]byte, 6)
	if err = b.ReadFromReg(m.gyroAddr, bmi08xGyroRegRate, g); err != nil {
		return
	}
	gx, gy, gz = le16s(g[0:])*m.gyroScale, le16s(g[2:])*m.gyroScale, le16s(g[4:])*m.gyroScale
	a := make([]byte, 6)
	if m.bmi088 {
		if err = b.ReadFromReg(m.accAddr, bmi088AccRegData, a); err != nil {
			return
		}
		ax, ay, az = le16s(a[0:])*m.accScale, le16s(a[2:])*m.accScale, le16s(a[4:])*m.accScale
		return
	}
	if err = b.ReadFromReg(m.accAddr, bmi055AccRegData, a); err != nil {
		return
	}
	// 12 bit in the top of each 16-bit word; bit 0 of the LSB is new_data.
	ax = float64(int16(uint16(a[1])<<8|uint16(a[0]))>>4) * m.accScale
	ay = float64(int16(uint16(a[3])<<8|uint16(a[2]))>>4) * m.accScale
	az = float64(int16(uint16(a[5])<<8|uint16(a[4]))>>4) * m.accScale
	return
}

func (m *BMI08x) readTemp() (float64, error) {
	b := *m.bus
	if m.bmi088 {
		d := make([]byte, 2)
		if err := b.ReadFromReg(m.accAddr, bmi088AccRegTempMSB, d); err != nil {
			return 0, err
		}
		return bmi088Temp(d[0], d[1]), nil
	}
	v, err := b.ReadByteFromReg(m.accAddr, bmi055AccRegTemp)
	if err != nil {
		return 0, err
	}
	return 23 + float64(int8(v))*0.5, nil
}

// bmi088Temp decodes TEMP_MSB/TEMP_LSB: 11 bit two's complement, 0.125 K/LSB,
// 0 at 23 degC.
func bmi088Temp(msb, lsb byte) float64 {
	t := int(msb)*8 + int(lsb)>>5
	if t > 1023 {
		t -= 2048
	}
	return float64(t)*0.125 + 23
}

// Read returns the time since the previous Read (ns), gyro (deg/s) and accel
// (g) of the latest sample. The chips have no magnetometer.
func (m *BMI08x) Read() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error) {
	now := time.Now()
	T = now.Sub(m.lastRead).Nanoseconds()
	gx, gy, gz, ax, ay, az, err := m.sample()
	if err != nil {
		return T, 0, 0, 0, 0, 0, 0, 0, 0, 0, err, errNoIMUMagnetometer
	}
	if t, err := m.readTemp(); err == nil {
		m.lastTemp = t
	}
	m.lastRead = now
	return T, gx, gy, gz, ax, ay, az, 0, 0, 0, nil, errNoIMUMagnetometer
}

// ReadOne returns the current time (ns) and the latest sample.
func (m *BMI08x) ReadOne() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error) {
	T = time.Now().UnixNano()
	gx, gy, gz, ax, ay, az, err := m.sample()
	if err != nil {
		return T, 0, 0, 0, 0, 0, 0, 0, 0, 0, err, errNoIMUMagnetometer
	}
	return T, gx, gy, gz, ax, ay, az, 0, 0, 0, nil, errNoIMUMagnetometer
}

// Close leaves the chips running; the bus is managed by the caller.
func (m *BMI08x) Close() {}

// Temperature returns the accelerometer die temperature in degC from the last Read.
func (m *BMI08x) Temperature() float64 { return m.lastTemp }

// HasMagnetometer is false: neither chip has one.
func (m *BMI08x) HasMagnetometer() bool { return false }

// Name is "BMI088" or "BMI055".
func (m *BMI08x) Name() string {
	if m.bmi088 {
		return "BMI088"
	}
	return "BMI055"
}
