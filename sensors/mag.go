package sensors

import (
	"errors"
	"log"

	"github.com/kidoman/embd"
)

// MagReader is a magnetometer on its own chip, paired with an IMU that has none
// (see CompositeIMU). Fields are in microtesla on the chip's own axes; how the
// chip sits relative to the accelerometer is the MagAxisMapping setting.
type MagReader interface {
	// ReadMag returns the latest field. When the chip has no new sample yet it
	// returns the previous one; an error means no usable sample.
	ReadMag() (x, y, z float64, err error)
	// Name is the chip's name, for the log and the status page.
	Name() string
	// Close stops the chip; the bus is managed by the caller.
	Close()
}

var (
	errMagNoSample = errors.New("magnetometer: no sample yet")
	errMagOverflow = errors.New("magnetometer: field out of range")
)

// magDetectors are tried in order by DetectMagnetometer. Each one identifies its
// chip by reading registers only, and writes nothing to an address whose chip
// does not answer with the right identity.
var magDetectors = []func(*embd.I2CBus) (MagReader, error){
	NewQMC5883P, // 0x2C, ID 0x80
	NewQMC5883L, // 0x0D, ID 0xFF in 0x0D
	NewHMC5883L, // 0x1E, "H43"
	NewMMC5883MA,
	NewBMM150,  // 0x10..0x13, ID 0x32 once powered
	NewLIS3MDL, // 0x1E, 0x1C, ID 0x3D in 0x0F; after the HMC5883L, which shares 0x1E
}

// DetectMagnetometer returns the first standalone magnetometer that answers on
// the bus, or an error if there is none.
func DetectMagnetometer(i2cbus *embd.I2CBus) (MagReader, error) {
	for _, detect := range magDetectors {
		if m, err := detect(i2cbus); err == nil {
			log.Printf("Magnetometer %s detected", m.Name())
			return m, nil
		}
	}
	return nil, errors.New("no standalone magnetometer found")
}

// magLatest keeps the last good sample, for chips polled faster than they
// measure.
type magLatest struct {
	x, y, z float64
	have    bool
}

func (l *magLatest) set(x, y, z float64) (float64, float64, float64, error) {
	l.x, l.y, l.z, l.have = x, y, z, true
	return x, y, z, nil
}

func (l *magLatest) last() (float64, float64, float64, error) {
	if !l.have {
		return 0, 0, 0, errMagNoSample
	}
	return l.x, l.y, l.z, nil
}
