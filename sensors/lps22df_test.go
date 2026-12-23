package sensors

import (
	"errors"
	"testing"
	"time"
)

// lpsBus has an LPS22DF at addr. While *running, a new pressure measurement is
// there at each status read.
func lpsBus(addr byte) (b *regBus, d *regDev, running *bool) {
	b = newRegBus()
	d = b.add(addr)
	d.regs[LPS22DF_WHO_AM_I_REG] = LPS22DF_WHO_AM_I_VAL
	d.regs[lps22dfRegCtrl3] = 0x01 // power-on default
	run := true
	d.onReadReg = func(reg byte, n int) {
		if reg == lps22dfRegStatus {
			d.regs[reg] = 0
			if run {
				d.regs[reg] = 0x03
			}
		}
	}
	return b, d, &run
}

// lpsSet stores a pressure (hPa) and temperature (degC) in the output registers.
func lpsSet(d *regDev, hPa, degC float64) {
	p := int32(hPa * lps22dfLSBPerHPa)
	d.regs[0x28], d.regs[0x29], d.regs[0x2A] = byte(p), byte(p>>8), byte(p>>16)
	d.le16(0x2B, int(degC*lps22dfLSBPerDegC))
}

// The Pololu address 0x5D first, then 0x5C; 25 Hz, 16-sample average, block
// data update; pressure in 1/4096 hPa, temperature in 1/100 degC.
func TestLPS22DF(t *testing.T) {
	for _, addr := range []byte{LPS22DF_ADDR_SA0_HIGH, LPS22DF_ADDR_SA0_LOW} {
		b, d, _ := lpsBus(addr)
		lpsSet(d, 1013.25, -12.34)
		m, err := NewLPS22DF(b.bus())
		if err != nil {
			t.Fatal(err)
		}
		if w := b.writesTo(addr); len(w) == 0 || w[0].reg != lps22dfRegCtrl2 || w[0].val[0] != lps22dfSWReset {
			t.Errorf("first write %v; want the software reset", w)
		}
		for reg, want := range map[byte]byte{0x10: 0x22, 0x11: 0x08, 0x12: 0x01} {
			if d.regs[reg] != want {
				t.Errorf("register 0x%02x = 0x%02x; want 0x%02x", reg, d.regs[reg], want)
			}
		}
		p, errP := m.Pressure()
		temp, errT := m.Temperature()
		if errP != nil || errT != nil || !near(p, 1013.25) || !near(temp, -12.34) {
			t.Errorf("Pressure %v %v, Temperature %v %v; want 1013.25, -12.34", p, errP, temp, errT)
		}
		m.Close()
		if _, err := m.Pressure(); err == nil {
			t.Error("Pressure after Close: no error")
		}
	}
}

// A chip at the LPS22DF addresses with another ID (an LPS22HB, an LPS22HH,
// whose registers differ) is not written.
func TestLPS22DFIdentifiesBeforeWriting(t *testing.T) {
	b := newRegBus()
	b.add(LPS22DF_ADDR_SA0_HIGH).regs[LPS22DF_WHO_AM_I_REG] = 0xB1
	b.add(LPS22DF_ADDR_SA0_LOW).regs[LPS22DF_WHO_AM_I_REG] = 0xB3
	if _, err := NewLPS22DF(b.bus()); err == nil {
		t.Fatal("took an LPS22HB or LPS22HH for an LPS22DF")
	}
	if len(b.writes) != 0 {
		t.Errorf("wrote to foreign chips: %v", b.writes)
	}
}

// A chip that never measures is refused at start; one that stops measuring
// (or resets itself into power-down) keeps its last values for BaroStaleAfter,
// then they are a failed read until it measures again.
// Covers: RB-HLR-ALT-038
func TestLPS22DFStale(t *testing.T) {
	b, _, running := lpsBus(LPS22DF_ADDR_SA0_HIGH)
	*running = false
	if _, err := startLPS22DF(b.bus(), LPS22DF_ADDR_SA0_HIGH); err == nil {
		t.Error("started a chip that never measures")
	}

	b, d, running := lpsBus(LPS22DF_ADDR_SA0_HIGH)
	lpsSet(d, 950, 20)
	m, err := startLPS22DF(b.bus(), LPS22DF_ADDR_SA0_HIGH)
	if err != nil {
		t.Fatal(err)
	}
	*running = false
	m.measure(time.Now())
	if p, err := m.Pressure(); err != nil || !near(p, 950) {
		t.Errorf("no new measurement for 0 s: %v, %v; want the last 950 hPa", p, err)
	}
	m.fresh.mark(time.Now().Add(-1100 * time.Millisecond))
	m.measure(time.Now())
	if _, err := m.Pressure(); !errors.Is(err, ErrPressureStale) {
		t.Errorf("no new measurement for 1.1 s: %v; want ErrPressureStale", err)
	}
	*running = true
	m.measure(time.Now())
	if _, err := m.Pressure(); err != nil {
		t.Errorf("measuring again: %v", err)
	}
}
