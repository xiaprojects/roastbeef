package sensors

import (
	"math"
	"testing"

	"github.com/xiaprojects/roastbeef/sensors/bmm150"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// With nothing on the bus no magnetometer is found and nothing is written.
func TestDetectMagnetometerEmptyBus(t *testing.T) {
	b := newRegBus()
	if m, err := DetectMagnetometer(b.bus()); err == nil {
		t.Fatalf("found %s on an empty bus", m.Name())
	}
	if len(b.writes) != 0 {
		t.Errorf("wrote on an empty bus: %v", b.writes)
	}
}

// Chips at the magnetometer addresses that are something else are read,
// never written: a 0x0D answering a chip ID other than 0xFF, an "H43" that is
// not, a 0x30 with another product ID, and a powered chip at 0x10 whose ID is
// not the BMM150's.
func TestDetectMagnetometerLeavesForeignChipsAlone(t *testing.T) {
	b := newRegBus()
	b.add(QMC5883L_ADDR).regs[qmc5883lRegChipID] = 0x12
	copy(b.add(HMC5883L_REAL_ADDR).regs[hmc5883lRegID:], "H44")
	b.add(MMC5883MA_ADDR).regs[mmc5883maRegProdID] = 0x0D
	foreign := b.add(0x10)
	foreign.regs[bmm150.RegPowerCtrl] = 0x01
	foreign.regs[bmm150.RegChipID] = 0x33
	b.add(HMC5883L_ADDR).regs[QMC5883P_CHIP_ID] = 0x81

	if m, err := DetectMagnetometer(b.bus()); err == nil {
		t.Fatalf("took a foreign chip for %s", m.Name())
	}
	if len(b.writes) != 0 {
		t.Errorf("wrote to foreign chips: %v", b.writes)
	}
}

// A QMC5883L whose SET/RESET period register reads something no QMC5883L
// holds is not one, even with 0xFF in the chip ID register.
func TestQMC5883LNeedsPlausibleSetReset(t *testing.T) {
	b := newRegBus()
	d := b.add(QMC5883L_ADDR)
	d.regs[qmc5883lRegChipID] = 0xFF
	d.regs[qmc5883lRegSetRst] = 0xFF
	if _, err := NewQMC5883L(b.bus()); err == nil {
		t.Fatal("accepted a chip whose registers all read 0xFF")
	}
	b.noWritesTo(t, QMC5883L_ADDR)
}

// QMC5883L: 3000 LSB/G at 8 G, little-endian X, Y, Z; the previous sample while
// DRDY is clear; an overflow is an error.
func TestQMC5883LRead(t *testing.T) {
	b := newRegBus()
	d := b.add(QMC5883L_ADDR)
	d.regs[qmc5883lRegChipID] = 0xFF
	m, err := NewQMC5883L(b.bus())
	if err != nil {
		t.Fatal(err)
	}
	if d.regs[qmc5883lRegCtrl1] != qmc5883lCtrl1Value || d.regs[qmc5883lRegSetRst] != 0x01 {
		t.Errorf("CTRL1 0x%02x, SET/RESET 0x%02x; want 0x%02x, 0x01", d.regs[qmc5883lRegCtrl1], d.regs[qmc5883lRegSetRst], qmc5883lCtrl1Value)
	}
	if _, _, _, err := m.ReadMag(); err != errMagNoSample {
		t.Errorf("before the first sample: error %v, want errMagNoSample", err)
	}
	d.le16(0, 1500)
	d.le16(2, -3000)
	d.le16(4, 600)
	d.regs[qmc5883lRegStatus] = 0x01
	x, y, z, err := m.ReadMag()
	if err != nil || !near(x, 50) || !near(y, -100) || !near(z, 20) {
		t.Errorf("ReadMag = %v, %v, %v, %v; want 50, -100, 20 uT", x, y, z, err)
	}
	d.regs[qmc5883lRegStatus] = 0x00
	if x2, _, _, err := m.ReadMag(); err != nil || x2 != x {
		t.Errorf("no new data: %v, %v; want the previous sample", x2, err)
	}
	d.regs[qmc5883lRegStatus] = 0x03
	if _, _, _, err := m.ReadMag(); err != errMagOverflow {
		t.Errorf("overflow: error %v, want errMagOverflow", err)
	}
}

// HMC5883L: the data registers run X, Z, Y, big-endian, 1090 LSB/Ga; -4096 is
// the overflow value.
func TestHMC5883LRead(t *testing.T) {
	b := newRegBus()
	d := b.add(HMC5883L_REAL_ADDR)
	copy(d.regs[hmc5883lRegID:], hmc5883lIdentityStr)
	m, err := NewHMC5883L(b.bus())
	if err != nil {
		t.Fatal(err)
	}
	d.be16(hmc5883lRegData, 545)    // X
	d.be16(hmc5883lRegData+2, 109)  // Z
	d.be16(hmc5883lRegData+4, -218) // Y
	d.regs[hmc5883lRegStatus] = 0x01
	x, y, z, err := m.ReadMag()
	if err != nil || !near(x, 50) || !near(y, -20) || !near(z, 10) {
		t.Errorf("ReadMag = %v, %v, %v, %v; want 50, -20, 10 uT", x, y, z, err)
	}
	d.be16(hmc5883lRegData+2, hmc5883lOverflow)
	if _, _, _, err := m.ReadMag(); err != errMagOverflow {
		t.Errorf("overflow: error %v, want errMagOverflow", err)
	}
}

// MMC5883MA: unsigned output with 32768 at zero field, 0.025 uT/LSB; each read
// starts the next measurement, and every mmc5883maSetInterval samples a SET
// pulse takes the place of one.
func TestMMC5883MARead(t *testing.T) {
	b := newRegBus()
	d := b.add(MMC5883MA_ADDR)
	d.regs[mmc5883maRegProdID] = mmc5883maProductID
	m, err := NewMMC5883MA(b.bus())
	if err != nil {
		t.Fatal(err)
	}
	d.le16(0, 32768+2000)
	d.le16(2, 32768-4000)
	d.le16(4, 32768)
	d.regs[mmc5883maRegStatus] = 0x01
	x, y, z, err := m.ReadMag()
	if err != nil || !near(x, 50) || !near(y, -100) || !near(z, 0) {
		t.Errorf("ReadMag = %v, %v, %v, %v; want 50, -100, 0 uT", x, y, z, err)
	}
	if last := b.writes[len(b.writes)-1]; last.reg != mmc5883maRegCtrl0 || last.val[0] != mmc5883maTMM {
		t.Errorf("last write %v; want TM_M to start the next measurement", last)
	}
	for i := 1; i < mmc5883maSetInterval; i++ {
		m.ReadMag()
	}
	if last := b.writes[len(b.writes)-1]; last.val[0] != mmc5883maSet {
		t.Errorf("after %d samples the last write is %v; want a SET pulse", mmc5883maSetInterval, last)
	}
	n := len(b.writes)
	if _, _, _, err := m.ReadMag(); err != nil {
		t.Errorf("read after the SET pulse: %v; want the previous sample", err)
	}
	if w := b.writes[n:]; len(w) != 1 || w[0].val[0] != mmc5883maTMM {
		t.Errorf("after the SET pulse: writes %v; want one TM_M", w)
	}
}

// A suspended BMM150 reads 0 in both the power and chip ID registers; it is
// powered, identified and started. A suspended chip that turns out to be
// something else gets its power register back as it was.
func TestBMM150Detect(t *testing.T) {
	b := newRegBus()
	d := b.add(0x12)
	d.onWrite = func(reg byte, val []byte) {
		if reg == bmm150.RegPowerCtrl && val[0]&0x01 != 0 {
			d.regs[bmm150.RegChipID] = bmm150.ChipID
		}
	}
	m, err := NewBMM150(b.bus())
	if err != nil {
		t.Fatal(err)
	}
	if m.Name() != "BMM150 at 0x12" || d.regs[bmm150.RegOpMode] != bmm150OpNormal20Hz {
		t.Errorf("%s, op mode 0x%02x; want BMM150 at 0x12 in normal mode", m.Name(), d.regs[bmm150.RegOpMode])
	}

	b = newRegBus()
	other := b.add(0x10) // all zero, stays zero when "powered"
	if _, err := NewBMM150(b.bus()); err == nil {
		t.Fatal("took an all-zero chip for a BMM150")
	}
	if other.regs[bmm150.RegPowerCtrl] != 0x00 {
		t.Errorf("power register left at 0x%02x; want it restored to 0x00", other.regs[bmm150.RegPowerCtrl])
	}
}

// CompositeIMU takes the gyro and accel from the IMU and the field from the
// magnetometer.
func TestCompositeIMU(t *testing.T) {
	c := NewCompositeIMU(fakeIMU{}, fakeMag{})
	_, g1, _, _, a1, _, _, m1, m2, m3, gaErr, magErr := c.Read()
	if g1 != 1 || a1 != 2 || m1 != 30 || m2 != 31 || m3 != 32 || gaErr != nil || magErr != nil {
		t.Errorf("Read: g1 %v a1 %v m %v %v %v errors %v %v", g1, a1, m1, m2, m3, gaErr, magErr)
	}
	if c.Temperature() != 41 {
		t.Errorf("Temperature %v; want the IMU's 41", c.Temperature())
	}
}

type fakeIMU struct{}

func (fakeIMU) Read() (int64, float64, float64, float64, float64, float64, float64, float64, float64, float64, error, error) {
	return 1, 1, 0, 0, 2, 0, 0, 9, 9, 9, nil, errNoIMUMagnetometer
}
func (f fakeIMU) ReadOne() (int64, float64, float64, float64, float64, float64, float64, float64, float64, float64, error, error) {
	return f.Read()
}
func (fakeIMU) Close()               {}
func (fakeIMU) Temperature() float64 { return 41 }

type fakeMag struct{}

func (fakeMag) ReadMag() (float64, float64, float64, error) { return 30, 31, 32, nil }
func (fakeMag) Name() string                                { return "fake" }
func (fakeMag) Close()                                      {}
