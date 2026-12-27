package main

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestRoomRouterPort(t *testing.T) {
	om, ou, oe := rtcUPNPMap, rtcUPNPUnmap, rtcUPNPExtIP
	defer func() { rtcUPNPMap, rtcUPNPUnmap, rtcUPNPExtIP = om, ou, oe }()
	var mapped, removed []int
	rtcUPNPMap = func(ext, in int, proto, desc string) error {
		if ext == rtcUPNPPortMin { // another PC has the first one
			return errors.New("in use (718)")
		}
		mapped = append(mapped, ext)
		return nil
	}
	rtcUPNPUnmap = func(port int, proto string) error { removed = append(removed, port); return nil }
	rtcUPNPExtIP = func() (string, error) { return "203.0.113.7", nil }

	room := rtcUPNPOpen(nil, "test", "test-room")
	if room == nil || room.port <= rtcUPNPPortMin || room.port > rtcUPNPPortMax {
		t.Fatalf("room port: %+v", room)
	}
	var se webrtc.SettingEngine
	guest := rtcUPNPOpen(&se, "test", "test-room")
	if guest == nil || guest.port != room.port || len(mapped) != 1 {
		t.Fatalf("a guest shares the room's port: %+v, mapped %v", guest, mapped)
	}
	sdp := guest.advertise("m=application\r\na=candidate:1 1 udp 1 192.168.1.2 5 typ host\r\n")
	if !strings.Contains(sdp, "203.0.113.7") || !strings.Contains(sdp, "typ srflx") {
		t.Fatalf("the opened port is not advertised: %q", sdp)
	}
	guest.close()
	guest.close()
	if len(removed) != 0 {
		t.Fatal("removed while the room is open")
	}
	room.close()
	if len(removed) != 1 || removed[0] != room.port {
		t.Fatalf("removed %v", removed)
	}
}

// Two guests of one room connect at the same time through its one port.
func TestRoomPortShared(t *testing.T) {
	om, ou := rtcUPNPMap, rtcUPNPUnmap
	defer func() { rtcUPNPMap, rtcUPNPUnmap = om, ou }()
	rtcUPNPMap = func(int, int, string, string) error { return errors.New("no router") }
	rtcUPNPUnmap = func(int, string) error { return nil }
	room := rtcUPNPOpen(nil, "test", "shared-room")
	if room == nil {
		t.Skip("no port of the range is free")
	}
	defer room.close()
	open := make(chan string, 2)
	for range 2 {
		var se webrtc.SettingEngine
		m := rtcUPNPOpen(&se, "test", "shared-room")
		defer m.close()
		host, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		defer host.Close()
		guest, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		defer guest.Close()
		dc, _ := guest.CreateDataChannel("pad", nil)
		dc.OnOpen(func() { open <- "open" })
		offer, _ := guest.CreateOffer(nil)
		g := webrtc.GatheringCompletePromise(guest)
		guest.SetLocalDescription(offer)
		<-g
		if err := host.SetRemoteDescription(*guest.LocalDescription()); err != nil {
			t.Fatal(err)
		}
		ans, _ := host.CreateAnswer(nil)
		h := webrtc.GatheringCompletePromise(host)
		host.SetLocalDescription(ans)
		<-h
		if !strings.Contains(host.LocalDescription().SDP, " "+strconv.Itoa(m.port)+" typ host") {
			t.Fatalf("not on the room's port:\n%s", host.LocalDescription().SDP)
		}
		if err := guest.SetRemoteDescription(*host.LocalDescription()); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		select {
		case <-open:
		case <-time.After(15 * time.Second):
			t.Fatal("a guest did not connect")
		}
	}
}
