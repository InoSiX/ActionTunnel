using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Threading;
using System.Threading.Tasks;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// 1.0.2: AV1, VP9 or VP8 with ffmpeg capturing the screen itself (the ddagrab filter:
    /// Desktop Duplication inside ffmpeg). Until now every picture was captured here, read
    /// back to memory at full size, scaled, copied again and piped to ffmpeg as raw BGRA
    /// (about 440 MB/s for 2560x1440 at 30 frames a second), where the colours were converted
    /// on the processor. Now the picture stays on the graphics card from capture to the
    /// encoder (NVENC, Quick Sync, AMF), scaled and converted there. With a software encoder
    /// (libvpx, SVT-AV1; a PC without a graphics card of its own) ffmpeg reads the picture
    /// back once and scales it with its own threads.
    ///
    /// Frames come out of ffmpeg in an IVF stream. ddagrab only makes a frame when the screen
    /// or the pointer changed. A viewer that lost packets asks for a key frame: an ffmpeg
    /// encoder cannot be asked for one while it runs, so a second ffmpeg is started; its first
    /// frame is a key frame, and the picture switches to it then (no gap while it starts).
    ///
    /// Several ways to build the picture are tried in order (scaling on the graphics card
    /// needs ffmpeg 8 or a card that can); the first that gives a frame is kept for this
    /// ffmpeg and encoder. When none works, the caller captures pictures itself, as before.
    /// </summary>
    internal sealed class FfCapture : IDisposable
    {
        sealed class Chain { public string Label, Graph; }

        sealed class Run : IDisposable
        {
            public readonly Process P;
            public readonly BlockingCollection<byte[]> Q = new BlockingCollection<byte[]>(12);
            public volatile bool Ended, GotFrame;
            public readonly ManualResetEventSlim First = new ManualResetEventSlim(false);
            readonly object errLock = new object();
            string err = "";
            public string Err { get { lock (errLock) return err.Trim(); } }
            readonly Action signal;
            readonly Action onDrop;

            public Run(string ffmpeg, string args, Action signal, Action onDrop = null)
            {
                this.signal = signal;
                this.onDrop = onDrop;
                var psi = new ProcessStartInfo(ffmpeg, args)
                {
                    UseShellExecute = false, CreateNoWindow = true, RedirectStandardInput = true, RedirectStandardOutput = true, RedirectStandardError = true
                };
                P = Process.Start(psi) ?? throw new InvalidOperationException("ffmpeg did not start");
                P.ErrorDataReceived += (s, e) => { if (!string.IsNullOrEmpty(e.Data)) lock (errLock) if (err.Length < 2000) err += e.Data + " "; };
                P.BeginErrorReadLine();
                var so = P.StandardOutput.BaseStream;
                new Thread(() => Read(so)) { IsBackground = true, Name = "ffmpeg capture out" }.Start();
            }

            void Read(Stream s)
            {
                try
                {
                    var head = new byte[32];
                    if (!ReadAll(s, head, 32)) return;
                    var fh = new byte[12];
                    while (ReadAll(s, fh, 12))
                    {
                        int size = BitConverter.ToInt32(fh, 0);
                        if (size <= 0 || size > 64 << 20) break;
                        var f = new byte[size];
                        if (!ReadAll(s, f, size)) break;
                        // the viewer is behind (the path is full): drop oldest frames promptly instead of building 1–3s of lag
                        bool dropped = false;
                        while (Q.Count >= 4 && Q.TryTake(out _)) { dropped = true; }
                        Q.Add(f);
                        if (dropped) onDrop?.Invoke();
                        GotFrame = true; First.Set();
                        signal?.Invoke();
                    }
                }
                catch { }
                finally { Ended = true; First.Set(); signal?.Invoke(); }
            }

            static bool ReadAll(Stream s, byte[] b, int n)
            {
                int got = 0;
                while (got < n) { int r = s.Read(b, got, n - got); if (r <= 0) return false; got += r; }
                return true;
            }

            public void Dispose()
            {
                // "q" on ffmpeg's input ends it cleanly (it lets go of the duplication); then kill
                try { P.StandardInput.Write("q"); P.StandardInput.Flush(); P.StandardInput.Close(); } catch { }
                try { if (!P.WaitForExit(800)) P.Kill(); } catch { }
                try { P.Dispose(); } catch { }
            }
        }

        // ffmpeg|encoder|scaled -> the chain that worked; or when nothing did, until when to not try again
        static readonly ConcurrentDictionary<string, int> works = new ConcurrentDictionary<string, int>();
        static readonly ConcurrentDictionary<string, DateTime> failed = new ConcurrentDictionary<string, DateTime>();

        public int W { get; }
        public int H { get; }
        public int Monitor { get; }
        public System.Drawing.Rectangle Bounds { get; }
        public string Via => chain.Label;
        readonly string ffmpeg, args;
        readonly Chain chain;
        readonly SemaphoreSlim sig = new SemaphoreSlim(0);
        readonly object swap = new object();
        Run cur, next;
        DateTime lastKey = DateTime.UtcNow;
        bool disposed;

        FfCapture(string ffmpeg, string args, Chain chain, Run run, int w, int h, int monitor, System.Drawing.Rectangle bounds)
        {
            this.ffmpeg = ffmpeg; this.args = args; this.chain = chain; cur = run; W = w; H = h; Monitor = monitor; Bounds = bounds;
        }

        void Signal() { try { sig.Release(); } catch { } }

        static bool IsHw(string e) => e.EndsWith("_nvenc") || e.EndsWith("_qsv") || e.EndsWith("_amf");

        static List<Chain> Chains(string encoder, string src, int w, int h, bool scaled)
        {
            var l = new List<Chain>();
            string gpuScale = $"scale_d3d11=width={w}:height={h}:format=nv12";
            string cpuScale = scaled ? $",scale={w}:{h}:flags=bilinear" : "";
            if (encoder.EndsWith("_qsv"))
            {
                l.Add(new Chain { Label = "graphics card (Quick Sync scaling)", Graph = $"{src},hwmap=derive_device=qsv,format=qsv,scale_qsv=w={w}:h={h}:format=nv12" });
                l.Add(new Chain { Label = "graphics card", Graph = $"{src},{gpuScale},hwmap=derive_device=qsv,format=qsv" });
                l.Add(new Chain { Label = "read back once", Graph = $"{src},hwdownload,format=bgra{cpuScale},format=nv12" });
            }
            else if (IsHw(encoder))
            {
                l.Add(new Chain { Label = "graphics card", Graph = $"{src},{gpuScale}" });
                if (encoder.EndsWith("_amf")) l.Add(new Chain { Label = "graphics card (AMF scaling)", Graph = $"{src},vpp_amf=w={w}:h={h}:format=nv12" });
                if (!scaled) l.Add(new Chain { Label = "graphics card (full size)", Graph = src });
                l.Add(new Chain { Label = "read back once", Graph = $"{src},hwdownload,format=bgra{cpuScale},format=nv12" });
            }
            else
            {
                // software encoder: scale on the card when it can (less to read back), else in ffmpeg
                l.Add(new Chain { Label = "scaled on the graphics card, encoded on the processor", Graph = $"{src},{gpuScale},hwdownload,format=nv12,format=yuv420p" });
                l.Add(new Chain { Label = "encoded on the processor", Graph = $"{src},hwdownload,format=bgra{cpuScale},format=yuv420p" });
            }
            return l;
        }

        static string Join(IEnumerable<string> a)
        {
            var parts = new List<string>();
            foreach (var x in a) parts.Add(x.IndexOfAny(new[] { ' ', '\t', '"' }) >= 0 || x == "" ? "\"" + x.Replace("\"", "\\\"") + "\"" : x);
            return string.Join(" ", parts);
        }

        static string Args(Chain c, int adapter, string encoder, IEnumerable<string> encArgs, int fps, int bitrate)
        {
            var a = new List<string> { "-hide_banner", "-loglevel", "error", "-nostats" };
            // ddagrab captures on the filter's device: the graphics card that shows the screen
            a.AddRange(new[] { "-init_hw_device", "d3d11va=dda:" + adapter, "-filter_hw_device", "dda" });
            a.AddRange(new[] { "-filter_complex", c.Graph + "[v]", "-map", "[v]", "-fps_mode", "passthrough", "-c:v", encoder });
            if (encArgs != null) a.AddRange(encArgs);
            // the encoder is told the rate ddagrab looks at (twice fps). libvpx and libaom go by each
            // frame's time; the others give each frame 1/rate of the bit rate, so they get it doubled
            int k = encoder.StartsWith("libvpx") || encoder.StartsWith("libaom") ? 1 : 2;
            var br = (bitrate * (long)k).ToString();
            a.AddRange(new[] { "-b:v", br, "-maxrate", br, "-bufsize", (Math.Max(bitrate / Math.Max(1, fps) * 2, 100000) * (long)k).ToString(),
                // a key frame every 10 seconds; the viewer asks for one sooner when it lost packets
                "-g", (fps * 10).ToString(), "-f", "ivf", "-flush_packets", "1", "-" });
            return Join(a);
        }

        /// <summary>
        /// Starts ffmpeg capturing <paramref name="bounds"/>; null (with the reason) when it cannot
        /// here. Blocks while the ways are tried (up to a few seconds the first time).
        /// </summary>
        public static FfCapture Start(string ffmpeg, string encoder, IEnumerable<string> encArgs, System.Drawing.Rectangle bounds, int monitor,
            int w, int h, int fps, int bitrate, bool drawMouse, out string why)
        {
            why = "";
            if (string.IsNullOrEmpty(ffmpeg) || !File.Exists(ffmpeg)) { why = "ffmpeg was not found"; return null; }
            if (!DxgiCapture.FindOutput(bounds, out int adapter, out int output, out why)) return null;
            bool scaled = w != bounds.Width || h != bounds.Height;
            string key = ffmpeg + "|" + encoder + "|" + scaled;
            if (failed.TryGetValue(key, out var until) && DateTime.UtcNow < until) { why = "ffmpeg screen capture did not work here a moment ago"; return null; }
            // after 1.0.3: sampling the screen at the very rate asked for missed frames (gaps of two
            // frames, so 45-55 a second when 60 were asked): ddagrab looks twice as often and
            // "select" lets at most fps a second through, whatever the screen's refresh rate
            string every = (1.0 / fps).ToString("0.000000", CultureInfo.InvariantCulture), early = (0.25 / fps).ToString("0.000000", CultureInfo.InvariantCulture);
            var src = $"ddagrab=output_idx={output}:framerate={fps * 2}:draw_mouse={(drawMouse ? 1 : 0)}:dup_frames=0," +
                $"select='if(gte(t,ld(0)-{early}),st(0,max(ld(0),t-{every})+{every})+1,0)'";
            var chains = Chains(encoder, src, w, h, scaled);
            int from = works.TryGetValue(key, out var k) && k < chains.Count ? k : 0;
            var errs = new List<string>();
            for (int i = from; i < chains.Count; i++)
            {
                var c = chains[i];
                var args = Args(c, adapter, encoder, encArgs, fps, bitrate);
                FfCapture fc = null;
                Run run = null;
                try
                {
                    fc = new FfCapture(ffmpeg, args, c, null, w, h, monitor, bounds);
                    run = new Run(ffmpeg, args, fc.Signal, fc.KeyFrame);
                    // the first picture comes at once (Desktop Duplication hands over the current screen)
                    run.First.Wait(i == from ? 6000 : 4000);
                    if (run.GotFrame)
                    {
                        fc.cur = run;
                        works[key] = i;
                        failed.TryRemove(key, out _);
                        return fc;
                    }
                    errs.Add(c.Label + ": " + (run.Err == "" ? (run.Ended ? "ffmpeg stopped" : "no picture in time") : Short(run.Err)));
                }
                catch (Exception e) { errs.Add(c.Label + ": " + e.Message); }
                try { run?.Dispose(); } catch { }
                if (from > 0 && i == from) { works.TryRemove(key, out _); }
            }
            failed[key] = DateTime.UtcNow.AddMinutes(5);
            why = errs.Count > 0 ? errs[errs.Count - 1] : "no way to capture";
            return null;
        }

        static string Short(string s) => s.Length > 160 ? s.Substring(0, 160) + "…" : s;

        /// <summary>The reason ffmpeg stopped, when it did.</summary>
        public string Error { get { var r = cur; return r == null ? "" : r.Err; } }
        /// <summary>True once ffmpeg stopped and no other is starting (the screen changed size, the desktop switched).</summary>
        public bool Ended { get { lock (swap) return cur.Ended && cur.Q.Count == 0 && next == null; } }

        /// <summary>A fresh key frame soon: a second ffmpeg starts and takes over at its first frame.</summary>
        public void KeyFrame()
        {
            lock (swap)
            {
                if (disposed || next != null || (DateTime.UtcNow - lastKey).TotalMilliseconds < 1200) return;
                lastKey = DateTime.UtcNow;
            }
            Task.Run(() =>
            {
                Run r = null;
                try { r = new Run(ffmpeg, args, Signal, KeyFrame); } catch { return; }
                lock (swap) { if (disposed || next != null) { r.Dispose(); return; } next = r; }
            });
        }

        /// <summary>Waits up to <paramref name="ms"/> for frames, then returns those that came, oldest first.</summary>
        public async Task<List<byte[]>> TakeAsync(int ms)
        {
            var outl = new List<byte[]>();
            Drain(outl);
            if (outl.Count == 0) { try { await sig.WaitAsync(ms); } catch { } Drain(outl); }
            return outl;
        }

        void Drain(List<byte[]> outl)
        {
            Run old = null;
            lock (swap)
            {
                if (next != null && (next.GotFrame || next.Ended))
                {
                    if (next.GotFrame) { old = cur; cur = next; }
                    else old = next; // it failed: keep the one that runs
                    next = null;
                }
            }
            if (old != null) Task.Run(() => old.Dispose()); // frames the old one still had are older than the new key frame
            while (cur.Q.TryTake(out var f)) outl.Add(f);
            while (sig.CurrentCount > 0 && sig.Wait(0)) { }
        }

        public void Dispose()
        {
            Run a, b;
            lock (swap) { disposed = true; a = cur; b = next; next = null; }
            try { a?.Dispose(); } catch { }
            try { b?.Dispose(); } catch { }
        }
    }
}
