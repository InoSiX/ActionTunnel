package main

// "Request a direct link" for File Drop Send links.
//
// A Send link that goes through a tunnel (Cloudflare / localhost.run) gives end-to-end
// encryption only when the guest's browser can decrypt and save the file itself. When it
// can't (iPhone Safari with a big file), Direct Save is the only option, and through a tunnel
// that means the tunnel service unwraps HTTPS. The guest can ask the sender for a Direct link
// instead: the sender gets an alert, approves on the File Drop page, and Action Tunnel copies
// the share as a Direct link (DDNS address, no tunnel, one use, same expiry). The guest's page
// is waiting for the answer and gets the new link straight away; the sender can also copy it.

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type DropDirectReq struct {
	Session    string `json:"session"`
	At         int64  `json:"at"`
	Status     string `json:"status"` // pending, approved, declined
	AnsweredBy string `json:"answeredBy,omitempty"`
	AnsweredAt int64  `json:"answeredAt,omitempty"`
	ShareID    string `json:"shareId,omitempty"` // the Direct-link copy
	URL        string `json:"url,omitempty"`     // its link (with key); only for this guest session and the sender
}

const dropMaxDirectReqs = 10

func dropFindDirectReq(sh *DropShare, sid string) *DropDirectReq {
	for i := range sh.DirectReqs {
		if sh.DirectReqs[i].Session == sid {
			return &sh.DirectReqs[i]
		}
	}
	return nil
}

func dropDirectReqOut(q *DropDirectReq) map[string]any {
	if q == nil {
		return map[string]any{"ok": true, "status": ""}
	}
	out := map[string]any{"ok": true, "status": q.Status, "at": q.At}
	if q.Status == "approved" {
		out["url"] = q.URL
	}
	return out
}

// POST /api/drop/share/direct {token, sessionId, request}: a guest asks for a Direct link
// (request=true) or checks on the answer (request=false).
func (a *App) hDropShareDirectReq(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if dropFailLimited(ip) {
		fail(w, 429, "too many invalid attempts")
		return
	}
	var in struct {
		Token     string `json:"token"`
		SessionID string `json:"sessionId"`
		Request   bool   `json:"request"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
	tok := strings.TrimSpace(in.Token)
	if tok == "" {
		if ck, err := r.Cookie("at_drop_tok"); err == nil {
			tok = strings.TrimSpace(ck.Value)
		}
	}
	sid := strings.TrimSpace(in.SessionID)
	if sid == "" {
		if ck, err := r.Cookie("at_drop_sid"); err == nil {
			sid = strings.TrimSpace(ck.Value)
		}
	}
	dropMu.Lock()
	shares := a.dropSharesLocked()
	idx := a.dropFindShareByTokenLocked(shares, tok)
	if idx < 0 {
		dropMu.Unlock()
		dropRecordFail(ip)
		fail(w, 404, "share link is invalid or closed")
		return
	}
	sh := &shares[idx]
	known := false
	for _, s := range sh.Sessions {
		if sid != "" && s == sid {
			known = true
			break
		}
	}
	if !known {
		dropMu.Unlock()
		fail(w, 403, "Reload the link and try again.")
		return
	}
	q := dropFindDirectReq(sh, sid)
	if !in.Request || q != nil {
		out := dropDirectReqOut(q)
		dropMu.Unlock()
		writeJSON(w, 200, out)
		return
	}
	now := time.Now().Unix()
	if sh.Closed || (sh.ExpiresAt > 0 && now > sh.ExpiresAt) {
		dropMu.Unlock()
		fail(w, 410, "This share link has closed or expired.")
		return
	}
	if normalizeDropTunnelProvider(sh.Tunnel) == "" || normalizeDropTunnelProvider(sh.Tunnel) == dropTunnelNone {
		dropMu.Unlock()
		fail(w, 400, "This is already a direct link.")
		return
	}
	if len(sh.DirectReqs) >= dropMaxDirectReqs {
		dropMu.Unlock()
		fail(w, 429, "Too many direct link requests on this link. Contact the sender.")
		return
	}
	sh.DirectReqs = append(sh.DirectReqs, DropDirectReq{Session: sid, At: now, Status: "pending"})
	sh.UpdatedAt = now
	err := a.dropSaveSharesLocked(shares)
	title, owner := sh.Title, sh.CreatedBy
	q = dropFindDirectReq(sh, sid)
	out := dropDirectReqOut(q)
	dropMu.Unlock()
	if err != nil {
		fail(w, 500, "Could not save the request.")
		return
	}
	logf("drop: guest asked for a direct link on share %s", sh.ID)
	a.dropNotifyOwner(owner, "File Drop: direct link requested",
		"Someone downloading \""+title+"\" asked for a Direct link: their browser can only save it with Direct Save, which isn't end-to-end encrypted through the tunnel. Open File Drop and choose Approve to send them a Direct link (your DDNS address, no tunnel service), or Decline.")
	writeJSON(w, 200, out)
}

// dropNotifyOwner alerts the user who made a link (by name), or the admins when that user is gone.
func (a *App) dropNotifyOwner(owner, title, body string) {
	if a.vault == nil { // test apps have no alert store
		return
	}
	a.mu.Lock()
	var ids []string
	for _, r := range a.recList("user") {
		if u := decode[UserRec](r); u != nil && u.Status == "active" && u.Name == owner {
			ids = append(ids, r.ID)
		}
	}
	a.mu.Unlock()
	if len(ids) == 0 {
		dropBg(func() { a.raise("filedrop_direct", "", title, body, "info") })
		return
	}
	dropBg(func() { a.raiseFor(ids, "filedrop_direct", "", title, body, "info") })
}

// POST /api/drop/share/direct/answer {id, session, approve}: the sender answers a request.
// Approving copies the share as a one-use Direct link and hands it to the waiting guest.
func (a *App) hDropShareDirectAnswer(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	var in struct {
		ID      string `json:"id"`
		Session string `json:"session"`
		Approve bool   `json:"approve"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cfg := a.dropConfig()
	now := time.Now()
	dropMu.Lock()
	shares := a.dropSharesLocked()
	idx := -1
	for i := range shares {
		if shares[i].ID == strings.TrimSpace(in.ID) {
			idx = i
			break
		}
	}
	if idx < 0 {
		dropMu.Unlock()
		fail(w, 404, "share not found")
		return
	}
	sh := &shares[idx]
	if sh.CreatedBy != c.Name && !c.U.Master && !c.U.can("devices.config", "*") {
		dropMu.Unlock()
		fail(w, 403, "only the person who made this link can answer")
		return
	}
	q := dropFindDirectReq(sh, strings.TrimSpace(in.Session))
	if q == nil {
		dropMu.Unlock()
		fail(w, 404, "request not found")
		return
	}
	if q.Status != "pending" {
		out := map[string]any{"ok": true, "status": q.Status, "url": q.URL}
		dropMu.Unlock()
		writeJSON(w, 200, out)
		return
	}
	q.AnsweredBy, q.AnsweredAt = c.Name, now.Unix()
	if !in.Approve {
		q.Status = "declined"
		err := a.dropSaveSharesLocked(shares)
		dropMu.Unlock()
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "status": "declined"})
		return
	}
	if sh.Closed || (sh.ExpiresAt > 0 && now.Unix() > sh.ExpiresAt) {
		dropMu.Unlock()
		fail(w, 410, "this link has closed or expired; make a new Direct link instead")
		return
	}
	tok, key := randHex(24), dropGenE2EKey()
	url := a.dropLinkURL(cfg, tok, key)
	if url == "" {
		dropMu.Unlock()
		fail(w, 400, "This cluster has no internet address yet (no DDNS name or public IP), so a Direct link can't reach the guest. Set up DDNS first.")
		return
	}
	cp := DropShare{
		ID:         randHex(6),
		Title:      sh.Title,
		CreatedBy:  sh.CreatedBy,
		TokenHash:  dropHashToken(tok),
		E2EKey:     key,
		CreatedAt:  now.Unix(),
		UpdatedAt:  now.Unix(),
		ExpiresAt:  sh.ExpiresAt,
		MaxUses:    1,
		Tunnel:     dropTunnelNone,
		TotalBytes: sh.TotalBytes,
		Files:      append([]DropShareFile(nil), sh.Files...),
		FromShare:  sh.ID,
	}
	q.Status, q.ShareID, q.URL = "approved", cp.ID, url
	err := a.dropSaveSharesLocked(append(shares, cp))
	dropMu.Unlock()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	logf("drop: %s approved a direct link for share %s (new share %s)", c.Name, in.ID, cp.ID)
	writeJSON(w, 200, map[string]any{"ok": true, "status": "approved", "url": url, "shareId": cp.ID})
}

// dropDirectReqsFor lists a share's requests for the File Drop page; the approved link (it
// holds the key) is only shown to the link's maker and admins.
func dropDirectReqsFor(sh DropShare, c *Ctx) []map[string]any {
	mine := c != nil && c.U != nil && (sh.CreatedBy == c.Name || c.U.Master || c.U.can("devices.config", "*"))
	out := make([]map[string]any, 0, len(sh.DirectReqs))
	for _, q := range sh.DirectReqs {
		m := map[string]any{"session": q.Session, "at": q.At, "status": q.Status, "answeredBy": q.AnsweredBy, "canAnswer": mine}
		if mine && q.Status == "approved" {
			m["url"] = q.URL
		}
		out = append(out, m)
	}
	return out
}
