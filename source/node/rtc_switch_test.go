package main

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// One connection, one track: H.264, then H.265, then H.264 again. The viewer gets each in its
// own packet type, with sequence numbers that carry on (a jump would be dropped as a replay).
func TestSwapTrackChangesCodecInPlace(t *testing.T) {
	viewer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	plain := &atomic.Bool{}
	plain.Store(true)
	api, err := rtcSwitchAPI(webrtc.SettingEngine{}, plain)
	if err != nil {
		t.Fatal(err)
	}
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if _, err := viewer.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	type pkt struct {
		mime string
		seq  uint16
	}
	got := make(chan pkt, 1000)
	viewer.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			p, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			mime := ""
			for _, c := range viewer.GetReceivers()[0].GetParameters().Codecs {
				if uint8(c.PayloadType) == p.PayloadType {
					mime = c.MimeType
				}
			}
			select {
			case got <- pkt{mime, p.SequenceNumber}:
			default:
			}
		}
	})
	offer, _ := viewer.CreateOffer(nil)
	done := webrtc.GatheringCompletePromise(viewer)
	viewer.SetLocalDescription(offer)
	<-done
	if err := pc.SetRemoteDescription(*viewer.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	tr := newSwapTrack("h264", "screen")
	if _, err := pc.AddTrack(tr); err != nil {
		t.Fatal(err)
	}
	ans, _ := pc.CreateAnswer(nil)
	done = webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(ans)
	<-done
	viewer.SetRemoteDescription(*pc.LocalDescription())
	if !tr.has("h264") || !tr.has("h265") {
		t.Fatal("the track did not learn both codecs from the offer")
	}
	s := &rtcSession{video: tr, switchable: true, codec: "h264", input: make(chan string, 4)}
	if !s.canSwitch("h265", []string{"h265", "h264"}) || s.canSwitch("h265", []string{"h264"}) || s.canSwitch("vp9", []string{"vp9"}) {
		t.Fatal("canSwitch is wrong")
	}
	s.switchCodec("h265", "smooth")
	s.switchCodec("h265", "smooth") // asked once
	if n := len(s.input); n != 1 {
		t.Fatalf("the helper was asked %d times", n)
	}

	var last uint16
	first := true
	wait := func(want string, frame []byte) {
		t.Helper()
		end := time.After(10 * time.Second)
		for {
			if err := tr.WriteSample(media.Sample{Data: frame, Duration: 20 * time.Millisecond}); err != nil {
				t.Fatal(err)
			}
			select {
			case p := <-got:
				if !first && p.seq-last > 100 {
					t.Fatalf("sequence numbers jumped from %d to %d", last, p.seq)
				}
				first, last = false, p.seq
				if strings.EqualFold(p.mime, want) {
					return
				}
				time.Sleep(5 * time.Millisecond)
			case <-time.After(20 * time.Millisecond): // not connected yet: send again
			case <-end:
				t.Fatalf("no %s arrived", want)
			}
		}
	}
	h264, h265 := []byte{0, 0, 0, 1, 0x65, 1, 2, 3}, []byte{0, 0, 0, 1, 0x26, 1, 2, 3, 4}
	wait(webrtc.MimeTypeH264, h264)
	s.switched([]byte(`{"switch":"h265"}`))
	wait(webrtc.MimeTypeH265, h265)
	s.switched([]byte(`{"switch":"h264","why":"no encoder"}`))
	wait(webrtc.MimeTypeH264, h264)
	if s.codec != "h264" || s.wantCodec != "h264" {
		t.Fatalf("after the helper went back: codec %q, asked %q", s.codec, s.wantCodec)
	}
}

func TestPlayWanted(t *testing.T) {
	for _, c := range []struct {
		l           playLink
		codec, mode string
	}{
		{playLink{}, "h265", "smooth"},
		{playLink{playRoom: playRoom{H264: true, Eco: true}}, "h264", "eco"},
		{playLink{Monitor: -1}, "h264", "smooth"},
		{playLink{playRoom: playRoom{Second: 2}}, "h264", "smooth"},
	} {
		if codec, mode := playWanted(&c.l); codec != c.codec || mode != c.mode {
			t.Errorf("%+v: got %s %s, want %s %s", c.l, codec, mode, c.codec, c.mode)
		}
	}
}

func TestPlainResendLeavesRTXUnused(t *testing.T) {
	on := &atomic.Bool{}
	p := &plainResend{on: on}
	info := &interceptor.StreamInfo{MimeType: webrtc.MimeTypeH264, SSRCRetransmission: 5, PayloadTypeRetransmission: 107}
	p.BindLocalStream(info, nil)
	if info.SSRCRetransmission != 5 {
		t.Fatal("changed while off")
	}
	on.Store(true)
	p.BindLocalStream(info, nil)
	if info.SSRCRetransmission != 0 || info.PayloadTypeRetransmission != 0 {
		t.Fatal("RTX still used")
	}
}

// The viewer's report about its picture is logged here and not passed to the capture helper.
func TestViewerSaid(t *testing.T) {
	s := &rtcSession{}
	if !s.viewerSaid([]byte(`{"t":"viewer","saw":"first","ms":1200}`)) || !s.viewerSaid([]byte(`{"t":"viewer","saw":"none"}`)) {
		t.Fatal("a report was not taken")
	}
	if s.viewerSaid([]byte(`{"t":"kf"}`)) || s.viewerSaid([]byte(`x`)) {
		t.Fatal("something else was taken for a report")
	}
}
