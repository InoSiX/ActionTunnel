package main

// Who is in a voice channel, for a page that has not joined it (the Play Together room window
// shows its four players whether or not the host is in voice).

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"time"
)

type voicePerson struct {
	Name string `json:"name"`
	Ms   uint32 `json:"ms"`
}

// voiceHereFar: what the voice server's device last said, asked again when it is old. Asked in
// the background: the room's answers follow controller buttons and must not wait on it.
var voiceHereFar = struct {
	sync.Mutex
	m map[string]*voiceHereAns
}{m: map[string]*voiceHereAns{}}

type voiceHereAns struct {
	at   time.Time
	busy bool
	l    []voicePerson
}

func (a *App) voiceHereLocal(ch string) []voicePerson {
	l := []voicePerson{}
	a.mumbleMu.Lock()
	ms := a.mumbleS
	a.mumbleMu.Unlock()
	if ms == nil || ch == "" {
		return l
	}
	ms.mu.Lock()
	for _, s := range ms.sess {
		if c := ms.chans[s.ch]; c != nil && c.name == ch {
			l = append(l, voicePerson{s.name, s.lat})
		}
	}
	ms.mu.Unlock()
	sort.Slice(l, func(i, j int) bool { return l[i].Name < l[j].Name })
	return l
}

// voiceHere gives the people in the channel, and a key that changes when who they are does.
func (a *App) voiceHere(ch string) ([]voicePerson, string) {
	a.mu.Lock()
	holder, self := a.roleHolder("voice"), a.node.NodeID
	a.mu.Unlock()
	var l []voicePerson
	if holder == "" || holder == self {
		l = a.voiceHereLocal(ch)
	} else {
		voiceHereFar.Lock()
		for k, v := range voiceHereFar.m {
			if time.Since(v.at) > time.Hour && !v.busy {
				delete(voiceHereFar.m, k)
			}
		}
		v := voiceHereFar.m[ch]
		if v == nil {
			v = &voiceHereAns{l: []voicePerson{}}
			voiceHereFar.m[ch] = v
		}
		if !v.busy && time.Since(v.at) > 3*time.Second {
			v.busy = true
			go func() {
				got := []voicePerson{}
				if resp, err := a.peerDo(holder, "GET", "/api/peer/voicehere?ch="+url.QueryEscape(ch), nil, "", 8*time.Second); err == nil {
					if resp.StatusCode == http.StatusOK {
						_ = json.NewDecoder(io.LimitReader(resp.Body, 32768)).Decode(&got)
					}
					resp.Body.Close()
				}
				voiceHereFar.Lock()
				v.l, v.at, v.busy = got, time.Now(), false
				voiceHereFar.Unlock()
			}()
		}
		l = v.l
		voiceHereFar.Unlock()
	}
	key := ""
	for _, p := range l {
		key += p.Name + "\n"
	}
	return l, key
}

// GET /api/peer/voicehere?ch=
func (a *App) hPeerVoiceHere(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, a.voiceHereLocal(r.URL.Query().Get("ch")))
}
