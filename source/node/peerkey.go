package main

// Two protections for node-to-node calls, on top of the shared site key:
//  1. every call is also signed with the calling device's own certificate key, checked
//     against the public key in its node record. Knowing the site key alone is not
//     enough to act as a device.
//  2. when a device is removed the site key is replaced and handed to the remaining
//     devices; a device that was offline fetches it with a call signed by its own key.

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"
)

func (a *App) myPubKey() string {
	if a.cert.Leaf == nil {
		if l, err := x509.ParseCertificate(a.cert.Certificate[0]); err == nil {
			a.cert.Leaf = l
		}
	}
	if a.cert.Leaf == nil {
		return ""
	}
	b, err := x509.MarshalPKIXPublicKey(a.cert.Leaf.PublicKey)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b)
}

func peerDigest(from, ts, method, path, mac string) []byte {
	h := sha256.Sum256([]byte("at-peer|" + from + "|" + ts + "|" + method + "|" + path + "|" + mac))
	return h[:]
}

// nodeSign signs with this device's certificate key.
func (a *App) nodeSign(d []byte) string {
	s, ok := a.cert.PrivateKey.(crypto.Signer)
	if !ok {
		return ""
	}
	var opts crypto.SignerOpts = crypto.SHA256
	if _, ed := s.(ed25519.PrivateKey); ed {
		opts = crypto.Hash(0)
	}
	sig, err := s.Sign(rand.Reader, d, opts)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(sig)
}

// nodeSignMsg signs a message of arbitrary length with this device's certificate key:
// SHA-256 digest for ECDSA/RSA keys, and the raw message for Ed25519 keys.
func (a *App) nodeSignMsg(msg []byte) string {
	s, ok := a.cert.PrivateKey.(crypto.Signer)
	if !ok {
		return ""
	}
	if _, ed := s.(ed25519.PrivateKey); ed {
		return a.nodeSign(msg)
	}
	h := sha256.Sum256(msg)
	return a.nodeSign(h[:])
}

func verifyNodeSig(pubB64, sigB64 string, d []byte) bool {
	pb, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return false
	}
	pub, err := x509.ParsePKIXPublicKey(pb)
	if err != nil {
		return false
	}
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		return ecdsa.VerifyASN1(k, d, sig)
	case *rsa.PublicKey:
		return rsa.VerifyPKCS1v15(k, crypto.SHA256, d, sig) == nil
	case ed25519.PublicKey:
		return ed25519.Verify(k, d, sig)
	}
	return false
}

// verifyNodeSigMsg verifies a signature created by nodeSignMsg (SHA-256 for ECDSA/RSA,
// raw message for Ed25519).
func verifyNodeSigMsg(pubB64, sigB64 string, msg []byte) bool {
	pb, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return false
	}
	pub, err := x509.ParsePKIXPublicKey(pb)
	if err != nil {
		return false
	}
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		h := sha256.Sum256(msg)
		return ecdsa.VerifyASN1(k, h[:], sig)
	case *rsa.PublicKey:
		h := sha256.Sum256(msg)
		return rsa.VerifyPKCS1v15(k, crypto.SHA256, h[:], sig) == nil
	case ed25519.PublicKey:
		return ed25519.Verify(k, msg, sig)
	}
	return false
}

// peerSigOK: the request carries a valid signature by the calling device's own key.
// Devices recorded before 0.3 have no key on record and are accepted on the site key
// alone until they publish one. Caller holds a.mu.
func (a *App) peerSigOK(from string, r *http.Request) bool {
	n := decode[NodeRec](a.recGet("node", from))
	if n == nil {
		return false
	}
	if n.PubKey == "" {
		return true
	}
	d := peerDigest(from, r.Header.Get("X-AT-TS"), r.Method, r.URL.Path, r.Header.Get("X-AT-MAC"))
	sig := r.Header.Get("X-AT-Sig")
	return verifyNodeSig(n.PubKey, sig, d) || (n.NextPub != "" && verifyNodeSig(n.NextPub, sig, d))
}

// macOKAny accepts the current site key and, for devices that missed a rotation, the
// previous ones. It returns the key generation matched (-1 for none). Caller holds a.mu.
func (a *App) macOKAny(from, ts, mac, method, path string) int {
	if a.peerMACOK(from, ts, mac, method, path) {
		return a.node.KeyGen
	}
	if !a.peerMACOK(from, ts, macWith(a.node.SiteKey, from, ts, method, path), method, path) {
		return -1 // stale timestamp or no key
	}
	for i, k := range a.node.PrevKeys {
		if hmac.Equal([]byte(mac), []byte(macWith(k, from, ts, method, path))) {
			return a.node.KeyGen - 1 - i
		}
	}
	return -1
}

// rotateSiteKeyLocked makes a new site key after a device is removed and pushes it to
// every remaining device that answers. Caller holds a.mu.
func (a *App) rotateSiteKeyLocked() {
	nk := make([]byte, 32)
	rand.Read(nk)
	a.node.PrevKeys = append([][]byte{a.node.SiteKey}, a.node.PrevKeys...)
	if len(a.node.PrevKeys) > 2 {
		a.node.PrevKeys = a.node.PrevKeys[:2]
	}
	a.node.SiteKey, a.node.KeyGen = nk, a.node.KeyGen+1
	a.saveNode()
	gen := a.node.KeyGen
	ids := []string{}
	for _, rr := range a.recList("node") {
		if rr.ID != a.node.NodeID {
			ids = append(ids, rr.ID)
		}
	}
	logf("cluster key replaced (generation %d) after a device was removed", gen)
	go func() {
		for _, id := range ids {
			a.pushSiteKey(id)
		}
	}()
}

type siteKeyMsg struct {
	Key []byte `json:"key"`
	Gen int    `json:"gen"`
}

// pushSiteKey sends the current key to one device (signed with the previous key, which
// that device still holds, plus this device's own signature).
func (a *App) pushSiteKey(id string) {
	a.mu.Lock()
	msg := siteKeyMsg{a.node.SiteKey, a.node.KeyGen}
	prev := a.node.PrevKeys
	a.mu.Unlock()
	if len(prev) == 0 {
		return
	}
	b, _ := json.Marshal(msg)
	cl, addr, err := a.peerClient(id, 10*time.Second)
	if err != nil {
		return // offline: it fetches the key when it comes back
	}
	req, _ := http.NewRequest("POST", "https://"+addr+"/api/peer/sitekey", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	a.signPeerWith(req, prev[0])
	if resp, err := cl.Do(req); err == nil {
		resp.Body.Close()
	}
}

// hPeerSiteKey (receiving side): accept a newer key from a live device of the site.
func (a *App) hPeerSiteKey(w http.ResponseWriter, r *http.Request) {
	from := r.Header.Get("X-AT-From")
	var in siteKeyMsg
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.recGet("node", from) == nil || a.nodeRevoked(from) || a.nodeRecRevoked(a.recGet("node", from)) ||
		a.macOKAny(from, r.Header.Get("X-AT-TS"), r.Header.Get("X-AT-MAC"), r.Method, r.URL.Path) < 0 || !a.peerSigOK(from, r) {
		fail(w, 401, "node authentication failed")
		return
	}
	if len(in.Key) != 32 || in.Gen <= a.node.KeyGen {
		okJSON(w)
		return
	}
	a.node.PrevKeys = append([][]byte{a.node.SiteKey}, a.node.PrevKeys...)
	if len(a.node.PrevKeys) > 2 {
		a.node.PrevKeys = a.node.PrevKeys[:2]
	}
	a.node.SiteKey, a.node.KeyGen = in.Key, in.Gen
	a.saveNode()
	logf("received the new cluster key (generation %d)", in.Gen)
	okJSON(w)
}

// hPeerSiteKeyFetch: a device that was offline during a rotation asks for the key.
// It proves itself with its own key (the old site key alone is not enough).
func (a *App) hPeerSiteKeyFetch(w http.ResponseWriter, r *http.Request) {
	from := r.Header.Get("X-AT-From")
	a.mu.Lock()
	defer a.mu.Unlock()
	n := decode[NodeRec](a.recGet("node", from))
	// however many key changes it missed: a device still listed, not revoked, that signs
	// with its own key (only that device holds it) may fetch the current cluster key
	t, terr := strconv.ParseInt(r.Header.Get("X-AT-TS"), 10, 64)
	if n == nil || n.PubKey == "" || a.nodeRevoked(from) || a.nodeRecRevoked(a.recGet("node", from)) ||
		terr != nil || time.Since(time.Unix(t, 0)).Abs() > 5*time.Minute || !a.peerSigOK(from, r) {
		fail(w, 401, "node authentication failed")
		return
	}
	writeJSON(w, 200, siteKeyMsg{a.node.SiteKey, a.node.KeyGen})
}

// fetchSiteKey: called when a peer says our key generation is old.
func (a *App) fetchSiteKey(id string) {
	cl, addr, err := a.peerClient(id, 10*time.Second)
	if err != nil {
		return
	}
	req, _ := http.NewRequest("POST", "https://"+addr+"/api/peer/sitekey/fetch", bytes.NewReader([]byte("{}")))
	a.signPeer(req)
	resp, err := cl.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var in siteKeyMsg
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&in) != nil || len(in.Key) != 32 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if in.Gen > a.node.KeyGen {
		a.node.PrevKeys = append([][]byte{a.node.SiteKey}, a.node.PrevKeys...)
		if len(a.node.PrevKeys) > 2 {
			a.node.PrevKeys = a.node.PrevKeys[:2]
		}
		a.node.SiteKey, a.node.KeyGen = in.Key, in.Gen
		a.saveNode()
		logf("fetched the new cluster key (generation %d) from %s", in.Gen, id)
	}
}

// noteKeyGen: peers report their key generation in replies; fetch a newer key once.
var keyFetchAt = map[string]time.Time{}

func (a *App) noteKeyGen(from string, resp *http.Response) {
	g, err := strconv.Atoi(resp.Header.Get("X-AT-KeyGen"))
	if err != nil {
		return
	}
	a.mu.Lock()
	old := g > a.node.KeyGen && time.Since(keyFetchAt[from]) > time.Minute
	if old {
		keyFetchAt[from] = time.Now()
	}
	a.mu.Unlock()
	if old {
		go a.fetchSiteKey(from)
	}
}
