package main

import "testing"

func TestFdVtsPlan(t *testing.T) {
	// empty list, 388 firmware: our rule with a source field
	got, ch, err := fdVtsPlan("", 443, "192.168.24.101", 47115, 6, nil)
	if err != nil || !ch || got != "<ActionTunnel>443>192.168.24.101>47115>TCP>" {
		t.Fatalf("empty: %q %v %v", got, ch, err)
	}
	// a hand-made rule that already leads here: nothing to do (encoded as the router sends it)
	list := "&#60;plex&#62;32400&#62;192.168.24.101&#62;32400&#62;TCP&#62;&#60;https&#62;443&#62;192.168.24.101&#62;47115&#62;TCP&#62;"
	if _, ch, err := fdVtsPlan(list, 443, "192.168.24.101", 47115, 6, nil); ch || err != nil {
		t.Fatalf("already: %v %v", ch, err)
	}
	// the master moved: the hand-made front door rule follows it, others untouched
	got, ch, err = fdVtsPlan(list, 443, "192.168.24.196", 47115, 6, nil)
	if err != nil || !ch || got != "<plex>32400>192.168.24.101>32400>TCP><https>443>192.168.24.196>47115>TCP>" {
		t.Fatalf("moved: %q %v %v", got, ch, err)
	}
	// 443 used by something else (or inside a range): left alone, reported
	if _, _, err := fdVtsPlan("<vpn>443>192.168.24.50>1194>TCP>", 443, "192.168.24.101", 47115, 6, nil); err == nil {
		t.Fatal("foreign rule overwritten")
	}
	if _, _, err := fdVtsPlan("<r>400:500>192.168.24.50>>BOTH>", 443, "192.168.24.101", 47115, 6, nil); err == nil {
		t.Fatal("range not seen")
	}
	// UDP-only 443 does not count; 5-field firmware keeps 5 fields
	got, _, _ = fdVtsPlan("<quic>443>192.168.24.50>443>UDP", 443, "192.168.24.101", 47115, 6, nil)
	if got != "<quic>443>192.168.24.50>443>UDP<ActionTunnel>443>192.168.24.101>47115>TCP" {
		t.Fatalf("udp/5: %q", got)
	}
}

// Review fixes: the hand-off only takes a rule from a device whose front door is gone; turning
// off removes only Action Tunnel's own rule to this device; an unknown list form is left alone.
func TestFdVtsHandoffAndRemove(t *testing.T) {
	list := "<plex>32400>192.168.24.101>32400>TCP><ActionTunnel>443>192.168.24.101>47115>TCP>"
	alive := func(string) bool { return false }
	if _, _, err := fdVtsPlan(list, 443, "192.168.24.196", 47115, 6, alive); err == nil {
		t.Fatal("took the rule from a device that still answers")
	}
	got, ch, err := fdVtsPlan(list, 443, "192.168.24.196", 47115, 6, func(to string) bool { return to == "192.168.24.101:47115" })
	if err != nil || !ch || got != "<plex>32400>192.168.24.101>32400>TCP><ActionTunnel>443>192.168.24.196>47115>TCP>" {
		t.Fatalf("take over: %q %v %v", got, ch, err)
	}
	if fdVtsOthers(got) != fdVtsOthers(list) {
		t.Fatal("other rules changed")
	}
	if _, ch := fdVtsRemove(list, 443, "192.168.24.196", 47115); ch {
		t.Fatal("removed a rule leading to another device")
	}
	got, ch = fdVtsRemove(list, 443, "192.168.24.101", 47115)
	if !ch || got != "<plex>32400>192.168.24.101>32400>TCP>" {
		t.Fatalf("remove: %q %v", got, ch)
	}
	if _, ch := fdVtsRemove("<https>443>192.168.24.101>47115>TCP>", 443, "192.168.24.101", 47115); ch {
		t.Fatal("removed a rule made by hand")
	}
	if !fdVtsReadable("&#60;plex&#62;32400&#62;192.168.24.101&#62;32400&#62;TCP&#62;") || fdVtsReadable("garbage") || fdVtsReadable("<a>1>b<<c") {
		t.Fatal("readable check")
	}
}

// The router's appGet writes "<" and ">" as "&#60"/"&#62" with no ";". 0.9.1 decoded those
// as HTML and ate the digits after each ">", then wrote the wrecked list back.
func TestFdVtsNoSemicolon(t *testing.T) {
	list := "&#60Plex&#6232400&#62192.168.24.50&#6232400&#62TCP&#62&#60NAS&#6247110:47112&#62192.168.24.101&#62&#62BOTH&#62"
	if !fdVtsReadable(list) {
		t.Fatal("router form not readable")
	}
	got, ch, err := fdVtsPlan(list, 443, "192.168.24.101", 47115, 6, nil)
	want := "<Plex>32400>192.168.24.50>32400>TCP><NAS>47110:47112>192.168.24.101>>BOTH><ActionTunnel>443>192.168.24.101>47115>TCP>"
	if err != nil || !ch || got != want {
		t.Fatalf("plan: %q %v %v", got, ch, err)
	}
	if fdVtsOthers(got) != fdVtsOthers(list) {
		t.Fatal("other rules changed")
	}
	// lists that do not look like rules are never written
	for _, bad := range []string{"<a>.168.1.2TCP>", "<a>&#38x>1.2.3.4>1>TCP>", "<a>443>host>1>TCP>", "<a>443>1.2.3.4>1>XYZ>"} {
		if fdVtsReadable(bad) {
			t.Fatalf("readable: %q", bad)
		}
	}
}
