package main

import (
	"encoding/binary"
	"net"
	"testing"
	"time"
)

func TestVNCClipboardText(t *testing.T) {
	if got := vncClipText([]byte("sudo ls\n\xc3\xa9 \xe2\x82\xac")); got != "sudo ls\né €" {
		t.Errorf("UTF-8: %q", got)
	}
	if got := vncClipText([]byte("caf\xe9")); got != "café" {
		t.Errorf("Latin-1: %q", got)
	}
}

func TestVNCClientCutText(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	c := newVNCClient(a, nil, nil, "smooth", "test", true)
	got := make(chan string, 1)
	c.clip = func(s string) bool { got <- s; return true }
	go c.reader()
	m := binary.BigEndian.AppendUint32([]byte{6, 0, 0, 0}, 5)
	go b.Write(append(m, "hello"...))
	select {
	case s := <-got:
		if s != "hello" {
			t.Errorf("got %q", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no clipboard text")
	}
}

// What is copied on the desktop goes to the viewer once, and what the viewer sent does not come back.
func TestVNCServerCutText(t *testing.T) {
	c := newVNCClient(nil, nil, nil, "smooth", "test", true)
	c.copied("a\r\nb")
	if c.cut == nil || *c.cut != "a\nb" {
		t.Fatalf("not queued: %v", c.cut)
	}
	c.cut = nil
	c.copied("a\nb")
	if c.cut != nil {
		t.Errorf("the same text went twice")
	}
	if got := string(vncCutText("caf\u00e9")); got != "\x03\x00\x00\x00\x00\x00\x00\x04caf\xe9" {
		t.Errorf("Latin-1: %q", got)
	}
	if got := string(vncCutText("\u20ac")); got != "\x03\x00\x00\x00\x00\x00\x00\x03\xe2\x82\xac" {
		t.Errorf("UTF-8: %q", got)
	}
}
