package main

import (
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// 1.0.2: a viewer that offers to receive sound gets the PC's Opus packets on the audio track.
func TestRTCAudioTrack(t *testing.T) {
	viewer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	if _, err := viewer.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	viewer.CreateDataChannel("screen", nil)
	got := make(chan string, 1)
	viewer.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		p, _, err := tr.ReadRTP()
		if err == nil && len(p.Payload) > 0 {
			got <- tr.Codec().MimeType
		}
	})
	offer, _ := viewer.CreateOffer(nil)
	g := webrtc.GatheringCompletePromise(viewer)
	viewer.SetLocalDescription(offer)
	<-g
	if !rtcOfferHasAudio(viewer.LocalDescription().SDP) {
		t.Fatal("the offer's audio line was not seen")
	}
	if rtcOfferHasAudio("v=0\r\nm=video 9 UDP/TLS/RTP/SAVPF 96\r\n") {
		t.Fatal("a video-only offer was taken as audio")
	}
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if err := pc.SetRemoteDescription(*viewer.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	tr, err := rtcAddAudio(pc)
	if err != nil {
		t.Fatal(err)
	}
	ans, _ := pc.CreateAnswer(nil)
	g2 := webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(ans)
	<-g2
	if err := viewer.SetRemoteDescription(*pc.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				tr.WriteSample(media.Sample{Data: []byte{0xFC, 0xFF, 0xFE}, Duration: 20 * time.Millisecond}) // an Opus silence frame
			}
		}
	}()
	select {
	case m := <-got:
		if m != webrtc.MimeTypeOpus {
			t.Fatalf("codec %s", m)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no sound packet reached the viewer")
	}
}
