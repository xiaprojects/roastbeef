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
	"math"
	"testing"
	"time"

	"github.com/xiaprojects/goflying/bmp280"
)

// The calibration words of the datasheet's worked example (BMP280 datasheet 8.2).
var datasheetDigT = map[int]int32{1: 27504, 2: 26435, 3: -1000}
var datasheetDigP = map[int]int64{1: 36477, 2: -10685, 3: 3024, 4: 2855, 5: 140, 6: -7, 7: 15500, 8: -14600, 9: 6000}

// After a reset the chip's data registers hold 0x80000 and the driver turns that into
// a fixed temperature and pressure, which the sensor reports as an error instead of a
// measurement; a real reading, or the reset temperature with a real pressure, passes.
// Covers: RB-HLR-ALT-036
func TestBMP280ResetReadingIsRejected(t *testing.T) {
	temp, press := resetReading(datasheetDigT, datasheetDigP)
	calc := bmp280.BMP280{DigT: datasheetDigT, DigP: datasheetDigP}
	if want := calc.CalcCompensatedTemp(0x80000); temp != want {
		t.Fatalf("reset temperature %v, want %v", temp, want)
	}
	if !(press > 300 && press < 1100) || math.IsNaN(press) {
		t.Fatalf("reset pressure %v hPa: the reset value must look like a plausible pressure for this test to matter", press)
	}
	bmp := &BMP280{running: true, resetTemp: temp, resetPress: press}

	bmp.data = &bmp280.BMPData{Temperature: temp, Pressure: press}
	if _, err := bmp.Temperature(); !errors.Is(err, ErrPressureSensorReset) {
		t.Errorf("reset reading: Temperature() error %v, want ErrPressureSensorReset", err)
	}

	for i, d := range []bmp280.BMPData{
		{Temperature: 25.08, Pressure: 1006.53},
		{Temperature: temp, Pressure: 1006.53}, // a real 24.61 C day
		{Temperature: 25.08, Pressure: press},
	} {
		d.T = time.Duration(i+1) * time.Second // a new measurement each time
		bmp.accept(&d, time.Now())
		if p, err := bmp.Pressure(); err != nil || p != d.Pressure {
			t.Errorf("reading %+v: Pressure() = %v, %v; want the reading", d, p, err)
		}
	}
}
