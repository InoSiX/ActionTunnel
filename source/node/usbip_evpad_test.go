package main

import (
	"encoding/binary"
	"testing"
)

func TestEvdevPadWire(t *testing.T) {
	p := &evPad{rng: map[uint16][2]int32{0: {0, 255}, 2: {0, 255}}}
	p.event(padEvKey, 0x130, 1) // cross
	p.event(padEvKey, 0x134, 1) // square
	p.event(padEvAbs, 17, -1)   // d-pad up
	p.event(padEvAbs, 2, 255)   // left trigger
	p.event(padEvAbs, 0, 0)     // stick left
	b := p.wire()
	if got := binary.LittleEndian.Uint32(b[4:]); got != 1<<0|1<<2|1<<12|1<<6 {
		t.Fatalf("buttons %b", got)
	}
	if b[8] != 255 || int16(binary.LittleEndian.Uint16(b[10:])) != -32767 {
		t.Fatalf("trigger %d stick %d", b[8], int16(binary.LittleEndian.Uint16(b[10:])))
	}
	x := &evPad{xbox: true}
	x.event(padEvKey, 0x133, 1) // xpad's X
	if x.btn != 1<<2 {
		t.Fatalf("xbox X: %b", x.btn)
	}
}
