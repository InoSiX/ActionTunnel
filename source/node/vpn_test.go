package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// A client reaches a web server on the holder's network through the tunnel.
func TestVPNForwarding(t *testing.T) {
	// a LAN address of this machine (loopback is refused by the client's stack, as on a phone)
	host := ""
	for _, n := range localNets() {
		host = n.IP
	}
	if host == "" {
		t.Skip("no LAN address")
	}
	ln, _ := net.Listen("tcp", host+":0")
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello through the tunnel") }))
	sPriv, sPub := wgKeypair()
	cPriv, cPub := wgKeypair()
	st, err := newFwdTun(netip.MustParseAddr(vpnServer), vpnMTU, nil)
	if err != nil {
		t.Fatal(err)
	}
	sd := device.NewDevice(st, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	sh, _ := wgHex(sPriv)
	if err := sd.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=47199\n", sh) + peerConfig([]VPNPeerRec{{Pub: cPub, IP: "100.88.5.6"}})); err != nil {
		t.Fatal(err)
	}
	sd.Up()
	defer sd.Close()
	ct, cn, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr("100.88.5.6")}, nil, vpnMTU)
	if err != nil {
		t.Fatal(err)
	}
	cd := device.NewDevice(ct, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	ch, _ := wgHex(cPriv)
	ph, _ := wgHex(sPub)
	cd.IpcSet(fmt.Sprintf("private_key=%s\npublic_key=%s\nendpoint=127.0.0.1:47199\nallowed_ip=0.0.0.0/0\n", ch, ph))
	cd.Up()
	defer cd.Close()
	cl := &http.Client{Transport: &http.Transport{DialContext: cn.DialContext}, Timeout: 10 * time.Second}
	r, err := cl.Get("http://" + ln.Addr().String() + "/")
	if err != nil {
		ss := st.st.Stats()
		t.Logf("ip recv %d invalidDst %d invalidSrc %d malformed %d delivered %d; tcp invalid %d segs %d",
			ss.IP.PacketsReceived.Value(), ss.IP.InvalidDestinationAddressesReceived.Value(), ss.IP.InvalidSourceAddressesReceived.Value(), ss.IP.MalformedPacketsReceived.Value(), ss.IP.PacketsDelivered.Value(),
			ss.TCP.InvalidSegmentsReceived.Value(), ss.TCP.ValidSegmentsReceived.Value())
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	if string(b) != "hello through the tunnel" {
		t.Fatalf("got %q", b)
	}
	// UDP (DNS and the like) is relayed too
	uc, _ := net.ListenPacket("udp", host+":0")
	go func() {
		b := make([]byte, 100)
		n, from, _ := uc.ReadFrom(b)
		uc.WriteTo(append([]byte("echo "), b[:n]...), from)
	}()
	u, err := cn.Dial("udp", uc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	u.Write([]byte("ping"))
	u.SetReadDeadline(time.Now().Add(5 * time.Second))
	ub := make([]byte, 100)
	n, err := u.Read(ub)
	if err != nil || string(ub[:n]) != "echo ping" {
		t.Fatalf("udp: %q %v", ub[:n], err)
	}
	// name lookups sent to the holder's tunnel address are answered by the holder (0.6.2)
	rs := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return cn.DialContext(ctx, "udp", vpnServer+":53")
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	ips, err := rs.LookupHost(ctx, "localhost")
	cancel()
	if err != nil || len(ips) == 0 {
		t.Fatalf("dns through the tunnel: %v %v", ips, err)
	}
	t.Logf("dns: localhost = %v", ips)
	// a closed port is refused at once, not after a timeout
	t0 := time.Now()
	if _, err := cn.Dial("tcp", host+":1"); err == nil || time.Since(t0) > 5*time.Second {
		t.Fatalf("closed port: %v after %s", err, time.Since(t0))
	}
}
