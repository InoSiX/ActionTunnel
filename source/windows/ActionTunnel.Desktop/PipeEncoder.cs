using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.IO.Pipes;
using System.Security.AccessControl;
using System.Security.Principal;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// After 1.0.3: ffmpeg as the encoder only, for the processor encoders (libvpx, SVT-AV1,
    /// libaom). NV12 pictures from our own capture go in on a named pipe, frames come back as IVF. Neither side waits for
    /// the other: while the encoder is busy a newer picture replaces the waiting one (dropped
    /// before encoding, so the stream stays whole). A key frame is a second ffmpeg that takes
    /// over at its first frame.
    /// </summary>
    internal sealed class PipeEncoder : IDisposable
    {
        sealed class Run : IDisposable
        {
            public readonly Process P;
            readonly NamedPipeServerStream input;
            public readonly ConcurrentQueue<byte[]> Q = new ConcurrentQueue<byte[]>();
            public volatile bool Ended, GotFrame;
            string err = "";
            public string Err => err.Trim();
            readonly object gate = new object();
            int inside; // pictures the encoder has and has not answered
            byte[] pending; double lastWrite;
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
                var name = "at-enc-" + Guid.NewGuid().ToString("N");
                var only = new PipeSecurity();
                only.AddAccessRule(new PipeAccessRule(WindowsIdentity.GetCurrent().User, PipeAccessRights.FullControl, AccessControlType.Allow));
                // a buffer that holds whole pictures (the standard input pipe holds 4 KB)
                var pipeIn = new NamedPipeServerStream(name, PipeDirection.Out, 1, PipeTransmissionMode.Byte, PipeOptions.Asynchronous, 0, 8 << 20, only);
                psi.RedirectStandardInput = false;
                psi.Arguments = args.Replace("-i -", "-i \\\\.\\pipe\\" + name);
                input = pipeIn;
                P = Process.Start(psi) ?? throw new InvalidOperationException("ffmpeg did not start");
                P.ErrorDataReceived += (s, e) => { if (!string.IsNullOrEmpty(e.Data) && err.Length < 2000) err += e.Data + " "; };
                P.BeginErrorReadLine();
                var so = P.StandardOutput.BaseStream;
                new Thread(() => Read(so)) { IsBackground = true, Name = "ffmpeg encode out" }.Start();
                new Thread(() => { if (Connect(pipeIn)) Write(pipeIn); else { Ended = true; signal(); } }) { IsBackground = true, Name = "ffmpeg encode in" }.Start();
            }

            bool Connect(NamedPipeServerStream s)
            {
                try
                {
                    var ar = s.BeginWaitForConnection(null, null);
                    while (!ar.AsyncWaitHandle.WaitOne(100)) if (closed || P.HasExited) return false;
                    s.EndWaitForConnection(ar);
                    return true;
                }
                catch { return false; }
            }

            public void Feed(byte[] pic)
            {
                lock (gate) { pending = pic; Monitor.PulseAll(gate); }
            }

            public int Inside { get { lock (gate) return inside; } }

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
                            while (!closed && (pending == null || (inside >= 2 && clock.Elapsed.TotalMilliseconds - lastWrite < 100))) Monitor.Wait(gate, 10);
                            if (closed) return;
                            pic = pending; pending = null;
                            inside = Math.Min(inside + 1, 8);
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
                        lock (gate) { if (inside > 0) inside--; Monitor.PulseAll(gate); }
                        Q.Enqueue(f);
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
                try { input.Dispose(); } catch { }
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

        public string Error => cur.Err;
        public bool Ended => cur.Ended && cur.Q.IsEmpty && next == null;

        public PipeEncoder(string ffmpeg, string encoder, IEnumerable<string> encArgs, int w, int h, int fps, int bitrate, Stopwatch clock)
        {
            bool hw = encoder.EndsWith("_nvenc") || encoder.EndsWith("_qsv") || encoder.EndsWith("_amf");
            var a = new List<string> { "-hide_banner", "-loglevel", "error", "-nostats", "-fflags", "nobuffer",
                "-f", "rawvideo", "-pix_fmt", "nv12", "-video_size", w + "x" + h, "-framerate", fps.ToString(), "-i", "-",
                "-fps_mode", "passthrough", "-pix_fmt", hw ? "nv12" : "yuv420p", "-c:v", encoder };
            if (encArgs != null) a.AddRange(encArgs);
            a.AddRange(FfCapture.Lighter(encoder, w, h, fps));
            a.AddRange(new[] { "-b:v", bitrate.ToString(), "-maxrate", bitrate.ToString(), "-bufsize", Math.Max(bitrate / Math.Max(1, fps) * 2, 100000).ToString(),
                "-g", (fps * 10).ToString(), "-f", "ivf", "-flush_packets", "1", "-" });
            args = string.Join(" ", a.Select(x => x.IndexOf(' ') >= 0 ? "\"" + x + "\"" : x));
            this.ffmpeg = ffmpeg; this.clock = clock;
            cur = new Run(ffmpeg, args, clock, Signal);
        }

        void Signal() { try { sig.Release(); } catch { } }

        public void Feed(byte[] pic)
        {
            lock (swap)
            {
                last = pic; nudges = 0;
                cur.Feed(pic);
                next?.Feed(pic);
            }
        }

        /// <summary>On a still screen, pushes out a picture the encoder still holds.</summary>
        public void Nudge() { lock (swap) if (last != null && cur.Inside > 0 && nudges < 8) { nudges++; cur.Feed(last); } }

        public void KeyFrame()
        {
            lock (swap)
            {
                if (next != null || (DateTime.UtcNow - lastKey).TotalMilliseconds < 1200) return;
                lastKey = DateTime.UtcNow;
                try { next = new Run(ffmpeg, args, clock, Signal); } catch { return; }
                if (last != null) next.Feed(last);
            }
        }

        /// <summary>Encoded frames, oldest first.</summary>
        public async Task<List<byte[]>> TakeAsync(int ms)
        {
            var list = new List<byte[]>();
            Drain(list);
            if (list.Count == 0 && ms > 0) { try { await sig.WaitAsync(ms); } catch { } Drain(list); }
            return list;
        }

        void Drain(List<byte[]> list)
        {
            lock (swap) Swap(list);
        }

        void Swap(List<byte[]> list)
        {
            if (next != null && (next.GotFrame || next.Ended))
            {
                Run old = next.GotFrame ? cur : next;
                if (next.GotFrame) cur = next;
                next = null;
                Task.Run(() => old.Dispose());
            }
            else if (next != null && last != null && next.Inside > 0) next.Feed(last);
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
