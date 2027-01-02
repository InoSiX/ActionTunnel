package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/argon2"
)

// ---------- HTTP helpers ----------

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	b, err := json.Marshal(v)
	if err != nil {
		// a value JSON cannot carry (NaN from a sensor, say) used to give an empty answer
		// with status 200, so apps silently showed nothing (0.6.6)
		logf("cannot encode the answer: %v", err)
		w.WriteHeader(500)
		b, _ = json.Marshal(map[string]string{"error": "this device could not encode its answer: " + err.Error()})
		w.Write(b)
		return
	}
	w.WriteHeader(code)
	w.Write(append(b, '\n'))
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// failUnpaired: the phone's pairing is gone (it was removed, or revoked by a Master
// Recovery). 0.9.2: "unpaired" lets the app offer to pair again instead of only the error.
func failUnpaired(w http.ResponseWriter) {
	writeJSON(w, 401, map[string]any{"unpaired": true,
		"error": "This phone is no longer paired with the cluster: it was removed, or revoked by a Master Recovery. Pair it again (Admin › Devices › Pair a phone on a PC), then sign in."})
}

func okJSON(w http.ResponseWriter) { writeJSON(w, 200, map[string]bool{"ok": true}) }

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, 400, "bad request")
		return false
	}
	return true
}

// ---------- TLS certificate ----------

func (a *App) ensureCert() (tls.Certificate, error) {
	cf, kf := filepath.Join(a.dir, "cert.pem"), filepath.Join(a.dir, "key.pem")
	if c, err := tls.LoadX509KeyPair(cf, kf); err == nil {
		return c, nil
	}
	cp, kp, err := a.newCertPEM()
	if err != nil {
		return tls.Certificate{}, err
	}
	os.WriteFile(cf, cp, 0o644)
	os.WriteFile(kf, kp, 0o600)
	return tls.LoadX509KeyPair(cf, kf)
}

// newCertPEM makes a new key and self-signed certificate for this device.
func (a *App) newCertPEM() ([]byte, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	host, _ := os.Hostname()
	tpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Action Tunnel " + host, Organization: []string{"Action Tunnel"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     []string{"localhost", host},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	if a.node.DDNSDomain != "" {
		tpl.DNSNames = append(tpl.DNSNames, a.node.DDNSDomain)
	}
	for _, i := range localNets() {
		tpl.IPAddresses = append(tpl.IPAddresses, net.ParseIP(i.IP))
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), nil
}

// ---------- passwords, keys, two-factor ----------

// argonSem bounds concurrent Argon2 work (64 MiB each), so sign-in floods cannot exhaust memory.
var argonSem = make(chan struct{}, 2)

var setupFails int

// setupFailed counts wrong setup codes; after ten, a new code is made. Caller holds a.mu.
func (a *App) setupFailed() {
	setupFails++
	if setupFails >= 10 && a.setupCode != "" {
		setupFails = 0
		a.setupCode = randDigits(8)
		os.WriteFile(filepath.Join(a.dir, "setup-code.txt"), []byte(a.setupCode+"\n"), 0o600)
		logf("too many wrong setup codes: a new setup code was made")
	}
}

func hashPw(pw string, salt []byte) string {
	argonSem <- struct{}{}
	defer func() { <-argonSem }()
	return hex.EncodeToString(argon2.IDKey([]byte(pw), salt, 3, 64*1024, 2, 32))
}

func newUserKeys(pw string) (pub, privEnc string, priv ed25519.PrivateKey) {
	pk, sk, _ := ed25519.GenerateKey(rand.Reader)
	return base64.StdEncoding.EncodeToString(pk), base64.StdEncoding.EncodeToString(sealWithPass(pw, sk)), sk
}

func (u *UserRec) checkPw(pw string) bool {
	salt, _ := hex.DecodeString(u.Salt)
	return subtle.ConstantTimeCompare([]byte(hashPw(pw, salt)), []byte(u.Hash)) == 1
}

func (u *UserRec) unlockKey(pw string) ed25519.PrivateKey {
	b, err := base64.StdEncoding.DecodeString(u.PrivEnc)
	if err != nil {
		return nil
	}
	k, err := unsealWithPass(pw, b)
	if err != nil || len(k) != ed25519.PrivateKeySize {
		return nil
	}
	return ed25519.PrivateKey(k)
}

func setPassword(u *UserRec, pw string, oldKey ed25519.PrivateKey) {
	salt := make([]byte, 16)
	rand.Read(salt)
	u.Salt, u.Hash = hex.EncodeToString(salt), hashPw(pw, salt)
	if oldKey != nil {
		u.PrivEnc = base64.StdEncoding.EncodeToString(sealWithPass(pw, oldKey))
	} else {
		u.PubKey, u.PrivEnc, _ = newUserKeys(pw)
	}
}

func totpCode(secret string, t int64) string {
	k, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil {
		return ""
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(t/30))
	m := hmac.New(sha1.New, k)
	m.Write(msg[:])
	h := m.Sum(nil)
	o := h[len(h)-1] & 0xf
	v := (binary.BigEndian.Uint32(h[o:]) & 0x7fffffff) % 1000000
	return fmt.Sprintf("%06d", v)
}

func totpOK(secret, code string) bool {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	now := time.Now().Unix()
	for _, d := range []int64{-30, 0, 30} {
		if subtle.ConstantTimeCompare([]byte(totpCode(secret, now+d)), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

// ---------- sessions and request context ----------

type Session struct {
	Token   string
	User    string
	Kind    string // web, app
	Device  string
	Exp     time.Time
	Priv    ed25519.PrivateKey
	IP      string
	Created time.Time
	Agent   string
	// 0.7.4: a session made from a sign-in link or QR code for another account has no
	// account key. It gets a key of its own, vouched for by the person who made the
	// link (DCert), so every device of the cluster accepts its requests.
	DPriv ed25519.PrivateKey `json:",omitempty"`
	DCert string             `json:",omitempty"`
	// 0.8.3: "Stay signed in". Such a session (and every app session) is renewed while it is
	// used: once less than half of Life is left, it runs for another Life from now.
	Stay     bool          `json:",omitempty"`
	Life     time.Duration `json:",omitempty"`
	LastUsed time.Time     `json:",omitempty"`
	// Epoch (0.8.4): sessions end at a Master Recovery
	Epoch int `json:",omitempty"`
	// Until (0.8.5): a sign-in from a QR code with a login length ends then, renewed or not
	Until time.Time `json:",omitempty"`
	// App (0.9.3): the phone app's version (X-AT-App), shown in "Where you are signed in"
	App string `json:",omitempty"`
}

// stayDays: how long a "Stay signed in" browser session lasts without being used.
const stayDays = 30

// sessID names a session in lists without giving away its token.
func sessID(token string) string {
	h := sha256.Sum256([]byte("session|" + token))
	return hex.EncodeToString(h[:8])
}

type Ctx struct {
	U       *UserRec
	Name    string
	Sess    *Session
	Dev     string
	IP      string
	Proxied bool
	Scope   []string
	// Grant (0.7.6): a transfer grant signed by the device that forwarded the request, which
	// holds the session's key. The device that runs the job has none of its own.
	Grant  string
	Target string
	// Renew (0.8.3): the browser session's expiry moved; the cookie is sent again
	Renew bool
}

type ctxHandler func(http.ResponseWriter, *http.Request, *Ctx)

// grantPaths are the only endpoints a job or schedule grant can call on another node.
var grantPaths = map[string]bool{"GET /api/fs/list": true, "GET /api/fs/read": true, "PUT /api/fs/write": true, "POST /api/fs/op": true,
	"POST /api/power": true, "POST /api/scripts/run": true}

type assertion struct {
	U  string   `json:"u"`
	N  string   `json:"n"`
	E  int64    `json:"e"`
	M  string   `json:"m"`
	P  string   `json:"p"`
	D  string   `json:"d,omitempty"`
	J  string   `json:"j,omitempty"`
	Sc []string `json:"sc,omitempty"`
	Dl string   `json:"dl,omitempty"` // 0.7.4: a delegation: signed by its key, not the account's
	Ep int      `json:"ep,omitempty"` // 0.8.4: the cluster epoch it was made in (not for grants)
}

func signAssertion(key ed25519.PrivateKey, as assertion) string {
	b, _ := json.Marshal(as)
	p := base64.RawURLEncoding.EncodeToString(b)
	return p + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(p)))
}

// verifyAssertion checks the user's signature; caller holds a.mu.
func (a *App) verifyAssertion(tok, method, path string) (*assertion, *UserRec, error) {
	i := strings.IndexByte(tok, '.')
	if i < 0 {
		return nil, nil, errors.New("bad assertion")
	}
	pb, err1 := base64.RawURLEncoding.DecodeString(tok[:i])
	sig, err2 := base64.RawURLEncoding.DecodeString(tok[i+1:])
	var as assertion
	if err1 != nil || err2 != nil || json.Unmarshal(pb, &as) != nil {
		return nil, nil, errors.New("bad assertion")
	}
	u := a.userRec(as.U)
	if u == nil || u.Status != "active" {
		return nil, nil, errors.New("unknown or disabled user")
	}
	pk, _ := base64.StdEncoding.DecodeString(u.PubKey)
	if as.Dl != "" {
		// 0.7.6: a delegated key (a sign-in link's session) may make transfer grants too; they
		// stop working with the delegation, which is checked on every use
		dk, err := a.verifyDelegation(as.Dl, u.Name)
		if err != nil {
			return nil, nil, err
		}
		pk = dk
	}
	if len(pk) != ed25519.PublicKeySize || !ed25519.Verify(pk, []byte(tok[:i]), sig) {
		return nil, nil, errors.New("assertion signature does not match the user")
	}
	if time.Now().Unix() > as.E {
		return nil, nil, errors.New("assertion expired")
	}
	if as.N != "*" && as.N != a.node.NodeID {
		return nil, nil, errors.New("assertion is for another node")
	}
	if as.M != "*" && as.Ep != a.node.Epoch {
		return nil, nil, errors.New("signed before a Master Recovery; sign in again")
	}
	if as.M != "*" && (as.M != method || as.P != path) {
		return nil, nil, errors.New("assertion does not cover this request")
	}
	if as.M == "*" {
		// a long-lived grant: it must be scoped and still belong to a live job, schedule,
		// saved job or connector rule; and it opens only the endpoints jobs need
		if len(as.Sc) == 0 {
			return nil, nil, errors.New("unscoped grant")
		}
		if kind, id, ok := strings.Cut(as.J, ":"); ok && a.recGet(kind, id) == nil {
			return nil, nil, errors.New("the schedule, saved job or rule behind this grant was removed")
		} else if !ok && as.J != "job" {
			return nil, nil, errors.New("unbound grant")
		}
		if path != "*" && !grantPaths[method+" "+path] {
			return nil, nil, errors.New("this grant does not open " + path)
		}
	}
	return &as, u, nil
}

func (a *App) deviceOK(hdr string) (string, bool) {
	id, sec, ok := strings.Cut(hdr, ":")
	if !ok {
		return "", false
	}
	d := decode[DeviceRec](a.recGet("device", id))
	if a.devRevoked(id, d) || (d.Expires > 0 && time.Now().Unix() > d.Expires) {
		return "", false
	}
	h := sha256.Sum256([]byte(sec))
	return id, subtle.ConstantTimeCompare([]byte(hex.EncodeToString(h[:])), []byte(d.SecretHash)) == 1
}

// api authenticates the caller, routes node-scoped calls to their node, and checks the permission.
func (a *App) api(perm string, nodeScoped bool, h ctxHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, code, msg := a.authenticate(r)
		if c == nil {
			fail(w, code, msg)
			return
		}
		if c.Renew && c.Sess != nil {
			setCookie(w, c.Sess) // 0.8.3: "Stay signed in" moves the cookie's expiry along
		}
		// phones on the overview (0.6.3): when each was last heard from, and its app version
		if c.Dev != "" && !c.Proxied {
			phoneSeen.Store(c.Dev, phoneInfo{At: time.Now().Unix(), App: r.Header.Get("X-AT-App"), IP: c.IP, Via: a.node.NodeID})
			if hw := hwID(r.Header.Get("X-AT-HW")); hw != "" {
				go a.noteInstall(c, hw, hwID(r.Header.Get("X-AT-Phone")))
			}
		}
		if err := featureGate(c, r); err != nil {
			fail(w, 403, err.Error())
			return
		}
		if nodeScoped {
			t := r.Header.Get("X-AT-Node")
			if t == "" {
				t = r.URL.Query().Get("node")
			}
			if t != "" && t != a.node.NodeID {
				if c.Proxied {
					fail(w, 400, "already forwarded")
					return
				}
				if r.URL.Path == "/api/tunnel" {
					a.hTunnelRelay(w, r, c, t)
					return
				}
				// 0.9.1: a sleeping device's disks, from the saved measurement
				if r.URL.Path == "/api/disk/usage" {
					a.mu.Lock()
					off := !a.isOnline(t)
					a.mu.Unlock()
					if off {
						a.diskUsageStored(w, r, c, t)
						return
					}
				}
				a.proxy(w, r, c, t)
				return
			}
		}
		a.mu.Lock()
		allowed := perm == "" || c.U.can(perm, a.node.NodeID)
		a.mu.Unlock()
		if !allowed {
			fail(w, 403, "your account does not have permission for this ("+perm+")")
			return
		}
		w.Header().Set("X-AT-Responder", a.node.NodeID)
		h(w, r, c)
	}
}

func (a *App) authenticate(r *http.Request) (*Ctx, int, string) {
	if !a.inSite() {
		return nil, 409, "this device is not set up yet"
	}
	ip := clientIP(r)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lockedLocked() != nil { // 0.8.5: nobody is signed in during a Lockdown
		return nil, 423, lockMsg
	}
	// 1. forwarded from another node, carrying the user's signed assertion
	if from := r.Header.Get("X-AT-From"); from != "" {
		if !a.peerOK(from, r) {
			return nil, 401, "node authentication failed"
		}
		if !a.peerEpochOK(r) {
			return nil, 409, errBehindRecovery
		}
		as, u, err := a.verifyAssertion(r.Header.Get("X-AT-Assert"), r.Method, r.URL.Path)
		if err != nil {
			return nil, 401, err.Error()
		}
		return &Ctx{U: u, Name: as.U, Dev: as.D, IP: r.Header.Get("X-AT-Client"), Proxied: true, Scope: as.Sc, Grant: r.Header.Get("X-AT-Grant")}, 0, ""
	}
	var s *Session
	if b := r.Header.Get("Authorization"); strings.HasPrefix(b, "Bearer ") {
		s = a.sessions[strings.TrimPrefix(b, "Bearer ")]
		// 0.8.3: a phone signed in with a sign-in QR code ends with the code, as a browser does
		if s != nil && s.DCert != "" && s.Priv == nil {
			if _, err := a.verifyDelegation(s.DCert, s.User); err != nil {
				a.noteSessionEnd(s, err.Error())
				delete(a.sessions, s.Token)
				a.sessionsChanged()
				return nil, 401, err.Error()
			}
		}
		if s != nil && s.Kind == "app" {
			if dv := decode[DeviceRec](a.recGet("device", s.Device)); a.devRevoked(s.Device, dv) {
				a.noteSessionEnd(s, "this device has been removed from the cluster")
				delete(a.sessions, s.Token)
				a.sessionsChanged()
				return nil, 401, "this device has been removed from the cluster"
			}
		}
	} else if ck, err := r.Cookie("at_session"); err == nil {
		s = a.sessions[ck.Value]
		// 0.7.4: a session from a sign-in code ends when the code is revoked or expires
		if s != nil && s.DCert != "" && s.Priv == nil {
			if _, err := a.verifyDelegation(s.DCert, s.User); err != nil {
				a.noteSessionEnd(s, err.Error())
				delete(a.sessions, s.Token)
				a.sessionsChanged()
				return nil, 401, err.Error()
			}
		}
		if s != nil && r.Method != http.MethodGet && r.Header.Get("X-AT") != "1" {
			return nil, 403, "missing request header"
		}
		// a paired phone's own session (its full interface inside the app, 0.7.2) works from
		// anywhere, as it does for the app's own calls; a browser session needs the setting
		if s != nil && s.Kind == "app" {
			if dv := decode[DeviceRec](a.recGet("device", s.Device)); a.devRevoked(s.Device, dv) {
				a.noteSessionEnd(s, "this device has been removed from the cluster")
				delete(a.sessions, s.Token)
				a.sessionsChanged()
				return nil, 401, "this device has been removed from the cluster"
			}
		} else if s != nil && !privateIP(ip) && !a.settings().WebInternet {
			return nil, 403, "the web interface is not enabled for internet access"
		}
	}
	if s == nil {
		a.noteUnknownSession(r, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ip)
	}
	if s == nil || time.Now().After(s.Exp) {
		if s != nil {
			why := "its time ran out"
			if !s.Until.IsZero() && !time.Now().Before(s.Until) {
				why = "the sign-in time set on the QR code ended"
			}
			a.noteSessionEnd(s, why)
			delete(a.sessions, s.Token)
			a.sessionsChanged()
			if !s.Until.IsZero() && !time.Now().Before(s.Until) {
				return nil, 401, "the sign-in time set on the QR code has ended; you were signed out"
			}
		}
		return nil, 401, "sign in first"
	}
	if s.Epoch != a.node.Epoch {
		a.noteSessionEnd(s, "the cluster was recovered with its recovery key; sign in again")
		delete(a.sessions, s.Token)
		a.sessionsChanged()
		return nil, 401, "the cluster was recovered with its recovery key; sign in again"
	}
	u := a.userRec(s.User)
	if u == nil || u.Status != "active" {
		a.noteSessionEnd(s, "your account is disabled")
		delete(a.sessions, s.Token)
		a.sessionsChanged()
		return nil, 401, "your account is disabled"
	}
	if s.Kind == pagesKind {
		return nil, 403, "this sign-in is for web pages under a name only"
	}
	if s.Kind == portableKind && !portableAllowed(r) {
		return nil, 403, "this sign-in is for remote screens only"
	}
	now := time.Now()
	s.LastUsed = now
	if v := r.Header.Get("X-AT-App"); v != "" && s.Kind == "app" && v != s.App && len(v) <= 40 {
		s.App = v
	}
	renew := false
	if s.Stay && s.Life > 0 && s.Exp.Sub(now) < s.Life/2 && (s.Until.IsZero() || s.Exp.Before(s.Until)) {
		s.Exp, renew = now.Add(s.Life), true
		if !s.Until.IsZero() && s.Exp.After(s.Until) {
			s.Exp = s.Until
		}
		a.sessionsChanged()
	}
	return &Ctx{U: u, Name: strings.ToLower(u.Name), Sess: s, Dev: s.Device, IP: ip, Renew: renew && s.Kind == "web"}, 0, ""
}

func (a *App) peer(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		from := r.Header.Get("X-AT-From")
		a.mu.Lock()
		ok := a.peerOK(from, r)
		// 0.8.4: a device that missed a Master Recovery may only sync (and so learn of it)
		if ok && !a.peerEpochOK(r) && r.URL.Path != "/api/peer/sync" && r.URL.Path != "/api/peer/sync2" {
			a.mu.Unlock()
			fail(w, 409, errBehindRecovery)
			return
		}
		// 0.8.5: during a Lockdown devices only sync (a stolen one must not act for anyone)
		if ok && !lockPeerPaths[r.URL.Path] && a.lockedLocked() != nil {
			a.mu.Unlock()
			fail(w, 423, lockMsg)
			return
		}
		if ok {
			a.guard().markGood(clientIP(r)) // 0.9.9: a device of the cluster keeps normal limits in an attack
			a.online[from] = time.Now()
			// learn where it answers from, so this node can reach it too
			if n := decode[NodeRec](a.recGet("node", from)); n != nil && a.addrs[from] == "" && n.Port > 0 {
				if cip := clientIP(r); shouldCachePeerIP(cip, n) {
					a.addrs[from] = net.JoinHostPort(cip, strconv.Itoa(n.Port))
				}
			}
		} else if r.URL.Path == "/api/peer/sync" || r.URL.Path == "/api/peer/sync2" {
			t := a.db.Recs[rkey("node", from)]
			revoked := a.nodeRevoked(from)
			if revoked || t != nil && t.Del {
				a.noteKnockLocked(from, r)
			}
			switch {
			case r.URL.Path != "/api/peer/sync": // the caller goes on to /api/peer/sync
			case revoked:
				// 0.8.4: one revoked by a Master Recovery gets the recovery orders, which it
				// checks with the recovery key it already has. However old its site key is (it
				// may have missed any number of rotations), so it can lock itself: the orders
				// hold public keys, hashes and names, and only its random ID asks for them.
				recs := a.recoveryRecs()
				if t != nil && t.Del && a.macOKAny(from, r.Header.Get("X-AT-TS"), r.Header.Get("X-AT-MAC"), r.Method, r.URL.Path) >= 0 {
					recs = append(recs, t)
				}
				a.mu.Unlock()
				w.Header().Set(refusedHeader, "revoked")
				writeJSON(w, 200, map[string]any{"recs": recs})
				return
			case t != nil && t.Del && a.macOKAny(from, r.Header.Get("X-AT-TS"), r.Header.Get("X-AT-MAC"), r.Method, r.URL.Path) >= 0:
				// a removed node may still sync once: it receives only its own removal, and leaves
				a.mu.Unlock()
				w.Header().Set(refusedHeader, "removed")
				writeJSON(w, 200, map[string]any{"recs": []*Record{t}})
				return
			}
		}
		a.mu.Unlock()
		if !ok {
			a.mu.Lock()
			w.Header().Set(refusedHeader, a.refusalFor(from))
			a.mu.Unlock()
			fail(w, 401, "node authentication failed")
			return
		}
		h(w, r)
	}
}

// shouldCachePeerIP avoids caching the router's NAT-loopback gateway IP as a peer's
// direct address when a LAN peer connects through the router's public IP.
func shouldCachePeerIP(cip string, n *NodeRec) bool {
	if cip == "" || cip == "0.0.0.0" { // 0.0.0.0: a stream of the away link (awaylink.go)
		return false
	}
	if gw := cachedGatewayIP(); gw != "" && cip == gw {
		return false
	}
	if ip := net.ParseIP(cip); ip != nil && ip.IsPrivate() && len(n.Nets) > 0 {
		for _, x := range n.Nets {
			if x.IP == cip {
				return true
			}
		}
		// If the peer already advertises a LAN IP on the same subnet as cip, cip is
		// almost certainly a router/NAT-loopback address rather than the peer itself.
		for _, x := range n.Nets {
			if sameSubnet(ifInfo{IP: cip, Mask: x.Mask}, x) {
				return false
			}
		}
	}
	return true
}

func (a *App) newSession(u *UserRec, kind, dev string, key ed25519.PrivateKey, r *http.Request) *Session {
	return a.newSessionStay(u, kind, dev, key, r, true)
}

// newSessionStay (0.8.3): a browser that asked to stay signed in keeps its session for
// stayDays after it was last used; otherwise the session lasts the site's session time (at
// most 14 days) and its cookie ends when the browser closes. App sessions always renew
// while used. Caller holds a.mu.
func (a *App) newSessionStay(u *UserRec, kind, dev string, key ed25519.PrivateKey, r *http.Request, stay bool) *Session {
	life := time.Duration(a.settings().SessionHours) * time.Hour
	if kind == "web" {
		if stay {
			life = stayDays * 24 * time.Hour
		} else if life > 14*24*time.Hour {
			life = 14 * 24 * time.Hour
		}
	} else if kind == pagesKind {
		stay, life = false, min(life, 14*24*time.Hour)
	} else if kind == portableKind {
		stay, life = false, min(life, portableLife)
	} else {
		stay = true
	}
	now := time.Now()
	s := &Session{Token: randHex(32), User: strings.ToLower(u.Name), Kind: kind, Device: dev, Exp: now.Add(life),
		Priv: key, IP: clientIP(r), Created: now, LastUsed: now, Agent: r.UserAgent(), Stay: stay, Life: life, Epoch: a.node.Epoch}
	if kind == "app" && dev != "" {
		// 0.9.3: a phone app holds one session at a time. Signing in again (after an update,
		// a restart, or coming back from another device of the cluster) replaces the one it
		// had here, and the ones it left on other devices go too, so "Where you are signed
		// in" lists the phone once instead of once per sign-in.
		if v := r.Header.Get("X-AT-App"); len(v) <= 40 {
			s.App = v
		}
		a.endPhoneSessionsLocked(s.User, dev, "", "replaced by a newer sign-in from this phone on "+a.node.Name)
		go a.endPeerPhoneSessions(s.User, dev)
	}
	a.sessions[s.Token] = s
	a.sessionsChanged()
	return s
}

func setCookie(w http.ResponseWriter, s *Session) {
	ck := &http.Cookie{Name: "at_session", Value: s.Token, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode}
	if s.Stay {
		ck.Expires = s.Exp // otherwise a browser-session cookie: closing the browser signs out
	}
	http.SetCookie(w, ck)
}

// ---------- open endpoints ----------

func (a *App) hStatus(w http.ResponseWriter, r *http.Request) {
	c, _, _ := a.authenticate(r)
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]any{"setup": !a.inSite(), "loggedIn": c != nil, "port": a.node.Port, "local": trustedLocal(r), "name": a.node.Name, "node": a.node.NodeID, "kind": a.node.Kind,
		"site": a.node.SiteName, "siteId": a.node.SiteID, "version": version, "os": osName(), "fp": a.certFP,
		"dsm": strings.HasPrefix(r.Header.Get("X-AT-Forwarded"), "dsm"), "nas": isDSM()}
	if f := a.node.Former; f != nil && !a.inSite() {
		out["former"] = map[string]any{"site": f.SiteName, "rejoin": a.rejoin.view(), "why": f.Why, "by": f.By, "at": f.At}
	}
	if _, _, _, cut := a.strand.stranded(); cut && a.inSite() {
		out["cutOff"] = true // the app says so before anyone signs in
	}
	if l := a.lockStatusLocked(); l != nil { // 0.8.5
		out["lockdown"] = l
	}
	if p := a.cardPendingLocked(); len(p) > 0 {
		out["cardRequests"] = p
	}
	if c != nil {
		out["user"] = c.U.Name
	}
	writeJSON(w, 200, out)
}

// hJoin lets an unpaired node accept a site bundle from a node already in the site.
// The bundle is sealed with this node's setup code, so only someone who can see
// this PC's screen can add it.
func (a *App) hJoin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Sealed string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	if a.inSite() || a.setupCode == "" {
		a.mu.Unlock()
		fail(w, 409, "this device is already in a cluster")
		return
	}
	code := a.setupCode
	a.mu.Unlock()
	raw, _ := base64.StdEncoding.DecodeString(in.Sealed)
	pl, err := unsealWithPass(code, raw)
	if err != nil {
		a.mu.Lock()
		a.setupFailed()
		a.mu.Unlock()
		fail(w, 403, "wrong setup code")
		return
	}
	var b struct {
		SiteID, SiteName, SiteRoot string
		SiteKey                    []byte
		Recs                       []*Record
		From                       string
	}
	if json.Unmarshal(pl, &b) != nil || len(b.SiteKey) != 32 {
		fail(w, 400, "bad bundle")
		return
	}
	a.mu.Lock()
	a.node.SiteID, a.node.SiteName, a.node.SiteRoot, a.node.SiteKey, a.node.Epoch = b.SiteID, b.SiteName, b.SiteRoot, b.SiteKey, 0
	a.merge(b.Recs) // with the recovery chain first, so a recovered cluster's records check out
	a.publishSelfLocked()
	a.saveNode()
	a.setupCode = ""
	a.mu.Unlock()
	os.Remove(filepath.Join(a.dir, "setup-code.txt"))
	logf("joined cluster %s", b.SiteName)
	select {
	case a.syncNow <- struct{}{}:
	default:
	}
	a.mu.Lock()
	var rec json.RawMessage
	if rr := a.recGet("node", a.node.NodeID); rr != nil {
		rec = rr.Data
	}
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "node": a.node.NodeID, "name": a.node.Name, "fp": a.certFP, "record": rec})
}

// hNodeAdopt adds an unpaired node (found by discovery or typed by address) to the site.
func (a *App) hNodeAdopt(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Address, Code string }
	if !readJSON(w, r, &in) {
		return
	}
	addr := strings.TrimSpace(in.Address)
	a.mu.Lock()
	if b, ok := a.beacons[addr]; ok && len(b.Nets) > 0 {
		addr = net.JoinHostPort(b.from, strconv.Itoa(b.Port))
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, strconv.Itoa(defaultPort))
	}
	// only what the new device needs to sign people in and reach the others;
	// everything else (storage passwords, schedules, grants) arrives by normal sync
	recs := []*Record{}
	for _, rr := range a.db.Recs {
		if bundleKind(rr.Kind) {
			recs = append(recs, rr)
		}
	}
	bundle, _ := json.Marshal(map[string]any{"SiteID": a.node.SiteID, "SiteName": a.node.SiteName, "SiteRoot": a.node.SiteRoot, "SiteKey": a.node.SiteKey, "Recs": recs, "From": a.node.NodeID})
	a.mu.Unlock()
	sealed := base64.StdEncoding.EncodeToString(sealWithPass(strings.ReplaceAll(strings.TrimSpace(in.Code), "-", ""), bundle))
	body, _ := json.Marshal(map[string]string{"sealed": sealed})
	req, err := http.NewRequest("POST", "https://"+addr+"/api/join", bytes.NewReader(body))
	if err != nil {
		fail(w, 400, "invalid address "+addr+": "+err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := insecureClient(20 * time.Second).Do(req)
	if err != nil {
		fail(w, 502, "cannot reach "+addr+": "+err.Error())
		return
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 {
		fail(w, resp.StatusCode, fmt.Sprint(out["error"]))
		return
	}
	// create its node record here, so this site accepts it as a peer right away
	if id, _ := out["node"].(string); id != "" {
		fp, _ := out["fp"].(string)
		name, _ := out["name"].(string)
		nr := NodeRec{Name: name, CertFP: fp, Kind: "node", Wake: "unknown"}
		if raw, err := json.Marshal(out["record"]); err == nil {
			var full NodeRec
			if json.Unmarshal(raw, &full) == nil && full.CertFP == fp && fp != "" {
				nr = full // the joiner's own record: addresses, MACs, folders
			}
		}
		a.mu.Lock()
		if a.recGet("node", id) == nil {
			a.recPut("node", id, nr, false, "", nil)
		}
		a.addrs[id] = addr
		a.online[id] = time.Now()
		a.removeStaleTwinsLocked(c, id) // the same PC set up again: its old entry goes
		a.mu.Unlock()
	}
	a.auditLog(c, "node.add", fmt.Sprint(out["name"]), true)
	writeJSON(w, 200, out)
}

// failBlockedLocked reports whether ip is currently locked out. Caller holds a.mu.
func (a *App) failBlockedLocked(ip string) bool {
	f := a.fails[ip]
	return f != nil && time.Now().Before(f.until)
}

// recordFailLocked counts a failed attempt for ip and returns true when it trips a lockout.
// Caller holds a.mu.
func (a *App) recordFailLocked(ip string, limit int, dur time.Duration) bool {
	if a.fails == nil {
		a.fails = map[string]*failRec{}
	}
	if limit <= 0 {
		limit = 5
	}
	f := a.fails[ip]
	if f == nil {
		f = &failRec{}
		a.fails[ip] = f
	}
	f.last = time.Now()
	if f.n++; f.n >= limit {
		f.n, f.until = 0, time.Now().Add(dur)
		return true
	}
	return false
}

func (a *App) hLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		User, Password, Totp, Kind string
		Stay                       *bool // 0.8.3: "Stay signed in" (on unless turned off)
	}
	if !readJSON(w, r, &in) {
		return
	}
	// the pages' own sign-in (fdsignin.go) is the only way to a pages session
	pages := r.Context().Value(pagesLoginKey{}) != nil
	if pages {
		in.Kind = pagesKind
	} else if in.Kind == pagesKind {
		in.Kind = ""
	}
	ip := clientIP(r)
	devHdr := r.Header.Get("X-AT-Device")
	a.mu.Lock()
	st := a.settings()
	if f := a.fails[ip]; f != nil && time.Now().Before(f.until) {
		a.mu.Unlock()
		fail(w, 429, "too many attempts; wait five minutes")
		return
	}
	devID, devOK := "", false
	if devHdr != "" {
		devID, devOK = a.deviceOK(devHdr)
	}
	if in.Kind == "app" && !devOK {
		a.mu.Unlock()
		failUnpaired(w)
		return
	}
	if !devOK && a.webBlockLocked(w, ip) {
		a.mu.Unlock()
		return
	}
	if !privateIP(ip) && !devOK && !st.WebInternet && !pages {
		a.mu.Unlock()
		fail(w, 403, "sign-in from the internet needs a paired device")
		return
	}
	u := a.userRec(in.User)
	a.mu.Unlock()
	ok := u != nil && u.checkPw(in.Password)
	if ok && u.Status == "pending" {
		fail(w, 403, "your account is waiting for approval by the master")
		return
	}
	if ok && u.Status != "active" {
		fail(w, 403, "this account is disabled")
		return
	}
	// the portable Remote Desktop tool is only for accounts with two-factor sign-in
	if ok && in.Kind == portableKind && u.TOTP == "" {
		fail(w, 403, "turn on two-factor sign-in for this account first (Settings › You), then sign in here again")
		return
	}
	if ok && u.TOTP != "" {
		if in.Totp == "" {
			writeJSON(w, 401, map[string]any{"error": "enter the six-digit code from your authenticator app", "totp": true})
			return
		}
		ok = totpOK(u.TOTP, in.Totp)
	}
	var key ed25519.PrivateKey
	if ok {
		key = u.unlockKey(in.Password) // Argon2 work, done outside the lock
	}
	a.mu.Lock()
	if !ok {
		if a.recordFailLocked(ip, st.LockoutN, 5*time.Minute) {
			go a.raise("login_failed", "", "Repeated failed sign-ins", fmt.Sprintf("Sign-in was locked for five minutes for %s after %d wrong attempts (user %q) on %s.", ip, st.LockoutN, in.User, a.node.Name), "warning")
		}
		if !devOK {
			a.noteWebFailLocked(ip, in.User, "sign-ins")
		}
		a.mu.Unlock()
		time.Sleep(500 * time.Millisecond)
		go a.auditLog(&Ctx{Name: trimLower(in.User), IP: ip, Dev: devID}, "login", "failed", false)
		fail(w, 401, "wrong user name or password")
		return
	}
	delete(a.fails, ip)
	delete(a.webFails, ip)
	kind := "web"
	stay := in.Stay == nil || *in.Stay
	switch in.Kind {
	case "app":
		kind = "app"
	case portableKind:
		kind, stay = portableKind, false
	case pagesKind:
		kind, stay = pagesKind, false
	}
	s := a.newSessionStay(u, kind, devID, key, r, stay)
	if kind == "app" {
		a.signedInAgain(devID, u.Name, key)
		if why := r.Header.Get("X-AT-Signout"); why != "" {
			a.auditLog(&Ctx{Name: strings.ToLower(u.Name), IP: ip, Dev: devID}, "session.signout", "phone had shown the sign-in screen: "+why[:min(len(why), 300)], true)
		}
	}
	a.mu.Unlock()
	if kind == pagesKind {
		http.SetCookie(w, &http.Cookie{Name: pagesCookie, Value: s.Token, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	} else if kind != "app" {
		setCookie(w, s)
	}
	go a.auditLog(&Ctx{Name: strings.ToLower(u.Name), IP: ip, Dev: devID}, "login", kind, true)
	if a.node.NotifyConn {
		a.helper.add(HelperCmd{Type: "toast", Text: u.Name + " signed in from " + ip})
	}
	out := map[string]any{"ok": true, "token": s.Token, "expires": s.Exp.Unix()}
	if kind == pagesKind {
		delete(out, "token") // the cookie is all the pages need
	}
	if kind == portableKind {
		out["portable"] = true // the tool refuses an answer without it (an older version)
	}
	if kind == "app" && key != nil {
		// a paired phone keeps the account key (in its hardware-backed store) so it can
		// sign in on any device of the site when this one is asleep or unreachable
		out["keySeed"] = base64.StdEncoding.EncodeToString(key.Seed())
	}
	writeJSON(w, 200, out)
}

// hLoginDevice: a paired phone signs in on this device with the account key it got
// at its last password sign-in. The phone must not be removed and the account must be
// active; the key must match the account's public key.
func (a *App) hLoginDevice(w http.ResponseWriter, r *http.Request) {
	// Cert (0.8.3): the phone signed in with a sign-in QR code; Seed is then the delegated
	// key that code gave it, and Cert the certificate for that key
	// Until (0.8.5): when the phone's QR sign-in ends (what /api/login/qr told it)
	var in struct {
		User, Seed, Cert string
		Until            int64
	}
	if !readJSON(w, r, &in) {
		return
	}
	ip := clientIP(r)
	a.mu.Lock()
	defer a.mu.Unlock()
	if f := a.fails[ip]; f != nil && time.Now().Before(f.until) {
		fail(w, 429, "too many attempts; wait five minutes")
		return
	}
	devID, devOK := a.deviceOK(r.Header.Get("X-AT-Device"))
	u := a.userRec(in.User)
	seed, _ := base64.StdEncoding.DecodeString(in.Seed)
	ok := devOK && u != nil && len(seed) == ed25519.SeedSize
	var key ed25519.PrivateKey
	deleg := false
	if ok && in.Cert != "" {
		key = ed25519.NewKeyFromSeed(seed)
		pk, err := a.verifyDelegation(in.Cert, u.Name)
		if err != nil {
			a.noteLoginRefused(in.User, devID, ip, err.Error())
			fail(w, 401, err.Error()+"; sign in again")
			return
		}
		ok, deleg = subtle.ConstantTimeCompare(pk, key.Public().(ed25519.PublicKey)) == 1, true
	} else if ok {
		key = ed25519.NewKeyFromSeed(seed)
		pk, _ := base64.StdEncoding.DecodeString(u.PubKey)
		ok = subtle.ConstantTimeCompare(pk, key.Public().(ed25519.PublicKey)) == 1
	}
	if !ok {
		a.recordFailLocked(ip, 5, 5*time.Minute)
		why := "the saved key no longer matches the account"
		if !devOK {
			why = "this phone is not paired here"
		}
		a.noteLoginRefused(in.User, devID, ip, why)
		fail(w, 401, "sign in with your password again")
		return
	}
	if u.Status != "active" {
		a.noteLoginRefused(in.User, devID, ip, "the account is disabled")
		fail(w, 403, "this account is disabled")
		return
	}
	// 0.8.3: signed out from "Where you are signed in": the saved key no longer signs in,
	// unless it comes from a sign-in QR code made after the sign-out
	d := decode[DeviceRec](a.recGet("device", devID))
	if d != nil && d.SignedOut > 0 {
		if !deleg || a.delegIssued(in.Cert) <= d.SignedOut {
			a.noteLoginRefused(in.User, devID, ip, "this phone was signed out from Where you are signed in")
			fail(w, 401, "this phone was signed out; sign in again")
			return
		}
	}
	delete(a.fails, ip)
	now := time.Now()
	var s *Session
	if deleg {
		// the client keeps its own end; never later than the latest end the signed
		// certificate allows (the code's expiry plus the login length)
		until := in.Until
		if e := delegCertEnd(in.Cert); e > 0 && (until == 0 || until > e) {
			until = e
		}
		if until > 0 && !now.Before(time.Unix(until, 0)) {
			a.noteLoginRefused(in.User, devID, ip, "the sign-in time set on the QR code ended")
			fail(w, 401, "the sign-in time set on the QR code has ended; sign in again")
			return
		}
		s = a.newSession(u, "app", devID, nil, r)
		s.DPriv, s.DCert = key, in.Cert
		if until > 0 {
			s.setUntil(time.Unix(until, 0))
		}
	} else {
		s = a.newSession(u, "app", devID, key, r)
	}
	go a.auditLog(&Ctx{Name: strings.ToLower(u.Name), IP: ip, Dev: devID}, "login", "app (device key)", true)
	writeJSON(w, 200, map[string]any{"ok": true, "token": s.Token, "expires": s.Exp.Unix()})
}

func (a *App) hLogout(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if ck, err := r.Cookie("at_session"); err == nil {
		if s := a.sessions[ck.Value]; s != nil {
			a.noteSessionEnd(s, "signed out from the browser itself")
		}
		delete(a.sessions, ck.Value)
	}
	if b := r.Header.Get("Authorization"); strings.HasPrefix(b, "Bearer ") {
		if s := a.sessions[strings.TrimPrefix(b, "Bearer ")]; s != nil {
			a.noteSessionEnd(s, "signed out from the app itself")
		}
		delete(a.sessions, strings.TrimPrefix(b, "Bearer "))
	}
	a.sessionsChanged()
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "at_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	okJSON(w)
}

// hAccountRequest: 0.9.2 removed asking for an account from the sign-in page, because an
// open form invites spam and told strangers which user names exist. New people join with an
// invite or a sign-in QR code, or an administrator creates the account. The route stays so
// older apps get a clear answer instead of a 404.
func (a *App) hAccountRequest(w http.ResponseWriter, r *http.Request) {
	fail(w, 410, "account requests are turned off; ask an administrator for an invite or a sign-in QR code")
}

// ---------- pairing a phone ----------

type pairCode struct {
	Exp  time.Time
	User string
	Priv ed25519.PrivateKey // signs the new device record on behalf of the user who made the code
}

var pairFails int // wrong pairing codes since the last code was issued

func (a *App) pairPayload(code string) map[string]any {
	addrs := []string{}
	for _, n := range localNets() {
		addrs = append(addrs, net.JoinHostPort(n.IP, strconv.Itoa(a.node.Port)))
	}
	pub := a.publicAddrs()
	return map[string]any{"v": 2, "site": a.node.SiteID, "siteName": a.node.SiteName, "node": a.node.NodeID, "name": a.node.Name,
		"addrs": addrs, "pub": pub, "fp": a.certFP, "code": code}
}

// pairText is the compact QR content: AT1|code|fingerprint (base64url)|addresses.
// Short content gives a QR code with large squares, easy to scan from a tablet or a
// small screen. Public addresses (dynamic DNS, public IP) come first when known.
func pairText(p map[string]any) string {
	fpHex, _ := p["fp"].(string)
	fp, _ := hex.DecodeString(fpHex)
	addrs := append(append([]string{}, p["pub"].([]string)...), p["addrs"].([]string)...)
	return "AT1|" + p["code"].(string) + "|" + base64.RawURLEncoding.EncodeToString(fp) + "|" + strings.Join(addrs, ",")
}

func qrPNG(text string, size int) []byte {
	png, _ := qrcode.Encode(text, qrcode.Low, size)
	return png
}

func (a *App) hPairCode(w http.ResponseWriter, r *http.Request, c *Ctx) {
	code := randDigits(8)
	a.mu.Lock()
	for k, v := range a.pairs {
		if time.Now().After(v.Exp) {
			delete(a.pairs, k)
		}
	}
	if c.Sess == nil || c.Sess.Priv == nil {
		a.mu.Unlock()
		fail(w, 400, "sign in again on this device to pair a phone")
		return
	}
	pairFails = 0
	a.pairs[code] = pairCode{Exp: time.Now().Add(10 * time.Minute), User: c.Name, Priv: c.Sess.Priv}
	p := a.pairPayload(code)
	a.mu.Unlock()
	txt := pairText(p)
	writeJSON(w, 200, map[string]any{"code": code, "payload": p, "text": txt, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(qrPNG(txt, 512)), "expires": time.Now().Add(10 * time.Minute).Unix()})
}

func (a *App) hPairQR(w http.ResponseWriter, r *http.Request, c *Ctx) {
	code := r.URL.Query().Get("code")
	a.mu.Lock()
	_, ok := a.pairs[code]
	p := a.pairPayload(code)
	a.mu.Unlock()
	if !ok {
		fail(w, 404, "code expired")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(qrPNG(pairText(p), 1024))
}

func (a *App) hPair(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code, Name, Kind, HW, Phone string
		Test                        bool // 0.9.2: the test build (app.actiontunnel.test)
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	code := strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(in.Code))
	if f := a.fails[clientIP(r)]; f != nil && time.Now().Before(f.until) {
		fail(w, 429, "too many wrong codes; wait ten minutes")
		return
	}
	pc, ok := a.pairs[code]
	if !ok || time.Now().After(pc.Exp) {
		a.recordFailLocked(clientIP(r), 5, 10*time.Minute)
		// many wrong guesses from anywhere: void every open code
		if pairFails++; pairFails >= 20 {
			a.pairs = map[string]pairCode{}
			pairFails = 0
			logf("pairing codes voided after repeated wrong guesses")
		}
		fail(w, 403, "the pairing code is wrong or has expired")
		return
	}
	delete(a.pairs, code)
	id := "d-" + randHex(8)
	secret := randHex(32)
	h := sha256.Sum256([]byte(secret))
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 60 {
		name = "Phone"
	}
	kind := "android"
	if in.Kind == "web" {
		kind = "web"
	}
	rec := DeviceRec{Name: name, Kind: kind, Owner: pc.User, SecretHash: hex.EncodeToString(h[:]), Created: time.Now().Unix()}
	var same []string
	if kind == "android" {
		rec.HW, rec.Phone, rec.Test = hwID(in.HW), hwID(in.Phone), in.Test
		// 0.9.2: the same phone paired again (any app version, any signing key) replaces its
		// old entries; a second phone that happens to have the same name gets "(2)"
		same, rec.Name = a.samePhoneLocked(&rec)
	}
	if err := a.recPut("device", id, rec, false, pc.User, pc.Priv); err != nil {
		fail(w, 400, "the person who made the pairing code must sign in again: "+err.Error())
		return
	}
	for _, old := range same {
		if a.dropDeviceLocked(old, id, pc.User, pc.Priv) == nil {
			logf("removed the old entry %s of phone %q, which was paired again", old, rec.Name)
		}
	}
	go a.auditLog(&Ctx{Name: pc.User, IP: clientIP(r), Dev: id}, "device.pair", name, true)
	writeJSON(w, 200, map[string]any{"device": id, "secret": secret, "site": a.node.SiteID, "siteName": a.node.SiteName, "nodes": a.nodeDirectory()})
}

// nodeDirectory lists every node with its addresses and certificate fingerprint,
// so the phone can reach any of them and pin their certificates. Caller holds a.mu.
func (a *App) nodeDirectory() []map[string]any {
	out := []map[string]any{}
	for _, r := range a.recList("node") {
		n := decode[NodeRec](r)
		if n == nil {
			continue
		}
		addrs := []string{}
		for _, x := range n.Nets {
			addrs = append(addrs, net.JoinHostPort(x.IP, strconv.Itoa(n.Port)))
		}
		pub := []string{}
		if !a.announcesOutsideLocked(r.ID, n) {
			// 0.8.8: only an outside address that leads to this device
		} else if dn := a.ddnsForLocked(n); dn != "" {
			pub = append(pub, net.JoinHostPort(dn, strconv.Itoa(n.outsidePort())))
		} else if n.PublicIP != "" { // the public IP only for a device without a name (0.6.2)
			pub = append(pub, net.JoinHostPort(n.PublicIP, strconv.Itoa(n.outsidePort())))
		}
		mac, bc := "", ""
		if len(n.WakeMACs) > 0 {
			mac, bc = n.WakeMACs[0].MAC, n.WakeMACs[0].Bcast
		} else if len(n.Nets) > 0 {
			mac, bc = n.Nets[0].MAC, n.Nets[0].Bcast
		}
		out = append(out, map[string]any{"id": r.ID, "name": n.Name, "kind": n.Kind, "addrs": addrs, "pub": pub, "fp": n.CertFP, "nextFp": n.NextFP, "mac": mac, "broadcast": bc, "wakeMacs": n.WakeMACs,
			"online": a.isOnline(r.ID), "relay": a.relayHolder() == r.ID})
	}
	return out
}

// ---------- me ----------

func (a *App) hMe(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	perms := c.U.shownPerms()
	writeJSON(w, 200, map[string]any{"portable": c.Sess != nil && c.Sess.Kind == portableKind, "user": c.U.Name, "master": c.U.Master, "role": c.U.Role, "perms": perms, "totp": c.U.TOTP != "",
		"theme": c.U.Theme, "layout": c.U.Layout, "node": a.node.NodeID, "nodeName": a.node.Name, "site": a.node.SiteName, "siteId": a.node.SiteID,
		"device": c.Dev, "roles2": true, "canSign": c.Sess != nil && c.Sess.Priv != nil, "folders": c.U.Folders, "storage": c.U.Storage, "avatar": avatarTag(c.U)})
}

// ---------- profile pictures (0.7.0) ----------

const avatarMax = 5 << 20 // the picture itself; animated GIFs up to 5 MB (0.7.6; 2 MB before)

// avatarTag: a short tag that changes with the picture ("" = none), for image addresses that cache.
func avatarTag(u *UserRec) string {
	if u == nil || u.Avatar == "" {
		return ""
	}
	return hexHash([]byte(u.Avatar))[:12]
}

// POST /api/me/avatar {data: "data:image/gif;base64,…"}: sets (or with "" removes) the picture.
func (a *App) hMyAvatar(w http.ResponseWriter, r *http.Request, c *Ctx) {
	r.Body = http.MaxBytesReader(w, r.Body, avatarMax*4/3+4096)
	var in struct{ Data string }
	if !readJSON(w, r, &in) {
		return
	}
	if in.Data != "" {
		mt, b64, ok := strings.Cut(strings.TrimPrefix(in.Data, "data:"), ";base64,")
		if !ok || !strings.HasPrefix(in.Data, "data:") {
			fail(w, 400, "not a picture")
			return
		}
		switch mt {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
		default:
			fail(w, 400, "choose a PNG, JPEG, GIF or WebP picture")
			return
		}
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(raw) == 0 {
			fail(w, 400, "the picture could not be read")
			return
		}
		if len(raw) > avatarMax {
			fail(w, 413, "the picture is larger than 5 MB")
			return
		}
		// the file must really be what it says (its first bytes)
		sig := map[string]string{"image/png": "\x89PNG", "image/jpeg": "\xff\xd8", "image/gif": "GIF8", "image/webp": "RIFF"}[mt]
		if !strings.HasPrefix(string(raw), sig) {
			fail(w, 400, "the file is not the kind of picture its name says")
			return
		}
	}
	a.mu.Lock()
	err := a.selfUpdate(c, func(u *UserRec) { u.Avatar = in.Data })
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "avatar": avatarTag(&UserRec{Avatar: in.Data})})
}

// GET /api/avatar?user=…: an account's picture, for anyone signed in to the cluster.
func (a *App) hAvatar(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	u := a.userRec(strings.ToLower(r.URL.Query().Get("user")))
	var data string
	if u != nil {
		data = u.Avatar
	}
	a.mu.Unlock()
	if data == "" {
		fail(w, 404, "no picture")
		return
	}
	mt, b64, _ := strings.Cut(strings.TrimPrefix(data, "data:"), ";base64,")
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		fail(w, 500, "bad picture")
		return
	}
	w.Header().Set("Content-Type", mt)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(raw)
}

// selfUpdate re-signs the caller's own user record.
func (a *App) selfUpdate(c *Ctx, f func(u *UserRec)) error {
	if c.Sess == nil || c.Sess.Priv == nil {
		return errors.New("sign in again on this device to change your account")
	}
	u := a.userRec(c.Name)
	if u == nil {
		return errors.New("user not found")
	}
	f(u)
	return a.recPut("user", c.Name, u, false, c.Name, c.Sess.Priv)
}

func (a *App) hMyPassword(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Old, New string }
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.New) < 10 {
		fail(w, 400, "the new password needs at least 10 characters")
		return
	}
	if c.Sess == nil || c.Sess.Priv == nil {
		fail(w, 400, "sign in again on this device to change your account")
		return
	}
	if !c.U.checkPw(in.Old) {
		fail(w, 403, "the current password is wrong")
		return
	}
	// Argon2 work outside the global lock
	var tmp UserRec
	setPassword(&tmp, in.New, c.Sess.Priv)
	a.mu.Lock()
	err := a.selfUpdate(c, func(u *UserRec) {
		u.Salt, u.Hash, u.PrivEnc = tmp.Salt, tmp.Hash, tmp.PrivEnc
	})
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.auditLog(c, "password.change", "", true)
	okJSON(w)
}

func (a *App) hMyTOTP(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Action, Secret, Code string }
	if !readJSON(w, r, &in) {
		return
	}
	switch in.Action {
	case "begin":
		k := make([]byte, 20)
		rand.Read(k)
		sec := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(k)
		uri := "otpauth://totp/" + url.PathEscape("Action Tunnel:"+c.U.Name) + "?secret=" + sec + "&issuer=Action%20Tunnel"
		png, _ := qrcode.Encode(uri, qrcode.Medium, 280)
		writeJSON(w, 200, map[string]any{"secret": sec, "uri": uri, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
	case "confirm":
		if !totpOK(in.Secret, in.Code) {
			fail(w, 400, "the code does not match")
			return
		}
		a.mu.Lock()
		err := a.selfUpdate(c, func(u *UserRec) { u.TOTP = in.Secret })
		a.mu.Unlock()
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		a.auditLog(c, "totp.enable", "", true)
		okJSON(w)
	case "disable":
		if c.U.TOTP != "" && !totpOK(c.U.TOTP, in.Code) {
			fail(w, 400, "the code does not match")
			return
		}
		a.mu.Lock()
		err := a.selfUpdate(c, func(u *UserRec) { u.TOTP = "" })
		a.mu.Unlock()
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		a.auditLog(c, "totp.disable", "", true)
		okJSON(w)
	default:
		fail(w, 400, "unknown action")
	}
}

func (a *App) hMyPrefs(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Theme  json.RawMessage
		Layout json.RawMessage
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Layout) >= 65536 || len(in.Theme) >= 4096 {
		fail(w, 413, "the layout is too large to save; remove some tiles or line items")
		return
	}
	a.mu.Lock()
	err := a.selfUpdate(c, func(u *UserRec) {
		if len(in.Theme) > 0 {
			u.Theme = in.Theme
		}
		if len(in.Layout) > 0 {
			u.Layout = in.Layout
		}
	})
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	okJSON(w)
}

// ---------- users ----------

func publicUser(u *UserRec) map[string]any {
	return map[string]any{"avatar": avatarTag(u), "name": u.Name, "master": u.Master, "status": u.Status, "role": u.Role, "perms": u.shownPerms(), "roles2": !u.legacyRole(), "folders": u.Folders,
		"storage": u.Storage, "totp": u.TOTP != "", "created": u.Created, "requested": u.Requested, "note": u.Note, "vpn": !u.NoVPN}
}

func (a *App) hUsers(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !c.U.can("users.manage", a.node.NodeID) && !c.U.can("users.approve", a.node.NodeID) {
		fail(w, 403, "no permission")
		return
	}
	out := []map[string]any{}
	for _, rr := range a.recList("user") {
		if u := decode[UserRec](rr); u != nil {
			out = append(out, publicUser(u))
		}
	}
	writeJSON(w, 200, map[string]any{"users": out, "permDefs": permDefs, "roles": defaultRoles(), "resets": a.resetList()})
}

func (a *App) signer(c *Ctx) (ed25519.PrivateKey, error) {
	if c.Sess == nil || c.Sess.Priv == nil {
		return nil, errors.New("sign in again on this device to change users")
	}
	return c.Sess.Priv, nil
}

func (a *App) hUserSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Name     string
		Password string
		Role     string
		Status   string
		Perms    map[string][]string
		Folders  []string
		Storage  map[string]string
		New      bool
		Roles2   bool  // the role editor: the role's baseline applies
		VPN      *bool // nil = unchanged; every account may use the VPN unless turned off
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
	u := a.userRec(id)
	var oldKey ed25519.PrivateKey
	needPw := false
	if in.New {
		if u != nil || len(id) < 2 || strings.ContainsAny(id, "/:* ") || len(in.Password) < 10 {
			a.mu.Unlock()
			fail(w, 400, "choose a new user name and a password of at least 10 characters")
			return
		}
		needPw = true
	} else if u == nil {
		a.mu.Unlock()
		fail(w, 404, "user not found")
		return
	} else {
		if u.Master && !c.U.Master {
			a.mu.Unlock()
			fail(w, 403, "only the master can change the master account")
			return
		}
		if in.Password != "" {
			if len(in.Password) < 10 {
				a.mu.Unlock()
				fail(w, 400, "password too short")
				return
			}
			needPw = true
			if id == c.Name {
				oldKey = c.Sess.Priv // keep the own key (the master's is the site root)
			}
		}
	}
	a.mu.Unlock()
	// Argon2 work outside the global lock
	var pwRec UserRec
	if needPw {
		setPassword(&pwRec, in.Password, oldKey)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	u = a.userRec(id)
	if in.New {
		if u != nil {
			fail(w, 400, "choose a new user name and a password of at least 10 characters")
			return
		}
		u = &UserRec{Name: strings.TrimSpace(in.Name), Status: "active", Created: time.Now().Unix(),
			Salt: pwRec.Salt, Hash: pwRec.Hash, PubKey: pwRec.PubKey, PrivEnc: pwRec.PrivEnc}
	} else if u == nil {
		fail(w, 404, "user not found")
		return
	} else {
		if u.Master && !c.U.Master {
			fail(w, 403, "only the master can change the master account")
			return
		}
		if needPw {
			u.Salt, u.Hash, u.PrivEnc = pwRec.Salt, pwRec.Hash, pwRec.PrivEnc
			if oldKey == nil {
				u.PubKey = pwRec.PubKey // new key pair; the user's old key no longer opens
			}
		}
	}
	if !u.Master {
		if in.Role == "admin" && u.Role != "admin" && !c.U.Master {
			fail(w, 403, "only the master can grant the admin role")
			return
		}
		role := u.Role
		if in.Role != "" {
			role = in.Role
		}
		if in.Perms != nil || in.Role != "" {
			// Without permissions the role alone decides them.
			req, roles2 := in.Perms, in.Roles2
			if req == nil {
				req, roles2 = permsForRole(defaultRoles(), role), true
			}
			perms, err := cleanPerms(req, role, roles2, c.U.Master, u.shownPerms())
			if err != nil {
				fail(w, 403, err.Error())
				return
			}
			u.Perms = perms
		}
		u.Role = role
		if in.Folders != nil {
			u.Folders = in.Folders
		}
		if in.Storage != nil {
			u.Storage = in.Storage
		}
		if in.Status == "active" || in.Status == "disabled" {
			u.Status = in.Status
		}
		if in.VPN != nil {
			u.NoVPN = !*in.VPN
		} else if in.New && u.Role == "viewer" {
			u.NoVPN = true
		}
	}
	if err := a.recPut("user", id, u, false, c.Name, key); err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(c, "user.save", id, true)
	okJSON(w)
}

func (a *App) hUserApprove(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Name    string
		Role    string
		Perms   map[string][]string
		Folders []string
		Storage map[string]string
		Roles2  bool
		VPN     *bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	key, err := a.signer(c)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	id := trimLower(in.Name)
	u := a.userRec(id)
	if u == nil || u.Status != "pending" {
		fail(w, 404, "no pending request for that user")
		return
	}
	if in.Role == "" {
		in.Role = "viewer"
	}
	if in.Role == "admin" && !c.U.Master {
		fail(w, 403, "only the master can grant the admin role")
		return
	}
	u.Status, u.Role = "active", in.Role
	roles2 := in.Roles2
	if in.Perms == nil {
		in.Perms, roles2 = permsForRole(defaultRoles(), in.Role), true
	}
	perms, err := cleanPerms(in.Perms, in.Role, roles2, c.U.Master, nil)
	if err != nil {
		fail(w, 403, err.Error())
		return
	}
	u.Perms = perms
	u.NoVPN = in.Role == "viewer"
	if in.VPN != nil {
		u.NoVPN = !*in.VPN
	}
	u.Folders = in.Folders
	if u.Folders == nil { // folders are picked for each account; only an admin starts with all
		u.Folders = []string{}
		if in.Role == "admin" {
			u.Folders = []string{"*"}
		}
	}
	u.Storage = in.Storage
	if u.Storage == nil {
		u.Storage = map[string]string{} // storage access is granted explicitly
	}
	if err := a.recPut("user", id, u, false, c.Name, key); err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(c, "user.approve", id+" as "+in.Role, true)
	okJSON(w)
}

func (a *App) hUserDecline(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Name string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	key, err := a.signer(c)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	id := trimLower(in.Name)
	u := a.userRec(id)
	if u == nil || u.Status != "pending" {
		fail(w, 404, "no pending request")
		return
	}
	a.recPut("user", id, u, true, c.Name, key)
	go a.auditLog(c, "user.decline", id, true)
	okJSON(w)
}

func (a *App) hUserDelete(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := trimLower(r.URL.Query().Get("name"))
	a.mu.Lock()
	defer a.mu.Unlock()
	key, err := a.signer(c)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	u := a.userRec(id)
	if u == nil {
		fail(w, 404, "user not found")
		return
	}
	if u.Master {
		fail(w, 403, "the master account cannot be deleted")
		return
	}
	a.recPut("user", id, u, true, c.Name, key)
	removed := false
	for k, s := range a.sessions {
		if s.User == id {
			a.noteSessionEnd(s, "the account was deleted by "+c.Name)
			delete(a.sessions, k)
			removed = true
		}
	}
	if removed {
		a.sessionsChanged()
	}
	go a.auditLog(c, "user.delete", id, true)
	okJSON(w)
}

// ---------- devices ----------

func (a *App) hDeviceRevoke(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID, Session string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if in.Session != "" {
		removed := false
		for k, s := range a.sessions {
			if sessID(k) == in.Session && (s.User == c.Name || c.U.can("devices.pair", a.node.NodeID)) {
				a.noteSessionEnd(s, "ended from the device list by "+c.Name)
				delete(a.sessions, k)
				removed = true
			}
		}
		if removed {
			a.sessionsChanged()
		}
		okJSON(w)
		return
	}
	d := decode[DeviceRec](a.recGet("device", in.ID))
	if d == nil {
		fail(w, 404, "device not found")
		return
	}
	if d.Owner != c.Name && !c.U.can("devices.pair", a.node.NodeID) {
		fail(w, 403, "no permission")
		return
	}
	d.Revoked = true
	if err := a.sput(c, "device", in.ID, d, false); err != nil {
		fail(w, 400, err.Error())
		return
	}
	removed := false
	for k, s := range a.sessions {
		if s.Device == in.ID {
			a.noteSessionEnd(s, "the phone was removed by "+c.Name)
			delete(a.sessions, k)
			removed = true
		}
	}
	if removed {
		a.sessionsChanged()
	}
	go a.auditLog(c, "device.revoke", d.Name, true)
	okJSON(w)
}

// ---------- proxy to another node ----------

func (a *App) peerClient(id string, timeout time.Duration) (*http.Client, string, error) {
	a.mu.Lock()
	n := decode[NodeRec](a.recGet("node", id))
	addr := a.addrs[id]
	boot := n == nil && a.rebuilding.Load() && a.bootPeers[id] && addr != ""
	a.mu.Unlock()
	if boot {
		// 0.8.8: getting the damaged cluster database again from a device of this cluster that
		// announced itself with a beacon signed with the cluster key. Its certificate is not
		// known yet, so it is not checked; every record received is checked by its signature.
		tc := &tls.Config{InsecureSkipVerify: true, ServerName: peerSNI}
		return &http.Client{Timeout: timeout, Transport: &http.Transport{TLSClientConfig: tc, Proxy: nil, TLSHandshakeTimeout: 10 * time.Second, DisableKeepAlives: true}}, addr, nil
	}
	if n == nil {
		return nil, "", errors.New("unknown node")
	}
	fp, next := n.CertFP, n.NextFP
	// 0.9.3: peerSNI, so a device reached by the cluster's internet name answers with its own
	// pinned certificate, not the cluster's public one (clustercert.go)
	tc := &tls.Config{InsecureSkipVerify: true, ServerName: peerSNI, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) == 0 {
			return errors.New("no certificate")
		}
		h := sha256.Sum256(raw[0])
		if got := hex.EncodeToString(h[:]); fp != "" && got != fp && (next == "" || got != next) {
			return errors.New("certificate does not match the cluster record")
		}
		return nil
	}}
	cl := &http.Client{Timeout: timeout, Transport: peerTransport(id, fp, next, tc)}
	if addr == "" {
		addr = a.findAddr(id, n, cl)
		if addr == "" {
			return nil, "", fmt.Errorf("%s is not reachable (asleep or offline?)", n.Name)
		}
	}
	return cl, addr, nil
}

// addrCandidates: every address a node may answer at: LAN first, then public.
func (a *App) addrCandidates(id string, n *NodeRec) []string {
	cands := []string{}
	// 0.9.10: the address on a network this device is on first, then one a static route leads to
	a.mu.Lock()
	routes := a.clusterRoutesLocked()
	a.mu.Unlock()
	for _, x := range bestNetsFirst(n.Nets, localNets(), routes) {
		cands = append(cands, net.JoinHostPort(x.IP, strconv.Itoa(n.Port)))
	}
	a.mu.Lock()
	dn, ext := a.ddnsForLocked(n), a.announcesOutsideLocked(id, n)
	a.mu.Unlock()
	if !ext {
		// 0.8.8: no outside address of its own; the home addresses above, or the Cluster Master
	} else if dn != "" {
		cands = append(cands, net.JoinHostPort(dn, strconv.Itoa(n.outsidePort())))
	} else if n.PublicIP != "" { // the public IP only for a device without a name (0.6.2)
		cands = append(cands, net.JoinHostPort(n.PublicIP, strconv.Itoa(n.outsidePort())))
	}
	return cands
}

// findAddr tries every known address of a node: LAN, then public.
func (a *App) findAddr(id string, n *NodeRec, cl *http.Client) string {
	cands := a.addrCandidates(id, n)
	short := &http.Client{Timeout: 3 * time.Second, Transport: cl.Transport}
	for _, c := range cands {
		resp, err := short.Get("https://" + c + "/api/status")
		if err == nil {
			var st struct{ Node string }
			json.NewDecoder(resp.Body).Decode(&st)
			resp.Body.Close()
			if st.Node == id {
				a.mu.Lock()
				a.addrs[id] = c
				a.mu.Unlock()
				return c
			}
		}
	}
	return ""
}

func (a *App) signPeer(req *http.Request) {
	a.mu.Lock()
	k := a.node.SiteKey
	a.mu.Unlock()
	a.signPeerWith(req, k)
}

// signPeerWith: site key MAC plus this device's own signature over the same fields.
func (a *App) signPeerWith(req *http.Request, key []byte) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	a.mu.Lock()
	id := a.node.NodeID
	a.mu.Unlock()
	mac := macWith(key, id, ts, req.Method, req.URL.Path)
	req.Header.Set("X-AT-Epoch", strconv.Itoa(a.epochNow()))
	req.Header.Set("X-AT-From", id)
	req.Header.Set("X-AT-TS", ts)
	req.Header.Set("X-AT-MAC", mac)
	req.Header.Set("X-AT-Sig", a.nodeSign(peerDigest(id, ts, req.Method, req.URL.Path, mac)))
}

// peerDo sends a request to another node; assert is optional (user authority).
func (a *App) peerDo(id, method, path string, body io.Reader, assert string, timeout time.Duration) (*http.Response, error) {
	return a.peerDoOpt(id, method, path, body, assert, timeout, true)
}

// peerDoOpt is peerDo with control over whether a single failed attempt marks the peer
// unreachable (long-poll calls like /api/peer/clip verify with a quick probe first).
func (a *App) peerDoOpt(id, method, path string, body io.Reader, assert string, timeout time.Duration, markOnFail bool) (*http.Response, error) {
	cl, addr, err := a.peerClient(id, timeout)
	if err != nil {
		if markOnFail && !strings.Contains(err.Error(), "unknown node") {
			a.noteFail(id, method, path, err)
			a.markReach(id, false)
		}
		return nil, err
	}
	req, err := http.NewRequest(method, "https://"+addr+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(versionHeader, version)
	a.signPeer(req)
	if assert != "" {
		req.Header.Set("X-AT-Assert", assert)
	}
	resp, err := cl.Do(req)
	if err != nil {
		if markOnFail {
			a.noteFail(id, method, path, err)
			a.markReach(id, false)
		}
		return nil, err
	}
	a.markReach(id, true)
	a.noteKeyGen(id, resp)
	a.noteSyncAnswer(id, path, resp)
	return resp, nil
}

func (a *App) userAssert(c *Ctx, target, method, path string) (string, error) {
	return a.userAssertFor(c, target, method, path, 2*time.Minute)
}

// userAssertFor: the same for a request sent later (waketask.go), good for life.
func (a *App) userAssertFor(c *Ctx, target, method, path string, life time.Duration) (string, error) {
	ep := a.epochNow()
	if c.Sess != nil && c.Sess.Priv == nil && c.Sess.DPriv != nil && c.Sess.DCert != "" {
		return signAssertion(c.Sess.DPriv, assertion{U: c.Name, N: target, E: time.Now().Add(life).Unix(), M: method, P: path, D: c.Dev, Dl: c.Sess.DCert, Ep: ep}), nil
	}
	if c.Sess == nil || c.Sess.Priv == nil {
		return "", errors.New("this session cannot act on other Cluster Nodes; sign in again")
	}
	return signAssertion(c.Sess.Priv, assertion{U: c.Name, N: target, E: time.Now().Add(life).Unix(), M: method, P: path, D: c.Dev, Ep: ep}), nil
}

func (a *App) proxy(w http.ResponseWriter, r *http.Request, c *Ctx, target string) {
	as, err := a.userAssert(c, target, r.Method, r.URL.Path)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	timeout := 60 * time.Second
	if strings.HasPrefix(r.URL.Path, "/api/fs/") || r.URL.Path == "/api/connector/stream" || r.URL.Path == "/api/chat/file" {
		timeout = 0
	}
	cl, addr, err := a.peerClient(target, timeout)
	if err != nil {
		a.markReach(target, false)
		fail(w, 502, err.Error()+a.notAnsweringHint(target))
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, "https://"+addr+r.URL.RequestURI(), r.Body)
	if err != nil {
		fail(w, 502, "cannot build proxy request: "+err.Error())
		return
	}
	for _, h := range []string{"Content-Type", "Range", "If-Range", "Content-Length"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	req.ContentLength = r.ContentLength
	if g := a.forwardGrant(c, r, req); g != "" {
		req.Header.Set("X-AT-Grant", g)
	}
	req.Header.Del("X-AT-Node")
	q := req.URL.Query()
	q.Del("node")
	req.URL.RawQuery = q.Encode()
	a.signPeer(req)
	req.Header.Set("X-AT-Assert", as)
	req.Header.Set("X-AT-Client", c.IP)
	resp, err := cl.Do(req)
	if err != nil {
		if r.Context().Err() == nil {
			a.noteFail(target, r.Method, r.URL.Path, err)
			a.markReach(target, false)
		}
		fail(w, 502, "the device did not answer: "+err.Error()+a.notAnsweringHint(target))
		return
	}
	defer resp.Body.Close()
	// 0.7.1: the answer must come from the device that was asked. A stale address (a DHCP
	// lease that moved to another cluster device) is forgotten instead of showing that
	// device's data under the wrong name.
	if got := resp.Header.Get("X-AT-Responder"); got != "" && got != target {
		a.mu.Lock()
		if a.addrs[target] == addr {
			delete(a.addrs, target)
		}
		a.mu.Unlock()
		fail(w, 502, "another cluster device answered at "+addr+"; its address was out of date and has been forgotten. Try again.")
		return
	}
	a.markReach(target, true)
	// 0.7.2: only a call addressed to a device (X-AT-Node / ?node=) answers in that device's name.
	// A call routed by its location (Files: /api/fs/*) keeps this device as the responder, which
	// is what the page asked; stamping the target here made the page refuse every remote folder.
	if r.Header.Get("X-AT-Node") != "" || r.URL.Query().Get("node") != "" {
		w.Header().Set("X-AT-Responder", target)
	} else {
		w.Header().Set("X-AT-Responder", a.node.NodeID)
	}
	// 0.9.2: the other device refusing this one (it was revoked by a Master Recovery, or
	// the user's account changed there first) is not this device signing the user out.
	// Passed on as 401 it made the page drop its session and start again, in a loop that
	// showed old data and then "Cannot read properties of null (reading 'theme')".
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusLocked {
		var e struct {
			Error string `json:"error"`
		}
		json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
		if e.Error == "" {
			e.Error = "not allowed"
		}
		w.Header().Set("X-AT-Via", a.node.Name)
		w.Header().Set("X-AT-Remote-Refused", "1")
		fail(w, http.StatusForbidden, a.nodeNameOf(target)+" refused this request: "+e.Error)
		return
	}
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Content-Disposition", "Last-Modified", "Cache-Control"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.Header().Set("X-AT-Via", a.node.Name)
	w.WriteHeader(resp.StatusCode)
	buf := make([]byte, 256<<10)
	fl, _ := w.(http.Flusher)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if fl != nil && strings.Contains(resp.Header.Get("Content-Type"), "event-stream") {
				fl.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

func insecureClient(t time.Duration) *http.Client {
	return &http.Client{Timeout: t, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, Proxy: nil, DisableKeepAlives: true}}
}

// peerTransports: one transport per peer and certificate, reused by every call (0.6.6).
// Until 0.6.5 each call made a new transport whose kept-alive connection was never
// closed: a busy relay holder ran out of open files in about an hour.
var peerTransports = struct {
	sync.Mutex
	m map[string]*http.Transport
}{m: map[string]*http.Transport{}}

func peerTransport(id, fp, next string, tc *tls.Config) *http.Transport {
	key := id + "|" + fp + "|" + next
	peerTransports.Lock()
	defer peerTransports.Unlock()
	if t := peerTransports.m[key]; t != nil {
		return t
	}
	for k, t := range peerTransports.m { // the peer's certificate changed: drop the old one
		if strings.HasPrefix(k, id+"|") {
			t.CloseIdleConnections()
			delete(peerTransports.m, k)
		}
	}
	t := &http.Transport{TLSClientConfig: tc, Proxy: nil, DialContext: peerDial(id), // direct, else through the Cluster Master (0.7.2)
		IdleConnTimeout: 90 * time.Second, MaxIdleConnsPerHost: 4, TLSHandshakeTimeout: 10 * time.Second}
	peerTransports.m[key] = t
	return t
}
