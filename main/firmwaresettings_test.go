/*
	firmwaresettings_test.go: the settings of a device are still there after an update
	(firmwaresettings.go), against an esptool that reads and writes a file as the flash.
*/

package main

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type testPartition struct {
	kind, subtype byte
	start, size   uint32
}

// The layouts of the products: partitions.csv in the repository of each firmware
var (
	rb02Partitions = []testPartition{{1, 2, 0x9000, 0x6000}, {0, 0, 0x10000, 0x300000}, {1, 0x81, 0x310000, 0x84000}}
	rb11Partitions = []testPartition{{0, 0, 0x10000, 0x1F0000}, {1, 2, 0x200000, 0x6000}}
)

func partitionTable(partitions []testPartition) []byte {
	var b bytes.Buffer
	for _, p := range partitions {
		b.Write([]byte{0xAA, 0x50, p.kind, p.subtype})
		binary.Write(&b, binary.LittleEndian, []uint32{p.start, p.size})
		b.Write(make([]byte, 20)) // name and flags
	}
	sum := md5.Sum(b.Bytes())
	b.Write([]byte{0xEB, 0xEB})
	b.Write(bytes.Repeat([]byte{0xFF}, 14))
	b.Write(sum[:])
	return append(b.Bytes(), bytes.Repeat([]byte{0xFF}, partitionTableSize-b.Len())...)
}

// firmwareBytes is a merged image or a flash: fill everywhere and the table in its place.
func firmwareBytes(size int, fill byte, table []byte) []byte {
	b := bytes.Repeat([]byte{fill}, size)
	copy(b[partitionTableAt:], table)
	return b
}

// Covers: RB-HLR-FWU-300
func TestFirmwareSettingsAreas(t *testing.T) {
	for name, c := range map[string]struct {
		table []byte
		want  []firmwareArea
	}{
		"RB-02":         {partitionTable(rb02Partitions), []firmwareArea{{0x9000, 0xF000}}},
		"RB-11":         {partitionTable(rb11Partitions), []firmwareArea{{0x200000, 0x206000}}},
		"two, by place": {partitionTable([]testPartition{{1, 2, 0x20000, 0x3000}, {1, 2, 0x9000, 0x1000}}), []firmwareArea{{0x9000, 0xA000}, {0x20000, 0x23000}}},
		"no settings":   {partitionTable([]testPartition{{0, 0, 0x10000, 0x300000}}), nil},
		"not a sector":  {partitionTable([]testPartition{{1, 2, 0x9100, 0x6000}}), nil},
		"no size":       {partitionTable([]testPartition{{1, 2, 0x9000, 0}}), nil},
		"on the table":  {partitionTable([]testPartition{{1, 2, 0x8000, 0x6000}}), nil},
		"empty flash":   {bytes.Repeat([]byte{0xFF}, partitionTableSize), nil},
		"cut":           {partitionTable(rb02Partitions)[:64], nil},
		"nothing":       {nil, nil},
	} {
		if got, ok := firmwareSettingsAreas(c.table); ok != (c.want != nil) || ok && !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v %v; want %+v", name, got, ok, c.want)
		}
	}
	damaged := partitionTable(rb02Partitions)
	damaged[5] = 0xA0 // another start, with the MD5 of the old one
	if got, ok := firmwareSettingsAreas(damaged); ok {
		t.Errorf("a damaged table is read as %+v", got)
	}
}

// Covers: RB-HLR-FWU-300
func TestFirmwarePieces(t *testing.T) {
	for name, c := range map[string]struct {
		size       int
		keep, want []firmwareArea
	}{
		"inside":                 {0x50000, []firmwareArea{{0x9000, 0xF000}}, []firmwareArea{{0, 0x9000}, {0xF000, 0x50000}}},
		"behind the end":         {0x50000, []firmwareArea{{0x200000, 0x206000}}, []firmwareArea{{0, 0x50000}}},
		"starts at the end":      {0x9000, []firmwareArea{{0x9000, 0xF000}}, []firmwareArea{{0, 0x9000}}},
		"the image ends in it":   {0xB000, []firmwareArea{{0x9000, 0xF000}}, []firmwareArea{{0, 0x9000}}},
		"two":                    {0x50000, []firmwareArea{{0x9000, 0xF000}, {0x20000, 0x21000}}, []firmwareArea{{0, 0x9000}, {0xF000, 0x20000}, {0x21000, 0x50000}}},
		"two, one after another": {0x50000, []firmwareArea{{0x9000, 0xA000}, {0xA000, 0xB000}}, []firmwareArea{{0, 0x9000}, {0xB000, 0x50000}}},
	} {
		if got := firmwarePieces(c.size, c.keep); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v; want %+v", name, got, c.want)
		}
	}
}

// flashSetup is firmwareSetup with an esptool that reads and writes the file flash.
func flashSetup(t *testing.T, image, device []byte) (link, flash, calls string) {
	link, _, _ = firmwareSetup(t, firmwarePackage(map[string]string{"a.bin": string(image)}), "", "")
	dir := t.TempDir()
	flash, calls = filepath.Join(dir, "flash"), filepath.Join(dir, "calls")
	os.WriteFile(flash, device, 0644)
	tool := filepath.Join(dir, "esptool")
	os.WriteFile(tool, []byte(`#!/bin/sh
shift 2
echo "$1 $2 $4" >> `+calls+`
case $1 in
read_flash) dd if=`+flash+` of="$4" bs=1024 skip=$(($2 / 1024)) count=$(($3 / 1024)) 2>/dev/null ;;
write_flash) shift
	while [ $# -gt 0 ]; do dd if="$2" of=`+flash+` bs=4096 seek=$(($1 / 4096)) conv=notrunc 2>/dev/null; shift 2; done ;;
esac
`), 0755)
	firmwarePrograms = []string{tool} // firmwareSetup puts it back
	return link, flash, calls
}

func flashInstall(t *testing.T, link string, erase bool) FirmwareStatus {
	t.Helper()
	js, _ := json.Marshal(map[string]any{"model": "RB-11", "file": "sim-1", "device": link, "manual": true, "erase": erase})
	rec := httptest.NewRecorder()
	handleFirmwareInstallPost(rec, httptest.NewRequest("POST", "/updates/remote/install", bytes.NewReader(js)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return firmwareEnd(t)
}

// The flash after the update has every byte of the image but in the settings, which are those
// of before: inside the image (RB-02) and behind its end (RB-11).
// Covers: RB-HLR-FWU-100, RB-HLR-FWU-300
func TestFirmwareInstallKeepsSettings(t *testing.T) {
	for name, c := range map[string]struct {
		partitions []testPartition
		area       firmwareArea
	}{
		"RB-02": {rb02Partitions, firmwareArea{0x9000, 0xF000}},
		"RB-11": {rb11Partitions, firmwareArea{0x200000, 0x206000}},
	} {
		table := partitionTable(c.partitions)
		image := firmwareBytes(0x40123, 'N', table) // an image does not end on a sector
		device := firmwareBytes(0x210000, 'o', table)
		copy(device[c.area.Start:c.area.End], bytes.Repeat([]byte{'S'}, c.area.End-c.area.Start))
		link, flash, _ := flashSetup(t, image, device)
		if s := flashInstall(t, link, false); s.State != "done" || s.Erase {
			t.Fatalf("%s: %+v", name, s)
		}
		want := append([]byte(nil), device...)
		copy(want, image)
		copy(want[c.area.Start:c.area.End], device[c.area.Start:c.area.End])
		if got, _ := os.ReadFile(flash); !bytes.Equal(got, want) {
			i := 0
			for i < len(got) && i < len(want) && got[i] == want[i] {
				i++
			}
			t.Errorf("%s: the flash is not the image with the settings of before, first at %#x (%d bytes, want %d)", name, i, len(got), len(want))
		}
	}
}

// When the place of the settings is not known, or changes, nothing is written before the user
// accepts that they can be lost; then the whole image is written.
// Covers: RB-HLR-FWU-300
func TestFirmwareInstallAsksBeforeErasing(t *testing.T) {
	rb02, rb11, none := partitionTable(rb02Partitions), partitionTable(rb11Partitions), []byte("no table")
	for name, c := range map[string]struct{ image, device []byte }{
		"image without a table":  {firmwareBytes(0x40000, 'N', none), firmwareBytes(0x210000, 'o', rb02)},
		"short image":            {bytes.Repeat([]byte{'N'}, 100), firmwareBytes(0x210000, 'o', rb02)},
		"device without a table": {firmwareBytes(0x40000, 'N', rb02), firmwareBytes(0x210000, 'o', none)},
		"another place":          {firmwareBytes(0x40000, 'N', rb02), firmwareBytes(0x210000, 'o', rb11)},
	} {
		link, flash, calls := flashSetup(t, c.image, c.device)
		s := flashInstall(t, link, false)
		if s.State != "failed" || !s.Erase || !strings.Contains(s.Message, "Nothing was written") {
			t.Errorf("%s: %+v", name, s)
		}
		if got, _ := os.ReadFile(flash); !bytes.Equal(got, c.device) {
			t.Errorf("%s: the flash changed before the user accepted", name)
		}
		if log, _ := os.ReadFile(calls); strings.Contains(string(log), "write_flash") {
			t.Errorf("%s: esptool ran %q", name, log)
		}
		if serialHeld(link) {
			t.Errorf("%s: the port is still held", name)
		}
		if s := flashInstall(t, link, true); s.State != "done" || s.Erase {
			t.Errorf("%s, accepted: %+v", name, s)
		}
		if got, _ := os.ReadFile(flash); !bytes.HasPrefix(got, c.image) {
			t.Errorf("%s, accepted: the image is not whole on the flash", name)
		}
	}
}

// A device that cannot be read is a failure as any other, with nothing written.
// Covers: RB-HLR-FWU-300
func TestFirmwareInstallCannotReadDevice(t *testing.T) {
	table := partitionTable(rb02Partitions)
	link, flash, _ := flashSetup(t, firmwareBytes(0x40000, 'N', table), nil)
	os.WriteFile(firmwarePrograms[0], []byte("#!/bin/sh\necho \"$3\" >> "+flash+"\nexit 2\n"), 0755)
	if s := flashInstall(t, link, false); s.State != "failed" || s.Erase || !strings.Contains(s.Message, "exit status 2") {
		t.Errorf("%+v", s)
	}
	if got, _ := os.ReadFile(flash); string(got) != "read_flash\n" {
		t.Errorf("esptool ran %q", got)
	}
}
