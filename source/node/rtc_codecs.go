package main

// ---------- 0.9.3: AV1, VP9 and VP8 for the remote screen ----------
//
// H.264 comes from Windows itself (Media Foundation, in the tray app). AV1, VP9 and VP8 are
// encoded by ffmpeg on the PC, when it is installed there (Deployment › Programs, or the
// player's "Install ffmpeg"), with the best encoder that really works on this PC: the
// graphics card's (NVIDIA, Intel, AMD) first, else the software one. The viewer offers only
// the codecs both ends have: this PC's list is in /api/rtc/config, the browser's or the
// phone's decoders are its own.

import (
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

// rtcEncoders: per codec, the ffmpeg encoders to try in order, with their low-delay options.
var rtcEncoders = map[string][]struct {
	name string
	args []string
}{
	"av1": {
		{"av1_nvenc", []string{"-preset", "p1", "-tune", "ull", "-zerolatency", "1", "-rc", "cbr"}},
		{"av1_qsv", []string{"-preset", "veryfast", "-async_depth", "1", "-look_ahead_depth", "0"}},
		{"av1_amf", []string{"-usage", "ultralowlatency", "-quality", "speed"}},
		{"libsvtav1", []string{"-preset", "12", "-svtav1-params", "lookahead=0:pred-struct=1:fast-decode=1"}},
		{"libaom-av1", []string{"-usage", "realtime", "-cpu-used", "10", "-lag-in-frames", "0", "-row-mt", "1"}},
	},
	"vp9": {
		{"vp9_qsv", []string{"-preset", "veryfast", "-async_depth", "1"}},
		{"libvpx-vp9", []string{"-deadline", "realtime", "-cpu-used", "8", "-lag-in-frames", "0", "-row-mt", "1", "-error-resilient", "1", "-tile-columns", "2"}},
	},
	"vp8": {
		{"libvpx", []string{"-deadline", "realtime", "-cpu-used", "16", "-lag-in-frames", "0", "-error-resilient", "1"}},
	},
}

var rtcCodecProbe = struct {
	sync.Mutex
	bin     string
	at      time.Time
	running bool
	works   map[string]string // codec -> encoder that works
}{}

// rtcCodecMime: the WebRTC track type of each codec.
func rtcCodecMime(c string) (webrtc.RTPCodecCapability, bool) {
	switch c {
	case "av1":
		return webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeAV1, ClockRate: 90000}, true
	case "vp9":
		return webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP9, ClockRate: 90000, SDPFmtpLine: "profile-id=0"}, true
	case "vp8":
		return webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}, true
	case "h264":
		return webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"}, true
	}
	return webrtc.RTPCodecCapability{}, false
}

// rtcCodecs: the codecs this PC can send, best first ("h264" always on Windows), and the
// ffmpeg encoder for the others. Starts the check in the background when it is due.
func (a *App) rtcCodecs() ([]string, map[string]string) {
	out := []string{}
	enc := map[string]string{}
	if !rtcOS {
		return out, enc
	}
	ff := a.ffmpegPath()
	rtcCodecProbe.Lock()
	if ff != "" && !rtcCodecProbe.running && (rtcCodecProbe.bin != ff || time.Since(rtcCodecProbe.at) > 6*time.Hour) {
		rtcCodecProbe.running = true
		go rtcProbeEncoders(ff)
	}
	if ff != "" && rtcCodecProbe.bin == ff {
		for _, c := range []string{"av1", "vp9", "vp8"} {
			if e := rtcCodecProbe.works[c]; e != "" {
				out = append(out, c)
				enc[c] = e
			}
		}
	}
	rtcCodecProbe.Unlock()
	return append(out, "h264"), enc
}

// rtcProbeEncoders tries each encoder this ffmpeg lists on a few frames: hardware encoders
// are listed even where the graphics card has none.
func rtcProbeEncoders(ff string) {
	works := map[string]string{}
	cmd := exec.Command(ff, "-hide_banner", "-encoders")
	hideWindow(cmd)
	listed, _ := cmd.Output()
	for codec, list := range rtcEncoders {
		for _, e := range list {
			if !strings.Contains(string(listed), " "+e.name+" ") {
				continue
			}
			args := []string{"-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=15:duration=0.4",
				"-pix_fmt", "yuv420p", "-c:v", e.name}
			args = append(args, e.args...)
			args = append(args, "-b:v", "1M", "-f", "null", "-")
			t := exec.Command(ff, args...)
			hideWindow(t)
			done := make(chan error, 1)
			if err := t.Start(); err != nil {
				continue
			}
			go func() { done <- t.Wait() }()
			select {
			case err := <-done:
				if err == nil {
					works[codec] = e.name
				}
			case <-time.After(20 * time.Second):
				t.Process.Kill()
			}
			if works[codec] != "" {
				break
			}
		}
	}
	rtcCodecProbe.Lock()
	rtcCodecProbe.bin, rtcCodecProbe.at, rtcCodecProbe.works, rtcCodecProbe.running = ff, time.Now(), works, false
	rtcCodecProbe.Unlock()
	if len(works) > 0 {
		logf("remote screen: ffmpeg can send %v", works)
	}
}

// rtcEncoderArgs: the ffmpeg options of an encoder (for the tray app).
func rtcEncoderArgs(name string) []string {
	for _, l := range rtcEncoders {
		for _, e := range l {
			if e.name == name {
				return e.args
			}
		}
	}
	return nil
}

// rtcPickCodec: the codec the viewer asked for when this PC and the offer both have it;
// else H.264 when the offer has it; "" for pictures only.
func rtcPickCodec(want, sdp string, have []string) string {
	up := strings.ToUpper(sdp)
	if !strings.Contains(up, "M=VIDEO") {
		return ""
	}
	inOffer := func(c string) bool {
		switch c {
		case "av1":
			return strings.Contains(up, " AV1/90000") || strings.Contains(up, " AV1X/90000")
		case "vp9":
			return strings.Contains(up, " VP9/90000")
		case "vp8":
			return strings.Contains(up, " VP8/90000")
		case "h264":
			return strings.Contains(up, "H264")
		}
		return false
	}
	for _, c := range have {
		if c == want && inOffer(c) {
			return c
		}
	}
	if inOffer("h264") {
		return "h264"
	}
	return ""
}
