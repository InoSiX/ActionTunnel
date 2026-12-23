package main

import (
	"os"
	"path/filepath"
	"testing"
)

func dataMoveFixture(t *testing.T) (root, base string) {
	root = t.TempDir()
	base = filepath.Join(root, "base")
	os.MkdirAll(filepath.Join(base, "bin"), 0o700)
	v, err := openVault(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Save("node.dat", &NodeConf{NodeID: "abc"}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(base, "bin", "tool"), []byte("x"), 0o700)
	os.WriteFile(filepath.Join(base, "actiontunnel.pid"), []byte("1"), 0o600)
	cfg := `{"saveDir":"` + filepath.ToSlash(filepath.Join(base, "guest-drops")) + `"}`
	os.WriteFile(filepath.Join(base, "drop-config.json"), []byte(cfg), 0o600)
	return root, base
}

func requestMove(t *testing.T, cur, to string) {
	b := []byte(`{"dir":"` + filepath.ToSlash(to) + `"}`)
	if err := os.WriteFile(filepath.Join(cur, dataRequestFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestDataMoveAndBack(t *testing.T) {
	root, base := dataMoveFixture(t)
	to := filepath.Join(root, "new")
	requestMove(t, base, to)
	dir, ok := startDataDir(base, nil)
	if !ok || dir != to {
		t.Fatalf("got %q", dir)
	}
	for _, f := range []string{"vault.key", "node.dat", "bin/tool", "drop-config.json"} {
		if !exists(filepath.Join(to, f)) || exists(filepath.Join(base, f)) {
			t.Errorf("%s not moved", f)
		}
	}
	if !exists(filepath.Join(base, "actiontunnel.pid")) || exists(filepath.Join(to, "actiontunnel.pid")) {
		t.Error("the pid file must stay")
	}
	if b, _ := os.ReadFile(filepath.Join(to, "drop-config.json")); string(b) != `{"saveDir":"`+filepath.Join(to, "guest-drops")+`"}` {
		t.Errorf("save folder not repointed: %s", b)
	}
	if d, _ := startDataDir(base, nil); d != to {
		t.Fatalf("next start uses %q", d)
	}
	requestMove(t, to, base)
	if d, _ := startDataDir(base, nil); d != base {
		t.Fatalf("move back gave %q", d)
	}
	if !exists(filepath.Join(base, "node.dat")) || exists(filepath.Join(base, dataPointerFile)) || exists(to) {
		t.Error("move back left things behind")
	}
}

func TestDataMoveFailureKeepsOld(t *testing.T) {
	root, base := dataMoveFixture(t)
	os.WriteFile(filepath.Join(base, "node.dat"), []byte("broken"), 0o600)
	os.Remove(filepath.Join(base, "node.dat.bak"))
	to := filepath.Join(root, "new")
	requestMove(t, base, to)
	if d, _ := startDataDir(base, nil); d != base {
		t.Fatalf("got %q", d)
	}
	if exists(to) || exists(filepath.Join(base, dataPointerFile)) || !exists(filepath.Join(base, "vault.key")) || !exists(filepath.Join(base, dataResultFile)) {
		t.Error("a failed move must leave the old folder as it was, and nothing in the target")
	}
}

func TestDataTargetRefused(t *testing.T) {
	root, base := dataMoveFixture(t)
	full := filepath.Join(root, "full")
	os.MkdirAll(full, 0o700)
	os.WriteFile(filepath.Join(full, "a"), nil, 0o600)
	shared := filepath.Join(root, "shared")
	os.MkdirAll(shared, 0o700)
	os.Symlink(shared, filepath.Join(root, "link"))
	for _, to := range []string{"relative", base, filepath.Join(base, "sub"), root, string(filepath.Separator), full,
		shared, filepath.Join(shared, "x"), filepath.Join(root, "link", "x"), filepath.Join(root, "no", "parent")} {
		if checkDataTarget(base, base, to, []string{shared}) == nil {
			t.Errorf("%q accepted", to)
		}
	}
}

func TestMovedFolderMissing(t *testing.T) {
	root, base := dataMoveFixture(t)
	os.WriteFile(filepath.Join(base, dataPointerFile), []byte(`{"dir":"`+filepath.ToSlash(filepath.Join(root, "gone"))+`"}`), 0o644)
	stop := make(chan struct{})
	close(stop)
	if d, ok := startDataDir(base, stop); ok {
		t.Fatalf("started on %q with the moved folder missing", d)
	}
}
