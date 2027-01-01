package main

import (
	"net"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestSelfDevAndRow(t *testing.T) {
	info := selfInfo{ID: "abc", Name: "Living NAS", Host: "SiX-NAS", Workgroup: "Home", Kind: KindNAS,
		MAC: "aa:bb:cc:dd:ee:01", IP: "192.168.24.101", Web: "https://192.168.24.101:47110", SMB: true}
	d := selfDev(info, AnnPref{}, false)
	if !d.Own || !d.WSD || d.Computer != "SIX-NAS/Workgroup:HOME" || d.Name != "Living NAS" || d.URL != info.Web {
		t.Fatalf("%+v", d)
	}
	if selfDev(info, AnnPref{}, true).WSD {
		t.Fatal("WSD without the port")
	}
	off := true
	p := selfPref(map[string]AnnPref{"aa:bb:cc:dd:ee:01": {Off: &off}}, []ifInfo{{MAC: "AA:BB:CC:DD:EE:01", IP: info.IP}})
	if r := selfRow(info, p, false); r.On || !r.App || r.Self {
		t.Fatalf("%+v", r)
	}
	if r := selfRow(info, AnnPref{}, true); r.On || !r.Self {
		t.Fatalf("%+v", r)
	}
}

func TestAnnMarkAppsStopsStandIn(t *testing.T) {
	nets := []ifInfo{{IP: "192.168.24.101", Mask: 24}}
	names := []netName{{IP: "192.168.24.11", MAC: "aa:aa:aa:aa:aa:02", Name: "MEGA", NetBIOS: "MEGA"}}
	rows := annRows(names, nil, map[string]bool{"192.168.24.11": true}, nil, nets, false, nil, nil)
	annMarkApps(rows, map[string]bool{"192.168.24.11": true}, nil)
	if !rows[0].App || rows[0].Self || !rows[0].On {
		t.Fatalf("%+v", rows[0])
	}
	if plan := annPlanOf(rows, false); len(plan) != 0 {
		t.Fatalf("stood in for a self-announcing device: %+v", plan)
	}
}

func TestSMBWorkgroup(t *testing.T) {
	if g := smbWorkgroup("[global]\n\tworkgroup = HOME\n"); g != "HOME" {
		t.Fatal(g)
	}
	if g := smbWorkgroup(""); g != "WORKGROUP" {
		t.Fatal(g)
	}
}

func TestMDNSAnswer(t *testing.T) {
	p := mdnsPubOf(selfInfo{ID: "abc", Host: "SiX-NAS", Kind: KindNAS}, "Living.NAS", 47110)
	name, _ := dnsmessage.NewName("_actiontunnel._tcp.local.")
	q := dnsmessage.Message{Header: dnsmessage.Header{ID: 7}, Questions: []dnsmessage.Question{{Name: name, Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET}}}
	b, _ := q.Pack()
	var m dnsmessage.Message
	if err := m.Unpack(mdnsAnswer(p, b, net.ParseIP("192.168.24.101"), true)); err != nil {
		t.Fatal(err)
	}
	if m.ID != 7 || len(m.Answers) != 1 || len(m.Additionals) != 3 {
		t.Fatalf("%+v", m)
	}
	if got := m.Answers[0].Body.(*dnsmessage.PTRResource).PTR.String(); got != "Living-NAS._actiontunnel._tcp.local." {
		t.Fatal(got)
	}
	if srv := m.Additionals[0].Body.(*dnsmessage.SRVResource); srv.Port != 47110 || !strings.EqualFold(srv.Target.String(), "SiX-NAS-at.local.") {
		t.Fatalf("%+v", srv)
	}
	other, _ := dnsmessage.NewName("_ipp._tcp.local.")
	q.Questions[0].Name = other
	b, _ = q.Pack()
	if mdnsAnswer(p, b, net.ParseIP("192.168.24.101"), false) != nil {
		t.Fatal("answered for another service")
	}
}
