package sensors

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kidoman/embd"
)

// Bosch BMP085 and its successor BMP180 (same register map and algorithm), at
// 0x77 only, chip ID 0x55 in 0xD0.
const (
	BMP180_ADDR        = 0x77
	BMP180_CHIP_ID_REG = 0xD0
	BMP180_CHIP_ID     = 0x55

	bmp180RegCalib = 0xAA // 11 big-endian words
	bmp180RegCtrl  = 0xF4
	bmp180RegData  = 0xF6
	bmp180CmdTemp  = 0x2E
	bmp180CmdPress = 0x34
	bmp180OSS      = 3 // ultra high resolution: 8 samples, 25.5 ms
	bmp180Period   = 100 * time.Millisecond
)

var errBMP180 = errors.New("BMP180: not running")

// bmp180Calib is the calibration EEPROM.
type bmp180Calib struct {
	AC1, AC2, AC3 int32
	AC4, AC5, AC6 int32 // unsigned on the chip
	B1, B2        int32
	MB, MC, MD    int32
}

func bmp180CalibFromRegs(d []byte) bmp180Calib {
	s := func(i int) int32 { return int32(int16(uint16(d[2*i])<<8 | uint16(d[2*i+1]))) }
	u := func(i int) int32 { return int32(uint16(d[2*i])<<8 | uint16(d[2*i+1])) }
	return bmp180Calib{
		AC1: s(0), AC2: s(1), AC3: s(2), AC4: u(3), AC5: u(4), AC6: u(5),
		B1: s(6), B2: s(7), MB: s(8), MC: s(9), MD: s(10),
	}
}

// compensate is the datasheet's integer algorithm (BMP180 datasheet 3.5). Its
// worked example rounds every division towards minus infinity (X2 = -2344 for
// -2343.99), so the powers of two are arithmetic shifts and the one other
// signed division is floored. It returns 0.1 degC and Pa.
func (c bmp180Calib) compensate(ut, up int32, oss uint) (t10, pa int32) {
	x1 := (ut - c.AC6) * c.AC5 >> 15
	x2 := floorDiv(c.MC<<11, x1+c.MD)
	b5 := x1 + x2
	t10 = (b5 + 8) >> 4

	b6 := b5 - 4000
	x1 = (c.B2 * (b6 * b6 >> 12)) >> 11
	x2 = c.AC2 * b6 >> 11
	x3 := x1 + x2
	b3 := ((c.AC1*4+x3)<<oss + 2) >> 2
	x1 = c.AC3 * b6 >> 13
	x2 = (c.B1 * (b6 * b6 >> 12)) >> 16
	x3 = (x1 + x2 + 2) >> 2
	b4 := uint32(c.AC4) * uint32(x3+32768) >> 15
	b7 := uint32(up-b3) * (50000 >> oss)
	var p int32
	if b7 < 0x80000000 {
		p = int32(b7 * 2 / b4)
	} else {
		p = int32(b7 / b4 * 2)
	}
	x1 = (p >> 8) * (p >> 8)
	x1 = x1 * 3038 >> 16
	x2 = -7357 * p >> 16
	pa = p + (x1+x2+3791)>>4
	return
}

// floorDiv divides rounding towards minus infinity.
func floorDiv(a, b int32) int32 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// BMP180 is a BMP085/BMP180 barometer, read every 100 ms by its own goroutine.
type BMP180 struct {
	bus   *embd.I2CBus
	calib bmp180Calib

	mu          sync.Mutex
	temp, press float64
	err         error
	stop        chan struct{}
	stopOnce    sync.Once
}

// NewBMP180 identifies (0x55 in 0xD0 at 0x77) and starts a BMP085 or BMP180.
func NewBMP180(i2cbus *embd.I2CBus) (*BMP180, error) {
	id, err := (*i2cbus).ReadByteFromReg(BMP180_ADDR, BMP180_CHIP_ID_REG)
	if err != nil {
		return nil, err
	}
	if id != BMP180_CHIP_ID {
		return nil, fmt.Errorf("BMP180: chip ID 0x%02x, want 0x%02x", id, BMP180_CHIP_ID)
	}
	d := make([]byte, 22)
	if err := (*i2cbus).ReadFromReg(BMP180_ADDR, bmp180RegCalib, d); err != nil {
		return nil, err
	}
	for i := 0; i < 22; i += 2 {
		if w := uint16(d[i])<<8 | uint16(d[i+1]); w == 0 || w == 0xFFFF {
			return nil, fmt.Errorf("BMP180: calibration word %d is 0x%04x", i/2, w)
		}
	}
	m := &BMP180{bus: i2cbus, calib: bmp180CalibFromRegs(d), err: errBMP180, stop: make(chan struct{})}
	if err := m.measure(); err != nil {
		return nil, err
	}
	go m.run()
	return m, nil
}

func (m *BMP180) read(cmd byte, wait time.Duration, n int) ([]byte, error) {
	if err := (*m.bus).WriteByteToReg(BMP180_ADDR, bmp180RegCtrl, cmd); err != nil {
		return nil, err
	}
	time.Sleep(wait)
	d := make([]byte, n)
	err := (*m.bus).ReadFromReg(BMP180_ADDR, bmp180RegData, d)
	return d, err
}

func (m *BMP180) measure() error {
	d, err := m.read(bmp180CmdTemp, 5*time.Millisecond, 2)
	if err == nil {
		ut := int32(uint16(d[0])<<8 | uint16(d[1]))
		if d, err = m.read(bmp180CmdPress+bmp180OSS<<6, 26*time.Millisecond, 3); err == nil {
			up := int32(uint32(d[0])<<16|uint32(d[1])<<8|uint32(d[2])) >> (8 - bmp180OSS)
			t10, pa := m.calib.compensate(ut, up, bmp180OSS)
			m.mu.Lock()
			m.temp, m.press, m.err = float64(t10)/10, float64(pa)/100, nil
			m.mu.Unlock()
			return nil
		}
	}
	m.mu.Lock()
	m.err = err
	m.mu.Unlock()
	return err
}

func (m *BMP180) run() {
	tick := time.NewTicker(bmp180Period)
	defer tick.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-tick.C:
			m.measure()
		}
	}
}

// Temperature returns the last temperature in degC.
func (m *BMP180) Temperature() (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.temp, m.err
}

// Pressure returns the last pressure in mbar.
func (m *BMP180) Pressure() (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.press, m.err
}

// Close stops the measurements.
func (m *BMP180) Close() {
	m.stopOnce.Do(func() { close(m.stop) })
	m.mu.Lock()
	m.err = errBMP180
	m.mu.Unlock()
}
