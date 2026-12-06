package main

import (
	"encoding/json"
	"testing"
)

func TestNotesAck(t *testing.T) {
	a, h, _ := loginTestApp(t)
	fail := "The update to 0.8.5 did not take: SiX-NAS still runs 0.8.4."
	a.raiseFor([]string{"root"}, "update_failed", "SiX-NAS", "Update failed on SiX-NAS", fail, "critical")
	a.raiseFor([]string{"root"}, "update_failed", "SiX-NAS", "Update failed on SiX-NAS", fail, "critical")
	list := func() (notes []Note, acked []map[string]any) {
		t.Helper()
		w := call(h, "GET", "/api/notifications", tokRoot, "")
		if w.Code != 200 {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		var out struct {
			Notes []Note
			Acked []map[string]any
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.Notes, out.Acked
	}
	n, _ := list()
	if len(n) != 2 || n[0].Key == "" || n[0].Key != n[1].Key {
		t.Fatalf("two repeats with one key: %+v", n)
	}
	b, _ := json.Marshal(map[string]string{"key": n[0].Key, "type": n[0].Type, "node": n[0].Node, "title": n[0].Title, "body": n[0].Body, "level": n[0].Level})
	if w := call(h, "POST", "/api/notifications/ack", tokRoot, string(b)); w.Code != 200 {
		t.Fatalf("ack: %d %s", w.Code, w.Body)
	}
	// the repeats are gone, and a new repeat stays hidden and sends no push
	a.raiseFor([]string{"root"}, "update_failed", "SiX-NAS", "Update failed on SiX-NAS", fail, "critical")
	a.mu.Lock()
	push := a.notAcked([]string{"root", "alice"}, n[0].Key)
	a.mu.Unlock()
	if len(push) != 1 || push[0] != "alice" {
		t.Fatalf("push goes to %v, want only alice", push)
	}
	n2, acked := list()
	if len(n2) != 0 {
		t.Fatalf("acknowledged alert still listed: %+v", n2)
	}
	if len(acked) != 1 || acked[0]["repeats"].(float64) != 3 || acked[0]["title"] != "Update failed on SiX-NAS" {
		t.Fatalf("acked list: %+v", acked)
	}
	// the condition changes: another version is another alert
	a.raiseFor([]string{"root"}, "update_failed", "SiX-NAS", "Update failed on SiX-NAS", "The update to 0.8.6 did not take: SiX-NAS still runs 0.8.4.", "critical")
	if n3, _ := list(); len(n3) != 1 {
		t.Fatalf("a changed alert must show: %+v", n3)
	}
	// a rule alert with a new reading is the same alert
	a.raiseFor([]string{"root"}, "rule:cpu", "SiX-PC", "CPU hot", "CPU load on SiX-PC: 95%", "warning")
	a.raiseFor([]string{"root"}, "rule:cpu", "SiX-PC", "CPU hot", "CPU load on SiX-PC: 97%", "warning")
	n4, _ := list()
	rk := map[string]bool{}
	for _, x := range n4 {
		if x.Type == "rule:cpu" {
			rk[x.Key] = true
		}
	}
	if len(n4) != 3 || len(rk) != 1 {
		t.Fatalf("rule repeats: %+v", n4)
	}
	// show again
	b, _ = json.Marshal(map[string]string{"unack": n[0].Key})
	if w := call(h, "POST", "/api/notifications/ack", tokRoot, string(b)); w.Code != 200 {
		t.Fatalf("unack: %d %s", w.Code, w.Body)
	}
	if n5, acked := list(); len(n5) != 6 || len(acked) != 0 {
		t.Fatalf("after show again: %d notes, %d acked", len(n5), len(acked))
	}
	// the acknowledgement lives in the account's signed record, which the cluster shares
	b, _ = json.Marshal(map[string]string{"key": n[0].Key, "title": "x"})
	call(h, "POST", "/api/notifications/ack", tokRoot, string(b))
	a.mu.Lock()
	u := a.userRec("root")
	a.mu.Unlock()
	if u == nil || !u.hasAck(n[0].Key) {
		t.Fatal("ack not in the user record")
	}
	if w := call(h, "POST", "/api/notifications/ack", tokRoot, `{}`); w.Code != 400 {
		t.Fatalf("empty ack: %d", w.Code)
	}
}

func TestAckClip(t *testing.T) {
	if s := ackClip("héllo", 2); s != "h…" {
		t.Fatalf("%q", s)
	}
}
