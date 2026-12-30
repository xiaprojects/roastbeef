/*
This file is part of RB.

# Copyright (C) 2026 XIAPROJECTS SRL

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as published
by the Free Software Foundation, version 3.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

This source is part of the project RB:
01 -> Display with Synthetic vision, Autopilot and ADSB
02 -> Display with SixPack
03 -> Display with Autopilot, ADSB, Radio, Flight Computer
04 -> Display with EMS: Engine monitoring system
05 -> Display with Stratux BLE Traffic
06 -> Display with Android 6.25" 7" 8" 10" 10.2"
07 -> Display with Stratux BLE Traffic composed by RB-05 + RB-03 in the same box

Community edition will be free for all builders and personal use as defined by the licensing model
Dual licensing for commercial agreement is available
Please join Discord community
*/

package sensors

import (
	"errors"
	"testing"
	"time"

	"github.com/xiaprojects/goflying/bmp280"
	"github.com/xiaprojects/roastbeef/sensors/bmp388"
)

// A sensor that has never measured is stale; one that measured within the
// limit is not; one whose last measurement is older than the limit is.
// Covers: RB-HLR-ALT-038
func TestFreshness(t *testing.T) {
	var f freshness
	now := time.Now()
	if !f.stale(now, BaroStaleAfter) {
		t.Error("no measurement yet: not stale")
	}
	f.mark(now.Add(-BaroStaleAfter))
	if f.stale(now, BaroStaleAfter) {
		t.Error("measured exactly BaroStaleAfter ago: stale")
	}
	if !f.stale(now.Add(time.Millisecond), BaroStaleAfter) {
		t.Error("measured just over BaroStaleAfter ago: not stale")
	}
}

// The goflying driver hands out its last values with the time they were
// measured (BMPData.T), and keeps handing them out while the chip does not
// answer. A sample whose time has not moved for BaroStaleAfter is a failed
// read, as is one before the driver's first measurement (T negative). On
// 2026-12-06 a frozen 2798 ft was served as live for 58 min on the test aircraft.
// Covers: RB-HLR-ALT-038
func TestBMP280StaleSample(t *testing.T) {
	bmp := &BMP280{running: true}
	now := time.Now()
	read := func(what string, wantErr error) {
		t.Helper()
		p, errP := bmp.Pressure()
		_, errT := bmp.Temperature()
		if !errors.Is(errP, wantErr) || !errors.Is(errT, wantErr) {
			t.Errorf("%s: Pressure() = %v, %v; Temperature() error %v; want error %v", what, p, errP, errT, wantErr)
		}
	}
	read("no sample yet", ErrPressureStale)

	bmp.accept(&bmp280.BMPData{Pressure: 1006.5, T: -time.Hour}, now)
	read("sample before the driver's first measurement", ErrPressureStale)

	bmp.accept(&bmp280.BMPData{Pressure: 1006.5, T: time.Second}, now)
	read("new measurement", nil)

	// The chip stops answering: the same sample, for 1.1 s of the daemon's reads.
	old := now.Add(-1100 * time.Millisecond)
	bmp = &BMP280{running: true}
	bmp.accept(&bmp280.BMPData{Pressure: 1006.5, T: time.Second}, old)
	for i := 0; i < 10; i++ {
		bmp.accept(&bmp280.BMPData{Pressure: 1006.5, T: time.Second}, old.Add(time.Duration(i)*100*time.Millisecond))
	}
	read("same measurement for 1.1 s", ErrPressureStale)

	bmp.accept(&bmp280.BMPData{Pressure: 1006.6, T: 2 * time.Second}, time.Now())
	read("chip answers again", nil)
}

// The first read after start has a measurement (#240): start waits for the driver's first one, whose time is positive, and
// not for ever. A driver that stops, or Close, ends the reading.
// Covers: RB-HLR-ALT-038
func TestBMP280FirstRead(t *testing.T) {
	c := make(chan *bmp280.BMPData, 2)
	c <- &bmp280.BMPData{T: -1} // the driver before its first measurement
	c <- &bmp280.BMPData{Temperature: 21, Pressure: 1002, T: time.Millisecond}
	bmp := &BMP280{}
	bmp.start(c, 5*time.Second)
	temp, errT := bmp.Temperature()
	press, errP := bmp.Pressure()
	if errT != nil || errP != nil || temp != 21 || press != 1002 {
		t.Errorf("first read: %v, %v and %v, %v; want 21 and 1002", temp, errT, press, errP)
	}

	bmp.fresh.mark(time.Now().Add(-2 * BaroStaleAfter))
	if _, err := bmp.Pressure(); !errors.Is(err, ErrPressureStale) {
		t.Errorf("a measurement of 2 s ago: error %v; want ErrPressureStale", err)
	}

	close(c) // the driver stops
	for end := time.Now().Add(2 * time.Second); bmp.isRunning(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still running after the driver closed its channel")
		}
	}
	if _, err := bmp.Pressure(); !errors.Is(err, errBMP) {
		t.Errorf("driver stopped: error %v; want errBMP", err)
	}

	silent := &BMP280{}
	began := time.Now()
	silent.start(make(chan *bmp280.BMPData), 50*time.Millisecond)
	if took := time.Since(began); took > time.Second {
		t.Errorf("start waited %v for a silent chip", took)
	}
	if _, err := silent.Pressure(); !errors.Is(err, ErrPressureStale) {
		t.Errorf("silent chip: error %v; want ErrPressureStale", err)
	}
}

// Samples and reads at the same time: for go test -race.
func TestBMP280ReadWhileMeasuring(t *testing.T) {
	c := make(chan *bmp280.BMPData)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 1; i <= 4; i++ {
			c <- &bmp280.BMPData{Pressure: 1002, T: time.Duration(i) * time.Millisecond}
		}
		close(c)
	}()
	bmp := &BMP280{}
	bmp.start(c, time.Second)
	for bmp.isRunning() {
		if p, err := bmp.Pressure(); err == nil && p != 1002 {
			t.Fatalf("read %v", p)
		}
	}
	<-done
}

// A BMP388 read that fails keeps the last values and their time, so they go
// stale; a read that works makes them current again. The wrapper used to drop
// the read errors and keep the last values as current.
// Covers: RB-HLR-ALT-038
func TestBMP388StaleWhenReadsFail(t *testing.T) {
	b := newRegBus()
	dev := b.add(0x77)
	dev.regs[bmp388.RegChipId] = bmp388.ChipId
	bmp := &BMP388{sensor: &bmp388.BMP388{Address: 0x77, Bus: b.bus()}}
	bmp.running.Store(true)

	bmp.measure(time.Now())
	if _, err := bmp.Pressure(); err != nil {
		t.Fatalf("after a good read: %v", err)
	}

	dev.fail = true
	bmp.measure(time.Now())
	if _, err := bmp.Pressure(); err != nil {
		t.Errorf("one failed read, the last good one 0 s old: %v; want the last values", err)
	}
	bmp.fresh.mark(time.Now().Add(-1100 * time.Millisecond)) // the good read was 1.1 s ago
	bmp.measure(time.Now())
	if _, err := bmp.Pressure(); !errors.Is(err, ErrPressureStale) {
		t.Errorf("reads failing for 1.1 s: Pressure() error %v; want ErrPressureStale", err)
	}
	if _, err := bmp.Temperature(); !errors.Is(err, ErrPressureStale) {
		t.Errorf("reads failing for 1.1 s: Temperature() error %v; want ErrPressureStale", err)
	}

	dev.fail = false
	bmp.measure(time.Now())
	if _, err := bmp.Pressure(); err != nil {
		t.Errorf("chip answers again: %v", err)
	}
}

// Close stops the BMP388 read loop. It used to range over its ticker for ever,
// so every reconnect of a failing sensor would leave one more loop on the bus.
func TestBMP388CloseStopsTheLoop(t *testing.T) {
	b := newRegBus()
	b.add(0x77).regs[bmp388.RegChipId] = bmp388.ChipId
	bmp := &BMP388{sensor: &bmp388.BMP388{Address: 0x77, Bus: b.bus()}}
	bmp.running.Store(true)
	done := make(chan struct{})
	go func() { bmp.run(); close(done) }()
	time.Sleep(150 * time.Millisecond)
	bmp.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("run still going 1 s after Close")
	}
}

// A BME680 measurement that fails before the pressure is read keeps the last
// values and their time; past staleAfter they are a failed read. staleAfter
// is BaroStaleAfter, or three measurement cycles when those are longer.
// Covers: RB-HLR-ALT-038
func TestBME680StaleWhenReadsFail(t *testing.T) {
	b := newRegBus()
	dev := b.add(0x77)
	bme := &BME680{running: true, i2c: b.bus(), addr: 0x77, staleAfter: bme680StaleAfter(100 * time.Millisecond)}
	if _, err := bme.Pressure(); !errors.Is(err, ErrPressureStale) {
		t.Errorf("no measurement yet: %v; want ErrPressureStale", err)
	}
	bme.performMeasurement()
	if _, err := bme.Pressure(); err != nil {
		t.Fatalf("after a measurement: %v", err)
	}

	dev.fail = true
	bme.fresh.mark(time.Now().Add(-bme.staleAfter - time.Millisecond))
	bme.performMeasurement()
	for name, read := range map[string]func() (float64, error){
		"Pressure": bme.Pressure, "Temperature": bme.Temperature, "Humidity": bme.Humidity,
	} {
		if _, err := read(); !errors.Is(err, ErrPressureStale) {
			t.Errorf("reads failing past staleAfter: %s() error %v; want ErrPressureStale", name, err)
		}
	}

	for freq, want := range map[time.Duration]time.Duration{
		10 * time.Millisecond:  BaroStaleAfter,
		100 * time.Millisecond: 1050 * time.Millisecond,
		0:                      6750 * time.Millisecond, // 2 s default
	} {
		if got := bme680StaleAfter(freq); got != want {
			t.Errorf("bme680StaleAfter(%v) = %v; want %v", freq, got, want)
		}
	}
}
