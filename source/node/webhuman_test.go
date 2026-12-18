package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClamp01(t *testing.T) {
	if clamp01(-0.5) != 0 || clamp01(1.5) != 1 || clamp01(0.42) != 0.42 {
		t.Fatal("clamp01 bounds failed")
	}
}

func TestWebsiteHumanCheckRelayAndAuth(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)

	cookieName := fmt.Sprintf("passed_%d", time.Now().UnixNano())
	// Fake human-check page with a large top-left checkbox so click coordinates are unambiguous.
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if c, _ := r.Cookie(cookieName); c == nil {
			w.Header().Set("cf-mitigated", "challenge")
			w.WriteHeader(403)
			fmt.Fprintf(w, `<!doctype html><html><head><title>Just a moment...</title><style>body{margin:0}#ok{width:80px;height:80px;position:fixed;left:40px;top:40px;cursor:pointer}</style></head><body><input type="checkbox" id="ok" onclick="document.cookie='%s=1; path=/';location.reload()"><p style="margin:140px 40px">Verify you are human</p></body></html>`, cookieName)
			return
		}
		fmt.Fprint(w, `<!doctype html><html><head><title>The site</title></head><body><p>Welcome</p></body></html>`)
	}))
	defer site.Close()

	a := newTestApp(t)
	v, err := openVault(a.dir)
	if err != nil {
		t.Fatalf("openVault: %v", err)
	}
	a.vault = v
	a.jobs = &JobQueue{a: a}
	j := &Job{ID: "j-humantest", Owner: "alice", NodeName: "TestPC"}
	j.Node = "node-1"
	j.Src, j.Depth, j.MaxPages, j.MaxMB = []string{site.URL + "/"}, new(int), 10, 100
	a.jobs.jobs = []*Job{j}

	dir := t.TempDir()
	done := make(chan string, 1)
	go func() {
		a.jobs.execWebsite(j, &localStore{base: dir}, Loc{}, func(s, m string) { done <- s + " " + m })
	}()

	// Wait until the human check is registered and waiting for the requester.
	var hc *humanCheck
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if hc = getHumanCheck(j.ID); hc != nil {
			break
		}
		select {
		case st := <-done:
			t.Fatalf("job finished before human check appeared: %s; log=%v", st, j.Log)
		default:
			time.Sleep(250 * time.Millisecond)
		}
	}
	if hc == nil {
		t.Fatalf("human check was not registered; status=%s log=%v", j.Status, j.Log)
	}

	// Verify job Attention metadata is populated for the requesting UI.
	a.jobs.mu.Lock()
	att := j.Attention
	a.jobs.mu.Unlock()
	if att == nil || att.Kind != "human" || att.URL == "" {
		t.Fatalf("unexpected Attention: %+v", att)
	}

	// Unauthorized user must be denied (403) on both GET and POST.
	bob := &Ctx{Name: "bob", U: &UserRec{Name: "bob"}}
	rw := httptest.NewRecorder()
	a.hWebHumanState(rw, httptest.NewRequest("GET", "/api/websites/human?id="+j.ID, nil), bob)
	if rw.Code != 403 {
		t.Fatalf("GET unauthorized = %d, want 403", rw.Code)
	}
	rw = httptest.NewRecorder()
	a.hWebHumanAct(rw, httptest.NewRequest("POST", "/api/websites/human", bytes.NewBufferString(`{"id":"`+j.ID+`","action":"click","x":0.1,"y":0.1}`)), bob)
	if rw.Code != 403 {
		t.Fatalf("POST unauthorized = %d, want 403", rw.Code)
	}

	// Authorized requester gets a live JPEG screenshot and viewport dimensions.
	alice := &Ctx{Name: "alice", U: &UserRec{Name: "alice"}}
	rw = httptest.NewRecorder()
	a.hWebHumanState(rw, httptest.NewRequest("GET", "/api/websites/human?id="+j.ID, nil), alice)
	if rw.Code != 200 {
		t.Fatalf("GET authorized = %d: %s", rw.Code, rw.Body.String())
	}
	var state struct {
		Active bool    `json:"active"`
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
		Frame  string  `json:"frame"`
	}
	if err := json.Unmarshal(rw.Body.Bytes(), &state); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if !state.Active || state.Width <= 0 || state.Height <= 0 || !strings.HasPrefix(state.Frame, "data:image/jpeg;base64,") {
		t.Fatalf("unexpected state: active=%v w=%v h=%v framePrefix=%v", state.Active, state.Width, state.Height, strings.HasPrefix(state.Frame, "data:image/jpeg;base64,"))
	}

	// Authorized requester clicks the checkbox at its normalized coordinates (center of 40..120, 40..120).
	nx := 80.0 / state.Width
	ny := 80.0 / state.Height
	body := fmt.Sprintf(`{"id":%q,"action":"click","x":%f,"y":%f,"button":"left","clickCount":1}`, j.ID, nx, ny)
	rw = httptest.NewRecorder()
	a.hWebHumanAct(rw, httptest.NewRequest("POST", "/api/websites/human", bytes.NewBufferString(body)), alice)
	if rw.Code != 200 {
		t.Fatalf("POST click = %d: %s", rw.Code, rw.Body.String())
	}

	// The backup should now clear the check and save the real page.
	select {
	case st := <-done:
		if !strings.HasPrefix(st, "done") {
			t.Fatalf("status %s; log=%v", st, j.Log)
		}
	case <-time.After(60 * time.Second):
		t.Fatalf("timed out waiting for job to finish after click; log=%v", j.Log)
	}

	// Verify state now reports inactive + passed.
	rw = httptest.NewRecorder()
	a.hWebHumanState(rw, httptest.NewRequest("GET", "/api/websites/human?id="+j.ID, nil), alice)
	if rw.Code != 200 {
		t.Fatalf("GET after pass = %d: %s", rw.Code, rw.Body.String())
	}
	var after struct {
		Active bool `json:"active"`
		Passed bool `json:"passed"`
	}
	_ = json.Unmarshal(rw.Body.Bytes(), &after)
	if after.Active || !after.Passed {
		t.Fatalf("expected active=false passed=true, got %+v", after)
	}

	saved, _ := filepath.Glob(filepath.Join(dir, "*", "*", "index.html"))
	if len(saved) != 1 {
		t.Fatalf("page not saved: %v", saved)
	}
	if x, _ := os.ReadFile(saved[0]); !strings.Contains(string(x), "Welcome") {
		t.Fatalf("saved check instead of page: %s", x)
	}
	_ = context.Background()
}
