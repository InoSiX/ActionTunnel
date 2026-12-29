package main

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// H.265 labelled VP8: the viewer's VP8 stream carries each picture whole behind a VP8 header and
// its number, and H.264 keeps a packet type of its own.
func TestWrap265GoesAsVP8(t *testing.T) {
	viewer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	viewer.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	got := make(chan []byte, 100)
	viewer.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		var pic []byte
		for {
			p, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			if tr.Codec().MimeType != webrtc.MimeTypeVP8 || len(p.Payload) < 2 {
				continue
			}
			if p.Payload[0] == 0x10 {
				pic = nil
			}
			pic = append(pic, p.Payload[1:]...)
			if p.Marker {
				got <- pic
			}
		}
	})
	offer, _ := viewer.CreateOffer(nil)
	done := webrtc.GatheringCompletePromise(viewer)
	viewer.SetLocalDescription(offer)
	<-done
	sdp := viewer.LocalDescription().SDP
	if !offerTakesWrap(sdp, true) || offerTakesWrap(sdp, false) || offerTakesWrap("m=video", true) {
		t.Fatal("offerTakesWrap is wrong")
	}
	pc.SetRemoteDescription(*viewer.LocalDescription())
	tr := newSwapTrack("h265", "screen")
	tr.wrap = true
	if _, err := pc.AddTrack(tr); err != nil {
		t.Fatal(err)
	}
	ans, _ := pc.CreateAnswer(nil)
	done = webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(ans)
	<-done
	viewer.SetRemoteDescription(*pc.LocalDescription())
	if !tr.has("h264") || !tr.has("h265") || !tr.wrapped() || tr.pt["h264"] == tr.pt["h265"] {
		t.Fatal("the track did not take VP8 for H.265 beside H.264")
	}

	key := append([]byte{0, 0, 0, 1, 0x26, 1}, bytes.Repeat([]byte{7}, 5000)...) // several packets
	end := time.After(10 * time.Second)
	for {
		if err := tr.WriteSample(media.Sample{Data: key, Duration: 20 * time.Millisecond}); err != nil {
			t.Fatal(err)
		}
		select {
		case b := <-got:
			if len(b) != wrapKeyHead+7+len(key) || b[0]&1 != 0 || string(b[wrapKeyHead:wrapKeyHead+3]) != wrapMark || !bytes.Equal(b[wrapKeyHead+7:], key) {
				t.Fatalf("the key frame came out wrong (%d bytes)", len(b))
			}
			delta := []byte{0, 0, 0, 1, 0x02, 1, 9}
			w := wrap265(delta, 77)
			if w[0]&1 != 1 || binary.BigEndian.Uint32(w[wrapDeltaHead+3:]) != 77 || !bytes.Equal(w[wrapDeltaHead+7:], delta) {
				t.Fatal("an ordinary picture is wrapped wrong")
			}
			return
		case <-time.After(20 * time.Millisecond):
		case <-end:
			t.Fatal("nothing arrived")
		}
	}
}
