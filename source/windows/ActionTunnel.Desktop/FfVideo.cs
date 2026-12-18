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
    /// AV1, VP9, VP8 or hardware H.264 for the remote screen (0.9.3+), encoded by ffmpeg on this PC.
    /// Pictures go into ffmpeg as raw NV12 (hardware) or I420 (software) — 62.5% smaller than BGRA
    /// — on its standard input; frames come back asynchronously in an IVF stream (AV1/VP9/VP8) or
    /// Annex B stream (H.264) on its standard output and are forwarded via <see cref="OnFrame"/>.
    /// Backpressure drops new frames when the encoder already has 2 in flight so latency stays flat.
    /// Any failure makes the caller fall back to Windows H.264 or JPEG pictures.
    /// </summary>
    internal sealed class FfVideoEncoder : IVideoEncoder
    {
        public int W { get; }
        public int H { get; }
        public event Action<byte[]> OnFrame;
        readonly Process proc;
        readonly Stream stdin;
        readonly Thread reader;
        readonly bool hw, annexB;
        int pending; // pictures in, frames not out yet
        string err = "";
        volatile bool ended;
        byte[] raw;

        public FfVideoEncoder(string ffmpeg, string encoder, IEnumerable<string> encArgs, int width, int height, int fps, int bitrate)
        {
            W = width & ~1; H = height & ~1;
            if (string.IsNullOrEmpty(ffmpeg) || !File.Exists(ffmpeg)) throw new InvalidOperationException("ffmpeg was not found");
            hw = encoder.EndsWith("_nvenc") || encoder.EndsWith("_qsv") || encoder.EndsWith("_amf");
            annexB = encoder.StartsWith("h264_") || encoder == "libx264";
            string pix = hw ? "nv12" : "yuv420p";
            var a = new List<string> { "-hide_banner", "-loglevel", "error", "-fflags", "nobuffer", "-flags", "low_delay",
                "-f", "rawvideo", "-pix_fmt", pix, "-video_size", W + "x" + H, "-framerate", fps.ToString(), "-i", "-",
                "-c:v", encoder };
            if (encArgs != null) a.AddRange(encArgs);
            // 1s GOP for fast recovery from packet loss without requiring an encoder restart on PLI
            int gop = Math.Max(15, fps);
            a.AddRange(new[] { "-b:v", bitrate.ToString(), "-maxrate", bitrate.ToString(), "-bufsize", Math.Max(bitrate / Math.Max(1, fps) * 2, 100000).ToString(),
                "-g", gop.ToString(), "-f", annexB ? "h264" : "ivf", "-flush_packets", "1", "-" });
            var psi = new ProcessStartInfo(ffmpeg, Join(a))
            {
                UseShellExecute = false, CreateNoWindow = true, RedirectStandardInput = true, RedirectStandardOutput = true, RedirectStandardError = true
            };
            proc = Process.Start(psi) ?? throw new InvalidOperationException("ffmpeg did not start");
            stdin = proc.StandardInput.BaseStream;
            proc.ErrorDataReceived += (s, e) => { if (!string.IsNullOrEmpty(e.Data) && err.Length < 2000) err += e.Data + " "; };
            proc.BeginErrorReadLine();
            var stdout = proc.StandardOutput.BaseStream;
            reader = new Thread(() => { if (annexB) ReadAnnexB(stdout); else ReadIvf(stdout); }) { IsBackground = true, Name = "ffmpeg video out" };
            reader.Start();
        }

        static string Join(IEnumerable<string> args)
        {
            var parts = new List<string>();
            foreach (var x in args) parts.Add(x.IndexOfAny(new[] { ' ', '\t', '"' }) >= 0 || x == "" ? "\"" + x.Replace("\"", "\\\"") + "\"" : x);
            return string.Join(" ", parts);
        }

        void Emit(byte[] f)
        {
            int p = Interlocked.Decrement(ref pending);
            if (p < 0) Interlocked.Exchange(ref pending, 0);
            try { OnFrame?.Invoke(f); } catch { }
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
                    Emit(f);
                }
            }
            catch { }
            finally { ended = true; }
        }

        // Splits ffmpeg's raw Annex B H.264 stream into access-unit frames on start codes.
        void ReadAnnexB(Stream s)
        {
            try
            {
                var buf = new byte[64 << 10];
                var cur = new MemoryStream(128 << 10);
                bool hasVcl = false;
                byte[] carry = new byte[0];
                while (true)
                {
                    int n = s.Read(buf, 0, buf.Length);
                    if (n <= 0) break;
                    byte[] data;
                    if (carry.Length > 0)
                    {
                        data = new byte[carry.Length + n];
                        Buffer.BlockCopy(carry, 0, data, 0, carry.Length);
                        Buffer.BlockCopy(buf, 0, data, carry.Length, n);
                        carry = new byte[0];
                    }
                    else data = buf;
                    int len = carry.Length == 0 && ReferenceEquals(data, buf) ? n : data.Length;
                    int start = 0, i = 0;
                    while (i + 4 < len)
                    {
                        int scLen = 0;
                        if (data[i] == 0 && data[i + 1] == 0)
                        {
                            if (data[i + 2] == 1) scLen = 3;
                            else if (data[i + 2] == 0 && data[i + 3] == 1) scLen = 4;
                        }
                        if (scLen == 0) { i++; continue; }
                        int nalHdr = i + scLen;
                        if (nalHdr + 1 >= len) break; // need next byte too
                        int nalType = data[nalHdr] & 0x1F;
                        bool isNewFrame = (nalType == 9 || nalType == 7) || ((nalType == 1 || nalType == 5) && (data[nalHdr + 1] & 0x80) != 0);
                        if (i > start)
                        {
                            cur.Write(data, start, i - start);
                            start = i;
                        }
                        if (hasVcl && isNewFrame)
                        {
                            Emit(cur.ToArray());
                            cur.SetLength(0);
                            hasVcl = false;
                        }
                        if (nalType == 1 || nalType == 5) hasVcl = true;
                        i = nalHdr + 1;
                    }
                    // keep trailing bytes that might be a split start code (unless the pipe flushed a complete frame)
                    if (hasVcl && n < buf.Length)
                    {
                        if (start < len) cur.Write(data, start, len - start);
                        Emit(cur.ToArray());
                        cur.SetLength(0);
                        hasVcl = false;
                        continue;
                    }
                    int tailKeep = Math.Min(6, len - start);
                    int flushEnd = len - tailKeep;
                    if (flushEnd > start)
                    {
                        cur.Write(data, start, flushEnd - start);
                        start = flushEnd;
                    }
                    if (start < len)
                    {
                        carry = new byte[len - start];
                        Buffer.BlockCopy(data, start, carry, 0, carry.Length);
                    }
                }
                if (carry.Length > 0) cur.Write(carry, 0, carry.Length);
                if (cur.Length > 0 && hasVcl) Emit(cur.ToArray());
            }
            catch { }
            finally { ended = true; }
        }

        static bool ReadAll(Stream s, byte[] b, int n)
        {
            int got = 0;
            while (got < n) { int r = s.Read(b, got, n - got); if (r <= 0) return false; got += r; }
            return true;
        }

        public void KeyFrame() { } // 1s GOP (-g fps) recovers rapidly without stalling the pipe

        public unsafe List<byte[]> Encode(Bitmap bmp)
        {
            if (ended) throw new InvalidOperationException("ffmpeg stopped: " + (err.Trim() == "" ? "no reason given" : err.Trim()));
            // Backpressure: keep at most 2 frames in flight so latency never queues up
            if (Volatile.Read(ref pending) >= 2) return null;
            int size = W * H * 3 / 2;
            if (raw == null || raw.Length != size) raw = new byte[size];
            if (hw)
            {
                fixed (byte* p = raw) H264Encoder.ToNV12(bmp, (IntPtr)p, W, H);
            }
            else
            {
                H264Encoder.ToI420(bmp, raw, W, H);
            }
            Interlocked.Increment(ref pending);
            stdin.Write(raw, 0, size);
            stdin.Flush();
            return null; // emitted asynchronously via OnFrame
        }

        public void Dispose()
        {
            try { stdin.Close(); } catch { }
            try { if (!proc.WaitForExit(1500)) proc.Kill(); } catch { }
            try { proc.Dispose(); } catch { }
        }
    }
}
