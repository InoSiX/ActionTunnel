package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func resetDropLiveAndTunnels(t *testing.T, a *App) {
	t.Helper()
	a.stopAllDropTunnels()
	t.Cleanup(a.stopAllDropTunnels)
	dropLive.Lock()
	dropLive.m = map[string]*dropLiveEnt{}
	dropLive.Unlock()
}

func TestDropUploadCompleteHandshakeClosesTunnelImmediately(t *testing.T) {
	a, c := newDropTestApp(t)
	resetDropLiveAndTunnels(t, a)
	saveDir := filepath.Join(t.TempDir(), "drops")
	dropMu.Lock()
	_ = a.dropSaveConfigLocked(DropConfig{SaveDir: saveDir, Port: 47116, ProxyName: "drop"})
	dropMu.Unlock()

	rec := httptest.NewRecorder()
	a.hDropLinkCreate(rec, httptest.NewRequest(http.MethodPost, "/api/drop/link", strings.NewReader(`{"label":"u","hours":1,"useTunnel":false}`)), c)
	var cr map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &cr)
	tok, job := cr["token"].(string), cr["jobId"].(string)

	dropMu.Lock()
	jobs := a.dropJobsLocked()
	jobs[0].TunnelProvider = dropTunnelCloudflare
	_ = a.dropSaveJobsLocked(jobs)
	dropMu.Unlock()

	dropTunnelMu.Lock()
	dropTunnels[dropTunnelCloudflare] = &dropTunnelState{provider: dropTunnelCloudflare, running: true, url: "https://t.trycloudflare.com", ready: make(chan struct{})}
	dropTunnelMu.Unlock()

	ir := httptest.NewRecorder()
	a.hDropInit(ir, httptest.NewRequest(http.MethodPost, "/api/drop/init", strings.NewReader(`{"token":"`+tok+`","files":[{"name":"a.bin","size":4,"fingerprint":"fp"}]}`)))
	if ir.Code != 200 {
		t.Fatalf("init: %d %s", ir.Code, ir.Body.String())
	}
	c1 := httptest.NewRecorder()
	a.hDropChunk(c1, dropChunkReq(tok, job, "a.bin", 0, 4, "fp", []byte("abcd")))
	if c1.Code != 200 {
		t.Fatalf("chunk: %d %s", c1.Code, c1.Body.String())
	}

	// Handshake should clear dropLive immediately (no 5-minute grace hold) and report tunnelClosing=true.
	done := httptest.NewRecorder()
	a.hDropComplete(done, httptest.NewRequest(http.MethodPost, "/api/drop/complete", strings.NewReader(`{"token":"`+tok+`","jobId":"`+job+`","ack":true,"close":true}`)))
	if done.Code != 200 {
		t.Fatalf("complete: %d %s", done.Code, done.Body.String())
	}
	var res map[string]any
	_ = json.Unmarshal(done.Body.Bytes(), &res)
	if res["closed"] != true || res["tunnelClosing"] != true {
		t.Fatalf("expected closed=true tunnelClosing=true, got %+v", res)
	}
	if needed := a.activeDropTunnelProviders(); needed[dropTunnelCloudflare] {
		t.Fatal("tunnel still marked needed immediately after upload completion handshake")
	}
	a.reconcileDropTunnels()
	dropTunnelMu.Lock()
	_, open := dropTunnels[dropTunnelCloudflare]
	dropTunnelMu.Unlock()
	if open {
		t.Fatal("tunnel stayed open after upload completion handshake")
	}
}

func TestDropShareCompleteHandshakeAndStatusPoll(t *testing.T) {
	a, c := newDropTestApp(t)
	resetDropLiveAndTunnels(t, a)

	src := filepath.Join(t.TempDir(), "movie.bin")
	if err := os.WriteFile(src, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}
	dropMu.Lock()
	_ = a.dropSaveConfigLocked(DropConfig{SaveDir: t.TempDir(), Port: 47116, ProxyName: "drop"})
	dropMu.Unlock()

	createShare := func(maxUses int, keep bool) (tok, shareID string) {
		k := "false"
		if keep {
			k = "true"
		}
		body := `{"paths":[` + dropJS(src) + `],"title":"Movie","hours":24,"maxUses":` + dropItoa(maxUses) + `,"useTunnel":false,"keepTunnel":` + k + `}`
		rec := httptest.NewRecorder()
		a.hDropShareCreate(rec, httptest.NewRequest(http.MethodPost, "/api/drop/share", strings.NewReader(body)), c)
		if rec.Code != 200 {
			t.Fatalf("share create: %d %s", rec.Code, rec.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		tok = out["token"].(string)
		shareID = out["shareId"].(string)
		dropMu.Lock()
		shares := a.dropSharesLocked()
		for i := range shares {
			if shares[i].ID == shareID {
				shares[i].Tunnel = dropTunnelCloudflare
			}
		}
		_ = a.dropSaveSharesLocked(shares)
		dropMu.Unlock()
		return tok, shareID
	}

	// --- Case 1: Single-use share auto-closes on ack=true, close=false ---
	tok1, id1 := createShare(1, false)
	vr1 := httptest.NewRecorder()
	a.hDropVerify(vr1, httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok1+`"}`)))
	if vr1.Code != 200 {
		t.Fatalf("verify 1: %d %s", vr1.Code, vr1.Body.String())
	}
	var v1 map[string]any
	_ = json.Unmarshal(vr1.Body.Bytes(), &v1)
	sid1 := v1["sessionId"].(string)

	dropTunnelMu.Lock()
	dropTunnels[dropTunnelCloudflare] = &dropTunnelState{provider: dropTunnelCloudflare, running: true, url: "https://s.trycloudflare.com", ready: make(chan struct{})}
	dropTunnelMu.Unlock()

	// Record download bytes via Direct Save and verify /api/drop/share/status does not refresh Last.
	dlReq := httptest.NewRequest(http.MethodGet, "/api/drop/file?id=0", nil)
	dlReq.Header.Set("X-Drop-Token", tok1)
	dlReq.AddCookie(&http.Cookie{Name: "at_drop_sid", Value: sid1})
	dlRec := httptest.NewRecorder()
	a.hDropFileDownload(dlRec, dlReq)
	if dlRec.Code != 200 {
		t.Fatalf("download: %d %s", dlRec.Code, dlRec.Body.String())
	}
	oldLast := time.Now().Add(-2 * time.Minute)
	dropLive.Lock()
	dropLive.m["send:"+id1+":"+sid1].Last = oldLast
	dropLive.Unlock()

	stRec := httptest.NewRecorder()
	a.hDropShareStatus(stRec, httptest.NewRequest(http.MethodPost, "/api/drop/share/status", strings.NewReader(`{"token":"`+tok1+`","sessionId":"`+sid1+`"}`)))
	if stRec.Code != 200 {
		t.Fatalf("status: %d %s", stRec.Code, stRec.Body.String())
	}
	var st map[string]any
	_ = json.Unmarshal(stRec.Body.Bytes(), &st)
	files := st["files"].([]any)
	f0 := files[0].(map[string]any)
	if f0["completed"] != true || int(f0["received"].(float64)) != len("hello world") {
		t.Fatalf("expected completed file in status, got %+v", f0)
	}
	dropLive.Lock()
	gotLast := dropLive.m["send:"+id1+":"+sid1].Last
	dropLive.Unlock()
	if !gotLast.Equal(oldLast) {
		t.Fatal("status poll must not refresh dropLive.Last")
	}

	comp1 := httptest.NewRecorder()
	a.hDropComplete(comp1, httptest.NewRequest(http.MethodPost, "/api/drop/complete", strings.NewReader(`{"token":"`+tok1+`","shareId":"`+id1+`","sessionId":"`+sid1+`","ack":true,"proof":"saved"}`)))
	if comp1.Code != 200 {
		t.Fatalf("share complete 1: %d %s", comp1.Code, comp1.Body.String())
	}
	var cr1 map[string]any
	_ = json.Unmarshal(comp1.Body.Bytes(), &cr1)
	if cr1["closed"] != true || cr1["tunnelClosing"] != true {
		t.Fatalf("exhausted share should close immediately, got %+v", cr1)
	}
	a.reconcileDropTunnels()
	dropTunnelMu.Lock()
	_, open := dropTunnels[dropTunnelCloudflare]
	dropTunnelMu.Unlock()
	if open {
		t.Fatal("tunnel stayed open after exhausted share handshake")
	}

	// --- Case 2: a link made with "keep open" stays open whatever the page reports ---
	tok2, id2 := createShare(0, true)
	vr2 := httptest.NewRecorder()
	a.hDropVerify(vr2, httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok2+`"}`)))
	var v2 map[string]any
	_ = json.Unmarshal(vr2.Body.Bytes(), &v2)
	comp2 := httptest.NewRecorder()
	a.hDropComplete(comp2, httptest.NewRequest(http.MethodPost, "/api/drop/complete", strings.NewReader(`{"token":"`+tok2+`","shareId":"`+id2+`","sessionId":"`+v2["sessionId"].(string)+`","ack":true,"proof":"saved"}`)))
	var cr2 map[string]any
	_ = json.Unmarshal(comp2.Body.Bytes(), &cr2)
	if cr2["closed"] != false || cr2["tunnelClosing"] != false {
		t.Fatalf("keep-open share should stay open, got %+v", cr2)
	}
	dropMu.Lock()
	shares := a.dropSharesLocked()
	for i := range shares {
		if shares[i].ID == id2 {
			dropRetireShare(&shares[i])
		}
	}
	_ = a.dropSaveSharesLocked(shares)
	dropMu.Unlock()

	// --- Case 3: a link without "keep open" closes, with its tunnel, as soon as the guest
	// page reports everything saved ---
	tok3, id3 := createShare(0, false)
	vr3 := httptest.NewRecorder()
	a.hDropVerify(vr3, httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok3+`"}`)))
	var v3 map[string]any
	_ = json.Unmarshal(vr3.Body.Bytes(), &v3)
	if n, _ := v3["streams"].(float64); int(n) != dropDefaultDlStreams {
		t.Fatalf("verify should tell the page %d parallel downloads, got %v", dropDefaultDlStreams, v3["streams"])
	}
	comp3 := httptest.NewRecorder()
	a.hDropComplete(comp3, httptest.NewRequest(http.MethodPost, "/api/drop/complete", strings.NewReader(`{"token":"`+tok3+`","shareId":"`+id3+`","sessionId":"`+v3["sessionId"].(string)+`","ack":true,"proof":"saved"}`)))
	var cr3 map[string]any
	_ = json.Unmarshal(comp3.Body.Bytes(), &cr3)
	if cr3["closed"] != true || cr3["tunnelClosing"] != true {
		t.Fatalf("unlimited share without keep-open should close after the download, got %+v", cr3)
	}
}

// One guest session may not run more parallel downloads than the master allows (+2 spare),
// and a download that stopped sending bytes long ago no longer holds the tunnel.
func TestDropSendLinkStreamCapAndStaleBusy(t *testing.T) {
	a, c := newDropTestApp(t)
	resetDropLiveAndTunnels(t, a)
	dropMu.Lock()
	cfg := a.dropConfigLocked()
	cfg.DlStreams = 2
	_ = a.dropSaveConfigLocked(cfg)
	dropMu.Unlock()
	src := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(src, []byte("hello"), 0o644)
	rec := httptest.NewRecorder()
	a.hDropShareCreate(rec, httptest.NewRequest(http.MethodPost, "/api/drop/share", strings.NewReader(`{"paths":[`+dropJS(src)+`],"useTunnel":false}`)), c)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	tok, id := out["token"].(string), out["shareId"].(string)
	get := func() int {
		r := httptest.NewRequest(http.MethodGet, "/api/drop/file?id=0", nil)
		r.Header.Set("X-Drop-Token", tok)
		w := httptest.NewRecorder()
		a.hDropFileDownload(w, r)
		return w.Code
	}
	if code := get(); code != 200 {
		t.Fatalf("download: %d", code)
	}
	key := "send:" + id + ":"
	dropLiveBusy(key, 4) // 4 downloads already running = 2 streams + 2 spare
	if code := get(); code != 503 {
		t.Fatalf("download over the cap: want 503, got %d", code)
	}
	dropLive.Lock()
	dropLive.m[key].Provider = dropTunnelCloudflare
	dropLive.m[key].Last = time.Now().Add(-dropBusyStale - time.Second)
	dropLive.m[key].Hold = time.Time{} // the whole first download went out, so it also has a wait running
	dropLive.Unlock()
	if dropLiveProviders()[dropTunnelCloudflare] {
		t.Fatal("a stuck download with no bytes for 10 minutes still holds the tunnel")
	}
}

// A file counts as sent only when every part of it went out, whatever order they left in.
func TestDropSpanCoverage(t *testing.T) {
	var spans []dropSpan
	var n int64
	for _, step := range []struct{ from, to, want int64 }{{80, 100, 20}, {0, 30, 50}, {20, 40, 60}, {0, 10, 60}, {40, 80, 100}} {
		spans, n = dropSpanAdd(spans, step.from, step.to)
		if n != step.want {
			t.Fatalf("after %d-%d: %d covered, want %d", step.from, step.to, n, step.want)
		}
	}
	if len(spans) != 1 {
		t.Fatalf("spans not merged: %v", spans)
	}
}

// The page holding the bytes ("received") leaves the link open for the wait, then it closes;
// the sender's job says which it was, and shows what the page reported on the way.
func TestDropSendReceivedWaitsThenCloses(t *testing.T) {
	a, c := newDropTestApp(t)
	resetDropLiveAndTunnels(t, a)
	old := dropSendAckWait
	dropSendAckWait = 200 * time.Millisecond
	defer func() { dropSendAckWait = old }()
	dir := t.TempDir()
	testWriteFile(t, filepath.Join(dir, "a.txt"), "aaaa")
	a.node.Folders = []Folder{{Name: "Docs", Path: dir}}
	code, res := dropCall(a.hDropShareCreate, c, "POST", "/api/drop/share", `{"paths":["n/master-1/Docs"],"useTunnel":false}`)
	if code != 200 {
		t.Fatalf("share: %d %v", code, res)
	}
	tok, id := res["token"].(string), res["shareId"].(string)
	dropMu.Lock()
	shares := a.dropSharesLocked()
	shares[0].Tunnel = dropTunnelCloudflare
	_ = a.dropSaveSharesLocked(shares)
	dropMu.Unlock()
	post := func(h func(http.ResponseWriter, *http.Request), body string) map[string]any {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	sid := post(a.hDropVerify, `{"token":"`+tok+`"}`)["sessionId"].(string)
	job := func() DropJob {
		dropMu.Lock()
		defer dropMu.Unlock()
		return a.dropSendJobsLocked()[0]
	}
	post(a.hDropShareStatus, `{"token":"`+tok+`","sessionId":"`+sid+`","have":{"0":3}}`)
	if j := job(); j.HaveBytes != 3 || j.Proof != "" {
		t.Fatalf("progress: %+v", j)
	}
	r := post(a.hDropComplete, `{"token":"`+tok+`","shareId":"`+id+`","sessionId":"`+sid+`","ack":true,"proof":"received"}`)
	if r["closed"] != false {
		t.Fatalf("closed at once: %v", r)
	}
	if j := job(); j.Status != "completed" || j.Proof != dropProofReceived || j.HaveBytes != 4 {
		t.Fatalf("job: %+v", j)
	}
	if !dropLiveProviders()[dropTunnelCloudflare] {
		t.Fatal("tunnel not held during the wait")
	}
	time.Sleep(700 * time.Millisecond)
	dropMu.Lock()
	closed := a.dropSharesLocked()[0].Closed
	dropMu.Unlock()
	if !closed {
		t.Fatal("link still open after the wait")
	}
	if j := job(); j.Proof != dropProofReceived {
		t.Fatalf("proof got weaker: %s", j.Proof)
	}
}
