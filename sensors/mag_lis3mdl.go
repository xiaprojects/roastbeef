package sensors

import (
	"fmt"
	"time"

	"github.com/kidoman/embd"
)

// ST LIS3MDL, at 0x1E (SA1 high, the Pololu default) or 0x1C. Registers from
// the LIS3MDL datasheet (DocID024204 Rev 6).
var lis3mdlAddrs = []byte{LIS3MDL_ADDR_SA1_HIGH, LIS3MDL_ADDR_SA1_LOW}

const (
	LIS3MDL_ADDR_SA1_HIGH = 0x1E
	LIS3MDL_ADDR_SA1_LOW  = 0x1C

	LIS3MDL_WHO_AM_I_REG = 0x0F
	LIS3MDL_WHO_AM_I_VAL = 0x3D

	lis3mdlRegCtrl1  = 0x20 // [TEMP_EN 7][OM 6:5][DO 4:2][FAST_ODR 1][ST 0]
	lis3mdlRegCtrl2  = 0x21 // [FS 6:5][REBOOT 3][SOFT_RST 2]
	lis3mdlRegCtrl3  = 0x22 // [MD 1:0]
	lis3mdlRegCtrl4  = 0x23 // [OMZ 3:2][BLE 1]
	lis3mdlRegCtrl5  = 0x24 // [BDU 6]
	lis3mdlRegStatus = 0x27 // [ZYXDA 3]
	lis3mdlRegOutXL  = 0x28 // X, Y, Z little-endian
	// Over I2C a read of more than one register needs the top bit of the
	// register address set, or it reads the same register again.
	lis3mdlAutoIncrement = 0x80

	lis3mdlSoftReset    = 0x04
	lis3mdlCtrl1UHP80Hz = 0x03<<5 | 0x07<<2 // X and Y ultra-high-performance, 80 Hz
	lis3mdlCtrl2FS4G    = 0x00              // +/-4 G, 6842 LSB/G
	lis3mdlContinuous   = 0x00
	lis3mdlCtrl4ZUHP    = 0x03 << 2 // Z ultra-high-performance, little-endian
	lis3mdlCtrl5BDU     = 1 << 6
	lis3mdlPowerDown    = 0x03
	lis3mdlUTPerLSB     = 100.0 / 6842.0
)

// LIS3MDL is an ST LIS3MDL magnetometer.
type LIS3MDL struct {
	bus    *embd.I2CBus
	addr   byte
	latest magLatest
}

// NewLIS3MDL identifies (0x3D in 0x0F) and starts a LIS3MDL at 0x1E or 0x1C.
func NewLIS3MDL(i2cbus *embd.I2CBus) (MagReader, error) {
	err := fmt.Errorf("LIS3MDL: not found")
	for _, addr := range lis3mdlAddrs {
		var id byte
		if id, err = (*i2cbus).ReadByteFromReg(addr, LIS3MDL_WHO_AM_I_REG); err != nil {
			continue
		}
		if id != LIS3MDL_WHO_AM_I_VAL {
			err = fmt.Errorf("LIS3MDL: WHO_AM_I 0x%02x at 0x%02x, want 0x%02x", id, addr, LIS3MDL_WHO_AM_I_VAL)
			continue
		}
		return startLIS3MDL(i2cbus, addr)
	}
	return nil, err
}

func startLIS3MDL(i2cbus *embd.I2CBus, addr byte) (*LIS3MDL, error) {
	m := &LIS3MDL{bus: i2cbus, addr: addr}
	if err := m.write(lis3mdlRegCtrl2, lis3mdlSoftReset); err != nil {
		return nil, err
	}
	time.Sleep(10 * time.Millisecond)
	for _, w := range [][2]byte{
		{lis3mdlRegCtrl1, lis3mdlCtrl1UHP80Hz},
		{lis3mdlRegCtrl2, lis3mdlCtrl2FS4G},
		{lis3mdlRegCtrl4, lis3mdlCtrl4ZUHP},
		{lis3mdlRegCtrl5, lis3mdlCtrl5BDU},
		{lis3mdlRegCtrl3, lis3mdlContinuous},
	} {
		if err := m.write(w[0], w[1]); err != nil {
			return nil, err
		}
		// A lost range would scale every reading wrong.
		v, err := (*i2cbus).ReadByteFromReg(addr, w[0])
		if err != nil {
			return nil, err
		}
		if v != w[1] {
			return nil, fmt.Errorf("LIS3MDL: register 0x%02x reads 0x%02x after writing 0x%02x", w[0], v, w[1])
		}
	}
	return m, nil
}

func (m *LIS3MDL) write(reg, v byte) error {
	return (*m.bus).WriteByteToReg(m.addr, reg, v)
}

func (m *LIS3MDL) Name() string { return "LIS3MDL" }

// ReadMag returns the latest field, or the previous one while no new sample
// has come (the chip measures at 80 Hz).
func (m *LIS3MDL) ReadMag() (x, y, z float64, err error) {
	st, err := (*m.bus).ReadByteFromReg(m.addr, lis3mdlRegStatus)
	if err != nil {
		return 0, 0, 0, err
	}
	if st&0x08 == 0 {
		return m.latest.last()
	}
	d := make([]byte, 6)
	if err := (*m.bus).ReadFromReg(m.addr, lis3mdlRegOutXL|lis3mdlAutoIncrement, d); err != nil {
		return 0, 0, 0, err
	}
	le := func(i int) float64 { return float64(int16(uint16(d[i]) | uint16(d[i+1])<<8)) }
	return m.latest.set(le(0)*lis3mdlUTPerLSB, le(2)*lis3mdlUTPerLSB, le(4)*lis3mdlUTPerLSB)
}

func (m *LIS3MDL) Close() { m.write(lis3mdlRegCtrl3, lis3mdlPowerDown) }
