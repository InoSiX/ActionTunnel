package main

// 0.8.3: your sessions on every device of the cluster, and password reset requests that
// the master or a user manager approves.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

func (a *App) routesSessions(m *http.ServeMux, site func(string, ctxHandler) http.HandlerFunc) {
	m.HandleFunc("GET /api/me/sessions", site("", a.hMySessions))
	m.HandleFunc("POST /api/me/sessions/end", site("", a.hMySessionsEnd))
	m.HandleFunc("GET /api/peer/sessions", a.peer(a.hPeerSessions))
	m.HandleFunc("POST /api/peer/sessions/end", a.peer(a.hPeerSessionsEnd))
	m.HandleFunc("POST /api/account/reset", a.unlessLocked(a.hResetRequest))
	m.HandleFunc("POST /api/users/reset", site("users.manage", a.hResetApprove))
	m.HandleFunc("POST /api/users/reset/decline", site("users.manage", a.hResetDecline))
}

// ---------- sessions ----------

// sessionView describes one session for its owner. Caller holds a.mu.
func (a *App) sessionView(s *Session, cur *Session) map[string]any {
	dev, phoneGroup := "", ""
	if s.Device != "" {
		if d := decode[DeviceRec](a.recGet("device", s.Device)); d != nil {
			dev = d.Name
			// 0.9.3: one phone, whichever build of the app (test or released) signed in:
			// the lists show it once (see phoneKey, without the test mark)
			phoneGroup = strings.ToLower(strings.TrimSpace(d.Owner)) + "|" + strings.ToLower(nameSuffixRe.ReplaceAllString(strings.TrimSpace(d.Name), ""))
		}
	}
	how := "password"
	if s.Priv == nil && s.DCert != "" {
		how = "qr"
	}
	last := s.LastUsed
	if last.IsZero() {
		last = s.Created
	}
	return map[string]any{"id": sessID(s.Token), "node": a.node.NodeID, "nodeName": a.node.Name, "kind": s.Kind, "device": dev, "deviceId": s.Device,
		"ip": s.IP, "agent": s.Agent, "created": s.Created.Unix(), "lastUsed": last.Unix(), "expires": s.Exp.Unix(),
		"stay": s.Stay, "how": how, "until": unixOr0(s.Until), "current": cur != nil && s == cur, "app": s.App, "phone": phoneGroup}
}

// endPhoneSessionsLocked (0.9.3) ends the account's phone app sessions of phone entry
// dev here, but keep. Caller holds a.mu.
func (a *App) endPhoneSessionsLocked(user, dev, keep, why string) int {
	n := 0
	for k, s := range a.sessions {
		if s.User == user && s.Kind == "app" && s.Device == dev && k != keep {
			a.noteSessionEnd(s, why)
			delete(a.sessions, k)
			n++
		}
	}
	if n > 0 {
		a.sessionsChanged()
	}
	return n
}

// endPeerPhoneSessions: the phone signed in here; the sessions it left on the other
// devices of the cluster go.
func (a *App) endPeerPhoneSessions(user, dev string) {
	b, _ := json.Marshal(map[string]string{"user": user, "phone": dev})
	for _, p := range a.onlinePeers() {
		go func(p string) {
			if resp, err := a.peerDo(p, "POST", "/api/peer/sessions/end", bytes.NewReader(b), "", 8*time.Second); err == nil {
				resp.Body.Close()
			}
		}(p)
	}
}

// localSessions lists the account's live sessions on this device. Caller holds a.mu.
func (a *App) localSessions(user string, cur *Session) []map[string]any {
	out := []map[string]any{}
	for _, s := range a.sessions {
		if s.User == user && time.Now().Before(s.Exp) {
			out = append(out, a.sessionView(s, cur))
		}
	}
	return out
}

// endLocalSessions ends the account's sessions here: one (id), or all but keep. Caller holds a.mu.
func (a *App) endLocalSessions(user, id, keep, why string) int {
	n := 0
	for k, s := range a.sessions {
		if s.User != user || (keep != "" && k == keep) {
			continue
		}
		if id == "" || sessID(k) == id {
			a.noteSessionEnd(s, why)
			delete(a.sessions, k)
			n++
		}
	}
	if n > 0 {
		a.sessionsChanged()
	}
	return n
}

// GET /api/me/sessions: this device's sessions of the account and every online device's.
func (a *App) hMySessions(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	all := a.localSessions(c.Name, c.Sess)
	a.mu.Unlock()
	if r.URL.Query().Get("local") != "1" {
		peers := a.onlinePeers()
		res := make([][]map[string]any, len(peers))
		var wg sync.WaitGroup
		for i, id := range peers {
			wg.Add(1)
			go func(i int, id string) {
				defer wg.Done()
				resp, err := a.peerDo(id, "GET", "/api/peer/sessions?user="+c.Name, nil, "", 5*time.Second)
				if err != nil {
					return
				}
				defer resp.Body.Close()
				var out struct{ Sessions []map[string]any }
				if resp.StatusCode == 200 && json.NewDecoder(resp.Body).Decode(&out) == nil {
					res[i] = out.Sessions
				}
			}(i, id)
		}
		wg.Wait()
		for _, l := range res {
			all = append(all, l...)
		}
	}
	all = groupPhoneSessions(all)
	sort.Slice(all, func(i, k int) bool {
		if ci, ck := all[i]["current"] == true, all[k]["current"] == true; ci != ck {
			return ci
		}
		return num(all[i]["lastUsed"]) > num(all[k]["lastUsed"])
	})
	writeJSON(w, 200, map[string]any{"sessions": all})
}

// groupPhoneSessions (0.9.3): a phone shows once, however many sessions its app builds
// (released, test, older versions) hold on the devices of the cluster. The entry is the
// most recently used one; "also" lists the others, which Sign out ends with it.
func groupPhoneSessions(all []map[string]any) []map[string]any {
	out := []map[string]any{}
	first := map[string]map[string]any{}
	for _, s := range all {
		g, _ := s["phone"].(string)
		if s["kind"] != "app" || g == "" {
			out = append(out, s)
			continue
		}
		head := first[g]
		if head == nil {
			s["also"] = []map[string]any{}
			s["apps"] = []string{}
			first[g] = s
			out = append(out, s)
			head = s
		} else {
			ref := map[string]any{"node": s["node"], "id": s["id"], "deviceId": s["deviceId"], "nodeName": s["nodeName"], "app": s["app"]}
			if s["current"] == true || num(s["lastUsed"]) > num(head["lastUsed"]) {
				// the newer one leads: swap it in, keep the old head as "also"
				ref = map[string]any{"node": head["node"], "id": head["id"], "deviceId": head["deviceId"], "nodeName": head["nodeName"], "app": head["app"]}
				for _, k := range []string{"node", "id", "deviceId", "nodeName", "ip", "agent", "created", "lastUsed", "expires", "stay", "how", "until", "current", "device"} {
					head[k] = s[k]
				}
				if s["app"] != "" {
					head["app"] = s["app"]
				}
			}
			head["also"] = append(head["also"].([]map[string]any), ref)
		}
		if v, _ := s["app"].(string); v != "" {
			seen := false
			for _, x := range head["apps"].([]string) {
				seen = seen || x == v
			}
			if !seen {
				head["apps"] = append(head["apps"].([]string), v)
			}
		}
	}
	return out
}

func num(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	case int:
		return float64(x)
	}
	return 0
}

// POST /api/me/sessions/end {node, id} ends one session; {others: true} ends every session
// of the account except this one, on every device that answers.
func (a *App) hMySessionsEnd(w http.ResponseWriter, r *http.Request, c *Ctx) {
	// Device: the session is a phone's; the phone is also kept from signing in again with
	// its saved key (otherwise it would be back a moment later)
	var in struct {
		Node, ID, Device string
		Others           bool
		// Also (0.9.3): the phone's other sessions, listed with it as one entry
		Also []struct{ Node, ID, DeviceID string }
	}
	if !readJSON(w, r, &in) {
		return
	}
	keep := ""
	if c.Sess != nil {
		keep = c.Sess.Token
	}
	if in.Others {
		a.mu.Lock()
		phones := []string{}
		for _, rr := range a.recList("device") {
			if d := decode[DeviceRec](rr); d != nil && d.Owner == c.Name && !d.Revoked && rr.ID != c.Dev {
				phones = append(phones, rr.ID)
			}
		}
		a.signPhonesOut(c, phones)
		n := a.endLocalSessions(c.Name, "", keep, "Sign out everywhere else")
		a.mu.Unlock()
		n += a.endPeerSessions(c.Name, "", keep)
		go a.auditLog(c, "sessions.end", "all other sessions", true)
		writeJSON(w, 200, map[string]any{"ok": true, "ended": n})
		return
	}
	if in.ID == "" {
		fail(w, 400, "which session?")
		return
	}
	n := 0
	if in.Device != "" && in.Device != c.Dev {
		a.mu.Lock()
		a.signPhonesOut(c, []string{in.Device})
		a.mu.Unlock()
	}
	if in.Node == "" || in.Node == a.node.NodeID {
		a.mu.Lock()
		n = a.endLocalSessions(c.Name, in.ID, keep, "signed out from Where you are signed in")
		a.mu.Unlock()
	} else {
		b, _ := json.Marshal(map[string]string{"user": c.Name, "id": in.ID, "keep": keep})
		resp, err := a.peerDo(in.Node, "POST", "/api/peer/sessions/end", bytes.NewReader(b), "", 8*time.Second)
		if err != nil {
			fail(w, 502, "that device does not answer right now: "+err.Error())
			return
		}
		var out struct{ Ended int }
		json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		n = out.Ended
	}
	for _, x := range in.Also {
		if x.ID == "" {
			continue
		}
		if x.DeviceID != "" && x.DeviceID != c.Dev && x.DeviceID != in.Device {
			a.mu.Lock()
			a.signPhonesOut(c, []string{x.DeviceID})
			a.mu.Unlock()
		}
		if x.Node == "" || x.Node == a.node.NodeID {
			a.mu.Lock()
			n += a.endLocalSessions(c.Name, x.ID, keep, "signed out from Where you are signed in")
			a.mu.Unlock()
		} else {
			b, _ := json.Marshal(map[string]string{"user": c.Name, "id": x.ID, "keep": keep})
			if resp, err := a.peerDo(x.Node, "POST", "/api/peer/sessions/end", bytes.NewReader(b), "", 8*time.Second); err == nil {
				var out struct{ Ended int }
				json.NewDecoder(resp.Body).Decode(&out)
				resp.Body.Close()
				n += out.Ended
			}
		}
	}
	go a.auditLog(c, "sessions.end", in.ID, true)
	writeJSON(w, 200, map[string]any{"ok": true, "ended": n})
}

// signPhonesOut marks the account's phones signed out, so /api/login/device refuses their
// saved keys until a password sign-in on the phone. Needs a session with the account key
// (one from a sign-in QR code cannot sign the change; the sessions still end). Caller
// holds a.mu.
func (a *App) signPhonesOut(c *Ctx, ids []string) {
	if c.Sess == nil || c.Sess.Priv == nil {
		return
	}
	now := time.Now().Unix()
	for _, id := range ids {
		d := decode[DeviceRec](a.recGet("device", id))
		if d == nil || d.Owner != c.Name || d.Revoked || d.SignedOut >= now-1 {
			continue
		}
		d.SignedOut = now
		if err := a.sput(c, "device", id, d, false); err != nil {
			logf("could not sign out phone %s: %v", id, err)
		}
	}
}

// signedInAgain: a password sign-in on the phone lifts its sign-out. The account key
// signs the change, as the phone's owner. Caller holds a.mu.
func (a *App) signedInAgain(dev, user string, key []byte) {
	d := decode[DeviceRec](a.recGet("device", dev))
	if d == nil || d.SignedOut == 0 || key == nil || d.Owner != strings.ToLower(user) {
		return
	}
	d.SignedOut = 0
	if err := a.recPut("device", dev, d, false, d.Owner, key); err != nil {
		logf("could not mark phone %s signed in: %v", dev, err)
	}
}

// endPeerSessions ends the account's sessions (one, or all but keep) on every online device.
func (a *App) endPeerSessions(user, id, keep string) int {
	b, _ := json.Marshal(map[string]string{"user": user, "id": id, "keep": keep})
	peers := a.onlinePeers()
	var mu sync.Mutex
	total := 0
	var wg sync.WaitGroup
	for _, p := range peers {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			resp, err := a.peerDo(p, "POST", "/api/peer/sessions/end", bytes.NewReader(b), "", 8*time.Second)
			if err != nil {
				return
			}
			var out struct{ Ended int }
			json.NewDecoder(resp.Body).Decode(&out)
			resp.Body.Close()
			mu.Lock()
			total += out.Ended
			mu.Unlock()
		}(p)
	}
	wg.Wait()
	return total
}

func (a *App) hPeerSessions(w http.ResponseWriter, r *http.Request) {
	user := trimLower(r.URL.Query().Get("user"))
	a.mu.Lock()
	out := a.localSessions(user, nil)
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"sessions": out})
}

func (a *App) hPeerSessionsEnd(w http.ResponseWriter, r *http.Request) {
	var in struct{ User, ID, Keep, Phone string }
	if !readJSON(w, r, &in) {
		return
	}
	user := trimLower(in.User)
	if user == "" {
		fail(w, 400, "no account")
		return
	}
	a.mu.Lock()
	var n int
	if in.Phone != "" {
		n = a.endPhoneSessionsLocked(user, in.Phone, "", "replaced by a newer sign-in from this phone on "+a.peerName(r.Header.Get("X-AT-From")))
	} else {
		n = a.endLocalSessions(user, in.ID, in.Keep, "ended from "+a.peerName(r.Header.Get("X-AT-From"))+" (signed out there, or a password reset)")
	}
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "ended": n})
}

// ---------- password reset requests ----------
//
// Someone who forgot their password asks for a reset on a sign-in screen and chooses the
// new password there. The device keeps only what the account record needs (salt, hash and
// a new account key sealed with the new password), as an unsigned "pwreset" record. The
// master or a user manager approves it in Admin › Users after checking, outside Action
// Tunnel, that the request really comes from that person; the account then takes the new
// password and every session of it ends. The master account cannot be reset this way: its
// key is the cluster's root key, which nobody else holds.

type PwResetRec struct {
	User    string `json:"user"`
	Salt    string `json:"salt"`
	Hash    string `json:"hash"`
	PubKey  string `json:"pub"`
	PrivEnc string `json:"privEnc"`
	Created int64  `json:"created"`
	From    string `json:"from"`
	Note    string `json:"note,omitempty"`
}

// validPwReset: an unsigned request may be made or replaced by another unsigned one;
// only a user manager (or the master) removes one. Caller holds a.mu.
func (a *App) validPwReset(r, prev *Record) error {
	if r.Sig == "" {
		if r.Del {
			return errUnsignedReset
		}
		if prev != nil && !prev.Del && prev.Sig != "" {
			return errUnsignedReset
		}
		x := decode[PwResetRec](r)
		if x == nil || !strings.EqualFold(x.User, r.ID) || x.Salt == "" || x.Hash == "" || x.PubKey == "" || x.PrivEnc == "" ||
			len(x.Note) > 300 || len(x.From) > 200 || len(r.Data) > 4096 {
			return errBadReset
		}
		return nil
	}
	su, err := a.signerOf(r)
	if err != nil {
		return err
	}
	if !canSome(su, "users.manage") {
		return errResetSigner
	}
	return nil
}

type resetErr string

func (e resetErr) Error() string { return string(e) }

const (
	errUnsignedReset = resetErr("unsigned password reset change refused")
	errBadReset      = resetErr("bad password reset request")
	errResetSigner   = resetErr("signer may not handle password resets")
)

// POST /api/account/reset {user, password, note}: open, like an account request.
func (a *App) hResetRequest(w http.ResponseWriter, r *http.Request) {
	var in struct{ User, Password, Note string }
	if !readJSON(w, r, &in) {
		return
	}
	id := trimLower(in.User)
	if id == "" || len(id) > 40 || len(in.Password) < 10 {
		fail(w, 400, "enter your user name and a new password of at least 10 characters")
		return
	}
	if len(in.Note) > 200 {
		in.Note = in.Note[:200]
	}
	ip := clientIP(r)
	a.mu.Lock()
	if !a.inSite() {
		a.mu.Unlock()
		fail(w, 409, "this device is not set up yet")
		return
	}
	_, devOK := a.deviceOK(r.Header.Get("X-AT-Device"))
	if !privateIP(ip) && !devOK && !a.settings().WebInternet {
		a.mu.Unlock()
		fail(w, 403, "ask for a password reset from your home network, or from a paired phone")
		return
	}
	if f := a.fails[ip]; f != nil && time.Now().Before(f.until) {
		a.mu.Unlock()
		fail(w, 429, "too many attempts; wait five minutes")
		return
	}
	if !devOK && a.webBlockLocked(w, ip) {
		a.mu.Unlock()
		return
	}
	open := 0
	for _, rr := range a.recList("pwreset") {
		if x := decode[PwResetRec](rr); x != nil && x.User != "" {
			open++
		}
	}
	u := a.userRec(id)
	a.mu.Unlock()
	msg := "Request sent. The master (or a user manager) must approve it; until then your old password still works. Tell them you asked, so they know it was you."
	if u == nil || u.Status != "active" {
		// the same answer, so the screen does not reveal which accounts exist
		time.Sleep(700 * time.Millisecond)
		writeJSON(w, 200, map[string]any{"ok": true, "message": msg})
		return
	}
	if u.Master {
		fail(w, 400, "the master account's password cannot be reset: its key is the cluster's root key. Sign in on a device where you are still signed in, or set the cluster up again")
		return
	}
	if open >= 10 {
		fail(w, 429, "too many open reset requests; ask the master")
		return
	}
	x := &UserRec{}
	setPassword(x, in.Password, nil) // Argon2 work, outside the lock
	rec := PwResetRec{User: u.Name, Salt: x.Salt, Hash: x.Hash, PubKey: x.PubKey, PrivEnc: x.PrivEnc, Created: time.Now().Unix(),
		From: a.node.Name + " · " + ip, Note: strings.TrimSpace(in.Note)}
	a.mu.Lock()
	err := a.recPut("pwreset", id, rec, false, "", nil)
	a.mu.Unlock()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	go a.raise("password_reset", "", "Password reset request", u.Name+" asked for a new password from "+a.node.Name+" ("+ip+"). Approve it in Admin › Users once you know it was them.", "warning")
	go a.auditLog(&Ctx{Name: id, IP: ip}, "password.reset.request", a.node.Name, true)
	writeJSON(w, 200, map[string]any{"ok": true, "message": msg})
}

// resetList: the open requests, for Admin › Users. Caller holds a.mu.
func (a *App) resetList() []map[string]any {
	out := []map[string]any{}
	for _, rr := range a.recList("pwreset") {
		if x := decode[PwResetRec](rr); x != nil && x.User != "" {
			out = append(out, map[string]any{"user": x.User, "created": x.Created, "from": x.From, "note": x.Note})
		}
	}
	return out
}

// POST /api/users/reset {name, clearTotp}: the account takes the requested password.
func (a *App) hResetApprove(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Name      string
		ClearTotp bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	id := trimLower(in.Name)
	a.mu.Lock()
	key, err := a.signer(c)
	if err != nil {
		a.mu.Unlock()
		fail(w, 400, err.Error())
		return
	}
	x := decode[PwResetRec](a.recGet("pwreset", id))
	u := a.userRec(id)
	if x == nil {
		a.mu.Unlock()
		fail(w, 404, "no open reset request for that account")
		return
	}
	if u == nil || u.Master {
		a.mu.Unlock()
		fail(w, 400, "that account cannot be reset")
		return
	}
	u.Salt, u.Hash, u.PubKey, u.PrivEnc = x.Salt, x.Hash, x.PubKey, x.PrivEnc
	if in.ClearTotp {
		u.TOTP = ""
	}
	if err := a.recPut("user", id, u, false, c.Name, key); err != nil {
		a.mu.Unlock()
		fail(w, 400, err.Error())
		return
	}
	a.recPut("pwreset", id, struct{}{}, true, c.Name, key)
	// the old account key no longer opens: every session made with it ends
	a.endLocalSessions(id, "", "", "password reset")
	a.mu.Unlock()
	go a.endPeerSessions(id, "", "")
	go a.auditLog(c, "password.reset", id, true)
	okJSON(w)
}

func (a *App) hResetDecline(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Name string }
	if !readJSON(w, r, &in) {
		return
	}
	id := trimLower(in.Name)
	a.mu.Lock()
	defer a.mu.Unlock()
	key, err := a.signer(c)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if a.recGet("pwreset", id) == nil {
		fail(w, 404, "no open reset request for that account")
		return
	}
	if err := a.recPut("pwreset", id, struct{}{}, true, c.Name, key); err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(c, "password.reset.decline", id, true)
	okJSON(w)
}
