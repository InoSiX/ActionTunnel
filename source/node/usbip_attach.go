package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// usbAttachVia runs a USB/IP client program (usbip-win2's usbip.exe, through run) against a
// one-time listener on this PC that is joined to stream, and returns that connection and what the
// program printed. The two are joined as soon as the program connects: it does not return until
// the other node has answered its import request. 1.0.4 joined them only after it returned, so
// Windows could never use a device: the program waited for an answer and the device stayed
// plugged in and unused on the other PC.
func usbAttachVia(stream io.ReadWriteCloser, mode string, wait time.Duration, run func(ctx context.Context, host string, port int) ([]byte, error)) (net.Conn, string, error) {
	// connected: the program reached the listener, so stream is used up and nothing more is tried
	try := func(host string, port int) (conn net.Conn, out string, connected bool, err error) {
		ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return nil, "", false, err
		}
		got := make(chan net.Conn, 1)
		go func() {
			defer close(got)
			c, err := ln.Accept()
			if err != nil {
				return
			}
			ln.Close()
			usbTune(c, mode)
			go pipe(c, c, stream)
			got <- c
		}()
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		b, err := run(ctx, host, port)
		out = strings.TrimSpace(string(b))
		if ctx.Err() != nil {
			err = errors.New("no answer in time")
		}
		if err == nil {
			select {
			case conn = <-got:
			case <-time.After(2 * time.Second):
			}
		}
		ln.Close()
		if conn == nil {
			conn = <-got // nil unless the program connected before the listener closed
		}
		if err == nil && conn != nil {
			return conn, out, true, nil
		}
		if err == nil {
			err = errors.New("usbip-win2 did not connect")
		}
		if conn != nil {
			conn.Close()
		}
		return nil, "", conn != nil, fmt.Errorf("usbip-win2: %v %s", err, out)
	}
	// usbip.exe's --tcp-port where it has one; else the standard port on a spare loopback address
	port := 0
	if ln, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		port = ln.Addr().(*net.TCPAddr).Port
		ln.Close()
	}
	err := errors.New("no free local port")
	for i := 1; i < 6; i++ {
		p := 3240
		if i == 1 {
			if port == 0 {
				continue
			}
			p = port
		}
		conn, out, connected, e := try(fmt.Sprintf("127.0.0.%d", i), p)
		if e == nil {
			return conn, out, nil
		}
		err = e
		if connected {
			break
		}
	}
	return nil, "", err
}

// usbipWin2Args: --tcp-port is an option of usbip.exe itself, so it goes before "attach"
// (after it, usbip.exe refuses the whole command).
func usbipWin2Args(host string, port int, busid string) []string {
	var args []string
	if port != 3240 {
		args = []string{"--tcp-port", strconv.Itoa(port)}
	}
	return append(args, "attach", "-r", host, "-b", busid)
}

// usbipPortIs: does "usbip.exe port N" say that port holds this attach (and not a later one)?
func usbipPortIs(out, host string, port int, busid string) bool {
	want := "usbip://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/" + busid
	for _, l := range strings.Split(out, "\n") {
		if strings.HasSuffix(strings.TrimSpace(l), want) {
			return true
		}
	}
	return false
}
