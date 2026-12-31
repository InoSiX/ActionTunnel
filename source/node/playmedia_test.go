package main

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4/pkg/media"
)

func TestIsAnnexBKey(t *testing.T) {
	h264IDR := []byte{0, 0, 0, 1, 0x65, 0x88}
	h264SPS := []byte{0, 0, 1, 0x67, 0x42}
	h264P := []byte{0, 0, 0, 1, 0x41, 0x9a}
	if !isAnnexBKey("h264", h264IDR) || !isAnnexBKey("h264", h264SPS) || isAnnexBKey("h264", h264P) {
		t.Fatal("unexpected H.264 keyframe detection")
	}
	hevcIRAP := []byte{0, 0, 1, 19 << 1, 0x01}
	hevcP := []byte{0, 0, 1, 1 << 1, 0x01}
	if !isAnnexBKey("h265", hevcIRAP) || isAnnexBKey("h265", hevcP) {
		t.Fatal("unexpected H.265 keyframe detection")
	}
}

type countVideo struct {
	videoOut
	delay   time.Duration
	written atomic.Int32
}

func (c *countVideo) WriteSample(media.Sample) error {
	if c.delay > 0 {
		time.Sleep(c.delay)
	}
	c.written.Add(1)
	return nil
}

func TestVideoQueueWriteDropWaitsForKey(t *testing.T) {
	out := &countVideo{delay: 15 * time.Millisecond}
	q := newVideoQueue(out, func(int) {})
	defer q.close()

	// Fill buffer + overflow with non-key frames.
	dropped := 0
	for range 20 {
		if !q.writeDrop([]byte{0, 0, 1, 0x41}, 0, 4, false) {
			dropped++
		}
	}
	if dropped == 0 {
		t.Fatal("expected overflow frames to be dropped without blocking")
	}
	// While waitKey is set, a delta frame must still be dropped.
	if q.writeDrop([]byte{0, 0, 1, 0x41}, 0, 4, false) {
		t.Fatal("delta frame should stay dropped until keyframe")
	}
	// Wait briefly for queue space, then send a keyframe to resume.
	time.Sleep(40 * time.Millisecond)
	if !q.writeDrop([]byte{0, 0, 1, 0x65}, 0, 4, true) {
		t.Fatal("keyframe should clear waitKey and enqueue")
	}
}

func TestPlayEncoderFanoutAndKeyCoalesce(t *testing.T) {
	sEnc := &rtcSession{id: "enc", input: make(chan string, 16)}
	enc := &playEncoder{link: "L1", codec: "h264", mode: "smooth", s: sEnc, subs: map[string]*playSub{}}
	v1, v2 := &countVideo{}, &countVideo{}
	sub1 := &rtcSession{id: "s1", video: v1, input: make(chan string, 4)}
	sub2 := &rtcSession{id: "s2", video: v2, input: make(chan string, 4)}
	enc.addSub("g1", sub1)
	enc.addSub("g2", sub2)

	// Drain initial forced key asks and verify non-forced requests coalesce.
	for len(sEnc.input) > 0 {
		<-sEnc.input
	}
	enc.askKeyFrame(false)
	enc.askKeyFrame(false)
	enc.askKeyFrame(false)
	if len(sEnc.input) != 0 {
		t.Fatalf("expected coalesced key ask within cooldown, got %d", len(sEnc.input))
	}

	// One encoded frame should fan out to both subscribers.
	enc.fanoutVideo([]byte{0, 0, 0, 1, 0x65, 0x88}, 6)
	enc.stop("done")
	if v1.written.Load() != 1 || v2.written.Load() != 1 {
		t.Fatalf("expected both subscribers to receive 1 frame, got %d and %d", v1.written.Load(), v2.written.Load())
	}
}

func TestPlayP1FreeSlotMapping(t *testing.T) {
	playHub.Lock()
	defer playHub.Unlock()
	l := &playLink{ID: "P1T", Exp: time.Now().Add(time.Hour).Unix(), Created: time.Now().Unix(), P1Free: true}
	playHub.links, playHub.guests = map[string]*playLink{"P1T": l}, map[string]*playGuest{}
	g1 := &playGuest{sid: "g1", link: "P1T", joined: 1}
	g2 := &playGuest{sid: "g2", link: "P1T", joined: 2}
	playHub.guests["g1"], playHub.guests["g2"] = g1, g2

	if s := playNextSlotLocked("P1T"); s != 1 {
		t.Fatalf("expected slot 1 when P1 is unassigned, got %d", s)
	}
	g1.slot = 1
	if idx := playPadIndex(l, g1.slot); idx != 0 {
		t.Fatalf("expected pad index 0 for P1 guest, got %d", idx)
	}
	if s := playNextSlotLocked("P1T"); s != 2 {
		t.Fatalf("expected slot 2 next, got %d", s)
	}
	g2.slot = 2
	if idx := playPadIndex(l, g2.slot); idx != 1 {
		t.Fatalf("expected pad index 1 for P2 guest, got %d", idx)
	}
	l.P1Free = false
	if idx := playPadIndex(l, 2); idx != 0 {
		t.Fatalf("expected pad index 0 for P2 when P1 is assigned to host, got %d", idx)
	}
}
