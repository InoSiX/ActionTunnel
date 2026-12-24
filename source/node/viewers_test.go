package main

import (
	"net"
	"testing"
)

func TestVNCViewerIsListedWhileServed(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	seen, gone := vncWatch(a, "Sam")
	go func() { buf := make([]byte, 8); b.Read(buf) }()
	if _, err := seen.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	l := viewersNow()
	if len(l) != 1 || l[0].Who != "Sam" || l[0].Kind != "vnc" || l[0].Bytes != 5 {
		t.Fatalf("listed: %+v", l)
	}
	gone()
	if l := viewersNow(); len(l) != 0 {
		t.Fatalf("still listed: %+v", l)
	}
}
