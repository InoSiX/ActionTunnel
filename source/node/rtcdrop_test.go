package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRTCDropRel(t *testing.T) {
	for _, ok := range []string{"a.txt", "Folder/sub/b (2).jpg", "é.png"} {
		if !rtcDropRelOK(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "..", "a/../b", "/abs", `a\b`, "C:/x", "a//b", "dot.", "sp ", "a\x01", "a|b"} {
		if rtcDropRelOK(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func rtcDropReq(method, target string, body []byte) *http.Request {
	r := httptest.NewRequest(method, target, bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:5000"
	return r
}

// One chunk each way, with the tray app's loop played by the test.
func TestRTCDropRelay(t *testing.T) {
	a := newTestApp(t)
	rtcSessions.Store("s1", &rtcSession{id: "s1", user: "ann"})
	defer rtcSessions.Delete("s1")
	c := &Ctx{Name: "ann", U: &UserRec{}}
	for _, out := range []bool{false, true} {
		d := &rtcDrop{id: "d" + map[bool]string{true: "o", false: "i"}[out], out: out, sids: map[string]bool{"s1": true}, files: []rtcDropFile{{Rel: "x.bin", Size: 5}},
			tasks: make(chan *rtcDropTask), done: make(chan struct{}), state: "ready"}
		d.touch()
		rtcDropAdd(d)
		got := make(chan string, 1)
		go func() {
			next := func(reply string, body []byte) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				r := rtcDropReq("POST", "/api/local/rtcdrop/next?drop="+d.id, body)
				if reply != "" {
					r.Header.Set("X-AT-Reply", reply)
				}
				a.hRTCDropNext(w, r)
				return w
			}
			w := next("", nil)
			b, _ := io.ReadAll(w.Body)
			got <- w.Header().Get("X-AT-Op") + ":" + string(b)
			if out {
				next("ok", []byte("hello"))
			} else {
				next("ok", nil)
			}
		}()
		w := httptest.NewRecorder()
		q := "?id=s1&drop=" + d.id + "&i=0&off=0"
		if out {
			a.hRTCDropOut(w, rtcDropReq("GET", "/api/rtc/drop/out"+q, nil), c)
			if w.Body.String() != "hello" || <-got != "read:" {
				t.Fatalf("out: %d %q", w.Code, w.Body)
			}
		} else {
			a.hRTCDropPut(w, rtcDropReq("PUT", "/api/rtc/drop/file"+q, []byte("hello")), c)
			if w.Code != 200 || <-got != "write:hello" {
				t.Fatalf("in: %d %q", w.Code, w.Body)
			}
		}
		d.finish("done", true, "")
	}
	// another account, and a guest's session, are refused
	w := httptest.NewRecorder()
	a.hRTCDropState(w, rtcDropReq("GET", "/api/rtc/drop?id=s1&drop=di", nil), &Ctx{Name: "bob"})
	if w.Code != 404 || !strings.Contains(w.Body.String(), "ended") {
		t.Fatalf("another account: %d %s", w.Code, w.Body)
	}
}
