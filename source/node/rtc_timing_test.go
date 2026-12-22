package main

import (
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// A frame must carry the time it came, also after a long still screen.
func TestVideoFrameTimestamps(t *testing.T) {
	a, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	capab, _ := rtcCodecMime("vp8")
	tr, err := webrtc.NewTrackLocalStaticSample(capab, "video", "screen")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddTrack(tr); err != nil {
		t.Fatal(err)
	}
	type pkt struct {
		ts  uint32
		seq uint16
	}
	got := make(chan pkt, 64)
	b.OnTrack(func(r *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			p, _, err := r.ReadRTP()
			if err != nil {
				return
			}
			got <- pkt{p.Timestamp, p.SequenceNumber}
		}
	})
	connected := make(chan struct{})
	a.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateConnected {
			close(connected)
		}
	})
	offer, _ := a.CreateOffer(nil)
	g := webrtc.GatheringCompletePromise(a)
	a.SetLocalDescription(offer)
	<-g
	if err := b.SetRemoteDescription(*a.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	ans, _ := b.CreateAnswer(nil)
	g = webrtc.GatheringCompletePromise(b)
	b.SetLocalDescription(ans)
	<-g
	a.SetRemoteDescription(*b.LocalDescription())
	select {
	case <-connected:
	case <-time.After(15 * time.Second):
		t.Skip("no local WebRTC path here")
	}
	frame := []byte{0x10, 0, 0, 0x9d, 0x01, 0x2a}
	gaps := []time.Duration{0, 20 * time.Millisecond, 3 * time.Second, 10 * time.Millisecond}
	var seen []pkt
	deadline := time.After(10 * time.Second)
	// the first packets can be lost while the far end starts reading: warm up
	for len(seen) == 0 {
		if err := writeVideoFrame(tr, frame, 0); err != nil {
			t.Fatal(err)
		}
		select {
		case p := <-got:
			seen = append(seen, p)
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			t.Fatal("nothing received")
		}
	}
	time.Sleep(200 * time.Millisecond)
	for len(got) > 0 {
		seen = []pkt{<-got}
	}
	prev := seen[len(seen)-1]
	for _, gap := range gaps[1:] {
		if err := writeVideoFrame(tr, frame, gap); err != nil {
			t.Fatal(err)
		}
		select {
		case p := <-got:
			if want := uint32(gap.Milliseconds() * 90); p.ts-prev.ts != want || p.seq-prev.seq != 1 {
				t.Errorf("after %v: timestamp +%d (want +%d), sequence +%d (want +1)", gap, p.ts-prev.ts, want, p.seq-prev.seq)
			}
			prev = p
		case <-deadline:
			t.Fatal("frame not received")
		}
	}
}
