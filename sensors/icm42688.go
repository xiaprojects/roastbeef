package sensors

import (
	"fmt"
	"time"

	"github.com/kidoman/embd"
)

// TDK InvenSense ICM-42688-P, bank 0 registers.
const (
	ICM42688_WHO_AM_I_REG = 0x75
	ICM42688_WHO_AM_I_VAL = 0x47

	icm42688RegDeviceConfig  = 0x11 // bit0 SOFT_RESET_CONFIG
	icm42688RegTempData1     = 0x1D // TEMP (2), ACCEL X/Y/Z (6), GYRO X/Y/Z (6), big-endian
	icm42688RegPwrMgmt0      = 0x4E
	icm42688RegGyroConfig0   = 0x4F // [FS_SEL 7:5][ODR 3:0]
	icm42688RegAccelConfig0  = 0x50 // [FS_SEL 7:5][ODR 3:0]
	icm42688RegGyroAccelCfg0 = 0x52 // [ACCEL_UI_FILT_BW 7:4][GYRO_UI_FILT_BW 3:0]
	icm42688RegBankSel       = 0x76

	icm42688PwrLowNoise = 0x0F      // gyro and accel in low-noise mode, temperature on
	icm42688Gyro500dps  = 0x02 << 5 // +/-500 deg/s
	icm42688Accel8g     = 0x01 << 5 // +/-8 g
	icm42688ODR50Hz     = 0x09
	// UI filter bandwidth index 7 is max(400 Hz, ODR)/40: 10 Hz at 50 Hz output,
	// the Nyquist limit of the daemon's 20 Hz poll.
	icm42688FiltBW10Hz = 0x77

	icm42688GyroLSBPerDps = 65.5
	icm42688AccelLSBPerG  = 4096.0
	icm42688Invalid       = -32768 // value of a sensor that is off or not ready
)

// ICM42688 is an ICM-42688-P 6-axis IMU, polled by the AHRS loop.
type ICM42688 struct {
	bus      *embd.I2CBus
	addr     byte
	lastRead time.Time
	lastTemp float64
}

// NewICM42688 identifies and starts an ICM-42688-P at addr (0x68, or 0x69 with
// AP_AD0 high).
func NewICM42688(i2cbus *embd.I2CBus, addr byte) (*ICM42688, error) {
	b := *i2cbus
	id, err := b.ReadByteFromReg(addr, ICM42688_WHO_AM_I_REG)
	if err != nil {
		return nil, err
	}
	if id != ICM42688_WHO_AM_I_VAL {
		return nil, fmt.Errorf("ICM-42688-P: WHO_AM_I 0x%02x at 0x%02x, want 0x%02x", id, addr, ICM42688_WHO_AM_I_VAL)
	}
	m := &ICM42688{bus: i2cbus, addr: addr, lastRead: time.Now()}
	if err := m.write(icm42688RegBankSel, 0x00); err != nil {
		return nil, err
	}
	if err := m.write(icm42688RegDeviceConfig, 0x01); err != nil {
		return nil, err
	}
	time.Sleep(2 * time.Millisecond) // 1 ms in the datasheet
	for _, w := range [][2]byte{
		{icm42688RegGyroConfig0, icm42688Gyro500dps | icm42688ODR50Hz},
		{icm42688RegAccelConfig0, icm42688Accel8g | icm42688ODR50Hz},
		{icm42688RegGyroAccelCfg0, icm42688FiltBW10Hz},
		{icm42688RegPwrMgmt0, icm42688PwrLowNoise},
	} {
		if err := m.write(w[0], w[1]); err != nil {
			return nil, err
		}
	}
	// The gyro needs 45 ms after power-on before its data is valid.
	time.Sleep(50 * time.Millisecond)
	return m, nil
}

func (m *ICM42688) write(reg, v byte) error {
	return (*m.bus).WriteByteToReg(m.addr, reg, v)
}

func (m *ICM42688) sample() (temp, gx, gy, gz, ax, ay, az float64, err error) {
	d := make([]byte, 14)
	if err = (*m.bus).ReadFromReg(m.addr, icm42688RegTempData1, d); err != nil {
		return
	}
	for i := 2; i < 14; i += 2 {
		if be16s(d[i:]) == icm42688Invalid {
			err = fmt.Errorf("ICM-42688-P: no valid data yet")
			return
		}
	}
	temp = be16s(d[0:])/132.48 + 25
	ax, ay, az = be16s(d[2:])/icm42688AccelLSBPerG, be16s(d[4:])/icm42688AccelLSBPerG, be16s(d[6:])/icm42688AccelLSBPerG
	gx, gy, gz = be16s(d[8:])/icm42688GyroLSBPerDps, be16s(d[10:])/icm42688GyroLSBPerDps, be16s(d[12:])/icm42688GyroLSBPerDps
	return
}

// Read returns the time since the previous Read (ns), gyro (deg/s) and accel
// (g) of the latest sample. The chip has no magnetometer.
func (m *ICM42688) Read() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error) {
	now := time.Now()
	T = now.Sub(m.lastRead).Nanoseconds()
	temp, gx, gy, gz, ax, ay, az, err := m.sample()
	if err != nil {
		return T, 0, 0, 0, 0, 0, 0, 0, 0, 0, err, errNoIMUMagnetometer
	}
	m.lastTemp = temp
	m.lastRead = now
	return T, gx, gy, gz, ax, ay, az, 0, 0, 0, nil, errNoIMUMagnetometer
}

// ReadOne returns the current time (ns) and the latest sample.
func (m *ICM42688) ReadOne() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error) {
	T = time.Now().UnixNano()
	_, gx, gy, gz, ax, ay, az, err := m.sample()
	if err != nil {
		return T, 0, 0, 0, 0, 0, 0, 0, 0, 0, err, errNoIMUMagnetometer
	}
	return T, gx, gy, gz, ax, ay, az, 0, 0, 0, nil, errNoIMUMagnetometer
}

// Close puts the sensors to sleep; the bus is managed by the caller.
func (m *ICM42688) Close() { m.write(icm42688RegPwrMgmt0, 0x00) }

// Temperature returns the die temperature in degC from the last Read.
func (m *ICM42688) Temperature() float64 { return m.lastTemp }

// HasMagnetometer is false: the ICM-42688-P has none.
func (m *ICM42688) HasMagnetometer() bool { return false }
