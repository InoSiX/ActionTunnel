package main

import (
	"bytes"
	"crypto/rand"
	"io"
	"net"
	"testing"
)

func TestUsbUDPStream(t *testing.T) {
	om, ou := rtcUPNPMap, rtcUPNPUnmap
	defer func() { rtcUPNPMap, rtcUPNPUnmap = om, ou }()
	rtcUPNPMap = func(int, int, string, string) error { return io.ErrClosedPipe }
	rtcUPNPUnmap = func(int, string) error { return nil }

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got := make(chan io.ReadWriteCloser, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			got <- nil
			return
		}
		s, _ := usbUDPAccept(nil, c, c)
		got <- s
	}()
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	near, err := usbUDPDial(nil, true, c)
	far := <-got
	if err != nil || near == nil || far == nil {
		t.Fatalf("no UDP stream: %v %v %v", err, near, far)
	}
	defer far.Close()
	sent := make([]byte, 3<<20)
	rand.Read(sent)
	go near.Write(sent)
	back := make([]byte, len(sent))
	if _, err := io.ReadFull(far, back); err != nil || !bytes.Equal(sent, back) {
		t.Fatalf("not the same bytes: %v", err)
	}
	near.Close()
	if _, err := far.Read(back); err == nil {
		t.Fatal("closing one end did not end the other")
	}
}
