package sensors

import (
	"math"
	"testing"
)

// Heater coefficients: examples in the range of real chips, not of one chip.
var bme680Heaters = []BME680{
	{parGH1: -30, parGH2: -10000, parGH3: 18, resHeatRange: 1, resHeatVal: 46},
	{parGH1: -43, parGH2: -12000, parGH3: 18, resHeatRange: 1, resHeatVal: 30},
	{parGH1: -18, parGH2: -16000, parGH3: 18, resHeatRange: 0, resHeatVal: 55},
	{parGH1: 10, parGH2: -6000, parGH3: 24, resHeatRange: 2, resHeatVal: 20},
	{parGH1: -70, parGH2: 4000, parGH3: -8, resHeatRange: 1, resHeatVal: -20},
}

// bme680HeaterFloat is calc_res_heat of Bosch's BME68x_SensorAPI v4.4.8, floating point version.
func bme680HeaterFloat(b *BME680, temp float64) float64 {
	v := (float64(b.parGH1)/16+49)*(1+(float64(b.parGH2)/32768*0.0005+0.00235)*temp) +
		float64(b.parGH3)/1024*BME680_AMB_TEMP
	return 3.4 * (v*4/(4+float64(b.resHeatRange))/(1+float64(b.resHeatVal)*0.002) - 25)
}

// The heater code is the manufacturer's, up to the 400 degC limit (issue #288).
func TestBME680HeaterCode(t *testing.T) {
	for i := range bme680Heaters {
		b := &bme680Heaters[i]
		for temp := 200; temp <= 400; temp += 20 {
			want := bme680HeaterFloat(b, float64(temp))
			if want < 0 || want > 255 {
				t.Fatalf("set %d, %d degC: %.1f is no code: bad example", i, temp, want)
			}
			// Bosch returns the whole part of it. Its integer version, ours, differs by a step of about 4 degC
			if got := int(b.calcHeaterRes(uint16(temp))); got > int(want)+1 || got < int(want)-1 {
				t.Errorf("set %d, %d degC: heater code %d; want %d +-1", i, temp, got, int(want))
			}
		}
		if b.calcHeaterRes(500) != b.calcHeaterRes(400) {
			t.Errorf("set %d: 500 degC is not limited to 400", i)
		}
	}
}

// No coefficient a chip can hold takes a step of the formula out of int32: the same steps in
// 64 bits give the same code.
func TestBME680HeaterNoOverflow(t *testing.T) {
	for _, gh1 := range []int8{-128, -30, 127} {
		for _, gh2 := range []int16{-32768, -10000, 32767} {
			for _, gh3 := range []int8{-128, 18, 127} {
				for rng := uint8(0); rng < 4; rng++ {
					for _, val := range []int8{-128, 46, 127} {
						b := &BME680{parGH1: gh1, parGH2: gh2, parGH3: gh3, resHeatRange: rng, resHeatVal: val}
						v1 := int64(BME680_AMB_TEMP) * int64(gh3) / 1000 * 256
						v2 := (int64(gh1) + 784) * (((int64(gh2)+154009)*400*5/100 + 3276800) / 10)
						v4 := (v1 + v2/2) / (int64(rng) + 4)
						want := byte(((v4/(131*int64(val)+65536)-250)*34 + 50) / 100)
						if got := b.calcHeaterRes(400); got != want {
							t.Errorf("GH1 %d GH2 %d GH3 %d range %d val %d: code %d; in 64 bits %d", gh1, gh2, gh3, rng, val, got, want)
						}
					}
				}
			}
		}
	}
}

// The range switching error is a signed number in the upper four bits of register 0x04, and
// the gas resistance uses it with its sign (issue #288).
func TestBME680RangeSwitchErrorSign(t *testing.T) {
	for reg, want := range map[byte]int8{0x00: 0, 0x1F: 1, 0x70: 7, 0x80: -8, 0xD5: -3, 0xF0: -1} {
		bus := newRegBus()
		bus.add(0x77).regs[BME680_REG_RANGE_SW_ERR] = reg
		b := &BME680{i2c: bus.bus(), addr: 0x77}
		if err := b.readCalibration(); err != nil {
			t.Fatal(err)
		}
		if b.rangeSwitchErr != want {
			t.Errorf("register 0x%02X: range switching error %d; want %d", reg, b.rangeSwitchErr, want)
		}
		// calc_gas_resistance_low of Bosch, floating point, in a range with no table correction
		const adc, gasRange = 700, 6
		ohm := 1 / (0.000000125 * (1 << gasRange) * ((adc-512)/(1340+5*float64(want)) + 1))
		if got := b.compensateGas(adc, gasRange); math.Abs(got-ohm) > ohm*0.0001 {
			t.Errorf("register 0x%02X: gas resistance %.1f ohm; want %.1f", reg, got, ohm)
		}
	}
}
