package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// A whole tunnel over TCP: WireGuard client → vpnRelay → TCP → tcpBind → WireGuard server.
func TestVPNOverTCP(t *testing.T) {
	sPriv, sPub := wgKeypair()
	cPriv, cPub := wgKeypair()
	start := func(ip string, bind conn.Bind, cfg string) (*device.Device, *netstack.Net) {
		tn, nt, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr(ip)}, nil, vpnMTU)
		if err != nil {
			t.Fatal(err)
		}
		d := device.NewDevice(tn, bind, device.NewLogger(device.LogLevelSilent, ""))
		if err := d.IpcSet(cfg); err != nil {
			t.Fatal(err)
		}
		if err := d.Up(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.Close)
		return d, nt
	}
	hx := func(k string) string { h, _ := wgHex(k); return h }
	bind := &tcpBind{Bind: conn.NewDefaultBind()}
	_, snet := start("10.9.0.1", bind, fmt.Sprintf("private_key=%s\nlisten_port=0\npublic_key=%s\nallowed_ip=10.9.0.2/32\n", hx(sPriv), hx(cPub)))
	if ok, e := bind.status(); !ok {
		t.Fatal("no TCP listener: " + e)
	}
	_, port, _ := net.SplitHostPort(bind.run.ln.Addr().String())
	target := net.JoinHostPort("127.0.0.1", port)

	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	go vpnRelay(u, func() []string { return []string{target} })
	_, cnet := start("10.9.0.2", conn.NewDefaultBind(), fmt.Sprintf("private_key=%s\npublic_key=%s\nendpoint=127.0.0.1:%s\nallowed_ip=10.9.0.1/32\npersistent_keepalive_interval=1\n",
		hx(cPriv), hx(sPub), strconv.Itoa(u.LocalAddr().(*net.UDPAddr).Port)))

	l, err := snet.ListenTCP(&net.TCPAddr{Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	const size = 2 << 20
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, size)) }))
	cl := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DialContext: cnet.DialContext}}
	res, err := cl.Get("http://10.9.0.1/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if n, err := io.Copy(io.Discard, res.Body); err != nil || n != size {
		t.Fatal(n, err)
	}

	// a stranger that doesn't open with a handshake is closed at once
	c, err := net.Dial("tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	writeFrame(c, []byte("GET / HTTP/1.1"))
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil || strings.Contains(err.Error(), "timeout") {
		t.Fatal("junk connection stayed open:", err)
	}
}

func TestAllButIPs(t *testing.T) {
	skip := []netip.Addr{netip.MustParseAddr("203.0.113.7"), netip.MustParseAddr("8.8.4.4")}
	got := allButIPs(skip)
	var total uint64
	for _, s := range got {
		p := netip.MustParsePrefix(s)
		total += 1 << (32 - p.Bits())
		for _, ip := range skip {
			if p.Contains(ip) {
				t.Fatal(s, "contains", ip)
			}
		}
	}
	if total != 1<<32-2 {
		t.Fatal("covers", total)
	}
}
