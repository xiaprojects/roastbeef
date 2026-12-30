/*
	mbtiles_test.go: the area of an offline map file (readMbTilesMetadata in
	managementinterface.go).
*/

package main

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"testing"
)

// mapArea makes a map file with these tiles of one zoom, columns and rows as in the file
// (row 0 is the south, MBTiles 1.3), and gives the bounds the daemon reads.
func mapArea(t *testing.T, zoom int, columns, rows [2]int, metadata string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "map.mbtiles")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	run := func(query string, args ...any) {
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	run("CREATE TABLE metadata (name TEXT, value TEXT)")
	run("CREATE TABLE tiles (zoom_level INTEGER, tile_column INTEGER, tile_row INTEGER, tile_data BLOB)")
	run("INSERT INTO metadata VALUES ('format','png')")
	if metadata != "" {
		run("INSERT INTO metadata VALUES ('bounds', ?)", metadata)
	}
	for x := columns[0]; x <= columns[1]; x++ {
		for y := rows[0]; y <= rows[1]; y++ {
			run("INSERT INTO tiles VALUES (?, ?, ?, x'00')", zoom, x, y)
		}
	}
	return readMbTilesMetadata(path, db)["bounds"]
}

// Without bounds in the file the area is exactly that of its tiles, not one row further
// north; bounds in the file are kept. Issue #293.
func TestMapAreaIsThatOfItsTiles(t *testing.T) {
	for _, c := range []struct {
		name          string
		zoom          int
		columns, rows [2]int
		metadata      string
		want          string
	}{
		{"the world", 0, [2]int{0, 0}, [2]int{0, 0}, "", "-180.000000,-85.051129,180.000000,85.051129"},
		{"south-west quarter", 1, [2]int{0, 0}, [2]int{0, 0}, "", "-180.000000,-85.051129,0.000000,0.000000"},
		{"north-east quarter", 1, [2]int{1, 1}, [2]int{1, 1}, "", "0.000000,0.000000,180.000000,85.051129"},
		{"both rows", 1, [2]int{0, 0}, [2]int{0, 1}, "", "-180.000000,-85.051129,0.000000,85.051129"},
		{"with bounds", 1, [2]int{0, 0}, [2]int{0, 0}, "10,42,13,44", "10,42,13,44"},
	} {
		if got := mapArea(t, c.zoom, c.columns, c.rows, c.metadata); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}

	// Several tiles at a higher zoom: the tiles of two places, by the usual web map formula
	// (rows from the north), and the edges of those tiles.
	const zoom, n = 10, 1024
	column := func(lon float64) int { return int(math.Floor((lon + 180) / 360 * n)) }
	row := func(lat float64) int {
		return int(math.Floor((1 - math.Asinh(math.Tan(lat*math.Pi/180))/math.Pi) / 2 * n))
	}
	edge := func(row int) float64 { return math.Atan(math.Sinh(math.Pi*(1-2*float64(row)/n))) * 180 / math.Pi }
	west, east, north, south := column(11.2), column(13.4), row(44.1), row(42.3)
	want := fmt.Sprintf("%f,%f,%f,%f", float64(west)/n*360-180, edge(south+1), float64(east+1)/n*360-180, edge(north))
	if got := mapArea(t, zoom, [2]int{west, east}, [2]int{n - 1 - south, n - 1 - north}, ""); got != want {
		t.Errorf("42.3 to 44.1 N, 11.2 to 13.4 E: %s, want %s", got, want)
	}
}
