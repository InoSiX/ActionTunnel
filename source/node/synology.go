package main

// Synology DSM connector, through the DSM Web API (entry.cgi). Needs a DSM account in
// the administrators group for system information, volumes and power.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

type synoConn struct {
	base, user, pass, otp string
	cl                    *http.Client
	sid, did              string // session; trusted-device token after a 2-step sign-in
	needOTP               bool   // 1.0: DSM asked for a 2-step code: none is tried until one is given
	remember              bool   // keep DSM's trusted-device token on this device (addon-trust.json)
	mu                    sync.Mutex
	volState              map[string]string
}

func newSyno(s map[string]string) *synoConn {
	c := &synoConn{base: normalizeURL(s["url"]), user: s["user"], pass: s["pass"], otp: s["otp"],
		cl: &http.Client{Timeout: 20 * time.Second, Transport: connTransport(s)}}
	// 1.0: a code saved in the settings by an older version is used once, and remembered
	c.remember = c.otp != ""
	c.did = trustGet(c.base).Dids[c.user]
	return c
}

// errNeedOTP: DSM wants a current 2-step verification code; the addon page asks for one.
var errNeedOTP = errors.New("DSM asks for a 2-step verification code for this account: enter the code from the authenticator app on the addon page")

var synoErrs = map[int]string{400: "DSM refused the user name or password", 401: "this DSM account is disabled", 402: "permission denied for this DSM account",
	403: errNeedOTP.Error(),
	404: "the 2-step verification code is wrong or has expired: enter the code the app shows now", 105: "this DSM account is not allowed to do that (it must be in the administrators group)", 119: "session expired"}

func (s *synoConn) raw(api, method string, ver int, args url.Values) (json.RawMessage, int, error) {
	f := url.Values{"api": {api}, "method": {method}, "version": {fmt.Sprint(ver)}}
	for k, v := range args {
		f[k] = v
	}
	if s.sid != "" {
		f.Set("_sid", s.sid)
	}
	resp, err := s.cl.PostForm(s.base+"/webapi/entry.cgi", f)
	if err != nil {
		return nil, 0, explainNetErr(err, "the Synology NAS")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var o struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
		Error   struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &o) != nil {
		return nil, 0, fmt.Errorf("the address does not answer like DSM (HTTP %d); use the DSM address, for example https://192.168.1.10:5001", resp.StatusCode)
	}
	if !o.Success {
		return nil, o.Error.Code, nil
	}
	return o.Data, 0, nil
}

// login signs in. 1.0: with a code given at connect time (dsmCode), or DSM's trusted-device
// token from an earlier code with "Remember"; once DSM asks for a code, it is not asked again
// until one is given, so the addon does not keep knocking (DSM blocks addresses that do).
func (s *synoConn) login() error {
	a := url.Values{"account": {s.user}, "passwd": {s.pass}, "session": {"ActionTunnel"}, "format": {"sid"}}
	withDid := false
	switch {
	case s.otp != "":
		a.Set("otp_code", s.otp)
		if s.remember {
			a.Set("enable_device_token", "yes")
			a.Set("device_name", "Action Tunnel")
		}
	case s.did != "":
		a.Set("device_id", s.did)
		a.Set("device_name", "Action Tunnel")
		withDid = true
	case s.needOTP:
		return errNeedOTP
	}
	s.sid = ""
	usedOTP := s.otp != ""
	s.otp = "" // a code works once
	d, code, err := s.raw("SYNO.API.Auth", "login", 6, a)
	if err != nil {
		return err
	}
	if code == 403 || code == 404 || (code == 406 && usedOTP) {
		if withDid { // DSM no longer trusts this device (removed in DSM, or the token expired)
			s.did = ""
			trustEdit(s.base, func(r *addonTrustRec) { delete(r.Dids, s.user) })
		}
		s.needOTP = true
		if code == 403 {
			return errNeedOTP
		}
	}
	if code != 0 {
		if m, ok := synoErrs[code]; ok {
			return errors.New(m)
		}
		return fmt.Errorf("DSM sign-in failed (code %d)", code)
	}
	var o struct {
		Sid string `json:"sid"`
		Did string `json:"did"`
	}
	json.Unmarshal(d, &o)
	s.sid = o.Sid
	s.needOTP = false
	if o.Did != "" && s.remember {
		s.did = o.Did
		trustEdit(s.base, func(r *addonTrustRec) {
			if r.Dids == nil {
				r.Dids = map[string]string{}
			}
			r.Dids[s.user] = o.Did
		})
	}
	return nil
}

// call signs in when needed and once more when the session has expired.
func (s *synoConn) call(api, method string, ver int, args url.Values, v any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for try := 0; try < 2; try++ {
		if s.sid == "" {
			if err := s.login(); err != nil {
				return err
			}
		}
		d, code, err := s.raw(api, method, ver, args)
		if err != nil {
			return err
		}
		if code == 119 || code == 106 || code == 107 {
			s.sid = ""
			continue
		}
		if code != 0 {
			if m, ok := synoErrs[code]; ok {
				return errors.New(m)
			}
			return fmt.Errorf("DSM refused %s (code %d)", api, code)
		}
		if v != nil {
			return json.Unmarshal(d, v)
		}
		return nil
	}
	return errors.New("DSM keeps ending the session")
}

type synoVol struct {
	ID     string `json:"id"`
	Path   string `json:"vol_path"`
	Pool   string `json:"pool_path"`
	Desc   string `json:"desc"`
	Status string `json:"status"`
	FS     string `json:"fs_type"`
	Size   struct {
		Total string `json:"total"`
		Used  string `json:"used"`
	} `json:"size"`
}
type synoDisk struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Model  string `json:"model"`
	Temp   int    `json:"temp"`
	Status string `json:"status"`
	Smart  string `json:"smart_status"`
	Size   string `json:"size_total"`
}
type synoPool struct {
	ID    string   `json:"id"`
	Path  string   `json:"pool_path"`
	Disks []string `json:"disks"`
	Raid  string   `json:"device_type"`
}

func atoi64(s string) int64 { var n int64; fmt.Sscan(s, &n); return n }

func (s *synoConn) storageAll() ([]synoVol, []synoDisk, []synoPool, error) {
	var st struct {
		Volumes []synoVol  `json:"volumes"`
		Disks   []synoDisk `json:"disks"`
		Pools   []synoPool `json:"storagePools"`
	}
	err := s.call("SYNO.Storage.CGI.Storage", "load_info", 1, nil, &st)
	return st.Volumes, st.Disks, st.Pools, err
}

func (s *synoConn) storage() ([]synoVol, []synoDisk, error) {
	v, d, _, err := s.storageAll()
	return v, d, err
}

// volDisks: the drives that hold a volume (through its storage pool). With no pool
// information and a single volume, every drive.
func volDisks(v synoVol, vols []synoVol, disks []synoDisk, pools []synoPool) []synoDisk {
	var ids []string
	for _, p := range pools {
		if p.ID != "" && (p.ID == v.Pool || p.Path == v.Pool) {
			ids = p.Disks
		}
	}
	if ids == nil {
		if len(vols) == 1 {
			return disks
		}
		return nil
	}
	out := []synoDisk{}
	for _, d := range disks {
		for _, id := range ids {
			if d.ID == id {
				out = append(out, d)
			}
		}
	}
	return out
}

// synoSlice: one row of DSM's Resource Monitor › Services (per package CPU, memory, disk).
type synoSlice struct {
	Name  string  `json:"name"`
	I18n  string  `json:"name_i18n"`
	Unit  string  `json:"unit_name"`
	CPU   float64 `json:"cpu_utilization"`
	Mem   int64   `json:"memory"`
	Read  int64   `json:"byte_read_per_sec"`
	Write int64   `json:"byte_write_per_sec"`
}

// pkgSlice finds a package's row: DSM 7 runs a package as pkgctl-<id>.service.
func pkgSlice(sl []synoSlice, id, name string) *synoSlice {
	for i, x := range sl {
		u := strings.TrimSuffix(x.Unit, ".service")
		if strings.EqualFold(u, "pkgctl-"+id) || strings.EqualFold(x.Name, "pkgctl-"+id) || strings.EqualFold(x.Name, id) || (name != "" && strings.EqualFold(x.I18n, name)) {
			return &sl[i]
		}
	}
	return nil
}

func (s *synoConn) View() (*ConnView, error) {
	var info struct {
		Model    string `json:"model"`
		Firmware string `json:"firmware_ver"`
		Uptime   string `json:"up_time"`
		Temp     int    `json:"sys_temp"`
		RAM      int64  `json:"ram_size"`
	}
	if err := s.call("SYNO.Core.System", "info", 1, nil, &info); err != nil {
		if errors.Is(err, errNeedOTP) || err.Error() == errNeedOTP.Error() {
			return &ConnView{Status: "otp", Error: "DSM asks for a 2-step verification code for " + s.user + "."}, nil
		}
		return nil, err
	}
	var util struct {
		CPU struct {
			User   int `json:"user_load"`
			System int `json:"system_load"`
		} `json:"cpu"`
		Mem struct {
			Real int `json:"real_usage"`
		} `json:"memory"`
		Net []struct {
			Device string `json:"device"`
			RX     int64  `json:"rx"`
			TX     int64  `json:"tx"`
		} `json:"network"`
	}
	s.call("SYNO.Core.System.Utilization", "get", 1, nil, &util)
	var rx, tx int64
	for _, n := range util.Net {
		if n.Device == "total" {
			rx, tx = n.RX, n.TX
		}
	}
	vols, disks, pools, _ := s.storageAll()
	var pk struct {
		Packages []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Version    string `json:"version"`
			Additional struct {
				Status string `json:"status"`
			} `json:"additional"`
		} `json:"packages"`
	}
	s.call("SYNO.Core.Package", "list", 2, url.Values{"additional": {`["status"]`}}, &pk)
	sort.Slice(pk.Packages, func(i, j int) bool {
		return strings.ToLower(pk.Packages[i].Name) < strings.ToLower(pk.Packages[j].Name)
	})
	// 1.0: CPU, memory and disk per package, as DSM's Resource Monitor › Services shows them
	var pg struct {
		Slices []synoSlice `json:"slices"`
	}
	if s.call("SYNO.Core.System.ProcessGroup", "list", 1, url.Values{"node": {"xnode-3697"}, "interval": {"1"}}, &pg) != nil {
		s.call("SYNO.Core.System.ProcessGroup", "list", 1, nil, &pg)
	}

	// 1.0: volumes and drives are boxes above the table (Raw.volumes), not table rows
	rawVols := []map[string]any{}
	healthy := 0
	for _, d := range disks {
		if d.Status == "normal" || d.Status == "" {
			healthy++
		}
	}
	for _, v := range vols {
		tot, used := atoi64(v.Size.Total), atoi64(v.Size.Used)
		hot := 0
		dl := []map[string]any{}
		for _, d := range volDisks(v, vols, disks, pools) {
			if d.Temp > hot {
				hot = d.Temp
			}
			dl = append(dl, map[string]any{"name": d.Name, "model": strings.TrimSpace(d.Model), "temp": d.Temp, "status": d.Status, "smart": d.Smart, "size": atoi64(d.Size)})
		}
		name := strings.TrimPrefix(v.Path, "/")
		if v.Desc != "" {
			name += " · " + v.Desc
		}
		rawVols = append(rawVols, map[string]any{"id": v.ID, "path": v.Path, "name": "Volume " + strings.TrimPrefix(strings.TrimPrefix(v.Path, "/"), "volume"), "label": name,
			"status": v.Status, "fs": v.FS, "total": tot, "used": used, "temp": hot, "disks": dl})
	}
	items := []map[string]any{}
	hasRes := len(pg.Slices) > 0
	for _, p := range pk.Packages {
		st := p.Additional.Status
		acts := []string{"pkgStop"}
		if st != "running" {
			acts = []string{"pkgStart"}
		}
		cells := map[string]any{"name": p.Name, "state": cap1(st), "version": p.Version, "cpu": "", "mem": "", "disk": ""}
		if sl := pkgSlice(pg.Slices, p.ID, p.Name); sl != nil && st == "running" {
			cells["cpu"] = fmt.Sprintf("%.1f%%", sl.CPU/10) // DSM reports tenths of a percent
			cells["mem"] = humanBytes(sl.Mem * 1024)        // and memory in KB
			if sl.Read+sl.Write > 0 {
				cells["disk"] = "↓ " + humanBytes(sl.Read) + "/s ↑ " + humanBytes(sl.Write) + "/s"
			} else {
				cells["disk"] = "idle"
			}
		}
		items = append(items, map[string]any{"id": "pkg:" + p.ID, "state": st, "actions": acts, "cells": cells})
	}
	cols := []map[string]any{{"key": "name", "label": "App"}, {"key": "state", "label": "State"}}
	if hasRes {
		cols = append(cols, map[string]any{"key": "cpu", "label": "CPU"}, map[string]any{"key": "mem", "label": "RAM"}, map[string]any{"key": "disk", "label": "Disk", "title": "Read and write per second. DSM does not count network traffic per app."})
	}
	cols = append(cols, map[string]any{"key": "version", "label": "Version"})
	drives := fmt.Sprintf("%d", len(disks))
	if len(disks) > 0 {
		if healthy == len(disks) {
			drives += " · all healthy"
		} else {
			drives += fmt.Sprintf(" · %d need attention", len(disks)-healthy)
		}
	}
	mem := fmt.Sprintf("%d%%", util.Mem.Real)
	if info.RAM > 0 {
		mem += fmt.Sprintf(" of %d GB", (info.RAM+512)/1024)
	}
	return &ConnView{Status: "connected", Version: info.Model + " · " + info.Firmware,
		Tiles: []map[string]any{{"label": "CPU", "value": fmt.Sprintf("%d%%", util.CPU.User+util.CPU.System)}, {"label": "Memory", "value": mem},
			{"label": "Temperature", "value": fmt.Sprintf("%d °C", info.Temp)}, {"label": "Network", "value": "↓ " + humanBytes(rx) + "/s ↑ " + humanBytes(tx) + "/s"},
			{"label": "Up for", "value": info.Uptime}, {"label": "Drives", "value": drives}, {"label": "Apps running", "value": runningCount(items)}},
		Columns: cols,
		Items:   items,
		Raw:     map[string]any{"volumes": rawVols, "remembered": s.didKnown(), "user": s.user},
		Actions: []map[string]any{{"id": "webui", "label": "Open DSM"}, {"id": "sleep", "label": "Sleep"}, {"id": "reboot", "label": "Restart the NAS", "confirm": "Restart the Synology NAS now?", "danger": true},
			{"id": "shutdown", "label": "Shut down the NAS", "confirm": "Shut the Synology NAS down? It can be started again with Wake-on-LAN if that is enabled in DSM.", "danger": true}},
		ItemActions: []map[string]any{{"id": "pkgStart", "label": "Start"}, {"id": "pkgStop", "label": "Stop", "confirm": "Stop this package?"}},
	}, nil
}

func runningCount(items []map[string]any) string {
	n := 0
	for _, it := range items {
		if it["state"] == "running" {
			n++
		}
	}
	return fmt.Sprintf("%d of %d", n, len(items))
}

func (s *synoConn) didKnown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.did != ""
}

func cap1(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (s *synoConn) Action(action string, items []string, args map[string]string) error {
	switch action {
	case "reboot", "shutdown":
		return s.call("SYNO.Core.System", action, 1, nil, nil)
	case "dsmCode": // 1.0: the 2-step code, asked when DSM wants one
		code := strings.TrimSpace(args["code"])
		if code == "" {
			return errors.New("enter the code from the authenticator app")
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.otp, s.remember, s.needOTP = code, args["remember"] == "1", false
		return s.login()
	case "dsmForget":
		s.mu.Lock()
		s.did, s.remember = "", false
		s.mu.Unlock()
		return trustEdit(s.base, func(r *addonTrustRec) { delete(r.Dids, s.user) })
	case "hibernate": // drives sleep after this many idle minutes (0 = never)
		return s.setHibernation(atoi64(args["minutes"]))
	case "pkgStart", "pkgStop":
		m := map[string]string{"pkgStart": "start", "pkgStop": "stop"}[action]
		for _, it := range items {
			id, ok := strings.CutPrefix(it, "pkg:")
			if !ok {
				continue
			}
			if err := s.call("SYNO.Core.Package.Control", m, 1, url.Values{"id": {id}}, nil); err != nil {
				return err
			}
		}
		return nil
	}
	return errors.New("unknown action")
}

// ---------- 1.0: drive sleep and the file tree of a volume ----------

// hibernation: DSM's Hardware & Power › HDD Hibernation settings, as DSM sends them.
func (s *synoConn) hibernation() (map[string]any, error) {
	var h map[string]any
	err := s.call("SYNO.Core.Hardware.Hibernation", "get", 1, nil, &h)
	return h, err
}

// setHibernation changes only the idle time of the internal drives: the other settings go
// back to DSM as they came.
func (s *synoConn) setHibernation(min int64) error {
	if min < 0 || min > 360 {
		return errors.New("choose between 0 (never) and 360 minutes")
	}
	h, err := s.hibernation()
	if err != nil {
		return err
	}
	f := url.Values{}
	for k, v := range h {
		b, _ := json.Marshal(v)
		f.Set(k, strings.Trim(string(b), `"`))
	}
	f.Set("internal_hd_idletime", fmt.Sprint(min))
	return s.call("SYNO.Core.Hardware.Hibernation", "set", 1, f, nil)
}

type synoFile struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	IsDir      bool   `json:"isdir"`
	Additional struct {
		RealPath string `json:"real_path"`
		Size     int64  `json:"size"`
		Time     struct {
			Mtime int64 `json:"mtime"`
		} `json:"time"`
	} `json:"additional"`
}

// Detail: item "tree" lists a volume's shared folders (tab "vol:/volume1") or a folder
// (tab "dir:/share/sub"); item "hibernation" the drive sleep settings.
func (s *synoConn) Detail(item, tab string) (any, error) {
	switch item {
	case "hibernation":
		h, err := s.hibernation()
		if err != nil {
			return nil, err
		}
		return map[string]any{"minutes": h["internal_hd_idletime"]}, nil
	case "tree":
		if vp, ok := strings.CutPrefix(tab, "vol:"); ok {
			var o struct {
				Shares []synoFile `json:"shares"`
			}
			if err := s.call("SYNO.FileStation.List", "list_share", 2, url.Values{"additional": {`["real_path","size","time"]`}, "limit": {"1000"}, "sort_by": {"name"}}, &o); err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for _, f := range o.Shares {
				rp := f.Additional.RealPath
				if vp != "" && rp != "" && rp != vp && !strings.HasPrefix(rp, vp+"/") {
					continue
				}
				out = append(out, map[string]any{"name": f.Name, "path": f.Path, "dir": true})
			}
			return map[string]any{"items": out}, nil
		}
		if dp, ok := strings.CutPrefix(tab, "dir:"); ok && strings.HasPrefix(dp, "/") && !strings.Contains(dp, "/../") && !strings.HasSuffix(dp, "/..") {
			var o struct {
				Total int        `json:"total"`
				Files []synoFile `json:"files"`
			}
			if err := s.call("SYNO.FileStation.List", "list", 2, url.Values{"folder_path": {dp}, "additional": {`["size","time"]`}, "limit": {"1000"}, "sort_by": {"name"}}, &o); err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for _, d := range []bool{true, false} { // folders first
				for _, f := range o.Files {
					if f.IsDir == d {
						out = append(out, map[string]any{"name": f.Name, "path": f.Path, "dir": f.IsDir, "size": f.Additional.Size, "mtime": f.Additional.Time.Mtime})
					}
				}
			}
			return map[string]any{"items": out, "total": o.Total}, nil
		}
	}
	return nil, errors.New("unknown detail")
}

// Poll reports a volume or drive leaving the normal state, and the free space left.
func (s *synoConn) Poll() ([]connEvent, error) {
	vols, disks, err := s.storage()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	first := s.volState == nil
	if first {
		s.volState = map[string]string{}
	}
	ev := []connEvent{}
	var free int64 = -1
	for _, v := range vols {
		k := "vol:" + v.ID
		if !first && v.Status != s.volState[k] && v.Status != "normal" {
			ev = append(ev, connEvent{Type: "errored", Name: "Volume " + strings.TrimPrefix(v.Path, "/"), Detail: v.Status})
		}
		s.volState[k] = v.Status
		f := atoi64(v.Size.Total) - atoi64(v.Size.Used)
		if free < 0 || f < free {
			free = f
		}
	}
	for _, d := range disks {
		k := "disk:" + d.ID
		if !first && d.Status != s.volState[k] && d.Status != "normal" {
			ev = append(ev, connEvent{Type: "errored", Name: "Drive " + d.Name, Detail: d.Status})
		}
		s.volState[k] = d.Status
	}
	if free >= 0 {
		ev = append(ev, connEvent{Type: "space", Detail: fmt.Sprint(free)})
	}
	return ev, nil
}

// synoShareInfo describes a DSM shared folder returned by SYNO.Core.Share list.
type synoShareInfo struct {
	Name    string `json:"name"`
	VolPath string `json:"vol_path"`
}

func (s *synoConn) ListShares() ([]synoShareInfo, error) {
	var out struct {
		Shares []synoShareInfo `json:"shares"`
	}
	err := s.call("SYNO.Core.Share", "list", 1, url.Values{
		"share_type": {"all"},
		"additional": {`["vol_path"]`},
	}, &out)
	return out.Shares, err
}

// resolveShareName finds the DSM shared folder name owning folderPath (e.g.
// "/volume2/SLOT_2" or "/volume2/SLOT_2/sub" -> "SLOT_2").
func (s *synoConn) resolveShareName(folderPath, fallback string) string {
	clean := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(folderPath), "\\", "/"), "/")
	if shares, err := s.ListShares(); err == nil {
		for _, sh := range shares {
			full := strings.TrimRight(sh.VolPath, "/") + "/" + sh.Name
			if clean == full || strings.HasPrefix(clean, full+"/") {
				return sh.Name
			}
		}
	}
	// Fallback: second path segment of /volumeX/<ShareName>/...
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	if len(parts) >= 2 && strings.HasPrefix(parts[0], "volume") && parts[1] != "" {
		return parts[1]
	}
	return fallback
}

// GrantSharePermission grants a DSM system internal user (e.g. "ActionTunnel")
// Read/Write access on the shared folder owning folderPath via SYNO.Core.Share.Permission.
func (s *synoConn) GrantSharePermission(folderPath, shareName, account string) error {
	if account == "" {
		account = "ActionTunnel"
	}
	target := s.resolveShareName(folderPath, shareName)
	if target == "" {
		return errors.New("could not determine which DSM shared folder owns that path")
	}
	permJSON, _ := json.Marshal([]map[string]any{{
		"name":        account,
		"is_readonly": false,
		"is_writable": true,
		"is_deny":     false,
	}})
	return s.call("SYNO.Core.Share.Permission", "set", 1, url.Values{
		"name":            {target},
		"user_group_type": {"system"},
		"permissions":     {string(permJSON)},
	}, nil)
}

// CreateShare creates a top-level DSM shared folder on volPath (e.g. "/volume5")
// via SYNO.Core.Share and grants Read/Write permission to account ("ActionTunnel").
func (s *synoConn) CreateShare(name, volPath, desc, account string) error {
	name = strings.TrimSpace(name)
	volPath = strings.TrimRight(strings.TrimSpace(volPath), "/")
	if name == "" || volPath == "" {
		return errors.New("share name and volume path are required")
	}
	shareInfo, _ := json.Marshal(map[string]any{
		"name":                   name,
		"vol_path":               volPath,
		"desc":                   desc,
		"enable_recycle_bin":     true,
		"recycle_bin_admin_only": true,
	})
	if err := s.call("SYNO.Core.Share", "create", 1, url.Values{
		"name":      {name},
		"shareinfo": {string(shareInfo)},
	}, nil); err != nil {
		return err
	}
	return s.GrantSharePermission(volPath+"/"+name, name, account)
}
