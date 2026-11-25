package main

import (
	"crypto/sha1"
	"encoding/hex"
	"testing"
)

func TestTorrentHash(t *testing.T) {
	info := "d6:lengthi12e4:name5:a.txt12:piece lengthi16384e6:pieces20:aaaaaaaaaaaaaaaaaaaae"
	tor := "d8:announce9:http://x/13:creation datei1e4:info" + info + "e"
	h, err := torrentHash([]byte(tor))
	if err != nil {
		t.Fatal(err)
	}
	want := sha1.Sum([]byte(info))
	if h != hex.EncodeToString(want[:]) {
		t.Fatalf("hash %s, want %x", h, want)
	}
	if _, err := torrentHash([]byte("not a torrent")); err == nil {
		t.Fatal("expected an error")
	}
}

func TestCheckCertRejectsGarbage(t *testing.T) {
	if checkCert([][]byte{[]byte("x")}, "h", true, true) == nil {
		t.Fatal("garbage accepted")
	}
}
