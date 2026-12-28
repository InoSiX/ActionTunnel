package main

// ---------- USB over IP: Low Lag over UDP ----------
//
// A Low Lag device's node and the node using it still meet on the authenticated at-tunnel
// (usbUpgrade), then move the data to a WebRTC data channel, which is UDP, set up over that
// tunnel. The tunnel stays open beside it: either one closing ends both. When no UDP path can
// be made, or one side is an older version, the data stays on the tunnel as before.
//
// Raw USB/IP needs every byte in order, so its channel is reliable: a lost packet is sent
// again, as on TCP. A virtual controller's channel is unordered and never retransmits.

import (
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/pion/datachannel"
	"github.com/pion/webrtc/v4"
)

const (
	usbUDPHeader     = "X-AT-UDP"
	usbVirtualHeader = "X-AT-Virtual"
	usbDCChunk       = 16 << 10
	usbDCBacklog     = 256 << 10
)

// usbUpgraded: a tunnel whose far end said what it can do.
type usbUpgraded struct {
	io.ReadWriteCloser
	udp, virtual bool
}

// usbCarriesUDP: webcams stay on TCP, whose throughput their video needs.
func usbCarriesUDP(mode, category string) bool { return mode == usbModeLowLag && category != "camera" }

func usbWriteBlob(w io.Writer, s string) error {
	_, err := w.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(s))), s...))
	return err
}

func usbReadBlob(r io.Reader) (string, error) {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return "", err
	}
	n := binary.BigEndian.Uint32(h[:])
	if n > 64<<10 {
		return "", errors.New("bad USB connection setup")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return string(b), err
}

type usbPeer struct {
	pc     *webrtc.PeerConnection
	port   *rtcUPNPMapping
	opened chan datachannel.ReadWriteCloser
	dc     *webrtc.DataChannel
}

func usbNewPeer(ice []webrtc.ICEServer, openPort bool) (*usbPeer, error) {
	se := webrtc.SettingEngine{}
	se.DetachDataChannels()
	se.SetICETimeouts(5*time.Second, 20*time.Second, time.Second)
	se.SetSCTPRTOMin(250 * time.Millisecond) // the library's second is far slower than TCP
	p := &usbPeer{opened: make(chan datachannel.ReadWriteCloser, 1)}
	if openPort {
		p.port = rtcUPNPOpen(&se, "Action Tunnel controller", "pads")
	}
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{ICEServers: ice})
	if err != nil {
		p.port.close()
		return nil, err
	}
	p.pc = pc
	return p, nil
}

func (p *usbPeer) watch(dc *webrtc.DataChannel) {
	p.dc = dc
	dc.OnOpen(func() {
		if raw, err := dc.Detach(); err == nil {
			p.opened <- raw
		}
	})
}

// local sets the description and returns it with the addresses found.
func (p *usbPeer) local(d webrtc.SessionDescription) (string, error) {
	gathered := webrtc.GatheringCompletePromise(p.pc)
	if err := p.pc.SetLocalDescription(d); err != nil {
		return "", err
	}
	select {
	case <-gathered:
	case <-time.After(3 * time.Second):
	}
	return p.port.advertise(p.pc.LocalDescription().SDP), nil
}

func (p *usbPeer) close() {
	p.pc.Close()
	p.port.close()
}

// usbUDPDial is the device's side. r and tun are the tunnel. It returns the UDP stream, or nil
// when the data should stay on the tunnel; an error means the tunnel itself failed.
func usbUDPDial(ice []webrtc.ICEServer, ordered bool, tun io.ReadWriteCloser) (io.ReadWriteCloser, error) {
	guard := time.AfterFunc(20*time.Second, func() { tun.Close() })
	defer guard.Stop()
	var offer string
	p, err := usbNewPeer(ice, false)
	if err == nil {
		opt := &webrtc.DataChannelInit{Ordered: &ordered}
		if !ordered {
			opt.MaxRetransmits = new(uint16)
		}
		var dc *webrtc.DataChannel
		if dc, err = p.pc.CreateDataChannel("usb", opt); err == nil {
			p.watch(dc)
			var o webrtc.SessionDescription
			if o, err = p.pc.CreateOffer(nil); err == nil {
				offer, err = p.local(o)
			}
		}
		if err != nil {
			p.close()
			offer = ""
		}
	}
	if err := usbWriteBlob(tun, offer); err != nil || offer == "" {
		if offer != "" {
			p.close()
		}
		return nil, err
	}
	answer, err := usbReadBlob(tun)
	if err != nil || answer == "" {
		p.close()
		return nil, err
	}
	var raw datachannel.ReadWriteCloser
	if p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}) == nil {
		select {
		case raw = <-p.opened:
		case <-time.After(4 * time.Second):
		}
	}
	return usbUDPAgree(p, raw, tun, tun, true)
}

// usbUDPAccept is the using side. r reads the tunnel (it may hold bytes already received).
func usbUDPAccept(ice []webrtc.ICEServer, r io.Reader, tun io.ReadWriteCloser) (io.ReadWriteCloser, error) {
	guard := time.AfterFunc(20*time.Second, func() { tun.Close() })
	defer guard.Stop()
	offer, err := usbReadBlob(r)
	if err != nil || offer == "" {
		return nil, err
	}
	var answer string
	p, err := usbNewPeer(ice, true)
	if err == nil {
		p.pc.OnDataChannel(p.watch)
		if err = p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err == nil {
			var a webrtc.SessionDescription
			if a, err = p.pc.CreateAnswer(nil); err == nil {
				answer, err = p.local(a)
			}
		}
		if err != nil {
			p.close()
			answer = ""
		}
	}
	if err := usbWriteBlob(tun, answer); err != nil || answer == "" {
		if answer != "" {
			p.close()
		}
		return nil, err
	}
	// the other side says first whether its end opened
	var theirs [1]byte
	if _, err := io.ReadFull(r, theirs[:]); err != nil {
		p.close()
		return nil, err
	}
	var raw datachannel.ReadWriteCloser
	if theirs[0] == 1 {
		select {
		case raw = <-p.opened:
		case <-time.After(3 * time.Second):
		}
	}
	return usbUDPAgree(p, raw, r, tun, false)
}

// usbUDPAgree: the device's side reports, the using side decides, both then use the same path.
func usbUDPAgree(p *usbPeer, raw datachannel.ReadWriteCloser, r io.Reader, tun io.ReadWriteCloser, first bool) (io.ReadWriteCloser, error) {
	yes := []byte{0}
	if raw != nil {
		yes[0] = 1
	}
	if _, err := tun.Write(yes); err != nil {
		p.close()
		return nil, err
	}
	if first {
		if _, err := io.ReadFull(r, yes); err != nil {
			p.close()
			return nil, err
		}
	}
	if raw == nil || yes[0] != 1 {
		p.close()
		return nil, nil
	}
	s := &usbDC{p: p, raw: raw, tun: tun, in: make([]byte, 64<<10), low: make(chan struct{}, 1), done: make(chan struct{})}
	p.dc.SetBufferedAmountLowThreshold(usbDCBacklog / 2)
	p.dc.OnBufferedAmountLow(func() {
		select {
		case s.low <- struct{}{}:
		default:
		}
	})
	p.pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		rtcTrouble("controller connection", p.pc, p.port, st)
		if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			go s.Close()
		}
	})
	go func() { // nothing more comes on the tunnel: its end is the connection's end
		io.Copy(io.Discard, r)
		s.Close()
	}()
	return s, nil
}

// usbDC is the data channel as a byte stream.
type usbDC struct {
	p    *usbPeer
	raw  datachannel.ReadWriteCloser
	tun  io.Closer
	in   []byte
	left []byte
	low  chan struct{}
	done chan struct{}
	once sync.Once
}

func (s *usbDC) Read(b []byte) (int, error) {
	for len(s.left) == 0 {
		n, err := s.raw.Read(s.in)
		if err != nil {
			return 0, err
		}
		s.left = s.in[:n]
	}
	n := copy(b, s.left)
	s.left = s.left[n:]
	return n, nil
}

func (s *usbDC) Write(b []byte) (int, error) {
	sent := 0
	for sent < len(b) {
		for s.p.dc.BufferedAmount() > usbDCBacklog { // no queue builds up
			select {
			case <-s.low:
			case <-s.done:
				return sent, io.ErrClosedPipe
			case <-time.After(20 * time.Millisecond):
			}
		}
		n := min(len(b)-sent, usbDCChunk)
		if _, err := s.raw.Write(b[sent : sent+n]); err != nil {
			return sent, err
		}
		sent += n
	}
	return sent, nil
}

func (s *usbDC) Close() error {
	s.once.Do(func() {
		close(s.done)
		s.tun.Close()
		go s.p.close()
	})
	return nil
}
