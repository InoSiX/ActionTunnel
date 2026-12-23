package main

import (
	"slices"
	"strings"
	"testing"
)

func TestPiProcNet(t *testing.T) {
	udp := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
  1: 3500007F:0035 00000000:0000 07 00000000:00000000 00:00000000 00000000   101        0 111 2
  2: 0101A8C0:0044 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 222 2`
	got := parseProcNet(udp, "udp", 53)
	if len(got) != 1 || got["111"].Addr != "127.0.0.53" || got["111"].Proto != "udp" {
		t.Fatalf("got %+v", got)
	}
	tcp6 := `  sl  local_address                         remote_address                        st
   0: 00000000000000000000000000000000:0035 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 333 1`
	if got := parseProcNet(tcp6, "tcp6", 53); got["333"].Addr != "::" || got["333"].Proto != "tcp" {
		t.Fatalf("got %+v", got)
	}
}

func TestPiNetstat(t *testing.T) {
	out := "  TCP    0.0.0.0:53             0.0.0.0:0              LISTENING       812\r\n" +
		"  TCP    192.168.1.5:5353       1.2.3.4:53             ESTABLISHED     9\r\n" +
		"  UDP    192.168.137.1:53       *:*                                    812\r\n" +
		"  UDP    0.0.0.0:5353           *:*                                    77\r\n"
	got := parseNetstat(out, 53)
	if len(got) != 2 || got[0].PID != 812 || got[1].Addr != "192.168.137.1" {
		t.Fatalf("got %+v", got)
	}
}

func TestPiAdvise(t *testing.T) {
	lan := []string{"192.168.1.101", "192.168.1.102"}
	// systemd-resolved: fixable as root, and the home addresses stay free
	c := piCheck{OS: "linux", How: "docker", Listeners: []piListener{{Addr: "127.0.0.53", Name: "systemd-resolve"}}}
	piAdvise(&c, lan, true)
	if c.Fix != "resolved" || !slices.Equal(c.Binds, lan) {
		t.Fatalf("resolved: %+v", c)
	}
	// without root the program's name is unknown and nothing is offered to change
	c = piCheck{OS: "synology", How: "docker", Listeners: []piListener{{Addr: "0.0.0.0"}}}
	piAdvise(&c, lan, false)
	if c.Fix != "" || len(c.Binds) != 0 || !strings.Contains(strings.Join(c.Advice, " "), "Package Center") {
		t.Fatalf("synology: %+v", c)
	}
	// Pi-hole's own installer cannot answer on one address only
	c = piCheck{OS: "linux", How: "native", Listeners: []piListener{{Addr: "192.168.122.1", Name: "dnsmasq"}}}
	piAdvise(&c, lan, true)
	if len(c.Binds) != 0 || port53Error(c.Listeners, "") == nil || port53Error(c.Listeners, lan[0]) != nil {
		t.Fatalf("native: %+v", c)
	}
}

func TestPiDockerArgs(t *testing.T) {
	def := piConf{Pass: "abcdef012345"}
	if a := strings.Join(piDockerArgs(def, "vol", true), " "); !strings.Contains(a, "--network host") || strings.Contains(a, "--label") || strings.Contains(a, "upstreams") {
		t.Fatal(a)
	}
	c := piConf{Pass: "abcdef012345", Upstream: "quad9", Bind: "192.168.1.101"}
	a := strings.Join(piDockerArgs(c, "vol", true), " ")
	for _, want := range []string{"-p 192.168.1.101:53:53/udp", "-p 8053:80/tcp", "FTLCONF_dns_upstreams=9.9.9.9;149.112.112.112", piLabel + "=" + c.label()} {
		if !strings.Contains(a, want) {
			t.Fatalf("missing %q in %s", want, a)
		}
	}
	if strings.Contains(a, "--network host") {
		t.Fatal(a)
	}
	if r := helperPihole(dsmHelperReq{Op: "pihole_up", Pass: "x; rm -rf /"}); r.OK {
		t.Fatal("bad password accepted")
	}
}

func TestPiMethod(t *testing.T) {
	none, ours := func() bool { return false }, func() bool { return true }
	for _, c := range []struct {
		got, want string
	}{
		{piMethod(true, true, true, false, "/usr/bin/docker", none), "native"}, // no containers on a Pi
		{piMethod(true, true, true, false, "/usr/bin/docker", ours), "docker"}, // one made before stays
		{piMethod(true, true, true, false, "", none), "native"},
		{piMethod(true, false, true, false, "/usr/bin/docker", none), "docker"},
		{piMethod(true, false, false, true, "", none), "helper"},
		{piMethod(false, false, false, false, "docker.exe", none), "docker"},
		{piMethod(false, false, false, false, "", none), ""},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

func TestPiHelperSeen(t *testing.T) {
	dir := t.TempDir()
	if helperSeen(dir, false) {
		t.Fatal("never ran, yet remembered")
	}
	if !helperSeen(dir, true) || !helperSeen(dir, false) {
		t.Fatal("not remembered after it answered")
	}
}
