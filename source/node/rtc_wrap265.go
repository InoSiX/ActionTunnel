package main

import (
	"encoding/binary"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"
)

// H.265 for a browser that decodes it (WebCodecs) but does not take it over WebRTC: Edge leaves it
// out of its offer, and WebView2 159 (the Windows applet) crashes on an H.265 track even when
// nothing reaches its decoder. Each picture goes on the usual video track labelled VP8, behind a
// VP8 header the browser's receiver can read. The page takes it off before the browser's VP8
// decoder (web/picture-tap.js) and decodes it itself. The network side is the usual one: UDP,
// lost packets asked for again, no queue behind a lost one.

const (
	wrapKeyHead   = 10 // a VP8 key frame's header: tag, start code, size
	wrapDeltaHead = 3
	wrapMark      = "AT5" // then the picture's number (4 bytes)
	wrapKeyEvery  = 300 * time.Millisecond
)

// wrap265 puts one H.265 picture behind a VP8 header and its number n.
func wrap265(frame []byte, n uint32) []byte {
	head := []byte{0x11, 0, 0} // bit 0: not a key frame
	if hevcKeyFrame(frame) {
		head = []byte{0x10, 0, 0, 0x9d, 0x01, 0x2a, 16, 0, 16, 0}
	}
	b := make([]byte, 0, len(head)+len(wrapMark)+4+len(frame))
	b = append(append(b, head...), wrapMark...)
	b = binary.BigEndian.AppendUint32(b, n)
	return append(b, frame...)
}

// vp8Plain cuts a wrapped picture into packets, each behind the shortest VP8 descriptor.
type vp8Plain struct{}

func (vp8Plain) Payload(mtu uint16, b []byte) [][]byte {
	var out [][]byte
	d := byte(0x10) // the picture starts here
	for len(b) > 0 {
		n := min(len(b), int(mtu)-1)
		out = append(out, append([]byte{d}, b[:n]...))
		b, d = b[n:], 0
	}
	return out
}

// offerTakesWrap: the page asked for wrapped H.265 and its browser takes VP8.
func offerTakesWrap(sdp string, asked bool) bool {
	return asked && strings.Contains(strings.ToUpper(sdp), " VP8/90000")
}

// wrapKeyAsks answers the page's requests for a key frame. The browser's own are not passed on:
// its VP8 decoder never gets a picture, so it would ask several times a second for ever.
func (s *rtcSession) wrapKeyAsks(dc *webrtc.DataChannel) {
	var last time.Time
	ask := askKeyFrame(s.input)
	dc.OnMessage(func(m webrtc.DataChannelMessage) {
		if m.IsString && string(m.Data) == `{"t":"kf"}` && time.Since(last) > wrapKeyEvery {
			last = time.Now()
			s.keyAsks.Add(1)
			ask()
		}
	})
}

// wrapped: H.265 is on now, labelled VP8.
func (t *swapTrack) wrapped() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.wrap && t.cur == "h265"
}
