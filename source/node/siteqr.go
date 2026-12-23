package main

import (
	"encoding/base64"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// ---------- Site address QR code (0.8.9) ----------
//
// Deployment › QR codes shows the cluster's addresses as a QR code, so a phone's camera opens
// the web interface without typing. It holds no secret: the page still asks to sign in. The
// browser may add its own address (?addr=), which is drawn as long as it is a plain web
// address.

// siteAddrs: the Cluster Master's internet name first, then every other device's internet
// name, then this device's home addresses. Caller holds a.mu.
func (a *App) siteAddrs() []string {
	out, seen := []string{}, map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	pub := func(n *NodeRec) {
		port := n.Port
		if n.PubPort > 0 {
			port = n.PubPort
		}
		if port <= 0 {
			port = 47110
		}
		if n.DDNS != "" {
			add("https://" + net.JoinHostPort(n.DDNS, strconv.Itoa(port)))
		}
	}
	holder := a.relayHolder()
	if n := decode[NodeRec](a.recGet("node", holder)); n != nil {
		pub(n)
		if n.DDNS == "" && n.PublicIP != "" {
			port := n.Port
			if n.PubPort > 0 {
				port = n.PubPort
			}
			add("https://" + net.JoinHostPort(n.PublicIP, strconv.Itoa(port)))
		}
	}
	for _, rr := range a.recList("node") {
		if rr.ID == holder {
			continue
		}
		if n := decode[NodeRec](rr); n != nil {
			pub(n)
		}
	}
	for _, s := range a.publicAddrs() {
		add("https://" + s)
	}
	for _, n := range localNets() {
		add("https://" + net.JoinHostPort(n.IP, strconv.Itoa(a.node.Port)))
	}
	return out
}

// siteQRAddrOK: an address the browser asked to draw must be a plain http(s) address.
func siteQRAddrOK(s string) bool {
	if len(s) > 300 {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil && !strings.ContainsAny(s, " \t\r\n")
}

// GET /api/site/qr[?addr=]: the site's addresses and a QR code of one of them (the first
// when none is asked for).
func (a *App) hSiteQR(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	addrs := a.siteAddrs()
	site := a.node.SiteName
	a.mu.Unlock()
	trusted := a.trustedSiteLink()
	addrs = firstAddr(trusted, addrs)
	pick := strings.TrimSpace(r.URL.Query().Get("addr"))
	if pick != "" && !siteQRAddrOK(pick) {
		fail(w, 400, "not a web address")
		return
	}
	if pick == "" && len(addrs) > 0 {
		pick = addrs[0]
	}
	out := map[string]any{"addrs": addrs, "site": site, "addr": pick, "trusted": trusted}
	if pick != "" {
		out["qr"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(qrPNG(pick, 320))
	}
	writeJSON(w, 200, out)
}
