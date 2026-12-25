package main

// The addresses yt-dlp may reach. It follows whatever a stranger's page names, so it goes
// through a proxy of this process that refuses this computer's own services, the same rule the
// backup's own downloads follow (safeDialControl). Where this device already uses a proxy, that
// one decides, as for the backup's other downloads.

import (
	"crypto/subtle"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

func guardProxy() (addr string, stop func(), err error) {
	if u, _ := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: "example.com"}}); u != nil {
		return "", func() {}, nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	pass := randHex(16)
	srv := &http.Server{Handler: guardHandler("Basic " + base64.StdEncoding.EncodeToString([]byte("at:"+pass))), ReadHeaderTimeout: 30 * time.Second}
	go srv.Serve(l)
	return "http://at:" + pass + "@" + l.Addr().String(), func() { srv.Close() }, nil
}

func guardHandler(auth string) http.Handler {
	dial := &net.Dialer{Timeout: 15 * time.Second, Control: safeDialControl}
	tr := &http.Transport{DialContext: dial.DialContext, ResponseHeaderTimeout: time.Minute}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Proxy-Authorization")), []byte(auth)) != 1 {
			w.Header().Set("Proxy-Authenticate", "Basic")
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		r.Header.Del("Proxy-Authorization")
		if r.Method != http.MethodConnect {
			if r.URL.Scheme != "http" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			r.RequestURI = ""
			resp, err := tr.RoundTrip(r)
			if err != nil {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			defer resp.Body.Close()
			for k, v := range resp.Header {
				w.Header()[k] = v
			}
			w.WriteHeader(resp.StatusCode)
			io.Copy(w, resp.Body)
			return
		}
		up, err := dial.DialContext(r.Context(), "tcp", r.Host)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer up.Close()
		down, buf, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer down.Close()
		io.WriteString(down, "HTTP/1.1 200 Connection established\r\n\r\n")
		go func() {
			io.Copy(up, buf)
			up.Close()
		}()
		io.Copy(down, up)
	})
}
