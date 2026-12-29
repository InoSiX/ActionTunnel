package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- notifications ----------

type Note struct {
	ID    string   `json:"id"`
	T     int64    `json:"t"`
	Node  string   `json:"node"`
	Type  string   `json:"type"`
	Title string   `json:"title"`
	Body  string   `json:"body"`
	Level string   `json:"level"` // info, warning, critical
	Users []string `json:"users"`
	// Client: the app window this note answers (a power action it asked for, 0.7.0); that
	// window shows it as a popup as well
	Client string `json:"client,omitempty"`
	// Key names the alert itself, the same for each repeat of it (0.8.6): acknowledging
	// one hides every repeat until the alert changes (notes_ack.go)
	Key string `json:"key,omitempty"`
}

var notesMu sync.Mutex

func (a *App) loadNotes() {
	var n []Note
	if a.vault.Load("notes.dat", &n) == nil {
		a.notes = n
	}
}

// raise sends a system event to the people who should see it.
func (a *App) raise(typ, node, title, body, level string) {
	a.mu.Lock()
	users := []string{}
	for _, r := range a.recList("user") {
		u := decode[UserRec](r)
		if u == nil || u.Status != "active" {
			continue
		}
		switch typ {
		case "account_request":
			if u.can("users.approve", "*") || u.Master {
				users = append(users, r.ID)
			}
		default:
			if u.Master || u.can("users.manage", "*") {
				users = append(users, r.ID)
			}
		}
	}
	a.mu.Unlock()
	a.raiseFor(users, typ, node, title, body, level)
}

func (a *App) raiseFor(users []string, typ, node, title, body, level string) {
	a.raiseForClient(users, "", typ, node, title, body, level)
}

func (a *App) raiseForClient(users []string, client, typ, node, title, body, level string) {
	a.mu.Lock()
	if node == "" {
		node = a.node.Name
	}
	extraEmail := []string{}
	for _, r := range a.recList("alert") {
		if al := decode[AlertRec](r); al != nil && al.Enabled && al.Type == typ {
			for _, u := range al.Users {
				if !contains(users, u) {
					users = append(users, u)
				}
			}
			extraEmail = append(extraEmail, al.Email...)
		}
	}
	st := a.settings()
	site := a.node.SiteName
	a.mu.Unlock()
	n := Note{ID: randHex(6), T: time.Now().Unix(), Node: node, Type: typ, Title: title, Body: body, Level: level, Users: users, Client: client}
	n.Key = noteKey(n)
	a.mu.Lock()
	pushTo := a.notAcked(users, n.Key) // who acknowledged this alert gets no push for its repeats
	a.mu.Unlock()
	notesMu.Lock()
	a.notes = append(a.notes, n)
	if len(a.notes) > 500 {
		a.notes = a.notes[len(a.notes)-500:]
	}
	cp := append([]Note{}, a.notes...)
	notesMu.Unlock()
	a.vault.Save("notes.dat", cp)
	logf("alert: %s: %s", title, body)
	if len(pushTo) > 0 {
		go a.deliverPush(pushTo)
	}
	go func() {
		if st.Webhook != "" {
			b, _ := json.Marshal(map[string]any{"site": site, "node": node, "type": typ, "title": title, "body": body, "level": level, "time": n.T})
			if resp, err := alertClient(st.AlertsTLSAny).Post(st.Webhook, "application/json", bytes.NewReader(b)); err == nil {
				resp.Body.Close()
			}
		}
		if st.Ntfy != "" {
			msg := "New alert on " + site + ". Open Action Tunnel to read it."
			t := "Action Tunnel"
			if st.NtfyContent {
				msg, t = body, title
			}
			if req, err := http.NewRequest("POST", st.Ntfy, strings.NewReader(msg)); err != nil {
				logf("ntfy failed: %v", err)
			} else {
				req.Header.Set("Title", t)
				if level == "critical" || level == "warning" {
					req.Header.Set("Priority", "high")
				}
				if resp, err := alertClient(st.AlertsTLSAny).Do(req); err == nil {
					resp.Body.Close()
				}
			}
		}
		to := extraEmail
		if st.SMTP != nil && st.SMTP["to"] != "" && (level != "info" || typ == "account_request") {
			to = append(to, strings.Split(st.SMTP["to"], ",")...)
		}
		if len(to) > 0 && st.SMTP != nil && st.SMTP["host"] != "" {
			if err := sendMail(st.SMTP, to, "["+site+"] "+title, body+"\n\n"+node+" · "+time.Now().Format(time.RFC1123)); err != nil {
				logf("email failed: %v", err)
			}
		}
	}()
}

func sendMail(s map[string]string, to []string, subject, body string) error {
	port := s["port"]
	if port == "" {
		port = "587"
	}
	addr := net.JoinHostPort(s["host"], port)
	from := s["from"]
	if from == "" {
		from = s["user"]
	}
	from = strings.NewReplacer("\r", "", "\n", "").Replace(strings.TrimSpace(from))
	if from == "" {
		return errors.New("missing sender address")
	}
	clean := []string{}
	for _, t := range to {
		if t = strings.TrimSpace(t); strings.Contains(t, "@") && !strings.ContainsAny(t, "\r\n") {
			clean = append(clean, t)
		}
	}
	if len(clean) == 0 {
		return nil
	}
	subj := strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
	msg := "From: " + from + "\r\nTo: " + strings.Join(clean, ", ") + "\r\nSubject: " + subj +
		"\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body
	var c *smtp.Client
	var err error
	if port == "465" {
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: s["host"], InsecureSkipVerify: s["insecure"] == "1"})
		if err != nil {
			return err
		}
		c, err = smtp.NewClient(conn, s["host"])
		if err != nil {
			return err
		}
	} else {
		c, err = smtp.Dial(addr)
		if err != nil {
			return err
		}
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: s["host"], InsecureSkipVerify: s["insecure"] == "1"}); err != nil {
				return err
			}
		}
	}
	defer c.Close()
	if s["user"] != "" {
		if err := c.Auth(smtp.PlainAuth("", s["user"], s["pass"], s["host"])); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, t := range clean {
		if err := c.Rcpt(t); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	w.Write([]byte(msg))
	w.Close()
	return c.Quit()
}

func (a *App) notesFor(user string, since int64) []Note {
	notesMu.Lock()
	defer notesMu.Unlock()
	out := []Note{}
	for _, n := range a.notes {
		if n.T >= since && (user == "" || contains(n.Users, user)) {
			out = append(out, n)
		}
	}
	return out
}

func (a *App) hPeerNotes(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	writeJSON(w, 200, map[string]any{"notes": a.notesFor(r.URL.Query().Get("user"), since)})
}

func (a *App) hNotes(w http.ResponseWriter, r *http.Request, c *Ctx) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if since == 0 {
		since = time.Now().AddDate(0, 0, -14).Unix()
	}
	all := a.notesFor(c.Name, since)
	for _, id := range a.onlinePeers() {
		resp, err := a.peerDo(id, "GET", fmt.Sprintf("/api/peer/notes?user=%s&since=%d", urlQ(c.Name), since), nil, "", 6*time.Second)
		if err != nil {
			continue
		}
		var out struct{ Notes []Note }
		json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		all = append(all, out.Notes...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].T > all[j].T })
	// leave out what this account dismissed (0.6.2)
	a.mu.Lock()
	before, hidden, acks := int64(0), map[string]bool{}, []NoteAck{}
	if u := a.userRec(c.Name); u != nil {
		before = u.NotesBefore
		for _, id := range u.NotesHidden {
			hidden[id] = true
		}
		acks = append(acks, u.NotesAcked...)
	}
	a.mu.Unlock()
	acked := map[string]bool{}
	for _, k := range acks {
		acked[k.K] = true
	}
	// acknowledged alerts (0.8.6): their repeats stay out of the list, counted on the ack
	repeats, lastT := map[string]int{}, map[string]int64{}
	kept, seen := all[:0], map[string]bool{}
	for _, n := range all {
		if seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		if n.Key == "" { // from a device older than 0.8.6
			n.Key = noteKey(n)
		}
		if acked[n.Key] {
			repeats[n.Key]++
			lastT[n.Key] = max(lastT[n.Key], n.T)
			continue
		}
		if n.T <= before || hidden[n.ID] {
			continue
		}
		kept = append(kept, n)
	}
	all = kept
	if len(all) > 200 {
		all = all[:200]
	}
	ackOut := []map[string]any{}
	for i := len(acks) - 1; i >= 0; i-- { // newest first
		k := acks[i]
		ackOut = append(ackOut, map[string]any{"key": k.K, "t": k.T, "type": k.Type, "node": k.Node, "title": k.Title, "body": k.Body, "level": k.Level, "repeats": repeats[k.K], "last": lastT[k.K]})
	}
	writeJSON(w, 200, map[string]any{"notes": all, "acked": ackOut})
}

// hNotesRead dismisses notifications for this account, on every device and app:
// {"ids": [...]} one or more, {"all": true} everything up to now.
func (a *App) hNotesRead(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		IDs []string
		All bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	err := a.selfUpdate(c, func(u *UserRec) {
		if in.All {
			u.NotesBefore, u.NotesHidden = time.Now().Unix(), nil
			return
		}
		u.NotesHidden = append(u.NotesHidden, in.IDs...)
		if len(u.NotesHidden) > 300 {
			u.NotesHidden = u.NotesHidden[len(u.NotesHidden)-300:]
		}
	})
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	okJSON(w)
}

// ---------- alert rules ----------

type AlertRec struct {
	Name      string   `json:"name"`
	Enabled   bool     `json:"enabled"`
	Type      string   `json:"type"`
	Node      string   `json:"node"`
	Match     string   `json:"match"`
	Op        string   `json:"op"`
	Threshold float64  `json:"threshold"`
	Duration  int      `json:"duration"` // seconds
	Quiet     int      `json:"quiet"`    // minutes
	Users     []string `json:"users"`
	Email     []string `json:"email"`
	Level     string   `json:"level"`
}

type alertState struct {
	since time.Time
	fired bool
	last  time.Time
}

var alertTypes = []map[string]string{
	{"id": "temp", "name": "Temperature above", "unit": "°C"}, {"id": "fan", "name": "Fan speed below", "unit": "rpm"},
	{"id": "cpu", "name": "CPU load above", "unit": "%"}, {"id": "mem", "name": "Memory use above", "unit": "%"},
	{"id": "swap", "name": "Swap use above", "unit": "%"},
	{"id": "disk_free", "name": "Free disk space below", "unit": "%"}, {"id": "smart", "name": "Disk health warning"},
	{"id": "offline", "name": "Device goes offline"}, {"id": "online", "name": "Device comes back online"},
	{"id": "service_stopped", "name": "Service stopped"}, {"id": "reboot_pending", "name": "Restart pending"},
	{"id": "transfer_done", "name": "Transfer finished"}, {"id": "transfer_failed", "name": "Transfer failed"},
	{"id": "login_failed", "name": "Failed sign-ins"}, {"id": "attack", "name": "Cluster under attack"}, {"id": "ip_changed", "name": "Public IP changed"},
	{"id": "relay_changed", "name": "Cluster Master changed"}, {"id": "relay_held", "name": "Cluster Master not handed back"}, {"id": "rejoin_request", "name": "Removed device asks to rejoin"}, {"id": "removed_knocking", "name": "Removed device still trying to connect"}, {"id": "update_available", "name": "Update available"}, {"id": "backup_failed", "name": "Backup failed"},
	{"id": "connector", "name": "Connector event"},
	{"id": "system_limit", "name": "A system limit holds Action Tunnel back"},
}

func (a *App) hAlerts(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []map[string]any{}
	for _, rr := range a.recList("alert") {
		if al := decode[AlertRec](rr); al != nil {
			out = append(out, map[string]any{"id": rr.ID, "rule": al})
		}
	}
	writeJSON(w, 200, map[string]any{"alerts": out, "types": alertTypes})
}

func (a *App) hAlertSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID string
		AlertRec
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Name == "" || in.Type == "" {
		fail(w, 400, "enter a name and choose what to watch")
		return
	}
	if in.Node == "" {
		in.Node = "*"
	}
	if len(in.Users) == 0 {
		in.Users = []string{c.Name}
	}
	if in.ID == "" {
		in.ID = "al-" + randHex(6)
	}
	a.mu.Lock()
	err := a.sput(c, "alert", in.ID, in.AlertRec, false)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.auditLog(c, "alert.save", in.Name, true)
	writeJSON(w, 200, map[string]any{"ok": true, "id": in.ID})
}

func (a *App) hAlertDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.delSigned(w, c, "alert", r.URL.Query().Get("id"))
}

var svcCache struct {
	sync.Mutex
	l  []Svc
	at time.Time
}

func cachedServices() []Svc {
	svcCache.Lock()
	defer svcCache.Unlock()
	if time.Since(svcCache.at) > time.Minute {
		svcCache.l, _ = listServices()
		svcCache.at = time.Now()
	}
	return svcCache.l
}

func (a *App) alertLoop() {
	prevOnline := map[string]bool{}
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-a.stopCh:
			return
		}
		a.mu.Lock()
		if !a.inSite() {
			a.mu.Unlock()
			continue
		}
		self := a.node.NodeID
		holder := a.relayHolder() == self
		rules := map[string]*AlertRec{}
		for _, rr := range a.recList("alert") {
			if al := decode[AlertRec](rr); al != nil && al.Enabled {
				rules[rr.ID] = al
			}
		}
		nodes := map[string]string{}
		online := map[string]bool{}
		for _, rr := range a.recList("node") {
			if n := decode[NodeRec](rr); n != nil {
				nodes[rr.ID] = n.Name
				online[rr.ID] = a.isOnline(rr.ID)
			}
		}
		a.mu.Unlock()
		m := a.met
		m.mu.Lock()
		cpu := m.cpu
		sens := append([]Sensor{}, m.sensors...)
		disks := append([]Disk{}, m.disks...)
		phys := append([]PhysDisk{}, m.phys...)
		sys := m.sys
		m.mu.Unlock()
		total, used := memInfo()
		for id, al := range rules {
			if al.Type == "offline" || al.Type == "online" {
				if !holder {
					continue
				}
				for nid, name := range nodes {
					if nid == self || (al.Node != "*" && al.Node != nid) {
						continue
					}
					was, ok := prevOnline[nid]
					now := online[nid]
					if ok && was != now && ((al.Type == "offline" && !now) || (al.Type == "online" && now)) {
						st := map[bool]string{true: "is back online", false: "went offline"}[now]
						a.raiseFor(al.Users, al.Type, name, al.Name, name+" "+st+".", levelOr(al.Level, "info"))
					}
				}
				continue
			}
			if al.Node != "*" && al.Node != self {
				continue
			}
			cond, val, what := false, 0.0, ""
			match := strings.ToLower(al.Match)
			switch al.Type {
			case "cpu":
				val, what = cpu, "CPU load"
				cond = val > al.Threshold
			case "mem":
				if total > 0 {
					val = 100 * float64(used) / float64(total)
				}
				what, cond = "Memory use", val > al.Threshold
			case "swap":
				ext := memExtra()
				st, _ := ext["swapTotal"].(uint64)
				su, _ := ext["swapUsed"].(uint64)
				if st > 0 {
					val = 100 * float64(su) / float64(st)
				}
				what, cond = "Swap use", st > 0 && val > al.Threshold
			case "temp":
				for _, s := range sens {
					if s.Kind == "temp" && (match == "" || strings.Contains(strings.ToLower(s.HW+" "+s.Name), match)) && s.Value > val && s.Value < 150 {
						val, what = s.Value, s.HW+" "+s.Name
					}
				}
				cond = val > al.Threshold
			case "fan":
				val = -1
				for _, s := range sens {
					if s.Kind == "fan" && (match == "" || strings.Contains(strings.ToLower(s.Name), match)) && (val < 0 || s.Value < val) {
						val, what = s.Value, s.Name
					}
				}
				cond = val >= 0 && val < al.Threshold
			case "disk_free":
				val = 101
				for _, d := range disks {
					if d.Total > 0 && (match == "" || strings.Contains(strings.ToLower(d.Name), match)) {
						if f := 100 * float64(d.Free) / float64(d.Total); f < val {
							val, what = f, d.Name
						}
					}
				}
				cond = val < al.Threshold
			case "smart":
				for _, p := range phys {
					if p.Health == "warning" || p.Health == "failing" {
						cond, what = true, p.Name+" ("+p.Health+")"
					}
				}
			case "service_stopped":
				for _, s := range cachedServices() {
					if strings.EqualFold(s.Name, al.Match) || strings.EqualFold(s.Display, al.Match) {
						cond, what = s.State != "running", s.Display
					}
				}
			case "reboot_pending":
				cond, _ = sys["rebootPending"].(bool)
				what = "Restart pending"
			default:
				continue
			}
			a.mu.Lock()
			st := a.alertSt[id]
			if st == nil {
				st = &alertState{}
				a.alertSt[id] = st
			}
			fire := false
			if cond {
				if st.since.IsZero() {
					st.since = time.Now()
				}
				if !st.fired && time.Since(st.since) >= time.Duration(al.Duration)*time.Second && time.Since(st.last) >= time.Duration(al.Quiet)*time.Minute {
					st.fired, st.last, fire = true, time.Now(), true
				}
			} else {
				st.since, st.fired = time.Time{}, false
			}
			name := a.node.Name
			a.mu.Unlock()
			if fire {
				body := fmt.Sprintf("%s on %s: %s", what, name, fmtVal(al.Type, val))
				if al.Type == "mem" || al.Type == "swap" {
					var top Proc
					for _, p := range procList() {
						if p.Mem > top.Mem {
							top = p
						}
					}
					if top.PID > 0 {
						body += fmt.Sprintf(" (top process: %s [PID %d], %s)", top.Name, top.PID, humanBytes(int64(top.Mem)))
					}
				}
				a.raiseFor(al.Users, "rule:"+al.Type, name, al.Name, body, levelOr(al.Level, "warning"))
			}
		}
		prevOnline = online
	}
}

func levelOr(l, d string) string {
	if l == "" {
		return d
	}
	return l
}

func fmtVal(t string, v float64) string {
	switch t {
	case "temp":
		return fmt.Sprintf("%.0f °C", v)
	case "fan":
		return fmt.Sprintf("%.0f rpm", v)
	case "cpu", "mem", "swap":
		return fmt.Sprintf("%.0f%%", v)
	case "disk_free":
		return fmt.Sprintf("%.1f%% free", v)
	}
	return ""
}

// ---------- schedules and chains ----------

type Step struct {
	Type      string            `json:"type"` // wake, wait, power, job, waitjobs, script, notify, connector
	Node      string            `json:"node,omitempty"`
	Action    string            `json:"action,omitempty"`
	SavedJob  string            `json:"savedJob,omitempty"`
	Script    string            `json:"script,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
	Text      string            `json:"text,omitempty"`
	Connector string            `json:"connector,omitempty"`
	Timeout   int               `json:"timeout,omitempty"`
}

type When struct {
	Type  string `json:"type"` // daily, weekly, interval, once, idle
	Time  string `json:"time"` // HH:MM
	Days  []int  `json:"days"` // 0 = Sunday
	Every int    `json:"every"`
	At    int64  `json:"at"`
	Idle  int    `json:"idle"` // minutes
}

type SchedRec struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Exec      string `json:"exec"`
	When      When   `json:"when"`
	Steps     []Step `json:"steps"`
	Owner     string `json:"owner"`
	Grant     string `json:"grant"`
	WakeTimer bool   `json:"wakeTimer"`
}

func nextRun(w When, after time.Time) time.Time {
	switch w.Type {
	case "once":
		t := time.Unix(w.At, 0)
		if t.After(after) {
			return t
		}
		return time.Time{}
	case "interval":
		if w.Every <= 0 {
			return time.Time{}
		}
		return after.Add(time.Duration(w.Every) * time.Minute)
	case "daily", "weekly":
		hh, mm := 0, 0
		fmt.Sscanf(w.Time, "%d:%d", &hh, &mm)
		for d := 0; d < 8; d++ {
			day := after.AddDate(0, 0, d)
			t := time.Date(day.Year(), day.Month(), day.Day(), hh, mm, 0, 0, time.Local)
			if !t.After(after) {
				continue
			}
			if w.Type == "weekly" && len(w.Days) > 0 {
				ok := false
				for _, x := range w.Days {
					if int(t.Weekday()) == x {
						ok = true
					}
				}
				if !ok {
					continue
				}
			}
			return t
		}
	}
	return time.Time{}
}

func (a *App) hSchedules(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []map[string]any{}
	for _, rr := range a.recList("schedule") {
		if s := decode[SchedRec](rr); s != nil {
			if strings.HasPrefix(s.Name, "Backup: ") && s.Owner != c.Name && !c.U.backupAll() {
				continue // someone else's PC backup
			}
			s.Grant = ""
			last := schedLast(rr.ID)
			base := time.Now()
			if s.When.Type == "interval" && last > 0 {
				base = time.Unix(last, 0)
			}
			nx := nextRun(s.When, base)
			out = append(out, map[string]any{"id": rr.ID, "sched": s, "last": last, "next": nx.Unix()})
		}
	}
	writeJSON(w, 200, map[string]any{"schedules": out})
}

var (
	scheduleIDRe = regexp.MustCompile(`^sc-[0-9a-f]{12}$`)
	safeLegacyID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

func validSafeID(id string) bool {
	return safeLegacyID.MatchString(id) && !strings.Contains(id, "..")
}

func (a *App) validScheduleIDLocked(id string) bool {
	if scheduleIDRe.MatchString(id) {
		return true
	}
	return validSafeID(id) && a.recGet("schedule", id) != nil
}

func (a *App) hScheduleSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID string
		SchedRec
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Name == "" || len(in.Steps) == 0 {
		fail(w, 400, "enter a name and at least one step")
		return
	}
	if c.Sess == nil || c.Sess.Priv == nil {
		fail(w, 400, "sign in again on this device to save schedules")
		return
	}
	sc := []string{"sched"}
	for _, s := range in.Steps {
		if s.Node != "" && (s.Type == "power" || s.Type == "wake" || s.Type == "wait") {
			sc = append(sc, "power:"+s.Node)
		}
		if s.Type == "script" && s.Script != "" {
			sc = append(sc, "script:"+s.Script)
		}
	}
	if in.ID == "" {
		in.ID = "sc-" + randHex(6)
	} else {
		a.mu.Lock()
		ok := a.validScheduleIDLocked(in.ID)
		a.mu.Unlock()
		if !ok {
			fail(w, 400, "invalid schedule id")
			return
		}
	}
	in.Owner = c.Name
	in.Grant = signAssertion(c.Sess.Priv, assertion{U: c.Name, N: "*", E: time.Now().AddDate(1, 0, 0).Unix(), M: "*", P: "*", D: c.Dev, J: "schedule:" + in.ID, Sc: sc})
	a.mu.Lock()
	if in.Exec == "" {
		in.Exec = a.relayHolder()
	}
	err := a.sput(c, "schedule", in.ID, in.SchedRec, false)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.auditLog(c, "schedule.save", in.Name, true)
	writeJSON(w, 200, map[string]any{"ok": true, "id": in.ID})
}

func (a *App) hScheduleDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	if !validSafeID(id) {
		fail(w, 400, "invalid schedule id")
		return
	}
	if !a.delSigned(w, c, "schedule", id) {
		return
	}
	clearWakeTimer(id)
	okJSON(w)
}

func (a *App) hScheduleRun(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	s := decode[SchedRec](a.recGet("schedule", in.ID))
	a.mu.Unlock()
	if s == nil {
		fail(w, 404, "schedule not found")
		return
	}
	go a.runSchedule(in.ID, s)
	okJSON(w)
}

var schedMu sync.Mutex
var schedLastRun map[string]int64

func schedLast(id string) int64 {
	schedMu.Lock()
	defer schedMu.Unlock()
	return schedLastRun[id]
}

func (a *App) scheduler() {
	schedMu.Lock()
	schedLastRun = map[string]int64{}
	a.vault.Load("sched.dat", &schedLastRun)
	schedMu.Unlock()
	idleSince := time.Time{}
	timerAt := map[string]int64{}
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-a.stopCh:
			return
		}
		a.mu.Lock()
		if !a.inSite() {
			a.mu.Unlock()
			continue
		}
		self := a.node.NodeID
		type sc struct {
			id string
			s  *SchedRec
		}
		mine := []sc{}
		for _, rr := range a.recList("schedule") {
			if s := decode[SchedRec](rr); s != nil && s.Enabled && (s.Exec == self || (s.Exec != "" && a.recGet("node", s.Exec) == nil && a.relayHolder() == self)) {
				mine = append(mine, sc{rr.ID, s})
			}
		}
		a.mu.Unlock()
		a.met.mu.Lock()
		busy := a.met.cpu > 10 || a.met.rx+a.met.tx > 1<<20
		a.met.mu.Unlock()
		if busy || a.jobs.active() > 0 {
			idleSince = time.Time{}
		} else if idleSince.IsZero() {
			idleSince = time.Now()
		}
		now := time.Now()
		for _, x := range mine {
			last := schedLast(x.id)
			due := false
			if x.s.When.Type == "idle" {
				due = !idleSince.IsZero() && now.Sub(idleSince) >= time.Duration(max(x.s.When.Idle, 5))*time.Minute && last < idleSince.Unix()
			} else {
				base := time.Unix(last, 0)
				if last == 0 {
					base = now.Add(-30 * time.Second)
				}
				nx := nextRun(x.s.When, base)
				due = !nx.IsZero() && !nx.After(now) && now.Sub(nx) < 30*time.Minute
				// wake timer: let a sleeping PC wake itself for its own schedule
				if x.s.WakeTimer {
					up := nextRun(x.s.When, now)
					if !up.IsZero() && timerAt[x.id] != up.Unix() {
						if err := setWakeTimer(x.id, up.Add(-2*time.Minute)); err == nil {
							timerAt[x.id] = up.Unix()
						}
					}
				}
			}
			if due {
				schedMu.Lock()
				schedLastRun[x.id] = now.Unix()
				cp := map[string]int64{}
				for k, v := range schedLastRun {
					cp[k] = v
				}
				schedMu.Unlock()
				a.vault.Save("sched.dat", cp)
				go a.runSchedule(x.id, x.s)
			}
		}
	}
}

func (a *App) runSchedule(id string, s *SchedRec) {
	logf("schedule %q started", s.Name)
	a.hold(true)
	defer a.hold(false)
	jobs := []*Job{}
	failStep := func(i int, err error) {
		a.raiseFor([]string{s.Owner}, "schedule_failed", "", "Schedule stopped", fmt.Sprintf("%s: step %d failed: %v", s.Name, i+1, err), "warning")
	}
	for i, st := range s.Steps {
		timeout := time.Duration(st.Timeout) * time.Second
		if timeout == 0 {
			timeout = 3 * time.Minute
		}
		var err error
		switch st.Type {
		case "wake":
			if _, err = a.wakeNode(st.Node); err == nil {
				a.trackWake(st.Node, "a schedule")
				stop := make(chan struct{})
				defer close(stop) // when the schedule ends
				go a.keepWoken(st.Node, stop)
			}
		case "wait":
			if !a.waitOnline(st.Node, timeout) {
				err = errors.New("the device did not come online")
			}
		case "power":
			b, _ := json.Marshal(map[string]any{"action": st.Action})
			if st.Node == "" || st.Node == a.node.NodeID {
				pp := &PendingPower{ID: randHex(4), Action: st.Action, By: s.Owner + " (schedule)"}
				ch := make(chan struct{})
				a.power.mu.Lock()
				a.power.pending, a.power.cancel = pp, ch
				a.power.mu.Unlock()
				if st.Action == "sleep" || st.Action == "shutdown" || st.Action == "hibernate" {
					a.hold(false)
					defer a.hold(true)
				}
				go a.runPower(pp, ch, 5*time.Second)
			} else {
				var resp *http.Response
				resp, err = a.peerDo(st.Node, "POST", "/api/power", bytes.NewReader(b), s.Grant, 20*time.Second)
				if err == nil {
					if resp.StatusCode != 200 {
						body, _ := io.ReadAll(resp.Body)
						err = fmt.Errorf("%s", strings.TrimSpace(string(body)))
					}
					resp.Body.Close()
				}
			}
		case "job":
			var j *Job
			j, err = a.runSaved(st.SavedJob, "schedule")
			if j != nil {
				jobs = append(jobs, j)
			}
		case "waitjobs":
			end := time.Now().Add(24 * time.Hour)
			for time.Now().Before(end) {
				pending := 0
				for _, j := range jobs {
					if a.jobStatus(j) == "" {
						pending++
					} else if st := a.jobStatus(j); st == "failed" || st == "canceled" {
						err = fmt.Errorf("transfer %s %s", j.Name, st)
					}
				}
				if pending == 0 || err != nil {
					break
				}
				time.Sleep(15 * time.Second)
			}
		case "script":
			var out string
			out, err = a.runScriptOn(st.Node, st.Script, st.Params, s.Grant)
			logf("schedule %q script output: %.300s", s.Name, out)
		case "notify":
			a.raiseFor([]string{s.Owner}, "schedule", "", s.Name, st.Text, "info")
		case "connector":
			err = a.connectorStep(st.Connector, st.Action)
		}
		if err != nil {
			logf("schedule %q step %d failed: %v", s.Name, i+1, err)
			failStep(i, err)
			return
		}
	}
	logf("schedule %q finished", s.Name)
}

// jobStatus returns "" while the job is still going, else its final status.
func (a *App) jobStatus(j *Job) string {
	if j.Node == a.node.NodeID {
		if lj := a.jobs.get(j.ID); lj != nil {
			a.jobs.mu.Lock()
			defer a.jobs.mu.Unlock()
			if lj.Finished > 0 {
				return lj.Status
			}
			return ""
		}
		return "failed"
	}
	resp, err := a.peerDo(j.Node, "GET", "/api/peer/jobs", nil, "", 10*time.Second)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var out struct{ Jobs []*Job }
	json.NewDecoder(resp.Body).Decode(&out)
	for _, x := range out.Jobs {
		if x.ID == j.ID {
			if x.Finished > 0 {
				return x.Status
			}
			return ""
		}
	}
	return "failed"
}

// ---------- push gateway ----------

type pushSub struct {
	user, device string
	ch           chan []byte
	done         chan struct{}
	once         sync.Once
}

func (s *pushSub) kill() { s.once.Do(func() { close(s.done) }) }

type PushHub struct {
	mu   sync.Mutex
	subs map[*pushSub]bool
}

func newPushHub() *PushHub { return &PushHub{subs: map[*pushSub]bool{}} }

// publish delivers to the users' phones, never to a removed (revoked) phone, and closes
// any stream a removed phone still holds open.
func (h *PushHub) publish(users, revoked []string, msg []byte) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for s := range h.subs {
		if contains(revoked, s.device) {
			s.kill()
			continue
		}
		if len(users) == 0 || contains(users, s.user) {
			select {
			case s.ch <- msg:
				n++
			default:
			}
		}
	}
	return n
}

var pushKeyOverride string

func (a *App) pushKey() string {
	if pushKeyOverride != "" {
		return pushKeyOverride
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings().PushKey
}

func pushMAC(key, s string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

// pushGatewayLocked is the device that runs the push gateway in "node" mode: the one
// chosen in Settings › Notifications, else the Cluster Master (the default since 0.8.9
// says so plainly). Caller holds a.mu.
func (a *App) pushGatewayLocked(st *SiteSettings) string {
	if gw := st.PushNode; gw != "" && a.recGet("node", gw) != nil {
		return gw
	}
	return a.relayHolder()
}

// stillPushGateway: a site device whose phones hold a push stream ends it once another
// device has become the gateway (the Cluster Master moved), so the phones reconnect to the
// new one instead of waiting on a device that no longer gets the alerts (0.8.9).
func (a *App) stillPushGateway() bool {
	if !a.inSite() {
		return true // the standalone gateway outside the home
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.settings()
	return st.PushMode != "node" || a.pushGatewayLocked(st) == a.node.NodeID
}

func (a *App) hPushToken(w http.ResponseWriter, r *http.Request, c *Ctx) {
	key := a.pushKey()
	if key == "" {
		fail(w, 409, "push is not set up")
		return
	}
	if c.Dev == "" {
		fail(w, 400, "push needs a paired phone")
		return
	}
	// short-lived: the app renews it each time it connects, so a removed phone stops
	// receiving within days even through a push gateway outside the site
	p, _ := json.Marshal(map[string]any{"u": c.Name, "d": c.Dev, "e": time.Now().AddDate(0, 0, 14).Unix()})
	tok := base64.RawURLEncoding.EncodeToString(p)
	tok += "." + pushMAC(key, tok)
	a.mu.Lock()
	st := a.settings()
	out := map[string]any{"token": tok, "mode": st.PushMode}
	switch st.PushMode {
	case "external":
		out["url"] = st.PushURL
	case "node":
		out["node"] = a.pushGatewayLocked(st)
	}
	a.mu.Unlock()
	writeJSON(w, 200, out)
}

// pushKeepAlive: the pause between keep-alives a phone asked for; 25 seconds unless it
// asked, and never over 10 minutes.
func pushKeepAlive(q string) time.Duration {
	n, _ := strconv.Atoi(q)
	return time.Duration(min(max(n, 25), 600)) * time.Second
}

func (a *App) hPushStream(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	key := a.pushKey()
	i := strings.LastIndexByte(tok, '.')
	if key == "" || i < 0 || !hmac.Equal([]byte(tok[i+1:]), []byte(pushMAC(key, tok[:i]))) {
		fail(w, 401, "bad push token")
		return
	}
	pb, _ := base64.RawURLEncoding.DecodeString(tok[:i])
	var p struct {
		U, D string
		E    int64
	}
	json.Unmarshal(pb, &p)
	if time.Now().Unix() > p.E {
		fail(w, 401, "push token expired")
		return
	}
	devLive := func() bool { // on a device of the site, check the phone was not removed
		if !a.inSite() {
			return true
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		d := decode[DeviceRec](a.recGet("device", p.D))
		u := a.userRec(p.U)
		return !a.devRevoked(p.D, d) && u != nil && u.Status == "active"
	}
	if !devLive() {
		fail(w, 401, "this phone has been removed from the cluster")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "streaming not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	s := &pushSub{user: p.U, device: p.D, ch: make(chan []byte, 8), done: make(chan struct{})}
	a.push.mu.Lock()
	a.push.subs[s] = true
	a.push.mu.Unlock()
	defer func() {
		a.push.mu.Lock()
		delete(a.push.subs, s)
		a.push.mu.Unlock()
	}()
	// A phone asks for fewer keep-alives (ka, seconds) so its radio rests; whether it was
	// removed is still looked at every 25 seconds. Older apps expect one every 25.
	ka := pushKeepAlive(r.URL.Query().Get("ka"))
	fmt.Fprintf(w, "event: hello\ndata: {}\n\n")
	fl.Flush()
	sent := time.Now()
	check := time.NewTicker(25 * time.Second)
	defer check.Stop()
	for {
		select {
		case m := <-s.ch:
			// "metrics": someone looks at the phone on Monitor and wants a fresh report (0.6.9)
			ev := "alert"
			if bytes.Contains(m, []byte(`"k":"metrics"`)) {
				ev = "metrics"
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, m)
			fl.Flush()
		case <-check.C:
			if !devLive() || !a.stillPushGateway() {
				return
			}
			if time.Since(sent) >= ka-time.Second {
				fmt.Fprintf(w, ": keep-alive\n\n")
				fl.Flush()
				sent = time.Now()
			}
		case <-s.done:
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (a *App) hPushSend(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	key := a.pushKey()
	ts := r.Header.Get("X-AT-Push-TS")
	t, _ := strconv.ParseInt(ts, 10, 64)
	if key == "" || time.Since(time.Unix(t, 0)).Abs() > 5*time.Minute || !hmac.Equal([]byte(r.Header.Get("X-AT-Push-MAC")), []byte(pushMAC(key, ts+"|"+string(body)))) {
		fail(w, 401, "bad signature")
		return
	}
	var in struct {
		Users, Revoked []string
		Kind           string
	}
	json.Unmarshal(body, &in)
	// content-free: the phone fetches the alert text over its encrypted connection
	n := a.push.publish(in.Users, in.Revoked, pushPayload(in.Kind))
	writeJSON(w, 200, map[string]any{"ok": true, "delivered": n})
}

func pushPayload(kind string) []byte {
	k := ""
	if kind == "metrics" {
		k = `,"k":"metrics"`
	}
	return []byte(`{"t":` + strconv.FormatInt(time.Now().Unix(), 10) + k + `}`)
}

func (a *App) deliverPush(users []string) { a.deliverPushKind(users, "") }

// deliverPushKind: kind "" is an alert, "metrics" asks the phones for a fresh report.
func (a *App) deliverPushKind(users []string, kind string) {
	a.mu.Lock()
	st := a.settings()
	self := a.node.NodeID
	gw := a.pushGatewayLocked(st)
	a.mu.Unlock()
	if st.PushMode == "off" || st.PushKey == "" {
		return
	}
	a.mu.Lock()
	revoked := []string{}
	for _, rr := range a.recList("device") {
		if d := decode[DeviceRec](rr); d != nil && d.Revoked {
			revoked = append(revoked, rr.ID)
		}
	}
	for k, rr := range a.db.Recs { // deleted devices too
		if rr.Del && strings.HasPrefix(k, "device/") {
			revoked = append(revoked, rr.ID)
		}
	}
	a.mu.Unlock()
	body, _ := json.Marshal(map[string]any{"users": users, "revoked": revoked, "kind": kind})
	if st.PushMode == "node" && gw == self {
		a.push.publish(users, revoked, pushPayload(kind))
		return
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := pushMAC(st.PushKey, ts+"|"+string(body))
	var req *http.Request
	var cl *http.Client
	var err error
	if st.PushMode == "external" {
		if st.PushURL == "" {
			return
		}
		req, err = http.NewRequest("POST", strings.TrimRight(st.PushURL, "/")+"/api/push/send", bytes.NewReader(body))
		if err != nil {
			return
		}
		cl = a.pushExternalClient(st.PushURL, 10*time.Second)
	} else {
		c, addr, perr := a.peerClient(gw, 10*time.Second)
		if perr != nil {
			return
		}
		req, err = http.NewRequest("POST", "https://"+addr+"/api/push/send", bytes.NewReader(body))
		if err != nil {
			return
		}
		cl = c
	}
	req.Header.Set("X-AT-Push-TS", ts)
	req.Header.Set("X-AT-Push-MAC", mac)
	if resp, err := cl.Do(req); err == nil {
		resp.Body.Close()
	}
}

// pushExternalClient returns an HTTP client for an external push gateway URL. If the URL
// matches a known cluster device with a recorded certificate fingerprint, that fingerprint
// is pinned; otherwise the old unverified client is kept, so push servers with their own
// certificates keep working (the push key authenticates the call).
func (a *App) pushExternalClient(rawURL string, timeout time.Duration) *http.Client {
	u, err := url.Parse(rawURL)
	if err == nil && u.Host != "" {
		host := strings.ToLower(u.Hostname())
		portStr := u.Port()
		if portStr == "" {
			if u.Scheme == "https" {
				portStr = "443"
			} else {
				portStr = "80"
			}
		}
		port, _ := strconv.Atoi(portStr)
		var fp1, fp2 string
		a.mu.Lock()
		self := a.node.NodeID
		for _, rr := range a.recList("node") {
			n := decode[NodeRec](rr)
			if n == nil || n.CertFP == "" {
				continue
			}
			matched := false
			if rr.ID == self && n.Port == port && (host == "127.0.0.1" || host == "localhost" || host == "::1") {
				matched = true
			}
			if !matched && (n.Port == port || (n.PubPort > 0 && n.PubPort == port)) {
				for _, x := range n.Nets {
					if strings.EqualFold(x.IP, host) {
						matched = true
						break
					}
				}
				if !matched && n.PublicIP != "" && strings.EqualFold(n.PublicIP, host) {
					matched = true
				}
				if !matched {
					if dn := a.ddnsForLocked(n); dn != "" && strings.EqualFold(dn, host) {
						matched = true
					}
				}
				if !matched {
					if pa := a.addrs[rr.ID]; pa != "" {
						if ph, _, err := net.SplitHostPort(pa); err == nil && strings.EqualFold(ph, host) {
							matched = true
						}
					}
				}
			}
			if matched {
				fp1, fp2 = n.CertFP, n.NextFP
				break
			}
		}
		a.mu.Unlock()
		if fp1 != "" {
			return &http.Client{Timeout: timeout, Transport: &http.Transport{
				DisableKeepAlives: true,
				TLSClientConfig: &tls.Config{
					InsecureSkipVerify: true,
					MinVersion:         tls.VersionTLS12,
					VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
						if len(raw) == 0 {
							return errors.New("no certificate")
						}
						h := sha256.Sum256(raw[0])
						got := hex.EncodeToString(h[:])
						if got == fp1 || (fp2 != "" && got == fp2) {
							return nil
						}
						return errors.New("unexpected peer certificate")
					},
				},
			}}
		}
	}
	// another push server (often another Action Tunnel with its own certificate): as before
	return insecureClient(timeout)
}

// runPushGateway runs only the push gateway, for a small server outside the home
// (a VPS), so phones get alerts even when the home network cannot be reached.
func runPushGateway(port int, key, dir string) {
	if key == "" {
		key = os.Getenv("AT_PUSH_KEY")
	}
	if len(key) < 32 {
		fmt.Println("Give the push key from Settings > Notifications with -push-key (or AT_PUSH_KEY).")
		os.Exit(1)
	}
	if port == 0 {
		port = 47120
	}
	pushKeyOverride = key
	os.MkdirAll(dir, 0o700)
	a := &App{dir: dir, push: newPushHub()}
	a.node.Kind = "push"
	cert, err := a.ensureCert()
	if err != nil {
		log.Fatal(err)
	}
	m := http.NewServeMux()
	m.HandleFunc("GET /api/push/stream", a.hPushStream)
	m.HandleFunc("POST /api/push/send", a.hPushSend)
	m.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"kind": "push-gateway", "version": version})
	})
	fmt.Printf("Action Tunnel push gateway %s listening on :%d (data in %s)\n", version, port, filepath.Clean(dir))
	srv := &http.Server{Addr: fmt.Sprintf(":%d", port), Handler: m, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 15 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	log.Fatal(srv.ListenAndServeTLS("", ""))
}

// alertClient posts alerts; with anyCert it also accepts a server whose certificate is not
// valid (self-signed, expired), as chosen in Settings › Notifications (0.6.8).
func alertClient(anyCert bool) *http.Client {
	if !anyCert {
		return &http.Client{Timeout: 10 * time.Second}
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	return &http.Client{Timeout: 10 * time.Second, Transport: t}
}
