package main

// An ASUS restarts its firewall when its port forwarding rules are saved, and that drops the
// port mappings devices made by UPnP. The device that saved them asks for its own again and
// tells the others, instead of each waiting for its next check.

import (
	"net/http"
	"strings"
	"time"
)

// remapAfter: how long after the rules are saved the mappings are asked for again. The
// second time catches a router that was still restarting at the first.
var remapAfter = []time.Duration{5 * time.Second, 25 * time.Second}

// routerRulesChanged is called after this device saved the router's forwarding rules.
func (a *App) routerRulesChanged() {
	a.mu.Lock()
	peers := []string{}
	for _, r := range a.recList("node") {
		if r.ID != a.node.NodeID {
			peers = append(peers, r.ID)
		}
	}
	a.mu.Unlock()
	go func() {
		for _, d := range remapAfter {
			select {
			case <-time.After(d):
			case <-a.stopCh:
				return
			}
			for _, id := range peers {
				go func(id string) {
					// an older version answers 404 and finds out at its own check
					if resp, err := a.peerDo(id, "POST", "/api/peer/remap", strings.NewReader("{}"), "", 5*time.Second); err == nil {
						resp.Body.Close()
					}
				}(id)
			}
			a.remapPorts()
		}
	}()
}

// closePorts removes this device's router mappings as its service stops, waiting at most wait.
func (a *App) closePorts(wait time.Duration) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.unmapIfMapped()
		for _, k := range upnpKeptList() {
			upnpUnmap(k.port, k.proto)
		}
	}()
	select {
	case <-done:
	case <-time.After(wait):
	}
}

func (a *App) hPeerRemap(w http.ResponseWriter, r *http.Request) {
	go a.remapPorts()
	okJSON(w)
}

// remapPorts asks the router again for every port this device had mapped.
func (a *App) remapPorts() {
	// the restarted router listens for UPnP on a new port: the one remembered is dead
	resetGateway()
	a.remapMappings()
	select {
	case a.netKick <- false: // the device's own port
	default:
	}
}

func (a *App) remapMappings() {
	for _, k := range upnpKeptList() {
		err := upnpAdd(k.port, k.proto, k.desc)
		if err != nil {
			resetGateway() // the router's UPnP may answer somewhere else after a restart
			err = upnpAdd(k.port, k.proto, k.desc)
		}
		if err != nil {
			logf("UPnP: could not map %s %d (%s) again: %v", k.proto, k.port, k.desc, err)
		}
	}
	select {
	case wuiKick <- struct{}{}: // the web interface relay's
	default:
	}
}
