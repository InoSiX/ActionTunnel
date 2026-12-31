package main

// ---------- Through the Cluster Master when a device cannot reach another (0.7.2) ----------
//
// Devices talk to each other directly whenever they can. When a device cannot open a
// connection to another one (a router or firewall between them, another network), it opens
// one to the Cluster Master instead and asks it to pass the bytes on to that device. The
// TLS session still runs end to end, pinned to the far device's certificate, so the Cluster
// Master carries the traffic without being able to read or change it. Every call between
// devices uses this: commands, Files, transfers and jobs, sync and presence.
//
// A device that needed the Cluster Master is tried directly again after two minutes, so the
// direct path is used again as soon as it works.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	hopApp  atomic.Pointer[App]
	hopNeed sync.Map // node ID -> time.Time the direct path last failed
	hopUsed sync.Map // node ID -> time.Time of the last connection through the Cluster Master
)

// peerDial: direct first; through the Cluster Master when the direct connection fails.
func peerDial(id string) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 4 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		a := hopApp.Load()
		if a != nil { // an away device: over the link it keeps to the Cluster Master (awaylink.go)
			if c, linked, err := a.linkDial(ctx, id); linked && err == nil {
				return c, nil
			}
			a.mu.Lock()
			away := a.linkedLocked(id)
			a.mu.Unlock()
			if away {
				if c, err := a.hopDial(ctx, id); err == nil {
					return c, nil
				}
			}
		}
		if t, ok := hopNeed.Load(id); ok && time.Since(t.(time.Time)) < 2*time.Minute && a != nil {
			if c, err := a.hopDial(ctx, id); err == nil {
				return c, nil
			}
			hopNeed.Delete(id)
		}
		c, err := d.DialContext(ctx, network, addr)
		if err == nil || a == nil || ctx.Err() != nil {
			if err == nil {
				if _, was := hopNeed.LoadAndDelete(id); was {
					logf("peer: %s answers directly again", a.nodeNameSafe(id))
				}
			}
			return c, err
		}
		if hc, herr := a.hopDial(ctx, id); herr == nil {
			if _, was := hopNeed.Swap(id, time.Now()); !was {
				logf("peer: %s is not reachable directly (%v); going through the Cluster Master", a.nodeNameSafe(id), err)
			}
			return hc, nil
		}
		return nil, err
	}
}

type hopConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *hopConn) Read(b []byte) (int, error) { return c.r.Read(b) }

// hopDial opens a byte stream to another device through the Cluster Master.
func (a *App) hopDial(ctx context.Context, target string) (net.Conn, error) {
	a.mu.Lock()
	master, self := a.relayHolder(), a.node.NodeID
	a.mu.Unlock()
	if master == "" || master == self || master == target {
		return nil, errors.New("no Cluster Master to pass through")
	}
	c, _, err := a.upgradeToMaster(ctx, master, "/api/peer/hop?to="+url.QueryEscape(target))
	if err == nil {
		hopUsed.Store(target, time.Now())
	}
	return c, err
}

// upgradeToMaster opens a connection to the Cluster Master and turns the signed request for
// path into a plain byte stream. status is the Master's answer, 0 when there was none.
func (a *App) upgradeToMaster(ctx context.Context, master, path string) (net.Conn, int, error) {
	a.mu.Lock()
	m := decode[NodeRec](a.recGet("node", master))
	maddr := a.addrs[master]
	a.mu.Unlock()
	if m == nil {
		return nil, 0, errors.New("no Cluster Master to pass through")
	}
	if maddr == "" {
		_, ad, err := a.peerClient(master, 10*time.Second)
		if err != nil {
			return nil, 0, err
		}
		maddr = ad
	}
	raw, err := (&net.Dialer{Timeout: 4 * time.Second, KeepAlive: 30 * time.Second}).DialContext(ctx, "tcp", maddr)
	if err != nil {
		return nil, 0, err
	}
	fp, next := m.CertFP, m.NextFP
	tc := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, ServerName: peerSNI, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"},
		VerifyPeerCertificate: func(rc [][]byte, _ [][]*x509.Certificate) error {
			if len(rc) == 0 {
				return errors.New("no certificate")
			}
			h := sha256.Sum256(rc[0])
			if got := hex.EncodeToString(h[:]); fp != "" && got != fp && (next == "" || got != next) {
				return errors.New("the Cluster Master's certificate does not match the cluster record")
			}
			return nil
		}})
	tc.SetDeadline(time.Now().Add(10 * time.Second))
	if err := tc.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, 0, err
	}
	req, _ := http.NewRequest("GET", "https://"+maddr+path, nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "at-hop")
	a.signPeer(req)
	if err := req.Write(tc); err != nil {
		tc.Close()
		return nil, 0, err
	}
	br := bufio.NewReader(tc)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		tc.Close()
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		resp.Body.Close()
		tc.Close()
		return nil, resp.StatusCode, fmt.Errorf("the Cluster Master could not pass the connection on (%s)", resp.Status)
	}
	tc.SetDeadline(time.Time{})
	return &hopConn{Conn: tc, r: br}, resp.StatusCode, nil
}

// GET /api/peer/hop?to=ID on the Cluster Master: passes a device's connection on to another.
func (a *App) hPeerHop(w http.ResponseWriter, r *http.Request) {
	from, target := r.Header.Get("X-AT-From"), r.URL.Query().Get("to")
	a.mu.Lock()
	ok := a.inSite() && from != "" && a.peerOK(from, r)
	if ok && !a.peerEpochOK(r) {
		a.mu.Unlock()
		fail(w, 409, errBehindRecovery)
		return
	}
	if ok && a.lockedLocked() != nil {
		a.mu.Unlock()
		fail(w, 423, lockMsg)
		return
	}
	known := a.recGet("node", target) != nil
	self := a.node.NodeID
	a.mu.Unlock()
	if !ok {
		fail(w, 401, "node authentication failed")
		return
	}
	if !known || target == from || target == self {
		fail(w, 400, "no such device to pass on to")
		return
	}
	up, linked, err := a.linkDial(r.Context(), target)
	if !linked {
		var addr string
		if _, addr, err = a.peerClient(target, 10*time.Second); err != nil {
			fail(w, 502, err.Error())
			return
		}
		up, err = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).Dial("tcp", addr)
	}
	if err != nil {
		a.markReach(target, false)
		fail(w, 502, "the Cluster Master cannot reach that device either: "+err.Error())
		return
	}
	conn, rw, err := hijack(w)
	if err != nil {
		up.Close()
		fail(w, 500, err.Error())
		return
	}
	// 0.7.4 (open question 14): the bytes stay end-to-end encrypted, so what passes through is
	// logged as a connection: which device to which, how much each way, how long. Each request
	// in it is logged (and audited) by the device that answers it.
	t0 := time.Now()
	cu, cd := &hopCountConn{ReadWriteCloser: up}, &hopCountReader{r: rw}
	logf("hop: %s -> %s opened", a.nodeNameSafe(from), a.nodeNameSafe(target))
	pipe(conn, cd, cu)
	logf("hop: %s -> %s closed after %s: %d bytes there, %d back", a.nodeNameSafe(from), a.nodeNameSafe(target),
		time.Since(t0).Round(time.Second), cd.n.Load(), cu.n.Load())
}

type hopCountReader struct {
	r io.Reader
	n atomic.Int64
}

func (c *hopCountReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n.Add(int64(n))
	return n, err
}

type hopCountConn struct {
	io.ReadWriteCloser
	n atomic.Int64
}

func (c *hopCountConn) Read(b []byte) (int, error) {
	n, err := c.ReadWriteCloser.Read(b)
	c.n.Add(int64(n))
	return n, err
}

// hopping: devices reached through the Cluster Master in the last two minutes (for diagnostics).
func hopping() map[string]int64 {
	out := map[string]int64{}
	hopUsed.Range(func(k, v any) bool {
		if t := v.(time.Time); time.Since(t) < 2*time.Minute {
			out[k.(string)] = t.Unix()
		}
		return true
	})
	return out
}

func (a *App) nodeNameSafe(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n := decode[NodeRec](a.recGet("node", id)); n != nil {
		return n.Name
	}
	return id
}

// hopJanitor: idle connections that go through the Cluster Master are closed every two
// minutes, so the next call tries the direct path again (a transfer in progress is not cut).
func hopJanitor() {
	for {
		time.Sleep(60 * time.Second)
		hopNeed.Range(func(k, v any) bool {
			if time.Since(v.(time.Time)) < 2*time.Minute {
				return true
			}
			id := k.(string)
			peerTransports.Lock()
			for key, t := range peerTransports.m {
				if strings.HasPrefix(key, id+"|") {
					t.CloseIdleConnections()
				}
			}
			peerTransports.Unlock()
			return true
		})
	}
}
