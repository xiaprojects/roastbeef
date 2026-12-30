package main

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The catalogue in the program loads, and one with a mistake does not.
// Covers: RB-HLR-CMD-120
func TestRbcmdCatalogueLoads(t *testing.T) {
	if _, err := loadRbcmdCatalogue(rbcmdCatalogueJSON); err != nil || rbcmdKnown == nil {
		t.Fatal(err)
	}
	const good = `{"name":"LIGHT","group":"DISPLAY","since":{"2":1},"class":"A","params":[{"name":"x","type":"int","min":0,"max":1}]}`
	load := func(entries string) error {
		_, err := loadRbcmdCatalogue([]byte(`{"groups":{"DISPLAY":1},"commands":[` + entries + `]}`))
		return err
	}
	if err := load(good); err != nil {
		t.Fatalf("the good example: %v", err)
	}
	if load(good+","+strings.Replace(good, `"2":1`, `"4":1`, 1)) != nil {
		t.Error("the same command for two products must load")
	}
	bad := map[string]string{"twice for a product": good + "," + good, "no commands": "", "not JSON": good + "x"}
	for _, c := range [][3]string{
		{"name", `"LIGHT"`, `"light"`}, {"long name", `"LIGHT"`, `"LIGHTLIGHTLIG"`}, {"class", `"A"`, `"H"`}, {"no class", `"A"`, `""`},
		{"group", `"DISPLAY"`, `"DISPLAYS"`}, {"product", `"2"`, `"3"`}, {"version", `"2":1`, `"2":0`}, {"no device", `"2":1`, ``},
		{"min above max", `"min":0`, `"min":2`}, {"type", `"int"`, `"integer"`}, {"enum with no values", `"int"`, `"enum"`},
		{"text with no pattern", `"int"`, `"text"`}, {"pattern", `"type":"int"`, `"type":"text","pattern":"("`}, {"check", `"class"`, `"check":"NONE","class"`},
	} {
		entry := strings.Replace(good, c[1], c[2], 1)
		if entry == good {
			t.Fatalf("%s: the example did not change", c[0])
		}
		bad[c[0]] = entry
	}
	for what, entries := range bad {
		if load(entries) == nil {
			t.Errorf("loaded with a wrong %s", what)
		}
	}
	// Without a catalogue nothing goes: a bad ARC would pass as an unknown command
	defer func(c *rbcmdCatalogue) { rbcmdKnown = c }(rbcmdKnown)
	rbcmdKnown = nil
	if d := rbcmdDecide(typed("LIGHT,60"), helloOf(t, helloP1), "", false); d.Status != 422 || d.Line != nil {
		t.Errorf("with no catalogue: %+v", d)
	}
	if o := rbcmdOffer(helloOf(t, helloP1), "RB-02"); len(o) != 0 {
		t.Errorf("with no catalogue: offered %v", keys(o))
	}
}

// A command is offered only if the product, the group and the protocol version include it.
// Covers: RB-HLR-CMD-120
func TestRbcmdOffer(t *testing.T) {
	for _, c := range []struct {
		what, model string
		hello       *rbdspHello
		want        string
	}{
		{"RB-02, P1 groups", "", helloOf(t, helloP1), "ARC CAGE HDG LIGHT NMEAOUT PANEL QNH QNHAUTO SCR UNITQNH UNITSPD"},
		{"rb-esp 1.7.4", "RB-11 sensor", helloOf(t, hello1_7_4), ""}, // its hello counts, not the model
		{"RB-04", "", helloOf(t, helloRB04), "EMSBAR LIGHT SCR"},
		{"RB-04 with numbers", "", helloOf(t, helloRB04n), "EMSBAR EMSNUM LIGHT SCR"},
		{"RB-11 engine", "", helloOf(t, helloEngine), "RESET,ALL TCCAL"},
		{"no hello, no model", "", nil, ""},
		{"no hello, unknown model", "RB-99", nil, ""},
		{"no hello, RB-11 engine", "RB-11 engine", nil, "RESET,ALL TCCAL"},
		{"no hello, RB-02", "RB-02", nil, ""},
	} {
		if got := strings.Join(keys(rbcmdOffer(c.hello, c.model)), " "); got != c.want {
			t.Errorf("%s: offered %q; want %q", c.what, got, c.want)
		}
	}
	sensor := keys(rbcmdOffer(helloOf(t, helloSensor), ""))
	for k, want := range map[string]bool{"MAGCAL,GROUND": true, "MAGCAL,RESET": true, "ATTRATE": true, "CALIBRATION": true, "RESET,ALL": true,
		"GPSBAUD": false, "TCCAL": false, "LIGHT": false, "OFF": false} {
		if slices.Contains(sensor, k) != want {
			t.Errorf("RB-11 sensor: %s offered %v; want %v", k, !want, want)
		}
	}
	// Product, group and version, each missing in turn
	for what, change := range map[string]func(*rbdspHello){
		"product": func(h *rbdspHello) { h.Product = 4 }, "group": func(h *rbdspHello) { h.Groups &^= 8 }, "version": func(h *rbdspHello) { h.Protocol = 0 },
	} {
		h := helloOf(t, helloP1)
		if change(h); slices.Contains(keys(rbcmdOffer(h, "")), "HDG") {
			t.Errorf("HDG offered without its %s", what)
		}
	}
	h := helloOf(t, helloP1)
	if h.Protocol = 2; !slices.Contains(keys(rbcmdOffer(h, "")), "GYROADJ") {
		t.Error("version 2 of the protocol does not bring GYROADJ")
	}
}

// The catalogue is the same table as docs/remote-commands.md of rb-platform (the copy in
// testdata/): names, groups, devices, priority, confirmation and ranges.
// Covers: RB-HLR-CMD-120, RB-HLR-CMD-040
func TestRbcmdCatalogueIsTheTable(t *testing.T) {
	doc, err := os.ReadFile("testdata/remote-commands.md")
	if err != nil {
		t.Fatal(err)
	}
	words, devices := regexp.MustCompile("`([^`]+)`"), regexp.MustCompile(`\b(\d\d)[SE]?\b`)
	span := regexp.MustCompile(`(-?\d+) to (-?\d+)$`)
	// Rows whose values the table gives in words: the other tests check them
	inWords := []string{"SCR", "SCRDEF", "ARC", "CLOCK", "MAG", "AXIS", "EMSBAR", "EMSNUM", "TCCAL", "RESET", "OFF"}
	type row struct {
		group   string
		since   int
		confirm bool
	}
	table := map[string]row{} // "<product> <key>"
	_, section, _ := strings.Cut(string(doc), "\n## Commands\n")
	section, _, _ = strings.Cut(section, "\n### ")
	rows := 0
	for _, line := range strings.Split(section, "\n") {
		f := strings.Split(line, "|")
		if len(f) != 9 || !words.MatchString(f[2]) || rbcmdKnown.Groups[strings.TrimSpace(f[1])] == 0 {
			continue
		}
		rows++
		group, values := strings.TrimSpace(f[1]), strings.TrimSpace(f[3])
		priority, products := 1, []int{} // "built" is version 1
		if p := strings.TrimSpace(f[6]); p != "built" {
			priority, _ = strconv.Atoi(strings.TrimPrefix(p, "P"))
		}
		for _, d := range devices.FindAllStringSubmatch(f[5], -1) {
			n, _ := strconv.Atoi(d[1])
			products = append(products, n)
			if n == 2 { // "02 also means 07"
				products = append(products, 7)
			}
		}
		for _, name := range words.FindAllStringSubmatch(f[2], -1) {
			listed := []string{}
			for _, v := range words.FindAllStringSubmatch(values, -1) {
				listed = append(listed, v[1])
			}
			ks := []string{name[1]}
			if name[1] == "MAGCAL" || name[1] == "MAGSWING" || name[1] == "RESET" {
				ks = nil
				for _, v := range listed {
					ks = append(ks, name[1]+","+v)
				}
			}
			for _, product := range products {
				since := priority
				if product == 11 { // "RB-11 obeys its commands from version 1"
					since = 1
				}
				for _, k := range ks {
					table[fmt.Sprintf("%d %s", product, k)] = row{group, since, strings.Contains(f[7], "yes")}
				}
				if slices.Contains(inWords, name[1]) || len(ks) != 1 || strings.Contains(ks[0], ",") {
					continue
				}
				for i := range rbcmdKnown.Commands {
					e := &rbcmdKnown.Commands[i]
					if e.Name != name[1] || e.Since[product] == 0 {
						continue
					}
					if values == "none" {
						if len(e.Params) != 0 {
							t.Errorf("%s: %d values; the table says none", name[1], len(e.Params))
						}
						continue
					}
					if len(e.Params) == 0 {
						t.Errorf("%s: no values; the table says %q", name[1], values)
					}
					for _, p := range e.Params {
						if m := span.FindStringSubmatch(values); m != nil {
							if fmt.Sprint(p.Min) != m[1] || fmt.Sprint(p.Max) != m[2] {
								t.Errorf("%s, %s: %v to %v; the table says %q", name[1], p.Name, p.Min, p.Max, values)
							}
							continue
						}
						want := listed
						if len(want) == 0 { // "0, 1", "0, 4800, ... 115200, 0 is off"
							want = regexp.MustCompile(`\d+`).FindAllString(strings.TrimSuffix(values, ", 0 is off"), -1)
						}
						if !slices.Equal(p.Values, want) {
							t.Errorf("%s, %s: %v; the table says %q", name[1], p.Name, p.Values, values)
						}
					}
				}
			}
		}
	}
	if rows < 40 {
		t.Fatalf("only %d rows read: the format of the table changed", rows)
	}
	known := map[string]row{}
	for i := range rbcmdKnown.Commands {
		e := &rbcmdKnown.Commands[i]
		for product, since := range e.Since {
			known[fmt.Sprintf("%d %s", product, e.key())] = row{e.Group, since, e.Confirm || e.Class != "A" && e.Class != "G"}
		}
	}
	for k, want := range table {
		if got, ok := known[k]; !ok || got != want {
			t.Errorf("%s: %+v (%v); the table says %+v", k, got, ok, want)
		}
	}
	for k := range known {
		if _, ok := table[k]; !ok {
			t.Errorf("%s is not in the table", k)
		}
	}
	// The groups: "| `1` | DISPLAY | `80` | PITOT |"
	groups := map[string]uint32{}
	for _, m := range regexp.MustCompile("`([0-9A-F]+)` \\| ([A-Z]+) \\|").FindAllStringSubmatch(string(doc), -1) {
		bit, _ := strconv.ParseUint(m[1], 16, 32)
		groups[m[2]] = uint32(bit)
	}
	if !maps.Equal(groups, rbcmdKnown.Groups) {
		t.Errorf("groups %v; the document says %v", rbcmdKnown.Groups, groups)
	}
}

// Every example line of the document is accepted for its device, with the same checksum.
// Covers: RB-HLR-CMD-030
func TestRbcmdExamplesOfTheTable(t *testing.T) {
	doc, err := os.ReadFile("testdata/remote-commands.md")
	if err != nil {
		t.Fatal(err)
	}
	examples := regexp.MustCompile(`\$RBCMD,[^*`+"`"+`]+\*[0-9A-F]{2}`).FindAllString(string(doc), -1)
	if len(examples) < 10 {
		t.Fatalf("only %d examples found", len(examples))
	}
	for _, line := range append(examples, "$RBCMD,LIGHT,60*02") {
		if d := rbcmdDecide(typed(line), helloOf(t, helloRB04n), "", false); d.Status != 200 || string(d.Line) != line+"\r\n" || d.Class == rbcmdCustom {
			t.Errorf("%s: %+v", line, d)
		}
	}
}
