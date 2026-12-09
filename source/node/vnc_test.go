package main

import (
	"net"
	"testing"
)

func fakeRFB(t *testing.T, ver string, reply []byte) []int {
	a, b := net.Pipe()
	go func() {
		b.Write([]byte(ver))
		buf := make([]byte, 12)
		b.Read(buf)
		b.Write(reply)
		b.Close()
	}()
	return rfbSecurityTypes(a)
}

func TestRFBSecurityTypes(t *testing.T) {
	if k := rfbAuthKind(fakeRFB(t, "RFB 003.008\n", []byte{2, 16, 2})); k != "vnc" {
		t.Fatal("tight+vnc:", k)
	}
	if k := rfbAuthKind(fakeRFB(t, "RFB 003.008\n", []byte{1, 129})); k != "other" {
		t.Fatal("srp only:", k)
	}
	if k := rfbAuthKind(fakeRFB(t, "RFB 003.008\n", []byte{0, 0, 0, 0, 3, 'b', 'a', 'd'})); k != "refused" {
		t.Fatal("refused:", k)
	}
	if k := rfbAuthKind(fakeRFB(t, "RFB 003.003\n", []byte{0, 0, 0, 2})); k != "vnc" {
		t.Fatal("3.3:", k)
	}
	if k := rfbAuthKind(fakeRFB(t, "RFB 003.008\n", []byte{1, 1})); k != "none" {
		t.Fatal("none:", k)
	}
}
