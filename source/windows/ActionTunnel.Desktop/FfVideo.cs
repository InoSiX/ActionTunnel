using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Imaging;
using System.IO;
using System.Runtime.InteropServices;
using System.Threading;

namespace ActionTunnel.Desktop
{
    /// <summary>A remote-screen video encoder: H.264 from Windows, or AV1/VP9/VP8 through ffmpeg (0.9.3).</summary>
    internal interface IVideoEncoder : IDisposable
    {
        int W { get; }
        int H { get; }
        /// <summary>Encodes one picture; returns the frames that came out (one sample each).</summary>
        List<byte[]> Encode(Bitmap bmp);
        void KeyFrame();
    }

    /// <summary>
    /// AV1, VP9 or VP8 for the remote screen (0.9.3), encoded by ffmpeg on this PC. Pictures go
    /// into ffmpeg as raw BGRA on its standard input; frames come back in an IVF stream on its
    /// standard output (a 32-byte header, then a 12-byte header before each frame). The service
    /// picked an encoder that works here (the graphics card's first) and passes its options.
    /// Any failure makes the caller fall back to JPEG pictures.
    /// </summary>
    internal sealed class FfVideoEncoder : IVideoEncoder
    {
        public int W { get; }
        public int H { get; }
        readonly Process proc;
        readonly Stream stdin;
        readonly BlockingCollection<byte[]> outq = new BlockingCollection<byte[]>(64);
        readonly Thread reader;
        int pending; // pictures in, frames not out yet
        string err = "";
        volatile bool ended;
        byte[] raw;

        public FfVideoEncoder(string ffmpeg, string encoder, IEnumerable<string> encArgs, int width, int height, int fps, int bitrate)
        {
            W = width & ~1; H = height & ~1;
            if (string.IsNullOrEmpty(ffmpeg) || !File.Exists(ffmpeg)) throw new InvalidOperationException("ffmpeg was not found");
            bool hw = encoder.EndsWith("_nvenc") || encoder.EndsWith("_qsv") || encoder.EndsWith("_amf");
            var a = new List<string> { "-hide_banner", "-loglevel", "error", "-fflags", "nobuffer", "-flags", "low_delay",
                "-f", "rawvideo", "-pix_fmt", "bgra", "-video_size", W + "x" + H, "-framerate", fps.ToString(), "-i", "-",
                "-pix_fmt", hw ? "nv12" : "yuv420p", "-c:v", encoder };
            if (encArgs != null) a.AddRange(encArgs);
            a.AddRange(new[] { "-b:v", bitrate.ToString(), "-maxrate", bitrate.ToString(), "-bufsize", Math.Max(bitrate / Math.Max(1, fps) * 2, 100000).ToString(),
                "-g", (fps * 2).ToString(), "-f", "ivf", "-flush_packets", "1", "-" });
            var psi = new ProcessStartInfo(ffmpeg, Join(a))
            {
                UseShellExecute = false, CreateNoWindow = true, RedirectStandardInput = true, RedirectStandardOutput = true, RedirectStandardError = true
            };
            proc = Process.Start(psi) ?? throw new InvalidOperationException("ffmpeg did not start");
            stdin = proc.StandardInput.BaseStream;
            proc.ErrorDataReceived += (s, e) => { if (!string.IsNullOrEmpty(e.Data) && err.Length < 2000) err += e.Data + " "; };
            proc.BeginErrorReadLine();
            var stdout = proc.StandardOutput.BaseStream;
            reader = new Thread(() => ReadIvf(stdout)) { IsBackground = true, Name = "ffmpeg video out" };
            reader.Start();
        }

        static string Join(IEnumerable<string> args)
        {
            var parts = new List<string>();
            foreach (var x in args) parts.Add(x.IndexOfAny(new[] { ' ', '\t', '"' }) >= 0 || x == "" ? "\"" + x.Replace("\"", "\\\"") + "\"" : x);
            return string.Join(" ", parts);
        }

        void ReadIvf(Stream s)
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
                    Interlocked.Decrement(ref pending);
                    outq.Add(f);
                }
            }
            catch { }
            finally { ended = true; try { outq.CompleteAdding(); } catch { } }
        }

        static bool ReadAll(Stream s, byte[] b, int n)
        {
            int got = 0;
            while (got < n) { int r = s.Read(b, got, n - got); if (r <= 0) return false; got += r; }
            return true;
        }

        public void KeyFrame() { } // a key frame comes every 2 seconds (-g)

        public List<byte[]> Encode(Bitmap bmp)
        {
            if (ended) throw new InvalidOperationException("ffmpeg stopped: " + (err.Trim() == "" ? "no reason given" : err.Trim()));
            int rowBytes = W * 4, size = rowBytes * H;
            if (raw == null || raw.Length != size) raw = new byte[size];
            var bd = bmp.LockBits(new Rectangle(0, 0, W, H), ImageLockMode.ReadOnly, PixelFormat.Format32bppArgb);
            try
            {
                for (int y = 0; y < H; y++) Marshal.Copy(bd.Scan0 + y * bd.Stride, raw, y * rowBytes, rowBytes);
            }
            finally { bmp.UnlockBits(bd); }
            Interlocked.Increment(ref pending);
            stdin.Write(raw, 0, size);
            stdin.Flush();
            var outl = new List<byte[]>();
            // the frame of this picture comes out at once from a low-delay encoder: wait for it a little
            var until = DateTime.UtcNow.AddMilliseconds(250);
            while (true)
            {
                while (outq.TryTake(out var f)) outl.Add(f);
                if (Volatile.Read(ref pending) <= 0 || ended || DateTime.UtcNow >= until) break;
                if (outq.TryTake(out var g, 15)) outl.Add(g);
            }
            if (ended && outl.Count == 0) throw new InvalidOperationException("ffmpeg stopped: " + (err.Trim() == "" ? "no reason given" : err.Trim()));
            return outl;
        }

        public void Dispose()
        {
            try { stdin.Close(); } catch { }
            try { if (!proc.WaitForExit(1500)) proc.Kill(); } catch { }
            try { proc.Dispose(); } catch { }
        }
    }
}
