package main

// Ad blocking for website backups, with EasyList (https://easylist.to). The list is fetched the
// first time a backup needs it, kept in the data folder and refreshed once a day; it is not
// shipped with Action Tunnel. This file reads the list's Adblock Plus rules: which requests
// are blocked (also inside the backup's browser) and which parts of a saved page are hidden.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

var easyListURL = "https://easylist.to/easylist/easylist.txt"

const (
	easyListFile   = "easylist.txt"
	easyListMaxAge = 24 * time.Hour
	easyListMax    = 30 << 20
)

var easyListMu sync.Mutex // one download at a time

// ---------- the list on disk ----------

// fetchEasyList downloads the list when it changed since the copy at path. The copy's time
// stamp is when it was last checked; etag is kept beside it.
func fetchEasyList(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", easyListURL, nil)
	if err != nil {
		return err
	}
	_, serr := os.Stat(path)
	if serr == nil {
		if tag, err := os.ReadFile(path + ".etag"); err == nil && len(tag) > 0 {
			req.Header.Set("If-None-Match", string(tag))
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && serr == nil {
		now := time.Now()
		return os.Chtimes(path, now, now)
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("the EasyList server answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, easyListMax+1))
	if err != nil {
		return err
	}
	// a sign-in page or a half download must not replace a good list
	if len(b) > easyListMax || !bytes.HasPrefix(bytes.TrimLeft(b, "\ufeff \r\n"), []byte("[Adblock")) || !bytes.Contains(b, []byte("\n||")) {
		return errors.New("what came back is not EasyList")
	}
	if err := os.WriteFile(path+".new", b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(path+".new", path); err != nil {
		return err
	}
	return os.WriteFile(path+".etag", []byte(resp.Header.Get("ETag")), 0o600)
}

// refreshEasyList checks for a newer list when the copy is missing or a day old.
func refreshEasyList(ctx context.Context, dir string) error {
	easyListMu.Lock()
	defer easyListMu.Unlock()
	path := filepath.Join(dir, easyListFile)
	if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) < easyListMaxAge {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return fetchEasyList(ctx, path)
}

// loadAdblock: the rules, fresh when the list server can be reached, else the copy kept from
// before. warn says why the copy may be old.
func loadAdblock(ctx context.Context, dir string) (ab *adblock, warn error, err error) {
	warn = refreshEasyList(ctx, dir)
	f, err := os.Open(filepath.Join(dir, easyListFile))
	if err != nil {
		if warn != nil {
			err = warn
		}
		return nil, nil, err
	}
	defer f.Close()
	ab, err = parseAdblock(f)
	return ab, warn, err
}

// adblockLoop keeps the list up to date on a device that has run a website backup.
func (a *App) adblockLoop() {
	for {
		if _, err := os.Stat(filepath.Join(a.dir, easyListFile)); err == nil {
			if err := refreshEasyList(context.Background(), a.dir); err != nil {
				log.Printf("EasyList update: %v", err)
			}
		}
		time.Sleep(time.Hour)
	}
}

// ---------- the rules ----------

const (
	abScript = 1 << iota
	abImage
	abStylesheet
	abObject
	abXHR
	abSubdocument
	abMedia
	abFont
	abWebsocket
	abPing
	abOther
	abAllTypes = 1<<iota - 1
)

var abTypes = map[string]int{"script": abScript, "image": abImage, "stylesheet": abStylesheet, "object": abObject, "xmlhttprequest": abXHR,
	"subdocument": abSubdocument, "media": abMedia, "font": abFont, "websocket": abWebsocket, "ping": abPing, "other": abOther}

type abRule struct {
	parts                 []string // the pattern between its "*"s
	domain, start, end    bool     // ||, |…, …|
	matchCase             bool
	types                 int
	third                 int8 // 1: only third-party, -1: only first-party
	inDomains, notDomains []string
}

type abIndex map[string][]*abRule // by one word every matching address has

type adblock struct {
	block, allow abIndex
	noDoc        []*abRule // exceptions for a whole page ($document)
	noHide       []*abRule // $elemhide, $generichide
	noGeneric    []*abRule
	hideAll      []string // selectors hidden everywhere
	hideFor      map[string][]string
	showFor      map[string]map[string]bool // exceptions; "" is everywhere
	notFor       map[string]map[string]bool // a generic selector's excluded domains
}

func parseAdblock(r io.Reader) (*adblock, error) {
	ab := &adblock{block: abIndex{}, allow: abIndex{}, hideFor: map[string][]string{}, showFor: map[string]map[string]bool{}, notFor: map[string]map[string]bool{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		ab.add(strings.TrimSpace(sc.Text()))
	}
	return ab, sc.Err()
}

func (ab *adblock) add(line string) {
	if line == "" || line[0] == '!' || line[0] == '[' {
		return
	}
	if i := strings.IndexByte(line, '#'); i >= 0 {
		rest := line[i:]
		for _, sep := range []string{"##", "#@#"} {
			if strings.HasPrefix(rest, sep) {
				ab.addHide(line[:i], rest[len(sep):], sep == "#@#")
				return
			}
		}
		if strings.HasPrefix(rest, "#?#") || strings.HasPrefix(rest, "#$#") {
			return
		}
	}
	exc := strings.HasPrefix(line, "@@")
	if exc {
		line = line[2:]
	}
	opts := ""
	if i := strings.LastIndexByte(line, '$'); i >= 0 {
		line, opts = line[:i], line[i+1:]
	}
	if len(line) > 1 && line[0] == '/' && line[len(line)-1] == '/' { // regular expressions: not read
		return
	}
	ru := &abRule{}
	yes, no := 0, 0
	document, elemhide, generichide := false, false, false
	if opts != "" {
		for _, o := range strings.Split(opts, ",") {
			not := strings.HasPrefix(o, "~")
			o = strings.TrimPrefix(o, "~")
			switch {
			case abTypes[o] != 0 && not:
				no |= abTypes[o]
			case abTypes[o] != 0:
				yes |= abTypes[o]
			case o == "third-party":
				ru.third = 1
				if not {
					ru.third = -1
				}
			case o == "match-case":
				ru.matchCase = true
			case strings.HasPrefix(o, "domain="):
				for _, d := range strings.Split(o[len("domain="):], "|") {
					if strings.HasPrefix(d, "~") {
						ru.notDomains = append(ru.notDomains, strings.ToLower(d[1:]))
					} else {
						ru.inDomains = append(ru.inDomains, strings.ToLower(d))
					}
				}
			case o == "document" && exc:
				document = true
			case o == "elemhide" && exc:
				elemhide = true
			case o == "generichide" && exc:
				generichide = true
			case o == "popup": // windows that open by themselves: nothing to save
			default: // csp, rewrite, redirect…: a rule that does something else than block
				return
			}
		}
	}
	switch {
	case yes != 0:
		ru.types = yes &^ no
	case no != 0:
		ru.types = abAllTypes &^ no
	case strings.Contains(opts, "popup") || document || elemhide || generichide:
		ru.types = 0
	default:
		ru.types = abAllTypes
	}
	if ru.types == 0 && !document && !elemhide && !generichide {
		return
	}
	if strings.HasPrefix(line, "||") {
		ru.domain, line = true, line[2:]
	} else if strings.HasPrefix(line, "|") {
		ru.start, line = true, line[1:]
	}
	if strings.HasSuffix(line, "|") {
		ru.end, line = true, line[:len(line)-1]
	}
	if !ru.matchCase {
		line = strings.ToLower(line)
	}
	// a rule for everything, limited by nothing, would block whole sites
	if strings.Trim(line, "*^|") == "" && len(ru.inDomains) == 0 {
		return
	}
	ru.parts = strings.Split(line, "*")
	if document {
		ab.noDoc = append(ab.noDoc, ru)
	}
	if elemhide {
		ab.noHide = append(ab.noHide, ru)
	}
	if generichide {
		ab.noGeneric = append(ab.noGeneric, ru)
	}
	if ru.types == 0 {
		return
	}
	idx := ab.block
	if exc {
		idx = ab.allow
	}
	w := ruleWord(line, ru)
	idx[w] = append(idx[w], ru)
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '%'
}

// ruleWord: a whole word of the pattern that is also a whole word of every address it matches.
func ruleWord(p string, ru *abRule) string {
	p = strings.ToLower(p)
	best := ""
	for i := 0; i < len(p); {
		if !isWordByte(p[i]) {
			i++
			continue
		}
		j := i
		for j < len(p) && isWordByte(p[j]) {
			j++
		}
		left := i > 0 && p[i-1] != '*' || i == 0 && (ru.domain || ru.start)
		right := j < len(p) && p[j] != '*' || j == len(p) && ru.end
		if w := p[i:j]; left && right && len(w) > len(best) && w != "http" && w != "https" && w != "www" && w != "com" {
			best = w
		}
		i = j
	}
	return best
}

func isSep(c byte) bool {
	return !(isWordByte(c) || c >= 'A' && c <= 'Z' || c == '_' || c == '-' || c == '.')
}

// partAt: where part ends when it starts at s[i]; -1 when it does not. "^" is a separator or
// the end of the address.
func partAt(s, part string, i int) int {
	for k := 0; k < len(part); k++ {
		switch {
		case part[k] == '^' && i == len(s):
		case i >= len(s):
			return -1
		case part[k] == '^' && isSep(s[i]), part[k] == s[i]:
			i++
		default:
			return -1
		}
	}
	return i
}

func (ru *abRule) matchURL(s string, hostStart, hostEnd int) bool {
	pos := 0
	for n, part := range ru.parts {
		last := n == len(ru.parts)-1
		ok := func(i int) bool {
			e := partAt(s, part, i)
			if e < 0 || last && ru.end && e != len(s) {
				return false
			}
			pos = e
			return true
		}
		found := false
		switch {
		case n == 0 && ru.domain:
			for i := hostStart; i < hostEnd && !found; i++ {
				if i == hostStart || s[i-1] == '.' {
					found = ok(i)
				}
			}
		case n == 0 && ru.start:
			found = ok(0)
		default:
			for i := pos; i <= len(s) && !found; i++ {
				found = ok(i)
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func underDomain(host string, list []string) bool {
	for _, d := range list {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// abRequest: one address a page asks for.
type abRequest struct {
	url, lower, page string // page: the host of the page that asks
	hostStart, end   int
	typ              int
	third            bool
}

func siteOf(h string) string {
	if s, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
		return s
	}
	return h
}

func newABRequest(u, page *url.URL, typ int) *abRequest {
	s := u.String()
	host := strings.ToLower(u.Host)
	lower := strings.ToLower(s)
	r := &abRequest{url: s, lower: lower, typ: typ}
	r.hostStart = max(0, strings.Index(lower, "://")+3)
	if u.User != nil {
		r.hostStart = max(0, strings.Index(lower, "@")+1)
	}
	r.end = min(len(lower), r.hostStart+len(host))
	if page != nil {
		r.page = strings.ToLower(page.Hostname())
		r.third = siteOf(r.page) != siteOf(strings.ToLower(u.Hostname()))
	}
	return r
}

func (ru *abRule) match(r *abRequest) bool {
	if r.typ != 0 && ru.types&r.typ == 0 || ru.third == 1 && !r.third || ru.third == -1 && r.third {
		return false
	}
	if len(ru.inDomains) > 0 && !underDomain(r.page, ru.inDomains) || underDomain(r.page, ru.notDomains) {
		return false
	}
	s := r.lower
	if ru.matchCase {
		s = r.url
	}
	return ru.matchURL(s, r.hostStart, r.end)
}

func (idx abIndex) match(r *abRequest) bool {
	try := func(w string) bool {
		for _, ru := range idx[w] {
			if ru.match(r) {
				return true
			}
		}
		return false
	}
	s := r.lower
	for i := 0; i < len(s); {
		if !isWordByte(s[i]) {
			i++
			continue
		}
		j := i
		for j < len(s) && isWordByte(s[j]) {
			j++
		}
		if try(s[i:j]) {
			return true
		}
		i = j
	}
	return try("")
}

// pageExcepted: an exception that covers the page itself.
func pageExcepted(rules []*abRule, page *url.URL) bool {
	if page == nil {
		return false
	}
	r := newABRequest(page, page, 0)
	for _, ru := range rules {
		if ru.match(r) {
			return true
		}
	}
	return false
}

// blocked: page asks for u as typ (abScript…).
func (ab *adblock) blocked(u, page *url.URL, typ int) bool {
	if ab == nil || u == nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "ws" && u.Scheme != "wss") {
		return false
	}
	r := newABRequest(u, page, typ)
	return ab.block.match(r) && !ab.allow.match(r) && !pageExcepted(ab.noDoc, page)
}

// ---------- hiding what is left of an ad ----------

// addHide takes a "hide this" rule. The list comes from outside and ends up inside saved
// pages, so only a plain selector is taken: nothing that could close the style block.
func (ab *adblock) addHide(domains, sel string, show bool) {
	sel = strings.TrimSpace(sel)
	if sel == "" || strings.ContainsAny(sel, "{}<\\@") || strings.Contains(sel, "/*") || strings.HasPrefix(sel, "+js") || strings.HasPrefix(sel, "^") ||
		strings.Contains(sel, ":-abp-") || strings.Contains(sel, ":has-text") || strings.Contains(sel, ":contains(") || strings.Contains(sel, ":xpath(") || strings.Contains(sel, ":style(") ||
		strings.Count(sel, `"`)%2 != 0 || strings.Count(sel, "'")%2 != 0 || strings.Count(sel, "(") != strings.Count(sel, ")") || strings.Count(sel, "[") != strings.Count(sel, "]") {
		return
	}
	var in, not []string
	for _, d := range strings.Split(domains, ",") {
		d = strings.ToLower(strings.TrimSpace(d))
		if strings.HasPrefix(d, "~") {
			not = append(not, d[1:])
		} else if d != "" {
			in = append(in, d)
		}
	}
	mark := func(m map[string]map[string]bool, d string) {
		if m[sel] == nil {
			m[sel] = map[string]bool{}
		}
		m[sel][d] = true
	}
	switch {
	case show && len(in) == 0:
		mark(ab.showFor, "")
	case show:
		for _, d := range in {
			mark(ab.showFor, d)
		}
	default:
		for _, d := range not {
			mark(ab.notFor, d)
		}
		if len(in) == 0 {
			ab.hideAll = append(ab.hideAll, sel)
		}
		for _, d := range in {
			ab.hideFor[d] = append(ab.hideFor[d], sel)
		}
	}
}

func domainChain(host string) []string {
	var out []string
	for host != "" {
		out = append(out, host)
		_, rest, ok := strings.Cut(host, ".")
		if !ok {
			break
		}
		host = rest
	}
	return out
}

func (ab *adblock) shown(sel string, chain []string) bool {
	x, n := ab.showFor[sel], ab.notFor[sel]
	if x[""] {
		return true
	}
	for _, d := range chain {
		if x[d] || n[d] {
			return true
		}
	}
	return false
}

// hideCSS writes the style rules for a page on host: generic ones (for any site) or the
// host's own. One rule each, so a selector a browser cannot read loses only itself.
func (ab *adblock) hideCSS(host string, generic bool) string {
	chain := domainChain(strings.ToLower(host))
	var sels []string
	if generic {
		sels = ab.hideAll
	} else {
		for _, d := range chain {
			sels = append(sels, ab.hideFor[d]...)
		}
	}
	var b strings.Builder
	for _, s := range sels {
		if !ab.shown(s, chain) {
			b.WriteString(s + "{display:none!important}\n")
		}
	}
	return b.String()
}
