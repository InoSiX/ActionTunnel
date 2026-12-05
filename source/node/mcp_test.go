package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var (
	tokGood = strings.Repeat("a1", 32)
	tokOff  = strings.Repeat("b2", 32)
)

func mcpTestApp(t *testing.T) (*App, http.Handler) {
	t.Helper()
	a := &App{db: SiteDB{Recs: map[string]*Record{}}, sessions: map[string]*Session{}}
	a.node.NodeID, a.node.SiteID, a.node.SiteName, a.node.Name = "n1", "site1", "Home", "PC"
	put := func(kind, id string, v any) {
		b, _ := json.Marshal(v)
		a.db.Recs[rkey(kind, id)] = &Record{Kind: kind, ID: id, Ver: 1, Data: b}
	}
	put("user", "alice", UserRec{Name: "alice", Status: "active", Perms: map[string][]string{}})
	put("user", "bob", UserRec{Name: "bob", Status: "disabled"})
	put("node", "n1", NodeRec{Name: "PC", Kind: "node", OS: "windows"})
	for tok, user := range map[string]string{tokGood: "alice", tokOff: "bob"} {
		a.sessions[tok] = &Session{Token: tok, User: user, Kind: "web", Exp: time.Now().Add(time.Hour)}
	}
	return a, a.routes()
}

func mcpPost(h http.Handler, tok, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	r.RemoteAddr = "192.168.1.5:5000"
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestMCPAuth(t *testing.T) {
	_, h := mcpTestApp(t)
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	if w := mcpPost(h, "", ping); w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("no token: %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}
	if w := mcpPost(h, "nope", ping); w.Code != 401 {
		t.Fatalf("bad token: %d", w.Code)
	}
	if w := mcpPost(h, tokOff, ping); w.Code != 401 {
		t.Fatalf("disabled account: %d", w.Code)
	}
	if w := mcpPost(h, tokGood, ping, "Origin", "https://evil.example"); w.Code != 403 {
		t.Fatalf("web page origin: %d", w.Code)
	}
	// a browser cookie alone is not enough
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(ping))
	r.RemoteAddr = "192.168.1.5:5000"
	r.AddCookie(&http.Cookie{Name: "at_session", Value: tokGood})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("cookie: %d", w.Code)
	}
	if w := mcpPost(h, tokGood, ping); w.Code != 200 {
		t.Fatalf("good token: %d %s", w.Code, w.Body)
	}
}

func TestMCPProtocol(t *testing.T) {
	_, h := mcpTestApp(t)
	var resp struct {
		Result map[string]any
		Error  *struct {
			Code    int
			Message string
		}
	}
	call := func(body string) *httptest.ResponseRecorder {
		resp.Result, resp.Error = nil, nil
		w := mcpPost(h, tokGood, body)
		if w.Code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("%s: %v", w.Body, err)
			}
		}
		return w
	}
	call(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	if resp.Result["protocolVersion"] != "2025-06-18" || resp.Result["capabilities"].(map[string]any)["tools"] == nil {
		t.Fatalf("initialize: %+v", resp.Result)
	}
	if w := call(`{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != 202 {
		t.Fatalf("notification: %d", w.Code)
	}
	call(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools := resp.Result["tools"].([]any)
	names := map[string]bool{}
	for _, x := range tools {
		m := x.(map[string]any)
		names[m["name"].(string)] = true
		if m["inputSchema"].(map[string]any)["type"] != "object" {
			t.Fatalf("schema of %v", m["name"])
		}
	}
	for _, n := range []string{"whoami", "list_devices", "list_files", "start_transfer", "power", "wake_device"} {
		if !names[n] {
			t.Fatalf("missing tool %s", n)
		}
	}
	// whoami goes through /api/me as the caller
	call(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"whoami","arguments":{}}}`)
	txt := resp.Result["content"].([]any)[0].(map[string]any)["text"].(string)
	if resp.Result["isError"] != false || !strings.Contains(txt, `"user":"alice"`) {
		t.Fatalf("whoami: %+v", resp.Result)
	}
	// list_devices trims /api/site
	call(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_devices"}}`)
	txt = resp.Result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(txt, `"devices":[{`) || !strings.Contains(txt, `"name":"PC"`) || strings.Contains(txt, `"fp"`) {
		t.Fatalf("list_devices: %s", txt)
	}
	// permission errors come back as tool errors, not protocol errors
	call(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"power","arguments":{"device":"n1","action":"shutdown"}}}`)
	if resp.Result["isError"] != true {
		t.Fatalf("power without permission: %+v", resp.Result)
	}
	call(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"power","arguments":{"device":"n1"}}}`)
	if resp.Result["isError"] != true || !strings.Contains(resp.Result["content"].([]any)[0].(map[string]any)["text"].(string), "action") {
		t.Fatalf("missing argument: %+v", resp.Result)
	}
	call(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"nope"}}`)
	if resp.Error == nil || resp.Error.Code != -32602 {
		t.Fatalf("unknown tool: %+v", resp)
	}
	call(`{"jsonrpc":"2.0","id":8,"method":"resources/list"}`)
	if resp.Error == nil || resp.Error.Code != -32601 {
		t.Fatalf("unknown method: %+v", resp)
	}
	if w := call(`not json`); w.Code != 400 {
		t.Fatalf("parse error: %d", w.Code)
	}
}
