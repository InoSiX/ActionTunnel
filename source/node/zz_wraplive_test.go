package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

type dropper struct {
	interceptor.NoOp
	p float64
}

func (d *dropper) NewInterceptor(string) (interceptor.Interceptor, error) { return d, nil }
func (d *dropper) BindLocalStream(i *interceptor.StreamInfo, w interceptor.RTPWriter) interceptor.RTPWriter {
	return interceptor.RTPWriterFunc(func(h *rtp.Header, b []byte, a interceptor.Attributes) (int, error) {
		if rand.Float64() < d.p {
			return len(b), nil
		}
		return w.Write(h, b, a)
	})
}

// a page server with a file as the shared screen: WRAPLIVE=<file.h265> WRAPLOSS=0.02
func TestWrapLive(t *testing.T) {
	file := os.Getenv("WRAPLIVE")
	if file == "" {
		t.Skip()
	}
	loss, _ := strconv.ParseFloat(os.Getenv("WRAPLOSS"), 64)
	gap, _ := strconv.Atoi(os.Getenv("WRAPGAP"))
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var aus [][]byte
	for _, p := range bytes.Split(raw, []byte{0, 0, 0, 1, 0x46, 1}) {
		if len(p) > 0 {
			aus = append(aus, append([]byte{0, 0, 0, 1, 0x46, 1}, p...))
		}
	}
	var plis, kfs, sent atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/assets/{name}", hAsset)
	mux.HandleFunc("/guest/play", func(w http.ResponseWriter, r *http.Request) {
		b, _ := webFS.ReadFile("web/play-guest.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; img-src 'self' data: blob:; media-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'; font-src 'self' data:")
		w.Write(b)
	})
	mux.HandleFunc("/teststats", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"pli": plis.Load(), "kf": kfs.Load(), "sent": sent.Load(), "aus": len(aus)})
	})
	mux.HandleFunc("/api/guest/play/{op}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SDP             string
			NoHEVC, Wrap265 bool
		}
		json.NewDecoder(r.Body).Decode(&in)
		switch r.PathValue("op") {
		case "join":
			writeJSON(w, 200, map[string]any{"sid": "x", "name": "t", "host": "test", "label": "Test", "player": 2, "ice": []any{}, "ok": true})
		case "offer":
			wrap := offerTakesWrap(in.SDP, in.Wrap265)
			fmt.Println("offer: wrap265", in.Wrap265, "nohevc", in.NoHEVC, "has H265", strings.Contains(in.SDP, " H265/90000"))
			m := &webrtc.MediaEngine{}
			m.RegisterDefaultCodecs()
			m.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: playoutDelayURI}, webrtc.RTPCodecTypeVideo)
			on := &atomic.Bool{}
			on.Store(true)
			reg := &interceptor.Registry{}
			reg.Add(&dropper{p: loss})
			reg.Add(&plainResend{on: on})
			webrtc.RegisterDefaultInterceptors(m, reg)
			se := webrtc.SettingEngine{}
			se.SetIncludeLoopbackCandidate(true)
			se.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
			se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
			pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se), webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(reg)).NewPeerConnection(webrtc.Configuration{})
			if err != nil {
				fail(w, 500, err.Error())
				return
			}
			s := &rtcSession{input: make(chan string, 16)}
			pc.OnDataChannel(func(dc *webrtc.DataChannel) {
				if dc.Label() == "screen" && wrap {
					s.wrapKeyAsks(dc)
				}
			})
			pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: in.SDP})
			tr := newSwapTrack("h265", "screen")
			tr.wrap, tr.atOnce = wrap, true
			snd, err := pc.AddTrack(tr)
			if err != nil {
				fail(w, 500, err.Error())
				return
			}
			go func() {
				for {
					ps, _, err := snd.ReadRTCP()
					if err != nil {
						return
					}
					for _, p := range ps {
						if _, ok := p.(*rtcp.PictureLossIndication); ok {
							plis.Add(1)
						}
					}
				}
			}()
			ans, err := pc.CreateAnswer(nil)
			if err != nil {
				fail(w, 500, err.Error())
				return
			}
			g := webrtc.GatheringCompletePromise(pc)
			pc.SetLocalDescription(ans)
			<-g
			go func() {
				tk := time.NewTicker(time.Second / 60)
				defer tk.Stop()
				i := 0
				for range tk.C {
					st := pc.ConnectionState()
					if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
						return
					}
					select {
					case <-s.input:
						kfs.Add(1)
						for !hevcKeyFrame(aus[i%len(aus)]) {
							i++
						}
					default:
					}
					if st == webrtc.PeerConnectionStateConnected {
						if gap > 0 && i%gap == gap-1 { // this picture never comes
							tr.num++
							i++
							continue
						}
						writeVideoFrame(tr, aus[i%len(aus)], time.Second/60)
						sent.Add(1)
						i++
					}
				}
			}()
			writeJSON(w, 200, map[string]any{"id": "x", "sdp": pc.LocalDescription().SDP, "codec": "h265", "wrap": wrap})
		default:
			writeJSON(w, 200, map[string]any{"label": "Test", "by": "t", "max": 3, "players": []any{}})
		}
	})
	fmt.Println("open http://127.0.0.1:8899/guest/play?n=x#x")
	t.Fatal(http.ListenAndServe("127.0.0.1:8899", mux))
}
