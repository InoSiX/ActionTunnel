package main

import "strings"

// ---------- 0.8.6: secrets outside the cluster, after a Master Recovery ----------
//
// Every Cluster Node keeps a full copy of the cluster's settings, so a revoked node (a stolen
// laptop) still holds the passwords and tokens the cluster uses to reach other services. The
// recovery cannot change those: the person has to, on each service. A phone keeps none of
// them (it reads settings through a Cluster Node, which never sends saved secrets), so when
// only phones were revoked there is nothing to change.

type extSecret struct {
	What string `json:"what"` // the service, e.g. "OctoPrint (Printer)"
	Do   string `json:"do"`   // what to do there
	Link string `json:"link,omitempty"`
	In   string `json:"in,omitempty"`  // where to put the new one in Action Tunnel, a #/ address
	Txt  string `json:"txt,omitempty"` // the name of that place
}

// externalSecretsLocked lists the secrets that this cluster has saved. Caller holds a.mu.
func (a *App) externalSecretsLocked() []extSecret {
	out := []extSecret{}
	st := a.settings()
	if st.UpdateToken != "" {
		out = append(out, extSecret{What: "GitHub token for updates", Do: "Delete the token on GitHub and make a new read-only one",
			Link: "https://github.com/settings/personal-access-tokens", In: "#/settings/updates", Txt: "Settings › Updates"})
	}
	if st.PushMode == "external" {
		out = append(out, extSecret{What: "Your push server", Do: "The external push gateway key was not rotated by the recovery: change the push key by hand on your push server and restart it",
			In: "#/settings/notifications", Txt: "Settings › Notifications"})
	}
	if st.DDNSToken != "" || st.DDNSKey != "" || a.node.DDNSToken != "" {
		prov := st.DDNSProv
		if prov == "" || st.DDNSToken == "" {
			prov = a.node.DDNSProv
		}
		name, link := ddnsProvName(prov), ddnsLinks[prov]
		if prov == "" || prov == "url" {
			name, link = "dynamic DNS", ""
		}
		out = append(out, extSecret{What: name + " sign-in", Do: "Make a new token, key or password on " + name + " (it could move your home's internet name elsewhere)",
			Link: link, In: "#/settings/connection", Txt: "Settings › Connection"})
	}
	if st.SMTP != nil && st.SMTP["pass"] != "" {
		out = append(out, extSecret{What: "Email for alerts (" + st.SMTP["user"] + ")", Do: "Change the password or app password of that mailbox",
			In: "#/settings/notifications", Txt: "Settings › Notifications"})
	}
	if st.Webhook != "" || st.Ntfy != "" {
		out = append(out, extSecret{What: "Alert webhook or ntfy topic", Do: "Make a new webhook address or ntfy topic, as the old one could be used to send you fake alerts",
			In: "#/settings/notifications", Txt: "Settings › Notifications"})
	}
	for _, rr := range a.recList("connector") {
		c := decode[ConnRec](rr)
		if c == nil {
			continue
		}
		has := false
		for _, k := range []string{"pass", "password", "token", "apikey"} {
			if c.Settings[k] != "" {
				has = true
			}
		}
		if !has || c.Settings["hosted"] == "1" {
			continue
		}
		e := extSecret{What: c.Name, In: "#/addons", Txt: "Addons › " + c.Name + " › Settings", Link: strings.TrimSpace(c.Settings["url"])}
		switch c.Type {
		case "asus":
			e.What, e.Do = "Router: "+c.Name, "Change the router's administrator password on its own page (Administration › System), and check the port forwarding and the VPN server there"
		case "netgear", "tplink":
			e.What, e.Do = "Router: "+c.Name, "Change the router's administrator password on its own page, and check the port forwarding there"
		case "octoprint":
			e.What, e.Do = "OctoPrint: "+c.Name, "Remove the old key in OctoPrint (Settings › Application Keys) and make a new one"
		case "synology":
			e.What, e.Do = "Synology DSM: "+c.Name, "Change the DSM account's password"
		case "qbittorrent":
			e.What, e.Do = "qBittorrent: "+c.Name, "Change the Web UI password (Tools › Options › Web UI)"
		case "pihole":
			e.What, e.Do = "Pi-hole: "+c.Name, "Change the Pi-hole web password"
		default:
			e.Do = "Change the password or key it uses"
		}
		if !strings.HasPrefix(e.Link, "http://") && !strings.HasPrefix(e.Link, "https://") {
			e.Link = ""
		}
		out = append(out, e)
	}
	n := 0
	for _, rr := range a.recList("storage") {
		if s := decode[StorageRec](rr); s != nil && (s.Pass != "" || len(s.Opts) > 0) && s.Type != "path" {
			n++
		}
	}
	if n > 0 {
		out = append(out, extSecret{What: plural(n, "storage connection"), Do: "Change the passwords, or sign the cloud storage out of its old sessions and connect it again",
			In: "#/admin/storage", Txt: "Admin › Storage"})
	}
	return out
}

func plural(n int, s string) string {
	if n == 1 {
		return "1 " + s
	}
	return itoa(n) + " " + s + "s"
}
