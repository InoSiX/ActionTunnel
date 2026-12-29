package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

// manyAddrs: a shared port on a PC with four addresses (here all of them really are one socket).
type manyAddrs struct {
	ice.UDPMux
	at net.Addr
}

func (m manyAddrs) GetListenAddresses() []net.Addr {
	var out []net.Addr
	for _, ip := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.4"} {
		out = append(out, &net.UDPAddr{IP: net.ParseIP(ip), Port: m.at.(*net.UDPAddr).Port})
	}
	return out
}

func (m manyAddrs) GetConn(ufrag string, _ net.Addr) (net.PacketConn, error) {
	return m.UDPMux.GetConn(ufrag, m.at)
}

// acceptTime: how long the host takes to accept a guest that starts when the host's own first
// checks are over, and then does what a browser does: ask for its one path again and again, and
// answer the host's checks.
func acceptTime(t *testing.T, wrap func(ice.UDPMux) ice.UDPMux, most time.Duration) time.Duration {
	hc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer hc.Close()
	mux := webrtc.NewICEUDPMux(nil, hc)
	defer mux.Close()
	host, err := ice.NewAgent(&ice.AgentConfig{UDPMux: wrap(manyAddrs{mux, hc.LocalAddr()}), NetworkTypes: []ice.NetworkType{ice.NetworkTypeUDP4}, MulticastDNSMode: ice.MulticastDNSModeDisabled})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	got := make(chan struct{})
	host.OnCandidate(func(c ice.Candidate) {
		if c == nil {
			close(got)
		}
	})
	if err := host.GatherCandidates(); err != nil {
		t.Fatal(err)
	}
	<-got
	hu, hp, _ := host.GetLocalUserCredentials()
	const gu, gp = "guestufrag", "guestpasswordguestpassword"
	ctx, stop := context.WithTimeout(context.Background(), most+2*time.Second)
	defer stop()
	gc, err := net.DialUDP("udp4", nil, hc.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer gc.Close()
	// its address is known from the offer, but nothing answers there until the answer has arrived
	rc, err := ice.NewCandidateHost(&ice.CandidateHostConfig{Network: "udp", Address: "127.0.0.1", Port: gc.LocalAddr().(*net.UDPAddr).Port, Component: 1})
	if err != nil {
		t.Fatal(err)
	}
	host.AddRemoteCandidate(rc)
	const wait = 2 * time.Second
	begin := time.Now().Add(wait)
	go func() {
		b := make([]byte, 1500)
		for {
			n, err := gc.Read(b)
			if err != nil {
				return
			}
			m := &stun.Message{Raw: append([]byte{}, b[:n]...)}
			if time.Now().Before(begin) || m.Decode() != nil || m.Type != stun.BindingRequest {
				continue
			}
			a := gc.LocalAddr().(*net.UDPAddr)
			r, _ := stun.Build(m, stun.BindingSuccess, &stun.XORMappedAddress{IP: a.IP, Port: a.Port}, stun.NewShortTermIntegrity(gp), stun.Fingerprint)
			time.Sleep(5 * time.Millisecond) // the way there and back
			gc.Write(r.Raw)
		}
	}()
	go func() {
		time.Sleep(wait)
		for ctx.Err() == nil {
			r, _ := stun.Build(stun.BindingRequest, stun.TransactionID, stun.NewUsername(hu+":"+gu), ice.UseCandidate(), ice.AttrControlling(1), ice.PriorityAttr(1), stun.NewShortTermIntegrity(hp), stun.Fingerprint)
			gc.Write(r.Raw)
			time.Sleep(100 * time.Millisecond)
		}
	}()
	if _, err := host.Accept(ctx, gu, gp); err != nil {
		return most
	}
	return time.Since(begin)
}

// A PC with several addresses accepts a guest at once.
func TestSharedPortOneReader(t *testing.T) {
	out := make(chan time.Duration, 10)
	for i := 0; i < 10; i++ {
		go func() { out <- acceptTime(t, func(m ice.UDPMux) ice.UDPMux { return oneReader{m} }, 3*time.Second) }()
	}
	for i := 0; i < 10; i++ {
		if d := <-out; d > time.Second {
			t.Errorf("accepted after %v", d)
		}
	}
	mux := oneReader{manyAddrs{at: &net.UDPAddr{Port: 47300}}}
	if n := len(mux.others()); n != 3 {
		t.Fatalf("%d other addresses", n)
	}
	one := mux.GetListenAddresses()[0].(*net.UDPAddr).IP.String() // the first, or this computer's own when it is one of them
	sdp := (&rtcUPNPMapping{port: 47300, also: mux.others}).advertise("m=audio\r\na=candidate:1 1 udp 2130706431 " + one + " 47300 typ host\r\n")
	if strings.Count(sdp, " 47300 typ host") != 4 {
		t.Fatalf("every address is still listed once: %q", sdp)
	}
}
