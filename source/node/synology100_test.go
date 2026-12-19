package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeDSM answers the few entry.cgi calls the Synology addon makes.
type fakeDSM struct {
	mu       sync.Mutex
	logins   []map[string]string
	needCode bool
	hib      map[string]string
}

func (f *fakeDSM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	api, method := r.Form.Get("api"), r.Form.Get("method")
	ok := func(d any) { json.NewEncoder(w).Encode(map[string]any{"success": true, "data": d}) }
	bad := func(code int) { json.NewEncoder(w).Encode(map[string]any{"success": false, "error": map[string]any{"code": code}}) }
	f.mu.Lock()
	defer f.mu.Unlock()
	switch api + "." + method {
	case "SYNO.API.Auth.login":
		m := map[string]string{}
		for k := range r.Form {
			m[k] = r.Form.Get(k)
		}
		f.logins = append(f.logins, m)
		switch {
		case m["device_id"] == "DID1":
			ok(map[string]any{"sid": "S2"})
		case m["otp_code"] == "123456":
			d := map[string]any{"sid": "S1"}
			if m["enable_device_token"] == "yes" {
				d["did"] = "DID1"
			}
			ok(d)
		case m["otp_code"] != "":
			bad(404)
		case f.needCode:
			bad(403)
		default:
			ok(map[string]any{"sid": "S0"})
		}
	case "SYNO.Core.System.info":
		ok(map[string]any{"model": "DS920+", "firmware_ver": "DSM 7.2", "up_time": "1:00:00", "sys_temp": 40, "ram_size": 8192})
	case "SYNO.Storage.CGI.Storage.load_info":
		ok(map[string]any{"volumes": []any{map[string]any{"id": "volume_1", "vol_path": "/volume1", "pool_path": "reuse_1", "status": "normal", "size": map[string]any{"total": "2199023255552", "used": "1099511627776"}}},
			"disks":        []any{map[string]any{"id": "sata1", "name": "Drive 1", "temp": 35, "status": "normal"}, map[string]any{"id": "sata2", "name": "Drive 2", "temp": 41, "status": "normal"}, map[string]any{"id": "sata3", "name": "Drive 3", "temp": 50, "status": "normal"}},
			"storagePools": []any{map[string]any{"id": "reuse_1", "disks": []string{"sata1", "sata2"}}}})
	case "SYNO.Core.Package.list":
		ok(map[string]any{"packages": []any{map[string]any{"id": "Plex", "name": "Plex Media Server", "version": "1.40", "additional": map[string]any{"status": "running"}}}})
	case "SYNO.Core.System.ProcessGroup.list":
		ok(map[string]any{"slices": []any{map[string]any{"unit_name": "pkgctl-Plex.service", "cpu_utilization": 125, "memory": 204800, "byte_read_per_sec": 2048}}})
	case "SYNO.Core.Hardware.Hibernation.get":
		ok(map[string]any{"internal_hd_idletime": 20, "sata_deep_sleep": true, "usb_idletime": 0})
	case "SYNO.Core.Hardware.Hibernation.set":
		f.hib = map[string]string{}
		for k := range r.Form {
			f.hib[k] = r.Form.Get(k)
		}
		ok(nil)
	case "SYNO.FileStation.List.list_share":
		ok(map[string]any{"shares": []any{map[string]any{"name": "media", "path": "/media", "isdir": true, "additional": map[string]any{"real_path": "/volume1/media"}},
			map[string]any{"name": "other", "path": "/other", "isdir": true, "additional": map[string]any{"real_path": "/volume2/other"}}}})
	case "SYNO.FileStation.List.list":
		ok(map[string]any{"total": 2, "files": []any{map[string]any{"name": "a.mkv", "path": "/media/a.mkv", "additional": map[string]any{"size": 10}}, map[string]any{"name": "TV", "path": "/media/TV", "isdir": true}}})
	default:
		ok(map[string]any{})
	}
}

func TestSynoCodeAtConnect(t *testing.T) {
	old := hostedDir
	hostedDir = t.TempDir()
	addonTrust.Lock()
	addonTrust.loaded, addonTrust.m = false, nil
	addonTrust.Unlock()
	defer func() { hostedDir = old }()
	f := &fakeDSM{needCode: true}
	srv := httptest.NewServer(f)
	defer srv.Close()
	set := map[string]string{"url": srv.URL, "user": "admin", "pass": "pw"}
	s := newSyno(set)
	v, err := s.View()
	if err != nil || v.Status != "otp" {
		t.Fatalf("want otp view, got %+v %v", v, err)
	}
	// once DSM asked for a code, no more sign-ins until one is given
	s.Poll()
	s.View()
	if len(f.logins) != 1 {
		t.Fatalf("addon kept signing in: %d", len(f.logins))
	}
	if err := s.Action("dsmCode", nil, map[string]string{"code": "000000", "remember": "1"}); err == nil || !strings.Contains(err.Error(), "wrong") {
		t.Fatalf("wrong code: %v", err)
	}
	if err := s.Action("dsmCode", nil, map[string]string{"code": "123456", "remember": "1"}); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.View(); v.Status != "connected" || v.Raw["remembered"] != true {
		t.Fatalf("not connected: %+v", v)
	}
	// a new connection (restart, power buttons) signs in with the remembered device
	s2 := newSyno(set)
	if v, _ := s2.View(); v.Status != "connected" {
		t.Fatalf("remembered device not used: %+v", v)
	}
	if last := f.logins[len(f.logins)-1]; last["device_id"] != "DID1" || last["otp_code"] != "" {
		t.Fatalf("login %v", last)
	}
	// without Remember, no device token is asked for or kept
	s2.Action("dsmForget", nil, nil)
	s3 := newSyno(set)
	if v, _ := s3.View(); v.Status != "otp" {
		t.Fatalf("forgotten device still used: %+v", v)
	}
	s3.Action("dsmCode", nil, map[string]string{"code": "123456"})
	if last := f.logins[len(f.logins)-1]; last["enable_device_token"] != "" {
		t.Fatalf("device token asked without Remember: %v", last)
	}
	if trustGet(srv.URL).Dids["admin"] != "" {
		t.Fatal("token kept without Remember")
	}
}

func TestSynoViewLayout(t *testing.T) {
	f := &fakeDSM{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	s := newSyno(map[string]string{"url": srv.URL, "user": "admin", "pass": "pw"})
	v, err := s.View()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Columns {
		if c["key"] == "kind" || c["key"] == "detail" {
			t.Fatalf("old column %v", c)
		}
	}
	if len(v.Items) != 1 || v.Items[0]["id"] != "pkg:Plex" {
		t.Fatalf("table should hold apps only: %v", v.Items)
	}
	cells := v.Items[0]["cells"].(map[string]any)
	if cells["version"] != "1.40" || cells["cpu"] != "12.5%" || cells["mem"] != "200.0 MB" {
		t.Fatalf("cells %v", cells)
	}
	vols := v.Raw["volumes"].([]map[string]any)
	if len(vols) != 1 || vols[0]["temp"] != 41 || len(vols[0]["disks"].([]map[string]any)) != 2 {
		t.Fatalf("volume box %v", vols)
	}
	tr, err := s.Detail("tree", "vol:/volume1")
	if err != nil || len(tr.(map[string]any)["items"].([]map[string]any)) != 1 {
		t.Fatalf("shares of volume1: %v %v", tr, err)
	}
	d, _ := s.Detail("tree", "dir:/media")
	if it := d.(map[string]any)["items"].([]map[string]any); it[0]["name"] != "TV" {
		t.Fatalf("folders first: %v", it)
	}
	if _, err := s.Detail("tree", "dir:/media/../x/.."); err == nil {
		t.Fatal("dot-dot path accepted")
	}
	if err := s.Action("hibernate", nil, map[string]string{"minutes": "30"}); err != nil {
		t.Fatal(err)
	}
	if f.hib["internal_hd_idletime"] != "30" || f.hib["sata_deep_sleep"] != "true" || f.hib["usb_idletime"] != "0" {
		t.Fatalf("hibernation set %v", f.hib)
	}
}

func TestAddonCertPin(t *testing.T) {
	old := hostedDir
	hostedDir = t.TempDir()
	addonTrust.Lock()
	addonTrust.loaded, addonTrust.m = false, nil
	addonTrust.Unlock()
	defer func() { hostedDir = old }()
	srv := httptest.NewTLSServer(&fakeDSM{})
	defer srv.Close()
	get := func(insecure bool) error {
		s := map[string]string{"url": srv.URL}
		if insecure {
			s["insecure"] = "1"
		}
		cl := &http.Client{Transport: connTransport(s)}
		r, err := cl.Get(srv.URL + "/webapi/entry.cgi")
		if err == nil {
			r.Body.Close()
		}
		return err
	}
	if get(false) == nil {
		t.Fatal("self-signed accepted without pin or insecure")
	}
	if err := get(true); err != nil {
		t.Fatal(err)
	}
	ci, err := addonCertInfo(srv.URL)
	if err != nil || ci["valid"] != false {
		t.Fatalf("cert info %v %v", ci, err)
	}
	trustEdit(srv.URL, func(r *addonTrustRec) { r.Pin = ci["sha256"].(string) })
	if err := get(false); err != nil {
		t.Fatalf("pinned cert refused: %v", err)
	}
	trustEdit(srv.URL, func(r *addonTrustRec) { r.Pin = strings.Repeat("0", 64) })
	if err := get(true); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("wrong pin accepted even with insecure: %v", err)
	}
}
