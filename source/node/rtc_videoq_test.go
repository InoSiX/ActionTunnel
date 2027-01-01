package main

import (
	"encoding/binary"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4/pkg/media"
)

type slowVideo struct {
	videoOut
	written atomic.Int32
}

func (s *slowVideo) WriteSample(media.Sample) error {
	time.Sleep(5 * time.Millisecond)
	s.written.Add(1)
	return nil
}

// A codec switch must not overtake pictures still waiting to be written.
func TestVideoQueueDrain(t *testing.T) {
	out := &slowVideo{}
	q := newVideoQueue(out, func(int) {})
	defer q.close()
	for range 6 {
		q.write([]byte{1}, 0, 1)
	}
	q.drain()
	if n := out.written.Load(); n != 6 {
		t.Fatalf("drain returned with %d of 6 pictures written", n)
	}
}

// A stick let go just after it was pushed reaches the room window with the page's next resend.
func TestPlayPadHeldBackChange(t *testing.T) {
	l := &playLink{ID: "H", Exp: time.Now().Add(time.Hour).Unix(), Created: time.Now().Unix()}
	g := &playGuest{sid: "h", link: "H", joined: 1}
	playHub.Lock()
	playHub.links, playHub.guests = map[string]*playLink{"H": l}, map[string]*playGuest{"h": g}
	playHub.Unlock()
	send := func(lx uint16) int {
		d := make([]byte, 20)
		d[0] = 'P'
		binary.LittleEndian.PutUint16(d[8:], lx)
		playPad("h", d)
		playHub.Lock()
		defer playHub.Unlock()
		return int(l.ver)
	}
	pushed := send(30000)
	if v := send(0); v != pushed {
		t.Fatalf("a stick change within 65 ms was not held back")
	}
	time.Sleep(80 * time.Millisecond)
	if v := send(0); v == pushed {
		t.Fatalf("the room window never hears that the stick was let go")
	}
}

func TestOfferTakesMain(t *testing.T) {
	for sdp, want := range map[string]bool{"a=fmtp:1 profile-level-id=42e01f": false,
		"a=fmtp:1 profile-level-id=4d001f": true, "a=fmtp:1 profile-level-id=640C1F": true} {
		if offerTakesMain(sdp) != want {
			t.Errorf("%s: want %v", sdp, want)
		}
	}
}

func TestOfferTakesHigh(t *testing.T) {
	for sdp, want := range map[string]bool{"a=fmtp:1 profile-level-id=42e01f": false,
		"a=fmtp:1 profile-level-id=4d001f": false, "a=fmtp:1 profile-level-id=640C1F": true} {
		if offerTakesHigh(sdp) != want {
			t.Errorf("%s: want %v", sdp, want)
		}
	}
}

func TestAV1KeyFrame(t *testing.T) {
	delim, seq, frame := []byte{0x12, 0}, []byte{0x0a, 2, 1, 2}, []byte{0x32, 3, 1, 2, 3}
	key := append(append(append([]byte{}, delim...), seq...), frame...)
	inter := append(append([]byte{}, delim...), frame...)
	if !av1KeyFrame(key) || av1KeyFrame(inter) || av1KeyFrame([]byte{0x32, 200}) {
		t.Fatal("AV1 key frame detection")
	}
}
