package main

import (
	"math"
	"testing"
)

// The position of an OGN internet (APRS) report, ddmm.mmN/S and dddmm.mmE/W with a third
// decimal of the minutes in !Wxx!, in all four hemispheres and under 1 degree. Until
// 2026-12-29 only the whole degrees were made negative: 1 deg 30 min W became 0.5 deg W, and
// 0 deg 30 min W became 0.5 deg E (#278). Own ship is at the true position: a target that is
// read more than 50 km away is dropped.
// Covers: RB-HLR-TRF-390
func TestAPRSPositionInEveryHemisphere(t *testing.T) {
	for _, c := range []struct {
		pos, third string
		lat, lng   float64
	}{
		{"4730.00N/00130.00E", "00", 47.5, 1.5},
		{"4730.00N/00130.00W", "00", 47.5, -1.5}, // Nantes, France
		{"5130.00N/00030.00W", "00", 51.5, -0.5}, // west of London
		{"5130.00N/00030.00E", "00", 51.5, 0.5},
		{"3330.00S/01830.00E", "00", -33.5, 18.5},
		{"3451.12S/05812.34W", "00", -(34 + 51.12/60), -(58 + 12.34/60)},
		{"0030.00S/00030.00W", "00", -0.5, -0.5},
		// The third decimal goes the same way as the minutes: 0.009 min is 0.00015 deg.
		{"4312.34N/01156.78E", "99", 43 + 12.349/60, 11 + 56.789/60},
		{"3312.34S/07056.78W", "99", -(33 + 12.349/60), -(70 + 56.789/60)},
	} {
		withTrafficState(t)
		ownshipAt(float32(c.lat), float32(c.lng), 3000)
		parseAprsMessage("FLRDD8F12>APRS,qAS,TEST:/120000h"+c.pos+"'090/060/A=003000 !W"+c.third+"! id06DD8F12", true)
		ti, ok := traffic[1<<24|0xDD8F12]
		if !ok {
			t.Errorf("%s !W%s!: no target", c.pos, c.third)
			continue
		}
		if math.Abs(float64(ti.Lat)-c.lat) > 2e-5 || math.Abs(float64(ti.Lng)-c.lng) > 2e-5 {
			t.Errorf("%s !W%s!: target at %.5f %.5f; want %.5f %.5f", c.pos, c.third, ti.Lat, ti.Lng, c.lat, c.lng)
		}
	}
}
