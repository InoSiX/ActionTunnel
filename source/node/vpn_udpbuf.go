package main

// ---------- VPN UDP socket buffers (Linux, mostly Synology) ----------
//
// WireGuard asks the kernel for 7 MB socket buffers on UDP 47112. Only root may go
// past net.core.rmem_max / wmem_max, and DSM runs the package as an unprivileged
// user, so on a NAS with the stock limit (often about 208 KB) the kernel drops VPN
// packets whenever a burst arrives faster than they are read. TCP inside the tunnel
// takes each drop as congestion and a file transfer falls to a few MB/s, or stalls.
// A test rig with the same limit went from 49 MB/s to 7.5 MB/s, with stalls.
//
// Fix: raise both limits (never lower them) when Action Tunnel runs as root, or ask the
// DSM root helper to do it; reopen the VPN's socket once the limit has gone up; and
// show the limit and the kernel's drop count in the VPN diagnostics.

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// vpnUDPBufWant is what wireguard-go asks for (conn.socketBufferSize).
const vpnUDPBufWant = 7 << 20

var udpBufFiles = [2]string{"/proc/sys/net/core/rmem_max", "/proc/sys/net/core/wmem_max"}

// udpBufMax reads the kernel's socket buffer limits; 0 where they cannot be read
// (not Linux).
func udpBufMax() (rmem, wmem int) {
	rd := func(p string) int {
		b, err := os.ReadFile(p)
		if err != nil {
			return 0
		}
		n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		return n
	}
	return rd(udpBufFiles[0]), rd(udpBufFiles[1])
}

// udpBufCapped: the limit is known and below what WireGuard asks for.
func udpBufCapped() bool {
	r, w := udpBufMax()
	return (r > 0 && r < vpnUDPBufWant) || (w > 0 && w < vpnUDPBufWant)
}

// raiseUDPBufLimits raises the limits to vpnUDPBufWant. Needs root.
func raiseUDPBufLimits() error {
	r, w := udpBufMax()
	for i, cur := range []int{r, w} {
		if cur == 0 || cur >= vpnUDPBufWant {
			continue
		}
		if err := os.WriteFile(udpBufFiles[i], []byte(strconv.Itoa(vpnUDPBufWant)), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// vpnRaiseUDPBuffers tries to lift the limit before (or while) the VPN listens:
// itself when root, else through the DSM root helper. Reports whether the limit is
// now high enough.
func (a *App) vpnRaiseUDPBuffers() bool {
	if !udpBufCapped() {
		return true
	}
	if os.Geteuid() == 0 {
		if err := raiseUDPBufLimits(); err != nil {
			logf("VPN: cannot raise UDP buffer limit: %v", err)
		}
	} else if a != nil && dsmHelperReachable(a.baseDir()) {
		if resp, err := dsmHelperCall(a.baseDir(), dsmHelperReq{Op: "udp_buffers"}); err != nil || !resp.OK {
			logf("VPN: DSM helper could not raise UDP buffer limit: %v %s", err, resp.Error)
		}
	}
	return !udpBufCapped()
}

// udpDrops sums the kernel's drop counter for local UDP sockets on a port
// (/proc/net/udp and udp6, last column). -1 when unknown.
func udpDrops(port int) int64 {
	hexPort := fmt.Sprintf(":%04X", port)
	var total int64 = -1
	for _, p := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, ln := range strings.Split(string(b), "\n")[1:] {
			f := strings.Fields(ln)
			if len(f) < 13 || !strings.HasSuffix(f[1], hexPort) {
				continue
			}
			if n, err := strconv.ParseInt(f[len(f)-1], 10, 64); err == nil {
				if total < 0 {
					total = 0
				}
				total += n
			}
		}
	}
	return total
}

// vpnUDPBufDiag is the VPN diagnostics' view of the buffers, with advice when they
// are limiting transfers.
func (a *App) vpnUDPBufDiag() (map[string]any, string) {
	r, w := udpBufMax()
	if r == 0 && w == 0 {
		return nil, ""
	}
	drops := udpDrops(vpnPort)
	out := map[string]any{"rmemMax": r, "wmemMax": w, "want": vpnUDPBufWant, "drops": drops}
	if !udpBufCapped() {
		return out, ""
	}
	fix := "run Action Tunnel's root helper (Settings › Shared folders shows the Task Scheduler command), or as root: sysctl -w net.core.rmem_max=" +
		strconv.Itoa(vpnUDPBufWant) + " net.core.wmem_max=" + strconv.Itoa(vpnUDPBufWant)
	adv := fmt.Sprintf("Slow VPN transfers: this device limits UDP buffers to %d KB (WireGuard wants %d KB), so bursts of VPN packets are dropped", r>>10, vpnUDPBufWant>>10)
	if drops > 0 {
		adv += fmt.Sprintf(" (%d dropped so far)", drops)
	}
	return out, adv + ". To lift it, " + fix + "."
}
