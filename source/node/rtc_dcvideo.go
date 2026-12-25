package main

import (
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

// After 1.0.4: H.265 for the Windows app. WebView2's own WebRTC receiver crashes on an H.265
// track (159, tested on 2026-12-22 with every switch tried), but its WebCodecs decoder plays the
// same stream, so a viewer that asks (dc265) gets the frames on a data channel named "video"
// and decodes them itself. The channel is reliable and ordered; when it falls behind, frames
// are left out up to the next key frame.

const (
	dcVideoFull  = 1 << 20   // queued bytes that count as falling behind
	dcVideoClear = 256 << 10 // a key frame is asked for only once the queue is below this
)

type dcVideo struct {
	mu      sync.Mutex
	dc      *webrtc.DataChannel
	synced  bool      // a key frame went out and every frame since
	opened  bool      // the viewer's channel came up
	sent    bool      // a frame went out since the channel or the codec changed
	since   time.Time // connected with nothing going out since then
	told    bool      // the helper was told so
	lastAsk time.Time
}

// hevcKeyFrame: an Annex B access unit that starts a stream (a VPS or an IRAP picture).
func hevcKeyFrame(b []byte) bool {
	for i := 0; i+3 < len(b); i++ {
		if b[i] != 0 || b[i+1] != 0 || b[i+2] != 1 {
			continue
		}
		t := b[i+3] >> 1 & 0x3f
		if t == 32 || (t >= 16 && t <= 23) {
			return true
		}
		if t < 16 { // an ordinary picture
			return false
		}
		i += 3
	}
	return false
}

func (v *dcVideo) open(dc *webrtc.DataChannel, ask func()) {
	v.mu.Lock()
	v.dc, v.synced = dc, false
	v.mu.Unlock()
	dc.OnOpen(func() {
		v.mu.Lock()
		v.opened = true
		v.mu.Unlock()
		ask()
	})
}

// restart waits for a key frame again (the codec changed).
func (v *dcVideo) restart() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.synced, v.sent, v.told, v.since = false, false, false, time.Time{}
}

// state says, for the log, whether the channel came up.
func (v *dcVideo) state() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case v.dc == nil:
		return "the viewer made no video channel"
	case !v.opened:
		return "video channel never opened"
	}
	return "video channel " + v.dc.ReadyState().String()
}

// How long a connected viewer may get none of the H.265 frames before another codec is used.
const dcVideoStuck = 6 * time.Second

// stuck is asked after a frame was left out. It says why, once, when a connected viewer has had
// nothing at all for dcVideoStuck.
func (v *dcVideo) stuck(connected bool, now time.Time) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !connected || v.sent || v.told {
		return ""
	}
	if v.since.IsZero() {
		v.since = now
	}
	if now.Sub(v.since) < dcVideoStuck {
		return ""
	}
	v.told = true
	if v.dc == nil || v.dc.ReadyState() != webrtc.DataChannelStateOpen {
		return "the video channel did not open"
	}
	return "no key frame reached the viewer"
}

// send passes one frame on, or leaves it out; ask requests a key frame from the encoder.
func (v *dcVideo) send(frame []byte, ask func()) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.dc == nil || v.dc.ReadyState() != webrtc.DataChannelStateOpen {
		return false
	}
	queued := v.dc.BufferedAmount()
	if queued > dcVideoFull {
		v.synced = false
		return false
	}
	if !v.synced && !hevcKeyFrame(frame) {
		if queued < dcVideoClear && time.Since(v.lastAsk) > time.Second {
			v.lastAsk = time.Now()
			ask()
		}
		return false
	}
	v.synced = sendChunked(v.dc, frame) == nil
	v.sent = v.sent || v.synced
	return v.synced
}

// dcOfferSDP: for picking the codec only: a dc265 viewer takes H.265 although its offer does
// not list it.
func dcOfferSDP(sdp string, dc265 bool) string {
	if dc265 && !strings.Contains(strings.ToUpper(sdp), " H265/90000") {
		return sdp + "a=rtpmap:127 H265/90000\r\n"
	}
	return sdp
}

// askKeyFrame queues a key frame request for whoever encodes.
func askKeyFrame(input chan string) func() {
	return func() {
		select {
		case input <- `{"t":"kf"}`:
		default:
		}
	}
}
