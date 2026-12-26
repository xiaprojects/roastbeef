package main

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/common"
)

// withFix gives the test a finished calibration, an aligned magnetometer and a current GPS fix.
func withFix(t *testing.T, lat, lng float32) {
	t.Helper()
	withMagCalibration(t, fullEnvelope)
	mySituation.muGPS = &sync.Mutex{} // put back with mySituation
	connected := globalStatus.GPS_connected
	t.Cleanup(func() { globalStatus.GPS_connected = connected })
	globalStatus.GPS_connected = true
	globalSettings.MagField, globalSettings.MagDip = 0, 0
	globalSettings.MagSensorQuaternion = [4]float64{1, 0, 0, 0}
	mySituation.Magnetometer.X, mySituation.Magnetometer.Y, mySituation.Magnetometer.Z = 30, 10, -30
	mySituation.GPSFixQuality, mySituation.GPSLastFixLocalTime = 1, stratuxClock.Time.Add(time.Hour)
	mySituation.GPSLatitude, mySituation.GPSLongitude = lat, lng
}

func magnitude(b MagBodyData) float64 { return math.Sqrt(b.X*b.X + b.Y*b.Y + b.Z*b.Z) }

// setConfigSpy is an attitude engine that keeps the field it was given.
type setConfigSpy struct {
	ahrs.AHRSProvider
	got map[string]float64
}

func (s *setConfigSpy) SetConfig(c map[string]float64) { s.got = c }

// The strength and the dip at a fix, in the body field, the axis discovery and the Kalman engine's
// reference. The values are of the WMM2025 for 2026; its yearly change is under 0.1 uT and 0.2 deg
// here. At Accra and Lagos the dipole estimate used before had the dip 30 deg off, with the wrong
// sign.
// Covers: RB-HLR-HDG-160
func TestLocalFieldAtTheFix(t *testing.T) {
	for _, c := range []struct {
		name       string
		lat, lng   float32
		field, dip float64
	}{
		{"Rome", 41.9, 12.5, 46.95, 58.3},
		{"New York", 40.7, -74, 50.7, 65.5},
		{"Sao Paulo", -23.5, -46.6, 22.8, -41.0},
		{"Cape Town", -33.9, 18.4, 25.0, -64.6},
		{"Accra", 5.6, -0.2, 32.4, -16.4},
		{"Lagos", 6.5, 3.4, 32.8, -13.7},
	} {
		t.Run(c.name, func(t *testing.T) {
			withFix(t, c.lat, c.lng)
			if b := magBodyField(); !b.Valid || math.Abs(magnitude(b)-c.field) > 1 {
				t.Errorf("body field %.2f uT, valid %v; want %.1f", magnitude(b), b.Valid, c.field)
			}
			if dip, ok := magSwingDip(); !ok || math.Abs(dip-c.dip) > 1.5 {
				t.Errorf("dip for the axis discovery %.1f, %v; want %.1f", dip, ok, c.dip)
			}
			var k kalmanField
			spy := &setConfigSpy{}
			if f, ok := k.update(spy); !ok || math.Abs(f-c.field) > 1 || math.Abs(spy.got["MagDip"]-c.dip) > 1.5 {
				t.Errorf("reference of the Kalman engine %.2f uT, %v, %v; want %.1f, %.1f", f, ok, spy.got, c.field, c.dip)
			}
		})
	}
}

// MagField and MagDip win over the model. The Kalman engine takes them as a pair.
// Covers: RB-HLR-HDG-160
func TestLocalFieldFromTheSettings(t *testing.T) {
	withFix(t, 41.9, 12.5)
	globalSettings.MagField, globalSettings.MagDip = 33, 44
	if m := magnitude(magBodyField()); math.Abs(m-33) > 0.01 {
		t.Errorf("body field %.2f uT; want MagField, 33", m)
	}
	if dip, ok := magSwingDip(); !ok || dip != 44 {
		t.Errorf("dip %.1f, %v; want MagDip, 44", dip, ok)
	}
	var k kalmanField
	spy := &setConfigSpy{}
	if f, ok := k.update(spy); !ok || f != 33 || spy.got["MagDip"] != 44 {
		t.Errorf("reference of the Kalman engine %.1f, %v, %v; want the settings", f, ok, spy.got)
	}
}

// Without a fix, or with a position that is none, no field is made up: no axis discovery, no
// reference for the Kalman engine, and the body field at its nominal 50 uT. Its direction, and so
// the heading, is the same with and without a position.
// Covers: RB-HLR-HDG-160
func TestLocalFieldWithoutAPosition(t *testing.T) {
	withFix(t, 41.9, 12.5)
	good := magBodyField()
	nan := float32(math.NaN())
	for _, c := range []struct {
		name     string
		lat, lng float32
		fix      bool
	}{{"no fix", 0, 0, false}, {"latitude NaN", nan, 12.5, true}, {"longitude NaN", 41.9, nan, true}, {"latitude 91", 91, 12.5, true}} {
		t.Run(c.name, func(t *testing.T) {
			withFix(t, c.lat, c.lng)
			if !c.fix {
				mySituation.GPSFixQuality, mySituation.GPSLastFixLocalTime = 0, time.Time{}
			}
			if dip, ok := magSwingDip(); ok || dip != 0 {
				t.Errorf("dip for the axis discovery %.1f, %v; want none", dip, ok)
			}
			var k kalmanField
			spy := &setConfigSpy{}
			if f, ok := k.update(spy); ok || spy.got != nil {
				t.Errorf("reference of the Kalman engine %.1f, %v; want none", f, spy.got)
			}
			b := magBodyField()
			if !b.Valid || math.Abs(magnitude(b)-50) > 0.01 {
				t.Errorf("body field %.2f uT, valid %v; want the nominal 50", magnitude(b), b.Valid)
			}
			h := common.MagneticHeadingDeg(0, 0, b.X, b.Y, b.Z)
			if want := common.MagneticHeadingDeg(0, 0, good.X, good.Y, good.Z); math.Abs(h-want) > 1e-6 {
				t.Errorf("heading %.3f; want %.3f, as with a position", h, want)
			}
		})
	}
}
