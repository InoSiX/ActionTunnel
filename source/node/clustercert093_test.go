package main

import (
	"crypto/tls"
	"net"
	"testing"
)

// 0.9.3: the cluster's certificate answers only for its names; devices of the cluster
// (peerSNI), addresses and other names get the device's own.
func TestClusterCertSNI(t *testing.T) {
	c, k := fdTestCert(t, "myhome.asuscomm.com")
	if err := ccInstall("main", c, k, "router", ""); err != nil {
		t.Fatal(err)
	}
	defer ccClear("main")
	if clusterCertForSNI("myhome.asuscomm.com") == nil || clusterCertForSNI("MyHome.asuscomm.com.") == nil {
		t.Fatal("the cluster's name did not get the cluster's certificate")
	}
	for _, sni := range []string{"", peerSNI, "localhost", "other.example.com", "192.168.1.10"} {
		if clusterCertForSNI(sni) != nil {
			t.Fatalf("%q got the cluster's certificate", sni)
		}
	}
	cc.Lock()
	cc.noServe = true
	cc.Unlock()
	if clusterCertForSNI("myhome.asuscomm.com") != nil {
		t.Fatal("served with serving turned off")
	}
	cc.Lock()
	cc.noServe = false
	cc.Unlock()
	// the VPN's own router certificate wins for its name
	vc, vk := fdTestCert(t, "vpn.example.net")
	if err := ccInstall("vpn", vc, vk, "router", "r2"); err != nil {
		t.Fatal(err)
	}
	defer ccClear("vpn")
	if got := clusterCertForSNI("vpn.example.net"); got == nil || got.Leaf.DNSNames[0] != "vpn.example.net" {
		t.Fatal("the VPN's certificate was not served for its name")
	}
	// a real handshake: own certificate for peers, the cluster's for its name
	oc, ok := fdTestCert(t, "own")
	own, _ := tls.X509KeyPair(oc, ok)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", withClusterCert(own))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			cn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(cn net.Conn) { cn.(*tls.Conn).Handshake(); cn.Close() }(cn)
		}
	}()
	name := func(sni string) string {
		cn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true, ServerName: sni})
		if err != nil {
			t.Fatal(err)
		}
		defer cn.Close()
		return cn.ConnectionState().PeerCertificates[0].Subject.CommonName
	}
	if got := name("myhome.asuscomm.com"); got != "myhome.asuscomm.com" {
		t.Fatalf("internet name got %q", got)
	}
	if got := name(peerSNI); got != "own" {
		t.Fatalf("a device of the cluster got %q", got)
	}
}

// 0.9.3: the front door's old "asus" choice is the cluster's certificate now.
func TestFrontDoorCertSourceCluster(t *testing.T) {
	for in, want := range map[string]string{"": "cluster", "asus": "cluster", "cluster": "cluster", "paste": "paste", "self": "self"} {
		if got := (&FrontDoorCfg{Cert: in}).certSrc(); got != want {
			t.Fatalf("%q: %q, want %q", in, got, want)
		}
	}
}

// 0.9.3: the video codec of the remote screen: the one asked for when both ends have it.
func TestRTCPickCodec(t *testing.T) {
	sdp := "v=0\r\nm=video 9 UDP/TLS/RTP/SAVPF 96 98 45 102\r\na=rtpmap:96 VP8/90000\r\na=rtpmap:98 VP9/90000\r\na=rtpmap:45 AV1/90000\r\na=rtpmap:102 H264/90000\r\n"
	for _, c := range []struct {
		want, out string
		have      []string
	}{
		{"av1", "av1", []string{"av1", "vp9", "h264"}},
		{"av1", "h264", []string{"vp9", "h264"}}, // this PC cannot
		{"vp8", "vp8", []string{"vp8", "h264"}},
		{"", "h264", []string{"av1", "h264"}},
	} {
		if got := rtcPickCodec(c.want, sdp, c.have); got != c.out {
			t.Fatalf("%q with %v: %q, want %q", c.want, c.have, got, c.out)
		}
	}
	if got := rtcPickCodec("av1", "v=0\r\nm=application 9\r\n", []string{"av1", "h264"}); got != "" {
		t.Fatalf("no video asked: %q", got)
	}
	if got := rtcPickCodec("av1", "v=0\r\nm=video 9 X 102\r\na=rtpmap:102 H264/90000\r\n", []string{"av1", "h264"}); got != "h264" {
		t.Fatalf("viewer without AV1: %q", got)
	}	// after 1.0.3: H.265 only when the viewer's offer has it
	h265 := sdp + "a=rtpmap:49 H265/90000\r\n"
	if got := rtcPickCodec("h265", h265, []string{"h265", "h264"}); got != "h265" {
		t.Fatalf("H.265 asked and offered: %q", got)
	}
	if got := rtcPickCodec("h265", sdp, []string{"h265", "h264"}); got != "h264" {
		t.Fatalf("viewer without H.265: %q", got)
	}
	if c, ok := rtcCodecMime("h265"); !ok || c.MimeType != "video/H265" {
		t.Fatalf("H.265 track type: %v %v", c, ok)
	}
}

// 0.9.3: functions split between adapters.
func TestNicRoles(t *testing.T) {
	for d, want := range map[string]string{"Action Tunnel VPN": "vpn", "Action Tunnel voice": "voice", "Action Tunnel front door": "internet", "Action Tunnel": "internet"} {
		if got := upnpRole(d); got != want {
			t.Fatalf("%q: %q", d, got)
		}
	}
	nets := localNets()
	defer setNicRoles(nil)
	setNicRoles(map[string]string{"home": "203.0.113.9", "bogus": "1.2.3.4"}) // not this device's: ignored
	if nicFor("home") != "" || nicFor("bogus") != "" {
		t.Fatal("an address that is not this device's was used")
	}
	if len(nets) < 2 {
		t.Skip("one adapter here")
	}
	setNicRoles(map[string]string{"home": nets[1].IP})
	if got := homeFirst(nets); got[0].IP != nets[1].IP || len(got) != len(nets) {
		t.Fatalf("home first: %v", got)
	}
}
