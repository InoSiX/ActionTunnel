package main

// ---------- the VPN over TCP, for networks that block UDP ----------
//
// WireGuard speaks only UDP. For TCP each of its packets is sent on a TCP connection,
// two bytes of length before it. The Cluster Master listens on TCP 47112 beside UDP
// 47112 and hands the packets to the same WireGuard device (tcpBind). The Android app
// runs the other end itself. A PC imports its file into the WireGuard app, which can't,
// so Action Tunnel on that PC runs the other end on 127.0.0.1 (vpnRelay).

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.zx2c4.com/wireguard/conn"
)

const (
	vpnMaxPacket = 2048  // above any packet at vpnMTU
	vpnRelayPort = 47119 // the PC's end of a TCP connection, on 127.0.0.1 only
	vpnTCPIdle   = 3 * time.Minute
	vpnTCPMax    = 128
	vpnTCPPerIP  = 16
)

// Strangers can reach the TCP port, so a connection must start with a WireGuard
// handshake and get an answer (WireGuard only answers registered keys) or it is closed.
var (
	vpnTCPFirst  = 10 * time.Second
	vpnTCPAnswer = 20 * time.Second
)

func writeFrame(w io.Writer, p []byte) error {
	b := make([]byte, 2+len(p))
	binary.BigEndian.PutUint16(b, uint16(len(p)))
	copy(b[2:], p)
	_, err := w.Write(b)
	return err
}

func readFrame(r io.Reader, buf []byte) (int, error) {
	var h [2]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, err
	}
	n := int(binary.BigEndian.Uint16(h[:]))
	if n == 0 || n > len(buf) {
		return 0, errors.New("bad packet length")
	}
	_, err := io.ReadFull(r, buf[:n])
	return n, err
}

// ---------- Cluster Master ----------

// tcpBind is WireGuard's UDP socket plus a TCP listener on the same port.
type tcpBind struct {
	conn.Bind
	mu     sync.Mutex
	run    *tcpRun
	tcpErr string
}

type tcpRun struct {
	ln    net.Listener
	in    chan tcpPacket
	done  chan struct{}
	mu    sync.Mutex
	conns map[*tcpEP]bool
}

type tcpPacket struct {
	b  []byte
	ep *tcpEP
}

// tcpEP is the WireGuard endpoint of a peer connected over TCP.
type tcpEP struct {
	c        net.Conn
	src, dst netip.AddrPort // ours, theirs
	out      chan []byte
	closed   chan struct{}
	once     sync.Once
	answered atomic.Bool
}

func (e *tcpEP) ClearSrc()           {}
func (e *tcpEP) SrcToString() string { return e.src.Addr().String() }
func (e *tcpEP) DstToString() string { return e.dst.String() }
func (e *tcpEP) SrcIP() netip.Addr   { return e.src.Addr() }
func (e *tcpEP) DstIP() netip.Addr   { return e.dst.Addr() }
func (e *tcpEP) DstToBytes() []byte {
	b, _ := e.dst.MarshalBinary()
	return b
}
func (e *tcpEP) close() { e.once.Do(func() { close(e.closed); e.c.Close() }) }

func addrPort(a net.Addr) netip.AddrPort {
	p, _ := netip.ParseAddrPort(a.String())
	return netip.AddrPortFrom(p.Addr().Unmap(), p.Port())
}

func (b *tcpBind) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	fns, p, err := b.Bind.Open(port)
	if err != nil {
		return fns, p, err
	}
	ln, lerr := net.Listen("tcp", ":"+strconv.Itoa(int(p)))
	b.mu.Lock()
	defer b.mu.Unlock()
	if lerr != nil { // UDP still works
		b.tcpErr = lerr.Error()
		logf("VPN: cannot listen on TCP %d, only UDP works: %v", p, lerr)
		return fns, p, nil
	}
	r := &tcpRun{ln: ln, in: make(chan tcpPacket, 256), done: make(chan struct{}), conns: map[*tcpEP]bool{}}
	b.run, b.tcpErr = r, ""
	go r.accept()
	via := "TCP " + strconv.Itoa(int(p))
	fns = append(fns, func(packets [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		select {
		case <-r.done:
			return 0, net.ErrClosed
		case m := <-r.in:
			sizes[0], eps[0] = copy(packets[0], m.b), m.ep
			noteInbound(m.ep.SrcIP(), m.ep.DstIP(), via)
			return 1, nil
		}
	})
	return fns, p, nil
}

func (b *tcpBind) Close() error {
	b.mu.Lock()
	r := b.run
	b.run = nil
	b.mu.Unlock()
	if r != nil {
		close(r.done)
		r.ln.Close()
		r.mu.Lock()
		for e := range r.conns {
			e.close()
		}
		r.mu.Unlock()
	}
	return b.Bind.Close()
}

func (b *tcpBind) Send(bufs [][]byte, ep conn.Endpoint) error {
	e, ok := ep.(*tcpEP)
	if !ok {
		return b.Bind.Send(bufs, ep)
	}
	e.answered.Store(true)
	for _, p := range bufs {
		select {
		case <-e.closed:
			return net.ErrClosed
		case e.out <- append([]byte(nil), p...):
		default: // a full queue drops the packet, as a network would
		}
	}
	return nil
}

func (b *tcpBind) status() (listening bool, err string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.run != nil, b.tcpErr
}

func (r *tcpRun) accept() {
	for {
		c, err := r.ln.Accept()
		if err != nil {
			select {
			case <-r.done:
				return
			case <-time.After(time.Second): // such as too many open files
				continue
			}
		}
		e := &tcpEP{c: c, src: addrPort(c.LocalAddr()), dst: addrPort(c.RemoteAddr()), out: make(chan []byte, 256), closed: make(chan struct{})}
		r.mu.Lock()
		same := 0
		for o := range r.conns {
			if o.DstIP() == e.DstIP() {
				same++
			}
		}
		full := len(r.conns) >= vpnTCPMax || same >= vpnTCPPerIP
		select {
		case <-r.done:
			full = true
		default:
		}
		if !full {
			r.conns[e] = true
		}
		r.mu.Unlock()
		if full {
			c.Close()
			continue
		}
		go r.serve(e)
	}
}

func (r *tcpRun) serve(e *tcpEP) {
	defer func() {
		e.close()
		r.mu.Lock()
		delete(r.conns, e)
		r.mu.Unlock()
	}()
	go func() {
		for {
			select {
			case <-e.closed:
				return
			case p := <-e.out:
				e.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if writeFrame(e.c, p) != nil {
					e.close()
					return
				}
			}
		}
	}()
	unanswered := time.AfterFunc(vpnTCPAnswer, func() {
		if !e.answered.Load() {
			e.close()
		}
	})
	defer unanswered.Stop()
	br := bufio.NewReader(e.c)
	buf := make([]byte, vpnMaxPacket)
	for first := true; ; first = false {
		wait := vpnTCPIdle
		if first {
			wait = vpnTCPFirst
		}
		e.c.SetReadDeadline(time.Now().Add(wait))
		n, err := readFrame(br, buf)
		if err != nil {
			return
		}
		if first && (n != 148 || binary.LittleEndian.Uint32(buf) != 1) { // a handshake initiation
			return
		}
		select {
		case r.in <- tcpPacket{append([]byte(nil), buf[:n]...), e}:
		case <-e.closed:
			return
		}
	}
}

// ---------- the PC's end ----------

// VPNRelayConf: this PC has a WireGuard file that connects over TCP, through here.
type VPNRelayConf struct {
	IPs []string `json:"ips,omitempty"` // the cluster's internet addresses when the file was made
}

var vpnRelayRun struct {
	sync.Mutex
	u *net.UDPConn
}

// canRelay: the request comes from this PC itself, which can run the relay.
func canRelay(loopback bool) bool {
	return loopback && (runtime.GOOS == "windows" || runtime.GOOS == "linux") && !isDSM()
}

// vpnRelayTargets: the Cluster Master's internet addresses now; the name's current
// address first, then those noted when the file was made (with the tunnel half up, the
// name may not resolve).
func (a *App) vpnRelayTargets() []string {
	a.mu.Lock()
	cfg, err := a.vpnClientConfigLocked(VPNPeerRec{}, "", false)
	var ips []string
	if a.node.VPNRelay != nil {
		ips = a.node.VPNRelay.IPs
	}
	a.mu.Unlock()
	if err != nil {
		return nil
	}
	eps, _ := cfg["endpoints"].([]string)
	out := append([]string(nil), eps...)
	if len(eps) > 0 {
		_, port, _ := net.SplitHostPort(eps[0])
		for _, ip := range ips {
			out = append(out, net.JoinHostPort(ip, port))
		}
	}
	return out
}

// startVPNRelay listens on 127.0.0.1 once; it connects out only while WireGuard sends.
func (a *App) startVPNRelay() error {
	vpnRelayRun.Lock()
	defer vpnRelayRun.Unlock()
	if vpnRelayRun.u != nil {
		return nil
	}
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: vpnRelayPort})
	if err != nil {
		return err
	}
	vpnRelayRun.u = u
	go vpnRelay(u, a.vpnRelayTargets)
	return nil
}

// vpnRelay carries the packets arriving on u to the first target that answers, and back.
func vpnRelay(u *net.UDPConn, targets func() []string) {
	var mu sync.Mutex
	var tc net.Conn
	var app *net.UDPAddr // where WireGuard sends from
	dialing := false
	defer func() {
		mu.Lock()
		if tc != nil {
			tc.Close()
		}
		mu.Unlock()
	}()
	drop := func(c net.Conn) {
		c.Close()
		mu.Lock()
		if tc == c {
			tc = nil
		}
		mu.Unlock()
	}
	connect := func() {
		var c net.Conn
		for _, t := range targets() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			d, err := (&net.Dialer{}).DialContext(ctx, "tcp", t)
			cancel()
			if err == nil {
				c = d
				break
			}
		}
		mu.Lock()
		tc, dialing = c, false
		mu.Unlock()
		if c == nil {
			return
		}
		br, buf := bufio.NewReader(c), make([]byte, vpnMaxPacket)
		for {
			c.SetReadDeadline(time.Now().Add(vpnTCPIdle))
			n, err := readFrame(br, buf)
			if err != nil {
				drop(c)
				return
			}
			mu.Lock()
			to := app
			mu.Unlock()
			u.WriteToUDP(buf[:n], to)
		}
	}
	buf := make([]byte, vpnMaxPacket)
	for {
		n, from, err := u.ReadFromUDP(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			continue // Windows reports a closed WireGuard port here
		}
		mu.Lock()
		app = from
		c := tc
		if c == nil && !dialing {
			dialing = true
			go connect()
		}
		mu.Unlock()
		if c != nil { // until connected, packets are dropped; WireGuard sends again
			c.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if writeFrame(c, buf[:n]) != nil {
				drop(c)
			}
		}
	}
}

// allButIPs is 0.0.0.0/0 without the given addresses, so that the relay's own
// connection to them stays outside the tunnel.
func allButIPs(ips []netip.Addr) []string {
	out := []netip.Prefix{netip.PrefixFrom(netip.IPv4Unspecified(), 0)}
	for _, ip := range ips {
		next := []netip.Prefix{}
		for _, p := range out {
			if !p.Contains(ip) {
				next = append(next, p)
				continue
			}
			// the other half at every level below p
			for bits := p.Bits() + 1; bits <= 32; bits++ {
				b := ip.As4()
				v := binary.BigEndian.Uint32(b[:]) ^ (1 << (32 - bits))
				binary.BigEndian.PutUint32(b[:], v)
				next = append(next, netip.PrefixFrom(netip.AddrFrom4(b), bits).Masked())
			}
		}
		out = next
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Addr().Less(out[j].Addr()) })
	s := make([]string, len(out))
	for i, p := range out {
		s[i] = p.String()
	}
	if len(ips) == 0 { // exactly 0.0.0.0/0 makes WireGuard for Windows block the relay
		return []string{"0.0.0.0/1", "128.0.0.0/1"}
	}
	return s
}

// vpnTCPFile turns a new PC file into one that connects over TCP through this PC.
func (a *App) vpnTCPFile(cfg map[string]any, all bool) error {
	eps, _ := cfg["endpoints"].([]string)
	if len(eps) == 0 {
		return errors.New("TCP needs the cluster's internet name or public address; it has none yet")
	}
	ips := []netip.Addr{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, e := range eps {
		host, _, _ := net.SplitHostPort(e)
		found, _ := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
		for _, ip := range found {
			ips = append(ips, ip.Unmap())
		}
	}
	if len(ips) == 0 {
		return errors.New("the cluster's internet name does not resolve right now; try again")
	}
	if err := a.startVPNRelay(); err != nil {
		return errors.New("this PC cannot open the local port for TCP: " + err.Error())
	}
	a.mu.Lock()
	a.node.VPNRelay = &VPNRelayConf{}
	for _, ip := range ips {
		a.node.VPNRelay.IPs = append(a.node.VPNRelay.IPs, ip.String())
	}
	a.saveNode()
	a.mu.Unlock()
	ep := net.JoinHostPort("127.0.0.1", strconv.Itoa(vpnRelayPort))
	conf, _ := cfg["conf"].(string)
	old, _ := cfg["endpoint"].(string)
	conf = strings.Replace(conf, "Endpoint = "+old+"\n", "Endpoint = "+ep+"\n", 1)
	if all {
		was, _ := cfg["allowed"].([]string)
		now := allButIPs(ips)
		conf = strings.Replace(conf, "AllowedIPs = "+strings.Join(was, ", ")+"\n", "AllowedIPs = "+strings.Join(now, ", ")+"\n", 1)
		cfg["allowed"] = now
	}
	cfg["conf"], cfg["endpoint"] = conf, ep
	return nil
}
