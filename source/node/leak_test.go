package main

import (
	"crypto/tls"
	"testing"
)

// Each call to a peer must reuse its transport: a new transport per call kept a
// connection open forever (the relay holder ran out of open files in 0.6.5).
func TestPeerTransportReused(t *testing.T) {
	tc := &tls.Config{}
	a, b := peerTransport("n1", "fp", "", tc), peerTransport("n1", "fp", "", tc)
	if a != b {
		t.Fatal("a new transport per call")
	}
	if a.IdleConnTimeout == 0 {
		t.Fatal("idle connections must time out")
	}
	if c := peerTransport("n1", "fp2", "", tc); c == a {
		t.Fatal("a new certificate needs a new transport")
	}
	if _, old := peerTransports.m["n1|fp|"]; old {
		t.Fatal("the transport for the old certificate was kept")
	}
}

func TestInstalledExeStripsOld(t *testing.T) {
	for in, want := range map[string]string{"/x/actiontunnel.old.old.old": "/x/actiontunnel", "/x/actiontunnel.new": "/x/actiontunnel", "/x/actiontunnel": "/x/actiontunnel"} {
		got := in
		for {
			if s, ok := cutSuffixAny(got); ok {
				got = s
				continue
			}
			break
		}
		if got != want {
			t.Errorf("%s -> %s, want %s", in, got, want)
		}
	}
}
