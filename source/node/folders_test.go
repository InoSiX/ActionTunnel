package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestExcludedPath(t *testing.T) {
	ex := []string{"Private", "Photos/2019"}
	for rel, want := range map[string]bool{
		"": false, "Private": true, "private": true, "Private/a.txt": true, "Private./x": true,
		"Privateer": false, "Photos": false, "Photos/2019/x.jpg": true, "Photos/2020": false,
		"Photos/../Private": true, "/Private/": true,
	} {
		if got := excludedPath(ex, rel); got != want {
			t.Errorf("excludedPath(%q) = %v, want %v", rel, got, want)
		}
	}
}

func TestCleanExcludes(t *testing.T) {
	got, err := cleanExcludes([]string{" Photos/2019 ", "Photos", `Docs\Tax`, "", "photos/x", "Docs/Tax/2020"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Docs/Tax", "Photos"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, bad := range []string{"../etc", "a/../../b", "/abs", `C:\x`} {
		if _, err := cleanExcludes([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestLocalStoreExclude(t *testing.T) {
	base := t.TempDir()
	for _, d := range []string{"Public/sub", "Private/deep", "Photos/2019", "Photos/2020"} {
		os.MkdirAll(filepath.Join(base, d), 0o755)
	}
	os.WriteFile(filepath.Join(base, "Private", "secret.txt"), []byte("x"), 0o644)
	s := &localStore{base: base, strict: true, exclude: []string{"Private", "Photos/2019"}}
	names := func(p string) []string {
		l, err := s.List(p)
		if err != nil {
			t.Fatalf("List(%q): %v", p, err)
		}
		out := []string{}
		for _, e := range l {
			out = append(out, e.Name)
		}
		return out
	}
	if got := names(""); !reflect.DeepEqual(got, []string{"Photos", "Public"}) {
		t.Errorf("root lists %v", got)
	}
	if got := names("Photos"); !reflect.DeepEqual(got, []string{"2020"}) {
		t.Errorf("Photos lists %v", got)
	}
	for _, p := range []string{"Private", "Private/secret.txt", "PRIVATE/secret.txt", "Photos/2019", "Public/../Private"} {
		if _, err := s.Stat(p); err == nil {
			t.Errorf("Stat(%q) allowed", p)
		}
	}
	if err := s.Rename("Public/sub", "Private/sub"); err == nil {
		t.Error("moved a folder into an excluded one")
	}
	if _, err := s.Stat("Public/sub"); err != nil {
		t.Error(err)
	}
}
