using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// After 1.0.3: ffmpeg as the encoder only (AV1, VP9, VP8). NV12 pictures from our own
    /// capture go in on its standard input, frames come back as IVF. Neither side waits for
    /// the other: while the encoder is busy a newer picture replaces the waiting one (dropped
    /// before encoding, so the stream stays whole). A key frame is a second ffmpeg that takes
    /// over at its first frame.
    /// </summary>
    internal sealed class PipeEncoder : IDisposable
    {
        sealed class Run : IDisposable
        {
            public readonly Process P;
            public readonly ConcurrentQueue<Tuple<byte[], double>> Q = new ConcurrentQueue<Tuple<byte[], double>>();
            public volatile bool Ended, GotFrame;
            string err = "";
            public string Err => err.Trim();
            readonly object gate = new object();
            readonly Queue<double> sent = new Queue<double>(); // when each picture inside was captured
            byte[] pending; double pendingAt, lastWrite;
            bool closed;
            readonly Stopwatch clock;
            readonly Action signal;

            public Run(string ffmpeg, string args, Stopwatch clock, Action signal)
            {
                this.clock = clock; this.signal = signal;
                var psi = new ProcessStartInfo(ffmpeg, args)
                {
                    UseShellExecute = false, CreateNoWindow = true, RedirectStandardInput = true, RedirectStandardOutput = true, RedirectStandardError = true
                };
                P = Process.Start(psi) ?? throw new InvalidOperationException("ffmpeg did not start");
                P.ErrorDataReceived += (s, e) => { if (!string.IsNullOrEmpty(e.Data) && err.Length < 2000) err += e.Data + " "; };
                P.BeginErrorReadLine();
                var so = P.StandardOutput.BaseStream;
                var si = P.StandardInput.BaseStream;
                new Thread(() => Read(so)) { IsBackground = true, Name = "ffmpeg encode out" }.Start();
                new Thread(() => Write(si)) { IsBackground = true, Name = "ffmpeg encode in" }.Start();
            }

            public void Feed(byte[] pic, double capturedAt)
            {
                lock (gate) { pending = pic; pendingAt = capturedAt; Monitor.PulseAll(gate); }
            }

            public int Inside { get { lock (gate) return sent.Count; } }

            void Write(Stream s)
            {
                try
                {
                    while (true)
                    {
                        byte[] pic;
                        lock (gate)
                        {
                            // at most two inside the encoder, so a slow one adds no queue of lag (an encoder
                            // that holds pictures back still gets the next after a tenth of a second)
                            while (!closed && (pending == null || (sent.Count >= 2 && clock.Elapsed.TotalMilliseconds - lastWrite < 100))) Monitor.Wait(gate, 10);
                            if (closed) return;
                            pic = pending; pending = null;
                            sent.Enqueue(pendingAt);
                            while (sent.Count > 8) sent.Dequeue();
                            lastWrite = clock.Elapsed.TotalMilliseconds;
                        }
                        s.Write(pic, 0, pic.Length);
                        s.Flush();
                    }
                }
                catch { Ended = true; signal(); }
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
                        double ms = 0;
                        lock (gate) { if (sent.Count > 0) ms = clock.Elapsed.TotalMilliseconds - sent.Dequeue(); Monitor.PulseAll(gate); }
                        Q.Enqueue(Tuple.Create(f, ms));
                        GotFrame = true;
                        signal();
                    }
                }
                catch { }
                finally { Ended = true; signal(); }
            }

            static bool ReadAll(Stream s, byte[] b, int n)
            {
                int got = 0;
                while (got < n) { int r = s.Read(b, got, n - got); if (r <= 0) return false; got += r; }
                return true;
            }

            public void Dispose()
            {
                lock (gate) { closed = true; Monitor.PulseAll(gate); }
                try { P.StandardInput.Close(); } catch { }
                try { if (!P.WaitForExit(800)) P.Kill(); } catch { }
                try { P.Dispose(); } catch { }
            }
        }

        readonly string ffmpeg, args;
        readonly Stopwatch clock;
        readonly SemaphoreSlim sig = new SemaphoreSlim(0);
        Run cur, next;
        byte[] last;
        int nudges;
        readonly object swap = new object(); // KeyFrame comes from the input thread
        DateTime lastKey = DateTime.UtcNow;

        public int[] ProcessIds => new[] { cur, next }.Where(r => r != null).Select(r => { try { return r.P.Id; } catch { return 0; } }).Where(i => i != 0).ToArray();
        public string Error => cur.Err;
        public bool Ended => cur.Ended && cur.Q.IsEmpty && next == null;

        public PipeEncoder(string ffmpeg, string encoder, IEnumerable<string> encArgs, int w, int h, int fps, int bitrate, Stopwatch clock)
        {
            bool hw = encoder.EndsWith("_nvenc") || encoder.EndsWith("_qsv") || encoder.EndsWith("_amf");
            var a = new List<string> { "-hide_banner", "-loglevel", "error", "-nostats", "-fflags", "nobuffer",
                "-f", "rawvideo", "-pix_fmt", "nv12", "-video_size", w + "x" + h, "-framerate", fps.ToString(), "-i", "-",
                "-fps_mode", "passthrough", "-pix_fmt", hw ? "nv12" : "yuv420p", "-c:v", encoder };
            if (encArgs != null) a.AddRange(encArgs);
            a.AddRange(new[] { "-b:v", bitrate.ToString(), "-maxrate", bitrate.ToString(), "-bufsize", Math.Max(bitrate / Math.Max(1, fps) * 2, 100000).ToString(),
                "-g", (fps * 10).ToString(), "-f", "ivf", "-flush_packets", "1", "-" });
            args = string.Join(" ", a.Select(x => x.IndexOf(' ') >= 0 ? "\"" + x + "\"" : x));
            this.ffmpeg = ffmpeg; this.clock = clock;
            cur = new Run(ffmpeg, args, clock, Signal);
        }

        void Signal() { try { sig.Release(); } catch { } }

        public void Feed(byte[] pic, double capturedAt)
        {
            lock (swap)
            {
                last = pic; nudges = 0;
                cur.Feed(pic, capturedAt);
                next?.Feed(pic, capturedAt);
            }
        }

        /// <summary>On a still screen, pushes out a picture the encoder still holds.</summary>
        public void Nudge() { lock (swap) if (last != null && cur.Inside > 0 && nudges < 8) { nudges++; cur.Feed(last, clock.Elapsed.TotalMilliseconds); } }

        public void KeyFrame()
        {
            lock (swap)
            {
                if (next != null || (DateTime.UtcNow - lastKey).TotalMilliseconds < 1200) return;
                lastKey = DateTime.UtcNow;
                try { next = new Run(ffmpeg, args, clock, Signal); } catch { return; }
                if (last != null) next.Feed(last, clock.Elapsed.TotalMilliseconds);
            }
        }

        /// <summary>Encoded frames, oldest first, each with the milliseconds since its capture.</summary>
        public async Task<List<Tuple<byte[], double>>> TakeAsync(int ms)
        {
            var list = new List<Tuple<byte[], double>>();
            Drain(list);
            if (list.Count == 0 && ms > 0) { try { await sig.WaitAsync(ms); } catch { } Drain(list); }
            return list;
        }

        void Drain(List<Tuple<byte[], double>> list)
        {
            lock (swap) Swap(list);
        }

        void Swap(List<Tuple<byte[], double>> list)
        {
            if (next != null && (next.GotFrame || next.Ended))
            {
                Run old = next.GotFrame ? cur : next;
                if (next.GotFrame) cur = next;
                next = null;
                Task.Run(() => old.Dispose());
            }
            else if (next != null && last != null && next.Inside > 0) next.Feed(last, clock.Elapsed.TotalMilliseconds);
            while (cur.Q.TryDequeue(out var f)) list.Add(f);
            while (sig.CurrentCount > 0 && sig.Wait(0)) { }
        }

        public void Dispose()
        {
            Run a, b;
            lock (swap) { a = cur; b = next; next = null; }
            try { a?.Dispose(); } catch { }
            try { b?.Dispose(); } catch { }
        }
    }
}
