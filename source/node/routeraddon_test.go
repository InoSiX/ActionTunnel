package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// identifying values the simulated routers hold: none of them may appear in a report.
var routerPrivate = []string{"hunter2secret", "Johns-iPhone", "aa:bb:cc:dd:ee:01", "AA-BB-CC-DD-EE-01", "AABBCCDDEE01", "192.168.1.23",
	"203.0.113.77", "5XR9SERIAL123", "HomeNetSSID", "wifipassword99", "john@example.com", "127.0.0.1"}

func reportClean(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range routerPrivate {
		if strings.Contains(strings.ToLower(string(b)), strings.ToLower(p)) {
			i := strings.Index(strings.ToLower(string(b)), strings.ToLower(p))
			t.Errorf("report holds %q near %s", p, b[max(0, i-120):min(len(b), i+60)])
		}
	}
	return string(b)
}

func itemsByMAC(v *ConnView) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, it := range v.Items {
		out[it["id"].(string)] = it
	}
	return out
}

type fakeNetgear struct {
	calls []string
	guest string
	deny  bool
}

func (f *fakeNetgear) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/currentsetting.htm" {
		io.WriteString(w, "Firmware=V1.0.9\r\nModel=R7000\r\nSerialNumber=5XR9SERIAL123\r\n")
		return
	}
	body, _ := io.ReadAll(r.Body)
	action := r.Header.Get("SOAPAction")
	method := action[strings.Index(action, "#")+1:]
	f.calls = append(f.calls, method)
	answer := func(code, inner string) {
		io.WriteString(w, `<?xml version="1.0"?><soap-env:Envelope xmlns:soap-env="http://schemas.xmlsoap.org/soap/envelope/"><soap-env:Body><m:`+method+`Response xmlns:m="x">`+inner+`</m:`+method+`Response><ResponseCode>`+code+`</ResponseCode></soap-env:Body></soap-env:Envelope>`)
	}
	if method == "SOAPLogin" || method == "Authenticate" {
		if f.deny || !strings.Contains(string(body), "hunter2secret") {
			answer("401", "")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sess_id", Value: "abc"})
		answer("000", "")
		return
	}
	if c, err := r.Cookie("sess_id"); err != nil || c.Value != "abc" {
		answer("401", "")
		return
	}
	switch method {
	case "GetInfo":
		if strings.Contains(action, "WANIPConnection") {
			answer("000", "<NewExternalIPAddress>203.0.113.77</NewExternalIPAddress>")
			return
		}
		answer("000", "<ModelName>R7000</ModelName><Firmwareversion>V1.0.9</Firmwareversion><SerialNumber>5XR9SERIAL123</SerialNumber><DeviceName>HomeNetSSID</DeviceName>")
	case "GetAttachDevice2":
		answer("401", "")
	case "GetAttachDevice":
		answer("000", "<NewAttachDevice>2@1;192.168.1.23;Johns-iPhone;AA:BB:CC:DD:EE:01;wireless;300;80;Allow@2;192.168.1.24;&lt;unknown&gt;;AA:BB:CC:DD:EE:02;wired;1000;0;Block</NewAttachDevice>")
	case "GetGuestAccessEnabled":
		answer("000", "<NewGuestAccessEnabled>"+f.guest+"</NewGuestAccessEnabled>")
	case "SetGuestAccessEnabled":
		f.guest = regexp.MustCompile(`<NewGuestAccessEnabled>(\d)`).FindStringSubmatch(string(body))[1]
		answer("000", "")
	case "GetBlockDeviceEnableStatus":
		answer("000", "<NewBlockDeviceEnable>0</NewBlockDeviceEnable>")
	case "ConfigurationStarted", "ConfigurationFinished", "SetBlockDeviceEnable", "SetBlockDeviceByMAC", "Reboot":
		answer("000", "")
	default:
		answer("404", "")
	}
}

func TestNetgearAddon(t *testing.T) {
	// GetAttachDevice2 answering 401 must not loop; the older list is read instead
	f := &fakeNetgear{guest: "0"}
	s := httptest.NewServer(f)
	defer s.Close()
	r := newNetgear(map[string]string{"url": s.URL, "pass": "hunter2secret"})
	v, err := r.View()
	if err != nil {
		t.Fatal(err)
	}
	it := itemsByMAC(v)
	if len(it) != 2 || it["AA:BB:CC:DD:EE:01"]["cells"].(map[string]any)["name"] != "Johns-iPhone" || it["AA:BB:CC:DD:EE:02"]["cells"].(map[string]any)["state"] != "Blocked" {
		t.Fatalf("devices: %v", v.Items)
	}
	f.calls = nil
	for _, a := range []string{"reboot", "block"} {
		if err := r.Action(a, []string{"AA:BB:CC:DD:EE:01"}, nil); err == nil {
			t.Fatalf("%s ran without its word", a)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("the router was called without confirmation: %v", f.calls)
	}
	if err := r.Action("block", []string{"AA:BB:CC:DD:EE:01"}, map[string]string{"confirm": "block"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.calls, " "); !strings.Contains(got, "SetBlockDeviceEnable") || !strings.Contains(got, "SetBlockDeviceByMAC") {
		t.Fatal(got)
	}
	if err := r.Action("guest2On", nil, nil); err != nil || f.guest != "1" {
		t.Fatal("guest on", err, f.guest)
	}
	if err := r.Action("reboot", nil, map[string]string{"confirm": "REBOOT"}); err != nil {
		t.Fatal(err)
	}
	own := routerOwnMACs
	routerOwnMACs = func() map[string]bool { return map[string]bool{"AA:BB:CC:DD:EE:01": true} }
	defer func() { routerOwnMACs = own }()
	if err := r.Action("block", []string{"aa-bb-cc-dd-ee-01"}, map[string]string{"confirm": "BLOCK"}); err == nil {
		t.Fatal("blocked the addon's own device")
	}
	d, err := r.Detail("diag", "scan")
	if err != nil {
		t.Fatal(err)
	}
	rep := reportClean(t, d)
	for _, want := range []string{"R7000", "V1.0.9", "GetAttachDevice", "currentsetting.htm"} {
		if !strings.Contains(rep, want) {
			t.Errorf("report lacks %s", want)
		}
	}
}

func TestNetgearWrongPasswordBacksOff(t *testing.T) {
	f := &fakeNetgear{deny: true}
	s := httptest.NewServer(f)
	defer s.Close()
	r := newNetgear(map[string]string{"url": s.URL, "pass": "hunter2secret"})
	if _, err := r.View(); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatal(err)
	}
	n := len(f.calls)
	if _, err := r.View(); err == nil || len(f.calls) != n {
		t.Fatal("signed in again at once", f.calls)
	}
	d, _ := r.Detail("diag", "scan")
	reportClean(t, d)
}

// ---------- TP-Link ----------

type fakeTplink struct {
	key                 *rsa.PrivateKey
	aesKey, aesIV       []byte
	password, mode      string
	black               []map[string]string
	acOn, guest, reboot bool
	logouts             int
}

// unpad undoes the PKCS#1 v1.5 encryption with the private key.
func (f *fakeTplink) unrsa(h string) string {
	var out []byte
	size := (f.key.N.BitLen() + 7) / 8
	for i := 0; i+size*2 <= len(h); i += size * 2 {
		c, _ := new(big.Int).SetString(h[i:i+size*2], 16)
		m := new(big.Int).Exp(c, f.key.D, f.key.N).FillBytes(make([]byte, size))
		j := 2
		for m[j] != 0 {
			j++
		}
		out = append(out, m[j+1:]...)
	}
	return string(out)
}

func (f *fakeTplink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if !strings.HasPrefix(path, "/cgi-bin/luci/;stok=") {
		io.WriteString(w, `<html><script src="js/app.js"></script>HomeNetSSID john@example.com admin/status?form=all</html>`)
		return
	}
	form := r.URL.Query().Get("form")
	pub := []string{f.key.N.Text(16), "10001"}
	if form == "keys" {
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"password": pub}})
		return
	}
	if form == "auth" {
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"seq": 1000, "key": pub}})
		return
	}
	body, _ := io.ReadAll(r.Body)
	vals, _ := url.ParseQuery(string(body))
	sig := f.unrsa(vals.Get("sign"))
	if m := regexp.MustCompile(`k=([0-9a-f]{16})&i=([0-9a-f]{16})`).FindStringSubmatch(sig); m != nil {
		f.aesKey, f.aesIV = []byte(m[1]), []byte(m[2])
	}
	enc, _ := base64.StdEncoding.DecodeString(vals.Get("data"))
	plain, err := aesCBC(f.aesKey, f.aesIV, enc, false)
	if err != nil {
		w.WriteHeader(403)
		return
	}
	send := func(ok bool, data any) {
		j, _ := json.Marshal(map[string]any{"success": ok, "data": data})
		e, _ := aesCBC(f.aesKey, f.aesIV, j, true)
		json.NewEncoder(w).Encode(map[string]string{"data": base64.StdEncoding.EncodeToString(e)})
	}
	if form == "login" {
		q, _ := url.ParseQuery(string(plain))
		if f.unrsa(q.Get("password")) != f.password {
			send(false, map[string]any{"errorcode": "login failed"})
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sysauth", Value: "cafe"})
		send(true, map[string]any{"stok": "0123456789abcdef"})
		return
	}
	if !strings.Contains(path, "stok=0123456789abcdef") {
		w.WriteHeader(403)
		return
	}
	var in map[string]string
	json.Unmarshal(plain, &in)
	op := in["operation"]
	switch form {
	case "all":
		on := "off"
		if f.guest {
			on = "on"
		}
		send(true, map[string]any{"wan_ipv4_ipaddr": "203.0.113.77", "cpu_usage": 0.2, "mem_usage": 0.41, "guest_2g_enable": on, "wireless_2g_enable": "on",
			"wireless_2g_ssid": "HomeNetSSID", "wireless_2g_psk_key": "wifipassword99",
			"access_devices_wireless_host": []map[string]any{{"macaddr": "AA-BB-CC-DD-EE-01", "ipaddr": "192.168.1.23", "hostname": "Johns-iPhone"}},
			"AA-BB-CC-DD-EE-01":            map[string]any{"owner": "john@example.com"}})
	case "upgrade":
		send(true, map[string]any{"model": "Archer AX55", "firmware_version": "1.3.0 Build 2024"})
	case "black_list":
		switch op {
		case "insert":
			var row map[string]string
			json.Unmarshal([]byte(in["new"]), &row)
			f.black = append(f.black, row)
		case "remove":
			f.black = nil
		}
		send(true, f.black)
	case "enable":
		if op == "write" {
			f.acOn = in["enable"] == "on"
		}
		e := "off"
		if f.acOn {
			e = "on"
		}
		send(true, map[string]any{"enable": e})
	case "mode":
		send(true, map[string]any{"access_mode": f.mode})
	case "guest_2g":
		f.guest = in["enable"] == "on"
		send(true, map[string]any{})
	case "system":
	default:
		if form == "reboot" {
			f.reboot = true
		}
		if form == "logout" {
			f.logouts++
		}
		send(form == "reboot" || form == "logout", map[string]any{})
	}
}

func TestTplinkAddon(t *testing.T) {
	// crypto/rsa makes no key as small as the router's real 512 bits; the padding is the same
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeTplink{key: key, password: "hunter2secret", mode: "black"}
	s := httptest.NewServer(f)
	defer s.Close()
	r := newTplink(map[string]string{"url": s.URL, "pass": "hunter2secret"})
	v, err := r.View()
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Items) != 1 || v.Items[0]["cells"].(map[string]any)["name"] != "Johns-iPhone" || !strings.HasPrefix(v.Version, "Archer AX55") {
		t.Fatalf("view: %v %v", v.Version, v.Items)
	}
	mac := []string{"AA:BB:CC:DD:EE:01"}
	if r.Action("block", mac, nil) == nil || r.Action("reboot", nil, nil) == nil || r.Action("wifiOff_wifi2", nil, nil) == nil || f.reboot || len(f.black) != 0 {
		t.Fatal("ran without its word")
	}
	ok := map[string]string{"confirm": "block"}
	f.mode = "white"
	if r.Action("block", mac, ok) == nil || len(f.black) != 0 {
		t.Fatal("changed an allow list")
	}
	f.mode = "black"
	if err := r.Action("block", mac, ok); err != nil || !f.acOn || len(f.black) != 1 || f.black[0]["mac"] != "AA-BB-CC-DD-EE-01" {
		t.Fatal("block", err, f.black)
	}
	if v, _ = r.View(); v.Items[0]["cells"].(map[string]any)["state"] != "Blocked" {
		t.Fatal(v.Items)
	}
	if err := r.Action("unblock", mac, nil); err != nil || len(f.black) != 0 {
		t.Fatal("unblock", err)
	}
	if err := r.Action("guest2On", nil, nil); err != nil || !f.guest {
		t.Fatal("guest", err)
	}
	own := routerOwnMACs
	routerOwnMACs = func() map[string]bool { return map[string]bool{mac[0]: true} }
	defer func() { routerOwnMACs = own }()
	if err := r.Action("wifiOff_wifi2", nil, map[string]string{"confirm": "off"}); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatal("Wi-Fi off from a Wi-Fi host:", err)
	}
	if err := r.Action("reboot", nil, map[string]string{"confirm": "reboot"}); err != nil || !f.reboot {
		t.Fatal("reboot", err)
	}
	d, err := r.Detail("diag", "scan")
	if err != nil {
		t.Fatal(err)
	}
	rep := reportClean(t, d)
	for _, want := range []string{"Archer AX55", "access_devices_wireless_host", "app.js", "admin/status?form=all"} {
		if !strings.Contains(rep, want) {
			t.Errorf("report lacks %s", want)
		}
	}
	for _, secret := range []string{"0123456789abcdef", "cafe\""} {
		if strings.Contains(rep, secret) {
			t.Error("report holds the session", secret)
		}
	}
	r.signOut()
	if f.logouts != 1 || r.stok != "" {
		t.Fatal("did not sign out")
	}
}

func TestTplinkSmallKeyAndWrongPassword(t *testing.T) {
	// a 512-bit modulus, as the router signs with
	n := strings.Repeat("c3", 64)
	if x, err := rsaPKCS1([]byte(strings.Repeat("a", 53)), n, "10001"); err != nil || len(x) != 128 {
		t.Fatal(len(x), err)
	}
	if _, err := hex.DecodeString(n); err != nil {
		t.Fatal(err)
	}
	key, _ := rsa.GenerateKey(rand.Reader, 1024)
	f := &fakeTplink{key: key, password: "other"}
	s := httptest.NewServer(f)
	defer s.Close()
	r := newTplink(map[string]string{"url": s.URL, "pass": "hunter2secret"})
	if _, err := r.View(); err == nil || !strings.Contains(err.Error(), "did not accept") {
		t.Fatal(err)
	}
	d, _ := r.Detail("diag", "scan")
	if rep := reportClean(t, d); !strings.Contains(rep, "login failed") {
		t.Error("the router's error code is missing", rep)
	}
}
