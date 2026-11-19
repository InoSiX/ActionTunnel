package main

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Sessions saved before a restart come back after it, once, and only while fresh.
func TestSessionsSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	v, err := openVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(nil)
	a := &App{dir: dir, vault: v, sessions: map[string]*Session{
		"tok1": {Token: "tok1", User: "master", Kind: "web", Exp: time.Now().Add(time.Hour), Priv: priv},
		"old":  {Token: "old", User: "x", Exp: time.Now().Add(-time.Minute)},
	}}
	a.saveSessions()
	b := &App{dir: dir, vault: v, sessions: map[string]*Session{}}
	b.loadSessions()
	s := b.sessions["tok1"]
	if s == nil || s.User != "master" || !s.Priv.Equal(priv) {
		t.Fatalf("session not restored: %+v", s)
	}
	if b.sessions["old"] != nil {
		t.Fatal("expired session restored")
	}
	if _, err := os.Stat(filepath.Join(dir, sessionsFile)); !os.IsNotExist(err) {
		t.Fatal("sessions file kept after loading")
	}
}

func TestVPNBlocked(t *testing.T) {
	vpnBlock.Store("100.88.1.2", [2]bool{true, true})
	if !vpnBlocked("100.88.1.2", false, 443) || !vpnBlocked("100.88.1.2", true, 443) {
		t.Fatal("expected TCP and UDP blocked")
	}
	if vpnBlocked("100.88.1.2", true, 53) {
		t.Fatal("DNS must pass")
	}
	if vpnBlocked("100.88.9.9", false, 80) {
		t.Fatal("unknown peer blocked")
	}
}
