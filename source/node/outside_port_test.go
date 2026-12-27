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

func TestWebRelayOutsidePortsStayOffDevicePorts(t *testing.T) {
	device := map[int]bool{}
	for _, p := range upnpCandidates(47110, 0, map[int]bool{}) {
		device[p] = true
	}
	busy := map[int]bool{}
	for p := 47111; p <= 47163; p++ { // device ports pushed as far up as they go
		busy[p] = true
	}
	for _, p := range upnpCandidates(47110, 0, busy) {
		device[p] = true
	}
	for _, p := range upnpCandidates(47113+wuiOutsideGap, 0, map[int]bool{}) {
		if device[p] {
			t.Fatalf("the web relay may take device port %d", p)
		}
	}
}

// An ASUS drops its UPnP mappings when its forwarding rules are applied.
func TestMappingLost(t *testing.T) {
	var there atomic.Bool
	there.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !there.Load() {
			w.WriteHeader(500)
			io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError><errorCode>714</errorCode><errorDescription>NoSuchEntryInArray</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
			return
		}
		io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:R/></s:Body></s:Envelope>`)
	}))
	defer srv.Close()
	igdCache.Lock()
	oldG, oldAt := igdCache.g, igdCache.at
	igdCache.g, igdCache.at = &igd{control: srv.URL + "/ctl", svc: "urn:schemas-upnp-org:service:WANIPConnection:1", local: "127.0.0.1"}, time.Now()
	igdCache.Unlock()
	netState.Lock()
	netState.mapped, netState.port, netState.listed = true, 47125, false
	netState.Unlock()
	defer func() {
		igdCache.Lock()
		igdCache.g, igdCache.at = oldG, oldAt
		igdCache.Unlock()
		netState.Lock()
		netState.mapped, netState.port, netState.listed = false, 0, false
		netState.Unlock()
	}()

	there.Store(false)
	if mappingLost() {
		t.Fatal("never listed (a forward made by hand), yet reported lost")
	}
	there.Store(true)
	if mappingLost() {
		t.Fatal("listed, yet reported lost")
	}
	there.Store(false)
	if !mappingLost() {
		t.Fatal("dropped mapping not reported")
	}
}

// After the router's rules are saved, the kept mappings are asked for again and both the
// device's own port and the web relay's are looked at at once.
func TestRemapPorts(t *testing.T) {
	var adds atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "AddPortMapping") {
			adds.Add(1)
		}
		io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:R/></s:Body></s:Envelope>`)
	}))
	defer srv.Close()
	fake := &igd{control: srv.URL + "/ctl", svc: "urn:schemas-upnp-org:service:WANIPConnection:1", local: "127.0.0.1"}
	upnpKeep.Lock()
	old := upnpKeep.m
	upnpKeep.m = map[string]upnpKept{"UDP/47112": {47112, "UDP", "Action Tunnel VPN"}}
	upnpKeep.Unlock()
	defer func() {
		upnpKeep.Lock()
		upnpKeep.m = old
		upnpKeep.Unlock()
		resetGateway()
	}()
	select {
	case <-wuiKick:
	default:
	}

	igdCache.Lock()
	igdCache.g, igdCache.at = fake, time.Now()
	igdCache.Unlock()

	a := &App{netKick: make(chan bool, 1)}
	a.remapMappings()
	if adds.Load() != 1 {
		t.Fatalf("kept mapping asked for %d times", adds.Load())
	}
	if len(a.netKick) != 1 || len(wuiKick) != 1 {
		t.Fatal("the device's own port and the web relay's are not looked at at once")
	}
	<-wuiKick
}
