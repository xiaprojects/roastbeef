package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

/*
Symptom: the "minimum fan duty" setting has no effect: the fan always runs from the default 0 %.
Cause: readSettings() (fancontrol.go) reads at most 4096 bytes of stratux.conf, the file of the
main daemon, which is longer than that with its default settings: the JSON is cut and refused.
Authority: docs/settings-reference.md, PWMDutyMin: "Minimum fan PWM duty cycle (consumed by the
fancontrol binary)"; readSettings() of the daemon was changed for the same reason (gen_gdl90.go).
configLocation is a constant under /boot, so the child process gets its own /boot in a mount
namespace.
Issue: #292
*/
func TestBugServicesFanDutySettingIgnored(t *testing.T) {
	if os.Getenv("RB_FAN_CHILD") != "" {
		readSettings()
		if myFanControl.PWMDutyMin != 35 {
			t.Errorf("PWMDutyMin is %d after reading a stratux.conf that says 35", myFanControl.PWMDutyMin)
		}
		return
	}
	dir := t.TempDir()
	if err := os.Mkdir(dir+"/firmware", 0755); err != nil {
		t.Fatal(err)
	}
	// As long as a default stratux.conf of the daemon, one setting a line
	var conf strings.Builder
	conf.WriteString("{\n")
	for i := 0; conf.Len() < 5000; i++ {
		fmt.Fprintf(&conf, "  \"Other_Setting_%d\": false,\n", i)
	}
	conf.WriteString("  \"PWMDutyMin\": 35\n}")
	if err := os.WriteFile(dir+"/firmware/stratux.conf", []byte(conf.String()), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("unshare", "-Urm", "mount", "--bind", dir, "/boot").CombinedOutput(); err != nil {
		t.Skipf("no mount namespace on /boot here: %v %s", err, out)
	}
	cmd := exec.Command("unshare", "-Urm", "sh", "-c", `mount --bind "$1" /boot && exec "$0" -test.run="^$2\$" -test.v`,
		os.Args[0], dir, t.Name())
	cmd.Env = append(os.Environ(), "RB_FAN_CHILD=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
}
