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
	want([]byte{0, 1})
	want(nil)
	viewer.ch = 1
	want([]byte{0, 0})
	viewer.video = false
	want([]byte{0, 1})
}
