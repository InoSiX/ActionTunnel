package main

// Video pictures are written from a goroutine of their own: WriteSample sleeps between bursts
// of a large picture, which must not hold up the sound and rumble that arrive behind it.

import "time"

type queuedVideo struct {
	data    []byte
	gap     time.Duration
	size    int
	drained chan struct{} // not a picture: closed when all before it are written
}

type videoQueue struct {
	ch   chan queuedVideo
	done chan struct{}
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

// write queues one picture; it waits when eight are waiting already.
func (q *videoQueue) write(data []byte, gap time.Duration, size int) {
	q.ch <- queuedVideo{data: data, gap: gap, size: size}
}

// drain returns once every picture queued so far has been written.
func (q *videoQueue) drain() {
	c := make(chan struct{})
	q.ch <- queuedVideo{drained: c}
	<-c
}

// close writes what is left and ends the goroutine.
func (q *videoQueue) close() {
	close(q.ch)
	<-q.done
}
