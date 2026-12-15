package main

import (
	"net"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func nbName(n string, suffix byte, group bool) []byte {
	b := make([]byte, 18)
	copy(b, []byte(n+"               ")[:15])
	b[15] = suffix
	if group {
		b[16] = 0x84
	} else {
		b[16] = 0x04
	}
	return b
}

func TestParseNBSTAT(t *testing.T) {
	// header: id, flags (response), qd 0, an 1
	b := []byte{0, 1, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 0}
	b = append(b, nbstatQ[12:12+34]...)          // the echoed name
	b = append(b, 0, 0x21, 0, 1, 0, 0, 0, 0, 0, 0) // type, class, ttl, rdlength
	names := [][]byte{nbName("SIX-PC", 0x20, false), nbName("WORKGROUP", 0, true), nbName("SIX-PC", 0, false)}
	b = append(b, byte(len(names)))
	for _, n := range names {
		b = append(b, n...)
	}
	inf, ok := parseNBSTAT(b)
	if !ok || inf.Name != "SIX-PC" || inf.Group != "WORKGROUP" {
		t.Fatalf("got %+v %v", inf, ok)
	}
	if _, ok := parseNBSTAT(b[:20]); ok {
		t.Fatal("short packet parsed")
	}
}

func TestArpaAndCleanHost(t *testing.T) {
	if a := arpaName("192.168.24.101"); a != "101.24.168.192.in-addr.arpa." {
		t.Fatal(a)
	}
	if ip := arpaIP("101.24.168.192.in-addr.arpa."); ip != "192.168.24.101" {
		t.Fatal(ip)
	}
	for in, want := range map[string]string{"SiX-NAS.local.": "SiX-NAS", "pi.lan.": "pi", "192-168-1-5.": "", "tv.example.com.": "tv.example.com", "": ""} {
		if g := cleanHost(in); g != want {
			t.Errorf("cleanHost(%q)=%q want %q", in, g, want)
		}
	}
	n := &netName{NetBIOS: "SIX-PC", MDNS: "SiX-PC"}
	if n.best() != "SiX-PC" {
		t.Fatal(n.best())
	}
	n.DHCP = "Anthony desktop"
	if n.best() != "Anthony desktop" {
		t.Fatal(n.best())
	}
}

// a dnsmasq-like server that answers PTR for one address
func TestPTRSweep(t *testing.T) {
	srv, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	defer srv.Close()
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := srv.ReadFromUDP(buf)
			if err != nil {
				return
			}
			var p dnsmessage.Parser
			h, err := p.Start(buf[:n])
			if err != nil {
				continue
			}
			q, _ := p.Question()
			if q.Name.String() != "7.1.168.192.in-addr.arpa." {
				continue
			}
			bd := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: h.ID, Response: true})
			bd.StartQuestions()
			bd.Question(q)
			bd.StartAnswers()
			bd.PTRResource(dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET}, dnsmessage.PTRResource{PTR: dnsmessage.MustNewName("printer.lan.")})
			m, _ := bd.Finish()
			srv.WriteToUDP(m, from)
		}
	}()
	got := ptrSweep(srv.LocalAddr().(*net.UDPAddr), []string{"192.168.1.6", "192.168.1.7"}, false, 500*time.Millisecond)
	if got["192.168.1.7"] != "printer" || len(got) != 1 {
		t.Fatalf("%v", got)
	}
}

func TestRouterClientNames(t *testing.T) {
	noteRouterClient("AA:BB:CC:00:11:22", "192.168.1.9", "aa:bb:cc:00:11:22")
	if _, ok := routerClients.Load("aa:bb:cc:00:11:22"); ok {
		t.Fatal("a MAC is not a name")
	}
	noteRouterClient("AA:BB:CC:00:11:22", "192.168.1.9", "Living room TV")
	if v, ok := routerClients.Load("aa:bb:cc:00:11:22"); !ok || v.([2]string)[1] != "Living room TV" {
		t.Fatal(v)
	}
}
