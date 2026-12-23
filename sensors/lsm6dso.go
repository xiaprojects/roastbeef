package sensors

import (
	"errors"
	"fmt"
	"time"

	"github.com/kidoman/embd"
)

// ST LSM6DSO (and LSM6DSOX, same ID and registers for what is used here),
// 6-axis. Registers from the LSM6DSO datasheet (DS12140 Rev 2). It shares its
// addresses with the QMI8658; on the Pololu AltIMU-10 v6 and MinIMU-9 v6 it
// sits at 0x6B.
const (
	LSM6DSO_ADDR_SA0_LOW  = 0x6A
	LSM6DSO_ADDR_SA0_HIGH = 0x6B

	LSM6DSO_WHO_AM_I_REG = 0x0F
	LSM6DSO_WHO_AM_I_VAL = 0x6C

	lsm6dsoRegCtrl1XL  = 0x10 // [ODR_XL 7:4][FS_XL 3:2][LPF2_XL_EN 1]
	lsm6dsoRegCtrl2G   = 0x11 // [ODR_G 7:4][FS_G 3:2][FS_125 1]
	lsm6dsoRegCtrl3C   = 0x12 // [BOOT 7][BDU 6][IF_INC 2][SW_RESET 0]
	lsm6dsoRegCtrl8XL  = 0x17 // [HPCF_XL 7:5]: LPF2 cut-off
	lsm6dsoRegStatus   = 0x1E // [TDA 2][GDA 1][XLDA 0]
	lsm6dsoRegOutTempL = 0x20 // TEMP (2), GYRO X/Y/Z (6), ACCEL X/Y/Z (6), little-endian

	lsm6dsoSWReset = 0x01
	lsm6dsoBDUInc  = 1<<6 | 1<<2 // block data update, register auto-increment
	// Accelerometer at 104 Hz, +/-8 g, through LPF2 at ODR/10 = 10 Hz.
	lsm6dsoAccel104Hz8gLPF2 = 0x04<<4 | 0x03<<2 | 1<<1
	lsm6dsoAccelLPF2ODR10   = 0x01 << 5
	// Gyro at 26 Hz, +/-500 deg/s: its digital filter has an 8.3 Hz bandwidth
	// at that rate, under the Nyquist limit of the daemon's 20 Hz poll. At
	// 104 Hz and up it would be 33 Hz or more.
	lsm6dsoGyro26Hz500dps = 0x02<<4 | 0x01<<2

	lsm6dsoAccelGPerLSB  = 0.244e-3 // +/-8 g
	lsm6dsoGyroDpsPerLSB = 17.5e-3  // +/-500 deg/s

	// The gyro needs 70 ms after power-down, plus a few samples at 26 Hz.
	lsm6dsoStart = 150 * time.Millisecond
	// Over two gyro periods (38 ms) without a new sample: the chip has
	// stopped, or has reset itself and is powered down.
	lsm6dsoStaleAfter = 100 * time.Millisecond
)

var errLSM6DSOStale = errors.New("LSM6DSO: no new samples")

// LSM6DSO is an ST LSM6DSO IMU, polled by the AHRS loop.
type LSM6DSO struct {
	bus      *embd.I2CBus
	addr     byte
	lastRead time.Time
	lastTemp float64
	gyroAt   time.Time // when GDA was last seen
	accelAt  time.Time // when XLDA was last seen
}

// NewLSM6DSO identifies and starts an LSM6DSO at addr (0x6A with SA0 low,
// 0x6B with SA0 high). Nothing is written unless WHO_AM_I reads 0x6C.
//
// The LSM6DSO32 answers 0x6C too, but its accelerometer ranges are twice as
// wide for the same setting: it would read half the acceleration. It cannot be
// told apart by its registers.
func NewLSM6DSO(i2cbus *embd.I2CBus, addr byte) (*LSM6DSO, error) {
	id, err := (*i2cbus).ReadByteFromReg(addr, LSM6DSO_WHO_AM_I_REG)
	if err != nil {
		return nil, err
	}
	if id != LSM6DSO_WHO_AM_I_VAL {
		return nil, fmt.Errorf("LSM6DSO: WHO_AM_I 0x%02x at 0x%02x, want 0x%02x", id, addr, LSM6DSO_WHO_AM_I_VAL)
	}

	m := &LSM6DSO{bus: i2cbus, addr: addr}
	if err := m.write(lsm6dsoRegCtrl3C, lsm6dsoSWReset); err != nil {
		return nil, err
	}
	time.Sleep(10 * time.Millisecond) // 50 us in the datasheet
	for _, w := range [][2]byte{
		{lsm6dsoRegCtrl3C, lsm6dsoBDUInc},
		{lsm6dsoRegCtrl8XL, lsm6dsoAccelLPF2ODR10},
		{lsm6dsoRegCtrl1XL, lsm6dsoAccel104Hz8gLPF2},
		{lsm6dsoRegCtrl2G, lsm6dsoGyro26Hz500dps},
	} {
		if err := m.write(w[0], w[1]); err != nil {
			return nil, err
		}
		// A lost range would scale every reading wrong.
		v, err := (*i2cbus).ReadByteFromReg(addr, w[0])
		if err != nil {
			return nil, err
		}
		if v != w[1] {
			return nil, fmt.Errorf("LSM6DSO: register 0x%02x reads 0x%02x after writing 0x%02x", w[0], v, w[1])
		}
	}
	time.Sleep(lsm6dsoStart)

	// Both sensors must be producing samples, or Read could not tell a
	// stopped chip.
	st, err := (*i2cbus).ReadByteFromReg(addr, lsm6dsoRegStatus)
	if err != nil {
		return nil, err
	}
	if st&0x03 != 0x03 {
		return nil, fmt.Errorf("LSM6DSO: no samples after start, status 0x%02x", st)
	}
	m.lastRead = time.Now()
	m.gyroAt, m.accelAt = m.lastRead, m.lastRead
	return m, nil
}

func (m *LSM6DSO) write(reg, v byte) error {
	return (*m.bus).WriteByteToReg(m.addr, reg, v)
}

// sample reads the latest sample. Block data update keeps the two bytes of
// each value together; reading them clears the data-ready flags, so a flag
// tells whether a new sample came since the previous read.
func (m *LSM6DSO) sample() (temp float64, g, a [3]float64, err error) {
	st, err := (*m.bus).ReadByteFromReg(m.addr, lsm6dsoRegStatus)
	if err != nil {
		return
	}
	d := make([]byte, 14)
	if err = (*m.bus).ReadFromReg(m.addr, lsm6dsoRegOutTempL, d); err != nil {
		return
	}
	now := time.Now()
	if st&0x02 != 0 {
		m.gyroAt = now
	}
	if st&0x01 != 0 {
		m.accelAt = now
	}
	if now.Sub(m.gyroAt) > lsm6dsoStaleAfter || now.Sub(m.accelAt) > lsm6dsoStaleAfter {
		return 0, g, a, errLSM6DSOStale
	}

	le := func(i int) float64 { return float64(int16(uint16(d[i]) | uint16(d[i+1])<<8)) }
	temp = 25 + le(0)/256
	for i := range g {
		g[i] = le(2+2*i) * lsm6dsoGyroDpsPerLSB
		a[i] = le(8+2*i) * lsm6dsoAccelGPerLSB
	}
	return
}

// Read returns the time since the previous Read (ns), gyro (deg/s) and accel
// (g) of the latest sample. The chip has no magnetometer.
func (m *LSM6DSO) Read() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error) {
	now := time.Now()
	T = now.Sub(m.lastRead).Nanoseconds()
	temp, g, a, err := m.sample()
	if err != nil {
		return T, 0, 0, 0, 0, 0, 0, 0, 0, 0, err, errNoIMUMagnetometer
	}
	m.lastTemp = temp
	m.lastRead = now
	return T, g[0], g[1], g[2], a[0], a[1], a[2], 0, 0, 0, nil, errNoIMUMagnetometer
}

// ReadOne returns the current time (ns) and the latest sample.
func (m *LSM6DSO) ReadOne() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error) {
	T = time.Now().UnixNano()
	_, g, a, err := m.sample()
	if err != nil {
		return T, 0, 0, 0, 0, 0, 0, 0, 0, 0, err, errNoIMUMagnetometer
	}
	return T, g[0], g[1], g[2], a[0], a[1], a[2], 0, 0, 0, nil, errNoIMUMagnetometer
}

// Close powers both sensors down; the bus is managed by the caller.
func (m *LSM6DSO) Close() {
	m.write(lsm6dsoRegCtrl1XL, 0x00)
	m.write(lsm6dsoRegCtrl2G, 0x00)
}

// Temperature returns the die temperature in degC from the last Read.
func (m *LSM6DSO) Temperature() float64 { return m.lastTemp }

// HasMagnetometer is false: the LSM6DSO has none.
func (m *LSM6DSO) HasMagnetometer() bool { return false }
