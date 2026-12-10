//go:build linux

package main

import "testing"

// Finding 14: Linux service and network adapter name validation.
func TestLinuxNameValidation(t *testing.T) {
	for _, good := range []string{"actiontunnel.service", "ssh@1.service", "eth0", "enp3s0.100", "wg-0:1"} {
		if !validLinuxName(good) {
			t.Errorf("validLinuxName(%q) = false, want true", good)
		}
	}
	for _, bad := range []string{"", "-flag", "--root=/", "eth0;id", "foo/bar", "a b", "svc\n--help"} {
		if validLinuxName(bad) {
			t.Errorf("validLinuxName(%q) = true, want false", bad)
		}
		if err := serviceAction(bad, "restart", ""); err == nil {
			t.Errorf("serviceAction(%q) succeeded, want error", bad)
		}
		if err := adapterAction(bad, "disable"); err == nil {
			t.Errorf("adapterAction(%q) succeeded, want error", bad)
		}
	}
}
