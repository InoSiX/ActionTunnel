package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDropDirectLinkRequest(t *testing.T) {
	a, c := newDropTestApp(t)
	resetDropLiveAndTunnels(t, a)
	src := filepath.Join(t.TempDir(), "movie.bin")
	if err := os.WriteFile(src, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}
	dropMu.Lock()
	_ = a.dropSaveConfigLocked(DropConfig{SaveDir: t.TempDir(), Port: 47116, ProxyName: "drop"})
	dropMu.Unlock()

	rec := httptest.NewRecorder()
	a.hDropShareCreate(rec, httptest.NewRequest(http.MethodPost, "/api/drop/share", strings.NewReader(`{"paths":[`+dropJS(src)+`],"title":"Movie","hours":24,"useTunnel":false}`)), c)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	tok, id := out["token"].(string), out["shareId"].(string)
	call := func(body string) (int, map[string]any) {
		r := httptest.NewRecorder()
		a.hDropShareDirectReq(r, httptest.NewRequest(http.MethodPost, "/api/drop/share/direct", strings.NewReader(body)))
		var m map[string]any
		_ = json.Unmarshal(r.Body.Bytes(), &m)
		return r.Code, m
	}
	verify := func() string {
		r := httptest.NewRecorder()
		a.hDropVerify(r, httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok+`"}`)))
		var m map[string]any
		_ = json.Unmarshal(r.Body.Bytes(), &m)
		return m["sessionId"].(string)
	}
	sid := verify()

	// a direct link has nothing to ask for
	if code, _ := call(`{"token":"` + tok + `","sessionId":"` + sid + `","request":true}`); code != 400 {
		t.Fatalf("direct share request: %d", code)
	}
	dropMu.Lock()
	shares := a.dropSharesLocked()
	shares[0].Tunnel = dropTunnelCloudflare
	_ = a.dropSaveSharesLocked(shares)
	dropMu.Unlock()

	// unknown session and bad token are refused
	if code, _ := call(`{"token":"` + tok + `","sessionId":"nope","request":true}`); code != 403 {
		t.Fatalf("unknown session: %d", code)
	}
	if code, _ := call(`{"token":"bad","sessionId":"` + sid + `","request":true}`); code != 404 {
		t.Fatalf("bad token: %d", code)
	}
	if code, m := call(`{"token":"` + tok + `","sessionId":"` + sid + `","request":true}`); code != 200 || m["status"] != "pending" {
		t.Fatalf("request: %d %v", code, m)
	}

	answer := func(approve bool, session string) (int, map[string]any) {
		r := httptest.NewRecorder()
		b, _ := json.Marshal(map[string]any{"id": id, "session": session, "approve": approve})
		a.hDropShareDirectAnswer(r, httptest.NewRequest(http.MethodPost, "/api/drop/share/direct/answer", strings.NewReader(string(b))), c)
		var m map[string]any
		_ = json.Unmarshal(r.Body.Bytes(), &m)
		return r.Code, m
	}
	// no internet address: approval fails and the request stays pending
	if code, _ := answer(true, sid); code != 400 {
		t.Fatalf("approve without address: %d", code)
	}
	if _, m := call(`{"token":"` + tok + `","sessionId":"` + sid + `"}`); m["status"] != "pending" {
		t.Fatalf("still pending: %v", m)
	}

	// give the cluster a front door address, then approve
	fd, _ := json.Marshal(FrontDoorCfg{On: true, Name: "home.example.net"})
	a.mu.Lock()
	if a.db.Recs == nil {
		a.db.Recs = map[string]*Record{}
	}
	a.db.Recs[rkey("settings", "frontdoor")] = &Record{Kind: "settings", ID: "frontdoor", Data: fd}
	a.mu.Unlock()
	code, m := answer(true, sid)
	url, _ := m["url"].(string)
	if code != 200 || !strings.HasPrefix(url, "https://home.example.net/drop#") {
		t.Fatalf("approve: %d %v", code, m)
	}
	if _, m := call(`{"token":"` + tok + `","sessionId":"` + sid + `"}`); m["status"] != "approved" || m["url"] != url {
		t.Fatalf("guest sees: %v", m)
	}
	// the copy is a one-use direct share of the same files
	dropMu.Lock()
	shares = a.dropSharesLocked()
	dropMu.Unlock()
	if len(shares) != 2 || shares[1].Tunnel != dropTunnelNone || shares[1].MaxUses != 1 || shares[1].FromShare != id || len(shares[1].Files) != 1 {
		t.Fatalf("copy: %+v", shares[len(shares)-1])
	}
	newTok := url[strings.Index(url, "#")+1:]
	newTok = newTok[:strings.Index(newTok, ".")]
	vr := httptest.NewRecorder()
	a.hDropVerify(vr, httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+newTok+`"}`)))
	if vr.Code != 200 || !strings.Contains(vr.Body.String(), `"tunnelProvider":"none"`) {
		t.Fatalf("direct link verify: %d %s", vr.Code, vr.Body.String())
	}

	// a second guest is declined and never sees the first guest's link
	sid2 := verify()
	call(`{"token":"` + tok + `","sessionId":"` + sid2 + `","request":true}`)
	if code, m := answer(false, sid2); code != 200 || m["status"] != "declined" {
		t.Fatalf("decline: %d %v", code, m)
	}
	if _, m := call(`{"token":"` + tok + `","sessionId":"` + sid2 + `"}`); m["status"] != "declined" || m["url"] != nil {
		t.Fatalf("declined guest sees: %v", m)
	}
}
