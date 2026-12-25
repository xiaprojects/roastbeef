// Command vote feeds the series written by tools/quorum_replay/extract.py into the quorum
// package and writes, per flight, one row per step and function with the vote's state.
//
// Plan: docs/tech-debt/sensor-quorum.md §5.3. stats.py reads the output (<flight>.vote.csv)
// and reports the nuisance rate and the detection of the known faults.
//
// Usage: go run ./tools/quorum_replay/vote [-unbias | -offsets NAME] DIR   (DIR holds <flight>.csv from extract.py)
//
// -unbias subtracts each flight's alignment offsets (<flight>.bias.csv, written by
// stats.py -write-bias: the clean-cruise median difference of each source against NET) before
// voting, and writes <flight>.vote-unbiased.csv. It shows what a per-source alignment (caging)
// would leave; the offsets come from the same flight, so it is an upper bound on the gain.
//
// -offsets fixed subtracts one set for every flight, what Quorum_Offsets can hold; -offsets others
// the same from the other days only. Both sets are written by stats.py -write-bias.
//
// Slots: 0 INT (internal IMU / magnetometer / BMP), 1 SER (RB-02 $RBATT / $RBAIR),
// 2 NET (EFIS over CAN), 3 EST (ADS-B baro estimate), 4 SIM (the simulated third source of
// third.py, when the series has its columns). The datalog holds about one row a
// second, so the voter steps once per row; the daemon will step at 5 Hz.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xiaprojects/roastbeef/quorum"
)

const (
	slotINT = 0
	slotSER = 1
	slotNET = 2
	slotEST = 3
	slotSIM = 4
)

var slotNames = []string{"INT", "SER", "NET", "EST", "SIM"}

type row map[string]string

func (r row) f(k string) (float64, bool) {
	s := r[k]
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) {
		return 0, false
	}
	return v, true
}

// at converts the epoch seconds of a row, minus an age, to a time.
func at(t, age float64) time.Time {
	return time.Unix(0, int64((t-age)*1e9)).UTC()
}

func scalar(r row, key string, t, age float64) quorum.Sample {
	v, ok := r.f(key)
	if !ok {
		return quorum.Sample{}
	}
	return quorum.Sample{Valid: true, Time: at(t, age), Value: v}
}

func horizon(r row, prefix string, t, age float64) quorum.Sample {
	roll, ok1 := r.f(prefix + "_roll")
	pitch, ok2 := r.f(prefix + "_pitch")
	if !ok1 || !ok2 {
		return quorum.Sample{}
	}
	return quorum.Sample{Valid: true, Time: at(t, age), Roll: roll, Pitch: pitch}
}

type biasTable = [quorum.MaxSources]quorum.Offset

// readBias reads a set of offsets into the voter's own setting, so the replay goes through the
// same code as Quorum_Offsets.
func readBias(path string) (b biasTable, err error) {
	fh, err := os.Open(path)
	if err != nil {
		return b, err
	}
	defer fh.Close()
	recs, err := csv.NewReader(fh).ReadAll()
	if err != nil {
		return b, err
	}
	for _, r := range recs[1:] { // function,slot,offset
		slot := -1
		for i, n := range slotNames {
			if n == r[1] {
				slot = i
			}
		}
		off, err := strconv.ParseFloat(r[2], 64)
		if slot < 0 || err != nil {
			continue
		}
		switch r[0] {
		case "Horizon":
			b[slot].Pitch = off
		case "HorizonRoll":
			b[slot].Roll = off
		case "Heading":
			b[slot].Heading = off
		case "Baro":
			b[slot].AltitudeFt = off
		}
	}
	return b, nil
}

func run(in, out string, bias biasTable) error {
	fh, err := os.Open(in)
	if err != nil {
		return err
	}
	defer fh.Close()
	rd := csv.NewReader(fh)
	head, err := rd.Read()
	if err != nil {
		return err
	}
	of, err := os.Create(out)
	if err != nil {
		return err
	}
	defer of.Close()
	w := csv.NewWriter(of)
	defer w.Flush()
	_ = w.Write([]string{"t", "function", "state", "voting", "inhibited", "isolated", "outlier", "frozen", "max_ratio"})

	v := quorum.NewVoter(quorum.Config{Offsets: bias})
	var input quorum.Input
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		r := row{}
		for i, k := range head {
			r[k] = rec[i]
		}
		t, ok := r.f("t")
		if !ok {
			continue
		}
		attAge, ok := r.f("att_age_s")
		if !ok || attAge < 0 || attAge > 5 {
			attAge = 0
		}
		netAge, _ := r.f("net_age_s")

		input = quorum.Input{}
		input[quorum.Horizon][slotINT] = horizon(r, "int", t, attAge)
		input[quorum.Horizon][slotSER] = horizon(r, "ser", t, attAge)
		input[quorum.Horizon][slotNET] = horizon(r, "net", t, netAge)
		input[quorum.Heading][slotINT] = scalar(r, "int_mag", t, attAge)
		input[quorum.Heading][slotNET] = scalar(r, "net_hdg", t, netAge)
		input[quorum.Baro][slotINT] = scalar(r, "int_palt_ft", t, 0)
		input[quorum.Baro][slotSER] = scalar(r, "ser_palt_ft", t, 0)
		input[quorum.Baro][slotEST] = scalar(r, "est_palt_ft", t, 0)
		input[quorum.Baro][slotNET] = scalar(r, "net_palt_ft", t, netAge)
		input[quorum.Horizon][slotSIM] = horizon(r, "sim", t, 0.05)
		input[quorum.Baro][slotSIM] = scalar(r, "sim_palt_ft", t, 0.1)
		input[quorum.Airspeed][slotNET] = scalar(r, "net_ias_kt", t, netAge)

		ctx := quorum.Context{}
		if b, ok := r.f("net_roll"); ok {
			ctx.BankDeg, ctx.BankValid = b, true
		}
		if gs, ok := r.f("gs_kt"); ok {
			ctx.GroundSpeedKt, ctx.GSValid = gs, true
		}
		res := v.Step(at(t, 0), &input, ctx)
		for f := quorum.Function(0); f < quorum.NumFunctions; f++ {
			rs := res[f]
			if rs.State == quorum.NoComp && rs.Voting == 0 {
				continue
			}
			_ = w.Write([]string{
				strconv.FormatFloat(t, 'f', 2, 64), f.String(), rs.State.String(),
				strconv.Itoa(rs.Voting), strconv.FormatBool(rs.Inhibited),
				names(rs.Isolated[:]), names(rs.Outlier[:]), names(rs.Frozen[:]),
				strconv.FormatFloat(rs.MaxRatio, 'f', 2, 64),
			})
		}
	}
	return nil
}

func names(flags []bool) string {
	var s []string
	for i, on := range flags {
		if on && i < len(slotNames) {
			s = append(s, slotNames[i])
		}
	}
	return strings.Join(s, "+")
}

func main() {
	unbias := flag.Bool("unbias", false, "subtract <flight>.bias.csv before voting")
	offsets := flag.String("offsets", "", "subtract <flight>.NAME.csv (fixed, others) before voting, writes <flight>.vote-NAME.csv")
	flag.Parse()
	if *unbias {
		*offsets = "bias"
	}
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: vote [-unbias | -offsets NAME] DIR")
		os.Exit(2)
	}
	files, _ := filepath.Glob(filepath.Join(flag.Arg(0), "*.csv"))
	for _, in := range files {
		base := filepath.Base(in)
		if strings.Count(base, ".") > 1 { // .vote.csv, .bias.csv: outputs, not series
			continue
		}
		stem := strings.TrimSuffix(in, ".csv")
		out := stem + ".vote.csv"
		var bias biasTable
		if *offsets != "" {
			b, err := readBias(stem + "." + *offsets + ".csv")
			if err != nil {
				fmt.Fprintln(os.Stderr, in, err)
				os.Exit(1)
			}
			bias, out = b, stem+".vote-"+*offsets+".csv"
			if *unbias {
				out = stem + ".vote-unbiased.csv"
			}
		}
		if err := run(in, out, bias); err != nil {
			fmt.Fprintln(os.Stderr, in, err)
			os.Exit(1)
		}
		fmt.Println(out)
	}
}
