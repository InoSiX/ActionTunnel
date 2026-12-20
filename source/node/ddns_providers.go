package main

// ---------- Free dynamic DNS services (after 1.0.0) ----------
//
// The internet name (Settings › Cluster › Connection, or a laptop's own name) can be kept
// up to date by Action Tunnel through one of these free services. The ones whose API can
// also set TXT records ("txt") can prove the name for the cluster's HTTPS certificate
// (clustercert_acme.go, challenge "ddns" or the service's own id): the certificate comes
// from Let's Encrypt (or the chosen authority) through the same saved sign-in, with no
// router port open.
//
// Credentials (all kept like the Duck DNS token always was: in the signed site settings,
// shown to the pages only as "set", left out of diagnostics):
//   - Token: the service's token, API key, update token or password;
//   - User:  the user name, for the services that sign in with one (No-IP, YDNS, Dynu);
//   - Key:   a second key only for certificates, where the IP update secret cannot set
//            TXT records (Dynu's API key, IPv64's account API key).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type ddnsProv struct {
	Name   string
	Suffix string // the names the service hands out ("" = your own domain too)
	TXT    bool   // can set TXT records (certificates through DNS)
}

var ddnsProvs = map[string]ddnsProv{
	"duckdns":    {"Duck DNS", ".duckdns.org", true},
	"desec":      {"deSEC", "", true},
	"dynu":       {"Dynu", "", true},
	"dynv6":      {"dynv6", "", true},
	"ipv64":      {"IPv64", "", true},
	"freemyip":   {"FreeMyIP", ".freemyip.com", true},
	"cloudflare": {"Cloudflare", "", true},
	"noip":       {"No-IP", "", false},
	"freedns":    {"FreeDNS (afraid.org)", "", false},
	"ydns":       {"YDNS", "", false},
	"url":        {"custom update address", "", false},
}

// ddnsLinks: where to change the service's secret (recovery_secrets.go)
var ddnsLinks = map[string]string{
	"duckdns": "https://www.duckdns.org/", "desec": "https://desec.io/tokens", "dynu": "https://www.dynu.com/en-US/ControlPanel/APICredentials",
	"dynv6": "https://dynv6.com/keys", "ipv64": "https://ipv64.net/account", "freemyip": "https://freemyip.com/",
	"cloudflare": "https://dash.cloudflare.com/profile/api-tokens", "noip": "https://my.noip.com/account", "freedns": "https://freedns.afraid.org/dynamic/v2/",
	"ydns": "https://ydns.io/user/api",
}

// the services' addresses (tests point them elsewhere)
var (
	desecUpdateAPI = "https://update.dedyn.io/"
	desecAPI       = "https://desec.io/api/v1"
	dynuUpdateAPI  = "https://api.dynu.com/nic/update"
	dynuAPI        = "https://api.dynu.com/v2"
	dynv6UpdateAPI = "https://dynv6.com/api/update"
	dynv6API       = "https://dynv6.com/api/v2"
	ipv64UpdateAPI = "https://ipv64.net/nic/update"
	ipv64API       = "https://ipv64.net/api"
	freemyipAPI    = "https://freemyip.com/update"
	noipAPI        = "https://dynupdate.no-ip.com/nic/update"
	freednsAPI     = "https://sync.afraid.org/u/"
	ydnsAPI        = "https://ydns.io/api/v1/update/"
)

const ddnsUA = "ActionTunnel-DDNS/1.0"

func ddnsProvName(id string) string {
	if p, ok := ddnsProvs[id]; ok {
		return p.Name
	}
	return id
}

// ddnsTXTCred: the secret that sets TXT records for a service, from its DDNS sign-in.
func ddnsTXTCred(prov, tok, key string) string {
	if prov == "dynu" || prov == "ipv64" {
		return key
	}
	return tok
}

// ddnsCall: one request; the body (up to 64 KB) comes back with the status.
func ddnsCall(ctx context.Context, method, u string, body io.Reader, hdr map[string]string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", ddnsUA)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return 0, nil, errors.New("cannot reach " + req.URL.Host)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, b, nil
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

// dyndns2OK: the answer of the DynDNS2-style services ("good 1.2.3.4", "nochg 1.2.3.4").
func dyndns2OK(code int, b []byte) error {
	s := firstLine(b)
	if code == 200 && (strings.HasPrefix(s, "good") || strings.HasPrefix(s, "nochg")) {
		return nil
	}
	if s == "" {
		s = http.StatusText(code)
	}
	return errors.New("the service refused the update: " + s)
}

// ddnsUpdate points the name at ip through the chosen service.
func ddnsUpdate(ctx context.Context, prov, dom, user, tok, custom, ip string) error {
	dom = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(dom), "."))
	if prov != "url" && prov != "freedns" && dom == "" {
		return errors.New("no internet name to update")
	}
	if prov != "url" && tok == "" {
		return errors.New("the " + ddnsProvName(prov) + " sign-in is missing")
	}
	q := url.Values{}
	switch prov {
	case "duckdns":
		sub := strings.TrimSuffix(dom, ".duckdns.org")
		if i := strings.LastIndex(sub, "."); i >= 0 {
			sub = sub[i+1:]
		}
		code, b, err := ddnsCall(ctx, "GET", duckDNSAPI+"?"+url.Values{"domains": {sub}, "token": {tok}, "ip": {ip}}.Encode(), nil, nil)
		if err != nil {
			return err
		}
		if code != 200 || !strings.HasPrefix(firstLine(b), "OK") {
			return errors.New("Duck DNS refused the update (check the token and the name)")
		}
		return nil
	case "desec":
		q.Set("hostname", dom)
		q.Set("myipv4", ip)
		code, b, err := ddnsCall(ctx, "GET", desecUpdateAPI+"?"+q.Encode(), nil, map[string]string{"Authorization": "Token " + tok})
		if err != nil {
			return err
		}
		return dyndns2OK(code, b)
	case "dynu":
		q.Set("hostname", dom)
		q.Set("myip", ip)
		u := dynuUpdateAPI + "?" + q.Encode()
		hdr := map[string]string{}
		if user != "" {
			hdr["Authorization"] = basicAuth(user, tok)
		} else {
			u += "&password=" + url.QueryEscape(tok)
		}
		code, b, err := ddnsCall(ctx, "GET", u, nil, hdr)
		if err != nil {
			return err
		}
		return dyndns2OK(code, b)
	case "dynv6":
		q.Set("hostname", dom)
		q.Set("token", tok)
		q.Set("ipv4", ip)
		code, b, err := ddnsCall(ctx, "GET", dynv6UpdateAPI+"?"+q.Encode(), nil, nil)
		if err != nil {
			return err
		}
		if s := firstLine(b); code != 200 || strings.Contains(strings.ToLower(s), "invalid") {
			return errors.New("dynv6 refused the update: " + s)
		}
		return nil
	case "ipv64":
		q.Set("key", tok)
		q.Set("domain", dom)
		q.Set("ip", ip)
		q.Set("output", "min")
		code, b, err := ddnsCall(ctx, "GET", ipv64UpdateAPI+"?"+q.Encode(), nil, nil)
		if err != nil {
			return err
		}
		return dyndns2OK(code, b)
	case "freemyip":
		q.Set("token", tok)
		q.Set("domain", dom)
		q.Set("myip", ip)
		code, b, err := ddnsCall(ctx, "GET", freemyipAPI+"?"+q.Encode(), nil, nil)
		if err != nil {
			return err
		}
		if code != 200 || !strings.HasPrefix(firstLine(b), "OK") {
			return errors.New("FreeMyIP refused the update (check the token and the name)")
		}
		return nil
	case "noip", "ydns":
		base, hostKey := noipAPI, "hostname"
		if prov == "ydns" {
			base, hostKey = ydnsAPI, "host"
		}
		if user == "" {
			return errors.New(ddnsProvName(prov) + " needs the user name too")
		}
		q.Set(hostKey, dom)
		if prov == "ydns" {
			q.Set("ip", ip)
		} else {
			q.Set("myip", ip)
		}
		code, b, err := ddnsCall(ctx, "GET", base+"?"+q.Encode(), nil, map[string]string{"Authorization": basicAuth(user, tok)})
		if err != nil {
			return err
		}
		return dyndns2OK(code, b)
	case "freedns":
		// the token from the "Dynamic DNS" page's v2 update link (sync.afraid.org/u/<token>/)
		t := tok
		if i := strings.Index(t, "/u/"); i >= 0 {
			t = t[i+3:]
		}
		t = strings.Trim(t, "/ ")
		if i := strings.IndexAny(t, "/?"); i >= 0 {
			t = t[:i]
		}
		code, b, err := ddnsCall(ctx, "GET", freednsAPI+url.PathEscape(t)+"/?ip="+url.QueryEscape(ip), nil, nil)
		if err != nil {
			return err
		}
		s := firstLine(b)
		if code != 200 || strings.Contains(strings.ToLower(s), "fail") || strings.Contains(strings.ToLower(s), "error") {
			return errors.New("FreeDNS refused the update: " + s)
		}
		return nil
	case "cloudflare":
		return cloudflareA(ctx, tok, dom, ip)
	case "url":
		if custom == "" {
			return errors.New("no update address")
		}
		code, b, err := ddnsCall(ctx, "GET", strings.ReplaceAll(custom, "{ip}", url.QueryEscape(ip)), nil, nil)
		if err != nil {
			return err
		}
		if code != 200 || strings.HasPrefix(firstLine(b), "KO") {
			return errors.New("the dynamic DNS service refused the update: " + firstLine(b))
		}
		return nil
	}
	return errors.New("unknown dynamic DNS service")
}

func basicAuth(user, pass string) string {
	req, _ := http.NewRequest("GET", "http://x/", nil)
	req.SetBasicAuth(user, pass)
	return req.Header.Get("Authorization")
}

// ---------- TXT records for certificates ----------

// ddnsTXT sets rec (_acme-challenge.<name>) to val through the service; the returned
// func takes it away again.
func ddnsTXT(ctx context.Context, prov, cred, name, rec, val string) (func(), error) {
	if cred == "" {
		switch prov {
		case "dynu":
			return nil, errors.New("Dynu needs its API key (Control Panel › API Credentials) for certificates")
		case "ipv64":
			return nil, errors.New("IPv64 needs the account API key for certificates")
		}
		return nil, errors.New("the " + ddnsProvName(prov) + " sign-in is missing")
	}
	switch prov {
	case "cloudflare":
		return cloudflareTXT(ctx, cred, rec, val)
	case "duckdns":
		return duckDNSTXT(ctx, cred, name, val)
	case "freemyip":
		return freemyipTXT(ctx, cred, name, val)
	case "desec":
		return desecTXT(ctx, cred, rec, val)
	case "dynu":
		return dynuTXT(ctx, cred, rec, val)
	case "dynv6":
		return dynv6TXT(ctx, cred, rec, val)
	case "ipv64":
		return ipv64TXT(ctx, cred, rec, val)
	}
	return nil, errors.New(ddnsProvName(prov) + " cannot set the TXT record a certificate needs: use port 443 or 80 instead")
}

func later(f func(ctx context.Context)) func() {
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		f(ctx)
	}
}

// parents: the name and each parent with at least two labels, longest first.
func parents(name string) []string {
	labels := strings.Split(strings.TrimSuffix(name, "."), ".")
	var out []string
	for i := 0; i < len(labels)-1; i++ {
		out = append(out, strings.Join(labels[i:], "."))
	}
	return out
}

func freemyipTXT(ctx context.Context, token, name, val string) (func(), error) {
	base := strings.TrimSuffix(strings.TrimPrefix(name, "*."), ".freemyip.com")
	if i := strings.LastIndex(base, "."); i >= 0 {
		base = base[i+1:]
	}
	dom := base + ".freemyip.com"
	set := func(ctx context.Context, txt string) error {
		code, b, err := ddnsCall(ctx, "GET", freemyipAPI+"?"+url.Values{"token": {token}, "domain": {dom}, "txt": {txt}}.Encode(), nil, nil)
		if err != nil {
			return err
		}
		if code != 200 || !strings.HasPrefix(firstLine(b), "OK") {
			return errors.New("FreeMyIP refused the token or the name")
		}
		return nil
	}
	if err := set(ctx, val); err != nil {
		return nil, err
	}
	return later(func(ctx context.Context) { set(ctx, "null") }), nil
}

// deSEC: the domain that holds the record, then the TXT RRset under it (min TTL 3600).
func desecTXT(ctx context.Context, token, rec, val string) (func(), error) {
	hdr := map[string]string{"Authorization": "Token " + token, "Content-Type": "application/json", "Accept": "application/json"}
	code, b, err := ddnsCall(ctx, "GET", desecAPI+"/domains/?owns_qname="+url.QueryEscape(rec), nil, hdr)
	if err != nil {
		return nil, err
	}
	if code == 401 || code == 403 {
		return nil, errors.New("deSEC refused the token")
	}
	var ds []struct{ Name string }
	if json.Unmarshal(b, &ds) != nil || len(ds) == 0 {
		return nil, fmt.Errorf("no deSEC domain holds %s with that token", strings.TrimPrefix(rec, "_acme-challenge."))
	}
	dom := ds[0].Name
	sub := strings.TrimSuffix(strings.TrimSuffix(rec, dom), ".")
	put := func(ctx context.Context, recs []string) error {
		body, _ := json.Marshal([]map[string]any{{"subname": sub, "type": "TXT", "ttl": 3600, "records": recs}})
		code, b, err := ddnsCall(ctx, "PATCH", desecAPI+"/domains/"+url.PathEscape(dom)+"/rrsets/", strings.NewReader(string(body)), hdr)
		if err != nil {
			return err
		}
		if code/100 != 2 {
			return errors.New("deSEC: " + firstLine(b))
		}
		return nil
	}
	if err := put(ctx, []string{`"` + val + `"`}); err != nil {
		return nil, err
	}
	return later(func(ctx context.Context) { put(ctx, []string{}) }), nil
}

// Dynu: the root domain the name belongs to, then a TXT record on its node.
func dynuTXT(ctx context.Context, key, rec, val string) (func(), error) {
	hdr := map[string]string{"API-Key": key, "Accept": "application/json", "Content-Type": "application/json"}
	host := strings.TrimPrefix(rec, "_acme-challenge.")
	code, b, err := ddnsCall(ctx, "GET", dynuAPI+"/dns/getroot/"+url.PathEscape(host), nil, hdr)
	if err != nil {
		return nil, err
	}
	var root struct {
		ID         int64  `json:"id"`
		DomainName string `json:"domainName"`
		Node       string `json:"node"`
		StatusCode int    `json:"statusCode"`
		Message    string `json:"message"`
	}
	if json.Unmarshal(b, &root) != nil || code/100 != 2 || root.ID == 0 {
		msg := root.Message
		if msg == "" {
			msg = "no Dynu domain holds " + host + " with that API key"
		}
		return nil, errors.New("Dynu: " + msg)
	}
	node := "_acme-challenge"
	if root.Node != "" {
		node += "." + root.Node
	}
	body, _ := json.Marshal(map[string]any{"nodeName": node, "recordType": "TXT", "textData": val, "ttl": 120, "state": true})
	code, b, err = ddnsCall(ctx, "POST", fmt.Sprintf("%s/dns/%d/record", dynuAPI, root.ID), strings.NewReader(string(body)), hdr)
	if err != nil {
		return nil, err
	}
	var made struct {
		ID      int64  `json:"id"`
		Message string `json:"message"`
	}
	json.Unmarshal(b, &made)
	if code/100 != 2 || made.ID == 0 {
		return nil, errors.New("Dynu did not add the TXT record: " + firstLine(b))
	}
	return later(func(ctx context.Context) {
		ddnsCall(ctx, "DELETE", fmt.Sprintf("%s/dns/%d/record/%d", dynuAPI, root.ID, made.ID), nil, hdr)
	}), nil
}

// dynv6: the zone (the longest parent it holds), then a TXT record in it.
func dynv6TXT(ctx context.Context, token, rec, val string) (func(), error) {
	hdr := map[string]string{"Authorization": "Bearer " + token, "Accept": "application/json", "Content-Type": "application/json"}
	var zoneID int64
	var zone string
	for _, p := range parents(strings.TrimPrefix(rec, "_acme-challenge.")) {
		code, b, err := ddnsCall(ctx, "GET", dynv6API+"/zones/by-name/"+url.PathEscape(p), nil, hdr)
		if err != nil {
			return nil, err
		}
		if code == 401 || code == 403 {
			return nil, errors.New("dynv6 refused the token (make an HTTP token on dynv6.com › Keys)")
		}
		var z struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		if code == 200 && json.Unmarshal(b, &z) == nil && z.ID != 0 {
			zoneID, zone = z.ID, p
			break
		}
	}
	if zoneID == 0 {
		return nil, fmt.Errorf("no dynv6 zone holds %s with that token", strings.TrimPrefix(rec, "_acme-challenge."))
	}
	body, _ := json.Marshal(map[string]string{"type": "TXT", "name": strings.TrimSuffix(strings.TrimSuffix(rec, zone), "."), "data": val})
	code, b, err := ddnsCall(ctx, "POST", fmt.Sprintf("%s/zones/%d/records", dynv6API, zoneID), strings.NewReader(string(body)), hdr)
	if err != nil {
		return nil, err
	}
	var made struct {
		ID int64 `json:"id"`
	}
	json.Unmarshal(b, &made)
	if code/100 != 2 || made.ID == 0 {
		return nil, errors.New("dynv6 did not add the TXT record: " + firstLine(b))
	}
	return later(func(ctx context.Context) {
		ddnsCall(ctx, "DELETE", fmt.Sprintf("%s/zones/%d/records/%d", dynv6API, zoneID, made.ID), nil, hdr)
	}), nil
}

// IPv64: the domain the name belongs to, then add_record / del_record with the API key.
func ipv64TXT(ctx context.Context, key, rec, val string) (func(), error) {
	hdr := map[string]string{"Authorization": "Bearer " + key}
	code, b, err := ddnsCall(ctx, "GET", ipv64API+"?get_domains", nil, hdr)
	if err != nil {
		return nil, err
	}
	if code == 401 || code == 403 {
		return nil, errors.New("IPv64 refused the API key")
	}
	var ds struct {
		Subdomains map[string]json.RawMessage `json:"subdomains"`
	}
	json.Unmarshal(b, &ds)
	host := strings.TrimPrefix(rec, "_acme-challenge.")
	dom := ""
	for _, p := range parents(host) {
		if _, ok := ds.Subdomains[p]; ok {
			dom = p
			break
		}
	}
	if dom == "" {
		return nil, fmt.Errorf("no IPv64 domain holds %s with that API key", host)
	}
	prefix := strings.TrimSuffix(strings.TrimSuffix(rec, dom), ".")
	form := func(op string) io.Reader {
		return strings.NewReader(url.Values{op: {dom}, "praefix": {prefix}, "type": {"TXT"}, "content": {val}}.Encode())
	}
	fh := map[string]string{"Authorization": "Bearer " + key, "Content-Type": "application/x-www-form-urlencoded"}
	code, b, err = ddnsCall(ctx, "POST", ipv64API, form("add_record"), fh)
	if err != nil {
		return nil, err
	}
	if code/100 != 2 {
		return nil, errors.New("IPv64 did not add the TXT record: " + firstLine(b))
	}
	return later(func(ctx context.Context) { ddnsCall(ctx, "DELETE", ipv64API, form("del_record"), fh) }), nil
}
