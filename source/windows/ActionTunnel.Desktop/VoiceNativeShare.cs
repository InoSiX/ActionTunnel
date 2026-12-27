using System;
using System.Drawing;
using System.Drawing.Imaging;
using System.Linq;
using System.Threading;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Native Windows screen share for Voice channels: captures the primary screen via DXGI
    /// Desktop Duplication (with GDI fallback) and encodes Annex B Baseline H.264 via Media
    /// Foundation's H264Encoder, delivering frames to the WebView2 page for fan-out over the
    /// existing voice WebSocket ([0x10][flags][data]).
    /// </summary>
    internal sealed class VoiceNativeShare : IDisposable
    {
        readonly Action<string> send;
        readonly Func<string, bool> sendFrame;
        volatile Settings set;
        volatile bool stopping;
        volatile bool stopped;
        volatile bool keyWanted;
        H264Encoder enc;
        Thread thread;

        /// <summary>What is shared and how. Replaced as a whole while sharing: viewers stay connected.</summary>
        internal sealed class Settings
        {
            public int Fps = 60, MaxWidth = 1920, Bitrate = 4_000_000, Mon = -1, Mon2 = -1;
            public long Window;  // one window instead of a screen
            public bool Eco;     // send when the picture changes, not at a steady rate

            /// <summary>"fps:width:bitrate:mon:mon2:window:eco", the parts that are left out keep their default.</summary>
            public static Settings Parse(string[] p)
            {
                var s = new Settings();
                int N(int i, int d) => p.Length > i && int.TryParse(p[i], out var v) ? v : d;
                s.Fps = Math.Max(5, Math.Min(60, N(0, s.Fps)));
                s.MaxWidth = Math.Max(640, Math.Min(3840, N(1, s.MaxWidth)));
                s.Bitrate = Math.Max(500_000, Math.Min(24_000_000, N(2, s.Bitrate)));
                s.Mon = N(3, -1); s.Mon2 = N(4, -1);
                if (p.Length > 5) long.TryParse(p[5], out s.Window);
                s.Eco = N(6, 0) == 1;
                return s;
            }
        }

        public VoiceNativeShare(Action<string> send, Func<string, bool> sendFrame, Settings settings)
        {
            this.send = send;
            this.sendFrame = sendFrame ?? (msg => { send?.Invoke(msg); return true; });
            set = settings;
        }

        public void Change(Settings settings) { set = settings; }

        public bool IsRunning => !stopped && thread != null && thread.IsAlive;

        public void Start()
        {
            thread = new Thread(Loop) { IsBackground = true, Name = "voice native share" };
            thread.Start();
        }

        public void KeyFrame()
        {
            keyWanted = true;
            try { enc?.KeyFrame(); zc?.KeyFrame(); twin?.KeyFrame(); } catch { }
        }

        // H.265 where everyone watching plays it (the page passes the server's word on): the same
        // zero-copy encoder as the remote screen; H.264 again when that stops or it cannot open
        volatile bool wantHevc;
        volatile bool paused;
        bool hevcFailed, gpuFailed;
        long noOwnPicture; // a window Windows cannot capture by itself: its part of the screen instead
        DateTime openedAt;
        bool zcHevc;
        volatile ZeroCopyH264 zc;

        public void SetHevc(bool on) { wantHevc = on; }

        // only some of those watching play H.265 and one codec for all was not asked for: an
        // H.265 encoder beside the H.264 one, both on the graphics card. The pictures of a pair
        // carry flag 4, and the server gives each viewer the one for them
        volatile bool wantTwin;
        bool twinFailed, twinSent;
        volatile ZeroCopyH264 twin;
        public void SetTwin(bool on) { wantTwin = on; keyWanted = true; }

        // nobody in the channel watches: nothing is captured or coded until someone does
        public void SetPaused(bool on) { paused = on; }

        static bool IsHevcKey(byte[] f)
        {
            for (int i = 0; i + 3 < f.Length; i++)
            {
                if (f[i] != 0 || f[i + 1] != 0 || f[i + 2] != 1) continue;
                int nt = (f[i + 3] >> 1) & 0x3F;
                // Only actual IRAP pictures (BLA/IDR/CRA), not parameter-set-only packets.
                if (nt >= 16 && nt <= 21) return true;
                i += 3;
            }
            return false;
        }

        bool waitKey, waitTwinKey;

        void CloseTwin()
        {
            var t = twin; twin = null; twinSent = false; waitTwinKey = false;
            try { t?.Dispose(); } catch { }
        }

        void CloseGpu()
        {
            CloseTwin();
            var z = zc; zc = null; waitKey = false;
            try { z?.Dispose(); } catch { }
        }

        // one turn on the graphics card, H.265 or H.264; false: the software H.264 takes this turn
        /// <summary>Full frames come when a viewer asks (join, loss); this is only a backstop.</summary>
        const int KeySeconds = 20;

        bool GpuStep(DxgiCapture dx, Settings c, Rectangle bounds, int monitor, int w, int h, int intervalMs, ref DateTime lastKey)
        {
            bool hevc = wantHevc && !hevcFailed;
            if (!hevc && gpuFailed) { CloseGpu(); return false; }
            long win = c.Window != 0 && c.Window != noOwnPicture ? c.Window : 0;
            var screen = c.Window != 0 ? Screen.AllScreens[Math.Min(monitor, Screen.AllScreens.Length - 1)].Bounds : bounds;
            var z = zc;
            if (z != null && (zcHevc != hevc || z.Window != win || (win == 0 && (z.W != w || z.H != h || z.Bounds != screen || z.Crop.Size != bounds.Size)))) { CloseGpu(); z = null; }
            if (z != null && win == 0 && z.Crop != bounds) { z.SetCrop(bounds); twin?.SetCrop(bounds); } // a window that moved
            if (z == null)
            {
                // Windows duplicates a screen once per process: let go of the H.264 path's hold first
                try { enc?.Dispose(); } catch { }
                enc = null;
                try { dx.Dispose(); } catch { }
                int rate = hevc ? (int)(c.Bitrate * 0.65) : c.Bitrate;
                z = ZeroCopyH264.Open(screen, monitor, win != 0 ? c.MaxWidth : w, h, c.Fps, rate, true, out _, 75, hevc, bounds, win, KeySeconds);
                if (z == null) { if (win != 0) { noOwnPicture = win; return true; } if (hevc) hevcFailed = true; else gpuFailed = true; return false; }
                zc = z; zcHevc = hevc;
                openedAt = lastKey = DateTime.UtcNow;
            }
            bool force = keyWanted; keyWanted = false;
            bool pair = wantTwin && !hevc && !twinFailed;
            if (!pair && twin != null) CloseTwin();
            if (pair && twin == null)
            {
                twin = ZeroCopyH264.Open(screen, monitor, win != 0 ? c.MaxWidth : w, h, c.Fps, (int)(c.Bitrate * 0.65), true, out _, 75, true, bounds, win, KeySeconds);
                if (twin == null) twinFailed = true;
            }
            var t = twin;
            if (force || (DateTime.UtcNow - lastKey).TotalSeconds >= KeySeconds) { z.KeyFrame(); t?.KeyFrame(); lastKey = DateTime.UtcNow; }
            if (z.Capture(force, c.Eco ? intervalMs : 2, !c.Eco) < 0)
            {
                bool resized = win != 0 && z.Error == "the window changed size";
                CloseGpu();
                if (resized) return true;
                if (hevc) hevcFailed = true; else gpuFailed = true;
                return false;
            }
            if (win != 0 && !z.HasFrame && (DateTime.UtcNow - openedAt).TotalMilliseconds > 2500) { noOwnPicture = win; CloseGpu(); return true; }
            // the second picture first: once it has gone out, the H.264 ones are marked as its pair
            if (t != null)
            {
                if (t.Capture(force, 2, !c.Eco) < 0) { twinFailed = true; CloseTwin(); z.KeyFrame(); }
                else
                {
                    if (t.TakeDropped()) waitTwinKey = true;
                    foreach (var f in t.TakeAsync(intervalMs).GetAwaiter().GetResult())
                    {
                        if (stopping) break;
                        bool tkey = IsHevcKey(f);
                        if (f.Length == 0 || f.Length > 1_000_000) { waitTwinKey = true; t.KeyFrame(); continue; }
                        if (waitTwinKey && !tkey) continue;
                        if (!sendFrame("vshare:f:" + (tkey ? "7" : "6") + ":" + Convert.ToBase64String(f))) { waitTwinKey = true; t.KeyFrame(); break; }
                        if (tkey) waitTwinKey = false;
                        twinSent = true;
                    }
                }
            }
            if (z.TakeDropped()) waitKey = true;
            foreach (var f in z.TakeAsync(intervalMs).GetAwaiter().GetResult())
            {
                if (stopping) break;
                bool isKey = hevc ? IsHevcKey(f) : IsIdrOrSps(f);
                if (f.Length == 0 || f.Length > 1_000_000) { waitKey = true; z.KeyFrame(); continue; }
                if (waitKey && !isKey) continue;
                var flags = hevc ? (isKey ? "3" : "2") : twinSent ? (isKey ? "5" : "4") : (isKey ? "1" : "0");
                if (!sendFrame("vshare:f:" + flags + ":" + Convert.ToBase64String(f))) { waitKey = true; z.KeyFrame(); break; }
                if (isKey) waitKey = false;
            }
            return true;
        }

        public void Stop()
        {
            stopping = true;
        }

        public void Dispose()
        {
            stopping = true;
            try { if (thread != null && thread.IsAlive) thread.Join(1500); } catch { }
            try { enc?.Dispose(); } catch { }
            enc = null;
        }

        static bool IsIdrOrSps(byte[] f)
        {
            for (int i = 0; i + 4 < f.Length; i++)
            {
                if (f[i] == 0 && f[i + 1] == 0)
                {
                    int hdr = -1;
                    if (f[i + 2] == 1) hdr = i + 3;
                    else if (f[i + 2] == 0 && i + 4 < f.Length && f[i + 3] == 1) hdr = i + 4;
                    if (hdr >= 0 && hdr < f.Length)
                    {
                        int nt = f[hdr] & 0x1F;
                        // Only actual IDR slices (5), not SPS-only packets (7) which lack a picture.
                        if (nt == 5) return true;
                        i = hdr;
                    }
                }
            }
            return false;
        }

        void Loop()
        {
            DxgiCapture dx = new DxgiCapture();
            Settings was = null;
            var lastKey = DateTime.UtcNow;
            bool announced = false;
            try
            {
                while (!stopping)
                {
                    var t0 = DateTime.UtcNow;
                    var c = set;
                    int intervalMs = Math.Max(16, 1000 / c.Fps);
                    if (c != was)
                    {
                        was = c;
                        CloseGpu();
                        try { enc?.Dispose(); } catch { }
                        enc = null;
                        hevcFailed = gpuFailed = twinFailed = false;
                        noOwnPicture = 0;
                        lastKey = DateTime.UtcNow;
                    }
                    Rectangle bounds;
                    int monitor = c.Mon;
                    if (c.Window != 0)
                    {
                        // closed or minimised: nothing at all, never the screen in its place
                        if (!PlaySources.TryRect(c.Window, out bounds, out monitor))
                        {
                            if (!announced) { announced = true; send?.Invoke("vshare:ok:avc1.42E032"); }
                            CloseGpu();
                            Thread.Sleep(200);
                            lastKey = DateTime.MinValue;
                            continue;
                        }
                    }
                    else
                    {
                        bounds = PlaySources.ScreenSet(c.Mon, c.Mon2);
                        if (monitor < 0 || monitor >= Screen.AllScreens.Length) monitor = Math.Max(0, Array.FindIndex(Screen.AllScreens, x => x.Primary));
                    }
                    // the chosen width is per screen: two together are up to what H.264 carries
                    int widest = Math.Min(bounds.Width, Screen.AllScreens.Max(x => x.Bounds.Width));
                    double sc = Math.Min(1.0, (double)c.MaxWidth / Math.Max(1, widest));
                    sc = Math.Min(sc, Math.Min(4096.0 / bounds.Width, 4096.0 / bounds.Height));
                    int w = Math.Max(2, ((int)Math.Round(bounds.Width * sc)) & ~1);
                    int h = Math.Max(2, ((int)Math.Round(bounds.Height * sc)) & ~1);

                    if (announced && paused)
                    {
                        Thread.Sleep(200);
                        lastKey = DateTime.MinValue; // whoever comes gets a key frame first
                        continue;
                    }

                    if (announced && GpuStep(dx, c, bounds, monitor, w, h, intervalMs, ref lastKey))
                    {
                        int rest = intervalMs - (int)(DateTime.UtcNow - t0).TotalMilliseconds;
                        if (rest > 1) Thread.Sleep(rest);
                        continue;
                    }

                    if (enc == null || enc.W != w || enc.H != h)
                    {
                        try { enc?.Dispose(); } catch { }
                        enc = new H264Encoder(w, h, c.Fps, c.Bitrate, KeySeconds);
                        lastKey = DateTime.UtcNow;
                        if (!announced)
                        {
                            announced = true;
                            send?.Invoke("vshare:ok:avc1.42E032");
                        }
                    }

                    Bitmap bm = null;
                    try
                    {
                        int got = dx.Acquire(bounds);
                        if (got > 0)
                        {
                            bm = dx.Read(w, h);
                        }
                        else if (got < 0)
                        {
                            using (var full = new Bitmap(bounds.Width, bounds.Height, PixelFormat.Format32bppArgb))
                            {
                                using (var g = Graphics.FromImage(full))
                                    g.CopyFromScreen(bounds.Location, Point.Empty, bounds.Size, CopyPixelOperation.SourceCopy);
                                if (full.Width == w && full.Height == h)
                                {
                                    bm = (Bitmap)full.Clone();
                                }
                                else
                                {
                                    bm = new Bitmap(w, h, PixelFormat.Format32bppArgb);
                                    using (var g = Graphics.FromImage(bm))
                                        g.DrawImage(full, 0, 0, w, h);
                                }
                            }
                        }
                        else if (dx.HasFrame && (DateTime.UtcNow - lastKey).TotalSeconds >= KeySeconds)
                        {
                            enc.KeyFrame();
                            bm = dx.Read(w, h);
                        }

                        if (bm != null)
                        {
                            if ((DateTime.UtcNow - lastKey).TotalSeconds >= KeySeconds)
                            {
                                enc.KeyFrame();
                                lastKey = DateTime.UtcNow;
                            }
                            var frames = enc.Encode(bm);
                            foreach (var f in frames)
                            {
                                if (stopping) break;
                                bool key = IsIdrOrSps(f);
                                if (f.Length == 0 || f.Length > 1_000_000) { waitKey = true; enc.KeyFrame(); continue; }
                                if (waitKey && !key) continue;
                                if (key) lastKey = DateTime.UtcNow;
                                if (!sendFrame("vshare:f:" + (key ? "1" : "0") + ":" + Convert.ToBase64String(f)))
                                {
                                    // UI thread is behind: drop frame, gate P-frames, and force a clean keyframe
                                    // instead of letting BeginInvoke pile up lag or corrupt the GOP.
                                    waitKey = true;
                                    enc.KeyFrame();
                                    break;
                                }
                                if (key) waitKey = false;
                            }
                        }
                    }
                    finally
                    {
                        try { bm?.Dispose(); } catch { }
                    }

                    int sleep = intervalMs - (int)(DateTime.UtcNow - t0).TotalMilliseconds;
                    if (sleep > 1) Thread.Sleep(sleep);
                }
            }
            catch (Exception e)
            {
                if (!stopping) send?.Invoke("vshare:err:" + e.Message);
            }
            finally
            {
                stopped = true;
                CloseGpu();
                try { dx.Dispose(); } catch { }
                try { enc?.Dispose(); } catch { }
                enc = null;
                send?.Invoke("vshare:ended");
            }
        }
    }
}
