package main

import (
	"bytes"
	"testing"
)

// A sharer with nobody to see them is told to stop coding, and to start again when someone watches.
func TestSharerToldWhenNobodyWatches(t *testing.T) {
	sharer := &mumbleSess{ch: 1, share: "avc1", out: make(chan []byte, 8)}
	viewer := &mumbleSess{ch: 2, video: true}
	ms := &mumbleServer{sess: map[uint32]*mumbleSess{1: sharer, 2: viewer}}
	want := func(flags []byte) {
		t.Helper()
		ms.videoCodecLocked()
		select {
		case got := <-sharer.out:
			if flags == nil || !bytes.HasSuffix(got, flags) {
				t.Fatalf("got %v, want %v", got, flags)
			}
		default:
			if flags != nil {
				t.Fatalf("nothing sent, want %v", flags)
			}
		}
	}
	want([]byte{0, 1, 0})
	want(nil)
	viewer.ch = 1
	want([]byte{0, 0, 0})
	// one who plays H.265 beside one who does not: the sharer hears both exist
	other := &mumbleSess{ch: 1, video: true, hevc: true}
	ms.sess[3] = other
	want([]byte{0, 0, 1})
	viewer.hevc = true
	want([]byte{1, 0, 0})
	viewer.video, other.video = false, false
	want([]byte{0, 1, 0})
}

// A sharer with two streams: each viewer gets the one for them, and the other stream neither
// reaches them nor makes them wait for a key frame.
func TestTwoStreamsGoToTheRightViewers(t *testing.T) {
	sharer := &mumbleSess{id: 1, ch: 1, share: "avc1", out: make(chan []byte, 8)}
	old := &mumbleSess{id: 2, ch: 1, video: true, vout: make(chan []byte, 8)}
	new265 := &mumbleSess{id: 3, ch: 1, video: true, hevc: true, vout: make(chan []byte, 8)}
	ms := &mumbleServer{sess: map[uint32]*mumbleSess{1: sharer, 2: old, 3: new265}}
	frame := func(flags byte) []byte { return []byte{0, 0, 0, 1, flags, 9} }
	for _, flags := range []byte{5, 7, 4, 6} {
		ms.vqueueLocked(old, sharer, flags&1 != 0, frame(flags))
		ms.vqueueLocked(new265, sharer, flags&1 != 0, frame(flags))
	}
	if len(old.vout) != 2 || len(new265.vout) != 2 {
		t.Fatalf("H.264 viewer got %d frames, H.265 viewer %d, want 2 each", len(old.vout), len(new265.vout))
	}
	if old.vwait[1] || new265.vwait[1] {
		t.Fatal("the other stream made a viewer wait for a key frame")
	}
}

// A viewer with the picture straight from the sharer's computer is not sent it here too; when
// that ends it starts again at a full frame.
func TestDirectViewerGetsNoFrames(t *testing.T) {
	sharer := &mumbleSess{id: 1, ch: 1, share: "avc1", out: make(chan []byte, 8)}
	viewer := &mumbleSess{id: 2, ch: 1, video: true, vout: make(chan []byte, 8)}
	ms := &mumbleServer{sess: map[uint32]*mumbleSess{1: sharer, 2: viewer}}
	send := func(flags byte) { ms.videoIn(sharer, []byte{flags, 9}) }
	ms.videoDirect(viewer, 1, true)
	send(1)
	send(0)
	if len(viewer.vout) != 0 {
		t.Fatalf("a direct viewer was sent %d frames", len(viewer.vout))
	}
	ms.videoDirect(viewer, 1, false)
	send(0)
	if len(viewer.vout) != 0 || len(sharer.out) == 0 {
		t.Fatal("back on the server: want a full frame asked for, and nothing before it")
	}
	send(1)
	send(0)
	if len(viewer.vout) != 2 {
		t.Fatalf("got %d frames after the full frame, want 2", len(viewer.vout))
	}
}
