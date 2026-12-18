package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalStoreMissingPathError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist", "SLOT_2")
	st := &localStore{base: missing, strict: true}
	_, err := st.List("")
	if err == nil {
		t.Fatal("expected error for missing published path")
	}
	var fae *folderAccessError
	if !errors.As(err, &fae) {
		t.Fatalf("expected *folderAccessError, got %T: %v", err, err)
	}
	if fae.Reason != "missing_path" {
		t.Fatalf("expected reason missing_path, got %q", fae.Reason)
	}
	if fae.Path != missing {
		t.Fatalf("expected path %q, got %q", missing, fae.Path)
	}
}

func TestValidateDSMPathsAndNames(t *testing.T) {
	if p, err := validateDSMVolumePath("/volume2/SLOT_2"); err != nil || p != "/volume2/SLOT_2" {
		t.Fatalf("unexpected result for /volume2/SLOT_2: %q, %v", p, err)
	}
	if p, err := validateDSMVolumePath("/volume5/SLOT_5/sub"); err != nil || p != "/volume5/SLOT_5/sub" {
		t.Fatalf("unexpected result for subfolder: %q, %v", p, err)
	}
	for _, bad := range []string{"", "/etc/passwd", "/volume", "/volume1", "/volume1/../etc/passwd", "/volume1/foo\nbar"} {
		if _, err := validateDSMVolumePath(bad); err == nil {
			t.Fatalf("expected error for invalid volume path %q", bad)
		}
	}
	if v, err := validateDSMVolumeRoot("/volume5/"); err != nil || v != "/volume5" {
		t.Fatalf("unexpected result for /volume5/: %q, %v", v, err)
	}
	for _, bad := range []string{"", "/etc", "/volume", "/volume1/SLOT_1"} {
		if _, err := validateDSMVolumeRoot(bad); err == nil {
			t.Fatalf("expected error for invalid volume root %q", bad)
		}
	}
	if n, err := validateDSMShareName("SLOT_5"); err != nil || n != "SLOT_5" {
		t.Fatalf("unexpected result for SLOT_5: %q, %v", n, err)
	}
	for _, bad := range []string{"", ".hidden", "-dash", "a/b", "a\\b", "a..b", "bad:name"} {
		if _, err := validateDSMShareName(bad); err == nil {
			t.Fatalf("expected error for invalid share name %q", bad)
		}
	}
}

func TestSynoGrantSharePermissionAndCreateShare(t *testing.T) {
	var permReq map[string]string
	var createReq map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		api := r.FormValue("api")
		method := r.FormValue("method")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case api == "SYNO.API.Auth" && method == "login":
			w.Write([]byte(`{"success":true,"data":{"sid":"test-sid"}}`))
		case api == "SYNO.Core.Share" && method == "list":
			w.Write([]byte(`{"success":true,"data":{"shares":[{"name":"SLOT_2","vol_path":"/volume2"},{"name":"SLOT_5","vol_path":"/volume5"}]}}`))
		case api == "SYNO.Core.Share" && method == "create":
			createReq = map[string]string{
				"name":      r.FormValue("name"),
				"shareinfo": r.FormValue("shareinfo"),
			}
			w.Write([]byte(`{"success":true,"data":{}}`))
		case api == "SYNO.Core.Share.Permission" && method == "set":
			permReq = map[string]string{
				"name":            r.FormValue("name"),
				"user_group_type": r.FormValue("user_group_type"),
				"permissions":     r.FormValue("permissions"),
			}
			w.Write([]byte(`{"success":true,"data":{}}`))
		default:
			t.Errorf("unexpected DSM API call: %s %s", api, method)
			w.Write([]byte(`{"success":false,"error":{"code":101}}`))
		}
	}))
	defer srv.Close()

	conn := newSyno(map[string]string{"url": srv.URL, "user": "admin", "pass": "secret"})
	if err := conn.GrantSharePermission("/volume2/SLOT_2", "", "ActionTunnel"); err != nil {
		t.Fatalf("GrantSharePermission failed: %v", err)
	}
	if permReq["name"] != "SLOT_2" || permReq["user_group_type"] != "system" {
		t.Fatalf("unexpected permission request: %+v", permReq)
	}
	var perms []map[string]any
	if err := json.Unmarshal([]byte(permReq["permissions"]), &perms); err != nil || len(perms) != 1 || perms[0]["name"] != "ActionTunnel" || perms[0]["is_writable"] != true {
		t.Fatalf("unexpected permissions JSON: %s", permReq["permissions"])
	}

	if err := conn.CreateShare("SLOT_5", "/volume5", "Drive 5", "ActionTunnel"); err != nil {
		t.Fatalf("CreateShare failed: %v", err)
	}
	if createReq["name"] != "SLOT_5" || !strings.Contains(createReq["shareinfo"], `"/volume5"`) {
		t.Fatalf("unexpected create share request: %+v", createReq)
	}
	if permReq["name"] != "SLOT_5" || permReq["user_group_type"] != "system" {
		t.Fatalf("expected CreateShare to grant ActionTunnel permission on SLOT_5, got %+v", permReq)
	}
}

func TestSynologyInstallUIFileValidJSON(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "packaging", "synology", "WIZARD_UIFILES", "install_uifile"))
	if err != nil {
		t.Fatalf("read install_uifile: %v", err)
	}
	var steps []map[string]any
	if err := json.Unmarshal(b, &steps); err != nil {
		t.Fatalf("install_uifile is not valid JSON: %v", err)
	}
	if len(steps) < 3 {
		t.Fatalf("expected at least 3 wizard steps including DSM helper step, got %d", len(steps))
	}
}
