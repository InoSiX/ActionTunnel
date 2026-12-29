using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Sockets;
using System.Threading;
using System.Threading.Tasks;

namespace ActionTunnel.Applet
{
    /// <summary>
    /// A guest of a Moonlight room: starts Moonlight for the room's page. The page comes from a
    /// link, so nothing of it reaches the command line as text: addresses are parsed as IPv4,
    /// the PIN is four digits and the rest are numbers within limits.
    /// </summary>
    internal sealed class MoonGuest : IDisposable
    {
        const int Port = 47989;
        readonly Action<string> say;
        Process pairing;
        bool playing;

        public MoonGuest(Action<string> say) { this.say = say; }

        internal static string Exe()
        {
            foreach (var root in new[] { Environment.GetEnvironmentVariable("ProgramW6432"), Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles) })
            {
                if (string.IsNullOrEmpty(root)) continue;
                var p = Path.Combine(root, "Moonlight Game Streaming", "Moonlight.exe");
                if (File.Exists(p)) return p;
            }
            return null;
        }

        public void Handle(string msg)
        {
            var p = msg.Split(':');
            switch (p.Length > 1 ? p[1] : "")
            {
                case "check":
                    say("moon:have:" + (Exe() != null ? "1" : "0"));
                    break;
                case "get":
                    try { Process.Start("https://github.com/moonlight-stream/moonlight-qt/releases/latest"); } catch { }
                    break;
                case "find":
                    if (p.Length == 3) Task.Run(() => Find(p[2]));
                    break;
                case "pair":
                    {
                        var args = p.Length == 4 ? PairArgs(p[2], p[3]) : null;
                        EndPairing();
                        pairing = args == null ? null : Start(args);
                        if (pairing == null) say("moon:fail");
                        break;
                    }
                case "paired":
                    // Moonlight keeps "Pairing completed" on screen until someone presses OK; it has
                    // saved the pairing a moment after it is done
                    Task.Run(() => { Thread.Sleep(1200); EndPairing(); say("moon:ready"); });
                    break;
                case "play":
                    {
                        var args = PlayArgs(p);
                        if (playing || args == null) break;
                        var run = Start(args);
                        if (run == null) { say("moon:fail"); break; }
                        playing = true;
                        Task.Run(() => { using (run) run.WaitForExit(); playing = false; say("moon:closed"); });
                        break;
                    }
            }
        }

        static string Address(string s)
        {
            return IPAddress.TryParse(s, out var ip) && ip.AddressFamily == AddressFamily.InterNetwork ? ip.ToString() : null;
        }

        internal static string PairArgs(string addr, string pin)
        {
            addr = Address(addr);
            return addr == null || pin.Length != 4 || !pin.All(c => c >= '0' && c <= '9') ? null : $"pair {addr} --pin {pin}";
        }

        /// <summary>
        /// moon:play:address:width:height:fps:kbps:even:stats. Least delay: each picture is shown the
        /// moment it is decoded (no V-sync, no frame pacing) unless even motion was asked for. The
        /// host plays too, so its own speakers stay on.
        /// </summary>
        internal static string PlayArgs(string[] p)
        {
            if (p.Length != 9) return null;
            var addr = Address(p[2]);
            var n = new int[6];
            for (int i = 0; i < 6; i++)
                if (!int.TryParse(p[i + 3], NumberStyles.None, CultureInfo.InvariantCulture, out n[i])) return null;
            if (addr == null || n[0] < 640 || n[0] > 7680 || n[1] < 360 || n[1] > 4320 || n[2] < 30 || n[2] > 240 || n[3] < 1000 || n[3] > 150000) return null;
            var even = n[4] == 1 ? "--vsync --frame-pacing" : "--no-vsync --no-frame-pacing";
            var stats = n[5] == 1 ? "--performance-overlay" : "--no-performance-overlay";
            return $"stream {addr} Desktop --resolution {n[0]}x{n[1]} --fps {n[2]} --bitrate {n[3]} --display-mode fullscreen {even} {stats} " +
                "--audio-config stereo --audio-on-host --multi-controller --no-game-optimization --no-quit-after";
        }

        static Process Start(string args)
        {
            var exe = Exe();
            if (exe == null) return null;
            try { return Process.Start(new ProcessStartInfo(exe, args) { UseShellExecute = false, WorkingDirectory = Path.GetDirectoryName(exe) }); }
            catch { return null; }
        }

        void EndPairing()
        {
            var p = Interlocked.Exchange(ref pairing, null);
            if (p == null) return;
            try { if (!p.HasExited) p.Kill(); } catch { }
            p.Dispose();
        }

        /// <summary>The address of the PC that answers fastest, one on the home network first.</summary>
        void Find(string list)
        {
            var ways = new List<(string addr, double ms, bool home)>();
            Task.WaitAll(list.Split(',').Take(8).Select(Address).Where(a => a != null).Distinct().Select(a => Task.Run(() =>
            {
                double best = -1;
                for (int i = 0; i < 3; i++)
                {
                    using (var c = new TcpClient())
                    {
                        var t = Stopwatch.StartNew();
                        try { if (!c.ConnectAsync(a, Port).Wait(1500)) break; } catch { break; }
                        var ms = t.Elapsed.TotalMilliseconds;
                        if (best < 0 || ms < best) best = ms;
                    }
                }
                if (best >= 0) lock (ways) ways.Add((a, best, Private(a) && best < 12));
            })).ToArray());
            var w = ways.OrderByDescending(x => x.home).ThenBy(x => x.ms).FirstOrDefault();
            say(w.addr == null ? "moon:path:" : $"moon:path:{w.addr}:{(int)w.ms}:{(w.home ? 1 : 0)}");
        }

        static bool Private(string a)
        {
            var b = IPAddress.Parse(a).GetAddressBytes();
            return b[0] == 10 || b[0] == 192 && b[1] == 168 || b[0] == 172 && b[1] >= 16 && b[1] < 32;
        }

        public void Dispose() { EndPairing(); }
    }
}
