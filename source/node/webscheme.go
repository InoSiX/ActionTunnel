package main

// ---------- web pages over HTTPS or HTTP (0.7.6) ----------
//
// A router, a NAS, Pi-hole or OctoPrint may answer on HTTPS, on HTTP, or both, and the
// address someone typed does not always say which. Before a web page is opened, the device
// the app talks to tries both at once; the one that answers wins (HTTPS when both do).
// The result is kept as a "webscheme" record, so every device and app of the site uses it
// next time without asking again. It is checked again after a day, or when it stops working.

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type webSchemeRec struct {
	Scheme string `json:"scheme"`         // http or https
	Port   int    `json:"port,omitempty"` // the port that answered, when it differs (DSM 5000/5001)
	At     int64  `json:"at"`
}

// webSchemeKey: host:port of the address as written (lower case), the record's id
func webSchemeKey(u *url.URL) string {
	return strings.ToLower(u.Hostname()) + "_" + portOf(u)
}

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

// otherScheme: the same address with the other scheme. The default ports follow the
// scheme (80/443), and so do DSM's (5000/5001); any other port stays as it is.
func otherScheme(u *url.URL) *url.URL {
	o := *u
	p := u.Port()
	if u.Scheme == "https" {
		o.Scheme = "http"
		switch p {
		case "443":
			o.Host = u.Hostname()
		case "5001":
			o.Host = net.JoinHostPort(u.Hostname(), "5000")
		}
	} else {
		o.Scheme = "https"
		switch p {
		case "80":
			o.Host = u.Hostname()
		case "5000":
			o.Host = net.JoinHostPort(u.Hostname(), "5001")
		}
	}
	return &o
}

// webSchemeKnown: the address with the scheme the site remembered, or the address unchanged.
func (a *App) webSchemeKnown(raw string) string {
	u, err := url.Parse(normalizeURL(raw))
	if err != nil || u.Host == "" {
		return raw
	}
	a.mu.Lock()
	ws := decode[webSchemeRec](a.recGet("webscheme", webSchemeKey(u)))
	a.mu.Unlock()
	if ws == nil || ws.Scheme == u.Scheme {
		return u.String()
	}
	return otherScheme(u).String()
}

// schemeWritten: the address says http:// or https:// itself
func schemeWritten(raw string) bool {
	l := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// webAnswers: anything that speaks HTTP back counts (a login page, a redirect, even 401).
func webAnswers(ctx context.Context, u string) bool {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return false
	}
	cl := &http.Client{Transport: wuiTransport, Timeout: 4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := cl.Do(req)
	if err != nil {
		return false
	}
	r.Body.Close()
	return true
}

// webSchemeProbe tries the address over HTTPS and HTTP at once and remembers the one that
// answers for the whole site. A result younger than a day is used without asking again,
// unless force is set (the page did not open with it).
func (a *App) webSchemeProbe(raw string, force bool) string {
	u, err := url.Parse(normalizeURL(raw))
	if err != nil || u.Host == "" {
		return raw
	}
	key := webSchemeKey(u)
	// 0.7.7: an address written with its scheme (http://router) means that scheme. It is
	// used whenever it answers, even when the other one answers too (an ASUS router serves
	// both, and HTTPS used to win); only when it does not answer is the other one tried.
	if schemeWritten(raw) {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		ok := webAnswers(ctx, u.String())
		cancel()
		if ok {
			return u.String()
		}
		force = true
	}
	a.mu.Lock()
	ws := decode[webSchemeRec](a.recGet("webscheme", key))
	a.mu.Unlock()
	if ws != nil && !force && time.Since(time.Unix(ws.At, 0)) < 24*time.Hour {
		return a.webSchemeKnown(raw)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	https, http := u, otherScheme(u)
	if u.Scheme == "http" {
		https, http = http, u
	}
	okS, okP := make(chan bool, 1), make(chan bool, 1)
	go func() { okS <- webAnswers(ctx, https.String()) }()
	go func() { okP <- webAnswers(ctx, http.String()) }()
	s, p := <-okS, <-okP
	var pick *url.URL
	switch {
	case s:
		pick = https
	case p:
		pick = http
	default:
		return u.String() // neither answers from here: leave it as written
	}
	if ws == nil || ws.Scheme != pick.Scheme || time.Since(time.Unix(ws.At, 0)) > time.Hour {
		port, _ := strconv.Atoi(portOf(pick))
		a.mu.Lock()
		a.recPut("webscheme", key, webSchemeRec{Scheme: pick.Scheme, Port: port, At: time.Now().Unix()}, false, "", nil)
		a.mu.Unlock()
	}
	return pick.String()
}

// POST /api/webui/resolve {node|connector|url, retry}: the address of a web page with the
// scheme that answers. The apps call it just before opening the page on the home network.
func (a *App) hWebUIResolve(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Node, Connector, URL string
		Retry                bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	raw := in.URL
	a.mu.Lock()
	if in.Node != "" {
		if n := decode[NodeRec](a.recGet("node", in.Node)); n != nil {
			raw = n.WebUI
		}
	} else if in.Connector != "" {
		if cr := decode[ConnRec](a.recGet("connector", in.Connector)); cr != nil && c.U.can("connectors.view", a.connectorHost(*cr)) {
			raw = cr.Settings["url"]
		}
	}
	a.mu.Unlock()
	if strings.TrimSpace(raw) == "" {
		fail(w, 404, "no web page is set for that")
		return
	}
	out := a.webSchemeProbe(raw, in.Retry)
	pu, _ := url.Parse(out)
	scheme := ""
	if pu != nil {
		scheme = pu.Scheme
	}
	writeJSON(w, 200, map[string]any{"url": out, "scheme": scheme})
}
