/*
	This file is part of RB.

	Copyright (C) 2026 XIAPROJECTS SRL

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.

	firmwaresettings.go: an update that keeps the settings and the compass calibration of the
	device. They are in the "nvs" partitions of its flash. An RB-02 image goes over them, an
	RB-11 image ends before them. Requirement of all repositories: RBP-010-30 in rb-platform.
*/

package main

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

const (
	partitionTableAt   = 0x8000 // in the flash and in an image, for every RB device
	partitionTableSize = 0xC00
	partitionEntrySize = 32
	flashSector        = 0x1000 // the smallest part of the flash that can be erased
)

// errFirmwareSettings: nothing was written, the user decides.
var errFirmwareSettings = errors.New("RB-01 cannot tell where the device keeps its settings. Nothing was written")

// firmwareArea is a part of the flash.
type firmwareArea struct{ Start, End int }

// firmwareSettingsAreas are the nvs partitions of a partition table of ESP-IDF, by address.
// ok is false when the table is missing or damaged, or has no such partition.
func firmwareSettingsAreas(table []byte) (areas []firmwareArea, ok bool) {
	for at := 0; at+partitionEntrySize <= len(table); at += partitionEntrySize {
		entry := table[at : at+partitionEntrySize]
		switch {
		case entry[0] == 0xAA && entry[1] == 0x50:
			if entry[2] != 0x01 || entry[3] != 0x02 { // type data, subtype nvs
				continue
			}
			start, size := int(binary.LittleEndian.Uint32(entry[4:])), int(binary.LittleEndian.Uint32(entry[8:]))
			if size == 0 || start%flashSector != 0 || size%flashSector != 0 || start < partitionTableAt+flashSector {
				return nil, false
			}
			areas = append(areas, firmwareArea{start, start + size})
		case entry[0] == 0xEB && entry[1] == 0xEB: // the MD5 of the entries before it, the last one
			sum := md5.Sum(table[:at])
			if !bytes.Equal(entry[16:], sum[:]) {
				return nil, false
			}
			slices.SortFunc(areas, func(a, b firmwareArea) int { return a.Start - b.Start })
			return areas, len(areas) > 0
		default:
			return nil, false
		}
	}
	return nil, false
}

// firmwarePieces are the parts of an image of this size to write, without the areas to keep.
func firmwarePieces(size int, keep []firmwareArea) (pieces []firmwareArea) {
	at := 0
	for _, area := range keep {
		if area.Start >= size {
			break
		}
		if area.Start > at {
			pieces = append(pieces, firmwareArea{at, area.Start})
		}
		at = max(at, area.End)
	}
	if at < size {
		pieces = append(pieces, firmwareArea{at, size})
	}
	return pieces
}

// writeFirmware writes the image and returns esptool's output. The settings are kept when the
// device has them now where the new firmware looks for them. Otherwise nothing is written and
// the error is errFirmwareSettings, unless erase: then the whole image goes to 0x0.
//
// Requirement: RB-HLR-FWU-100, RB-HLR-FWU-300
func writeFirmware(port, path string, erase bool) (string, error) {
	if erase {
		setFirmwareStep("writing")
		return runEsptool(port, "write_flash", "0x0", path)
	}
	image, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if len(image) < partitionTableAt+partitionTableSize {
		return "", errFirmwareSettings
	}
	want, ok := firmwareSettingsAreas(image[partitionTableAt : partitionTableAt+partitionTableSize])
	if !ok {
		return "", errFirmwareSettings
	}
	setFirmwareStep("looking for the settings")
	tablePath := filepath.Join(filepath.Dir(path), "table.bin")
	out, err := runEsptool(port, "read_flash", fmt.Sprintf("%#x", partitionTableAt), fmt.Sprintf("%#x", partitionTableSize), tablePath)
	if err != nil {
		return out, err
	}
	table, err := os.ReadFile(tablePath)
	if err != nil {
		return out, err
	}
	if have, ok := firmwareSettingsAreas(table); !ok || !slices.Equal(have, want) {
		return out, errFirmwareSettings
	}
	args := []string{"write_flash"}
	for i, piece := range firmwarePieces(len(image), want) {
		piecePath := filepath.Join(filepath.Dir(path), fmt.Sprintf("piece%d.bin", i))
		if err := os.WriteFile(piecePath, image[piece.Start:piece.End], 0600); err != nil {
			return out, err
		}
		args = append(args, fmt.Sprintf("%#x", piece.Start), piecePath)
	}
	setFirmwareStep("writing")
	return runEsptool(port, args...)
}
