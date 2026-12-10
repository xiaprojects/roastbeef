// Package sensors provides a stratux interface to sensors used for AHRS calculations.
package sensors

import (
	"github.com/kidoman/embd"
	"github.com/xiaprojects/roastbeef/sensors/bmx160"
)

const (
	bmx160GyroRange  = 125 // bmx160GyroRange is the default range to use for the Gyro.
	bmx160AccelRange = 4   // bmx160AccelRange is the default range to use for the Accel.
	bmx160UpdateFreq = 200 // bmx160UpdateFreq is the rate at which to update the sensor values.
)

// BMX160 is a Bosch BMX160 attached to the I2C bus and satisfies
// the IMUReader interface.
type BMX160 struct {
	dev *bmx160.BMX160

	lastTemp float64 // Die temperature from the last Read, degC
}

// NewBMX160 returns an instance of the BMX160 IMUReader, connected to a
// BMX160 attached on the I2C bus at 0x68.
func NewBMX160(i2cbus *embd.I2CBus) (*BMX160, error) {
	return NewBMX160At(i2cbus, bmx160.BMI160_I2C_ADDR)
}

// NewBMX160At returns the IMUReader of a BMX160 or a plain BMI160 at addr
// (0x68 or 0x69). On a BMX160 the BMM150 magnetometer is read too; if it does
// not come up the IMU still runs, without it (HasMagnetometer says which).
func NewBMX160At(i2cbus *embd.I2CBus, addr byte) (*BMX160, error) {
	dev, err := bmx160.NewAt(i2cbus, addr, bmx160GyroRange, bmx160AccelRange, bmx160UpdateFreq, true, false)
	if err != nil {
		return nil, err
	}

	return &BMX160{dev: dev}, nil
}

// HasMagnetometer reports whether the BMM150 of a BMX160 is read: false on a
// BMI160, or when the magnetometer did not start.
func (m *BMX160) HasMagnetometer() bool { return m.dev.MagEnabled() }

// Read returns the average (since last reading) time, Gyro X-Y-Z, Accel X-Y-Z, Mag X-Y-Z,
// error reading Gyro/Accel, and error reading Mag.
func (m *BMX160) Read() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MAGError error) {
	var i int8
	data := new(bmx160.BMX160Data)

	for data.N == 0 && i < 5 {
		var ok bool
		if data, ok = <-m.dev.CAvg; !ok {
			GAError, MAGError = errIMUClosed, errIMUClosed
			return
		}
		T = data.T.UnixNano()
		G1 = data.G1
		G2 = data.G2
		G3 = data.G3
		A1 = data.A1
		A2 = data.A2
		A3 = data.A3
		M1 = data.M1
		M2 = data.M2
		M3 = data.M3
		GAError = data.GAError
		MAGError = data.MagError
		i++
	}
	if data.N > 0 {
		m.lastTemp = data.Temp
	}
	return
}

// ReadOne returns the most recent time, Gyro X-Y-Z, Accel X-Y-Z, Mag X-Y-Z,
// error reading Gyro/Accel, and error reading Mag.
func (m *BMX160) ReadOne() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MAGError error) {
	data, ok := <-m.dev.C
	if !ok {
		GAError, MAGError = errIMUClosed, errIMUClosed
		return
	}
	T = data.T.UnixNano()
	G1 = data.G1
	G2 = data.G2
	G3 = data.G3
	A1 = data.A1
	A2 = data.A2
	A3 = data.A3
	M1 = data.M1
	M2 = data.M2
	M3 = data.M3
	GAError = data.GAError
	MAGError = data.MagError
	return
}

// Close stops reading the BMX160.
func (m *BMX160) Close() {
	m.dev.Close()
}

// Temperature returns the die temperature in degC, averaged over the samples
// behind the last Read.  Only Read updates it, so call it from the goroutine
// that polls Read.
func (m *BMX160) Temperature() float64 {
	return m.lastTemp
}
