using System;
using System.Drawing;
using System.Drawing.Imaging;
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
        readonly int fps;
        readonly int maxWidth;
        readonly int bitrate;
        volatile bool stopping;
        volatile bool stopped;
        H264Encoder enc;
        Thread thread;

        public VoiceNativeShare(Action<string> send, Func<string, bool> sendFrame = null, int fps = 30, int maxWidth = 1920, int bitrate = 4_000_000)
        {
            this.send = send;
            this.sendFrame = sendFrame ?? (msg => { send?.Invoke(msg); return true; });
            this.fps = Math.Max(5, Math.Min(60, fps));
            this.maxWidth = Math.Max(640, Math.Min(2560, maxWidth));
            this.bitrate = Math.Max(500_000, Math.Min(8_000_000, bitrate));
        }

        public bool IsRunning => !stopped && thread != null && thread.IsAlive;

        public void Start()
        {
            thread = new Thread(Loop) { IsBackground = true, Name = "voice native share" };
            thread.Start();
        }

        public void KeyFrame()
        {
            try { enc?.KeyFrame(); } catch { }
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
                        if (nt == 5 || nt == 7) return true;
                        i = hdr;
                    }
                }
            }
            return false;
        }

        void Loop()
        {
            DxgiCapture dx = new DxgiCapture();
            int intervalMs = Math.Max(16, 1000 / fps);
            var lastKey = DateTime.UtcNow;
            bool announced = false;
            try
            {
                while (!stopping)
                {
                    var t0 = DateTime.UtcNow;
                    var bounds = Screen.PrimaryScreen?.Bounds ?? new Rectangle(0, 0, 1920, 1080);
                    double sc = bounds.Width > maxWidth ? (double)maxWidth / bounds.Width : 1.0;
                    int w = Math.Max(2, ((int)Math.Round(bounds.Width * sc)) & ~1);
                    int h = Math.Max(2, ((int)Math.Round(bounds.Height * sc)) & ~1);

                    if (enc == null || enc.W != w || enc.H != h)
                    {
                        try { enc?.Dispose(); } catch { }
                        enc = new H264Encoder(w, h, fps, bitrate);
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
                        else if (dx.HasFrame && (DateTime.UtcNow - lastKey).TotalSeconds >= 2.0)
                        {
                            enc.KeyFrame();
                            bm = dx.Read(w, h);
                        }

                        if (bm != null)
                        {
                            if ((DateTime.UtcNow - lastKey).TotalSeconds >= 4.0)
                            {
                                enc.KeyFrame();
                                lastKey = DateTime.UtcNow;
                            }
                            var frames = enc.Encode(bm);
                            foreach (var f in frames)
                            {
                                if (stopping) break;
                                if (f.Length == 0 || f.Length > 1_000_000) continue;
                                bool key = IsIdrOrSps(f);
                                if (key) lastKey = DateTime.UtcNow;
                                if (!sendFrame("vshare:f:" + (key ? "1" : "0") + ":" + Convert.ToBase64String(f)))
                                {
                                    // UI thread is behind: drop frame and force a clean keyframe on the next send
                                    // instead of letting BeginInvoke pile up seconds of lag.
                                    enc.KeyFrame();
                                    break;
                                }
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
                try { dx.Dispose(); } catch { }
                try { enc?.Dispose(); } catch { }
                enc = null;
                send?.Invoke("vshare:ended");
            }
        }
    }
}
