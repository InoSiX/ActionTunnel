package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestVoiceRTCRoundTripAndFallback(t *testing.T) {
	a := newTestApp(t)
	upCh := make(chan []byte, 4)

	clientPC, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer clientPC.Close()

	ordered := false
	maxRetx := uint16(0)
	clientDC, err := clientPC.CreateDataChannel("voice", &webrtc.DataChannelInit{
		Ordered:        &ordered,
		MaxRetransmits: &maxRetx,
	})
	if err != nil {
		t.Fatal(err)
	}

	openCh := make(chan struct{}, 1)
	downCh := make(chan []byte, 4)
	clientDC.OnOpen(func() {
		select {
		case openCh <- struct{}{}:
		default:
		}
	})
	clientDC.OnMessage(func(m webrtc.DataChannelMessage) {
		downCh <- append([]byte(nil), m.Data...)
	})

	offer, err := clientPC.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered := rtcGathered(clientPC)
	if err := clientPC.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	gathered()

	srv, ansSDP, err := a.voiceRTCOpen(clientPC.LocalDescription().SDP, func(b []byte) {
		upCh <- append([]byte(nil), b...)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.close()

	if err := clientPC.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: ansSDP}); err != nil {
		t.Fatal(err)
	}

	select {
	case <-openCh:
	case <-time.After(10 * time.Second):
		t.Fatal("voice UDP data channel did not open")
	}

	// Upstream: client -> server
	up := []byte{0, 0x11, 0x22, 0x33}
	if err := clientDC.Send(up); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-upCh:
		if !bytes.Equal(got, up) {
			t.Fatalf("upstream mismatch: got %x want %x", got, up)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("upstream voice frame did not arrive")
	}

	// Downstream: server -> client
	down := []byte{0, 0, 0, 7, 0, 0x44, 0x55}
	deadline := time.Now().Add(5 * time.Second)
	for !srv.send(down) {
		if time.Now().After(deadline) {
			t.Fatal("server voiceRTCPeer.send did not become ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case got := <-downCh:
		if !bytes.Equal(got, down) {
			t.Fatalf("downstream mismatch: got %x want %x", got, down)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("downstream voice frame did not arrive")
	}

	// After close, send returns false so caller falls back silently to WS/TCP.
	srv.close()
	if srv.send(down) {
		t.Fatal("expected send to return false after close")
	}
}
