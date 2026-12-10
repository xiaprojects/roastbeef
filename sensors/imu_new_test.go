package sensors

import (
	"testing"
)

// gy85Bus has an ITG-3200 at gyroAddr and an ADXL345 at accelAddr, and a
// QMC5883P if withMag.
func gy85Bus(gyroAddr, accelAddr byte, withMag bool) *regBus {
	b := newRegBus()
	b.add(gyroAddr).regs[ITG3200_WHO_AM_I] = ITG3200_ID
	b.add(accelAddr).regs[ADXL345_DEVID] = ADXL345_DEVID_VAL
	if withMag {
		b.add(HMC5883L_ADDR).regs[QMC5883P_CHIP_ID] = QMC5883P_CHIP_ID_VAL
	}
	return b
}

// The GY-85 driver identifies all its chips before it writes to any: a chip
// at 0x68 whose register 0x00 reads like an ITG-3200 (an MPU-6050's trim bits
// can) is not written to when no ADXL345 answers.
func TestGY85IdentifiesBeforeWriting(t *testing.T) {
	b := newRegBus()
	b.add(0x68).regs[0x00] = 0x69
	if _, err := NewGY85At(b.bus(), 0x68); err == nil {
		t.Fatal("started a GY-85 without an ADXL345")
	}
	b.noWritesTo(t, 0x68)
}

// Without its QMC5883P the board still starts, attitude only, and says so;
// the ITG-3205 and ADXL345 work at their alternative addresses.
func TestGY85WithoutMagnetometer(t *testing.T) {
	b := gy85Bus(0x69, ADXL345_ADDR_ALT, false)
	m, err := NewGY85At(b.bus(), 0x69)
	if err != nil {
		t.Fatal(err)
	}
	if m.HasMagnetometer() {
		t.Error("HasMagnetometer with no QMC5883P")
	}
	if _, _, _, _, _, _, _, _, _, _, ga, mag := m.Read(); ga != nil || mag != errNoMagnetometer {
		t.Errorf("Read errors %v, %v; want nil, errNoMagnetometer", ga, mag)
	}
	if len(b.writesTo(0x69)) == 0 || len(b.writesTo(ADXL345_ADDR_ALT)) == 0 {
		t.Error("gyro or accel at the alternative address not configured")
	}
	b.noWritesTo(t, HMC5883L_ADDR)

	m, err = NewGY85(gy85Bus(0x68, ADXL345_ADDR, true).bus())
	if err != nil || !m.HasMagnetometer() {
		t.Errorf("GY-85 with its QMC5883P: %v, HasMagnetometer %v", err, m != nil && m.HasMagnetometer())
	}
}

// The ITG-3200's WHO_AM_I holds the address in bits 6:1; bit 0 is not defined.
func TestIsITG3200ID(t *testing.T) {
	for v, want := range map[byte]bool{0x68: true, 0x69: true, 0xE9: true, 0x6A: false, 0x24: false} {
		if IsITG3200ID(v) != want {
			t.Errorf("IsITG3200ID(0x%02x) = %v", v, !want)
		}
	}
}

// ICM-42688-P: wrong WHO_AM_I, nothing written; the right one is configured
// for +/-500 deg/s, +/-8 g, 50 Hz with a 10 Hz filter, and the big-endian data
// is scaled.
func TestICM42688(t *testing.T) {
	b := newRegBus()
	d := b.add(0x69)
	d.regs[ICM42688_WHO_AM_I_REG] = 0x71
	if _, err := NewICM42688(b.bus(), 0x69); err == nil {
		t.Fatal("took an MPU-9250 for an ICM-42688-P")
	}
	b.noWritesTo(t, 0x69)

	d.regs[ICM42688_WHO_AM_I_REG] = ICM42688_WHO_AM_I_VAL
	m, err := NewICM42688(b.bus(), 0x69)
	if err != nil {
		t.Fatal(err)
	}
	if d.regs[icm42688RegGyroConfig0] != 0x49 || d.regs[icm42688RegAccelConfig0] != 0x29 ||
		d.regs[icm42688RegGyroAccelCfg0] != 0x77 || d.regs[icm42688RegPwrMgmt0] != 0x0F {
		t.Errorf("config GYRO 0x%02x ACCEL 0x%02x FILT 0x%02x PWR 0x%02x; want 0x49 0x29 0x77 0x0F",
			d.regs[icm42688RegGyroConfig0], d.regs[icm42688RegAccelConfig0], d.regs[icm42688RegGyroAccelCfg0], d.regs[icm42688RegPwrMgmt0])
	}
	d.be16(0x1D, 1325) // 35 degC
	d.be16(0x1F, 4096) // 1 g
	d.be16(0x21, -2048)
	d.be16(0x23, 0)
	d.be16(0x25, 655) // 10 deg/s
	d.be16(0x27, -1310)
	d.be16(0x29, 6550)
	_, g1, g2, g3, a1, a2, a3, _, _, _, ga, mag := m.Read()
	if ga != nil || mag != errNoIMUMagnetometer || !near(g1, 10) || !near(g2, -20) || !near(g3, 100) ||
		!near(a1, 1) || !near(a2, -0.5) || !near(a3, 0) {
		t.Errorf("Read = g %v %v %v a %v %v %v, errors %v %v", g1, g2, g3, a1, a2, a3, ga, mag)
	}
	if tc := m.Temperature(); tc < 34.99 || tc > 35.01 {
		t.Errorf("Temperature %v; want 35", tc)
	}
	d.be16(0x29, icm42688Invalid)
	if _, _, _, _, _, _, _, _, _, _, ga, _ := m.Read(); ga == nil {
		t.Error("the not-ready value -32768 read as a sample")
	}
}

// BMI088/BMI055: a gyro chip ID with no matching accelerometer is left alone;
// the accelerometer ID tells the two apart, and each is scaled by its own law.
func TestBMI08x(t *testing.T) {
	b := newRegBus()
	b.add(0x68).regs[0x00] = BMI08X_GYRO_CHIP_ID
	b.add(0x18).regs[0x00] = 0x33 // some other accelerometer
	if _, err := NewBMI08x(b.bus(), 0x68); err == nil {
		t.Fatal("started without a BMI088/BMI055 accelerometer")
	}
	b.noWritesTo(t, 0x68)
	b.noWritesTo(t, 0x18)

	b = newRegBus()
	g := b.add(0x68)
	g.regs[0x00] = BMI08X_GYRO_CHIP_ID
	a := b.add(0x19)
	a.regs[0x00] = BMI088_ACC_CHIP_ID
	m, err := NewBMI08x(b.bus(), 0x68)
	if err != nil {
		t.Fatal(err)
	}
	if m.Name() != "BMI088" || a.regs[bmi088AccRegPwrCtrl] != bmi088AccOn || a.regs[bmi088AccRegRange] != bmi088AccRange12g {
		t.Errorf("%s, ACC_PWR_CTRL 0x%02x, ACC_RANGE 0x%02x", m.Name(), a.regs[bmi088AccRegPwrCtrl], a.regs[bmi088AccRegRange])
	}
	g.le16(bmi08xGyroRegRate, 6554)  // 100 deg/s at 500/32768
	a.le16(bmi088AccRegData+4, 2731) // 1 g at 12/32768
	a.regs[bmi088AccRegTempMSB], a.regs[bmi088AccRegTempMSB+1] = 0x17, 0xC0
	_, g1, _, _, _, _, a3, _, _, _, ga, _ := m.Read()
	if ga != nil || g1 < 99.99 || g1 > 100.01 || a3 < 0.999 || a3 > 1.001 {
		t.Errorf("BMI088 Read: g1 %v a3 %v err %v", g1, a3, ga)
	}
	if m.Temperature() != 46.75 {
		t.Errorf("BMI088 temperature %v; want 46.75", m.Temperature())
	}

	b = newRegBus()
	g = b.add(0x69)
	g.regs[0x00] = BMI08X_GYRO_CHIP_ID
	a = b.add(0x18)
	a.regs[0x00] = BMI055_ACC_CHIP_ID
	m, err = NewBMI08x(b.bus(), 0x69)
	if err != nil || m.Name() != "BMI055" {
		t.Fatalf("BMI055: %v", err)
	}
	a.le16(bmi055AccRegData+4, 256<<4|0x01) // 256 counts, new_data set
	a.regs[bmi055AccRegTemp] = 0xFE         // -1 * 0.5 + 23
	_, _, _, _, _, _, a3, _, _, _, ga, _ = m.Read()
	if ga != nil || !near(a3, 256*0.00391) || m.Temperature() != 22 {
		t.Errorf("BMI055 Read: a3 %v temp %v err %v", a3, m.Temperature(), ga)
	}
}

// The BMI088 temperature: 11 bits over TEMP_MSB/LSB, two's complement.
func TestBMI088Temp(t *testing.T) {
	if v := bmi088Temp(0xE3, 0xE0); v != -5.125 {
		t.Errorf("bmi088Temp(0xE3, 0xE0) = %v; want -5.125", v)
	}
}

// The BMX160 driver takes a BMX160 (0xD8) or BMI160 (0xD1) and writes nothing
// to any other chip.
func TestBMX160RejectsOtherChips(t *testing.T) {
	b := newRegBus()
	b.add(0x69).regs[0x00] = 0x24 // a BMI270
	if _, err := NewBMX160At(b.bus(), 0x69); err == nil {
		t.Fatal("took a BMI270 for a BMX160/BMI160")
	}
	b.noWritesTo(t, 0x69)
}
