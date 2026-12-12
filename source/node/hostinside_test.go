package main

import "testing"

func TestHostInside(t *testing.T) {
	for h, want := range map[string]bool{
		"localhost": true, "127.0.0.1": true, "::1": true, "[::1]": true, "192.168.24.205": true,
		"100.88.0.5": true, "six-pc": true, "six-nas.local": true,
		"myhome.asuscomm.com": false, "69.110.132.124": false,
	} {
		if got := hostInside(h); got != want {
			t.Errorf("hostInside(%q) = %v, want %v", h, got, want)
		}
	}
}
