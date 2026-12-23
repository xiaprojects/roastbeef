package sensors

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/kidoman/embd"
)

// ST LPS22DF, at 0x5D (SA0 high, the Pololu default) or 0x5C. Registers from
// the LPS22DF datasheet (DS13973 Rev 3). The LPS22HB and LPS22HH have other
// IDs and other registers, and are not taken.
var lps22dfAddrs = []byte{LPS22DF_ADDR_SA0_HIGH, LPS22DF_ADDR_SA0_LOW}

const (
	LPS22DF_ADDR_SA0_HIGH = 0x5D
	LPS22DF_ADDR_SA0_LOW  = 0x5C

	LPS22DF_WHO_AM_I_REG = 0x0F
	LPS22DF_WHO_AM_I_VAL = 0xB4

	lps22dfRegCtrl1  = 0x10 // [ODR 6:3][AVG 2:0]
	lps22dfRegCtrl2  = 0x11 // [BOOT 7][LFPF_CFG 5][EN_LPFP 4][BDU 3][SWRESET 2][ONE_SHOT 0]
	lps22dfRegCtrl3  = 0x12 // [IF_ADD_INC 0], on after reset
	lps22dfRegStatus = 0x27 // [T_DA 1][P_DA 0]
	lps22dfRegPressX = 0x28 // PRESS XL, L, H (24-bit), TEMP L, H

	lps22dfSWReset = 0x04
	lps22dfBDU     = 0x08
	lps22dfAddrInc = 0x01
	// 25 Hz, each the average of 16 conversions; no low-pass, like the other
	// barometers (no IIR on the BMP388).
	lps22df25HzAvg16 = 0x04<<3 | 0x02

	lps22dfLSBPerHPa  = 4096.0
	lps22dfLSBPerDegC = 100.0
	lps22dfPeriod     = 100 * time.Millisecond
)

var errLPS22DFClosed = errors.New("LPS22DF: not running")

// LPS22DF is an ST LPS22DF barometer, read every 100 ms by its own goroutine.
type LPS22DF struct {
	bus         *embd.I2CBus
	addr        byte
	temperature float64
	pressure    float64
	running     atomic.Bool // false once Close is called: run returns
	fresh       freshness   // when a new measurement was last read (RB-HLR-ALT-038)
}

// NewLPS22DF finds an LPS22DF at 0x5D or 0x5C (0xB4 in 0x0F) and starts it.
// Nothing is written to a chip with another ID.
func NewLPS22DF(i2cbus *embd.I2CBus) (*LPS22DF, error) {
	err := errors.New("LPS22DF: not found")
	for _, addr := range lps22dfAddrs {
		var id byte
		if id, err = (*i2cbus).ReadByteFromReg(addr, LPS22DF_WHO_AM_I_REG); err != nil {
			continue
		}
		if id != LPS22DF_WHO_AM_I_VAL {
			err = fmt.Errorf("LPS22DF: WHO_AM_I 0x%02x at 0x%02x, want 0x%02x", id, addr, LPS22DF_WHO_AM_I_VAL)
			continue
		}
		bmp, err := startLPS22DF(i2cbus, addr)
		if err != nil {
			return nil, err
		}
		go bmp.run()
		return bmp, nil
	}
	return nil, err
}

// startLPS22DF configures the chip and waits for its first measurement.
func startLPS22DF(i2cbus *embd.I2CBus, addr byte) (*LPS22DF, error) {
	m := &LPS22DF{bus: i2cbus, addr: addr}
	if err := m.write(lps22dfRegCtrl2, lps22dfSWReset); err != nil {
		return nil, err
	}
	time.Sleep(10 * time.Millisecond) // 50 us in the datasheet
	for _, w := range [][2]byte{
		{lps22dfRegCtrl3, lps22dfAddrInc},
		{lps22dfRegCtrl2, lps22dfBDU},
		{lps22dfRegCtrl1, lps22df25HzAvg16},
	} {
		if err := m.write(w[0], w[1]); err != nil {
			return nil, err
		}
		v, err := (*i2cbus).ReadByteFromReg(addr, w[0])
		if err != nil {
			return nil, err
		}
		if v != w[1] {
			return nil, fmt.Errorf("LPS22DF: register 0x%02x reads 0x%02x after writing 0x%02x", w[0], v, w[1])
		}
	}
	for i := 0; i < 5; i++ { // a measurement every 40 ms
		time.Sleep(50 * time.Millisecond)
		if m.measure(time.Now()) {
			m.running.Store(true)
			return m, nil
		}
	}
	return nil, errors.New("LPS22DF: no measurement after start")
}

func (m *LPS22DF) write(reg, v byte) error {
	return (*m.bus).WriteByteToReg(m.addr, reg, v)
}

// run reads the chip every 0.1 s until Close, then powers it down: only this
// goroutine touches the chip after the start.
func (m *LPS22DF) run() {
	tick := time.NewTicker(lps22dfPeriod)
	defer tick.Stop()
	for range tick.C {
		if !m.running.Load() {
			_ = m.write(lps22dfRegCtrl1, 0x00)
			return
		}
		m.measure(time.Now())
	}
}

// measure reads a new measurement, if there is one, at now. A chip that has
// stopped measuring (or reset itself into power-down) has no new one, so its
// last values go stale instead of looking current.
func (m *LPS22DF) measure(now time.Time) bool {
	st, err := (*m.bus).ReadByteFromReg(m.addr, lps22dfRegStatus)
	if err != nil || st&0x01 == 0 {
		return false
	}
	d := make([]byte, 5)
	if err := (*m.bus).ReadFromReg(m.addr, lps22dfRegPressX, d); err != nil {
		return false
	}
	raw := int32(uint32(d[0])<<8|uint32(d[1])<<16|uint32(d[2])<<24) >> 8
	p := float64(raw) / lps22dfLSBPerHPa
	t := float64(int16(uint16(d[3])|uint16(d[4])<<8)) / lps22dfLSBPerDegC
	m.fresh.mu.Lock()
	m.pressure, m.temperature, m.fresh.at = p, t, now
	m.fresh.mu.Unlock()
	return true
}

// latest returns the last values read, or ErrPressureStale when the chip has
// had no new measurement for BaroStaleAfter.
func (m *LPS22DF) latest() (press, temp float64, err error) {
	if !m.running.Load() {
		return 0, 0, errLPS22DFClosed
	}
	if m.fresh.stale(time.Now(), BaroStaleAfter) {
		return 0, 0, ErrPressureStale
	}
	m.fresh.mu.Lock()
	defer m.fresh.mu.Unlock()
	return m.pressure, m.temperature, nil
}

// Temperature returns the last temperature in degC.
func (m *LPS22DF) Temperature() (float64, error) {
	_, t, err := m.latest()
	return t, err
}

// Pressure returns the last pressure in mbar.
func (m *LPS22DF) Pressure() (float64, error) {
	p, _, err := m.latest()
	return p, err
}

// Close stops the read loop, which powers the chip down within 0.1 s.
func (m *LPS22DF) Close() { m.running.Store(false) }
