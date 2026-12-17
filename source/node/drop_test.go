package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func newDropTestApp(t *testing.T) (*App, *Ctx) {
	t.Helper()
	dir := t.TempDir()
	a := &App{
		dir: dir,
		node: NodeConf{
			NodeID: "master-1",
			Name:   "MasterNode",
			Port:   47110,
			SiteID: "site-1",
		},
	}
	c := &Ctx{
		Name: "SiX",
		U: &UserRec{
			Name:   "SiX",
			Master: true,
		},
	}
	return a, c
}

func TestDropConfigDefaultsAndSanitize(t *testing.T) {
	a, _ := newDropTestApp(t)
	cfg := a.dropConfig()
	if cfg.Port != 47116 {
		t.Fatalf("expected default port 47116, got %d", cfg.Port)
	}
	if cfg.ProxyName != "drop" {
		t.Fatalf("expected default proxyName 'drop', got %q", cfg.ProxyName)
	}
	if !fdReserved("drop") {
		t.Fatal("expected 'drop' to be reserved in Front Door")
	}
	if sanitizeDropProxyName("api") != "" || sanitizeDropProxyName("files") != "" {
		t.Fatal("expected reserved names to be rejected")
	}
	if got := sanitizeDropProxyName("/Incoming_Drop/"); got != "incoming_drop" {
		t.Fatalf("unexpected sanitized proxy name: %q", got)
	}
}

func TestDropLinkCreateResumeAndComplete(t *testing.T) {
	a, c := newDropTestApp(t)
	saveDir := filepath.Join(t.TempDir(), "drops")
	dropMu.Lock()
	_ = a.dropSaveConfigLocked(DropConfig{SaveDir: saveDir, Port: 47116, ProxyName: "drop"})
	dropMu.Unlock()

	// 1. Create link as authenticated user SiX
	req := httptest.NewRequest(http.MethodPost, "/api/drop/link", strings.NewReader(`{"label":"Client Assets","hours":24}`))
	rec := httptest.NewRecorder()
	a.hDropLinkCreate(rec, req, c)
	if rec.Code != 200 {
		t.Fatalf("create link failed: %d %s", rec.Code, rec.Body.String())
	}
	var createRes map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &createRes); err != nil {
		t.Fatal(err)
	}
	tok, _ := createRes["token"].(string)
	jobID, _ := createRes["jobId"].(string)
	if tok == "" || jobID == "" {
		t.Fatalf("missing token or jobId: %+v", createRes)
	}

	// 2. Verify link (unauthenticated guest) — must not expose saveDir
	vReq := httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok+`"}`))
	vRec := httptest.NewRecorder()
	a.hDropVerify(vRec, vReq)
	if vRec.Code != 200 {
		t.Fatalf("verify failed: %d %s", vRec.Code, vRec.Body.String())
	}
	if strings.Contains(vRec.Body.String(), saveDir) {
		t.Fatal("verify response leaked saveDir to guest")
	}

	// 3. Init job with 10-byte file and upload first 4 bytes
	payload := []byte("0123456789")
	initBody := `{"token":"` + tok + `","title":"","comment":"First batch","files":[{"name":"clip.bin","size":10,"fingerprint":"fp-clip-10"}]}`
	iReq := httptest.NewRequest(http.MethodPost, "/api/drop/init", strings.NewReader(initBody))
	iRec := httptest.NewRecorder()
	a.hDropInit(iRec, iReq)
	if iRec.Code != 200 {
		t.Fatalf("init failed: %d %s", iRec.Code, iRec.Body.String())
	}

	cReq := httptest.NewRequest(http.MethodPost, "/api/drop/chunk", bytes.NewReader(payload[:4]))
	cReq.Header.Set("X-Drop-Token", tok)
	cReq.Header.Set("X-Drop-Job", jobID)
	cReq.Header.Set("X-Drop-File", url.QueryEscape("clip.bin"))
	cReq.Header.Set("X-Drop-Offset", "0")
	cReq.Header.Set("X-Drop-Size", "10")
	cReq.Header.Set("X-Drop-Fingerprint", "fp-clip-10")
	cRec := httptest.NewRecorder()
	a.hDropChunk(cRec, cReq)
	if cRec.Code != 200 {
		t.Fatalf("first chunk failed: %d %s", cRec.Code, cRec.Body.String())
	}

	// 4. Regenerate link for incomplete job (simulating disconnect & new link)
	rReq := httptest.NewRequest(http.MethodPost, "/api/drop/regen", strings.NewReader(`{"jobId":"`+jobID+`","hours":12}`))
	rRec := httptest.NewRecorder()
	a.hDropLinkRegen(rRec, rReq, c)
	if rRec.Code != 200 {
		t.Fatalf("regen failed: %d %s", rRec.Code, rRec.Body.String())
	}
	var regenRes map[string]any
	_ = json.Unmarshal(rRec.Body.Bytes(), &regenRes)
	newTok, _ := regenRes["token"].(string)
	if newTok == "" || newTok == tok {
		t.Fatal("expected a fresh token on regen")
	}

	// 5. Re-init with new token & matching file -> should report received == 4 for resume
	iReq2 := httptest.NewRequest(http.MethodPost, "/api/drop/init", strings.NewReader(`{"token":"`+newTok+`","title":"","comment":"","files":[{"name":"clip.bin","size":10,"fingerprint":"fp-clip-10"}]}`))
	iRec2 := httptest.NewRecorder()
	a.hDropInit(iRec2, iReq2)
	if iRec2.Code != 200 {
		t.Fatalf("resume init failed: %d %s", iRec2.Code, iRec2.Body.String())
	}
	var initRes2 struct {
		Files []struct {
			Received int64 `json:"received"`
		} `json:"files"`
	}
	_ = json.Unmarshal(iRec2.Body.Bytes(), &initRes2)
	if len(initRes2.Files) != 1 || initRes2.Files[0].Received != 4 {
		t.Fatalf("expected resume offset 4, got %+v", initRes2.Files)
	}

	// 6. Upload remaining 6 bytes
	cReq2 := httptest.NewRequest(http.MethodPost, "/api/drop/chunk", bytes.NewReader(payload[4:]))
	cReq2.Header.Set("X-Drop-Token", newTok)
	cReq2.Header.Set("X-Drop-Job", jobID)
	cReq2.Header.Set("X-Drop-File", url.QueryEscape("clip.bin"))
	cReq2.Header.Set("X-Drop-Offset", "4")
	cReq2.Header.Set("X-Drop-Size", "10")
	cReq2.Header.Set("X-Drop-Fingerprint", "fp-clip-10")
	cRec2 := httptest.NewRecorder()
	a.hDropChunk(cRec2, cReq2)
	if cRec2.Code != 200 {
		t.Fatalf("second chunk failed: %d %s", cRec2.Code, cRec2.Body.String())
	}

	// 7. Complete job
	doneReq := httptest.NewRequest(http.MethodPost, "/api/drop/complete", strings.NewReader(`{"token":"`+newTok+`","jobId":"`+jobID+`"}`))
	doneRec := httptest.NewRecorder()
	a.hDropComplete(doneRec, doneReq)
	if doneRec.Code != 200 {
		t.Fatalf("complete failed: %d %s", doneRec.Code, doneRec.Body.String())
	}

	// 8. Verify file content on disk and creator attribution in admin list
	aReq := httptest.NewRequest(http.MethodGet, "/api/drop/admin", nil)
	aRec := httptest.NewRecorder()
	a.hDropAdmin(aRec, aReq, c)
	if aRec.Code != 200 {
		t.Fatalf("admin list failed: %d %s", aRec.Code, aRec.Body.String())
	}
	var adminRes struct {
		Completed []DropJob `json:"completed"`
	}
	_ = json.Unmarshal(aRec.Body.Bytes(), &adminRes)
	if len(adminRes.Completed) != 1 || adminRes.Completed[0].CreatedBy != "SiX" {
		t.Fatalf("expected 1 completed job created by SiX, got %+v", adminRes.Completed)
	}
	written, err := os.ReadFile(filepath.Join(saveDir, adminRes.Completed[0].SaveSubdir, "clip.bin"))
	if err != nil || !bytes.Equal(written, payload) {
		t.Fatalf("saved file mismatch: err=%v got=%q", err, written)
	}
}

func TestDropSpaceCheckZeroDisclosure(t *testing.T) {
	a, c := newDropTestApp(t)
	saveDir := filepath.Join(t.TempDir(), "drops")
	dropMu.Lock()
	_ = a.dropSaveConfigLocked(DropConfig{SaveDir: saveDir, Port: 47116, ProxyName: "drop"})
	dropMu.Unlock()

	req := httptest.NewRequest(http.MethodPost, "/api/drop/link", strings.NewReader(`{"label":"Huge","hours":1}`))
	rec := httptest.NewRecorder()
	a.hDropLinkCreate(rec, req, c)
	var cr map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &cr)
	tok := cr["token"].(string)

	// Request an impossibly large file (100 PB) to trigger 507 space check
	huge := strconv.FormatInt(100<<50, 10)
	iReq := httptest.NewRequest(http.MethodPost, "/api/drop/init", strings.NewReader(`{"token":"`+tok+`","files":[{"name":"huge.iso","size":`+huge+`,"fingerprint":"fp"}]}`))
	iRec := httptest.NewRecorder()
	a.hDropInit(iRec, iReq)
	if iRec.Code != 507 {
		t.Fatalf("expected 507 Insufficient Storage, got %d %s", iRec.Code, iRec.Body.String())
	}
	if strings.Contains(iRec.Body.String(), saveDir) {
		t.Fatal("space error leaked saveDir to guest")
	}
}
