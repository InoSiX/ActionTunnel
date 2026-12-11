package main

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

func TestVaultConcurrentSaveAndBadKey(t *testing.T) {
	dir := t.TempDir()
	v := &Vault{dir: dir, key: make([]byte, 32)}
	var wg sync.WaitGroup
	errs := make(chan error, 8*20)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				if err := v.Save("test.dat", map[string]int{"g": id, "i": i}); err != nil {
					errs <- err
					return
				}
				var got map[string]int
				if err := v.Load("test.dat", &got); err != nil {
					errs <- err
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent vault save/load error: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "test.dat.tmp-*")); len(left) > 0 {
		t.Fatalf("leftover temp files: %v", left)
	}

	bad := &Vault{dir: t.TempDir(), key: []byte("short")}
	if err := bad.Save("bad.dat", map[string]int{"a": 1}); err == nil {
		t.Fatal("expected error for invalid AES key length")
	}
	if _, err := unseal([]byte("short"), append([]byte("ATv2"), make([]byte, 32)...)); err == nil {
		t.Fatal("expected unseal error for invalid AES key length")
	}
}

func TestNewRequestBadURLNoPanic(t *testing.T) {
	badURL := "http://bad\x7fhost"
	if err := newQbit(map[string]string{"url": badURL, "user": "u", "pass": "p"}).login(); err == nil {
		t.Fatal("qbit.login: expected error for invalid URL")
	}
	if _, err := newQbit(map[string]string{"url": badURL}).getText("/api/v2/app/version"); err == nil {
		t.Fatal("qbit.getText: expected error for invalid URL")
	}
	if err := newOcto(map[string]string{"url": badURL, "apikey": "k"}).do("GET", "/api/version", nil, nil); err == nil {
		t.Fatal("octo.do: expected error for invalid URL")
	}
	if _, err := asusLogin(http.DefaultClient, badURL, "u", "p", "ua"); err == nil {
		t.Fatal("asusLogin: expected error for invalid URL")
	}
	if err := newPihole(map[string]string{"url": badURL}).call6("GET", "/api/stats", nil, nil); err == nil {
		t.Fatal("pihole.call6: expected error for invalid URL")
	}
	if _, err := (updSource{base: badURL}).open("manifest.json", time.Second); err == nil {
		t.Fatal("updSource.open: expected error for invalid URL")
	}
}

func TestIRCFailLockoutAtomic(t *testing.T) {
	const ip = "198.51.100.77"
	ircFails.Lock()
	delete(ircFails.m, ip)
	ircFails.Unlock()
	defer func() {
		ircFails.Lock()
		delete(ircFails.m, ip)
		ircFails.Unlock()
	}()

	var wg sync.WaitGroup
	var allowed atomic.Int32
	var tsMu sync.Mutex
	var slots []time.Time
	start := make(chan struct{})
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if ts, ok := ircFailTake(ip); ok {
				allowed.Add(1)
				tsMu.Lock()
				slots = append(slots, ts)
				tsMu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()
	if got := allowed.Load(); got != 5 {
		t.Fatalf("allowed %d concurrent attempts, want 5", got)
	}
	// Clearing one slot (simulating a successful auth) allows one more attempt.
	ircFailClear(ip, slots[0])
	if _, ok := ircFailTake(ip); !ok {
		t.Fatal("expected attempt to succeed after clearing one slot")
	}
	if _, ok := ircFailTake(ip); ok {
		t.Fatal("expected 6th attempt to be locked out")
	}
}

func TestMumblePermissionDeniedFields(t *testing.T) {
	ms := newMumbleServer(nil)
	s := &mumbleSess{
		id:     1,
		name:   "guest",
		guest:  "g1",
		out:    make(chan []byte, 4),
		closed: make(chan struct{}),
	}
	ms.makeChannel(s, pbuf{}.uint(2, 0).str(3, "test"))
	ms.removeChannel(s, pbuf{}.uint(1, 1))

	for i := 0; i < 2; i++ {
		frame := <-s.out
		if len(frame) < 6 {
			t.Fatalf("frame %d too short", i)
		}
		if typ := binary.BigEndian.Uint16(frame[:2]); typ != mPermDenied {
			t.Fatalf("frame %d type = %d, want %d", i, typ, mPermDenied)
		}
		var reason string
		var denyType uint64
		for _, f := range pbRead(frame[6:]) {
			switch f.n {
			case 4:
				reason = string(f.b)
			case 5:
				denyType = f.v
			case 2, 6:
				t.Fatalf("frame %d used wrong protobuf field %d", i, f.n)
			}
		}
		if reason == "" || denyType != 1 {
			t.Fatalf("frame %d: got reason=%q type=%d, want non-empty reason and type=1", i, reason, denyType)
		}
	}
}

func TestSubCounterNoUnderflow(t *testing.T) {
	if got := subCounter(100, 40); got != 60 {
		t.Fatalf("subCounter(100, 40) = %d, want 60", got)
	}
	if got := subCounter(40, 40); got != 0 {
		t.Fatalf("subCounter(40, 40) = %d, want 0", got)
	}
	if got := subCounter(10, 100); got != 0 {
		t.Fatalf("subCounter(10, 100) = %d, want 0 (reset)", got)
	}
	base := uint64(1) << 33
	if got := subCounter(base+500, base); got != 500 {
		t.Fatalf("subCounter(64-bit) = %d, want 500", got)
	}
}

func TestPhoneFsDataUnblocksWhenViewerGone(t *testing.T) {
	a := &App{}
	const id = "test-phonefs-gone"
	pw := &phoneFsWait{ch: make(chan *phoneFsData), gone: make(chan struct{})}
	phoneFsMu.Lock()
	phoneFsReads[id] = pw
	phoneFsMu.Unlock()
	defer func() {
		phoneFsMu.Lock()
		delete(phoneFsReads, id)
		phoneFsMu.Unlock()
	}()
	close(pw.gone)

	done := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("PUT", "/api/phonefs/data?id="+id+"&name=a.txt&size=4", strings.NewReader("data"))
		a.hPhoneFsData(rec, req, &Ctx{Dev: "phone1"})
		done <- rec.Code
	}()
	select {
	case code := <-done:
		if code != 410 {
			t.Fatalf("status = %d, want 410", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hPhoneFsData hung after viewer left")
	}

	// Context cancellation also unblocks hPhoneFsData.
	const id2 = "test-phonefs-cancel"
	pw2 := &phoneFsWait{ch: make(chan *phoneFsData), gone: make(chan struct{})}
	phoneFsMu.Lock()
	phoneFsReads[id2] = pw2
	phoneFsMu.Unlock()
	defer func() {
		phoneFsMu.Lock()
		delete(phoneFsReads, id2)
		phoneFsMu.Unlock()
	}()
	ctx, cancel := context.WithCancel(context.Background())
	done2 := make(chan struct{})
	go func() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("PUT", "/api/phonefs/data?id="+id2+"&name=a.txt&size=4", strings.NewReader("data")).WithContext(ctx)
		a.hPhoneFsData(rec, req, &Ctx{Dev: "phone1"})
		close(done2)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("hPhoneFsData hung after request context cancelled")
	}
}

func TestFwdTunCloseNoDeadlock(t *testing.T) {
	ft, err := newFwdTun(netip.MustParseAddr("100.88.0.1"), vpnMTU, nil)
	if err != nil {
		t.Fatalf("newFwdTun: %v", err)
	}
	// Fill ft.in so a blocking WriteNotify would stall without the done channel.
	for i := 0; i < cap(ft.in); i++ {
		pkb := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData([]byte{1, 2, 3, 4})})
		v := pkb.ToView()
		pkb.DecRef()
		ft.in <- v
	}
	closed := make(chan error, 1)
	go func() {
		closed <- ft.Close()
	}()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("fwdTun.Close deadlocked with full channel")
	}
	buf := [][]byte{make([]byte, 64)}
	sizes := []int{0}
	if _, err := ft.Read(buf, sizes, 0); err != os.ErrClosed {
		t.Fatalf("Read after Close: got %v, want os.ErrClosed", err)
	}
}
