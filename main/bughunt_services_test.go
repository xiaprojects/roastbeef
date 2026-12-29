/*
	bughunt_services_test.go: bugs of the web and logging services, each shown by a test
	that fails until it is fixed. They run in a child process (inChild): several of these
	bugs leave a mutex locked or a goroutine spinning in the process that meets them.
*/

package main

import (
	"database/sql"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// bugWaitFor polls cond until it is true or d is over.
func bugWaitFor(d time.Duration, cond func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}

/*
Symptom: the exported track is 1.5 % low (10000 ft gives 3003 m, not 3048 m) and its speed is
almost half (100 kt gives 27.8 m/s, not 51.4 m/s).
Cause: export-gpx.go:119 converts GPSGroundSpeed as if it were km/h, it is knots (gps.go,
from the RMC sentence); export-gpx.go:125 divides feet by 3.33 instead of 3.28084
(export-kml.go and export-csv.go the same).
Authority: 1 kt = 1852/3600 m/s, 1 ft = 0.3048 m; GPX <ele> is metres.
Issue: #275
*/
func TestBugServicesTrackExportUnits(t *testing.T) {
	sample := ChartDataCurrent{Epoch: 1, GPSLatitude: 42, GPSLongitude: 12.5, GPSGroundSpeed: 100, Alt: 10000}
	gpx := (&ExportGPXStratuxPlugin{}).generatePointBySample(sample)
	number := func(tag string) float64 {
		m := regexp.MustCompile("<" + tag + ">([-0-9.]+)</" + tag + ">").FindStringSubmatch(gpx)
		if m == nil {
			t.Fatalf("no <%s> in %s", tag, gpx)
		}
		v, _ := strconv.ParseFloat(m[1], 64)
		return v
	}
	if got := number("speed"); math.Abs(got-51.4) > 0.2 {
		t.Errorf("GPX speed of 100 kt is %.1f m/s, want 51.4", got)
	}
	if got := number("ele"); math.Abs(got-3048) > 1 {
		t.Errorf("GPX elevation of 10000 ft is %.0f m, want 3048", got)
	}
	kml := strings.TrimSpace((&ExportKMLStratuxPlugin{}).generatePointBySample(sample))
	if !strings.HasSuffix(kml, ",3048") {
		t.Errorf("KML coordinate of 10000 ft is %q, want 3048 m", kml)
	}
}

/*
Symptom: when rtl_ais stops (a dongle error, a USB glitch) no ship is received until the dongle
is replugged or a receiver setting changed.
Cause: AIS.read() (sdr.go) returns after cmd.Wait() without the restart that ES.read() and
OGN.read() have.
Authority: docs/hardware/sdr-and-bands.md: each demodulator (dump1090, ogn-rx-eu, rtl_ais) is
"auto-restarted on crash".
The daemon runs its receivers from /opt/stratux/bin, so the child process gets its own
/opt/stratux in a mount namespace.
Issue: #291
*/
func TestBugServicesAISReceiverNotRestarted(t *testing.T) {
	if dir := os.Getenv("RB_AIS_DIR"); dir != "" {
		stratuxClock = NewMonotonic()
		createAISDev(0, "stratux:162", true)
		starts := func() int {
			data, _ := os.ReadFile(filepath.Join(dir, "starts"))
			return strings.Count(string(data), "start")
		}
		if !bugWaitFor(5*time.Second, func() bool { return starts() == 1 }) {
			t.Fatalf("rtl_ais started %d times, want once", starts())
		}
		if !bugWaitFor(12*time.Second, func() bool { return starts() > 1 }) {
			t.Error("rtl_ais died and was not started again within 12 s")
		}
		return
	}
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "bin"), 0755)
	fake := "#!/bin/sh\necho start >> " + dir + "/starts\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "bin", "rtl_ais"), []byte(fake), 0755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("unshare", "-Urm", "mount", "--bind", dir, STRATUX_HOME).CombinedOutput(); err != nil {
		t.Skipf("no mount namespace on %s here: %v %s", STRATUX_HOME, err, out)
	}
	cmd := exec.Command("unshare", "-Urm", "sh", "-c", `mount --bind "$1" "$2" && exec "$0" -test.run="^$3\$" -test.v`,
		os.Args[0], dir, STRATUX_HOME, t.Name())
	cmd.Env = append(os.Environ(), "RB_AIS_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
}

/*
Symptom: a map file (.mbtiles) without "bounds" in its metadata loses its southernmost row of
tiles, and claims one row more in the north.
Cause: readMbTilesMetadata (managementinterface.go:3087) takes tileToDegree() of the TMS rows
ymin and ymax+1, but tileToDegree flips to the XYZ row, whose origin is the north edge: the
south edge of ymin is the north edge of ymin-1.
Authority: MBTiles 1.3 (TMS rows, bounds is the extent of the tiles): the one tile of zoom 1
in the south-west covers 85.05 S to the equator.
Issue: #293
*/
func TestBugServicesMbtilesBoundsOneRowOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "map.mbtiles")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range []string{
		"CREATE TABLE metadata (name TEXT, value TEXT)",
		"CREATE TABLE tiles (zoom_level INTEGER, tile_column INTEGER, tile_row INTEGER, tile_data BLOB)",
		"INSERT INTO metadata VALUES ('minzoom','1'), ('maxzoom','1'), ('format','png')",
		"INSERT INTO tiles VALUES (1, 0, 0, x'00')", // TMS row 0 is the south
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	const want = "-180.000000,-85.051129,0.000000,0.000000"
	if got := readMbTilesMetadata(path, db)["bounds"]; got != want {
		t.Errorf("bounds of the south-west tile of zoom 1 are %s, want %s", got, want)
	}
}
