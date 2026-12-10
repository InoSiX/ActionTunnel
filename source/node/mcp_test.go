package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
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

func mcpText(t *testing.T, w *httptest.ResponseRecorder) (string, bool) {
	t.Helper()
	var resp struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || len(resp.Result.Content) == 0 {
		t.Fatalf("%d %s: %v", w.Code, w.Body, err)
	}
	return resp.Result.Content[0].Text, resp.Result.IsError
}

func mcpTool1(name string) *mcpTool {
	for _, t := range mcpTools {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// 0.8.2: a blank device must not address the device answering (a power command included)
func TestMCPBlankArguments(t *testing.T) {
	_, h := mcpTestApp(t)
	for _, args := range []string{
		`{"device":"","action":"shutdown"}`, `{"device":"   ","action":"restart"}`, `{"device":null,"action":"sleep"}`,
	} {
		w := mcpPost(h, tokGood, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"power","arguments":`+args+`}}`)
		if txt, isErr := mcpText(t, w); !isErr || txt != "missing argument: device" {
			t.Fatalf("%s: %q %v", args, txt, isErr)
		}
	}
	w := mcpPost(h, tokGood, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"device_info","arguments":{"device":" "}}}`)
	if txt, isErr := mcpText(t, w); !isErr || !strings.Contains(txt, "device") {
		t.Fatalf("device_info: %q", txt)
	}
	w = mcpPost(h, tokGood, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"start_transfer","arguments":{"sources":[],"destination":"n/n1/Docs"}}}`)
	if txt, isErr := mcpText(t, w); !isErr || txt != "missing argument: sources" {
		t.Fatalf("empty sources: %q", txt)
	}
	for _, d := range []string{"-5", "2.5"} {
		w = mcpPost(h, tokGood, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"power","arguments":{"device":"n1","action":"lock","delay":`+d+`}}}`)
		if txt, isErr := mcpText(t, w); !isErr || !strings.Contains(txt, "delay") {
			t.Fatalf("delay %s: %q", d, txt)
		}
	}
}

// every tool reaches the route, device and body it should
func TestMCPToolRoutes(t *testing.T) {
	type seen struct{ method, path, node, body string }
	var got seen
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = seen{r.Method, r.URL.RequestURI(), r.Header.Get("X-AT-Node"), string(b)}
		if r.Header.Get("Authorization") != "Bearer "+tokGood {
			t.Errorf("%s without the caller's token", r.URL.Path)
		}
		w.Write([]byte(`{"ok":true}`))
	})
	orig := httptest.NewRequest("POST", "/mcp", nil)
	orig.Header.Set("Authorization", "Bearer "+tokGood)
	for _, c := range []struct {
		tool string
		args map[string]any
		want seen
	}{
		{"device_info", map[string]any{"device": "n2"}, seen{"GET", "/api/sysinfo", "n2", ""}},
		{"list_files", map[string]any{"location": "n/n2/Docs/a b"}, seen{"GET", "/api/fs/list?loc=n%2Fn2%2FDocs%2Fa+b", "", ""}},
		{"start_transfer", map[string]any{"sources": []any{"n/n1/Docs/x"}, "destination": "s/gd/Backup"},
			seen{"POST", "/api/jobs", "", `"src":["n/n1/Docs/x"],"dst":"s/gd/Backup","mode":"copy","conflict":"skip"`}},
		{"start_transfer", map[string]any{"sources": []any{"n/n1/a"}, "destination": "n/n2/b", "mode": "move", "conflict": "newer", "verify": true, "wake": true},
			seen{"POST", "/api/jobs", "", `"mode":"move","conflict":"newer","verify":true,"bwKb":0,"wake":true`}},
		{"control_transfer", map[string]any{"id": "j1", "device": "n2", "action": "pause"}, seen{"POST", "/api/jobs/action", "", `{"Action":"pause","ID":"j1","Node":"n2"}`}},
		{"wake_device", map[string]any{"device": "n3"}, seen{"POST", "/api/wake", "", `{"ID":"n3"}`}},
		{"power", map[string]any{"device": "n2", "action": "restart", "delay": 30.0}, seen{"POST", "/api/power", "n2", `{"Action":"restart","Client":"MCP","Delay":30}`}},
	} {
		if _, err := mcpTool1(c.tool).run(nil, h, orig, c.args); err != nil {
			t.Fatalf("%s: %v", c.tool, err)
		}
		if got.method != c.want.method || got.path != c.want.path || got.node != c.want.node || !strings.Contains(got.body, c.want.body) {
			t.Fatalf("%s: got %+v, want %+v", c.tool, got, c.want)
		}
	}
}

// 0.8.2: cloud storage ignores the range and streams the whole file. The reply stops at
// 100 KB and the copy is cancelled instead of the whole file landing in memory.
func TestMCPReadFileCapped(t *testing.T) {
	written := 0
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := []byte(strings.Repeat("é", 32<<10))            // 64 KB, two bytes a character
		for i := 0; i < 1000 && r.Context().Err() == nil; i++ { // 64 MB if never stopped
			n, err := w.Write(chunk)
			written += n
			if err != nil {
				return
			}
		}
	})
	orig := httptest.NewRequest("POST", "/mcp", nil)
	out, err := mcpTool1("read_file").run(nil, h, orig, map[string]any{"location": "s/gd/big.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if written > mcpMaxText {
		t.Fatalf("handler wrote %d bytes, more than %d", written, mcpMaxText)
	}
	if !strings.HasSuffix(out, mcpCutMark) || !utf8.ValidString(out) || len(out) > mcpMaxText+len(mcpCutMark) {
		t.Fatalf("reply: %d bytes, valid %v, tail %q", len(out), utf8.ValidString(out), out[len(out)-20:])
	}
}

func TestMCPReadFileLocal(t *testing.T) {
	a, h := mcpTestApp(t)
	dir := t.TempDir()
	a.node.Folders = []Folder{{Name: "Docs", Path: dir}}
	u := UserRec{Name: "alice", Status: "active", Perms: map[string][]string{"files.read": {"*"}}, Folders: []string{"*"}}
	b, _ := json.Marshal(u)
	a.db.Recs[rkey("user", "alice")].Data = b
	os.WriteFile(filepath.Join(dir, "note.txt"), []byte("hello ünïcode"), 0o644)
	os.WriteFile(filepath.Join(dir, "big.txt"), []byte("x"+strings.Repeat("é", 200<<10)), 0o644) // a character cut at 100 KB
	os.WriteFile(filepath.Join(dir, "pic.bin"), []byte{0x89, 'P', 'N', 'G', 0, 0, 0, 0x0d}, 0o644)
	read := func(name string) (string, bool) {
		return mcpText(t, mcpPost(h, tokGood, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_file","arguments":{"location":"n/n1/Docs/`+name+`"}}}`))
	}
	if txt, isErr := read("note.txt"); isErr || txt != "hello ünïcode" {
		t.Fatalf("note: %q %v", txt, isErr)
	}
	if txt, isErr := read("big.txt"); isErr || len(txt) < mcpMaxText-4 || len(txt) > mcpMaxText || !utf8.ValidString(txt) {
		t.Fatalf("big: %d bytes, error %v, valid %v", len(txt), isErr, utf8.ValidString(txt))
	}
	if txt, isErr := read("pic.bin"); !isErr || !(strings.Contains(txt, "not a text file") || strings.Contains(txt, "may not download")) {
		t.Fatalf("binary: %q %v", txt, isErr)
	}
}

func TestMCPSameHostOrigin(t *testing.T) {
	_, h := mcpTestApp(t)
	// httptest requests are for host example.com
	if w := mcpPost(h, tokGood, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, "Origin", "https://example.com"); w.Code != 200 {
		t.Fatalf("same host: %d", w.Code)
	}
}
