package main

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func vpnAdapters() []map[string]any {
	out := []map[string]any{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		n := strings.ToLower(i.Name)
		vpn := strings.Contains(n, "wireguard") || strings.Contains(n, "tailscale") || strings.Contains(n, "openvpn") || strings.Contains(n, "tap") ||
			strings.HasPrefix(n, "wg") || strings.HasPrefix(n, "tun") || strings.HasPrefix(n, "utun") || strings.Contains(n, "zerotier") || strings.HasPrefix(n, "zt")
		addrs, _ := i.Addrs()
		for _, ad := range addrs {
			ipn, ok := ad.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil {
				continue
			}
			if ipn.IP.IsLinkLocalUnicast() {
				continue
			}
			_, cg, _ := net.ParseCIDR("100.64.0.0/10")
			if cg.Contains(ipn.IP) {
				vpn = true
			}
			out = append(out, map[string]any{"name": i.Name, "ip": ipn.IP.String(), "vpn": vpn})
		}
	}
	return out
}

func (a *App) hNodeSettings(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	n := a.node
	n.SiteKey = nil
	n.VPN = VPNConf{Pub: a.node.VPN.Pub} // the private key never leaves the device
	n.DDNSToken = map[bool]string{true: "set", false: ""}[a.node.DDNSToken != ""]
	out := map[string]any{"node": n, "interfaces": vpnAdapters(), "nets": localNets(), "version": version, "os": osName(), "dataDir": a.dir,
		"rclone": a.rclonePath(), "providers": cloudProviders, "fp": a.certFP, "autoType": autoDeviceType(a.node.Laptop),
		"defaultIp": localIPToward("1.1.1.1")} // 0.9.3: the adapter the default route leaves by
	a.mu.Unlock()
	if osName() == "synology" || isDSM() {
		hasHelper, hasAddon, taskCmd := a.dsmFolderGrantInfo()
		out["dsmHelper"] = map[string]any{
			"helperRunning": hasHelper,
			"hasDSMAddon":   hasAddon,
			"canGrant":      hasHelper || hasAddon,
			"taskCommand":   taskCmd,
		}
	}
	writeJSON(w, 200, out)
}

// Settings that only take effect after the service restarts (listening address, port,
// connection mode, certificate) are staged: the user can change several, on several
// pages, then restart once. Each staged change keeps its value before and now.
type PendingChange struct {
	Label  string          `json:"label"`
	Before string          `json:"before"`
	Now    string          `json:"now"`
	Value  json.RawMessage `json:"value,omitempty"`
}

var restartKeys = map[string]string{"mode": "How this device is reached", "listenIps": "Listening addresses", "port": "Port"}

func showSetting(k string, raw json.RawMessage) string {
	switch k {
	case "mode":
		var s string
		json.Unmarshal(raw, &s)
		return map[string]string{"lan": "Home network only", "direct": "Direct, with port mapping", "vpn": "VPN only", "relay": "Through the always-on agent"}[s]
	case "listenIps":
		var l []string
		json.Unmarshal(raw, &l)
		if len(l) == 0 {
			return "All adapters"
		}
		return strings.Join(l, ", ")
	}
	return strings.Trim(string(raw), `"`)
}

func applyKeepAwake(nn *NodeConf, in map[string]json.RawMessage) {
	raw, ok := in["keepAwake"]
	if !ok {
		return
	}
	if _, hasOff := in["keepAwakeOff"]; hasOff {
		return
	}
	var on bool
	if json.Unmarshal(raw, &on) == nil {
		nn.KeepAwakeOff = !on
	}
}

func (a *App) hNodeSettingsSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in map[string]json.RawMessage
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	cur, _ := json.Marshal(a.node)
	var m map[string]json.RawMessage
	json.Unmarshal(cur, &m)
	if a.node.Pending == nil {
		a.node.Pending = map[string]PendingChange{}
	}
	staged := false
	for k, v := range in {
		switch k {
		case "nodeId", "siteId", "siteKey", "siteRoot", "folders", "siteName", "keyGen", "prevKeys", "pending", "tokenOverride", "wakeMacs", "vpn":
			continue
		case "ddnsToken":
			var s string
			json.Unmarshal(v, &s)
			if s == "" || s == "set" {
				continue
			}
		}
		if label, ok := restartKeys[k]; ok {
			norm := func(x json.RawMessage) string {
				b, _ := json.Marshal(json.RawMessage(x))
				return strings.ReplaceAll(string(b), "null", "[]")
			}
			if norm(m[k]) == norm(v) {
				delete(a.node.Pending, k) // back to the running value
			} else {
				a.node.Pending[k] = PendingChange{Label: label, Before: showSetting(k, m[k]), Now: showSetting(k, v), Value: v}
				staged = true
			}
			continue
		}
		m[k] = v
	}
	b, _ := json.Marshal(m)
	var nn NodeConf
	if err := json.Unmarshal(b, &nn); err != nil {
		a.mu.Unlock()
		fail(w, 400, "bad settings")
		return
	}
	nn.SiteKey, nn.Pending, nn.VPN = a.node.SiteKey, a.node.Pending, a.node.VPN
	applyKeepAwake(&nn, in)
	fwChanged := nn.FwPrivateOnly != a.node.FwPrivateOnly
	wakeTimersChanged := nn.WakeTimersOff != a.node.WakeTimersOff
	nn.Name = strings.TrimSpace(nn.Name)
	if nn.Name == "" || len(nn.Name) > 40 {
		a.mu.Unlock()
		fail(w, 400, "enter a device name of up to 40 characters")
		return
	}
	if p, ok := nn.Pending["listenIps"]; ok {
		var l []string
		json.Unmarshal(p.Value, &l)
		for _, ip := range l {
			if net.ParseIP(ip) == nil {
				a.mu.Unlock()
				fail(w, 400, "bad listening address "+ip)
				return
			}
		}
	}
	if p, ok := nn.Pending["port"]; ok {
		var port int
		if json.Unmarshal(p.Value, &port) != nil || port < 1024 || port > 65535 {
			delete(nn.Pending, "port")
		}
	}
	if _, ok := deviceTypes[nn.DeviceType]; !ok && nn.DeviceType != "" {
		a.mu.Unlock()
		fail(w, 400, "unknown device type")
		return
	}
	if nn.SampleSec < 1 || nn.SampleSec > 60 {
		nn.SampleSec = 2
	}
	if nn.HistoryDays < 1 || nn.HistoryDays > 365 {
		nn.HistoryDays = 30
	}
	nn.LogDays = clampLogDays(nn.LogDays)
	serviceLog.setKeep(nn.LogDays)
	a.node = nn
	a.saveNode()
	a.publishSelfLocked()
	pend := a.pendingList()
	a.mu.Unlock()
	a.auditLog(c, "node.settings", "", true)
	if fwChanged {
		go firewallAtStart(a)
	}
	if wakeTimersChanged {
		go applyWakeTimers(!nn.WakeTimersOff)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "restartNeeded": staged || len(pend) > 0, "pending": pend})
}

// pendingList: staged changes for display. Caller holds a.mu.
func (a *App) pendingList() []PendingChange {
	out := []PendingChange{}
	for _, k := range []string{"mode", "listenIps", "port", "cert"} {
		if p, ok := a.node.Pending[k]; ok {
			p.Value = nil
			out = append(out, p)
		}
	}
	return out
}

func (a *App) hPending(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"pending": a.pendingList(), "name": a.node.Name})
}

// hPendingApply applies the staged changes and restarts the service.
func (a *App) hPendingApply(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Discard bool }
	readJSON(w, r, &in)
	a.mu.Lock()
	if in.Discard {
		if p, ok := a.node.Pending["cert"]; ok && p.Now != "" {
			os.Remove(filepath.Join(a.dir, "cert-new.pem"))
			os.Remove(filepath.Join(a.dir, "key-new.pem"))
		}
		a.node.Pending = map[string]PendingChange{}
		a.node.NextFP, a.node.NextPub = "", ""
		a.saveNode()
		a.publishSelfLocked()
		a.mu.Unlock()
		a.auditLog(c, "node.settings.discard", "", true)
		okJSON(w)
		return
	}
	for k, p := range a.node.Pending {
		switch k {
		case "mode":
			json.Unmarshal(p.Value, &a.node.Mode)
		case "listenIps":
			a.node.ListenIPs = nil
			json.Unmarshal(p.Value, &a.node.ListenIPs)
		case "port":
			json.Unmarshal(p.Value, &a.node.Port)
		case "cert":
			os.Rename(filepath.Join(a.dir, "cert-new.pem"), filepath.Join(a.dir, "cert.pem"))
			os.Rename(filepath.Join(a.dir, "key-new.pem"), filepath.Join(a.dir, "key.pem"))
		}
	}
	a.node.Pending = map[string]PendingChange{}
	a.node.NextFP, a.node.NextPub = "", ""
	a.saveNode()
	a.mu.Unlock()
	a.auditLog(c, "node.restart", "apply settings", true)
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Restarting to apply the changes; back in a few seconds."})
	go func() {
		time.Sleep(1500 * time.Millisecond)
		logf("restarting to apply staged settings")
		a.restartKeep()
	}()
}

// hCertImport stages a certificate of the user's own (for example for a dynamic DNS
// name) in place of the self-made one. Phones and other devices learn the new
// fingerprint through the site.
func (a *App) hCertImport(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Cert, Key string }
	if !readJSON(w, r, &in) {
		return
	}
	pair, err := tls.X509KeyPair([]byte(in.Cert), []byte(in.Key))
	if err != nil {
		fail(w, 400, "the certificate and key do not match or cannot be read: "+err.Error())
		return
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if time.Now().After(leaf.NotAfter) {
		fail(w, 400, "that certificate has expired")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := os.WriteFile(filepath.Join(a.dir, "cert-new.pem"), []byte(in.Cert), 0o644); err != nil {
		fail(w, 500, err.Error())
		return
	}
	os.WriteFile(filepath.Join(a.dir, "key-new.pem"), []byte(in.Key), 0o600)
	if a.node.Pending == nil {
		a.node.Pending = map[string]PendingChange{}
	}
	sum := sha256.Sum256(pair.Certificate[0])
	a.node.NextFP = hex.EncodeToString(sum[:])
	if pb, err := x509.MarshalPKIXPublicKey(leaf.PublicKey); err == nil {
		a.node.NextPub = base64.StdEncoding.EncodeToString(pb)
	}
	names := strings.Join(leaf.DNSNames, ", ")
	a.node.Pending["cert"] = PendingChange{Label: "Certificate", Before: "Made by this device", Now: names + " (until " + leaf.NotAfter.Format("2006-01-02") + ")"}
	a.saveNode()
	a.publishSelfLocked()
	writeJSON(w, 200, map[string]any{"ok": true, "restartNeeded": true, "pending": a.pendingList()})
}
