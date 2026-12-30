// Package sensors provides a stratux interface to sensors used for AHRS calculations.
package sensors

import (
	"errors"
	"log"
	"sync"
	"time"

	"github.com/kidoman/embd"
	"github.com/xiaprojects/goflying/bmp280"
)

const (
	bmp280PowerMode   = bmp280.NormalMode
	bmp280Standby     = bmp280.StandbyTime63ms
	bmp280FilterCoeff = bmp280.FilterCoeff16
	bmp280TempRes     = bmp280.Oversamp16x
	bmp280PressRes    = bmp280.Oversamp16x
)

// BMP280 represents a BMP280 sensor and implements the PressureSensor interface.
type BMP280 struct {
	sensor *bmp280.BMP280

	// dataMu guards data, running and lastT: run writes them, the daemon's reads and Close use them.
	dataMu  sync.Mutex
	data    *bmp280.BMPData
	running bool

	// fresh is when the driver's measurement time (BMPData.T) last moved: the
	// driver keeps handing out its last values while the chip does not answer.
	fresh freshness
	lastT time.Duration

	// The compensated temperature and pressure of the raw 0x80000 the chip's data
	// registers hold after a power-on or brown-out reset: it then sits in sleep mode
	// with its configuration lost and returns that value until it is set up again.
	// The 2026-11-28 flights read it as 9389 ft / 24.61 C.
	resetTemp, resetPress float64
	mu                    sync.Mutex
	lastRearm             time.Time
}

var errBMP = errors.New("BMP280 Error: BMP280 is not running")

// ErrPressureSensorReset is returned while the sensor reads its power-on reset value
// instead of a measurement. The driver sets the chip up again by itself.
var ErrPressureSensorReset = errors.New("BMP280 Error: the sensor was reset and reads its power-on value 0x80000, setting it up again")

// bmp280ResetRaw is the value of the 20-bit temperature and pressure data registers
// after a reset, and while a measurement is skipped (datasheet section 4.3.6/4.3.7).
const bmp280ResetRaw = 0x80000

// bmp280RearmEvery limits how often a reset chip is set up again.
const bmp280RearmEvery = time.Second

// resetReading returns the compensated temperature and pressure of the reset raw
// value for the chip's calibration words. It works on a copy, so the T_fine the
// sensor's reader goroutine keeps is not touched.
func resetReading(digT map[int]int32, digP map[int]int64) (temp, press float64) {
	calc := bmp280.BMP280{DigT: digT, DigP: digP}
	temp = calc.CalcCompensatedTemp(bmp280ResetRaw)
	press = calc.CalcCompensatedPress(bmp280ResetRaw)
	return
}

// isReset reports whether d is the reset reading: both values at once, as the
// temperature alone (24.61 C here) is one a working sensor can read.
func (bmp *BMP280) isReset(d *bmp280.BMPData) bool {
	return d != nil && d.Temperature == bmp.resetTemp && d.Pressure == bmp.resetPress
}

// rearm writes the configuration back into a chip that lost it to a reset, at most
// once every bmp280RearmEvery: config (standby, filter) first, while the chip is
// still in sleep mode, then ctrl_meas with the oversampling and normal mode. A
// BME280 also needs ctrl_hum, which SetOversampHum follows with the whole ctrl_meas.
func (bmp *BMP280) rearm() {
	bmp.mu.Lock()
	defer bmp.mu.Unlock()
	if time.Since(bmp.lastRearm) < bmp280RearmEvery {
		return
	}
	bmp.lastRearm = time.Now()
	s := bmp.sensor
	steps := []func() error{
		func() error { return s.SetStandbyTime(bmp280Standby) },
		func() error { return s.SetFilterCoeff(bmp280FilterCoeff) },
	}
	if s.HasHumiditySensor() {
		steps = append(steps, func() error { return s.SetOversampHum(bmp280.Oversamp1x) })
	} else {
		steps = append(steps,
			func() error { return s.SetOversampTemp(bmp280TempRes) },
			func() error { return s.SetOversampPress(bmp280PressRes) },
			func() error { return s.SetPowerMode(bmp280PowerMode) })
	}
	for _, step := range steps {
		if err := step(); err != nil {
			log.Printf("BMP280 Warning: setting up the sensor again after a reset: %s", err)
			return
		}
	}
	log.Printf("BMP280 Info: the sensor was reset (power-on value read); set up again")
}

// bmp280FirstSampleTimeout: how long NewBMP280 waits for the first measurement. The chip takes about 0.1 s.
const bmp280FirstSampleTimeout = 300 * time.Millisecond

// NewBMP280 looks for a BMP280 connected on the I2C bus having one of the valid addresses and begins reading it.
// It returns when the first measurement is there, so that the first read has one (#240), or after
// bmp280FirstSampleTimeout: a chip that stays silent is then found by the checks of current.
func NewBMP280(i2cbus *embd.I2CBus, freq time.Duration) (*BMP280, error) {
	var (
		bmp    *bmp280.BMP280
		errbmp error
	)

	bmp, errbmp = bmp280.NewBMP280(i2cbus, bmp280.Address1,
		bmp280PowerMode, bmp280Standby, bmp280FilterCoeff, bmp280TempRes, bmp280PressRes)
	if errbmp != nil { // Maybe the BMP280 isn't at Address1, try Address2
		bmp, errbmp = bmp280.NewBMP280(i2cbus, bmp280.Address2,
			bmp280PowerMode, bmp280Standby, bmp280FilterCoeff, bmp280TempRes, bmp280PressRes)
	}
	if errbmp != nil {
		return nil, errbmp
	}

	newbmp := BMP280{sensor: bmp}
	newbmp.resetTemp, newbmp.resetPress = resetReading(bmp.DigT, bmp.DigP)
	newbmp.start(bmp.C, bmp280FirstSampleTimeout)

	return &newbmp, nil
}

// start reads the driver's samples from c, every 100 ms, and waits for the first measurement, at most timeout.
func (bmp *BMP280) start(c <-chan *bmp280.BMPData, timeout time.Duration) {
	bmp.dataMu.Lock()
	bmp.running = true
	bmp.dataMu.Unlock()
	first := make(chan struct{})
	go bmp.run(c, first)
	select {
	case <-first:
	case <-time.After(timeout):
	}
}

// run publishes the samples until Close, or until the driver closes c. It closes first after the first measurement.
func (bmp *BMP280) run(c <-chan *bmp280.BMPData, first chan struct{}) {
	clock := time.NewTicker(100 * time.Millisecond)
	defer clock.Stop()
	for bmp.isRunning() {
		d, ok := <-c
		if !ok {
			bmp.stop()
			return
		}
		bmp.accept(d, time.Now())
		if first != nil && d != nil && d.T > 0 {
			close(first)
			first = nil
		}
		<-clock.C
	}
}

func (bmp *BMP280) isRunning() bool {
	bmp.dataMu.Lock()
	defer bmp.dataMu.Unlock()
	return bmp.running
}

func (bmp *BMP280) stop() {
	bmp.dataMu.Lock()
	bmp.running = false
	bmp.dataMu.Unlock()
}

// accept takes a sample from the driver, read at now. It is fresh only when its
// measurement time moved: a negative time is the driver's "nothing read yet".
func (bmp *BMP280) accept(d *bmp280.BMPData, now time.Time) {
	bmp.dataMu.Lock()
	defer bmp.dataMu.Unlock()
	if d != nil && d.T > 0 && d.T != bmp.lastT {
		bmp.lastT = d.T
		bmp.fresh.mark(now)
	}
	bmp.data = d
}

// current returns the latest sample, or an error when there is none, when it
// is the chip's reset value, or when the chip has not measured for
// BaroStaleAfter (RB-HLR-ALT-038).
func (bmp *BMP280) current() (*bmp280.BMPData, error) {
	bmp.dataMu.Lock()
	defer bmp.dataMu.Unlock()
	if !bmp.running {
		return nil, errBMP
	}
	d := bmp.data
	if bmp.isReset(d) {
		return nil, ErrPressureSensorReset
	}
	if d == nil || bmp.fresh.stale(time.Now(), BaroStaleAfter) {
		return nil, ErrPressureStale
	}
	return d, nil
}

// Temperature returns the current temperature in degrees C measured by the BMP280
func (bmp *BMP280) Temperature() (float64, error) {
	d, err := bmp.current()
	if err != nil {
		return 0, err
	}
	return d.Temperature, nil
}

// Pressure returns the current pressure in mbar measured by the BMP280
func (bmp *BMP280) Pressure() (float64, error) {
	d, err := bmp.current()
	if err == ErrPressureSensorReset {
		go bmp.rearm()
	}
	if err != nil {
		return 0, err
	}
	return d.Pressure, nil
}

// HasHumidity reports whether the chip is a BME280, which measures humidity.
func (bmp *BMP280) HasHumidity() bool {
	return bmp.sensor != nil && bmp.sensor.HasHumiditySensor()
}

// errNoHumidity is the humidity error of a plain BMP280.
var errNoHumidity = errors.New("BMP280 has no humidity sensor")

// Humidity returns the relative humidity in % measured by a BME280.
func (bmp *BMP280) Humidity() (float64, error) {
	if !bmp.isRunning() {
		return 0, errBMP
	}
	if !bmp.HasHumidity() {
		return 0, errNoHumidity
	}
	d, err := bmp.current()
	if err != nil {
		return 0, err
	}
	return d.Humidity, nil
}

// Close stops the measurements of the BMP280
func (bmp *BMP280) Close() {
	bmp.stop()
	bmp.sensor.Close()
}
