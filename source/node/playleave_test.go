package main

import (
	"testing"
	"time"
)

// A guest who leaves the room, or loses their connection, takes their controller with them,
// and the others' packets do not bring it back.
func TestPlayLeaveUnplugsController(t *testing.T) {
	ready := make(chan struct{})
	close(ready)
	host := &rtcSession{ready: ready, padSlots: newPadSlotBuf()}
	l := &playLink{ID: "leave-test", playRoom: playRoom{padHost: host}}
	a := &playGuest{sid: "leave-a", link: l.ID, joined: 1, playSeat: playSeat{slot: 2}}
	b := &playGuest{sid: "leave-b", link: l.ID, joined: 2, playSeat: playSeat{slot: 3}}
	playHub.Lock()
	defer playHub.Unlock()
	playHub.links[l.ID], playHub.guests[a.sid], playHub.guests[b.sid] = l, a, b
	defer func() {
		delete(playHub.links, l.ID)
		delete(playHub.guests, a.sid)
		delete(playHub.guests, b.sid)
	}()
	sent := func() (gone map[int]bool) {
		gone = map[int]bool{}
		for {
			p, ok := host.nextPadSlot()
			if !ok {
				return
			}
			gone[int(p[1])] = p[16]&1 != 0
		}
	}
	playSendLocked(l, 2, [12]byte{})
	playSendLocked(l, 3, [12]byte{})
	sent()

	playDropGuestLocked(a.sid, "the guest left")
	if got := sent(); len(got) != 1 || !got[0] {
		t.Fatalf("leaving sent %v, want controller 0 unplugged", got)
	}
	playSendLocked(l, 3, [12]byte{1})
	if got := sent(); len(got) != 1 || got[1] || l.plugged[0] {
		t.Fatalf("the other player's packet sent %v and left plugged %v", got, l.plugged)
	}

	now := time.Now()
	playAwayLocked(l, b, now)
	playAwayLocked(l, b, now.Add(time.Second))
	if got := sent(); len(got) != 0 {
		t.Fatalf("a short drop sent %v", got)
	}
	playAwayLocked(l, b, now.Add(playAway))
	if got := sent(); len(got) != 1 || !got[1] {
		t.Fatalf("a lost connection sent %v, want controller 1 unplugged", got)
	}
	playSendLocked(l, 3, [12]byte{1}) // back again
	if got := sent(); len(got) != 2 || got[0] || got[1] {
		t.Fatalf("coming back sent %v", got)
	}
	playDropGuestLocked(b.sid, "the guest left")
	if got := sent(); len(got) != 2 || !got[0] || !got[1] {
		t.Fatalf("the last one leaving sent %v, want both unplugged", got)
	}
}
