package main

import (
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// delayProxy relays UDP between a client and the holder, holding each datagram for
// a fixed one-way delay, like a home Wi-Fi or mobile path.
func delayProxy(t testing.TB, holder string, delay time.Duration, loss float64) string {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	up, err := net.Dial("udp4", holder)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []interface{ SetReadBuffer(int) error }{pc.(*net.UDPConn), up.(*net.UDPConn)} {
		c.SetReadBuffer(4 << 20)
	}
	var mu sync.Mutex
	var client net.Addr
	type pkt struct {
		b  []byte
		at time.Time
	}
	toH, toC := make(chan pkt, 1<<16), make(chan pkt, 1<<16)
	go func() {
		for p := range toH {
			time.Sleep(time.Until(p.at))
			up.Write(p.b)
		}
	}()
	go func() {
		for p := range toC {
			time.Sleep(time.Until(p.at))
			mu.Lock()
			c := client
			mu.Unlock()
			pc.WriteTo(p.b, c)
		}
	}()
	go func() {
		for {
			b := make([]byte, 2048)
			n, a, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			mu.Lock()
			client = a
			mu.Unlock()
			if loss > 0 && mrand.Float64() < loss {
				continue
			}
			toH <- pkt{b[:n], time.Now().Add(delay)}
		}
	}()
	go func() {
		for {
			b := make([]byte, 2048)
			n, err := up.Read(b)
			if err != nil {
				return
			}
			if loss > 0 && mrand.Float64() < loss {
				continue
			}
			toC <- pkt{b[:n], time.Now().Add(delay)}
		}
	}()
	t.Cleanup(func() { pc.Close(); up.Close() })
	return pc.LocalAddr().String()
}

// TestVPNSpeed measures TCP through the holder's user-space VPN in both directions.
// AT_VPN_SPEED=1 runs it; AT_VPN_DELAY_MS sets the one-way delay (default 10).
func TestVPNSpeed(t *testing.T) {
	if os.Getenv("AT_VPN_SPEED") == "" {
		t.Skip("AT_VPN_SPEED not set")
	}
	delay := 10 * time.Millisecond
	if v, err := strconv.Atoi(os.Getenv("AT_VPN_DELAY_MS")); err == nil {
		delay = time.Duration(v) * time.Millisecond
	}
	host := os.Getenv("AT_VPN_HOST") // a non-loopback address of this machine
	if host == "" {
		t.Skip("AT_VPN_HOST not set")
	}
	hPriv, hPub := wgKeypair()
	cPriv, cPub := wgKeypair()
	const cIP = "100.88.7.7"

	ft, err := newFwdTun(netip.MustParseAddr(vpnServer), vpnMTU, &App{})
	if err != nil {
		t.Fatal(err)
	}
	hd := device.NewDevice(ft, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	hp, _ := wgHex(hPriv)
	cpx, _ := wgHex(cPub)
	fp, _ := net.ListenPacket("udp4", "127.0.0.1:0")
	lp := fp.LocalAddr().(*net.UDPAddr).Port
	fp.Close()
	if err := hd.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=%d\npublic_key=%s\nallowed_ip=%s/32\n", hp, lp, cpx, cIP)); err != nil {
		t.Fatal(err)
	}
	hd.Up()
	defer hd.Close()
	loss, _ := strconv.ParseFloat(os.Getenv("AT_VPN_LOSS"), 64) // fraction of datagrams dropped each way
	ep := delayProxy(t, "127.0.0.1:"+strconv.Itoa(lp), delay, loss)

	tn, nt, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr(cIP)}, nil, vpnMTU)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("AT_VPN_TUNE_CLIENT") != "" {
		// the phone's kernel auto-tunes its windows; make the stand-in client do the same
		vpnTuneStack((*struct {
			ep *channel.Endpoint
			st *stack.Stack
		})(unsafe.Pointer(nt)).st)
	}
	cd := device.NewDevice(tn, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	cp, _ := wgHex(cPriv)
	hpx, _ := wgHex(hPub)
	if err := cd.IpcSet(fmt.Sprintf("private_key=%s\npublic_key=%s\nendpoint=%s\nallowed_ip=0.0.0.0/0\n", cp, hpx, ep)); err != nil {
		t.Fatal(err)
	}
	cd.Up()
	defer cd.Close()

	ln, err := net.Listen("tcp4", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	size := int64(64 << 20)
	if v, err := strconv.Atoi(os.Getenv("AT_VPN_MB")); err == nil {
		size = int64(v) << 20
	}
	mode := make(chan string, 1)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			if <-mode == "down" {
				io.CopyN(c, zeroReader{}, size)
			} else {
				io.Copy(io.Discard, c)
			}
			c.Close()
		}
	}()
	run := func(m string) {
		mode <- m
		c, err := nt.Dial("tcp4", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		var n int64
		if m == "down" {
			n, _ = io.Copy(io.Discard, c)
		} else {
			n, _ = io.CopyN(c, zeroReader{}, size)
			c.Close()
		}
		d := time.Since(start)
		t.Logf("%s: %d MB in %v = %.1f MB/s (one-way delay %v, loss %.2f%%)", m, n>>20, d.Round(time.Millisecond), float64(n)/d.Seconds()/1e6, delay, loss*100)
		c.Close()
	}
	run("down")
	run("up")
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestUDPBufLimits(t *testing.T) {
	d := t.TempDir()
	saved := udpBufFiles
	defer func() { udpBufFiles = saved }()
	udpBufFiles = [2]string{d + "/r", d + "/w"}
	os.WriteFile(udpBufFiles[0], []byte("212992\n"), 0o644)
	os.WriteFile(udpBufFiles[1], []byte("16777216\n"), 0o644)
	if !udpBufCapped() {
		t.Fatal("208 KB should count as capped")
	}
	if _, adv := (&App{}).vpnUDPBufDiag(); !strings.Contains(adv, "208 KB") {
		t.Fatalf("advice: %q", adv)
	}
	if err := raiseUDPBufLimits(); err != nil {
		t.Fatal(err)
	}
	r, w := udpBufMax()
	if r != vpnUDPBufWant || w != 16777216 {
		t.Fatalf("got %d %d: raise only, never lower", r, w)
	}
	if udpBufCapped() {
		t.Fatal("still capped")
	}
	pc, _ := net.ListenPacket("udp4", "127.0.0.1:0")
	defer pc.Close()
	if n := udpDrops(pc.LocalAddr().(*net.UDPAddr).Port); n != 0 {
		t.Fatalf("drops on a fresh socket: %d", n)
	}
}
