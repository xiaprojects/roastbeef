package sensors

import (
	"fmt"

	"github.com/kidoman/embd"
)

// HMC5883L (Honeywell) at 0x1E, the original chip of the GY-271 and early GY-85.
const (
	HMC5883L_REAL_ADDR  = 0x1E
	hmc5883lRegConfigA  = 0x00 // [avg 6:5][ODR 4:2][mode 1:0]
	hmc5883lRegConfigB  = 0x01 // [gain 7:5]
	hmc5883lRegMode     = 0x02
	hmc5883lRegData     = 0x03              // X, Z, Y big-endian: note the order
	hmc5883lRegStatus   = 0x09              // bit0 RDY
	hmc5883lRegID       = 0x0A              // "H43"
	hmc5883lConfigA     = 0x03<<5 | 0x05<<2 // 8-sample average, 30 Hz, normal measurement
	hmc5883lConfigB     = 0x01 << 5         // +/-1.3 Ga, 1090 LSB/Ga
	hmc5883lContinuous  = 0x00
	hmc5883lOverflow    = -4096
	hmc5883lUTPerLSB    = 100.0 / 1090.0
	hmc5883lIdentityStr = "H43"
)

// HMC5883L is a Honeywell HMC5883L magnetometer.
type HMC5883L struct {
	bus    *embd.I2CBus
	latest magLatest
}

// NewHMC5883L identifies ("H43" in 0x0A..0x0C) and starts an HMC5883L.
func NewHMC5883L(i2cbus *embd.I2CBus) (MagReader, error) {
	id := make([]byte, 3)
	if err := (*i2cbus).ReadFromReg(HMC5883L_REAL_ADDR, hmc5883lRegID, id); err != nil {
		return nil, err
	}
	if string(id) != hmc5883lIdentityStr {
		return nil, fmt.Errorf("HMC5883L: identification %q, want %q", id, hmc5883lIdentityStr)
	}
	for _, w := range [][2]byte{{hmc5883lRegConfigA, hmc5883lConfigA}, {hmc5883lRegConfigB, hmc5883lConfigB}, {hmc5883lRegMode, hmc5883lContinuous}} {
		if err := (*i2cbus).WriteByteToReg(HMC5883L_REAL_ADDR, w[0], w[1]); err != nil {
			return nil, err
		}
	}
	return &HMC5883L{bus: i2cbus}, nil
}

func (m *HMC5883L) Name() string { return "HMC5883L" }

func (m *HMC5883L) ReadMag() (x, y, z float64, err error) {
	st, err := (*m.bus).ReadByteFromReg(HMC5883L_REAL_ADDR, hmc5883lRegStatus)
	if err != nil {
		return 0, 0, 0, err
	}
	if st&0x01 == 0 {
		return m.latest.last()
	}
	d := make([]byte, 6)
	if err := (*m.bus).ReadFromReg(HMC5883L_REAL_ADDR, hmc5883lRegData, d); err != nil {
		return 0, 0, 0, err
	}
	rx, rz, ry := be16s(d[0:]), be16s(d[2:]), be16s(d[4:])
	if rx == hmc5883lOverflow || ry == hmc5883lOverflow || rz == hmc5883lOverflow {
		return 0, 0, 0, errMagOverflow
	}
	return m.latest.set(rx*hmc5883lUTPerLSB, ry*hmc5883lUTPerLSB, rz*hmc5883lUTPerLSB)
}

func (m *HMC5883L) Close() {
	(*m.bus).WriteByteToReg(HMC5883L_REAL_ADDR, hmc5883lRegMode, 0x03) // idle
}
