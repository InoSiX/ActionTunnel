package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// The Add dialog's folder picker: qBittorrent 5 lists folders, older ones cannot.
func TestQbitDirs(t *testing.T) {
	for _, newer := range []bool{true, false} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/api/v2/app/defaultSavePath":
				io.WriteString(w, "/downloads")
			case r.URL.Path == "/api/v2/torrents/categories":
				io.WriteString(w, `{"tv":{"name":"tv","savePath":"/tv"},"x":{"name":"x","savePath":""}}`)
			case r.URL.Path == "/api/v2/app/getDirectoryContent" && newer && r.URL.Query().Get("dirPath") == "/downloads":
				io.WriteString(w, `["/downloads/b","/downloads/A"]`)
			case r.URL.Path == "/api/v2/app/getDirectoryContent":
				http.NotFound(w, r)
			default:
				io.WriteString(w, "v5.0.0")
			}
		}))
		q := &qbit{base: s.URL, cl: s.Client()}
		v, err := q.Detail("", "dirs")
		s.Close()
		if err != nil {
			t.Fatal(err)
		}
		m := v.(map[string]any)
		want := []string{}
		if newer {
			want = []string{"/downloads/A", "/downloads/b"}
		}
		if m["browse"] != newer || m["path"] != "/downloads" || !reflect.DeepEqual(m["dirs"], want) || !reflect.DeepEqual(m["known"], []string{"/tv"}) {
			t.Fatalf("newer=%v: %v", newer, m)
		}
	}
}
