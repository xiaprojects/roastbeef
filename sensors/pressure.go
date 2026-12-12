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
	"sync"
	"time"
)

// BaroStaleAfter is how long a barometric sensor may go without a new
// measurement before a read of it is a failed read (RB-HLR-ALT-038). Ten of
// the daemon's 0.1 s reads, and well above the BMP280's 63 ms cycle.
const BaroStaleAfter = time.Second

// ErrPressureStale is returned while the sensor has produced no new
// measurement for longer than its limit: it holds the last values of a chip
// that stopped answering, which must not be read as current.
var ErrPressureStale = errors.New("pressure sensor: no new measurement, the sensor stopped answering")

// freshness records when a sensor last produced a measurement.
type freshness struct {
	mu sync.Mutex
	at time.Time // zero until the first measurement
}

// mark records a measurement made at now.
func (f *freshness) mark(now time.Time) {
	f.mu.Lock()
	f.at = now
	f.mu.Unlock()
}

// stale reports whether there has been no measurement within limit of now,
// or none at all.
func (f *freshness) stale(now time.Time, limit time.Duration) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at.IsZero() || now.Sub(f.at) > limit
}

// PressureReader provides an interface to a sensor reading pressure and maybe
// temperature or humidity, like the BMP180 or BMP280.
type PressureReader interface {
	Temperature() (temp float64, tempError error) // Temperature returns the temperature in degrees C.
	Pressure() (press float64, pressError error)  // Pressure returns the atmospheric pressure in mBar.
	Close()                                       // Close stops reading from the sensor.
}

// HumidityReader is a pressure sensor that may also measure relative humidity:
// the BME280 (through the BMP280 driver) and the BME680. HasHumidity is false
// on a chip without the channel, a plain BMP280.
type HumidityReader interface {
	HasHumidity() bool
	Humidity() (hum float64, humError error) // Humidity returns the relative humidity in %.
}

type AirReader interface {
	Humidity() (hum float64, humError error)      // Humidity returns the relative humidity in %.
	GasResistance() (gas float64, gasError error) // GasResistance returns the gas resistance in Ohm.
	COppm() (co float64, coError error)           // COppm returns the estimated CO concentration in ppm.
}
