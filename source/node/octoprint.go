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
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	mu        sync.Mutex
	lastState string
	lastFile  string
	snapURL   string
}

func newOcto(s map[string]string) *octo {
	return &octo{base: normalizeURL(s["url"]), key: strings.TrimSpace(s["apikey"]), cl: &http.Client{Timeout: 10 * time.Second, Transport: connTransport(s)}}
}

func (o *octo) do(method, p string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	r, _ := http.NewRequest(method, o.base+p, rd)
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
	o.mu.Lock()
	if o.snapURL == "" {
		var st struct {
			Webcam struct {
				Snapshot string `json:"snapshotUrl"`
				Stream   string `json:"streamUrl"`
				Enabled  bool   `json:"webcamEnabled"`
			} `json:"webcam"`
		}
		if o.do("GET", "/api/settings", nil, &st) == nil && st.Webcam.Snapshot != "" {
			o.snapURL = st.Webcam.Snapshot
		}
	}
	o.mu.Unlock()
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
	o.mu.Lock()
	snap := o.snapURL != ""
	o.mu.Unlock()
	return &ConnView{Status: "connected", Version: "OctoPrint " + ver.Server, Tiles: tiles,
		Raw: map[string]any{"kind": "octoprint", "state": state, "flags": pr.State.Flags, "temps": temps, "file": job.Job.File.Name, "filePath": job.Job.File.Path,
			"progress": pct, "left": left, "elapsed": elapsed, "estimated": job.Job.Estimated, "port": conn.Current.Port, "free": fl.Free, "total": fl.Total, "webcam": snap,
			"printerError": errStr(prErr)},
		Columns: []map[string]any{{"key": "name", "label": "File"}, {"key": "size", "label": "Size"}, {"key": "date", "label": "Uploaded"}},
		Items:   items,
		Actions: []map[string]any{{"id": "pause", "label": "Pause"}, {"id": "resume", "label": "Resume"}, {"id": "cancel", "label": "Cancel print", "confirm": "Cancel the print in progress?", "danger": true},
			{"id": "preheat", "label": "Preheat", "fields": []map[string]any{{"key": "tool", "label": "Hotend (°C)", "type": "number"}, {"key": "bed", "label": "Bed (°C)", "type": "number"}}},
			{"id": "cool", "label": "Cool down"}, {"id": "home", "label": "Home axes"}, {"id": "connect", "label": "Connect printer"}, {"id": "disconnect", "label": "Disconnect printer"},
			{"id": "upload", "label": "Upload G-code", "fields": []map[string]any{{"key": "file", "label": ".gcode file", "type": "file"}}}},
		ItemActions: []map[string]any{{"id": "print", "label": "Print", "confirm": "Start printing this file?"}, {"id": "select", "label": "Load"},
			{"id": "delete", "label": "Delete", "confirm": "Delete this file from OctoPrint?", "danger": true}},
	}, nil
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
	case "connect":
		return o.do("POST", "/api/connection", map[string]any{"command": "connect"}, nil)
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
		r, _ := http.NewRequest("POST", o.base+"/api/files/local", &b)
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
	o.mu.Lock()
	su := o.snapURL
	o.mu.Unlock()
	if su == "" {
		return nil, errors.New("OctoPrint has no webcam snapshot address (Settings › Webcam & Timelapse)")
	}
	if strings.HasPrefix(su, "/") {
		su = o.base + su
	}
	// "http://127.0.0.1:8080/?action=snapshot" is the webcam seen from the Pi itself:
	// from here it is on the Pi's address
	if u, err := url.Parse(su); err == nil {
		if h := u.Hostname(); h == "127.0.0.1" || h == "localhost" {
			if b, err := url.Parse(o.base); err == nil && b.Hostname() != "127.0.0.1" && b.Hostname() != "localhost" {
				if u.Port() != "" {
					u.Host = b.Hostname() + ":" + u.Port()
				} else {
					u.Host = b.Hostname()
				}
				su = u.String()
			}
		}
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
