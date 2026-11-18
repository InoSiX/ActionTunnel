package main

import (
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// With AT_VPN_CONF set to a configuration from /api/vpn/peer and AT_VPN_URL to an
// address on the holder's network, connects like the WireGuard app and fetches it.
func TestVPNClientConf(t *testing.T) {
	path, target := os.Getenv("AT_VPN_CONF"), os.Getenv("AT_VPN_URL")
	if path == "" {
		t.Skip("AT_VPN_CONF not set")
	}
	b, _ := os.ReadFile(path)
	kv := map[string]string{}
	for _, ln := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(ln, "="); ok {
			kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	addr := netip.MustParsePrefix(kv["Address"]).Addr()
	tn, nt, err := netstack.CreateNetTUN([]netip.Addr{addr}, nil, vpnMTU)
	if err != nil {
		t.Fatal(err)
	}
	d := device.NewDevice(tn, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	priv, _ := wgHex(kv["PrivateKey"])
	pub, _ := wgHex(kv["PublicKey"])
	ep := kv["Endpoint"]
	if e := os.Getenv("AT_VPN_ENDPOINT"); e != "" {
		ep = e
	}
	cfg := fmt.Sprintf("private_key=%s\npublic_key=%s\nendpoint=%s\npersistent_keepalive_interval=25\n", priv, pub, ep)
	for _, a := range strings.Split(kv["AllowedIPs"], ",") {
		cfg += "allowed_ip=" + strings.TrimSpace(a) + "\n"
	}
	if err := d.IpcSet(cfg); err != nil {
		t.Fatal(err)
	}
	d.Up()
	defer d.Close()
	cl := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DialContext: nt.DialContext, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	r, err := cl.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r.Body)
	t.Logf("%d %s", r.StatusCode, body[:min(len(body), 120)])
	if r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
}
