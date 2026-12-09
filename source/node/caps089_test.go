package main

import (
	"runtime"
	"slices"
	"testing"
)

// 0.8.9: a Linux / Raspberry Pi agent (the .deb's service) says "remote", so Windows
// devices offer VNC for it.
func TestAgentCapsRemoteOnLinux(t *testing.T) {
	if runtime.GOOS != "linux" || osName() == "synology" {
		t.Skip("Linux only")
	}
	if !slices.Contains(caps("agent"), "remote") {
		t.Fatalf("agent caps lack remote: %v", caps("agent"))
	}
}

func TestEthtoolInCatalog(t *testing.T) {
	d := depByID("ethtool")
	if d == nil || !slices.Contains(d.OS, "raspberrypi") {
		t.Fatal("ethtool missing from the Raspberry Pi programs")
	}
	a := &App{}
	if !a.depApplies(d, "raspberrypi") {
		t.Fatal("ethtool does not apply on a Pi")
	}
}
