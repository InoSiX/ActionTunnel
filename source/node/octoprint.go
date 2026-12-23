package main

// ---------- OctoPrint addon (0.6.9) ----------
//
// A 3D printer run by OctoPrint: its state, temperatures and the job in progress, the
// webcam picture, the files on OctoPrint, and the usual controls (pause, resume, cancel,
// print a file, preheat, cool down, home, connect). It talks to OctoPrint's REST API with
// an application key (OctoPrint › Settings › Application Keys or API). When a print
// finishes or fails, the addon's rules can notify.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type octo struct {
	base, key string
	cl        *http.Client
	stream    *http.Client // no time limit: the webcam stream runs as long as someone watches
	mu        sync.Mutex
	lastState string
	lastFile  string
	snapURL   string
	streamURL string
	camFixed  string // the stream address set in the addon's settings (wins over OctoPrint's)
	camAt     time.Time
	// whether the camera answered when last asked (checked every 15 seconds at most)
	liveAt           time.Time
	liveStr, livePic bool
	// the connection to use for "Connect printer" (0.7.0): OctoPrint does not always find the
	// serial port again after an update, so it can be fixed here
	port, baud, profile string
	iconMu              sync.Mutex
	iconB               []byte
	iconCT              string
	iconAt              time.Time
	psuAt               time.Time
	psu                 *bool // PSU Control plugin: nil when it is not installed
}

func newOcto(s map[string]string) *octo {
	tr := connTransport(s)
	return &octo{base: normalizeURL(s["url"]), key: strings.TrimSpace(s["apikey"]), cl: &http.Client{Timeout: 10 * time.Second, Transport: tr},
		stream: &http.Client{Transport: tr}, camFixed: strings.TrimSpace(s["camurl"]),
		port: strings.TrimSpace(s["port"]), baud: strings.TrimSpace(s["baud"]), profile: strings.TrimSpace(s["profile"])}
}

// local rewrites an address OctoPrint gives as seen from the Pi itself ("http://127.0.0.1/webcam/
// ?action=stream", "/webcam/?action=snapshot", "http://localhost:8080/…") to one this device can
// reach: the Pi's own address, from the addon's OctoPrint address.
func (o *octo) local(su string) string {
	su = strings.TrimSpace(su)
	if su == "" {
		return ""
	}
	if strings.HasPrefix(su, "/") {
		return o.base + su
	}
	u, err := url.Parse(su)
	if err != nil {
		return su
	}
	if u.Scheme == "" { // "octopi.local/webcam/…"
		if u2, err := url.Parse("http://" + su); err == nil {
			u = u2
		}
	}
	h := strings.ToLower(u.Hostname())
	if h == "127.0.0.1" || h == "localhost" || h == "::1" || h == "0.0.0.0" || strings.HasPrefix(h, "127.") {
		if b, err := url.Parse(o.base); err == nil {
			bh := b.Hostname()
			if bh != "" && bh != "127.0.0.1" && bh != "localhost" {
				if strings.Contains(bh, ":") {
					bh = "[" + bh + "]"
				}
				if u.Port() != "" {
					u.Host = bh + ":" + u.Port()
				} else {
					u.Host = bh
					if u.Scheme == b.Scheme && b.Port() != "" { // same server, through the same port as OctoPrint
						u.Host = bh + ":" + b.Port()
					}
				}
			}
		}
	}
	return u.String()
}

// cams fetches the webcam addresses from OctoPrint's settings (again after a minute, so a
// webcam set up or switched off since is noticed). A webcam switched off there has none.
func (o *octo) cams() (snap, stream string) {
	o.mu.Lock()
	snap, stream = o.snapURL, o.streamURL
	fresh := time.Since(o.camAt) < time.Minute
	o.mu.Unlock()
	if fresh && (snap != "" || stream != "") {
		return
	}
	var st struct {
		Webcam struct {
			Snapshot string `json:"snapshotUrl"`
			Stream   string `json:"streamUrl"`
			Enabled  *bool  `json:"webcamEnabled"`
		} `json:"webcam"`
	}
	if o.do("GET", "/api/settings", nil, &st) == nil {
		snap, stream = "", ""
		if st.Webcam.Enabled == nil || *st.Webcam.Enabled {
			snap, stream = o.local(st.Webcam.Snapshot), o.local(st.Webcam.Stream)
		}
		o.mu.Lock()
		o.snapURL, o.streamURL, o.camAt = snap, stream, time.Now()
		o.mu.Unlock()
	}
	return
}

// camLive asks the configured webcam whether it is there: a camera that is unplugged or
// whose server is stopped is not shown.
func (o *octo) camLive(snap, stream string) (strOK, picOK bool) {
	o.mu.Lock()
	if time.Since(o.liveAt) < 15*time.Second {
		strOK, picOK = o.liveStr, o.livePic
		o.mu.Unlock()
		return
	}
	o.mu.Unlock()
	answers := func(u string) bool {
		if u == "" {
			return false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return false
		}
		resp, err := o.stream.Do(req)
		if err != nil {
			return false
		}
		resp.Body.Close() // only the headers are wanted: a stream never ends
		_, ok := safeOctoStreamCT(resp.Header.Get("Content-Type"))
		return resp.StatusCode == 200 && ok
	}
	strOK = answers(stream)
	if !strOK {
		picOK = answers(snap)
	}
	o.mu.Lock()
	o.liveStr, o.livePic, o.liveAt = strOK, picOK, time.Now()
	o.mu.Unlock()
	return
}

// psuState asks the PSU Control plugin whether the printer's power is on (every 5 seconds at most).
func (o *octo) psuState() *bool {
	o.mu.Lock()
	if time.Since(o.psuAt) < 5*time.Second {
		v := o.psu
		o.mu.Unlock()
		return v
	}
	o.psuAt = time.Now()
	o.mu.Unlock()
	var st struct {
		On *bool `json:"isPSUOn"`
	}
	err := o.do("POST", "/api/plugin/psucontrol", map[string]any{"command": "getPSUState"}, &st)
	o.mu.Lock()
	defer o.mu.Unlock()
	if err != nil {
		o.psu = nil
	} else {
		o.psu = st.On
	}
	return o.psu
}

func (o *octo) do(method, p string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	r, err := http.NewRequest(method, o.base+p, rd)
	if err != nil {
		return explainNetErr(err, "OctoPrint")
	}
	r.Header.Set("X-Api-Key", o.key)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, err := o.cl.Do(r)
	if err != nil {
		return explainNetErr(err, "OctoPrint")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return errors.New("OctoPrint refused the API key: create one in OctoPrint › Settings › Application Keys and enter it in the addon's settings")
	case resp.StatusCode == 409:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		msg := strings.TrimSpace(string(b))
		if strings.Contains(msg, "not operational") || msg == "" {
			msg = "the printer is not connected to OctoPrint (or busy)"
		}
		return errors.New(msg)
	case resp.StatusCode >= 400:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("OctoPrint answered %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
	}
	return nil
}

type octoTemp struct {
	Actual float64 `json:"actual"`
	Target float64 `json:"target"`
}

type octoFile struct {
	Name     string         `json:"name"`
	Path     string         `json:"path"`
	Display  string         `json:"display"`
	Type     string         `json:"type"`
	Origin   string         `json:"origin"`
	Size     int64          `json:"size"`
	Date     int64          `json:"date"`
	Children []octoFile     `json:"children"`
	Analysis map[string]any `json:"gcodeAnalysis"`
}

func (o *octo) View() (*ConnView, error) {
	var ver struct {
		Server string `json:"server"`
		API    string `json:"api"`
		Text   string `json:"text"`
	}
	if err := o.do("GET", "/api/version", nil, &ver); err != nil {
		return nil, err
	}
	var conn struct {
		Current struct {
			State string `json:"state"`
			Port  string `json:"port"`
		} `json:"current"`
		Options struct {
			Ports    []string         `json:"ports"`
			Bauds    []int            `json:"baudrates"`
			Profiles []map[string]any `json:"printerProfiles"`
			PortPref string           `json:"portPreference"`
			BaudPref int              `json:"baudratePreference"`
			ProfPref string           `json:"printerProfilePreference"`
			Auto     bool             `json:"autoconnect"`
		} `json:"options"`
	}
	o.do("GET", "/api/connection", nil, &conn)
	var pr struct {
		State struct {
			Text  string          `json:"text"`
			Flags map[string]bool `json:"flags"`
		} `json:"state"`
		Temperature map[string]octoTemp `json:"temperature"`
	}
	prErr := o.do("GET", "/api/printer", nil, &pr)
	var job struct {
		Job struct {
			File struct {
				Name   string `json:"name"`
				Path   string `json:"path"`
				Origin string `json:"origin"`
			} `json:"file"`
			Estimated float64 `json:"estimatedPrintTime"`
		} `json:"job"`
		Progress struct {
			Completion *float64 `json:"completion"`
			PrintTime  *float64 `json:"printTime"`
			TimeLeft   *float64 `json:"printTimeLeft"`
		} `json:"progress"`
		State string `json:"state"`
	}
	o.do("GET", "/api/job", nil, &job)
	var fl struct {
		Files []octoFile `json:"files"`
		Free  int64      `json:"free"`
		Total int64      `json:"total"`
	}
	o.do("GET", "/api/files?recursive=true", nil, &fl)
	snapU, streamU := o.cams()
	if o.camFixed != "" {
		streamU = o.local(o.camFixed)
	}
	camStream, camPic := o.camLive(snapU, streamU)
	psu := o.psuState()
	state := job.State
	if prErr != nil || state == "" {
		state = conn.Current.State
	}
	if state == "" {
		state = "Unknown"
	}
	temps := map[string]any{}
	for k, t := range pr.Temperature {
		temps[k] = map[string]float64{"actual": t.Actual, "target": t.Target}
	}
	pct, left, elapsed := 0.0, 0.0, 0.0
	if job.Progress.Completion != nil {
		pct = *job.Progress.Completion
	}
	if job.Progress.TimeLeft != nil {
		left = *job.Progress.TimeLeft
	}
	if job.Progress.PrintTime != nil {
		elapsed = *job.Progress.PrintTime
	}
	files := []octoFile{}
	var walk func(l []octoFile)
	walk = func(l []octoFile) {
		for _, f := range l {
			if f.Type == "folder" {
				walk(f.Children)
				continue
			}
			files = append(files, f)
		}
	}
	walk(fl.Files)
	sort.Slice(files, func(i, j int) bool { return files[i].Date > files[j].Date })
	items := []map[string]any{}
	for _, f := range files {
		est := 0.0
		if v, ok := f.Analysis["estimatedPrintTime"].(float64); ok {
			est = v
		}
		org := f.Origin
		if org == "" {
			org = "local"
		}
		items = append(items, map[string]any{"id": org + "/" + f.Path, "actions": []string{"print", "select", "delete"},
			"raw":   map[string]any{"size": f.Size, "date": f.Date, "est": est, "origin": org},
			"cells": map[string]any{"name": f.Path, "size": humanBytes(f.Size), "date": time.Unix(f.Date, 0).Format("2006-01-02 15:04")}})
	}
	tool, bed := pr.Temperature["tool0"], pr.Temperature["bed"]
	fmtT := func(t octoTemp) string {
		if t.Target > 0 {
			return fmt.Sprintf("%.0f / %.0f °C", t.Actual, t.Target)
		}
		return fmt.Sprintf("%.0f °C", t.Actual)
	}
	tiles := []map[string]any{{"label": "State", "value": state}, {"label": "Hotend", "value": fmtT(tool)}, {"label": "Bed", "value": fmtT(bed)}}
	if job.Job.File.Name != "" {
		tiles = append(tiles, map[string]any{"label": "Progress", "value": fmt.Sprintf("%.0f%%", pct)}, map[string]any{"label": "Time left", "value": humanDur(left)})
	}
	profiles := []map[string]string{}
	for _, p := range conn.Options.Profiles {
		profiles = append(profiles, map[string]string{"id": fmt.Sprint(p["id"]), "name": fmt.Sprint(p["name"])})
	}
	// 0.7.2: say what is actually going on, from OctoPrint's connection state and the power
	// switch, instead of "not connected (or busy)" for every case
	if prErr != nil {
		ls := strings.ToLower(state)
		switch {
		case psu != nil && !*psu:
			prErr = errors.New("The printer is switched off. Turn its power on, then press Connect printer.")
		case strings.Contains(ls, "error"):
			prErr = fmt.Errorf("OctoPrint lost the printer (%s). Check the USB cable, then press Connect printer.", state)
		case ls == "offline" || ls == "closed" || ls == "unknown":
			if psu != nil && *psu {
				prErr = errors.New("The printer has power, but OctoPrint is not connected to it. Press Connect printer (a printer just switched on needs a few seconds first).")
			} else {
				prErr = errors.New("OctoPrint is not connected to the printer. Press Connect printer.")
			}
		case strings.Contains(ls, "connecting") || strings.Contains(ls, "detecting"):
			prErr = errors.New("OctoPrint is connecting to the printer…")
		case strings.Contains(ls, "printing") || strings.Contains(ls, "paus") || strings.Contains(ls, "busy"):
			prErr = nil // busy with a job: the readings come back with the next poll
		}
	}
	if psu != nil {
		tiles = append(tiles, map[string]any{"label": "Printer power", "value": map[bool]string{true: "On", false: "Off"}[*psu]})
	}
	return &ConnView{Status: "connected", Version: "OctoPrint " + ver.Server, Tiles: tiles,
		Raw: map[string]any{"kind": "octoprint", "state": state, "flags": pr.State.Flags, "temps": temps, "file": job.Job.File.Name, "filePath": job.Job.File.Path,
			"progress": pct, "left": left, "elapsed": elapsed, "estimated": job.Job.Estimated, "port": conn.Current.Port, "free": fl.Free, "total": fl.Total, "webcam": camStream || camPic, "stream": camStream,
			"printerError": errStr(prErr), "psu": psu,
			"conn": map[string]any{"ports": conn.Options.Ports, "bauds": conn.Options.Bauds, "profiles": profiles, "auto": conn.Options.Auto,
				"port": firstNE(o.port, conn.Options.PortPref), "baud": firstNE(o.baud, strconv.Itoa(conn.Options.BaudPref)), "profile": firstNE(o.profile, conn.Options.ProfPref)}},
		Columns: []map[string]any{{"key": "name", "label": "File"}, {"key": "size", "label": "Size"}, {"key": "date", "label": "Uploaded"}},
		Items:   items,
		Actions: []map[string]any{{"id": "webui", "label": "Open OctoPrint"}, {"id": "pause", "label": "Pause"}, {"id": "resume", "label": "Resume"}, {"id": "cancel", "label": "Cancel print", "confirm": "Cancel the print in progress?", "danger": true},
			{"id": "preheat", "label": "Preheat", "fields": []map[string]any{{"key": "tool", "label": "Hotend (°C)", "type": "number"}, {"key": "bed", "label": "Bed (°C)", "type": "number"}}},
			{"id": "cool", "label": "Cool down"}, {"id": "home", "label": "Home axes"}, {"id": "connect", "label": "Connect printer"}, {"id": "psuOn", "label": "Printer power on"}, {"id": "psuOff", "label": "Printer power off", "confirm": "Turn the printer's power off?", "danger": true}, {"id": "disconnect", "label": "Disconnect printer"},
			{"id": "upload", "label": "Upload G-code", "fields": []map[string]any{{"key": "file", "label": ".gcode file", "type": "file"}}}},
		ItemActions: []map[string]any{{"id": "print", "label": "Print", "confirm": "Start printing this file?"}, {"id": "select", "label": "Load"},
			{"id": "delete", "label": "Delete", "confirm": "Delete this file from OctoPrint?", "danger": true}},
	}, nil
}

func firstNE(l ...string) string {
	for _, s := range l {
		if s != "" && s != "0" {
			return s
		}
	}
	return ""
}

func errStr(e error) string {
	if e == nil {
		return ""
	}
	return e.Error()
}

func humanDur(s float64) string {
	if s <= 0 {
		return "–"
	}
	d := time.Duration(s) * time.Second
	h, m := int(d.Hours()), int(d.Minutes())%60
	if h > 0 {
		return fmt.Sprintf("%d h %d min", h, m)
	}
	return fmt.Sprintf("%d min", m)
}

func (o *octo) Action(action string, items []string, args map[string]string) error {
	num := func(k string, def float64) float64 {
		if v, err := strconv.ParseFloat(args[k], 64); err == nil && v >= 0 {
			return v
		}
		return def
	}
	file := func() (string, error) {
		if len(items) != 1 || !strings.Contains(items[0], "/") {
			return "", errors.New("choose one file")
		}
		org, p, _ := strings.Cut(items[0], "/")
		if org != "local" && org != "sdcard" {
			return "", errors.New("unknown file location")
		}
		parts := strings.Split(p, "/")
		for i := range parts {
			parts[i] = url.PathEscape(parts[i])
		}
		return "/api/files/" + org + "/" + strings.Join(parts, "/"), nil
	}
	switch action {
	case "pause":
		return o.do("POST", "/api/job", map[string]any{"command": "pause", "action": "pause"}, nil)
	case "resume":
		return o.do("POST", "/api/job", map[string]any{"command": "pause", "action": "resume"}, nil)
	case "cancel":
		return o.do("POST", "/api/job", map[string]any{"command": "cancel"}, nil)
	case "start":
		return o.do("POST", "/api/job", map[string]any{"command": "start"}, nil)
	case "preheat":
		if err := o.do("POST", "/api/printer/tool", map[string]any{"command": "target", "targets": map[string]float64{"tool0": num("tool", 200)}}, nil); err != nil {
			return err
		}
		return o.do("POST", "/api/printer/bed", map[string]any{"command": "target", "target": num("bed", 60)}, nil)
	case "settemp": // args: heater tool0|bed, target
		if args["heater"] == "bed" {
			return o.do("POST", "/api/printer/bed", map[string]any{"command": "target", "target": num("target", 0)}, nil)
		}
		return o.do("POST", "/api/printer/tool", map[string]any{"command": "target", "targets": map[string]float64{"tool0": num("target", 0)}}, nil)
	case "cool":
		o.do("POST", "/api/printer/tool", map[string]any{"command": "target", "targets": map[string]float64{"tool0": 0}}, nil)
		return o.do("POST", "/api/printer/bed", map[string]any{"command": "target", "target": 0}, nil)
	case "home":
		return o.do("POST", "/api/printer/printhead", map[string]any{"command": "home", "axes": []string{"x", "y", "z"}}, nil)
	case "jog": // args: x, y, z in mm
		f := func(k string) float64 { v, _ := strconv.ParseFloat(args[k], 64); return max(-100, min(100, v)) }
		return o.do("POST", "/api/printer/printhead", map[string]any{"command": "jog", "x": f("x"), "y": f("y"), "z": f("z")}, nil)
	case "connect": // args (all optional): port, baudrate, profile, save, autoconnect; else the addon's settings
		body := map[string]any{"command": "connect"}
		port, baud, prof := firstNE(args["port"], o.port), firstNE(args["baudrate"], o.baud), firstNE(args["profile"], o.profile)
		if port != "" && port != "AUTO" {
			body["port"] = port
		}
		if n, err := strconv.Atoi(baud); err == nil && n > 0 {
			body["baudrate"] = n
		}
		if prof != "" {
			body["printerProfile"] = prof
		}
		if args["save"] == "true" {
			body["save"] = true
		}
		if v := args["autoconnect"]; v == "true" || v == "false" {
			body["autoconnect"] = v == "true"
		}
		return o.do("POST", "/api/connection", body, nil)
	case "psuOn", "psuOff", "psuToggle": // the PSU Control plugin
		cmd := map[string]string{"psuOn": "turnPSUOn", "psuOff": "turnPSUOff", "psuToggle": "togglePSU"}[action]
		err := o.do("POST", "/api/plugin/psucontrol", map[string]any{"command": cmd}, nil)
		if err != nil && strings.Contains(err.Error(), "404") {
			return errors.New("the PSU Control plugin is not installed on OctoPrint (OctoPrint › Settings › Plugin Manager)")
		}
		o.mu.Lock()
		o.psuAt = time.Time{}
		o.mu.Unlock()
		return err
	case "disconnect":
		return o.do("POST", "/api/connection", map[string]any{"command": "disconnect"}, nil)
	case "print", "select":
		p, err := file()
		if err != nil {
			return err
		}
		return o.do("POST", p, map[string]any{"command": "select", "print": action == "print"}, nil)
	case "delete":
		p, err := file()
		if err != nil {
			return err
		}
		return o.do("DELETE", p, nil, nil)
	case "upload":
		data, err := base64.StdEncoding.DecodeString(args["file"])
		if err != nil || len(data) == 0 {
			return errors.New("choose a .gcode file")
		}
		name := path.Base(strings.ReplaceAll(args["name"], "\\", "/"))
		if name == "" || name == "." || name == "/" {
			name = "upload.gcode"
		}
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		fw, _ := mw.CreateFormFile("file", name)
		fw.Write(data)
		if args["print"] == "true" {
			mw.WriteField("select", "true")
			mw.WriteField("print", "true")
		}
		mw.Close()
		r, err := http.NewRequest("POST", o.base+"/api/files/local", &b)
		if err != nil {
			return explainNetErr(err, "OctoPrint")
		}
		r.Header.Set("X-Api-Key", o.key)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		cl := *o.cl
		cl.Timeout = 5 * time.Minute
		resp, err := cl.Do(r)
		if err != nil {
			return explainNetErr(err, "OctoPrint")
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			return fmt.Errorf("OctoPrint refused the file (%d)", resp.StatusCode)
		}
		return nil
	}
	return fmt.Errorf("unknown action %q", action)
}

// Poll reports a print that finished or failed, for the addon's rules.
func (o *octo) Poll() ([]connEvent, error) {
	var job struct {
		Job struct {
			File struct {
				Name string `json:"name"`
			} `json:"file"`
		} `json:"job"`
		State string `json:"state"`
	}
	if err := o.do("GET", "/api/job", nil, &job); err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	prev := o.lastState
	o.lastState = job.State
	if job.Job.File.Name != "" {
		o.lastFile = job.Job.File.Name
	}
	ev := []connEvent{}
	printing := func(s string) bool { return strings.HasPrefix(s, "Printing") || strings.HasPrefix(s, "Paus") }
	if printing(prev) && !printing(job.State) {
		switch {
		case strings.HasPrefix(job.State, "Operational"):
			ev = append(ev, connEvent{Type: "finished", Name: o.lastFile, Detail: "Print finished"})
		case strings.HasPrefix(job.State, "Cancel"):
		default:
			ev = append(ev, connEvent{Type: "errored", Name: o.lastFile, Detail: "The print stopped: " + job.State})
		}
	}
	return ev, nil
}

// Detail: "snapshot" is the webcam picture (base64 JPEG).
func (o *octo) Detail(item, tab string) (any, error) {
	if tab != "snapshot" {
		return nil, fmt.Errorf("unknown tab %q", tab)
	}
	su, _ := o.cams()
	if su == "" {
		o.mu.Lock()
		o.snapURL, o.streamURL = "", "" // look again next time (the webcam may have been set up since)
		o.mu.Unlock()
		return nil, errors.New("OctoPrint has no webcam snapshot address (Settings › Webcam & Timelapse)")
	}
	resp, err := o.cl.Get(su)
	if err != nil {
		return nil, explainNetErr(err, "the webcam")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("the webcam answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/jpeg"
	}
	return map[string]any{"type": ct, "data": base64.StdEncoding.EncodeToString(b), "at": time.Now().Unix()}, nil
}

// safeOctoStreamCT checks that an OctoPrint webcam stream responds with an allowed image or
// MJPEG media type, preserving only the boundary parameter on multipart/x-mixed-replace.
func safeOctoStreamCT(raw string) (string, bool) {
	mt, params, err := mime.ParseMediaType(raw)
	if err != nil {
		return "", false
	}
	switch mt {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return mt, true
	case "multipart/x-mixed-replace":
		if b := params["boundary"]; b != "" {
			return mime.FormatMediaType(mt, map[string]string{"boundary": b}), true
		}
		return mt, true
	}
	return "", false
}

// Stream passes the webcam's live MJPEG stream through (0.7.0): the browser shows it in an
// <img>, as OctoPrint's own page does, but from the Pi's real address rather than 127.0.0.1.
func (o *octo) Stream(w http.ResponseWriter, r *http.Request) {
	_, su := o.cams()
	if o.camFixed != "" {
		su = o.local(o.camFixed)
	}
	if su == "" {
		fail(w, 404, "OctoPrint has no webcam stream address (Settings › Webcam & Timelapse), and none is set in the addon's settings")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", su, nil)
	if err != nil {
		fail(w, 502, explainNetErr(err, "the webcam").Error())
		return
	}
	resp, err := o.stream.Do(req)
	if err != nil {
		fail(w, 502, explainNetErr(err, "the webcam").Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		fail(w, 502, fmt.Sprintf("the webcam answered %d at %s", resp.StatusCode, su))
		return
	}
	ct, ok := safeOctoStreamCT(resp.Header.Get("Content-Type"))
	if !ok {
		fail(w, 502, "the webcam returned an unsupported content type")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// icon: the OctoPrint server's own icon, for the addon's tab and shortcut (0.7.2). It comes
// from the person's own OctoPrint, so it always matches what they run.
func (o *octo) icon() ([]byte, string, error) {
	o.iconMu.Lock()
	defer o.iconMu.Unlock()
	if o.iconB != nil || time.Since(o.iconAt) < 10*time.Minute {
		if o.iconB == nil {
			return nil, "", errors.New("no icon")
		}
		return o.iconB, o.iconCT, nil
	}
	o.iconAt = time.Now()
	for _, p := range []string{"/static/img/tentacle-32x32.png", "/static/img/tentacle-20x20@2x.png", "/static/img/apple-touch-icon.png", "/static/img/tentacle-20x20.png", "/favicon.ico"} {
		r, err := http.NewRequest("GET", o.base+p, nil)
		if err != nil {
			return nil, "", err
		}
		resp, err := o.cl.Do(r)
		if err != nil {
			return nil, "", err
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		resp.Body.Close()
		ct := resp.Header.Get("Content-Type")
		if resp.StatusCode == 200 && len(b) > 0 && strings.HasPrefix(ct, "image/") {
			o.iconB, o.iconCT = b, ct
			return b, ct, nil
		}
	}
	return nil, "", errors.New("no icon")
}
