package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"math/big"
	"net"
	"sync"
	"testing"
	"time"
)

func TestMumbleServerRelaysVoice(t *testing.T) {
	allowLoopbackDial(t)
	cert, err := selfSignedForTest()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{}
	a.node.SiteKey = make([]byte, 32)
	a.db.Recs = map[string]*Record{}
	ud, _ := json.Marshal(UserRec{Name: "six", Status: "active"})
	a.db.Recs[rkey("user", "six")] = &Record{Kind: "user", ID: "six", Data: ud}
	ms := newMumbleServer(a)
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go ms.serve(c)
		}
	}()
	type got struct {
		mu    sync.Mutex
		ready bool
		voice [][]byte
	}
	join := func(dev string) (*mumbleConn, *got) {
		g := &got{}
		mc, err := mumbleDial(l.Addr().String(), "six@"+dev, mumbleTicket(a.node.SiteKey, "six", dev), "")
		if err != nil {
			t.Fatal(err)
		}
		mc.out = func(v any) {
			if m, ok := v.(map[string]any); ok && m["t"] == "ready" {
				g.mu.Lock()
				g.ready = true
				g.mu.Unlock()
			}
		}
		mc.voice = func(b []byte) { g.mu.Lock(); g.voice = append(g.voice, b); g.mu.Unlock() }
		go mc.reader()
		return mc, g
	}
	wait := func(f func() bool) bool {
		for i := 0; i < 100; i++ {
			if f() {
				return true
			}
			time.Sleep(20 * time.Millisecond)
		}
		return false
	}
	a1, g1 := join("pc")
	a2, g2 := join("phone")
	defer a1.close()
	defer a2.close()
	if !wait(func() bool {
		g1.mu.Lock()
		g2.mu.Lock()
		ok := g1.ready && g2.ready
		g2.mu.Unlock()
		g1.mu.Unlock()
		return ok
	}) {
		t.Fatal("not both signed in")
	}
	a1.voiceOut([]byte{1, 2, 3, 4}, true)
	if !wait(func() bool { g2.mu.Lock(); defer g2.mu.Unlock(); return len(g2.voice) == 1 }) {
		t.Fatal("voice not relayed")
	}
	v := g2.voice[0]
	if sess := uint32(v[0])<<24 | uint32(v[1])<<16 | uint32(v[2])<<8 | uint32(v[3]); sess != a1.session.Load() || v[4] != 1 || string(v[5:]) != "\x01\x02\x03\x04" {
		t.Fatalf("bad frame %v (sender %d)", v, a1.session.Load())
	}
	g1.mu.Lock()
	if len(g1.voice) != 0 {
		t.Fatal("echoed to the sender")
	}
	g1.mu.Unlock()
	// a wrong ticket is refused
	bad, err := mumbleDial(l.Addr().String(), "x", "at1:six:pc:1:00", "")
	if err == nil {
		bad.out = func(any) {}
		if bad.reader() == nil {
			t.Fatal("bad ticket accepted")
		}
	}
	_ = net.IPv4len
}

func selfSignedForTest() (tls.Certificate, error) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}, nil
}
