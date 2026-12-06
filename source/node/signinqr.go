package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------- Sign-in QR codes and delegated keys (0.7.4) ----------
//
// The master, a user manager or anyone allowed to pair devices can make a sign-in QR code
// for an account. Shown to the camera on any device's sign-in screen (or opened as a link),
// it signs that browser in as the account. The code is a cluster record, so every device
// accepts it until it expires or is revoked.
//
// A session made this way does not know the account's password, so it has no account key.
// Instead it gets a key of its own and a certificate for it, signed by the person who made
// the code: "<key> may act for <account> until <time>". Every device checks the certificate
// against that person's key and their right to vouch, so the session works across the whole
// cluster (open question 34). Such a key cannot sign records or long-lived grants: changing
// settings or saving schedules still needs the account's own password once.

type delegCert struct {
	U  string `json:"u"`           // the account
	K  string `json:"k"`           // the delegated public key (base64)
	E  int64  `json:"e"`           // expires
	By string `json:"by"`          // who vouches
	Q  string `json:"q,omitempty"` // the sign-in code behind it: revoking the code ends it
	// L (0.8.5): how long, in seconds, one sign-in made with the code lasts. E is then the
	// code's own expiry plus L, the latest any such sign-in can end; each session also keeps
	// its own end (Session.Until). 0: sign-ins end when the code expires (before 0.8.5).
	L int64 `json:"l,omitempty"`
}

// mayVouch: who can make sign-in links and codes for other accounts.
func mayVouch(u *UserRec) bool {
	return u != nil && u.Status == "active" && (u.Master || canSome(u, "users.manage") || canSome(u, "devices.pair"))
}

// newDelegation makes a key and its certificate, signed with the maker's account key.
func newDelegation(user, by string, byKey ed25519.PrivateKey, exp time.Time, qid string) (ed25519.PrivateKey, string) {
	return newDelegationL(user, by, byKey, exp, qid, 0)
}

func newDelegationL(user, by string, byKey ed25519.PrivateKey, exp time.Time, qid string, login int64) (ed25519.PrivateKey, string) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	b, _ := json.Marshal(delegCert{U: strings.ToLower(user), K: base64.StdEncoding.EncodeToString(pub), E: exp.Unix(), By: by, Q: qid, L: login})
	p := base64.RawURLEncoding.EncodeToString(b)
	return priv, p + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(byKey, []byte(p)))
}

// verifyDelegation returns the delegated key when the certificate holds. Caller holds a.mu.
func (a *App) verifyDelegation(cert, user string) (ed25519.PublicKey, error) {
	p, s, ok := strings.Cut(cert, ".")
	pb, err1 := base64.RawURLEncoding.DecodeString(p)
	sig, err2 := base64.RawURLEncoding.DecodeString(s)
	var d delegCert
	if !ok || err1 != nil || err2 != nil || json.Unmarshal(pb, &d) != nil {
		return nil, errors.New("bad delegation")
	}
	if !strings.EqualFold(d.U, user) {
		return nil, errors.New("the delegation is for another account")
	}
	if time.Now().Unix() > d.E {
		if d.L > 0 {
			return nil, errors.New("the sign-in time set on the QR code has ended; you were signed out")
		}
		return nil, errors.New("the sign-in code behind this session has expired")
	}
	if d.Q != "" && decode[SigninQRRec](a.recGet("signinqr", d.Q)) == nil {
		return nil, errors.New("the sign-in code behind this session was revoked")
	}
	by := a.userRec(d.By)
	if !mayVouch(by) {
		return nil, errors.New("whoever made this sign-in code may no longer do so")
	}
	bk, _ := base64.StdEncoding.DecodeString(by.PubKey)
	if len(bk) != ed25519.PublicKeySize || !ed25519.Verify(bk, []byte(p), sig) {
		return nil, errors.New("the delegation is not signed by its maker")
	}
	k, _ := base64.StdEncoding.DecodeString(d.K)
	if len(k) != ed25519.PublicKeySize {
		return nil, errors.New("bad delegated key")
	}
	return ed25519.PublicKey(k), nil
}

// SigninQRRec is one code. The delegated key is sealed with the code's secret, which only
// the QR code holds; the record keeps a hash of it.
type SigninQRRec struct {
	User    string `json:"user"`
	Label   string `json:"label,omitempty"`
	By      string `json:"by"`
	Created int64  `json:"created"`
	Exp     int64  `json:"exp"`             // the code can be scanned until then
	Login   int64  `json:"login,omitempty"` // 0.8.5: seconds one sign-in lasts (0: until Exp)
	Hash    string `json:"hash"`            // sha256 of the secret
	Cert    string `json:"cert"`            // the delegation certificate
	Sealed  string `json:"sealed"`          // the delegated private key, sealed with the secret
}

func sqHash(id, secret string) string {
	h := sha256.Sum256([]byte("signinqr|" + id + "|" + secret))
	return hex.EncodeToString(h[:])
}
func sqKey(id, secret string) []byte {
	h := sha256.Sum256([]byte("signinqr-key|" + id + "|" + secret))
	return h[:]
}

func (a *App) hSigninQRMake(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		User  string
		Label string
		Days  int
		// 0.7.8: shorter codes (10 minutes to 8 hours); Days is used when this is 0
		Minutes int
		// LoginMinutes (0.8.5): how long each sign-in made with the code lasts, counted from
		// the scan; the person is signed out then. 0: until the code expires (as before).
		LoginMinutes int
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Days <= 0 || in.Days > 365 {
		in.Days = 30
	}
	a.mu.Lock()
	u := a.userRec(strings.ToLower(strings.TrimSpace(in.User)))
	ok := mayVouch(c.U)
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "only the master, a user manager or someone allowed to pair devices can make sign-in codes")
		return
	}
	if c.Sess == nil || c.Sess.Priv == nil {
		fail(w, 400, "sign in again with your password on this device to make sign-in codes")
		return
	}
	if u == nil || u.Status != "active" {
		fail(w, 400, "that account does not exist or is not active")
		return
	}
	if u.Master && !c.U.Master {
		fail(w, 403, "only the master can make a sign-in code for the master account")
		return
	}
	id, secret := "sq-"+randHex(6), randHex(20)
	exp := time.Now().AddDate(0, 0, in.Days)
	valid := strconv.Itoa(in.Days) + " days"
	if in.Minutes > 0 && in.Minutes < 365*24*60 {
		exp = time.Now().Add(time.Duration(in.Minutes) * time.Minute)
		valid = (time.Duration(in.Minutes) * time.Minute).String()
	}
	var login int64
	certExp := exp
	if in.LoginMinutes > 0 && in.LoginMinutes <= 366*24*60 {
		login = int64(in.LoginMinutes) * 60
		certExp = exp.Add(time.Duration(login) * time.Second)
		valid += ", sign-ins last " + (time.Duration(login) * time.Second).String()
	}
	dpriv, cert := newDelegationL(u.Name, c.Name, c.Sess.Priv, certExp, id, login)
	rec := SigninQRRec{User: u.Name, Label: strings.TrimSpace(in.Label), By: c.Name, Created: time.Now().Unix(), Exp: exp.Unix(), Login: login,
		Hash: sqHash(id, secret), Cert: cert, Sealed: base64.StdEncoding.EncodeToString(seal(sqKey(id, secret), dpriv))}
	a.mu.Lock()
	err := a.sput(c, "signinqr", id, rec, false)
	port := a.node.Port
	addrs := []string{}
	for _, n := range localNets() {
		addrs = append(addrs, "https://"+net.JoinHostPort(n.IP, strconv.Itoa(port)))
	}
	addrs = append(addrs, prefixAll("https://", a.publicAddrs())...)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	code := "atsignin:" + id + "." + secret
	links := []string{}
	for _, b := range addrs {
		links = append(links, b+"/#/qrlogin/"+id+"."+secret)
	}
	go a.auditLog(c, "signinqr.make", "sign-in code for "+u.Name+" ("+valid+")", true)
	writeJSON(w, 200, map[string]any{"id": id, "user": u.Name, "code": code, "links": links, "exp": exp.Unix(), "login": login,
		"qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(qrPNG(code, 360))})
}

func prefixAll(p string, l []string) []string {
	out := make([]string, 0, len(l))
	for _, x := range l {
		out = append(out, p+x)
	}
	return out
}

func (a *App) hSigninQRList(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !mayVouch(c.U) {
		fail(w, 403, "not allowed")
		return
	}
	out := []map[string]any{}
	for _, rr := range a.recList("signinqr") {
		if x := decode[SigninQRRec](rr); x != nil && x.User != "" {
			out = append(out, map[string]any{"id": rr.ID, "user": x.User, "label": x.Label, "by": x.By, "created": x.Created, "exp": x.Exp, "login": x.Login, "expired": time.Now().Unix() > x.Exp})
		}
	}
	writeJSON(w, 200, map[string]any{"codes": out})
}

func (a *App) hSigninQRDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	ok := mayVouch(c.U)
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "not allowed")
		return
	}
	if a.delSigned(w, c, "signinqr", r.URL.Query().Get("id")) {
		go a.auditLog(c, "signinqr.revoke", r.URL.Query().Get("id"), true)
	}
}

// POST /api/login/qr {code}: the sign-in screen read a code (camera, picture or link).
func (a *App) hLoginQR(w http.ResponseWriter, r *http.Request) {
	// Kind "app" (0.8.3): the phone app's sign-in screen read the code. The phone must be
	// paired (X-AT-Device); it gets a token and the delegated key, so it can sign in again
	// on any device of the cluster until the code expires or is revoked.
	var in struct {
		Code, Kind string
		Stay       *bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	devID, devOK := "", false
	if h := r.Header.Get("X-AT-Device"); h != "" {
		a.mu.Lock()
		devID, devOK = a.deviceOK(h)
		a.mu.Unlock()
	}
	if in.Kind == "app" && !devOK {
		fail(w, 401, "this phone is not paired with the cluster (or was removed); pair it again")
		return
	}
	code := strings.TrimSpace(in.Code)
	code = strings.TrimPrefix(code, "atsignin:")
	if i := strings.Index(code, "#/qrlogin/"); i >= 0 {
		code = code[i+len("#/qrlogin/"):]
	}
	id, secret, _ := strings.Cut(code, ".")
	ip := clientIP(r)
	bad := func(msg string) {
		time.Sleep(700 * time.Millisecond) // slows down guessing
		fail(w, 401, msg)
	}
	a.mu.Lock()
	x := decode[SigninQRRec](a.recGet("signinqr", id))
	if x == nil || x.Hash == "" || subtle.ConstantTimeCompare([]byte(x.Hash), []byte(sqHash(id, secret))) != 1 {
		a.mu.Unlock()
		bad("this sign-in code is not known here: it was revoked, or it belongs to another cluster")
		return
	}
	if time.Now().Unix() > x.Exp {
		a.mu.Unlock()
		bad("this sign-in code has expired; ask for a new one")
		return
	}
	if st := a.settings(); !privateIP(ip) && !st.WebInternet && !devOK {
		a.mu.Unlock()
		fail(w, 403, "sign-in from the internet is off for this cluster (Settings › Security)")
		return
	}
	u := a.userRec(x.User)
	if u == nil || u.Status != "active" {
		a.mu.Unlock()
		bad("this account is not active")
		return
	}
	if _, err := a.verifyDelegation(x.Cert, u.Name); err != nil {
		a.mu.Unlock()
		bad(err.Error())
		return
	}
	sb, _ := base64.StdEncoding.DecodeString(x.Sealed)
	dk, err := unseal(sqKey(id, secret), sb)
	if err != nil || len(dk) != ed25519.PrivateKeySize {
		a.mu.Unlock()
		bad("this sign-in code cannot be read")
		return
	}
	// 0.8.5: the sign-in lasts the code's login length from now, whatever the code's expiry
	var until time.Time
	if x.Login > 0 {
		until = time.Now().Add(time.Duration(x.Login) * time.Second)
	}
	if in.Kind == "app" {
		s := a.newSession(u, "app", devID, nil, r)
		s.DPriv, s.DCert = ed25519.PrivateKey(dk), x.Cert
		s.setUntil(until)
		a.mu.Unlock()
		go a.auditLog(&Ctx{Name: strings.ToLower(u.Name), IP: ip, Dev: devID}, "login", "app, sign-in QR code from "+x.By, true)
		writeJSON(w, 200, map[string]any{"ok": true, "user": u.Name, "token": s.Token, "expires": s.Exp.Unix(),
			"keySeed": base64.StdEncoding.EncodeToString(ed25519.PrivateKey(dk).Seed()), "keyCert": x.Cert, "until": unixOr0(until)})
		return
	}
	s := a.newSessionStay(u, "web", "", nil, r, in.Stay == nil || *in.Stay)
	s.DPriv, s.DCert = ed25519.PrivateKey(dk), x.Cert
	s.setUntil(until)
	a.mu.Unlock()
	setCookie(w, s)
	go a.auditLog(&Ctx{Name: strings.ToLower(u.Name), IP: ip}, "login", "sign-in QR code from "+x.By, true)
	writeJSON(w, 200, map[string]any{"ok": true, "user": u.Name, "until": unixOr0(until)})
}

// delegIssued: when the sign-in code behind a delegation certificate was made (0 if not
// known). Caller holds a.mu.
func (a *App) delegIssued(cert string) int64 {
	p, _, _ := strings.Cut(cert, ".")
	pb, err := base64.RawURLEncoding.DecodeString(p)
	var d delegCert
	if err != nil || json.Unmarshal(pb, &d) != nil || d.Q == "" {
		return 0
	}
	if x := decode[SigninQRRec](a.recGet("signinqr", d.Q)); x != nil {
		return x.Created
	}
	return 0
}

// setUntil (0.8.5): the session ends at t for good (renewing never passes it). Zero: no end of
// its own. Caller holds a.mu.
func (s *Session) setUntil(t time.Time) {
	if t.IsZero() {
		return
	}
	s.Until = t
	if s.Exp.After(t) {
		s.Exp = t
	}
}
