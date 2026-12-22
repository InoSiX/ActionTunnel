package main

// Ad blocking inside a website backup: what is not downloaded, what the backup's browser does
// not load, and what the saved pages hide.

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const adblockCSS = "_adblock.css"

// openAdblock loads the filter lists for this backup, unless filters are off. Without them the
// backup goes on, and says so.
func (m *mirror) openAdblock(a *App) {
	cfg, lists := a.webFilters()
	if cfg.Off {
		return
	}
	ab, warn, err := loadAdblock(context.Background(), a.dir, cfg.Refresh, lists)
	m.q.set(m.j, func() {
		switch {
		case err != nil:
			m.j.logf("ads are not blocked: the filter lists could not be fetched: %v", err)
		case warn != nil:
			m.j.logf("blocking ads, but not every list is up to date: %v", warn)
		default:
			m.j.logf("blocking ads with EasyList and %d added lists", len(lists))
		}
	})
	m.ab = ab
}

// adBlocked says whether page's request for u is an ad, and counts it.
func (m *mirror) adBlocked(u, page *url.URL, typ int) bool {
	// the address the person asked to save is never blocked
	if m.ab == nil || u == nil || (m.root != nil && keyOf(u) == keyOf(m.root)) || !m.ab.blocked(u, page, typ) {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ads == nil {
		m.ads = map[string]bool{}
	}
	m.ads[keyOf(u)] = true
	return true
}

// assetType: what kind of request a page's tag makes.
func assetType(n *html.Node, attr string) int {
	switch n.Data {
	case "script":
		return abScript
	case "img", "input", "image", "use":
		return abImage
	case "iframe", "frame":
		return abSubdocument
	case "video", "audio", "source", "track":
		if attr == "poster" || (n.Parent != nil && n.Parent.Data == "picture") {
			return abImage
		}
		return abMedia
	case "object", "embed":
		return abObject
	case "link":
		switch r := strings.ToLower(getAttr(n, "rel")); {
		case strings.Contains(r, "stylesheet"):
			return abStylesheet
		case strings.Contains(r, "icon"), strings.Contains(r, "image"):
			return abImage
		case strings.ToLower(getAttr(n, "as")) == "script", strings.Contains(r, "modulepreload"):
			return abScript
		}
	}
	return abOther
}

// hideAds adds the list's hiding rules to a saved page: the ones for every site as one file
// at the top of the copy, the site's own inside the page.
func (m *mirror) hideAds(doc *html.Node, page *url.URL, self string) {
	if m.ab == nil || pageExcepted(m.ab.noDoc, page) || pageExcepted(m.ab.noHide, page) {
		return
	}
	var head *html.Node
	var find func(*html.Node)
	find = func(n *html.Node) {
		if n.Type == html.ElementNode && n.DataAtom == atom.Head && head == nil {
			head = n
		}
		for c := n.FirstChild; c != nil && head == nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	if head == nil {
		return
	}
	host := page.Hostname()
	if !pageExcepted(m.ab.noGeneric, page) {
		// one file for the site; a page elsewhere in scope (a subdomain) uses it too
		m.cssOnce.Do(func() {
			if css := m.ab.hideCSS(m.root.Hostname(), true); css != "" {
				m.cssSaved = m.save(m.base+"/"+adblockCSS, strings.NewReader(css))
			}
		})
		if m.cssSaved {
			head.AppendChild(&html.Node{Type: html.ElementNode, Data: "link", DataAtom: atom.Link, Attr: []html.Attribute{{Key: "rel", Val: "stylesheet"}, {Key: "href", Val: rel(self, adblockCSS)}}})
		}
	}
	if css := m.ab.hideCSS(host, false); css != "" {
		s := &html.Node{Type: html.ElementNode, Data: "style", DataAtom: atom.Style}
		s.AppendChild(&html.Node{Type: html.TextNode, Data: css})
		head.AppendChild(s)
	}
}

// ---------- in the backup's browser ----------

var cdpTypes = map[string]int{"Document": abSubdocument, "Stylesheet": abStylesheet, "Image": abImage, "Media": abMedia, "Font": abFont, "Script": abScript,
	"XHR": abXHR, "Fetch": abXHR, "Ping": abPing, "WebSocket": abWebsocket}

// paused decides about one request the tab holds: an ad fails, everything else goes on.
// The page itself (its own frame's document) is never blocked.
func (t *cdpTab) paused(p json.RawMessage) {
	var e struct {
		RequestID    string `json:"requestId"`
		ResourceType string `json:"resourceType"`
		FrameID      string `json:"frameId"`
		Request      struct {
			URL string `json:"url"`
		} `json:"request"`
	}
	if json.Unmarshal(p, &e) != nil {
		return
	}
	t.mu.Lock()
	page, frame, block := t.pageURL, t.frame, t.block
	t.mu.Unlock()
	method, params := "Fetch.continueRequest", map[string]any{"requestId": e.RequestID}
	mainDoc := e.ResourceType == "Document" && (frame == "" || e.FrameID == frame)
	if u, err := url.Parse(e.Request.URL); err == nil && block != nil && !mainDoc {
		typ := cdpTypes[e.ResourceType]
		if typ == 0 {
			typ = abOther
		}
		if block(u, page, typ) {
			method, params["errorReason"] = "Fetch.failRequest", "BlockedByClient"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	t.b.call(ctx, t.session, method, params, nil)
}
