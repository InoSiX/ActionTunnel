//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "ActionTunnel"

var runningAsService bool

type service struct{ f func(stop chan struct{}) }

func (s *service) Execute(args []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.StartPending}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { s.f(stop); close(done) }()
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown | svc.AcceptPowerEvent}
	for {
		select {
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				st <- c.CurrentStatus
			case svc.PowerEvent:
				// PBT_APMRESUMESUSPEND (7) and PBT_APMRESUMEAUTOMATIC (18): back from
				// sleep or hibernation, including a wake-on-LAN
				if c.EventType == 7 || c.EventType == 18 {
					signalResume()
				}
				// PBT_APMSUSPEND (4): going to sleep; tell the others first (0.7.4)
				if c.EventType == 4 {
					signalDepart("sleep")
					time.Sleep(1500 * time.Millisecond)
				}
			case svc.Stop, svc.Shutdown:
				if c.Cmd == svc.Shutdown {
					setStopWhy("shutdown")
				}
				st <- svc.Status{State: svc.StopPending}
				close(stop)
				select {
				case <-done:
				case <-time.After(15 * time.Second):
				}
				return false, 0
			}
		case <-done:
			return false, 1
		}
	}
}

// runMaybeService runs under the Service Control Manager when started by it,
// otherwise in the console (useful for testing).
func runMaybeService(f func(stop chan struct{})) {
	if is, _ := svc.IsWindowsService(); is {
		runningAsService = true
		svc.Run(serviceName, &service{f})
		return
	}
	f(nil)
}

func installService(exe, dataDir string, port int) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("run this as administrator: %v", err)
	}
	defer m.Disconnect()
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	secureDataDir(dataDir) // before the first start, so nobody else can own the folder
	// version 0.1 used a scheduled task; remove it
	exec.Command("schtasks", "/Delete", "/F", "/TN", "ActionTunnel").Run()
	if s, err := m.OpenService(serviceName); err == nil {
		s.Control(svc.Stop)
		time.Sleep(2 * time.Second)
		s.Delete()
		s.Close()
		time.Sleep(time.Second)
	}
	s, err := m.CreateService(serviceName, exe, mgr.Config{
		DisplayName:      "Action Tunnel",
		Description:      "Remote power, monitoring and file transfer for your PCs, NAS and phone. Shows a tray icon whenever someone is signed in.",
		StartType:        mgr.StartAutomatic,
		ServiceStartName: "LocalSystem",
	}, "-data", dataDir, "-port", strconv.Itoa(port))
	if err != nil {
		return fmt.Errorf("could not create the service: %v", err)
	}
	defer s.Close()
	s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second}, {Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second}}, 86400)
	ensureFirewall(exe, port, false)
	// allow wake timers on the active power plan (schedules can wake the PC)
	exec.Command("powercfg", "/setacvalueindex", "SCHEME_CURRENT", "SUB_SLEEP", "BD3B718A-0680-4D9D-8AB2-E1D2B4AC806D", "1").Run()
	exec.Command("powercfg", "/setactive", "SCHEME_CURRENT").Run()
	// the tray app starts for every user at sign-in
	if tray := filepath.Join(filepath.Dir(exe), "ActionTunnel.Desktop.exe"); fileExists(tray) {
		if k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE); err == nil {
			k.SetStringValue("Action Tunnel", `"`+tray+`" --tray`)
			k.Close()
		}
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("the service was installed but did not start: %v", err)
	}
	fmt.Println("Action Tunnel is installed as a Windows service and starts with Windows.")
	for i := 0; i < 40; i++ { // the service writes the code a moment after it starts
		if b, err := os.ReadFile(filepath.Join(dataDir, "setup-code.txt")); err == nil {
			fmt.Printf("First-time setup code: %s", b)
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	return nil
}

func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("run this as administrator: %v", err)
	}
	defer m.Disconnect()
	if s, err := m.OpenService(serviceName); err == nil {
		s.Control(svc.Stop)
		time.Sleep(2 * time.Second)
		s.Delete()
		s.Close()
	}
	exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name=Action Tunnel").Run()
	exec.Command("schtasks", "/Delete", "/F", "/TN", "ActionTunnel").Run()
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE); err == nil {
		k.DeleteValue("Action Tunnel")
		k.Close()
	}
	return nil
}

// restartSelf exits so the service manager starts the program again; in a console it starts a new copy.
func restartSelf() {
	if runningAsService {
		os.Exit(1)
	}
	exe, _ := os.Executable()
	c := exec.Command(exe, os.Args[1:]...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.Start()
	os.Exit(0)
}

// ensureFirewall (re)creates the inbound rules. Every connection is TLS with a
// pinned certificate and signed calls, so by default the TCP port is open on
// Public networks as well: a PC whose network Windows calls Public (common after a
// router change or on some Wi-Fi) is then still reachable. privateOnly limits it to
// Private and domain networks. Discovery stays limited to the local subnet.
func ensureFirewall(exe string, port int, privateOnly bool) {
	prof := "private,domain,public"
	if privateOnly {
		prof = "private,domain"
	}
	fw := func(args ...string) error {
		c := exec.Command("netsh", append([]string{"advfirewall", "firewall"}, args...)...)
		hideWindow(c)
		return c.Run()
	}
	fw("delete", "rule", "name=Action Tunnel")
	fw("delete", "rule", "name=ActionTunnel")
	fw("add", "rule", "name=Action Tunnel", "dir=in", "action=allow", "protocol=TCP", "localport="+strconv.Itoa(port), "program="+exe, "profile="+prof)
	fw("add", "rule", "name=Action Tunnel", "dir=in", "action=allow", "protocol=UDP", "localport="+strconv.Itoa(discoveryPort), "program="+exe, "profile="+prof, "remoteip=localsubnet")
	// replies to wake-on-LAN checks and the VPN port
	fw("add", "rule", "name=Action Tunnel", "dir=in", "action=allow", "protocol=UDP", "localport="+strconv.Itoa(vpnPort), "program="+exe, "profile="+prof)
	fw("add", "rule", "name=Action Tunnel", "dir=in", "action=allow", "protocol=TCP", "localport="+strconv.Itoa(vpnPort), "program="+exe, "profile="+prof)
	// remote screen relay (TURN, rtc.go): UDP port + 4
	fw("add", "rule", "name=Action Tunnel", "dir=in", "action=allow", "protocol=UDP", "localport="+strconv.Itoa(port+4), "program="+exe, "profile="+prof)
	// the chat (IRC) server of a Cluster Master (0.7.2): home network and VPN only
	fw("add", "rule", "name=Action Tunnel", "dir=in", "action=allow", "protocol=TCP", "localport="+strconv.Itoa(ircPort), "program="+exe, "profile="+prof, "remoteip=localsubnet,100.88.0.0/16")
	// voice (Mumble), 0.7.6: also from the internet, so Mumla reaches it by the site's
	// internet name. Every connection signs in with a ticket or a password (with lockout).
	fw("add", "rule", "name=Action Tunnel", "dir=in", "action=allow", "protocol=TCP", "localport="+strconv.Itoa(mumblePort), "program="+exe, "profile="+prof)
	// the front door (0.8.9, frontdoor.go): HTTPS on the device's port + 5, when a Windows PC is the Cluster Master
	fw("add", "rule", "name=Action Tunnel", "dir=in", "action=allow", "protocol=TCP", "localport="+strconv.Itoa(port+5), "program="+exe, "profile="+prof)
	// Windows' Network view (0.9.9, netannounce.go): WS-Discovery, SSDP and the device
	// descriptions on port + 7, from the home network only
	fw("add", "rule", "name=Action Tunnel", "dir=in", "action=allow", "protocol=UDP", "localport=3702,1900,5353", "program="+exe, "profile="+prof, "remoteip=localsubnet")
	fw("add", "rule", "name=Action Tunnel", "dir=in", "action=allow", "protocol=TCP", "localport="+strconv.Itoa(port+7), "program="+exe, "profile="+prof, "remoteip=localsubnet")
}

// firewallAtStart keeps the rules in step with the settings and the program's
// path after an update. Only the service (LocalSystem) can change them.
func firewallAtStart(a *App) {
	if !runningAsService {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	a.mu.Lock()
	port, priv := a.node.Port, a.node.FwPrivateOnly
	a.mu.Unlock()
	ensureFirewall(exe, port, priv)
}
