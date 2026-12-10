package sensors

import (
	"testing"
)

// The coefficients and readings of the MS5611 datasheet's worked example.
var ms5611Example = [8]uint16{0, 40127, 36924, 23317, 23282, 33464, 28312, 0}

const ms5611ExampleD1, ms5611ExampleD2 = 9085466, 8569150

// The datasheet example: 20.07 degC and 1000.09 mbar.
func TestMS5611Compensate(t *testing.T) {
	temp, press := ms5611Compensate(ms5611Example, ms5611ExampleD1, ms5611ExampleD2)
	if temp != 20.07 || press != 1000.09 {
		t.Errorf("ms5611Compensate = %v degC, %v mbar; want 20.07, 1000.09", temp, press)
	}
}

// Below 20 degC the second-order correction lowers the temperature by
// dT^2/2^31: a D2 that gives dT = -200000 must read cooler than first order.
func TestMS5611SecondOrder(t *testing.T) {
	d2 := uint32(int64(ms5611Example[5])<<8 - 200000)
	temp, _ := ms5611Compensate(ms5611Example, ms5611ExampleD1, d2)
	dT := int64(-200000)
	first := float64(2000+dT*int64(ms5611Example[6])>>23) / 100
	t2 := float64(dT*dT>>31) / 100
	if want := first - t2; temp != want {
		t.Errorf("temperature %v; want %v (first order %v minus %v)", temp, want, first, t2)
	}
}

// The example of TE application note AN520 has CRC 0xB.
func TestMS5611CRC4(t *testing.T) {
	if crc := ms5611CRC4([8]uint16{0x3132, 0x3334, 0x3536, 0x3738, 0x3940, 0x4142, 0x4344, 0x4500}); crc != 0xB {
		t.Errorf("AN520 example CRC 0x%x; want 0xB", crc)
	}
	if err := ms5611CheckPROM(ms5611Example); err != nil {
		t.Errorf("datasheet coefficients rejected: %v", err)
	}
	bad := ms5611Example
	bad[7] = 0x0005
	if ms5611CheckPROM(bad) == nil {
		t.Error("accepted a PROM with a wrong CRC")
	}
	if ms5611CheckPROM([8]uint16{}) == nil {
		t.Error("accepted an all-zero PROM, whose CRC matches")
	}
}

func be24(v uint32) []byte { return []byte{byte(v >> 16), byte(v >> 8), byte(v)} }

// ms5611Dev scripts an MS5611: PROM reads and conversions.
func ms5611Dev(b *regBus, addr byte, prom [8]uint16) {
	d := b.add(addr)
	var last, conv byte
	d.onCmd = func(cmd byte) {
		last = cmd
		if cmd == ms5611CmdD1 || cmd == ms5611CmdD2 {
			conv = cmd
		}
	}
	d.onRead = func(n int) []byte {
		switch {
		case last >= ms5611CmdPROM && last <= ms5611CmdPROM+14:
			w := prom[(last-ms5611CmdPROM)/2]
			return []byte{byte(w >> 8), byte(w)}
		case last == ms5611CmdADCRead && conv == ms5611CmdD1:
			return be24(ms5611ExampleD1)
		case last == ms5611CmdADCRead && conv == ms5611CmdD2:
			return be24(ms5611ExampleD2)
		}
		return make([]byte, n)
	}
}

// An MS5611 at 0x76 (CSB high) is found by its PROM and measures; a chip at
// 0x77 whose "PROM" fails the CRC only ever gets PROM read commands, never the
// reset or a conversion.
func TestMS5611Detect(t *testing.T) {
	b := newRegBus()
	bad := ms5611Example
	bad[7] = 0x0007
	ms5611Dev(b, 0x77, bad)
	ms5611Dev(b, 0x76, ms5611Example)
	m, err := NewMS5611(b.bus())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.addr != 0x76 {
		t.Errorf("found at 0x%02x; want 0x76", m.addr)
	}
	if p, err := m.Pressure(); err != nil || p != 1000.09 {
		t.Errorf("Pressure = %v, %v; want 1000.09", p, err)
	}
	for _, w := range b.writesTo(0x77) {
		if w.reg < ms5611CmdPROM || w.reg > ms5611CmdPROM+14 {
			t.Errorf("sent command 0x%02x to the chip that failed the CRC", w.reg)
		}
	}
	m.Close()
	if _, err := m.Temperature(); err == nil {
		t.Error("Temperature after Close: no error")
	}
}

// The BMP180 datasheet example (oss 0): UT 27898, UP 23843 give 15.0 degC
// and 69964 Pa.
var bmp180Example = bmp180Calib{AC1: 408, AC2: -72, AC3: -14383, AC4: 32741, AC5: 32757, AC6: 23153,
	B1: 6190, B2: 4, MB: -32768, MC: -8711, MD: 2868}

func TestBMP180Compensate(t *testing.T) {
	t10, pa := bmp180Example.compensate(27898, 23843, 0)
	if t10 != 150 || pa != 69964 {
		t.Errorf("compensate = %d (0.1 degC), %d Pa; want 150, 69964", t10, pa)
	}
}

// NewBMP180 reads the calibration, measures temperature then pressure at
// oss 3, and decodes the left-aligned 19-bit pressure.
func TestBMP180Detect(t *testing.T) {
	b := newRegBus()
	if _, err := NewBMP180(b.bus()); err == nil {
		t.Fatal("found a BMP180 on an empty bus")
	}
	d := b.add(BMP180_ADDR)
	d.regs[BMP180_CHIP_ID_REG] = 0x58 // a BMP280
	if _, err := NewBMP180(b.bus()); err == nil {
		t.Fatal("took a BMP280 for a BMP180")
	}
	b.noWritesTo(t, BMP180_ADDR)

	d.regs[BMP180_CHIP_ID_REG] = BMP180_CHIP_ID
	c := bmp180Example
	for i, v := range []int32{c.AC1, c.AC2, c.AC3, c.AC4, c.AC5, c.AC6, c.B1, c.B2, c.MB, c.MC, c.MD} {
		d.be16(bmp180RegCalib+byte(2*i), int(v))
	}
	up := int32(23843) << 3 // the example's UP, as oss 3 would scale it
	d.onWrite = func(reg byte, val []byte) {
		if reg != bmp180RegCtrl {
			return
		}
		if val[0] == bmp180CmdTemp {
			d.be16(bmp180RegData, 27898)
			return
		}
		raw := up << (8 - bmp180OSS)
		d.regs[bmp180RegData], d.regs[bmp180RegData+1], d.regs[bmp180RegData+2] = byte(raw>>16), byte(raw>>8), byte(raw)
	}
	m, err := NewBMP180(b.bus())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	wantT, wantPa := bmp180Example.compensate(27898, up, bmp180OSS)
	if temp, err := m.Temperature(); err != nil || temp != float64(wantT)/10 {
		t.Errorf("Temperature = %v, %v; want %v", temp, err, float64(wantT)/10)
	}
	if p, err := m.Pressure(); err != nil || p != float64(wantPa)/100 {
		t.Errorf("Pressure = %v, %v; want %v", p, err, float64(wantPa)/100)
	}
	if w := b.writesTo(BMP180_ADDR); w[len(w)-1].val[0] != bmp180CmdPress+bmp180OSS<<6 {
		t.Errorf("last command 0x%02x; want pressure at oss 3", w[len(w)-1].val[0])
	}
}
