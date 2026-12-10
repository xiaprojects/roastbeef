package sensors

import (
	"fmt"
	"time"

	"github.com/kidoman/embd"
)

// MMC5883MA (MEMSIC) at 0x30: an AMR magnetometer measured on demand, with
// SET/RESET coils that restore the sensing elements after a strong field.
const (
	MMC5883MA_ADDR       = 0x30
	mmc5883maRegData     = 0x00 // X, Y, Z unsigned little-endian, 32768 = 0
	mmc5883maRegStatus   = 0x07 // bit0 Meas_M_Done
	mmc5883maRegCtrl0    = 0x08 // bit0 TM_M, bit3 SET, bit4 RESET
	mmc5883maRegCtrl1    = 0x09 // bit7 SW_RST, bits 1:0 bandwidth
	mmc5883maRegProdID   = 0x2F
	mmc5883maProductID   = 0x0C
	mmc5883maTMM         = 0x01
	mmc5883maSet         = 0x08
	mmc5883maSWReset     = 0x80
	mmc5883maBW100Hz     = 0x00  // 10 ms per measurement
	mmc5883maUTPerLSB    = 0.025 // 0.25 mG/LSB
	mmc5883maNull        = 32768
	mmc5883maSetInterval = 600 // samples between SET pulses (30 s at 20 Hz)
)

// MMC5883MA is a MEMSIC MMC5883MA magnetometer. Each ReadMag collects the
// measurement started by the previous one and starts the next.
type MMC5883MA struct {
	bus       *embd.I2CBus
	latest    magLatest
	sinceSet  int
	measuring bool
}

// NewMMC5883MA identifies (product ID 0x0C in 0x2F) and starts an MMC5883MA.
func NewMMC5883MA(i2cbus *embd.I2CBus) (MagReader, error) {
	id, err := (*i2cbus).ReadByteFromReg(MMC5883MA_ADDR, mmc5883maRegProdID)
	if err != nil {
		return nil, err
	}
	if id != mmc5883maProductID {
		return nil, fmt.Errorf("MMC5883MA: product ID 0x%02x, want 0x%02x", id, mmc5883maProductID)
	}
	m := &MMC5883MA{bus: i2cbus}
	if err := m.write(mmc5883maRegCtrl1, mmc5883maSWReset); err != nil {
		return nil, err
	}
	time.Sleep(5 * time.Millisecond)
	if err := m.write(mmc5883maRegCtrl1, mmc5883maBW100Hz); err != nil {
		return nil, err
	}
	if err := m.write(mmc5883maRegCtrl0, mmc5883maSet); err != nil {
		return nil, err
	}
	time.Sleep(time.Millisecond)
	if err := m.write(mmc5883maRegCtrl0, mmc5883maTMM); err != nil {
		return nil, err
	}
	m.measuring = true
	return m, nil
}

func (m *MMC5883MA) write(reg, v byte) error {
	return (*m.bus).WriteByteToReg(MMC5883MA_ADDR, reg, v)
}

func (m *MMC5883MA) Name() string { return "MMC5883MA" }

func (m *MMC5883MA) ReadMag() (x, y, z float64, err error) {
	if !m.measuring {
		// The previous call sent a SET pulse instead of a measurement.
		if err := m.write(mmc5883maRegCtrl0, mmc5883maTMM); err != nil {
			return 0, 0, 0, err
		}
		m.measuring = true
		return m.latest.last()
	}
	st, err := (*m.bus).ReadByteFromReg(MMC5883MA_ADDR, mmc5883maRegStatus)
	if err != nil {
		return 0, 0, 0, err
	}
	if st&0x01 == 0 {
		return m.latest.last()
	}
	d := make([]byte, 6)
	if err := (*m.bus).ReadFromReg(MMC5883MA_ADDR, mmc5883maRegData, d); err != nil {
		return 0, 0, 0, err
	}
	u := func(b []byte) float64 {
		return (float64(uint16(b[1])<<8|uint16(b[0])) - mmc5883maNull) * mmc5883maUTPerLSB
	}
	x, y, z = u(d[0:]), u(d[2:]), u(d[4:])

	m.sinceSet++
	if m.sinceSet >= mmc5883maSetInterval {
		m.sinceSet = 0
		m.measuring = false
		err = m.write(mmc5883maRegCtrl0, mmc5883maSet)
	} else {
		err = m.write(mmc5883maRegCtrl0, mmc5883maTMM)
	}
	if err != nil {
		return 0, 0, 0, err
	}
	return m.latest.set(x, y, z)
}

func (m *MMC5883MA) Close() {}
