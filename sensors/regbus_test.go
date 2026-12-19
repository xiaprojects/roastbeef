package sensors

import (
	"testing"

	"github.com/kidoman/embd"
)

// regBus is a scripted I2C bus of register-file devices, for the driver tests:
// each device is 256 registers at one address, with optional hooks for side
// effects. A transaction to an address without a device fails like an empty bus.
type regBus struct {
	devs   map[byte]*regDev
	writes []regWrite // every register or command write, in order
}

type regWrite struct {
	addr, reg byte
	val       []byte
}

type regDev struct {
	regs [256]byte
	// onWrite runs after a register write is stored.
	onWrite func(reg byte, val []byte)
	// onReadReg runs before n registers are read from reg.
	onReadReg func(reg byte, n int)
	// onCmd handles a bare one-byte write (a command, or a register pointer).
	onCmd func(cmd byte)
	// onRead handles a bare read of n bytes (no register pointer).
	onRead func(n int) []byte
	fail   bool // every transaction fails (the device dropped off the bus)
}

func newRegBus() *regBus { return &regBus{devs: map[byte]*regDev{}} }

func (b *regBus) add(addr byte) *regDev {
	d := &regDev{}
	b.devs[addr] = d
	return d
}

func (b *regBus) bus() *embd.I2CBus {
	var i embd.I2CBus = b
	return &i
}

// writesTo returns the writes made to addr.
func (b *regBus) writesTo(addr byte) []regWrite {
	var w []regWrite
	for _, x := range b.writes {
		if x.addr == addr {
			w = append(w, x)
		}
	}
	return w
}

// noWritesTo fails the test if anything was written to addr.
func (b *regBus) noWritesTo(t *testing.T, addr byte) {
	t.Helper()
	if w := b.writesTo(addr); len(w) > 0 {
		t.Errorf("wrote to 0x%02x, which must be left alone: %v", addr, w)
	}
}

func (b *regBus) dev(addr byte) (*regDev, error) {
	d, ok := b.devs[addr]
	if !ok || d.fail {
		return nil, errFakeI2C
	}
	return d, nil
}

func (b *regBus) ReadFromReg(addr, reg byte, value []byte) error {
	d, err := b.dev(addr)
	if err != nil {
		return err
	}
	if d.onReadReg != nil {
		d.onReadReg(reg, len(value))
	}
	for i := range value {
		value[i] = d.regs[byte(int(reg)+i)]
	}
	return nil
}

func (b *regBus) ReadByteFromReg(addr, reg byte) (byte, error) {
	v := []byte{0}
	err := b.ReadFromReg(addr, reg, v)
	return v[0], err
}

func (b *regBus) ReadWordFromReg(addr, reg byte) (uint16, error) {
	v := []byte{0, 0}
	err := b.ReadFromReg(addr, reg, v)
	return uint16(v[0])<<8 | uint16(v[1]), err
}

func (b *regBus) WriteToReg(addr, reg byte, value []byte) error {
	d, err := b.dev(addr)
	if err != nil {
		return err
	}
	b.writes = append(b.writes, regWrite{addr, reg, append([]byte(nil), value...)})
	for i, v := range value {
		d.regs[byte(int(reg)+i)] = v
	}
	if d.onWrite != nil {
		d.onWrite(reg, value)
	}
	return nil
}

func (b *regBus) WriteByteToReg(addr, reg, value byte) error {
	return b.WriteToReg(addr, reg, []byte{value})
}

func (b *regBus) WriteWordToReg(addr, reg byte, value uint16) error {
	return b.WriteToReg(addr, reg, []byte{byte(value >> 8), byte(value)})
}

func (b *regBus) WriteByte(addr, value byte) error {
	d, err := b.dev(addr)
	if err != nil {
		return err
	}
	b.writes = append(b.writes, regWrite{addr: addr, reg: value})
	if d.onCmd != nil {
		d.onCmd(value)
	}
	return nil
}

func (b *regBus) WriteBytes(addr byte, value []byte) error {
	if len(value) == 0 {
		return nil
	}
	return b.WriteToReg(addr, value[0], value[1:])
}

func (b *regBus) ReadByte(addr byte) (byte, error) {
	v, err := b.ReadBytes(addr, 1)
	if err != nil {
		return 0, err
	}
	return v[0], nil
}

func (b *regBus) ReadBytes(addr byte, num int) ([]byte, error) {
	d, err := b.dev(addr)
	if err != nil {
		return nil, err
	}
	if d.onRead != nil {
		return d.onRead(num), nil
	}
	return make([]byte, num), nil
}

func (b *regBus) Close() error { return nil }

// le16 and be16 store a 16-bit value in two registers.
func (d *regDev) le16(reg byte, v int) {
	d.regs[reg], d.regs[reg+1] = byte(v), byte(v>>8)
}

func (d *regDev) be16(reg byte, v int) {
	d.regs[reg], d.regs[reg+1] = byte(v>>8), byte(v)
}
