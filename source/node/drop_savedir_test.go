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

// A save folder File Drop can't write in must give the guest a clear message (not the old
// "Unable to prepare transfer destination.") and must not hand out folder details.
func TestDropInitUnwritableSaveDir(t *testing.T) {
	a, c := newDropTestApp(t)
	resetDropLiveAndTunnels(t, a)
	base := t.TempDir()
	saveDir := filepath.Join(base, "drops")
	dropMu.Lock()
	_ = a.dropSaveConfigLocked(DropConfig{SaveDir: saveDir, Port: 47116, ProxyName: "drop"})
	dropMu.Unlock()

	rec := httptest.NewRecorder()
	a.hDropLinkCreate(rec, httptest.NewRequest(http.MethodPost, "/api/drop/link", strings.NewReader(`{"label":"u","hours":1,"useTunnel":false}`)), c)
	var cr map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &cr)
	tok := cr["token"].(string)

	// the save folder's place is taken by a file, so nothing can be made there
	os.RemoveAll(saveDir)
	if err := os.WriteFile(saveDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ir := httptest.NewRecorder()
	a.hDropInit(ir, httptest.NewRequest(http.MethodPost, "/api/drop/init", strings.NewReader(`{"token":"`+tok+`","files":[{"name":"a.bin","size":4,"fingerprint":"fp"}]}`)))
	if ir.Code != 500 || !strings.Contains(ir.Body.String(), "isn't writable") || strings.Contains(ir.Body.String(), base) {
		t.Fatalf("init: %d %s", ir.Code, ir.Body.String())
	}

	// the owner sees why on the File Drop page
	ar := httptest.NewRecorder()
	a.hDropAdmin(ar, httptest.NewRequest(http.MethodGet, "/api/drop", nil), c)
	if !strings.Contains(ar.Body.String(), `"saveDirError":"File Drop cannot save into`) {
		t.Fatalf("admin: %s", ar.Body.String())
	}

	// choosing such a folder is refused up front
	sr := httptest.NewRecorder()
	body, _ := json.Marshal(map[string]any{"saveDir": filepath.Join(saveDir, "sub")})
	a.hDropConfigSave(sr, httptest.NewRequest(http.MethodPost, "/api/drop/config", strings.NewReader(string(body))), c)
	if sr.Code != 400 || !strings.Contains(sr.Body.String(), "File Drop cannot save into") {
		t.Fatalf("config save: %d %s", sr.Code, sr.Body.String())
	}

	// fixed folder: the upload starts
	os.Remove(saveDir)
	ir = httptest.NewRecorder()
	a.hDropInit(ir, httptest.NewRequest(http.MethodPost, "/api/drop/init", strings.NewReader(`{"token":"`+tok+`","files":[{"name":"a.bin","size":4,"fingerprint":"fp"}]}`)))
	if ir.Code != 200 {
		t.Fatalf("init after fix: %d %s", ir.Code, ir.Body.String())
	}
}

// An existing folder without write permission used to pass the save-folder check.
func TestDropDirWritableReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	d := t.TempDir()
	if err := os.Chmod(d, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(d, 0o755)
	if err := dropDirWritable(d); err == nil {
		t.Fatal("read-only folder reported writable")
	}
}
