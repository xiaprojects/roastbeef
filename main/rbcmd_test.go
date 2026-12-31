package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// The devices of the tests, by their hello (rb-platform docs/rbp-008/interfaces.md, A).
func helloOf(t *testing.T, line string) *rbdspHello {
	t.Helper()
	body, ok := validateNMEAChecksum(line)
	if !ok {
		t.Fatalf("checksum of %q", line)
	}
	h, ok := parseRBDSP(strings.Split(body, ","))
	if !ok {
		t.Fatalf("no hello: %q", line)
	}
	return &h
}

const (
	hello1_7_4  = "$RBDSP,2,28,1.7.4,TMI,F412FA9C1E20,0,0,3600,1,12.31,ATT,7,183420,29812*26"
	helloP1     = "$RBDSP,2,28,1.7.5,TMIAGU,F412FA9C1E20,0,0,3600,1,12.31,ATT,7,183420,29812,1,21F,esp32s3,RB-02-TOUCH-30hz-USB-2.8-20MHz*7C"
	helloSensor = "$RBDSP,11,,1.0,,A1B2C3D4E5F6,,,120,1,,,,,,1,2AF0,esp32c3,RB-11-C3-GY91-GNSS-USB*6F"
	helloEngine = "$RBDSP,11,,1.0,,A1B2C3D4E5F7,,,120,1,,,,,,1,3000,esp32c3,RB-11-C3-EMS-K9*37"
	helloRB04   = "$RBDSP,4,28,1.7.5,TUE,F412FA9C1E21,0,0,3600,1,12.31,EMS,0,183420,29812,1,1001,esp32s3,RB-04-TOUCH-30hz-EMS-USB-2.8-20MHz*14"
	helloRB04n  = "$RBDSP,4,28,1.7.6,TUE,F412FA9C1E21,0,0,3600,1,12.31,EMS,0,183420,29812,1,5001,esp32s3,RB-04-TOUCH-30hz-EMS-USB-2.8-20MHz*13"
)

// typed is a free line from the RB-01 screen, confirmed by the pilot.
func typed(line string) rbcmdRequest {
	return rbcmdRequest{Line: line, Confirmed: true, Local: true}
}

// Every way to write a command gives the same line, with a new checksum and CR LF.
// Covers: RB-HLR-CMD-030
func TestRbcmdLine(t *testing.T) {
	const want = "$RBCMD,LIGHT,60*02\r\n"
	h := helloOf(t, helloP1)
	for _, req := range []rbcmdRequest{
		typed("LIGHT,60"), typed("$RBCMD,LIGHT,60"), typed("$RBCMD,LIGHT,60*00"), typed("$RBCMD,LIGHT,60*02"), typed("LIGHT,60*ff"), typed("  LIGHT,60 "),
		{Name: "LIGHT", Values: []string{"60"}, Local: true},
	} {
		if d := rbcmdDecide(req, h, "", false); d.Status != 200 || string(d.Line) != want || d.Class != "A" || d.Reason != "" {
			t.Errorf("%+v: %+v; want %q", req, d, want)
		}
	}
}

// What is no command is refused, whoever asks, confirmed or sent unchecked.
// Covers: RB-HLR-CMD-030
func TestRbcmdLineRefused(t *testing.T) {
	h := helloOf(t, helloP1)
	long := func(n int) string { return "NEW," + strings.Repeat("1", n-len("$RBCMD,NEW,*hh\r\n")) }
	bad := []string{"", " ", "light,60", "Light,60", ",60", "1LIGHT", "LIGHTLIGHTLIG", "LIGHT 60", "$PFLAC,R,ID", "$RBATT,1", "$RBCMD", "$RBCMD,",
		"LIGHT,60\r\n", "LIGHT,60\n$RBCMD,CAGE", "$RBCMD,LIGHT,60$RBCMD,CAGE", "$RBCMD,LIGHT,60*02$RBCMD,CAGE*00", "LIGHT,60*0", "LIGHT,6\x000",
		"LIGHT,60\x7f", "LIGHT,6\u00e9", long(83)}
	for _, c := range `$*!\^~` {
		bad = append(bad, "NEW,1"+string(c)+"2")
	}
	for _, line := range bad {
		for _, raw := range []bool{false, true} {
			req := typed(line)
			req.Raw = raw
			if d := rbcmdDecide(req, h, "", true); d.Status != 422 || d.Line != nil || d.Reason == "" {
				t.Errorf("%q raw %v: %+v; want 422 with a reason", line, raw, d)
			}
		}
	}
	if d := rbcmdDecide(typed(long(82)), h, "", false); d.Status != 200 || len(d.Line) != 82 {
		t.Errorf("82 characters: %+v", d)
	}
	for _, req := range []rbcmdRequest{
		{Line: "LIGHT,60", Name: "LIGHT", Local: true}, {Line: "LIGHT,60", Values: []string{"60"}, Local: true},
		{Name: "LIGHT", Values: []string{"60*02"}, Local: true}, {Name: "LIGHT", Values: []string{"60\r\n"}, Local: true},
		{Name: "LIGHT", Values: []string{"60,1"}, Local: true}, {Name: "$RBCMD", Values: []string{"LIGHT", "60"}, Local: true},
	} {
		if d := rbcmdDecide(req, h, "", false); d.Status != 422 || d.Line != nil {
			t.Errorf("%+v: %+v; want 422", req, d)
		}
	}
}

// Class, origin and confirmation, one table. A refusal carries no line.
// Covers: RB-HLR-CMD-040, RB-HLR-CMD-050, RB-HLR-CMD-070
func TestRbcmdGate(t *testing.T) {
	h := helloOf(t, helloSensor)
	h.Groups, h.Protocol = 0xFFFF, 9
	display := helloOf(t, helloP1)
	display.Groups, display.Protocol = 0xFFFF, 9
	for _, c := range []struct {
		hello             *rbdspHello
		line, class       string
		screen, asked     int // from the screen: not confirmed, confirmed
		network, netAsked int // from the network when it is allowed
	}{
		{display, "LIGHT,60", "A", 200, 200, 200, 200},
		{display, "QNH,1013.25", "B", 409, 200, 409, 200},
		{display, "PANEL,1.5,-2,0", "C", 409, 200, 409, 200},
		{display, "CAGE", "D", 409, 200, 409, 200},
		{display, "NMEAOUT,0", "E", 409, 200, 409, 200},
		{display, "RESET,ALL,F412FA9C1E20", "F", 409, 200, 403, 403},
		{display, "OFF,F412FA9C1E20", "F", 409, 200, 403, 403},
		{h, "CALIBRATION", "G", 200, 200, 200, 200},
		{display, "CLOCK,20301231,235959", "A", 409, 200, 409, 200},
		{display, "GYROADJ,359", "A", 409, 200, 409, 200},
		{display, "ARC,0,330,40,200,60,75,240,300", "A", 409, 200, 409, 200},
		{display, "NEWNAME,1", "CUSTOM", 409, 200, 409, 200},
		{h, "LIGHT,60", "A", 409, 200, 409, 200}, // not offered by this device
		{nil, "LIGHT,60", "A", 409, 200, 409, 200},
	} {
		for _, local := range []bool{true, false} {
			for _, allowed := range []bool{false, true} {
				for _, confirmed := range []bool{false, true} {
					want := []int{c.screen, c.asked}
					if !local && allowed {
						want = []int{c.network, c.netAsked}
					} else if !local {
						want = []int{403, 403}
					}
					status := want[0]
					if confirmed {
						status = want[1]
					}
					d := rbcmdDecide(rbcmdRequest{Line: c.line, Confirmed: confirmed, Local: local}, c.hello, "", allowed)
					if d.Status != status || d.Class != c.class || (d.Line != nil) != (status == 200) || (d.Reason == "") != (status == 200) {
						t.Errorf("%s, screen %v, network allowed %v, confirmed %v: %+v; want class %s, %d", c.line, local, allowed, confirmed, d, c.class, status)
					}
					if d.Status == 409 && (!strings.Contains(d.Reason, "$RBCMD,"+c.line+"*") || len(d.Reason) < len(c.line)+50) {
						t.Errorf("%s: the question %q does not name the line and what can go wrong", c.line, d.Reason)
					}
				}
			}
		}
	}
	// With values RB-01 does not know they are CUSTOM, and still not for the network
	for _, line := range []string{"RESET,NVS", "RESET", "OFF,1", "OFF"} {
		req := rbcmdRequest{Line: line, Raw: true, Confirmed: true}
		if d := rbcmdDecide(req, display, "", true); d.Status != 403 || d.Line != nil {
			t.Errorf("%s from the network: %+v; want 403", line, d)
		}
	}
}

// Each kind of value: the lowest, the highest, one outside each, decimals, empty.
// Covers: RB-HLR-CMD-030, RB-HLR-CMD-070
func TestRbcmdValues(t *testing.T) {
	display, sensor, engine := helloOf(t, helloP1), helloOf(t, helloSensor), helloOf(t, helloEngine)
	const cal = "CALIBRATION=-3.70;24.40;-20.70;33.10;30.80;34.50;0"
	for _, c := range []struct {
		hello     *rbdspHello
		good, bad string // separated by spaces
	}{
		{display, "LIGHT,0 LIGHT,100", "LIGHT,-1 LIGHT,101 LIGHT,50.0 LIGHT, LIGHT LIGHT,5,5 LIGHT,+5 LIGHT,1e1 LIGHT,0000000000001"},
		{display, "QNH,850 QNH,1100 QNH,1013.25", "QNH,849.99 QNH,1100.01 QNH,1013.255 QNH,1013. QNH,.5 QNH, QNH,NaN"},
		{display, "HDG,MAG HDG,GYR", "HDG,mag HDG,GPS HDG,"},
		{display, "SCR,ATT", "SCR,AT SCR,ATTI SCR,att SCR,"},
		{display, "PANEL,-64,64,0 PANEL,1.25,0,0", "PANEL,-64.01,0,0 PANEL,0,0 PANEL,0,0,0,0"},
		{sensor, "PANEL,-64,64,0", "PANEL,1.5,0,0"}, // RB-11 takes whole degrees only
		{display, "RESET,ALL,F412FA9C1E20", "RESET,ALL,F412FA9C1E21 RESET,ALL, RESET,ALL RESET,F412FA9C1E20"},
		{nil, "RESET,ALL,ABC PANEL,1.5,0,0", "RESET,ALL,A;B RESET,ALL,"},
		{display, "MAGCAL,GROUND MAGCAL,RESET", "MAGCAL,ground MAGCAL MAGCAL, MAGCAL,GROUND,1"},
		{sensor, "MAG," + cal, "MAG,CALIBRATION= MAG," + cal + ";1 MAG,1;2;3"},
		{sensor, "AXIS,CALIBRATION=1;2;3;2;1;-3;0.00;0.00", "AXIS," + cal},
		{sensor, "GPSBAUD,0 GPSBAUD,115200", "GPSBAUD,57600"},
		{engine, "TCCAL,EGT1,0.93,0 TCCAL,OAT,1.5,-100", "TCCAL,EGT5,1,0 TCCAL,EGT1,0.49,0 TCCAL,EGT1,1,100.1"},
		{display, "CLOCK,20270111,093000", "CLOCK,20271311,093000 CLOCK,20270111,240000"},
	} {
		for _, line := range strings.Fields(c.good) {
			if d := rbcmdDecide(typed(line), c.hello, "", false); d.Status != 200 || d.Class == rbcmdCustom {
				t.Errorf("%s: %+v; want it sent as a listed command", line, d)
			}
		}
		for _, line := range strings.Fields(c.bad) {
			d := rbcmdDecide(typed(line), c.hello, "", false)
			if d.Status != 422 || d.Line != nil || d.Reason == "" {
				t.Errorf("%s: %+v; want 422 with the limit", line, d)
			}
			// Unchecked it goes, as a line RB-01 does not know, and after a question that says why
			raw := rbcmdRequest{Line: line, Raw: true, Local: true}
			if q := rbcmdDecide(raw, c.hello, "", false); q.Status != 409 || q.Class != rbcmdCustom || !strings.Contains(q.Reason, strings.TrimSuffix(d.Reason, ".")) {
				t.Errorf("%s unchecked: %+v; want the question, with %q", line, q, d.Reason)
			}
			raw.Confirmed = true
			if s := rbcmdDecide(raw, c.hello, "", false); s.Status != 200 || s.Class != rbcmdCustom {
				t.Errorf("%s unchecked and confirmed: %+v; want it sent", line, s)
			}
		}
	}
	if d := rbcmdDecide(typed("LIGHT,101"), display, "", false); !strings.Contains(d.Reason, "100") {
		t.Errorf("the reason does not say the limit: %q", d.Reason)
	}
}

// The limits between the values: each on both sides. Never sent unchecked, whatever the
// device, also as a free line.
// Covers: RB-HLR-CMD-030, RB-HLR-CMD-070
func TestRbcmdLimitsBetweenValues(t *testing.T) {
	good := `ARC,0,30,0,20,0,15,15,15 ARC,0,360,0,400,360,360,360,360 ARC,30,330,40,200,60,75,240,300
		EMSBAR,CHT,0,40,0,0,0 EMSBAR,CHT,360,400,360,360,400 EMSBAR,EGT,0,1000,0,1000,1000 EMSBAR,CHT,40,280,65,224,260
		EMSNUM,OILT,-50,-50,200,200 EMSNUM,OILP,0,0,255,255 EMSNUM,RPM,0,0,9999,9999 EMSNUM,MAP,0,0,255,255 EMSNUM,VOLT,0.0,0.0,40.0,40.0`
	bad := `ARC,0,29,0,20,0,15,15,15 ARC,1,30,0,20,0,15,15,15 ARC,0,30,0,19,0,15,15,15 ARC,0,30,0,20,0,14,15,15 ARC,0,30,0,20,16,15,15,15
		ARC,0,30,0,20,0,16,15,16 ARC,0,30,0,20,0,15,16,15 ARC,0,361,0,20,0,15,15,15 ARC,0,30,0,401,0,15,15,15 ARC,0,30,0,20,0,15,15,361
		ARC,-1,30,0,20,0,15,15,15 ARC,0,30.0,0,20,0,15,15,15 ARC,0,30,0,20,0,15,15 ARC,0,30,0,20,0,15,15,15,15 ARC
		EMSBAR,CHT,0,39,0,0,0 EMSBAR,CHT,0,401,0,0,0 EMSBAR,EGT,0,1001,0,0,0 EMSBAR,CHT,40,170,39,135,150 EMSBAR,CHT,40,170,136,135,150
		EMSBAR,CHT,40,170,40,151,150 EMSBAR,CHT,40,170,40,135,171 EMSBAR,OIL,0,40,0,0,0 EMSBAR,CHT,0,40,0,0 EMSBAR
		EMSNUM,OILT,-51,0,1,2 EMSNUM,OILT,0,0,0,201 EMSNUM,OILP,-1,0,0,0 EMSNUM,OILP,0,0,0,256 EMSNUM,RPM,0,0,0,10000 EMSNUM,MAP,0,0,0,256
		EMSNUM,VOLT,0.0,0.0,40.0,40.1 EMSNUM,VOLT,12,13.0,14.8,15.5 EMSNUM,VOLT,12.05,13.0,14.8,15.5 EMSNUM,OILT,50.0,90,110,130
		EMSNUM,OILP,13,12,73,102 EMSNUM,OILP,12,74,73,102 EMSNUM,OILP,12,29,103,102 EMSNUM,FUEL,0,0,1,1 EMSNUM,RPM,0,0,1`
	hellos := []*rbdspHello{helloOf(t, helloP1), helloOf(t, helloRB04n), helloOf(t, helloSensor), nil}
	for _, line := range strings.Fields(good) {
		for _, h := range hellos {
			if d := rbcmdDecide(typed(line), h, "", false); d.Status != 200 || d.Class == rbcmdCustom {
				t.Errorf("%s: %+v; want it sent", line, d)
			}
			if q := rbcmdDecide(rbcmdRequest{Line: line, Local: true}, h, "", false); q.Status != 409 {
				t.Errorf("%s, not confirmed: %+v; want the question", line, q)
			}
		}
	}
	for _, line := range strings.Fields(bad) {
		for _, h := range hellos {
			for _, raw := range []bool{false, true} {
				req := typed(line)
				req.Raw = raw
				if d := rbcmdDecide(req, h, "", false); d.Status != 422 || d.Line != nil {
					t.Errorf("%s, unchecked %v: %+v; want 422", line, raw, d)
				}
			}
		}
	}
	q := rbcmdDecide(rbcmdRequest{Line: "EMSBAR,CHT,40,280,65,224,260", Local: true}, helloOf(t, helloRB04), "", false)
	if !strings.Contains(q.Reason, "Compare each number with the manual of your engine.") {
		t.Errorf("the question for engine colours: %q", q.Reason)
	}
}

// The devices send the line back as this text.
// Covers: RB-HLR-CMD-030
func TestRbcmdClean(t *testing.T) {
	for in, want := range map[string]string{
		"$RBCMD,LIGHT,60*02":     " RBCMD;LIGHT;60 02",
		"$RBCMD,LIGHT,60*02\r\n": " RBCMD;LIGHT;60 02",
		"a!b\\c^d~e\tf\u00e9":    "a b c d e f  ",
		strings.Repeat("x", 63):  strings.Repeat("x", 62),
		"":                       "",
	} {
		if got := rbcmdClean(in); got != want {
			t.Errorf("rbcmdClean(%q) = %q; want %q", in, got, want)
		}
	}
}

// These files do not read the flight state: it comes with the request, and rbcmdGate() decides.
// Covers: RB-HLR-CMD-040
func TestRbcmdDoesNotLookAtTheFlight(t *testing.T) {
	for _, file := range []string{"rbcmd.go", "rbcmd_gate.go", "rbcmd_catalogue.go"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, word := range []string{"mySituation", "notOnGround", "stratuxClock", "globalSettings", "globalStatus", "GPSGroundSpeed", "time."} {
			if strings.Contains(string(src), word) {
				t.Errorf("%s uses %s", file, word)
			}
		}
	}
}

// keys is the entry keys of an offer.
func keys(offer []rbcmdEntry) []string {
	k := []string{}
	for _, e := range offer {
		k = append(k, e.key())
	}
	slices.Sort(k)
	return k
}

// Every command of the catalogue, and lines that are not in it, while the aircraft moves: only
// what shows, reads or needs flight goes, confirmed or not, from the screen or an allowed client.
// Covers: RB-HLR-CMD-170, RB-HLR-CMD-180
func TestRbcmdWhileMoving(t *testing.T) {
	const why = "the aircraft is moving at 95 kt"
	inFlight := []string{"SCR", "LIGHT", "UNITSPD", "UNITQNH", "UNITTEMP", "SCRDEF", "DEMO", "QNH", "QNHAUTO", "ARC", "GRESET", "TIMER", "GSCALE",
		"CLOCK", "HDG", "GYROADJ", "CALIBRATION", "ATTRATE", "MAGCAL,START", "MAGCAL,ACCEPT", "MAGCAL,CANCEL", "MAGALIGN"}
	seen := []string{}
	for _, e := range rbcmdKnown.Commands {
		want := slices.Contains(inFlight, e.key())
		seen = append(seen, e.key())
		for _, local := range []bool{true, false} {
			gate := func(moving string, confirmed bool) (int, string) {
				req := rbcmdRequest{Local: local, Confirmed: confirmed, Moving: moving}
				return rbcmdGate(req, "$RBCMD", e.Name, e.Class, rbcmdInFlight(&e), e.Confirm, "", true)
			}
			for _, confirmed := range []bool{true, false} {
				status, reason := gate(why, confirmed)
				ground, _ := gate("", confirmed)
				if want && status != ground {
					t.Errorf("%s local %v confirmed %v: %d %q while moving, %d on the ground", e.key(), local, confirmed, status, reason, ground)
				}
				if !want && (status != 403 || ground != 403 && !strings.Contains(reason, why)) {
					t.Errorf("%s local %v confirmed %v: %d %q while moving; want 403 with the reason", e.key(), local, confirmed, status, reason)
				}
			}
		}
	}
	for _, key := range inFlight {
		if !slices.Contains(seen, key) {
			t.Errorf("%s is not in the catalogue", key)
		}
	}

	// The same through a whole request: a line typed, listed or not
	for line, want := range map[string]int{"LIGHT,60": 200, "QNH,1013": 200, "ATTRATE,20": 200, "MAGCAL,START": 200, "MAGALIGN": 200,
		"CAGE": 403, "MAGCAL,GROUND": 403, "MAGCAL,RESET": 403, "MAGSWING,START": 403, "PANEL,1,2,3": 403, "BT,1": 403, "NEW,1": 403,
		"LIGHT,101": 403, "MAGCAL,START,1": 403, "MAGCAL,NEW": 403} { // the last three are sent unchecked
		for _, hello := range []*rbdspHello{helloOf(t, helloP1), nil} {
			req := rbcmdRequest{Line: line, Confirmed: true, Local: true, Raw: true, Moving: why}
			d := rbcmdDecide(req, hello, "", false)
			if d.Status != want || (d.Line != nil) != (want == 200) || want == 403 && !strings.Contains(d.Reason, why) {
				t.Errorf("%s: %+v; want %d", line, d, want)
			}
			req.Moving = ""
			if d := rbcmdDecide(req, hello, "", false); d.Status != 200 {
				t.Errorf("%s on the ground: %+v", line, d)
			}
		}
	}
}
