package main

import (
	"encoding/json"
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
	if len(wuiKick) != 1 {
		t.Fatal("the web relay's port is not looked at at once")
	}
	<-wuiKick
}

// A port leased to another device stays its own while that device is off; two devices
// that hold the same one settle on the lower id.
func TestPortLeases(t *testing.T) {
	a := newTestApp(t)
	a.node.LeasePort = 47120
	put := func(id string, ports ...int) {
		b, _ := json.Marshal(NodeRec{Leases: ports})
		a.db.Recs[rkey("node", id)] = &Record{Kind: "node", ID: id, Data: b}
	}
	put("a0", 47115)
	put("z9", 47117, 47120)
	a.mu.Lock()
	avoid := a.clusterOutsidePortsLocked()
	a.mu.Unlock()
	if !avoid[47115] || !avoid[47117] {
		t.Fatal("another device's leased port is free to take")
	}
	if a.leasedByOthersLocked()[47120] {
		t.Fatal("the lower id gives up its own lease")
	}
	put("a0", 47120)
	if !a.leasedByOthersLocked()[47120] {
		t.Fatal("the higher id keeps a lease the lower one holds")
	}
}

// Primary and Secondary Cluster Masters keep their leased ports over lower-id regular
// nodes, and regular nodes reserve both Cluster Masters' base and service ports.
func TestClusterMasterPortPriority(t *testing.T) {
	a := newTestApp(t)
	a.node.NodeID = "a0" // lower id than both masters
	a.node.Port = 47110
	a.node.LeasePort = 47124
	putNode := func(id string, rec NodeRec) {
		b, _ := json.Marshal(rec)
		a.db.Recs[rkey("node", id)] = &Record{Kind: "node", ID: id, Data: b}
	}
	putNode("a0", NodeRec{Name: "PC", Port: 47110, Leases: []int{47124}})
	putNode("m1", NodeRec{Name: "Primary", Port: 47110, Leases: []int{47124}, Kind: "node"})
	putNode("m2", NodeRec{Name: "Secondary", Port: 47130, Leases: []int{47130}, Kind: "node"})
	sb, _ := json.Marshal(SiteSettings{RelayOrder: []string{"m1", "m2"}})
	a.db.Recs[rkey("settings", "site")] = &Record{Kind: "settings", ID: "site", Data: sb}
	a.mu.Lock()
	a.lastHolder = "m1"
	a.online = map[string]time.Time{"a0": time.Now(), "m1": time.Now(), "m2": time.Now()}
	leased := a.leasedByOthersLocked()
	avoid := a.clusterOutsidePortsLocked()
	a.mu.Unlock()
	if !leased[47124] {
		t.Fatal("regular node with lower id kept port leased by Primary Cluster Master")
	}
	if !avoid[47110] || !avoid[47130] || !avoid[47131] || !avoid[47138] {
		t.Fatalf("expected Primary and Secondary base/service ports in avoid set, got 47110=%v 47130=%v 47131=%v 47138=%v",
			avoid[47110], avoid[47130], avoid[47131], avoid[47138])
	}
	// the Primary itself keeps its port when a standby listens on the same number
	putNode("m2", NodeRec{Name: "Secondary", Port: 47110, Kind: "node"})
	a.mu.Lock()
	a.node.NodeID = "m1"
	mine := a.clusterOutsidePortsLocked()
	a.mu.Unlock()
	if mine[47110] {
		t.Fatal("the Primary gave up its own port for the Secondary")
	}
}
