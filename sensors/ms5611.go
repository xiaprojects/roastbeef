package sensors

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kidoman/embd"
)

// MEAS MS5611-01BA (TE Connectivity), on the GY-63 and most flight-controller
// baro boards. It has commands, not registers, and no chip ID: it is recognised
// by the CRC-4 of its calibration PROM.
var ms5611Addrs = []byte{0x77, 0x76} // CSB low (GY-63 default), CSB high

const (
	ms5611CmdReset   = 0x1E
	ms5611CmdPROM    = 0xA0 // + 2*word, 8 words
	ms5611CmdD1      = 0x48 // pressure, OSR 4096
	ms5611CmdD2      = 0x58 // temperature, OSR 4096
	ms5611CmdADCRead = 0x00
	ms5611ConvTime   = 10 * time.Millisecond // 9.04 ms at OSR 4096
	ms5611Period     = 100 * time.Millisecond
)

var errMS5611 = errors.New("MS5611: not running")

// MS5611 is an MS5611 barometer, read every 100 ms by its own goroutine.
type MS5611 struct {
	bus  *embd.I2CBus
	addr byte
	c    [8]uint16 // PROM words; C1..C6 are c[1]..c[6]

	mu          sync.Mutex
	temp, press float64
	err         error
	stop        chan struct{}
	stopOnce    sync.Once
}

// NewMS5611 finds an MS5611 at 0x77 or 0x76 and starts it. Only the PROM is
// read until its CRC matches, so a Bosch barometer at the same address only
// sees register reads.
func NewMS5611(i2cbus *embd.I2CBus) (*MS5611, error) {
	var lastErr error = errors.New("MS5611: not found")
	for _, addr := range ms5611Addrs {
		prom, err := ms5611ReadPROM(i2cbus, addr)
		if err != nil {
			lastErr = err
			continue
		}
		if err := ms5611CheckPROM(prom); err != nil {
			lastErr = fmt.Errorf("MS5611 at 0x%02x: %w", addr, err)
			continue
		}
		m := &MS5611{bus: i2cbus, addr: addr, c: prom, err: errMS5611, stop: make(chan struct{})}
		if err := (*i2cbus).WriteByte(addr, ms5611CmdReset); err != nil {
			return nil, err
		}
		time.Sleep(3 * time.Millisecond)
		if err := m.measure(); err != nil {
			return nil, err
		}
		go m.run()
		return m, nil
	}
	return nil, lastErr
}

func ms5611ReadPROM(i2cbus *embd.I2CBus, addr byte) (prom [8]uint16, err error) {
	for i := range prom {
		if err = (*i2cbus).WriteByte(addr, ms5611CmdPROM+byte(2*i)); err != nil {
			return
		}
		var d []byte
		if d, err = (*i2cbus).ReadBytes(addr, 2); err != nil {
			return
		}
		prom[i] = uint16(d[0])<<8 | uint16(d[1])
	}
	return
}

// ms5611CheckPROM accepts a PROM whose CRC-4 matches and whose coefficients
// are not all zero or all ones (both of which a missing chip can read as, and
// the all-zero PROM has a matching CRC).
func ms5611CheckPROM(p [8]uint16) error {
	for i := 1; i <= 6; i++ {
		if p[i] == 0 || p[i] == 0xFFFF {
			return fmt.Errorf("coefficient C%d is 0x%04x", i, p[i])
		}
	}
	if crc := ms5611CRC4(p); crc != byte(p[7]&0x0F) {
		return fmt.Errorf("PROM CRC 0x%x, stored 0x%x", crc, p[7]&0x0F)
	}
	return nil
}

// ms5611CRC4 is the CRC of TE application note AN520 over the 8 PROM words,
// with the CRC nibble (low 4 bits of word 7) taken as zero.
func ms5611CRC4(p [8]uint16) byte {
	p[7] &= 0xFF00
	var rem uint16
	for cnt := 0; cnt < 16; cnt++ {
		if cnt%2 == 1 {
			rem ^= p[cnt>>1] & 0x00FF
		} else {
			rem ^= p[cnt>>1] >> 8
		}
		for bit := 0; bit < 8; bit++ {
			if rem&0x8000 != 0 {
				rem = rem<<1 ^ 0x3000
			} else {
				rem <<= 1
			}
		}
	}
	return byte(rem>>12) & 0x0F
}

func (m *MS5611) convert(cmd byte) (uint32, error) {
	if err := (*m.bus).WriteByte(m.addr, cmd); err != nil {
		return 0, err
	}
	time.Sleep(ms5611ConvTime)
	if err := (*m.bus).WriteByte(m.addr, ms5611CmdADCRead); err != nil {
		return 0, err
	}
	d, err := (*m.bus).ReadBytes(m.addr, 3)
	if err != nil {
		return 0, err
	}
	v := uint32(d[0])<<16 | uint32(d[1])<<8 | uint32(d[2])
	if v == 0 {
		// The ADC reads 0 when the conversion was cut short or never started.
		return 0, errors.New("MS5611: conversion not complete")
	}
	return v, nil
}

func (m *MS5611) measure() error {
	d2, err := m.convert(ms5611CmdD2)
	if err == nil {
		var d1 uint32
		if d1, err = m.convert(ms5611CmdD1); err == nil {
			t, p := ms5611Compensate(m.c, d1, d2)
			m.mu.Lock()
			m.temp, m.press, m.err = t, p, nil
			m.mu.Unlock()
			return nil
		}
	}
	m.mu.Lock()
	m.err = err
	m.mu.Unlock()
	return err
}

func (m *MS5611) run() {
	tick := time.NewTicker(ms5611Period)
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

// ms5611Compensate returns degC and mbar from the raw pressure d1 and
// temperature d2, with the datasheet's second-order correction below 20 degC.
func ms5611Compensate(c [8]uint16, d1, d2 uint32) (temp, press float64) {
	dT := int64(d2) - int64(c[5])<<8
	t := 2000 + dT*int64(c[6])>>23
	off := int64(c[2])<<16 + int64(c[4])*dT>>7
	sens := int64(c[1])<<15 + int64(c[3])*dT>>8
	if t < 2000 {
		t2 := dT * dT >> 31
		d := (t - 2000) * (t - 2000)
		off2 := 5 * d >> 1
		sens2 := 5 * d >> 2
		if t < -1500 {
			d = (t + 1500) * (t + 1500)
			off2 += 7 * d
			sens2 += 11 * d >> 1
		}
		t -= t2
		off -= off2
		sens -= sens2
	}
	p := (int64(d1)*sens>>21 - off) >> 15
	return float64(t) / 100, float64(p) / 100
}

// Temperature returns the last temperature in degC.
func (m *MS5611) Temperature() (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.temp, m.err
}

// Pressure returns the last pressure in mbar.
func (m *MS5611) Pressure() (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.press, m.err
}

// Close stops the measurements.
func (m *MS5611) Close() {
	m.stopOnce.Do(func() { close(m.stop) })
	m.mu.Lock()
	m.err = errMS5611
	m.mu.Unlock()
}
