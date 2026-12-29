package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// On a router that only gives mappings that expire, one made with upnpMap is asked for
// again until upnpUnmap (0.9.4: the VPN's UDP 47112 mapping lapsed an hour after the start
// and the VPN failed away from home).
func TestUPnPMappingsAreRenewed(t *testing.T) {
	defer upnpTimed.Store(false)
	var adds, dels atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(string(b), "<NewLeaseDuration>0<"):
			w.WriteHeader(500)
			return
		case strings.Contains(string(b), "AddPortMapping") && strings.Contains(string(b), "<NewExternalPort>47112<"):
			adds.Add(1)
		case strings.Contains(string(b), "DeletePortMapping"):
			dels.Add(1)
		case strings.Contains(string(b), "GetSpecificPortMappingEntry"):
			w.WriteHeader(500)
			return
		}
		io.WriteString(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:R/></s:Body></s:Envelope>`)
	}))
	defer srv.Close()

	igdCache.Lock()
	oldG, oldAt := igdCache.g, igdCache.at
	igdCache.g, igdCache.at = &igd{control: srv.URL + "/ctl", svc: "urn:schemas-upnp-org:service:WANIPConnection:1", local: "127.0.0.1"}, time.Now()
	igdCache.Unlock()
	oldEvery := upnpKeepEvery.Load()
	upnpKeepEvery.Store(int64(30 * time.Millisecond))
	defer func() {
		upnpKeepEvery.Store(oldEvery)
		igdCache.Lock()
		igdCache.g, igdCache.at = oldG, oldAt
		igdCache.Unlock()
	}()

	if err := upnpMap(vpnPort, "UDP", "Action Tunnel VPN"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if n := adds.Load(); n < 3 {
		t.Fatalf("mapping asked for %d time(s); want it renewed", n)
	}
	if err := upnpUnmap(vpnPort, "UDP"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	n := adds.Load()
	time.Sleep(150 * time.Millisecond)
	if adds.Load() != n {
		t.Fatal("mapping still renewed after upnpUnmap")
	}
	if dels.Load() == 0 {
		t.Fatal("upnpUnmap did not delete the mapping")
	}
}

// upnpEnsure maps again only when the router has no forward to this device (0.9.4: the
// phone reports a failed handshake and the Cluster Master checks).
func TestUPnPEnsure(t *testing.T) {
	var adds atomic.Int32
	var to atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		inner := ""
		switch {
		case strings.Contains(string(b), "AddPortMapping"):
			adds.Add(1)
			to.Store("127.0.0.1")
		case strings.Contains(string(b), "GetSpecificPortMappingEntry"):
			cl, _ := to.Load().(string)
			if cl == "" {
				w.WriteHeader(500)
				io.WriteString(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError><errorCode>714</errorCode><errorDescription>NoSuchEntryInArray</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
				return
			}
			inner = "<NewInternalPort>47112</NewInternalPort><NewInternalClient>" + cl + "</NewInternalClient><NewEnabled>1</NewEnabled>"
		}
		io.WriteString(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:R>`+inner+`</u:R></s:Body></s:Envelope>`)
	}))
	defer srv.Close()
	to.Store("")
	igdCache.Lock()
	oldG, oldAt := igdCache.g, igdCache.at
	igdCache.g, igdCache.at = &igd{control: srv.URL + "/ctl", svc: "urn:schemas-upnp-org:service:WANIPConnection:1", local: "127.0.0.1"}, time.Now()
	igdCache.Unlock()
	defer func() {
		upnpUnmap(vpnPort, "UDP")
		igdCache.Lock()
		igdCache.g, igdCache.at = oldG, oldAt
		igdCache.Unlock()
	}()

	if re, err := upnpEnsure(vpnPort, "UDP", "Action Tunnel VPN"); err != nil || !re || adds.Load() != 1 {
		t.Fatalf("no forward: remapped=%v err=%v adds=%d; want one new mapping", re, err, adds.Load())
	}
	if re, err := upnpEnsure(vpnPort, "UDP", "Action Tunnel VPN"); err != nil || re || adds.Load() != 1 {
		t.Fatalf("forward in place: remapped=%v err=%v adds=%d; want nothing done", re, err, adds.Load())
	}
	to.Store("192.168.99.7") // another device holds it
	if re, _ := upnpEnsure(vpnPort, "UDP", "Action Tunnel VPN"); !re || adds.Load() != 2 {
		t.Fatalf("forward to another device: remapped=%v adds=%d; want it mapped to this device", re, adds.Load())
	}
}

// A router that takes mappings that do not expire is asked once, not again and again.
func TestUPnPLastingMappingIsNotRenewed(t *testing.T) {
	upnpTimed.Store(false)
	var leases []string
	if err := addLasting(func(l string) error { leases = append(leases, l); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(leases) != 1 || leases[0] != "0" || upnpTimed.Load() {
		t.Fatalf("leases %v, timed %v; want one lasting mapping", leases, upnpTimed.Load())
	}
}
