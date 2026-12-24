package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A copy kept on another device is prepared by the device being looked at: it reads the files
// there and serves the page with its own viewer, also when that device has an older one.
func TestWebCopyOnAnotherDeviceIsPreparedHere(t *testing.T) {
	nas, nasH, _ := loginTestApp(t)
	dir := t.TempDir()
	testWriteFile(t, filepath.Join(dir, "ex.com", "index.html"), `<html><body><video src="v.mp4"></video></body></html>`)
	testWriteFile(t, filepath.Join(dir, "ex.com", "v.mp4"), "0123456789")
	nas.node.NodeID, nas.node.Folders = "nas", []Folder{{Name: "Backups", Path: dir}}
	nas.power = &PowerState{}
	var forwarded int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/webcopy/") {
			forwarded++
		}
		nasH.ServeHTTP(w, r)
	}))
	defer srv.Close()

	pc, pcH, _ := loginTestApp(t)
	pc.node.NodeID, pc.power = "pc", &PowerState{}
	// one cluster: the same root account and key
	nas.node.SiteRoot, nas.db.Recs[rkey("user", "root")] = pc.node.SiteRoot, pc.db.Recs[rkey("user", "root")]
	sum := sha256.Sum256(srv.Certificate().Raw)
	putNodeRec(pc, "nas", NodeRec{Name: "NAS", CertFP: hex.EncodeToString(sum[:]), Folders: []string{"Backups"}})
	pc.addrs = map[string]string{"nas": strings.TrimPrefix(srv.URL, "https://")}
	pc.online = map[string]time.Time{"nas": time.Now()}
	b, _ := json.Marshal(WebCopy{Title: "Ex", URL: "https://ex.com/", Loc: "n/nas/Backups", Start: "ex.com/index.html", Saved: time.Now().Unix()})
	pc.db.Recs[rkey("webcopy", "wc1")] = &Record{Kind: "webcopy", ID: "wc1", Data: b}
	pc.node.SiteKey = []byte("0123456789abcdef0123456789abcdef")
	nas.node.SiteKey = pc.node.SiteKey
	putNodeRec(nas, "pc", NodeRec{Name: "PC"})

	rec := call(pcH, "POST", "/api/webcopies/open", tokRoot, `{"id":"wc1"}`)
	var open struct{ URL string }
	if json.Unmarshal(rec.Body.Bytes(), &open) != nil || open.URL == "" {
		t.Fatal(rec.Code, rec.Body)
	}
	page := call(pcH, "GET", open.URL, "", "")
	if page.Code != 200 || !strings.Contains(page.Body.String(), "at-picker-script") {
		t.Fatal(page.Code, page.Body)
	}
	v := call(pcH, "GET", strings.Replace(open.URL, "index.html", "v.mp4", 1), "", "", "Range", "bytes=2-5")
	if v.Code != 206 || v.Body.String() != "2345" {
		t.Fatal(v.Code, v.Body)
	}
	if forwarded != 0 {
		t.Errorf("the other device prepared %d requests", forwarded)
	}
}
