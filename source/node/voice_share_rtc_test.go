package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
)

// Pictures come out whole and in order; after a packet that never comes, the ones that build
// on it are held back until the next full picture.
func TestH264Join(t *testing.T) {
	var pay codecs.H264Payloader
	seq := uint16(65530) // the numbers wrap during the test
	nal := func(kind byte, n int) []byte {
		return append([]byte{0, 0, 0, 1, 0x60 | kind}, bytes.Repeat([]byte{0x11}, n)...)
	}
	pkts := func(au ...[]byte) (out []*rtp.Packet) {
		for _, pl := range pay.Payload(1200, bytes.Join(au, nil)) {
			out = append(out, &rtp.Packet{Header: rtp.Header{SequenceNumber: seq}, Payload: pl})
			seq++
		}
		out[len(out)-1].Marker = true
		return out
	}
	full := func() []*rtp.Packet { return pkts(nal(7, 10), nal(8, 4), nal(5, 3000)) }

	var j h264Join
	var got [][]byte
	asked := false
	now := time.Now()
	feed := func(p ...*rtp.Packet) {
		for _, q := range p {
			f, k := j.add(q, now)
			got, asked = append(got, f...), asked || k
		}
	}
	expect := func(what string, flags ...byte) {
		t.Helper()
		if len(got) != len(flags) {
			t.Fatalf("%s: %d pictures, want %d", what, len(got), len(flags))
		}
		for i, f := range got {
			if f[0] != flags[i] {
				t.Fatalf("%s: picture %d marked %d, want %d", what, i, f[0], flags[i])
			}
		}
		got = nil
	}

	feed(full()...)
	expect("a full picture", 1)
	d := pkts(nal(1, 3000))
	feed(d[1], d[0])
	feed(&rtp.Packet{Header: rtp.Header{SequenceNumber: seq}}) // fill only
	seq++
	feed(d[2:]...)
	expect("out of order", 0)

	lost := pkts(nal(1, 3000))
	feed(lost[1:]...)
	after := pkts(nal(1, 100))
	feed(after...)
	expect("waiting for the lost packet")
	now = now.Add(sharePubWait + time.Millisecond)
	feed(pkts(nal(1, 100))...)
	expect("given up")
	if !asked {
		t.Fatal("no full picture asked for")
	}
	feed(pkts(nal(1, 100))...)
	expect("builds on the lost one")
	feed(full()...)
	expect("the next full picture", 1)
}
