package main

import "testing"

func TestAsusUsageRows(t *testing.T) {
	b := []byte(`{"bwdpi_appStat":[["AA:BB:CC:00:11:22","YouTube","1700000000","10","200"],["aa:bb:cc:00:11:22","SSL/TLS",1700000000,5,100]]}`)
	if u := asusUsageRows(b, true)["AA:BB:CC:00:11:22"]; u.Up != 15 || u.Down != 300 {
		t.Errorf("by device: %+v", u)
	}
	if a := asusUsageRows(b, false); a["YouTube"].Down != 200 || len(a) != 2 {
		t.Errorf("by program: %+v", a)
	}
	for _, in := range []string{``, `[]`, `{"bwdpi_appStat":""}`, `<html>`} {
		if n := len(asusUsageRows([]byte(in), true)); n != 0 {
			t.Errorf("%q: %d rows", in, n)
		}
	}
	if asusMAC(`x' OR 1=1 --       `) != "" {
		t.Error("not a MAC accepted")
	}
}
