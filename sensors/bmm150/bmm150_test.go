package bmm150

import (
	"math"
	"testing"
)

// Trim values of the kind a BMM150 carries (dig_x2/y2 26, dig_xyz1 near 6600).
var typical = Trim{X1: 0, Y1: 0, X2: 26, Y2: 26, Z1: 24747, Z2: 763, Z3: 0, Z4: 0, XY1: 29, XY2: -3, XYZ1: 6634}

// The data registers pack X/Y as 13 bits and Z as 15 bits over two bytes, and
// RHALL as 14 bits with DRDY in bit 0.
func TestDecode(t *testing.T) {
	// X = 100 (<<3), Y = -100, Z = 1000 (<<1), RHALL = 6634 (<<2) | DRDY
	pack := func(v int16, shift uint) (byte, byte) {
		u := uint16(v) << shift
		return byte(u), byte(u >> 8)
	}
	d := make([]byte, 8)
	d[0], d[1] = pack(100, 3)
	d[2], d[3] = pack(-100, 3)
	d[4], d[5] = pack(1000, 1)
	rh := uint16(6634)<<2 | 0x01
	d[6], d[7] = byte(rh), byte(rh>>8)
	r := Decode(d)
	if r.X != 100 || r.Y != -100 || r.Z != 1000 || r.RHall != 6634 || !r.Ready {
		t.Fatalf("Decode = %+v; want X 100, Y -100, Z 1000, RHall 6634, ready", r)
	}
}

// At RHALL = dig_xyz1 the X/Y polynomial term vanishes and the output is
// raw * (256 * (dig_x2 + 160)) / 8192 / 16, worked by hand: 100 counts are
// 36.33 uT, the 0.3 uT/LSB of the datasheet.
func TestCompensateXYByHand(t *testing.T) {
	x, y, _, err := typical.Compensate(Raw{X: 100, Y: -100, Z: 1000, RHall: 6634})
	if err != nil {
		t.Fatal(err)
	}
	want := 100.0 * 256 * 186 / 8192 / 16
	if math.Abs(x-want) > 1e-9 || math.Abs(y+want) > 1e-9 {
		t.Errorf("x, y = %.4f, %.4f; want %.4f, %.4f", x, y, want, -want)
	}
}

// Z worked by hand at RHALL = dig_xyz1 with dig_z3 = dig_z4 = 0:
// raw * 131072 / ((dig_z2 + dig_z1 * rhall / 32768) * 4) / 16.
func TestCompensateZByHand(t *testing.T) {
	_, _, z, err := typical.Compensate(Raw{X: 1, Y: 1, Z: 1000, RHall: 6634})
	if err != nil {
		t.Fatal(err)
	}
	z4 := 763 + 24747.0*6634/32768
	want := 1000 * 131072 / (z4 * 4) / 16
	if math.Abs(z-want) > 1e-9 {
		t.Errorf("z = %.4f; want %.4f", z, want)
	}
}

// The overflow markers and a missing hall resistance give an error, not a field.
func TestCompensateOverflow(t *testing.T) {
	for _, r := range []Raw{
		{X: overflowXY, Y: 1, Z: 1, RHall: 6634},
		{X: 1, Y: overflowXY, Z: 1, RHall: 6634},
		{X: 1, Y: 1, Z: overflowZ, RHall: 6634},
		{X: 1, Y: 1, Z: 1, RHall: 0},
	} {
		if _, _, _, err := typical.Compensate(r); err != ErrOverflow {
			t.Errorf("Compensate(%+v) error %v; want ErrOverflow", r, err)
		}
	}
}

// TrimFromRegs follows read_trim_registers: signed bytes, dig_xyz1 without bit 15.
func TestTrimFromRegs(t *testing.T) {
	tr := TrimFromRegs([]byte{0xFF, 0x02}, []byte{0x34, 0x12, 0x1A, 0xE6},
		[]byte{0xFB, 0x02, 0xAB, 0x60, 0xEA, 0x99, 0x00, 0x80, 0xFD, 0x1D})
	want := Trim{X1: -1, Y1: 2, X2: 26, Y2: -26, Z1: 0x60AB, Z2: 0x02FB, Z3: -32768, Z4: 0x1234, XY1: 29, XY2: -3, XYZ1: 0x19EA}
	if tr != want {
		t.Errorf("TrimFromRegs = %+v\nwant %+v", tr, want)
	}
}
