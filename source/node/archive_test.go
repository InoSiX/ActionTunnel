package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestArchives(t *testing.T) {
	d := t.TempDir()
	zp := filepath.Join(d, "a.zip")
	f, _ := os.Create(zp)
	zw := zip.NewWriter(f)
	for _, n := range []string{"docs/readme.txt", "docs/sub/b.txt", "../evil.txt", "top.bin"} {
		w, _ := zw.Create(n)
		w.Write([]byte("hello " + n))
	}
	zw.Close()
	f.Close()
	tp := filepath.Join(d, "a.tar.gz")
	f, _ = os.Create(tp)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "x/", Typeflag: tar.TypeDir, Mode: 0o755})
	tw.WriteHeader(&tar.Header{Name: "x/y.txt", Typeflag: tar.TypeReg, Size: 3, Mode: 0o644})
	tw.Write([]byte("abc"))
	tw.WriteHeader(&tar.Header{Name: "x/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	tw.Close()
	gz.Close()
	f.Close()

	names := map[string]string{}
	err := walkArchive(zp, "a.zip", func(e arcEntry, r io.Reader) error {
		b, _ := io.ReadAll(r)
		names[e.Name] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, bad := names["evil.txt"]; bad || len(names) != 3 || names["docs/sub/b.txt"] != "hello docs/sub/b.txt" {
		t.Fatalf("zip: %v", names)
	}
	got := []string{}
	if err := walkArchive(tp, "a.tar.gz", func(e arcEntry, r io.Reader) error { got = append(got, e.Name); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1] != "x/y.txt" {
		t.Fatalf("tar: %v (the link must be left out)", got)
	}
	if !arcWanted([]string{"docs"}, "docs/sub/b.txt") || arcWanted([]string{"docs"}, "docsx/a") || !arcWanted(nil, "z") {
		t.Fatal("arcWanted")
	}
}
