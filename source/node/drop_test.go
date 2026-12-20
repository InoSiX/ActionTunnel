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
	"time"
)

func newDropTestApp(t *testing.T) (*App, *Ctx) {
	t.Helper()
	dir := t.TempDir()
	// alerts and index refreshes run in the background and write into dir:
	// let them finish before TempDir is removed (cleanups run last-in first-out)
	t.Cleanup(dropBgWait)
	a := &App{
		dir: dir,
		node: NodeConf{
			NodeID: "master-1",
			Name:   "MasterNode",
			Port:   47110,
			SiteID: "site-1",
		},
	}
	// after 1.0.1: choosing the save folder can publish it (saves the node settings)
	if v, err := openVault(dir); err == nil {
		a.vault = v
	}
	a.db.Recs = map[string]*Record{}
	a.node.SiteID = "" // publishing a folder then skips telling the (absent) cluster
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
	req := httptest.NewRequest(http.MethodPost, "/api/drop/link", strings.NewReader(`{"label":"Client Assets","hours":24,"useTunnel":false}`))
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
	rReq := httptest.NewRequest(http.MethodPost, "/api/drop/regen", strings.NewReader(`{"jobId":"`+jobID+`","hours":12,"useTunnel":false}`))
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

	req := httptest.NewRequest(http.MethodPost, "/api/drop/link", strings.NewReader(`{"label":"Huge","hours":1,"useTunnel":false}`))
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

func TestDropTunnelConfigDefaults(t *testing.T) {
	a, c := newDropTestApp(t)
	cfg := a.dropConfig()
	if cfg.DefaultTunnel != "cloudflare" {
		t.Fatalf("expected defaultTunnel cloudflare, got %q", cfg.DefaultTunnel)
	}
	if !cfg.TunnelByDefault {
		t.Fatal("expected tunnelByDefault to be true by default")
	}
	for _, tc := range []struct {
		in, want string
	}{
		{"localtunnel", "cloudflare"},
		{"lt", "cloudflare"},
		{"bore", "cloudflare"},
		{"pinggy", "cloudflare"},
		{"serveo", "cloudflare"},
		{"serveo.net", "cloudflare"},
		{"cloudflare", "cloudflare"},
		{"localhostrun", "localhostrun"},
		{"localhost.run", "localhostrun"},
		{"lhr", "localhostrun"},
		{"none", "none"},
		{"invalid", ""},
	} {
		if got := normalizeDropTunnelProvider(tc.in); got != tc.want {
			t.Fatalf("normalizeDropTunnelProvider(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/drop/config", strings.NewReader(`{"defaultTunnel":"cloudflare","tunnelByDefault":false}`))
	rec := httptest.NewRecorder()
	a.hDropConfigSave(rec, req, c)
	if rec.Code != 200 {
		t.Fatalf("config save failed: %d %s", rec.Code, rec.Body.String())
	}
	cfg2 := a.dropConfig()
	if cfg2.DefaultTunnel != "cloudflare" || cfg2.TunnelByDefault {
		t.Fatalf("expected cloudflare and tunnelByDefault=false, got %+v", cfg2)
	}
}

func TestDropShareCreateVerifyRangeResumeAndMaxUses(t *testing.T) {
	a, c := newDropTestApp(t)
	shareDir := filepath.Join(t.TempDir(), "shared")
	if err := os.MkdirAll(filepath.Join(shareDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("Hello ActionTunnel Resumable Share!")
	filePath := filepath.Join(shareDir, "sub", "hello.txt")
	if err := os.WriteFile(filePath, content, 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Browse Cluster Master directory
	bReq := httptest.NewRequest(http.MethodGet, "/api/drop/browse?path="+url.QueryEscape(shareDir), nil)
	bRec := httptest.NewRecorder()
	a.hDropBrowse(bRec, bReq, c)
	if bRec.Code != 200 || !strings.Contains(bRec.Body.String(), `"sub"`) {
		t.Fatalf("browse failed: %d %s", bRec.Code, bRec.Body.String())
	}

	// 2. Create share link with maxUses=1, hours=24, tunnel off
	body, _ := json.Marshal(map[string]any{
		"paths":     []string{shareDir},
		"title":     "My Deliverable",
		"hours":     24,
		"maxUses":   1,
		"useTunnel": false,
	})
	sReq := httptest.NewRequest(http.MethodPost, "/api/drop/share", bytes.NewReader(body))
	sRec := httptest.NewRecorder()
	a.hDropShareCreate(sRec, sReq, c)
	if sRec.Code != 200 {
		t.Fatalf("share create failed: %d %s", sRec.Code, sRec.Body.String())
	}
	var sr map[string]any
	_ = json.Unmarshal(sRec.Body.Bytes(), &sr)
	tok, _ := sr["token"].(string)
	if tok == "" {
		t.Fatalf("missing share token: %+v", sr)
	}

	// 3. First guest verify -> consumes 1 of 1 uses and issues sessionId
	vReq := httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok+`"}`))
	vRec := httptest.NewRecorder()
	a.hDropVerify(vRec, vReq)
	if vRec.Code != 200 {
		t.Fatalf("share verify failed: %d %s", vRec.Code, vRec.Body.String())
	}
	if strings.Contains(vRec.Body.String(), shareDir) {
		t.Fatal("share verify leaked AbsPath to guest")
	}
	var vr map[string]any
	_ = json.Unmarshal(vRec.Body.Bytes(), &vr)
	if vr["mode"] != "share" {
		t.Fatalf("expected mode=share, got %+v", vr)
	}
	sid, _ := vr["sessionId"].(string)
	if sid == "" {
		t.Fatal("expected sessionId in verify response")
	}

	// 4. Re-verify with same sessionId (resume) -> succeeds without burning another use
	vReq2 := httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok+`","sessionId":"`+sid+`"}`))
	vRec2 := httptest.NewRecorder()
	a.hDropVerify(vRec2, vReq2)
	if vRec2.Code != 200 {
		t.Fatalf("resume verify failed: %d %s", vRec2.Code, vRec2.Body.String())
	}

	// 5. New visitor without sessionId -> rejected with 410 (max uses reached)
	vReq3 := httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok+`"}`))
	vRec3 := httptest.NewRecorder()
	a.hDropVerify(vRec3, vReq3)
	if vRec3.Code != 410 {
		t.Fatalf("expected 410 when maxUses reached, got %d %s", vRec3.Code, vRec3.Body.String())
	}

	// 6. Resumable Range download (bytes=6-17 -> "ActionTunnel")
	dReq := httptest.NewRequest(http.MethodGet, "/api/drop/file?id=0", nil)
	dReq.Header.Set("X-Drop-Token", tok)
	dReq.Header.Set("Range", "bytes=6-17")
	dRec := httptest.NewRecorder()
	a.hDropFileDownload(dRec, dReq)
	if dRec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d %s", dRec.Code, dRec.Body.String())
	}
	if dRec.Body.String() != "ActionTunnel" {
		t.Fatalf("expected range body %q, got %q", "ActionTunnel", dRec.Body.String())
	}
}

func TestDropE2EEncryptedUploadAndShareDownload(t *testing.T) {
	a, c := newDropTestApp(t)
	saveDir := filepath.Join(t.TempDir(), "drops")
	dropMu.Lock()
	_ = a.dropSaveConfigLocked(DropConfig{SaveDir: saveDir, Port: 47116, ProxyName: "drop"})
	dropMu.Unlock()

	// 1. Create upload link -> E2EKey is generated and stored on the job
	req := httptest.NewRequest(http.MethodPost, "/api/drop/link", strings.NewReader(`{"label":"Secret","hours":1,"useTunnel":false}`))
	rec := httptest.NewRecorder()
	a.hDropLinkCreate(rec, req, c)
	if rec.Code != 200 {
		t.Fatalf("create link failed: %d %s", rec.Code, rec.Body.String())
	}
	var cr map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &cr)
	tok := cr["token"].(string)
	jobID := cr["jobId"].(string)
	if cr["e2e"] != true {
		t.Fatalf("expected e2e:true in link create response, got %+v", cr)
	}
	dropMu.Lock()
	keyHex := a.dropJobsLocked()[0].E2EKey
	dropMu.Unlock()
	if len(keyHex) != 64 || !strings.HasPrefix(dropFragment(tok, keyHex), tok+".") {
		t.Fatalf("expected 64-hex E2EKey, got %q", keyHex)
	}

	// 2. Verify must report e2e:true without leaking the key
	vReq := httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok+`"}`))
	vRec := httptest.NewRecorder()
	a.hDropVerify(vRec, vReq)
	if vRec.Code != 200 || !strings.Contains(vRec.Body.String(), `"e2e":true`) || strings.Contains(vRec.Body.String(), keyHex) {
		t.Fatalf("unexpected verify response: %d %s", vRec.Code, vRec.Body.String())
	}

	// 3. Init & upload AES-256-GCM encrypted chunk
	plain := []byte("TopSecretDropPayload!")
	iReq := httptest.NewRequest(http.MethodPost, "/api/drop/init", strings.NewReader(`{"token":"`+tok+`","files":[{"name":"secret.txt","size":21,"fingerprint":"fp-sec"}]}`))
	iRec := httptest.NewRecorder()
	a.hDropInit(iRec, iReq)
	if iRec.Code != 200 {
		t.Fatalf("init failed: %d %s", iRec.Code, iRec.Body.String())
	}
	sealed, err := dropEncryptGCM(keyHex, plain)
	if err != nil {
		t.Fatal(err)
	}
	cReq := httptest.NewRequest(http.MethodPost, "/api/drop/chunk", bytes.NewReader(sealed))
	cReq.Header.Set("X-Drop-Token", tok)
	cReq.Header.Set("X-Drop-Job", jobID)
	cReq.Header.Set("X-Drop-File", "secret.txt")
	cReq.Header.Set("X-Drop-Offset", "0")
	cReq.Header.Set("X-Drop-Size", "21")
	cReq.Header.Set("X-Drop-Fingerprint", "fp-sec")
	cReq.Header.Set("X-Drop-E2E", "1")
	cRec := httptest.NewRecorder()
	a.hDropChunk(cRec, cReq)
	if cRec.Code != 200 {
		t.Fatalf("encrypted chunk failed: %d %s", cRec.Code, cRec.Body.String())
	}

	// 4. Share the uploaded file back out and download an E2EE Range chunk
	dropMu.Lock()
	jobs := a.dropJobsLocked()
	subdir := jobs[0].SaveSubdir
	dropMu.Unlock()
	uploadedPath := filepath.Join(saveDir, subdir, "secret.txt")
	sBody, _ := json.Marshal(map[string]any{"paths": []string{uploadedPath}, "hours": 1, "useTunnel": false})
	sReq := httptest.NewRequest(http.MethodPost, "/api/drop/share", bytes.NewReader(sBody))
	sRec := httptest.NewRecorder()
	a.hDropShareCreate(sRec, sReq, c)
	if sRec.Code != 200 {
		t.Fatalf("share create failed: %d %s", sRec.Code, sRec.Body.String())
	}
	var sr map[string]any
	_ = json.Unmarshal(sRec.Body.Bytes(), &sr)
	sTok := sr["token"].(string)
	if sr["e2e"] != true {
		t.Fatalf("expected e2e:true in share create response, got %+v", sr)
	}
	dropMu.Lock()
	sKeyHex := a.dropSharesLocked()[0].E2EKey
	dropMu.Unlock()

	dReq := httptest.NewRequest(http.MethodGet, "/api/drop/file?id=0", nil)
	dReq.Header.Set("X-Drop-Token", sTok)
	dReq.Header.Set("X-Drop-E2E", "1")
	dReq.Header.Set("Range", "bytes=3-8")
	dRec := httptest.NewRecorder()
	a.hDropFileDownload(dRec, dReq)
	if dRec.Code != http.StatusPartialContent || dRec.Header().Get("X-Drop-E2E") != "1" {
		t.Fatalf("expected 206 E2E response, got %d %s", dRec.Code, dRec.Body.String())
	}
	dec, err := dropDecryptGCM(sKeyHex, dRec.Body.Bytes())
	if err != nil || string(dec) != "Secret" {
		t.Fatalf("decrypt share range failed: err=%v got=%q", err, dec)
	}
}

func TestDropTunnelLifecycleReconcile(t *testing.T) {
	a, _ := newDropTestApp(t)
	a.stopAllDropTunnels()
	defer a.stopAllDropTunnels()

	now := time.Now().Unix()
	dropMu.Lock()
	_ = a.dropSaveJobsLocked([]DropJob{
		{ID: "j1", Status: "awaiting", TunnelProvider: dropTunnelCloudflare, CreatedAt: now, UpdatedAt: now, ExpiresAt: now + 3600},
		{ID: "j2", Status: "awaiting", TunnelProvider: dropTunnelCloudflare, CreatedAt: now, UpdatedAt: now, ExpiresAt: now + 3600},
	})
	dropMu.Unlock()

	dropTunnelMu.Lock()
	dropTunnels[dropTunnelCloudflare] = &dropTunnelState{provider: dropTunnelCloudflare, running: true, url: "https://test.trycloudflare.com", ready: make(chan struct{})}
	dropTunnels["stale"] = &dropTunnelState{provider: "stale", running: true, url: "https://stale.example", ready: make(chan struct{})}
	dropTunnelMu.Unlock()

	// Unused tunnel closes; Cloudflare stays open for j1 & j2.
	a.reconcileDropTunnels()
	dropTunnelMu.Lock()
	_, hasCF := dropTunnels[dropTunnelCloudflare]
	_, hasStale := dropTunnels["stale"]
	dropTunnelMu.Unlock()
	if !hasCF || hasStale {
		t.Fatalf("expected cloudflare open and stale closed, got cf=%v stale=%v", hasCF, hasStale)
	}

	// Complete j1: j2 still active so Cloudflare stays open.
	dropMu.Lock()
	jobs := a.dropJobsLocked()
	jobs[0].Status = "completed"
	_ = a.dropSaveJobsLocked(jobs)
	dropMu.Unlock()
	a.reconcileDropTunnels()
	dropTunnelMu.Lock()
	_, hasCF = dropTunnels[dropTunnelCloudflare]
	dropTunnelMu.Unlock()
	if !hasCF {
		t.Fatal("expected cloudflare to remain open while j2 is still active")
	}

	// Expire j2: now all jobs are done/expired so Cloudflare must close.
	dropMu.Lock()
	jobs = a.dropJobsLocked()
	jobs[1].ExpiresAt = now - 10
	_ = a.dropSaveJobsLocked(jobs)
	dropMu.Unlock()
	a.reconcileDropTunnels()
	dropTunnelMu.Lock()
	_, hasCF = dropTunnels[dropTunnelCloudflare]
	dropTunnelMu.Unlock()
	if hasCF {
		t.Fatal("expected cloudflare to close after all jobs completed or expired")
	}
}

func TestDropMasterOnlyAndReservedServicePorts(t *testing.T) {
	a := newTestApp(t)
	a.node.Port = 47110
	a.node.SiteKey = []byte("site-key")
	a.node.NodeID = "worker-2"
	putStabilityTestRec(t, a, "node", "master-1", &NodeRec{Name: "NAS", Kind: "nas", Port: 47110, PubPort: 47110})
	putStabilityTestRec(t, a, "node", "worker-2", &NodeRec{Name: "PC", Kind: "pc", Port: 47110, PubPort: 47120})
	a.mu.Lock()
	a.lastHolder = "master-1"
	a.online = map[string]time.Time{"master-1": time.Now(), "worker-2": time.Now()}
	a.mu.Unlock()

	if a.isDropMaster() {
		t.Fatal("expected worker-2 not to be drop master when master-1 is relayHolder")
	}
	rec := httptest.NewRecorder()
	a.dropMasterOnly(a.hDropPage)(rec, httptest.NewRequest(http.MethodGet, "/drop", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on non-master node, got %d", rec.Code)
	}

	a.mu.Lock()
	avoid := a.clusterOutsidePortsLocked()
	a.mu.Unlock()
	for _, p := range []int{47110, 47111, 47112, 47113, 47114, 47115, 47116, 47118, 64738} {
		if !avoid[p] {
			t.Fatalf("expected reserved service port %d in clusterOutsidePortsLocked on non-master node", p)
		}
	}
}

func TestSSHTunnelURLRegexAndBuiltInAvailability(t *testing.T) {
	a := newTestApp(t)
	if !a.dropTunnelAvailable(dropTunnelLocalhostRun) {
		t.Fatal("expected localhost.run to be built-in and always available")
	}

	for _, tc := range []struct {
		line string
		want string
	}{
		{"a1b2c3d4.lhr.life tunneled with tls termination, https://a1b2c3d4.lhr.life", "https://a1b2c3d4.lhr.life"},
		{"da9ef6ffa5af08.app.lhr.life tunneled with tls termination, https://da9ef6ffa5af08.app.lhr.life", "https://da9ef6ffa5af08.app.lhr.life"},
		{"Manage at https://admin.localhost.run", ""},
	} {
		if got := reLocalhostRunURL.FindString(tc.line); got != tc.want {
			t.Fatalf("reLocalhostRunURL.FindString(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
}
