//go:build linux

package main

// The desktop's clipboard on Wayland (labwc, wayfire), through wlr-data-control or its
// ext-data-control successor: no program to install, and the service needs no window or focus.
// Wayland has no stored clipboard: whoever sets it stays connected and hands the text to each
// program that pastes, until something else is copied.

import (
	"errors"
	"io"
	"os"
	"slices"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// setClipboard puts text on the clipboard of the desktop session; false where there is none.
func setClipboard(text string) bool {
	err := errors.New("no Wayland desktop session")
	for _, s := range wlSockets() {
		if err = wlSetClipboard(s, text); err == nil {
			return true
		}
	}
	logf("clipboard: %v", err)
	return false
}

// wlClipboard is one connection to the desktop's clipboard.
type wlClipboard struct {
	w         *wlConn
	seat, mgr uint32
	sync      func(each func(wlMsg)) error // handles events until the requests so far are done
}

func wlDialClipboard(sock string) (*wlClipboard, error) {
	w, err := wlDial(sock)
	if err != nil {
		return nil, err
	}
	w.keepFDs = true
	ok := false
	defer func() {
		if !ok {
			w.c.Close()
		}
	}()
	reg := w.newID()
	w.send(1, 1, (&wlArgs{}).u(reg), -1) // wl_display.get_registry
	sync := func(each func(wlMsg)) error {
		cb := w.newID()
		w.send(1, 0, (&wlArgs{}).u(cb), -1) // wl_display.sync
		dl := time.Now().Add(2 * time.Second)
		for {
			m, err := w.read(dl)
			switch {
			case err != nil:
				return err
			case m.obj == cb:
				return nil
			case m.obj == 1 && m.op == 0:
				return wlError(m)
			}
			each(m)
		}
	}
	var seatName, mgrName uint32
	mgrIface := ""
	if err := sync(func(m wlMsg) {
		if m.obj != reg || m.op != 0 {
			return
		}
		switch iface, _ := wlStr(m.data, 4); iface {
		case "wl_seat":
			seatName = wlU(m.data, 0)
		case "ext_data_control_manager_v1", "zwlr_data_control_manager_v1":
			mgrName, mgrIface = wlU(m.data, 0), iface
		}
	}); err != nil {
		return nil, err
	}
	if mgrIface == "" || seatName == 0 {
		return nil, errors.New("the desktop does not let programs set its clipboard (data-control)")
	}
	bind := func(name uint32, iface string) uint32 {
		id := w.newID()
		w.send(reg, 0, (&wlArgs{}).u(name).s(iface).u(1).u(id), -1)
		return id
	}
	c := &wlClipboard{w: w, sync: sync}
	c.seat, c.mgr = bind(seatName, "wl_seat"), bind(mgrName, mgrIface)
	ok = true
	return c, nil
}

func wlSetClipboard(sock, text string) error {
	c, err := wlDialClipboard(sock)
	if err != nil {
		return err
	}
	w, seat, mgr, sync := c.w, c.seat, c.mgr, c.sync
	ok := false
	defer func() {
		if !ok {
			w.c.Close()
		}
	}()
	src := w.newID()
	w.send(mgr, 0, (&wlArgs{}).u(src), -1) // create_data_source
	for _, t := range []string{"text/plain;charset=utf-8", "text/plain", "UTF8_STRING", "STRING", "TEXT"} {
		w.send(src, 0, (&wlArgs{}).s(t), -1) // offer
	}
	dev := w.newID()
	w.send(mgr, 1, (&wlArgs{}).u(dev).u(seat), -1) // get_data_device
	w.send(dev, 0, (&wlArgs{}).u(src), -1)         // set_selection
	// a program may already ask for the text (clipboard managers do) before the sync is done
	cancelled := false
	handle := func(m wlMsg) {
		if m.obj != src {
			return // what else is copied on this desktop is not read
		}
		switch m.op {
		case 0: // send(mime type, fd)
			if fd := w.takeFD(); fd >= 0 {
				go wlWriteClip(fd, text)
			}
		case 1: // cancelled: something else was copied
			cancelled = true
		}
	}
	if err := sync(handle); err != nil {
		return err
	}
	ok = true
	go func() {
		defer w.c.Close()
		defer w.closeFDs()
		for !cancelled {
			m, err := w.read(time.Time{})
			if err != nil || m.obj == 1 && m.op == 0 {
				return
			}
			handle(m)
		}
	}()
	return nil
}

// wlWriteClip hands the text to the program that pastes; one that stops reading is given up on.
func wlWriteClip(fd int, text string) {
	unix.SetNonblock(fd, true) // so that the deadline works on the pipe
	f := os.NewFile(uintptr(fd), "clipboard")
	defer f.Close()
	f.SetWriteDeadline(time.Now().Add(10 * time.Second))
	f.WriteString(text)
}

// watchClipboard calls got with each new text copied on this desktop, until stop is closed.
func watchClipboard(stop <-chan struct{}, got func(string)) {
	err := errors.New("no Wayland desktop session")
	for _, s := range wlSockets() {
		var c *wlClipboard
		if c, err = wlDialClipboard(s); err == nil {
			wlWatchClip(c, stop, got)
			return
		}
	}
	logf("clipboard: %v", err)
}

func wlWatchClip(c *wlClipboard, stop <-chan struct{}, got func(string)) {
	w := c.w
	done := make(chan struct{})
	defer func() {
		close(done)
		w.c.Close()
		w.closeFDs()
	}()
	go func() {
		select {
		case <-stop:
			w.c.Close() // ends the read below
		case <-done:
		}
	}()
	dev := w.newID()
	w.send(c.mgr, 1, (&wlArgs{}).u(dev).u(c.seat), -1) // get_data_device
	offers := map[uint32][]string{}                    // the kinds each offer comes in
	var current uint32
	changed := false
	handle := func(m wlMsg) {
		if m.obj == dev {
			switch m.op {
			case 0: // data_offer(new id)
				offers[wlU(m.data, 0)] = []string{}
			case 1, 3: // selection, primary_selection
				id := wlU(m.data, 0)
				if m.op == 1 {
					if current != 0 {
						w.send(current, 1, nil, -1) // destroy
						delete(offers, current)
					}
					current, changed = id, true
				} else if id != 0 {
					w.send(id, 1, nil, -1) // what is only marked with the mouse is not wanted
					delete(offers, id)
				}
			}
			return
		}
		if kinds, ok := offers[m.obj]; ok && m.op == 0 { // offer(mime type)
			t, _ := wlStr(m.data, 0)
			offers[m.obj] = append(kinds, t)
		}
	}
	// what is already there when the viewer connects stays here
	if err := c.sync(handle); err != nil {
		return
	}
	changed = false
	for {
		if changed {
			changed = false
			if text, ok := wlReceiveClip(w, current, offers[current]); ok {
				got(text)
			}
		}
		m, err := w.read(time.Time{})
		if err != nil || m.obj == 1 && m.op == 0 {
			return
		}
		handle(m)
	}
}

// wlReceiveClip asks the program that copied for its text.
func wlReceiveClip(w *wlConn, offer uint32, kinds []string) (string, bool) {
	for _, want := range []string{"text/plain;charset=utf-8", "UTF8_STRING", "text/plain"} {
		if !slices.Contains(kinds, want) {
			continue
		}
		var p [2]int
		if unix.Pipe2(p[:], unix.O_CLOEXEC) != nil {
			return "", false
		}
		w.send(offer, 0, (&wlArgs{}).s(want), p[1]) // receive
		unix.Close(p[1])
		unix.SetNonblock(p[0], true) // so that the deadline works on the pipe
		f := os.NewFile(uintptr(p[0]), "clipboard")
		defer f.Close()
		f.SetReadDeadline(time.Now().Add(2 * time.Second))
		b, err := io.ReadAll(io.LimitReader(f, vncClipMax+1))
		return string(b), err == nil && len(b) <= vncClipMax && utf8.Valid(b)
	}
	return "", false
}
