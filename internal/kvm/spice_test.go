package kvm

import (
	"testing"

	"omloader/internal/config"
)

func TestResolveKVMHostSPICE(t *testing.T) {
	no, yes := false, true
	cases := []struct {
		name       string
		img, host  config.KVMDisplaySPICE
		wantEnable bool
		wantBind   string
		wantPort   int
		wantPass   string
	}{
		{"defaults", config.KVMDisplaySPICE{}, config.KVMDisplaySPICE{}, false, "loopback", 5930, ""},
		{"host-on", config.KVMDisplaySPICE{}, config.KVMDisplaySPICE{Enabled: &yes, Bind: "all", Port: 5940, Password: "p"}, true, "all", 5940, "p"},
		{"image-overrides-host", config.KVMDisplaySPICE{Port: 5950, Password: "q"}, config.KVMDisplaySPICE{Enabled: &yes, Bind: "all", Port: 5940, Password: "p"}, true, "all", 5950, "q"},
		{"image-explicit-off", config.KVMDisplaySPICE{Enabled: &no}, config.KVMDisplaySPICE{Enabled: &yes}, false, "loopback", 5930, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			on, bind, port, pw := resolveKVMHostSPICE(c.img, c.host)
			if on != c.wantEnable || bind != c.wantBind || port != c.wantPort || pw != c.wantPass {
				t.Fatalf("got (%v,%q,%d,%q), want (%v,%q,%d,%q)", on, bind, port, pw,
					c.wantEnable, c.wantBind, c.wantPort, c.wantPass)
			}
		})
	}
}
