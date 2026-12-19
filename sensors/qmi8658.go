package sensors

import (
	"errors"
	"fmt"
	"time"

	"github.com/kidoman/embd"
)

// QST QMI8658A / QMI8658C, 6-axis. Registers from the QMI8658A datasheet
// (13-52-25 Rev A) and the QMI8658C one (Rev 0.6), which agree on all those
// used here.
const (
	// The address pin works the other way round than on the 0x68/0x69 chips:
	// SA0 low is the higher address, and SA0 open is pulled up, 0x6A.
	QMI8658_ADDR_SA0_LOW  = 0x6B
	QMI8658_ADDR_SA0_HIGH = 0x6A

	QMI8658_WHO_AM_I_REG = 0x00
	QMI8658_WHO_AM_I_VAL = 0x05

	qmi8658RegRevision  = 0x01
	qmi8658RegCtrl1     = 0x02 // [ADDR_AI 6][BE 5][SensorDisable 0]
	qmi8658RegCtrl2     = 0x03 // [aFS 6:4][aODR 3:0]
	qmi8658RegCtrl3     = 0x04 // [gFS 6:4][gODR 3:0]
	qmi8658RegCtrl5     = 0x06 // [gLPF_MODE 6:5][gLPF_EN 4][aLPF_MODE 2:1][aLPF_EN 0]
	qmi8658RegCtrl7     = 0x08 // [syncSample 7][gEN 1][aEN 0]
	qmi8658RegTimestamp = 0x30 // sample counter (3), TEMP (2), ACCEL X/Y/Z (6), GYRO X/Y/Z (6), little-endian

	qmi8658AutoIncrement = 0x40 // and little-endian, oscillator on
	// Accel and gyro at 224.2 Hz (250 Hz on the C), both with the low-pass at
	// 3.63 % of the rate: 8 Hz (9 Hz on the C), under the Nyquist limit of the
	// daemon's 20 Hz poll.
	qmi8658Accel8g224Hz    = 0x02<<4 | 0x05
	qmi8658Gyro512dps224Hz = 0x05<<4 | 0x05
	qmi8658LPF8Hz          = 0x01<<5 | 1<<4 | 0x01<<1 | 1
	qmi8658EnableAccelGyro = 0x03

	qmi8658AccelLSBPerG  = 4096.0
	qmi8658GyroLSBPerDps = 64.0

	// The gyro needs 150 ms + 3 samples after it is enabled.
	qmi8658GyroStart = 170 * time.Millisecond
	// Over 20 sample periods with the same sample counter: the chip has stopped,
	// or has reset itself and lost its configuration.
	qmi8658StaleAfter = 100 * time.Millisecond
)

var (
	errQMI8658Stale = errors.New("QMI8658: no new samples")
	errQMI8658Torn  = errors.New("QMI8658: sample changed during every read")
)

// QMI8658 is a QMI8658A or QMI8658C IMU, polled by the AHRS loop.
type QMI8658 struct {
	bus       *embd.I2CBus
	addr      byte
	lastRead  time.Time
	lastTemp  float64
	lastCount uint32    // sample counter of the last sample
	countTime time.Time // when that counter was first seen
}

// qmi8658KnownRevision tells whether rev is a revision ID of the family: 0x7C
// (A) and 0x79 (C) in the register descriptions, 0x68 in the register overview
// of both datasheets, and the rest of 0x7x for other steppings.
func qmi8658KnownRevision(rev byte) bool { return rev&0xF0 == 0x70 || rev == 0x68 }

// NewQMI8658 identifies and starts a QMI8658 at addr (0x6B with SA0 low, 0x6A
// with SA0 high or open). WHO_AM_I 0x05 alone is weak evidence at an address
// that battery chargers use too, so the revision must fit before anything is
// written.
func NewQMI8658(i2cbus *embd.I2CBus, addr byte) (*QMI8658, error) {
	id := make([]byte, 2)
	for i := range id { // one at a time: auto-increment is off after power-on
		v, err := (*i2cbus).ReadByteFromReg(addr, QMI8658_WHO_AM_I_REG+byte(i))
		if err != nil {
			return nil, err
		}
		id[i] = v
	}
	if id[0] != QMI8658_WHO_AM_I_VAL || !qmi8658KnownRevision(id[1]) {
		return nil, fmt.Errorf("QMI8658: WHO_AM_I 0x%02x, revision 0x%02x at 0x%02x, want 0x%02x and 0x7x or 0x68",
			id[0], id[1], addr, QMI8658_WHO_AM_I_VAL)
	}

	m := &QMI8658{bus: i2cbus, addr: addr}
	// Configure with the sensors off. Every register used is written, so no
	// reset is needed: its duration is 15 ms on the A and 1.75 s on the C.
	for _, w := range [][2]byte{
		{qmi8658RegCtrl7, 0x00},
		{qmi8658RegCtrl1, qmi8658AutoIncrement},
		{qmi8658RegCtrl2, qmi8658Accel8g224Hz},
		{qmi8658RegCtrl3, qmi8658Gyro512dps224Hz},
		{qmi8658RegCtrl5, qmi8658LPF8Hz},
		{qmi8658RegCtrl7, qmi8658EnableAccelGyro},
	} {
		if err := (*i2cbus).WriteByteToReg(addr, w[0], w[1]); err != nil {
			return nil, err
		}
		// A chip still starting up can drop a write, and a lost range would
		// scale every reading wrong.
		v, err := (*i2cbus).ReadByteFromReg(addr, w[0])
		if err != nil {
			return nil, err
		}
		if v != w[1] {
			return nil, fmt.Errorf("QMI8658: register 0x%02x reads 0x%02x after writing 0x%02x", w[0], v, w[1])
		}
	}
	time.Sleep(qmi8658GyroStart)

	// The sample counter must run, or Read could not tell a stopped chip.
	first, err := m.sampleCount()
	if err != nil {
		return nil, err
	}
	time.Sleep(20 * time.Millisecond)
	if m.lastCount, err = m.sampleCount(); err != nil {
		return nil, err
	}
	if m.lastCount == first {
		return nil, errQMI8658Stale
	}
	m.lastRead = time.Now()
	m.countTime = m.lastRead
	return m, nil
}

func le24(d []byte) uint32 { return uint32(d[0]) | uint32(d[1])<<8 | uint32(d[2])<<16 }

func (m *QMI8658) sampleCount() (uint32, error) {
	d := make([]byte, 3)
	err := (*m.bus).ReadFromReg(m.addr, qmi8658RegTimestamp, d)
	return le24(d), err
}

// sample reads the latest sample. The chip does not shadow its data registers
// in this mode, so a new sample can land in the middle of a read and mix the
// bytes of two; the sample counter tells, and the read is repeated.
func (m *QMI8658) sample() (temp float64, g, a [3]float64, err error) {
	d := make([]byte, 17)
	var count, after uint32
	for try := 0; ; try++ {
		if try == 3 {
			return 0, g, a, errQMI8658Torn
		}
		if err = (*m.bus).ReadFromReg(m.addr, qmi8658RegTimestamp, d); err != nil {
			return
		}
		count = le24(d)
		if after, err = m.sampleCount(); err != nil {
			return
		}
		if after == count {
			break
		}
	}

	now := time.Now()
	if count != m.lastCount {
		m.lastCount, m.countTime = count, now
	} else if now.Sub(m.countTime) > qmi8658StaleAfter {
		return 0, g, a, errQMI8658Stale
	}

	le := func(i int) float64 { return float64(int16(uint16(d[i]) | uint16(d[i+1])<<8)) }
	temp = le(3) / 256
	for i := range a {
		a[i] = le(5+2*i) / qmi8658AccelLSBPerG
		g[i] = le(11+2*i) / qmi8658GyroLSBPerDps
	}
	return
}

// Read returns the time since the previous Read (ns), gyro (deg/s) and accel
// (g) of the latest sample. The chip has no magnetometer.
func (m *QMI8658) Read() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error) {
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
func (m *QMI8658) ReadOne() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error) {
	T = time.Now().UnixNano()
	_, g, a, err := m.sample()
	if err != nil {
		return T, 0, 0, 0, 0, 0, 0, 0, 0, 0, err, errNoIMUMagnetometer
	}
	return T, g[0], g[1], g[2], a[0], a[1], a[2], 0, 0, 0, nil, errNoIMUMagnetometer
}

// Close turns both sensors off; the bus is managed by the caller.
func (m *QMI8658) Close() { (*m.bus).WriteByteToReg(m.addr, qmi8658RegCtrl7, 0x00) }

// Temperature returns the die temperature in degC from the last Read.
func (m *QMI8658) Temperature() float64 { return m.lastTemp }

// HasMagnetometer is false: the QMI8658 has none.
func (m *QMI8658) HasMagnetometer() bool { return false }
