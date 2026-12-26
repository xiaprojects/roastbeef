package sensors

import (
	"math"
	"testing"
	"time"
)

// Symptom: when a BMI160/BMX160 stops answering on the I2C bus, Read goes on returning
// samples of 0 deg/s and 0 g with no error, so the IMU is never given up on: no imu-read
// alert, no failure flag, no fail-over.
// Cause: sensors/bmx160/bmx160.go readSensors: a failed i2cRead2 gives 0, which is added to
// the averages and counted (n++), and makeAvgData never looks at gaError.
// Authority: RB-HLR-ATT-380 (a lost IMU leaves no attitude standing); makeAvgData's own
// "No new accel/gyro values" error, and every other IMU driver of this package.
// Issue: #277
func TestBugSensorsBMX160DeadBus(t *testing.T) {
	b := newRegBus()
	d := b.add(0x69)
	d.regs[0x00] = 0xD1 // a BMI160
	d.regs[0x1B] = 0x02 // the gyro self test passed
	d.onWrite = func(reg byte, val []byte) {
		if reg != 0x6D {
			return
		}
		switch v := val[0]; v {
		case 0x09, 0x0D: // the accelerometer self test, either way: +-1.5 g at 8 g
			a := 6144
			if v == 0x0D {
				a = -a
			}
			for r := byte(0x12); r < 0x18; r += 2 {
				d.le16(r, a)
			}
		case 0x10: // the gyro self test, the last: at rest from here
			d.le16(0x12, 0)
			d.le16(0x14, 0)
			d.le16(0x16, 8192) // 1 g at 4 g
		}
	}
	imu, err := NewBMX160At(b.bus(), 0x69)
	if err != nil {
		t.Fatal(err)
	}
	defer imu.Close()
	time.Sleep(200 * time.Millisecond)
	if _, _, _, _, _, _, a3, _, _, _, gaErr, _ := imu.Read(); gaErr != nil || math.Abs(a3+1) > 0.01 {
		t.Fatalf("alive: a3 %.3f, error %v; want -1 g", a3, gaErr)
	}

	d.fail = true // the chip drops off the bus
	time.Sleep(200 * time.Millisecond)
	imu.Read() // may still hold samples from before
	for i := 0; i < 3; i++ {
		time.Sleep(200 * time.Millisecond)
		if _, g1, g2, g3, a1, a2, a3, _, _, _, gaErr, _ := imu.Read(); gaErr == nil {
			t.Fatalf("every I2C read fails, yet Read gives gyro %v %v %v accel %v %v %v with no error", g1, g2, g3, a1, a2, a3)
		}
	}
}

// Symptom: the BME680 gas plate is not heated to the 320 degC asked for, so the gas
// resistance and the CO EST gauge are measured at an arbitrary heater setting.
// Cause: sensors/bme680.go calcHeaterRes: "A * B / 10" is evaluated from the left and A * B,
// about 4e9, overflows int32; Bosch divides B by 10 before the product.
// Authority: the heater formula of the BME680 datasheet, in floating point:
// 3.4*((v5*4/(4+range)/(1+val*0.002))-25), v5 = (GH1/16+49)*(1+(GH2/32768*0.0005+0.00235)*T)+GH3/1024*amb.
// It gives 116.0 for these coefficients; Bosch's integer version, 115.
// Issue: #288
func TestBugSensorsBME680HeaterOverflow(t *testing.T) {
	b := &BME680{parGH1: -30, parGH2: -10000, parGH3: 18, resHeatRange: 1, resHeatVal: 46}
	if got := int(b.calcHeaterRes(320)); got < 115 || got > 117 {
		t.Errorf("heater resistance code for 320 degC = %d; want 116 +-1", got)
	}
}
