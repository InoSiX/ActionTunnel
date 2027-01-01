package main

// Connectors link the site to outside services through one fixed interface:
// a settings form, status tiles, a list of items with columns, actions and events.
// The apps draw them generically, so a new connector needs no app update.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ConnRule struct {
	Event      string   `json:"event"`    // finished, errored, lowspace
	Category   string   `json:"category"` // "" = any
	Action     string   `json:"action"`   // notify, transfer, pause_all
	SrcLoc     string   `json:"srcLoc"`   // location that holds the save path
	SavePrefix string   `json:"savePrefix"`
	Dst        string   `json:"dst"`
	Wake       bool     `json:"wake"`
	Threshold  float64  `json:"threshold"` // GB for lowspace
	Notify     []string `json:"notify"`
	Owner      string   `json:"owner"`
	Grant      string   `json:"grant"`
}

type ConnRec struct {
	Name     string            `json:"name"`
	Type     string            `json:"type"` // qbittorrent, exec
	Host     string            `json:"host"`
	Settings map[string]string `json:"settings"`
	Rules    []ConnRule        `json:"rules"`
}

type ConnView struct {
	Status      string           `json:"status"`
	Error       string           `json:"error,omitempty"`
	Version     string           `json:"version,omitempty"`
	Tiles       []map[string]any `json:"tiles"`
	Columns     []map[string]any `json:"columns"`
	Items       []map[string]any `json:"items"`
	Actions     []map[string]any `json:"actions"`
	ItemActions []map[string]any `json:"itemActions"`
	Events      []string         `json:"events,omitempty"`
	Raw         map[string]any   `json:"raw,omitempty"` // the numbers behind the tiles, for screens made for this connector
	Stale       string           `json:"stale,omitempty"` // 0.7.6: the last good view, shown while this refresh failed
	Cert        string           `json:"cert,omitempty"`  // 1.0: "pinned" when the service's certificate is trusted by fingerprint
}

type Connector interface {
	View() (*ConnView, error)
	Action(action string, items []string, args map[string]string) error
	Poll() ([]connEvent, error)
}

type connEvent struct {
	Type     string
	Name     string
	Category string
	Path     string
	Detail   string
}

type connViewCall struct {
	done chan struct{}
	v    *ConnView
	err  error
}

type connRuntime struct {
	id           string
	rec          ConnRec
	c            Connector
	last         *ConnView
	err          string
	started      time.Time // when this device began talking to the service
	everOK       bool      // the service has answered at least once
	lastOK       time.Time // 0.7.6: when it last answered
	viewInFlight *connViewCall
	polled       time.Time // the addon loop's last background check
	mu           sync.Mutex
}

// pollEvery: how often an addon is asked in the background; 0 = never. Looking at it asks
// it directly (viewCall), so this is only for alerts and rules.
func pollEvery(c ConnRec) time.Duration {
	switch {
	case c.Type == "pihole" && c.Settings["hosted"] == "1":
		return 10 * time.Second // a local look that our own Pi-hole still runs
	case len(c.Rules) > 0:
		return time.Minute
	case c.Type == "asus":
		return 24 * time.Hour // the router's settings backups keep their schedule
	}
	return 0
}

// viewCall runs or joins a single in-flight View() call for this connector.
func (rt *connRuntime) viewCall(fresh bool) *connViewCall {
	rt.mu.Lock()
	if call := rt.viewInFlight; call != nil {
		rt.mu.Unlock()
		return call
	}
	call := &connViewCall{done: make(chan struct{})}
	rt.viewInFlight = call
	rt.mu.Unlock()
	go func() {
		if fresh { // Refresh: sign in again before asking
			if rs, ok := rt.c.(interface{ Reset() }); ok {
				rs.Reset()
			}
		}
		v, err := rt.c.View()
		rt.mu.Lock()
		if err == nil && v != nil && v.Status != "connecting" && v.Status != "otp" {
			rt.last = v
			rt.everOK = true
			rt.lastOK = time.Now()
		}
		rt.viewInFlight = nil
		rt.mu.Unlock()
		call.v, call.err = v, err
		close(call.done)
	}()
	return call
}

// connGrace: a service that answered within this long and fails one refresh keeps showing
// its last view (marked stale) instead of "Establishing connection" or an error (0.7.6).
const connGrace = 90 * time.Second

// connWarmup: for this long after an addon is added (or changed, or this device started),
// a failed answer is shown as "Establishing connection" rather than as an error, since
// services such as DSM or OctoPrint can take several seconds to sign in the first time.
const connWarmup = 25 * time.Second

// connKick wakes the addon loop at once (an addon was saved) instead of within 10 seconds.
var connKick = make(chan struct{}, 1)

func kickConnectors() {
	select {
	case connKick <- struct{}{}:
	default:
	}
}

// connecting: the answer shown while the first connection is being made.
func connecting(detail string) *ConnView {
	msg := "Establishing connection, please wait…"
	if detail != "" {
		msg += " (last try: " + detail + ")"
	}
	return &ConnView{Status: "connecting", Error: msg}
}

// ---------- qBittorrent ----------

type qbit struct {
	base   string
	user   string
	pass   string
	cl     *http.Client
	ver    string
	logged bool
	prog   map[string]float64
	state  map[string]string
	mu     sync.Mutex
}

// normalizeURL accepts what people type: "192.168.1.5:8080", "nas.local/qbittorrent",
// "http://…" or "https://…". Without a scheme it assumes http (https for DSM's 5001).
func normalizeURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		return ""
	}
	l := strings.ToLower(u)
	if !strings.HasPrefix(l, "http://") && !strings.HasPrefix(l, "https://") {
		u = strings.TrimLeft(u, "/:")
		if strings.Contains(strings.SplitN(u, "/", 2)[0], ":5001") || strings.Contains(strings.SplitN(u, "/", 2)[0], ":443") {
			u = "https://" + u
		} else {
			u = "http://" + u
		}
	}
	return u
}

func newQbit(s map[string]string) *qbit {
	jar, _ := cookiejar.New(nil)
	return &qbit{base: normalizeURL(s["url"]), user: s["user"], pass: s["pass"],
		cl: &http.Client{Jar: jar, Timeout: 12 * time.Second, Transport: connTransport(s)}}
}

// connTransport: connectors may accept an invalid certificate (expired, self-signed)
// when the user chose to; traffic stays encrypted but the server is not verified.
func connTransport(s map[string]string) http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	// 1.0: a certificate pinned with "Trust this certificate" is checked by fingerprint
	t.TLSClientConfig = trustTLS(s["url"], s["insecure"] == "1")
	return t
}

func explainNetErr(err error, what string) error {
	msg := err.Error()
	if strings.Contains(msg, "x509") || strings.Contains(msg, "certificate") {
		return fmt.Errorf("%s has an invalid certificate (%s). If you trust this server, turn on \"Accept an invalid certificate\" in the connector settings", what, msg[strings.LastIndex(msg, ": ")+2:])
	}
	return fmt.Errorf("cannot reach %s: %v", what, err)
}

func (q *qbit) isLogged() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.logged
}

func (q *qbit) req(method, p string, form url.Values) (*http.Response, error) {
	if !q.isLogged() {
		if err := q.login(); err != nil {
			return nil, err
		}
	}
	do := func() (*http.Response, error) {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		r, err := http.NewRequest(method, q.base+p, body)
		if err != nil {
			return nil, err
		}
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r.Header.Set("Referer", q.base)
		return q.cl.Do(r)
	}
	resp, err := do()
	if err == nil && resp.StatusCode == 403 {
		resp.Body.Close()
		if err := q.login(); err != nil {
			return nil, err
		}
		resp, err = do()
	}
	if err == nil && resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		resp.Body.Close()
		return nil, fmt.Errorf("qBittorrent answered %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return resp, err
}

// login works with qBittorrent 4.x and 5.x: success is "Ok." with 200, an empty 204,
// or simply a session cookie. With no user name it assumes authentication is bypassed
// (qBittorrent's "bypass for clients on localhost / in whitelisted subnets").
func (q *qbit) login() error {
	if q.user == "" {
		if _, err := q.getText("/api/v2/app/version"); err != nil {
			return explainNetErr(err, "qBittorrent")
		}
		ver, _ := q.getText("/api/v2/app/webapiVersion")
		q.mu.Lock()
		q.logged, q.ver = true, ver
		q.mu.Unlock()
		return nil
	}
	r, err := http.NewRequest("POST", q.base+"/api/v2/auth/login", strings.NewReader(url.Values{"username": {q.user}, "password": {q.pass}}.Encode()))
	if err != nil {
		return explainNetErr(err, "qBittorrent")
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Referer", q.base)
	r.Header.Set("Origin", q.base)
	resp, err := q.cl.Do(r)
	if err != nil {
		return explainNetErr(err, "qBittorrent")
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
	resp.Body.Close()
	body := strings.TrimSpace(string(b))
	hasSID := false
	if u, err := url.Parse(q.base); err == nil {
		for _, c := range q.cl.Jar.Cookies(u) {
			if strings.EqualFold(c.Name, "SID") || strings.HasPrefix(strings.ToUpper(c.Name), "QBT_SID") {
				hasSID = true
			}
		}
	}
	switch {
	case resp.StatusCode == 403:
		return errors.New("qBittorrent blocked this address after too many failed sign-ins; wait, or restart qBittorrent")
	case strings.HasPrefix(body, "Fails"):
		return errors.New("qBittorrent refused the user name or password")
	case resp.StatusCode == 404:
		return errors.New("no qBittorrent Web API at this address; check the Web UI address (including any path, such as /qbittorrent)")
	case (resp.StatusCode == 200 || resp.StatusCode == 204) && (strings.HasPrefix(body, "Ok") || body == "" || hasSID):
	default:
		return fmt.Errorf("unexpected answer from qBittorrent (%d %s)", resp.StatusCode, body)
	}
	v, verr := q.getText("/api/v2/app/webapiVersion")
	q.mu.Lock()
	q.logged = true
	if verr == nil {
		q.ver = v
	}
	q.mu.Unlock()
	return nil
}

func (q *qbit) getText(p string) (string, error) {
	r, err := http.NewRequest("GET", q.base+p, nil)
	if err != nil {
		return "", err
	}
	r.Header.Set("Referer", q.base)
	resp, err := q.cl.Do(r)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return strings.TrimSpace(string(b)), nil
}

func (q *qbit) getJSON(p string, v any) error {
	resp, err := q.req("GET", p, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(v)
}

type torrent struct {
	Hash     string  `json:"hash"`
	Name     string  `json:"name"`
	Size     int64   `json:"size"`
	Progress float64 `json:"progress"`
	DL       int64   `json:"dlspeed"`
	UL       int64   `json:"upspeed"`
	State    string  `json:"state"`
	Category string  `json:"category"`
	SavePath string  `json:"save_path"`
	Content  string  `json:"content_path"`
	Ratio    float64 `json:"ratio"`
	ETA      int64   `json:"eta"`
	// for the app's qBittorrent screen (0.6.0)
	Seeds      int     `json:"num_seeds"`
	Leechs     int     `json:"num_leechs"`
	SeedsAll   int     `json:"num_complete"`
	LeechsAll  int     `json:"num_incomplete"`
	Added      int64   `json:"added_on"`
	Done       int64   `json:"completion_on"`
	Downloaded int64   `json:"downloaded"`
	Uploaded   int64   `json:"uploaded"`
	Tags       string  `json:"tags"`
	Avail      float64 `json:"availability"`
	DLLimit    int64   `json:"dl_limit"`
	ULLimit    int64   `json:"up_limit"`
}

// newAPI: Web API 2.11 (qBittorrent 5) renamed pause/resume to stop/start.
func (q *qbit) newAPI() bool {
	q.mu.Lock()
	v := q.ver
	q.mu.Unlock()
	return newerVersion(v, "2.10.99")
}

func (q *qbit) View() (*ConnView, error) {
	var ts []torrent
	if err := q.getJSON("/api/v2/torrents/info", &ts); err != nil {
		return nil, err
	}
	var info struct {
		DL int64 `json:"dl_info_speed"`
		UL int64 `json:"up_info_speed"`
	}
	q.getJSON("/api/v2/transfer/info", &info)
	var main struct {
		Server struct {
			Free     int64 `json:"free_space_on_disk"`
			AltSpeed bool  `json:"use_alt_speed_limits"`
			DLLimit  int64 `json:"dl_rate_limit"`
			ULLimit  int64 `json:"up_rate_limit"`
		} `json:"server_state"`
	}
	q.getJSON("/api/v2/sync/maindata?rid=0", &main)
	var cats map[string]any
	q.getJSON("/api/v2/torrents/categories", &cats)
	catList := []string{}
	for k := range cats {
		catList = append(catList, k)
	}
	sort.Strings(catList)
	down, seed := 0, 0
	items := []map[string]any{}
	sort.Slice(ts, func(i, j int) bool { return ts[i].Progress < ts[j].Progress })
	for _, t := range ts {
		st := qState(t.State)
		if st == "Downloading" {
			down++
		}
		if st == "Seeding" {
			seed++
		}
		acts := []string{"pause", "recheck", "delete", "deleteData", "category"}
		if st == "Paused" {
			acts[0] = "resume"
		}
		raw := map[string]any{"size": t.Size, "progress": t.Progress, "dl": t.DL, "ul": t.UL, "eta": t.ETA, "ratio": t.Ratio, "state": t.State,
			"seeds": t.Seeds, "leechs": t.Leechs, "seedsAll": t.SeedsAll, "leechsAll": t.LeechsAll, "added": t.Added, "done": t.Done,
			"downloaded": t.Downloaded, "uploaded": t.Uploaded, "tags": t.Tags, "avail": t.Avail, "dlLimit": t.DLLimit, "ulLimit": t.ULLimit,
			"savePath": t.SavePath, "contentPath": t.Content, "category": t.Category}
		items = append(items, map[string]any{"id": t.Hash, "state": st, "actions": acts, "raw": raw,
			"cells": map[string]any{"name": t.Name, "size": humanBytes(t.Size), "progress": fmt.Sprintf("%.0f%%", t.Progress*100), "progressValue": t.Progress,
				"state": st, "down": humanBytes(t.DL) + "/s", "up": humanBytes(t.UL) + "/s", "category": t.Category, "ratio": fmt.Sprintf("%.2f", t.Ratio), "path": t.SavePath}})
	}
	// the size of the disk qBittorrent saves to, for the free-space pie (0.6.6): known when
	// qBittorrent runs on the device that hosts this addon and its save path is local
	var diskTotal uint64
	defSave := ""
	if sp, err := q.getText("/api/v2/app/defaultSavePath"); err == nil && sp != "" {
		defSave = strings.TrimSpace(sp)
		if t, _, ok := diskSpace(strings.TrimSpace(sp)); ok {
			diskTotal = t
		}
	}
	if diskTotal == 0 && siteDiskMatch != nil {
		diskTotal = siteDiskMatch(main.Server.Free)
	}
	alt := "Off"
	if main.Server.AltSpeed {
		alt = "On"
	}
	v := &ConnView{Status: "connected", Version: "Web API " + q.ver,
		Tiles: []map[string]any{{"label": "Downloading", "value": down}, {"label": "Seeding", "value": seed},
			{"label": "Down", "value": humanBytes(info.DL) + "/s"}, {"label": "Up", "value": humanBytes(info.UL) + "/s"},
			{"label": "Free space", "value": humanBytes(main.Server.Free)}, {"label": "Alternative speed", "value": alt}},
		Raw: map[string]any{"dl": info.DL, "ul": info.UL, "free": main.Server.Free, "altSpeed": main.Server.AltSpeed, "categories": catList,
			"dlLimit": main.Server.DLLimit, "ulLimit": main.Server.ULLimit, "kind": "qbittorrent", "diskTotal": diskTotal, "savePath": defSave},
		Columns: []map[string]any{{"key": "name", "label": "Name"}, {"key": "size", "label": "Size"}, {"key": "progress", "label": "Progress", "bar": "progressValue"},
			{"key": "state", "label": "State"}, {"key": "down", "label": "Down"}, {"key": "up", "label": "Up"}, {"key": "category", "label": "Category"}},
		Items: items,
		Actions: []map[string]any{
			{"id": "add", "label": "Add", "fields": []map[string]any{{"key": "urls", "label": "Magnet link or URL", "type": "text"},
				{"key": "category", "label": "Category", "type": "select", "options": catList}, {"key": "savepath", "label": "Save path (optional)", "type": "text"}}},
			{"id": "addFile", "label": "Add .torrent file", "fields": []map[string]any{{"key": "file", "label": ".torrent file", "type": "file"},
				{"key": "category", "label": "Category", "type": "select", "options": catList}}},
			{"id": "pauseAll", "label": "Pause all"}, {"id": "resumeAll", "label": "Resume all"}, {"id": "altSpeed", "label": "Toggle alternative speed"},
			{"id": "limits", "label": "Global speed limits", "fields": []map[string]any{{"key": "down", "label": "Download limit (KB/s, 0 = none)", "type": "number"},
				{"key": "up", "label": "Upload limit (KB/s, 0 = none)", "type": "number"}}},
		},
		ItemActions: []map[string]any{{"id": "pause", "label": "Pause"}, {"id": "resume", "label": "Resume"}, {"id": "recheck", "label": "Recheck"},
			{"id": "delete", "label": "Remove", "confirm": "Remove the torrent and keep the files?"},
			{"id": "deleteData", "label": "Remove with data", "confirm": "Remove the torrent AND delete its files?", "danger": true},
			{"id": "category", "label": "Set category", "fields": []map[string]any{{"key": "category", "label": "Category", "type": "select", "options": catList}}},
			{"id": "limit", "label": "Speed limit", "fields": []map[string]any{{"key": "down", "label": "Download (KB/s)", "type": "number"}, {"key": "up", "label": "Upload (KB/s)", "type": "number"}}}},
	}
	return v, nil
}

func qState(s string) string {
	switch s {
	case "downloading", "forcedDL", "metaDL", "forcedMetaDL", "stalledDL", "queuedDL", "checkingDL", "allocating":
		return "Downloading"
	case "uploading", "forcedUP", "stalledUP", "queuedUP", "checkingUP":
		return "Seeding"
	case "pausedDL", "pausedUP", "stoppedDL", "stoppedUP":
		return "Paused"
	case "error", "missingFiles":
		return "Error"
	case "checkingResumeData", "moving":
		return "Checking"
	}
	return s
}

func (q *qbit) post(p string, form url.Values) error {
	resp, err := q.req("POST", p, form)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (q *qbit) Action(action string, items []string, args map[string]string) error {
	h := strings.Join(items, "|")
	pause, resume := "/api/v2/torrents/pause", "/api/v2/torrents/resume"
	if q.newAPI() {
		pause, resume = "/api/v2/torrents/stop", "/api/v2/torrents/start"
	}
	kb := func(s string) string { n, _ := strconv.Atoi(s); return strconv.Itoa(n * 1024) }
	switch action {
	case "addTorrents": // the Add dialog (0.6.9): files and links together, with options
		return q.addTorrents(args)
	case "add":
		if strings.TrimSpace(args["urls"]) == "" {
			return errors.New("enter a magnet link or URL")
		}
		f := url.Values{"urls": {args["urls"]}}
		if args["category"] != "" {
			f.Set("category", args["category"])
		}
		if args["savepath"] != "" {
			f.Set("savepath", args["savepath"])
		}
		if args["paused"] == "true" {
			f.Set("paused", "true")
			f.Set("stopped", "true") // Web API 2.11
		}
		return q.post("/api/v2/torrents/add", f)
	case "addFile":
		data, err := base64.StdEncoding.DecodeString(args["file"])
		if err != nil || len(data) == 0 {
			return errors.New("choose a .torrent file")
		}
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		fw, _ := mw.CreateFormFile("torrents", "upload.torrent")
		fw.Write(data)
		if args["category"] != "" {
			mw.WriteField("category", args["category"])
		}
		mw.Close()
		if !q.isLogged() {
			if err := q.login(); err != nil {
				return err
			}
		}
		r, err := http.NewRequest("POST", q.base+"/api/v2/torrents/add", &b)
		if err != nil {
			return err
		}
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("Referer", q.base)
		resp, err := q.cl.Do(r)
		if err != nil {
			return err
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("qBittorrent refused the file (%d)", resp.StatusCode)
		}
		return nil
	case "pause":
		return q.post(pause, url.Values{"hashes": {h}})
	case "resume":
		return q.post(resume, url.Values{"hashes": {h}})
	case "pauseAll":
		return q.post(pause, url.Values{"hashes": {"all"}})
	case "resumeAll":
		return q.post(resume, url.Values{"hashes": {"all"}})
	case "recheck":
		return q.post("/api/v2/torrents/recheck", url.Values{"hashes": {h}})
	case "filePrio": // args: ids "0|3|4", priority 0 (skip), 1, 6, 7 (0.6.6)
		return q.post("/api/v2/torrents/filePrio", url.Values{"hash": {h}, "id": {args["ids"]}, "priority": {args["priority"]}})
	case "addTrackers":
		return q.post("/api/v2/torrents/addTrackers", url.Values{"hash": {h}, "urls": {args["urls"]}})
	case "removeTracker":
		return q.post("/api/v2/torrents/removeTrackers", url.Values{"hash": {h}, "urls": {args["url"]}})
	case "reannounce":
		return q.post("/api/v2/torrents/reannounce", url.Values{"hashes": {h}})
	case "forceStart":
		return q.post("/api/v2/torrents/setForceStart", url.Values{"hashes": {h}, "value": {"true"}})
	case "topPrio":
		return q.post("/api/v2/torrents/topPrio", url.Values{"hashes": {h}})
	case "delete", "deleteData":
		return q.post("/api/v2/torrents/delete", url.Values{"hashes": {h}, "deleteFiles": {strconv.FormatBool(action == "deleteData")}})
	case "category":
		return q.post("/api/v2/torrents/setCategory", url.Values{"hashes": {h}, "category": {args["category"]}})
	case "limit":
		if err := q.post("/api/v2/torrents/setDownloadLimit", url.Values{"hashes": {h}, "limit": {kb(args["down"])}}); err != nil {
			return err
		}
		return q.post("/api/v2/torrents/setUploadLimit", url.Values{"hashes": {h}, "limit": {kb(args["up"])}})
	case "altSpeed":
		return q.post("/api/v2/transfer/toggleSpeedLimitsMode", url.Values{})
	case "limits":
		if err := q.post("/api/v2/transfer/setDownloadLimit", url.Values{"limit": {kb(args["down"])}}); err != nil {
			return err
		}
		return q.post("/api/v2/transfer/setUploadLimit", url.Values{"limit": {kb(args["up"])}})
	}
	return errors.New("unknown action")
}

func (q *qbit) Poll() ([]connEvent, error) {
	var ts []torrent
	if err := q.getJSON("/api/v2/torrents/info", &ts); err != nil {
		return nil, err
	}
	var main struct {
		Server struct {
			Free int64 `json:"free_space_on_disk"`
		} `json:"server_state"`
	}
	q.getJSON("/api/v2/sync/maindata?rid=0", &main)
	q.mu.Lock()
	defer q.mu.Unlock()
	first := q.prog == nil
	if first {
		q.prog, q.state = map[string]float64{}, map[string]string{}
	}
	ev := []connEvent{}
	for _, t := range ts {
		p := filepathJoin(t.SavePath, t.Name)
		if t.Content != "" {
			p = t.Content
		}
		if !first {
			if old, ok := q.prog[t.Hash]; ok && old < 1 && t.Progress >= 1 {
				ev = append(ev, connEvent{Type: "finished", Name: t.Name, Category: t.Category, Path: p})
			}
			if st := qState(t.State); st == "Error" && q.state[t.Hash] != "Error" {
				ev = append(ev, connEvent{Type: "errored", Name: t.Name, Category: t.Category, Path: p, Detail: t.State})
			}
		}
		q.prog[t.Hash], q.state[t.Hash] = t.Progress, qState(t.State)
	}
	if main.Server.Free > 0 {
		ev = append(ev, connEvent{Type: "space", Detail: strconv.FormatInt(main.Server.Free, 10)})
	}
	return ev, nil
}

func filepathJoin(a, b string) string {
	a = strings.TrimRight(strings.ReplaceAll(a, "\\", "/"), "/")
	return a + "/" + b
}

// ---------- external process connectors ----------

// An exec connector is a program the master installs. It is called with one
// argument (view, poll or action) and reads a JSON request on stdin; it answers
// with JSON on stdout. Settings arrive as AT_SETTING_<NAME> environment variables.
type execConn struct {
	cmd      string
	settings map[string]string
}

func (e *execConn) call(verb string, req any) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, e.cmd, verb)
	hideWindow(c)
	c.Env = os.Environ()
	for k, v := range e.settings {
		c.Env = append(c.Env, "AT_SETTING_"+strings.ToUpper(k)+"="+v)
	}
	b, _ := json.Marshal(req)
	c.Stdin = bytes.NewReader(b)
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("addon program failed: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func (e *execConn) View() (*ConnView, error) {
	out, err := e.call("view", map[string]any{})
	if err != nil {
		return nil, err
	}
	var v ConnView
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, errors.New("addon program returned bad JSON")
	}
	if v.Status == "" {
		v.Status = "connected"
	}
	return &v, nil
}

func (e *execConn) Action(action string, items []string, args map[string]string) error {
	_, err := e.call("action", map[string]any{"action": action, "items": items, "args": args})
	return err
}

func (e *execConn) Poll() ([]connEvent, error) {
	out, err := e.call("poll", map[string]any{})
	if err != nil {
		return nil, err
	}
	var ev []connEvent
	json.Unmarshal(out, &ev)
	return ev, nil
}

// ---------- runtime ----------

func makeConnector(r ConnRec) (Connector, error) {
	switch r.Type {
	case "qbittorrent":
		if r.Settings["url"] == "" {
			return nil, errors.New("enter the qBittorrent Web UI address")
		}
		return newQbit(r.Settings), nil
	case "synology":
		if r.Settings["url"] == "" {
			return nil, errors.New("enter the DSM address")
		}
		return newSyno(r.Settings), nil
	case "octoprint":
		if r.Settings["url"] == "" {
			return nil, errors.New("enter the OctoPrint address")
		}
		return newOcto(r.Settings), nil
	case "asus":
		if r.Settings["url"] == "" {
			return nil, errors.New("enter the router's address")
		}
		return newAsus(r.Settings), nil
	case "netgear", "tplink":
		if r.Settings["url"] == "" {
			return nil, errors.New("enter the router's address")
		}
		if r.Type == "netgear" {
			return newNetgear(r.Settings), nil
		}
		return newTplink(r.Settings), nil
	case "pihole":
		if r.Settings["hosted"] == "1" { // 0.7.6: a Pi-hole of its own on the chosen device
			return newPiholeHosted(r.Settings), nil
		}
		if r.Settings["url"] == "" {
			return nil, errors.New("enter the Pi-hole address")
		}
		return newPihole(r.Settings), nil
	case "exec":
		if r.Settings["command"] == "" {
			return nil, errors.New("enter the addon program path")
		}
		return &execConn{cmd: r.Settings["command"], settings: r.Settings}, nil
	}
	return nil, errors.New("unknown addon type")
}

func (a *App) connectorHost(r ConnRec) string {
	if r.Host != "" && a.recGet("node", r.Host) != nil {
		return r.Host
	}
	return a.roleHolder("addons")
}

func (a *App) connectorLoop() {
	spaceWarned := map[string]time.Time{}
	hostedDir = a.dir
	for {
		a.mu.Lock()
		self := a.node.NodeID
		piholeUpstream.Store(a.piholeDNSLocked())
		want := map[string]ConnRec{}
		for _, rr := range a.recList("connector") {
			if c := decode[ConnRec](rr); c != nil && a.connectorHost(*c) == self {
				want[rr.ID] = *c
			}
		}
		prevRT := map[string]*connRuntime{}
		for id, rt := range a.conns {
			if w, ok := want[id]; !ok || !equalJSON(w, rt.rec) {
				if ok && w.Type == rt.rec.Type {
					prevRT[id] = rt
				}
				delete(a.conns, id)
			}
		}
		for id, rec := range want {
			if a.conns[id] == nil {
				c, err := makeConnector(rec)
				rt := &connRuntime{id: id, rec: rec, c: c, started: time.Now()}
				// 0.7.6: a changed rule or name does not make the screen start over
				if p := prevRT[id]; p != nil && equalJSON(p.rec.Settings, rec.Settings) {
					p.mu.Lock()
					rt.last, rt.everOK, rt.lastOK = p.last, p.everOK, p.lastOK
					p.mu.Unlock()
				}
				if err != nil {
					rt.err = err.Error()
				}
				a.conns[id] = rt
			}
		}
		rts := []*connRuntime{}
		for _, rt := range a.conns {
			rts = append(rts, rt)
		}
		a.mu.Unlock()
		for _, rt := range rts {
			every := pollEvery(rt.rec)
			// a little early, so that a minute is not stretched to 70 seconds by the loop's step
			if rt.c == nil || every == 0 || time.Since(rt.polled) < every-time.Second {
				continue
			}
			rt.polled = time.Now()
			ev, err := rt.c.Poll()
			rt.mu.Lock()
			if err != nil {
				rt.err = err.Error()
			} else {
				rt.err = ""
				rt.everOK = true
			}
			rt.mu.Unlock()
			for _, e := range ev {
				a.connectorEvent(rt, e, spaceWarned)
			}
		}
		select {
		case <-connKick:
		case <-time.After(10 * time.Second):
		}
	}
}

func (a *App) connectorEvent(rt *connRuntime, e connEvent, warned map[string]time.Time) {
	for i, rule := range rt.rec.Rules {
		match := false
		switch {
		case rule.Event == "finished" && e.Type == "finished", rule.Event == "errored" && e.Type == "errored", rule.Event == "joined" && e.Type == "joined":
			match = rule.Category == "" || strings.EqualFold(rule.Category, e.Category)
		case rule.Event == "lowspace" && e.Type == "space":
			free, _ := strconv.ParseFloat(e.Detail, 64)
			key := rt.id + strconv.Itoa(i)
			if free < rule.Threshold*1e9 && time.Since(warned[key]) > 6*time.Hour {
				warned[key] = time.Now()
				match = true
				e.Detail = humanBytes(int64(free)) + " free"
			}
		}
		if !match {
			continue
		}
		users := rule.Notify
		if len(users) == 0 && rule.Owner != "" {
			users = []string{rule.Owner}
		}
		title := rt.rec.Name + ": " + map[string]string{"finished": "download finished", "errored": "download error", "space": "free space low", "joined": "a device joined the network"}[e.Type]
		switch rule.Action {
		case "transfer":
			if rule.SrcLoc == "" || rule.Dst == "" || rule.Grant == "" {
				break
			}
			rel := strings.TrimPrefix(strings.ReplaceAll(e.Path, "\\", "/"), strings.TrimRight(strings.ReplaceAll(rule.SavePrefix, "\\", "/"), "/"))
			src := strings.TrimRight(rule.SrcLoc, "/") + "/" + cleanRel(rel)
			j, err := a.startJob(JobSpec{Name: e.Name, Src: []string{src}, Dst: rule.Dst, Mode: "copy", Conflict: "skip", Verify: true, WakeDst: rule.Wake, SleepAfter: rule.Wake}, rule.Owner, rule.Grant, "connector")
			if err != nil {
				a.raiseFor(users, "connector", "", title, e.Name+": could not start the transfer: "+err.Error(), "warning")
				continue
			}
			a.raiseFor(users, "connector", "", title, e.Name+": copying to "+rule.Dst+" (job "+j.ID+")", "info")
			continue
		case "pause_all":
			rt.c.Action("pauseAll", nil, nil)
			e.Detail += " · all downloads paused"
		}
		a.raiseFor(users, "connector", "", title, strings.TrimSpace(e.Name+" "+e.Detail), map[string]string{"errored": "warning", "space": "warning"}[e.Type])
	}
}

func (a *App) connectorStep(id, action string) error {
	a.mu.Lock()
	rt := a.conns[id]
	a.mu.Unlock()
	if rt == nil || rt.c == nil {
		return errors.New("this addon is not running on this device (it may still be starting)")
	}
	return rt.c.Action(action, nil, nil)
}

// ---------- handlers ----------

func (a *App) hConnectors(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []map[string]any{}
	for _, rr := range a.recList("connector") {
		cr := decode[ConnRec](rr)
		if cr == nil {
			continue
		}
		host := a.connectorHost(*cr)
		hn := decode[NodeRec](a.recGet("node", host))
		hostName := host
		if hn != nil {
			hostName = hn.Name
		}
		safe := map[string]string{}
		for k, v := range cr.Settings {
			if k != "pass" && k != "password" && k != "token" && k != "apikey" && k != "otp" {
				safe[k] = v
			}
		}
		rules := []ConnRule{}
		for _, ru := range cr.Rules {
			ru.Grant = ""
			rules = append(rules, ru)
		}
		out = append(out, map[string]any{"id": rr.ID, "name": cr.Name, "type": cr.Type, "host": host, "hostName": hostName, "hostOnline": a.isOnline(host), "settings": safe, "rules": rules})
	}
	writeJSON(w, 200, map[string]any{"connectors": out, "types": []map[string]string{{"id": "qbittorrent", "name": "qBittorrent"}, {"id": "synology", "name": "Synology NAS (DSM)"}, {"id": "octoprint", "name": "OctoPrint (3D printer)"}, {"id": "asus", "name": "ASUS router"}, {"id": "netgear", "name": "Netgear router (experimental)"}, {"id": "tplink", "name": "TP-Link router (experimental)"}, {"id": "pihole", "name": "Pi-hole (ad blocking DNS)"}, {"id": "exec", "name": "External program (master only)"}}})
}

var connTypes = map[string]bool{"qbittorrent": true, "synology": true, "octoprint": true, "asus": true, "netgear": true, "tplink": true, "pihole": true, "exec": true}

// connectorOrigin normalizes a connector URL to scheme://host:port for comparison.
func connectorOrigin(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	u, err := url.Parse(normalizeURL(raw))
	if err != nil || u.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		switch scheme {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	return scheme + "://" + net.JoinHostPort(host, port), true
}

// sameConnectorServer reports whether saved connector secrets may be reused: the target
// URL (scheme+host+port), host node, and user must all be unchanged.
func sameConnectorServer(o, n *ConnRec) bool {
	if o.Type != n.Type || o.Host != n.Host {
		return false
	}
	if o.Type == "exec" {
		return o.Settings["command"] == n.Settings["command"]
	}
	ou, ok1 := connectorOrigin(o.Settings["url"])
	nu, ok2 := connectorOrigin(n.Settings["url"])
	if !ok1 || !ok2 || ou != nu {
		return false
	}
	return strings.TrimSpace(o.Settings["user"]) == strings.TrimSpace(n.Settings["user"]) &&
		strings.TrimSpace(o.Settings["username"]) == strings.TrimSpace(n.Settings["username"]) &&
		strings.EqualFold(strings.TrimSpace(o.Settings["host"]), strings.TrimSpace(n.Settings["host"])) &&
		o.Settings["hosted"] == n.Settings["hosted"]
}

func (a *App) hConnectorSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID string
		ConnRec
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Name == "" || !connTypes[in.Type] {
		fail(w, 400, "enter a name and choose the service")
		return
	}
	if in.Type == "exec" && !c.U.Master {
		fail(w, 403, "only the master can install external addon programs")
		return
	}
	if in.Settings == nil {
		in.Settings = map[string]string{}
	}
	if in.Type != "exec" && in.Settings["url"] != "" {
		in.Settings["url"] = normalizeURL(in.Settings["url"])
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range in.Rules { // grants and owners are never taken from the client
		in.Rules[i].Grant, in.Rules[i].Owner = "", ""
	}
	// 0.7.6: a Pi-hole run by Action Tunnel lives on the Primary or the Secondary Cluster
	// Master (always on, the devices everyone else already relies on), with a password made here
	if in.Type == "pihole" && in.Settings["hosted"] == "1" {
		p, sec := a.primaryLocked(), a.secondaryLocked()
		if in.Host == "" {
			in.Host = p
		}
		if in.Host != p && in.Host != sec {
			fail(w, 400, "Pi-hole runs on the Primary or the Secondary Cluster Master")
			return
		}
		// its web interface, on the device that runs it (for "Open web interface")
		in.Settings["url"] = fmt.Sprintf("http://localhost:%d/admin/", piholeWebPort)
	}
	var old *ConnRec
	if in.ID == "" {
		in.ID = "cn-" + randHex(6)
	} else if old = decode[ConnRec](a.recGet("connector", in.ID)); old != nil {
		if sameConnectorServer(old, &in.ConnRec) {
			for _, k := range []string{"pass", "password", "token", "apikey"} {
				if in.Settings[k] == "" && old.Settings[k] != "" {
					in.Settings[k] = old.Settings[k]
				}
			}
		}
		for i := range in.Rules {
			if i < len(old.Rules) && in.Rules[i].Grant == "" && in.Rules[i].Dst == old.Rules[i].Dst && in.Rules[i].SrcLoc == old.Rules[i].SrcLoc {
				in.Rules[i].Grant, in.Rules[i].Owner = old.Rules[i].Grant, old.Rules[i].Owner
			}
		}
	}
	if in.Type == "pihole" && in.Settings["hosted"] == "1" && in.Settings["pass"] == "" {
		in.Settings["pass"] = randHex(12)
	}
	for i := range in.Rules {
		ru := &in.Rules[i]
		if ru.Action == "transfer" && ru.Grant == "" {
			spec := JobSpec{Src: []string{ru.SrcLoc}, Dst: ru.Dst}
			a.mu.Unlock()
			g, err := a.makeGrant(c, spec, 365, "connector:"+in.ID)
			a.mu.Lock()
			if err != nil {
				fail(w, 400, err.Error())
				return
			}
			ru.Grant, ru.Owner = g, c.Name
		}
		if ru.Owner == "" {
			ru.Owner = c.Name
		}
	}
	if err := a.sput(c, "connector", in.ID, in.ConnRec, false); err != nil {
		fail(w, 400, err.Error())
		return
	}
	kickConnectors()
	go a.auditLog(c, "connector.save", in.Name, true)
	writeJSON(w, 200, map[string]any{"ok": true, "id": in.ID})
}

func (a *App) hConnectorDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.delSigned(w, c, "connector", r.URL.Query().Get("id"))
}

func (a *App) hConnector(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	a.mu.Lock()
	rt := a.conns[id]
	isMine := false
	if rt == nil {
		if rec := decode[ConnRec](a.recGet("connector", id)); rec != nil {
			isMine = a.connectorHost(*rec) == a.node.NodeID
		}
	}
	a.mu.Unlock()
	pinned := false
	if rt != nil {
		pinned = trustGet(rt.rec.Settings["url"]).Pin != ""
	}
	// 1.0: says whether the certificate is pinned, on a copy (the kept view stays as it was)
	writeView := func(v *ConnView) {
		if v != nil && pinned {
			c := *v
			c.Cert = "pinned"
			v = &c
		}
		writeJSON(w, 200, v)
	}
	if rt == nil {
		if isMine {
			// saved a moment ago: the addon loop picks it up within a second
			kickConnectors()
			writeJSON(w, 200, connecting(""))
			return
		}
		fail(w, 404, "this addon is not running on this device (it may still be starting)")
		return
	}
	if rt.c == nil {
		writeJSON(w, 200, &ConnView{Status: "error", Error: rt.err})
		return
	}
	// A slow or unreachable service must not hold the request open: browsers, the DSM
	// window relay and proxies give up and show "Failed to fetch". Answer within a few
	// seconds with the last good view (or "connecting") and let the call finish behind.
	call := rt.viewCall(r.URL.Query().Get("fresh") == "1")
	warming := func() bool {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		return !rt.everOK && time.Since(rt.started) < connWarmup
	}
	select {
	case <-call.done:
		if call.err != nil {
			rt.mu.Lock()
			last, ok := rt.last, time.Since(rt.lastOK) < connGrace
			rt.mu.Unlock()
			if last != nil && ok {
				st := *last
				st.Stale = call.err.Error()
				writeView(&st)
				return
			}
			if warming() {
				writeJSON(w, 200, connecting(call.err.Error()))
				return
			}
			writeJSON(w, 200, &ConnView{Status: "error", Error: call.err.Error()})
			return
		}
		writeView(call.v)
	case <-time.After(6 * time.Second):
		rt.mu.Lock()
		last, perr := rt.last, rt.err
		rt.mu.Unlock()
		if last != nil {
			writeView(last)
			return
		}
		if warming() || perr == "" {
			writeJSON(w, 200, connecting(perr))
			return
		}
		writeJSON(w, 200, &ConnView{Status: "connecting", Error: perr})
	}
}

func (a *App) hConnectorAction(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID     string
		Action string
		Items  []string
		Args   map[string]string
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	rt := a.conns[in.ID]
	a.mu.Unlock()
	if rt == nil || rt.c == nil {
		fail(w, 404, "this addon is not running on this device (it may still be starting)")
		return
	}
	// 0.9.2: putting a router's settings or port forwarding back changes the network
	// (0.9.3: so do deleting kept copies, stars and the copy schedule)
	if asusBackupAdmin[in.Action] && !c.U.can("connectors.config", a.node.NodeID) {
		fail(w, 403, "your account does not have permission for this (connectors.config)")
		return
	}
	// 1.0: signing in with a 2-step code, trusting a certificate and drive sleep settings
	// are part of setting the addon up
	if addonSetupAction[in.Action] && !c.U.can("connectors.config", a.node.NodeID) {
		fail(w, 403, "your account does not have permission for this (connectors.config)")
		return
	}
	var err error
	switch in.Action {
	case "certTrust": // pin the certificate the user was shown (only if it is still the one served)
		var ci map[string]any
		if ci, err = addonCertInfo(rt.rec.Settings["url"]); err == nil {
			if fp, _ := ci["sha256"].(string); fp == "" || !strings.EqualFold(fp, strings.TrimSpace(in.Args["sha256"])) {
				err = errors.New("the server now shows a different certificate: check it again before trusting it")
			} else {
				err = trustEdit(rt.rec.Settings["url"], func(r *addonTrustRec) { r.Pin = fp })
			}
		}
		if err == nil {
			kickConnectors()
		}
	case "certForget":
		err = trustEdit(rt.rec.Settings["url"], func(r *addonTrustRec) { r.Pin = "" })
	default:
		err = rt.c.Action(in.Action, in.Items, in.Args)
	}
	a.auditLog(c, "connector."+in.Action, rt.rec.Name+" "+path.Base(strings.Join(in.Items, ",")), err == nil)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	okJSON(w)
}

var addonSetupAction = map[string]bool{"certTrust": true, "certForget": true, "dsmCode": true, "dsmForget": true, "hibernate": true}

// ---------- one item in detail (0.6.6) ----------

// Detailer: an addon that can tell more about one item, tab by tab.
type Detailer interface {
	Detail(item, tab string) (any, error)
}

// Detail: the tabs of qBittorrent's own Web UI for one torrent.
func (q *qbit) Detail(hash, tab string) (any, error) {
	h := url.QueryEscape(hash)
	var v any
	var err error
	switch tab {
	case "general":
		err = q.getJSON("/api/v2/torrents/properties?hash="+h, &v)
	case "trackers":
		err = q.getJSON("/api/v2/torrents/trackers?hash="+h, &v)
	case "peers":
		var p struct {
			Peers map[string]map[string]any `json:"peers"`
		}
		err = q.getJSON("/api/v2/sync/torrentPeers?rid=0&hash="+h, &p)
		l := []map[string]any{}
		for k, x := range p.Peers {
			x["addr"] = k
			l = append(l, x)
		}
		sort.Slice(l, func(i, j int) bool { return fmt.Sprint(l[i]["addr"]) < fmt.Sprint(l[j]["addr"]) })
		v = l
	case "dirs": // "hash" is a folder here, for the Add dialog's folder picker
		return q.dirs(hash), nil
	case "content":
		err = q.getJSON("/api/v2/torrents/files?hash="+h, &v)
	case "http":
		err = q.getJSON("/api/v2/torrents/webseeds?hash="+h, &v)
	default:
		return nil, fmt.Errorf("unknown tab %q", tab)
	}
	return v, err
}

// dirs: the folders inside path (empty: the default save folder) as qBittorrent sees them,
// and the save folders its categories use. Listing needs qBittorrent 5 (Web API 2.11);
// "browse" is false where it cannot.
func (q *qbit) dirs(path string) map[string]any {
	if path == "" {
		if sp, err := q.getText("/api/v2/app/defaultSavePath"); err == nil {
			path = strings.TrimSpace(sp)
		}
	}
	var cats map[string]struct {
		SavePath string `json:"savePath"`
	}
	q.getJSON("/api/v2/torrents/categories", &cats)
	known := []string{}
	for _, c := range cats {
		if c.SavePath != "" {
			known = append(known, c.SavePath)
		}
	}
	sort.Strings(known)
	dirs := []string{}
	browse := path != "" && q.getJSON("/api/v2/app/getDirectoryContent?mode=dirs&dirPath="+url.QueryEscape(path), &dirs) == nil
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i]) < strings.ToLower(dirs[j]) })
	return map[string]any{"path": path, "dirs": dirs, "known": known, "browse": browse}
}

func (a *App) hConnectorDetail(w http.ResponseWriter, r *http.Request, c *Ctx) {
	q := r.URL.Query()
	a.mu.Lock()
	rt := a.conns[q.Get("id")]
	a.mu.Unlock()
	if rt == nil || rt.c == nil {
		fail(w, 404, "this addon is not running on this device (it may still be starting)")
		return
	}
	// 1.0: the certificate the service shows, for "Trust this certificate"
	if q.Get("item") == "cert" {
		ci, err := addonCertInfo(rt.rec.Settings["url"])
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"tab": "", "data": ci})
		return
	}
	d, ok := rt.c.(Detailer)
	if !ok {
		fail(w, 400, "this addon has no details")
		return
	}
	// 0.9.2: router backups hold its passwords: only those who may set addons up see them
	if q.Get("item") == "backups" && !c.U.can("connectors.config", a.node.NodeID) {
		fail(w, 403, "your account does not have permission for this (connectors.config)")
		return
	}
	// router diagnostics sign in and scan the router: part of setting the addon up
	if q.Get("item") == "diag" && !c.U.can("connectors.config", a.node.NodeID) {
		fail(w, 403, "your account does not have permission for this (connectors.config)")
		return
	}
	// folder names are only for those who may add torrents
	if q.Get("tab") == "dirs" && !c.U.can("connectors.control", a.node.NodeID) {
		fail(w, 403, "your account does not have permission for this (connectors.control)")
		return
	}
	v, err := d.Detail(q.Get("item"), q.Get("tab"))
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"tab": q.Get("tab"), "data": v})
}

// Streamer: an addon with a live stream (OctoPrint's webcam).
type Streamer interface {
	Stream(w http.ResponseWriter, r *http.Request)
}

func (a *App) hConnectorStream(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	rt := a.conns[r.URL.Query().Get("id")]
	a.mu.Unlock()
	if rt == nil || rt.c == nil {
		fail(w, 404, "this addon is not running on this device (it may still be starting)")
		return
	}
	st, ok := rt.c.(Streamer)
	if !ok {
		fail(w, 400, "this addon has no live stream")
		return
	}
	st.Stream(w, r)
}

// GET /api/connector/icon?id=: the service's own icon (OctoPrint), for the tabs and shortcuts.
func (a *App) hConnectorIcon(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	rt := a.conns[r.URL.Query().Get("id")]
	a.mu.Unlock()
	if rt == nil || rt.c == nil {
		http.NotFound(w, r)
		return
	}
	o, ok := rt.c.(*octo)
	if !ok {
		http.NotFound(w, r)
		return
	}
	b, ct, err := o.icon()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(b)
}
