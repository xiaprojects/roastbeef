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

	rbcmd_catalogue.go: the commands RB-01 knows ($RBCMD, RBP-008), as data in
	rbcmd_catalogue.json: which device obeys them, their values, and what can go wrong.
	A new command is one more entry there, and needs nothing here. The table for people is
	docs/remote-commands.md of rb-platform; a copy is in testdata/, and a test compares the two.
	Pure: no port, no HTTP, no clock, no settings. It sends nothing.
*/

package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed rbcmd_catalogue.json
var rbcmdCatalogueJSON []byte

// rbcmdParam is one value of a command. Type: int, number (at most Decimals decimals), enum
// (one of Values), text (Pattern, at most Max characters) or serial (the serial number of the
// device, typed by the pilot).
type rbcmdParam struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Min      float64  `json:"min"`
	Max      float64  `json:"max"`
	Decimals int      `json:"decimals"`
	Values   []string `json:"values"`
	Pattern  string   `json:"pattern"`
	pattern  *regexp.Regexp
}

// rbcmdEntry is one listed command.
type rbcmdEntry struct {
	Name    string       `json:"name"`
	Fixed   []string     `json:"fixed"` // the first values, when they make a command of their own: MAGCAL,RESET
	Group   string       `json:"group"`
	Since   map[int]int  `json:"since"` // product line: the protocol version from which it obeys
	Class   string       `json:"class"` // A to G, docs/tech-debt/rbcmd-commands.md section 2
	Params  []rbcmdParam `json:"params"`
	Check   string       `json:"check"`   // the limits between the values, rbcmdChecks. Never sent unchecked
	Confirm bool         `json:"confirm"` // ask the pilot although the class does not
	Warning string       `json:"warning"` // what can go wrong; "" = the text of the class
	Help    string       `json:"help"`
}

// key names the entry: the command and its fixed values.
func (e rbcmdEntry) key() string {
	return strings.Join(append([]string{e.Name}, e.Fixed...), ",")
}

type rbcmdModel struct {
	Id      string `json:"id"`
	Product int    `json:"product"`
	Groups  string `json:"groups"` // hexadecimal, as field 16 of the hello
}

type rbcmdCatalogue struct {
	Groups   map[string]uint32 `json:"groups"`
	Models   []rbcmdModel      `json:"models"`
	Commands []rbcmdEntry      `json:"commands"`
}

// rbcmdKnown is the catalogue, nil if it cannot be used: then nothing is sent or offered.
var rbcmdKnown = func() *rbcmdCatalogue {
	c, err := loadRbcmdCatalogue(rbcmdCatalogueJSON)
	if err != nil {
		log.Printf("rbcmd: no commands, the catalogue is wrong: %s", err)
	}
	return c
}()

var (
	rbcmdNamePattern   = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,11}$`)
	rbcmdNumberPattern = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
	rbcmdProducts      = []int{2, 4, 5, 7, 9, 11}
)

// rbcmdNumberMax is the longest number a device reads (rb-esp, RB-11).
const rbcmdNumberMax = 12

func loadRbcmdCatalogue(data []byte) (*rbcmdCatalogue, error) {
	c := &rbcmdCatalogue{}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, err
	}
	for _, m := range c.Models {
		if _, err := strconv.ParseUint(m.Groups, 16, 32); err != nil || !slices.Contains(rbcmdProducts, m.Product) {
			return nil, fmt.Errorf("model %q: wrong product or groups", m.Id)
		}
	}
	seen := map[string]bool{}
	for i := range c.Commands {
		e := &c.Commands[i]
		if err := e.prepare(c.Groups); err != nil {
			return nil, fmt.Errorf("%s: %w", e.key(), err)
		}
		for product := range e.Since {
			k := fmt.Sprintf("%d %s", product, e.key())
			if seen[k] {
				return nil, fmt.Errorf("%s: twice for product %d", e.key(), product)
			}
			seen[k] = true
		}
	}
	if len(c.Commands) == 0 {
		return nil, fmt.Errorf("no commands")
	}
	return c, nil
}

// prepare checks an entry and compiles its patterns.
func (e *rbcmdEntry) prepare(groups map[string]uint32) error {
	if !rbcmdNamePattern.MatchString(e.Name) {
		return fmt.Errorf("not a command name")
	}
	if len(e.Class) != 1 || !strings.Contains("ABCDEFG", e.Class) {
		return fmt.Errorf("class %q", e.Class)
	}
	if groups[e.Group] == 0 {
		return fmt.Errorf("group %q", e.Group)
	}
	if len(e.Since) == 0 {
		return fmt.Errorf("no device")
	}
	for product, version := range e.Since {
		if !slices.Contains(rbcmdProducts, product) || version < 1 {
			return fmt.Errorf("product %d, version %d", product, version)
		}
	}
	if e.Check != "" && rbcmdChecks[e.Check] == nil {
		return fmt.Errorf("check %q", e.Check)
	}
	for i := range e.Params {
		p := &e.Params[i]
		switch p.Type {
		case "int", "number":
			if p.Min > p.Max {
				return fmt.Errorf("%s: min above max", p.Name)
			}
		case "enum":
			if len(p.Values) == 0 {
				return fmt.Errorf("%s: no values", p.Name)
			}
		case "text":
			re, err := regexp.Compile(p.Pattern)
			if err != nil || p.Pattern == "" || p.Max < 1 {
				return fmt.Errorf("%s: pattern %q, max %v", p.Name, p.Pattern, p.Max)
			}
			p.pattern = re
		case "serial":
		default:
			return fmt.Errorf("%s: type %q", p.Name, p.Type)
		}
	}
	return nil
}

// refuse says why a value is not valid, "" if it is. serial: that of the device, "" = not known.
func (p *rbcmdParam) refuse(v, serial string) string {
	switch p.Type {
	case "int", "number":
		decimals := 0
		if p.Type == "number" {
			decimals = p.Decimals
		}
		if len(v) > rbcmdNumberMax || !rbcmdNumberPattern.MatchString(v) {
			return p.Name + " must be a number"
		}
		if _, after, _ := strings.Cut(v, "."); len(after) > decimals {
			if decimals == 0 {
				return p.Name + " must be a whole number"
			}
			return fmt.Sprintf("%s: at most %d decimals", p.Name, decimals)
		}
		if f, err := strconv.ParseFloat(v, 64); err != nil || f < p.Min || f > p.Max {
			return fmt.Sprintf("%s must be from %v to %v", p.Name, p.Min, p.Max)
		}
	case "enum":
		if !slices.Contains(p.Values, v) {
			return fmt.Sprintf("%s must be one of: %s", p.Name, strings.Join(p.Values, " "))
		}
	case "text":
		if len(v) > int(p.Max) || !p.pattern.MatchString(v) {
			return p.Name + " is not written as the device needs it"
		}
	case "serial":
		if v == "" || rbdspText(v) != v {
			return "type the serial number of the device"
		}
		if serial != "" && v != serial {
			return "this is not the serial number of the device on this port"
		}
	}
	return ""
}

// refuse says why values, those after the name, are not valid for the entry, "" if they are.
func (e *rbcmdEntry) refuse(values []string, serial string) string {
	values = values[len(e.Fixed):]
	if len(values) != len(e.Params) {
		return fmt.Sprintf("%s takes %d values, not %d", e.key(), len(e.Params), len(values))
	}
	for i := range e.Params {
		if why := e.Params[i].refuse(values[i], serial); why != "" {
			return why
		}
	}
	if check := rbcmdChecks[e.Check]; check != nil {
		return check(values)
	}
	return ""
}

// rbcmdChecks is the limits between the values of a command: docs/remote-commands.md of
// rb-platform. Each value has passed its own check.
var rbcmdChecks = map[string]func([]string) string{
	// A dial that breaks these can stop an RB-02 at each start.
	"ARC": func(s []string) string {
		v := rbcmdNumbers(s)
		switch {
		case v[1]-v[0] < 30:
			return "the dial must end at least 30 degrees after its start"
		case v[3]-v[2] < 20:
			return "the end speed must be at least 20 above the start speed"
		case !slices.IsSorted(v[4:]):
			return "the colours must be in this order: white, green, yellow, red"
		case v[5] < 15:
			return "green must be at least 15 degrees"
		}
		return ""
	},
	"EMSBAR": func(s []string) string {
		v, limit := rbcmdNumbers(s[1:]), 400.0
		if s[0] == "EGT" {
			limit = 1000
		}
		switch {
		case v[1] > limit:
			return fmt.Sprintf("the top of the %s scale must be %v or less", s[0], limit)
		case v[1]-v[0] < 40:
			return "the top must be at least 40 above the bottom"
		case v[0] > v[2] || v[2] > v[3] || v[3] > v[4] || v[4] > v[1]:
			return "the values must be in this order: bottom, green, yellow, red, top"
		}
		return ""
	},
	"EMSNUM": func(s []string) string {
		r := map[string][2]float64{"OILT": {-50, 200}, "OILP": {0, 255}, "RPM": {0, 9999}, "MAP": {0, 255}, "VOLT": {0, 40}}[s[0]]
		for _, t := range s[1:] {
			if s[0] == "VOLT" && !strings.Contains(t, ".") {
				return "write VOLT with one decimal, as 12.0"
			}
			if s[0] != "VOLT" && strings.Contains(t, ".") {
				return s[0] + " takes whole numbers"
			}
		}
		v := rbcmdNumbers(s[1:])
		switch {
		case !slices.IsSorted(v):
			return "the limits must be in this order: low red, low yellow, high yellow, high red"
		case v[0] < r[0] || v[3] > r[1]:
			return fmt.Sprintf("%s must be from %v to %v", s[0], r[0], r[1])
		}
		return ""
	},
}

func rbcmdNumbers(s []string) []float64 {
	v := make([]float64, len(s))
	for i := range s {
		v[i], _ = strconv.ParseFloat(s[i], 64)
	}
	return v
}

// matching is the entries for a command: those of the product, or of every device when the
// product has none or is not known (0). With several fixed values, the most that match. listed:
// the name is in the catalogue, with whatever values.
func (c *rbcmdCatalogue) matching(product int, name string, values []string) (found []*rbcmdEntry, listed bool) {
	var other []*rbcmdEntry
	best := func(list []*rbcmdEntry, e *rbcmdEntry) []*rbcmdEntry {
		if len(list) == 0 || len(e.Fixed) > len(list[0].Fixed) {
			return []*rbcmdEntry{e}
		}
		if len(e.Fixed) == len(list[0].Fixed) {
			return append(list, e)
		}
		return list
	}
	for i := range c.Commands {
		e := &c.Commands[i]
		if e.Name != name {
			continue
		}
		listed = true
		if len(values) < len(e.Fixed) || !slices.Equal(values[:len(e.Fixed)], e.Fixed) {
			continue
		}
		if e.Since[product] > 0 {
			found = best(found, e)
		} else {
			other = best(other, e)
		}
	}
	if len(found) == 0 {
		found = other
	}
	return found, listed
}

// rbcmdDevice is what a device obeys: from its hello, or from the model the user set.
// product 0: not known.
func rbcmdDevice(hello *rbdspHello, model string) (product, version int, groups uint32) {
	if hello != nil {
		return hello.Product, hello.Protocol, hello.Groups
	}
	if rbcmdKnown != nil {
		for _, m := range rbcmdKnown.Models {
			if m.Id == model {
				g, _ := strconv.ParseUint(m.Groups, 16, 32)
				return m.Product, 1, uint32(g)
			}
		}
	}
	return 0, 0, 0
}

// offeredTo: the product, the command group and the protocol version of the device include it.
func (e *rbcmdEntry) offeredTo(product, version int, groups uint32) bool {
	since := e.Since[product]
	return since > 0 && version >= since && groups&rbcmdKnown.Groups[e.Group] != 0
}

// rbcmdOffer is the listed commands to show for a device. hello nil: not available, then the
// model the user set counts, or nothing.
//
// Requirement: RB-HLR-CMD-120
func rbcmdOffer(hello *rbdspHello, model string) []rbcmdEntry {
	offer := []rbcmdEntry{}
	if rbcmdKnown == nil {
		return offer
	}
	product, version, groups := rbcmdDevice(hello, model)
	for i := range rbcmdKnown.Commands {
		if e := &rbcmdKnown.Commands[i]; e.offeredTo(product, version, groups) {
			offer = append(offer, *e)
		}
	}
	return offer
}
