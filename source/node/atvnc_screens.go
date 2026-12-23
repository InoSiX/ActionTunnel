package main

// Action Tunnel VNC: one monitor at a time. A viewer told by the device's report that it may
// (VNCBuiltin.Screens) sends the message [0xAD, monitor] (255: all of them). The server then
// captures that monitor only, so the others are never copied or encoded, and tells the viewer
// which monitors there are in the desktop's name (pseudo-encoding DesktopName, -307).
// Other viewers never send it and see every monitor, as before.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
)

const (
	vncMsgScreen    = 0xad
	vncScreenPrefix = "AT-SCREENS:"
)

// vncScreenCapturer is a capturer that can show one monitor.
type vncScreenCapturer interface {
	Screens() (count, shown int) // shown: -1 for all
	Show(i int)
	// View: where the picture's corner is on the whole desktop, and the desktop's size.
	View() (x, y, w, h int)
}

func (f *vncFB) screenCapturer() vncScreenCapturer {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	if !f.running {
		return nil
	}
	s, _ := f.cp.(vncScreenCapturer)
	return s
}

// pointer turns a place in the picture into a place on the whole desktop.
func (f *vncFB) pointer(x, y int) (int, int, int, int) {
	if s := f.screenCapturer(); s != nil {
		ox, oy, w, h := s.View()
		return x + ox, y + oy, w, h
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return x, y, f.w, f.h
}

func vncScreenName(b *bytes.Buffer, count, shown int) {
	j, _ := json.Marshal(map[string]int{"count": count, "shown": shown})
	name := vncScreenPrefix + string(j)
	vncRectHead(b, 0, 0, 0, 0, -307)
	binary.Write(b, binary.BigEndian, uint32(len(name)))
	b.WriteString(name)
}
