package main

// ---------- ASUS router addon: settings and port forwarding backups (0.9.2) ----------
//
// The device that hosts the ASUS router addon keeps, as a fallback:
//   - up to 10 dated copies of the router's own settings file (the Settings_<model>.CFG the
//     router's Administration › Restore/Save/Upload Setting page saves). A copy is taken when
//     the port forwarding list changes, once a week, before a restore, and with "Back up now".
//   - a dated copy of the port forwarding list (WAN › Virtual Server) every time it changes,
//     whoever changed it (Action Tunnel or someone on the router's page); the newest 30 stay.
// Both can be put back from the addon's Backups window. The files live in
// <data folder>/router-backups/<router address>/ and only on that device.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	asusCfgKeep    = 10
	asusPortsKeep  = 30
	asusPortsEvery = time.Minute
	asusCfgEvery   = 7 * 24 * time.Hour
)

var asusBackupName = regexp.MustCompile(`^[0-9A-Za-z_.-]+$`)

// asusBackupState: when the backups were last looked at (kept on the connection).
type asusBackupState struct {
	portsAt time.Time
	busy    bool
}

// asusVtsDecode turns the list as appGet sends it (< and > as &#60 / &#62, with or without
// ';') into the form the router's page writes. Only these are decoded: a full HTML decode
// reads "&#62443" as one character and eats the port digits.
var asusVtsDecoder = strings.NewReplacer("&#60;", "<", "&#62;", ">", "&#60", "<", "&#62", ">", "&lt;", "<", "&gt;", ">")

func asusVtsDecode(s string) string { return strings.TrimSpace(asusVtsDecoder.Replace(s)) }

// asusVtsSane: every rule has a name, an outside port, an address and (if set) an inside
// port and protocol that look like the router's own. A list that does not is never written.
func asusVtsSane(list string) error {
	if list == "" {
		return nil
	}
	if !strings.HasPrefix(list, "<") {
		return errors.New("the list does not start with a rule")
	}
	port := regexp.MustCompile(`^[0-9]+([:,][0-9]+)*$`)
	for i, e := range strings.Split(list[1:], "<") {
		f := strings.Split(e, ">")
		if len(f) < 5 || len(f) > 7 {
			return fmt.Errorf("rule %d has %d fields", i+1, len(f))
		}
		if !port.MatchString(strings.TrimSpace(f[1])) {
			return fmt.Errorf("rule %d (%s): outside port %q is not a port", i+1, f[0], f[1])
		}
		if strings.TrimSpace(f[2]) == "" {
			return fmt.Errorf("rule %d (%s) has no address", i+1, f[0])
		}
		if in := strings.TrimSpace(f[3]); in != "" && !port.MatchString(in) {
			return fmt.Errorf("rule %d (%s): inside port %q is not a port", i+1, f[0], f[3])
		}
		switch strings.ToUpper(strings.TrimSpace(f[4])) {
		case "TCP", "UDP", "BOTH", "OTHER", "":
		default:
			return fmt.Errorf("rule %d (%s): protocol %q", i+1, f[0], f[4])
		}
	}
	return nil
}

func asusVtsRows(list string) [][]string {
	out := [][]string{}
	if list == "" {
		return out
	}
	for _, e := range strings.Split(strings.TrimPrefix(list, "<"), "<") {
		out = append(out, strings.Split(e, ">"))
	}
	return out
}

// backupDir: where this router's copies are kept on this device.
func (r *asusConn) backupDir(kind string) string {
	host := r.base
	if u, err := url.Parse(r.base); err == nil && u.Host != "" {
		host = u.Host
	}
	host = regexp.MustCompile(`[^0-9A-Za-z.-]+`).ReplaceAllString(host, "_")
	base := hostedDir
	if base == "" {
		base = "."
	}
	return filepath.Join(base, "router-backups", host, kind)
}

type asusPortsCopy struct {
	Time   int64  `json:"time"`
	Reason string `json:"reason"`
	Enable string `json:"enable"` // vts_enable_x: "1" Virtual Server on
	List   string `json:"list"`   // decoded, as the router's page writes it
	Raw    string `json:"raw"`    // as the router sent it
}

type asusCfgMeta struct {
	Time   int64  `json:"time"`
	Reason string `json:"reason"`
	Model  string `json:"model"`
	Size   int    `json:"size"`
	Ports  string `json:"ports"` // hash of the port forwarding list at the time
	SHA256 string `json:"sha256"`
}

func asusStamp(t time.Time) string { return t.Format("2006-01-02_150405.000") }

func hashStr(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:8]) }

// files lists a backup folder newest first (names begin with the date).
func asusFiles(dir, suffix string) []string {
	ents, _ := os.ReadDir(dir)
	var out []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), suffix) {
			out = append(out, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

func asusPrune(dir, suffix string, keep int, also ...string) {
	all := asusFiles(dir, suffix)
	for _, n := range all[min(keep, len(all)):] {
		os.Remove(filepath.Join(dir, n))
		for _, s := range also {
			os.Remove(filepath.Join(dir, strings.TrimSuffix(n, suffix)+s))
		}
	}
}

func asusWriteFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// readVtsNow: the port forwarding list and Virtual Server switch as the router has them.
func (r *asusConn) readVtsNow() (raw, enable string, err error) {
	nv, err := r.appGet("nvram_get(vts_rulelist)", "nvram_get(vts_enable_x)")
	if err != nil {
		return "", "", err
	}
	if _, ok := nv["vts_rulelist"]; !ok {
		return "", "", errors.New("the router did not send its port forwarding list")
	}
	return rawStr(nv, "vts_rulelist"), rawStr(nv, "vts_enable_x"), nil
}

func (r *asusConn) latestPorts() *asusPortsCopy {
	dir := r.backupDir("ports")
	for _, n := range asusFiles(dir, ".json") {
		b, err := os.ReadFile(filepath.Join(dir, n))
		var p asusPortsCopy
		if err == nil && json.Unmarshal(b, &p) == nil {
			return &p
		}
	}
	return nil
}

// savePorts keeps a dated copy when the list (or the Virtual Server switch) differs from the
// newest copy. It answers whether a copy was made.
func (r *asusConn) savePorts(raw, enable, reason string) (bool, error) {
	list := asusVtsDecode(raw)
	if last := r.latestPorts(); last != nil && last.List == list && last.Enable == enable {
		return false, nil
	}
	now := time.Now()
	b, _ := json.MarshalIndent(asusPortsCopy{Time: now.Unix(), Reason: reason, Enable: enable, List: list, Raw: raw}, "", " ")
	dir := r.backupDir("ports")
	if err := asusWriteFile(filepath.Join(dir, asusStamp(now)+".json"), b); err != nil {
		return false, err
	}
	asusPrune(dir, ".json", asusPortsKeep)
	return true, nil
}

func (r *asusConn) latestCfg() *asusCfgMeta {
	dir := r.backupDir("settings")
	for _, n := range asusFiles(dir, ".CFG") {
		b, err := os.ReadFile(filepath.Join(dir, strings.TrimSuffix(n, ".CFG")+".json"))
		var m asusCfgMeta
		if err == nil && json.Unmarshal(b, &m) == nil {
			return &m
		}
		return &asusCfgMeta{}
	}
	return nil
}

// saveCfg downloads the router's settings file and keeps it, dated, with the 9 before it.
func (r *asusConn) saveCfg(reason, portsList string) (string, error) {
	m, err := r.appGet("nvram_get(productid)")
	if err != nil {
		return "", err
	}
	model := regexp.MustCompile(`[^0-9A-Za-z_.-]+`).ReplaceAllString(rawStr(m, "productid"), "")
	if model == "" {
		model = "router"
	}
	b, err := r.req("GET", "/Settings_"+model+".CFG", nil)
	if err != nil {
		return "", fmt.Errorf("the router did not send its settings file: %v", err)
	}
	if len(b) < 64 || !bytes.HasPrefix(b, []byte("HDR")) {
		return "", errors.New("the router's answer is not a settings file")
	}
	now := time.Now()
	sum := sha256.Sum256(b)
	name := asusStamp(now) + "_Settings_" + model
	dir := r.backupDir("settings")
	if err := asusWriteFile(filepath.Join(dir, name+".CFG"), b); err != nil {
		return "", err
	}
	meta, _ := json.MarshalIndent(asusCfgMeta{Time: now.Unix(), Reason: reason, Model: model, Size: len(b), Ports: hashStr(portsList), SHA256: hex.EncodeToString(sum[:])}, "", " ")
	asusWriteFile(filepath.Join(dir, name+".json"), meta)
	asusPrune(dir, ".CFG", asusCfgKeep, ".json")
	logf("asus: kept a copy of the router's settings (%s): %s", reason, name+".CFG")
	return name + ".CFG", nil
}

// backupTick runs from Poll: once a minute it reads the port forwarding list and keeps a copy
// when it changed; the settings file is copied when the list changed since the newest copy of
// it, or a week went by. Failures here are logged, not shown as the addon being down.
func (r *asusConn) backupTick() {
	r.mu.Lock()
	if r.bk.busy || time.Since(r.bk.portsAt) < asusPortsEvery {
		r.mu.Unlock()
		return
	}
	r.bk.busy, r.bk.portsAt = true, time.Now()
	r.mu.Unlock()
	defer func() { r.mu.Lock(); r.bk.busy = false; r.mu.Unlock() }()
	raw, enable, err := r.readVtsNow()
	if err != nil {
		logf("asus: port forwarding backup: %v", err)
		return
	}
	first := r.latestPorts() == nil
	reason := "changed on the router"
	if first {
		reason = "first copy"
	}
	if made, err := r.savePorts(raw, enable, reason); err != nil {
		logf("asus: port forwarding backup: %v", err)
	} else if made && !first {
		logf("asus: the router's port forwarding list changed; kept a copy")
	}
	list := asusVtsDecode(raw)
	last := r.latestCfg()
	switch {
	case last == nil:
		reason = "first copy"
	case last.Ports != hashStr(list):
		reason = "port forwarding changed"
	case time.Since(time.Unix(last.Time, 0)) > asusCfgEvery:
		reason = "weekly"
	default:
		return
	}
	if _, err := r.saveCfg(reason, list); err != nil {
		logf("asus: settings backup: %v", err)
	}
}

// ---------- restore ----------

func (r *asusConn) backupFile(kind, name string) (string, error) {
	if !asusBackupName.MatchString(name) {
		return "", errors.New("no such backup")
	}
	p := filepath.Join(r.backupDir(kind), name)
	if _, err := os.Stat(p); err != nil {
		return "", errors.New("that backup is no longer kept")
	}
	return p, nil
}

// restorePorts writes a kept port forwarding list back the way the router's page saves it,
// then reads it back to check.
func (r *asusConn) restorePorts(name string) error {
	p, err := r.backupFile("ports", name)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(p)
	var c asusPortsCopy
	if err != nil || json.Unmarshal(b, &c) != nil {
		return errors.New("that backup could not be read")
	}
	if err := asusVtsSane(c.List); err != nil {
		return fmt.Errorf("that backup does not look like a port forwarding list (%v); it was not written", err)
	}
	raw, enable, err := r.readVtsNow()
	if err != nil {
		return err
	}
	r.savePorts(raw, enable, "before a restore")
	form := url.Values{"action_mode": {"apply"}, "rc_service": {"restart_firewall"}, "vts_rulelist": {c.List}}
	if c.Enable == "0" || c.Enable == "1" {
		form.Set("vts_enable_x", c.Enable)
	}
	if _, err := r.req("POST", "/applyapp.cgi", form); err != nil {
		return fmt.Errorf("the router did not take the list: %v", err)
	}
	raw, enable, err = r.readVtsNow()
	if err != nil {
		return err
	}
	r.savePorts(raw, enable, "restored from "+time.Unix(c.Time, 0).Format("Jan 2 15:04"))
	if asusVtsDecode(raw) != c.List {
		return errors.New("the router answered but its list reads back different; check WAN › Virtual Server on the router")
	}
	logf("asus: port forwarding list restored from %s", name)
	return nil
}

// restoreCfg uploads a kept settings file the way the router's Restore button does. The
// router then reboots with those settings (the network is down for a few minutes).
func (r *asusConn) restoreCfg(name string) error {
	p, err := r.backupFile("settings", name)
	if err != nil || !strings.HasSuffix(name, ".CFG") {
		return errors.New("no such settings backup")
	}
	b, err := os.ReadFile(p)
	if err != nil || !bytes.HasPrefix(b, []byte("HDR")) {
		return errors.New("that backup could not be read")
	}
	m, err := r.appGet("nvram_get(productid)")
	if err != nil {
		return err
	}
	if meta := r.cfgMeta(name); meta.Model != "" && !strings.EqualFold(meta.Model, rawStr(m, "productid")) {
		return fmt.Errorf("that file is from a %s; this router is a %s, and a settings file only fits the same model", meta.Model, rawStr(m, "productid"))
	}
	if _, err := r.saveCfg("before a restore", r.currentPortsList()); err != nil {
		return fmt.Errorf("could not keep a copy of the current settings first, so nothing was changed: %v", err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fname := name
	if i := strings.Index(name, "Settings_"); i >= 0 {
		fname = name[i:]
	}
	fw, _ := mw.CreateFormFile("file", fname)
	fw.Write(b)
	mw.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.token == "" {
		if err := r.login(); err != nil {
			return err
		}
	}
	req, err := http.NewRequest("POST", r.base+"/upload.cgi", &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("User-Agent", asusUA)
	req.Header.Set("Referer", r.base+"/Advanced_SettingBackup_Content.asp")
	req.AddCookie(&http.Cookie{Name: "asus_token", Value: r.token})
	resp, err := r.cl.Do(req)
	if err != nil {
		return explainNetErr(err, "the router")
	}
	ans, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if resp.StatusCode >= 400 || strings.Contains(string(ans), "Main_Login.asp") {
		return fmt.Errorf("the router refused the settings file (answer %d)", resp.StatusCode)
	}
	r.token = ""
	logf("asus: settings file %s sent to the router; it restarts with those settings", name)
	return nil
}

func (r *asusConn) currentPortsList() string {
	raw, _, err := r.readVtsNow()
	if err != nil {
		return ""
	}
	return asusVtsDecode(raw)
}

func (r *asusConn) cfgMeta(name string) asusCfgMeta {
	var m asusCfgMeta
	b, err := os.ReadFile(filepath.Join(r.backupDir("settings"), strings.TrimSuffix(name, ".CFG")+".json"))
	if err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

// ---------- the Backups window (Detail "backups") ----------

func (r *asusConn) Detail(item, tab string) (any, error) {
	if item != "backups" {
		return nil, errors.New("this addon has no details")
	}
	switch {
	case tab == "" || tab == "list":
		cfg := []map[string]any{}
		for _, n := range asusFiles(r.backupDir("settings"), ".CFG") {
			m := r.cfgMeta(n)
			if m.Time == 0 {
				if st, err := os.Stat(filepath.Join(r.backupDir("settings"), n)); err == nil {
					m.Time, m.Size = st.ModTime().Unix(), int(st.Size())
				}
			}
			cfg = append(cfg, map[string]any{"name": n, "time": m.Time, "reason": m.Reason, "model": m.Model, "size": m.Size})
		}
		ports := []map[string]any{}
		dir := r.backupDir("ports")
		for _, n := range asusFiles(dir, ".json") {
			b, err := os.ReadFile(filepath.Join(dir, n))
			var c asusPortsCopy
			if err != nil || json.Unmarshal(b, &c) != nil {
				continue
			}
			ports = append(ports, map[string]any{"name": n, "time": c.Time, "reason": c.Reason, "enable": c.Enable, "rules": asusVtsRows(c.List), "ok": asusVtsSane(c.List) == nil})
		}
		return map[string]any{"settings": cfg, "ports": ports, "keep": asusCfgKeep, "keepPorts": asusPortsKeep}, nil
	case strings.HasPrefix(tab, "file:"):
		name := strings.TrimPrefix(tab, "file:")
		p, err := r.backupFile("settings", name)
		if err != nil || !strings.HasSuffix(name, ".CFG") {
			return nil, errors.New("no such settings backup")
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		return map[string]any{"name": name, "data": base64.StdEncoding.EncodeToString(b)}, nil
	}
	return nil, errors.New("unknown tab " + strconv.Quote(tab))
}

// backupAction: Back up now, Restore port forwarding, Restore settings.
func (r *asusConn) backupAction(action string, items []string) (bool, error) {
	one := ""
	if len(items) == 1 {
		one = items[0]
	}
	switch action {
	case "backupNow":
		raw, enable, err := r.readVtsNow()
		if err != nil {
			return true, err
		}
		r.savePorts(raw, enable, "Back up now")
		_, err = r.saveCfg("Back up now", asusVtsDecode(raw))
		return true, err
	case "restorePorts":
		return true, r.restorePorts(one)
	case "restoreSettings":
		return true, r.restoreCfg(one)
	case "backups":
		return true, errors.New("open Backups from the web interface or the Windows, Linux or DSM app")
	}
	return false, nil
}
