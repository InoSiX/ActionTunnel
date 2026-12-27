package main

// Dynamic UPnP UDP port forwarding for Play Together (and direct WebRTC) sessions.
//
// Each session binds one UDP port from 49200-49399, attaches it to Pion via
// SetICEUDPMux so all ICE/RTP traffic shares that single port, and asks the
// router (UPnP IGD) to forward that exact external UDP port to this PC. When
// multiple Play Together sessions run at once (on this PC or other PCs on the
// LAN), each picks the next free port automatically so they never collide.

import (
	"fmt"
	"net"
	"strings"
	"sync"

	"github.com/pion/webrtc/v4"
)

const (
	rtcUPNPPortMin = 49200
	rtcUPNPPortMax = 49399
)

var (
	rtcUPNPMu   sync.Mutex
	rtcUPNPUsed = map[int]bool{}
)

type rtcUPNPMapping struct {
	conn   *net.UDPConn
	port   int
	mapped bool
	once   sync.Once
}

// rtcUPNPOpen allocates a free UDP port for a WebRTC session, attaches it to se
// via ICEUDPMux, and attempts to open the same external UDP port via UPnP.
// Returns nil safely if no port could be bound (Pion falls back to normal ICE).
func rtcUPNPOpen(se *webrtc.SettingEngine, desc string) *rtcUPNPMapping {
	for tries := 0; tries < 8; tries++ {
		port, conn := rtcUPNPBindNext()
		if conn == nil {
			return nil
		}
		err := upnpMapExact(port, port, "UDP", desc)
		if err != nil && strings.Contains(err.Error(), "718") {
			// External port is already mapped on the router (e.g. another PC hosting Play Together).
			conn.Close()
			rtcUPNPReleasePort(port)
			continue
		}
		se.SetICEUDPMux(webrtc.NewICEUDPMux(nil, conn))
		if err != nil {
			logf("play together: UPnP UDP %d skipped (%v); using direct/STUN/relay ICE", port, err)
			return &rtcUPNPMapping{conn: conn, port: port, mapped: false}
		}
		logf("play together: UPnP opened UDP %d -> this PC for low-latency direct P2P", port)
		return &rtcUPNPMapping{conn: conn, port: port, mapped: true}
	}
	logf("play together: no free UPnP UDP port in %d-%d; using normal ICE", rtcUPNPPortMin, rtcUPNPPortMax)
	return nil
}

func rtcUPNPBindNext() (int, *net.UDPConn) {
	rtcUPNPMu.Lock()
	defer rtcUPNPMu.Unlock()
	for p := rtcUPNPPortMin; p <= rtcUPNPPortMax; p++ {
		if rtcUPNPUsed[p] {
			continue
		}
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: p})
		if err != nil {
			continue
		}
		rtcUPNPUsed[p] = true
		return p, conn
	}
	return 0, nil
}

func rtcUPNPReleasePort(port int) {
	rtcUPNPMu.Lock()
	delete(rtcUPNPUsed, port)
	rtcUPNPMu.Unlock()
}

func (m *rtcUPNPMapping) close() {
	if m == nil {
		return
	}
	m.once.Do(func() {
		if m.mapped {
			port := m.port
			go func() {
				if err := upnpUnmap(port, "UDP"); err != nil {
					logf("play together: UPnP unmap UDP %d: %v", port, err)
				}
			}()
		}
		if m.conn != nil {
			_ = m.conn.Close()
		}
		rtcUPNPReleasePort(m.port)
	})
}

func (m *rtcUPNPMapping) String() string {
	if m == nil {
		return ""
	}
	return fmt.Sprintf("udp/%d (upnp=%v)", m.port, m.mapped)
}
