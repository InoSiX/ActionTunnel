package main

// ---------- a phone's screen share over WebRTC ----------
//
// The phone sends the pictures it encodes straight to the voice server, on a second data
// channel ("screen") of the connection its voice uses (voice_sfu.go). The server passes them on
// as before, and it also answers viewers' offers for that share itself, with a video track.
// Viewers need nothing new: they already ask a sharer for its picture over WebRTC (mVideoSig)
// and keep taking it from the server until one arrives.
//
// Only H.264 goes on a track; H.265 is shown from the server's frames as before.

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"time"
)

const (
	sfuChunkHead = 6       // [frame number 2][piece 2][pieces 2]
	sfuFrameMax  = 1 << 20 // like a frame on the voice connection
)

// sfuScreen puts the pieces of a sharer's frames together. A frame that loses a piece (the
// channel gives up after a moment rather than hold the rest back) spoils the pictures that
// build on it, so they are skipped up to the next key frame.
type sfuScreen struct {
	num, next, count uint16
	buf              []byte
	any              bool
	waitKey          [2]bool // by format: H.264, H.265
}

// add takes one piece and returns a whole frame ([flags][data]) when it has one, and whether
// a new key frame is needed.
func (f *sfuScreen) add(b []byte) (frame []byte, needKey bool) {
	if len(b) <= sfuChunkHead {
		return nil, false
	}
	num, piece, count := binary.BigEndian.Uint16(b), binary.BigEndian.Uint16(b[2:]), binary.BigEndian.Uint16(b[4:])
	lost := func() {
		f.waitKey, f.buf, f.count = [2]bool{true, true}, nil, 0
		needKey = true
	}
	switch {
	case piece == 0:
		if f.count != 0 || f.any && num != f.num+1 {
			lost()
		}
		f.num, f.next, f.count, f.buf, f.any = num, 0, count, f.buf[:0], true
	case num != f.num || piece != f.next || f.count == 0:
		if !f.any || num != f.num || f.count != 0 {
			lost()
			f.num, f.any = num, true
		}
		return nil, needKey
	}
	f.buf = append(f.buf, b[sfuChunkHead:]...)
	f.next++
	if len(f.buf) > sfuFrameMax {
		lost()
		return nil, needKey
	}
	if f.next < f.count {
		return nil, needKey
	}
	f.count = 0
	if len(f.buf) < 2 {
		return nil, needKey
	}
	format := int(f.buf[0]>>1) & 1
	if f.buf[0]&1 != 0 {
		f.waitKey[format] = false
	} else if f.waitKey[format] {
		return nil, needKey
	}
	return append([]byte(nil), f.buf...), needKey
}

// sfuFrameIn: a whole frame that came over WebRTC.
func (ms *mumbleServer) sfuFrameIn(s *mumbleSess, frame []byte) {
	ms.mu.Lock()
	if s.share == "" || s.cam {
		ms.mu.Unlock()
		return
	}
	if !s.sfuVideo {
		// viewers asked before the frames came this way: they ask again, and are answered here
		s.sfuVideo = true
		for id, o := range ms.sess {
			if id != s.id && o.ch == s.ch && o.video {
				sfuSigTo(o, s.id, map[string]any{"t": "end"})
			}
		}
	}
	ms.mu.Unlock()
	ms.videoIn(s, frame)
}

func sfuSigTo(o *mumbleSess, from uint32, v map[string]any) {
	js, _ := json.Marshal(v)
	o.queue(mVideoSig, append(binary.BigEndian.AppendUint32(nil, from), js...))
}

// sfuAskKey asks a sharer for a key frame, not more than a few times a second.
func (ms *mumbleServer) sfuAskKey(s *mumbleSess) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if time.Since(s.sfuKeyAt) >= 400*time.Millisecond {
		s.sfuKeyAt = time.Now()
		askSharerLocked(s)
	}
}

type sfuViewer struct {
	v    *voiceVideoPeer // nil until the offer is answered
	out  chan []byte
	done chan struct{}
}

func (w *sfuViewer) close() {
	select {
	case <-w.done:
	default:
		close(w.done)
		go w.v.close()
	}
}

// sfuVideoSigLocked: a viewer's signalling for a share whose frames come here. Says whether it
// was for the server, which then does not pass it on to the sharer.
func (ms *mumbleServer) sfuVideoSigLocked(viewer, sharer *mumbleSess, typ, sdp string) bool {
	if !sharer.sfuVideo {
		return false
	}
	switch typ {
	case "bye":
		if w := sharer.sfuViewers[viewer.id]; w != nil {
			w.close()
			delete(sharer.sfuViewers, viewer.id)
		}
	case "offer":
		if sdp == "" || sharer.sfuH265 || !strings.HasPrefix(sharer.share, "avc") || time.Since(viewer.sfuOffered[sharer.id]) < time.Second {
			return true
		}
		if viewer.sfuOffered == nil {
			viewer.sfuOffered = map[uint32]time.Time{}
		}
		viewer.sfuOffered[sharer.id] = time.Now()
		go ms.sfuVideoOpen(viewer, sharer, sdp)
	}
	return true
}

func (ms *mumbleServer) sfuVideoOpen(viewer, sharer *mumbleSess, sdp string) {
	var upnp string
	if !sfuNoUPnP.Load() {
		upnp = sfuShareMapName
	}
	v, ans, err := ms.a.voiceVideoRTCOpen(sdp, func() { ms.sfuAskKey(sharer) }, nil, upnp)
	if err != nil {
		logf("voice: WebRTC picture of %s for %s: %v (it goes the other way)", sharer.name, viewer.name, err)
		return
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if ms.sess[viewer.id] != viewer || ms.sess[sharer.id] != sharer || viewer.ch != sharer.ch || !sharer.sfuVideo || sharer.sfuH265 {
		go v.close()
		return
	}
	if old := sharer.sfuViewers[viewer.id]; old != nil {
		old.close()
	}
	w := &sfuViewer{v: v, out: make(chan []byte, 64), done: make(chan struct{})}
	if sharer.sfuViewers == nil {
		sharer.sfuViewers = map[uint32]*sfuViewer{}
	}
	sharer.sfuViewers[viewer.id] = w
	go func() {
		for {
			select {
			case <-w.done:
				return
			case f := <-w.out:
				w.v.writeH264(f[0]&1 != 0, f[1:])
			}
		}
	}()
	sfuSigTo(viewer, sharer.id, map[string]any{"t": "answer", "sdp": ans})
}

// sfuTracksLocked passes a sharer's frame to its viewers' tracks.
func (ms *mumbleServer) sfuTracksLocked(s *mumbleSess, b []byte) {
	if !s.sfuVideo {
		return
	}
	switch b[0] & 6 {
	case 2: // H.265 only now: the tracks end, and viewers take the frames again
		if !s.sfuH265 {
			s.sfuH265 = true
			ms.sfuEndViewersLocked(s)
		}
		return
	case 6: // the H.265 twin of an H.264 picture
		return
	}
	if s.sfuH265 { // H.264 again: viewers ask anew
		s.sfuH265 = false
		for id, o := range ms.sess {
			if id != s.id && o.ch == s.ch && o.video {
				sfuSigTo(o, s.id, map[string]any{"t": "end"})
			}
		}
	}
	var f []byte
	for id, w := range s.sfuViewers {
		if f == nil {
			f = append([]byte(nil), b...)
		}
		select {
		case w.out <- f:
		default: // this viewer cannot keep up: it starts again
			w.close()
			delete(s.sfuViewers, id)
			if o := ms.sess[id]; o != nil {
				sfuSigTo(o, s.id, map[string]any{"t": "end"})
			}
		}
	}
}

func (ms *mumbleServer) sfuEndViewersLocked(s *mumbleSess) {
	for id, w := range s.sfuViewers {
		w.close()
		if o := ms.sess[id]; o != nil && o.ch == s.ch {
			sfuSigTo(o, s.id, map[string]any{"t": "end"})
		}
	}
	s.sfuViewers = nil
}

// sfuVideoPruneLocked ends the tracks of shares that stopped and of viewers who left.
func (ms *mumbleServer) sfuVideoPruneLocked() {
	for _, s := range ms.sess {
		if s.share == "" || s.cam {
			s.sfuVideo, s.sfuH265 = false, false
			s.pub.close()
			s.pub = nil
		}
		for id, w := range s.sfuViewers {
			if o := ms.sess[id]; !s.sfuVideo || o == nil || o.ch != s.ch {
				w.close()
				delete(s.sfuViewers, id)
			}
		}
	}
}

// pubLive says whether this sharer's pictures come on a track.
func (ms *mumbleServer) pubLive(s *mumbleSess) bool {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return s.pub != nil && s.pub.live.Load()
}

// sfuTCPFrame: the sharer's frames come over the voice connection again.
func (ms *mumbleServer) sfuTCPFrame(s *mumbleSess) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if s.sfuVideo {
		s.sfuVideo = false
		ms.sfuEndViewersLocked(s)
	}
}
