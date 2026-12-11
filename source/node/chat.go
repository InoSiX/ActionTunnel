package main

// ---------- Chat (0.7.0) ----------
//
// An IRC server on the Cluster Master. Everyone in the cluster talks in channels (#general
// to start with); each person shows as USERNAME@DEVICE, the account and the device they are
// signed in on, so "six@SiX-PC" and "six@Pixel" are told apart.
//
// The apps (web, Windows, Android) use it through the HTTP API below, which waits for new
// lines (long poll). Ordinary IRC programs (HexChat, mIRC, irssi, WeeChat…) can connect too:
// TLS on port 6697 of the Cluster Master, the server password being "account:password"
// (add ":123456" for an account with two-factor sign-in). Their nick there is
// USERNAME|DEVICE, since IRC does not allow "@" in a nick; the host part shows the device.

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const ircPort = 6697

type chatMsg struct {
	Seq  int64     `json:"seq"`
	T    int64     `json:"t"`
	Chan string    `json:"chan"`
	Nick string    `json:"nick"` // user@device
	User string    `json:"user"` // the account, for its picture
	Kind string    `json:"kind"` // msg, action, join, part, topic, notice, file
	Text string    `json:"text"`
	File *chatFile `json:"file,omitempty"` // kind file (0.7.1)
}

type chatMember struct {
	nick, user string
	seen       time.Time
	irc        *ircConn // nil: an app
}

type chatHub struct {
	mu      sync.Mutex
	seq     int64
	msgs    []chatMsg // all channels, oldest first (the last 2000)
	topics  map[string]string
	members map[string]map[string]*chatMember // channel -> nick -> member
	wake    chan struct{}                     // closed and replaced on every new line
	dirty   bool
	a       *App
}

var chatNameRe = regexp.MustCompile(`^#[\p{L}\p{N}_\-.]{1,40}$`)

func newChatHub(a *App) *chatHub {
	h := &chatHub{topics: map[string]string{"#general": "The whole cluster"}, members: map[string]map[string]*chatMember{"#general": {}}, wake: make(chan struct{}), a: a}
	var saved struct {
		Seq    int64
		Msgs   []chatMsg
		Topics map[string]string
	}
	if a.vault.Load("chat.dat", &saved) == nil {
		h.seq, h.msgs = saved.Seq, saved.Msgs
		for k, v := range saved.Topics {
			h.topics[k] = v
			if h.members[k] == nil {
				h.members[k] = map[string]*chatMember{}
			}
		}
	}
	go h.loop()
	return h
}

// loop saves the history now and then and lets app members who stopped asking go.
func (h *chatHub) loop() {
	for {
		time.Sleep(20 * time.Second)
		h.mu.Lock()
		for ch, m := range h.members {
			for n, mb := range m {
				// 0.7.9: a watch room's channel lets go sooner (its window asks every few seconds)
				idle := 75 * time.Second
				if strings.HasPrefix(ch, "#watch-") {
					idle = 30 * time.Second
				}
				if mb.irc == nil && time.Since(mb.seen) > idle {
					delete(m, n)
					h.addLocked(chatMsg{Chan: ch, Nick: n, User: mb.user, Kind: "part", Text: "left"})
				}
			}
		}
		h.dropEmptyLocked()
		var save any
		if h.dirty {
			h.dirty = false
			topics := make(map[string]string, len(h.topics))
			for k, v := range h.topics {
				topics[k] = v
			}
			save = struct {
				Seq    int64
				Msgs   []chatMsg
				Topics map[string]string
			}{h.seq, append([]chatMsg{}, h.msgs...), topics}
		}
		h.mu.Unlock()
		if save != nil {
			h.a.vault.Save("chat.dat", save)
		}
	}
}

// addLocked records a line and wakes everyone waiting. Caller holds h.mu.
func (h *chatHub) addLocked(m chatMsg) chatMsg {
	h.seq++
	m.Seq, m.T = h.seq, time.Now().Unix()
	h.msgs = append(h.msgs, m)
	if len(h.msgs) > 2000 {
		h.msgs = h.msgs[len(h.msgs)-2000:]
	}
	h.dirty = true
	close(h.wake)
	h.wake = make(chan struct{})
	// IRC programs in the channel see it too (not the one who sent it)
	for _, mb := range h.members[m.Chan] {
		if mb.irc != nil && mb.nick != m.Nick {
			mb.irc.sendMsg(m)
		}
	}
	return m
}

// dropEmptyLocked (0.7.9): a watch room's channel exists only while someone is in it; when
// the last one leaves, it goes, with its lines.
func (h *chatHub) dropEmptyLocked() {
	for ch, m := range h.members {
		if !strings.HasPrefix(ch, "#watch-") || len(m) > 0 {
			continue
		}
		delete(h.members, ch)
		delete(h.topics, ch)
		keep := h.msgs[:0]
		for _, x := range h.msgs {
			if x.Chan != ch {
				keep = append(keep, x)
			}
		}
		h.msgs = keep
		h.dirty = true
	}
}

// join adds a member to a channel (creating it); true when they were not in it yet.
func (h *chatHub) joinLocked(ch, nick, user string, irc *ircConn) bool {
	if h.members[ch] == nil {
		h.members[ch] = map[string]*chatMember{}
	}
	if mb := h.members[ch][nick]; mb != nil {
		mb.seen = time.Now()
		if irc != nil {
			mb.irc = irc
		}
		return false
	}
	h.members[ch][nick] = &chatMember{nick: nick, user: user, seen: time.Now(), irc: irc}
	h.addLocked(chatMsg{Chan: ch, Nick: nick, User: user, Kind: "join", Text: "joined"})
	return true
}

func (h *chatHub) channelsLocked() []map[string]any {
	names := []string{}
	for k := range h.members {
		names = append(names, k)
	}
	sort.Strings(names)
	out := []map[string]any{}
	for _, k := range names {
		mem := []map[string]any{}
		for _, mb := range h.members[k] {
			mem = append(mem, map[string]any{"nick": mb.nick, "user": mb.user, "irc": mb.irc != nil})
		}
		sort.Slice(mem, func(i, j int) bool { return fmt.Sprint(mem[i]["nick"]) < fmt.Sprint(mem[j]["nick"]) })
		out = append(out, map[string]any{"name": k, "topic": h.topics[k], "members": mem})
	}
	return out
}

// chatNick: USERNAME@DEVICE for the caller. The device is the phone they use, or the device
// of the cluster their app is signed in on (the app says which; it must be one of the cluster's).
func (a *App) chatNick(c *Ctx, dev string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	name := ""
	if c.Dev != "" {
		if d := decode[DeviceRec](a.recGet("device", c.Dev)); d != nil {
			name = strings.SplitN(d.Name, " (", 2)[0]
		}
	}
	if name == "" && dev != "" {
		for _, rr := range a.recList("node") {
			if n := decode[NodeRec](rr); n != nil && (rr.ID == dev || strings.EqualFold(n.Name, dev)) {
				name = n.Name
			}
		}
	}
	if name == "" {
		name = "web"
	}
	return c.Name + "@" + strings.ReplaceAll(name, " ", "-")
}

func (a *App) chat() *chatHub {
	a.chatOnce.Do(func() { a.chatH = newChatHub(a) })
	return a.chatH
}

// GET /api/chat?since=SEQ&device=ID&wait=1: lines after SEQ (waits up to 25 s for one), the
// channels with who is in them. Asking keeps the caller in the channels they joined.
func (a *App) hChat(w http.ResponseWriter, r *http.Request, c *Ctx) {
	q := r.URL.Query()
	h := a.chat()
	nick := a.chatNick(c, q.Get("device"))
	since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	joined := strings.Split(q.Get("chans"), ",")
	open := watchChans() // before h.mu: the watch rooms lock is taken first elsewhere
	h.mu.Lock()
	if len(joined) == 1 && joined[0] == "" {
		joined = []string{"#general"}
	}
	for _, ch := range joined {
		if chatNameRe.MatchString(ch) && (!strings.HasPrefix(ch, "#watch-") || open[ch]) {
			h.joinLocked(ch, nick, c.Name, nil)
		}
	}
	wake := h.wake
	h.mu.Unlock()
	if q.Get("wait") == "1" && since > 0 {
		h.mu.Lock()
		newer := h.seq > since
		h.mu.Unlock()
		if !newer {
			select {
			case <-wake:
			case <-time.After(25 * time.Second):
			case <-r.Context().Done():
				return
			}
		}
	}
	h.mu.Lock()
	out := []chatMsg{}
	for _, m := range h.msgs {
		if m.Seq > since {
			out = append(out, m)
		}
	}
	if since == 0 && len(out) > 300 {
		out = out[len(out)-300:]
	}
	res := map[string]any{"me": nick, "seq": h.seq, "msgs": out, "channels": h.channelsLocked(), "ircPort": ircPort}
	users := map[string]bool{}
	for _, m := range out {
		users[m.User] = true
	}
	for _, m := range h.members {
		for _, mb := range m {
			users[mb.user] = true
		}
	}
	h.mu.Unlock()
	// the pictures of the people in view (0.7.0)
	av := map[string]string{}
	a.mu.Lock()
	for u := range users {
		if t := avatarTag(a.userRec(u)); t != "" {
			av[u] = t
		}
	}
	a.mu.Unlock()
	res["avatars"] = av
	writeJSON(w, 200, res)
}

// POST /api/chat {chan, text, device} — a line; "/me …", "/join #x", "/part", "/topic …" work as in IRC.
func (a *App) hChatSend(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Chan, Text, Device string }
	if !readJSON(w, r, &in) {
		return
	}
	in.Text = strings.TrimRight(strings.ReplaceAll(in.Text, "\r", ""), "\n ")
	if len(in.Text) > 2000 {
		fail(w, 400, "the line is too long (2000 characters at most)")
		return
	}
	if !chatNameRe.MatchString(in.Chan) {
		fail(w, 400, "channel names start with # and use letters, digits, - _ .")
		return
	}
	nick := a.chatNick(c, in.Device)
	h := a.chat()
	h.mu.Lock()
	defer h.mu.Unlock()
	kind, text := "msg", in.Text
	if strings.HasPrefix(text, "/") {
		cmd, arg, _ := strings.Cut(text, " ")
		arg = strings.TrimSpace(arg)
		switch strings.ToLower(cmd) {
		case "/me":
			kind, text = "action", stripCRLF(arg)
		case "/join":
			if !strings.HasPrefix(arg, "#") {
				arg = "#" + arg
			}
			if !chatNameRe.MatchString(arg) {
				fail(w, 400, "channel names start with # and use letters, digits, - _ .")
				return
			}
			h.joinLocked(arg, nick, c.Name, nil)
			writeJSON(w, 200, map[string]any{"ok": true, "chan": arg})
			return
		case "/part", "/leave":
			if m := h.members[in.Chan]; m != nil && m[nick] != nil {
				delete(m, nick)
				h.addLocked(chatMsg{Chan: in.Chan, Nick: nick, User: c.Name, Kind: "part", Text: "left"})
			}
			h.dropEmptyLocked()
			writeJSON(w, 200, map[string]any{"ok": true, "left": in.Chan})
			return
		case "/topic":
			arg = stripCRLF(arg)
			h.topics[in.Chan] = arg
			kind, text = "topic", arg
		default:
			fail(w, 400, "unknown command; try /me, /join #name, /part or /topic")
			return
		}
	}
	if strings.TrimSpace(text) == "" && kind != "topic" {
		okJSON(w)
		return
	}
	h.joinLocked(in.Chan, nick, c.Name, nil)
	m := h.addLocked(chatMsg{Chan: in.Chan, Nick: nick, User: c.Name, Kind: kind, Text: text})
	writeJSON(w, 200, map[string]any{"ok": true, "seq": m.Seq})
}

// DELETE /api/chat?seq=N (0.7.7): the master or an account that manages users removes a line
// (and its file). Everyone's view drops it: a "delete" line naming it goes out like any other,
// so the apps that already showed it take it away. IRC programs keep what they received.
func (a *App) hChatDelete(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.U.Master && !c.U.can("users.manage", "*") {
		fail(w, 403, "only the master or an administrator can delete chat messages")
		return
	}
	seq, _ := strconv.ParseInt(r.URL.Query().Get("seq"), 10, 64)
	h := a.chat()
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, m := range h.msgs {
		if m.Seq != seq {
			continue
		}
		if m.Kind == "delete" {
			break
		}
		h.msgs = append(h.msgs[:i:i], h.msgs[i+1:]...)
		if m.File != nil && m.File.ID != "" && !strings.ContainsAny(m.File.ID, `/\.`) {
			os.Remove(filepath.Join(a.chatFileDir(), m.File.ID))
		}
		h.addLocked(chatMsg{Chan: m.Chan, Nick: a.chatNick(c, r.URL.Query().Get("device")), User: c.Name, Kind: "delete", Text: strconv.FormatInt(seq, 10)})
		a.auditLog(c, "chat.delete", fmt.Sprintf("%s: %s: %.80s", m.Chan, m.Nick, m.Text), true)
		okJSON(w)
		return
	}
	fail(w, 404, "that message is no longer there")
}

// ---------- IRC over TLS for ordinary IRC programs ----------

type ircConn struct {
	h          *chatHub
	c          net.Conn
	w          *bufio.Writer
	nick, user string // nick on the wire (user|device), account
	full       string // user@device, as the apps show it
	dev        string
	chans      map[string]bool
	out        chan string // lines to send, written by their own goroutine (never under the hub's lock)
}

func stripCRLF(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}

func ircNick(full string) string { return strings.Replace(stripCRLF(full), "@", "|", 1) }

func (ic *ircConn) send(f string, v ...any) {
	defer func() { recover() }() // the connection closed meanwhile
	line := strings.NewReplacer("\r", "", "\n", "").Replace(fmt.Sprintf(f, v...))
	select {
	case ic.out <- line:
	default: // a client that does not read: drop rather than hold everyone up
	}
}

func (ic *ircConn) writer() {
	for l := range ic.out {
		ic.c.SetWriteDeadline(time.Now().Add(15 * time.Second))
		ic.w.WriteString(l + "\r\n")
		if len(ic.out) == 0 {
			if ic.w.Flush() != nil {
				ic.c.Close()
				return
			}
		}
	}
}

func (ic *ircConn) prefix(full string) string {
	full = strings.NewReplacer("\r", "", "\n", "").Replace(full)
	u, d, _ := strings.Cut(full, "@")
	return ircNick(full) + "!" + u + "@" + d
}

func (ic *ircConn) sendMsg(m chatMsg) {
	switch m.Kind {
	case "msg":
		for _, l := range strings.Split(m.Text, "\n") {
			ic.send(":%s PRIVMSG %s :%s", ic.prefix(m.Nick), m.Chan, strings.TrimRight(l, "\r"))
		}
	case "action":
		ic.send(":%s PRIVMSG %s :\x01ACTION %s\x01", ic.prefix(m.Nick), m.Chan, stripCRLF(m.Text))
	case "notice":
		ic.send(":%s NOTICE %s :%s", ic.prefix(m.Nick), m.Chan, stripCRLF(m.Text))
	case "join":
		ic.send(":%s JOIN %s", ic.prefix(m.Nick), m.Chan)
	case "part":
		ic.send(":%s PART %s :%s", ic.prefix(m.Nick), m.Chan, stripCRLF(m.Text))
	case "topic":
		ic.send(":%s TOPIC %s :%s", ic.prefix(m.Nick), m.Chan, stripCRLF(m.Text))
	case "file":
		if m.File != nil {
			ic.send(":%s PRIVMSG %s :\x01ACTION shares a file: %s (%s). It is offered to you by DCC.\x01", ic.prefix(m.Nick), m.Chan, stripCRLF(m.File.Name), humanBytes(m.File.Size))
			ic.dccOffer(m)
		}
	}
}

// ircLoop listens on the Cluster Master only; it starts and stops as the role moves.
func (a *App) ircLoop() {
	var ln net.Listener
	for {
		a.mu.Lock()
		master := a.roleHolder("chat") == a.node.NodeID && a.inSite() && a.lockedLocked() == nil
		cert := a.cert
		a.mu.Unlock()
		if master && ln == nil {
			l, err := tls.Listen("tcp", fmt.Sprintf(":%d", ircPort), &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
			if err == nil {
				ln = l
				logf("chat: IRC over TLS on port %d", ircPort)
				go func(l net.Listener) {
					for {
						c, err := l.Accept()
						if err != nil {
							return
						}
						go func() { defer trackLive(c)(); a.ircServe(c) }()
					}
				}(l)
			}
		} else if !master && ln != nil {
			ln.Close()
			ln = nil
		}
		time.Sleep(30 * time.Second)
	}
}

var ircFails = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

// ircFailTake checks the 5-attempt window and reserves a failure slot under one lock so
// concurrent sign-in attempts cannot bypass the lockout. Call ircFailClear on success.
func ircFailTake(ip string) (time.Time, bool) {
	now := time.Now()
	ircFails.Lock()
	defer ircFails.Unlock()
	keep := ircFails.m[ip][:0]
	for _, t := range ircFails.m[ip] {
		if now.Sub(t) < 5*time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 5 {
		ircFails.m[ip] = keep
		return time.Time{}, false
	}
	ircFails.m[ip] = append(keep, now)
	return now, true
}

func ircFailClear(ip string, ts time.Time) {
	ircFails.Lock()
	defer ircFails.Unlock()
	l := ircFails.m[ip]
	for i, t := range l {
		if t.Equal(ts) {
			ircFails.m[ip] = append(l[:i], l[i+1:]...)
			return
		}
	}
}

var ircDevRe = regexp.MustCompile(`[^\p{L}\p{N}_\-.]`)

func pruneIRCFails() {
	now := time.Now()
	ircFails.Lock()
	for ip, l := range ircFails.m {
		kept := l[:0]
		for _, t := range l {
			if now.Sub(t) < 5*time.Minute {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(ircFails.m, ip)
		} else {
			ircFails.m[ip] = kept
		}
	}
	ircFails.Unlock()
}

func isSixDigits(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// splitPwTOTP splits a trailing :123456 TOTP code off raw only when hasTOTP is true
// and the part after the last ':' is six digits, so passwords containing ':' still work.
func splitPwTOTP(raw string, hasTOTP bool) (pw, code string) {
	if hasTOTP {
		if i := strings.LastIndexByte(raw, ':'); i >= 0 && isSixDigits(raw[i+1:]) {
			return raw[:i], raw[i+1:]
		}
	}
	return raw, ""
}

func (a *App) ircServe(c net.Conn) {
	defer c.Close()
	ip, _, _ := net.SplitHostPort(c.RemoteAddr().String())
	h := a.chat()
	ic := &ircConn{h: h, c: c, w: bufio.NewWriter(c), chans: map[string]bool{}, out: make(chan string, 512)}
	go ic.writer()
	defer func() { time.Sleep(200 * time.Millisecond); close(ic.out) }()
	rd := bufio.NewReaderSize(c, 4096)
	srv := "actiontunnel"
	var pass, nickWanted string
	registered := false
	quit := func(why string) {
		h.mu.Lock()
		for ch := range ic.chans {
			if m := h.members[ch]; m != nil && m[ic.full] != nil && m[ic.full].irc == ic {
				delete(m, ic.full)
				h.addLocked(chatMsg{Chan: ch, Nick: ic.full, User: ic.user, Kind: "part", Text: why})
			}
		}
		h.mu.Unlock()
	}
	for {
		c.SetReadDeadline(time.Now().Add(4 * time.Minute))
		line, err := rd.ReadString('\n')
		if err != nil {
			if registered {
				quit("connection closed")
			}
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if len(line) > 2100 {
			continue
		}
		cmd, rest, _ := strings.Cut(line, " ")
		cmd = strings.ToUpper(cmd)
		trail := ""
		if i := strings.Index(rest, " :"); i >= 0 {
			trail, rest = rest[i+2:], rest[:i]
		} else if strings.HasPrefix(rest, ":") {
			trail, rest = rest[1:], ""
		}
		args := strings.Fields(rest)
		arg := func(i int) string {
			if i < len(args) {
				return args[i]
			}
			if i == len(args) {
				return trail
			}
			return ""
		}
		if !registered {
			switch cmd {
			case "CAP":
				if arg(0) == "LS" {
					ic.send(":%s CAP * LS :", srv)
				}
			case "PASS":
				pass = arg(0)
			case "NICK":
				nickWanted = arg(0)
			case "USER":
				// the server password is account:password[:2fa-code]; the nick picks the device name
				ts, allowed := ircFailTake(ip)
				user, restPw, _ := strings.Cut(pass, ":")
				a.mu.Lock()
				u := a.userRec(strings.ToLower(user))
				a.mu.Unlock()
				pw, code := splitPwTOTP(restPw, u != nil && u.TOTP != "")
				ok := allowed && u != nil && u.Status == "active" && !a.locked() && u.checkPw(pw) && (u.TOTP == "" || totpOK(u.TOTP, code))
				if !ok {
					time.Sleep(time.Second)
					ic.send(":%s 464 * :Password incorrect. Use your Action Tunnel account as the server password: name:password (name:password:code with two-factor sign-in)", srv)
					go a.auditLog(&Ctx{Name: strings.ToLower(user), IP: ip}, "chat.irc", "sign-in failed", false)
					return
				}
				ircFailClear(ip, ts)
				dev := nickWanted
				if i := strings.IndexAny(dev, "|@"); i >= 0 {
					dev = dev[i+1:]
				}
				if dev == "" || strings.EqualFold(dev, u.Name) {
					dev = "irc"
				}
				ic.user, ic.dev = u.Name, ircDevRe.ReplaceAllString(dev, "")
				ic.full = u.Name + "@" + ic.dev
				ic.nick = ircNick(ic.full)
				registered = true
				ic.send(":%s 001 %s :Welcome to the Action Tunnel chat, %s", srv, ic.nick, ic.full)
				ic.send(":%s 002 %s :Your host is %s", srv, ic.nick, srv)
				ic.send(":%s 004 %s %s actiontunnel-%s o o", srv, ic.nick, srv, version)
				ic.send(":%s 005 %s CHANTYPES=# NICKLEN=60 CHANNELLEN=41 :are supported", srv, ic.nick)
				ic.send(":%s 375 %s :- Action Tunnel chat", srv, ic.nick)
				ic.send(":%s 372 %s :- Join #general to talk with the whole cluster.", srv, ic.nick)
				ic.send(":%s 376 %s :End of MOTD", srv, ic.nick)
				if nickWanted != ic.nick {
					ic.send(":%s NICK %s", nickWanted, ic.nick)
				}
			case "QUIT":
				return
			}
			continue
		}
		switch cmd {
		case "PING":
			ic.send(":%s PONG %s :%s", srv, srv, arg(0))
		case "PONG", "CAP", "USERHOST", "ISON", "AWAY":
		case "NICK":
			ic.send(":%s 435 %s %s :The nick is your account and device here", srv, ic.nick, arg(0))
		case "JOIN":
			for _, ch := range strings.Split(arg(0), ",") {
				if !chatNameRe.MatchString(ch) {
					ic.send(":%s 403 %s %s :No such channel name", srv, ic.nick, ch)
					continue
				}
				h.mu.Lock()
				ic.chans[ch] = true
				h.joinLocked(ch, ic.full, ic.user, ic)
				topic := h.topics[ch]
				names := []string{}
				for _, mb := range h.members[ch] {
					names = append(names, ircNick(mb.nick))
				}
				// the last lines of the channel, as a short replay
				hist := []chatMsg{}
				for _, m := range h.msgs {
					if m.Chan == ch && (m.Kind == "msg" || m.Kind == "action") {
						hist = append(hist, m)
					}
				}
				h.mu.Unlock()
				ic.send(":%s JOIN %s", ic.prefix(ic.full), ch)
				if topic != "" {
					ic.send(":%s 332 %s %s :%s", srv, ic.nick, ch, topic)
				}
				ic.send(":%s 353 %s = %s :%s", srv, ic.nick, ch, strings.Join(names, " "))
				ic.send(":%s 366 %s %s :End of NAMES list", srv, ic.nick, ch)
				if len(hist) > 15 {
					hist = hist[len(hist)-15:]
				}
				for _, m := range hist {
					ic.send(":%s NOTICE %s :[%s] <%s> %s", srv, ch, time.Unix(m.T, 0).Format("15:04"), stripCRLF(m.Nick), stripCRLF(m.Text))
				}
			}
		case "PART":
			for _, ch := range strings.Split(arg(0), ",") {
				h.mu.Lock()
				if m := h.members[ch]; m != nil && m[ic.full] != nil {
					delete(m, ic.full)
					h.addLocked(chatMsg{Chan: ch, Nick: ic.full, User: ic.user, Kind: "part", Text: "left"})
				}
				delete(ic.chans, ch)
				h.mu.Unlock()
				ic.send(":%s PART %s", ic.prefix(ic.full), ch)
			}
		case "PRIVMSG", "NOTICE":
			ch, text := arg(0), trail
			if cmd == "PRIVMSG" && strings.HasPrefix(text, "\x01DCC SEND ") { // a file, to a channel or a person (0.7.1)
				ic.dccReceive(ch, strings.Trim(text, "\x01"))
				continue
			}
			if !chatNameRe.MatchString(ch) {
				ic.send(":%s 401 %s %s :Only channels here (#name)", srv, ic.nick, ch)
				continue
			}
			kind := map[string]string{"PRIVMSG": "msg", "NOTICE": "notice"}[cmd]
			if strings.HasPrefix(text, "\x01ACTION ") {
				kind, text = "action", strings.TrimSuffix(strings.TrimPrefix(text, "\x01ACTION "), "\x01")
			} else if strings.HasPrefix(text, "\x01") {
				continue // other CTCP
			}
			h.mu.Lock()
			if !ic.chans[ch] {
				ic.chans[ch] = true
				h.joinLocked(ch, ic.full, ic.user, ic)
			}
			h.addLocked(chatMsg{Chan: ch, Nick: ic.full, User: ic.user, Kind: kind, Text: text})
			h.mu.Unlock()
		case "TOPIC":
			ch := arg(0)
			if !chatNameRe.MatchString(ch) {
				ic.send(":%s 403 %s %s :No such channel", srv, ic.nick, ch)
				continue
			}
			t := stripCRLF(trail)
			h.mu.Lock()
			if len(args) >= 1 && (trail != "" || strings.Contains(line, " :")) {
				h.topics[ch] = t
				h.addLocked(chatMsg{Chan: ch, Nick: ic.full, User: ic.user, Kind: "topic", Text: t})
				ic.send(":%s TOPIC %s :%s", ic.prefix(ic.full), ch, t)
			} else {
				ic.send(":%s 332 %s %s :%s", srv, ic.nick, ch, h.topics[ch])
			}
			h.mu.Unlock()
		case "NAMES":
			ch := arg(0)
			if !chatNameRe.MatchString(ch) {
				continue
			}
			h.mu.Lock()
			names := []string{}
			for _, mb := range h.members[ch] {
				names = append(names, ircNick(mb.nick))
			}
			h.mu.Unlock()
			ic.send(":%s 353 %s = %s :%s", srv, ic.nick, ch, strings.Join(names, " "))
			ic.send(":%s 366 %s %s :End of NAMES list", srv, ic.nick, ch)
		case "LIST":
			h.mu.Lock()
			for ch, m := range h.members {
				ic.send(":%s 322 %s %s %d :%s", srv, ic.nick, ch, len(m), h.topics[ch])
			}
			h.mu.Unlock()
			ic.send(":%s 323 %s :End of LIST", srv, ic.nick)
		case "WHO":
			ic.send(":%s 315 %s %s :End of WHO list", srv, ic.nick, arg(0))
		case "MODE":
			if strings.HasPrefix(arg(0), "#") {
				ic.send(":%s 324 %s %s +nt", srv, ic.nick, arg(0))
			}
		case "QUIT":
			quit(strings.TrimSpace("quit " + trail))
			return
		default:
			ic.send(":%s 421 %s %s :Unknown command", srv, ic.nick, cmd)
		}
	}
}
