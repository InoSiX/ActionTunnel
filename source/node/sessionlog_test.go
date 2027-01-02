package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// A replaced phone session says what ended it, and its later refusal carries the same id.
func TestSessionEndIsLogged(t *testing.T) {
	a := &App{dir: t.TempDir(), sessions: map[string]*Session{"t1": {Token: "t1", User: "bob", Kind: "app", Device: "d1"}}}
	a.endPhoneSessionsLocked("bob", "d1", "", "replaced by a newer sign-in")
	r := httptest.NewRequest("GET", "/api/me", nil)
	r.Header.Set("X-AT-App", "1.0.26")
	a.noteUnknownSession(r, "t1", "203.0.113.9")
	a.noteUnknownSession(r, "t1", "203.0.113.9") // once only

	got := a.readAudit(10, "")
	if len(got) != 2 {
		t.Fatalf("entries: %+v", got)
	}
	id := sessID("t1")
	if got[0].Action != "session.end" || got[0].Detail != "app "+id+": replaced by a newer sign-in" || got[0].User != "bob" {
		t.Errorf("end: %+v", got[0])
	}
	if got[1].Action != "session.refused" || !strings.Contains(got[1].Detail, id) || !strings.Contains(got[1].Detail, "GET /api/me") {
		t.Errorf("refused: %+v", got[1])
	}
}
