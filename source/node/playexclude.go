package main

// Play Together's Exclude Audio List: programs whose sound is never sent to guests, so that a
// call on the sharing PC stays private. One list for the whole cluster (SiteSettings.PlayExclude,
// edited under Settings, Cluster). The Windows capture helper gets it as program names.

import "strings"

// playExcludeDefault: the popular voice and call programs.
var playExcludeDefault = []string{"Discord", "Microsoft Teams", "Zoom", "Skype", "Slack", "WhatsApp", "Telegram",
	"Signal", "TeamSpeak", "Mumble", "Webex", "Viber", "Element", "LINE", "WeChat"}

// playExcludeNames: the programs behind a name, where they differ from the name itself.
var playExcludeNames = map[string][]string{
	"discord":         {"discord", "discordptb", "discordcanary", "vesktop"},
	"microsoft teams": {"teams", "ms-teams"},
	"whatsapp":        {"whatsapp", "whatsapp.root"},
	"teamspeak":       {"teamspeak", "ts3client_win64", "ts3client_win32"},
	"webex":           {"webex", "ciscocollabhost", "atmgr"},
	"wechat":          {"wechat", "weixin"},
}

func (s *SiteSettings) playExclude() []string {
	if s.PlayExclude == nil {
		return playExcludeDefault
	}
	return *s.PlayExclude
}

// cleanPlayExclude trims the entries and drops empty, repeated and over-long ones. A file name
// or a whole path becomes the program's name. Never nil: an empty list stays empty.
func cleanPlayExclude(in []string) []string {
	out, seen := []string{}, map[string]bool{}
	for _, n := range in {
		n = strings.TrimSpace(strings.Trim(strings.TrimSpace(n), `"`))
		if i := strings.LastIndexAny(n, `\/`); i >= 0 {
			n = n[i+1:]
		}
		if len(n) > 4 && strings.EqualFold(n[len(n)-4:], ".exe") {
			n = n[:len(n)-4]
		}
		k := strings.ToLower(n)
		if n == "" || len(n) > 64 || seen[k] || len(out) >= 64 {
			continue
		}
		seen[k] = true
		out = append(out, n)
	}
	return out
}

// playExcludeExes: the list as program names, as Windows knows the processes.
func playExcludeExes(list []string) []string {
	var out []string
	for _, n := range list {
		k := strings.ToLower(n)
		if exes, ok := playExcludeNames[k]; ok {
			out = append(out, exes...)
		} else {
			out = append(out, k)
		}
	}
	return out
}
