package main

// ---------- The link an away PC keeps to the Cluster Master ----------
//
// A PC on a hotspot, a hotel or a friend's network can call home, but nothing at home can
// open a connection to it. While it is away it therefore keeps one connection to the
// Cluster Master open. When a device wants to reach it, the Cluster Master asks over that
// connection, the PC opens a second one, and the two are joined like any other hop
// (peerhop.go): TLS still runs end to end, pinned to the PC's certificate, and every call
// inside is signed as usual. No port, VPN or Windows network setting is needed.
//
// It is meant to cost next to nothing on a metered network: it is opened only when the PC
// is not on the home network and the Cluster Master cannot reach it directly, it carries
// one short line each way every 50 seconds while idle, and the background copying of file
// indexes is not done over it.

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	linkPing  = 50 * time.Second  // the Cluster Master's "still there?"; mobile NATs keep an idle TCP connection longer
	linkDead  = 130 * time.Second // two pings missed
	linkCheck = 15 * time.Second  // how often a PC looks whether it needs the link
)

type linkPeer struct {
	conn net.Conn
	wmu  sync.Mutex
}

func (p *linkPeer) send(line string) error {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	p.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := p.conn.Write([]byte(line + "\n"))
	return err
}

type linkWait struct {
	from string
	ch   chan net.Conn
}

// awayLinks: the links held here (as Cluster Master) and the one this device keeps.
type awayLinks struct {
	mu      sync.Mutex
	peers   map[string]*linkPeer // device ID -> its link
	waiting map[string]linkWait  // token -> who asked for a stream
}

// linkedIDs: the devices that keep a link to this one, for its own record.
func (a *App) linkedIDs() []string {
	a.links.mu.Lock()
	defer a.links.mu.Unlock()
	var out []string
	for id := range a.links.peers {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// linkedLocked: the Cluster Master holds a link from id. Caller holds a.mu.
func (a *App) linkedLocked(id string) bool {
	h := a.relayHolder()
	if h == id {
		return false
	}
	if h == a.node.NodeID {
		return slices.Contains(a.linkedIDs(), id)
	}
	n := decode[NodeRec](a.recGet("node", h))
	return n != nil && slices.Contains(n.Linked, id)
}

func (a *App) linked(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.linkedLocked(id)
}

func (a *App) linksChanged() {
	a.mu.Lock()
	a.publishSelfLocked()
	a.mu.Unlock()
	select {
	case a.syncNow <- struct{}{}:
	default:
	}
}

// linkDial opens a stream to a device over the link it keeps here. linked is false when it
// keeps none.
func (a *App) linkDial(ctx context.Context, id string) (c net.Conn, linked bool, err error) {
	tok := randHex(16)
	ch := make(chan net.Conn, 1)
	a.links.mu.Lock()
	p := a.links.peers[id]
	if p != nil {
		if a.links.waiting == nil {
			a.links.waiting = map[string]linkWait{}
		}
		a.links.waiting[tok] = linkWait{id, ch}
	}
	a.links.mu.Unlock()
	if p == nil {
		return nil, false, nil
	}
	defer func() {
		a.links.mu.Lock()
		delete(a.links.waiting, tok)
		a.links.mu.Unlock()
		if c == nil { // an answer that came just too late
			select {
			case late := <-ch:
				late.Close()
			default:
			}
		}
	}()
	if err := p.send("open " + tok); err != nil {
		p.conn.Close()
		return nil, true, err
	}
	select {
	case c := <-ch:
		return c, true, nil
	case <-ctx.Done():
		return nil, true, ctx.Err()
	case <-time.After(8 * time.Second):
		return nil, true, errors.New("the away device did not open the connection")
	}
}

// linkAuth: the same checks as for a hop.
func (a *App) linkAuth(w http.ResponseWriter, r *http.Request) (string, bool) {
	from := r.Header.Get("X-AT-From")
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case !a.inSite() || from == "" || from == a.node.NodeID || !a.peerOK(from, r):
		fail(w, 401, "node authentication failed")
	case !a.peerEpochOK(r):
		fail(w, 409, errBehindRecovery)
	case a.lockedLocked() != nil:
		fail(w, 423, lockMsg)
	default:
		return from, true
	}
	return "", false
}

// reachableDirectly: the device answers at one of its addresses without any help.
func (a *App) reachableDirectly(id string) bool {
	a.mu.Lock()
	n := decode[NodeRec](a.recGet("node", id))
	a.mu.Unlock()
	if n == nil {
		return false
	}
	cl := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: peerSNI}}}
	// all at once: the PC waits for this answer, and dead addresses each take the full time
	cands := a.addrCandidates(id, n)
	found := make(chan bool, len(cands))
	for _, c := range cands {
		go func(c string) {
			resp, err := cl.Get("https://" + c + "/api/status")
			if err != nil {
				found <- false
				return
			}
			var st struct{ Node string }
			json.NewDecoder(resp.Body).Decode(&st)
			resp.Body.Close()
			found <- st.Node == id
		}(c)
	}
	for range cands {
		if <-found {
			return true
		}
	}
	return false
}

// GET /api/peer/link on the Cluster Master: an away PC's link. Held until either side drops it.
func (a *App) hPeerLink(w http.ResponseWriter, r *http.Request) {
	from, ok := a.linkAuth(w, r)
	if !ok {
		return
	}
	a.mu.Lock()
	master := a.relayHolder() == a.node.NodeID
	a.mu.Unlock()
	if !master {
		fail(w, 421, "this device is not the Cluster Master")
		return
	}
	if a.reachableDirectly(from) {
		fail(w, 409, "not needed: the Cluster Master reaches this device directly")
		return
	}
	conn, rw, err := hijack(w)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	p := &linkPeer{conn: conn}
	a.links.mu.Lock()
	if a.links.peers == nil {
		a.links.peers = map[string]*linkPeer{}
	}
	if old := a.links.peers[from]; old != nil {
		old.conn.Close()
	}
	a.links.peers[from] = p
	a.links.mu.Unlock()
	a.mu.Lock()
	delete(a.unreach, from)
	a.online[from] = time.Now()
	a.mu.Unlock()
	a.linksChanged()
	logf("away link: %s connected", a.nodeNameSafe(from))
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(linkPing)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				a.mu.Lock()
				master := a.relayHolder() == a.node.NodeID
				a.mu.Unlock()
				if !master || p.send("ping") != nil { // the role moved: it links to the new one
					conn.Close()
					return
				}
			}
		}
	}()
	for {
		conn.SetReadDeadline(time.Now().Add(linkDead))
		if _, err := rw.Reader.ReadString('\n'); err != nil {
			break
		}
		a.mu.Lock()
		a.online[from] = time.Now()
		a.mu.Unlock()
	}
	close(done)
	conn.Close()
	a.links.mu.Lock()
	gone := a.links.peers[from] == p
	if gone {
		delete(a.links.peers, from)
	}
	a.links.mu.Unlock()
	if gone {
		a.linksChanged()
		logf("away link: %s disconnected", a.nodeNameSafe(from))
	}
}

// GET /api/peer/linkdata?t=TOKEN on the Cluster Master: the stream an away PC was asked for.
func (a *App) hPeerLinkData(w http.ResponseWriter, r *http.Request) {
	from, ok := a.linkAuth(w, r)
	if !ok {
		return
	}
	a.links.mu.Lock()
	wait, found := a.links.waiting[r.URL.Query().Get("t")]
	if found && wait.from == from {
		delete(a.links.waiting, r.URL.Query().Get("t"))
	}
	a.links.mu.Unlock()
	if !found || wait.from != from {
		fail(w, 410, "nobody is waiting for this connection any more")
		return
	}
	conn, rw, err := hijack(w)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	wait.ch <- &hopConn{Conn: conn, r: rw.Reader}
}

// ---------- the PC's side ----------

// awayLocked: this device is not on the Cluster Master's home network. No shared network is
// away; so is a shared network number that turns out to be somebody else's: another public
// address, or a Cluster Master that only answers at an address outside it. Caller holds a.mu.
func (a *App) awayLocked() bool {
	holder, self := a.relayHolder(), a.node.NodeID
	if holder == self {
		return false
	}
	me, h := decode[NodeRec](a.recGet("node", self)), decode[NodeRec](a.recGet("node", holder))
	if me == nil || h == nil || len(me.Nets) == 0 || len(h.Nets) == 0 {
		return false // not known: nothing is changed on a guess
	}
	shared := false
	for _, x := range me.Nets {
		for _, y := range h.Nets {
			shared = shared || sameSubnet(x, y)
		}
	}
	if !shared || (me.PublicIP != "" && h.PublicIP != "" && me.PublicIP != h.PublicIP) {
		return true
	}
	at, _, err := net.SplitHostPort(a.addrs[holder])
	if err != nil {
		return false
	}
	ip := net.ParseIP(at)
	return ip == nil || !ip.IsPrivate() && !slices.ContainsFunc(h.Nets, func(y ifInfo) bool { return y.IP == at })
}

// linkWanted: the Cluster Master to keep a link to, or "" when there is no need for one.
func (a *App) linkWanted() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.inSite() || a.lockedLocked() != nil || a.node.Mode == "lan" || a.node.Mode == "vpn" {
		return "" // "Home network only" and "Only on these adapters" mean what they say
	}
	// only when away: at home there is nothing to do
	holder := a.relayHolder()
	if !a.awayLocked() || !a.isOnline(holder) {
		return ""
	}
	return holder
}

// linkListener hands the streams of the link to an ordinary HTTPS server.
type linkListener struct {
	ch     chan net.Conn
	closed chan struct{}
}

func (l *linkListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *linkListener) Close() error   { return nil }
func (l *linkListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4zero} }

// linkConn: the far end is some cluster device behind the Cluster Master, so no address is
// reported that could be remembered as that device's own.
type linkConn struct{ net.Conn }

func (linkConn) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.IPv4zero} }

// linkLoop keeps the link up while this PC is away.
func (a *App) linkLoop() {
	ln := &linkListener{ch: make(chan net.Conn), closed: make(chan struct{})}
	served := false
	var next time.Time
	var wait time.Duration
	var lastNets string
	for {
		time.Sleep(linkCheck)
		if nets, _ := json.Marshal(localNets()); string(nets) != lastNets {
			lastNets, next, wait = string(nets), time.Time{}, 0 // another network: try at once
		}
		holder := a.linkWanted()
		if holder == "" || time.Now().Before(next) {
			continue
		}
		if !served {
			a.mu.Lock()
			h := a.rootH
			a.mu.Unlock()
			if h == nil {
				continue
			}
			s := &http.Server{Handler: a.floodWrap(h), TLSConfig: withClusterCert(a.cert), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 256 << 10}
			go s.ServeTLS(ln, "", "")
			served = true
		}
		started := time.Now()
		status, err := a.runLink(holder, ln)
		switch {
		case time.Since(started) > time.Minute: // it worked for a while: connect again soon
			wait = 0
		case status == 409: // reachable as it is
			wait = 10 * time.Minute
		case status == 404: // a Cluster Master on an older version
			wait = 30 * time.Minute
		default:
			wait = min(max(wait*2, 30*time.Second), 5*time.Minute)
			if err != nil && wait == 30*time.Second {
				logf("away link: %v", err)
			}
		}
		next = time.Now().Add(wait)
	}
}

// runLink opens the link and answers on it until it drops or is no longer wanted.
func (a *App) runLink(holder string, ln *linkListener) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, status, err := a.upgradeToMaster(ctx, holder, "/api/peer/link")
	if err != nil {
		return status, err
	}
	p := &linkPeer{conn: conn}
	logf("away link: connected to %s, so this PC can be reached from home", a.nodeNameSafe(holder))
	done := make(chan struct{})
	defer close(done)
	defer conn.Close()
	go func() {
		t := time.NewTicker(linkCheck)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if a.linkWanted() != holder { // home again, or another Cluster Master
					conn.Close()
					return
				}
			}
		}
	}()
	br := bufio.NewReader(conn)
	for {
		conn.SetReadDeadline(time.Now().Add(linkDead))
		line, err := br.ReadString('\n')
		if err != nil {
			logf("away link: closed")
			return status, nil
		}
		switch f := strings.Fields(line); {
		case len(f) == 1 && f[0] == "ping":
			if err := p.send("pong"); err != nil {
				return status, nil
			}
		case len(f) == 2 && f[0] == "open":
			go a.linkStream(holder, f[1], ln)
		}
	}
}

func (a *App) linkStream(holder, tok string, ln *linkListener) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := a.upgradeToMaster(ctx, holder, "/api/peer/linkdata?t="+url.QueryEscape(tok))
	if err != nil {
		logf("away link: %v", err)
		return
	}
	select {
	case ln.ch <- linkConn{track(c)}:
	case <-ctx.Done():
		c.Close()
	}
}
