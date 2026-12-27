package sensors

import (
	"testing"
)

// Symptom: the BME680 gas plate is not heated to the 320 degC asked for, so the gas
// resistance and the CO EST gauge are measured at an arbitrary heater setting.
// Cause: sensors/bme680.go calcHeaterRes: "A * B / 10" is evaluated from the left and A * B,
// about 4e9, overflows int32; Bosch divides B by 10 before the product.
// Authority: the heater formula of the BME680 datasheet, in floating point:
// 3.4*((v5*4/(4+range)/(1+val*0.002))-25), v5 = (GH1/16+49)*(1+(GH2/32768*0.0005+0.00235)*T)+GH3/1024*amb.
// It gives 116.0 for these coefficients; Bosch's integer version, 115.
// Issue: #288
func TestBugSensorsBME680HeaterOverflow(t *testing.T) {
	b := &BME680{parGH1: -30, parGH2: -10000, parGH3: 18, resHeatRange: 1, resHeatVal: 46}
	if got := int(b.calcHeaterRes(320)); got < 115 || got > 117 {
		t.Errorf("heater resistance code for 320 degC = %d; want 116 +-1", got)
	}
}
