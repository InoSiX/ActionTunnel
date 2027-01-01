package main

// Video pictures are written from a goroutine of their own: WriteSample sleeps between bursts
// of a large picture, which must not hold up the sound and rumble that arrive behind it.

import (
	"encoding/binary"
	"sync"
	"time"
)

type queuedVideo struct {
	data    []byte
	gap     time.Duration
	size    int
	drained chan struct{} // not a picture: closed when all before it are written
}

type videoQueue struct {
	ch      chan queuedVideo
	done    chan struct{}
	mu      sync.Mutex
	closed  bool
	waitKey bool // shared fan-out: after an overflow, skip delta frames until the next keyframe
}

func newVideoQueue(t videoOut, passed func(int)) *videoQueue {
	q := &videoQueue{ch: make(chan queuedVideo, 8), done: make(chan struct{})}
	go func() {
		defer close(q.done)
		for v := range q.ch {
			if v.drained != nil {
				close(v.drained)
			} else if writeVideoFrame(t, v.data, v.gap) == nil {
				passed(v.size)
			}
		}
	}()
	return q
}

// isAnnexBKey reports whether an Annex-B access unit starts a decodable sequence (keyframe).
func isAnnexBKey(codec string, b []byte) bool {
	if codec == "av1" {
		return av1KeyFrame(b)
	}
	if codec == "h265" {
		return hevcKeyFrame(b)
	}
	for i := 0; i+3 < len(b); i++ {
		if b[i] != 0 || b[i+1] != 0 {
			continue
		}
		var n int
		if b[i+2] == 1 {
			n = i + 3
		} else if i+4 < len(b) && b[i+2] == 0 && b[i+3] == 1 {
			n = i + 4
		} else {
			continue
		}
		t := b[n] & 0x1f
		if t == 5 || t == 7 { // IDR or SPS
			return true
		}
		if t >= 1 && t <= 4 { // non-IDR slice
			return false
		}
		i = n
	}
	return false
}

// write queues one picture; it waits when eight are waiting already.
func (q *videoQueue) write(data []byte, gap time.Duration, size int) {
	q.ch <- queuedVideo{data: data, gap: gap, size: size}
}

// writeDrop queues one picture without blocking (for shared room fan-out).
// When the queue is full it drops frames until the next keyframe so a slow viewer
// never stalls other viewers or the encoder loop.
func (q *videoQueue) writeDrop(data []byte, gap time.Duration, size int, isKey bool) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}
	if q.waitKey {
		if !isKey {
			return false
		}
		q.waitKey = false
	}
	select {
	case q.ch <- queuedVideo{data: data, gap: gap, size: size}:
		return true
	default:
		q.waitKey = true
		return false
	}
}

// drain returns once every picture queued so far has been written.
func (q *videoQueue) drain() {
	c := make(chan struct{})
	q.ch <- queuedVideo{drained: c}
	<-c
}

// close writes what is left and ends the goroutine.
func (q *videoQueue) close() {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.closed = true
	close(q.ch)
	q.mu.Unlock()
	<-q.done
}

// av1KeyFrame: the packet carries a sequence header (OBU type 1), which the hardware encoder
// puts in front of every key frame.
func av1KeyFrame(b []byte) bool {
	for len(b) > 0 {
		h := b[0]
		if h>>3&15 == 1 {
			return true
		}
		i := 1
		if h&4 != 0 { // extension byte
			i++
		}
		if h&2 == 0 || i >= len(b) { // no size field: this OBU is the rest
			return false
		}
		size, n := binary.Uvarint(b[i:])
		if n <= 0 || size > uint64(len(b)-i-n) {
			return false
		}
		b = b[i+n+int(size):]
	}
	return false
}
