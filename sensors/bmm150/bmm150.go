// Package bmm150 holds the Bosch BMM150 magnetometer's trim data and the
// compensation that turns its raw output into microtesla. It is shared by the
// standalone BMM150 driver (sensors/mag_bmm150.go) and the BMX160, which carries
// a BMM150 die behind its auxiliary interface (sensors/bmx160/).
//
// The formulas are the floating-point compensation of Bosch's BMM150 Sensor API
// (bmm150.c: read_trim_registers, compensate_x/y/z).
package bmm150

import "errors"

// Register map: the chip ID and the trim block read at initialisation.
const (
	RegChipID     = 0x40
	RegDataXLSB   = 0x42 // 8 bytes: X, Y (13 bit), Z (15 bit), RHALL (14 bit)
	RegPowerCtrl  = 0x4B
	RegOpMode     = 0x4C
	RegRepXY      = 0x51
	RegRepZ       = 0x52
	RegDigX1      = 0x5D // 2 bytes: dig_x1, dig_y1
	RegDigZ4LSB   = 0x62 // 4 bytes: dig_z4 (2), dig_x2, dig_y2
	RegDigZ2LSB   = 0x68 // 10 bytes: dig_z2, dig_z1, dig_xyz1, dig_z3, dig_xy2, dig_xy1
	ChipID        = 0x32
	PowerOn       = 0x01
	StartUpTimeMs = 3

	// Regular preset of the datasheet (table 6): 9 repetitions on X/Y, 15 on Z.
	RepXYRegular = 0x04
	RepZRegular  = 0x0E
)

// Overflow markers of the raw data.
const (
	overflowXY = -4096
	overflowZ  = -16384
)

// ErrOverflow is returned for a sample whose raw value is the chip's overflow
// marker, or which cannot be compensated (no hall resistance yet).
var ErrOverflow = errors.New("BMM150: magnetic field overflow or no hall resistance")

// Trim is the factory trim data stored in the chip's NVM.
type Trim struct {
	X1, Y1, X2, Y2 int8
	Z1             uint16
	Z2, Z3, Z4     int16
	XY1            uint8
	XY2            int8
	XYZ1           uint16
}

// ReadFunc reads n consecutive registers starting at reg.
type ReadFunc func(reg byte, n int) ([]byte, error)

// ReadTrim reads the trim block through read, as read_trim_registers does.
func ReadTrim(read ReadFunc) (Trim, error) {
	var t Trim
	x1y1, err := read(RegDigX1, 2)
	if err != nil {
		return t, err
	}
	xyz, err := read(RegDigZ4LSB, 4)
	if err != nil {
		return t, err
	}
	xy, err := read(RegDigZ2LSB, 10)
	if err != nil {
		return t, err
	}
	return TrimFromRegs(x1y1, xyz, xy), nil
}

// TrimFromRegs decodes the three trim blocks (2, 4 and 10 bytes, from 0x5D,
// 0x62 and 0x68).
func TrimFromRegs(x1y1, xyz, xy []byte) Trim {
	return Trim{
		X1:   int8(x1y1[0]),
		Y1:   int8(x1y1[1]),
		X2:   int8(xyz[2]),
		Y2:   int8(xyz[3]),
		Z1:   uint16(xy[3])<<8 | uint16(xy[2]),
		Z2:   int16(uint16(xy[1])<<8 | uint16(xy[0])),
		Z3:   int16(uint16(xy[7])<<8 | uint16(xy[6])),
		Z4:   int16(uint16(xyz[1])<<8 | uint16(xyz[0])),
		XY1:  xy[9],
		XY2:  int8(xy[8]),
		XYZ1: uint16(xy[5]&0x7F)<<8 | uint16(xy[4]),
	}
}

// Raw is one undecoded sample.
type Raw struct {
	X, Y, Z int16
	RHall   uint16
	Ready   bool // DRDY bit of the RHALL LSB
}

// Decode unpacks the 8 data bytes read from 0x42: X and Y are 13-bit, Z 15-bit
// and RHALL 14-bit, all left-aligned with status bits below.
func Decode(d []byte) Raw {
	return Raw{
		X:     int16(uint16(d[1])<<8|uint16(d[0])) >> 3,
		Y:     int16(uint16(d[3])<<8|uint16(d[2])) >> 3,
		Z:     int16(uint16(d[5])<<8|uint16(d[4])) >> 1,
		RHall: (uint16(d[7])<<8 | uint16(d[6])) >> 2,
		Ready: d[6]&0x01 != 0,
	}
}

// Compensate returns the field in microtesla on the chip's X, Y and Z axes.
func (t Trim) Compensate(r Raw) (x, y, z float64, err error) {
	var ok bool
	if x, ok = t.compensateXY(r.X, r.RHall, t.X1, t.X2); !ok {
		return 0, 0, 0, ErrOverflow
	}
	if y, ok = t.compensateXY(r.Y, r.RHall, t.Y1, t.Y2); !ok {
		return 0, 0, 0, ErrOverflow
	}
	if z, ok = t.compensateZ(r.Z, r.RHall); !ok {
		return 0, 0, 0, ErrOverflow
	}
	return x, y, z, nil
}

func (t Trim) compensateXY(raw int16, rhall uint16, dig1, dig2 int8) (float64, bool) {
	if raw == overflowXY {
		return 0, false
	}
	var x0 float64
	switch {
	case rhall != 0:
		x0 = float64(rhall)
	case t.XYZ1 != 0:
		x0 = float64(t.XYZ1)
	default:
		return 0, false
	}
	x1 := float64(t.XYZ1) * 16384.0
	r := x1/x0 - 16384.0
	x4 := float64(t.XY2) * (r * r / 268435456.0)
	x5 := x4 + r*float64(t.XY1)/16384.0
	x6 := float64(dig2) + 160.0
	x7 := float64(raw) * ((x5 + 256.0) * x6)
	return (x7/8192.0 + float64(dig1)*8.0) / 16.0, true
}

func (t Trim) compensateZ(raw int16, rhall uint16) (float64, bool) {
	if raw == overflowZ || t.Z2 == 0 || t.Z1 == 0 || t.XYZ1 == 0 || rhall == 0 {
		return 0, false
	}
	z0 := float64(raw) - float64(t.Z4)
	z1 := float64(rhall) - float64(t.XYZ1)
	z2 := float64(t.Z3) * z1
	z3 := float64(t.Z1) * float64(rhall) / 32768.0
	z4 := float64(t.Z2) + z3
	z5 := z0*131072.0 - z2
	return (z5 / (z4 * 4.0)) / 16.0, true
}
