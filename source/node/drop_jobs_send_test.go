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

// after 1.0.1: a guest opening a Send link is a Send job with their address; it completes when
// every byte went out; jobs can be cleared; the save folder is a published shared folder.
func TestDropSendJobsIPClearAndPublishedSaveFolder(t *testing.T) {
	a, c := newDropTestApp(t)
	resetDropLiveAndTunnels(t, a)

	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "movie.bin")
	if err := os.WriteFile(src, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.node.Folders = []Folder{{Name: "Media", Path: srcDir}}

	// the save folder: chosen as a location in a published folder
	save := filepath.Join(srcDir, "Inbox")
	if err := os.MkdirAll(save, 0o755); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.hDropConfigSave(rec, httptest.NewRequest(http.MethodPost, "/api/drop/config", strings.NewReader(`{"saveLoc":"n/master-1/Media/Inbox"}`)), c)
	if rec.Code != 200 || a.dropConfig().SaveDir != save {
		t.Fatalf("saveLoc: %d %s (dir %q)", rec.Code, rec.Body.String(), a.dropConfig().SaveDir)
	}
	for _, bad := range []string{"n/other/Media/Inbox", "n/master-1/Nope", "s/x/y"} {
		r := httptest.NewRecorder()
		a.hDropConfigSave(r, httptest.NewRequest(http.MethodPost, "/api/drop/config", strings.NewReader(`{"saveLoc":`+dropJS(bad)+`}`)), c)
		if r.Code != 400 || a.dropConfig().SaveDir != save {
			t.Fatalf("%s must be refused: %d %s", bad, r.Code, r.Body.String())
		}
	}
	// a folder outside every published folder is published as "File Drop"
	other := t.TempDir()
	rec = httptest.NewRecorder()
	a.hDropConfigSave(rec, httptest.NewRequest(http.MethodPost, "/api/drop/config", strings.NewReader(`{"saveDir":`+dropJS(other)+`}`)), c)
	var cr map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &cr)
	if rec.Code != 200 || cr["published"] != true || cr["saveLoc"] != "n/master-1/File Drop" {
		t.Fatalf("publish save folder: %d %s", rec.Code, rec.Body.String())
	}
	if len(a.node.Folders) != 2 || a.node.Folders[1].Name != "File Drop" || a.node.Folders[1].Path != other {
		t.Fatalf("folders: %+v", a.node.Folders)
	}

	// a Send link opened by a guest behind a Cloudflare tunnel
	rec = httptest.NewRecorder()
	a.hDropShareCreate(rec, httptest.NewRequest(http.MethodPost, "/api/drop/share", strings.NewReader(`{"paths":[`+dropJS(src)+`],"title":"Movie","useTunnel":false,"keepTunnel":true}`)), c)
	var sh map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &sh)
	tok := sh["token"].(string)
	vreq := httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok+`"}`))
	vreq.RemoteAddr = "127.0.0.1:5555"
	vreq.Header.Set("Cf-Connecting-Ip", "203.0.113.7")
	vr := httptest.NewRecorder()
	a.hDropVerify(vr, vreq)
	var v map[string]any
	_ = json.Unmarshal(vr.Body.Bytes(), &v)
	sid, _ := v["sessionId"].(string)
	if vr.Code != 200 || sid == "" {
		t.Fatalf("verify: %d %s", vr.Code, vr.Body.String())
	}
	dropMu.Lock()
	sj := a.dropSendJobsLocked()
	dropMu.Unlock()
	if len(sj) != 1 || sj[0].RemoteIP != "203.0.113.7" || sj[0].Status != "awaiting" || sj[0].OpenDir != srcDir {
		t.Fatalf("send job after open: %+v", sj)
	}
	// a header from a guest that is not on loopback is not believed
	fake := httptest.NewRequest(http.MethodGet, "/", nil)
	fake.RemoteAddr = "198.51.100.9:1"
	fake.Header.Set("Cf-Connecting-Ip", "1.2.3.4")
	if got := dropGuestIP(fake); got != "198.51.100.9" {
		t.Fatalf("dropGuestIP trusted a header from %s", got)
	}

	dl := httptest.NewRequest(http.MethodGet, "/api/drop/file?id=0", nil)
	dl.Header.Set("X-Drop-Token", tok)
	dl.AddCookie(&http.Cookie{Name: "at_drop_sid", Value: sid})
	dlr := httptest.NewRecorder()
	a.hDropFileDownload(dlr, dl)
	if dlr.Code != 200 {
		t.Fatalf("download: %d", dlr.Code)
	}
	dropMu.Lock()
	sj = a.dropSendJobsLocked()
	dropMu.Unlock()
	if sj[0].Status != "completed" || sj[0].ReceivedBytes != int64(len("hello world")) {
		t.Fatalf("send job after download: %+v", sj[0])
	}

	// a Receive job keeps the uploader's address
	rec = httptest.NewRecorder()
	a.hDropLinkCreate(rec, httptest.NewRequest(http.MethodPost, "/api/drop/link", strings.NewReader(`{"label":"u","hours":1,"useTunnel":false}`)), c)
	_ = json.Unmarshal(rec.Body.Bytes(), &cr)
	rtok := cr["token"].(string)
	ireq := httptest.NewRequest(http.MethodPost, "/api/drop/init", strings.NewReader(`{"token":"`+rtok+`","files":[{"name":"a.bin","size":4,"fingerprint":"fp"}]}`))
	ireq.RemoteAddr = "192.0.2.44:999"
	ir := httptest.NewRecorder()
	a.hDropInit(ir, ireq)
	if ir.Code != 200 {
		t.Fatalf("init: %d %s", ir.Code, ir.Body.String())
	}

	// the admin list: both kinds, the address, where to open them
	ar := httptest.NewRecorder()
	a.hDropAdmin(ar, httptest.NewRequest(http.MethodGet, "/api/drop/admin", nil), c)
	var ad struct {
		Config     map[string]any
		Completed  []map[string]any
		Incomplete []map[string]any
	}
	_ = json.Unmarshal(ar.Body.Bytes(), &ad)
	if len(ad.Completed) != 1 || ad.Completed[0]["kind"] != "send" || ad.Completed[0]["remoteIp"] != "203.0.113.7" || ad.Completed[0]["openLoc"] != "n/master-1/Media" {
		t.Fatalf("completed: %+v", ad.Completed)
	}
	if len(ad.Incomplete) != 1 || ad.Incomplete[0]["kind"] != "receive" || ad.Incomplete[0]["remoteIp"] != "192.0.2.44" {
		t.Fatalf("incomplete: %+v", ad.Incomplete)
	}
	if ad.Config["saveLoc"] != "n/master-1/File Drop" {
		t.Fatalf("saveLoc: %v", ad.Config["saveLoc"])
	}

	// clearing: completed ones go; the transferring Receive job stays
	cl := httptest.NewRecorder()
	a.hDropJobsClear(cl, httptest.NewRequest(http.MethodPost, "/api/drop/jobs/clear", strings.NewReader(`{"which":"completed"}`)), c)
	var clr map[string]any
	_ = json.Unmarshal(cl.Body.Bytes(), &clr)
	if cl.Code != 200 || clr["cleared"].(float64) != 1 {
		t.Fatalf("clear completed: %d %s", cl.Code, cl.Body.String())
	}
	cl = httptest.NewRecorder()
	a.hDropJobsClear(cl, httptest.NewRequest(http.MethodPost, "/api/drop/jobs/clear", strings.NewReader(`{"which":"incomplete"}`)), c)
	_ = json.Unmarshal(cl.Body.Bytes(), &clr)
	if clr["cleared"].(float64) != 0 || clr["kept"].(float64) != 1 {
		t.Fatalf("a transferring job must be kept: %s", cl.Body.String())
	}
	dropMu.Lock()
	n, ns := len(a.dropJobsLocked()), len(a.dropSendJobsLocked())
	dropMu.Unlock()
	if n != 1 || ns != 0 {
		t.Fatalf("after clearing: %d receive, %d send", n, ns)
	}
}
