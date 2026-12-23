package main

import (
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- links that open without a certificate warning ----------
//
// A device's own certificate makes browsers warn at its home address. When the cluster's
// internet name, with a certificate browsers trust, also answers from here, the links and QR
// codes made for browsers give that address first. Nothing is assumed: each address is
// asked over HTTPS, verified as a browser would, and must be answered by the right device.

// trustedTransport reaches an address with the system's trusted roots (a test replaces it).
var trustedTransport http.RoundTripper = &http.Transport{Proxy: nil, DisableKeepAlives: true,
	TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}

type trustedStatus struct {
	Node   string `json:"node"`
	SiteID string `json:"siteId"`
}

// trustedCandidates: the internet addresses that could open this cluster, best first.
func (a *App) trustedCandidates() []string {
	fdCfg := a.frontDoorCfg()
	var certNames []string
	for _, slot := range []string{"main", "vpn"} {
		if c := clusterCert(slot); c != nil && c.Leaf != nil {
			certNames = append(certNames, c.Leaf.DNSNames...)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	names := []string{}
	add := func(l *[]string, s string) {
		if s = strings.TrimSpace(s); s != "" && !strings.Contains(s, "*") && !slices.Contains(*l, s) {
			*l = append(*l, s)
		}
	}
	add(&names, fdCfg.Name)
	add(&names, a.node.DDNSDomain)
	if n := decode[NodeRec](a.recGet("node", a.relayHolder())); n != nil {
		add(&names, a.ddnsForLocked(n))
	}
	for _, s := range certNames {
		add(&names, s)
	}
	out := []string{}
	for _, name := range names {
		if fdCfg.On { // the front door: one address, without a port number on 443
			if p := fdCfg.outPort(); p == 443 {
				add(&out, "https://"+name)
			} else {
				add(&out, "https://"+net.JoinHostPort(name, strconv.Itoa(p)))
			}
		}
		if p := a.outsidePortLocked(); p > 0 {
			add(&out, "https://"+net.JoinHostPort(name, strconv.Itoa(p)))
		}
		add(&out, "https://"+net.JoinHostPort(name, strconv.Itoa(a.node.Port)))
	}
	return out
}

// trustedLink: the first candidate that answers from here with a trusted certificate, serves
// its page and is accepted by ok; "" when none does.
func trustedLink(candidates []string, ok func(trustedStatus) bool) string {
	cl := &http.Client{Timeout: 3 * time.Second, Transport: trustedTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	good := make([]bool, len(candidates))
	var wg sync.WaitGroup
	for i, c := range candidates {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := cl.Get(c + "/api/status")
			if err != nil {
				return
			}
			var st trustedStatus
			err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&st)
			resp.Body.Close()
			if err != nil || !ok(st) {
				return
			}
			// the page itself can be refused from outside the home (internet sign-in off)
			if resp, err = cl.Get(c + "/"); err != nil {
				return
			}
			resp.Body.Close()
			good[i] = resp.StatusCode == http.StatusOK
		}()
	}
	wg.Wait()
	if i := slices.Index(good, true); i >= 0 {
		return candidates[i]
	}
	return ""
}

// trustedSelfLink: a trusted address that reaches this very device (for links only it can
// serve: a one-time sign-in, a download from its own files).
func (a *App) trustedSelfLink() string {
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	return trustedLink(a.trustedCandidates(), func(st trustedStatus) bool { return self != "" && st.Node == self })
}

// trustedSiteLink: a trusted address that opens the cluster on any of its devices.
func (a *App) trustedSiteLink() string {
	a.mu.Lock()
	site := a.node.SiteID
	a.mu.Unlock()
	return trustedLink(a.trustedCandidates(), func(st trustedStatus) bool { return site != "" && st.SiteID == site })
}

// firstAddr puts s (when there is one) at the start of l, once.
func firstAddr(s string, l []string) []string {
	if s == "" {
		return l
	}
	return append([]string{s}, slices.DeleteFunc(slices.Clone(l), func(x string) bool { return x == s })...)
}
