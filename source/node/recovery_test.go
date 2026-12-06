package main

import (
	"bufio"
	"encoding/json"
	"net"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSMTP accepts mail on a local port and keeps each message's data.
func fakeSMTP(t *testing.T) (port string, mails func() []string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	got := []string{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				rd := bufio.NewReader(c)
				w := func(s string) { c.Write([]byte(s + "\r\n")) }
				w("220 test")
				for {
					l, err := rd.ReadString('\n')
					if err != nil {
						return
					}
					cmd := strings.ToUpper(strings.TrimSpace(l))
					switch {
					case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
						w("250 test")
					case cmd == "DATA":
						w("354 go")
						var b strings.Builder
						for {
							l, _ := rd.ReadString('\n')
							if strings.TrimSpace(l) == "." {
								break
							}
							b.WriteString(l)
						}
						mu.Lock()
						got = append(got, b.String())
						mu.Unlock()
						w("250 ok")
					case cmd == "QUIT":
						w("221 bye")
						return
					default:
						w("250 ok")
					}
				}
			}(c)
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, got...) }
}

func TestMasterRecoveryEmail(t *testing.T) {
	a, h, priv := loginTestApp(t)
	port, mails := fakeSMTP(t)
	b, _ := json.Marshal(SiteSettings{SMTP: map[string]string{"host": "127.0.0.1", "port": port, "from": "at@example.test"}})
	a.db.Recs[rkey("settings", "site")] = &Record{Kind: "settings", ID: "site", Ver: 1, Data: b}
	// root's record carries a password and the site key, as after setup
	root := a.userRec("root")
	setPassword(root, "old-master-pass", priv)
	a.mu.Lock()
	if err := a.recPut("user", "root", root, false, "root", priv); err != nil {
		t.Fatal(err)
	}
	a.mu.Unlock()

	if w := call(h, "POST", "/api/me/recovery", tokGood, `{"email":"me@example.test"}`); w.Code != 403 {
		t.Fatalf("non-master: %d", w.Code)
	}
	if w := call(h, "POST", "/api/me/recovery", tokRoot, `{"email":"me@example.test"}`); w.Code != 200 {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	m := mails()
	sec := regexp.MustCompile(`#/recover/([0-9a-f]+)`).FindStringSubmatch(strings.Join(m, ""))
	if len(m) != 1 || sec == nil {
		t.Fatalf("mail: %q", m)
	}
	x := decode[RecoveryRec](a.recGet("recovery", "master"))
	if x == nil || strings.Contains(string(a.recGet("recovery", "master").Data), sec[1]) {
		t.Fatal("record missing, or it holds the secret")
	}
	// wrong secret: refused
	if w := call(h, "POST", "/api/account/recover/start", "", `{"secret":"00ff"}`); w.Code != 401 {
		t.Fatalf("wrong secret: %d", w.Code)
	}
	// no code asked for yet: the password cannot be set with the link alone
	if w := call(h, "POST", "/api/account/recover", "", `{"secret":"`+sec[1]+`","code":"123456","password":"new-master-pass"}`); w.Code != 401 {
		t.Fatalf("link alone: %d", w.Code)
	}
	if w := call(h, "POST", "/api/account/recover/start", "", `{"secret":"`+sec[1]+`"}`); w.Code != 200 {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	code := regexp.MustCompile(`code: (\d{6})`).FindStringSubmatch(strings.Join(mails(), ""))
	if code == nil {
		t.Fatalf("no code mailed: %q", mails())
	}
	if w := call(h, "POST", "/api/account/recover/start", "", `{"secret":"`+sec[1]+`"}`); w.Code != 429 {
		t.Fatalf("second code at once: %d", w.Code)
	}
	wrong := "000000"
	if code[1] == wrong {
		wrong = "111111"
	}
	if w := call(h, "POST", "/api/account/recover", "", `{"secret":"`+sec[1]+`","code":"`+wrong+`","password":"new-master-pass"}`); w.Code != 401 {
		t.Fatalf("wrong code: %d", w.Code)
	}
	w := call(h, "POST", "/api/account/recover", "", `{"secret":"`+sec[1]+`","code":"`+code[1]+`","password":"new-master-pass"}`)
	if w.Code != 200 {
		t.Fatalf("recover: %d %s", w.Code, w.Body)
	}
	u := a.userRec("root")
	if !u.checkPw("new-master-pass") || !u.unlockKey("new-master-pass").Equal(priv) {
		t.Fatal("new password does not open the same master key")
	}
	if a.recGet("recovery", "master") != nil || a.sessions[tokRoot] != nil {
		t.Fatal("link still usable, or old session left")
	}
	if w := call(h, "POST", "/api/account/recover", "", `{"secret":"`+sec[1]+`","password":"other-master-pass"}`); w.Code != 401 {
		t.Fatalf("second use: %d", w.Code)
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(mails()); n != 3 {
		t.Fatalf("reset notice not mailed (%d mails)", n)
	}
}

func TestMasterRecoveryCodeExpires(t *testing.T) {
	a, h, priv := loginTestApp(t)
	port, mails := fakeSMTP(t)
	b, _ := json.Marshal(SiteSettings{SMTP: map[string]string{"host": "127.0.0.1", "port": port, "from": "at@example.test"}})
	a.db.Recs[rkey("settings", "site")] = &Record{Kind: "settings", ID: "site", Ver: 1, Data: b}
	root := a.userRec("root")
	setPassword(root, "old-master-pass", priv)
	a.mu.Lock()
	a.recPut("user", "root", root, false, "root", priv)
	a.mu.Unlock()
	call(h, "POST", "/api/me/recovery", tokRoot, `{"email":"me@example.test"}`)
	sec := regexp.MustCompile(`#/recover/([0-9a-f]+)`).FindStringSubmatch(strings.Join(mails(), ""))
	call(h, "POST", "/api/account/recover/start", "", `{"secret":"`+sec[1]+`"}`)
	code := regexp.MustCompile(`code: (\d{6})`).FindStringSubmatch(strings.Join(mails(), ""))
	recCodeMu.Lock()
	recCode.exp = time.Now().Add(-time.Second)
	recCodeMu.Unlock()
	w := call(h, "POST", "/api/account/recover", "", `{"secret":"`+sec[1]+`","code":"`+code[1]+`","password":"new-master-pass"}`)
	if w.Code != 401 || !strings.Contains(w.Body.String(), "expired") {
		t.Fatalf("expired code: %d %s", w.Code, w.Body)
	}
	if a.userRec("root").checkPw("new-master-pass") {
		t.Fatal("password changed with an expired code")
	}
}
