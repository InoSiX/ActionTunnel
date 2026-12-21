package main

import (
	"bytes"
	"encoding/binary"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// after 1.0.3: the codec a phone viewer gets, from the phone's encoders and the viewer's offer.
func TestPhonePickCodec(t *testing.T) {
	sdp := "m=video 9 UDP/TLS/RTP/SAVPF 96 98\r\na=rtpmap:96 H264/90000\r\na=rtpmap:98 H265/90000\r\n"
	only264 := "m=video 9 UDP/TLS/RTP/SAVPF 96\r\na=rtpmap:96 H264/90000\r\n"
	both := map[string]any{"v": 1.0, "h264": true, "h265": true}
	avc := map[string]any{"v": 1.0, "h264": true, "h265": false}
	cases := []struct {
		want, sdp string
		caps      map[string]any
		out       string
	}{
		{"h265", sdp, both, "h265"},
		{"h265", sdp, avc, "h264"},      // no HEVC encoder on the phone
		{"h265", only264, both, "h264"}, // the browser has no H.265
		{"h264", sdp, both, "h264"},
		{"jpeg", sdp, both, ""},
		{"h264", sdp, nil, "h264"}, // no report yet: H.264 (an older app answers "jpeg")
		{"h265", sdp, nil, "h265"},
		{"h265", only264, nil, "h264"},
		{"h264", "v=0\r\n", both, ""},
	}
	for _, c := range cases {
		if got := phonePickCodec(c.want, c.sdp, c.caps); got != c.out {
			t.Errorf("phonePickCodec(%q, caps %v) = %q, want %q", c.want, c.caps, got, c.out)
		}
	}
}

// Fast capture batches reach the viewer's video track as RTP, H.264 and H.265 alike.
func TestPhoneVideoTrack(t *testing.T) {
	for _, codec := range []string{"h264", "h265"} {
		t.Run(codec, func(t *testing.T) { phoneVideoTrack(t, codec) })
	}
}

func phoneVideoTrack(t *testing.T, codec string) {
	viewer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	if _, err := viewer.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	viewer.CreateDataChannel("screen", nil)
	got := make(chan string, 1)
	viewer.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		p, _, err := tr.ReadRTP()
		if err == nil && len(p.Payload) > 0 {
			select {
			case got <- tr.Codec().MimeType:
			default:
			}
		}
	})
	offer, _ := viewer.CreateOffer(nil)
	g := webrtc.GatheringCompletePromise(viewer)
	viewer.SetLocalDescription(offer)
	<-g
	caps := map[string]any{"v": 1.0, "h264": true, "h265": true}
	vc := phonePickCodec(codec, viewer.LocalDescription().SDP, caps)
	if vc != codec {
		t.Fatalf("picked %q for %q", vc, codec)
	}
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if err := pc.SetRemoteDescription(*viewer.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	s := &phoneRTC{id: "t", pc: pc, input: make(chan string, 8)}
	s.addVideo(pc, vc)
	if s.video == nil {
		t.Fatal("no video track")
	}
	ans, _ := pc.CreateAnswer(nil)
	g2 := webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(ans)
	<-g2
	if err := viewer.SetRemoteDescription(*pc.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	// an Annex B access unit: parameter sets + a slice (enough for the packetizer)
	var au []byte
	if codec == "h265" {
		au = []byte{0, 0, 0, 1, 0x40, 0x01, 0x0c, 0, 0, 0, 1, 0x42, 0x01, 0x01, 0, 0, 0, 1, 0x44, 0x01, 0xc0, 0, 0, 0, 1, 0x26, 0x01, 0xaf, 0x11, 0x22}
	} else {
		au = []byte{0, 0, 0, 1, 0x67, 0x42, 0xe0, 0x1f, 0, 0, 0, 1, 0x68, 0xce, 0x3c, 0x80, 0, 0, 0, 1, 0x65, 0x88, 0x84, 0x11, 0x22}
	}
	batch := func(n int) []byte {
		var b bytes.Buffer
		b.WriteString("ATV1")
		for i := 0; i < n; i++ {
			b.WriteByte(1)
			binary.Write(&b, binary.BigEndian, uint32(16667))
			binary.Write(&b, binary.BigEndian, uint32(len(au)))
			b.Write(au)
		}
		return b.Bytes()
	}
	a := &App{}
	deadline := time.After(10 * time.Second)
	for {
		rec := httptest.NewRecorder()
		a.phoneVideoFrames(rec, s, batch(3)[4:])
		if rec.Code != 200 {
			t.Fatalf("frames answer %d: %s", rec.Code, rec.Body.String())
		}
		select {
		case mt := <-got:
			want := webrtc.MimeTypeH264
			if codec == "h265" {
				want = webrtc.MimeTypeH265
			}
			if mt != want {
				t.Fatalf("viewer got %s, want %s", mt, want)
			}
			if s.frames.Load() < 3 {
				t.Fatalf("only %d frames counted", s.frames.Load())
			}
			return
		case <-deadline:
			t.Fatal("no video reached the viewer")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// A broken batch is refused, not half read.
func TestPhoneVideoBadBatch(t *testing.T) {
	s := &phoneRTC{id: "t", input: make(chan string, 1)}
	tr, _ := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000}, "video", "x")
	s.video = tr
	rec := httptest.NewRecorder()
	(&App{}).phoneVideoFrames(rec, s, []byte{1, 0, 0, 0, 10, 0, 0, 0xff, 0xff, 1, 2})
	if rec.Code != 400 {
		t.Fatalf("got %d for a broken batch", rec.Code)
	}
}
