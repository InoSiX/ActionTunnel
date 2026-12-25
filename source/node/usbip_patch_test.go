package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestUsbipdInUse(t *testing.T) {
	for _, c := range []struct {
		state string
		want  bool
	}{
		{`{"Devices":[]}`, false},
		{`{"Devices":[{"BusId":"1-2","ClientIPAddress":null}]}`, false},
		{`{"Devices":[{"ClientIPAddress":null},{"ClientIPAddress":"192.168.1.5"}]}`, true},
		{`not json`, true},
	} {
		if got := usbipdInUse([]byte(c.state)); got != c.want {
			t.Errorf("usbipdInUse(%s) = %v", c.state, got)
		}
	}
}

func TestSwapUsbipd(t *testing.T) {
	d := t.TempDir()
	target, patched := filepath.Join(d, "usbipd.exe"), filepath.Join(d, "patched")
	os.WriteFile(target, []byte("old"), 0o755)
	os.WriteFile(patched, []byte("new"), 0o755)
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	starts := 0
	start := func() error { starts++; return nil }

	stuck := func() error { return errors.New("will not stop") }
	if swapUsbipd(target, patched, stuck, start) == nil || read(target) != "old" {
		t.Fatal("changed usbipd.exe although the service did not stop")
	}
	if err := swapUsbipd(target, patched, func() error { return nil }, start); err != nil {
		t.Fatal(err)
	}
	if read(target) != "new" || read(target+".original") != "old" || starts != 1 {
		t.Fatalf("target %q, original %q, starts %d", read(target), read(target+".original"), starts)
	}
}
