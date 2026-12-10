package sensors

import (
	"fmt"
	"time"

	"github.com/kidoman/embd"
)

// QMC5883L (QST) at 0x0D: the chip on most boards sold as "HMC5883L" or GY-271.
const (
	QMC5883L_ADDR      = 0x0D
	qmc5883lRegData    = 0x00 // X, Y, Z little-endian
	qmc5883lRegStatus  = 0x06 // bit0 DRDY, bit1 OVL, bit2 DOR
	qmc5883lRegCtrl1   = 0x09 // [OSR 7:6][RNG 5:4][ODR 3:2][MODE 1:0]
	qmc5883lRegCtrl2   = 0x0A // bit7 SOFT_RST
	qmc5883lRegSetRst  = 0x0B // SET/RESET period, 0x01 recommended
	qmc5883lRegChipID  = 0x0D
	qmc5883lChipID     = 0xFF
	qmc5883lSoftReset  = 0x80
	qmc5883lCtrl1Value = 0x00<<6 | 0x01<<4 | 0x01<<2 | 0x01 // OSR 512, 8 G, 50 Hz, continuous
	// qmc5883lUTPerLSB at 8 G: 3000 LSB/G, 1 G = 100 uT.
	qmc5883lUTPerLSB = 100.0 / 3000.0
)

// QMC5883L is a QST QMC5883L magnetometer.
type QMC5883L struct {
	bus    *embd.I2CBus
	latest magLatest
}

// NewQMC5883L identifies and starts a QMC5883L at 0x0D. The chip ID register
// reads 0xFF; SET/RESET period, which resets to 0x00, must also read back as
// a plausible value before anything is written.
func NewQMC5883L(i2cbus *embd.I2CBus) (MagReader, error) {
	id, err := (*i2cbus).ReadByteFromReg(QMC5883L_ADDR, qmc5883lRegChipID)
	if err != nil {
		return nil, err
	}
	if id != qmc5883lChipID {
		return nil, fmt.Errorf("QMC5883L: chip ID 0x%02x, want 0x%02x", id, qmc5883lChipID)
	}
	// 0xFF is what many chips read for an unused register, so check a second
	// one: SET/RESET period resets to 0x00 and is set to 0x01 by every driver.
	if sr, err := (*i2cbus).ReadByteFromReg(QMC5883L_ADDR, qmc5883lRegSetRst); err != nil {
		return nil, err
	} else if sr > 0x01 {
		return nil, fmt.Errorf("QMC5883L: SET/RESET period 0x%02x, not a QMC5883L", sr)
	}
	if err := (*i2cbus).WriteByteToReg(QMC5883L_ADDR, qmc5883lRegCtrl2, qmc5883lSoftReset); err != nil {
		return nil, err
	}
	time.Sleep(5 * time.Millisecond)
	for _, w := range [][2]byte{{qmc5883lRegSetRst, 0x01}, {qmc5883lRegCtrl1, qmc5883lCtrl1Value}} {
		if err := (*i2cbus).WriteByteToReg(QMC5883L_ADDR, w[0], w[1]); err != nil {
			return nil, err
		}
	}
	return &QMC5883L{bus: i2cbus}, nil
}

func (m *QMC5883L) Name() string { return "QMC5883L" }

func (m *QMC5883L) ReadMag() (x, y, z float64, err error) {
	st, err := (*m.bus).ReadByteFromReg(QMC5883L_ADDR, qmc5883lRegStatus)
	if err != nil {
		return 0, 0, 0, err
	}
	if st&0x01 == 0 {
		return m.latest.last()
	}
	if st&0x02 != 0 {
		return 0, 0, 0, errMagOverflow
	}
	d := make([]byte, 6)
	if err := (*m.bus).ReadFromReg(QMC5883L_ADDR, qmc5883lRegData, d); err != nil {
		return 0, 0, 0, err
	}
	return m.latest.set(le16s(d[0:])*qmc5883lUTPerLSB, le16s(d[2:])*qmc5883lUTPerLSB, le16s(d[4:])*qmc5883lUTPerLSB)
}

func (m *QMC5883L) Close() {
	(*m.bus).WriteByteToReg(QMC5883L_ADDR, qmc5883lRegCtrl1, 0x00) // standby
}

// QMC5883P is the QST QMC5883P at 0x2C on its own board (the GY-85 driver has
// its own copy for the chip on that board). Same settings as the GY-85's.
type QMC5883P struct {
	bus      *embd.I2CBus
	utPerLSB float64
	latest   magLatest
}

// NewQMC5883P identifies (chip ID 0x80 in 0x00) and starts a QMC5883P.
func NewQMC5883P(i2cbus *embd.I2CBus) (MagReader, error) {
	id, err := (*i2cbus).ReadByteFromReg(HMC5883L_ADDR, QMC5883P_CHIP_ID)
	if err != nil {
		return nil, err
	}
	if id != QMC5883P_CHIP_ID_VAL {
		return nil, fmt.Errorf("QMC5883P: chip ID 0x%02x, want 0x%02x", id, QMC5883P_CHIP_ID_VAL)
	}
	ctrl2, mGaussPerLSB, err := qmc5883pCtrl2(8)
	if err != nil {
		return nil, err
	}
	ctrl1, err := qmc5883pCtrl1(50, 8, 8)
	if err != nil {
		return nil, err
	}
	for _, w := range [][2]byte{{QMC5883P_SIGN_DEF, QMC5883P_SIGN_DEF_VAL}, {QMC5883P_CONTROL_2, ctrl2}, {QMC5883P_CONTROL_1, ctrl1}} {
		if err := (*i2cbus).WriteByteToReg(HMC5883L_ADDR, w[0], w[1]); err != nil {
			return nil, err
		}
	}
	return &QMC5883P{bus: i2cbus, utPerLSB: mGaussPerLSB / 10}, nil
}

func (m *QMC5883P) Name() string { return "QMC5883P" }

func (m *QMC5883P) ReadMag() (x, y, z float64, err error) {
	st, err := (*m.bus).ReadByteFromReg(HMC5883L_ADDR, QMC5883P_STATUS)
	if err != nil {
		return 0, 0, 0, err
	}
	if st&0x01 == 0 {
		return m.latest.last()
	}
	if st&0x02 != 0 {
		return 0, 0, 0, errMagOverflow
	}
	d := make([]byte, 6)
	if err := (*m.bus).ReadFromReg(HMC5883L_ADDR, QMC5883P_DATA_X_LSB, d); err != nil {
		return 0, 0, 0, err
	}
	return m.latest.set(le16s(d[0:])*m.utPerLSB, le16s(d[2:])*m.utPerLSB, le16s(d[4:])*m.utPerLSB)
}

func (m *QMC5883P) Close() {
	(*m.bus).WriteByteToReg(HMC5883L_ADDR, QMC5883P_CONTROL_1, 0x00) // suspend
}

// le16s and be16s read a signed 16-bit value.
func le16s(b []byte) float64 { return float64(int16(uint16(b[1])<<8 | uint16(b[0]))) }
func be16s(b []byte) float64 { return float64(int16(uint16(b[0])<<8 | uint16(b[1]))) }
