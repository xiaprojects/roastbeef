package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fan settings are read from a stratux.conf of any length, wherever they are in it; a missing
// or invalid file gives the defaults. Until 2026-12-30 the program read 4096 bytes and refused the
// rest of a longer file, so the minimum fan duty had no effect (#292).
func TestReadSettings(t *testing.T) {
	saved := configLocation
	t.Cleanup(func() { configLocation = saved })
	// conf is a file of at least length bytes, one setting a line as the daemon writes it
	conf := func(length int, end string) string {
		var b strings.Builder
		b.WriteString("{\n")
		for i := 0; b.Len() < length; i++ {
			fmt.Fprintf(&b, "  \"Other_Setting_%d\": false,\n", i)
		}
		return b.String() + end
	}
	defaults := FanControl{PWMDutyMin: defaultPwmDutyMin, TempTarget: defaultTempTarget, PWMFrequency: defaultPwmFrequency,
		PWMPin: defaultPin, PWMDuty80PStartDelay: PWMDuty80PStartDelay}
	duty := defaults
	duty.PWMDutyMin = 35
	all := FanControl{PWMDutyMin: 20, TempTarget: 60, PWMFrequency: 25000, PWMPin: 13, PWMDuty80PStartDelay: 700}

	for _, c := range []struct {
		name, content string
		want          FanControl
	}{
		{"short", conf(0, `  "PWMDutyMin": 35}`), duty},
		{"as long as a default one", conf(5000, `  "PWMDutyMin": 35}`), duty},
		{"very long", conf(200000, `  "PWMDutyMin": 35}`), duty},
		{"all the settings", conf(5000, `"PWMDutyMin": 20, "TempTarget": 60, "PWMFrequency": 25000, "PWMPin": 13, "PWMDuty80PStartDelay": 700}`), all},
		{"cut", conf(5000, `  "PWMDutyMin": 35`), defaults},
		{"empty", "", defaults},
	} {
		t.Run(c.name, func(t *testing.T) {
			configLocation = filepath.Join(t.TempDir(), "stratux.conf")
			if err := os.WriteFile(configLocation, []byte(c.content), 0644); err != nil {
				t.Fatal(err)
			}
			myFanControl = FanControl{}
			readSettings()
			if myFanControl != c.want {
				t.Errorf("settings %+v; want %+v", myFanControl, c.want)
			}
		})
	}
	t.Run("missing", func(t *testing.T) {
		configLocation = filepath.Join(t.TempDir(), "stratux.conf")
		myFanControl = FanControl{}
		readSettings()
		if myFanControl != defaults {
			t.Errorf("settings %+v; want the defaults %+v", myFanControl, defaults)
		}
	})
}
