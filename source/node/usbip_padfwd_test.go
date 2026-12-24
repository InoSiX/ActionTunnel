package main

import (
	"testing"
	"time"
)

func TestUsbPadFwd(t *testing.T) {
	old := usbPadFwdQuiet
	usbPadFwdQuiet = 200 * time.Millisecond
	defer func() { usbPadFwdQuiet = old }()

	s := &usbSess{BusID: "9-9", Name: "pad", PeerName: "ROG"}
	usbPadFwdAdd(s)
	if usbSessBusy("9-9") != "ROG" {
		t.Fatal("a forwarded controller is not shown as in use")
	}
	for i := 0; i < 5; i++ {
		time.Sleep(80 * time.Millisecond)
		if !usbPadFwdKeep(s.ID) {
			t.Fatal("ended while the app was still sending")
		}
	}
	time.Sleep(500 * time.Millisecond)
	if usbPadFwdKeep(s.ID) || usbSessBusy("9-9") != "" {
		t.Fatal("stayed after the app went quiet")
	}

	s = &usbSess{BusID: "9-9", PeerName: "ROG"}
	usbPadFwdAdd(s)
	if !usbSessEnd(s.ID) || usbPadFwdKeep(s.ID) {
		t.Fatal("unplugging it did not end it")
	}
}
