package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The webcam is shown only when the camera answers with a picture.
func TestOctoCamLive(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stream":
			w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=f")
		case "/pic":
			w.Header().Set("Content-Type", "image/jpeg")
		default:
			http.Error(w, "no camera", http.StatusBadGateway)
		}
	}))
	defer s.Close()
	for _, c := range []struct {
		snap, stream string
		str, pic     bool
	}{
		{s.URL + "/pic", s.URL + "/stream", true, false},
		{s.URL + "/pic", s.URL + "/gone", false, true},
		{s.URL + "/gone", s.URL + "/gone", false, false},
		{"", "", false, false},
	} {
		str, pic := newOcto(map[string]string{"url": s.URL}).camLive(c.snap, c.stream)
		if str != c.str || pic != c.pic {
			t.Errorf("camLive(%q, %q) = %v, %v", c.snap, c.stream, str, pic)
		}
	}
}
