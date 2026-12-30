/*
	export_test.go: the exported tracks (export-gpx.go, export-kml.go, export-csv.go).
*/

package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The samples are in knots and feet; the files are in the unit of their format, or of the
// header for the CSV. 1 kt = 1852/3600 m/s, 1 ft = 0.3048 m (issue #275).
func TestTrackExportUnits(t *testing.T) {
	sample := ChartDataCurrent{Epoch: 1, GPSLatitude: 42, GPSLongitude: 12.5, GPSGroundSpeed: 100, Alt: 10000, BaroPressureAltitude: 5000}
	near := func(name, value string, want, tolerance float64) {
		t.Helper()
		if got, err := strconv.ParseFloat(value, 64); err != nil || math.Abs(got-want) > tolerance {
			t.Errorf("%s is %q, want %.1f", name, value, want)
		}
	}
	gpx := (&ExportGPXStratuxPlugin{}).generatePointBySample(sample)
	for tag, want := range map[string]float64{"speed": 51.4, "ele": 3048, "baro_ele": 1524, "ele_diff": 1524} {
		m := regexp.MustCompile("<" + tag + ">([-0-9.]+)</" + tag + ">").FindStringSubmatch(gpx)
		if m == nil {
			t.Fatalf("no <%s> in %s", tag, gpx)
		}
		near("GPX "+tag, m[1], want, 0.1)
	}
	kml := strings.Split(strings.TrimSpace((&ExportKMLStratuxPlugin{}).generatePointBySample(sample)), ",")
	if len(kml) != 3 {
		t.Fatalf("KML coordinate %q", kml)
	}
	near("KML altitude", kml[2], 3048, 0.1)

	csv := &ExportCSVStratuxPlugin{}
	header := strings.Split(strings.TrimSpace(csv.generateHeader()), ",")
	row := strings.Split(strings.TrimSpace(csv.generatePointBySample(sample)), ",")
	if len(header) != 20 || len(row) != len(header) {
		t.Fatalf("CSV: %d columns in the header, %d in a row, want 20", len(header), len(row))
	}
	for i, want := range map[int]struct {
		name  string
		value float64
	}{4: {"GPSGroundSpeed (kt)", 100}, 6: {"Alt (m)", 3048}, 7: {"BaroPressureAltitude (m)", 1524}} {
		if header[i] != want.name {
			t.Errorf("CSV column %d is %q, want %q", i+1, header[i], want.name)
		}
		near("CSV "+want.name, row[i], want.value, 0.1)
	}
}

// A load factor that never came is not in the GPX: 3276.7 means "not available". Issue #287.
func TestTrackExportWithoutLoadExtremes(t *testing.T) {
	sample := ChartDataCurrent{Epoch: 1, AHRSGLoadMin: 3276.7, AHRSGLoadMax: 0}
	if gpx := (&ExportGPXStratuxPlugin{}).generatePointBySample(sample); strings.Contains(gpx, "<gloadm") {
		t.Errorf("extremes without a load factor are exported: %s", gpx)
	}
	sample.AHRSGLoadMin, sample.AHRSGLoadMax = 0.9, 1.3
	gpx := (&ExportGPXStratuxPlugin{}).generatePointBySample(sample)
	if !strings.Contains(gpx, "<gloadmax>1.3</gloadmax>") || !strings.Contains(gpx, "<gloadmin>0.9</gloadmin>") {
		t.Errorf("extremes are missing: %s", gpx)
	}
}
