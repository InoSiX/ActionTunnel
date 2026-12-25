package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func dropChunkReq(tok, job, name string, off, size int, fp string, body []byte) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/api/drop/chunk", bytes.NewReader(body))
	r.Header.Set("X-Drop-Token", tok)
	r.Header.Set("X-Drop-Job", job)
	r.Header.Set("X-Drop-File", url.QueryEscape(name))
	r.Header.Set("X-Drop-Offset", dropItoa(off))
	r.Header.Set("X-Drop-Size", dropItoa(size))
	r.Header.Set("X-Drop-Fingerprint", fp)
	return r
}

func dropItoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// The Cloudflare false failure: the tunnel closed as soon as the last chunk arrived, so the
// guest page lost the last replies. Now a guest's tunnel stays open a few minutes after its
// last request, and a resent last chunk of a completed job is answered OK.
func TestDrop098TunnelGraceAndResentLastChunk(t *testing.T) {
	a, c := newDropTestApp(t)
	a.stopAllDropTunnels()
	defer a.stopAllDropTunnels()
	dropLive.Lock()
	dropLive.m = map[string]*dropLiveEnt{}
	dropLive.Unlock()
	saveDir := filepath.Join(t.TempDir(), "drops")
	dropMu.Lock()
	_ = a.dropSaveConfigLocked(DropConfig{SaveDir: saveDir, Port: 47116, ProxyName: "drop"})
	dropMu.Unlock()

	rec := httptest.NewRecorder()
	a.hDropLinkCreate(rec, httptest.NewRequest(http.MethodPost, "/api/drop/link", strings.NewReader(`{"label":"x","hours":1,"useTunnel":false}`)), c)
	var cr map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &cr)
	tok, job := cr["token"].(string), cr["jobId"].(string)
	// pretend the link went out through Cloudflare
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
	dropTunnelMu.Lock()
	_, open := dropTunnels[dropTunnelCloudflare]
	dropTunnelMu.Unlock()
	if !open {
		t.Fatal("tunnel closed right after the last chunk: the guest page would lose its last replies")
	}
	// the reply was lost: the page sends the same chunk again
	c2 := httptest.NewRecorder()
	a.hDropChunk(c2, dropChunkReq(tok, job, "a.bin", 0, 4, "fp", []byte("abcd")))
	if c2.Code != 200 {
		t.Fatalf("resent last chunk of a completed job: %d %s", c2.Code, c2.Body.String())
	}
	done := httptest.NewRecorder()
	a.hDropComplete(done, httptest.NewRequest(http.MethodPost, "/api/drop/complete", strings.NewReader(`{"token":"`+tok+`","jobId":"`+job+`"}`)))
	if done.Code != 200 {
		t.Fatalf("complete: %d %s", done.Code, done.Body.String())
	}
	// after the grace the tunnel closes
	dropLive.Lock()
	for _, e := range dropLive.m {
		e.Last = time.Now().Add(-dropTunnelGrace - time.Second)
	}
	dropLive.Unlock()
	a.reconcileDropTunnels()
	dropTunnelMu.Lock()
	_, open = dropTunnels[dropTunnelCloudflare]
	dropTunnelMu.Unlock()
	if open {
		t.Fatal("tunnel still open after the grace period")
	}
}

func TestDrop098SaveDirChosenAndMkdir(t *testing.T) {
	a, c := newDropTestApp(t)
	if a.dropConfig().SaveDirChosen {
		t.Fatal("a new File Drop must ask for a folder")
	}
	// saving other settings keeps asking
	dropMu.Lock()
	cfg := a.dropConfigLocked()
	cfg.Port = 47200
	_ = a.dropSaveConfigLocked(cfg)
	dropMu.Unlock()
	if a.dropConfig().SaveDirChosen {
		t.Fatal("saving the port must not count as choosing the folder")
	}
	dir := t.TempDir()
	rec := httptest.NewRecorder()
	a.hDropConfigSave(rec, httptest.NewRequest(http.MethodPost, "/api/drop/config", strings.NewReader(`{"saveDir":`+dropJS(dir)+`}`)), c)
	if rec.Code != 200 || !a.dropConfig().SaveDirChosen {
		t.Fatalf("choosing the folder: %d %s", rec.Code, rec.Body.String())
	}
	// New folder in the pickers
	mk := httptest.NewRecorder()
	a.hFsMkdirAbs(mk, httptest.NewRequest(http.MethodPost, "/api/fs/dirs", strings.NewReader(`{"path":`+dropJS(dir)+`,"name":"Inbox"}`)), c)
	if mk.Code != 200 {
		t.Fatalf("mkdir: %d %s", mk.Code, mk.Body.String())
	}
	if st, err := os.Stat(filepath.Join(dir, "Inbox")); err != nil || !st.IsDir() {
		t.Fatal("folder not made")
	}
	for _, bad := range []string{"..", "a/b", `a\b`, ""} {
		r := httptest.NewRecorder()
		a.hFsMkdirAbs(r, httptest.NewRequest(http.MethodPost, "/api/fs/dirs", strings.NewReader(`{"path":`+dropJS(dir)+`,"name":`+dropJS(bad)+`}`)), c)
		if r.Code == 200 {
			t.Fatalf("bad name %q accepted", bad)
		}
	}
	dm := httptest.NewRecorder()
	a.hDropMkdir(dm, httptest.NewRequest(http.MethodPost, "/api/drop/mkdir", strings.NewReader(`{"path":`+dropJS(dir)+`,"name":"Out"}`)), c)
	if dm.Code != 200 {
		t.Fatalf("drop mkdir: %d %s", dm.Code, dm.Body.String())
	}
}

func TestDrop098ActivityListsTransfers(t *testing.T) {
	a, _ := newDropTestApp(t)
	now := time.Now().Unix()
	dropMu.Lock()
	_ = a.dropSaveJobsLocked([]DropJob{
		{ID: "r1", Title: "Photos", Status: "transferring", TunnelProvider: dropTunnelCloudflare, CreatedAt: now, UpdatedAt: now, TotalBytes: 100, ReceivedBytes: 40,
			Files: []DropFile{{Name: "a.jpg", Size: 100, Received: 40, Status: "uploading"}}},
		{ID: "r2", Title: "Old", Status: "completed", CreatedAt: now, UpdatedAt: now},
	})
	dropMu.Unlock()
	dropLive.Lock()
	dropLive.m = map[string]*dropLiveEnt{}
	dropLive.Unlock()
	dropLiveTouch("send:s1:x", "send", "s1", "")
	dropLive.Lock()
	e := dropLive.m["send:s1:x"]
	e.Title, e.Files, e.Total = "Movie", 1, 1000
	e.Sizes["f1"] = 1000
	dropLive.Unlock()
	dropLiveSend("send:s1:x", "f1", "movie.mkv", 0, 250)
	js := a.dropActivityJobs()
	if len(js) != 2 {
		t.Fatalf("want 2 File Drop transfers, got %d", len(js))
	}
	var recv, send *Job
	for _, j := range js {
		if strings.HasPrefix(j.ID, "drop-recv-") {
			recv = j
		} else {
			send = j
		}
	}
	if recv == nil || recv.Done != 40 || recv.Current != "a.jpg" || recv.Source != "filedrop" {
		t.Fatalf("receive entry: %+v", recv)
	}
	if send == nil || send.Done != 250 || send.Total != 1000 || !strings.Contains(send.Path, "direct") {
		t.Fatalf("send entry: %+v", send)
	}
	if dropTunOf("") != "" || dropTunOf("none") != "" || dropTunOf("cloudflare") != dropTunnelCloudflare {
		t.Fatal("dropTunOf")
	}
}

func dropJS(v any) string { b, _ := json.Marshal(v); return string(b) }
