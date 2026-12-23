package sensors

import (
	"testing"
	"time"
)

// lsmBus has an LSM6DSO at addr. While *running, both data-ready flags are set
// at each status read, as they are at a 20 Hz poll of a chip sampling faster.
func lsmBus(addr byte) (b *regBus, d *regDev, running *bool) {
	b = newRegBus()
	d = b.add(addr)
	d.regs[LSM6DSO_WHO_AM_I_REG] = LSM6DSO_WHO_AM_I_VAL
	d.regs[lsm6dsoRegCtrl3C] = 0x04 // power-on default
	run := true
	d.onReadReg = func(reg byte, n int) {
		if reg == lsm6dsoRegStatus {
			d.regs[reg] = 0
			if run {
				d.regs[reg] = 0x07
			}
		}
	}
	return b, d, &run
}

// A chip that is not an LSM6DSO is not written to: a QMI8658 at the same
// address (0x05 in register 0x00, nothing in 0x0F), an LSM6DS3 (0x69), an
// LSM6DSL (0x6A).
func TestLSM6DSOIdentifiesBeforeWriting(t *testing.T) {
	for _, id := range []byte{0x00, 0x69, 0x6A, 0xFF} {
		b, d, _ := lsmBus(LSM6DSO_ADDR_SA0_HIGH)
		d.regs[0x00] = QMI8658_WHO_AM_I_VAL
		d.regs[LSM6DSO_WHO_AM_I_REG] = id
		if _, err := NewLSM6DSO(b.bus(), LSM6DSO_ADDR_SA0_HIGH); err == nil {
			t.Errorf("took WHO_AM_I 0x%02x for an LSM6DSO", id)
		}
		b.noWritesTo(t, LSM6DSO_ADDR_SA0_HIGH)
	}
}

// Configuration (+/-8 g at 104 Hz through LPF2 at ODR/10, +/-500 deg/s at
// 26 Hz, block data update) and scaling, at both addresses.
func TestLSM6DSO(t *testing.T) {
	for _, addr := range []byte{LSM6DSO_ADDR_SA0_LOW, LSM6DSO_ADDR_SA0_HIGH} {
		b, d, _ := lsmBus(addr)
		m, err := NewLSM6DSO(b.bus(), addr)
		if err != nil {
			t.Fatal(err)
		}
		if w := b.writesTo(addr); len(w) == 0 || w[0].reg != lsm6dsoRegCtrl3C || w[0].val[0] != 0x01 {
			t.Errorf("first write %v; want the software reset", w)
		}
		for reg, want := range map[byte]byte{0x10: 0x4E, 0x11: 0x24, 0x12: 0x44, 0x17: 0x20} {
			if d.regs[reg] != want {
				t.Errorf("register 0x%02x = 0x%02x; want 0x%02x", reg, d.regs[reg], want)
			}
		}
		d.le16(0x20, -10*256-128) // -10.5 + 25 degC
		d.le16(0x22, 1000)        // 17.5 deg/s
		d.le16(0x24, -2000)
		d.le16(0x26, 0)
		d.le16(0x28, 0)
		d.le16(0x2A, -2048)
		d.le16(0x2C, 4096)
		_, g1, g2, g3, a1, a2, a3, _, _, _, ga, mag := m.Read()
		if ga != nil || mag != errNoIMUMagnetometer || !near(g1, 17.5) || !near(g2, -35) || !near(g3, 0) ||
			!near(a1, 0) || !near(a2, -0.499712) || !near(a3, 0.999424) {
			t.Errorf("Read = g %v %v %v a %v %v %v, errors %v %v", g1, g2, g3, a1, a2, a3, ga, mag)
		}
		if m.Temperature() != 14.5 || m.HasMagnetometer() {
			t.Errorf("Temperature %v, HasMagnetometer %v; want 14.5, false", m.Temperature(), m.HasMagnetometer())
		}
		m.Close()
		if d.regs[lsm6dsoRegCtrl1XL] != 0 || d.regs[lsm6dsoRegCtrl2G] != 0 {
			t.Error("sensors left on after Close")
		}
	}
}

// A lost configuration write, or a chip that produces no samples, is an error
// at start, not an IMU that reads zeros.
func TestLSM6DSOStartFailures(t *testing.T) {
	b, d, _ := lsmBus(LSM6DSO_ADDR_SA0_HIGH)
	d.onWrite = func(reg byte, _ []byte) {
		if reg == lsm6dsoRegCtrl1XL {
			d.regs[reg] = 0
		}
	}
	if _, err := NewLSM6DSO(b.bus(), LSM6DSO_ADDR_SA0_HIGH); err == nil {
		t.Error("started with the accelerometer range lost")
	}

	b, _, running := lsmBus(LSM6DSO_ADDR_SA0_HIGH)
	*running = false
	if _, err := NewLSM6DSO(b.bus(), LSM6DSO_ADDR_SA0_HIGH); err == nil {
		t.Error("started a chip that produces no samples")
	}
}

// A chip that stops sampling (or resets itself into power-down) gives the last
// sample for up to 100 ms, then an error until it samples again.
func TestLSM6DSOStale(t *testing.T) {
	b, _, running := lsmBus(LSM6DSO_ADDR_SA0_HIGH)
	m, err := NewLSM6DSO(b.bus(), LSM6DSO_ADDR_SA0_HIGH)
	if err != nil {
		t.Fatal(err)
	}
	*running = false
	if _, _, _, _, _, _, _, _, _, _, ga, _ := m.Read(); ga != nil {
		t.Errorf("no new sample for 0 s: %v", ga)
	}
	m.gyroAt = time.Now().Add(-150 * time.Millisecond)
	if _, _, _, _, _, _, _, _, _, _, ga, _ := m.Read(); ga != errLSM6DSOStale {
		t.Errorf("no new gyro sample for 150 ms: %v; want errLSM6DSOStale", ga)
	}
	*running = true
	if _, _, _, _, _, _, _, _, _, _, ga, _ := m.ReadOne(); ga != nil {
		t.Errorf("sampling again: %v", ga)
	}
}
