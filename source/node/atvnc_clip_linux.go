//go:build linux

package main

// The desktop's clipboard on Wayland (labwc, wayfire), through wlr-data-control or its
// ext-data-control successor: no program to install, and the service needs no window or focus.
// Wayland has no stored clipboard: whoever sets it stays connected and hands the text to each
// program that pastes, until something else is copied.

import (
	"errors"
	"os"
	"time"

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

func wlSetClipboard(sock, text string) error {
	w, err := wlDial(sock)
	if err != nil {
		return err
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
	var seat, seatName, mgr, mgrName uint32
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
		return err
	}
	if mgrIface == "" || seatName == 0 {
		return errors.New("the desktop does not let programs set its clipboard (data-control)")
	}
	bind := func(name uint32, iface string) uint32 {
		id := w.newID()
		w.send(reg, 0, (&wlArgs{}).u(name).s(iface).u(1).u(id), -1)
		return id
	}
	seat, mgr = bind(seatName, "wl_seat"), bind(mgrName, mgrIface)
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
