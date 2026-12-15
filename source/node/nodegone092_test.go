package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// A removed device keeps its name: removal records carry it, recovery orders list it, and
// a removal without a name reads "Removed device" instead of the 16-character ID.
func TestRemovedDeviceKeepsName(t *testing.T) {
	a, _ := mcpTestApp(t)
	put := func(kind, id string, v any, del bool) {
		b, _ := json.Marshal(v)
		a.db.Recs[rkey(kind, id)] = &Record{Kind: kind, ID: id, Ver: 1, Data: b, Del: del}
	}
	put("node", "aaaaaaaaaaaaaaaa", NodeRec{Name: "SiX-ROG"}, false)
	a.mu.Lock()
	g := a.nodeTombLocked("aaaaaaaaaaaaaaaa")
	a.mu.Unlock()
	if g.Name != "SiX-ROG" {
		t.Fatalf("tomb name %q", g.Name)
	}
	put("node", "aaaaaaaaaaaaaaaa", g, true)
	put("node", "bbbbbbbbbbbbbbbb", struct{}{}, true) // removed before 0.9.2
	if n := a.nodeNameOf("aaaaaaaaaaaaaaaa"); n != "SiX-ROG (removed)" {
		t.Fatalf("name %q", n)
	}
	if n := a.nodeNameOf("bbbbbbbbbbbbbbbb"); n != "Removed device" {
		t.Fatalf("old removal %q", n)
	}
	if n := a.nodeNameOf("cccccccccccccccc"); n != "cccccccccccccccc" {
		t.Fatalf("unknown id %q", n)
	}
}

// A phone the cluster no longer knows is told so, with a flag the app uses to offer pairing again.
func TestLoginUnpairedFlag(t *testing.T) {
	a, h := mcpTestApp(t)
	a.fails = map[string]*failRec{}
	r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"user":"six","password":"x","kind":"app"}`))
	r.RemoteAddr = "192.168.1.5:5000"
	r.Header.Set("X-AT", "1")
	r.Header.Set("X-AT-Device", "d-gone:secret")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var o struct {
		Unpaired bool
		Error    string
	}
	json.Unmarshal(w.Body.Bytes(), &o)
	if w.Code != 401 || !o.Unpaired || !strings.Contains(o.Error, "Pair it again") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
