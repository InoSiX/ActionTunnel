package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// A dc265 viewer gets H.265 on the "video" channel: nothing before a key frame, whole pictures
// after it, in order.
func TestDCVideo(t *testing.T) {
	key := append([]byte{0, 0, 0, 1, 0x40, 0x01, 0x0c, 0, 0, 1, 0x26, 0x01}, bytes.Repeat([]byte{0xaa}, 150<<10)...)
	delta := []byte{0, 0, 0, 1, 0x02, 0x01, 0xd0, 0x11}
	if !hevcKeyFrame(key) || hevcKeyFrame(delta) {
		t.Fatal("key frame detection")
	}
	sdp := "m=video 9 UDP/TLS/RTP/SAVPF 96\r\na=rtpmap:96 H264/90000\r\n"
	if got := rtcPickCodec("h265", dcOfferSDP(sdp, true), []string{"h265", "h264"}); got != "h265" {
		t.Fatalf("dc265 viewer got %q", got)
	}
	if got := rtcPickCodec("h265", dcOfferSDP(sdp, false), []string{"h265", "h264"}); got != "h264" {
		t.Fatalf("track viewer without H.265 got %q", got)
	}

	viewer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	viewer.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	ch, err := viewer.CreateDataChannel("video", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan []byte, 8)
	var cur []byte
	ch.OnMessage(func(m webrtc.DataChannelMessage) {
		cur = append(cur, m.Data[1:]...)
		if m.Data[0] == 0 {
			got <- cur
			cur = nil
		}
	})
	offer, _ := viewer.CreateOffer(nil)
	g := webrtc.GatheringCompletePromise(viewer)
	viewer.SetLocalDescription(offer)
	<-g
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	v, input := &dcVideo{}, make(chan string, 8)
	opened := make(chan struct{})
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		v.open(dc, func() { askKeyFrame(input)(); close(opened) })
	})
	if err := pc.SetRemoteDescription(*viewer.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	g2 := webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(ans)
	<-g2
	if err := viewer.SetRemoteDescription(*pc.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-opened:
	case <-time.After(10 * time.Second):
		t.Fatal("the channel did not open")
	}
	if m := <-input; m != `{"t":"kf"}` {
		t.Fatalf("asked %q", m)
	}
	if v.send(delta, askKeyFrame(input)) || len(input) != 1 {
		t.Fatal("a delta frame before the key frame must be left out, with a key frame asked for")
	}
	if !v.send(key, askKeyFrame(input)) || !v.send(delta, askKeyFrame(input)) {
		t.Fatal("frames not sent")
	}
	for _, want := range [][]byte{key, delta} {
		select {
		case b := <-got:
			if !bytes.Equal(b, want) {
				t.Fatalf("got %d bytes, want %d", len(b), len(want))
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no frame reached the viewer")
		}
	}
}

func TestDCVideoStuck(t *testing.T) {
	v := &dcVideo{}
	t0 := time.Now()
	if v.stuck(false, t0.Add(time.Minute)) != "" {
		t.Fatal("before the viewer is connected nothing is wrong")
	}
	if v.stuck(true, t0) != "" || v.stuck(true, t0.Add(dcVideoStuck-time.Second)) != "" {
		t.Fatal("too early")
	}
	if v.stuck(true, t0.Add(dcVideoStuck)) == "" {
		t.Fatal("a connected viewer with no frames is stuck")
	}
	if v.stuck(true, t0.Add(2*dcVideoStuck)) != "" {
		t.Fatal("told twice")
	}
	v.restart()
	v.sent = true
	if v.stuck(true, t0) != "" || v.stuck(true, t0.Add(dcVideoStuck)) != "" {
		t.Fatal("frames went out")
	}
}
