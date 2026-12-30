/*
	bughunt_services_test.go: bugs of the web and logging services, each shown by a test
	that fails until it is fixed. They run in a child process (inChild): several of these
	bugs leave a mutex locked or a goroutine spinning in the process that meets them.
*/

package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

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
