package main

// Why a sign-in ended, in the audit log. Each entry names the session by its short id, so a
// later refusal of the same session can be matched with what ended it.

import (
	"net/http"
	"strings"
	"sync"
)

// noteSessionEnd records why s ended. Safe with a.mu held.
func (a *App) noteSessionEnd(s *Session, why string) {
	a.auditLog(&Ctx{Name: s.User, IP: s.IP, Dev: s.Device}, "session.end", s.Kind+" "+sessID(s.Token)+": "+why, true)
}

// endAllSessionsLocked ends every session on this node. Caller holds a.mu.
func (a *App) endAllSessionsLocked(why string) {
	for _, s := range a.sessions {
		a.noteSessionEnd(s, why)
	}
	a.sessions = map[string]*Session{}
	a.sessionsChanged()
}

var refusedNoted sync.Map // this node's directory + session id, already logged

// noteUnknownSession records, once per session, that the phone app presented a sign-in this
// node does not hold.
func (a *App) noteUnknownSession(r *http.Request, token, ip string) {
	if token == "" || r.Header.Get("X-AT-App") == "" {
		return
	}
	id := sessID(token)
	if _, seen := refusedNoted.LoadOrStore(a.dir+"|"+id, true); seen {
		return
	}
	a.auditLog(&Ctx{Name: "app", IP: ip}, "session.refused", "app "+id+": not signed in on this device (ended, or made on another one), "+r.Method+" "+r.URL.Path, false)
}

// noteLoginRefused records a phone whose saved key did not sign it in.
func (a *App) noteLoginRefused(user, dev, ip, why string) {
	user = strings.ToLower(user)
	if len(user) > 40 {
		user = user[:40]
	}
	a.auditLog(&Ctx{Name: user, IP: ip, Dev: dev}, "login", "app (device key) refused: "+why, false)
}

// peerName names another Cluster Node for a log entry. Caller holds a.mu.
func (a *App) peerName(id string) string {
	if n := decode[NodeRec](a.recGet("node", id)); n != nil && n.Name != "" {
		return n.Name
	}
	return "another device"
}
