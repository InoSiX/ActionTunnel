package main

// ---------- Pi-hole addon (0.7.0) ----------
//
// Pi-hole, usually on the Raspberry Pi that is the Cluster Master (the addon runs there by
// default and talks to http://localhost). Queries today, how many were blocked, the clients,
// the blocklist size, blocking on or off (for a while or until turned back on), updating the
// blocklists, restarting DNS, and the latest queries with Block / Allow for their domain.
// Pi-hole 6 (REST API with a session) and Pi-hole 5 (api.php with the API token) both work.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type piholeConn struct {
	base, pass, token string
	cl                *http.Client
	mu                sync.Mutex
	v6                *bool
	sid               string
	blockedPrev       bool
	seen              bool
}

func newPihole(s map[string]string) *piholeConn {
	b := normalizeURL(s["url"])
	b = strings.TrimSuffix(strings.TrimSuffix(b, "/admin"), "/api")
	return &piholeConn{base: b, pass: s["pass"], token: strings.TrimSpace(s["apikey"]),
		cl: &http.Client{Timeout: 12 * time.Second, Transport: connTransport(s)}}
}

// version finds out once whether this is Pi-hole 6 (/api) or 5 (/admin/api.php).
func (p *piholeConn) version() (bool, error) {
	p.mu.Lock()
	if p.v6 != nil {
		v := *p.v6
		p.mu.Unlock()
		return v, nil
	}
	p.mu.Unlock()
	resp, err := p.cl.Get(p.base + "/api/auth")
	if err != nil {
		return false, explainNetErr(err, "Pi-hole")
	}
	resp.Body.Close()
	v6 := resp.StatusCode != 404
	p.mu.Lock()
	p.v6 = &v6
	p.mu.Unlock()
	return v6, nil
}

func (p *piholeConn) auth6() error {
	b, _ := json.Marshal(map[string]string{"password": p.pass})
	resp, err := p.cl.Post(p.base+"/api/auth", "application/json", bytes.NewReader(b))
	if err != nil {
		return explainNetErr(err, "Pi-hole")
	}
	defer resp.Body.Close()
	var j struct {
		Session struct {
			Valid bool   `json:"valid"`
			SID   string `json:"sid"`
		} `json:"session"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&j)
	if !j.Session.Valid {
		if resp.StatusCode == 429 {
			return errors.New("Pi-hole has too many sessions open: wait a few minutes, or raise webserver.api.max_sessions")
		}
		return errors.New("Pi-hole refused the password (Pi-hole 6: the web password, or an app password from Settings › Web interface / API)")
	}
	p.sid = j.Session.SID
	return nil
}

// call6 calls the Pi-hole 6 API, signing in (again) when needed.
func (p *piholeConn) call6(method, path string, body any, out any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for try := 0; try < 2; try++ {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, p.base+path, rd)
		if err != nil {
			return explainNetErr(err, "Pi-hole")
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if p.sid != "" {
			req.Header.Set("X-FTL-SID", p.sid)
		}
		resp, err := p.cl.Do(req)
		if err != nil {
			return explainNetErr(err, "Pi-hole")
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if resp.StatusCode == 401 && try == 0 {
			if err := p.auth6(); err != nil {
				return err
			}
			continue
		}
		if resp.StatusCode >= 400 {
			var e struct {
				Error struct {
					Message string `json:"message"`
					Hint    string `json:"hint"`
				} `json:"error"`
			}
			json.Unmarshal(b, &e)
			if e.Error.Message != "" {
				return errors.New("Pi-hole: " + e.Error.Message)
			}
			return fmt.Errorf("Pi-hole answered %d", resp.StatusCode)
		}
		if out != nil {
			return json.Unmarshal(b, out)
		}
		return nil
	}
	return errors.New("Pi-hole refused the password")
}

// call5 calls Pi-hole 5's api.php.
func (p *piholeConn) call5(q string, out any) error {
	u := p.base + "/admin/api.php?" + q
	if p.token != "" {
		u += "&auth=" + url.QueryEscape(p.token)
	}
	resp, err := p.cl.Get(u)
	if err != nil {
		return explainNetErr(err, "Pi-hole")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("Pi-hole answered %d", resp.StatusCode)
	}
	if strings.TrimSpace(string(b)) == "[]" && out != nil {
		return errors.New("Pi-hole 5 refused the API token (Settings › API › Show API token)")
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func (p *piholeConn) View() (*ConnView, error) {
	v6, err := p.version()
	if err != nil {
		return nil, err
	}
	var total, blocked, pct, domains, clients, cached, forwarded float64
	blocking, ver, timer := "", "", 0.0
	items := []map[string]any{}
	if v6 {
		var s struct {
			Queries struct {
				Total     float64 `json:"total"`
				Blocked   float64 `json:"blocked"`
				Percent   float64 `json:"percent_blocked"`
				Cached    float64 `json:"cached"`
				Forwarded float64 `json:"forwarded"`
			} `json:"queries"`
			Clients struct {
				Active float64 `json:"active"`
			} `json:"clients"`
			Gravity struct {
				Domains float64 `json:"domains_being_blocked"`
			} `json:"gravity"`
		}
		if err := p.call6("GET", "/api/stats/summary", nil, &s); err != nil {
			return nil, err
		}
		total, blocked, pct, domains, clients, cached, forwarded = s.Queries.Total, s.Queries.Blocked, s.Queries.Percent, s.Gravity.Domains, s.Clients.Active, s.Queries.Cached, s.Queries.Forwarded
		var bl struct {
			Blocking string   `json:"blocking"`
			Timer    *float64 `json:"timer"`
		}
		p.call6("GET", "/api/dns/blocking", nil, &bl)
		blocking = bl.Blocking
		if bl.Timer != nil {
			timer = *bl.Timer
		}
		var vv struct {
			Version struct {
				Core struct {
					Local struct {
						Version string `json:"version"`
					} `json:"local"`
				} `json:"core"`
			} `json:"version"`
		}
		p.call6("GET", "/api/info/version", nil, &vv)
		ver = vv.Version.Core.Local.Version
		var q struct {
			Queries []struct {
				Time   float64 `json:"time"`
				Type   string  `json:"type"`
				Domain string  `json:"domain"`
				Status string  `json:"status"`
				Client struct {
					IP   string `json:"ip"`
					Name string `json:"name"`
				} `json:"client"`
			} `json:"queries"`
		}
		p.call6("GET", "/api/queries?length=100", nil, &q)
		for i, x := range q.Queries {
			cn := x.Client.Name
			if cn == "" {
				cn = x.Client.IP
			}
			items = append(items, piItem(i, x.Time, x.Type, x.Domain, cn, x.Status))
		}
	} else {
		var s map[string]any
		if err := p.call5("summaryRaw", &s); err != nil {
			return nil, err
		}
		total, blocked, pct = anyNum(s["dns_queries_today"]), anyNum(s["ads_blocked_today"]), anyNum(s["ads_percentage_today"])
		domains, clients, cached, forwarded = anyNum(s["domains_being_blocked"]), anyNum(s["unique_clients"]), anyNum(s["queries_cached"]), anyNum(s["queries_forwarded"])
		blocking = fmt.Sprint(s["status"])
		var vv map[string]any
		p.call5("versions", &vv)
		ver = fmt.Sprint(vv["core_current"])
		var q struct {
			Data [][]any `json:"data"`
		}
		if p.call5("getAllQueries=100", &q) == nil {
			for i := len(q.Data) - 1; i >= 0 && len(items) < 100; i-- {
				x := q.Data[i]
				if len(x) < 5 {
					continue
				}
				st := map[string]string{"1": "GRAVITY", "2": "FORWARDED", "3": "CACHE", "4": "REGEX", "5": "DENYLIST"}[fmt.Sprint(x[4])]
				items = append(items, piItem(i, anyNum(x[0]), fmt.Sprint(x[1]), fmt.Sprint(x[2]), fmt.Sprint(x[3]), st))
			}
		}
	}
	on := blocking == "enabled"
	state := "Blocking on"
	if !on {
		state = "Blocking OFF"
		if timer > 0 {
			state += " (on again in " + humanDur(timer+59) + ")"
		}
	}
	tiles := []map[string]any{{"label": "Status", "value": state}, {"label": "Queries today", "value": strconv.FormatFloat(total, 'f', 0, 64)},
		{"label": "Blocked", "value": fmt.Sprintf("%.0f (%.1f%%)", blocked, pct)}, {"label": "Blocklist", "value": strconv.FormatFloat(domains, 'f', 0, 64) + " domains"},
		{"label": "Clients", "value": strconv.FormatFloat(clients, 'f', 0, 64)}, {"label": "Answered from cache", "value": strconv.FormatFloat(cached, 'f', 0, 64)}}
	acts := []map[string]any{}
	if on {
		acts = append(acts, map[string]any{"id": "disable", "label": "Pause blocking", "fields": []map[string]any{{"key": "minutes", "label": "For how long", "type": "select", "options": []string{"5 minutes", "30 minutes", "1 hour", "Until turned back on"}}}})
	} else {
		acts = append(acts, map[string]any{"id": "enable", "label": "Turn blocking on"})
	}
	acts = append(acts, map[string]any{"id": "gravity", "label": "Update blocklists"}, map[string]any{"id": "restartdns", "label": "Restart DNS", "confirm": "Restart Pi-hole's DNS? Lookups stop for a few seconds."})
	return &ConnView{Status: "connected", Version: strings.TrimSpace("Pi-hole " + ver), Tiles: tiles,
		Raw:     map[string]any{"kind": "pihole", "blocking": on, "timer": timer, "total": total, "blocked": blocked, "percent": pct, "domains": domains, "clients": clients, "forwarded": forwarded, "cached": cached, "v6": v6, "webui": true},
		Columns: []map[string]any{{"key": "time", "label": "Time"}, {"key": "domain", "label": "Domain"}, {"key": "client", "label": "Client"}, {"key": "status", "label": "Result"}},
		Items:   items, Actions: append(acts, map[string]any{"id": "webui", "label": "Open Pi-hole page"}),
		ItemActions: []map[string]any{{"id": "deny", "label": "Block this domain", "confirm": "Add this domain to Pi-hole's blocklist?"}, {"id": "allow", "label": "Allow this domain"}},
	}, nil
}

func piItem(i int, t float64, typ, domain, client, status string) map[string]any {
	res := map[string]string{"GRAVITY": "Blocked (list)", "DENYLIST": "Blocked (deny list)", "REGEX": "Blocked (regex)", "EXTERNAL_BLOCKED_IP": "Blocked upstream",
		"FORWARDED": "Forwarded", "CACHE": "Cached", "CACHE_STALE": "Cached", "IN_PROGRESS": "…", "SPECIAL_DOMAIN": "Blocked (special)",
		"GRAVITY_CNAME": "Blocked (CNAME)", "REGEX_CNAME": "Blocked (CNAME)", "DENYLIST_CNAME": "Blocked (CNAME)", "RETRIED": "Retried", "DBBUSY": "Database busy"}[status]
	if res == "" {
		res = strings.ToLower(status)
	}
	act := "deny"
	if strings.HasPrefix(res, "Blocked") {
		act = "allow"
	}
	return map[string]any{"id": domain + "#" + strconv.Itoa(i), "actions": []string{act, map[string]string{"deny": "allow", "allow": "deny"}[act]},
		"raw":   map[string]any{"time": t, "blocked": strings.HasPrefix(res, "Blocked")},
		"cells": map[string]any{"time": time.Unix(int64(t), 0).Format("15:04:05"), "domain": domain + " (" + typ + ")", "client": client, "status": res}}
}

func (p *piholeConn) Action(action string, items []string, args map[string]string) error {
	v6, err := p.version()
	if err != nil {
		return err
	}
	dom := ""
	if len(items) == 1 {
		dom, _, _ = strings.Cut(items[0], "#")
	}
	switch action {
	case "disable", "enable":
		secs := 0
		switch args["minutes"] {
		case "5 minutes":
			secs = 300
		case "30 minutes":
			secs = 1800
		case "1 hour":
			secs = 3600
		}
		if v6 {
			body := map[string]any{"blocking": action == "enable"}
			if action == "disable" && secs > 0 {
				body["timer"] = secs
			}
			return p.call6("POST", "/api/dns/blocking", body, nil)
		}
		if action == "enable" {
			return p.call5("enable", nil)
		}
		if secs > 0 {
			return p.call5("disable="+strconv.Itoa(secs), nil)
		}
		return p.call5("disable", nil)
	case "gravity":
		if v6 {
			// streams the log while it works; the call returns when it is done
			cl := *p.cl
			cl.Timeout = 10 * time.Minute
			for try := 0; try < 2; try++ {
				p.mu.Lock()
				sid := p.sid
				p.mu.Unlock()
				req, err := http.NewRequest("POST", p.base+"/api/action/gravity", nil)
				if err != nil {
					return explainNetErr(err, "Pi-hole")
				}
				if sid != "" {
					req.Header.Set("X-FTL-SID", sid)
				}
				resp, err := cl.Do(req)
				if err != nil {
					return explainNetErr(err, "Pi-hole")
				}
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode == 401 && try == 0 {
					p.mu.Lock()
					err = p.auth6()
					p.mu.Unlock()
					if err != nil {
						return err
					}
					continue
				}
				if resp.StatusCode >= 400 {
					return fmt.Errorf("Pi-hole answered %d (the API may need webserver.api.app_sudo or an app password)", resp.StatusCode)
				}
				return nil
			}
			return errors.New("Pi-hole refused the password")
		}
		return errors.New("on Pi-hole 5, update the blocklists from its own page (Tools › Update Gravity)")
	case "restartdns":
		if v6 {
			return p.call6("POST", "/api/action/restartdns", nil, nil)
		}
		return errors.New("on Pi-hole 5, restart DNS from its own page (Settings › Restart DNS resolver)")
	case "deny", "allow":
		if dom == "" {
			return errors.New("choose a query")
		}
		if v6 {
			kind := map[string]string{"deny": "deny", "allow": "allow"}[action]
			return p.call6("POST", "/api/domains/"+kind+"/exact", map[string]any{"domain": dom, "comment": "added from Action Tunnel"}, nil)
		}
		list := map[string]string{"deny": "black", "allow": "white"}[action]
		return p.call5("list="+list+"&add="+url.QueryEscape(dom), nil)
	case "webui":
		return errors.New("open the Pi-hole page from the addon's window")
	}
	return fmt.Errorf("unknown action %q", action)
}

// Poll: blocking that turned off (by someone, or by a timer that has not run out) is an event.
func (p *piholeConn) Poll() ([]connEvent, error) {
	v6, err := p.version()
	if err != nil {
		return nil, err
	}
	on := true
	if v6 {
		var bl struct {
			Blocking string `json:"blocking"`
		}
		if err := p.call6("GET", "/api/dns/blocking", nil, &bl); err != nil {
			return nil, err
		}
		on = bl.Blocking == "enabled"
	} else {
		var s map[string]any
		if err := p.call5("status", &s); err != nil {
			return nil, err
		}
		on = fmt.Sprint(s["status"]) == "enabled"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	ev := []connEvent{}
	if p.seen && p.blockedPrev && !on {
		ev = append(ev, connEvent{Type: "errored", Name: "Pi-hole", Detail: "ad blocking was turned off"})
	}
	p.blockedPrev, p.seen = on, true
	return ev, nil
}
