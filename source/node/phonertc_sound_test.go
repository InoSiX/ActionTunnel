package main

import (
	"bytes"
	"encoding/binary"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// after 1.0.4: the phone's sound ("ATA1" batches of Opus) reaches the viewer's audio track in
// stereo; without a track the phone is told to stop sending.
func TestPhoneSoundTrack(t *testing.T) {
	viewer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	if _, err := viewer.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	viewer.CreateDataChannel("screen", nil)
	got := make(chan webrtc.RTPCodecParameters, 1)
	viewer.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if p, _, err := tr.ReadRTP(); err == nil && len(p.Payload) > 0 {
			select {
			case got <- tr.Codec():
			default:
			}
		}
	})
	offer, _ := viewer.CreateOffer(nil)
	g := webrtc.GatheringCompletePromise(viewer)
	viewer.SetLocalDescription(offer)
	<-g
	sdp := viewer.LocalDescription().SDP
	if !rtcOfferHasAudio(sdp) {
		t.Fatal("offer has no Opus line")
	}
	pc, _ := webrtc.NewPeerConnection(webrtc.Configuration{})
	defer pc.Close()
	if err := pc.SetRemoteDescription(*viewer.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	s := &phoneRTC{id: "t", pc: pc, input: make(chan string, 8)}

	// no track yet: dropped, and the phone hears "sound": false
	rec := httptest.NewRecorder()
	phoneSound(rec, s, []byte{0, 3, 0xFC, 1, 2})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"sound":false`) {
		t.Fatalf("without a track: %d %s", rec.Code, rec.Body.String())
	}

	tr, err := rtcAddAudio(pc)
	if err != nil {
		t.Fatal(err)
	}
	s.audio = tr
	ans, _ := pc.CreateAnswer(nil)
	g2 := webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(ans)
	<-g2
	if err := viewer.SetRemoteDescription(*pc.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	for i := 0; i < 5; i++ {
		pkt := []byte{0xFC, 0xFF, 0xFE, byte(i)} // an Opus TOC byte and some data
		binary.Write(&b, binary.BigEndian, uint16(len(pkt)))
		b.Write(pkt)
	}
	deadline := time.After(10 * time.Second)
	for {
		rec := httptest.NewRecorder()
		phoneSound(rec, s, b.Bytes())
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"sound":true`) {
			t.Fatalf("with a track: %d %s", rec.Code, rec.Body.String())
		}
		select {
		case c := <-got:
			if !strings.EqualFold(c.MimeType, webrtc.MimeTypeOpus) || c.Channels != 2 {
				t.Fatalf("got %s/%d", c.MimeType, c.Channels)
			}
			return
		case <-deadline:
			t.Fatal("no sound reached the viewer")
		case <-time.After(100 * time.Millisecond):
		}
	}
}
