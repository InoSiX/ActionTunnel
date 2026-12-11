package main

import "testing"

func TestFdVtsPlan(t *testing.T) {
	// empty list, 388 firmware: our rule with a source field
	got, ch, err := fdVtsPlan("", 443, "192.168.24.101", 47115, 6)
	if err != nil || !ch || got != "<ActionTunnel>443>192.168.24.101>47115>TCP>" {
		t.Fatalf("empty: %q %v %v", got, ch, err)
	}
	// a hand-made rule that already leads here: nothing to do (encoded as the router sends it)
	list := "&#60;plex&#62;32400&#62;192.168.24.101&#62;32400&#62;TCP&#62;&#60;https&#62;443&#62;192.168.24.101&#62;47115&#62;TCP&#62;"
	if _, ch, err := fdVtsPlan(list, 443, "192.168.24.101", 47115, 6); ch || err != nil {
		t.Fatalf("already: %v %v", ch, err)
	}
	// the master moved: the hand-made front door rule follows it, others untouched
	got, ch, err = fdVtsPlan(list, 443, "192.168.24.196", 47115, 6)
	if err != nil || !ch || got != "<plex>32400>192.168.24.101>32400>TCP><https>443>192.168.24.196>47115>TCP>" {
		t.Fatalf("moved: %q %v %v", got, ch, err)
	}
	// 443 used by something else (or inside a range): left alone, reported
	if _, _, err := fdVtsPlan("<vpn>443>192.168.24.50>1194>TCP>", 443, "192.168.24.101", 47115, 6); err == nil {
		t.Fatal("foreign rule overwritten")
	}
	if _, _, err := fdVtsPlan("<r>400:500>192.168.24.50>>BOTH>", 443, "192.168.24.101", 47115, 6); err == nil {
		t.Fatal("range not seen")
	}
	// UDP-only 443 does not count; 5-field firmware keeps 5 fields
	got, _, _ = fdVtsPlan("<quic>443>192.168.24.50>443>UDP", 443, "192.168.24.101", 47115, 6)
	if got != "<quic>443>192.168.24.50>443>UDP<ActionTunnel>443>192.168.24.101>47115>TCP" {
		t.Fatalf("udp/5: %q", got)
	}
}
