package main

// Router ports (UPnP) for Play Together rooms and controller connections.
//
// Each activity takes a UDP port of its own from a short range nothing else here uses: every
// Play Together room, voice chat, voice screen share and the controller connections. A room
// takes its port when it opens; every connection of that activity shares it (Pion's UDP mux), and it is closed and
// removed from the router when the room ends. A port that is taken, on this PC or on the
// router (another PC's room), is passed over for the next one.
//
// The number reaches a guest only inside the connection details (SDP) of their own call:
// their browser needs it to connect. It is never part of a page or a link.

import (
	"io"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/pion/webrtc/v4"
)

const (
	rtcUPNPPortMin = 47300
	rtcUPNPPortMax = 47320 // 21 ports: one for each activity at a time
)

// replaced by the tests, which leave the router alone
var (
	rtcUPNPMap   = upnpMapKept
	rtcUPNPUnmap = upnpUnmap
	rtcUPNPExtIP = upnpExternalIP
)

type rtcRoomPort struct {
	conn   *net.UDPConn
	mux    io.Closer
	port   int
	extIP  string // the router's public address; "" when not mapped or not public
	mapped bool
	refs   int
}

var (
	rtcUPNPMu    sync.Mutex
	rtcRoomPorts = map[string]*rtcRoomPort{}
	rtcRoomMux   = map[string]func(*webrtc.SettingEngine){}
)

// rtcUPNPMapping is one holder's share of a room's port.
type rtcUPNPMapping struct {
	key    string
	port   int
	extIP  string
	mapped bool
	once   sync.Once
}

// rtcUPNPOpen takes a share of the room's port, opening it for the first holder. se (nil for
// the room itself, which only keeps the port open) is set to use it. Nil when no port of the
// range could be had: Pion then finds its own way (STUN, relay).
func rtcUPNPOpen(se *webrtc.SettingEngine, desc string, roomID ...string) *rtcUPNPMapping {
	room := desc // callers with no room of their own share one port per purpose
	if len(roomID) > 0 {
		room = roomID[0]
	}
	rtcUPNPMu.Lock()
	defer rtcUPNPMu.Unlock()
	p := rtcRoomPorts[room]
	if p == nil {
		if p = rtcUPNPNewPort(room, desc); p == nil {
			logf("router port: none of UDP %d-%d is free for %s (in use here: %s); connecting without one", rtcUPNPPortMin, rtcUPNPPortMax, desc, rtcPortsHeld())
			return nil
		}
		rtcRoomPorts[room] = p
	}
	p.refs++
	if se != nil {
		rtcRoomMux[room](se)
	}
	return &rtcUPNPMapping{key: room, port: p.port, extIP: p.extIP, mapped: p.mapped}
}

// rtcUPNPNewPort is called with rtcUPNPMu held.
func rtcUPNPNewPort(room, desc string) *rtcRoomPort {
	for port := rtcUPNPPortMin; port <= rtcUPNPPortMax; port++ {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
		if err != nil {
			continue // in use on this PC
		}
		err = rtcUPNPMap(port, port, "UDP", desc)
		if err != nil && strings.Contains(err.Error(), "718") {
			conn.Close() // the router has it for another device
			continue
		}
		mux := webrtc.NewICEUDPMux(nil, conn)
		rtcRoomMux[room] = func(se *webrtc.SettingEngine) { se.SetICEUDPMux(mux) }
		p := &rtcRoomPort{conn: conn, mux: mux, port: port}
		if err != nil {
			logf("router port: UDP %d not mapped (%v); using direct/STUN/relay", port, err)
			return p
		}
		p.mapped = true
		if ip, err := rtcUPNPExtIP(); err == nil && publicIPv4(ip) {
			p.extIP = ip
		}
		logf("router port: opened UDP %d for %s", port, desc)
		return p
	}
	return nil
}

func publicIPv4(s string) bool {
	ip := net.ParseIP(s).To4()
	if ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return false
	}
	return !(ip[0] == 100 && ip[1]&0xC0 == 64) // carrier NAT
}

// close gives the share back; the last one out removes the port from the router.
func (m *rtcUPNPMapping) close() {
	if m == nil {
		return
	}
	m.once.Do(func() {
		rtcUPNPMu.Lock()
		defer rtcUPNPMu.Unlock()
		p := rtcRoomPorts[m.key]
		if p == nil {
			return
		}
		if p.refs--; p.refs > 0 {
			return
		}
		delete(rtcRoomPorts, m.key)
		delete(rtcRoomMux, m.key)
		_ = p.mux.Close()
		_ = p.conn.Close()
		if p.mapped {
			// under the lock: a new room must not map this port and then lose it to this removal
			if err := rtcUPNPUnmap(p.port, "UDP"); err != nil {
				logf("router port: UDP %d not removed: %v", p.port, err)
			}
		}
	})
}

// upnpMapKept maps the port and keeps renewing it, so a long room does not lose it.
func upnpMapKept(ext, internal int, proto, desc string) error {
	err := upnpMapExact(ext, internal, proto, desc)
	if err == nil {
		upnpKeepAdd(ext, proto, desc)
	}
	return err
}

// advertise adds the router's address and port to an answer, so the other side tries the
// opened port first. Pion itself only lists this PC's own addresses for a shared port.
func (m *rtcUPNPMapping) advertise(sdp string) string {
	if m == nil || m.extIP == "" {
		return sdp
	}
	i := strings.Index(sdp, "a=candidate:")
	if i < 0 {
		return sdp
	}
	line := "a=candidate:842163049 1 udp 1694498815 " + m.extIP + " " + strconv.Itoa(m.port) +
		" typ srflx raddr 0.0.0.0 rport 0\r\n"
	return sdp[:i] + line + sdp[i:]
}
