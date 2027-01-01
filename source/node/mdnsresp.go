package main

// DNS-SD over mDNS (Bonjour / Avahi): this device publishes its own web page and an
// Action Tunnel service. Only queries for these records are answered. The host name
// is its own (NAME-at.local), so it never competes with Avahi or Windows for NAME.local.

import (
	"net"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

const mdnsTTL = 120

var mdnsTypesOwn = []string{"_actiontunnel._tcp.local.", "_http._tcp.local."}

type mdnsPub struct {
	instance, host string // one DNS label each
	port           int
	txt            []string
}

var mdnsResp struct {
	sync.Mutex
	c   *net.UDPConn
	pub mdnsPub
}

// mdnsLabel makes s one DNS label.
func mdnsLabel(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), ".", "-")
	for len(s) > 55 {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s
}

func mdnsPubOf(info selfInfo, name string, port int) mdnsPub {
	return mdnsPub{instance: mdnsLabel(name), host: mdnsLabel(strings.ReplaceAll(info.Host, " ", "-")) + "-at", port: port,
		txt: []string{"path=/", "id=" + info.ID, "kind=" + info.Kind, "mac=" + info.MAC, "version=" + version}}
}

// mdnsRecords: the answers to one question, empty when it is not about this device.
// ip is this device's address as the asker reaches it; ttl 0 takes the records back.
func mdnsRecords(p mdnsPub, qname string, qtype dnsmessage.Type, ip net.IP, ttl uint32) (ans, add []dnsmessage.Resource) {
	name := func(s string) dnsmessage.Name { n, _ := dnsmessage.NewName(s); return n }
	host := p.host + ".local."
	// unique records carry the cache-flush bit, shared PTR records do not
	hdr := func(n string, t dnsmessage.Type, unique bool) dnsmessage.ResourceHeader {
		class := dnsmessage.ClassINET
		if unique {
			class |= 0x8000
		}
		return dnsmessage.ResourceHeader{Name: name(n), Type: t, Class: class, TTL: ttl}
	}
	a := func() dnsmessage.Resource {
		var b [4]byte
		copy(b[:], ip.To4())
		return dnsmessage.Resource{Header: hdr(host, dnsmessage.TypeA, true), Body: &dnsmessage.AResource{A: b}}
	}
	srv := func(inst string) dnsmessage.Resource {
		return dnsmessage.Resource{Header: hdr(inst, dnsmessage.TypeSRV, true), Body: &dnsmessage.SRVResource{Port: uint16(p.port), Target: name(host)}}
	}
	txt := func(inst string) dnsmessage.Resource {
		return dnsmessage.Resource{Header: hdr(inst, dnsmessage.TypeTXT, true), Body: &dnsmessage.TXTResource{TXT: p.txt}}
	}
	ptr := func(from, to string) dnsmessage.Resource {
		return dnsmessage.Resource{Header: hdr(from, dnsmessage.TypePTR, false), Body: &dnsmessage.PTRResource{PTR: name(to)}}
	}
	want := func(t dnsmessage.Type) bool { return qtype == t || qtype == dnsmessage.TypeALL }
	if strings.EqualFold(qname, "_services._dns-sd._udp.local.") && want(dnsmessage.TypePTR) {
		for _, t := range mdnsTypesOwn {
			ans = append(ans, ptr("_services._dns-sd._udp.local.", t))
		}
		return ans, nil
	}
	for _, t := range mdnsTypesOwn {
		inst := p.instance + "." + t
		switch {
		case strings.EqualFold(qname, t) && want(dnsmessage.TypePTR):
			ans = append(ans, ptr(t, inst))
			add = append(add, srv(inst), txt(inst), a())
		case strings.EqualFold(qname, inst):
			if want(dnsmessage.TypeSRV) {
				ans = append(ans, srv(inst))
				add = append(add, a())
			}
			if want(dnsmessage.TypeTXT) {
				ans = append(ans, txt(inst))
			}
		}
	}
	if strings.EqualFold(qname, host) && want(dnsmessage.TypeA) {
		ans = append(ans, a())
	}
	return ans, add
}

// mdnsAnswer: the reply to a query, nil when none is due. legacy: asked from another
// port than 5353, which wants the id and question back.
func mdnsAnswer(p mdnsPub, query []byte, ip net.IP, legacy bool) []byte {
	var m dnsmessage.Message
	if m.Unpack(query) != nil || m.Response {
		return nil
	}
	out := dnsmessage.Message{Header: dnsmessage.Header{Response: true, Authoritative: true}}
	if legacy {
		out.ID, out.Questions = m.ID, m.Questions
	}
	for _, q := range m.Questions {
		ans, add := mdnsRecords(p, q.Name.String(), q.Type, ip, mdnsTTL)
		out.Answers = append(out.Answers, ans...)
		out.Additionals = append(out.Additionals, add...)
	}
	if len(out.Answers) == 0 {
		return nil
	}
	b, err := out.Pack()
	if err != nil {
		return nil
	}
	return b
}

var mdnsGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// mdnsSendAll multicasts every record on each home adapter. Call with mdnsResp locked.
func mdnsSendAll(ttl uint32) {
	if mdnsResp.c == nil {
		return
	}
	pc := ipv4.NewPacketConn(mdnsResp.c)
	for _, n := range annNets() {
		ifc, err := net.InterfaceByName(n.Name)
		if err != nil || pc.SetMulticastInterface(ifc) != nil {
			continue
		}
		out := dnsmessage.Message{Header: dnsmessage.Header{Response: true, Authoritative: true}}
		for _, t := range mdnsTypesOwn {
			ans, add := mdnsRecords(mdnsResp.pub, t, dnsmessage.TypePTR, net.ParseIP(n.IP), ttl)
			out.Answers = append(out.Answers, ans...)
			out.Answers = append(out.Answers, add...)
		}
		if b, err := out.Pack(); err == nil {
			mdnsResp.c.WriteToUDP(b, mdnsGroup)
		}
	}
}

// mdnsPublish starts publishing p, or announces it again when it changed.
func mdnsPublish(p mdnsPub) {
	mdnsResp.Lock()
	defer mdnsResp.Unlock()
	if mdnsResp.c != nil {
		old := mdnsResp.pub
		if old.instance == p.instance && old.host == p.host && old.port == p.port && strings.Join(old.txt, "\n") == strings.Join(p.txt, "\n") {
			return
		}
		mdnsSendAll(0)
		mdnsResp.pub = p
		mdnsSendAll(mdnsTTL)
		return
	}
	var first *net.Interface
	var rest []*net.Interface
	for _, n := range annNets() {
		if ifc, err := net.InterfaceByName(n.Name); err == nil {
			if first == nil {
				first = ifc
			} else {
				rest = append(rest, ifc)
			}
		}
	}
	if first == nil {
		return
	}
	c, err := net.ListenMulticastUDP("udp4", first, mdnsGroup)
	if err != nil {
		logf("DNS-SD announcement could not start: %v", err)
		return
	}
	pc := ipv4.NewPacketConn(c)
	for _, ifc := range rest {
		pc.JoinGroup(ifc, mdnsGroup)
	}
	pc.SetMulticastTTL(255)
	mdnsResp.c, mdnsResp.pub = c, p
	go mdnsServe(c)
	mdnsSendAll(mdnsTTL)
	go func() { // twice, as RFC 6762 asks
		time.Sleep(time.Second)
		mdnsResp.Lock()
		defer mdnsResp.Unlock()
		if mdnsResp.c == c {
			mdnsSendAll(mdnsTTL)
		}
	}()
}

func mdnsServe(c *net.UDPConn) {
	buf := make([]byte, 9000)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			return
		}
		nets := annNets()
		local := annLocalFor(nets, from.IP.String())
		if local == "" {
			continue
		}
		legacy := from.Port != 5353
		mdnsResp.Lock()
		if b := mdnsAnswer(mdnsResp.pub, buf[:n], net.ParseIP(local), legacy); b != nil {
			to := from
			if !legacy {
				to = mdnsGroup
				for _, x := range nets {
					if x.IP == local {
						if ifc, err := net.InterfaceByName(x.Name); err == nil {
							ipv4.NewPacketConn(c).SetMulticastInterface(ifc)
						}
					}
				}
			}
			c.WriteToUDP(b, to)
		}
		mdnsResp.Unlock()
	}
}

func mdnsUnpublish() {
	mdnsResp.Lock()
	defer mdnsResp.Unlock()
	if mdnsResp.c != nil {
		mdnsSendAll(0)
		mdnsResp.c.Close()
		mdnsResp.c = nil
	}
}
