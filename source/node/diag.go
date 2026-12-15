package main

// ---------- "Check connection" for one device (0.6.2) ----------
//
// Answers "why does this device not show up / why can it not be reached". The device
// that answers the app (normally the relay holder) tries every address it knows for
// the device, one by one, and says what happened at each: no answer, refused, a
// different device answered (two PCs behind one router on the same outside port),
// a certificate that does not match, or fine. It adds what the device itself last
// reported (its connection mode, its router port mapping and the router's error) and
// turns it all into plain advice.

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type diagProbe struct {
	Addr   string `json:"addr"`
	Kind   string `json:"kind"` // lan, ddns, public
	OK     bool   `json:"ok"`
	Result string `json:"result"`
	Ms     int64  `json:"ms"`
}

func (a *App) hDiagNode(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	a.mu.Lock()
	n := decode[NodeRec](a.recGet("node", id))
	if n == nil {
		a.mu.Unlock()
		fail(w, 404, "unknown device")
		return
	}
	me, holder := a.node.NodeID, a.relayHolder()
	myName := a.node.Name
	dn := a.ddnsForLocked(n)
	seen, lastSeen, notAns := a.isSeen(id), a.online[id], a.notAnswering(id)
	cached := a.addrs[id]
	names := map[string]string{}
	for _, rr := range a.recList("node") {
		if x := decode[NodeRec](rr); x != nil {
			names[rr.ID] = x.Name
		}
	}
	a.mu.Unlock()
	out := map[string]any{"id": id, "name": n.Name, "checkedBy": myName, "checkedByHolder": me == holder, "version": n.Version, "os": n.OS,
		"mode": n.Mode, "port": n.Port, "outsidePort": n.outsidePort(), "ddns": dn, "ownDdns": n.DDNS, "publicIp": n.PublicIP, "upnp": n.UPnP,
		"seen": seen, "lastSeen": unixOr0(lastSeen), "notAnswering": notAns, "cachedAddr": cached, "isHolder": id == holder, "time": time.Now().Unix()}
	lan := []string{}
	for _, x := range n.Nets {
		lan = append(lan, x.IP)
	}
	out["lanAddrs"] = lan
	if id == me {
		out["self"] = true
		out["probes"] = []diagProbe{}
		out["advice"] = []string{"This is the device answering you, so it is reachable. Ask from another device to test the way in from outside."}
		writeJSON(w, 200, out)
		return
	}
	fp, next := n.CertFP, n.NextFP
	type cand struct{ addr, kind string }
	cands := []cand{}
	for _, ip := range lan {
		cands = append(cands, cand{net.JoinHostPort(ip, strconv.Itoa(n.Port)), "lan"})
	}
	if dn != "" {
		cands = append(cands, cand{net.JoinHostPort(dn, strconv.Itoa(n.outsidePort())), "ddns"})
	}
	if n.PublicIP != "" {
		cands = append(cands, cand{net.JoinHostPort(n.PublicIP, strconv.Itoa(n.outsidePort())), "public"})
	}
	probes := make([]diagProbe, len(cands))
	done := make(chan struct{}, len(cands))
	for i, cd := range cands {
		go func(i int, cd cand) {
			probes[i] = probeNode(cd.addr, cd.kind, id, fp, next, names)
			done <- struct{}{}
		}(i, cd)
	}
	for range cands {
		<-done
	}
	out["probes"] = probes
	// advice
	adv := []string{}
	anyOK, lanOK, outOK, wrong := false, false, false, ""
	for _, p := range probes {
		if p.OK {
			anyOK = true
			if p.Kind == "lan" {
				lanOK = true
			} else {
				outOK = true
			}
		}
		if strings.HasPrefix(p.Result, "a different device answered") && p.Kind != "lan" {
			wrong = p.Result
		}
	}
	switch {
	case len(lan) == 0 && n.PublicIP == "" && dn == "":
		adv = append(adv, n.Name+" has not reported any address yet. It joined, but has not been online since: start it (or wake it) and check that the Action Tunnel service runs on it.")
	case !anyOK && !seen:
		adv = append(adv, fmt.Sprintf("%s does not answer at any address and sends no signs of life on the home network. It is asleep, off, or its Action Tunnel service is not running. Last seen: %s.", n.Name, agoText(lastSeen)))
	case !anyOK && seen:
		adv = append(adv, fmt.Sprintf("%s sends signs of life but refuses connections on port %d. On a Windows PC, set the network to Private (Settings › Network & internet) or allow Action Tunnel in the firewall.", n.Name, n.Port))
	}
	if lanOK && !outOK && (dn != "" || n.PublicIP != "") && n.Mode == "direct" {
		adv = append(adv, fmt.Sprintf("%s answers at home but not from the internet. In direct mode the router must pass TCP %d to it.", n.Name, n.outsidePort()))
	}
	if wrong != "" {
		adv = append(adv, wrong+". Several devices behind one router need different outside ports. With UPnP on, 0.6.2 picks a free one by itself after the next check (Settings › Connection › Check again on "+n.Name+"); without UPnP, forward another port (e.g. "+strconv.Itoa(n.Port+1)+") to it and enter it as the outside port.")
	}
	if n.DoubleNAT {
		adv = append(adv, n.Name+" sits behind two routers (double NAT). UPnP only opens ports on the inner one, so from the internet nothing gets through. Forward the ports on the outer router to the inner router, or set the inner router to access-point mode.")
	}
	if id == holder || n.Mode == "direct" {
		if c := splitPathConflict(n, id == holder); c != nil { // 0.8.2
			adv = append(adv, c.Text+" "+c.Fix)
		}
	}
	if n.UPnP != "" && n.UPnP != "ok" {
		adv = append(adv, n.Name+"'s router refused the port mapping: "+n.UPnP+". Turn UPnP on in the router, or forward the port by hand.")
	}
	if n.Mode == "relay" && id != holder {
		adv = append(adv, fmt.Sprintf("%s uses relay mode: apps reach it through %s (the Cluster Master), which must reach it on the home network. Away from home that is the normal way in, so the LAN results above matter most.", n.Name, names[holder]))
	}
	if n.Mode == "lan" {
		adv = append(adv, n.Name+" is set to Home network only: nothing from the internet is accepted, by design.")
	}
	if anyOK && notAns {
		adv = append(adv, "It answers now. The cluster had marked it as not answering in the last 90 seconds; that clears on its own.")
	}
	if anyOK && len(adv) == 0 {
		adv = append(adv, "Everything answers as it should.")
	}
	out["advice"] = adv
	// a fresh address for later calls, when one worked
	for _, p := range probes {
		if p.OK {
			a.mu.Lock()
			a.addrs[id] = p.Addr
			delete(a.unreach, id)
			a.mu.Unlock()
			break
		}
	}
	writeJSON(w, 200, out)
}

func agoText(t time.Time) string {
	if t.IsZero() {
		return "never since this device started"
	}
	return time.Since(t).Round(time.Second).String() + " ago"
}

// probeNode connects to one address and asks it who it is.
func probeNode(addr, kind, want, fp, next string, names map[string]string) diagProbe {
	p := diagProbe{Addr: addr, Kind: kind}
	t0 := time.Now()
	certBad := false
	tc := &tls.Config{InsecureSkipVerify: true, ServerName: peerSNI, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) == 0 {
			return errors.New("no certificate")
		}
		h := sha256.Sum256(raw[0])
		if got := hex.EncodeToString(h[:]); fp != "" && got != fp && (next == "" || got != next) {
			certBad = true
		}
		return nil
	}}
	cl := &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{TLSClientConfig: tc, Proxy: nil, DisableKeepAlives: true, DialContext: (&net.Dialer{Timeout: 4 * time.Second}).DialContext}}
	resp, err := cl.Get("https://" + addr + "/api/status")
	p.Ms = time.Since(t0).Milliseconds()
	if err != nil {
		e := err.Error()
		switch {
		case strings.Contains(e, "no such host"):
			p.Result = "the name does not resolve"
		case strings.Contains(e, "refused"):
			p.Result = "connection refused (nothing listens on that port, or a firewall rejects it)"
		case strings.Contains(e, "timeout") || strings.Contains(e, "deadline"):
			p.Result = "no answer (asleep, off, or the router/firewall drops it)"
		case strings.Contains(e, "unreachable"):
			p.Result = "network unreachable from " + "here"
		default:
			p.Result = e
		}
		return p
	}
	defer resp.Body.Close()
	var st struct{ Node, Name, SiteID string }
	json.NewDecoder(resp.Body).Decode(&st)
	switch {
	case st.Node != "" && st.Node != want:
		who := names[st.Node]
		if who == "" {
			who = st.Name
		}
		if who == "" {
			who = "another device"
		}
		p.Result = "a different device answered (" + who + ")"
	case certBad:
		p.Result = "answered, but its certificate does not match the cluster record"
	default:
		p.OK, p.Result = true, "answers ("+strconv.FormatInt(p.Ms, 10)+" ms)"
	}
	return p
}
