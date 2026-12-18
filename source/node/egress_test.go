package main

import (
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// the 2026-12 case: a Synology with LAN 1 and LAN 2 on one network, the router forwarding
// to LAN 1, the default gateway on LAN 2
func twoPortNAS() *NodeRec {
	return &NodeRec{Name: "SiX-NAS", OS: "synology", Port: 47110, Nets: []ifInfo{
		{Name: "eth0", IP: "192.168.24.101", Mask: 24},
		{Name: "eth1", IP: "192.168.24.102", Mask: 24},
	}}
}

func TestSplitPathMismatch(t *testing.T) {
	n := twoPortNAS()
	n.OutIP, n.InIP = "192.168.24.102", "192.168.24.101"
	c := splitPathConflict(n, true)
	if c == nil || c.Level != "bad" {
		t.Fatalf("want a bad conflict, got %+v", c)
	}
	for _, want := range []string{"192.168.24.102 (LAN 2)", "192.168.24.101 (LAN 1)", "default gateway to LAN 1", "UDP 47112", "TCP 47110"} {
		if !strings.Contains(c.Text+" "+c.Fix, want) {
			t.Errorf("missing %q in %q", want, c.Text+" "+c.Fix)
		}
	}
}

func TestSplitPathAmbiguousAndFixed(t *testing.T) {
	n := twoPortNAS()
	n.OutIP = "192.168.24.102"
	c := splitPathConflict(n, true)
	if c == nil || c.Level != "warn" || !strings.Contains(c.Fix, "192.168.24.102") {
		t.Fatalf("two ports, nothing seen from outside yet: want a warning, got %+v", c)
	}
	n.InIP = "192.168.24.102" // outside connections arrive where answers leave: fine
	if c := splitPathConflict(n, true); c != nil {
		t.Fatalf("matching addresses: want none, got %+v", c)
	}
	n.InIP, n.OutIP = "192.168.24.101", "192.168.24.101" // the user's fix: gateway moved to LAN 1
	if c := splitPathConflict(n, true); c != nil {
		t.Fatalf("after the fix: want none, got %+v", c)
	}
}

func TestSplitPathOnePort(t *testing.T) {
	n := &NodeRec{Name: "PC", OS: "windows", Port: 47110, Nets: []ifInfo{{Name: "Ethernet", IP: "192.168.1.5", Mask: 24}}, OutIP: "192.168.1.5"}
	if c := splitPathConflict(n, true); c != nil {
		t.Fatalf("one port: want none, got %+v", c)
	}
	// leaves through an adapter it does not publish (e.g. a VPN client): not this problem
	n.OutIP = "10.8.0.2"
	if c := splitPathConflict(n, true); c != nil {
		t.Fatalf("unpublished out address: want none, got %+v", c)
	}
	// two ports on different networks, nothing seen from outside: no guess
	n.OutIP = "192.168.1.5"
	n.Nets = append(n.Nets, ifInfo{Name: "Ethernet 2", IP: "10.0.0.5", Mask: 24})
	if c := splitPathConflict(n, false); c != nil {
		t.Fatalf("different networks: want none, got %+v", c)
	}
}

func TestNoteInbound(t *testing.T) {
	inboundSeen.mu.Lock()
	inboundSeen.ip, inboundSeen.at = "", time.Time{}
	inboundSeen.mu.Unlock()
	lan := netip.MustParseAddr("192.168.24.101")
	// from the home network, the VPN or the router's NAT loopback: ignored
	for _, from := range []string{"192.168.24.205", "100.88.3.4", "127.0.0.1"} {
		noteInbound(lan, netip.MustParseAddr(from), "UDP 47112")
	}
	if ip, _, _ := inboundAddr(); ip != "" {
		t.Fatalf("home traffic must not count, got %s", ip)
	}
	noteInbound(netip.MustParseAddr("::ffff:192.168.24.101"), netip.MustParseAddr("174.254.91.17"), "UDP 47112")
	if ip, via, _ := inboundAddr(); ip != "192.168.24.101" || via != "UDP 47112" {
		t.Fatalf("got %q %q", ip, via)
	}
	// a public local address (a device on the internet directly) is not a forward
	noteInbound(netip.MustParseAddr("203.0.113.9"), netip.MustParseAddr("174.254.91.17"), "TCP 47110")
	if ip, _, _ := inboundAddr(); ip != "192.168.24.101" {
		t.Fatalf("public local address must not count, got %s", ip)
	}
}

func TestIfUsableRequiresRunning(t *testing.T) {
	mac := net.HardwareAddr{0xb8, 0x27, 0xeb, 0x01, 0x02, 0x03}
	connected := net.Interface{Name: "eth0", HardwareAddr: mac, Flags: net.FlagUp | net.FlagRunning}
	if !ifUsable(connected) {
		t.Fatalf("connected interface should be usable")
	}
	// Administratively up (e.g. static IP or unlinked port) but not connected/running
	disconnected := net.Interface{Name: "wlan0", HardwareAddr: mac, Flags: net.FlagUp}
	if ifUsable(disconnected) {
		t.Fatalf("interface without FlagRunning must not be usable")
	}
	// Loopback or virtual adapters remain excluded even when running
	if ifUsable(net.Interface{Name: "lo", HardwareAddr: mac, Flags: net.FlagUp | net.FlagRunning | net.FlagLoopback}) {
		t.Fatalf("loopback interface must not be usable")
	}
	if ifUsable(net.Interface{Name: "docker0", HardwareAddr: mac, Flags: net.FlagUp | net.FlagRunning}) {
		t.Fatalf("virtual interface must not be usable")
	}
}
