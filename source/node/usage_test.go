package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestScanUsage(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "a", "b"), 0o755)
	os.WriteFile(filepath.Join(d, "a", "b", "x"), make([]byte, 3000), 0o644)
	os.WriteFile(filepath.Join(d, "a", "y"), make([]byte, 1000), 0o644)
	os.WriteFile(filepath.Join(d, "z"), make([]byte, 500), 0o644)
	os.MkdirAll(filepath.Join(d, "skip"), 0o755)
	os.WriteFile(filepath.Join(d, "skip", "big"), make([]byte, 9000), 0o644)
	r, err := scanUsage(d, "", func(rel string) bool { return rel == "skip" }, 5*time.Second, true)
	if err != nil {
		t.Fatal(err)
	}
	if r.Total != 4500 || r.Files != 3 || len(r.Items) != 2 || r.Items[0].Name != "a" || r.Items[0].Size != 4000 || r.Items[0].Files != 2 {
		t.Fatalf("unexpected %+v", r)
	}
}

func TestProtectedPath(t *testing.T) {
	a := &App{dir: "/var/lib/actiontunnel-data", exeDir: "/opt/at"}
	if runtime.GOOS == "windows" {
		t.Skip("unix paths")
	}
	for _, p := range []string{"/", "/etc", "/etc/ssh", "/usr/lib", "/var/lib/actiontunnel-data", "/var/lib", "/var", "/opt/at", "/opt"} {
		if a.protectedPath(p) == nil {
			t.Errorf("%s should be protected", p)
		}
	}
	for _, p := range []string{"/volume1/media/old", "/home/me/Downloads/x.iso", "/srv/data"} {
		if err := a.protectedPath(p); err != nil {
			t.Errorf("%s should be allowed: %v", p, err)
		}
	}
}
