package main

import "testing"

func TestGroupPhoneSessions093(t *testing.T) {
	all := []map[string]any{
		{"kind": "web", "id": "w1", "lastUsed": int64(5)},
		{"kind": "app", "id": "a1", "node": "n1", "phone": "bob|s26", "app": "0.9.1", "lastUsed": int64(10), "current": false},
		{"kind": "app", "id": "a2", "node": "n2", "phone": "bob|s26", "app": "0.9.2", "lastUsed": int64(20), "current": false},
		{"kind": "app", "id": "a3", "node": "n1", "phone": "bob|s26", "app": "0.9.2", "lastUsed": int64(15), "current": false},
		{"kind": "app", "id": "b1", "node": "n1", "phone": "bob|tab", "app": "0.9.2", "lastUsed": int64(1)},
	}
	out := groupPhoneSessions(all)
	if len(out) != 3 {
		t.Fatalf("want 3 entries, got %d", len(out))
	}
	g := out[1]
	if g["id"] != "a2" || len(g["also"].([]map[string]any)) != 2 || len(g["apps"].([]string)) != 2 {
		t.Fatalf("group %v", g)
	}
}

func TestEndPhoneSessions093(t *testing.T) {
	a := &App{sessions: map[string]*Session{
		"t1": {Token: "t1", User: "bob", Kind: "app", Device: "d1"},
		"t2": {Token: "t2", User: "bob", Kind: "app", Device: "d1"},
		"t3": {Token: "t3", User: "bob", Kind: "web", Device: "d1"},
		"t4": {Token: "t4", User: "bob", Kind: "app", Device: "d2"},
	}}
	if n := a.endPhoneSessionsLocked("bob", "d1", "t2", "test"); n != 1 {
		t.Fatalf("ended %d", n)
	}
}
