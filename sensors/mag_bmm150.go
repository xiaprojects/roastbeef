package sensors

import (
	"fmt"
	"time"

	"github.com/kidoman/embd"
	"github.com/xiaprojects/roastbeef/sensors/bmm150"
)

// BMM150 (Bosch) on its own board, at 0x10 to 0x13 (CSB/SDO straps).
var bmm150Addrs = []byte{0x10, 0x11, 0x12, 0x13}

const (
	bmm150OpNormal20Hz = 0x05<<3 | 0x00<<1 // 20 Hz, normal mode
	bmm150OpSleep      = 0x03 << 1
)

// BMM150 is a Bosch BMM150 magnetometer.
type BMM150 struct {
	bus    *embd.I2CBus
	addr   byte
	trim   bmm150.Trim
	latest magLatest
}

// NewBMM150 identifies and starts a BMM150. The chip ID reads 0x00 until the
// chip is powered (bit 0 of 0x4B), so a suspended chip is only taken as a
// candidate when both registers read zero; it is then powered, and if the ID
// is still wrong the power register is written back as it was.
func NewBMM150(i2cbus *embd.I2CBus) (MagReader, error) {
	var lastErr error
	for _, addr := range bmm150Addrs {
		m, err := newBMM150At(i2cbus, addr)
		if err == nil {
			return m, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func newBMM150At(i2cbus *embd.I2CBus, addr byte) (*BMM150, error) {
	b := *i2cbus
	pwr, err := b.ReadByteFromReg(addr, bmm150.RegPowerCtrl)
	if err != nil {
		return nil, err
	}
	id, err := b.ReadByteFromReg(addr, bmm150.RegChipID)
	if err != nil {
		return nil, err
	}
	if id != bmm150.ChipID {
		if pwr != 0x00 || id != 0x00 {
			return nil, fmt.Errorf("BMM150: chip ID 0x%02x at 0x%02x (power 0x%02x), not a BMM150", id, addr, pwr)
		}
		if err := b.WriteByteToReg(addr, bmm150.RegPowerCtrl, bmm150.PowerOn); err != nil {
			return nil, err
		}
		time.Sleep(bmm150.StartUpTimeMs * time.Millisecond)
		id, err = b.ReadByteFromReg(addr, bmm150.RegChipID)
		if err != nil || id != bmm150.ChipID {
			b.WriteByteToReg(addr, bmm150.RegPowerCtrl, pwr)
			return nil, fmt.Errorf("BMM150: chip ID 0x%02x at 0x%02x after power-on, not a BMM150", id, addr)
		}
	}
	m := &BMM150{bus: i2cbus, addr: addr}
	trim, err := bmm150.ReadTrim(func(reg byte, n int) ([]byte, error) {
		d := make([]byte, n)
		err := b.ReadFromReg(addr, reg, d)
		return d, err
	})
	if err != nil {
		return nil, err
	}
	m.trim = trim
	for _, w := range [][2]byte{{bmm150.RegRepXY, bmm150.RepXYRegular}, {bmm150.RegRepZ, bmm150.RepZRegular}, {bmm150.RegOpMode, bmm150OpNormal20Hz}} {
		if err := b.WriteByteToReg(addr, w[0], w[1]); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *BMM150) Name() string { return fmt.Sprintf("BMM150 at 0x%02x", m.addr) }

func (m *BMM150) ReadMag() (x, y, z float64, err error) {
	d := make([]byte, 8)
	if err := (*m.bus).ReadFromReg(m.addr, bmm150.RegDataXLSB, d); err != nil {
		return 0, 0, 0, err
	}
	raw := bmm150.Decode(d)
	if !raw.Ready {
		return m.latest.last()
	}
	x, y, z, err = m.trim.Compensate(raw)
	if err != nil {
		return 0, 0, 0, err
	}
	return m.latest.set(x, y, z)
}

func (m *BMM150) Close() {
	(*m.bus).WriteByteToReg(m.addr, bmm150.RegOpMode, bmm150OpSleep)
}
