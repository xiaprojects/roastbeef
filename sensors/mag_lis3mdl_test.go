package sensors

import "testing"

// lisDev is a LIS3MDL whose output registers must be read with the
// auto-increment bit set, as the chip needs over I2C. (The HMC5883L probe's
// 3-byte read of 0x0A at 0x1E reads 0x0A three times on a real LIS3MDL, which
// is not "H43" either.)
func lisDev(t *testing.T, b *regBus, addr byte) *regDev {
	d := b.add(addr)
	d.regs[LIS3MDL_WHO_AM_I_REG] = LIS3MDL_WHO_AM_I_VAL
	d.onReadReg = func(reg byte, n int) {
		if n > 1 && reg == lis3mdlRegOutXL {
			t.Errorf("read %d registers from 0x%02x without the auto-increment bit", n, reg)
		}
		if reg == lis3mdlRegOutXL|lis3mdlAutoIncrement {
			copy(d.regs[reg:reg+6], d.regs[lis3mdlRegOutXL:])
		}
	}
	return d
}

// The Pololu address 0x1E first, then 0x1C; configured for X, Y and Z
// ultra-high-performance at 80 Hz, +/-4 G, continuous, block data update.
func TestLIS3MDLDetect(t *testing.T) {
	for _, addr := range []byte{LIS3MDL_ADDR_SA1_HIGH, LIS3MDL_ADDR_SA1_LOW} {
		b := newRegBus()
		d := lisDev(t, b, addr)
		d.regs[lis3mdlRegCtrl3] = 0x03 // power-down after power-on
		m, err := DetectMagnetometer(b.bus())
		if err != nil || m.Name() != "LIS3MDL" {
			t.Fatalf("at 0x%02x: %v, %v", addr, m, err)
		}
		for reg, want := range map[byte]byte{0x20: 0x7C, 0x21: 0x00, 0x22: 0x00, 0x23: 0x0C, 0x24: 0x40} {
			if d.regs[reg] != want {
				t.Errorf("at 0x%02x register 0x%02x = 0x%02x; want 0x%02x", addr, reg, d.regs[reg], want)
			}
		}
		m.Close()
		if d.regs[lis3mdlRegCtrl3] != 0x03 {
			t.Error("left measuring after Close")
		}
	}
}

// An HMC5883L at the shared 0x1E is still found first, and a chip at 0x1C or
// 0x1E with another ID in 0x0F is not written.
func TestLIS3MDLSharedAddresses(t *testing.T) {
	b := newRegBus()
	copy(b.add(HMC5883L_REAL_ADDR).regs[hmc5883lRegID:], hmc5883lIdentityStr)
	if m, err := DetectMagnetometer(b.bus()); err != nil || m.Name() != "HMC5883L" {
		t.Errorf("HMC5883L at 0x1E: %v, %v", m, err)
	}

	b = newRegBus()
	b.add(LIS3MDL_ADDR_SA1_LOW).regs[LIS3MDL_WHO_AM_I_REG] = 0x1A // an MMA8451's ID, in the wrong register
	b.add(LIS3MDL_ADDR_SA1_HIGH).regs[LIS3MDL_WHO_AM_I_REG] = 0x3C
	if m, err := DetectMagnetometer(b.bus()); err == nil {
		t.Fatalf("took a foreign chip for %s", m.Name())
	}
	if len(b.writes) != 0 {
		t.Errorf("wrote to foreign chips: %v", b.writes)
	}
}

// 6842 LSB/G, little-endian X, Y, Z; the previous sample while ZYXDA is clear.
func TestLIS3MDLRead(t *testing.T) {
	b := newRegBus()
	d := lisDev(t, b, LIS3MDL_ADDR_SA1_HIGH)
	m, err := NewLIS3MDL(b.bus())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := m.ReadMag(); err != errMagNoSample {
		t.Errorf("before the first sample: error %v, want errMagNoSample", err)
	}
	d.le16(0x28, 3421) // 50 uT
	d.le16(0x2A, -6842)
	d.le16(0x2C, 0)
	d.regs[lis3mdlRegStatus] = 0x08
	x, y, z, err := m.ReadMag()
	if err != nil || !near(x, 50) || !near(y, -100) || !near(z, 0) {
		t.Errorf("ReadMag = %v, %v, %v, %v; want 50, -100, 0 uT", x, y, z, err)
	}
	d.regs[lis3mdlRegStatus] = 0x00
	d.le16(0x28, 0)
	if x, _, _, err := m.ReadMag(); err != nil || !near(x, 50) {
		t.Errorf("no new sample: x %v, %v; want the previous 50 uT", x, err)
	}
}
