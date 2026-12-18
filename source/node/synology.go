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
	mu                    sync.Mutex
	volState              map[string]string
}

func newSyno(s map[string]string) *synoConn {
	return &synoConn{base: normalizeURL(s["url"]), user: s["user"], pass: s["pass"], otp: s["otp"],
		cl: &http.Client{Timeout: 20 * time.Second, Transport: connTransport(s)}}
}

var synoErrs = map[int]string{400: "DSM refused the user name or password", 401: "this DSM account is disabled", 402: "permission denied for this DSM account",
	403: "this DSM account uses 2-step verification: enter a current code in the connector settings, or use a dedicated account without it",
	404: "the 2-step verification code is wrong", 105: "this DSM account is not allowed to do that (it must be in the administrators group)", 119: "session expired"}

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

func (s *synoConn) login() error {
	a := url.Values{"account": {s.user}, "passwd": {s.pass}, "session": {"ActionTunnel"}, "format": {"sid"}}
	if s.did != "" {
		a.Set("device_id", s.did)
	} else if s.otp != "" {
		a.Set("otp_code", s.otp)
		a.Set("enable_device_token", "yes")
		a.Set("device_name", "Action Tunnel")
	}
	s.sid = ""
	d, code, err := s.raw("SYNO.API.Auth", "login", 6, a)
	if err != nil {
		return err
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
	if o.Did != "" {
		s.did = o.Did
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
	Desc   string `json:"desc"`
	Status string `json:"status"`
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
}

func atoi64(s string) int64 { var n int64; fmt.Sscan(s, &n); return n }

func (s *synoConn) storage() ([]synoVol, []synoDisk, error) {
	var st struct {
		Volumes []synoVol  `json:"volumes"`
		Disks   []synoDisk `json:"disks"`
	}
	err := s.call("SYNO.Storage.CGI.Storage", "load_info", 1, nil, &st)
	return st.Volumes, st.Disks, err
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
	vols, disks, _ := s.storage()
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

	items := []map[string]any{}
	for _, v := range vols {
		tot, used := atoi64(v.Size.Total), atoi64(v.Size.Used)
		pct := 0.0
		if tot > 0 {
			pct = float64(used) / float64(tot)
		}
		name := strings.TrimPrefix(v.Path, "/")
		items = append(items, map[string]any{"id": "vol:" + v.ID, "state": v.Status, "actions": []string{},
			"cells": map[string]any{"name": "Volume " + name, "kind": "Volume", "state": cap1(v.Status), "detail": humanBytes(tot-used) + " free of " + humanBytes(tot),
				"usage": fmt.Sprintf("%.0f%%", pct*100), "usageValue": pct}})
	}
	for _, d := range disks {
		items = append(items, map[string]any{"id": "disk:" + d.ID, "state": d.Status, "actions": []string{},
			"cells": map[string]any{"name": d.Name + " · " + strings.TrimSpace(d.Model), "kind": "Drive", "state": cap1(d.Status), "detail": fmt.Sprintf("%d °C · SMART %s", d.Temp, d.Smart)}})
	}
	for _, p := range pk.Packages {
		st := p.Additional.Status
		acts := []string{"pkgStop"}
		if st != "running" {
			acts = []string{"pkgStart"}
		}
		items = append(items, map[string]any{"id": "pkg:" + p.ID, "state": st, "actions": acts,
			"cells": map[string]any{"name": p.Name, "kind": "Package", "state": cap1(st), "detail": p.Version}})
	}
	return &ConnView{Status: "connected", Version: info.Model + " · " + info.Firmware,
		Tiles: []map[string]any{{"label": "CPU", "value": fmt.Sprintf("%d%%", util.CPU.User+util.CPU.System)}, {"label": "Memory", "value": fmt.Sprintf("%d%%", util.Mem.Real)},
			{"label": "Temperature", "value": fmt.Sprintf("%d °C", info.Temp)}, {"label": "Network", "value": "↓ " + humanBytes(rx) + "/s ↑ " + humanBytes(tx) + "/s"},
			{"label": "Up for", "value": info.Uptime}, {"label": "Volumes", "value": len(vols)}},
		Columns: []map[string]any{{"key": "name", "label": "Name"}, {"key": "kind", "label": "Kind"}, {"key": "state", "label": "State"},
			{"key": "usage", "label": "Used", "bar": "usageValue"}, {"key": "detail", "label": "Detail"}},
		Items: items,
		Actions: []map[string]any{{"id": "webui", "label": "Open DSM"}, {"id": "reboot", "label": "Restart the NAS", "confirm": "Restart the Synology NAS now?", "danger": true},
			{"id": "shutdown", "label": "Shut down the NAS", "confirm": "Shut the Synology NAS down? It can be started again with Wake-on-LAN if that is enabled in DSM.", "danger": true}},
		ItemActions: []map[string]any{{"id": "pkgStart", "label": "Start"}, {"id": "pkgStop", "label": "Stop", "confirm": "Stop this package?"}},
	}, nil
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
		"name":               name,
		"vol_path":           volPath,
		"desc":               desc,
		"enable_recycle_bin": true,
		"recycle_bin_admin_only": true,
	})
	if err := s.call("SYNO.Core.Share", "create", 1, url.Values{
		"name":       {name},
		"shareinfo":  {string(shareInfo)},
	}, nil); err != nil {
		return err
	}
	return s.GrantSharePermission(volPath+"/"+name, name, account)
}
