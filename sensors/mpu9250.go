// Package sensors provides a stratux interface to sensors used for AHRS calculations.
package sensors

import (
	"github.com/kidoman/embd"
	"github.com/xiaprojects/goflying/mpu9250"
)

const (
	mpu9250GyroRange  = 250 // mpu9250GyroRange is the default range to use for the Gyro.
	mpu9250AccelRange = 4   // mpu9250AccelRange is the default range to use for the Accel.
	mpu9250UpdateFreq = 30  // mpu9250UpdateFreq is the rate at which to update the sensor values.
)

// MPU9250 represents an InvenSense MPU9250 attached to the I2C bus and satisfies
// the IMUReader interface.
type MPU9250 struct {
	mpu *mpu9250.MPU9250

	lastTemp float64 // Die temperature from the last Read, degC
}

// NewMPU9250 returns an instance of the MPU9250 IMUReader, connected to an
// MPU9250 attached on the I2C bus at 0x68 (AD0 low).
func NewMPU9250(i2cbus *embd.I2CBus) (*MPU9250, error) {
	return NewMPU9250At(i2cbus, 0x68)
}

// NewMPU9250At is NewMPU9250 at addr: 0x68 (AD0 low) or 0x69 (AD0 high).
func NewMPU9250At(i2cbus *embd.I2CBus, addr byte) (*MPU9250, error) {
	var (
		m   MPU9250
		mpu *mpu9250.MPU9250
		err error
	)

	mpu, err = mpu9250.NewMPU9250At(i2cbus, addr, mpu9250GyroRange, mpu9250AccelRange, mpu9250UpdateFreq, true, false)
	if err != nil {
		return nil, err
	}

	m.mpu = mpu
	return &m, nil
}

// Read returns the average (since last reading) time, Gyro X-Y-Z, Accel X-Y-Z, Mag X-Y-Z,
// error reading Gyro/Accel, and error reading Mag.
func (m *MPU9250) Read() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MAGError error) {
	var (
		data *mpu9250.MPUData
		i    int8
	)
	data = new(mpu9250.MPUData)

	for data.N == 0 && i < 5 {
		var ok bool
		if data, ok = <-m.mpu.CAvg; !ok {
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
func (m *MPU9250) ReadOne() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MAGError error) {
	var (
		data *mpu9250.MPUData
	)
	data = new(mpu9250.MPUData)

	var ok bool
	if data, ok = <-m.mpu.C; !ok {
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

// Close stops reading the MPU.
func (m *MPU9250) Close() {
	m.mpu.CloseMPU()
}

// Temperature returns the die temperature in degC, averaged over the samples
// behind the last Read.  Only Read updates it, so call it from the goroutine
// that polls Read.
func (m *MPU9250) Temperature() float64 {
	return m.lastTemp
}
