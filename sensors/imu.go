// Package sensors provides a stratux interface to sensors used for AHRS calculations.
package sensors

import "errors"

// errIMUClosed is what Read and ReadOne return once Close has stopped a driver
// that delivers its samples on channels (MPU9250, ICM20948, BMX160): the AHRS
// goroutine can be waiting in Read when the web UI closes the IMU, and must
// get an error rather than the nil sample a closed channel yields.
var errIMUClosed = errors.New("IMU Error: IMU reader is closed")

// errNoIMUMagnetometer is the magnetometer error of an IMU chip that has none.
var errNoIMUMagnetometer = errors.New("IMU has no magnetometer")

// IMUReader provides an interface to various Inertial Measurement Unit sensors,
// such as the InvenSense MPU9150 or MPU9250.  It is a light abstraction on top
// of the current github.com/westphae/goflying MPU9250 driver so that it can accommodate other types
// of drivers.
type IMUReader interface {
	// Read returns the average (since last reading) time, Gyro X-Y-Z, Accel X-Y-Z, Mag X-Y-Z,
	// error reading Gyro/Accel, and error reading Mag.
	Read() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error)
	// ReadOne returns the most recent time, Gyro X-Y-Z, Accel X-Y-Z, Mag X-Y-Z,
	// error reading Gyro/Accel, and error reading Mag.
	ReadOne() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error)
	// Close stops reading the MPU.
	Close()
}

// IMUTemperature is implemented by IMU readers that can report their die
// temperature, which the daemon logs next to the gyro for drift analysis.
// Temperature returns it in degC from the last Read; call it from the
// goroutine that polls Read.
type IMUTemperature interface {
	Temperature() float64
}

// MagnetometerPresence is implemented by IMU readers that can tell whether
// their chip set includes a magnetometer that is read. One that reports false
// gets paired with a standalone magnetometer (CompositeIMU) when the daemon
// finds one; a reader that does not implement it is taken to have its own.
type MagnetometerPresence interface {
	HasMagnetometer() bool
}

var (
	_ MagnetometerPresence = (*GY85)(nil)
	_ MagnetometerPresence = (*BMI270)(nil)
	_ MagnetometerPresence = (*BMX160)(nil)
	_ MagnetometerPresence = (*ICM42688)(nil)
	_ MagnetometerPresence = (*BMI08x)(nil)
	_ MagnetometerPresence = (*QMI8658)(nil)
)

// Every IMU driver in this package reports its die temperature.
var (
	_ IMUTemperature = (*CompositeIMU)(nil)
	_ IMUTemperature = (*ICM42688)(nil)
	_ IMUTemperature = (*BMI08x)(nil)
	_ IMUTemperature = (*QMI8658)(nil)
	_ IMUTemperature = (*GY85)(nil)
	_ IMUTemperature = (*BMI270)(nil)
	_ IMUTemperature = (*BMX160)(nil)
	_ IMUTemperature = (*ICM20948)(nil)
	_ IMUTemperature = (*MPU9250)(nil)
)
