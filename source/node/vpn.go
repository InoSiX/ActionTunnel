package main

// ---------- WireGuard VPN, served by the relay holder ----------
//
// The relay holder runs a WireGuard endpoint (wireguard-go, MIT) on UDP 47112. It
// needs no kernel module, driver or administrator rights: packets from the phones
// and PCs are handed to a user-space TCP/IP stack (gVisor's netstack, Apache 2.0),
// and every TCP connection or UDP flow a client opens is dialled again from the
// holder with an ordinary socket. To the rest of the network the traffic comes from
// the holder, so no routes or NAT rules are needed on the router or the LAN.
//
// Who may connect: any active account of the site, unless a user manager turned the
// VPN off for that account (Admin > Users). Each app registers its own WireGuard
// key, signed by the account, and the record is synced to every device: when the
// relay holder changes, the new holder accepts the same keys at once. Apps fetch the
// current holder's key and address each time they connect.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/curve25519"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const (
	vpnPort   = 47112
	vpnMTU    = 1280
	vpnServer = "100.88.0.1" // the holder inside the tunnel; clients get 100.88.x.y
	vpnNet    = "100.88.0.0/16"
)

// VPNConf is this device's own WireGuard key (each device has one; only the relay
// holder uses it).
type VPNConf struct {
	Priv string `json:"priv,omitempty"`
	Pub  string `json:"pub,omitempty"`
}

// VPNPeerRec is a phone's or PC's WireGuard key, registered by its account.
type VPNPeerRec struct {
	User    string `json:"user"`
	Name    string `json:"name"`
	Pub     string `json:"pub"`
	IP      string `json:"ip"`
	Created int64  `json:"created"`
	// traffic kinds the owner turned off for this device (0.6.0); DNS always passes
	NoTCP bool `json:"noTcp,omitempty"`
	NoUDP bool `json:"noUdp,omitempty"`
	// Dev: the Action Tunnel device (a paired phone) this key belongs to (0.7.2). The VPN
	// shows and matches devices by it and their name, never by an address.
	Dev string `json:"dev,omitempty"`
}

// vpnBlock: per client address, the traffic kinds it turned off. Read by the
// forwarder for every new flow, rebuilt whenever the peer list is applied.
var vpnBlock sync.Map // ip string -> [2]bool{noTCP, noUDP}

func vpnBlocked(ip string, udp bool, port uint16) bool {
	v, ok := vpnBlock.Load(ip)
	if !ok {
		return false
	}
	b := v.([2]bool)
	if udp {
		return b[1] && port != 53
	}
	return b[0]
}

func wgKeypair() (priv, pub string) {
	var k [32]byte
	rand.Read(k[:])
	k[0] &= 248
	k[31] = (k[31] & 127) | 64
	p, _ := curve25519.X25519(k[:], curve25519.Basepoint)
	return base64.StdEncoding.EncodeToString(k[:]), base64.StdEncoding.EncodeToString(p)
}

func wgHex(b64 string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(b) != 32 {
		return "", errors.New("not a WireGuard key")
	}
	return hex.EncodeToString(b), nil
}

// ensureVPNKeyLocked gives the device its WireGuard key. Caller holds a.mu.
func (a *App) ensureVPNKeyLocked() {
	if a.node.VPN.Priv == "" {
		a.node.VPN.Priv, a.node.VPN.Pub = wgKeypair()
		a.saveNode()
	}
}

// vpnAllowed: the account is active and the VPN was not turned off for it.
func vpnAllowed(u *UserRec) bool { return u != nil && u.Status == "active" && !u.NoVPN }

// vpnOff: the site's master turned the VPN off for everyone. Caller holds a.mu.
func (a *App) vpnOff() bool { return a.settings().VPNOff }

// ---------- server ----------

type vpnState struct {
	mu    sync.Mutex
	dev   *device.Device
	tun   *fwdTun
	peers string // the peer set last applied, to skip identical updates
	err   string
	since time.Time
	upnp  bool
	// the router's TCP mapping, beside UDP
	upnpTCP bool
	// the kernel capped the UDP socket buffers when the socket opened (vpn_udpbuf.go)
	bufCapped bool
	bind      *tcpBind
}

var vpnSrv vpnState

// vpnLoop starts the endpoint while this device holds the relay, keeps its peer list
// in step with the site's records, and stops it when another device takes over.
func (a *App) vpnLoop() {
	time.Sleep(15 * time.Second)
	for {
		a.mu.Lock()
		a.ensureVPNKeyLocked()
		settled := a.lastHolder != "" && (a.resumedAt.IsZero() || time.Since(a.resumedAt) >= 25*time.Second)
		run := a.inSite() && !a.vpnOff() && settled && a.roleHolder("vpn") == a.node.NodeID && a.lockedLocked() == nil
		priv, upnp := a.node.VPN.Priv, a.node.UPnP
		peers := a.vpnPeersLocked(true)
		a.mu.Unlock()
		if run {
			a.vpnUp(priv, peers, upnp)
		} else {
			vpnDown()
		}
		time.Sleep(10 * time.Second)
	}
}

// vpnPeersLocked lists the registered keys; with onlyAllowed, only those whose
// account may use the VPN right now. Caller holds a.mu.
func (a *App) vpnPeersLocked(onlyAllowed bool) []VPNPeerRec {
	out := []VPNPeerRec{}
	for _, r := range a.recList("vpnpeer") {
		p := decode[VPNPeerRec](r)
		if p == nil || p.Pub == "" || p.IP == "" {
			continue
		}
		if onlyAllowed && !vpnAllowed(a.userRec(p.User)) {
			continue
		}
		// 0.8.4: keys of phones removed or revoked by a Master Recovery stop at once
		if onlyAllowed && (a.recov().revVPN[p.Pub] || (p.Dev != "" && a.devRevoked(p.Dev, decode[DeviceRec](a.recGet("device", p.Dev))))) {
			continue
		}
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
	return out
}

func peerConfig(peers []VPNPeerRec) string {
	var b strings.Builder
	b.WriteString("replace_peers=true\n")
	for _, p := range peers {
		h, err := wgHex(p.Pub)
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "public_key=%s\nreplace_allowed_ips=true\nallowed_ip=%s/32\n", h, p.IP)
	}
	return b.String()
}

func (a *App) vpnUp(priv string, peers []VPNPeerRec, upnp bool) {
	s := &vpnSrv
	s.mu.Lock()
	defer s.mu.Unlock()
	pc := peerConfig(peers)
	for _, p := range peers {
		vpnBlock.Store(p.IP, [2]bool{p.NoTCP, p.NoUDP})
	}
	if s.dev == nil {
		bufOK := a.vpnRaiseUDPBuffers()
		t, err := newFwdTun(netip.MustParseAddr(vpnServer), vpnMTU, a)
		if err != nil {
			s.err = err.Error()
			return
		}
		// WireGuard's own log (handshakes received, answered or refused) goes to the diagnostics (0.6.3)
		lg := &device.Logger{Verbosef: wgLog, Errorf: wgLog}
		bind := &tcpBind{Bind: &seenBind{conn.NewDefaultBind()}}
		d := device.NewDevice(t, bind, lg)
		ph, _ := wgHex(priv)
		if err := d.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=%d\n", ph, vpnPort)); err != nil {
			d.Close()
			s.err = "cannot open UDP port " + strconv.Itoa(vpnPort) + ": " + err.Error()
			return
		}
		if err := d.Up(); err != nil {
			d.Close()
			s.err = err.Error()
			return
		}
		s.bind = bind
		s.dev, s.tun, s.peers, s.err, s.since, s.bufCapped = d, t, "", "", time.Now(), !bufOK
		logf("VPN: listening on port %d, UDP and TCP (this device is the Cluster Master)", vpnPort)
		if !bufOK {
			r, _ := udpBufMax()
			logf("VPN: UDP buffers limited to %d KB by net.core.rmem_max; transfers over the VPN will be slow until it is raised", r>>10)
		}
	} else if s.bufCapped && a.vpnRaiseUDPBuffers() {
		// the root helper started after the VPN: reopen the socket so it gets big buffers
		if err := s.dev.BindUpdate(); err == nil {
			s.bufCapped = false
			logf("VPN: UDP buffer limit raised, socket reopened")
		}
	}
	if pc != s.peers {
		if err := s.dev.IpcSet(pc); err != nil {
			s.err = "peers: " + err.Error()
		} else {
			s.peers = pc
		}
	}
	if upnp && !s.upnp {
		if err := upnpMap(vpnPort, "UDP", "Action Tunnel VPN"); err == nil {
			s.upnp = true
		}
	}
	if upnp && !s.upnpTCP {
		if err := upnpMap(vpnPort, "TCP", "Action Tunnel VPN"); err == nil {
			s.upnpTCP = true
		}
	}
}

func vpnDown() {
	s := &vpnSrv
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.upnp {
		go upnpUnmap(vpnPort, "UDP")
		s.upnp = false
	}
	if s.upnpTCP {
		go upnpUnmap(vpnPort, "TCP")
		s.upnpTCP = false
	}
	if s.dev == nil {
		return
	}
	s.dev.Close()
	s.dev, s.tun, s.peers = nil, nil, ""
	logf("VPN: stopped (another device is the Cluster Master)")
}

// vpnHandshakes returns the time of each peer's last handshake, by public key.
func vpnHandshakes() map[string]int64 {
	hs, _ := vpnPeerState()
	return hs
}

// vpnPeerState returns each peer's last handshake time and the address (ip:port) its
// packets last came from, which is where WireGuard sends its answers, by public key.
func vpnPeerState() (map[string]int64, map[string]string) {
	s := &vpnSrv
	s.mu.Lock()
	d := s.dev
	s.mu.Unlock()
	out, eps := map[string]int64{}, map[string]string{}
	if d == nil {
		return out, eps
	}
	txt, err := d.IpcGet()
	if err != nil {
		return out, eps
	}
	cur := ""
	for _, ln := range strings.Split(txt, "\n") {
		k, v, _ := strings.Cut(ln, "=")
		switch k {
		case "public_key":
			if b, err := hex.DecodeString(v); err == nil {
				cur = base64.StdEncoding.EncodeToString(b)
			}
		case "last_handshake_time_sec":
			if n, _ := strconv.ParseInt(v, 10, 64); n > 0 && cur != "" {
				out[cur] = n
			}
		case "endpoint":
			if cur != "" {
				eps[cur] = v
			}
		}
	}
	return out, eps
}

// ---------- user-space network: every flow is dialled again from the holder ----------

type fwdTun struct {
	ep     *channel.Endpoint
	st     *stack.Stack
	events chan tun.Event
	notify *channel.NotificationHandle
	in     chan *buffer.View
	done   chan struct{}
	mtu    int
	app    *App
	once   sync.Once
}

func newFwdTun(local netip.Addr, mtu int, a *App) (*fwdTun, error) {
	st := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol, icmp.NewProtocol4},
		// off: with a promiscuous NIC every source address would count as our own and be dropped
		HandleLocal: false,
	})
	t := &fwdTun{ep: channel.New(1024, uint32(mtu), ""), st: st, events: make(chan tun.Event, 4), in: make(chan *buffer.View, 64), done: make(chan struct{}), mtu: mtu, app: a}
	vpnTuneStack(st)
	t.notify = t.ep.AddNotify(t)
	if e := st.CreateNIC(1, t.ep); e != nil {
		return nil, fmt.Errorf("VPN network: %v", e)
	}
	// accept packets for any address: the client sends them to LAN or internet hosts
	st.SetPromiscuousMode(1, true)
	st.SetSpoofing(1, true)
	st.AddProtocolAddress(1, tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber, AddressWithPrefix: tcpip.AddrFromSlice(local.AsSlice()).WithPrefix()}, stack.AddressProperties{})
	st.AddRoute(tcpip.Route{Destination: header.IPv4EmptySubnet, NIC: 1})
	tf := tcp.NewForwarder(st, vpnTCPBuf, 2048, t.onTCP)
	st.SetTransportProtocolHandler(tcp.ProtocolNumber, tf.HandlePacket)
	uf := udp.NewForwarder(st, t.onUDP)
	st.SetTransportProtocolHandler(udp.ProtocolNumber, uf.HandlePacket)
	t.events <- tun.EventUp
	return t, nil
}

// vpnTCPBuf is the largest TCP window the holder's user-space stack grows to per
// connection. gVisor's fixed 1 MB caps one flow at about 10 MB/s on a 100 ms path
// (phone away from home); with auto-tuning it can grow to 8 MB.
const vpnTCPBuf = 8 << 20

// vpnTuneStack lets the user-space TCP stack auto-tune its windows like a desktop
// kernel, so a file transfer over the VPN can fill a fast, distant link.
func vpnTuneStack(st *stack.Stack) {
	sack := tcpip.TCPSACKEnabled(true)
	st.SetTransportProtocolOption(tcp.ProtocolNumber, &sack)
	rcv := tcpip.TCPReceiveBufferSizeRangeOption{Min: tcp.MinBufferSize, Default: 1 << 20, Max: vpnTCPBuf}
	st.SetTransportProtocolOption(tcp.ProtocolNumber, &rcv)
	snd := tcpip.TCPSendBufferSizeRangeOption{Min: tcp.MinBufferSize, Default: 1 << 20, Max: vpnTCPBuf}
	st.SetTransportProtocolOption(tcp.ProtocolNumber, &snd)
	mod := tcpip.TCPModerateReceiveBufferOption(true)
	st.SetTransportProtocolOption(tcp.ProtocolNumber, &mod)
}

// vpnDestAllowed refuses loopback, unspecified and link-local destinations so a VPN
// client cannot reach loopback-only local endpoints or link-local metadata services.
func vpnDestAllowed(host string) bool {
	a, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	a = a.Unmap()
	if a.IsLoopback() || a.IsUnspecified() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() {
		return false
	}
	return true
}

// target is where a flow from a client goes: the holder's own address inside the
// tunnel means the holder itself (its web interface, or any of its LAN services),
// routed to a non-loopback address so loopback-only checks stay false for VPN clients.
func (t *fwdTun) target(ip tcpip.Address, port uint16) (string, bool) {
	host := ip.String()
	if host == vpnServer {
		t.app.mu.Lock()
		own := t.app.node.Port
		listenIPs := append([]string(nil), t.app.node.ListenIPs...)
		self := ""
		if n := decode[NodeRec](t.app.recGet("node", t.app.node.NodeID)); n != nil {
			self = firstLANIP(n)
		}
		t.app.mu.Unlock()
		if int(port) == own {
			// the service may listen on chosen addresses only: one of those (not 0.0.0.0)
			for _, lip := range listenIPs {
				if vpnDestAllowed(lip) {
					self = lip
					break
				}
			}
		}
		if !vpnDestAllowed(self) {
			self = ""
			for _, n := range localNets() {
				if vpnDestAllowed(n.IP) {
					self = n.IP
					break
				}
			}
		}
		if !vpnDestAllowed(self) {
			return "", false
		}
		host = self
	} else if !vpnDestAllowed(host) {
		return "", false
	}
	return net.JoinHostPort(host, strconv.Itoa(int(port))), true
}

func (t *fwdTun) onTCP(r *tcp.ForwarderRequest) {
	id := r.ID()
	client := id.RemoteAddress.String()
	if vpnBlocked(client, false, id.LocalPort) {
		vpnNote(client, "tcp", net.JoinHostPort(id.LocalAddress.String(), strconv.Itoa(int(id.LocalPort))), "blocked")
		r.Complete(true) // TCP is turned off for this device
		return
	}
	dst, ok := t.target(id.LocalAddress, id.LocalPort)
	if !ok {
		vpnNote(client, "tcp", net.JoinHostPort(id.LocalAddress.String(), strconv.Itoa(int(id.LocalPort))), "blocked")
		r.Complete(true)
		return
	}
	go func() {
		out, err := net.DialTimeout("tcp", dst, 10*time.Second)
		if err != nil {
			vpnNote(client, "tcp", dst, err.Error())
			r.Complete(true) // reset: the client sees "connection refused" at once
			return
		}
		vpnNote(client, "tcp", dst, "ok")
		var wq waiter.Queue
		ep, e := r.CreateEndpoint(&wq)
		if e != nil {
			out.Close()
			r.Complete(true)
			return
		}
		r.Complete(false)
		in := gonet.NewTCPConn(&wq, ep)
		splice(in, out)
	}()
}

const vpnMaxUDPFlows = 512

var vpnUDPSem = make(chan struct{}, vpnMaxUDPFlows)

func (t *fwdTun) onUDP(r *udp.ForwarderRequest) {
	id := r.ID()
	client := id.RemoteAddress.String()
	if vpnBlocked(client, true, id.LocalPort) {
		vpnNote(client, "udp", net.JoinHostPort(id.LocalAddress.String(), strconv.Itoa(int(id.LocalPort))), "blocked")
		return // UDP is turned off for this device (name lookups still pass)
	}
	var wq waiter.Queue
	ep, e := r.CreateEndpoint(&wq)
	if e != nil {
		return
	}
	in := gonet.NewUDPConn(&wq, ep)
	if id.LocalAddress.String() == vpnServer && id.LocalPort == 53 {
		go serveVPNDNS(in, client) // the holder answers name lookups itself (0.6.2)
		return
	}
	dst, ok := t.target(id.LocalAddress, id.LocalPort)
	if !ok {
		vpnNote(client, "udp", net.JoinHostPort(id.LocalAddress.String(), strconv.Itoa(int(id.LocalPort))), "blocked")
		in.Close()
		return
	}
	select {
	case vpnUDPSem <- struct{}{}:
	default:
		vpnNote(client, "udp", dst, "dropped")
		in.Close()
		return
	}
	vpnNote(client, "udp", dst, "ok")
	go func() {
		defer func() { <-vpnUDPSem }()
		out, err := net.Dial("udp", dst)
		if err != nil {
			in.Close()
			return
		}
		done := make(chan struct{}, 2)
		cp := func(w net.Conn, rd net.Conn) {
			buf := make([]byte, 65535)
			for {
				rd.SetReadDeadline(time.Now().Add(90 * time.Second))
				n, err := rd.Read(buf)
				if err != nil {
					break
				}
				if _, err := w.Write(buf[:n]); err != nil {
					break
				}
			}
			done <- struct{}{}
		}
		go cp(out, in)
		go cp(in, out)
		<-done
		in.Close()
		out.Close()
		<-done
	}()
}

func splice(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		io.Copy(dst, src)
		if c, ok := dst.(interface{ CloseWrite() error }); ok {
			c.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
	a.Close()
	b.Close()
}

func (t *fwdTun) Name() (string, error)    { return "actiontunnel", nil }
func (t *fwdTun) File() *os.File           { return nil }
func (t *fwdTun) Events() <-chan tun.Event { return t.events }
func (t *fwdTun) MTU() (int, error)        { return t.mtu, nil }
func (t *fwdTun) BatchSize() int           { return 1 }

func (t *fwdTun) Read(buf [][]byte, sizes []int, offset int) (int, error) {
	select {
	case <-t.done:
		return 0, os.ErrClosed
	case v, ok := <-t.in:
		if !ok {
			return 0, os.ErrClosed
		}
		defer v.Release()
		n, err := v.Read(buf[0][offset:])
		if err != nil {
			return 0, err
		}
		sizes[0] = n
		return 1, nil
	}
}

func (t *fwdTun) Write(bufs [][]byte, offset int) (int, error) {
	for _, b := range bufs {
		p := b[offset:]
		if len(p) == 0 || p[0]>>4 != 4 {
			continue
		}
		pkb := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(p)})
		t.ep.InjectInbound(header.IPv4ProtocolNumber, pkb)
		pkb.DecRef()
	}
	return len(bufs), nil
}

// WriteNotify is called by the stack when it has a packet for the clients.
func (t *fwdTun) WriteNotify() {
	pkt := t.ep.Read()
	if pkt == nil {
		return
	}
	v := pkt.ToView()
	pkt.DecRef()
	defer func() {
		if recover() != nil {
			v.Release()
		}
	}()
	select {
	case <-t.done:
		v.Release()
	case t.in <- v:
	}
}

func (t *fwdTun) Close() error {
	t.once.Do(func() {
		close(t.done)
		t.ep.RemoveNotify(t.notify)
		t.st.RemoveNIC(1)
		t.st.Close()
		t.ep.Close()
		close(t.events)
		close(t.in)
		for v := range t.in {
			v.Release()
		}
	})
	return nil
}

// ---------- API ----------

// vpnIPLocked picks a free address for a key: derived from the key, so the same key
// gets the same address on every device. Caller holds a.mu.
func (a *App) vpnIPLocked(pub string) string {
	used := map[string]bool{vpnServer: true}
	for _, p := range a.vpnPeersLocked(false) {
		if p.Pub == pub {
			return p.IP
		}
		used[p.IP] = true
	}
	h := sha256.Sum256([]byte(pub))
	n := int(h[0])<<8 | int(h[1])
	for i := 0; i < 65000; i++ {
		x := (n + i) % 65536
		hi, lo := x>>8, x&255
		if lo == 0 || lo == 255 || (hi == 0 && lo == 1) {
			continue
		}
		ip := fmt.Sprintf("100.88.%d.%d", hi, lo)
		if !used[ip] {
			return ip
		}
	}
	return ""
}

// vpnClientConfigLocked is the WireGuard configuration for a client key, pointing at
// the current relay holder. Caller holds a.mu.
func (a *App) vpnClientConfigLocked(p VPNPeerRec, priv string, all bool) (map[string]any, error) {
	h := a.roleHolder("vpn")
	n := decode[NodeRec](a.recGet("node", h))
	if n == nil || n.VPNPub == "" {
		return nil, errors.New("the Cluster Master has not started its VPN yet; try again in a minute")
	}
	eps := []string{}
	op := a.settings().outPort("vpn", vpnPort) // 0.7.6: a hand-forwarded outside port
	dn := a.ddnsForLocked(n)
	if dn == "" {
		dn = a.settings().DDNS
	}
	if dn != "" {
		eps = append(eps, net.JoinHostPort(dn, strconv.Itoa(op)))
	}
	if n.PublicIP != "" && dn == "" { // away from home the name is used, not the address (0.6.2)
		eps = append(eps, net.JoinHostPort(n.PublicIP, strconv.Itoa(op)))
	}
	lan, web := []string{}, []string{}
	nets := []string{vpnNet}
	// 0.9.10: the adapter picked for the VPN (Settings › Connection on a Cluster Master with
	// two) first: its home address is the one the router's VPN forward leads to
	hn := append([]ifInfo(nil), n.Nets...)
	if n.VPNIP != "" {
		sort.SliceStable(hn, func(i, j int) bool { return hn[i].IP == n.VPNIP && hn[j].IP != n.VPNIP })
	}
	for _, x := range hn {
		ip := net.ParseIP(x.IP)
		// the holder's own networks (normally 192.168.x or 10.x): every IPv4 network
		// it is on, except loopback and link-local
		if ip == nil || ip.To4() == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || strings.HasPrefix(x.IP, "100.88.") {
			continue
		}
		lan = append(lan, net.JoinHostPort(x.IP, strconv.Itoa(vpnPort)))
		web = append(web, net.JoinHostPort(x.IP, strconv.Itoa(n.Port)))
		bits := x.Mask
		if bits < 8 || bits > 30 {
			bits = 24
		}
		m := net.CIDRMask(bits, 32)
		if sn := (&net.IPNet{IP: ip.To4().Mask(m), Mask: m}).String(); !contains(nets, sn) { // two ports on one network: once (0.8.2)
			nets = append(nets, sn)
		}
	}
	// 0.9.10: home networks behind a static route (a second router, a lab network) pass too
	routed := a.vpnRoutedNetsLocked()
	for _, sn := range routed {
		if !contains(nets, sn) {
			nets = append(nets, sn)
		}
	}
	allowed := nets
	if all {
		allowed = []string{"0.0.0.0/0"}
	}
	ep := ""
	if len(eps) > 0 {
		ep = eps[0]
	} else if len(lan) > 0 {
		ep = lan[0]
	}
	conf := ""
	if priv != "" {
		var b strings.Builder
		fmt.Fprintf(&b, "[Interface]\n# %s on %s (Action Tunnel)\nPrivateKey = %s\nAddress = %s/32\nDNS = %s\nMTU = %d\n\n", p.Name, a.node.SiteName, priv, p.IP, vpnServer, vpnMTU)
		fmt.Fprintf(&b, "[Peer]\n# %s, the Cluster Master\nPublicKey = %s\nAllowedIPs = %s\nEndpoint = %s\nPersistentKeepalive = 25\n", n.Name, n.VPNPub, strings.Join(allowed, ", "), ep)
		conf = b.String()
	}
	return map[string]any{"address": p.IP + "/32", "serverPub": n.VPNPub, "endpoint": ep, "endpoints": eps, "lanEndpoints": lan, "lanWeb": web, "routedNets": routed, "siteId": a.node.SiteID,
		"allowed": allowed, "lanNets": nets, "dns": vpnServer, "holder": h, "holderName": n.Name, "mtu": vpnMTU, "conf": conf, "port": vpnPort, "tcpTransport": n.VPNTCP}, nil
}

// hVPN: status for this account, and its registered devices.
func (a *App) hVPN(w http.ResponseWriter, r *http.Request, c *Ctx) {
	hs := vpnHandshakes()
	a.mu.Lock()
	defer a.mu.Unlock()
	h := a.roleHolder("vpn")
	hn := decode[NodeRec](a.recGet("node", h))
	mine := []map[string]any{}
	all := c.U.can("users.manage", "*")
	for _, rr := range a.recList("vpnpeer") {
		p := decode[VPNPeerRec](rr)
		if p == nil || (p.User != c.Name && !all) {
			continue
		}
		mine = append(mine, map[string]any{"id": rr.ID, "user": p.User, "name": p.Name, "ip": p.IP, "created": p.Created, "handshake": hs[p.Pub], "allowed": vpnAllowed(a.userRec(p.User))})
	}
	out := map[string]any{"allowed": vpnAllowed(c.U) && !a.vpnOff(), "siteOff": a.vpnOff(), "holder": h, "peers": mine, "port": vpnPort, "canTcp": canRelay(isLoopback(r)) && hn != nil && hn.VPNTCP}
	if hn != nil {
		out["holderName"] = hn.Name
		out["serverPub"] = hn.VPNPub // 0.8.6: changes with a Master Recovery; the apps reconnect
		out["reachable"] = hn.DDNS != "" || hn.PublicIP != ""
	}
	if h == a.node.NodeID {
		vpnSrv.mu.Lock()
		out["running"], out["error"] = vpnSrv.dev != nil, vpnSrv.err
		vpnSrv.mu.Unlock()
	}
	writeJSON(w, 200, out)
}

// hVPNPeer registers a key for this account (the app sends its public key; for a PC
// without the app, the device makes a key pair and returns a ready configuration).
func (a *App) hVPNPeer(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Pub, Name string
		All       bool   // send all traffic through home, not only the home network
		TCP, UDP  *bool  // traffic kinds to pass (0.6.0); nil keeps the current choice
		Transport string // "tcp": a PC file that connects over TCP, through this PC
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.vpnOff() {
		fail(w, 403, "the VPN is turned off for this cluster")
		return
	}
	if !vpnAllowed(c.U) {
		fail(w, 403, "the VPN is turned off for your account; ask the master")
		return
	}
	overTCP := in.Transport == "tcp"
	if overTCP && (in.Pub != "" || !canRelay(isLoopback(r))) {
		fail(w, 400, "a TCP file can only be made on the PC that will use it, with Action Tunnel running there")
		return
	}
	priv := ""
	if in.Pub == "" {
		priv, in.Pub = wgKeypair()
	}
	if _, err := wgHex(in.Pub); err != nil {
		fail(w, 400, err.Error())
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 60 {
		name = "Device"
	}
	sum := sha256.Sum256([]byte(in.Pub))
	id := hex.EncodeToString(sum[:8])
	p := VPNPeerRec{User: c.Name, Name: name, Pub: in.Pub, IP: a.vpnIPLocked(in.Pub), Created: time.Now().Unix(), Dev: c.Dev}
	if c.Dev != "" {
		// the phone's name as the cluster knows it (Admin › Devices), so the VPN lists it by that name
		if d := decode[DeviceRec](a.recGet("device", c.Dev)); d != nil && d.Name != "" {
			p.Name = d.Name
			name = d.Name
		}
	}
	// 0.7.2: one entry per device. A new key from the same phone (reinstalled app, cleared
	// data) or the same named device replaces its old entry instead of adding another.
	for _, rr := range a.recList("vpnpeer") {
		if rr.ID == id {
			continue
		}
		if o := decode[VPNPeerRec](rr); o != nil && o.User == c.Name && ((c.Dev != "" && o.Dev == c.Dev) || (o.Dev == "" && strings.EqualFold(o.Name, name) && name != "Device")) {
			a.sput(c, "vpnpeer", rr.ID, o, true)
		}
	}
	if old := decode[VPNPeerRec](a.recGet("vpnpeer", id)); old != nil && old.User == c.Name {
		p.Created, p.NoTCP, p.NoUDP = old.Created, old.NoTCP, old.NoUDP
		if old.Name == name {
			p = *old
		}
	}
	if in.TCP != nil {
		p.NoTCP = !*in.TCP
	}
	if in.UDP != nil {
		p.NoUDP = !*in.UDP
	}
	if p.NoTCP && p.NoUDP {
		fail(w, 400, "keep TCP or UDP on: with both off nothing can pass")
		return
	}
	if p.IP == "" {
		fail(w, 507, "no VPN addresses left")
		return
	}
	if cur := decode[VPNPeerRec](a.recGet("vpnpeer", id)); cur == nil || *cur != p {
		if err := a.sput(c, "vpnpeer", id, p, false); err != nil {
			fail(w, 400, err.Error())
			return
		}
		select {
		case a.syncNow <- struct{}{}:
		default:
		}
	}
	cfg, err := a.vpnClientConfigLocked(p, priv, in.All)
	if err != nil {
		fail(w, 503, err.Error())
		return
	}
	if overTCP {
		a.mu.Unlock()
		err := a.vpnTCPFile(cfg, in.All)
		a.mu.Lock()
		if err != nil {
			fail(w, 503, err.Error())
			return
		}
	}
	cfg["id"] = id
	cfg["tcp"], cfg["udp"] = !p.NoTCP, !p.NoUDP
	if c, _ := cfg["conf"].(string); c != "" && !overTCP { // a QR code would be for another device
		cfg["qr"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(qrPNG(c, 380))
	}
	writeJSON(w, 200, cfg)
}

func (a *App) hVPNPeerDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	a.mu.Lock()
	p := decode[VPNPeerRec](a.recGet("vpnpeer", id))
	a.mu.Unlock()
	if p == nil {
		fail(w, 404, "not found")
		return
	}
	if p.User != c.Name && !c.U.can("users.manage", "*") {
		fail(w, 403, "not your device")
		return
	}
	a.delSigned(w, c, "vpnpeer", id)
}

// vpnPeerRule: a key belongs to the account that signed it; user managers may remove any.
func (a *App) vpnPeerRule(r, prev *Record, su *UserRec) error {
	owner := ""
	for _, x := range []*Record{prev, r} {
		if x == nil {
			continue
		}
		if p := decode[VPNPeerRec](x); p != nil && p.User != "" {
			owner = p.User
			break
		}
	}
	if su.Master || su.can("users.manage", "*") || (owner == r.By && (r.Del || vpnAllowed(su))) {
		return nil
	}
	return errors.New("signer may not change this VPN key")
}

var _ = context.Background
