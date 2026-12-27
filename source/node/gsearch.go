package main

import (
	"net/http"
	"path"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The search box in the title bar (0.9.2) finds tabs, settings and files. Tabs and settings
// are found by the page itself; files come from here: the folder indexes the Cluster Master
// keeps of every device (files.go, liveindex.go), so files of a device that sleeps are found
// too. A device that is not the Cluster Master asks it, and answers from its own copies when
// the Cluster Master does not answer. Only folders the account may open are searched.

type fileHit struct {
	Node   string `json:"node"`
	Device string `json:"device"`
	Folder string `json:"folder"`
	Path   string `json:"path"` // below the folder, starting with "/"
	Name   string `json:"name"`
	Dir    bool   `json:"dir,omitempty"`
	Size   int64  `json:"size,omitempty"`
	Mod    int64  `json:"mod,omitempty"`
	Online bool   `json:"online"`
	rank   int
}

const searchMaxHits = 40

func (a *App) hSearchFiles(w http.ResponseWriter, r *http.Request, c *Ctx) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) < 2 {
		writeJSON(w, 200, map[string]any{"results": []fileHit{}})
		return
	}
	// 0.9.4: the Primary or Secondary Cluster Master answers: they keep every device's index
	// (the page asks again with local=1, this device's own, if that fails)
	if !c.Proxied {
		a.mu.Lock()
		k := a.onlineKeeperLocked()
		a.mu.Unlock()
		if a.ixForward(w, r, c, k) {
			return
		}
	}
	writeJSON(w, 200, map[string]any{"results": a.searchFileIndexes(c, q, searchMaxHits), "from": a.node.NodeID})
}

// searchFileIndexes: names that hold every word of q, best matches first.
func (a *App) searchFileIndexes(c *Ctx, q string, max int) []fileHit {
	// a * is a gap, as in the Files filter: "*room" finds Backroom
	words := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return r == '*' || unicode.IsSpace(r) })
	if len(words) == 0 {
		return []fileHit{}
	}
	type src struct {
		id, name string
		online   bool
		folders  map[string]bool
	}
	var srcs []src
	a.mu.Lock()
	for _, rr := range a.recList("node") {
		if a.ix.meta(rr.ID) == nil || !c.U.can("files.read", rr.ID) {
			continue
		}
		n := decode[NodeRec](rr)
		if n == nil {
			continue
		}
		ok := map[string]bool{}
		for _, f := range n.Folders {
			if !strings.HasPrefix(f, pcSourcePrefix) && c.U.folderOK(rr.ID, f) && scopeCovers(c.Scope, Loc{Kind: "n", ID: rr.ID, Folder: f}) {
				ok[f] = true
			}
		}
		if len(ok) > 0 {
			srcs = append(srcs, src{rr.ID, n.Name, rr.ID == a.node.NodeID || a.isOnline(rr.ID), ok})
		}
	}
	hidden := a.hiddenBackupsLocked(c.U)
	pcDests := a.pcDestsLocked() // browsed on the Backups page, not found by search
	a.mu.Unlock()

	out := []fileHit{}
	worst := -1 // rank of the worst hit kept once out is full
	for _, s := range srcs {
		for f := range s.folders {
			// read from disk a piece at a time (0.9.4): nothing of the index stays in memory
			a.ix.scan(s.id, f, func(e IndexEntry) bool {
				folder, rest, ok := strings.Cut(e.P, "/")
				if !ok || rest == "" || e.H {
					return true
				}
				if hidden(s.id, e.P) || inPCDest(pcDests, "n/"+s.id+"/"+e.P) {
					return true
				}
				name := path.Base(rest)
				rank := matchRank(strings.ToLower(name), words)
				if rank < 0 {
					return true
				}
				rank = rank*1000 + min(len(name), 999)
				if worst >= 0 && len(out) >= max*4 && rank >= worst {
					return true
				}
				out = append(out, fileHit{Node: s.id, Device: s.name, Folder: folder, Path: "/" + rest, Name: name, Dir: e.D, Size: e.S, Mod: e.M, Online: s.online, rank: rank})
				if len(out) >= max*8 { // keep the best, so a common word does not hold everything
					sortHits(out)
					out = out[:max*4]
					worst = out[len(out)-1].rank
				}
				return true
			})
		}
	}
	sortHits(out)
	if len(out) > max {
		out = out[:max]
	}
	return out
}

func sortHits(h []fileHit) {
	sort.SliceStable(h, func(i, j int) bool {
		if h[i].rank != h[j].rank {
			return h[i].rank < h[j].rank
		}
		return h[i].Path < h[j].Path
	})
}

// matchRank: -1 when a word is missing; lower is better (whole name, start of the name,
// start of a word in the name, anywhere).
func matchRank(name string, words []string) int {
	best := 3
	for _, w := range words {
		k := strings.Index(name, w)
		if k < 0 {
			return -1
		}
		r := 3
		switch {
		case name == w || strings.TrimSuffix(name, path.Ext(name)) == w:
			r = 0
		case k == 0:
			r = 1
		case wordStart(name, w):
			r = 2
		}
		best = min(best, r)
	}
	return best
}

func wordStart(name, w string) bool {
	for i := 0; ; {
		k := strings.Index(name[i:], w)
		if k < 0 {
			return false
		}
		k += i
		if k == 0 || strings.ContainsRune(" ._-()[]", rune(name[k-1])) {
			return true
		}
		i = k + 1
	}
}
