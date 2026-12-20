package main

import "testing"

func TestParseProcRoutes(t *testing.T) {
	txt := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0118A8C0\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" + // default via 192.168.24.1
		"eth0\t0018A8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n" + // connected 192.168.24.0/24
		"eth0\t0032A8C0\t0218A8C0\t0003\t0\t0\t5\t00FFFFFF\t0\t0\t0\n" + // 192.168.50.0/24 via 192.168.24.2
		"docker0\t000011AC\t020011AC\t0003\t0\t0\t0\t0000FFFF\t0\t0\t0\n"
	rs := parseProcRoutes(txt)
	own := []ifInfo{{Name: "eth0", IP: "192.168.24.101", Mask: 24}}
	got := []RouteInfo{}
	for _, r := range rs {
		if x, ok := staticRoute(r.Dest, r.Via, r.Iface, r.Metric, "", own); ok {
			got = append(got, x)
		}
	}
	if len(got) != 1 || got[0].Dest != "192.168.50.0/24" || got[0].Via != "192.168.24.2" || got[0].Metric != 5 {
		t.Fatalf("got %+v", got)
	}
}

func TestAsusStaticRoutes(t *testing.T) {
	l := "<192.168.50.0>255.255.255.0>192.168.24.2>1>LAN<10.9.0.0>255.255.0.0>192.168.24.3>2>LAN<8.8.8.0>255.255.255.0>192.168.24.4>1>LAN<192.168.77.0>255.255.255.0>100.64.0.1>1>WAN"
	rs := asusStaticRoutes(l, nil)
	if len(rs) != 2 || rs[0].Dest != "192.168.50.0/24" || rs[1].Dest != "10.9.0.0/16" || rs[0].Src != "router" {
		t.Fatalf("got %+v", rs)
	}
}

func TestBestNetsFirst(t *testing.T) {
	own := []ifInfo{{IP: "192.168.50.7", Mask: 24}}
	far := []ifInfo{{IP: "192.168.24.101", Mask: 24}, {IP: "10.1.0.5", Mask: 24}, {IP: "192.168.50.20", Mask: 24}}
	routes := []RouteInfo{{Dest: "10.1.0.0/16", Via: "192.168.50.1"}}
	got := bestNetsFirst(far, own, routes)
	if got[0].IP != "192.168.50.20" || got[1].IP != "10.1.0.5" || got[2].IP != "192.168.24.101" {
		t.Fatalf("got %+v", got)
	}
}

func TestAsusStaticRoutesWhy(t *testing.T) {
	l := "<192.168.50.0>255.255.255.0>192.168.24.2>1>LAN<8.8.8.0>255.255.255.0>192.168.24.4>1>LAN<192.168.77.0>255.255.255.0>100.64.0.1>1>WAN<junk"
	rs, n, skip := asusStaticRoutesWhy(l, nil)
	if len(rs) != 1 || n != 4 || len(skip) != 3 {
		t.Fatalf("got %+v %d %+v", rs, n, skip)
	}
	if _, n, _ := asusStaticRoutesWhy("", nil); n != 0 {
		t.Fatalf("empty list has %d entries", n)
	}
}
