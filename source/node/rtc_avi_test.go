package main

import (
	"bytes"
	"os/exec"
	"testing"
)

// every frame ffmpeg encodes must come out of the AVI pipe as one H.264 picture
func TestAviVideo(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=30", "-frames:v", "45",
		"-pix_fmt", "yuv420p", "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-g", "15", "-f", "avi", "pipe:1").Output()
	if err != nil {
		t.Skip("ffmpeg can't encode H.264 here: " + err.Error())
	}
	rep, n := &h264Repeater{}, 0
	aviVideo(bytes.NewReader(out), func(b []byte) {
		if !bytes.HasPrefix(rep.frame(b), []byte{0, 0}) {
			t.Fatalf("frame %d is not H.264 Annex B", n)
		}
		n++
	})
	if n != 45 {
		t.Fatalf("%d frames, want 45", n)
	}
}

func TestH264Repeater(t *testing.T) {
	p := &h264Repeater{}
	first := []byte{0, 0, 0, 1, 0x67, 1, 0, 0, 0, 1, 0x68, 2, 0, 0, 0, 1, 0x65, 3}
	if got := p.frame(first); !bytes.Equal(got, first) {
		t.Fatal("a key frame with its parameter sets must stay as it is")
	}
	bare := []byte{0, 0, 0, 1, 0x65, 4}
	if got := p.frame(bare); !bytes.Equal(got, first[:12]) && !bytes.HasPrefix(got, first[:12]) {
		t.Fatalf("parameter sets not repeated: %v", got)
	}
}
