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

// A mapping made with upnpMap is asked for again until upnpUnmap (0.9.4: the VPN's UDP
// 47112 mapping lapsed an hour after the start and the VPN failed away from home).
func TestUPnPMappingsAreRenewed(t *testing.T) {
	var adds, dels atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		switch {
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
	oldEvery := upnpKeepEvery
	upnpKeepEvery = 30 * time.Millisecond
	defer func() {
		upnpKeepEvery = oldEvery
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
