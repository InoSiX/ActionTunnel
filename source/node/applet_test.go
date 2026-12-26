package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuestAppletMissingReturns404(t *testing.T) {
	a := newTestApp(t)
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/guest/applet/ActionTunnelApplet.exe", nil)
	a.hGuestApplet(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when applet exe is absent, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestVoiceTunnelHandlerServesAppletRoute(t *testing.T) {
	a := newTestApp(t)
	h := a.voiceGuestHandler()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/guest/applet/ActionTunnelApplet.exe", nil)
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected voice tunnel handler to route applet (404 when absent), got %d", rr.Code)
	}
}

func TestGuestTunnelHandlerServesAppletRoute(t *testing.T) {
	a := newTestApp(t)
	for _, svc := range []string{"watch", "play"} {
		h := a.guestTunnelHandler(svc)
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/guest/applet/ActionTunnelApplet.exe", nil)
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("expected %s tunnel handler to route applet (404 when absent), got %d", svc, rr.Code)
		}
	}
}
