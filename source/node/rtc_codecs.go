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
	"bytes"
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
		{"libsvtav1", []string{"-preset", "12", "-svtav1-params", "lookahead=0:pred-struct=1:fast-decode=1:rc=2:enable-overlays=0:scd=0"}},
		{"libaom-av1", []string{"-usage", "realtime", "-cpu-used", "8", "-lag-in-frames", "0", "-row-mt", "1", "-tune-content", "screen"}},
	},
	"vp9": {
		{"vp9_qsv", []string{"-preset", "veryfast", "-async_depth", "1"}},
		{"libvpx-vp9", []string{"-deadline", "realtime", "-cpu-used", "8", "-lag-in-frames", "0", "-row-mt", "1", "-aq-mode", "3", "-error-resilient", "1", "-tile-columns", "2", "-static-thresh", "100", "-tune-content", "screen"}},
	},
	"vp8": {
		{"libvpx", []string{"-deadline", "realtime", "-cpu-used", "16", "-lag-in-frames", "0", "-error-resilient", "1", "-static-thresh", "100"}},
	},
}

var rtcCodecProbe = struct {
	sync.Mutex
	bin     string
	at      time.Time
	running bool
	works   map[string]string // codec -> encoder that works
	why     map[string]string // codec -> short reason when unavailable
}{}

func rtcIsHWEncoder(name string) bool {
	return strings.HasSuffix(name, "_nvenc") || strings.HasSuffix(name, "_qsv") || strings.HasSuffix(name, "_amf")
}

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
	case "h265": // after 1.0.3: a phone's Fast capture, or a PC's graphics card (H.265 Smooth)
		return webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH265, ClockRate: 90000}, true
	}
	return webrtc.RTPCodecCapability{}, false
}

// rtcCodecs: the codecs this PC can send, best first ("h264" always on Windows), and the
// ffmpeg encoder for the others. Starts the check in the background when it is due.
func (a *App) rtcCodecs() ([]string, map[string]string) {
	out, enc, _, _ := a.rtcCodecsDetailed()
	return out, enc
}

// rtcCodecsDetailed also reports whether ffmpeg is present and why any codec probe failed.
func (a *App) rtcCodecsDetailed() ([]string, map[string]string, bool, map[string]string) {
	out := []string{}
	enc := map[string]string{}
	why := map[string]string{}
	if pi, _ := a.rtcPiReady(); pi {
		return []string{"h264"}, enc, true, why
	}
	if !rtcOS {
		return out, enc, false, why
	}
	ff := a.ffmpegPath()
	hasFF := ff != ""
	rtcCodecProbe.Lock()
	if hasFF && !rtcCodecProbe.running && (rtcCodecProbe.bin != ff || time.Since(rtcCodecProbe.at) > 6*time.Hour) {
		rtcCodecProbe.running = true
		go rtcProbeEncoders(ff)
	}
	if hasFF && rtcCodecProbe.bin == ff {
		for _, c := range []string{"av1", "vp9", "vp8"} {
			if e := rtcCodecProbe.works[c]; e != "" {
				out = append(out, c)
				enc[c] = e
			} else if r := rtcCodecProbe.why[c]; r != "" {
				why[c] = r
			}
		}
	} else if hasFF && rtcCodecProbe.running {
		for _, c := range []string{"av1", "vp9", "vp8"} {
			why[c] = "still checking ffmpeg encoders"
		}
	}
	rtcCodecProbe.Unlock()
	// after 1.0.3: H.265 Smooth when the graphics card has an HEVC encoder (no software one)
	if ok, r := rtcHasHWHevc(); ok {
		out = append([]string{"h265"}, out...)
	} else if r != "" {
		why["h265"] = r
	}
	// Native zero-copy AV1 when the graphics card has a hardware AV1 MFT (no ffmpeg required)
	if ok, _ := rtcHasHWAV1(); ok {
		has := false
		for _, c := range out {
			if c == "av1" {
				has = true
			}
		}
		if !has {
			out = append([]string{"av1"}, out...)
		}
	}
	return append(out, "h264"), enc, hasFF, why
}

func firstProbeError(stderr string) string {
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Svt[info]:") || strings.HasPrefix(line, "Svt[warn]:") {
			continue
		}
		if len(line) > 160 {
			line = line[:160] + "…"
		}
		return line
	}
	return "encoder test failed"
}

// rtcProbeEncoders tries each encoder this ffmpeg lists on a few frames: hardware encoders
// are listed even where the graphics card has none.
func rtcProbeEncoders(ff string) {
	works := map[string]string{}
	why := map[string]string{}
	cmd := exec.Command(ff, "-hide_banner", "-encoders")
	hideWindow(cmd)
	listed, err := cmd.Output()
	if err != nil {
		logf("remote screen: ffmpeg -encoders failed (%s): %v", ff, err)
	}
	for codec, list := range rtcEncoders {
		var errs []string
		for _, e := range list {
			if !strings.Contains(string(listed), " "+e.name+" ") {
				continue
			}
			pix := "yuv420p"
			if rtcIsHWEncoder(e.name) {
				pix = "nv12"
			}
			args := []string{"-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=15:duration=0.4",
				"-pix_fmt", pix, "-c:v", e.name}
			args = append(args, e.args...)
			args = append(args, "-b:v", "1M", "-f", "null", "-")
			t := exec.Command(ff, args...)
			var stderr bytes.Buffer
			t.Stderr = &stderr
			hideWindow(t)
			done := make(chan error, 1)
			if err := t.Start(); err != nil {
				errs = append(errs, e.name+": "+err.Error())
				continue
			}
			go func() { done <- t.Wait() }()
			select {
			case err := <-done:
				if err == nil {
					works[codec] = e.name
				} else {
					errs = append(errs, e.name+": "+firstProbeError(stderr.String()))
				}
			case <-time.After(20 * time.Second):
				t.Process.Kill()
				errs = append(errs, e.name+": timed out")
			}
			if works[codec] != "" {
				break
			}
		}
		if works[codec] == "" {
			if len(errs) == 0 {
				if codec != "h264" {
					why[codec] = "this ffmpeg build lists no " + strings.ToUpper(codec) + " encoders"
				}
			} else if codec != "h264" {
				why[codec] = errs[len(errs)-1]
			}
			if len(errs) > 0 {
				logf("remote screen: %s unavailable (%s)", codec, strings.Join(errs, "; "))
			}
		}
	}
	rtcCodecProbe.Lock()
	rtcCodecProbe.bin, rtcCodecProbe.at, rtcCodecProbe.works, rtcCodecProbe.why, rtcCodecProbe.running = ff, time.Now(), works, why, false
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
		case "h265":
			return strings.Contains(up, " H265/90000")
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
