/*
	deadimu_test.go: an ICM-20948 or MPU-9250 whose I2C bus dies while in use (#312).

	The chips are simulated on the bus, so that the real drivers of goflying, the readers
	of sensors/ and the attitude loop run together. With goflying v1.2.2 a failed read was
	averaged in as 0 g and 0 deg/s without an error, and the daemon never knew.
*/

package main

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/kidoman/embd"
	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/sensors"
)

var errBusDead = errors.New("simulated i2c: no answer")

// imuBus is an I2C bus with one IMU on it, at 0x68, and no magnetometer inside it. Its
// registers read the same all the time. Writes are accepted and forgotten, except the
// ICM-20948's register bank: the samples are in bank 0 only.
type imuBus struct {
	embd.I2CBus // the methods the drivers do not use
	mu          sync.Mutex
	regs        map[byte]byte
	banked      bool
	bank        byte
	dead        bool
	failReg     int // the next read of this register fails, -1 for none
}

// newIMUBus is a bus with the chip "ICM-20948" or "MPU-9250", which measures accel and
// gyro, in counts, and a temperature of 0x0800 counts.
func newIMUBus(chip string, accel, gyro [3]int16) *imuBus {
	b := &imuBus{regs: map[byte]byte{}, failReg: -1}
	word := func(reg byte, v int16) { b.regs[reg], b.regs[reg+1] = byte(uint16(v)>>8), byte(v) }
	accelReg, gyroReg, tempReg := byte(0x3B), byte(0x43), byte(0x41)
	if chip == "ICM-20948" {
		b.banked = true
		b.regs[ICMREG_WHO_AM_I] = ICMREG_WHO_AM_I_VAL
		accelReg, gyroReg, tempReg = 0x2D, 0x33, 0x39
	} else {
		b.regs[MPUREG_WHO_AM_I] = MPUREG_WHO_AM_I_VAL
	}
	for i := range accel {
		word(accelReg+byte(2*i), accel[i])
		word(gyroReg+byte(2*i), gyro[i])
	}
	word(tempReg, 0x0800)
	return b
}

func (b *imuBus) setDead(dead bool) { b.mu.Lock(); b.dead = dead; b.mu.Unlock() }

func (b *imuBus) ReadFromReg(addr, reg byte, v []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.dead || addr != 0x68 {
		return errBusDead
	}
	if b.bank == 0 && b.failReg >= int(reg) && b.failReg < int(reg)+len(v) {
		b.failReg = -1
		return errBusDead
	}
	for i := range v {
		v[i] = 0
		if b.bank == 0 {
			v[i] = b.regs[reg+byte(i)]
		}
	}
	return nil
}

func (b *imuBus) ReadByteFromReg(addr, reg byte) (byte, error) {
	var v [1]byte
	err := b.ReadFromReg(addr, reg, v[:])
	return v[0], err
}

func (b *imuBus) ReadWordFromReg(addr, reg byte) (uint16, error) {
	var v [2]byte
	err := b.ReadFromReg(addr, reg, v[:])
	return uint16(v[0])<<8 | uint16(v[1]), err
}

func (b *imuBus) WriteByteToReg(addr, reg, value byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.dead || addr != 0x68 {
		return errBusDead
	}
	if b.banked && reg == 0x7F {
		b.bank = value >> 4 & 3
	}
	return nil
}

func (b *imuBus) WriteToReg(addr, reg byte, value []byte) error {
	return b.WriteByteToReg(addr, 0, 0)
}

// waitFor polls cond and returns how long it took, or false after max.
func waitFor(max time.Duration, cond func() bool) (time.Duration, bool) {
	for from := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		if cond() {
			return time.Since(from), true
		}
		if time.Since(from) > max {
			return max, false
		}
	}
}

// checkDeadIMU runs the daemon's own detection, attitude loop, source manager and
// reconnection on the simulated chip: the bus dies, and comes back.
func checkDeadIMU(t *testing.T, chip string, backup bool) {
	priority := []string{ATT_SRC_INTERNAL}
	if backup {
		priority = append(priority, ATT_SRC_NETWORK)
	}
	attitudeChildState(priority...)
	globalSettings.SensorQuaternion = levelCage(t, axisMount(-1, -2))
	globalSettings.MagSensorQuaternion = makeMagOrientationQuaternion()
	globalSettings.C = accelCorrect([3]float64{0, 0, 1})
	// Level and at rest at +-4 g and 250 deg/s, with a gyro bias of 1 deg/s that is already
	// calibrated: a zero D makes the loop calibrate for 5 s at each connection.
	globalSettings.D = [3]float64{131 * 250.0 / math.MaxInt16, 0, 0}
	bus := newIMUBus(chip, [3]int16{0, 0, 8192}, [3]int16{131, 0, 0})
	i2cbus, i2cbus0 = bus, &imuBus{dead: true}
	if !initIMU(i2cbus) {
		t.Fatal("the simulated IMU was not detected")
	}
	globalStatus.IMUConnected = true

	go func() { // a GPS with a fix, standing still
		for ; ; time.Sleep(100 * time.Millisecond) {
			mySituation.muGPS.Lock()
			globalStatus.GPS_connected = true
			mySituation.GPSFixQuality, mySituation.GPSHorizontalAccuracy = 1, 5
			mySituation.GPSLastFixLocalTime = stratuxClock.Time
			mySituation.GPSLastGroundTrackTime = stratuxClock.Time
			mySituation.muGPS.Unlock()
		}
	}()
	go attitudeSourceManager()
	go sensorAttitudeSender()

	state := func() (src string, roll, pitch, g float64) {
		mySituation.muAttitude.Lock()
		defer mySituation.muAttitude.Unlock()
		return activeAttitudeSource, mySituation.AHRSRoll, mySituation.AHRSPitch, mySituation.AHRSGLoad
	}
	internalLevel := func() bool {
		src, roll, pitch, g := state()
		return src == ATT_SRC_INTERNAL && math.Abs(roll) < 0.5 && math.Abs(pitch) < 0.5 && math.Abs(g-1) < 0.01
	}
	if _, ok := waitFor(15*time.Second, internalLevel); !ok {
		src, roll, pitch, g := state()
		t.Fatalf("IMU working: source %q roll %v pitch %v G %v; want INTERNAL, level, 1 G", src, roll, pitch, g)
	}
	if up, _ := raised("imu-read"); up {
		t.Fatal("imu-read raised with the IMU working")
	}

	if backup {
		postBridge(map[string]float32{"roll_deg": 33.5, "pitch_deg": -12.25})
		time.Sleep(300 * time.Millisecond)
		if !internalLevel() {
			t.Fatal("the backup is used with the IMU working")
		}
	}

	bus.setDead(true)
	died := time.Now()
	if backup {
		// 1 s without a sample, and a tick of the manager: before the IMU is given up on.
		took, ok := waitFor(6*time.Second, func() bool { src, roll, _, _ := state(); return src == ATT_SRC_NETWORK && roll == 33.5 })
		if !ok {
			src, roll, pitch, g := state()
			t.Fatalf("6 s after the bus died: source %q roll %v pitch %v G %v; want NETWORK's attitude", src, roll, pitch, g)
		}
		if took > 2*time.Second {
			t.Errorf("changed to the backup after %v; want about 1.1 s", took)
		}
	}
	if _, ok := waitFor(6*time.Second, func() bool { up, _ := raised("imu-read"); return up }); !ok {
		src, roll, pitch, g := state()
		t.Fatalf("6 s after the bus died: no imu-read, IMUConnected %v, source %q roll %v pitch %v G %v",
			globalStatus.IMUConnected, src, roll, pitch, g)
	}
	if took := time.Since(died); took > 4*time.Second {
		t.Errorf("the IMU was given up on after %v; want about 2.6 s, 51 failed reads at 20 Hz", took)
	}
	if _, pushed := raised("imu-read"); !alerted(pushed, EVENT_TYPE_SYSTEM_DANGER_ATTITUDE) {
		t.Errorf("alerts %v; want an attitude alert", pushed)
	}
	time.Sleep(300 * time.Millisecond) // a few ticks of the manager
	src, roll, pitch, g := state()
	if backup && (src != ATT_SRC_NETWORK || roll != 33.5 || pitch != -12.25) {
		t.Errorf("IMU given up on: source %q roll %v pitch %v; want NETWORK's 33.5, -12.25", src, roll, pitch)
	}
	if !backup && (src != ATT_SRC_NONE || roll != ahrs.Invalid || pitch != ahrs.Invalid || g != ahrs.Invalid || isAHRSValid()) {
		t.Errorf("IMU given up on: source %q roll %v pitch %v G %v, current %v; want none, Invalid, not current",
			src, roll, pitch, g, isAHRSValid())
	}

	// pollSensors looks for the IMU every 4 s.
	bus.setDead(false)
	go pollSensors()
	if _, ok := waitFor(10*time.Second, func() bool { up, _ := raised("imu-read"); return globalStatus.IMUConnected && !up }); !ok {
		t.Fatalf("10 s after the bus came back: IMUConnected %v, or imu-read still raised", globalStatus.IMUConnected)
	}
	// Back to INTERNAL: at once if there is no other source, else after 10 s of health.
	if _, ok := waitFor(15*time.Second, internalLevel); !ok {
		src, roll, pitch, g := state()
		t.Errorf("after the IMU came back: source %q roll %v pitch %v G %v; want INTERNAL, level, 1 G", src, roll, pitch, g)
	}
}

// When the bus dies, the IMU is given up on, the attitude is not available and the
// imu-read alert is up; when it comes back, the IMU is used again and the alert is gone.
//
// Each of these runs in a child process, 10 to 20 s, in parallel.
// Covers: RB-HLR-ATT-240, RB-HLR-ATT-250, RB-HLR-ATT-260, RB-HLR-ATT-380, RB-HLR-ALR-150, RB-HLR-ALR-160
func TestDeadBusICM20948(t *testing.T) {
	if inChild(t) {
		checkDeadIMU(t, "ICM-20948", false)
	}
}

// Covers: RB-HLR-ATT-240, RB-HLR-ATT-250, RB-HLR-ATT-260, RB-HLR-ATT-380, RB-HLR-ALR-150, RB-HLR-ALR-160
func TestDeadBusMPU9250(t *testing.T) {
	if inChild(t) {
		checkDeadIMU(t, "MPU-9250", false)
	}
}

// The same with a healthy second source, which takes over before the IMU is given up on.
// Covers: RB-HLR-ATT-380, RB-HLR-ATT-390, RB-HLR-ATT-400, RB-HLR-ATT-410
func TestDeadBusICM20948WithBackup(t *testing.T) {
	if inChild(t) {
		checkDeadIMU(t, "ICM-20948", true)
	}
}

// Covers: RB-HLR-ATT-380, RB-HLR-ATT-390, RB-HLR-ATT-400, RB-HLR-ATT-410
func TestDeadBusMPU9250WithBackup(t *testing.T) {
	if inChild(t) {
		checkDeadIMU(t, "MPU-9250", true)
	}
}

// One register that fails once costs that sample only: the reader gives no error, and
// the average of the other samples is right.
// Covers: RB-HLR-ATT-240
func TestOneFailedIMURegister(t *testing.T) {
	type register struct {
		name string
		reg  int
	}
	for chip, regs := range map[string][]register{
		"ICM-20948": {{"accel Z", 0x31}, {"gyro X", 0x33}, {"temperature", 0x39}},
		"MPU-9250":  {{"accel Z", 0x3F}, {"gyro X", 0x43}, {"temperature", 0x41}},
	} {
		chip, regs := chip, regs
		t.Run(chip, func(t *testing.T) {
			t.Parallel()
			bus := newIMUBus(chip, [3]int16{1000, -2000, 8192}, [3]int16{300, -600, 900})
			var i2c embd.I2CBus = bus
			var imu sensors.IMUReader
			var err error
			if chip == "ICM-20948" {
				imu, err = sensors.NewICM20948At(&i2c, 0x68)
			} else {
				imu, err = sensors.NewMPU9250At(&i2c, 0x68)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer imu.Close()
			// read is the average over 300 ms: about 13 samples (ICM-20948) or 9 (MPU-9250).
			// The next read of the register fail (-1 for none) fails, once, in that time.
			read := func(fail int) (v [7]float64) {
				imu.Read()
				bus.mu.Lock()
				bus.failReg = fail
				bus.mu.Unlock()
				time.Sleep(300 * time.Millisecond)
				var gaErr error
				_, v[0], v[1], v[2], v[3], v[4], v[5], _, _, _, gaErr, _ = imu.Read()
				if gaErr != nil {
					t.Errorf("gyro/accel error: %v", gaErr)
				}
				v[6] = imu.(sensors.IMUTemperature).Temperature()
				return
			}
			want := read(-1)
			if math.Abs(want[5]-1) > 0.001 || want[0] == 0 {
				t.Fatalf("before: %v; want 1 g on Z and a rate on X", want)
			}
			for _, r := range regs {
				got := read(r.reg)
				bus.mu.Lock()
				pending := bus.failReg >= 0
				bus.mu.Unlock()
				if pending {
					t.Fatalf("%s was never read", r.name)
				}
				for i := range want {
					if math.Abs(got[i]-want[i]) > 1e-6 {
						t.Errorf("%s failed once: gyro, accel, temperature %v; want %v", r.name, got, want)
						break
					}
				}
			}
		})
	}
}
