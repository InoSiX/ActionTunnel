package main

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
)

// normAddr turns "name", "name:port" or "https://name:port/" into host:port.
func normAddr(addr string) string {
	addr = strings.TrimSpace(addr)
	addr = strings.TrimPrefix(strings.TrimPrefix(addr, "https://"), "http://")
	addr = strings.TrimSuffix(addr, "/")
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(strings.Trim(addr, "[]"), strconv.Itoa(defaultPort))
	}
	return addr
}

// pinnedClient trusts exactly one certificate, by its SHA-256 fingerprint.
func pinnedClient(fp string, t time.Duration) *http.Client {
	fp = strings.ToLower(strings.TrimSpace(fp))
	tc := &tls.Config{InsecureSkipVerify: true, ServerName: peerSNI, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) == 0 {
			return errors.New("no certificate")
		}
		h := sha256.Sum256(raw[0])
		if hex.EncodeToString(h[:]) != fp {
			return errors.New("the device's certificate changed since it was checked; check the address and try again")
		}
		return nil
	}}
	return &http.Client{Timeout: t, Transport: &http.Transport{TLSClientConfig: tc, Proxy: nil, DisableKeepAlives: true, DialContext: (&net.Dialer{Timeout: 6 * time.Second}).DialContext}}
}

type probeResult struct {
	OK       bool   `json:"ok"`
	Address  string `json:"address"`
	Site     string `json:"site,omitempty"`
	SiteID   string `json:"siteId,omitempty"`
	Device   string `json:"device,omitempty"`
	Version  string `json:"version,omitempty"`
	OS       string `json:"os,omitempty"`
	FP       string `json:"fp,omitempty"`
	Ms       int64  `json:"ms,omitempty"`
	NotSite  bool   `json:"notSite,omitempty"`
	Stage    string `json:"stage,omitempty"` // dns, connect, tls, protocol
	Error    string `json:"error,omitempty"`
	Resolved string `json:"resolved,omitempty"`
}

// probeSite is the handshake before sign-in: it confirms that an Action Tunnel
// device in a site answers at the address, and says which step failed if not.
func probeSite(addr string) probeResult {
	addr = normAddr(addr)
	res := probeResult{Address: addr}
	host, port, _ := net.SplitHostPort(addr)
	if net.ParseIP(host) == nil {
		ips, err := net.LookupHost(host)
		if err != nil || len(ips) == 0 {
			res.Stage, res.Error = "dns", fmt.Sprintf("The name %s cannot be found. Check the spelling, or that the dynamic DNS name is up to date.", host)
			return res
		}
		res.Resolved = ips[0]
	}
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 6*time.Second)
	if err != nil {
		res.Stage = "connect"
		var ne net.Error
		switch {
		case errors.As(err, &ne) && ne.Timeout():
			res.Error = fmt.Sprintf("Nothing answered on port %s within 6 seconds. The device may be asleep or off, a firewall may drop the connection, or the router does not forward the port.", port)
		case strings.Contains(err.Error(), "refused"):
			res.Error = fmt.Sprintf("The address answered but refused port %s. Action Tunnel is not running there, or listens on another port.", port)
		default:
			res.Error = "Cannot connect: " + err.Error()
		}
		return res
	}
	conn.Close()
	var cert []byte
	tc := &tls.Config{InsecureSkipVerify: true, ServerName: peerSNI, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) > 0 {
			cert = raw[0]
		}
		return nil
	}}
	cl := &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{TLSClientConfig: tc, Proxy: nil, DisableKeepAlives: true}}
	resp, err := cl.Get("https://" + addr + "/api/status")
	if err != nil {
		res.Stage = "tls"
		res.Error = "Something answers on port " + port + ", but not as an Action Tunnel device (" + err.Error() + ")."
		return res
	}
	defer resp.Body.Close()
	res.Ms = time.Since(start).Milliseconds()
	var st struct {
		Setup                                     bool
		Name, Node, Site, SiteID, Version, OS, FP string
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&st) != nil || st.Node == "" {
		res.Stage, res.Error = "protocol", "A web server answers at this address, but it is not Action Tunnel. Check the port."
		return res
	}
	h := sha256.Sum256(cert)
	res.FP = hex.EncodeToString(h[:])
	res.Device, res.Version, res.OS = st.Name, st.Version, st.OS
	if st.Setup || st.SiteID == "" {
		res.NotSite = true
		res.Stage, res.Error = "protocol", fmt.Sprintf("%s answers, but it is not set up yet, so there is no cluster to join. Create the cluster on one device first.", st.Name)
		return res
	}
	res.OK, res.Site, res.SiteID = true, st.Site, st.SiteID
	return res
}

func (a *App) hSetupProbe(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-AT") != "1" {
		fail(w, 403, "missing request header")
		return
	}
	var in struct{ Address, Code string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	if a.inSite() {
		a.mu.Unlock()
		fail(w, 409, "this device is already set up")
		return
	}
	if err := a.checkSetupCode(r, in.Code); err != nil {
		a.mu.Unlock()
		fail(w, 403, err.Error())
		return
	}
	a.mu.Unlock()
	if strings.TrimSpace(in.Address) == "" {
		fail(w, 400, "enter an address")
		return
	}
	writeJSON(w, 200, probeSite(in.Address))
}

// joinPayload is what the join QR code holds: where the site answers and the
// certificate to expect there. It holds no secret; signing in is still required.
type joinPayload struct {
	AT   string   `json:"at"` // "join"
	Site string   `json:"site"`
	Dev  string   `json:"dev"`
	Addr []string `json:"a"`
	FP   string   `json:"fp"`
}

func (a *App) hJoinQR(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	p := joinPayload{AT: "join", Site: a.node.SiteName, Dev: a.node.Name, FP: a.certFP}
	for _, n := range localNets() {
		p.Addr = append(p.Addr, net.JoinHostPort(n.IP, strconv.Itoa(a.node.Port)))
	}
	p.Addr = append(p.Addr, a.publicAddrs()...)
	a.mu.Unlock()
	b, _ := json.Marshal(p)
	png, _ := qrcode.Encode(string(b), qrcode.Medium, 320)
	writeJSON(w, 200, map[string]any{"payload": string(b), "png": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
}
