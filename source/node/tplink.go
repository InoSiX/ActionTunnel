package main

// ---------- TP-Link router addon (experimental) ----------
//
// TP-Link's Archer AX family (and others with the same "luci" web interface): the sign-in the
// router's own web page makes (RSA and AES), then the same requests. Model and firmware, the
// internet address, CPU and memory, the devices on the network, guest and main Wi-Fi,
// blocking a device and reboot. Written from the behaviour described by community projects
// (the TP-Link Archer C6U library); not tried on a real router.
//
// The router allows one person signed in at a time, so the addon signs out again when nobody
// has looked for a while.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const tplinkIdle = 45 * time.Second

type tplinkConn struct {
	base, user, pass string
	cl               *http.Client
	mu               sync.Mutex
	stok, sysauth    string
	key, iv          []byte
	signN, signE     string
	seq              int
	idle             *time.Timer
	back             routerBackoff
	trace            routerTrace
	lastErr          string
	online           map[string]bool
}

func newTplink(s map[string]string) *tplinkConn {
	user := s["user"]
	if user == "" {
		user = "admin"
	}
	return &tplinkConn{base: normalizeURL(s["url"]), user: user, pass: s["pass"],
		cl: &http.Client{Timeout: 12 * time.Second, Transport: connTransport(s),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (r *tplinkConn) Reset() {
	r.mu.Lock()
	r.stok = ""
	r.back.clear()
	r.mu.Unlock()
}

func (r *tplinkConn) secrets() []string {
	h := ""
	if u, err := url.Parse(r.base); err == nil {
		h = u.Hostname()
	}
	return []string{r.pass, h, r.stok, r.sysauth}
}

// rsaPKCS1 encrypts with PKCS#1 v1.5. The router's signing key is 512 bits, which Go's
// crypto/rsa refuses, so the padding is done here.
func rsaPKCS1(msg []byte, nHex, eHex string) (string, error) {
	n, ok1 := new(big.Int).SetString(nHex, 16)
	e, ok2 := new(big.Int).SetString(eHex, 16)
	if !ok1 || !ok2 || n.BitLen() < 256 {
		return "", errors.New("the router sent an encryption key that cannot be read")
	}
	size := (n.BitLen() + 7) / 8
	if len(msg) > size-11 {
		return "", errors.New("the password is too long for the router's key")
	}
	block := make([]byte, size)
	block[1] = 2
	pad := block[2 : size-len(msg)-1]
	if _, err := rand.Read(pad); err != nil {
		return "", err
	}
	for i := range pad {
		for pad[i] == 0 {
			var b [1]byte
			rand.Read(b[:])
			pad[i] = b[0]
		}
	}
	copy(block[size-len(msg):], msg)
	return hex.EncodeToString(new(big.Int).Exp(new(big.Int).SetBytes(block), e, n).FillBytes(make([]byte, size))), nil
}

func aesCBC(key, iv, data []byte, encrypt bool) ([]byte, error) {
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if encrypt {
		p := aes.BlockSize - len(data)%aes.BlockSize
		for i := 0; i < p; i++ {
			data = append(data, byte(p))
		}
		cipher.NewCBCEncrypter(c, iv).CryptBlocks(data, data)
		return data, nil
	}
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errors.New("the router's answer could not be decrypted")
	}
	cipher.NewCBCDecrypter(c, iv).CryptBlocks(data, data)
	p := int(data[len(data)-1])
	if p < 1 || p > aes.BlockSize {
		return nil, errors.New("the router's answer could not be decrypted")
	}
	return data[:len(data)-p], nil
}

// envelope encrypts a request and signs it.
func (r *tplinkConn) envelope(plain string, login bool) (string, error) {
	enc, err := aesCBC(r.key, r.iv, []byte(plain), true)
	if err != nil {
		return "", err
	}
	data := base64.StdEncoding.EncodeToString(enc)
	h := md5.Sum([]byte(r.user + r.pass))
	s := "h=" + hex.EncodeToString(h[:]) + "&s=" + strconv.Itoa(r.seq+len(data))
	if login {
		s = "k=" + string(r.key) + "&i=" + string(r.iv) + "&" + s
	}
	sign := ""
	for i := 0; i < len(s); i += 53 {
		x, err := rsaPKCS1([]byte(s[i:min(i+53, len(s))]), r.signN, r.signE)
		if err != nil {
			return "", err
		}
		sign += x
	}
	return url.Values{"sign": {sign}, "data": {data}}.Encode(), nil
}

// post sends one request; path is below /cgi-bin/luci/;stok=….
func (r *tplinkConn) post(path, body, ctype string) (*http.Response, []byte, error) {
	req, err := http.NewRequest("POST", r.base+"/cgi-bin/luci/;stok="+r.stok+"/"+path, strings.NewReader(body))
	if err != nil {
		return nil, nil, errors.New("the router's address cannot be used")
	}
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Referer", r.base+"/webpages/index.html")
	req.Header.Set("Origin", r.base)
	if r.sysauth != "" {
		req.AddCookie(&http.Cookie{Name: "sysauth", Value: r.sysauth})
	}
	resp, err := r.cl.Do(req)
	if err != nil {
		return nil, nil, explainNetErr(err, "the router")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp, b, explainNetErr(err, "the router")
	}
	return resp, b, nil
}

// open decrypts an answer; plain answers (errors, the key requests) come back as they are.
func (r *tplinkConn) open(b []byte) []byte {
	var e struct {
		Data any `json:"data"`
	}
	if json.Unmarshal(b, &e) == nil {
		if s, ok := e.Data.(string); ok && s != "" {
			if raw, err := base64.StdEncoding.DecodeString(s); err == nil {
				if plain, err := aesCBC(r.key, r.iv, raw, false); err == nil && json.Valid(plain) {
					return plain
				}
			}
		}
	}
	return b
}

// keys asks the router for one of the two public keys it signs in with.
func (r *tplinkConn) keys(form, field string) (n, e string, seq int, err error) {
	start := time.Now()
	resp, b, err := r.post("login?form="+form+"&operation=read", "", "application/x-www-form-urlencoded")
	status := 0
	if resp != nil {
		status = resp.StatusCode
	}
	var j struct {
		Data map[string]any `json:"data"`
	}
	if err == nil {
		json.Unmarshal(b, &j)
		k, _ := j.Data[field].([]any)
		if len(k) >= 2 {
			n, _ = k[0].(string)
			e, _ = k[1].(string)
		}
		seq = int(anyNum(j.Data["seq"]))
		if n == "" {
			err = errors.New("this address does not answer like a TP-Link router this addon knows")
			if status == 404 {
				err = errors.New("this address does not look like a TP-Link router's web interface")
			}
		}
	}
	r.trace.add("login?form="+form, status, start, b, err, r.secrets()...)
	return n, e, seq, err
}

// login signs in. Call with r.mu held.
func (r *tplinkConn) login() error {
	if r.stok != "" {
		return nil
	}
	if r.pass == "" {
		return errors.New("enter the router's password in the addon's settings")
	}
	if err := r.back.wait(); err != nil {
		return err
	}
	r.sysauth = ""
	pn, pe, _, err := r.keys("keys", "password")
	if err != nil {
		return err
	}
	if r.signN, r.signE, r.seq, err = r.keys("auth", "key"); err != nil {
		return err
	}
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	// the web page's key and iv are 16 hex characters each
	r.key, r.iv = []byte(hex.EncodeToString(rnd[:8])), []byte(hex.EncodeToString(rnd[8:]))
	crypted, err := rsaPKCS1([]byte(r.pass), pn, pe)
	if err != nil {
		return err
	}
	body, err := r.envelope("operation=login&password="+crypted+"&confirm=true", true)
	if err != nil {
		return err
	}
	start := time.Now()
	resp, b, err := r.post("login?form=login", body, "application/x-www-form-urlencoded")
	if err != nil {
		r.trace.add("login?form=login", 0, start, nil, err, r.secrets()...)
		return err
	}
	plain := r.open(b)
	var j struct {
		Data struct {
			Stok string `json:"stok"`
		} `json:"data"`
	}
	json.Unmarshal(plain, &j)
	for _, c := range resp.Cookies() {
		if c.Name == "sysauth" {
			r.sysauth = c.Value
		}
	}
	if j.Data.Stok == "" || r.sysauth == "" {
		err = r.back.failed(errors.New("the router did not accept the sign-in: check the password (the one for the router's own web page), and that nobody else is signed in to it"))
		r.trace.add("login?form=login", resp.StatusCode, start, plain, err, r.secrets()...)
		return err
	}
	r.stok = j.Data.Stok
	r.trace.add("login?form=login", resp.StatusCode, start, nil, nil)
	return nil
}

// once sends one signed-in request and returns the clear answer.
func (r *tplinkConn) once(path, form string) (status int, plain []byte, err error) {
	// the web page puts the operation in the address and the fields in the encrypted part
	q, err := url.ParseQuery(form)
	if err != nil {
		return 0, nil, err
	}
	fields := map[string]string{}
	for k := range q {
		fields[k] = q.Get(k)
		if !strings.Contains(path, k+"=") {
			path += "&" + k + "=" + url.QueryEscape(q.Get(k))
		}
	}
	j, _ := json.Marshal(fields)
	body, err := r.envelope(string(j), false)
	if err != nil {
		return 0, nil, err
	}
	resp, b, err := r.post(path, body, "application/json")
	if resp != nil {
		status = resp.StatusCode
	}
	if err != nil {
		return status, nil, err
	}
	return status, r.open(b), nil
}

type tplinkAnswer struct {
	Success bool            `json:"success"`
	Code    any             `json:"errorcode"`
	Data    json.RawMessage `json:"data"`
}

func (r *tplinkConn) requestLocked(path, form string) (json.RawMessage, error) {
	for try := 0; ; try++ {
		if err := r.login(); err != nil {
			return nil, err
		}
		start := time.Now()
		status, plain, err := r.once(path, form)
		var a tplinkAnswer
		if err == nil {
			if json.Unmarshal(plain, &a) != nil {
				err = fmt.Errorf("the router's answer could not be read (%d)", status)
			} else if !a.Success {
				err = errors.New("the router did not do that: this model may not have it")
			}
		}
		r.trace.add(path, status, start, plain, err, r.secrets()...)
		// signed out (someone else signed in, or the session ran out): sign in again once
		if try == 0 && (status == 403 || status == 401 || fmt.Sprint(a.Code) == "timeout") {
			r.stok = ""
			continue
		}
		if err != nil {
			return nil, err
		}
		r.touch()
		return a.Data, nil
	}
}

func (r *tplinkConn) request(path, form string) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.requestLocked(path, form)
}

// touch puts off the sign-out that frees the router for its web page. Call with r.mu held.
func (r *tplinkConn) touch() {
	if r.idle == nil {
		r.idle = time.AfterFunc(tplinkIdle, r.signOut)
	} else {
		r.idle.Reset(tplinkIdle)
	}
}

func (r *tplinkConn) signOut() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stok == "" {
		return
	}
	r.once("admin/system?form=logout", "operation=write")
	r.stok, r.sysauth = "", ""
}

// tpRows reads a list that firmware sends bare, or under "data" or "list".
func tpRows(b json.RawMessage) []map[string]any {
	var l []map[string]any
	if json.Unmarshal(b, &l) == nil {
		return l
	}
	var o struct {
		Data, List []map[string]any
	}
	json.Unmarshal(b, &o)
	return append(o.Data, o.List...)
}

func tpStr(m map[string]any, k string) string {
	if v, ok := m[k]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func tpOn(v any) bool {
	s := strings.ToLower(fmt.Sprint(v))
	return s == "on" || s == "yes" || s == "true" || s == "1"
}

const (
	tpStatus  = "admin/status?form=all&operation=read"
	tpBlack   = "admin/access_control?form=black_list"
	tpACMode  = "admin/access_control?form=mode"
	tpACOnOff = "admin/access_control?form=enable"
)

func (r *tplinkConn) status() (map[string]any, []routerClient, error) {
	b, err := r.request(tpStatus, "operation=read")
	if err != nil {
		return nil, nil, err
	}
	var st map[string]any
	if json.Unmarshal(b, &st) != nil || st == nil {
		return nil, nil, errors.New("the router's status could not be read")
	}
	var cl []routerClient
	seen := map[string]bool{}
	for _, list := range []string{"access_devices_wired", "access_devices_wireless_host", "access_devices_wireless_guest"} {
		rows, _ := st[list].([]any)
		for _, x := range rows {
			m, _ := x.(map[string]any)
			k := macKey(tpStr(m, "macaddr"))
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			c := routerClient{Name: tpStr(m, "hostname"), IP: tpStr(m, "ipaddr"), MAC: k, Conn: "Wired"}
			switch {
			case strings.HasSuffix(list, "guest"):
				c.Conn, c.WiFi = "Guest Wi-Fi", true
			case strings.HasSuffix(list, "host"):
				c.Conn, c.WiFi = "Wi-Fi", true
			}
			cl = append(cl, c)
		}
	}
	return st, cl, nil
}

// blocked: the access control list ("blacklist"), which is kept also while it is off.
func (r *tplinkConn) blocked() ([]map[string]any, error) {
	b, err := r.request(tpBlack, "operation=load")
	if err != nil {
		return nil, err
	}
	return tpRows(b), nil
}

func (r *tplinkConn) View() (v *ConnView, err error) {
	defer func() {
		r.mu.Lock()
		if err != nil {
			r.lastErr = scrubText(err.Error(), r.secrets()...)
		} else {
			r.lastErr = ""
		}
		r.mu.Unlock()
	}()
	st, cl, err := r.status()
	if err != nil {
		return nil, err
	}
	var fw map[string]any
	if b, err := r.request("admin/firmware?form=upgrade", "operation=read"); err == nil {
		json.Unmarshal(b, &fw)
	}
	model, ver := tpStr(fw, "model"), tpStr(fw, "firmware_version")
	// blocked devices are shown when access control is on and is a block list
	canBlock := false
	if rows, err := r.blocked(); err == nil {
		canBlock = true
		if on, mode, err := r.accessControl(); err == nil && on && mode == "black" {
			for _, m := range rows {
				k := macKey(tpStr(m, "mac"))
				if k == "" {
					continue
				}
				found := false
				for i := range cl {
					if cl[i].MAC == k {
						cl[i].Blocked, found = true, true
					}
				}
				if !found {
					cl = append(cl, routerClient{Name: tpStr(m, "name"), MAC: k, Conn: "–", Blocked: true})
				}
			}
		}
	}
	wan := tpStr(st, "wan_ipv4_ipaddr")
	if wan == "" || wan == "0.0.0.0" {
		wan = "not connected"
	}
	online := 0
	for _, c := range cl {
		if !c.Blocked {
			online++
		}
	}
	// usage comes as a fraction of 1
	cpu, mem := 100*anyNum(st["cpu_usage"]), 100*anyNum(st["mem_usage"])
	tiles := []map[string]any{{"label": "Model", "value": orDash(model)}, {"label": "Internet", "value": wan},
		{"label": "CPU", "value": pctTile(cpu)}, {"label": "Memory", "value": pctTile(mem)}, {"label": "Devices online", "value": strconv.Itoa(online)}}
	if up := anyNum(st["wan_ipv4_uptime"]); up > 0 {
		tiles = append(tiles, map[string]any{"label": "Internet up for", "value": humanDur(up)})
	}
	if b, err := r.request("admin/nat?form=vs", "operation=load"); err == nil {
		tiles = append(tiles, map[string]any{"label": "Port forwards", "value": strconv.Itoa(len(tpRows(b)))})
	}
	if b, err := r.request("admin/dhcps?form=reservation", "operation=load"); err == nil {
		tiles = append(tiles, map[string]any{"label": "Reserved addresses", "value": strconv.Itoa(len(tpRows(b)))})
	}
	actions := []map[string]any{{"id": "webui", "label": "Open router page"}}
	for _, w := range []struct{ id, key, label string }{{"guest2", "guest_2g_enable", "2.4 GHz guest Wi-Fi"}, {"guest5", "guest_5g_enable", "5 GHz guest Wi-Fi"},
		{"wifi2", "wireless_2g_enable", "2.4 GHz Wi-Fi"}, {"wifi5", "wireless_5g_enable", "5 GHz Wi-Fi"}} {
		val, ok := st[w.key]
		if !ok {
			continue
		}
		guest := strings.HasPrefix(w.id, "guest")
		state := "Off"
		switch {
		case tpOn(val):
			state = "On"
			if guest {
				actions = append(actions, dangerAction(w.id+"Off", "Turn "+w.label+" off", "Turn the "+w.label+" off? Everyone on it loses the connection. (Experimental addon: check the router afterwards.)"))
			} else {
				a := dangerAction("wifiOff", "Turn "+w.label+" off", "Turn the "+w.label+" off? Every device on that band loses the network, possibly the one you are using. If none of your devices can reach the router another way (a cable or the other band), you can only turn it back on at the router itself.")
				a["id"] = "wifiOff_" + w.id
				actions = append(actions, a)
			}
		case guest:
			actions = append(actions, dangerAction(w.id+"On", "Turn "+w.label+" on", "Turn the "+w.label+" on? Anyone with its password, or anyone at all if it has none, can join. (Experimental addon: check the router afterwards.)"))
		default:
			actions = append(actions, dangerAction(w.id+"On", "Turn "+w.label+" on", "Turn the "+w.label+" on?"))
		}
		tiles = append(tiles, map[string]any{"label": w.label, "value": state})
	}
	actions = append(actions, dangerAction("reboot", "Reboot router",
		"Reboot the router? The whole network and the internet are down for several minutes, for everyone, including calls, downloads and this connection if you are away from home. This addon is experimental: if the router does not come back, you need to be there to unplug it."))
	items, columns := clientRows(cl)
	itemActions := []map[string]any{
		dangerAction("block", "Block from the network", "Block this device? It loses the network and the internet until it is unblocked. Do not block the device you are using now, or one you cannot reach: a wrong pick can lock you out. Blocking also turns the router's access control on, which applies any devices blocked earlier."),
		{"id": "unblock", "label": "Unblock"}}
	if !canBlock {
		for _, it := range items {
			it["actions"] = []string{}
		}
	}
	return &ConnView{Status: "connected", Version: strings.Trim(model+" · firmware "+ver, " ·"), Tiles: tiles, Columns: columns, Items: items,
		Raw:     map[string]any{"kind": "tplink", "model": model, "firmware": ver, "wan": wan, "cpu": cpu, "mem": mem, "webui": true},
		Actions: actions, ItemActions: itemActions}, nil
}

func (r *tplinkConn) accessControl() (on bool, mode string, err error) {
	b, err := r.request(tpACOnOff, "operation=read")
	if err != nil {
		return false, "", err
	}
	var e, m map[string]any
	json.Unmarshal(b, &e)
	if b, err = r.request(tpACMode, "operation=read"); err != nil {
		return false, "", err
	}
	json.Unmarshal(b, &m)
	return tpOn(e["enable"]), strings.ToLower(tpStr(m, "access_mode")), nil
}

func tpMAC(k string) string { return strings.ReplaceAll(k, ":", "-") }

func (r *tplinkConn) block(mac string) error {
	on, mode, err := r.accessControl()
	if err != nil {
		return err
	}
	// an allow list means everything else is kept out: switching it would let everyone in
	if mode != "black" && mode != "white" {
		return errors.New("the router's access control mode could not be read, so nothing was changed")
	}
	if mode == "white" {
		return errors.New("the router's access control is an allow list: change it on the router's own page. Nothing was changed")
	}
	rows, err := r.blocked()
	if err != nil {
		return err
	}
	found := false
	for _, m := range rows {
		found = found || macKey(tpStr(m, "mac")) == mac
	}
	if !found {
		row, _ := json.Marshal(map[string]string{"name": mac, "mac": tpMAC(mac)})
		if _, err := r.request(tpBlack, url.Values{"operation": {"insert"}, "new": {string(row)}, "index": {"0"}}.Encode()); err != nil {
			return err
		}
	}
	if !on {
		if _, err := r.request(tpACOnOff, "operation=write&enable=on"); err != nil {
			return err
		}
	}
	return nil
}

func (r *tplinkConn) unblock(mac string) error {
	rows, err := r.blocked()
	if err != nil {
		return err
	}
	for i, m := range rows {
		if macKey(tpStr(m, "mac")) == mac {
			_, err := r.request(tpBlack, url.Values{"operation": {"remove"}, "key": {tpStr(m, "mac")}, "index": {strconv.Itoa(i)}}.Encode())
			return err
		}
	}
	return nil
}

var tpWiFi = map[string]string{"guest2": "guest_2g", "guest5": "guest_5g", "wifi2": "wireless_2g", "wifi5": "wireless_5g"}

func (r *tplinkConn) setWiFi(which string, on bool) error {
	form := tpWiFi[which]
	if form == "" {
		return errors.New("unknown network")
	}
	v := "off"
	if on {
		v = "on"
	}
	_, err := r.request("admin/wireless?form="+form, "operation=write&enable="+v)
	return err
}

func (r *tplinkConn) Action(action string, items []string, args map[string]string) error {
	which := ""
	if w, ok := strings.CutPrefix(action, "wifiOff_"); ok {
		action, which = "wifiOff", w
	}
	if err := checkConfirm(action, args); err != nil {
		return err
	}
	switch action {
	case "reboot":
		r.mu.Lock()
		defer r.mu.Unlock()
		if err := r.login(); err != nil {
			return err
		}
		start := time.Now()
		status, plain, err := r.once("admin/system?form=reboot", "operation=write")
		// the router may go down before it answers
		r.trace.add("admin/system?form=reboot", status, start, plain, err, r.secrets()...)
		if status >= 400 {
			return fmt.Errorf("the router did not accept the reboot (%d)", status)
		}
		if err == nil {
			r.stok = ""
		}
		return err
	case "wifiOff":
		// never cut the addon's own link to the router
		_, cl, err := r.status()
		if err != nil {
			return err
		}
		own := routerOwnMACs()
		for _, c := range cl {
			if own[c.MAC] && c.WiFi {
				return errors.New("the device that runs this addon is on the router's Wi-Fi: turning Wi-Fi off could cut it off, so it is refused")
			}
		}
		return r.setWiFi(which, false)
	case "guest2Off", "guest5Off":
		return r.setWiFi(strings.TrimSuffix(action, "Off"), false)
	case "guest2On", "guest5On", "wifi2On", "wifi5On":
		return r.setWiFi(strings.TrimSuffix(action, "On"), true)
	case "block":
		mac, err := blockTarget(items)
		if err != nil {
			return err
		}
		return r.block(mac)
	case "unblock":
		if len(items) != 1 || macKey(items[0]) == "" {
			return errors.New("pick one device")
		}
		return r.unblock(macKey(items[0]))
	case "webui":
		return errors.New("open the router page from the addon's window")
	}
	return fmt.Errorf("unknown action %q", action)
}

func (r *tplinkConn) Poll() ([]connEvent, error) {
	_, cl, err := r.status()
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now, ev := joined(r.online, cl)
	r.online = now
	return ev, nil
}

// tpScan: the read-only requests of the diagnostic scan.
var tpScan = [][2]string{
	{tpStatus, "read"}, {"admin/status?form=perf", "read"}, {"admin/status?form=internet", "read"}, {"admin/status?form=router", "read"},
	{"admin/firmware?form=upgrade", "read"}, {"admin/network?form=status_ipv4", "read"}, {"admin/dhcps?form=reservation", "load"}, {"admin/dhcps?form=client", "load"},
	{"admin/nat?form=vs", "load"}, {tpACOnOff, "read"}, {tpACMode, "read"}, {tpBlack, "load"},
	{"admin/smart_network?form=game_accelerator", "loadDevice"}, {"admin/wireless?form=statistics", "load"},
	{"admin/wireless?form=guest_2g", "read"}, {"admin/wireless?form=wireless_2g", "read"}, {"admin/easymesh_network?form=get_mesh_device_list_all", "read"},
}

// Detail: the diagnostics report (item "diag", tab "scan" to also scan the router).
func (r *tplinkConn) Detail(item, tab string) (any, error) {
	if item != "diag" {
		return nil, errors.New("nothing to show")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rep := newRouterReport("tplink", r.base, &r.trace)
	rep.LastError = r.lastErr
	if tab == "scan" {
		deadline := time.Now().Add(40 * time.Second)
		// the pages anyone on the network can read: they name the router's interface
		for _, p := range []string{"/", "/webpages/index.html"} {
			rep.Scan = append(rep.Scan, routerPage(r.cl, r.base+p, p, false, r.secrets()))
		}
		if err := r.login(); err != nil {
			rep.ScanNote = "not signed in, so the router was not scanned: " + scrubText(err.Error(), r.secrets()...)
		} else {
			for _, s := range tpScan {
				if time.Now().After(deadline) {
					rep.ScanNote = "the scan ran out of time; the rest was skipped"
					break
				}
				start := time.Now()
				status, plain, err := r.once(s[0], "operation="+s[1])
				var t routerTrace
				rep.Scan = append(rep.Scan, t.add(s[0], status, start, plain, err, r.secrets()...))
			}
			r.touch()
		}
	}
	rep.Router["signedIn"] = r.stok != ""
	return rep, nil
}
