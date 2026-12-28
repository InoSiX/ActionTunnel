package main

import (
	"bytes"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// A browser that offers the playout delay header gets pictures that carry it, when asked for.
func TestPlayoutDelaySent(t *testing.T) {
	api, err := rtcSwitchAPI(webrtc.SettingEngine{}, &atomic.Bool{})
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	host, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	if _, err := viewer.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	offer, err := viewer.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan []byte, 1)
	viewer.OnTrack(func(r *webrtc.TrackRemote, rc *webrtc.RTPReceiver) {
		p, _, err := r.ReadRTP()
		if err != nil {
			return
		}
		for _, h := range rc.GetParameters().HeaderExtensions {
			if h.URI == playoutDelayURI {
				got <- p.GetExtension(uint8(h.ID))
			}
		}
	})
	gathered := webrtc.GatheringCompletePromise(viewer)
	if err := viewer.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gathered
	tr := newSwapTrack("h264", "screen")
	tr.atOnce = true
	if err := host.SetRemoteDescription(*viewer.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	if _, err := host.AddTrack(tr); err != nil {
		t.Fatal(err)
	}
	answer, err := host.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered = webrtc.GatheringCompletePromise(host)
	if err := host.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	<-gathered
	if err := viewer.SetRemoteDescription(*host.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	for end := time.After(10 * time.Second); ; {
		select {
		case d := <-got:
			if !bytes.Equal(d, []byte{0, 0, 0}) {
				t.Fatalf("playout delay %v, want minimum and maximum 0", d)
			}
			return
		case <-end:
			t.Fatal("no picture carrying the playout delay header arrived")
		case <-time.After(20 * time.Millisecond):
			_ = tr.WriteSample(media.Sample{Data: []byte{0, 0, 0, 1, 0x65, 1, 2, 3}, Duration: 16 * time.Millisecond})
		}
	}
}
