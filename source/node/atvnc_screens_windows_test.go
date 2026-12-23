package main

import (
	"context"
	"os"
	"testing"
	"time"
)

// AT_VNC_SCREENS=1 on a PC with monitors: each one alone, then all, is captured at its size.
func TestVNCScreensLive(t *testing.T) {
	if os.Getenv("AT_VNC_SCREENS") == "" {
		t.Skip("needs a desktop")
	}
	cp, err := vncOpenCapture()
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	s := cp.(vncScreenCapturer)
	mons := vncMonitors()
	for _, i := range []int{-1, 0, len(mons) - 1, 1, -1} {
		if i >= len(mons) {
			continue
		}
		s.Show(i)
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		cp.Wait(ctx)
		cancel()
		w, h := cp.Size()
		rs := cp.Copy(make([]byte, w*h*4))
		x, y, dw, dh := s.View()
		n, shown := s.Screens()
		t.Logf("show %d: %dx%d at %d,%d of %dx%d, %d of %d, %d rects, %v, %s", i, w, h, x, y, dw, dh, shown, n, len(rs), time.Since(start), cp.(*vncGDI).using)
		if i >= 0 && (w != mons[i].Dx() || h != mons[i].Dy()) || shown != i || len(rs) == 0 {
			t.Errorf("monitor %d wrong: %v", i, mons)
		}
	}
}
