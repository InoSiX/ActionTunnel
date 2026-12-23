package main

// Action Tunnel VNC on Windows: the service runs in session 0 and cannot see the desktop, so
// each viewer is served by a helper, this same program, started in the console's session. The
// helper connects back twice on 127.0.0.1: "D <token>" carries the VNC connection, "C <token>"
// takes the settings and reports "shown <minor>" and "end <error>". Nothing here is Windows
// only, so it is tested on every system.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

type vncHelperJob struct {
	Mode     string `json:"mode"`
	Password string `json:"password"`
	Trust    bool   `json:"trust"`
}

// vncViaHelper carries viewer to a helper that start launches with "address/token".
func vncViaHelper(viewer net.Conn, job vncHelperJob, onShown func(int), start func(arg string) (stop func(), err error)) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	token := randHex(16)
	stop, err := start(ln.Addr().String() + "/" + token)
	if err != nil {
		return fmt.Errorf("could not reach the desktop: %v", err)
	}
	defer stop()
	var data, ctl net.Conn
	var ctlR *bufio.Reader
	defer func() {
		for _, c := range []net.Conn{data, ctl} {
			if c != nil {
				c.Close()
			}
		}
	}()
	ln.(*net.TCPListener).SetDeadline(time.Now().Add(15 * time.Second))
	for data == nil || ctl == nil {
		c, err := ln.Accept()
		if err != nil {
			return errors.New("the desktop helper did not start")
		}
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		r := bufio.NewReader(c)
		hello, _ := r.ReadString('\n')
		c.SetReadDeadline(time.Time{})
		switch hello {
		case "D " + token + "\n":
			data = c
		case "C " + token + "\n":
			ctl, ctlR = c, r
		default:
			c.Close()
		}
	}
	b, _ := json.Marshal(job)
	if _, err := ctl.Write(append(b, '\n')); err != nil {
		return err
	}
	vncHelpers.Add(1)
	defer vncHelpers.Add(-1)
	go func() {
		io.Copy(data, viewer)
		data.Close() // the viewer left: the helper ends
	}()
	go func() {
		io.Copy(viewer, data)
		viewer.Close()
	}()
	for {
		line, err := ctlR.ReadString('\n')
		if err != nil {
			return nil
		}
		verb, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		switch verb {
		case "shown":
			if n, err := strconv.Atoi(rest); err == nil && onShown != nil {
				onShown(n)
			}
		case "end":
			if rest != "" {
				return errors.New(rest)
			}
			return nil
		}
	}
}

// vncHelperRun is the helper's side; serve runs the VNC session on the data connection.
func vncHelperRun(arg string, serve func(conn net.Conn, job vncHelperJob, onShown func(int)) error) error {
	addr, token, ok := strings.Cut(arg, "/")
	if !ok || !strings.HasPrefix(addr, "127.0.0.1:") {
		return errors.New("bad helper address")
	}
	dial := func(kind string) (net.Conn, error) {
		c, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			return nil, err
		}
		_, err = fmt.Fprintf(c, "%s %s\n", kind, token)
		return c, err
	}
	data, err := dial("D")
	if err != nil {
		return err
	}
	defer data.Close()
	ctl, err := dial("C")
	if err != nil {
		return err
	}
	defer ctl.Close()
	line, err := bufio.NewReader(ctl).ReadString('\n')
	if err != nil {
		return err
	}
	var job vncHelperJob
	if err := json.Unmarshal([]byte(line), &job); err != nil {
		return err
	}
	err = serve(data, job, func(minor int) { fmt.Fprintf(ctl, "shown %d\n", minor) })
	msg := ""
	if err != nil {
		msg = strings.ReplaceAll(err.Error(), "\n", " ")
	}
	fmt.Fprintf(ctl, "end %s\n", msg)
	return err
}
