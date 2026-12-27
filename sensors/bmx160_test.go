package sensors

import (
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kidoman/embd"
)

// bmi160Bus is a BMI160 at 0x69, at rest with 1 g on Z, whose data reads can be made to fail.
type bmi160Bus struct {
	*regBus
	dead    atomic.Bool  // every read fails
	failOne atomic.Int32 // this many reads of failReg fail, then it answers again
}

const bmi160FailReg = 0x16 // accelerometer Z, the axis that carries gravity

func (b *bmi160Bus) ReadFromReg(addr, reg byte, value []byte) error {
	if b.dead.Load() || (reg == bmi160FailReg && b.failOne.Add(-1) >= 0) {
		return errFakeI2C
	}
	return b.regBus.ReadFromReg(addr, reg, value)
}

func newBMI160OnBus(t *testing.T) (*bmi160Bus, *BMX160) {
	t.Helper()
	b := &bmi160Bus{regBus: newRegBus()}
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
	var i embd.I2CBus = b
	imu, err := NewBMX160At(&i, 0x69)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(imu.Close)
	return b, imu
}

// A BMI160 / BMX160 that stops answering gives an error, never 0 g and 0 deg/s, so the daemon
// gives up on it (#277); when it answers again the samples are valid again.
// Covers: RB-HLR-ATT-380
func TestBMX160DeadBus(t *testing.T) {
	const wait = 200 * time.Millisecond // four cycles of the driver
	b, imu := newBMI160OnBus(t)
	alive := func(when string) {
		t.Helper()
		time.Sleep(wait)
		if _, _, _, _, _, _, a3, _, _, _, gaErr, _ := imu.Read(); gaErr != nil || math.Abs(a3+1) > 0.01 {
			t.Fatalf("%s: a3 %.3f, error %v; want -1 g", when, a3, gaErr)
		}
	}
	alive("alive")

	b.dead.Store(true)
	time.Sleep(wait)
	imu.Read() // may still hold samples from before
	for i := 0; i < 3; i++ {
		time.Sleep(wait)
		if _, g1, g2, g3, a1, a2, a3, _, _, _, gaErr, _ := imu.Read(); gaErr == nil {
			t.Fatalf("every I2C read fails, yet Read gives gyro %v %v %v accel %v %v %v with no error", g1, g2, g3, a1, a2, a3)
		}
		if _, _, _, _, _, _, _, _, _, _, gaErr, _ := imu.ReadOne(); gaErr == nil {
			t.Fatal("every I2C read fails, yet ReadOne gives no error")
		}
	}

	b.dead.Store(false)
	time.Sleep(wait)
	imu.Read() // the cycle under way when the bus came back
	alive("after the bus is back")
}

// One register that fails once costs its cycle only: the average of the others stays right.
// Covers: RB-HLR-ATT-380
func TestBMX160OneFailedRegister(t *testing.T) {
	b, imu := newBMI160OnBus(t)
	time.Sleep(100 * time.Millisecond)
	imu.Read()
	b.failOne.Store(1)
	time.Sleep(400 * time.Millisecond) // eight cycles, one of them failed
	if b.failOne.Load() > 0 {
		t.Fatal("setup: no read failed")
	}
	if _, _, _, _, _, _, a3, _, _, _, gaErr, _ := imu.Read(); gaErr != nil || math.Abs(a3+1) > 0.01 {
		t.Errorf("one failed read among eight cycles: a3 %.3f, error %v; want -1 g and no error", a3, gaErr)
	}
}
