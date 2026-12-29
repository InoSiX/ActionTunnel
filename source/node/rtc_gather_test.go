package main

import (
	"net"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// A relay that never answers (its internet name, from inside the home) does not hold up a
// controller's connection.
func TestDeadRelayDoesNotDelay(t *testing.T) {
	dead, err := net.ListenPacket("udp4", "127.0.0.1:0") // nobody reads it
	if err != nil {
		t.Fatal(err)
	}
	defer dead.Close()
	p, err := usbNewPeer([]webrtc.ICEServer{{URLs: []string{"turn:" + dead.LocalAddr().String() + "?transport=udp"}, Username: "u", Credential: "p"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	if _, err := p.pc.CreateDataChannel("usb", nil); err != nil {
		t.Fatal(err)
	}
	o, err := p.pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := p.local(o); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2500*time.Millisecond {
		t.Errorf("waited %v", d)
	}
}
