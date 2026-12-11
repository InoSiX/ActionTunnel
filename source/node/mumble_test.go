package main

import (
	"os"
	"sync"
	"testing"
	"time"
)

func TestMumbleVarint(t *testing.T) {
	for _, v := range []uint64{0, 5, 127, 128, 16383, 16384, 2097151, 2097152, 1 << 27, 1 << 31, 1 << 40} {
		b := mvarintPut(nil, v)
		got, n := mvarintGet(b)
		if got != v || n != len(b) {
			t.Errorf("%d: got %d (%d of %d bytes)", v, got, n, len(b))
		}
	}
}

// MUMBLE_TEST=127.0.0.1:64738 runs this against a real server.
func TestMumbleLive(t *testing.T) {
	addr := os.Getenv("MUMBLE_TEST")
	if addr == "" {
		t.Skip("no server")
	}
	type rec struct {
		sync.Mutex
		ev    []map[string]any
		voice [][]byte
	}
	open := func(name string) (*mumbleConn, *rec) {
		r := &rec{}
		m, err := mumbleDial(addr, name, "", "")
		if err != nil {
			t.Fatal(err)
		}
		m.out = func(v any) { r.Lock(); r.ev = append(r.ev, v.(map[string]any)); r.Unlock() }
		m.voice = func(b []byte) { r.Lock(); r.voice = append(r.voice, b); r.Unlock() }
		go m.reader()
		return m, r
	}
	wait := func(r *rec, f func() bool) bool {
		for i := 0; i < 50; i++ {
			r.Lock()
			ok := f()
			r.Unlock()
			if ok {
				return true
			}
			time.Sleep(100 * time.Millisecond)
		}
		return false
	}
	a, ra := open("alice")
	defer a.close()
	b, rb := open("bob")
	defer b.close()
	if !wait(ra, func() bool { return a.session.Load() != 0 }) || !wait(rb, func() bool { return b.session.Load() != 0 }) {
		t.Fatal("no ServerSync")
	}
	if !wait(ra, func() bool { a.mu.Lock(); defer a.mu.Unlock(); return len(a.users) >= 2 && len(a.chans) >= 1 }) {
		t.Fatal("users/channels not received")
	}
	a.send(mTextMessage, pbuf{}.uint(3, 0).str(5, "hi bob"))
	if !wait(rb, func() bool {
		for _, e := range rb.ev {
			if e["t"] == "text" && e["text"] == "hi bob" && e["from"] == "alice" {
				return true
			}
		}
		return false
	}) {
		t.Fatalf("text not received: %v", rb.ev)
	}
	frame := []byte{0xF8, 0xFF, 0xFE} // an Opus frame (silence)
	for i := 0; i < 5; i++ {
		a.voiceOut(frame, i == 4)
		time.Sleep(20 * time.Millisecond)
	}
	if !wait(rb, func() bool { return len(rb.voice) >= 3 }) {
		t.Fatal("voice not received")
	}
	rb.Lock()
	v := rb.voice[0]
	rb.Unlock()
	if string(v[5:]) != string(frame) {
		t.Fatalf("frame changed: %x", v)
	}
}
