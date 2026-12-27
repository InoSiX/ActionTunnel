//go:build linux

package main

// ---------- WebRTC remote screen of a Raspberry Pi or Linux PC ----------
//
// On Windows a tray helper captures and encodes (rtc.go). Here the service does it itself:
// the built-in VNC server's capture (Wayland screencopy, else KMS), ffmpeg for H.264 (the
// Pi 4's encoder chip through V4L2 when it works, else libx264 on the CPU; a Pi 5 has no
// H.264 encoder), and its uinput keyboard and pointer. Video only: no sound, clipboard,
// controllers or file drop, and the first screen only. VNC stays beside it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

// rtcPiOn: AT_RTC_ANYOS=1 keeps the stand-in helper of the Windows protocol for tests.
var rtcPiOn = vncBuiltinOS && os.Getenv("AT_RTC_ANYOS") != "1"

// rtcPiReady: whether this device can share its screen over WebRTC, and if not why ("" on a
// system that never could).
func (a *App) rtcPiReady() (bool, string) {
	if !rtcPiOn {
		return false, ""
	}
	st := vncBuiltinState()
	switch {
	case st == nil || !st.On:
		return false, "Action Tunnel's screen server is switched off on this device (VNC settings)."
	case !st.Ready:
		return false, "Action Tunnel can't see this device's screen: " + st.Error
	case a.ffmpegPath() == "":
		return false, "Screen sharing over WebRTC needs ffmpeg on this device (Deployment › Programs)."
	}
	return true, ""
}

// rtcPiHW: whether ffmpeg can use a hardware H.264 encoder here (Pi 4 and older).
var rtcPiHW struct {
	sync.Mutex
	done, ok bool
}

func rtcPiHardware(ff string) bool {
	rtcPiHW.Lock()
	defer rtcPiHW.Unlock()
	if rtcPiHW.done {
		return rtcPiHW.ok
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "color=size=1280x720:rate=10",
		"-frames:v", "5", "-pix_fmt", "yuv420p", "-c:v", "h264_v4l2m2m", "-f", "h264", "pipe:1").Output()
	rtcPiHW.done, rtcPiHW.ok = true, err == nil && len(out) > 0
	return rtcPiHW.ok
}

type rtcPiOpts struct {
	fps, width, quality int
}

// rtcPiSize: the picture's size for a screen and the viewer's width, both sides even.
func rtcPiSize(sw, sh, width int) (int, int) {
	w := min(sw, width)
	return w &^ 1, (sh * w / sw) &^ 1
}

func rtcPiArgs(sw, sh int, o rtcPiOpts, hw bool) []string {
	w, h := rtcPiSize(sw, sh, o.width)
	args := []string{"-v", "error", "-nostdin", "-probesize", "32", "-analyzeduration", "0", "-fflags", "nobuffer",
		"-f", "rawvideo", "-pix_fmt", "bgr0", "-video_size", fmt.Sprintf("%dx%d", sw, sh), "-framerate", strconv.Itoa(o.fps), "-i", "pipe:0"}
	vf := "format=yuv420p"
	if w != sw || h != sh {
		vf = fmt.Sprintf("scale=%d:%d:flags=fast_bilinear,", w, h) + vf
	}
	// 12 Mb/s at 1080p60 quality 60, less for smaller and lower-quality pictures
	rate := max(1500, min(14000, 12000*(w*h/1000)/2073*o.quality/60))
	if o.fps <= 30 {
		rate = rate * 3 / 4
	}
	args = append(args, "-vf", vf, "-bf", "0", "-g", strconv.Itoa(o.fps*4))
	if hw {
		args = append(args, "-c:v", "h264_v4l2m2m", "-b:v", fmt.Sprintf("%dk", min(rate, 10000)))
	} else {
		args = append(args, "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-profile:v", "baseline",
			"-crf", strconv.Itoa(35-o.quality/5), "-maxrate", fmt.Sprintf("%dk", rate), "-bufsize", fmt.Sprintf("%dk", rate/2))
	}
	return append(args, "-flush_packets", "1", "-f", "avi", "pipe:1")
}

// rtcPiEnc is one running ffmpeg.
type rtcPiEnc struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	errs   bytes.Buffer
	out    atomic.Int64 // frames it has given
	done   chan struct{}
	cancel context.CancelFunc
}

func rtcPiEncoder(ff string, args []string, frame func([]byte)) (*rtcPiEnc, error) {
	ctx, cancel := context.WithCancel(context.Background())
	e := &rtcPiEnc{cmd: exec.CommandContext(ctx, ff, args...), done: make(chan struct{}), cancel: cancel}
	e.cmd.Stderr = &e.errs
	in, err := e.cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := e.cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	e.in = in
	if err := e.cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	go func() {
		rep := &h264Repeater{}
		aviVideo(out, func(b []byte) {
			e.out.Add(1)
			frame(rep.frame(b))
		})
		cancel() // an output that is not understood stops it too
		e.cmd.Wait()
		close(e.done)
	}()
	return e, nil
}

func (e *rtcPiEnc) stop() {
	e.cancel()
	<-e.done
}

// cpuTime: what a process has used so far (Linux, 100 ticks a second).
func rtcPiCPU(pid int) time.Duration {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
	if len(f) < 13 {
		return 0
	}
	u, _ := strconv.ParseInt(f[11], 10, 64)
	s, _ := strconv.ParseInt(f[12], 10, 64)
	return time.Duration(u+s) * 10 * time.Millisecond
}

// note sends JSON to the viewer once its channel is up.
func (s *rtcSession) note(v any) bool {
	s.mu.Lock()
	dc := s.screen
	s.mu.Unlock()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return false
	}
	b, err := json.Marshal(v)
	return err == nil && dc.SendText(string(b)) == nil
}

// rtcPiStart runs a session's screen until it closes.
func (a *App) rtcPiStart(s *rtcSession, ov map[string]any, who string) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.mu.Lock()
	s.stopLocal = func() { cancel(); <-done }
	s.mu.Unlock()
	close(s.ready)
	logf("remote screen: %s opened session %s", who, s.id)
	go func() {
		err := a.rtcPiRun(ctx, s, ov)
		close(done)
		if err == nil || ctx.Err() != nil {
			return
		}
		logf("remote screen: session %s: %v", s.id, err)
		for i := 0; i < 100 && !s.note(map[string]string{"error": "The screen sharing ended: " + err.Error()}); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(time.Second)
		s.close("it could not go on")
	}()
}

func (a *App) rtcPiRun(ctx context.Context, s *rtcSession, ov map[string]any) error {
	if s.video == nil {
		return errors.New("this viewer did not ask for H.264 video, which a Raspberry Pi or Linux PC needs. Update Action Tunnel on the viewing device")
	}
	ff := a.ffmpegPath()
	cp, err := vncOpenCapture()
	if err != nil {
		return err
	}
	defer cp.Close()
	if wc, ok := cp.(*wlCapture); ok {
		if c, _ := ov["cursor"].(bool); c {
			wc.cursor = 1
		}
	}
	in, inErr := vncSharedInput()
	if inErr != nil {
		logf("remote screen: session %s: view only: %v", s.id, inErr)
	}
	hw := rtcPiHardware(ff)
	asked := rtcPiOpts{}
	asked.fps, _ = ov["fps"].(int)
	asked.width, _ = ov["width"].(int)
	asked.quality, _ = ov["quality"].(int)
	// what this device can carry: the Pi 4's chip stops at 1080p30
	opts := func() rtcPiOpts {
		o := asked
		o.width = min(o.width, 1920)
		if hw {
			o.fps = min(o.fps, 30)
		}
		return o
	}
	input := &rtcPiInput{in: in, keys: map[int]bool{}}
	defer input.release()

	var (
		enc          *rtcPiEnc
		buf          []byte
		sw, sh       int
		held         = s.held.Load()
		force        = true // a new encoder needs a picture, changed or not
		refine       int    // repeats of a still picture, which sharpen it
		lastSend     time.Time
		lastRestart  time.Time
		wantKey      bool
		sent         int
		statAt       = time.Now()
		ffCPU, myCPU time.Duration
		cpuNote      string
		started      time.Time
		lastRTP      time.Time
		rtpMu        sync.Mutex
	)
	stop := func() {
		if enc != nil {
			enc.stop()
			enc, ffCPU = nil, 0
		}
	}
	defer stop()
	frame := func(b []byte) {
		rtpMu.Lock()
		defer rtpMu.Unlock()
		now := time.Now()
		var gap time.Duration
		if !lastRTP.IsZero() {
			gap = now.Sub(lastRTP)
		}
		lastRTP = now
		if writeVideoFrame(s.video, b, gap) == nil {
			s.passed(len(b))
		}
	}
	name := func() string {
		if hw {
			return "Pi encoder chip"
		}
		return "libx264 on the CPU"
	}
	told, up := false, false
	cur := opts()
	for ctx.Err() == nil {
		// input first: it must not wait for the picture
		for more := true; more; {
			select {
			case m := <-s.input:
				var ev rtcPiEvent
				if json.Unmarshal([]byte(m), &ev) != nil {
					continue
				}
				switch ev.T {
				case "kf":
					wantKey = true
				case "hold":
					held = ev.On == 1
					if !held {
						force = true
					}
				case "q":
					if ev.FPS > 0 {
						asked.fps = clampInt(ev.FPS, 1, 60, 30)
					}
					if ev.Width > 0 {
						asked.width = clampInt(ev.Width, 640, 3840, 1600)
					}
					if ev.Quality > 0 {
						asked.quality = clampInt(ev.Quality, 20, 95, 60)
					}
				default:
					input.handle(ev)
				}
			case <-s.pad: // no controllers here
			default:
				more = false
			}
		}
		// what was encoded before the path was up reached nobody: start the stream again
		if !up && s.pc.ConnectionState() == webrtc.PeerConnectionStateConnected {
			up = true
			stop()
		}
		if held {
			stop()
			select {
			case <-ctx.Done():
			case <-time.After(50 * time.Millisecond):
			}
			continue
		}
		if w, h := cp.Size(); w != sw || h != sh {
			sw, sh = w, h
			buf = make([]byte, w*h*4)
			stop()
			force = true
		}
		if !told {
			told = s.note(map[string]any{"screen": map[string]any{"monitors": 1, "monitor": 0, "w": sw, "h": sh}}) &&
				s.note(map[string]any{"video": "h264", "encoder": name()})
		}
		// a new encoder for new settings, or for a key frame the viewer asks for
		if now := opts(); enc != nil && (now != cur || wantKey && time.Since(lastRestart) > 1200*time.Millisecond) {
			stop()
		}
		if enc != nil {
			select {
			case <-enc.done:
				msg := strings.TrimSpace(enc.errs.String())
				if !hw {
					return errors.New("ffmpeg stopped: " + firstProbeError(msg))
				}
				logf("remote screen: session %s: the hardware encoder stopped (%s): using the CPU", s.id, firstProbeError(msg))
				hw, told = false, false
				stop()
			default:
				if hw && enc.out.Load() == 0 && sent > 0 && time.Since(started) > 4*time.Second {
					logf("remote screen: session %s: the hardware encoder gives nothing: using the CPU", s.id)
					hw, told = false, false
					stop()
				}
			}
		}
		if enc == nil {
			cur = opts()
			enc, err = rtcPiEncoder(ff, rtcPiArgs(sw, sh, cur, hw), frame)
			if err != nil {
				return errors.New("ffmpeg did not start: " + err.Error())
			}
			started, lastRestart, wantKey, force, ffCPU = time.Now(), time.Now(), false, true, 0
		}
		if d := time.Until(lastSend.Add(time.Second / time.Duration(cur.fps))); d > 0 {
			time.Sleep(d)
		}
		wctx, wcancel := context.WithTimeout(ctx, 50*time.Millisecond)
		werr := cp.Wait(wctx)
		wcancel()
		changed := false
		if werr == nil {
			if w, h := cp.Size(); w != sw || h != sh {
				continue
			}
			changed = len(cp.Copy(buf)) > 0
		} else if !errors.Is(werr, context.DeadlineExceeded) {
			return errors.New("the screen capture stopped: " + werr.Error())
		}
		switch {
		case changed:
			refine = 3
		case force:
			refine = 3 // ffmpeg holds a new stream's first picture until more follow
		case refine > 0:
			refine--
		}
		if changed || force || refine > 0 {
			lastSend = time.Now()
			if _, err := enc.in.Write(buf); err == nil {
				sent++
				force = false
			}
		}
		if d := time.Since(statAt); d >= 2*time.Second {
			c, m := rtcPiCPU(enc.cmd.Process.Pid), rtcPiCPU(os.Getpid())
			if ffCPU > 0 {
				cpuNote = fmt.Sprintf("CPU: encoder %.0f%%, Action Tunnel %.0f%% of one core", 100*float64(c-ffCPU)/float64(d), 100*float64(m-myCPU)/float64(d))
				w, h := rtcPiSize(sw, sh, cur.width)
				s.note(map[string]any{"perf": map[string]any{"want": cur.fps, "sent": float64(sent) / d.Seconds(), "codec": "h264",
					"via": "ffmpeg", "path": cpuNote, "size": fmt.Sprintf("%dx%d", w, h)}})
				if time.Since(s.lastPerfLog) >= 10*time.Second {
					s.lastPerfLog = time.Now()
					logf("remote screen: session %s: %s %dx%d, %.0f of %d fps, %s", s.id, name(), w, h, float64(sent)/d.Seconds(), cur.fps, cpuNote)
				}
			}
			ffCPU, myCPU, sent, statAt = c, m, 0, time.Now()
		}
	}
	return nil
}

// rtcPiEvent is one thing a viewer sends (the same words the Windows helper takes).
type rtcPiEvent struct {
	T       string  `json:"t"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	DX      float64 `json:"dx"`
	DY      float64 `json:"dy"`
	B       int     `json:"b"`
	Rel     int     `json:"rel"`
	Code    string  `json:"code"`
	Key     string  `json:"key"`
	Down    bool    `json:"down"`
	On      int     `json:"on"`
	FPS     int     `json:"fps"`
	Width   int     `json:"width"`
	Quality int     `json:"quality"`
}

type rtcPiInput struct {
	in      vncInput
	x, y    int // 0..vncAbsMax
	buttons uint8
	keys    map[int]bool // held here, let go when the session ends
}

func (p *rtcPiInput) pointer() { p.in.Pointer(p.x, p.y, p.buttons, vncAbsMax+1, vncAbsMax+1) }

func (p *rtcPiInput) key(code int, down bool) {
	if u, ok := p.in.(*vncUinput); ok {
		u.code(code, down)
		if down {
			p.keys[code] = true
		} else {
			delete(p.keys, code)
		}
	}
}

func (p *rtcPiInput) release() {
	if p.in == nil {
		return
	}
	for c := range p.keys {
		p.key(c, false)
	}
	if p.buttons != 0 {
		p.buttons = 0
		p.pointer()
	}
}

func (p *rtcPiInput) handle(ev rtcPiEvent) {
	if p.in == nil {
		return
	}
	at := func(v float64) int { return int(max(0, min(1, v)) * vncAbsMax) }
	switch ev.T {
	case "m":
		p.x, p.y = at(ev.X), at(ev.Y)
		p.pointer()
	case "r": // game mode: moves in the picture's points
		p.x, p.y = max(0, min(vncAbsMax, p.x+int(ev.DX*vncAbsMax/1920))), max(0, min(vncAbsMax, p.y+int(ev.DY*vncAbsMax/1080)))
		p.pointer()
	case "d", "u":
		if ev.B < 0 || ev.B > 2 {
			return
		}
		if ev.Rel == 0 {
			p.x, p.y = at(ev.X), at(ev.Y)
		}
		bit := uint8(1) << ev.B // the browser's 0 left, 1 middle, 2 right, as VNC's mask
		if ev.T == "d" {
			p.buttons |= bit
		} else {
			p.buttons &^= bit
		}
		p.pointer()
	case "w": // a notch is one press of VNC's wheel buttons; dy > 0 is down
		var m uint8
		if ev.DY < 0 {
			m |= 8
		} else if ev.DY > 0 {
			m |= 16
		}
		if ev.DX < 0 {
			m |= 32
		} else if ev.DX > 0 {
			m |= 64
		}
		if m != 0 {
			p.buttons |= m
			p.pointer()
			p.buttons &^= m
			p.pointer()
		}
	case "k":
		if c, ok := rtcLinuxKeys[ev.Code]; ok {
			p.key(c, ev.Down)
		} else if r := []rune(ev.Key); len(r) == 1 && r[0] < 0x7f { // a phone's keyboard may send only the character
			p.in.Key(uint32(r[0]), ev.Down)
		}
	case "cad":
		for _, c := range []int{29, 56, 111} {
			p.key(c, true)
		}
		for _, c := range []int{111, 56, 29} {
			p.key(c, false)
		}
	}
}
