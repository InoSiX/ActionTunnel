package main

import "testing"

func TestUsbUnplugKeys(t *testing.T) {
	nkro := make([]byte, 16)
	nkro[0], nkro[4] = 0x07, 1
	for _, d := range [][]byte{{0x07, 0, 0x18, 0, 0, 0, 0, 0}, {1, 0x70, 0, 0, 0x18, 0, 0, 0, 0}, nkro} {
		if !usbUnplugKeys(d) {
			t.Fatal("missed", d)
		}
	}
	for _, d := range [][]byte{{0x07, 0, 0x04, 0, 0, 0, 0, 0}, {0x03, 0, 0x18, 0, 0, 0, 0, 0}, {0x01, 0x18, 0, 0}, nil} {
		if usbUnplugKeys(d) {
			t.Fatal("false hit", d)
		}
	}
}

// The stream as usbipd-win / usbip-host carry it, delivered a few bytes at a time.
func TestUsbChordStream(t *testing.T) {
	hits := 0
	c := &usbChord{hit: func() { hits++ }}
	feed := func(f func([]byte), b []byte) {
		for len(b) > 0 {
			n := min(7, len(b))
			f(b[:n])
			b = b[n:]
		}
	}
	feed(c.fromUser, append(usbipOpHeader(usbipOpReqImport, 0), usbipBusID("1-2")...))
	feed(c.fromDevice, append(usbipOpHeader(usbipOpRepImport, 0), make([]byte, usbDevInfoLen)...))
	feed(c.fromUser, usbipSubmitBytes(1, 1, usbipDirIn, 0, 18, nil, nil))
	feed(c.fromDevice, usbipRetSubmitBytes(1, 0, 18, make([]byte, 18)))
	feed(c.fromUser, usbipSubmitBytes(2, 1, usbipDirOut, 1, 1, nil, []byte{1}))
	feed(c.fromDevice, usbipRetSubmitBytes(2, 0, 1, nil))
	feed(c.fromUser, usbipSubmitBytes(3, 1, usbipDirIn, 1, 8, nil, nil))
	feed(c.fromDevice, usbipRetSubmitBytes(3, 0, 8, []byte{0x07, 0, 0x18, 0, 0, 0, 0, 0}))
	if hits != 1 {
		t.Fatal("hits", hits)
	}
}

func TestUsbipPortIs(t *testing.T) {
	out := "Port 01: device in use\n           -> usbip://127.0.0.1:50000/1-23\n"
	if !usbipPortIs(out, "127.0.0.1", 50000, "1-23") || usbipPortIs(out, "127.0.0.1", 50000, "1-2") {
		t.Fatal("port match")
	}
}
