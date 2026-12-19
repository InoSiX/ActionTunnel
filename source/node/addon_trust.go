package main

// 1.0: what an addon's host remembers about the services it talks to, kept on that device
// only (dataDir/addon-trust.json), never in the signed records that every device copies:
//   - a pinned certificate (SHA-256 of the server's own certificate), so a DSM, router or
//     printer with a self-signed certificate is verified by fingerprint instead of being
//     accepted blindly ("Certificate not verified");
//   - DSM's trusted-device token after a 2-step verification code with "Remember", so the
//     code is not asked again.

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type addonTrustRec struct {
	Pin  string            `json:"pin,omitempty"`  // hex SHA-256 of the leaf certificate
	Dids map[string]string `json:"dids,omitempty"` // DSM user -> trusted-device token
}

var addonTrust = struct {
	sync.Mutex
	loaded bool
	m      map[string]*addonTrustRec
}{}

func addonTrustPath() string {
	if hostedDir == "" {
		return ""
	}
	return filepath.Join(hostedDir, "addon-trust.json")
}

func addonTrustLoadLocked() {
	if addonTrust.loaded {
		return
	}
	addonTrust.m = map[string]*addonTrustRec{}
	if p := addonTrustPath(); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			json.Unmarshal(b, &addonTrust.m)
		}
		addonTrust.loaded = true // only once there is a place to read from
	}
	if addonTrust.m == nil {
		addonTrust.m = map[string]*addonTrustRec{}
	}
}

func addonTrustSaveLocked() error {
	p := addonTrustPath()
	if p == "" {
		return nil
	}
	b, _ := json.MarshalIndent(addonTrust.m, "", " ")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// trustKey: the origin of an addon address (scheme://host:port), lower case.
func trustKey(raw string) string {
	o, ok := connectorOrigin(raw)
	if !ok {
		return ""
	}
	return o
}

func trustGet(raw string) addonTrustRec {
	k := trustKey(raw)
	addonTrust.Lock()
	defer addonTrust.Unlock()
	addonTrustLoadLocked()
	if r := addonTrust.m[k]; r != nil {
		c := *r
		c.Dids = map[string]string{}
		for u, d := range r.Dids {
			c.Dids[u] = d
		}
		return c
	}
	return addonTrustRec{}
}

func trustEdit(raw string, f func(r *addonTrustRec)) error {
	k := trustKey(raw)
	if k == "" {
		return errors.New("this addon has no address")
	}
	addonTrust.Lock()
	defer addonTrust.Unlock()
	addonTrustLoadLocked()
	r := addonTrust.m[k]
	if r == nil {
		r = &addonTrustRec{}
	}
	f(r)
	if r.Pin == "" && len(r.Dids) == 0 {
		delete(addonTrust.m, k)
	} else {
		addonTrust.m[k] = r
	}
	return addonTrustSaveLocked()
}

func certSHA256(c *x509.Certificate) string {
	s := sha256.Sum256(c.Raw)
	return hex.EncodeToString(s[:])
}

// trustTLS: the TLS settings of an addon's connection. A pinned certificate is checked by
// fingerprint (read at each connection, so pinning takes effect at once); otherwise the
// usual checks, skipped only when the user chose "Accept an invalid certificate".
func trustTLS(rawURL string, insecure bool) *tls.Config {
	k := trustKey(rawURL)
	return &tls.Config{InsecureSkipVerify: true, VerifyConnection: func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("the server sent no certificate")
		}
		leaf := cs.PeerCertificates[0]
		addonTrust.Lock()
		addonTrustLoadLocked()
		pin := ""
		if r := addonTrust.m[k]; r != nil {
			pin = r.Pin
		}
		addonTrust.Unlock()
		if pin != "" {
			if certSHA256(leaf) != pin {
				return errors.New("x509: the server's certificate changed since it was trusted (fingerprint differs). If the server got a new certificate, choose Trust this certificate again")
			}
			return nil
		}
		if insecure {
			return nil
		}
		inter := x509.NewCertPool()
		for _, c := range cs.PeerCertificates[1:] {
			inter.AddCert(c)
		}
		_, err := leaf.Verify(x509.VerifyOptions{DNSName: cs.ServerName, Intermediates: inter})
		return err
	}}
}

// addonCertInfo connects to an addon's address and describes the certificate it shows.
func addonCertInfo(rawURL string) (map[string]any, error) {
	u, err := url.Parse(normalizeURL(rawURL))
	if err != nil || u.Host == "" {
		return nil, errors.New("this addon has no address")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, errors.New("this addon uses HTTP: there is no certificate to trust (use an https:// address)")
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "443")
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 8 * time.Second}, "tcp", host, &tls.Config{InsecureSkipVerify: true, ServerName: u.Hostname()})
	if err != nil {
		return nil, explainNetErr(err, u.Host)
	}
	defer conn.Close()
	st := conn.ConnectionState()
	if len(st.PeerCertificates) == 0 {
		return nil, errors.New("the server sent no certificate")
	}
	leaf := st.PeerCertificates[0]
	inter := x509.NewCertPool()
	for _, c := range st.PeerCertificates[1:] {
		inter.AddCert(c)
	}
	_, verr := leaf.Verify(x509.VerifyOptions{DNSName: u.Hostname(), Intermediates: inter})
	fp := certSHA256(leaf)
	tr := trustGet(rawURL)
	out := map[string]any{"sha256": fp, "subject": leaf.Subject.String(), "issuer": leaf.Issuer.String(),
		"notAfter": leaf.NotAfter.Unix(), "names": leaf.DNSNames, "selfSigned": leaf.Subject.String() == leaf.Issuer.String(),
		"valid": verr == nil, "pinned": tr.Pin != "", "pinMatches": tr.Pin == fp}
	if verr != nil {
		out["why"] = verr.Error()
	}
	return out, nil
}
