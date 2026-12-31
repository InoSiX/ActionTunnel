package main

import "testing"

func TestAnnRowsDefaultsAndPrefs(t *testing.T) {
	nets := []ifInfo{{Name: "eth0", IP: "192.168.24.101", Mask: 24}}
	names := []netName{
		{IP: "192.168.24.11", MAC: "AA:AA:AA:AA:AA:02", Name: "MEGA", NetBIOS: "MEGASERVER"},
		{IP: "192.168.24.20", MAC: "aa:aa:aa:aa:aa:05", Name: "Chromecast-5f1c2a3b-9d8e-4f00-a1b2-c3d4e5f60718"},
		{IP: "192.168.24.21", MAC: "aa:aa:aa:aa:aa:06", Name: "0f1e2d3c4b5a69788796a5b4c3d2e1f0"}, // web page
		{IP: "192.168.24.22", MAC: "aa:aa:aa:aa:aa:07", Name: "Printer"},
		{IP: "192.168.24.1", MAC: "aa:aa:aa:aa:aa:04", Name: "RT-AX88U"}, // answers SSDP itself
	}
	web := map[string]devInfo{"192.168.24.21": {Web: "http://192.168.24.21/"}}
	rows := annRows(names, nil, nil, map[string]bool{"192.168.24.1": true}, nets, false, web, nil)
	on := map[string]bool{}
	for _, r := range rows {
		on[r.IP] = r.On
	}
	if !on["192.168.24.11"] || on["192.168.24.20"] || !on["192.168.24.21"] || !on["192.168.24.22"] || on["192.168.24.1"] {
		t.Fatalf("defaults wrong: %v", on)
	}
	if p := annPlanOf(rows, false); len(p) != 3 {
		t.Fatalf("plan %d, want 3", len(p))
	}
	no, yes := true, false
	prefs := map[string]AnnPref{
		"aa:aa:aa:aa:aa:02": {Name: "Mega server"},
		"aa:aa:aa:aa:aa:05": {Off: &yes},
		"aa:aa:aa:aa:aa:07": {Off: &no, Name: "ignored when off"},
		"aa:aa:aa:aa:aa:04": {Off: &yes}, // shows by itself: never announced
	}
	rows = annRows(names, nil, nil, map[string]bool{"192.168.24.1": true}, nets, false, web, prefs)
	plan := annPlanOf(rows, false)
	got := map[string]*annDev{}
	for _, d := range plan {
		got[d.IP] = d
	}
	if len(plan) != 3 || got["192.168.24.22"] != nil || got["192.168.24.20"] == nil || got["192.168.24.1"] != nil {
		t.Fatalf("plan with prefs: %+v", got)
	}
	if m := got["192.168.24.11"]; m.Name != "Mega server" || m.Computer != "MEGASERVER/Workgroup:WORKGROUP" {
		t.Fatalf("renamed computer: %+v", m)
	}
	if got["192.168.24.21"].URL != "http://192.168.24.21/" {
		t.Fatal("web page lost")
	}
	for _, r := range rows {
		if r.IP == "192.168.24.11" && r.DefName != "MEGASERVER" {
			t.Fatalf("defName %q", r.DefName)
		}
	}
}

func TestAnnSelfIPsAndOwnProbeFilter(t *testing.T) {
	nets := []ifInfo{{Name: "eth0", IP: "192.168.24.101", Mask: 24}}
	names := []netName{
		{IP: "192.168.24.101", MAC: "aa:aa:aa:aa:aa:00", Name: "SiX-NAS", NetBIOS: "SIX-NAS"},
		{IP: "192.168.24.11", MAC: "aa:aa:aa:aa:aa:02", Name: "MEGA", NetBIOS: "MEGASERVER"},
	}
	// No native WSD responder answered for self -> self is NOT skipped so Action Tunnel announces it.
	self := annSelfIPs(names, nets, map[string]bool{}, false)
	if self["192.168.24.101"] {
		t.Fatal("expected NetBIOS self host to be announced when no native WSD responder answered")
	}
	plan, _ := annPlan(names, self, map[string]bool{}, nil, nets, false)
	if len(plan) != 2 {
		t.Fatalf("plan %d, want 2 (self + peer)", len(plan))
	}

	// Native WSD responder answered for self -> self IS skipped to avoid duplicates.
	self = annSelfIPs(names, nets, map[string]bool{"192.168.24.101": true}, false)
	if !self["192.168.24.101"] {
		t.Fatal("expected self to be skipped when native WSD responder answered")
	}

	// Own ProbeMatch UUIDs are filtered out; foreign UUIDs are not.
	ownID := annUUID("wsd", "aa:aa:aa:aa:aa:02")
	otherID := annUUID("wsd", "native-wsdd")
	own := map[string]bool{ownID: true}
	ownMsg, _ := parseWSD([]byte(wsdProbeMatch(&annDev{UUID: ownID, WSD: true}, "http://192.168.24.101:47117/wsd/"+ownID, "urn:uuid:q", annSeq{1, 1})))
	if !wsdIsOwnProbeMatch(ownMsg, own) {
		t.Fatal("expected own ProbeMatch to be ignored")
	}
	nativeMsg, _ := parseWSD([]byte(wsdProbeMatch(&annDev{UUID: otherID, WSD: true}, "http://192.168.24.101:5357/wsd/"+otherID, "urn:uuid:q", annSeq{1, 1})))
	if wsdIsOwnProbeMatch(nativeMsg, own) {
		t.Fatal("expected native ProbeMatch not to be ignored")
	}
}

func TestAnnPlanDedupeByComputer(t *testing.T) {
	nets := []ifInfo{{Name: "eth0", IP: "192.168.24.101", Mask: 24}}
	// Put the secondary NIC (no mDNS/DNS) first to ensure ordering does not win.
	names := []netName{
		{IP: "192.168.24.102", MAC: "00:11:32:af:12:c2", Name: "SiX-NAS2", DHCP: "SiX-NAS2", NetBIOS: "SIX-NAS", Workgroup: "WORKGROUP"},
		{IP: "192.168.24.101", MAC: "00:11:32:af:12:c1", Name: "SiX-NAS", DHCP: "SiX-NAS", MDNS: "SiX-NAS", DNS: "SiX-NAS.six-router", NetBIOS: "SIX-NAS", Workgroup: "WORKGROUP"},
		{IP: "192.168.24.11", MAC: "aa:aa:aa:aa:aa:02", Name: "MEGA", NetBIOS: "MEGASERVER", Workgroup: "WORKGROUP"},
	}
	plan, _ := annPlan(names, map[string]bool{}, map[string]bool{}, nil, nets, false)
	if len(plan) != 2 {
		t.Fatalf("plan %d, want 2 (deduped SIX-NAS + MEGASERVER)", len(plan))
	}
	gotByComp := map[string]*annDev{}
	for _, d := range plan {
		gotByComp[d.Computer] = d
	}
	nas := gotByComp["SIX-NAS/Workgroup:WORKGROUP"]
	if nas == nil || nas.IP != "192.168.24.101" {
		t.Fatalf("expected SIX-NAS on 192.168.24.101, got %+v", nas)
	}
	if gotByComp["MEGASERVER/Workgroup:WORKGROUP"] == nil {
		t.Fatal("expected MEGASERVER to stay in plan")
	}
}
