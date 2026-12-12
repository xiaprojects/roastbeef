package sensors

import (
	"sync/atomic"
	"time"

	"github.com/kidoman/embd"
	"github.com/xiaprojects/roastbeef/sensors/bmp388"
)

type BMP388 struct {
	sensor      *bmp388.BMP388
	temperature float64
	pressure    float64
	running     atomic.Bool // false once Close is called: run returns
	fresh       freshness   // when both values were last read (RB-HLR-ALT-038)
}

func NewBMP388(i2cbus *embd.I2CBus) (*BMP388, error) {
	return NewBMP388At(i2cbus, bmp388.Address)
}

// NewBMP388At is NewBMP388 at addr: 0x76 (SDO low) or 0x77.
func NewBMP388At(i2cbus *embd.I2CBus, addr byte) (*BMP388, error) {
	bmp := bmp388.BMP388{Address: addr, Config: bmp388.Config{
		Temperature: bmp388.Sampling8X,
		Pressure:    bmp388.Sampling2X,
		IIR:         bmp388.Coeff0,
	}, Bus: i2cbus} //new sensor
	// retry to connect until sensor connected
	var connected bool
	for n := 0; n < 5; n++ {
		if bmp.Connected() {
			connected = true
		} else {
			time.Sleep(time.Millisecond)
		}
	}
	if !connected {
		return nil, bmp388.ErrNotConnected
	}
	err := bmp.Configure(bmp.Config)
	if err != nil {
		return nil, err
	}
	newBmp := &BMP388{sensor: &bmp}
	newBmp.running.Store(true)

	go newBmp.run()
	return newBmp, nil
}

// run reads the chip every 0.1 s until Close, then puts it to sleep: only this
// goroutine touches the chip. A failed read keeps the last values and their
// time, so they go stale instead of looking current. The loop used to range
// over the ticker for ever, past Close.
func (bmp *BMP388) run() {
	clock := time.NewTicker(100 * time.Millisecond)
	defer clock.Stop()
	for range clock.C {
		if !bmp.running.Load() {
			bmp.sensor.Config.Mode = bmp388.Sleep
			_ = bmp.sensor.Configure(bmp.sensor.Config)
			return
		}
		bmp.measure(time.Now())
	}
}

// measure reads pressure and temperature once, at now.
func (bmp *BMP388) measure(now time.Time) {
	p, errP := bmp.sensor.ReadPressure()
	t, errT := bmp.sensor.ReadTemperature()
	if errP != nil || errT != nil {
		return
	}
	bmp.fresh.mu.Lock()
	bmp.pressure, bmp.temperature, bmp.fresh.at = p, t, now
	bmp.fresh.mu.Unlock()
}

// latest returns the last values read, or ErrPressureStale when the chip has
// not answered for BaroStaleAfter.
func (bmp *BMP388) latest() (press, temp float64, err error) {
	if !bmp.running.Load() {
		return 0, 0, bmp388.ErrNotConnected
	}
	if bmp.fresh.stale(time.Now(), BaroStaleAfter) {
		return 0, 0, ErrPressureStale
	}
	bmp.fresh.mu.Lock()
	defer bmp.fresh.mu.Unlock()
	return bmp.pressure, bmp.temperature, nil
}

// Close stops the read loop, which puts the chip to sleep within 0.1 s.
func (bmp *BMP388) Close() {
	bmp.running.Store(false)
}

// Temperature returns the current temperature in degrees C measured by the BMP280
func (bmp *BMP388) Temperature() (float64, error) {
	_, t, err := bmp.latest()
	return t, err
}

func (bmp *BMP388) Pressure() (float64, error) {
	p, _, err := bmp.latest()
	return p, err
}
