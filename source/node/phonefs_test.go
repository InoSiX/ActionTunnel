package main

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A PC asks for a phone's folder and a file; the phone picks the requests up from
// /api/phone/want and answers to the same device (0.7.4).
func TestPhoneFsRoundTrip(t *testing.T) {
	a := &App{online: map[string]time.Time{}}
	a.node.NodeID = "n1"
	a.db.Recs = map[string]*Record{}
	dd, _ := json.Marshal(DeviceRec{Name: "Pixel", Kind: "android", Owner: "six"})
	a.db.Recs[rkey("device", "ph1")] = &Record{Kind: "device", ID: "ph1", Data: dd}
	pc := &Ctx{U: &UserRec{Name: "six", Status: "active"}, Name: "six"}
	phone := &Ctx{U: pc.U, Name: "six", Dev: "ph1"}

	// the phone: wait for requests, answer the listing, stream the file
	go func() {
		for i := 0; i < 2; i++ {
			var reqs []phoneFsReq
			for len(reqs) == 0 {
				time.Sleep(20 * time.Millisecond)
				reqs = phoneFsTake("ph1")
			}
			q := reqs[0]
			if q.Op == "list" {
				w := httptest.NewRecorder()
				a.hPhoneFsAnswer(w, httptest.NewRequest("POST", "/api/phonefs/answer?id="+q.ID, strings.NewReader(`{"ok":true,"entries":[{"name":"a.jpg","size":5}]}`)), phone)
			} else {
				w := httptest.NewRecorder()
				a.hPhoneFsData(w, httptest.NewRequest("PUT", "/api/phonefs/data?id="+q.ID+"&name=a.jpg&size=5", strings.NewReader("hello")), phone)
			}
		}
	}()
	w := httptest.NewRecorder()
	a.hPhoneFs(w, httptest.NewRequest("GET", "/api/phonefs?dev=ph1&op=list&path=0", nil), pc)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "a.jpg") {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	a.hPhoneFs(w, httptest.NewRequest("GET", "/api/phonefs?dev=ph1&op=read&path=0/a.jpg", nil), pc)
	b, _ := io.ReadAll(w.Body)
	if w.Code != 200 || string(b) != "hello" {
		t.Fatalf("read: %d %q", w.Code, b)
	}
	// someone else's phone is refused
	w = httptest.NewRecorder()
	a.hPhoneFs(w, httptest.NewRequest("GET", "/api/phonefs?dev=ph1&op=list", nil), &Ctx{U: &UserRec{Name: "guest"}, Name: "guest"})
	if w.Code != 403 {
		t.Fatalf("other account: %d", w.Code)
	}
}

func TestMumlaTicket(t *testing.T) {
	a := &App{}
	a.node.SiteKey = make([]byte, 32)
	a.db.Recs = map[string]*Record{}
	ud, _ := json.Marshal(UserRec{Name: "six", Status: "active"})
	a.db.Recs[rkey("user", "six")] = &Record{Kind: "user", ID: "six", Data: ud}
	dd, _ := json.Marshal(DeviceRec{Name: "Pixel", Kind: "android", Owner: "six"})
	a.db.Recs[rkey("device", "ph1")] = &Record{Kind: "device", ID: "ph1", Data: dd}
	ms := newMumbleServer(a)
	tk := mumlaTicket(a.node.SiteKey, "six", "ph1", time.Now().Add(12*time.Hour).Unix())
	if u, _, err := ms.authenticate("", tk, "127.0.0.1"); err != nil || u != "six" {
		t.Fatalf("valid ticket refused: %v", err)
	}
	for _, r := range tk {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			t.Fatalf("Mumla cuts the password at punctuation; ticket has %q", r)
		}
	}
	moved := strings.Replace(tk, hex.EncodeToString([]byte("|ph1|")), hex.EncodeToString([]byte("|ph2|")), 1)
	if moved == tk {
		t.Fatal("test did not move the ticket")
	}
	if _, _, err := ms.authenticate("", moved, "127.0.0.1"); err == nil {
		t.Fatal("a ticket moved to another phone must fail")
	}
	if u, _, err := ms.authenticate("", mumlaTicketV2(a.node.SiteKey, "six", "ph1", time.Now().Add(12*time.Hour).Unix()), "127.0.0.1"); err != nil || u != "six" {
		t.Fatalf("0.7.5 ticket refused: %v", err)
	}
	if _, _, err := ms.authenticate("", mumlaTicket(a.node.SiteKey, "six", "ph1", time.Now().Add(-time.Minute).Unix()), "127.0.0.1"); err == nil {
		t.Fatal("an expired ticket must fail")
	}
	dd, _ = json.Marshal(DeviceRec{Name: "Pixel", Kind: "android", Owner: "six", Revoked: true})
	a.db.Recs[rkey("device", "ph1")].Data = dd
	if _, _, err := ms.authenticate("", tk, "127.0.0.1"); err == nil {
		t.Fatal("a revoked phone's ticket must fail")
	}
}
