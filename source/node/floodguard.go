package main

// 0.9.9: flood guard. Keeps the service up, and its sign-in safe, when addresses on the
// internet swarm it with connections or requests (a DDoS, a scanner, a password sprayer).
//
// Normal times, for internet addresses only (home network, VPN and loopback are never
// limited, and nor is anything that came through a tunnel on this device):
//   - at most fgOpenPerIP open connections and fgConnsPerMin new ones a minute per address,
//     and fgOpenTotal open internet connections in all; extra connections are closed at once,
//     before the TLS handshake, which is the expensive part;
//   - requests per address through a token bucket (fgReqRate a second, bursts of fgReqBurst);
//   - an address that keeps hitting the limits (fgStrikes in a minute) is dropped for
//     fgBlockFor; blocked addresses (also the cluster's 12 h sign-in blocks) are closed at accept.
//
// Attack mode starts when a device sees fgAttackRejects refusals in 10 s, fgAttackBlocked
// addresses blocked within 10 minutes, or its connection limit full. That device raises a
// critical alert and writes a "flood" record, so every device of the cluster goes strict too
// for at least fgAttackFor:
//   - addresses that have not signed in recently get far lower limits;
//   - for them, everything except signed-in requests, paired devices (device sign-in and
//     device-to-device calls) and the plain page is paused with 503: password sign-in, setup,
//     joining, guest links and File Drop. Nobody can guess a password or try an exploit on
//     those doors while the attack lasts; the VPN and paired phones keep working;
//   - addresses blocked three times are blocked on every device for 12 hours (at most
//     fgBanMax per attack, so a big botnet cannot flood the cluster database).
//
// What it cannot do: a flood big enough to fill the home internet line stops everything
// before it reaches any device. Only the internet provider, or a service in front such as
// Cloudflare, can absorb that. WireGuard (the VPN) stays silent to unknown senders, so it is
// the safe way in during an attack.

import (
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	fgOpenPerIP     = 48
	fgOpenPerIPHot  = 8
	fgOpenTotal     = 1024
	fgConnsPerMin   = 120
	fgConnsPerMinH  = 20
	fgReqRate       = 50.0 // requests a second per address
	fgReqBurst      = 300.0
	fgReqRateHot    = 5.0
	fgReqBurstHot   = 30.0
	fgStrikes       = 20 // refusals within a minute that block an address
	fgBlockFor      = 15 * time.Minute
	fgTrackMax      = 50000 // addresses tracked at once (memory stays bounded)
	fgGoodMax       = 4096
	fgGoodFor       = 30 * 24 * time.Hour
	fgAttackRejects = 1000 // refusals in 10 s
	fgAttackBlocked = 25   // addresses blocked within 10 minutes
	fgAttackFor     = 30 * time.Minute
	fgBanMax        = 200 // cluster-wide 12 h blocks written per attack
	fgPausedMsg     = "This cluster is under attack, so sign-in and guest links from the internet are paused for now. Use the VPN or a paired device, or try again later."
)

type fgIP struct {
	open     int
	winStart time.Time // one-minute window for new connections
	winConns int
	tokens   float64
	last     time.Time
	strikeAt time.Time
	strikes  int
	blocks   int
}

type floodGuard struct {
	mu       sync.Mutex
	now      func() time.Time
	ips      map[string]*fgIP
	good     map[string]time.Time // signed in from here recently
	blocked  map[string]time.Time // this device's short blocks
	cluster  map[string]bool      // the cluster's 12 h blocks (ipban records)
	remote   map[string]int64     // other devices in attack mode: node name -> until
	open     int
	winStart time.Time // ten-second window for refusals
	winRej   int
	recent   []time.Time // when addresses were blocked (last 10 minutes)

	since, until time.Time // this device's attack mode
	reason       string
	written      time.Time // last "flood" record write
	ended        bool      // attack mode ended: the record should go
	toBan        []string
	bansWritten  int
	top          map[string]int // refusals per address during the attack (capped)
	rejected     int64          // refusals since the attack began (or since start)
	blockedN     int64
	onAttack     func(reason string)
}

func newFloodGuard() *floodGuard {
	return &floodGuard{now: time.Now, ips: map[string]*fgIP{}, good: map[string]time.Time{}, blocked: map[string]time.Time{},
		cluster: map[string]bool{}, remote: map[string]int64{}, top: map[string]int{}}
}

var (
	fgOnce sync.Once
	fgOne  *floodGuard
)

// guard returns the device's flood guard (one per process).
func (a *App) guard() *floodGuard {
	fgOnce.Do(func() {
		fgOne = newFloodGuard()
		fgOne.onAttack = func(reason string) { a.floodAlert(reason) }
	})
	return fgOne
}

// hotLocked: this device or another one of the cluster is in attack mode.
func (g *floodGuard) hotLocked(now time.Time) bool {
	if now.Before(g.until) {
		return true
	}
	for _, u := range g.remote {
		if now.Unix() < u {
			return true
		}
	}
	return false
}

func (g *floodGuard) goodLocked(ip string, now time.Time) bool {
	t, ok := g.good[ip]
	return ok && now.Sub(t) < fgGoodFor
}

// entryLocked finds or makes the address's counters; nil when the table is full.
func (g *floodGuard) entryLocked(ip string, now time.Time) *fgIP {
	if e := g.ips[ip]; e != nil {
		return e
	}
	if len(g.ips) >= fgTrackMax {
		g.pruneLocked(now, 2*time.Minute)
		if len(g.ips) >= fgTrackMax {
			return nil
		}
	}
	e := &fgIP{winStart: now, tokens: fgReqBurst, last: now}
	g.ips[ip] = e
	return e
}

// rejectLocked counts a refusal; repeated ones block the address and may start attack mode.
func (g *floodGuard) rejectLocked(ip string, e *fgIP, now time.Time) {
	g.rejected++
	if now.Sub(g.winStart) > 10*time.Second {
		g.winStart, g.winRej = now, 0
	}
	g.winRej++
	if len(g.top) < 1000 || g.top[ip] > 0 {
		g.top[ip]++
	}
	if e != nil {
		if now.Sub(e.strikeAt) > time.Minute {
			e.strikeAt, e.strikes = now, 0
		}
		e.strikes++
		if e.strikes >= fgStrikes {
			e.strikes = 0
			e.blocks++
			g.blocked[ip] = now.Add(fgBlockFor)
			g.blockedN++
			g.recent = append(g.recent, now)
			if e.blocks >= 3 && g.hotLocked(now) && g.bansWritten+len(g.toBan) < fgBanMax && !g.cluster[ip] {
				g.toBan = append(g.toBan, ip)
			}
		}
	}
	n := 0
	for _, t := range g.recent {
		if now.Sub(t) < 10*time.Minute {
			g.recent[n] = t
			n++
		}
	}
	g.recent = g.recent[:n]
	switch {
	case g.winRej >= fgAttackRejects:
		g.attackLocked(now, fmt.Sprintf("%d refused connections or requests in 10 seconds", g.winRej))
	case len(g.recent) >= fgAttackBlocked:
		g.attackLocked(now, fmt.Sprintf("%d internet addresses blocked for flooding in 10 minutes", len(g.recent)))
	}
}

// attackLocked starts attack mode, or keeps it going for another fgAttackFor.
func (g *floodGuard) attackLocked(now time.Time, reason string) {
	start := !now.Before(g.until)
	g.until = now.Add(fgAttackFor)
	g.ended = false
	if start {
		g.since, g.reason = now, reason
		g.bansWritten, g.rejected, g.blockedN = 0, 0, 0
		g.top = map[string]int{}
		if g.onAttack != nil {
			go g.onAttack(reason)
		}
	}
}

// allowConn decides on a new connection from ip; true means it was counted as open.
func (g *floodGuard) allowConn(ip string) bool {
	if !bannable(ip) {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if until, ok := g.blocked[ip]; ok {
		if now.Before(until) {
			g.rejectLocked(ip, nil, now)
			return false
		}
		delete(g.blocked, ip)
	}
	if g.cluster[ip] {
		g.rejectLocked(ip, nil, now)
		return false
	}
	good, hot := g.goodLocked(ip, now), g.hotLocked(now)
	e := g.entryLocked(ip, now)
	if e == nil { // the table is full: that alone is an attack; only known addresses get in
		g.attackLocked(now, "too many internet addresses at once")
		if !good {
			g.rejectLocked(ip, nil, now)
			return false
		}
		g.open++
		return true
	}
	per, rate := fgOpenPerIP, fgConnsPerMin
	if hot && !good {
		per, rate = fgOpenPerIPHot, fgConnsPerMinH
	}
	if now.Sub(e.winStart) > time.Minute {
		e.winStart, e.winConns = now, 0
	}
	e.last = now
	switch {
	case e.open >= per, e.winConns >= rate:
		g.rejectLocked(ip, e, now)
		return false
	case g.open >= fgOpenTotal && !good:
		g.attackLocked(now, fmt.Sprintf("%d internet connections open at once", g.open))
		g.rejectLocked(ip, e, now)
		return false
	}
	e.winConns++
	e.open++
	g.open++
	return true
}

func (g *floodGuard) doneConn(ip string) {
	if !bannable(ip) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if e := g.ips[ip]; e != nil && e.open > 0 {
		e.open--
	}
	if g.open > 0 {
		g.open--
	}
}

// allowReq is the per-address request budget.
func (g *floodGuard) allowReq(ip string) bool {
	if !bannable(ip) {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	e := g.entryLocked(ip, now)
	if e == nil {
		return g.goodLocked(ip, now)
	}
	rate, burst := fgReqRate, fgReqBurst
	if g.hotLocked(now) && !g.goodLocked(ip, now) {
		rate, burst = fgReqRateHot, fgReqBurstHot
	}
	e.tokens += now.Sub(e.last).Seconds() * rate
	if e.tokens > burst {
		e.tokens = burst
	}
	e.last = now
	if e.tokens < 1 {
		g.rejectLocked(ip, e, now)
		return false
	}
	e.tokens--
	return true
}

// strict: requests from ip only get the paired-device doors (attack mode, not signed in lately).
func (g *floodGuard) strict(ip string) bool {
	if !bannable(ip) {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	return g.hotLocked(now) && !g.goodLocked(ip, now)
}

// markGood: ip signed in (or is a device of the cluster); it keeps normal limits in an attack.
func (g *floodGuard) markGood(ip string) {
	if !bannable(ip) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if t, ok := g.good[ip]; ok && now.Sub(t) < time.Hour {
		return
	}
	if len(g.good) >= fgGoodMax {
		old, oldT := "", now
		for k, t := range g.good {
			if t.Before(oldT) {
				old, oldT = k, t
			}
		}
		delete(g.good, old)
	}
	g.good[ip] = now
}

func (g *floodGuard) goodFresh(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	t, ok := g.good[ip]
	return ok && g.now().Sub(t) < time.Hour
}

// pruneLocked forgets idle addresses, expired blocks and old good addresses.
func (g *floodGuard) pruneLocked(now time.Time, idle time.Duration) {
	for k, e := range g.ips {
		if e.open == 0 && now.Sub(e.last) > idle {
			delete(g.ips, k)
		}
	}
	for k, t := range g.blocked {
		if !now.Before(t) {
			delete(g.blocked, k)
		}
	}
	for k, t := range g.good {
		if now.Sub(t) > fgGoodFor {
			delete(g.good, k)
		}
	}
	if !g.since.IsZero() && !now.Before(g.until) && !g.ended {
		g.ended = true
	}
}

// fgOpenPath: what strict mode still answers: the plain page, devices and signed-in calls.
func fgOpenPath(r *http.Request) bool {
	p := r.URL.Path
	switch {
	case r.Method == http.MethodGet && (p == "/" || strings.HasPrefix(p, "/assets/") || p == "/api/status"):
		return true
	case strings.HasPrefix(p, "/api/peer/"): // device to device: peer() checks the device's key
		return true
	case p == "/api/login/device": // a paired phone signs in with its key, not a password
		return true
	}
	return false
}

// hasSession: the request carries a live session (Bearer token or cookie).
func (a *App) hasSession(r *http.Request) bool {
	tok := ""
	if b := r.Header.Get("Authorization"); strings.HasPrefix(b, "Bearer ") {
		tok = strings.TrimPrefix(b, "Bearer ")
	} else if ck, err := r.Cookie("at_session"); err == nil {
		tok = ck.Value
	} else if ck, err := r.Cookie(pagesCookie); err == nil {
		tok = ck.Value
	}
	if tok == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions[tok] != nil
}

// floodWrap puts the request limits and attack mode in front of a handler.
func (a *App) floodWrap(h http.Handler) http.Handler { return a.floodWrapMode(h, true) }

// floodWrapMode: with strict false only the request limits apply (for listeners that sign
// people in their own way, like the web interface relay).
func (a *App) floodWrapMode(h http.Handler, strict bool) http.Handler {
	g := a.guard()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if !bannable(ip) {
			h.ServeHTTP(w, r)
			return
		}
		if !g.allowReq(ip) {
			w.Header().Set("Retry-After", "10")
			fail(w, http.StatusTooManyRequests, "too many requests from this address; wait a few seconds")
			return
		}
		if !strict {
			h.ServeHTTP(w, r)
			return
		}
		signed := false
		if !g.goodFresh(ip) {
			if signed = a.hasSession(r); signed {
				g.markGood(ip)
			}
		} else {
			signed = true
		}
		if !signed && !fgOpenPath(r) && g.strict(ip) {
			w.Header().Set("Retry-After", "600")
			fail(w, http.StatusServiceUnavailable, fgPausedMsg)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// fgListener closes connections the guard refuses, before TLS starts.
type fgListener struct {
	net.Listener
	g *floodGuard
}

func (l fgListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		ip := ""
		if h, _, err := net.SplitHostPort(c.RemoteAddr().String()); err == nil {
			ip = h
		}
		if !l.g.allowConn(ip) {
			c.Close()
			continue
		}
		return &fgConn{Conn: c, g: l.g, ip: ip}, nil
	}
}

type fgConn struct {
	net.Conn
	g    *floodGuard
	ip   string
	once sync.Once
}

func (c *fgConn) Close() error {
	c.once.Do(func() { c.g.doneConn(c.ip) })
	return c.Conn.Close()
}

// guardListen listens on addr behind the flood guard.
func (a *App) guardListen(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	// every caller serves HTTPS: a plain http:// request is sent on to it (httpsupgrade.go)
	return upgradeListener{fgListener{Listener: ln, g: a.guard()}}, nil
}

// ---------- the cluster side: records, alerts, settings ----------

type floodRec struct {
	Since   int64  `json:"since"`
	Until   int64  `json:"until"`
	Node    string `json:"node"`
	Reason  string `json:"reason"`
	Refused int64  `json:"refused"`
	Blocked int64  `json:"blocked"`
}

// validFloodRec: a device writes (or ends) its own attack record, unsigned, like "ipban";
// any device or a user manager may end one.
func (a *App) validFloodRec(r, prev *Record) error {
	if r.Sig != "" {
		su, err := a.signerOf(r)
		if err != nil {
			return err
		}
		if !canSome(su, "users.manage") {
			return fmt.Errorf("signer may not change attack records")
		}
		return nil
	}
	if a.recGet("node", r.Origin) == nil && r.Origin != a.node.NodeID {
		return fmt.Errorf("unknown device")
	}
	if r.Del {
		return nil
	}
	f := decode[floodRec](r)
	if r.Origin != r.ID || f == nil || len(r.Data) > 2048 || f.Until > time.Now().Add(fgAttackFor+time.Hour).Unix() {
		return fmt.Errorf("bad attack record")
	}
	return nil
}

func (a *App) floodAlert(reason string) {
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	body := fmt.Sprintf("%s is being flooded from the internet (%s). Every device is now strict for at least %d minutes: internet addresses that have not signed in recently get low limits, and sign-in, setup, guest links and File Drop are paused for them. Signed-in people, paired phones and the VPN keep working. See Settings › Cluster › Connection › Flood protection.", name, reason, int(fgAttackFor.Minutes()))
	go a.raise("attack", "", "Cluster under attack", body, "critical")
	go a.auditLog(&Ctx{Name: "system"}, "attack", reason, true)
}

// floodLoop: every 5 s, copies the cluster's blocks and other devices' attack records into
// the guard, writes the guard's 12 h blocks and its own attack record, and tidies up.
func (a *App) floodLoop() {
	g := a.guard()
	for {
		time.Sleep(5 * time.Second)
		a.floodTick(g)
	}
}

func (a *App) floodTick(g *floodGuard) {
	now := time.Now()
	a.mu.Lock()
	self := a.node.NodeID
	cl := map[string]bool{}
	for _, r := range a.recList("ipban") {
		if b := decode[ipBanRec](r); b != nil && b.Until > now.Unix() {
			cl[r.ID] = true
		}
	}
	rem := map[string]int64{}
	ownRec := false
	for _, r := range a.recList("flood") {
		f := decode[floodRec](r)
		if f == nil {
			continue
		}
		if r.ID == self {
			ownRec = true
			continue
		}
		if f.Until > now.Unix() {
			rem[f.Node] = f.Until
		}
	}
	a.mu.Unlock()

	g.mu.Lock()
	g.cluster, g.remote = cl, rem
	g.pruneLocked(now, 10*time.Minute)
	bans := g.toBan
	g.toBan = nil
	g.bansWritten += len(bans)
	var write *floodRec
	del := false
	switch {
	case now.Before(g.until) && !g.written.IsZero() && !ownRec:
		// someone ended this device's attack mode in Settings: end it here too
		g.until, g.ended, g.written = time.Time{}, false, time.Time{}
	case now.Before(g.until) && (g.written.IsZero() || now.Sub(g.written) > 5*time.Minute):
		write = &floodRec{Since: g.since.Unix(), Until: g.until.Unix(), Reason: g.reason, Refused: g.rejected, Blocked: g.blockedN}
		g.written = now
	case g.ended:
		g.ended, g.written, del = false, time.Time{}, ownRec
	}
	g.mu.Unlock()

	if len(bans) == 0 && write == nil && !del {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, ip := range bans {
		rec := ipBanRec{Until: now.Add(webBanFor).Unix(), At: now.Unix(), Node: a.node.Name, Why: "flood"}
		if err := a.recPut("ipban", ip, rec, false, "", nil); err != nil {
			logf("flood: block %s: %v", ip, err)
		}
	}
	if write != nil {
		write.Node = a.node.Name
		if err := a.recPut("flood", self, write, false, "", nil); err != nil {
			logf("flood: record: %v", err)
		}
	}
	if del {
		a.recPut("flood", self, floodRec{}, true, "", nil)
	}
}

// GET /api/floodguard: this device's view, and every device's attack record.
func (a *App) hFloodGuard(w http.ResponseWriter, r *http.Request, c *Ctx) {
	g := a.guard()
	g.mu.Lock()
	now := g.now()
	type ipN struct {
		IP string `json:"ip"`
		N  int    `json:"n"`
	}
	top := []ipN{}
	for k, v := range g.top {
		top = append(top, ipN{k, v})
	}
	sort.Slice(top, func(i, j int) bool { return top[i].N > top[j].N })
	if len(top) > 10 {
		top = top[:10]
	}
	blocked := 0
	for _, t := range g.blocked {
		if now.Before(t) {
			blocked++
		}
	}
	out := map[string]any{
		"hot": g.hotLocked(now), "attack": now.Before(g.until), "since": g.since.Unix(), "until": g.until.Unix(), "reason": g.reason,
		"refused": g.rejected, "blockedNow": blocked, "blocked": g.blockedN, "open": g.open, "tracked": len(g.ips), "top": top,
		"limits": map[string]any{"openPerIP": fgOpenPerIP, "connsPerMin": fgConnsPerMin, "reqRate": fgReqRate, "openTotal": fgOpenTotal, "blockMin": int(fgBlockFor.Minutes()), "attackMin": int(fgAttackFor.Minutes())},
	}
	g.mu.Unlock()
	a.mu.Lock()
	recs := []map[string]any{}
	for _, rr := range a.recList("flood") {
		if f := decode[floodRec](rr); f != nil && f.Until > now.Unix() {
			recs = append(recs, map[string]any{"node": f.Node, "since": f.Since, "until": f.Until, "reason": f.Reason, "refused": f.Refused, "blocked": f.Blocked})
		}
	}
	a.mu.Unlock()
	out["devices"] = recs
	writeJSON(w, 200, out)
}

// POST /api/floodguard/end: ends attack mode on every device (it starts again if the flood goes on).
func (a *App) hFloodGuardEnd(w http.ResponseWriter, r *http.Request, c *Ctx) {
	g := a.guard()
	g.mu.Lock()
	g.until, g.ended, g.written = time.Time{}, false, time.Time{}
	g.remote = map[string]int64{}
	g.mu.Unlock()
	a.mu.Lock()
	n := 0
	for _, rr := range a.recList("flood") {
		if !rr.Del && a.recPut("flood", rr.ID, floodRec{}, true, "", nil) == nil {
			n++
		}
	}
	a.mu.Unlock()
	a.auditLog(c, "attack_end", fmt.Sprintf("attack mode ended on %d device(s)", n), true)
	writeJSON(w, 200, map[string]any{"ended": n})
}
