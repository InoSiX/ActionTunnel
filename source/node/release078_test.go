package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 0.7.8: a sync without subfolders sees only the files directly in the folder
func TestFolderSyncFlatWalk(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "top.txt"), []byte("a"), 0o644)
	os.MkdirAll(filepath.Join(d, "sub", "deeper"), 0o755)
	os.WriteFile(filepath.Join(d, "sub", "in.txt"), []byte("b"), 0o644)
	os.WriteFile(filepath.Join(d, "sub", "deeper", "x.txt"), []byte("c"), 0o644)
	st := &localStore{base: d, strict: true}
	flat, all := map[string]Entry{}, map[string]Entry{}
	if err := fsyncWalk(st, "", "", flat, fsyncFlat); err != nil {
		t.Fatal(err)
	}
	if err := fsyncWalk(st, "", "", all, 0); err != nil {
		t.Fatal(err)
	}
	if len(flat) != 1 || flat["top.txt"].Name == "" {
		t.Fatalf("flat walk: %v", flat)
	}
	if len(all) != 3 {
		t.Fatalf("full walk: %v", all)
	}
}

func TestDNSAdviceStaleAndPrivate(t *testing.T) {
	ans := []dnsAnswer{
		{Server: "system", Label: "This device's DNS", Answers: []string{"203.0.113.9"}},
		{Server: "1.1.1.1:53", Label: "Cloudflare (public)", Answers: []string{"203.0.113.9"}},
	}
	a := strings.Join(dnsAdvice("home.example.com", 47110, "198.51.100.7", true, ans, nil), " ")
	if !strings.Contains(a, "out of date") {
		t.Fatal(a)
	}
	ans[1].Answers = []string{"192.168.1.5"}
	a = strings.Join(dnsAdvice("home.example.com", 47110, "", true, ans, nil), " ")
	if !strings.Contains(a, "home-network address") || !strings.Contains(a, "something else") {
		t.Fatal(a)
	}
	nx := []dnsAnswer{{Server: "1.1.1.1:53", Label: "Cloudflare (public)", NX: true, Error: "x"}}
	if a := strings.Join(dnsAdvice("nope.example.com", 443, "", false, nx, nil), " "); !strings.Contains(a, "does not exist") {
		t.Fatal(a)
	}
}
