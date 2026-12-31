/*
	charts_test.go: the chart recorder and its exports.
*/

package main

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// chartsRecorded starts the recorder and waits for its first n samples.
func chartsRecorded(t *testing.T, n int) {
	t.Helper()
	chartsSampling = 0 // every second
	mySituation.GPSLatitude, mySituation.GPSLongitude = 41.95, 12.50
	mySituation.GPSGroundSpeed, mySituation.GPSAltitudeMSL = 100, 10000
	globalSettings.Charts_Enabled = true
	charts.InitFunc()
	charts.logSituation()
	if _, ok := waitFor(10*time.Second, func() bool { return len(charts.snapshot().Epoch) >= n }); !ok {
		t.Fatal("no chart sample was stored")
	}
}

// gpsReaderPasses is whether logSituation(), which the GPS reader calls at every update, returns.
func gpsReaderPasses() bool {
	done := make(chan bool)
	go func() {
		charts.logSituation()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(2 * time.Second):
		return false
	}
}

// getCharts asks for path as net/http does, which recovers a panic of the handler.
func getCharts(path string) (body string, panicked any) {
	defer func() { panicked = recover() }()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", path, nil)
	if path == "/getCharts" {
		handleChartsRequest(w, r)
	} else {
		handleChartsExportRequest(w, r)
	}
	return w.Body.String(), nil
}

// The recorded track downloads as GPX, KML and CSV, with and without engine data, every recorded
// series has a value per sample, and the GPS reader goes on, also after an export that failed.
// Until 2026-12-30 thirteen engine series stayed empty, any export failed on them with the mutex
// locked, and the position froze until a restart (#266).
// Covers: RB-HLR-SIT-260
func TestChartsExportDoesNotStopTheGPS(t *testing.T) {
	if !inChild(t) {
		return
	}
	attitudeChildState()
	// What EMS gives before a sender posts, then with one: InitFunc() pre-fills these keys with 0
	ems.emsDataMutex, ems.emsData = &sync.Mutex{}, make(map[string]float32)
	ems.emsDataMin, ems.emsDataMax = make(map[string]float32), make(map[string]float32)
	chartsRecorded(t, 1)
	ems.postFrame(map[string]float32{"fuel1": 41.5, "fuel2": 42.5, "fuel": 84, "oilpressure": 61, "oiltemperature": 190,
		"batteryvoltage": 13.9, "alternatorout": 14.1, "manifoldpressure": 24.5, "enginerpm": 2350, "fuelpressure": 4.5,
		"amps": 12.5, "fuelremaining": 80, "outsidetemperature": 9.5, "egt3": 1310, "cht2": 340})
	n := len(charts.snapshot().Epoch)
	if _, ok := waitFor(10*time.Second, func() bool { return len(charts.snapshot().Epoch) >= n+2 }); !ok {
		t.Fatal("no more samples after the engine data")
	}

	samples := charts.snapshot()
	v := reflect.ValueOf(samples)
	for i := 0; i < v.NumField(); i++ {
		if v.Field(i).Len() != len(samples.Epoch) {
			t.Errorf("%s has %d values for %d samples", v.Type().Field(i).Name, v.Field(i).Len(), len(samples.Epoch))
		}
	}
	if !t.Failed() {
		first, last := chartsSamplesByIndexToSample(0, samples), chartsSamplesByIndexToSample(len(samples.Epoch)-1, samples)
		if first.Fuel1 != 0 || first.EngineRpm != 0 {
			t.Errorf("without engine data: %+v", first)
		}
		got := []float32{last.Fuel1, last.Fuel2, last.Fuel, last.Oilpressure, float32(last.Oiltemperature), last.BatteryVoltage,
			last.AlternatorOut, last.ManifoldPressure, float32(last.EngineRpm), last.Fuelpressure, last.Amps, last.Fuelremaining,
			last.OutsideTemperature, float32(last.Egt3), float32(last.Cht2)}
		if want := []float32{41.5, 42.5, 84, 61, 190, 13.9, 14.1, 24.5, 2350, 4.5, 12.5, 80, 9.5, 1310, 340}; !reflect.DeepEqual(got, want) {
			t.Errorf("engine values %v; want %v", got, want)
		}
	}

	for path, point := range map[string]string{
		"/charts/export/x.gpx": `<rtept lat="41.95`,
		"/charts/export/x.kml": "12.500000,41.95",
		"/charts/export/x.csv": ",41.95",
	} {
		body, panicked := getCharts(path)
		if panicked != nil {
			t.Errorf("%s panics: %v", path, panicked)
		} else if got := strings.Count(body, point); got < len(samples.Epoch) {
			t.Errorf("%s: %d track points; want %d or more", path, got, len(samples.Epoch))
		}
		if !gpsReaderPasses() {
			t.Fatalf("after %s the GPS reader is stuck", path)
		}
	}
	if body, _ := getCharts("/getCharts"); !json.Valid([]byte(body)) || !strings.Contains(body, `"EngineRpm":[0,`) {
		t.Errorf("/getCharts: %.200s", body)
	}

	// A fault in an export, here a series cut short, stays in the export
	charts.chartsDataMutex.Lock()
	charts.export.Amps = nil
	charts.chartsDataMutex.Unlock()
	if _, panicked := getCharts("/charts/export/x.gpx"); panicked == nil {
		t.Error("setup: the export of an incomplete series did not fail")
	}
	if !gpsReaderPasses() {
		t.Error("after a failed export the GPS reader is stuck")
	}
}
