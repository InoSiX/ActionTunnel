package main

import (
	"encoding/xml"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAnnUUIDStable(t *testing.T) {
	a, b := annUUID("wsd", "AA:BB:CC:DD:EE:FF"), annUUID("wsd", "aa:bb:cc:dd:ee:ff")
	if a != b {
		t.Fatalf("id depends on MAC case: %s %s", a, b)
	}
	if a == annUUID("ssdp", "aa:bb:cc:dd:ee:ff") {
		t.Fatal("WSD and SSDP ids must differ")
	}
	if len(a) != 36 || a[14] != '5' {
		t.Fatalf("not a version 5 uuid: %s", a)
	}
}

func TestAnnPlan(t *testing.T) {
	nets := []ifInfo{{Name: "eth0", IP: "192.168.24.101", Mask: 24}}
	names := []netName{
		{IP: "192.168.24.101", Name: "SIX-NAS", NetBIOS: "SIX-NAS"},                        // this device
		{IP: "192.168.24.10", MAC: "aa:aa:aa:aa:aa:01", Name: "SIX-PC", NetBIOS: "six-pc"}, // already on WSD
		{IP: "192.168.24.11", MAC: "aa:aa:aa:aa:aa:02", Name: "MEGA", NetBIOS: "MEGASERVER", Workgroup: "home"},
		{IP: "192.168.24.12", MAC: "aa:aa:aa:aa:aa:03", Name: "Galaxy-S26"},
		{IP: "192.168.24.1", MAC: "aa:aa:aa:aa:aa:04", Name: "RT-AX88U"}, // answers SSDP itself
		{IP: "10.0.0.5", Name: "elsewhere"},
		{IP: "192.168.24.13", Name: ""},
	}
	plan, skipped := annPlan(names, map[string]bool{"192.168.24.101": true},
		map[string]bool{"192.168.24.10": true}, map[string]bool{"192.168.24.1": true}, nets, false)
	if skipped != 2 {
		t.Fatalf("skipped %d, want 2", skipped)
	}
	if len(plan) != 2 {
		t.Fatalf("plan has %d devices, want 2: %+v", len(plan), plan)
	}
	var comp, dev *annDev
	for _, d := range plan {
		if d.WSD {
			comp = d
		} else {
			dev = d
		}
	}
	if comp == nil || comp.Computer != "MEGASERVER/Workgroup:HOME" || comp.IP != "192.168.24.11" {
		t.Fatalf("computer: %+v", comp)
	}
	if dev == nil || dev.Name != "Galaxy-S26" {
		t.Fatalf("device: %+v", dev)
	}
	// without the WS-Discovery port, the computer goes out over SSDP under its best name
	plan, _ = annPlan(names, map[string]bool{"192.168.24.101": true}, map[string]bool{"192.168.24.10": true}, nil, nets, true)
	for _, d := range plan {
		if d.WSD {
			t.Fatalf("WSD device without the WSD port: %+v", d)
		}
	}
	if len(plan) != 3 {
		t.Fatalf("plan has %d devices, want 3", len(plan))
	}
}

// A probe as Windows sends it.
const winProbe = `<?xml version="1.0" encoding="utf-8"?><soap:Envelope xmlns:soap="http://www.w3.org/2003/05/soap-envelope" xmlns:wsa="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:wsd="http://schemas.xmlsoap.org/ws/2005/04/discovery" xmlns:wsdp="http://schemas.xmlsoap.org/ws/2006/02/devprof"><soap:Header><wsa:To>urn:schemas-xmlsoap-org:ws:2005:04:discovery</wsa:To><wsa:Action>http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</wsa:Action><wsa:MessageID>urn:uuid:0d5d2f6e-1234-4c1e-9b8f-000000000001</wsa:MessageID></soap:Header><soap:Body><wsd:Probe><wsd:Types>wsdp:Device</wsd:Types></wsd:Probe></soap:Body></soap:Envelope>`

func TestParseWSD(t *testing.T) {
	m, ok := parseWSD([]byte(winProbe))
	if !ok || m.BodyKind != "Probe" || m.Types != "wsdp:Device" || !strings.HasSuffix(m.Action, "/Probe") || m.MessageID != "urn:uuid:0d5d2f6e-1234-4c1e-9b8f-000000000001" {
		t.Fatalf("%+v", m)
	}
	d := &annDev{UUID: annUUID("wsd", "x"), Name: "MEGA", WSD: true, Computer: "MEGA/Workgroup:WORKGROUP"}
	r, ok := parseWSD([]byte(wsdResolveMatch(d, "http://1.2.3.4:47117/wsd/"+d.UUID, m.MessageID, annSeq{1, 2})))
	if !ok || r.BodyKind != "ResolveMatches" || len(r.Addresses) != 1 || r.Addresses[0] != "urn:uuid:"+d.UUID {
		t.Fatalf("%+v", r)
	}
	if !wsdTypesMatch("") || !wsdTypesMatch("wsdp:Device") || !wsdTypesMatch("d:Device pub:Computer") || wsdTypesMatch("wprt:PrintDeviceType") {
		t.Fatal("types")
	}
}

func TestWSDMessagesWellFormed(t *testing.T) {
	d := &annDev{UUID: annUUID("wsd", "y"), Name: "A&B", WSD: true, Computer: "A&B/Workgroup:WORKGROUP"}
	for _, s := range []string{
		wsdHello(d, "http://1.2.3.4:47117/wsd/"+d.UUID, annSeq{1, 1}),
		wsdBye(d, annSeq{1, 2}),
		wsdProbeMatch(d, "http://1.2.3.4:47117/wsd/"+d.UUID, "urn:uuid:x", annSeq{1, 3}),
		wsdGetResponse(d, "urn:uuid:x", "http://1.2.3.4:47117/info/"+d.UUID),
		ssdpDescription(&annDev{UUID: "u", Name: "<Phone>", IP: "1.2.3.4", URL: "http://1.2.3.4/"}),
	} {
		dec := xml.NewDecoder(strings.NewReader(s))
		for {
			_, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%v in %s", err, s)
			}
		}
	}
	if g := wsdGetResponse(d, "urn:uuid:x", ""); !strings.Contains(g, "<pub:Computer>A&amp;B/Workgroup:WORKGROUP</pub:Computer>") || !strings.Contains(g, "<wsa:RelatesTo>urn:uuid:x</wsa:RelatesTo>") {
		t.Fatal(g)
	}
}

func TestParseMSearch(t *testing.T) {
	st, ok := parseMSearch([]byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: upnp:rootdevice\r\n\r\n"))
	if !ok || st != "upnp:rootdevice" {
		t.Fatal(st, ok)
	}
	if _, ok := parseMSearch([]byte("NOTIFY * HTTP/1.1\r\nNT: upnp:rootdevice\r\n\r\n")); ok {
		t.Fatal("NOTIFY is not a search")
	}
}

// TestAnnLive starts the announcer on this machine's network and checks a probe, a
// search and both descriptions. Skips where there is no usable adapter or the ports
// are taken.
func TestAnnLive(t *testing.T) {
	nets := annNets()
	if len(nets) == 0 {
		t.Skip("no home-network adapter")
	}
	ln, _ := net.Listen("tcp4", ":0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if !annStart(port) {
		t.Skip("could not start: ", announcer.errs)
	}
	defer annStop(false)
	me := nets[0].IP
	ip := net.ParseIP(me).To4()
	peer := net.IPv4(ip[0], ip[1], ip[2], ip[3]^1).String() // a neighbour on the subnet
	comp := &annDev{UUID: annUUID("wsd", "t1"), IP: peer, Name: "TESTPC", WSD: true, Computer: "TESTPC/Workgroup:WORKGROUP"}
	dev := &annDev{UUID: annUUID("ssdp", "t2"), IP: peer, Name: "Test phone"}
	announcer.Lock()
	announcer.devs = map[string]*annDev{comp.UUID: comp, dev.UUID: dev}
	announcer.Unlock()

	if got := wsdProbe(1500 * time.Millisecond); !got[me] {
		t.Skipf("no probe answer over multicast here (%v)", got)
	}
	found := false
	for k, h := range ssdpSearch("upnp:rootdevice", 1500*time.Millisecond) {
		if strings.Contains(h.Get("Usn"), dev.UUID) {
			found = true
			if !strings.Contains(k, "/ssdp/"+dev.UUID+".xml") {
				t.Fatal(k)
			}
		}
	}
	if !found {
		t.Fatal("SSDP search did not find the device")
	}

	req := httptest.NewRequest("GET", "/ssdp/"+dev.UUID+".xml", nil)
	req.RemoteAddr = peer + ":5000"
	w := httptest.NewRecorder()
	annHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<friendlyName>Test phone</friendlyName>") {
		t.Fatal(w.Code, w.Body.String())
	}
	get := strings.Replace(winProbe, "http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe", "http://schemas.xmlsoap.org/ws/2004/09/transfer/Get", 1)
	req = httptest.NewRequest("POST", "/wsd/"+comp.UUID, strings.NewReader(get))
	req.RemoteAddr = peer + ":5000"
	w = httptest.NewRecorder()
	annHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "TESTPC/Workgroup:WORKGROUP") {
		t.Fatal(w.Code, w.Body.String())
	}
	req = httptest.NewRequest("GET", "/ssdp/"+dev.UUID+".xml", nil)
	req.RemoteAddr = "8.8.8.8:5000"
	w = httptest.NewRecorder()
	annHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatal("answered outside the home network", w.Code)
	}
}
