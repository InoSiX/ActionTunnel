package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func putNodeRec(a *App, id string, n NodeRec) {
	b, _ := json.Marshal(n)
	a.db.Recs[rkey("node", id)] = &Record{Kind: "node", ID: id, Data: b}
}

func testWriteFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func dropCall(h func(http.ResponseWriter, *http.Request, *Ctx), c *Ctx, method, url, body string) (int, map[string]any) {
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(method, url, strings.NewReader(body)), c)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func dropGet(a *App, token, id, rng string) (int, string) {
	req := httptest.NewRequest(http.MethodGet, "/api/drop/file?id="+id, nil)
	req.Header.Set("X-Drop-Token", token)
	req.AddCookie(&http.Cookie{Name: "at_drop_sid", Value: "sid1"})
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	rec := httptest.NewRecorder()
	a.hDropFileDownload(rec, req)
	return rec.Code, rec.Body.String()
}

// a Send link made from a published folder on another device: listed, walked and read there
func TestDropShareFromAnotherDevicesPublishedFolder(t *testing.T) {
	src, _ := newDropTestApp(t)
	src.node.NodeID = "pc-2"
	dir := t.TempDir()
	testWriteFile(t, filepath.Join(dir, "a.txt"), "hello world")
	testWriteFile(t, filepath.Join(dir, "sub", "b.txt"), "bee")
	testWriteFile(t, filepath.Join(dir, "private", "secret.txt"), "no")
	src.node.Folders = []Folder{{Name: "Docs", Path: dir, Exclude: []string{"private"}}}
	putNodeRec(src, "master-1", NodeRec{Name: "MasterNode"})
	putNodeRec(src, "pc-2", NodeRec{Name: "PC"})
	src.online = map[string]time.Time{"master-1": time.Now()}
	src.lastHolder = "master-1"
	srv := httptest.NewTLSServer(http.HandlerFunc(src.hPeerDropFS))
	defer srv.Close()

	a, c := newDropTestApp(t)
	resetDropLiveAndTunnels(t, a)
	sum := sha256.Sum256(srv.Certificate().Raw)
	putNodeRec(a, "master-1", NodeRec{Name: "MasterNode"})
	putNodeRec(a, "pc-2", NodeRec{Name: "PC", CertFP: hex.EncodeToString(sum[:]), Folders: []string{"Docs"}})
	a.online = map[string]time.Time{"pc-2": time.Now()}
	a.lastHolder = "master-1"
	a.addrs = map[string]string{"pc-2": strings.TrimPrefix(srv.URL, "https://")}

	code, res := dropCall(a.hDropBrowse, c, "GET", "/api/drop/browse", "")
	if code != 200 || !strings.Contains(string(mustJSON(res)), `"path":"n/pc-2/Docs"`) {
		t.Fatalf("roots: %d %v", code, res)
	}
	code, res = dropCall(a.hDropBrowse, c, "GET", "/api/drop/browse?path=n/pc-2/Docs", "")
	list := string(mustJSON(res))
	if code != 200 || !strings.Contains(list, "a.txt") || !strings.Contains(list, `"sub"`) || strings.Contains(list, "private") {
		t.Fatalf("list: %d %s", code, list)
	}
	code, res = dropCall(a.hDropShareCreate, c, "POST", "/api/drop/share", `{"paths":["n/pc-2/Docs"],"useTunnel":false}`)
	if code != 200 || res["fileCount"].(float64) != 2 {
		t.Fatalf("share: %d %v", code, res)
	}
	tok := res["token"].(string)
	dropMu.Lock()
	files := a.dropSharesLocked()[0].Files
	dropMu.Unlock()
	for _, f := range files {
		want := map[string]string{"Docs/a.txt": "hello world", "Docs/sub/b.txt": "bee"}[f.RelPath]
		if code, body := dropGet(a, tok, f.ID, ""); code != 200 || body != want {
			t.Fatalf("%s: %d %q", f.RelPath, code, body)
		}
		if f.RelPath == "Docs/a.txt" {
			if code, body := dropGet(a, tok, f.ID, "bytes=6-"); code != 206 || body != "world" {
				t.Fatalf("range: %d %q", code, body)
			}
			rf, size, _, err := a.dropOpenShareFile(&f)
			if err != nil || size != 11 {
				t.Fatal(err, size)
			}
			part := make([]byte, 5)
			if _, err := io.ReadFull(io.NewSectionReader(rf, 0, 5), part); err != nil || string(part) != "hello" {
				t.Fatal(err, string(part))
			}
			rf.Close()
		}
	}
	// the other device answers only its Cluster Master
	src.lastHolder = "pc-2"
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/peer/dropfs?op=list&loc=n/pc-2/Docs", nil)
	req.Header.Set("X-AT-From", "someone-else")
	src.hPeerDropFS(rec, req)
	if rec.Code != 403 {
		t.Fatalf("expected 403, got %d", rec.Code)
	}
	// a user without that folder can't share from it
	u := &Ctx{Name: "kid", U: &UserRec{Name: "kid"}}
	if _, err := dropPubLoc(u, "n/pc-2/Docs"); err == nil {
		t.Fatal("user without the folder was let in")
	}
}


// a tunnel link whose page never says it is done closes by itself once everything went out
func TestDropSendLinkClosesWithoutConfirmation(t *testing.T) {
	a, c := newDropTestApp(t)
	resetDropLiveAndTunnels(t, a)
	old := dropSendAckWait
	dropSendAckWait = 150 * time.Millisecond
	defer func() { dropSendAckWait = old }()
	dir := t.TempDir()
	testWriteFile(t, filepath.Join(dir, "a.txt"), "aaaa")
	testWriteFile(t, filepath.Join(dir, "b.txt"), "bbbb")
	a.node.Folders = []Folder{{Name: "Docs", Path: dir}}
	code, res := dropCall(a.hDropShareCreate, c, "POST", "/api/drop/share", `{"paths":["n/master-1/Docs"],"useTunnel":false}`)
	if code != 200 {
		t.Fatalf("share: %d %v", code, res)
	}
	tok := res["token"].(string)
	share := func() DropShare {
		dropMu.Lock()
		defer dropMu.Unlock()
		return a.dropSharesLocked()[0]
	}
	dropMu.Lock()
	shares := a.dropSharesLocked()
	shares[0].Tunnel = dropTunnelCloudflare
	_ = a.dropSaveSharesLocked(shares)
	dropMu.Unlock()

	dropGet(a, tok, "0", "")
	time.Sleep(400 * time.Millisecond)
	if share().Closed {
		t.Fatal("closed with a file still to send")
	}
	dropGet(a, tok, "1", "")
	if share().Closed {
		t.Fatal("closed before the page had time to answer")
	}
	time.Sleep(600 * time.Millisecond)
	if !share().Closed {
		t.Fatal("link still open after everything was sent")
	}
}
