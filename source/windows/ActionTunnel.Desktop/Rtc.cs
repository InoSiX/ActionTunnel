using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.IO;
using System.Linq;
using System.Net.WebSockets;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Remote screen over WebRTC (0.6.8), the part in the signed-in session. The service
    /// holds the WebRTC connection to the viewer; this captures the screen (JPEG, only when
    /// the picture changed) and injects the viewer's mouse and keyboard. It talks to the
    /// service over a WebSocket on 127.0.0.1, whose certificate is pinned.
    /// </summary>
    internal sealed class RtcStreamer
    {
        public static readonly ConcurrentDictionary<string, RtcStreamer> Active = new ConcurrentDictionary<string, RtcStreamer>();
        readonly string sid, viewer;
        readonly int port;
        int fps, width, quality, monitor;
        // 1.0.1: the viewer shows its own mouse pointer when it has one; drawing the PC's on top
        // of the picture gave two pointers (the drawn one lagging behind). Only touch viewers ask for it.
        bool drawCursor = true;
        /// <summary>
        /// 0.7.0: started by the service as SYSTEM in the console session ("--rtc-agent"), not
        /// by the tray app. Windows lets it send keys and clicks to programs running as
        /// administrator (games such as FFXI) and to the sign-in and lock screens, which it
        /// can also capture. Capture and input run on one thread that follows the desktop
        /// that has the input (the normal one, or the secure one while it is shown).
        /// </summary>
        public bool Agent;
        // after 1.0.7: the viewer keeps a connection per tab; a hidden one captures and sends nothing
        volatile bool held;
        // H.264 and H.265 change places while connected: what was asked for, taken up by the
        // capture loop; switchedFrom is where to go back when the new one cannot be had
        string nextCodec, switchedFrom = ""; volatile bool nextEco;
        // after 1.0.10: no codec may wait forever for a picture. Set when one is owed (the start, another
        // screen or codec, a capture opened again), cleared when one is sent; see NoPicture.
        DateTime waitPic; int noPicStage;
        bool canH264;    // the service's track takes H.264, so H.265 can give way to it
        string dcStuck;  // the service: H.265 frames are not getting through to the viewer
        string grabErr = "";
        const int NoPictureSeconds = 4;
        void OwePicture() { if (waitPic == DateTime.MinValue) { waitPic = DateTime.UtcNow; NewWait(); } }
        // what happened while a picture was owed, and when: it goes to the log with the first picture
        DateTime waitStart = DateTime.UtcNow;
        readonly List<string> trail = new List<string>();
        void NewWait() { waitStart = DateTime.UtcNow; trail.Clear(); }
        static string Secs(double ms) => (ms / 1000).ToString("0.0", System.Globalization.CultureInfo.InvariantCulture) + " s";
        /// <summary>Notes a step while a picture is owed (each only once, so a loop that retries does not fill the line).</summary>
        void Mark(string what)
        {
            if (waitPic == DateTime.MinValue || trail.Count >= 24 || trail.Any(t => t.StartsWith(what + " @", StringComparison.Ordinal))) return;
            trail.Add(what + " @ " + Secs((DateTime.UtcNow - waitStart).TotalMilliseconds));
        }
        /// <summary>A step on the desktop thread that took long: that is time no picture could be sent.</summary>
        void Slow(string step, System.Diagnostics.Stopwatch clock, double t0)
        {
            var ms = clock.Elapsed.TotalMilliseconds - t0;
            if (ms > 1000) Mark(step + " took " + Secs(ms));
        }
        string Trail() => trail.Count == 0 ? "" : "; " + string.Join(", ", trail);
        readonly DeskThread desk = new DeskThread();
        // 0.8.0: DXGI Desktop Duplication first (fast, sees the lock screen); GDI when it cannot
        readonly DxgiCapture dx = new DxgiCapture();
        string capVia = "";
        double capMs, encMs; int sentFrames;
        string clipOut; // the PC's clipboard text, waiting to go to the viewer
        // "Share clipboard": what is copied here while connected goes to the viewer by itself
        volatile bool clipShare;
        uint clipSeq; string clipSame = ""; DateTime clipAt; // clipSeq, clipSame: the desk thread's own
        [DllImport("user32.dll")] static extern uint GetClipboardSequenceNumber();

        /// <summary>
        /// The clipboard needs a single-threaded apartment, which the desktop thread must not be
        /// (see <see cref="DeskThread"/>): each use runs on a short thread of its own.
        /// </summary>
        static T Sta<T>(Func<T> f)
        {
            T r = default; Exception fail = null;
            var t = new Thread(() => { try { r = f(); } catch (Exception e) { fail = e; } }) { IsBackground = true, Name = "rtc-clipboard" };
            t.SetApartmentState(ApartmentState.STA);
            t.Start(); t.Join();
            if (fail != null) throw new InvalidOperationException(fail.Message, fail);
            return r;
        }

        /// <summary>The clipboard text when something new was copied on this PC, else null. On the desk thread.</summary>
        string SharedClip()
        {
            var seq = GetClipboardSequenceNumber();
            if (seq == clipSeq) return null;
            if (held) { clipSeq = seq; return null; } // a hidden tab leaves it to the one in front
            try
            {
                var t = Sta(() => Clipboard.ContainsText() ? Clipboard.GetText() : "").Replace("\r\n", "\n");
                clipSeq = seq;
                if (t.Length == 0 || t.Length > 60000 || t == clipSame) return null;
                clipSame = t;
                return t;
            }
            catch { return null; } // another program has it open: the next look reads it
        }
        readonly ClientWebSocket ws = new ClientWebSocket();
        readonly CancellationTokenSource stop = new CancellationTokenSource();
        volatile bool force = true;
        Rectangle bounds;
        // 0.7.6: H.264 on a WebRTC video track when the viewer takes it; JPEG otherwise
        bool h264; // 0.9.3: any video track (vcodec says which)
        string vcodec = "h264", ffmpeg = "", ffEncoder = "";
        List<string> ffArgs = new List<string>();
        volatile bool reinit = true;
        IVideoEncoder enc264;
        // 1.0.2: ffmpeg capturing the screen itself (picture stays on the graphics card); null when not in use
        volatile FfCapture ffc;
        string ffWhy = ""; bool ffOff, ffWorked; DateTime ffRetry = DateTime.MinValue; bool videoTold;
        // native zero-copy D3D11 DXGI -> ID3D11VideoProcessor -> Hardware H.264 MFT (null when not in use)
        volatile ZeroCopyH264 zc;
        bool zcWaitKey;

        static bool IsAnnexBKey(byte[] f, bool hevc)
        {
            for (int i = 0; i + 3 < f.Length; i++)
            {
                if (f[i] != 0 || f[i + 1] != 0 || f[i + 2] != 1) continue;
                if (hevc)
                {
                    int nt = (f[i + 3] >> 1) & 0x3F;
                    if (nt >= 16 && nt <= 21) return true;
                }
                else
                {
                    int nt = f[i + 3] & 0x1F;
                    if (nt == 5) return true;
                }
                i += 3;
            }
            return false;
        }
        string zcWhy = ""; bool zcWorked, hevcAll, allOff, allWorked;
        readonly HashSet<string> zcOffCodecs = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        bool zcOff => zcOffCodecs.Contains(vcodec);
        // All screens: the viewer asks for each screen at the Quality width, up to what it can show
        int allMax; string allTold = "";
        // Play Together: two screens shared together (monitor is -1 then)
        int pairA = -1, pairB = -1;

        /// <summary>The width of all screens together with each one at the Quality width.</summary>
        int AllWant(Rectangle b) => (int)(b.Width * Math.Min(1.0, (double)width / Math.Max(1, Screen.AllScreens.Max(s => s.Bounds.Width)))) & ~1;

        /// <summary>Tells the viewer, once, that All is sent smaller than that and with what.</summary>
        async Task AllNote(Rectangle b, int got, string codec, string why)
        {
            if (monitor >= 0) { allTold = ""; return; }
            int want = AllWant(b);
            string key = want + "/" + got + "/" + codec;
            if (allMax == 0 || got >= want - 8 || key == allTold) return;
            allTold = key;
            await Note(new Dictionary<string, object> { { "allCap", new Dictionary<string, object> { { "want", want }, { "got", got }, { "codec", codec }, { "max", allMax }, { "why", why } } } });
        } DateTime zcRetry = DateTime.MinValue;
        double zcNextMs;
        int zcNew; double zcNewAt, zcNewGap; // new (not repeated) pictures since the last timing note
        // Bounded background send queue so slow frame sends never stall ZeroCopy capture at 60 fps.
        readonly object zcSendLock = new object();
        readonly Queue<(byte[] data, bool isKey)> zcSendQ = new Queue<(byte[] data, bool isKey)>();
        SemaphoreSlim zcSendSig;
        Task zcSendTask;
        volatile bool zcSendWaitKey;
        CancellationToken zcSendTok;
        void EnsureZcSender(ZeroCopyH264 z)
        {
            if (zcSendTask != null && !zcSendTask.IsCompleted) return;
            if (zcSendSig == null) zcSendSig = new SemaphoreSlim(0);
            zcSendTok = stop.Token;
            zcSendTask = Task.Run(async () =>
            {
                try
                {
                    while (!zcSendTok.IsCancellationRequested)
                    {
                        await zcSendSig.WaitAsync(zcSendTok);
                        while (true)
                        {
                            byte[] m = null;
                            lock (zcSendLock)
                            {
                                if (zcSendQ.Count > 0) m = zcSendQ.Dequeue().data;
                            }
                            if (m == null) break;
                            await SendFrame(m);
                        }
                    }
                }
                catch { }
            });
        }
        bool EnqueueZcFrame(ZeroCopyH264 z, byte[] m, bool isKey)
        {
            EnsureZcSender(z);
            lock (zcSendLock)
            {
                if (zcSendWaitKey && !isKey) return false;
                // Keep at most 3 encoded frames in flight; if full, drop stale frames and force a fresh IDR.
                if (zcSendQ.Count >= 3)
                {
                    zcSendQ.Clear();
                    if (!isKey)
                    {
                        zcSendWaitKey = true;
                        z.KeyFrame();
                        return false;
                    }
                }
                zcSendQ.Enqueue((m, isKey));
                if (isKey) zcSendWaitKey = false;
            }
            zcSendSig.Release();
            return true;
        }
        // after 1.0.3: a duplication that gives no first picture (a still sign-in screen): repaint, then GDI
        DateTime zcOpenedAt; bool zcNudged; int zcNoPic; string zcNoPicDesk = "";
        // after 1.0.3: feel first. Every choice but "eco" repeats the last picture up to the frame rate asked for
        bool zcSmooth = true; // true: locked fps, repeats last NV12 GPU slot (also Auto and older viewers)
        bool zcEco;    // "eco": change-driven and at most 30 fps
        int zcTail;    // H.264 Eco: repeats still owed after the last change
        readonly RemotePads pads = new RemotePads();
        bool play; // after 1.0.2: a Play Together guest (screen and controllers only)
        bool guest; // a remote desktop link's guest: the whole PC, but not Action Tunnel on it
        readonly HashSet<int> guestButtons = new HashSet<int>(); // pressed by the guest and passed on
        readonly HashSet<string> guestKeys = new HashSet<string>();
        string blockedNote; DateTime blockedAt;
        bool main264; // the viewer's offer takes H.264 Main
        bool high264; // the viewer's offer takes H.264 High
        long window; // Play Together: one window is shared instead of a screen (0 = a screen)
        string[] mute; // Play Together: the Exclude Audio List, program names never heard with the PC's sound
        long snd; // Play Together, the host's choice: 0 automatic, -1 the whole PC, -2 none, else a window's program
        bool padsOnly; // Play Together: the room's controller helper (no viewer)
        int pct = 100; // Play Together: picture data as a percent of the usual (the host's choice, or automatic)
        int encSpeed = 50; // QualityVsSpeed (0 fastest .. 100 highest quality)
        int h264Prof;      // 0 auto (Main if offered), 66 Baseline, 77 Main, 100 High
        int rateCtrl = 1;  // 1 Peak VBR, 0 CBR
        int keySecsOpt;    // 0 default (10 s Play Together, 2 s remote desktop), else 2..10
        int Scaled(int rate) => (int)Math.Max(300_000, Math.Min(80_000_000, (long)rate * pct / 100));
        long noOwnPicture; // a window Windows would not capture by itself
        int winAway; // turns of the loop with the shared window not on screen
        int winResizes; // "changed size" in a row with no picture in between
        bool padTold;
        string padNote;
        // 1.0.2: the PC's sound (Opus on the WebRTC audio track), when the viewer asks for it
        bool sound;
        bool soundOnly; // after 1.0.6: no picture (the VNC viewer takes only the sound this way)
        LoopbackAudio audio;
        // one message at a time on the WebSocket: the sound is sent from its own thread
        readonly SemaphoreSlim sendLock = new SemaphoreSlim(1, 1);
        async Task SendRaw(byte[] b, CancellationToken ct)
        {
            await sendLock.WaitAsync(ct);
            try { await ws.SendAsync(new ArraySegment<byte>(b), WebSocketMessageType.Binary, true, ct); }
            finally { sendLock.Release(); }
        }

        public RtcStreamer(string sid, int port, string opts, string viewer)
        {
            this.sid = sid; this.port = port; this.viewer = viewer;
            var o = new JavaScriptSerializer().Deserialize<Dictionary<string, object>>(string.IsNullOrEmpty(opts) ? "{}" : opts);
            int I(string k, int d) => o.TryGetValue(k, out var v) && int.TryParse(v?.ToString(), out var x) ? x : d;
            fps = Math.Max(1, Math.Min(60, I("fps", 15)));
            width = Math.Max(640, Math.Min(3840, I("width", 1600)));
            quality = Math.Max(20, Math.Min(95, I("quality", 60)));
            monitor = I("monitor", 0);
            if (o.TryGetValue("cursor", out var cuv) && cuv is bool cub) drawCursor = cub;
            if (o.TryGetValue("audio", out var auv) && auv is bool aub) sound = aub;
            if (o.TryGetValue("soundOnly", out var sov) && sov is bool sob) soundOnly = sob;
            if (o.TryGetValue("play", out var plv) && plv is bool plb) play = plb;
            if (o.TryGetValue("guest", out var gv) && gv is bool gb) guest = gb;
            if (o.TryGetValue("main264", out var mpv) && mpv is bool mpb) main264 = mpb;
            if (o.TryGetValue("high264", out var hpv) && hpv is bool hpb) high264 = hpb;
            if (o.TryGetValue("padsOnly", out var pov) && pov is bool pob) padsOnly = pob;
            pads.Reserve = padsOnly;
            pct = Math.Max(25, Math.Min(400, I("pct", 100)));
            encSpeed = Math.Max(0, Math.Min(100, I("encSpeed", 50)));
            h264Prof = I("h264Prof", 0);
            if (o.TryGetValue("rateCtrl", out var rcv) && string.Equals(rcv?.ToString(), "cbr", StringComparison.OrdinalIgnoreCase)) rateCtrl = 0;
            keySecsOpt = I("keySecs", 0);
            if (o.TryGetValue("window", out var wv) && long.TryParse(wv?.ToString(), out var wh)) window = wh;
            if (window == 0 && I("mon2", -1) >= 0) { pairA = monitor; pairB = I("mon2", -1); monitor = -1; }
            if (o.TryGetValue("snd", out var snv) && long.TryParse(snv?.ToString(), out var sn)) snd = sn;
            if (o.TryGetValue("mute", out var muv) && muv is System.Collections.IList mul) { mute = new string[mul.Count]; for (int i = 0; i < mul.Count; i++) mute[i] = mul[i]?.ToString() ?? ""; }
            pads.Rumble = (i, l, sm) => Task.Run(() => SendRumble(i, l, sm));
            if (o.TryGetValue("hold", out var hov) && hov is bool hob) held = hob;
            if (o.TryGetValue("toH264", out var thv) && thv is bool thb) canH264 = thb;
            var cvs = o.TryGetValue("codec", out var cv) ? cv?.ToString() ?? "" : "";
            h264 = cvs == "h264" || cvs == "h265" || cvs == "av1" || cvs == "vp9" || cvs == "vp8";
            if (h264) vcodec = cvs;
            if (o.TryGetValue("h264Mode", out var hm)) { zcEco = string.Equals(hm?.ToString(), "eco", StringComparison.OrdinalIgnoreCase); zcSmooth = !zcEco; }
            if (o.TryGetValue("ffmpeg", out var fv)) ffmpeg = fv?.ToString() ?? "";
            if (o.TryGetValue("encoder", out var ev)) ffEncoder = ev?.ToString() ?? "";
            if (o.TryGetValue("encArgs", out var av) && av is System.Collections.IEnumerable al && !(av is string)) foreach (var x in al) ffArgs.Add(x?.ToString() ?? "");
            if (vcodec != "h264" && vcodec != "h265" && vcodec != "av1" && (ffmpeg == "" || ffEncoder == "")) vcodec = "h264"; // no ffmpeg named: Windows' own H.264
        }

        /// <summary>Sessions shown by the service's agent (0.7.0), by ID: the viewer's name.</summary>
        public static readonly ConcurrentDictionary<string, string> AgentSessions = new ConcurrentDictionary<string, string>();
        public static int Count => Active.Count + AgentSessions.Count;
        /// <summary>How many are viewing: one person's tabs are several connections.</summary>
        public static int People => Active.Values.Select(s => s.viewer).Concat(AgentSessions.Values).Distinct().Count();
        /// <summary>Who can control this screen now (Play Together guests only watch and play).</summary>
        public static string Controllers() => string.Join(", ", Active.Values.Where(s => !s.play).Select(s => s.viewer)
            .Concat(AgentSessions.Values.Where(n => !n.EndsWith(" (Play Together)"))).Distinct());
        /// <summary>The person at the PC said stop: a link guest's link ends with it, so they cannot come back.</summary>
        public static void StopAll()
        {
            foreach (var s in Active.Values.ToList())
            {
                if (!s.guest) { s.Stop(); continue; }
                Task.Run(async () =>
                {
                    try { await Task.WhenAny(s.Note(new Dictionary<string, object> { { "guestStop", true } }), Task.Delay(1000)); } catch { }
                    s.Stop();
                });
            }
        }
        /// <summary>0.8.8: stops screen sharing served by this app and waits (at most ms) until each has let go of its capture device.</summary>
        public static async Task StopAllAsync(int ms)
        {
            var all = Active.Values.ToList();
            if (all.Count == 0) return;
            foreach (var s in all) s.Stop();
            await Task.WhenAny(Task.WhenAll(all.Select(s => s.ended.Task)), Task.Delay(ms));
        }
        readonly TaskCompletionSource<bool> ended = new TaskCompletionSource<bool>();
        public void Stop() { try { stop.Cancel(); } catch { } }

        /// <summary>Play Together's pad host: tells the service how many controllers are this PC's own, and any trouble.</summary>
        async Task PadLoop()
        {
            int last = -1, seen = -1;
            while (!stop.IsCancellationRequested && ws.State == WebSocketState.Open)
            {
                var pn = Interlocked.Exchange(ref padNote, null);
                if (pn != null) await Note(new Dictionary<string, object> { { "padError", pn } });
                var n = pads.OwnPads(); // the same twice: a controller just added takes a moment to show
                if (n == seen && n != last) { last = n; await Note(new Dictionary<string, object> { { "ownPads", n } }); }
                seen = n;
                await Task.Delay(500, stop.Token);
            }
        }

        public async Task RunAsync(TrayContext tray)
        {
            string why = null;
            Active[sid] = this;
            tray?.RtcChanged();
            Task recv = null;
            bool guarded = false;
            try
            {
                await ws.ConnectAsync(new Uri($"wss://127.0.0.1:{port}/api/local/rtc?sid={Uri.EscapeDataString(sid)}"), stop.Token);
                if (window != 0 && !play && !held) PlaySources.Raise(window);
                if (guest)
                {
                    GuestGuard.Begin();
                    guarded = true;
                    // the service passes nothing to or from the guest until it hears this
                    await Note(new Dictionary<string, object> { { "guestReady", true } });
                    tray?.Toast("Action Tunnel", viewer + " is controlling this PC through a link. Stop it from the tray icon.", ToolTipIcon.Warning);
                }
                recv = Task.Run(ReceiveLoop);
                if (sound) StartSound();
                if (!play && !soundOnly && !held) desk.Post(WakeDisplay);
                if (!soundOnly) _ = Task.Run(KeepDisplayOn);
                if (soundOnly && padsOnly) await PadLoop();
                else if (soundOnly) while (!stop.IsCancellationRequested && ws.State == WebSocketState.Open) await Task.Delay(500, stop.Token);
                else await CaptureLoop();
            }
            catch (Exception e)
            {
                why = e is OperationCanceledException ? null : (e.InnerException ?? e).Message;
                if (why != null) WebViewDiag.Log("rtc session " + sid + " stopped: " + e);
            }
            finally
            {
                // 0.7.9: say why it ended, on the PC and to the viewer (it used to end in silence)
                if (why != null) try { if (ws.State == WebSocketState.Open) await Note(new Dictionary<string, object> { { "error", "The PC stopped sharing: " + why } }); } catch { }
                try { if (ws.State == WebSocketState.Open) await Task.WhenAny(ws.CloseAsync(WebSocketCloseStatus.NormalClosure, "", CancellationToken.None), Task.Delay(2000)); } catch { }
                Stop();
                if (recv != null) try { await Task.WhenAny(recv, Task.Delay(1000)); } catch { }
                if (guest)
                {
                    foreach (var b in guestButtons.ToList()) Mouse(ButtonUp(b), 0);
                    foreach (var k in guestKeys.ToList()) Key(k, null, false);
                }
                if (guarded) GuestGuard.End();
                try { ws.Dispose(); } catch { }
                { var a0 = audio; audio = null; if (a0 != null) try { await Task.Run(() => a0.Dispose()); } catch { } }
                Active.TryRemove(sid, out _);
                { var e0 = enc264; enc264 = null; if (e0 != null) try { await Task.Run(() => e0.Dispose()); } catch { } }
                { var f0 = ffc; ffc = null; if (f0 != null) try { await Task.Run(() => f0.Dispose()); } catch { } }
                CloseOwn();
                desk.Post(() => pads.Dispose());
                desk.Post(() => { var z0 = zc; zc = null; try { z0?.Dispose(); } catch { } });
                desk.Post(() => dx.Dispose());
                tray?.RtcChanged();
                desk.Dispose();
                // 0.8.8: the capture device (D3D11, desktop duplication) is released on the desktop thread;
                // wait for it, so neither the agent process nor the app ends with it still open
                await Task.Run(() => desk.Join(3000));
                try { stop.Dispose(); } catch { }
                ended.TrySetResult(true);
            }
        }

        /// <summary>
        /// While this screen is watched its display stays on, and the viewer is told when it is
        /// off all the same (the picture stands still then).
        /// </summary>
        async Task KeepDisplayOn()
        {
            IDisposable awake = null; bool told = false;
            try
            {
                while (!stop.IsCancellationRequested && ws.State == WebSocketState.Open)
                {
                    if (held) { awake?.Dispose(); awake = null; }
                    else if (awake == null)
                    {
                        // a guest who arrives at a dark screen wakes it; never while a game is on show
                        if (play && DisplayAwake.Off) desk.Post(WakeDisplay);
                        awake = DisplayAwake.Hold();
                    }
                    bool off = !held && DisplayAwake.Off;
                    if (off != told) { told = off; await Note(new Dictionary<string, object> { { "display", off ? "off" : "on" } }); }
                    await Task.Delay(1000, stop.Token);
                }
            }
            catch { } // the session ended
            finally { awake?.Dispose(); }
        }

        /// <summary>1.0.2: the PC's sound to the viewer: [A][one Opus packet] per message.</summary>
        void StartSound()
        {
            int skipped = 0; bool told = false;
            audio = new LoopbackAudio(pkt =>
            {
                if (held || stop.IsCancellationRequested || ws.State != WebSocketState.Open) return;
                var m = new byte[pkt.Length + 1]; m[0] = (byte)'A'; Buffer.BlockCopy(pkt, 0, m, 1, pkt.Length);
                // a picture being sent holds the socket: wait at most 200 ms, then skip the piece
                if (!sendLock.Wait(200)) { skipped++; return; }
                try { ws.SendAsync(new ArraySegment<byte>(m), WebSocketMessageType.Binary, true, stop.Token).Wait(); }
                catch { }
                finally { sendLock.Release(); }
                if (!told && audio != null && audio.Error != "") { told = true; _ = Note(new Dictionary<string, object> { { "sound", "off" }, { "why", audio.Error } }); }
            });
            if (play) { audio.FrameMs = 10; audio.LowDelay = true; } // a game: smaller pieces leave sooner
            // the voice chat plays in this app and must not go to the viewer or the guests again
            audio.LeaveOutApp = LoopbackAudio.AppSoundProcess(LoopbackAudio.AppProcess(Agent));
            // a shared window brings only its own program's sound: no call or chat on this PC comes back to the room
            if (play && window != 0 && snd == 0) audio.OnlyProcess = PlaySources.SoundProcess(window);
            // the host chose one program: nothing else may be heard, also when it cannot be captured
            if (play && snd > 0) { audio.OnlyProcess = PlaySources.SoundProcess(snd); audio.Strict = true; }
            if (play && (snd == -2 || (snd > 0 && audio.OnlyProcess == 0))) audio.Silent = true;
            if (play) audio.LeaveOut = mute; // voice apps (Discord and others) stay private, unless the host chose one of them above
            // a remote screen: the quicker capture and smaller pieces, with the sound packed as before
            if (!play) { audio.FrameMs = 10; audio.LowDelay = audio.FullOpus = true; }
            audio.NoQuick = VirtualSpeaker.Installed; // not known whether its volume is in the sound taken from it
            audio.Start();
            _ = Note(new Dictionary<string, object> { { "sound", "on" } });
        }

        /// <summary>What is shared changed: so does whose sound goes with it.</summary>
        void RestartSound()
        {
            var a0 = audio;
            if (a0 == null) return;
            audio = null;
            Task.Run(() => { a0.Dispose(); if (!stop.IsCancellationRequested) StartSound(); });
        }

        Rectangle PickScreen()
        {
            var all = Screen.AllScreens;
            if (window != 0)
            {
                // closed or minimised: nothing at all, never the whole screen in its place
                if (!PlaySources.TryRect(window, out var wr, out var ws_)) return Rectangle.Empty;
                monitor = ws_;
                return wr;
            }
            if (monitor < 0) return pairB >= 0 ? PlaySources.ScreenSet(pairA, pairB) : SystemInformation.VirtualScreen; // two screens, or every screen at once
            return (monitor < all.Length ? all[monitor] : Screen.PrimaryScreen).Bounds;
        }

        async Task Note(object o)
        {
            var b = Encoding.UTF8.GetBytes(new JavaScriptSerializer { MaxJsonLength = 8 << 20 }.Serialize(o));
            await SendRaw(b, stop.Token);
        }

        /// <summary>
        /// 0.7.1: capture and encoding overlap. Until 0.7.0 each frame was copied from the
        /// screen at full size, scaled, checked and encoded one after the other on one thread,
        /// about 80-100 ms per frame on a large screen: around 10 frames a second whatever the
        /// PC. Now one GDI call (StretchBlt) copies and scales at once on the desktop thread,
        /// and the JPEG encoding of a frame runs on another thread while the next is captured.
        /// </summary>
        async Task CaptureLoop()
        {
            var codec = ImageCodecInfo.GetImageEncoders().First(c => c.FormatID == ImageFormat.Jpeg.Guid);
            long lastSum = 0; var lastSent = DateTime.MinValue; Rectangle noted = Rectangle.Empty; int notedScreens = 0;
            // 0.8.0: up to three pictures are encoded at once (in order), so the encoder is not
            // what holds the rate down on a PC with cores to spare
            var encq = new Queue<Task<byte[]>>();
            int maxq = Math.Max(1, Math.Min(3, Environment.ProcessorCount / 2));
            var perfAt = DateTime.UtcNow;
            var clock = System.Diagnostics.Stopwatch.StartNew();
            double next = 0;
            bool wasHidden = true; // a picture is owed from the start, and again when shown
            try
            {
                while (!stop.IsCancellationRequested && ws.State == WebSocketState.Open)
                {
                    if (clipShare && DateTime.UtcNow >= clipAt)
                    {
                        clipAt = DateTime.UtcNow.AddMilliseconds(300);
                        var copied = await desk.Run(SharedClip);
                        if (copied != null) await Note(new Dictionary<string, object> { { "clipShare", copied } });
                    }
                    if (held)
                    {
                        // the encoder and the capture are let go (a graphics card runs only so many
                        // at once) and made again when the tab is shown, which starts with a key frame
                        while (encq.Count > 0) { try { await encq.Dequeue(); } catch { } }
                        { var e0 = enc264; enc264 = null; if (e0 != null) await LetGo("encoder", () => Task.Run(() => e0.Dispose())); }
                        { var f0 = ffc; ffc = null; if (f0 != null) await LetGo("ffmpeg", () => Task.Run(() => f0.Dispose())); }
                        await LetGo("capture", () => { CloseOwn(); return Task.CompletedTask; });
                        if (zc != null) await LetGo("graphics card capture", () => desk.Run(() => { var z0 = zc; zc = null; z0?.Dispose(); return 0; }));
                        try { await Task.Delay(40, stop.Token); } catch { }
                        force = true; lastSum = 0; sentFrames = 0; perfAt = DateTime.UtcNow;
                        waitPic = DateTime.MinValue; noPicStage = 0; wasHidden = true; // none is owed while hidden
                        continue;
                    }
                    if (wasHidden) { wasHidden = false; OwePicture(); }
                    bounds = PickScreen();
                    if (bounds.IsEmpty)
                    {
                        // a window that is minimised or closed: say so, once
                        if (window != 0 && ++winAway == 10) await Note(new Dictionary<string, object> { { "winGone", true } });
                        try { await Task.Delay(200, stop.Token); } catch { } force = true; waitPic = DateTime.MinValue; noPicStage = 0; wasHidden = true; continue;
                    }
                    winAway = 0;
                    // the count too: a monitor can come or go without this picture moving
                    var screens = Screen.AllScreens.Length;
                    if (bounds != noted || screens != notedScreens)
                    {
                        noted = bounds; notedScreens = screens;
                        await Note(new Dictionary<string, object> { { "screen", new Dictionary<string, object> { { "w", bounds.Width }, { "h", bounds.Height }, { "monitors", screens }, { "monitor", monitor } } } });
                        force = true;
                        waitPic = DateTime.UtcNow; noPicStage = 0; NewWait();
                        Mark("screen " + (monitor < 0 ? "all" : (monitor + 1).ToString()) + " " + bounds.Width + "x" + bounds.Height);
                    }
                    var co = Interlocked.Exchange(ref clipOut, null);
                    if (co != null) await Note(new Dictionary<string, object> { { "clip", co.Length > 60000 ? co.Substring(0, 60000) : co } });
                    var pn = Interlocked.Exchange(ref padNote, null);
                    if (pn != null) await Note(new Dictionary<string, object> { { "padError", pn } });
                    var bn = Interlocked.Exchange(ref blockedNote, null);
                    if (bn != null) await Note(new Dictionary<string, object> { { "blocked", bn } });
                    var nc = Interlocked.Exchange(ref nextCodec, null);
                    if (nc != null)
                    {
                        while (encq.Count > 0) { try { var old = await encq.Dequeue(); if (old != null) await SendFrame(old); } catch { } }
                        switchedFrom = nc != vcodec ? vcodec : "";
                        zcEco = nextEco; zcSmooth = !zcEco;
                        await UseCodec(nc, "");
                    }
                    var stuck = Interlocked.Exchange(ref dcStuck, null);
                    if (stuck != null && h264 && vcodec == "h265") { await GiveUpOnCodec(encq, stuck); continue; }
                    if (waitPic != DateTime.MinValue && (DateTime.UtcNow - waitPic).TotalSeconds >= NoPictureSeconds) { await NoPicture(encq); continue; }
                    // after 1.0.4: the H.265 encoder takes one screen at a time: pictures while all are shown
                    if (hevcAll && monitor >= 0)
                    {
                        hevcAll = false; h264 = true; force = true;
                        await Note(new Dictionary<string, object> { { "video", "h265" }, { "encoder", zc?.EncoderName ?? "" } });
                    }
                    else if (h264 && vcodec == "h265" && monitor < 0 && allOff)
                    {
                        hevcAll = true; h264 = false; force = true;
                        await Note(new Dictionary<string, object> { { "video", "jpeg" }, { "why", "H.265 cannot show all screens at once here (" + zcWhy + "); sending pictures instead." } });
                    }
                    if (await OwnStep(perfAt, encq, clock)) { if ((DateTime.UtcNow - perfAt).TotalSeconds >= 2) perfAt = DateTime.UtcNow; next = zcNextMs = clock.Elapsed.TotalMilliseconds; continue; }
                    if (await FfStep(perfAt, encq)) { if ((DateTime.UtcNow - perfAt).TotalSeconds >= 2) perfAt = DateTime.UtcNow; next = zcNextMs = clock.Elapsed.TotalMilliseconds; continue; }
                    if (await ZcStep(perfAt, encq, clock)) { if ((DateTime.UtcNow - perfAt).TotalSeconds >= 2) perfAt = DateTime.UtcNow; next = zcNextMs; continue; }
                    // after 1.0.3: H.265 comes only from the graphics card (there is no software H.265 here):
                    // wait while it reopens (the desktop switched), pictures when it never worked
                    if (h264 && vcodec == "h265")
                    {
                        if (zcOff && switchedFrom == "h264")
                        {
                            // switched to it while connected: back to the H.264 that was working
                            switchedFrom = "";
                            await UseCodec("h264", zcWhy == "" ? "no hardware H.265 encoder" : zcWhy);
                            continue;
                        }
                        if (zcOff)
                        {
                            h264 = false; force = true;
                            await Note(new Dictionary<string, object> { { "video", "jpeg" }, { "why", "H.265 is not available on this PC (" + (zcWhy == "" ? "no hardware H.265 encoder" : zcWhy) + "); sending pictures instead." } });
                        }
                        else { OwePicture(); try { await Task.Delay(30, stop.Token); } catch { } continue; }
                    }
                    var t0 = clock.Elapsed.TotalMilliseconds;
                    var bmp = await desk.Run(() => Grab(ref lastSum, ref lastSent));
                    capMs = capMs * 0.9 + (clock.Elapsed.TotalMilliseconds - t0) * 0.1;
                    Slow("taking the picture (" + capVia + ")", clock, t0);
                    if (bmp != null) Mark("first screen picture by " + capVia);
                    if (bmp != null) await AllNote(bounds, bmp.Width, h264 ? vcodec : "jpeg", vcodec == "h264" || vcodec == "h265" ? zcWhy : "");
                    // send what is encoded, oldest first; wait only when the queue is full
                    while (encq.Count > 0 && (encq.Peek().IsCompleted || encq.Count >= maxq))
                    {
                        var prev = await encq.Dequeue();
                        if (prev != null) { await SendFrame(prev); sentFrames++; }
                    }
                    if ((DateTime.UtcNow - perfAt).TotalSeconds >= 2)
                    {
                        // 0.8.0: where the time goes, for the viewer's status line
                        double secs = (DateTime.UtcNow - perfAt).TotalSeconds; perfAt = DateTime.UtcNow;
                        await Note(new Dictionary<string, object> { { "perf", new Dictionary<string, object> { { "via", capVia }, { "cap", Math.Round(capMs, 1) }, { "enc", Math.Round(encMs, 1) }, { "sent", Math.Round(sentFrames / secs, 1) }, { "want", fps }, { "codec", h264 ? vcodec : "jpeg" }, { "why", ffWhy != "" && h264 && vcodec != "h264" ? "ffmpeg capture: " + ffWhy : (zcWhy != "" && h264 && vcodec == "h264" ? "gpu h264: " + zcWhy : dx.Error) } } } });
                        sentFrames = 0;
                    }
                    if (bmp != null && h264)
                    {
                        force = false;
                        List<byte[]> outs = null; string fail = null;
                        try
                        {
                            if (reinit || enc264 == null || enc264.W != (bmp.Width & ~1) || enc264.H != (bmp.Height & ~1))
                            {
                                bool first = enc264 == null;
                                var old = enc264; enc264 = null; reinit = false;
                                if (old != null) await Task.Run(() => old.Dispose());
                                // about 0.04-0.24 bits a pixel per frame, by the quality chosen (0.8.2: was
                                // 0.03-0.15, which left text soft on High; the encoder here reaches about 22 Mbit/s)
                                double bpp = 0.04 + quality / 100.0 * 0.20;
                                int rate = (int)Math.Max(300_000, Math.Min(40_000_000, bmp.Width * bmp.Height * (double)fps * bpp));
                                rate = Scaled(rate);
                                // 0.8.2: made (and used, and ended) on the thread pool: made on this thread (the UI
                                // thread, a single-threaded apartment) every call from the pool failed with E_NOINTERFACE
                                int bw = bmp.Width, bh = bmp.Height, bf = fps;
                                // 0.9.3: AV1/VP9/VP8 through ffmpeg (about half the bits of H.264 for the same picture)
                                if (vcodec == "h264") enc264 = await Task.Run(() => (IVideoEncoder)new H264Encoder(bw, bh, bf, rate));
                                else { int r2 = vcodec == "vp8" ? rate : rate * 2 / 3; enc264 = await Task.Run(() => (IVideoEncoder)new FfVideoEncoder(ffmpeg, ffEncoder, ffArgs, bw, bh, bf, r2)); }
                                if (first && !videoTold) { videoTold = true; await Note(new Dictionary<string, object> { { "video", vcodec }, { "encoder", vcodec == "h264" ? "Windows" : ffEncoder } }); }
                            }
                            var b2 = bmp; var te = clock.Elapsed.TotalMilliseconds;
                            outs = await Task.Run(() => { using (b2) return enc264.Encode(b2); });
                            encMs = encMs * 0.9 + (clock.Elapsed.TotalMilliseconds - te) * 0.1;
                            sentFrames++;
                        }
                        catch (Exception e) { fail = e.Message; try { bmp.Dispose(); } catch { } }
                        if (fail != null)
                        {
                            // no H.264 here (or it broke): JPEG frames from now on, as before 0.7.6
                            h264 = false; { var e0 = enc264; enc264 = null; if (e0 != null) _ = Task.Run(() => { try { e0.Dispose(); } catch { } }); } force = true;
                            await Note(new Dictionary<string, object> { { "video", "jpeg" }, { "why", (vcodec == "h264" ? "H.264" : vcodec.ToUpperInvariant()) + " is not available on this PC (" + fail + "); sending pictures instead." } });
                        }
                        else foreach (var f in outs)
                        {
                            var m = new byte[f.Length + 1]; m[0] = (byte)'H'; Buffer.BlockCopy(f, 0, m, 1, f.Length);
                            await SendFrame(m);
                        }
                        bmp = null;
                    }
                    if (bmp != null)
                    {
                        force = false;
                        int q = quality; var b3 = bmp;
                        encq.Enqueue(Task.Run(() =>
                        {
                            var sw = System.Diagnostics.Stopwatch.StartNew();
                            using (b3) { var r = Encode(b3, codec, q); encMs = encMs * 0.9 + sw.Elapsed.TotalMilliseconds * 0.1; return r; }
                        }));
                    }
                    next += 1000.0 / Math.Max(1, fps);
                    var wait = next - clock.Elapsed.TotalMilliseconds;
                    if (wait >= 1) try { await Task.Delay((int)wait, stop.Token); } catch { }
                    else if (wait < -500) next = clock.Elapsed.TotalMilliseconds; // fell behind: do not try to catch up
                }
            }
            finally
            {
                while (encq.Count > 0) try { var last = await encq.Dequeue(); if (last != null && ws.State == WebSocketState.Open) await SendRaw(last, CancellationToken.None); } catch { }
            }
        }

        [DllImport("kernel32.dll")] static extern uint SetThreadExecutionState(uint flags);

        /// <summary>
        /// A display that is off gives the capture nothing to take: it is turned on when someone
        /// looks. The mouse moves a pixel and back, which wakes it as a real mouse would.
        /// </summary>
        static void WakeDisplay()
        {
            SetThreadExecutionState(0x00000002); // ES_DISPLAY_REQUIRED, once: restarts the idle time
            foreach (var dx in new[] { 1, -1 })
            {
                var i = new INPUT { type = 0 };
                i.u.mi = new MOUSEINPUT { dx = dx, dwFlags = 0x0001 }; // MOVE, relative
                SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT)));
            }
        }

        /// <summary>A line for the service's log (never shown to the viewer).</summary>
        Task Log(string text) => Note(new Dictionary<string, object> { { "log", text } });

        /// <summary>Releases one part of a hidden tab's capture; a failure is logged and the stream goes on.</summary>
        async Task LetGo(string what, Func<Task> release)
        {
            try { await release(); }
            catch (Exception e)
            {
                var why = (e.InnerException ?? e).Message;
                WebViewDiag.Log("rtc session " + sid + ": letting go of the " + what + ": " + e);
                await Log("letting go of the " + what + " failed: " + why);
            }
        }

        static string CodecName(string c) => c == "h264" ? "H.264" : c == "h265" ? "H.265" : c == "jpeg" ? "JPEG" : c.ToUpperInvariant();

        /// <summary>Why the capture in use has handed nothing over.</summary>
        string WhyNoPicture()
        {
            var on = " (" + (desk.Name == "" ? "normal" : desk.Name) + " desktop)";
            var z = zc; var f = ffc;
            if (z != null) return (z.HasFrame ? "the graphics card's encoder gave nothing back" : "Desktop Duplication handed over no picture") + on;
            if (own != null) return (own.HasFrame ? "the processor encoder gave nothing back" : "Desktop Duplication handed over no picture") + on;
            if (f != null) return (f.Error == "" ? "ffmpeg handed over no picture" : "ffmpeg: " + f.Error) + on;
            if (h264 && vcodec == "h265" && zcWhy != "") return zcWhy + on;
            if (h264 && enc264 != null) return "the encoder gave nothing back" + on;
            var why = grabErr != "" ? grabErr : dx.Error != "" ? dx.Error : zcWhy != "" ? zcWhy : ffWhy != "" ? ffWhy : "the screen handed over no picture";
            return why + on;
        }

        /// <summary>Lets every capture and encoder go, so the next turn opens them afresh.</summary>
        async Task CloseCapture()
        {
            { var e0 = enc264; enc264 = null; if (e0 != null) await Task.Run(() => { try { e0.Dispose(); } catch { } }); }
            { var f0 = ffc; ffc = null; if (f0 != null) await Task.Run(() => { try { f0.Dispose(); } catch { } }); }
            CloseOwn();
            await desk.Run(() => { var z0 = zc; zc = null; try { z0?.Dispose(); } catch { } dx.Dispose(); return 0; });
            reinit = false; force = true;
            zcRetry = ffRetry = ownRetry = DateTime.MinValue;
        }

        /// <summary>
        /// No picture in NoPictureSeconds: the capture is started again once, then something else is
        /// used (H.264 for H.265, pictures for the rest) and the viewer is told why. With pictures there
        /// is nothing else, so the viewer is told once and the capture is started again from time to time.
        /// </summary>
        async Task NoPicture(Queue<Task<byte[]>> encq)
        {
            var codec = h264 ? vcodec : "jpeg";
            var why = WhyNoPicture();
            if (noPicStage == 1 && h264) { await GiveUpOnCodec(encq, why); return; }
            if (noPicStage == 0) await Log("no " + CodecName(codec) + " picture in " + NoPictureSeconds + " s: " + why + "; starting the capture again" + Trail());
            if (noPicStage == 1)
            {
                await Log("still no JPEG picture: " + why + Trail());
                await Note(new Dictionary<string, object> { { "video", "jpeg" }, { "why", "The PC gets no picture of its screen: " + why + "." } });
            }
            noPicStage = Math.Min(2, noPicStage + 1);
            await CloseCapture();
            Mark("started the capture again");
            waitPic = DateTime.UtcNow;
        }

        /// <summary>H.265 gives way to H.264 where the connection takes it; every other codec to pictures.</summary>
        async Task GiveUpOnCodec(Queue<Task<byte[]>> encq, string why)
        {
            var from = vcodec;
            bool to264 = from == "h265" && canH264;
            await Log(CodecName(from) + " gave no picture: " + why + "; changing to " + (to264 ? "H.264" : "JPEG") + Trail());
            while (encq.Count > 0) { try { await encq.Dequeue(); } catch { } }
            await CloseCapture();
            if (to264) { switchedFrom = ""; await UseCodec("h264", why, true); return; }
            h264 = false; hevcAll = false; noPicStage = 0; waitPic = DateTime.UtcNow; NewWait();
            await Note(new Dictionary<string, object> { { "video", "jpeg" }, { "why", CodecName(from) + " sent no picture (" + why + "); sending pictures instead." } });
        }

        /// <summary>
        /// Lets the encoder go and carries on as <paramref name="codec"/> (H.264 or H.265). The
        /// "switch" note goes out before the first picture in it, so the service sends it the right way.
        /// </summary>
        async Task UseCodec(string codec, string why, bool stalled = false)
        {
            noPicStage = 0; waitPic = DateTime.UtcNow; NewWait();
            { var e0 = enc264; enc264 = null; if (e0 != null) await Task.Run(() => e0.Dispose()); }
            if (zc != null) await desk.Run(() => { var z0 = zc; zc = null; try { z0?.Dispose(); } catch { } return 0; });
            vcodec = codec; h264 = true;
            zcOffCodecs.Remove(codec); zcWorked = false; zcWhy = ""; zcNoPic = 0; zcRetry = DateTime.MinValue;
            hevcAll = false; allOff = false; allWorked = false; allTold = "";
            reinit = false; force = true; videoTold = false;
            var note = new Dictionary<string, object> { { "switch", codec } };
            if (why != "") note["why"] = why;
            if (stalled) note["stalled"] = true; // it was in use and sent nothing
            await Note(note);
        }

        /// <summary>
        /// 1.0.2: one turn of the capture loop with ffmpeg capturing the screen (AV1/VP9/VP8).
        /// False when it is not in use now: the loop captures the picture itself, as before
        /// (all screens at once, the secure desktop, a rotated screen, an ffmpeg that cannot).
        /// </summary>
        async Task<bool> FfStep(DateTime perfAt, Queue<Task<byte[]>> encq)
        {
            if (!h264 || vcodec == "h264" || vcodec == "h265" || (vcodec == "av1" && ffEncoder == "") || ffOff || window != 0) return false;
            var b = bounds;
            var f = ffc;
            // the desktop thread stays on the input desktop; ffmpeg runs on the normal one
            bool onDefault = desk.Name == "" || string.Equals(desk.Name, "Default", StringComparison.OrdinalIgnoreCase);
            if (f != null && (reinit || f.Monitor != monitor || f.Bounds != b || !onDefault || f.Ended))
            {
                if (f.Ended) { ffWhy = f.Error == "" ? "ffmpeg stopped" : f.Error; ffRetry = DateTime.UtcNow.AddSeconds(2); }
                ffc = null; reinit = false; var f0 = f; f = null;
                await Task.Run(() => f0.Dispose());
                force = true;
            }
            if (f == null)
            {
                if (monitor < 0 || !onDefault || DateTime.UtcNow < ffRetry) return false;
                double k = Math.Min(1.0, (double)width / b.Width);
                int w = Math.Max(2, (int)(b.Width * k) & ~1), h = Math.Max(2, (int)(b.Height * k) & ~1);
                double bpp = 0.04 + quality / 100.0 * 0.20;
                int rate = (int)Math.Max(300_000, Math.Min(40_000_000, w * h * (double)fps * bpp));
                if (vcodec != "vp8") rate = rate * 2 / 3;
                rate = Scaled(rate);
                // JPEG pictures still waiting go first; the duplication here and the piped encoder let go
                while (encq.Count > 0) { var prev = await encq.Dequeue(); if (prev != null) await SendFrame(prev); }
                reinit = false; // a change of settings from here on starts it again
                string why = ""; int fp = fps; bool dm = drawCursor; int mon = monitor;
                var ft = System.Diagnostics.Stopwatch.StartNew();
                var nf = await Task.Run(() => FfCapture.Start(ffmpeg, ffEncoder, ffArgs, b, mon, w, h, fp, rate, dm, out why));
                Mark((nf == null ? "ffmpeg capture failed (" + why + ")" : "ffmpeg capture started") + " after " + Secs(ft.Elapsed.TotalMilliseconds));
                if (nf == null)
                {
                    ffWhy = why;
                    // never worked here: capture pictures here for this session; else try again soon
                    if (!ffWorked) ffOff = true; else ffRetry = DateTime.UtcNow.AddSeconds(3);
                    return false;
                }
                ffWorked = true; ffWhy = "";
                { var e0 = enc264; enc264 = null; if (e0 != null) _ = Task.Run(() => { try { e0.Dispose(); } catch { } }); }
                desk.Post(() => dx.Dispose());
                ffc = f = nf;
                OwePicture();
                capVia = "ffmpeg";
                if (!videoTold) { videoTold = true; await Note(new Dictionary<string, object> { { "video", vcodec }, { "encoder", ffEncoder } }); }
            }
            var outs = await f.TakeAsync(100);
            foreach (var fr in outs)
            {
                var m = new byte[fr.Length + 1]; m[0] = (byte)'H'; Buffer.BlockCopy(fr, 0, m, 1, fr.Length);
                await SendFrame(m);
                sentFrames++;
            }
            if ((DateTime.UtcNow - perfAt).TotalSeconds >= 2)
            {
                double secs = (DateTime.UtcNow - perfAt).TotalSeconds;
                await Note(new Dictionary<string, object> { { "perf", new Dictionary<string, object> { { "via", "ffmpeg" }, { "path", f.Via }, { "size", f.W + "x" + f.H }, { "cap", 0 }, { "enc", 0 }, { "sent", Math.Round(sentFrames / secs, 1) }, { "want", fps }, { "codec", vcodec }, { "why", "" } } } });
                sentFrames = 0;
            }
            return true;
        }

        // after 1.0.3: our own capture feeding ffmpeg's processor encoders (null when not in use)
        ZeroCopyH264 own;
        PipeEncoder pipe;
        bool ownOff, ownWorked, ownNudged, ownSent; DateTime ownOpenedAt; DateTime ownRetry = DateTime.MinValue;
        double ownNextMs, ownFedMs;
        byte[] ownLast; // repeated up to the frame rate cap on a still screen, as ffmpeg's capture does

        void CloseOwn()
        {
            var p = pipe; var c = own; pipe = null; own = null; ownLast = null;
            if (p != null) _ = Task.Run(() => p.Dispose());
            if (c != null) desk.Post(() => c.Dispose());
        }

        /// <summary>
        /// One turn of the capture loop for AV1/VP9/VP8 on the processor (libvpx, SVT-AV1, libaom)
        /// with our own capture: Desktop Duplication, scaled and turned into NV12 on the graphics
        /// chip, read back, encoded by ffmpeg. A graphics card encoder keeps ffmpeg's capture.
        /// False when not in use: ffmpeg captures (FfStep), then the older paths.
        /// </summary>
        async Task<bool> OwnStep(DateTime perfAt, Queue<Task<byte[]>> encq, System.Diagnostics.Stopwatch clock)
        {
            if (!h264 || vcodec == "h264" || vcodec == "h265" || (vcodec == "av1" && ffEncoder == "") || ownOff || window != 0 || FfCapture.IsHw(ffEncoder)) { if (own != null) CloseOwn(); return false; }
            var b = bounds;
            double k = Math.Min(1.0, (double)width / Math.Max(1, b.Width));
            int w = Math.Max(2, (int)(b.Width * k) & ~1), h = Math.Max(2, (int)(b.Height * k) & ~1);
            if (own != null && (reinit || own.Monitor != monitor || own.Bounds != b || own.DrawCursor != drawCursor || own.Failed || pipe.Ended))
            {
                // an encoder that stopped before its first frame would only fail again: ffmpeg captures
                if (pipe.Ended && !ownSent) ownOff = true;
                if (own.Failed || pipe.Ended) ownRetry = DateTime.UtcNow.AddSeconds(2);
                CloseOwn(); force = true;
            }
            if (own == null)
            {
                if (monitor < 0 || DateTime.UtcNow < ownRetry) return false;
                while (encq.Count > 0) { var prev = await encq.Dequeue(); if (prev != null) await SendFrame(prev); }
                // ffmpeg capturing and our older duplication let go first
                { var f0 = ffc; ffc = null; if (f0 != null) await Task.Run(() => f0.Dispose()); }
                { var e0 = enc264; enc264 = null; if (e0 != null) await Task.Run(() => { try { e0.Dispose(); } catch { } }); }
                await desk.Run(() => { dx.Dispose(); return 0; });
                reinit = false; // a change of settings from here on starts it again
                double bpp = 0.04 + quality / 100.0 * 0.20;
                int rate = (int)Math.Max(300_000, Math.Min(40_000_000, w * h * (double)fps * bpp));
                if (vcodec != "vp8") rate = rate * 2 / 3;
                rate = Scaled(rate);
                string why = ""; int fp = fps, mon = monitor; bool dm = drawCursor;
                var nz = await desk.Run(() => ZeroCopyH264.OpenRaw(b, mon, w, h, fp, dm, out why));
                Mark(nz == null ? "own capture failed (" + why + ")" : "own capture opened");
                if (nz == null) { ffWhy = "own capture: " + why; if (!ownWorked) ownOff = true; else ownRetry = DateTime.UtcNow.AddSeconds(3); return false; }
                try { pipe = new PipeEncoder(ffmpeg, ffEncoder, ffArgs, w, h, fp, rate, clock); }
                catch (Exception e) { desk.Post(() => nz.Dispose()); ffWhy = e.Message; ownOff = true; return false; }
                OwePicture();
                own = nz; ownOpenedAt = DateTime.UtcNow; ownNudged = false; ownSent = false; force = true; ownNextMs = clock.Elapsed.TotalMilliseconds; capVia = "own";
                if (!videoTold) { videoTold = true; await Note(new Dictionary<string, object> { { "video", vcodec }, { "encoder", ffEncoder } }); }
            }

            var z = own;
            double budget = 1000.0 / Math.Max(1, fps), now = clock.Elapsed.TotalMilliseconds;
            // Desktop Duplication waits for the next change; the schedule caps the rate asked for
            if (now >= ownNextMs - 1)
            {
                bool nf = force;
                int got = await desk.Run(() => z.Capture(nf, (int)Math.Max(1, Math.Min(budget, 16))));
                if (got < 0) { ffWhy = "own capture: " + z.Error; ownRetry = DateTime.UtcNow.AddSeconds(1); CloseOwn(); force = true; return false; }
                if (got > 0)
                {
                    force = false;
                    var pic = z.TakeRaw();
                    if (pic != null)
                    {
                        double at = clock.Elapsed.TotalMilliseconds;
                        ownFedMs = at;
                        ownLast = pic;
                        pipe.Feed(pic);
                        ownNextMs = Math.Max(ownNextMs, at - budget) + budget;
                    }
                }
                else
                {
                    var held = await desk.Run(() => { z.FlushRaw(); return z.TakeRaw(); });
                    if (held != null) { ownFedMs = clock.Elapsed.TotalMilliseconds; ownLast = held; pipe.Feed(held); }
                    else if (ownLast != null && clock.Elapsed.TotalMilliseconds - ownFedMs >= budget - 1)
                    {
                        ownFedMs = clock.Elapsed.TotalMilliseconds;
                        pipe.Feed(ownLast);
                        ownNextMs = Math.Max(ownNextMs, ownFedMs - budget) + budget;
                    }
                }
            }
            if (!z.HasFrame)
            {
                // a still screen presents nothing: have it repaint once, then leave it to the older paths
                double since = (DateTime.UtcNow - ownOpenedAt).TotalMilliseconds;
                if (!ownNudged && since > 300) { ownNudged = true; await desk.Run(() => { RedrawWindow(IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, 0x1 | 0x4 | 0x80 | 0x100); return 0; }); }
                if (since > 2500) { ffWhy = "own capture: no picture"; ownRetry = DateTime.UtcNow.AddSeconds(5); CloseOwn(); force = true; return false; }
            }
            else ownWorked = true;
            int wait = (int)Math.Max(1, Math.Min(ownNextMs - clock.Elapsed.TotalMilliseconds, budget));
            foreach (var fr in await pipe.TakeAsync(wait))
            {
                var m = new byte[fr.Length + 1]; m[0] = (byte)'H'; Buffer.BlockCopy(fr, 0, m, 1, fr.Length);
                await SendFrame(m);
                sentFrames++; ownSent = true;
            }
            if ((DateTime.UtcNow - perfAt).TotalSeconds >= 2)
            {
                double secs = (DateTime.UtcNow - perfAt).TotalSeconds;
                double sent = Math.Round(sentFrames / secs, 1);
                await Note(new Dictionary<string, object> { { "perf", new Dictionary<string, object> { { "via", "ffmpeg" }, { "path", "Desktop Duplication here, converted on the graphics card" }, { "size", z.W + "x" + z.H }, { "cap", 0 }, { "enc", 0 }, { "sent", sent }, { "want", fps }, { "codec", vcodec }, { "why", "" } } } });
                sentFrames = 0;
            }
            return true;
        }

        /// <summary>
        /// One turn of the capture loop with native zero-copy D3D11 (DXGI -> ID3D11VideoProcessor
        /// -> Hardware H.264 MFT). False when unavailable or not active now: falls back to
        /// DxgiCapture/GDI + software H264Encoder.
        /// </summary>
        async Task<bool> ZcStep(DateTime perfAt, Queue<Task<byte[]>> encq, System.Diagnostics.Stopwatch clock)
        {
            if (!h264 || (vcodec != "h264" && vcodec != "h265" && vcodec != "av1") || zcOff) return false;
            bool hevc = vcodec == "h265";
            bool isAv1 = vcodec == "av1";
            // a sign-in screen that gave no picture through the GPU path twice: GDI there until the desktop changes
            if (!hevc && zcNoPic >= 2 && desk.Name == zcNoPicDesk) return false;
            var b = bounds;
            var z = zc;
            double k = Math.Min(1.0, (double)width / Math.Max(1, b.Width));
            int w = Math.Max(2, (int)(b.Width * k) & ~1), h = Math.Max(2, (int)(b.Height * k) & ~1);
            int effFps = zcEco ? Math.Min(fps, 30) : fps;
            if (monitor < 0 && (allMax > 0 || pairB >= 0))
            {
                // H.264 stops at 4096 wide or high, H.265 at 8192
                int cap = Math.Min(allMax > 0 ? allMax : 8192, vcodec == "h265" ? 8192 : 4096);
                double ka = Math.Min(Math.Min(1.0, (double)AllWant(b) / Math.Max(1, b.Width)), Math.Min((double)cap / Math.Max(1, b.Width), (double)cap / Math.Max(1, b.Height)));
                w = Math.Max(2, (int)Math.Round(b.Width * ka) & ~1); h = Math.Max(2, (int)Math.Round(b.Height * ka) & ~1);
            }
            // a window that only moved keeps its encoder; only the part taken from the screen changes
            var screenRect = window != 0 && monitor < Screen.AllScreens.Length ? Screen.AllScreens[monitor].Bounds : b;
            if (window != 0 && window != noOwnPicture)
            {
                if (z != null && z.Window == window && !reinit && !z.Failed && z.Quality == quality && z.Fps == effFps)
                {
                    // the window's own picture: where it is and what covers it do not matter
                    screenRect = z.Bounds; b = z.Crop; w = z.W; h = z.H;
                }
                else if (z != null && z.Window == window && z.Failed && z.Error == "the window changed size") zcRetry = DateTime.MinValue;
            }
            if (z != null && z.Monitor == monitor && z.Bounds == screenRect && z.Crop != b && z.Crop.Size == b.Size)
            {
                var zm = z; await desk.Run(() => { zm.SetCrop(b); return 0; });
                force = true;
            }
            if (z != null && (reinit || z.Window != (window == noOwnPicture ? 0 : window) || z.Monitor != monitor || z.Bounds != screenRect || z.Crop.Size != b.Size || z.W != w || z.H != h || z.DrawCursor != (drawCursor && z.Window == 0) || z.Quality != quality || z.Fps != effFps || z.Failed))
            {
                if (z.Failed && z.Error != "the window changed size") { zcWhy = z.Error == "" ? "hardware encoder stopped" : z.Error; zcRetry = DateTime.UtcNow.AddSeconds(2); }
                zc = null; reinit = false; var z0 = z; z = null;
                await desk.Run(() => { try { z0.Dispose(); } catch { } return 0; });
                force = true;
            }
            if (z == null)
            {
                if ((monitor < 0 && allOff) || DateTime.UtcNow < zcRetry) return false;
                while (encq.Count > 0) { var prev = await encq.Dequeue(); if (prev != null) await SendFrame(prev); }
                // Release any software capture/encoder first so we don't hold duplicate DXGI handles
                { var e0 = enc264; enc264 = null; if (e0 != null) await Task.Run(() => { try { e0.Dispose(); } catch { } }); }
                await desk.Run(() => { dx.Dispose(); return 0; });
                double bpp = 0.02 + quality / 100.0 * 0.08;
                int rate = (int)Math.Max(300_000, Math.Min(monitor < 0 && allMax > 0 ? 40_000_000 : w > 2560 ? 20_000_000 : 12_000_000, w * h * (double)effFps * bpp));
                rate = Scaled(rate);
                int fp = effFps, mon = monitor, qual = quality; bool dm = drawCursor;
                string why = "";
                ZeroCopyH264 nz = null;
                var ot = System.Diagnostics.Stopwatch.StartNew();
                int keySecs = keySecsOpt >= 2 && keySecsOpt <= 30 ? keySecsOpt : (play ? 10 : 2); // Play Together relies on PLI/FIR recovery instead of 2 s IDR bursts
                bool mainProf = main264 && !hevc && !isAv1; // set for Play Together only
                int hp = h264Prof == 66 || h264Prof == 77 || h264Prof == 100 ? h264Prof : 0;
                if (hp == 100 && !high264) hp = main264 ? 77 : 66;
                else if (hp == 77 && !main264 && play) hp = 66;
                if (window != 0 && window != noOwnPicture)
                {
                    long win = window; int max = width;
                    nz = await desk.Run(() => ZeroCopyH264.Open(screenRect, mon, max, h, fp, rate, dm, out why, qual, hevc, b, win, keySecs, mainProf, vcodec, encSpeed, hp, rateCtrl));
                    if (nz == null) noOwnPicture = win; // an older Windows, or a window that refuses: its part of the screen
                }
                if (nz == null) nz = await desk.Run(() => ZeroCopyH264.Open(screenRect, mon, w, h, fp, rate, dm, out why, qual, hevc, b, 0, keySecs, mainProf, vcodec, encSpeed, hp, rateCtrl));
                Mark((nz == null ? "graphics card capture failed (" + why + ")" : "graphics card capture and encoder opened") + " after " + Secs(ot.Elapsed.TotalMilliseconds));
                if (nz == null)
                {
                    zcWhy = why;
                    // all screens at once failing (rotated, two graphics cards) leaves single screens alone
                    if (monitor < 0) { if (allWorked) zcRetry = DateTime.UtcNow.AddSeconds(3); else allOff = true; return false; }
                    if (!zcWorked) zcOffCodecs.Add(vcodec); else zcRetry = DateTime.UtcNow.AddSeconds(3);
                    return false;
                }
                if (monitor < 0) allWorked = true; else zcWorked = true;
                zcWhy = ""; reinit = false;
                zc = z = nz;
                OwePicture();
                capVia = "d3d11-mft";
                videoTold = true;
                zcOpenedAt = DateTime.UtcNow; zcNudged = false;
                if (nz.BitrateHResult < 0) await Log($"hardware encoder rejected bitrate {rate} bps (hr=0x{nz.BitrateHResult:X8})");
                await Note(new Dictionary<string, object> { { "video", vcodec }, { "encoder", nz.EncoderName } });
                await AllNote(b, nz.W, vcodec, "");
            }

            bool needForce = force;
            // Smooth repeats all the time, so the frame rate holds while the screen is still (H.265 too).
            // Eco: H.265 is sent only when the screen changes (it was as quick that way); an H.264
            // picture could sit unshown until the next one (0.5 s and more), so it is repeated a few
            // times after each change.
            bool repeatStatic = zcSmooth || (!hevc && zcTail > 0);
            double budget = 1000.0 / Math.Max(1, effFps);
            // Smooth: briefly wait for a fresh frame (2 ms) then repeat last NV12 GPU slot on schedule.
            // Eco: block in AcquireNextFrame up to one frame interval so we wake on DWM present and save data.
            int acqWait = (z.IsBusy || needForce) ? 0 : (repeatStatic ? 2 : (int)Math.Max(1, Math.Min(budget, 16)));
            double capStart = clock.Elapsed.TotalMilliseconds;
            bool wasSeeded = z.Seeded;
            int got = await desk.Run(() => z.Capture(needForce, acqWait, repeatStatic));
            double capElapsed = clock.Elapsed.TotalMilliseconds - capStart;
            Slow("a capture call", clock, capStart);
            if (got > 0) Mark(z.Seeded ? "Desktop Duplication gave none, first screen picture from GDI" : "first screen picture from Desktop Duplication");
            if (wasSeeded && !z.Seeded && got > 0) await Log("Desktop Duplication took over from GDI " + Secs((DateTime.UtcNow - zcOpenedAt).TotalMilliseconds) + " after opening");
            if (got < 0) Mark("capture reset (" + z.Error + ")");
            if (got < 0 && z.Window != 0 && z.Error == "the window changed size")
            {
                // open again at once: no turn of the screen's picture in between
                zc = null; var zr = z;
                await desk.Run(() => { try { zr.Dispose(); } catch { } return 0; });
                // over and over without one picture: take its part of the screen instead
                if (++winResizes >= 8) noOwnPicture = zr.Window;
                force = true;
                return true;
            }
            if (got < 0)
            {
                zcWhy = z.Error == "" ? "capture reset" : z.Error;
                zcRetry = DateTime.UtcNow.AddSeconds(1);
                zc = null; var z0 = z; z = null;
                await desk.Run(() => { try { z0.Dispose(); } catch { } return 0; });
                force = true;
                return false;
            }
            if (z.HasFrame) winResizes = 0;
            // a window whose own capture opens but never draws: its part of the screen instead
            if (!z.HasFrame && z.Window != 0 && (DateTime.UtcNow - zcOpenedAt).TotalMilliseconds > 2500)
            {
                noOwnPicture = z.Window;
                zc = null; var zw = z;
                await desk.Run(() => { try { zw.Dispose(); } catch { } return 0; });
                force = true;
                return true;
            }
            if (got > 0 && z.Fresh)
            {
                // how often the picture really changed: "sent" counts repeats too
                double at = clock.Elapsed.TotalMilliseconds;
                if (zcNewAt > 0) zcNewGap = Math.Max(zcNewGap, at - zcNewAt);
                zcNewAt = at; zcNew++;
            }
            if (got > 0) { force = false; zcTail = z.Fresh ? 4 : Math.Max(0, zcTail - 1); }
            if (!z.HasFrame)
            {
                double since = (DateTime.UtcNow - zcOpenedAt).TotalMilliseconds;
                // a still screen presents nothing: have the desktop repaint itself once
                if (!zcNudged && since > 300) { zcNudged = true; Mark("no screen picture yet, asked the desktop to repaint"); await desk.Run(() => { RedrawWindow(IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, 0x1 | 0x4 | 0x80 | 0x100); return 0; }); }
                if (since > 2500 && !hevc)
                {
                    zcWhy = "no picture from Desktop Duplication on the " + (desk.Name == "" ? "desktop" : desk.Name + " desktop");
                    Mark("turned to the older capture (" + zcWhy + ")");
                    if (desk.Name == zcNoPicDesk) zcNoPic++; else { zcNoPicDesk = desk.Name; zcNoPic = 1; }
                    zcRetry = DateTime.UtcNow.AddSeconds(2);
                    zc = null; var z0 = z; z = null;
                    await desk.Run(() => { try { z0.Dispose(); } catch { } return 0; });
                    force = true;
                    return false;
                }
            }
            else if (zcNoPic > 0 && desk.Name != zcNoPicDesk) zcNoPic = 0;

            double now = clock.Elapsed.TotalMilliseconds;
            // Skip missed frame slots instead of catching up with a burst after a stall.
            if (now - zcNextMs > budget) zcNextMs = now;
            if (got > 0) zcNextMs += budget;
            // Drain ready encoded frames immediately; when work is in flight, block on outSig (up to one
            // frame interval) so we wake the instant QSV finishes instead of spinning with waitMs==0.
            int waitMs = z.IsBusy ? (int)Math.Max(1, Math.Min(budget, Math.Max(4.0, zcNextMs - now - 1.0))) : 0;
            if (z.TakeDropped()) { zcWaitKey = true; z.KeyFrame(); }
            var outs = await z.TakeAsync(waitMs);
            foreach (var fr in outs)
            {
                bool isKey = IsAnnexBKey(fr, z.Hevc);
                if (zcWaitKey && !isKey) continue;
                var m = new byte[fr.Length + 1]; m[0] = (byte)'H'; Buffer.BlockCopy(fr, 0, m, 1, fr.Length);
                if (EnqueueZcFrame(z, m, isKey))
                {
                    if (isKey) zcWaitKey = false;
                    sentFrames++;
                }
                else
                {
                    zcWaitKey = true;
                }
            }
            if (got > 0)
            {
                double rem = zcNextMs - clock.Elapsed.TotalMilliseconds;
                if (rem >= 2.0) try { await Task.Delay((int)(rem - 1.0), stop.Token); } catch { }
                else if (rem < -budget) zcNextMs = clock.Elapsed.TotalMilliseconds;
            }
            else if (!z.IsBusy && capElapsed < 2.0)
            {
                // Avoid a tight spin on instant lastPresent==0 cursor/metadata returns or acqWait==0
                try { await Task.Delay(1, stop.Token); } catch { }
            }
            else if (!z.IsBusy)
            {
                zcNextMs = clock.Elapsed.TotalMilliseconds;
            }

            if ((DateTime.UtcNow - perfAt).TotalSeconds >= 2)
            {
                double secs = (DateTime.UtcNow - perfAt).TotalSeconds;
                await Note(new Dictionary<string, object> { { "perf", new Dictionary<string, object> {
                    { "via", "d3d11-mft" }, { "path", (hevc ? "H.265 " : "") + (zcSmooth ? "zero-copy D3D11 · Smooth" : "zero-copy D3D11 · Eco") }, { "size", z.W + "x" + z.H },
                    { "cap", Math.Round(z.CapMs, 1) }, { "enc", Math.Round(z.EncMs, 1) },
                    { "sent", Math.Round(sentFrames / secs, 1) }, { "want", effFps }, { "codec", vcodec }, { "why", "" },
                    { "new", Math.Round(zcNew / secs, 1) }, { "gap", Math.Round(zcNewGap) }
                } } });
                sentFrames = 0; zcNew = 0; zcNewGap = 0;
            }
            return true;
        }

        async Task SendFrame(byte[] b)
        {
            bool first = waitPic != DateTime.MinValue;
            waitPic = DateTime.MinValue; noPicStage = 0;
            await SendRaw(b, stop.Token);
            if (first) await Log("first " + CodecName(h264 ? vcodec : "jpeg") + " picture after " + Secs((DateTime.UtcNow - waitStart).TotalMilliseconds)
                + " (" + (desk.Name == "" ? "normal" : desk.Name) + " desktop)" + Trail());
        }

        static byte[] Encode(Bitmap img, ImageCodecInfo codec, int quality)
        {
            using (var ms = new MemoryStream())
            using (var ep = new EncoderParameters(1))
            using (var p = new EncoderParameter(System.Drawing.Imaging.Encoder.Quality, (long)quality))
            {
                ep.Param[0] = p;
                img.Save(ms, codec, ep);
                return ms.ToArray();
            }
        }

        [DllImport("user32.dll")] static extern IntPtr GetDC(IntPtr hwnd);
        [DllImport("user32.dll")] static extern bool RedrawWindow(IntPtr hwnd, IntPtr rect, IntPtr rgn, uint flags);
        [DllImport("user32.dll")] static extern int ReleaseDC(IntPtr hwnd, IntPtr dc);
        [DllImport("gdi32.dll")] static extern bool StretchBlt(IntPtr dst, int x, int y, int w, int h, IntPtr src, int sx, int sy, int sw, int sh, int rop);
        [DllImport("gdi32.dll")] static extern bool BitBlt(IntPtr dst, int x, int y, int w, int h, IntPtr src, int sx, int sy, int rop);
        [DllImport("gdi32.dll")] static extern int SetStretchBltMode(IntPtr dc, int mode);
        [DllImport("gdi32.dll")] static extern bool SetBrushOrgEx(IntPtr dc, int x, int y, IntPtr old);

        Point lastCursor;
        /// <summary>One picture of the screen at the size sent, on the desktop thread; null when nothing changed.</summary>
        Bitmap Grab(ref long lastSum, ref DateTime lastSent)
        {
            Bitmap small = null;
            try
            {
                var b = bounds = PickScreen();
                if (b.IsEmpty) return null;
                double k = Math.Min(1.0, (double)width / b.Width);
                int w = Math.Max(1, (int)(b.Width * k)), h = Math.Max(1, (int)(b.Height * k));
                if (h264) { w = Math.Max(2, w & ~1); h = Math.Max(2, h & ~1); } // the encoder takes even sizes
                // 0.8.0: Desktop Duplication says itself whether the picture changed
                if (monitor >= 0 && window == 0) // a window: copied by GDI, which takes any rectangle
                {
                    int got = dx.Acquire(b);
                    var cp0 = Cursor.Position;
                    bool moved = drawCursor && cp0 != lastCursor; lastCursor = cp0;
                    if (got >= 0)
                    {
                        capVia = "dxgi";
                        if (got == 0 && !moved && !force && (DateTime.UtcNow - lastSent).TotalSeconds <= 3) return null;
                        var bm = dx.Read(w, h);
                        if (bm != null)
                        {
                            if (drawCursor && b.Contains(cp0)) try { using (var g2 = Graphics.FromImage(bm)) { int cs = Math.Max(12, (int)(32 * k)); Cursors.Arrow.DrawStretched(g2, new Rectangle((int)((cp0.X - b.X) * k), (int)((cp0.Y - b.Y) * k), cs, cs)); } } catch { }
                            lastSent = DateTime.UtcNow;
                            return bm;
                        }
                    }
                }
                capVia = "gdi"; grabErr = "";
                small = new Bitmap(w, h, PixelFormat.Format32bppRgb);
                using (var g = Graphics.FromImage(small))
                {
                    var dst = g.GetHdc();
                    var src = GetDC(IntPtr.Zero);
                    try
                    {
                        const int SRCCOPY = 0x00CC0020, HALFTONE = 4;
                        if (k >= 1.0) BitBlt(dst, 0, 0, w, h, src, b.X, b.Y, SRCCOPY);
                        else { SetStretchBltMode(dst, fps > 20 ? 3 : HALFTONE); SetBrushOrgEx(dst, 0, 0, IntPtr.Zero); StretchBlt(dst, 0, 0, w, h, src, b.X, b.Y, b.Width, b.Height, SRCCOPY); }
                    }
                    finally { ReleaseDC(IntPtr.Zero, src); g.ReleaseHdc(dst); }
                    var cp = Cursor.Position;
                    if (drawCursor && b.Contains(cp)) try { int cs = Math.Max(12, (int)(32 * k)); Cursors.Arrow.DrawStretched(g, new Rectangle((int)((cp.X - b.X) * k), (int)((cp.Y - b.Y) * k), cs, cs)); } catch { }
                }
                long sum = Checksum(small);
                if (sum != lastSum || force || (DateTime.UtcNow - lastSent).TotalSeconds > 3)
                {
                    lastSum = sum; lastSent = DateTime.UtcNow;
                    var r = small; small = null; return r;
                }
            }
            catch (Exception e) { grabErr = e.Message; /* the tray app cannot capture the secure desktop (UAC, sign-in); the agent can */ }
            finally { small?.Dispose(); }
            return null;
        }

        static unsafe long Checksum(Bitmap b)
        {
            var d = b.LockBits(new Rectangle(0, 0, b.Width, b.Height), ImageLockMode.ReadOnly, PixelFormat.Format32bppRgb);
            try
            {
                long s = 17;
                for (int y = 0; y < b.Height; y += 3)
                {
                    var row = (uint*)((byte*)d.Scan0 + y * d.Stride);
                    for (int x = (y / 3) % 4; x < b.Width; x += 4) s = s * 31 + row[x];
                }
                return s;
            }
            finally { b.UnlockBits(d); }
        }

        async Task ReceiveLoop()
        {
            const int maxMsg = 1 << 20; // 1 MB
            var buf = new byte[8192];
            var json = new JavaScriptSerializer();
            using (var ms = new MemoryStream())
            {
                while (!stop.IsCancellationRequested && ws.State == WebSocketState.Open)
                {
                    ms.SetLength(0);
                    WebSocketReceiveResult r;
                    do
                    {
                        r = await ws.ReceiveAsync(new ArraySegment<byte>(buf), stop.Token);
                        if (r.MessageType == WebSocketMessageType.Close) { Stop(); return; }
                        if (ms.Length + r.Count > maxMsg)
                        {
                            try { await ws.CloseAsync(WebSocketCloseStatus.MessageTooBig, "message too large", CancellationToken.None); } catch { }
                            Stop();
                            return;
                        }
                        if (r.Count > 0) ms.Write(buf, 0, r.Count);
                    } while (!r.EndOfMessage);
                    // after 1.0.2 (Play Together): a controller's state from its own fast channel,
                    // binary and applied here at once, never queued behind the desktop thread's capture
                    if (r.MessageType == WebSocketMessageType.Binary)
                    {
                        if (ms.Length >= 17 && ms.GetBuffer()[0] == (byte)'P') FastPad(ms.GetBuffer());
                        continue;
                    }
                    try
                    {
                        var text = Encoding.UTF8.GetString(ms.GetBuffer(), 0, (int)ms.Length);
                        var m = json.Deserialize<Dictionary<string, object>>(text);
                        desk.Post(() => Input(m));
                    }
                    catch { }
                }
            }
        }

        static double D(Dictionary<string, object> m, string k) => m.TryGetValue(k, out var v) && double.TryParse(Convert.ToString(v, System.Globalization.CultureInfo.InvariantCulture), System.Globalization.NumberStyles.Float, System.Globalization.CultureInfo.InvariantCulture, out var x) ? x : 0;
        static string Str(Dictionary<string, object> m, string k) => m.TryGetValue(k, out var v) ? v?.ToString() ?? "" : "";

        /// <summary>
        /// [P][index][seq u16][buttons u16][LT][RT][LX LY RX RY i16][flags] (little-endian, XInput
        /// layout, up positive). The service has already dropped packets older than the last one.
        /// </summary>
        void FastPad(byte[] b)
        {
            int idx = b[1] & 3;
            if ((b[16] & 1) != 0) { pads.Remove(idx); return; }
            short S(int o) => (short)(b[o] | (b[o + 1] << 8));
            if (!pads.SetRaw(idx, (ushort)(b[4] | (b[5] << 8)), b[6], b[7], S(8), S(10), S(12), S(14)) && !padTold && pads.Error != "")
            { padTold = true; padNote = pads.Error; }
        }

        /// <summary>A game's rumble back to the viewer: [R][index][large][small].</summary>
        void SendRumble(int idx, byte large, byte small)
        {
            if (stop.IsCancellationRequested || ws.State != WebSocketState.Open) return;
            var m = new byte[] { (byte)'R', (byte)idx, large, small };
            if (!sendLock.Wait(100)) return;
            try { ws.SendAsync(new ArraySegment<byte>(m), WebSocketMessageType.Binary, true, stop.Token).Wait(); }
            catch { }
            finally { sendLock.Release(); }
        }

        void Input(Dictionary<string, object> m)
        {
            var kind = Str(m, "t");
            // Play Together guests send a controller only: never a mouse, keys or the clipboard
            // ("src" and "sources" come from the host window through the service, which passes no guest input on)
            if (play && kind != "pad" && kind != "kf" && kind != "src" && kind != "snd" && kind != "pq" && kind != "sources" && kind != "codec" && kind != "novideo") return;
            if (guest && !GuestMay(m, kind)) return;
            switch (kind)
            {
                case "m": Move(D(m, "x"), D(m, "y")); break;
                case "d":
                case "u":
                    if (D(m, "rel") == 0) Move(D(m, "x"), D(m, "y")); // 0.7.6: with the pointer locked (games) the click stays where the game put it
                    int b = (int)D(m, "b"); bool down = Str(m, "t") == "d";
                    Mouse(b == 2 ? (down ? 0x0008u : 0x0010u) : b == 1 ? (down ? 0x0020u : 0x0040u) : (down ? 0x0002u : 0x0004u), 0);
                    break;
                case "w": Mouse(0x0800, (int)(-D(m, "dy"))); if (D(m, "dx") != 0) Mouse(0x01000, (int)D(m, "dx")); break;
                case "k": Key(Str(m, "code"), Str(m, "key"), Str(m, "down") == "True"); break;
                case "src":
                    if (!play) break;
                    monitor = Math.Max(0, (int)D(m, "mon")); window = (long)D(m, "win"); pairB = -1; allOff = false;
                    if (window == 0 && D(m, "mon2") >= 1) { pairA = monitor; pairB = (int)D(m, "mon2") - 1; monitor = -1; }
                    RestartSound(); force = true; ffRetry = DateTime.MinValue; zcRetry = DateTime.MinValue; break;
                case "snd":
                    if (!play) break;
                    snd = (long)D(m, "snd"); RestartSound(); break;
                case "sources":
                    _ = Task.Run(() => Note(new Dictionary<string, object> { { "sources", PlaySources.List(true) } }));
                    break;
                // after 1.0.7: this tab was hidden or shown; a window's tab brings its window to the front
                case "hold":
                    {
                        bool nextHeld = D(m, "on") != 0;
                        bool changed = nextHeld != held;
                        held = nextHeld;
                        if (changed) _ = Log(held ? "held (tab hidden)" : "resumed (tab shown)");
                        if (!held && !play) WakeDisplay();
                        if (!held) { force = true; ffRetry = DateTime.MinValue; zcRetry = DateTime.MinValue; if (window != 0 && !play) PlaySources.Raise(window); }
                    }
                    break;
                case "allwide": allMax = Math.Max(0, Math.Min(8192, (int)D(m, "max"))); allTold = ""; force = true; break;
                case "mon": pairB = -1; monitor = (int)D(m, "i"); allOff = false; allTold = ""; force = true; ffRetry = DateTime.MinValue; zcRetry = DateTime.MinValue; break;
                // 0.7.6: a fresh key frame (the viewer lost packets), relative mouse moves (games
                // with the pointer locked), and game controllers
                case "codec": // from the service only: another codec or mode, without reconnecting
                    var nc = Str(m, "c");
                    if (nc == "h264" || nc == "h265") { nextEco = Str(m, "m") == "eco"; Interlocked.Exchange(ref nextCodec, nc); }
                    break;
                case "novideo": // from the service: the H.265 frames do not reach the viewer
                    var nv = Str(m, "why"); if (nv != "") Interlocked.Exchange(ref dcStuck, nv);
                    break;
                case "kf": enc264?.KeyFrame(); ffc?.KeyFrame(); zc?.KeyFrame(); pipe?.KeyFrame(); force = true; break;
                case "r":
                    {
                        var i = new INPUT { type = 0 };
                        i.u.mi = new MOUSEINPUT { dx = (int)Math.Round(D(m, "dx")), dy = (int)Math.Round(D(m, "dy")), dwFlags = 0x0001 }; // MOVE, relative
                        SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT)));
                        break;
                    }
                case "pad":
                    {
                        double[] Arr(string k) => m.TryGetValue(k, out var v) && v is System.Collections.IEnumerable al && !(v is string) ? al.Cast<object>().Select(x => Convert.ToDouble(x, System.Globalization.CultureInfo.InvariantCulture)).ToArray() : new double[0];
                        int idx = (int)D(m, "i");
                        if (Str(m, "gone") == "True") { pads.Remove(idx); break; }
                        if (!pads.Set(idx, Arr("b"), Arr("a")) && !padTold && pads.Error != "")
                        { padTold = true; padNote = pads.Error; } // sent by the capture loop (one sender at a time)
                        break;
                    }
                case "pq": // the host window of Play Together
                case "q":
                    {
                        bool needReinit = false;
                        if (D(m, "fps") > 0) { int nf = Math.Max(1, Math.Min(60, (int)D(m, "fps"))); if (nf != fps) { fps = nf; needReinit = true; } }
                        if (D(m, "width") > 0) { int nw = Math.Max(640, Math.Min(3840, (int)D(m, "width"))); if (nw != width) { width = nw; needReinit = true; } }
                        if (D(m, "quality") > 0) { int nq = Math.Max(20, Math.Min(95, (int)D(m, "quality"))); if (nq != quality) { quality = nq; needReinit = true; } }
                        bool pctChanged = false;
                        if (D(m, "pct") > 0) { int np = Math.Max(25, Math.Min(400, (int)D(m, "pct"))); if (np != pct) { pct = np; pctChanged = true; } }
                        if (m.ContainsKey("encSpeed")) { int ns = Math.Max(0, Math.Min(100, (int)D(m, "encSpeed"))); if (ns != encSpeed) { encSpeed = ns; needReinit = true; } }
                        if (m.ContainsKey("h264Prof")) { int nh = (int)D(m, "h264Prof"); if (nh != h264Prof) { h264Prof = nh; needReinit = true; } }
                        if (m.ContainsKey("rateCtrl")) { int nr = string.Equals(Str(m, "rateCtrl"), "cbr", StringComparison.OrdinalIgnoreCase) ? 0 : 1; if (nr != rateCtrl) { rateCtrl = nr; needReinit = true; } }
                        if (m.ContainsKey("keySecs")) { int ks = (int)D(m, "keySecs"), nk = ks > 0 ? Math.Max(2, Math.Min(30, ks)) : 0; if (nk != keySecsOpt) { keySecsOpt = nk; needReinit = true; } }
                        // after 1.0.3: the frame rate mode can change without reconnecting (steady or on change)
                        if (m.ContainsKey("h264Mode")) { bool ne = string.Equals(Str(m, "h264Mode"), "eco", StringComparison.OrdinalIgnoreCase); if (ne != zcEco) { zcEco = ne; zcSmooth = !zcEco; needReinit = true; } }
                        var liveZc = zc;
                        if (!needReinit && pctChanged && liveZc != null && !liveZc.Failed)
                        {
                            double bpp = 0.02 + quality / 100.0 * 0.08;
                            int baseRate = (int)Math.Max(300_000, Math.Min(monitor < 0 && allMax > 0 ? 40_000_000 : liveZc.W > 2560 ? 20_000_000 : 12_000_000, liveZc.W * liveZc.H * (double)liveZc.Fps * bpp));
                            liveZc.SetBitrate(Scaled(baseRate));
                            break;
                        }
                        if (needReinit || pctChanged) { force = true; reinit = true; }
                        break;
                    }
                // 0.7.4: the viewer's clipboard: text to put here, or a request for what is here
                case "clip":
                    try
                    {
                        var t = Str(m, "text").Replace("\r\n", "\n");
                        Sta(() => { if (t.Length > 0) Clipboard.SetText(t.Replace("\n", "\r\n")); else Clipboard.Clear(); return 0; });
                        clipSame = t; clipSeq = GetClipboardSequenceNumber(); // not sent back
                    }
                    catch { }
                    break;
                case "clipshare": clipShare = D(m, "on") != 0; clipSeq = GetClipboardSequenceNumber(); clipSame = ""; break;
                case "clipget": try { clipOut = Sta(() => Clipboard.ContainsText() ? Clipboard.GetText() : ""); } catch { clipOut = ""; } break;
                case "cad": // Ctrl+Alt+Del: only a service may ask for it, and only where the policy allows (SoftwareSASGeneration)
                    if (Agent) try { SendSAS(false); } catch { }
                    break;
            }
        }

        static uint ButtonUp(int b) => b == 2 ? 0x0010u : b == 1 ? 0x0040u : 0x0004u;

        Point PointAt(double x, double y) => new Point(
            (int)Math.Round(bounds.X + Math.Max(0, Math.Min(1, x)) * (bounds.Width - 1)),
            (int)Math.Round(bounds.Y + Math.Max(0, Math.Min(1, y)) * (bounds.Height - 1)));

        /// <summary>A link guest's input: dropped on Action Tunnel's own windows. What they already
        /// hold down may always be released.</summary>
        bool GuestMay(Dictionary<string, object> m, string kind)
        {
            switch (kind)
            {
                case "ping":
                    GuestGuard.Ping(PointAt(D(m, "x"), D(m, "y")), viewer);
                    return false;
                case "d":
                    if (GuestGuard.BlockedAt(PointAt(D(m, "x"), D(m, "y")))) return Refused();
                    guestButtons.Add((int)D(m, "b"));
                    return true;
                case "u":
                    if (!guestButtons.Remove((int)D(m, "b"))) return false;
                    // something dragged must not be dropped into Action Tunnel: the drag is cancelled
                    if (GuestGuard.BlockedAt(PointAt(D(m, "x"), D(m, "y")))) { Key("Escape", null, true); Key("Escape", null, false); }
                    return true;
                case "w":
                    return !GuestGuard.BlockedAt(Cursor.Position) || Refused();
                case "k":
                    var code = Str(m, "code");
                    if (Str(m, "down") != "True") return guestKeys.Remove(code);
                    if (GuestGuard.BlockedKeys()) return Refused();
                    guestKeys.Add(code);
                    return true;
                case "m": case "mon": case "kf": case "clip": case "clipget": case "codec": case "novideo":
                    return true;
                default:
                    return false;
            }
        }

        bool Refused()
        {
            if ((DateTime.UtcNow - blockedAt).TotalSeconds >= 3) { blockedAt = DateTime.UtcNow; blockedNote = "Action Tunnel on this PC cannot be used through this link."; }
            return false;
        }

        // ---------- SendInput ----------
        [StructLayout(LayoutKind.Sequential)] struct MOUSEINPUT { public int dx, dy; public int mouseData; public uint dwFlags, time; public IntPtr extra; }
        [StructLayout(LayoutKind.Sequential)] struct KEYBDINPUT { public ushort wVk, wScan; public uint dwFlags, time; public IntPtr extra; }
        [StructLayout(LayoutKind.Explicit)] struct INPUTU { [FieldOffset(0)] public MOUSEINPUT mi; [FieldOffset(0)] public KEYBDINPUT ki; }
        [StructLayout(LayoutKind.Sequential)] struct INPUT { public uint type; public INPUTU u; }
        [DllImport("user32.dll", SetLastError = true)] static extern uint SendInput(uint n, INPUT[] inputs, int size);

        void Move(double x, double y)
        {
            // x, y are 0…1 across the shared screen; SendInput wants 0…65535 across all screens
            var vs = SystemInformation.VirtualScreen;
            double px = bounds.X + Math.Max(0, Math.Min(1, x)) * (bounds.Width - 1), py = bounds.Y + Math.Max(0, Math.Min(1, y)) * (bounds.Height - 1);
            int ax = (int)Math.Round((px - vs.X) * 65535.0 / Math.Max(1, vs.Width - 1)), ay = (int)Math.Round((py - vs.Y) * 65535.0 / Math.Max(1, vs.Height - 1));
            var i = new INPUT { type = 0 };
            i.u.mi = new MOUSEINPUT { dx = ax, dy = ay, dwFlags = 0x0001 | 0x8000 | 0x4000 }; // MOVE | ABSOLUTE | VIRTUALDESK
            SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT)));
        }

        static void Mouse(uint flags, int data)
        {
            var i = new INPUT { type = 0 };
            i.u.mi = new MOUSEINPUT { dwFlags = flags, mouseData = data };
            SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT)));
        }

        static readonly Dictionary<string, ushort> VK = BuildVK();
        static readonly HashSet<string> Extended = new HashSet<string> { "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Insert", "Delete", "Home", "End", "PageUp", "PageDown", "ControlRight", "AltRight", "MetaLeft", "MetaRight", "NumpadEnter", "NumpadDivide", "ContextMenu", "PrintScreen" };
        static Dictionary<string, ushort> BuildVK()
        {
            var d = new Dictionary<string, ushort>
            {
                { "Enter", 0x0D }, { "NumpadEnter", 0x0D }, { "Escape", 0x1B }, { "Backspace", 0x08 }, { "Tab", 0x09 }, { "Space", 0x20 },
                { "ArrowLeft", 0x25 }, { "ArrowUp", 0x26 }, { "ArrowRight", 0x27 }, { "ArrowDown", 0x28 },
                { "ShiftLeft", 0xA0 }, { "ShiftRight", 0xA1 }, { "ControlLeft", 0xA2 }, { "ControlRight", 0xA3 }, { "AltLeft", 0xA4 }, { "AltRight", 0xA5 },
                { "MetaLeft", 0x5B }, { "MetaRight", 0x5C }, { "ContextMenu", 0x5D }, { "Delete", 0x2E }, { "Insert", 0x2D }, { "Home", 0x24 }, { "End", 0x23 },
                { "PageUp", 0x21 }, { "PageDown", 0x22 }, { "CapsLock", 0x14 }, { "NumLock", 0x90 }, { "ScrollLock", 0x91 }, { "Pause", 0x13 }, { "PrintScreen", 0x2C },
                { "Minus", 0xBD }, { "Equal", 0xBB }, { "BracketLeft", 0xDB }, { "BracketRight", 0xDD }, { "Backslash", 0xDC }, { "IntlBackslash", 0xE2 }, { "Semicolon", 0xBA },
                { "Quote", 0xDE }, { "Backquote", 0xC0 }, { "Comma", 0xBC }, { "Period", 0xBE }, { "Slash", 0xBF },
                { "NumpadMultiply", 0x6A }, { "NumpadAdd", 0x6B }, { "NumpadSubtract", 0x6D }, { "NumpadDecimal", 0x6E }, { "NumpadDivide", 0x6F },
            };
            for (char c = 'A'; c <= 'Z'; c++) d["Key" + c] = c;
            for (int i = 0; i <= 9; i++) { d["Digit" + i] = (ushort)(0x30 + i); d["Numpad" + i] = (ushort)(0x60 + i); }
            for (int i = 1; i <= 24; i++) d["F" + i] = (ushort)(0x6F + i);
            return d;
        }

        [DllImport("user32.dll")] static extern uint MapVirtualKey(uint code, uint mapType);
        [DllImport("sas.dll")] static extern void SendSAS(bool asUser);
        // keys whose scan code alone does not say which key it is: sent as virtual keys only
        static readonly HashSet<string> VkOnly = new HashSet<string> { "Pause", "PrintScreen", "NumLock" };

        static void Key(string code, string key, bool down)
        {
            var i = new INPUT { type = 1 };
            if (VK.TryGetValue(code, out var vk))
            {
                // 0.7.0: the scan code as well, as a real keyboard sends it. Games read the
                // keyboard through DirectInput or raw input, which look at scan codes and
                // ignore keys sent as virtual keys only.
                uint sc = VkOnly.Contains(code) ? 0 : MapVirtualKey(vk, 0);
                if (code == "ShiftRight") sc = 0x36;
                uint fl = (down ? 0u : 0x0002u) | (Extended.Contains(code) ? 0x0001u : 0u) | (sc != 0 ? 0x0008u : 0u); // KEYUP, EXTENDEDKEY, SCANCODE
                i.u.ki = new KEYBDINPUT { wVk = sc != 0 ? (ushort)0 : vk, wScan = (ushort)sc, dwFlags = fl };
            }
            else if (key != null && key.Length == 1)
                i.u.ki = new KEYBDINPUT { wScan = key[0], dwFlags = 0x0004u | (down ? 0u : 0x0002u) }; // a character with no key of its own here
            else return;
            SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT)));
        }
    }

    /// <summary>
    /// A thread with no windows, so it can move to whichever desktop has the input
    /// (SetThreadDesktop): the normal desktop, or the secure one while the sign-in, lock or
    /// UAC screen is shown. Capture and input both run here, in order.
    /// </summary>
    internal sealed class DeskThread : IDisposable
    {
        readonly BlockingCollection<Action> q = new BlockingCollection<Action>();
        readonly Thread t;
        IntPtr cur = IntPtr.Zero;
        volatile string curName = "";

        [DllImport("kernel32.dll")] static extern uint GetCurrentThreadId();
        [DllImport("user32.dll", SetLastError = true)] static extern IntPtr GetThreadDesktop(uint threadId);
        [DllImport("user32.dll", SetLastError = true)] static extern IntPtr OpenInputDesktop(uint flags, bool inherit, uint access);
        [DllImport("user32.dll", SetLastError = true)] static extern bool SetThreadDesktop(IntPtr desk);
        [DllImport("user32.dll", SetLastError = true)] static extern bool CloseDesktop(IntPtr desk);
        [DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Unicode)] static extern bool GetUserObjectInformation(IntPtr obj, int index, StringBuilder info, int len, out int needed);

        public DeskThread()
        {
            t = new Thread(() =>
            {
                var orig = GetThreadDesktop(GetCurrentThreadId());
                try
                {
                    foreach (var a in q.GetConsumingEnumerable()) { Follow(); try { a(); } catch { } }
                }
                finally
                {
                    if (cur != IntPtr.Zero)
                    {
                        if (orig != IntPtr.Zero) SetThreadDesktop(orig);
                        if (CloseDesktop(cur)) cur = IntPtr.Zero;
                    }
                }
            }) { IsBackground = true, Name = "rtc-desktop" };
            // Never a single-threaded apartment: COM gives such a thread a hidden window, and
            // SetThreadDesktop refuses a thread that has one (error 170). It was one from 0.7.4 to
            // 1.0.15, so the capture never reached the lock or sign-in screen and the viewer saw black.
            t.SetApartmentState(ApartmentState.MTA);
            t.Start();
        }

        /// <summary>Moves to the input desktop when it changed (silently stays when not allowed).</summary>
        void Follow()
        {
            var h = OpenInputDesktop(0, false, 0x10000000); // GENERIC_ALL
            if (h == IntPtr.Zero) return;
            var sb = new StringBuilder(256);
            GetUserObjectInformation(h, 2, sb, sb.Capacity * 2, out _); // UOI_NAME
            var name = sb.ToString();
            if (name == curName || !SetThreadDesktop(h)) { CloseDesktop(h); return; }
            if (cur != IntPtr.Zero) CloseDesktop(cur);
            cur = h; curName = name;
        }

        /// <summary>The name of the desktop the thread is on ("Default", or "Winlogon" for the lock and sign-in screens).</summary>
        public string Name => curName;

        public bool Post(Action a) { try { q.Add(a); return true; } catch { return false; } }

        public Task<T> Run<T>(Func<T> f)
        {
            var tcs = new TaskCompletionSource<T>(TaskCreationOptions.RunContinuationsAsynchronously);
            try
            {
                q.Add(() => { try { tcs.TrySetResult(f()); } catch (Exception e) { tcs.TrySetException(e); } });
            }
            catch (Exception e)
            {
                tcs.TrySetException(e);
            }
            return tcs.Task;
        }

        public void Dispose() { try { q.CompleteAdding(); } catch { } }
        /// <summary>Waits until the queued work (such as releasing the capture device) has run.</summary>
        public bool Join(int ms)
        {
            bool done;
            try { done = t.Join(ms); } catch { done = true; }
            if (done)
            {
                if (cur != IntPtr.Zero) { CloseDesktop(cur); cur = IntPtr.Zero; }
                try { q.Dispose(); } catch { }
            }
            return done;
        }
    }
}
