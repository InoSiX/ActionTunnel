package main

import (
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestDevMaker(t *testing.T) {
	// a chip maker's prefix is not the product's maker
	m, site, chip := devMakerFor(devInfo{}, "24:0a:c4:00:00:01")
	if m != "" || site != "" || !strings.HasPrefix(chip, "Espressif") {
		t.Fatalf("esp: %q %q %q", m, site, chip)
	}
	m, site, chip = devMakerFor(devInfo{}, "00:11:32:00:00:01")
	if m != "Synology" || site != "https://www.synology.com" || chip != "" {
		t.Fatalf("synology: %q %q %q", m, site, chip)
	}
	if makerSite("Hpe Something") != "" || makerSite("LG Electronics") != "https://www.lg.com" {
		t.Fatal("whole words only")
	}
	d, _ := devDescribe(devInfo{Maker: "Acme", ModelURL: "http://acme.example/m"}, "", AnnPref{Maker: "Sonos", Web: "javascript:alert(1)"})
	if d.Maker != "Sonos" || d.MakerURL != "https://www.sonos.com" || d.ModelURL != "" || d.Web != "" {
		t.Fatalf("correction: %+v", d)
	}
}

func TestDevParsers(t *testing.T) {
	base, _ := url.Parse("http://192.168.1.5:49152/desc.xml")
	d := parseUPnPDesc([]byte(`<root xmlns="urn:schemas-upnp-org:device-1-0"><device><manufacturer>Acme</manufacturer><manufacturerURL>http://acme.example</manufacturerURL><modelName>X1</modelName><modelNumber>7</modelNumber><modelURL>file:///etc/passwd</modelURL><presentationURL>/ui</presentationURL></device></root>`), base)
	if d.Maker != "Acme" || d.Model != "X1" || d.ModelNumber != "7" || d.ModelURL != "" || d.Web != "http://192.168.1.5:49152/ui" {
		t.Fatalf("upnp: %+v", d)
	}
	if d, ok := parseShelly([]byte(`{"mac":"AABB","model":"SNSW-001X16EU","app":"Plus1","gen":2}`)); !ok || d.Model != "Plus1" || d.ModelNumber != "SNSW-001X16EU" {
		t.Fatalf("shelly: %+v", d)
	}
	if _, ok := parseShelly([]byte(`{"mac":"AABB"}`)); ok {
		t.Fatal("not a Shelly")
	}
	if d, ok := parseRoku([]byte(`<device-info><vendor-name>TCL</vendor-name><model-name>55S425</model-name></device-info>`)); !ok || d.Maker != "TCL" {
		t.Fatalf("roku: %+v", d)
	}
	if pageTitle([]byte("<title>\n Tasmota &amp; plug </title>")) != "Tasmota & plug" || pageTitle([]byte("<title>404 Not Found</title>")) != "" {
		t.Fatal("title")
	}
	if devWebOn("10.0.0.2", "http://printer.local:631/admin") != "http://10.0.0.2:631/admin" || devWebOn("10.0.0.2", "http://evil.example/") != "" {
		t.Fatal("web address")
	}
}

func TestParseMDNSServices(t *testing.T) {
	name := dnsmessage.MustNewName
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{Response: true})
	hdr := func(n string) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: name(n), Class: dnsmessage.ClassINET}
	}
	b.StartAnswers()
	b.PTRResource(hdr("_ipp._tcp.local."), dnsmessage.PTRResource{PTR: name("Office printer._ipp._tcp.local.")})
	b.StartAdditionals()
	b.TXTResource(hdr("Office printer._ipp._tcp.local."), dnsmessage.TXTResource{TXT: []string{"usb_MFG=Brother", "usb_MDL=HL-L2350DW", "adminurl=http://BRN123.local./net"}})
	msg, _ := b.Finish()
	out := map[string]*mdnsSvc{}
	parseMDNSServices(msg, "192.168.1.9", out)
	var l []*mdnsSvc
	for _, s := range out {
		l = append(l, s)
	}
	d := mdnsFacts("192.168.1.9", l)
	if d.Maker != "Brother" || d.Model != "HL-L2350DW" || d.Web != "http://192.168.1.9/net" {
		t.Fatalf("%+v %+v", d, l)
	}
}

func TestAnnDetails(t *testing.T) {
	d := &annDev{UUID: "u", Name: "<b>Plug", IP: "192.168.1.7", MAC: "24:0a:c4:00:00:01", Chip: "Espressif", URL: "http://192.168.1.7/"}
	x := ssdpDescription(d)
	for _, want := range []string{"<manufacturer>Unknown (Espressif chip)</manufacturer>", "<serialNumber>24:0A:C4:00:00:01</serialNumber>", "<modelNumber>192.168.1.7</modelNumber>", "<presentationURL>/info/u</presentationURL>"} {
		if !strings.Contains(x, want) {
			t.Fatal(want, x)
		}
	}
	p := annInfoPage(d)
	if strings.Contains(p, "<b>Plug") || !strings.Contains(p, "24:0A:C4:00:00:01") || !strings.Contains(p, `href="http://192.168.1.7/"`) {
		t.Fatal(p)
	}
	old := map[string]*annDev{"u": d}
	same, changed := *d, *d
	if g, a := annChanges(old, map[string]*annDev{"u": &same}, 5); len(g)+len(a) != 0 {
		t.Fatal("unchanged entry announced again")
	}
	changed.Model = "Mini"
	if g, a := annChanges(old, map[string]*annDev{"u": &changed}, 9); len(g) != 1 || len(a) != 1 || a[0].Rev != 9 {
		t.Fatal("changed entry", g, a)
	}
}
