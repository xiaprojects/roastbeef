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

	firmwarematch.go: which firmware packages of RB-Cloud fit a device connected by USB, from
	the $RBDSP hello of the device and the name of the package. Only names and numbers are
	compared, not the content. Nothing is installed here: the user asks for it (firmware.go).
	Requirement of all repositories: RBP-010 in rb-platform.
*/

package main

import (
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// firmwareModels are the products RB-01 updates over USB, each a folder of RB-Cloud.
var firmwareModels = []string{"RB-02", "RB-04", "RB-05", "RB-07", "RB-09", "RB-11"}

var (
	firmwareVersionPattern = regexp.MustCompile(`^([0-9])\.([0-9])\.([0-9])$`)
	firmwarePackagePattern = regexp.MustCompile(`^(.+)-([0-9]{1,9})-([0-9]{8})(\.tgz)?$`)
)

// firmwareVersionNumber is the number of a version N.N.N with each part from 0 to 9: 1.7.4 is
// 174. Any other version, as 1.10.0 or 1.7.4-3-gabc1234, has none.
//
// Requirement: RB-HLR-FWU-560
func firmwareVersionNumber(version string) (int, bool) {
	p := firmwareVersionPattern.FindStringSubmatch(version)
	if p == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(p[1] + p[2] + p[3])
	return n, true
}

// firmwareModel is the folder of RB-Cloud for an image, from the start of its name and not from
// the product number of the hello, which differs in some builds. "" for another product.
func firmwareModel(image string) string {
	for _, model := range firmwareModels {
		if strings.HasPrefix(image, model+"-") {
			return model
		}
	}
	return ""
}

// firmwarePackageName reads <image name>-<number>-<YYYYMMDD>, with or without .tgz. The image name
// has '-' in it, so the number and the date are taken from the end. The older RB-11 packages have
// no RB-11- in the name.
//
// Requirement: RB-HLR-FWU-580
func firmwarePackageName(model, file string) (image string, number int, ok bool) {
	p := firmwarePackagePattern.FindStringSubmatch(file)
	if p == nil {
		return "", 0, false
	}
	image = p[1]
	if model == "RB-11" && !strings.HasPrefix(image, "RB-11-") {
		image = "RB-11-" + image
	}
	number, _ = strconv.Atoi(p[2])
	return image, number, true
}

// firmwareMatches is whether the package is for the image the device runs, and newer. The
// identity must come from the hello: the start texts of an older RB-11 are sent once, so they
// can be of a device that is no longer there.
//
// Requirement: RB-HLR-FWU-600
func firmwareMatches(d serialDevice, model, file string) bool {
	have, numbered := firmwareVersionNumber(d.Version)
	image, number, named := firmwarePackageName(model, file)
	return d.Available && d.Source != "boot" && d.Image != "" && numbered && named && image == d.Image && number > have
}

// firmwareOffer is one entry of GET /updates/remote/matches: a device and the packages that match
// it, the newest first, or why there is none.
type firmwareOffer struct {
	Device   string       `json:"device"`
	Image    string       `json:"image"`
	Version  string       `json:"version"`
	Model    string       `json:"model"`
	Packages []UpdateInfo `json:"packages"`
	Reason   string       `json:"reason"` // "" with packages
}

// firmwareOffers is what AUTO shows for each device. list gives the packages of a model.
//
// Requirement: RB-HLR-FWU-720
func firmwareOffers(devices []serialDevice, list func(model string) ([]UpdateInfo, error)) []firmwareOffer {
	type answer struct {
		updates []UpdateInfo
		err     error
	}
	asked := map[string]answer{} // two devices of a model: one question
	offers := make([]firmwareOffer, 0, len(devices))
	for _, d := range devices {
		o := firmwareOffer{Device: d.Device, Image: d.Image, Version: d.Version, Model: firmwareModel(d.Image), Packages: []UpdateInfo{}}
		_, numbered := firmwareVersionNumber(d.Version)
		switch {
		case !d.Available || d.Source == "boot":
			o.Reason = "The device does not say what it is."
		case d.Image == "":
			o.Reason = "The device does not say which firmware it has."
		case o.Model == "":
			o.Reason = "RB-01 has no updates for this product."
		case !numbered:
			o.Reason = "The version of the device cannot be compared."
		default:
			a, done := asked[o.Model]
			if !done {
				a.updates, a.err = list(o.Model)
				if a.err != nil {
					log.Printf("Firmware: no list of %s packages: %s\n", o.Model, firmwareError(a.err))
				}
				asked[o.Model] = a
			}
			for _, u := range a.updates {
				if firmwareMatches(d, o.Model, u.File) {
					o.Packages = append(o.Packages, u)
				}
			}
			number := func(i int) int { _, n, _ := firmwarePackageName(o.Model, o.Packages[i].File); return n }
			sort.SliceStable(o.Packages, func(i, j int) bool { return number(i) > number(j) })
			if a.err != nil {
				o.Reason = "No list from RB-Cloud. An internet connection is needed."
			} else if len(o.Packages) == 0 {
				o.Reason = "No newer firmware."
			}
		}
		offers = append(offers, o)
	}
	return offers
}

// handleFirmwareMatchesGet is GET /updates/remote/matches.
func handleFirmwareMatchesGet(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	js, err := json.Marshal(firmwareOffers(serialDevices(stratuxClock.Time), ota.FetchAvailableUpdates))
	if err != nil {
		log.Printf("GET /updates/remote/matches: %s\n", err.Error())
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Write(js)
}
