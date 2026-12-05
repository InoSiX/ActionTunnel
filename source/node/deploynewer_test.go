package main

import "testing"

func TestDeployNewer(t *testing.T) {
	if !deployNewer("ActionTunnel-0.8.1-x86_64.spk", "ActionTunnel-0.6.8-x86_64.spk") || deployNewer("actiontunnel_0.6.8_amd64.deb", "actiontunnel_0.8.1_amd64.deb") {
		t.Fatal("0.8.1 should beat 0.6.8")
	}
	if !deployNewer("x-0.10.0.spk", "x-0.9.9.spk") {
		t.Fatal("0.10.0 should beat 0.9.9")
	}
}
