package main

// ---------- answers to the internet leave from another address (0.8.2) ----------
//
// A device with two network ports on the same home network (a Synology with LAN 1 and
// LAN 2 both plugged in, a PC on cable and Wi-Fi at once) has two addresses there. The
// router forwards Action Tunnel's ports to one of them, but the device sends its internet
// traffic out of the port that has its default gateway. When that is the other port,
// devices away from home reach it and never get an answer: VPN handshakes arrive and are
// answered, yet the phone sees none, and the app cannot reach the cluster from outside.
// At home everything works, so the fault hides for a long time.
//
// Each device publishes the address its internet traffic leaves from (OutIP) and the
// address that connections from the internet last arrived at (InIP, seen on the web port
// and on the VPN port). conflictsLocked warns, on every device, when the two differ for the
// Cluster Master (or a device the router forwards to directly), and says how to fix it.

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
)

// inboundKeep: how long the address of the last connection from the internet counts.
const inboundKeep = 3 * 24 * time.Hour

var inboundSeen struct {
	mu  sync.Mutex
	ip  string // the local address the connection arrived at
	via string // e.g. "UDP 47112"
	at  time.Time
}

// noteInbound records the local address a connection from the internet arrived at.
// Connections from the home network (or the VPN, or the router's NAT loopback) are skipped.
func noteInbound(local, remote netip.Addr, via string) {
	remote, local = remote.Unmap(), local.Unmap()
	if !remote.IsValid() || !local.IsValid() || !local.Is4() || privateIP(remote.String()) || !privateIP(local.String()) || local.IsLoopback() {
		return
	}
	ip := local.String()
	s := &inboundSeen
	s.mu.Lock()
	if s.ip != ip || s.via != via || time.Since(s.at) > time.Minute {
		s.ip, s.via, s.at = ip, via, time.Now()
	}
	s.mu.Unlock()
}

// noteInboundHTTP records where a web/app request from the internet arrived.
func noteInboundHTTP(local net.Addr, remoteAddr string) {
	if local == nil {
		return
	}
	la, err := netip.ParseAddrPort(local.String())
	if err != nil {
		return
	}
	ra, err := netip.ParseAddrPort(remoteAddr)
	if err != nil {
		return
	}
	noteInbound(la.Addr(), ra.Addr(), "TCP "+strconv.Itoa(int(la.Port())))
}

// inboundAddr: the local address the last connection from the internet arrived at, if recent.
func inboundAddr() (ip, via string, at time.Time) {
	s := &inboundSeen
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ip == "" || time.Since(s.at) > inboundKeep {
		return "", "", time.Time{}
	}
	return s.ip, s.via, s.at
}

// outboundIP: the address this device's internet traffic leaves from, as its routing
// table chooses it (a UDP "connect" sends nothing).
func outboundIP() string {
	c, err := net.Dial("udp4", "1.1.1.1:53")
	if err != nil {
		return ""
	}
	defer c.Close()
	ua, ok := c.LocalAddr().(*net.UDPAddr)
	if !ok || ua.IP == nil || ua.IP.IsUnspecified() {
		return ""
	}
	return ua.IP.String()
}

// seenBind passes WireGuard's packets through and notes the address that packets from
// the internet arrived at (Linux reports it per packet; elsewhere it is unknown).
type seenBind struct{ conn.Bind }

func (b *seenBind) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	fns, p, err := b.Bind.Open(port)
	via := "UDP " + strconv.Itoa(vpnPort)
	for i, f := range fns {
		f := f
		fns[i] = func(packets [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
			n, err := f(packets, sizes, eps)
			for j := 0; j < n && j < len(eps); j++ {
				if eps[j] != nil {
					if src := eps[j].SrcIP(); src.IsValid() {
						noteInbound(src, eps[j].DstIP(), via)
					}
				}
			}
			return n, err
		}
	}
	return fns, p, err
}

var synoLAN = regexp.MustCompile(`^(?:ovs_)?eth(\d+)$`)

// portName: how the device's own settings call a network port (DSM shows eth0 as LAN 1).
func portName(os, ifname string) string {
	if m := synoLAN.FindStringSubmatch(ifname); m != nil && os == "synology" {
		n, _ := strconv.Atoi(m[1])
		return "LAN " + strconv.Itoa(n+1)
	}
	return ifname
}

// splitPathConflict: the warning for a device the router forwards to (the Cluster Master,
// or a device in direct mode), when its internet traffic leaves from another address
// than the one the router sends outside connections to. Nil when nothing is wrong.
func splitPathConflict(n *NodeRec, holder bool) *conflict {
	if n == nil || n.OutIP == "" {
		return nil
	}
	var out *ifInfo
	for i := range n.Nets {
		if n.Nets[i].IP == n.OutIP {
			out = &n.Nets[i]
		}
	}
	if out == nil {
		return nil // leaves through an adapter it does not publish (a VPN client, say): not this case
	}
	label := func(x ifInfo) string {
		if p := portName(n.OS, x.Name); p != "" {
			return x.IP + " (" + p + ")"
		}
		return x.IP
	}
	ports := "TCP " + strconv.Itoa(n.Port)
	if op := n.outsidePort(); op != n.Port {
		ports = "TCP " + strconv.Itoa(op) + "→" + strconv.Itoa(n.Port)
	}
	if holder {
		ports += " and UDP " + strconv.Itoa(vpnPort)
	}
	gw := func(x ifInfo) string {
		switch n.OS {
		case "synology":
			return "on " + n.Name + " set the default gateway to " + portName(n.OS, x.Name) + " (DSM: Control Panel › Network › General › Default gateway › Edit)"
		case "windows":
			return "on " + n.Name + " disconnect the other adapter, or give " + portName(n.OS, x.Name) + " the lower interface metric (adapter › IPv4 › Advanced)"
		}
		return "on " + n.Name + " make " + portName(n.OS, x.Name) + " the port with the default route"
	}
	if n.InIP != "" && n.InIP != n.OutIP {
		var in *ifInfo
		for i := range n.Nets {
			if n.Nets[i].IP == n.InIP {
				in = &n.Nets[i]
			}
		}
		if in == nil {
			return nil
		}
		return &conflict{Level: "bad",
			Text: fmt.Sprintf("%s answers the internet from %s, but the router sends connections from outside to %s. Devices away from home reach it and never get an answer: the VPN does not connect and the app cannot reach the cluster from outside, while at home everything works.",
				n.Name, label(*out), label(*in)),
			Fix: fmt.Sprintf("Make them the same: %s, or change the router's port forwards (%s) to %s. Joining the two ports into one (link aggregation) or unplugging one also works.", gw(*in), ports, n.OutIP)}
	}
	if n.InIP == n.OutIP {
		return nil
	}
	others := []string{}
	for _, x := range n.Nets {
		if x.IP != out.IP && sameSubnet(x, *out) {
			others = append(others, label(x))
		}
	}
	if len(others) == 0 {
		return nil
	}
	return &conflict{Level: "warn",
		Text: fmt.Sprintf("%s has %d addresses on the home network: %s and %s. Its answers to the internet leave from %s. If the router forwards Action Tunnel's ports to another of its addresses, devices away from home get no answers (the VPN never connects), while at home everything works.",
			n.Name, len(others)+1, label(*out), strings.Join(others, ", "), label(*out)),
		Fix: fmt.Sprintf("Forward %s to %s on the router, or use only one of the ports (join them into one, or unplug one). This warning clears once a device connects from outside to %s.", ports, n.OutIP, n.OutIP)}
}

// splitPathAdviceLive: the same finding as one line for the VPN diagnostics on the
// Cluster Master itself, from this moment's addresses rather than the published record.
func splitPathAdviceLive(me *NodeRec) string {
	if me == nil {
		return ""
	}
	live := *me
	live.OutIP = outboundIP()
	live.InIP, _, _ = inboundAddr()
	if c := splitPathConflict(&live, true); c != nil {
		return c.Text + " " + c.Fix
	}
	return ""
}
