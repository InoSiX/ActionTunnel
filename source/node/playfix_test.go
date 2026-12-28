package main

import (
	"strings"
	"testing"

	"github.com/pion/webrtc/v4"
)

// A name that comes round again (a Play Together guest joining its voice) is marked once.
func TestGuestNameMarkedOnce(t *testing.T) {
	for in, want := range map[string]string{
		"Test guest": "Test guest (guest)", "Test guest (guest)": "Test guest (guest)", "": "Guest (guest)", "(guest)": "Guest (guest)",
	} {
		if got := guestName(in); got != want {
			t.Errorf("guestName(%q) = %q, want %q", in, got, want)
		}
	}
}

// A guest's sound has a stream of its own, so the picture is not held back to match it.
func TestSoundStreamName(t *testing.T) {
	for _, c := range []struct{ got, want []string }{{nil, []string{"screen"}}, {[]string{"screen-sound"}, []string{"screen-sound"}}} {
		pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		tr, err := rtcAddAudio(pc, c.got...)
		if err != nil {
			t.Fatal(err)
		}
		if tr.StreamID() != c.want[0] || !strings.HasPrefix(tr.ID(), "audio") {
			t.Errorf("stream %q, want %q", tr.StreamID(), c.want[0])
		}
		pc.Close()
	}
}
