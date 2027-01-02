package main

// ---------- Activity-scoped Guest Accounts & Unlimited Duration Links (Chat & Voice) ----------
//
// Admins (Master or users.manage "*") can create "unlimited duration" invite links for Chat or
// Voice. Opening an unlimited link prompts the FIRST visitor to create a username and password
// scoped ONLY to that activity (Chat or Voice respectively — NOT an Action Tunnel account).
// Once claimed, the link can no longer create accounts, and the created account is saved in the
// safe list so that user can sign back into Chat or Voice directly without needing a new link.
//
// Passwords are hashed with Argon2ID via the existing hashPw() helper in auth.go.

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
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

type guestAccount struct {
	ID       string `json:"id"`
	Service  string `json:"service"` // "chat" or "voice"
	Username string `json:"username"`
	Salt     string `json:"salt"`
	PassHash string `json:"passHash"`
	Label    string `json:"label,omitempty"`
	LinkID   string `json:"linkId,omitempty"`
	Room     uint32 `json:"room,omitempty"`
	RoomName string `json:"roomName,omitempty"`
	Chan     string `json:"chan,omitempty"`
	By       string `json:"by"`
	Created  int64  `json:"created"`
	LastSeen int64  `json:"lastSeen,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	Tunnel   bool   `json:"tunnel,omitempty"` // made through a zero-account tunnel link
}

func (ga *guestAccount) publicView() map[string]any {
	return map[string]any{
		"id": ga.ID, "service": ga.Service, "username": ga.Username, "label": ga.Label,
		"linkId": ga.LinkID, "room": ga.Room, "roomName": ga.RoomName, "chan": ga.Chan,
		"by": ga.By, "created": ga.Created, "lastSeen": ga.LastSeen, "disabled": ga.Disabled,
	}
}

func (ga *guestAccount) checkPass(pw string) bool {
	salt, err := hex.DecodeString(ga.Salt)
	if err != nil || len(salt) == 0 || ga.PassHash == "" {
		return false
	}
	got := hashPw(pw, salt)
	return subtle.ConstantTimeCompare([]byte(got), []byte(ga.PassHash)) == 1
}

var (
	reGuestUser  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{2,31}$`)
	reCleanDevID = regexp.MustCompile(`[^A-Za-z0-9_-]`)
	voiceAccMu   sync.Mutex
	chatAccMu    sync.Mutex
	chatGuestMu  sync.Mutex
)

func cleanDevID(s string) string {
	s = reCleanDevID.ReplaceAllString(strings.TrimSpace(s), "")
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

func isAdminCtx(c *Ctx) bool {
	return c != nil && c.U != nil && (c.U.Master || c.U.can("users.manage", "*"))
}

func (a *App) voiceAccFile() string { return filepath.Join(a.dir, "voice-accounts.json") }
func (a *App) chatAccFile() string  { return filepath.Join(a.dir, "chat-accounts.json") }
func (a *App) chatGuestFile() string { return filepath.Join(a.dir, "chat-guests.json") }

func loadJSONList[T any](path string) []T {
	var l []T
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &l)
	}
	return l
}

func saveJSONList[T any](path string, l []T) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func makeGuestPassHash(pw string) (saltHex, hashHex string) {
	salt := make([]byte, 16)
	rand.Read(salt)
	return hex.EncodeToString(salt), hashPw(pw, salt)
}

// ---------- Voice Guest Accounts ----------

func (a *App) voiceAccountsLocked() []guestAccount {
	return loadJSONList[guestAccount](a.voiceAccFile())
}

func (a *App) voiceAccountByID(id string) *guestAccount {
	voiceAccMu.Lock()
	defer voiceAccMu.Unlock()
	for _, acc := range a.voiceAccountsLocked() {
		if acc.ID == id && !acc.Disabled {
			cp := acc
			return &cp
		}
	}
	return nil
}

// voiceAccountTicket: "atga:<accID>:<exp>:<mac>" — scoped strictly to Voice.
func voiceAccountTicket(key []byte, accID string, exp int64) string {
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "vguestacc|%s|%d", accID, exp)
	return "atga:" + accID + ":" + strconv.FormatInt(exp, 10) + ":" + hex.EncodeToString(m.Sum(nil))
}

func (a *App) voiceAccountTicketOK(t string) (*guestAccount, bool) {
	p := strings.Split(t, ":")
	if len(p) != 4 || p[0] != "atga" {
		return nil, false
	}
	exp, _ := strconv.ParseInt(p[2], 10, 64)
	a.mu.Lock()
	key := a.node.SiteKey
	a.mu.Unlock()
	if !hmac.Equal([]byte(voiceAccountTicket(key, p[1], exp)), []byte(t)) || time.Now().Unix() > exp {
		return nil, false
	}
	acc := a.voiceAccountByID(p[1])
	return acc, acc != nil
}

// voiceBack: where a voice account holder signs in again without a link. temp: a tunnel's
// address, which changes when the tunnel is started again. "" when no address is known.
func (a *App) voiceBack(viaTunnel bool) (url string, temp bool) {
	if viaTunnel {
		if u := voiceTunnelURL(); u != "" {
			return u + "/voice", true
		}
	}
	if base, page := a.guestBase(); base != "" {
		return base + page, false
	}
	return "", false
}

// GET /api/guest/voice/meta?token=...
func (a *App) hGuestVoiceMeta(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	voiceAccMu.Lock()
	hasAcc := false
	for _, acc := range a.voiceAccountsLocked() {
		if !acc.Disabled {
			hasAcc = true
			break
		}
	}
	voiceAccMu.Unlock()
	out := map[string]any{"hasAccounts": hasAcc, "unlimited": false, "claimed": false}
	if tok != "" {
		sum := sha256.Sum256([]byte(tok))
		h := hex.EncodeToString(sum[:])
		guestMu.Lock()
		for _, g := range a.guestsLocked() {
			if hmac.Equal([]byte(g.Hash), []byte(h)) {
				out["unlimited"] = g.Unlimited
				out["claimed"] = g.Claimed
				out["label"] = g.Label
				break
			}
		}
		guestMu.Unlock()
	}
	writeJSON(w, 200, out)
}

// POST /api/guest/voice/claim {token, username, password}
func (a *App) hGuestVoiceClaim(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	pruneGuestFails()
	guestFails.Lock()
	recent := len(guestFails.m[ip])
	guestFails.Unlock()
	if recent >= 10 {
		fail(w, 429, "too many tries: wait a few minutes")
		return
	}
	var in struct{ Token, Username, Password string }
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	un := strings.TrimSpace(in.Username)
	if !reGuestUser.MatchString(un) {
		fail(w, 400, "username must be 3–32 characters (letters, digits, dot, dash, underscore)")
		return
	}
	if len(in.Password) < 8 {
		fail(w, 400, "password must be at least 8 characters")
		return
	}
	sum := sha256.Sum256([]byte(in.Token))
	h := hex.EncodeToString(sum[:])
	// Check link first
	guestMu.Lock()
	l := a.guestsLocked()
	idx := -1
	for i := range l {
		if hmac.Equal([]byte(l[i].Hash), []byte(h)) {
			idx = i
			break
		}
	}
	if idx < 0 || !l[idx].Unlimited {
		guestMu.Unlock()
		guestFails.Lock()
		guestFails.m[ip] = append(guestFails.m[ip], time.Now())
		guestFails.Unlock()
		fail(w, 403, "this invite link is not a valid unlimited voice link")
		return
	}
	if l[idx].Claimed {
		guestMu.Unlock()
		fail(w, 409, "this invite link has already been used to create an account")
		return
	}
	lnk := l[idx]
	guestMu.Unlock()

	saltHex, hashHex := makeGuestPassHash(in.Password)
	now := time.Now().Unix()
	acc := guestAccount{
		ID: randHex(8), Service: "voice", Username: un, Salt: saltHex, PassHash: hashHex,
		Label: lnk.Label, LinkID: lnk.ID, Room: lnk.Room, RoomName: lnk.RoomName,
		By: lnk.By, Created: now, LastSeen: now, Tunnel: lnk.Tunnel,
	}

	voiceAccMu.Lock()
	accs := a.voiceAccountsLocked()
	for _, ex := range accs {
		if strings.EqualFold(ex.Username, un) {
			voiceAccMu.Unlock()
			fail(w, 409, "that username is already taken for voice")
			return
		}
	}
	guestMu.Lock()
	l = a.guestsLocked()
	idx = -1
	for i := range l {
		if l[i].ID == lnk.ID && l[i].Unlimited && !l[i].Claimed {
			idx = i
			break
		}
	}
	if idx < 0 {
		guestMu.Unlock()
		voiceAccMu.Unlock()
		fail(w, 409, "this invite link has already been claimed or ended")
		return
	}
	l[idx].Claimed = true
	l[idx].ClaimedBy = acc.ID
	l[idx].Uses++
	if err := a.guestsSaveLocked(l); err != nil {
		guestMu.Unlock()
		voiceAccMu.Unlock()
		fail(w, 500, err.Error())
		return
	}
	guestMu.Unlock()
	if err := saveJSONList(a.voiceAccFile(), append(accs, acc)); err != nil {
		voiceAccMu.Unlock()
		fail(w, 500, err.Error())
		return
	}
	voiceAccMu.Unlock()

	a.mu.Lock()
	key := a.node.SiteKey
	a.mu.Unlock()
	logf("voice: guest account %q created via unlimited link %s from %s", un, lnk.ID, ip)
	back, temp := a.voiceBack(acc.Tunnel)
	writeJSON(w, 200, map[string]any{
		"ok": true, "username": acc.Username, "id": acc.ID, "back": back, "backTemp": temp,
		"ticket": voiceAccountTicket(key, acc.ID, time.Now().Add(24*time.Hour).Unix()),
	})
}

// POST /api/guest/voice/login {username, password}
func (a *App) hGuestVoiceLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	pruneGuestFails()
	guestFails.Lock()
	recent := len(guestFails.m[ip])
	guestFails.Unlock()
	if recent >= 10 {
		fail(w, 429, "too many tries: wait a few minutes")
		return
	}
	var in struct{ Username, Password string }
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	un := strings.TrimSpace(in.Username)
	voiceAccMu.Lock()
	accs := a.voiceAccountsLocked()
	var found *guestAccount
	idx := -1
	for i := range accs {
		if strings.EqualFold(accs[i].Username, un) && !accs[i].Disabled {
			cp := accs[i]
			found, idx = &cp, i
			break
		}
	}
	voiceAccMu.Unlock()
	if found == nil || !found.checkPass(in.Password) {
		guestFails.Lock()
		guestFails.m[ip] = append(guestFails.m[ip], time.Now())
		guestFails.Unlock()
		time.Sleep(time.Second)
		fail(w, 403, "invalid username or password")
		return
	}
	voiceAccMu.Lock()
	accs = a.voiceAccountsLocked()
	if idx >= 0 && idx < len(accs) && accs[idx].ID == found.ID {
		accs[idx].LastSeen = time.Now().Unix()
		saveJSONList(a.voiceAccFile(), accs)
	}
	voiceAccMu.Unlock()
	a.mu.Lock()
	key := a.node.SiteKey
	a.mu.Unlock()
	logf("voice: guest account %q signed in from %s", found.Username, ip)
	writeJSON(w, 200, map[string]any{
		"ok": true, "username": found.Username, "id": found.ID,
		"ticket": voiceAccountTicket(key, found.ID, time.Now().Add(24*time.Hour).Unix()),
	})
}

// ---------- Chat Guest Links & Accounts ----------

type chatGuestLink struct {
	ID        string `json:"id"`
	Hash      string `json:"hash"`
	Label     string `json:"label"`
	Chan      string `json:"chan"`
	Exp       int64  `json:"exp"`
	Unlimited bool   `json:"unlimited,omitempty"`
	Claimed   bool   `json:"claimed,omitempty"`
	ClaimedBy string `json:"claimedBy,omitempty"`
	By        string `json:"by"`
	Created   int64  `json:"created"`
	Uses      int    `json:"uses"`
	Tunnel    bool   `json:"tunnel,omitempty"`
}

type chatGuestSession struct {
	SID    string
	LinkID string
	AccID  string
	Nick   string
	Name   string
	Chan   string
	DevID  string
	Seen   time.Time
}

var chatGSess = struct {
	sync.Mutex
	m        map[string]*chatGuestSession
	replaced map[string]int64
}{m: map[string]*chatGuestSession{}, replaced: map[string]int64{}}

func (a *App) chatGuestLinksLocked() []chatGuestLink {
	l := loadJSONList[chatGuestLink](a.chatGuestFile())
	now := time.Now().Unix()
	out := l[:0]
	for _, g := range l {
		if g.Unlimited || g.Exp > now {
			out = append(out, g)
		}
	}
	return out
}

func (a *App) chatGuestLinksSaveLocked(l []chatGuestLink) error {
	return saveJSONList(a.chatGuestFile(), l)
}

func (a *App) chatAccountsLocked() []guestAccount {
	return loadJSONList[guestAccount](a.chatAccFile())
}

func (a *App) chatBase() string {
	b, _ := a.guestBase()
	return b
}

func chatGuestNick(name string, taken func(string) bool) string {
	s := strings.TrimSuffix(guestName(name), " (guest)")
	s = strings.ReplaceAll(s, " ", "_")
	if r := []rune(s); len(r) > 24 {
		s = string(r[:24])
	}
	if s == "" {
		s = "Guest"
	}
	n := s + "@guest"
	for i := 2; taken(n); i++ {
		n = s + "-" + itoa(i) + "@guest"
	}
	return n
}

func (a *App) dropChatGuestSessions(pred func(s *chatGuestSession) bool, markReplaced bool) {
	now := time.Now().Unix()
	chatGSess.Lock()
	var nicks []struct{ ch, nick string }
	for sid, s := range chatGSess.m {
		if pred(s) {
			nicks = append(nicks, struct{ ch, nick string }{s.Chan, s.Nick})
			delete(chatGSess.m, sid)
			if markReplaced {
				chatGSess.replaced[sid] = now
			}
		}
	}
	for k, t := range chatGSess.replaced {
		if now-t > 3600 {
			delete(chatGSess.replaced, k)
		}
	}
	chatGSess.Unlock()
	if len(nicks) > 0 {
		h := a.chat()
		h.mu.Lock()
		for _, x := range nicks {
			if m := h.members[x.ch]; m != nil {
				delete(m, x.nick)
			}
		}
		h.dropEmptyLocked()
		h.mu.Unlock()
	}
}

// /api/chat/guests (signed in, proxied to roleHolder("chat"))
func (a *App) hChatGuests(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	holder, self := a.roleHolder("chat"), a.node.NodeID
	a.mu.Unlock()
	if holder != "" && holder != self {
		if c.Proxied {
			fail(w, 400, "already forwarded")
			return
		}
		a.proxy(w, r, c, holder)
		return
	}
	base := a.chatBase()
	admin := isAdminCtx(c)
	switch r.Method {
	case http.MethodPost:
		var in struct {
			Hours          float64 `json:"hours"`
			Unlimited      bool    `json:"unlimited"`
			Chan           string  `json:"chan"`
			Label          string  `json:"label"`
			Tunnel         *bool   `json:"tunnel"`
			TunnelProvider string  `json:"tunnelProvider"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.Unlimited && !admin {
			fail(w, 403, "only admins can create unlimited duration guest links")
			return
		}
		ch := strings.TrimSpace(in.Chan)
		if ch == "" || !strings.HasPrefix(ch, "#") {
			ch = "#general"
		}
		exp := int64(0)
		if !in.Unlimited {
			if in.Hours <= 0 {
				in.Hours = 24
			}
			in.Hours = min(in.Hours, 24*7)
			exp = time.Now().Add(time.Duration(in.Hours * float64(time.Hour))).Unix()
		}
		tunWarn, viaTun := "", false
		if prov := a.guestTunnelChoice(in.Tunnel, in.TunnelProvider); prov != "" {
			if u, err := a.ensureGuestTunnel("chat", prov); err == nil {
				base, viaTun = u, true
			} else {
				tunWarn = "The zero-account tunnel did not start (" + err.Error() + "), so this link uses the cluster's internet name. "
			}
		}
		tok := randHex(24)
		sum := sha256.Sum256([]byte(tok))
		g := chatGuestLink{
			ID: randHex(6), Hash: hex.EncodeToString(sum[:]), Label: strings.TrimSpace(in.Label),
			Chan: ch, Exp: exp, Unlimited: in.Unlimited, By: c.Name, Created: time.Now().Unix(), Tunnel: viaTun,
		}
		if r := []rune(g.Label); len(r) > 60 {
			g.Label = string(r[:60])
		}
		chatGuestMu.Lock()
		l := a.chatGuestLinksLocked()
		if len(l) >= 50 {
			chatGuestMu.Unlock()
			fail(w, 400, "there are already 50 chat guest links: end some first")
			return
		}
		err := a.chatGuestLinksSaveLocked(append(l, g))
		chatGuestMu.Unlock()
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		u := ""
		if base != "" {
			u = base + "/guest/chat#" + tok
		}
		warn := tunWarn
		if base == "" {
			warn += "This cluster has no internet address yet, so the link only works at home."
		} else if viaTun {
			warn += "This link goes through a free zero-account tunnel, so no router port is needed. Its address changes when this device restarts."
		}
		a.auditLog(c, "chat.guest", fmt.Sprintf("made link %s (unlimited=%v, tunnel=%v)", g.ID, g.Unlimited, g.Tunnel), true)
		writeJSON(w, 200, map[string]any{"id": g.ID, "url": u, "token": tok, "exp": g.Exp, "unlimited": g.Unlimited, "tunnel": viaTun, "warn": strings.TrimSpace(warn)})
	case http.MethodDelete:
		q := r.URL.Query()
		if aid := q.Get("account"); aid != "" {
			if !admin {
				fail(w, 403, "only admins can remove chat guest accounts")
				return
			}
			chatAccMu.Lock()
			accs := a.chatAccountsLocked()
			out := accs[:0]
			found := false
			for _, acc := range accs {
				if acc.ID == aid {
					found = true
					continue
				}
				out = append(out, acc)
			}
			saveJSONList(a.chatAccFile(), out)
			chatAccMu.Unlock()
			if !found {
				fail(w, 404, "no such chat guest account")
				return
			}
			a.dropChatGuestSessions(func(s *chatGuestSession) bool { return s.AccID == aid }, false)
			a.auditLog(c, "chat.guest", "removed account "+aid, true)
			okJSON(w)
			return
		}
		id := q.Get("id")
		chatGuestMu.Lock()
		l := a.chatGuestLinksLocked()
		out := l[:0]
		found := false
		for _, g := range l {
			if g.ID == id && (g.By == c.Name || admin) {
				if g.Unlimited && !admin {
					continue
				}
				found = true
				continue
			}
			out = append(out, g)
		}
		a.chatGuestLinksSaveLocked(out)
		chatGuestMu.Unlock()
		if !found {
			fail(w, 404, "no such guest link (or you may not end it)")
			return
		}
		a.dropChatGuestSessions(func(s *chatGuestSession) bool { return s.LinkID == id }, false)
		okJSON(w)
	default:
		chatGuestMu.Lock()
		l := a.chatGuestLinksLocked()
		chatGuestMu.Unlock()
		sort.Slice(l, func(i, j int) bool { return l[i].Created > l[j].Created })
		inCount := map[string]int{}
		chatGSess.Lock()
		for _, s := range chatGSess.m {
			if s.LinkID != "" {
				inCount[s.LinkID]++
			}
		}
		chatGSess.Unlock()
		links := []map[string]any{}
		for _, g := range l {
			if g.Unlimited && !admin {
				continue
			}
			if g.By != c.Name && !admin {
				continue
			}
			links = append(links, map[string]any{
				"id": g.ID, "label": g.Label, "chan": g.Chan, "exp": g.Exp,
				"unlimited": g.Unlimited, "claimed": g.Claimed, "claimedBy": g.ClaimedBy,
				"by": g.By, "created": g.Created, "uses": g.Uses, "here": inCount[g.ID], "tunnel": g.Tunnel,
			})
		}
		resp := map[string]any{"links": links, "base": base, "isAdmin": admin, "tunnel": a.voiceTunnelProvider()}
		if admin {
			chatAccMu.Lock()
			accs := a.chatAccountsLocked()
			chatAccMu.Unlock()
			outAcc := []map[string]any{}
			for _, acc := range accs {
				outAcc = append(outAcc, acc.publicView())
			}
			resp["accounts"] = outAcc
		}
		writeJSON(w, 200, resp)
	}
}

// GET /guest/chat: standalone page for Chat guest links & safe-listed accounts.
func (a *App) hChatGuestPage(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/chat-guest.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Write(b)
}

// /api/guest/chat/{op} (no sign-in)
func (a *App) hGuestChat(w http.ResponseWriter, r *http.Request) {
	if a.locked() {
		fail(w, 423, "not available right now")
		return
	}
	a.mu.Lock()
	holder, self := a.roleHolder("chat"), a.node.NodeID
	a.mu.Unlock()
	op := r.PathValue("op")
	if holder != "" && holder != self {
		a.wgForward(w, r, holder, "/api/peer/cguest/"+op, clientIP(r))
		return
	}
	a.cgServe(w, r, op, clientIP(r))
}

func (a *App) hPeerChatGuest(w http.ResponseWriter, r *http.Request) {
	a.cgServe(w, r, r.PathValue("op"), r.Header.Get("X-AT-Client"))
}

func (a *App) cgServe(w http.ResponseWriter, r *http.Request, op, ip string) {
	w.Header().Set("Cache-Control", "no-store")
	switch op {
	case "meta":
		tok := r.URL.Query().Get("token")
		chatAccMu.Lock()
		hasAcc := false
		for _, acc := range a.chatAccountsLocked() {
			if !acc.Disabled {
				hasAcc = true
				break
			}
		}
		chatAccMu.Unlock()
		out := map[string]any{"hasAccounts": hasAcc, "unlimited": false, "claimed": false}
		if tok != "" {
			sum := sha256.Sum256([]byte(tok))
			h := hex.EncodeToString(sum[:])
			chatGuestMu.Lock()
			for _, g := range a.chatGuestLinksLocked() {
				if hmac.Equal([]byte(g.Hash), []byte(h)) {
					out["unlimited"] = g.Unlimited
					out["claimed"] = g.Claimed
					out["label"] = g.Label
					out["chan"] = g.Chan
					break
				}
			}
			chatGuestMu.Unlock()
		}
		writeJSON(w, 200, out)
		return
	case "join":
		var in struct{ Token, Name, DevID string }
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
			fail(w, 400, "bad request")
			return
		}
		pruneGuestFails()
		guestFails.Lock()
		recent := len(guestFails.m[ip])
		guestFails.Unlock()
		if recent >= 10 {
			fail(w, 429, "too many tries: wait a few minutes")
			return
		}
		sum := sha256.Sum256([]byte(in.Token))
		h := hex.EncodeToString(sum[:])
		chatGuestMu.Lock()
		l := a.chatGuestLinksLocked()
		var gl *chatGuestLink
		for i := range l {
			if hmac.Equal([]byte(l[i].Hash), []byte(h)) && !l[i].Unlimited {
				l[i].Uses++
				gl = &l[i]
				break
			}
		}
		if gl != nil {
			a.chatGuestLinksSaveLocked(l)
		}
		chatGuestMu.Unlock()
		if gl == nil {
			guestFails.Lock()
			guestFails.m[ip] = append(guestFails.m[ip], time.Now())
			guestFails.Unlock()
			time.Sleep(time.Second)
			fail(w, 403, "This guest chat link has ended or requires account creation.")
			return
		}
		devId := cleanDevID(in.DevID)
		if devId != "" {
			a.dropChatGuestSessions(func(s *chatGuestSession) bool { return s.LinkID == gl.ID && s.DevID == devId }, true)
		}
		hub := a.chat()
		hub.mu.Lock()
		nick := chatGuestNick(in.Name, func(n string) bool { return hub.members[gl.Chan][n] != nil })
		s := &chatGuestSession{SID: randHex(16), LinkID: gl.ID, Nick: nick, Name: strings.TrimSuffix(guestName(in.Name), " (guest)"), Chan: gl.Chan, DevID: devId, Seen: time.Now()}
		hub.joinLocked(s.Chan, s.Nick, "", nil)
		hub.mu.Unlock()
		chatGSess.Lock()
		chatGSess.m[s.SID] = s
		chatGSess.Unlock()
		writeJSON(w, 200, map[string]any{"sid": s.SID, "nick": s.Nick, "name": s.Name, "chan": s.Chan})
		return
	case "claim":
		pruneGuestFails()
		guestFails.Lock()
		recent := len(guestFails.m[ip])
		guestFails.Unlock()
		if recent >= 10 {
			fail(w, 429, "too many tries: wait a few minutes")
			return
		}
		var in struct{ Token, Username, Password, DevID string }
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
			fail(w, 400, "bad request")
			return
		}
		un := strings.TrimSpace(in.Username)
		if !reGuestUser.MatchString(un) {
			fail(w, 400, "username must be 3–32 characters (letters, digits, dot, dash, underscore)")
			return
		}
		if len(in.Password) < 8 {
			fail(w, 400, "password must be at least 8 characters")
			return
		}
		sum := sha256.Sum256([]byte(in.Token))
		h := hex.EncodeToString(sum[:])
		chatGuestMu.Lock()
		l := a.chatGuestLinksLocked()
		idx := -1
		for i := range l {
			if hmac.Equal([]byte(l[i].Hash), []byte(h)) {
				idx = i
				break
			}
		}
		if idx < 0 || !l[idx].Unlimited {
			chatGuestMu.Unlock()
			fail(w, 403, "this invite link is not a valid unlimited chat link")
			return
		}
		if l[idx].Claimed {
			chatGuestMu.Unlock()
			fail(w, 409, "this invite link has already been used to create an account")
			return
		}
		lnk := l[idx]
		chatGuestMu.Unlock()
		saltHex, hashHex := makeGuestPassHash(in.Password)
		now := time.Now().Unix()
		acc := guestAccount{ID: randHex(8), Service: "chat", Username: un, Salt: saltHex, PassHash: hashHex, Label: lnk.Label, LinkID: lnk.ID, Chan: lnk.Chan, By: lnk.By, Created: now, LastSeen: now}
		chatAccMu.Lock()
		accs := a.chatAccountsLocked()
		for _, ex := range accs {
			if strings.EqualFold(ex.Username, un) {
				chatAccMu.Unlock()
				fail(w, 409, "that username is already taken for chat")
				return
			}
		}
		chatGuestMu.Lock()
		l = a.chatGuestLinksLocked()
		idx = -1
		for i := range l {
			if l[i].ID == lnk.ID && l[i].Unlimited && !l[i].Claimed {
				idx = i
				break
			}
		}
		if idx < 0 {
			chatGuestMu.Unlock()
			chatAccMu.Unlock()
			fail(w, 409, "this invite link has already been claimed or ended")
			return
		}
		l[idx].Claimed = true
		l[idx].ClaimedBy = acc.ID
		l[idx].Uses++
		a.chatGuestLinksSaveLocked(l)
		chatGuestMu.Unlock()
		saveJSONList(a.chatAccFile(), append(accs, acc))
		chatAccMu.Unlock()

		devId := cleanDevID(in.DevID)
		hub := a.chat()
		hub.mu.Lock()
		nick := chatGuestNick(acc.Username, func(n string) bool { return hub.members[acc.Chan][n] != nil })
		s := &chatGuestSession{SID: randHex(16), LinkID: lnk.ID, AccID: acc.ID, Nick: nick, Name: acc.Username, Chan: acc.Chan, DevID: devId, Seen: time.Now()}
		hub.joinLocked(s.Chan, s.Nick, "", nil)
		hub.mu.Unlock()
		chatGSess.Lock()
		chatGSess.m[s.SID] = s
		chatGSess.Unlock()
		writeJSON(w, 200, map[string]any{"sid": s.SID, "nick": s.Nick, "name": s.Name, "chan": s.Chan})
		return
	case "login":
		pruneGuestFails()
		guestFails.Lock()
		recent := len(guestFails.m[ip])
		guestFails.Unlock()
		if recent >= 10 {
			fail(w, 429, "too many tries: wait a few minutes")
			return
		}
		var in struct{ Username, Password, DevID string }
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
			fail(w, 400, "bad request")
			return
		}
		un := strings.TrimSpace(in.Username)
		chatAccMu.Lock()
		accs := a.chatAccountsLocked()
		var found *guestAccount
		idx := -1
		for i := range accs {
			if strings.EqualFold(accs[i].Username, un) && !accs[i].Disabled {
				cp := accs[i]
				found, idx = &cp, i
				break
			}
		}
		chatAccMu.Unlock()
		if found == nil || !found.checkPass(in.Password) {
			guestFails.Lock()
			guestFails.m[ip] = append(guestFails.m[ip], time.Now())
			guestFails.Unlock()
			time.Sleep(time.Second)
			fail(w, 403, "invalid username or password")
			return
		}
		chatAccMu.Lock()
		accs = a.chatAccountsLocked()
		if idx >= 0 && idx < len(accs) && accs[idx].ID == found.ID {
			accs[idx].LastSeen = time.Now().Unix()
			saveJSONList(a.chatAccFile(), accs)
		}
		chatAccMu.Unlock()
		devId := cleanDevID(in.DevID)
		if devId != "" {
			a.dropChatGuestSessions(func(s *chatGuestSession) bool { return s.AccID == found.ID && s.DevID == devId }, true)
		}
		ch := found.Chan
		if ch == "" {
			ch = "#general"
		}
		hub := a.chat()
		hub.mu.Lock()
		nick := chatGuestNick(found.Username, func(n string) bool { return hub.members[ch][n] != nil })
		s := &chatGuestSession{SID: randHex(16), AccID: found.ID, Nick: nick, Name: found.Username, Chan: ch, DevID: devId, Seen: time.Now()}
		hub.joinLocked(s.Chan, s.Nick, "", nil)
		hub.mu.Unlock()
		chatGSess.Lock()
		chatGSess.m[s.SID] = s
		chatGSess.Unlock()
		writeJSON(w, 200, map[string]any{"sid": s.SID, "nick": s.Nick, "name": s.Name, "chan": s.Chan})
		return
	}
	sid := r.Header.Get("X-AT-Guest")
	chatGSess.Lock()
	s := chatGSess.m[sid]
	_, replaced := chatGSess.replaced[sid]
	if s != nil {
		s.Seen = time.Now()
	}
	chatGSess.Unlock()
	if s == nil {
		if replaced {
			writeJSON(w, 410, map[string]any{"error": "You opened chat in another tab or window on this device.", "replaced": true, "ended": true})
			return
		}
		writeJSON(w, 410, map[string]any{"error": "Your chat session has ended."})
		return
	}
	switch op {
	case "leave":
		a.dropChatGuestSessions(func(x *chatGuestSession) bool { return x.SID == sid }, false)
		okJSON(w)
	case "send":
		var in struct{ Text string }
		if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&in) != nil {
			fail(w, 400, "bad request")
			return
		}
		t := strings.TrimSpace(strings.ReplaceAll(in.Text, "\r", ""))
		kind := "msg"
		if rest, ok := strings.CutPrefix(t, "/me "); ok {
			kind, t = "action", stripCRLF(rest)
		}
		if t == "" || len(t) > 2000 {
			fail(w, 400, "type a message (2000 characters at most)")
			return
		}
		h := a.chat()
		h.mu.Lock()
		h.joinLocked(s.Chan, s.Nick, "", nil)
		m := h.addLocked(chatMsg{Chan: s.Chan, Nick: s.Nick, Kind: kind, Text: t})
		h.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "seq": m.Seq})
	case "messages":
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		h := a.chat()
		h.mu.Lock()
		h.joinLocked(s.Chan, s.Nick, "", nil)
		wake, newer := h.wake, h.seq > since
		h.mu.Unlock()
		if r.URL.Query().Get("wait") == "1" && since > 0 && !newer {
			select {
			case <-wake:
			case <-time.After(25 * time.Second):
			case <-r.Context().Done():
				return
			}
		}
		h.mu.Lock()
		out := []chatMsg{}
		for _, m := range h.msgs {
			if m.Seq > since && m.Chan == s.Chan && m.Kind != "file" {
				out = append(out, m)
			}
		}
		if len(out) > 200 {
			out = out[len(out)-200:]
		}
		members := []string{}
		for n := range h.members[s.Chan] {
			members = append(members, n)
		}
		sort.Strings(members)
		seq := h.seq
		h.mu.Unlock()
		writeJSON(w, 200, map[string]any{"seq": seq, "msgs": out, "me": s.Nick, "chan": s.Chan, "members": members})
	default:
		fail(w, 404, "not found")
	}
}

// ---------- Unified Unlimited Guest Links & Accounts API (for Navigation bar dialog, Admin+) ----------

func (a *App) localUnlimitedVoice() (links []map[string]any, accounts []map[string]any) {
	links, accounts = []map[string]any{}, []map[string]any{}
	guestMu.Lock()
	vl := a.guestsLocked()
	guestMu.Unlock()
	voiceAccMu.Lock()
	va := a.voiceAccountsLocked()
	voiceAccMu.Unlock()
	accNames := map[string]string{}
	for _, acc := range va {
		accNames[acc.ID] = acc.Username
		accounts = append(accounts, acc.publicView())
	}
	for _, g := range vl {
		if !g.Unlimited {
			continue
		}
		links = append(links, map[string]any{
			"id": g.ID, "service": "voice", "label": g.Label, "target": g.RoomName,
			"claimed": g.Claimed, "claimedBy": g.ClaimedBy, "claimedUser": accNames[g.ClaimedBy],
			"by": g.By, "created": g.Created, "uses": g.Uses, "tunnel": g.Tunnel,
		})
	}
	return
}

func (a *App) localUnlimitedChat() (links []map[string]any, accounts []map[string]any) {
	links, accounts = []map[string]any{}, []map[string]any{}
	chatGuestMu.Lock()
	cl := a.chatGuestLinksLocked()
	chatGuestMu.Unlock()
	chatAccMu.Lock()
	ca := a.chatAccountsLocked()
	chatAccMu.Unlock()
	accNames := map[string]string{}
	for _, acc := range ca {
		accNames[acc.ID] = acc.Username
		accounts = append(accounts, acc.publicView())
	}
	for _, g := range cl {
		if !g.Unlimited {
			continue
		}
		links = append(links, map[string]any{
			"id": g.ID, "service": "chat", "label": g.Label, "target": g.Chan,
			"claimed": g.Claimed, "claimedBy": g.ClaimedBy, "claimedUser": accNames[g.ClaimedBy],
			"by": g.By, "created": g.Created, "uses": g.Uses, "tunnel": g.Tunnel,
		})
	}
	return
}

// GET /api/peer/unlimited?svc=voice|chat
func (a *App) hPeerUnlimited(w http.ResponseWriter, r *http.Request) {
	svc := r.URL.Query().Get("svc")
	var l, acc []map[string]any
	if svc == "voice" {
		l, acc = a.localUnlimitedVoice()
	} else {
		l, acc = a.localUnlimitedChat()
	}
	writeJSON(w, 200, map[string]any{"links": l, "accounts": acc})
}

// GET /api/guest/unlimited (Admin or above)
func (a *App) hGuestUnlimited(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !isAdminCtx(c) {
		fail(w, 403, "only admins can view unlimited guest links")
		return
	}
	a.mu.Lock()
	self, vHolder, cHolder := a.node.NodeID, a.roleHolder("voice"), a.roleHolder("chat")
	a.mu.Unlock()
	links := []map[string]any{}
	accounts := []map[string]any{}
	fetch := func(holder, svc string) {
		if holder == "" || holder == self {
			var l, acc []map[string]any
			if svc == "voice" {
				l, acc = a.localUnlimitedVoice()
			} else {
				l, acc = a.localUnlimitedChat()
			}
			links = append(links, l...)
			accounts = append(accounts, acc...)
			return
		}
		resp, err := a.peerDo(holder, "GET", "/api/peer/unlimited?svc="+svc, nil, "", 4*time.Second)
		if err != nil {
			return
		}
		var j struct {
			Links    []map[string]any `json:"links"`
			Accounts []map[string]any `json:"accounts"`
		}
		json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&j)
		resp.Body.Close()
		links = append(links, j.Links...)
		accounts = append(accounts, j.Accounts...)
	}
	fetch(vHolder, "voice")
	fetch(cHolder, "chat")
	writeJSON(w, 200, map[string]any{"links": links, "accounts": accounts})
}

// DELETE /api/guest/unlimited?service=voice|chat&id=<linkId>|&account=<accId> (Admin or above)
func (a *App) hGuestUnlimitedDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !isAdminCtx(c) {
		fail(w, 403, "only admins can manage unlimited guest links")
		return
	}
	q := r.URL.Query()
	svc := q.Get("service")
	a.mu.Lock()
	self, holder := a.node.NodeID, ""
	if svc == "voice" {
		holder = a.roleHolder("voice")
	} else if svc == "chat" {
		holder = a.roleHolder("chat")
	}
	a.mu.Unlock()
	if svc != "voice" && svc != "chat" {
		fail(w, 400, "unknown service")
		return
	}
	if holder != "" && holder != self {
		if c.Proxied {
			fail(w, 400, "already forwarded")
			return
		}
		if svc == "voice" {
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/api/voice/guests"
			a.proxy(w, r2, c, holder)
		} else {
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/api/chat/guests"
			a.proxy(w, r2, c, holder)
		}
		return
	}
	if svc == "voice" {
		a.hVoiceGuests(w, &http.Request{Method: http.MethodDelete, URL: r.URL, Header: r.Header, Body: io.NopCloser(bytes.NewReader(nil))}, c)
	} else {
		a.hChatGuests(w, &http.Request{Method: http.MethodDelete, URL: r.URL, Header: r.Header, Body: io.NopCloser(bytes.NewReader(nil))}, c)
	}
}
