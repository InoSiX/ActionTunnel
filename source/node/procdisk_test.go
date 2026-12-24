package main

import (
	"encoding/binary"
	"testing"
)

func TestParseProcDisk(t *testing.T) {
	entry := func(pid, threads int, read, write uint64, last bool) []byte {
		ext := procInfoHead + threads*procInfoThread
		b := make([]byte, ext+64)
		le := binary.LittleEndian
		if !last {
			le.PutUint32(b, uint32(len(b)))
		}
		le.PutUint32(b[4:], uint32(threads))
		le.PutUint64(b[procInfoPID:], uint64(pid))
		le.PutUint64(b[ext:], read)
		le.PutUint64(b[ext+8:], write)
		return b
	}
	buf := append(entry(4, 3, 100, 20, false), entry(1234, 0, 5, 7, true)...)
	got := parseProcDisk(buf)
	if len(got) != 2 || got[4] != 120 || got[1234] != 12 {
		t.Fatalf("got %v", got)
	}
	// a cut-off buffer must not panic or make numbers up
	if got := parseProcDisk(buf[:procInfoHead+10]); len(got) != 0 {
		t.Fatalf("cut off: got %v", got)
	}
}
