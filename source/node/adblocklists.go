package main

// The filter lists of website backups: EasyList and the ones a person adds (by address, or the
// text itself). Which lists there are and whether filtering is on are cluster records; each
// device keeps its own downloaded copies, refreshed daily and after "Update lists".

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	filterKind     = "webfilter" // records: id "main" is the setting, "fl-…" a list
	filterTextMax  = 512 << 10   // a list kept as text travels with the cluster's records
	filterListsMax = 10
	filterStale    = 24 * time.Hour
)

// WebFilterRec is the setting (Off, Refresh) or one added list (Name, URL or Text).
type WebFilterRec struct {
	Off     bool   `json:"off,omitempty"`
	Refresh int64  `json:"refresh,omitempty"` // copies older than this are fetched again
	Name    string `json:"name,omitempty"`
	URL     string `json:"url,omitempty"`
	Text    string `json:"text,omitempty"`
	Rules   int    `json:"rules,omitempty"` // how many it had when added
	Added   int64  `json:"added,omitempty"`
}

type filterList struct {
	ID string
	WebFilterRec
}

// webFilters: the setting and the added lists, oldest first. Takes a.mu.
func (a *App) webFilters() (cfg WebFilterRec, lists []filterList) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.recList(filterKind) {
		x := decode[WebFilterRec](r)
		switch {
		case x == nil:
		case r.ID == "main":
			cfg = *x
		case strings.HasPrefix(r.ID, "fl-") && filepath.Base(r.ID) == r.ID:
			lists = append(lists, filterList{r.ID, *x})
		}
	}
	sort.Slice(lists, func(i, j int) bool {
		return lists[i].Added < lists[j].Added || lists[i].Added == lists[j].Added && lists[i].ID < lists[j].ID
	})
	return
}

// checkFilterList says whether b is a filter list in Adblock Plus format (EasyList's), with
// how many rules are used and how many are a kind Action Tunnel does not read.
func checkFilterList(b []byte) (rules, skipped int, err error) {
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	t := bytes.TrimSpace(b)
	switch {
	case len(t) == 0:
		return 0, 0, errors.New("the list is empty")
	case !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0:
		return 0, 0, errors.New("this is not a text file")
	case t[0] == '<':
		return 0, 0, errors.New("this is a web page, not a filter list (use the address of the list itself)")
	case t[0] == '{' || t[0] == '[' && !bytes.HasPrefix(t, []byte("[Adblock")) && !bytes.HasPrefix(t, []byte("[uBlock")):
		return 0, 0, errors.New("this is not an Adblock Plus filter list")
	}
	ab := newAdblock()
	bad, firstBad, hosts := 0, 0, 0
	for n, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '!' || line[0] == '[' || line[0] == '#' && !strings.HasPrefix(line, "##") && !strings.HasPrefix(line, "#@#") && !strings.HasPrefix(line, "#?#") && !strings.HasPrefix(line, "#$#") {
			continue
		}
		cosmetic := strings.Contains(line, "##") || strings.Contains(line, "#@#") || strings.Contains(line, "#?#") || strings.Contains(line, "#$#")
		if !cosmetic {
			pattern, _, _ := strings.Cut(line, "$")
			if strings.ContainsAny(pattern, " \t<>\"") {
				bad++
				if firstBad == 0 {
					firstBad = n + 1
				}
				if f := strings.Fields(pattern); len(f) > 1 && (f[0] == "0.0.0.0" || f[0] == "127.0.0.1" || f[0] == "::1") {
					hosts++
				}
				continue
			}
		}
		if ab.add(line) {
			rules++
		} else {
			skipped++
		}
	}
	switch {
	case hosts > 0 && hosts*2 >= bad && hosts > rules:
		return 0, 0, errors.New("this is a hosts file; filter lists use the Adblock Plus format (||ads.example.com^)")
	case bad*20 > rules+skipped || bad > 0 && rules == 0:
		return 0, 0, fmt.Errorf("this is not a filter list in Adblock Plus format: line %d is not a rule", firstBad)
	case rules == 0:
		return 0, 0, errors.New("the list has no rule Action Tunnel can use")
	}
	return rules, skipped + bad, nil
}

// listClient fetches a person's list address: never this device itself or link-local ones.
var listClient = &http.Client{Timeout: time.Minute, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment,
	DialContext: (&net.Dialer{Timeout: 15 * time.Second, Control: safeDialControl}).DialContext}}

func validListURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(s) > 2000 {
		return "", errors.New("the list's address starts with http:// or https://")
	}
	return s, nil
}

// fetchList downloads the list at from to path when it changed since that copy. The copy's time
// stamp is when it was last checked; its ETag is kept beside it. A body that is not a filter
// list (a sign-in page, half a download) never replaces a good copy.
func fetchList(ctx context.Context, cl *http.Client, from, path string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", from, nil)
	if err != nil {
		return err
	}
	_, serr := os.Stat(path)
	if serr == nil {
		if tag, err := os.ReadFile(path + ".etag"); err == nil && len(tag) > 0 {
			req.Header.Set("If-None-Match", string(tag))
		}
	}
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && serr == nil {
		now := time.Now()
		return os.Chtimes(path, now, now)
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("the list's server answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, easyListMax+1))
	if err != nil {
		return err
	}
	if len(b) > easyListMax {
		return errors.New("the list is larger than 30 MB")
	}
	if _, _, err := checkFilterList(b); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(path+".new", path); err != nil {
		return err
	}
	return os.WriteFile(path+".etag", []byte(resp.Header.Get("ETag")), 0o600)
}

func listPath(dir, id string) string { return filepath.Join(dir, "filters", id+".txt") }

// refreshList fetches a list when its copy is missing, a day old, or older than after.
func refreshList(ctx context.Context, cl *http.Client, from, path string, after int64) error {
	easyListMu.Lock()
	defer easyListMu.Unlock()
	if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) < filterStale && st.ModTime().Unix() >= after {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return fetchList(ctx, cl, from, path)
}

// refreshFilters brings every downloaded list up to date; the answer says what failed, by name.
func refreshFilters(ctx context.Context, dir string, after int64, lists []filterList) map[string]error {
	failed := map[string]error{}
	if err := refreshList(ctx, http.DefaultClient, easyListURL, filepath.Join(dir, easyListFile), after); err != nil {
		failed["EasyList"] = err
	}
	for _, l := range lists {
		if l.URL != "" {
			if err := refreshList(ctx, listClient, l.URL, listPath(dir, l.ID), after); err != nil {
				failed[l.Name] = err
			}
		}
	}
	return failed
}

// loadAdblock: the rules of every list, fresh when the servers can be reached, else the copies
// kept from before. warn says which may be old or are missing; err means there are no rules.
func loadAdblock(ctx context.Context, dir string, after int64, lists []filterList) (ab *adblock, warn error, err error) {
	var warns []string
	for name, e := range refreshFilters(ctx, dir, after, lists) {
		warns = append(warns, name+": "+e.Error())
	}
	sort.Strings(warns)
	if len(warns) > 0 {
		warn = errors.New(strings.Join(warns, "; "))
	}
	ab, read := newAdblock(), 0
	file := func(p string) {
		if f, e := os.Open(p); e == nil {
			defer f.Close()
			if ab.read(f) == nil {
				read++
			}
		}
	}
	file(filepath.Join(dir, easyListFile))
	for _, l := range lists {
		if l.URL != "" {
			file(listPath(dir, l.ID))
		} else if ab.read(strings.NewReader(l.Text)) == nil {
			read++
		}
	}
	if read == 0 {
		if warn == nil {
			warn = errors.New("no list could be read")
		}
		return nil, nil, warn
	}
	return ab, warn, nil
}

// adblockLoop keeps the lists up to date on a device that has run a website backup.
func (a *App) adblockLoop() {
	for {
		if _, err := os.Stat(filepath.Join(a.dir, easyListFile)); err == nil {
			cfg, lists := a.webFilters()
			if !cfg.Off {
				for name, err := range refreshFilters(context.Background(), a.dir, cfg.Refresh, lists) {
					log.Printf("filter list %s: %v", name, err)
				}
			}
		}
		time.Sleep(10 * time.Minute)
	}
}

// ---------- the Website backup page's buttons ----------

func (a *App) hWebFilters(w http.ResponseWriter, r *http.Request, c *Ctx) {
	cfg, lists := a.webFilters()
	updated := func(p string) int64 {
		if st, err := os.Stat(p); err == nil {
			return st.ModTime().Unix()
		}
		return 0
	}
	out := []map[string]any{{"id": "easylist", "name": "EasyList", "url": easyListURL, "builtin": true, "updated": updated(filepath.Join(a.dir, easyListFile))}}
	for _, l := range lists {
		x := map[string]any{"id": l.ID, "name": l.Name, "url": l.URL, "rules": l.Rules}
		if l.URL != "" {
			x["updated"] = updated(listPath(a.dir, l.ID))
		}
		out = append(out, x)
	}
	writeJSON(w, 200, map[string]any{"on": !cfg.Off, "lists": out, "node": a.node.NodeID})
}

func (a *App) hWebFiltersSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Action, ID, Name, URL, Text string }
	if !readJSON(w, r, &in) {
		return
	}
	cfg, lists := a.webFilters()
	put := func(id string, v any, del bool) bool {
		a.mu.Lock()
		err := a.sput(c, filterKind, id, v, del)
		a.mu.Unlock()
		if err != nil {
			fail(w, 400, err.Error())
		}
		return err == nil
	}
	switch in.Action {
	case "on", "off":
		cfg.Off = in.Action == "off"
		if put("main", cfg, false) {
			okJSON(w)
		}
	case "update":
		// this device now; the others see the time and fetch theirs again
		cfg.Refresh = time.Now().Unix()
		if !put("main", cfg, false) {
			return
		}
		failed := []string{}
		for name, err := range refreshFilters(r.Context(), a.dir, cfg.Refresh, lists) {
			failed = append(failed, name+": "+err.Error())
		}
		sort.Strings(failed)
		writeJSON(w, 200, map[string]any{"ok": true, "failed": failed})
	case "add":
		if len(lists) >= filterListsMax {
			fail(w, 400, fmt.Sprintf("there is room for %d added lists; remove one first", filterListsMax))
			return
		}
		rec := WebFilterRec{Name: strings.TrimSpace(in.Name), Added: time.Now().Unix()}
		id := "fl-" + randHex(6)
		var body []byte
		if in.URL != "" {
			u, err := validListURL(in.URL)
			if err != nil {
				fail(w, 400, err.Error())
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
			defer cancel()
			if err := fetchList(ctx, listClient, u, listPath(a.dir, id)); err != nil {
				fail(w, 400, err.Error())
				return
			}
			if body, err = os.ReadFile(listPath(a.dir, id)); err != nil {
				fail(w, 500, err.Error())
				return
			}
			rec.URL = u
			if rec.Name == "" {
				x, _ := url.Parse(u)
				rec.Name = x.Host
			}
		} else {
			if len(in.Text) > filterTextMax {
				fail(w, 400, "a list given as text is 512 KB at most; give its address instead")
				return
			}
			body, rec.Text = []byte(in.Text), in.Text
			if rec.Name == "" {
				rec.Name = "My list"
			}
		}
		rules, skipped, err := checkFilterList(body)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		rec.Rules = rules
		if put(id, rec, false) {
			writeJSON(w, 200, map[string]any{"ok": true, "id": id, "rules": rules, "skipped": skipped})
		}
	case "remove":
		for _, l := range lists {
			if l.ID == in.ID {
				if put(l.ID, struct{}{}, true) {
					os.Remove(listPath(a.dir, l.ID))
					os.Remove(listPath(a.dir, l.ID) + ".etag")
					okJSON(w)
				}
				return
			}
		}
		fail(w, 404, "no such list")
	default:
		fail(w, 400, "unknown action")
	}
}
