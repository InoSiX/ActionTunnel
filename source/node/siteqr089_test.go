package main

import "testing"

func TestSiteQRAddrOK(t *testing.T) {
	for s, want := range map[string]bool{
		"https://home.example.com:47110": true,
		"http://192.168.1.5:47110":       true,
		"javascript:alert(1)":            false,
		"https://user:pw@example.com":    false,
		"ftp://example.com":              false,
		"https://":                       false,
	} {
		if got := siteQRAddrOK(s); got != want {
			t.Errorf("%q: got %v, want %v", s, got, want)
		}
	}
}
