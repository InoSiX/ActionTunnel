package main

// ---------- Files in the chat, and DCC for IRC programs (0.7.1) ----------
//
// Anyone in a channel can send a file: the apps upload it to the Cluster Master, and a line
// with the file shows in the channel, with a download button. IRC programs in the channel
// are offered the file by DCC SEND (the Cluster Master sends it when they accept). An IRC
// program can send a file the same way: DCC SEND to a channel, or to someone's nick; the
// Cluster Master receives it and shows it in the channel like any other file.
// Files are kept for 14 days (20 GB in all at most), then removed.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type chatFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

const chatFileMax = 4 << 30
const chatStoreMax = 20 << 30

func (a *App) chatFileDir() string {
	d := filepath.Join(a.dir, "chatfiles")
	os.MkdirAll(d, 0o700)
	return d
}

var chatFileID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// chatFileClean drops files older than 14 days, then the oldest while over 20 GB.
func (a *App) chatFileClean() {
	d := a.chatFileDir()
	ents, _ := os.ReadDir(d)
	type f struct {
		p    string
		mod  time.Time
		size int64
	}
	l := []f{}
	var total int64
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && !e.IsDir() {
			p := filepath.Join(d, e.Name())
			if time.Since(fi.ModTime()) > 14*24*time.Hour {
				os.Remove(p)
				continue
			}
			l = append(l, f{p, fi.ModTime(), fi.Size()})
			total += fi.Size()
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].mod.Before(l[j].mod) })
	for _, x := range l {
		if total <= chatStoreMax {
			break
		}
		os.Remove(x.p)
		total -= x.size
	}
}

// chatFileSave stores what r carries (size bytes, or until it ends when size < 0).
func (a *App) chatFileSave(r io.Reader, size int64) (string, int64, error) {
	a.chatFileClean()
	id := randHex(8)
	p := filepath.Join(a.chatFileDir(), id)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return "", 0, err
	}
	lim := int64(chatFileMax)
	if size >= 0 {
		lim = size
	}
	n, err := io.Copy(f, io.LimitReader(r, lim+1))
	cerr := f.Close()
	if err == nil {
		err = cerr
	}
	if err == nil && n > chatFileMax {
		err = errors.New("the file is too large (4 GB at most)")
	}
	if err == nil && size >= 0 && n != size {
		err = fmt.Errorf("the file arrived incomplete (%d of %d bytes)", n, size)
	}
	if err != nil {
		os.Remove(p)
		return "", 0, err
	}
	return id, n, nil
}

func cleanChatName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, n)
	if n == "" || n == "." || n == ".." {
		n = "file"
	}
	if len(n) > 180 {
		n = n[:180]
	}
	return n
}

// POST /api/chat/file?chan=#x&name=…&device=…: the file is the request's body.
func (a *App) hChatFileUp(w http.ResponseWriter, r *http.Request, c *Ctx) {
	q := r.URL.Query()
	ch := q.Get("chan")
	if !chatNameRe.MatchString(ch) {
		fail(w, 400, "channel names start with # and use letters, digits, - _ .")
		return
	}
	if r.ContentLength > chatFileMax {
		fail(w, 413, "the file is too large (4 GB at most)")
		return
	}
	id, n, err := a.chatFileSave(r.Body, r.ContentLength)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	nick := a.chatNick(c, q.Get("device"))
	h := a.chat()
	h.mu.Lock()
	h.joinLocked(ch, nick, c.Name, nil)
	m := h.addLocked(chatMsg{Chan: ch, Nick: nick, User: c.Name, Kind: "file", Text: cleanChatName(q.Get("name")), File: &chatFile{ID: id, Name: cleanChatName(q.Get("name")), Size: n}})
	h.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "seq": m.Seq})
}

// GET /api/chat/file?id=…: a file from the chat.
func (a *App) hChatFileGet(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	if !chatFileID.MatchString(id) {
		fail(w, 400, "bad file")
		return
	}
	name := "file"
	h := a.chat()
	h.mu.Lock()
	for _, m := range h.msgs {
		if m.File != nil && m.File.ID == id {
			name = m.File.Name
		}
	}
	h.mu.Unlock()
	f, err := os.Open(filepath.Join(a.chatFileDir(), id))
	if err != nil {
		fail(w, 404, "this file is no longer kept (files stay 14 days)")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+urlEscape(name))
	http.ServeContent(w, r, name, time.Time{}, f)
}

// ---------- DCC ----------

// dccIP: how an IRC program reaches the Cluster Master (the address it connected to).
func dccIP(c net.Conn) (string, net.IP) {
	h, _, _ := net.SplitHostPort(c.LocalAddr().String())
	ip := net.ParseIP(h)
	if v4 := ip.To4(); v4 != nil {
		return strconv.FormatUint(uint64(binary.BigEndian.Uint32(v4)), 10), v4
	}
	return h, ip
}

func dccQuote(n string) string {
	n = strings.ReplaceAll(n, "\"", "'")
	if strings.ContainsRune(n, ' ') {
		return "\"" + n + "\""
	}
	return n
}

// dccOffer offers a chat file to an IRC program: DCC SEND from the sender's nick; the file
// goes when it connects (within 3 minutes).
func (ic *ircConn) dccOffer(m chatMsg) {
	f := m.File
	p := filepath.Join(ic.h.a.chatFileDir(), f.ID)
	ipTxt, ip := dccIP(ic.c)
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: ip})
	if err != nil {
		return
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ic.send(":%s PRIVMSG %s :\x01DCC SEND %s %s %d %d\x01", ic.prefix(m.Nick), ic.nick, dccQuote(stripCRLF(f.Name)), ipTxt, port, f.Size)
	go func() {
		defer ln.Close()
		ln.SetDeadline(time.Now().Add(3 * time.Minute))
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		// only the IRC program it was offered to
		rh, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		oh, _, _ := net.SplitHostPort(ic.c.RemoteAddr().String())
		if rh != oh {
			return
		}
		fh, err := os.Open(p)
		if err != nil {
			return
		}
		defer fh.Close()
		go io.Copy(io.Discard, c) // the receiver's acknowledgements
		c.SetWriteDeadline(time.Now().Add(6 * time.Hour))
		io.Copy(c, fh)
		time.Sleep(2 * time.Second) // let the last acknowledgement arrive before closing
	}()
}

// "DCC SEND name ip port size [token]", the name possibly in quotes.
var dccSendRe = regexp.MustCompile(`^DCC SEND (?:"([^"]+)"|(\S+)) (\S+) (\d+)(?: (\d+))?(?: (\S+))?$`)

// dccReceive takes a file an IRC program sends (CTCP DCC SEND to a channel or a nick) and
// puts it in the channel. A "passive" offer (port 0) is answered with a port of our own.
func (ic *ircConn) dccReceive(target, ctcp string) {
	x := dccSendRe.FindStringSubmatch(ctcp)
	if x == nil {
		ic.send(":actiontunnel NOTICE %s :That DCC offer was not understood", ic.nick)
		return
	}
	name := x[1]
	if name == "" {
		name = x[2]
	}
	name = cleanChatName(name)
	port, _ := strconv.Atoi(x[4])
	size := int64(-1)
	if x[5] != "" {
		size, _ = strconv.ParseInt(x[5], 10, 64)
	}
	if size > chatFileMax {
		ic.send(":actiontunnel NOTICE %s :%s is too large (4 GB at most)", ic.nick, name)
		return
	}
	token := x[6]
	h := ic.h
	ch := target
	if strings.HasPrefix(ch, "#") {
		if !chatNameRe.MatchString(ch) {
			ic.send(":actiontunnel 403 %s %s :No such channel", ic.nick, stripCRLF(ch))
			return
		}
	} else { // to a person: a channel both are in, else #general
		ch = "#general"
		h.mu.Lock()
		for c := range ic.chans {
			for _, mb := range h.members[c] {
				if strings.EqualFold(ircNick(mb.nick), target) {
					ch = c
				}
			}
		}
		h.mu.Unlock()
	}
	oh, _, _ := net.SplitHostPort(ic.c.RemoteAddr().String())
	go func() {
		var conn net.Conn
		var err error
		if port == 0 { // passive DCC: we listen, the sender connects
			ipTxt, ip := dccIP(ic.c)
			ln, lerr := net.ListenTCP("tcp", &net.TCPAddr{IP: ip})
			if lerr != nil {
				return
			}
			defer ln.Close()
			ic.send(":%s PRIVMSG %s :\x01DCC SEND %s %s %d %d %s\x01", ic.prefix(ic.full), ic.nick, dccQuote(name), ipTxt, ln.Addr().(*net.TCPAddr).Port, size, token)
			ln.SetDeadline(time.Now().Add(3 * time.Minute))
			conn, err = ln.Accept()
			if err == nil {
				if rh, _, _ := net.SplitHostPort(conn.RemoteAddr().String()); rh != oh {
					conn.Close()
					return
				}
			}
		} else {
			// only to the IRC program's own address: never a way to reach other machines
			conn, err = net.DialTimeout("tcp", net.JoinHostPort(oh, strconv.Itoa(port)), 15*time.Second)
		}
		if err != nil {
			ic.send(":actiontunnel NOTICE %s :Could not receive %s: %v", ic.nick, name, err)
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(6 * time.Hour))
		ar := &dccAckReader{r: conn, w: conn}
		id, n, err := ic.h.a.chatFileSave(ar, size)
		if err != nil {
			ic.send(":actiontunnel NOTICE %s :Could not receive %s: %v", ic.nick, name, err)
			return
		}
		h.mu.Lock()
		h.joinLocked(ch, ic.full, ic.user, ic)
		h.addLocked(chatMsg{Chan: ch, Nick: ic.full, User: ic.user, Kind: "file", Text: name, File: &chatFile{ID: id, Name: name, Size: n}})
		h.mu.Unlock()
		ic.send(":actiontunnel NOTICE %s :%s was received and shared in %s", ic.nick, name, ch)
	}()
}

// dccAckReader acknowledges what arrived (4 bytes, big-endian), as DCC senders wait for.
type dccAckReader struct {
	r   io.Reader
	w   io.Writer
	got uint64
}

func (d *dccAckReader) Read(p []byte) (int, error) {
	n, err := d.r.Read(p)
	if n > 0 {
		d.got += uint64(n)
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(d.got))
		d.w.Write(b[:])
	}
	return n, err
}
