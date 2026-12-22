using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// After 1.0.3: what a remote screen session costs and how fast it answers: processor time
    /// and memory of this program and its ffmpeg, capture-to-encoded time per frame, and the
    /// time from a click or key to the next frame sent. Shown in the viewer's status tip and
    /// appended to %ProgramData%\ActionTunnel\rtc-perf.log.
    /// </summary>
    internal sealed class RtcMeter
    {
        static readonly string Dir = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.CommonApplicationData), "ActionTunnel");
        /// <summary>For comparing: this file makes AV1/VP9/VP8 use ffmpeg's own screen capture, as in 1.0.2-1.0.3.</summary>
        public static bool OldCapture => File.Exists(Path.Combine(Dir, "rtc-old-capture.txt"));

        readonly Stopwatch clock = Stopwatch.StartNew();
        readonly Dictionary<int, double> cpuAt = new Dictionary<int, double>();
        readonly List<double> frameMs = new List<double>(), cmdMs = new List<double>();
        double reportedAt, commandAt = -1;

        public void Command() { if (commandAt < 0 || clock.Elapsed.TotalMilliseconds - commandAt > 2000) commandAt = clock.Elapsed.TotalMilliseconds; }

        public void FrameSent(double captureMs = -1)
        {
            if (captureMs >= 0) frameMs.Add(captureMs);
            var c = commandAt;
            if (c >= 0) { var d = clock.Elapsed.TotalMilliseconds - c; if (d < 2000) cmdMs.Add(d); commandAt = -1; }
        }

        static string Ms(List<double> l) => l.Count == 0 ? "-" : Math.Round(l.OrderBy(x => x).ElementAt(l.Count / 2)) + "/" + Math.Round(l.Max()) + " ms (" + l.Count + ")";

        public string Report(string what, double sent, int[] children)
        {
            double now = clock.Elapsed.TotalMilliseconds, span = now - reportedAt;
            reportedAt = now;
            double cpu = 0; long mem = 0;
            foreach (var id in new[] { Process.GetCurrentProcess().Id }.Concat(children))
            {
                try
                {
                    using (var p = Process.GetProcessById(id))
                    {
                        double t = p.TotalProcessorTime.TotalMilliseconds;
                        if (cpuAt.TryGetValue(id, out var before)) cpu += t - before;
                        cpuAt[id] = t;
                        mem += p.WorkingSet64;
                    }
                }
                catch { }
            }
            var s = "cpu " + Math.Round(cpu / Math.Max(1, span) * 100 / Environment.ProcessorCount) + "% · mem " + (mem >> 20) + " MB · frame " + Ms(frameMs) + " · command " + Ms(cmdMs);
            frameMs.Clear(); cmdMs.Clear();
            try { File.AppendAllText(Path.Combine(Dir, "rtc-perf.log"), DateTime.Now.ToString("HH:mm:ss") + " " + what + " sent " + sent + " · " + s + Environment.NewLine); } catch { }
            return s;
        }
    }
}
