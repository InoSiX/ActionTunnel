package main

import (
	"testing"
	"time"
)

func TestOpusDuration(t *testing.T) {
	for _, c := range []struct {
		p    []byte
		want time.Duration
	}{
		{[]byte{0xFC, 0xFF, 0xFE}, 20 * time.Millisecond}, // CELT, one frame
		{[]byte{0xF4}, 10 * time.Millisecond},
		{[]byte{0x70}, 10 * time.Millisecond}, // hybrid
		{[]byte{0x08}, 20 * time.Millisecond}, // SILK
		{[]byte{0xF5}, 20 * time.Millisecond}, // two 10 ms frames
		{[]byte{0xF7, 0x02}, 20 * time.Millisecond},
		{nil, 0},
	} {
		if got := opusDuration(c.p); got != c.want {
			t.Errorf("opusDuration(%x) = %v, want %v", c.p, got, c.want)
		}
	}
}
