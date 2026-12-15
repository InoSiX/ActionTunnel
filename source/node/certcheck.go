package main

// ---------- HTTPS certificate diagnostics (0.7.7) ----------
//
// For a web page Action Tunnel opens (a router's, a NAS's, an addon's) and for the site's own
// address: what answers on HTTP and on HTTPS, whether HTTP sends the browser on to HTTPS, and
// what the certificate says: who issued it, for which names, until when, whether it is
// self-signed and whether a browser would trust it. Each finding comes with plain advice.

import (
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type certInfo struct {
	Subject    string   `json:"subject"`
	Issuer     string   `json:"issuer"`
	Names      []string `json:"names,omitempty"`
	NotBefore  int64    `json:"notBefore"`
	NotAfter   int64    `json:"notAfter"`
	DaysLeft   int      `json:"daysLeft"`
	SelfSigned bool     `json:"selfSigned"`
	CA         bool     `json:"ca,omitempty"`
	Key        string   `json:"key"`
	SHA256     string   `json:"sha256"`
}

type httpSide struct {
	URL      string `json:"url"`
	Answers  bool   `json:"answers"`
	Status   int    `json:"status,omitempty"`
	Location string `json:"location,omitempty"`
	ToHTTPS  bool   `json:"toHttps,omitempty"`
	Server   string `json:"server,omitempty"`
	Error    string `json:"error,omitempty"`
}

type httpsCheckOut struct {
	Address    string     `json:"address"`
	Written    string     `json:"written"` // the scheme the address was written with ("" when none)
	Opens      string     `json:"opens"`   // what Open would use now
	HTTP       httpSide   `json:"http"`
	HTTPS      httpSide   `json:"https"`
	TLS        string     `json:"tls,omitempty"`   // version and cipher
	Chain      []certInfo `json:"chain,omitempty"` // leaf first
	Trusted    bool       `json:"trusted"`         // verifies against this device's trusted roots
	TrustError string     `json:"trustError,omitempty"`
	NameMatch  bool       `json:"nameMatch"`
	NameError  string     `json:"nameError,omitempty"`
	Advice     []string   `json:"advice"`
}

func certOf(c *x509.Certificate) certInfo {
	ci := certInfo{Subject: c.Subject.String(), Issuer: c.Issuer.String(), NotBefore: c.NotBefore.Unix(), NotAfter: c.NotAfter.Unix(),
		DaysLeft: int(time.Until(c.NotAfter).Hours() / 24), CA: c.IsCA}
	ci.Names = append(ci.Names, c.DNSNames...)
	for _, ip := range c.IPAddresses {
		ci.Names = append(ci.Names, ip.String())
	}
	ci.SelfSigned = c.Subject.String() == c.Issuer.String() && c.CheckSignatureFrom(c) == nil
	switch k := c.PublicKey.(type) {
	case *rsa.PublicKey:
		ci.Key = fmt.Sprintf("RSA %d", k.N.BitLen())
	case *ecdsa.PublicKey:
		ci.Key = "ECDSA " + k.Curve.Params().Name
	default:
		ci.Key = c.PublicKeyAlgorithm.String()
	}
	s := sha256.Sum256(c.Raw)
	ci.SHA256 = hex.EncodeToString(s[:])
	return ci
}

func probeHTTP(ctx context.Context, u string) httpSide {
	out := httpSide{URL: u}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	cl := &http.Client{Transport: wuiTransport, Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := cl.Do(req)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	r.Body.Close()
	out.Answers, out.Status, out.Server = true, r.StatusCode, r.Header.Get("Server")
	if loc := r.Header.Get("Location"); loc != "" && r.StatusCode >= 300 && r.StatusCode < 400 {
		out.Location = loc
		out.ToHTTPS = strings.HasPrefix(strings.ToLower(loc), "https://")
	}
	return out
}

// httpsCheck looks at an address over both schemes and at the certificate HTTPS presents.
// serverName, when set, is the name a browser would ask for (the site's internet name).
func (a *App) httpsCheck(ctx context.Context, raw, serverName string) httpsCheckOut {
	out := httpsCheckOut{Address: raw, Advice: []string{}}
	u, err := url.Parse(normalizeURL(raw))
	if err != nil || u.Host == "" {
		out.Advice = append(out.Advice, "That is not a web address.")
		return out
	}
	if schemeWritten(raw) {
		out.Written = u.Scheme
	}
	var hu, su *url.URL
	if u.Scheme == "https" {
		su, hu = u, otherScheme(u)
	} else {
		hu, su = u, otherScheme(u)
	}
	hc, sc := make(chan httpSide, 1), make(chan httpSide, 1)
	go func() { hc <- probeHTTP(ctx, hu.String()) }()
	go func() { sc <- probeHTTP(ctx, su.String()) }()
	out.HTTP, out.HTTPS = <-hc, <-sc

	// the certificate, as a browser would get it
	host := su.Hostname()
	name := serverName
	if name == "" {
		name = host
	}
	port := su.Port()
	if port == "" {
		port = "443"
	}
	tc := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10}
	if net.ParseIP(name) == nil {
		tc.ServerName = name
	}
	d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: tc}
	if cn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port)); err == nil {
		st := cn.(*tls.Conn).ConnectionState()
		cn.Close()
		out.TLS = tls.VersionName(st.Version) + ", " + tls.CipherSuiteName(st.CipherSuite)
		for _, c := range st.PeerCertificates {
			out.Chain = append(out.Chain, certOf(c))
		}
		if len(st.PeerCertificates) > 0 {
			leaf := st.PeerCertificates[0]
			inter := x509.NewCertPool()
			for _, c := range st.PeerCertificates[1:] {
				inter.AddCert(c)
			}
			if _, err := leaf.Verify(x509.VerifyOptions{Intermediates: inter}); err != nil {
				out.TrustError = err.Error()
			} else {
				out.Trusted = true
			}
			if err := leaf.VerifyHostname(name); err != nil {
				out.NameError = err.Error()
			} else {
				out.NameMatch = true
			}
			if st.Version < tls.VersionTLS12 {
				out.Advice = append(out.Advice, "It speaks "+tls.VersionName(st.Version)+" only: current browsers refuse it. Update the device's firmware.")
			}
		}
	} else if out.HTTPS.Answers {
		out.TrustError = "TLS: " + err.Error()
	}
	if serverName == "" {
		out.Opens = a.webSchemeProbe(raw, false)
	}
	out.Advice = append(out.Advice, httpsAdvice(out, name)...)
	return out
}

func httpsAdvice(o httpsCheckOut, name string) []string {
	adv := []string{}
	switch {
	case !o.HTTP.Answers && !o.HTTPS.Answers:
		adv = append(adv, "Neither "+o.HTTP.URL+" nor "+o.HTTPS.URL+" answers from this device: check the address and that the device is on.")
	case o.Written == "http" && o.HTTP.ToHTTPS:
		adv = append(adv, "The address is set to HTTP, but "+o.HTTP.URL+" itself sends the browser on to "+o.HTTP.Location+
			". That is the device's own setting: on an ASUS router, Administration › System › Local Access Config, set Authentication Method to HTTP (or \"HTTP and HTTPS\" without redirect), or set the address here to HTTPS.")
	case o.Written == "http" && o.HTTP.Answers && strings.HasPrefix(o.Opens, "https:"):
		adv = append(adv, "The address is set to HTTP but Open would use HTTPS: open it again so the remembered choice is replaced.")
	case o.Written == "" && o.HTTP.Answers && o.HTTPS.Answers:
		adv = append(adv, "Both HTTP and HTTPS answer and the address does not say which: HTTPS is used. Write http:// or https:// in front of the address to choose.")
	}
	if len(o.Chain) == 0 {
		if o.HTTPS.Answers || o.TrustError != "" {
			adv = append(adv, "HTTPS answered but no certificate could be read ("+o.TrustError+").")
		}
		return adv
	}
	leaf := o.Chain[0]
	now := time.Now().Unix()
	switch {
	case leaf.NotAfter < now:
		adv = append(adv, fmt.Sprintf("The certificate expired on %s. Renew it on the device (an ASUS router: Administration › System, or WAN › DDNS › HTTPS/SSL certificate › Let's Encrypt).", time.Unix(leaf.NotAfter, 0).Format("2 Jan 2006")))
	case leaf.NotBefore > now:
		adv = append(adv, "The certificate is not valid yet ("+time.Unix(leaf.NotBefore, 0).Format("2 Jan 2006")+"): the device's clock is probably wrong. Set its time server (NTP).")
	case leaf.DaysLeft < 14:
		adv = append(adv, fmt.Sprintf("The certificate expires in %d days. If it is a Let's Encrypt one, check that renewal works (port 80 must reach the device from the internet).", leaf.DaysLeft))
	}
	if leaf.SelfSigned {
		adv = append(adv, "The certificate is self-signed (made by the device itself): browsers warn once, which is expected on a home network. To avoid it, use a Let's Encrypt certificate for a DDNS name and open the page by that name.")
	} else if !o.Trusted && o.TrustError != "" {
		adv = append(adv, "Browsers would not trust the certificate: "+o.TrustError+". A missing intermediate certificate is the usual cause when it is from a public authority: install the full chain on the device.")
	}
	if !o.NameMatch {
		adv = append(adv, fmt.Sprintf("The certificate is for %s, not for %s: browsers warn about the name. Open the page by a name the certificate lists, or make a certificate that includes %s.",
			strings.Join(leaf.Names, ", "), name, name))
	}
	if leaf.Key == "RSA 1024" {
		adv = append(adv, "The certificate's key is RSA 1024, which browsers refuse: make a new one (2048 or more).")
	}
	if len(adv) == 0 {
		adv = append(adv, "No problem found with HTTPS.")
	}
	return adv
}

// POST /api/webui/diag {connector|node|url}: the HTTPS check of a web page, run by the
// device that would open it (send it to the addon's host).
func (a *App) hWebUIDiag(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Node, Connector, URL string }
	if !readJSON(w, r, &in) {
		return
	}
	raw := ""
	a.mu.Lock()
	if in.Connector != "" {
		if cr := decode[ConnRec](a.recGet("connector", in.Connector)); cr != nil && c.U.can("connectors.view", a.connectorHost(*cr)) {
			raw = cr.Settings["url"]
		}
	} else if in.Node != "" {
		if n := decode[NodeRec](a.recGet("node", in.Node)); n != nil && c.U.can("devices.config", in.Node) {
			raw = n.WebUI
		}
	} else if c.U.can("devices.config", "*") {
		raw = in.URL
	}
	a.mu.Unlock()
	if strings.TrimSpace(raw) == "" {
		fail(w, 404, "no web page is set for that, or your account may not check it")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	writeJSON(w, 200, a.httpsCheck(ctx, raw, ""))
}

// siteHTTPSCheck: the site's own address as the apps reach it from the internet (its DDNS
// name on this device's port), for the VPN diagnostics.
func (a *App) siteHTTPSCheck(ctx context.Context, ddns string) httpsCheckOut {
	name := strings.TrimSpace(ddns)
	if name == "" {
		name = "localhost"
	}
	o := a.httpsCheck(ctx, fmt.Sprintf("https://127.0.0.1:%d", a.node.Port), name)
	if o.Trusted && o.NameMatch { // 0.9.3: the cluster's certificate answers for its internet name
		o.Advice = append([]string{"The cluster's certificate (Settings › Cluster › Connection) answers for " + name + ": browsers and phones trust it. Devices of the cluster still use this device's own pinned certificate."}, o.Advice...)
		return o
	}
	// the apps pin this certificate by its fingerprint, so self-signed is how it should be
	adv := []string{"The apps trust this certificate by its fingerprint (" + firstN(o.chainSHA(), 16) + "…), so self-signed is expected; browsers warn once."}
	for _, s := range o.Advice {
		if !strings.Contains(s, "self-signed") && !strings.Contains(s, "No problem") && !strings.Contains(s, "would not trust") && !strings.Contains(s, "not for ") {
			adv = append(adv, s)
		}
	}
	o.Advice = adv
	return o
}

func (o httpsCheckOut) chainSHA() string {
	if len(o.Chain) == 0 {
		return ""
	}
	return o.Chain[0].SHA256
}

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
