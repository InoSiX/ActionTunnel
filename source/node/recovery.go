package main

// 0.8.3: a recovery email for the master account.
//
// The master's password unlocks the master's key, which is the cluster's root key; nobody
// else can reset it. So the master may keep a way back in their mailbox: turning the
// recovery email on (signed in with the password) seals the master key with a fresh random
// secret and mails a link holding that secret. The cluster keeps only the sealed key and
// a hash of the secret, so a stolen device or backup cannot unlock the master; whoever
// can read that mailbox can. Opening the link from the home network mails a 6-digit code that works for 3 minutes;
// entering it with a new password unseals the key, seals it again with the new password, and uses up the link
// (make a new one in Settings › Account). Every reset is announced by email and as an
// alert.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type RecoveryRec struct {
	User    string `json:"user"`
	Email   string `json:"email"`
	Hash    string `json:"hash"`   // of the secret in the emailed link
	Sealed  string `json:"sealed"` // the master key, sealed with that secret
	Created int64  `json:"created"`
}

func recHash(secret string) string {
	h := sha256.Sum256([]byte("recovery|" + secret))
	return hex.EncodeToString(h[:])
}
func recKey(secret string) []byte {
	h := sha256.Sum256([]byte("recovery-key|" + secret))
	return h[:]
}

func (a *App) routesRecovery(m *http.ServeMux, site func(string, ctxHandler) http.HandlerFunc) {
	m.HandleFunc("GET /api/me/recovery", site("", a.hRecoveryGet))
	m.HandleFunc("POST /api/me/recovery", site("", a.hRecoverySet))
	m.HandleFunc("DELETE /api/me/recovery", site("", a.hRecoveryOff))
	m.HandleFunc("POST /api/account/recover", a.hRecover)
	m.HandleFunc("POST /api/account/recover/start", a.hRecoverStart)
}

// validRecovery: only the master writes or removes it. Caller holds a.mu.
func (a *App) validRecovery(r *Record) error {
	su, err := a.signerOf(r)
	if err != nil {
		return err
	}
	if !su.Master {
		return errors.New("only the master can set the recovery email")
	}
	return nil
}

func maskEmail(e string) string {
	u, d, ok := strings.Cut(e, "@")
	if !ok || len(u) == 0 {
		return e
	}
	return u[:1] + strings.Repeat("•", max(1, len(u)-1)) + "@" + d
}

func (a *App) hRecoveryGet(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.settings()
	out := map[string]any{"mail": st.SMTP != nil && st.SMTP["host"] != ""}
	if x := decode[RecoveryRec](a.recGet("recovery", "master")); x != nil && x.Hash != "" && c.U.Master {
		out["email"], out["created"] = x.Email, x.Created
	}
	writeJSON(w, 200, out)
}

// siteLinks: https addresses of this device, home addresses first.
func (a *App) siteLinks() []string {
	out := []string{}
	for _, n := range localNets() {
		out = append(out, "https://"+net.JoinHostPort(n.IP, strconv.Itoa(a.node.Port)))
	}
	return append(out, prefixAll("https://", a.publicAddrs())...)
}

// POST /api/me/recovery {email}: (re)make the recovery link and mail it.
func (a *App) hRecoverySet(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Email string }
	if !readJSON(w, r, &in) {
		return
	}
	email := strings.TrimSpace(in.Email)
	if !c.U.Master {
		fail(w, 403, "only the master account has a recovery email")
		return
	}
	if c.Sess == nil || c.Sess.Priv == nil {
		fail(w, 400, "sign in with your password on this device first")
		return
	}
	if len(email) > 200 || strings.ContainsAny(email, " \r\n,;<>") || !strings.Contains(email, "@") {
		fail(w, 400, "enter one email address")
		return
	}
	a.mu.Lock()
	st := a.settings()
	smtpCfg := st.SMTP
	links := a.siteLinks()
	site := a.node.SiteName
	a.mu.Unlock()
	if smtpCfg == nil || smtpCfg["host"] == "" {
		fail(w, 400, "set up email first (Settings › Notifications › Email)")
		return
	}
	secret := randHex(24)
	rec := RecoveryRec{User: c.U.Name, Email: email, Hash: recHash(secret), Created: time.Now().Unix(),
		Sealed: base64.StdEncoding.EncodeToString(seal(recKey(secret), c.Sess.Priv))}
	body := "This email can reset the password of the master account (" + c.U.Name + ") of the Action Tunnel cluster " + site + ".\n\n" +
		"Keep it. If you ever forget the master password, open one of these links from your home network and choose a new one:\n\n"
	for _, l := range links {
		body += l + "/#/recover/" + secret + "\n"
	}
	body += "\nAnyone who can read this email and reach your home network can take over the cluster, so keep your mailbox safe. " +
		"The link works once. Making a new one (Settings › Account) or turning the recovery email off makes this one useless.\n"
	if err := sendMail(smtpCfg, []string{email}, "["+site+"] Master account recovery link: keep this email", body); err != nil {
		fail(w, 502, "the email could not be sent, so nothing changed: "+err.Error())
		return
	}
	if err := func() error { a.mu.Lock(); defer a.mu.Unlock(); return a.sput(c, "recovery", "master", rec, false) }(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(c, "recovery.set", maskEmail(email), true)
	writeJSON(w, 200, map[string]any{"ok": true, "email": email})
}

func (a *App) hRecoveryOff(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.U.Master {
		fail(w, 403, "only the master account has a recovery email")
		return
	}
	if a.delSigned(w, c, "recovery", "master") {
		go a.auditLog(c, "recovery.off", "", true)
	}
}

// The code step (0.8.3): opening the saved link mails a 6-digit code that works for 3
// minutes, so an old copy of the email is not enough; whoever uses it needs the mailbox now.
// Kept in memory on the device that mailed it: the link is opened on one device.
type recCodeRec struct {
	hash  string // of the link's secret
	code  string
	exp   time.Time
	sent  time.Time
	tries int
}

var (
	recCodeMu sync.Mutex
	recCode   *recCodeRec
)

const recCodeLife = 3 * time.Minute

// recoverFail counts a wrong link or code against the address: 5, then 10 minutes' wait.
func (a *App) recoverFail(w http.ResponseWriter, ip, msg string) {
	a.mu.Lock()
	f := a.fails[ip]
	if f == nil {
		f = &failRec{}
		a.fails[ip] = f
	}
	if f.n++; f.n >= 5 {
		f.n, f.until = 0, time.Now().Add(10*time.Minute)
	}
	a.mu.Unlock()
	time.Sleep(700 * time.Millisecond)
	fail(w, 401, msg)
}

// recoverOpen checks the address and the link; on success it returns the record, the
// master's user record and the unsealed master key. It has answered when ok is false.
func (a *App) recoverOpen(w http.ResponseWriter, r *http.Request, secret string) (x *RecoveryRec, u *UserRec, key ed25519.PrivateKey, ip string, ok bool) {
	ip = clientIP(r)
	if !privateIP(ip) {
		fail(w, 403, "open the recovery link from your home network")
		return
	}
	secret = strings.TrimSpace(secret)
	a.mu.Lock()
	if f := a.fails[ip]; f != nil && time.Now().Before(f.until) {
		a.mu.Unlock()
		fail(w, 429, "too many attempts; wait ten minutes")
		return
	}
	x = decode[RecoveryRec](a.recGet("recovery", "master"))
	if x != nil {
		u = a.userRec(x.User)
	}
	a.mu.Unlock()
	if x == nil || x.Hash == "" || subtle.ConstantTimeCompare([]byte(x.Hash), []byte(recHash(secret))) != 1 {
		a.recoverFail(w, ip, "this recovery link is not valid: it was used, replaced or turned off")
		return
	}
	sb, _ := base64.StdEncoding.DecodeString(x.Sealed)
	k, err := unseal(recKey(secret), sb)
	if err != nil || len(k) != ed25519.PrivateKeySize || u == nil || !u.Master {
		a.recoverFail(w, ip, "this recovery link cannot be used")
		return
	}
	key = ed25519.PrivateKey(k)
	if pk, _ := base64.StdEncoding.DecodeString(u.PubKey); subtle.ConstantTimeCompare(pk, key.Public().(ed25519.PublicKey)) != 1 {
		a.recoverFail(w, ip, "this recovery link belongs to an older master key")
		return
	}
	return x, u, key, ip, true
}

// POST /api/account/recover/start {secret}: the link was opened; mail the 3-minute code.
func (a *App) hRecoverStart(w http.ResponseWriter, r *http.Request) {
	var in struct{ Secret string }
	if !readJSON(w, r, &in) {
		return
	}
	x, _, _, ip, ok := a.recoverOpen(w, r, in.Secret)
	if !ok {
		return
	}
	recCodeMu.Lock()
	if recCode != nil && recCode.hash == x.Hash && time.Since(recCode.sent) < 30*time.Second {
		recCodeMu.Unlock()
		fail(w, 429, "a code was just sent; wait half a minute before asking for another")
		return
	}
	code := randDigits(6)
	recCode = &recCodeRec{hash: x.Hash, code: code, exp: time.Now().Add(recCodeLife), sent: time.Now()}
	recCodeMu.Unlock()
	a.mu.Lock()
	st := a.settings()
	site, node := a.node.SiteName, a.node.Name
	a.mu.Unlock()
	if st.SMTP == nil || st.SMTP["host"] == "" {
		fail(w, 503, "email is not set up on this cluster any more, so no code can be sent")
		return
	}
	body := "Someone opened the master recovery link of " + site + " from " + ip + " on " + node + ".\n\n" +
		"The code to finish resetting the master password is:\n\n    " + code + "\n\nIt works for 3 minutes.\n\n" +
		"If this was not you, do not share the code: someone has a copy of your recovery email. Sign in and send yourself a new link (Settings › Account), which makes the old one useless.\n"
	if err := sendMail(st.SMTP, []string{x.Email}, "["+site+"] Master password reset code: "+code, body); err != nil {
		fail(w, 502, "the code could not be emailed: "+err.Error())
		return
	}
	go a.auditLog(&Ctx{Name: strings.ToLower(x.User), IP: ip}, "recovery.started", node, true)
	go a.raise("master_recovery", "", "Master password reset started", "Someone opened the master recovery link from "+ip+" on "+node+". A code was emailed to the recovery address.", "warning")
	writeJSON(w, 200, map[string]any{"ok": true, "email": maskEmail(x.Email), "minutes": int(recCodeLife / time.Minute)})
}

// POST /api/account/recover {secret, code, password}: from the home network only.
func (a *App) hRecover(w http.ResponseWriter, r *http.Request) {
	var in struct{ Secret, Code, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Password) < 10 {
		fail(w, 400, "choose a password of at least 10 characters")
		return
	}
	x, u, key, ip, ok := a.recoverOpen(w, r, in.Secret)
	if !ok {
		return
	}
	recCodeMu.Lock()
	c := recCode
	good := c != nil && c.hash == x.Hash && time.Now().Before(c.exp) &&
		subtle.ConstantTimeCompare([]byte(c.code), []byte(strings.TrimSpace(in.Code))) == 1
	switch {
	case good:
		recCode = nil
	case c != nil:
		if c.tries++; c.tries >= 3 {
			recCode = nil // three wrong codes: ask for a new one
		}
	}
	recCodeMu.Unlock()
	if !good {
		if c == nil || c.hash != x.Hash || !time.Now().Before(c.exp) {
			fail(w, 401, "the code has expired; ask for a new one")
			return
		}
		a.recoverFail(w, ip, "that code is not right; check the latest email")
		return
	}

	setPassword(u, in.Password, key) // Argon2 work; the key stays the same
	id := strings.ToLower(u.Name)
	a.mu.Lock()
	err := a.recPut("user", id, u, false, id, key)
	if err == nil {
		a.recPut("recovery", "master", struct{}{}, true, id, key) // the link works once
		a.endLocalSessions(id, "", "")
		delete(a.fails, ip)
	}
	st := a.settings()
	site, node := a.node.SiteName, a.node.Name
	a.mu.Unlock()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	go a.endPeerSessions(id, "", "")
	go a.auditLog(&Ctx{Name: id, IP: ip}, "recovery.used", node, true)
	go a.raise("master_recovered", "", "Master password reset", "The master password was reset with the recovery email link from "+ip+" on "+node+".", "critical")
	if st.SMTP != nil && st.SMTP["host"] != "" {
		go sendMail(st.SMTP, []string{x.Email}, "["+site+"] The master password was reset",
			"The master password of "+site+" was just reset with the recovery link, from "+ip+" on "+node+".\n\nIf this was not you, someone can read your email: change your email password, then sign in and change the master password.\n\nThe old link no longer works. Make a new one in Settings › Account.\n")
	}
	writeJSON(w, 200, map[string]any{"ok": true, "user": u.Name, "message": "The master password was changed. Sign in with the new one, then make a new recovery link in Settings › Account."})
}
