package sensors

import "testing"

// qmiBus has a QMI8658 at addr. While *running, a new sample is there at each
// data read and each counter read, except the counter read that follows a data
// read (no sample landed in between).
func qmiBus(addr, id, rev byte) (b *regBus, d *regDev, running *bool) {
	b = newRegBus()
	d = b.add(addr)
	d.regs[QMI8658_WHO_AM_I_REG], d.regs[qmi8658RegRevision] = id, rev
	d.regs[qmi8658RegCtrl1] = 0x20 // power-on default
	run, afterData := true, false
	d.onReadReg = func(reg byte, n int) {
		if reg != qmi8658RegTimestamp {
			return
		}
		if run && !afterData {
			d.regs[reg]++
		}
		afterData = n > 3
	}
	return b, d, &run
}

// A chip that is not a QMI8658 is not written to: not its ID, or 0x05 from
// something else that lives at 0x6B (a BQ25895 charger's ILIM register can).
func TestQMI8658IdentifiesBeforeWriting(t *testing.T) {
	for _, c := range []struct{ id, rev byte }{{0x6C, 0x7C}, {0x05, 0x00}, {0x05, 0x06}, {0x05, 0xFF}} {
		b, _, _ := qmiBus(QMI8658_ADDR_SA0_LOW, c.id, c.rev)
		if _, err := NewQMI8658(b.bus(), QMI8658_ADDR_SA0_LOW); err == nil {
			t.Errorf("took ID 0x%02x revision 0x%02x for a QMI8658", c.id, c.rev)
		}
		b.noWritesTo(t, QMI8658_ADDR_SA0_LOW)
	}
}

// Configuration (+/-8 g, +/-512 deg/s, 224 Hz, 8 Hz filters, little-endian)
// and scaling, at both addresses and for the A and C revisions.
func TestQMI8658(t *testing.T) {
	for addr, rev := range map[byte]byte{QMI8658_ADDR_SA0_LOW: 0x7C, QMI8658_ADDR_SA0_HIGH: 0x79} {
		b, d, _ := qmiBus(addr, QMI8658_WHO_AM_I_VAL, rev)
		m, err := NewQMI8658(b.bus(), addr)
		if err != nil {
			t.Fatal(err)
		}
		for reg, want := range map[byte]byte{0x02: 0x40, 0x03: 0x25, 0x04: 0x55, 0x06: 0x33, 0x08: 0x03} {
			if d.regs[reg] != want {
				t.Errorf("register 0x%02x = 0x%02x; want 0x%02x", reg, d.regs[reg], want)
			}
		}
		d.le16(0x33, -5*256-128) // -5.5 degC
		d.le16(0x35, 4096)       // 1 g
		d.le16(0x37, -2048)
		d.le16(0x39, 0)
		d.le16(0x3B, 640) // 10 deg/s
		d.le16(0x3D, -1280)
		d.le16(0x3F, 6400)
		_, g1, g2, g3, a1, a2, a3, _, _, _, ga, mag := m.Read()
		if ga != nil || mag != errNoIMUMagnetometer || !near(g1, 10) || !near(g2, -20) || !near(g3, 100) ||
			!near(a1, 1) || !near(a2, -0.5) || !near(a3, 0) {
			t.Errorf("Read = g %v %v %v a %v %v %v, errors %v %v", g1, g2, g3, a1, a2, a3, ga, mag)
		}
		if m.Temperature() != -5.5 || m.HasMagnetometer() {
			t.Errorf("Temperature %v, HasMagnetometer %v; want -5.5, false", m.Temperature(), m.HasMagnetometer())
		}
		m.Close()
		if d.regs[qmi8658RegCtrl7] != 0 {
			t.Error("sensors left on after Close")
		}
	}
}

// A lost configuration write, or a chip that produces no samples, is an error
// at start, not an IMU that reads zeros.
func TestQMI8658StartFailures(t *testing.T) {
	b, d, _ := qmiBus(0x6B, QMI8658_WHO_AM_I_VAL, 0x7C)
	d.onWrite = func(reg byte, _ []byte) {
		if reg == qmi8658RegCtrl3 {
			d.regs[reg] = 0
		}
	}
	if _, err := NewQMI8658(b.bus(), 0x6B); err == nil {
		t.Error("started with its gyro range not set")
	}
	b, _, running := qmiBus(0x6B, QMI8658_WHO_AM_I_VAL, 0x7C)
	*running = false
	if _, err := NewQMI8658(b.bus(), 0x6B); err != errQMI8658Stale {
		t.Errorf("no samples at start: %v; want errQMI8658Stale", err)
	}
}

// A chip that stops sampling (a supply glitch resets it) must fail, not show
// the last attitude, frozen; two reads within one sample are fine.
func TestQMI8658Stale(t *testing.T) {
	b, d, running := qmiBus(0x6B, QMI8658_WHO_AM_I_VAL, 0x7C)
	m, err := NewQMI8658(b.bus(), 0x6B)
	if err != nil {
		t.Fatal(err)
	}
	read := func() error {
		_, _, _, _, _, _, _, _, _, _, ga, _ := m.Read()
		return ga
	}
	if err := read(); err != nil {
		t.Fatal(err)
	}
	*running = false
	if err := read(); err != nil {
		t.Errorf("same sample read twice in a row: %v", err)
	}
	m.countTime = m.countTime.Add(-2 * qmi8658StaleAfter)
	if err := read(); err != errQMI8658Stale {
		t.Errorf("stopped chip: %v; want errQMI8658Stale", err)
	}
	*running = true
	if err := read(); err != nil {
		t.Errorf("samples again: %v", err)
	}
	d.fail = true
	if err := read(); err == nil {
		t.Error("read from a chip off the bus")
	}
}

// A sample that lands during the read is discarded and read again; one that
// changes every time is an error.
func TestQMI8658TornRead(t *testing.T) {
	b, d, _ := qmiBus(0x6B, QMI8658_WHO_AM_I_VAL, 0x7C)
	m, err := NewQMI8658(b.bus(), 0x6B)
	if err != nil {
		t.Fatal(err)
	}
	torn := 1
	d.onReadReg = func(reg byte, n int) {
		if reg != qmi8658RegTimestamp {
			return
		}
		if n == 3 && torn > 0 { // the counter moved on since the data read
			torn--
			d.regs[qmi8658RegTimestamp]++
			d.le16(0x35, 4096)
		}
	}
	d.le16(0x35, 4096+255) // the mixed bytes
	if _, _, _, _, a1, _, _, _, _, _, ga, _ := m.Read(); ga != nil || !near(a1, 1) {
		t.Errorf("after one torn read: a1 %v, error %v; want 1, nil", a1, ga)
	}
	torn = 100
	if _, _, _, _, _, _, _, _, _, _, ga, _ := m.Read(); ga != errQMI8658Torn {
		t.Errorf("torn every time: %v; want errQMI8658Torn", ga)
	}
}
