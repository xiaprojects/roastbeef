package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The script removes every dhcp-option=3 line for 1 and leaves exactly one empty one for 0.
func TestApplyInternetPassthrough(t *testing.T) {
	script, err := filepath.Abs("../debian/rb-internet-passthrough.sh")
	if err != nil {
		t.Fatal(err)
	}
	saved := internetPassthroughScript
	internetPassthroughScript = script
	defer func() { internetPassthroughScript = saved }()

	conf := filepath.Join(t.TempDir(), "dnsmasq.conf")
	t.Setenv("RB_DNSMASQ_CONF", conf)
	base := "interface=ap0\ndhcp-range=ap0,192.168.10.2,192.168.10.200,24h\ndhcp-option=33,x\n"
	if err := os.WriteFile(conf, []byte(base+"dhcp-option=3\ndhcp-option=3,192.168.10.1"), 0644); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		b, err := os.ReadFile(conf)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	if err := applyInternetPassthrough(true); err != nil {
		t.Fatalf("on: %v", err)
	}
	if got := read(); got != base {
		t.Errorf("on: got %q, want %q", got, base)
	}
	for i := 0; i < 2; i++ {
		if err := applyInternetPassthrough(false); err != nil {
			t.Fatalf("off: %v", err)
		}
	}
	if got := read(); got != base+"dhcp-option=3\n" || strings.Count(got, "dhcp-option=3\n") != 1 {
		t.Errorf("off: got %q", got)
	}

	t.Setenv("RB_DNSMASQ_CONF", filepath.Join(t.TempDir(), "missing.conf"))
	if applyInternetPassthrough(true) == nil {
		t.Error("missing file: want an error")
	}
}
