package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// ---------- http:// typed at an HTTPS port ----------
//
// The web ports speak HTTPS only. A browser given "192.168.1.10:47110" tries plain HTTP
// and used to get "Client sent an HTTP request to an HTTPS server". It is now redirected to
// the same address with https://.

var errPlainHTTP = errors.New("plain HTTP on an HTTPS port: redirected")

type upgradeListener struct{ net.Listener }

func (l upgradeListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &upgradeConn{Conn: c}, nil // looked at on the first read, not here: Accept must not block
}

type upgradeConn struct {
	net.Conn
	seen bool
}

func (c *upgradeConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if c.seen || n == 0 {
		return n, err
	}
	c.seen = true
	// a TLS record starts with 0x14-0x17, an HTTP request with its method in capitals
	if p[0] < 'A' || p[0] > 'Z' {
		return n, err
	}
	c.redirect(append([]byte(nil), p[:n]...))
	return 0, errPlainHTTP
}

func (c *upgradeConn) redirect(first []byte) {
	rd := io.LimitReader(io.MultiReader(bytes.NewReader(first), c.Conn), 16<<10)
	req, err := http.ReadRequest(bufio.NewReader(rd)) // the server's header deadline applies
	if err != nil {
		return
	}
	u, err := url.Parse("https://" + req.Host)
	if err != nil || u.Host != req.Host || u.Hostname() == "" || u.User != nil {
		return
	}
	path := req.URL.RequestURI()
	if !strings.HasPrefix(path, "/") {
		path = "/"
	}
	// 307, not 301: browsers do not remember it, and the method is kept
	io.WriteString(c.Conn, "HTTP/1.1 307 Temporary Redirect\r\nLocation: https://"+u.Host+path+
		"\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
}
