using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Sockets;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using Microsoft.Win32;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// 0.8.2: Microsoft's HEVC Video Extensions. The app's browser (WebView2, which is Edge) plays
    /// HEVC (H.265) video only through them; the page asks whether they are installed and opens
    /// the Microsoft Store when they are not.
    /// </summary>
    internal static class Hevc
    {
        /// <summary>"HEVC Video Extensions from Device Manufacturer" (free) and the paid "HEVC Video Extensions": the same package.</summary>
        const string Free = "9N4WGH0Z6VHQ", Paid = "9NMZLZ57R3T7";

        public static bool Installed()
        {
            // packages installed for this user (and provisioned for everyone) are listed here
            foreach (var root in new[] { Registry.CurrentUser, Registry.LocalMachine })
            {
                try
                {
                    using (var k = root.OpenSubKey(@"Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages"))
                        if (k != null && k.GetSubKeyNames().Any(n => n.StartsWith("Microsoft.HEVCVideoExtension", StringComparison.OrdinalIgnoreCase))) return true;
                }
                catch { }
            }
            return false;
        }

        public static void OpenStore(bool paid)
        {
            var id = paid ? Paid : Free;
            try { Process.Start(new ProcessStartInfo("ms-windows-store://pdp/?ProductId=" + id) { UseShellExecute = true }); }
            catch { try { Process.Start(new ProcessStartInfo("https://apps.microsoft.com/detail/" + id.ToLowerInvariant()) { UseShellExecute = true }); } catch { } }
        }
    }

    /// <summary>
    /// 0.8.2: a video or music file from Files opened in a player on this PC (VLC, MPC-HC…).
    /// The player gets a one-time address on 127.0.0.1; each request (with its Range, so seeking
    /// works) is passed to this PC's Action Tunnel with the window's own sign-in.
    /// </summary>
    internal static class LocalPlayer
    {
        sealed class Route
        {
            public readonly string Loc, Session;
            public long LastUsedTicks;
            public Route(string loc, string session) { Loc = loc; Session = session; LastUsedTicks = DateTime.UtcNow.Ticks; }
        }

        static readonly object gate = new object();
        static TcpListener listener;
        static Timer pruneTimer;
        static readonly ConcurrentDictionary<string, Route> routes = new ConcurrentDictionary<string, Route>();
        static readonly TimeSpan RouteIdleTimeout = TimeSpan.FromHours(6);
        static readonly HashSet<string> picked = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        static bool pickedLoaded;

        static string NormalizeExe(string path)
        {
            try
            {
                if (string.IsNullOrWhiteSpace(path)) return null;
                var full = Path.GetFullPath(path.Trim());
                return full.EndsWith(".exe", StringComparison.OrdinalIgnoreCase) ? full : null;
            }
            catch { return null; }
        }

        static void LoadPickedLocked()
        {
            if (pickedLoaded) return;
            pickedLoaded = true;
            foreach (var line in WinStore.Get("app", "pickedPlayers").Split(new[] { '\n' }, StringSplitOptions.RemoveEmptyEntries))
            {
                var norm = NormalizeExe(line);
                if (norm != null) picked.Add(norm);
            }
        }

        /// <summary>Records an executable chosen in the app's own file picker.</summary>
        public static void AllowPicked(string exe)
        {
            var norm = NormalizeExe(exe);
            if (norm == null || !File.Exists(norm)) return;
            lock (gate)
            {
                LoadPickedLocked();
                if (picked.Add(norm))
                    WinStore.Set("app", "pickedPlayers", string.Join("\n", picked));
            }
        }

        static string ResolveAllowedExe(string exe)
        {
            var norm = NormalizeExe(exe);
            if (norm == null || !File.Exists(norm)) return null;
            foreach (var p in Players())
            {
                var known = NormalizeExe(p.Value);
                if (known != null && string.Equals(known, norm, StringComparison.OrdinalIgnoreCase))
                    return known;
            }
            lock (gate)
            {
                LoadPickedLocked();
                if (picked.Contains(norm)) return norm;
            }
            return null;
        }

        static void PruneExpired()
        {
            var cutoff = DateTime.UtcNow.Ticks - RouteIdleTimeout.Ticks;
            foreach (var kv in routes)
                if (Interlocked.Read(ref kv.Value.LastUsedTicks) < cutoff)
                    routes.TryRemove(kv.Key, out _);
        }

        static void RemoveSession(string session)
        {
            foreach (var kv in routes)
                if (kv.Value.Session == session)
                    routes.TryRemove(kv.Key, out _);
        }

        public static void ClearRoutes() => routes.Clear();

        public static void Stop()
        {
            routes.Clear();
            lock (gate)
            {
                try { pruneTimer?.Dispose(); } catch { }
                pruneTimer = null;
                try { listener?.Stop(); } catch { }
                listener = null;
            }
        }

        /// <summary>Video players found on this PC: (name, program).</summary>
        public static List<KeyValuePair<string, string>> Players()
        {
            var known = new[] {
                ("VLC media player", "vlc.exe"), ("MPC-HC", "mpc-hc64.exe"), ("MPC-HC", "mpc-hc.exe"), ("MPC-BE", "mpc-be64.exe"), ("MPC-BE", "mpc-be.exe"),
                ("PotPlayer", "PotPlayerMini64.exe"), ("PotPlayer", "PotPlayerMini.exe"), ("mpv", "mpv.exe"), ("Windows Media Player (legacy)", "wmplayer.exe") };
            var out1 = new List<KeyValuePair<string, string>>();
            foreach (var (name, exe) in known)
            {
                var p = AppPath(exe);
                if (p == null && exe == "vlc.exe") p = Vlc();
                if (p != null && File.Exists(p) && !out1.Any(x => x.Key == name)) out1.Add(new KeyValuePair<string, string>(name, p));
            }
            return out1;
        }

        static string AppPath(string exe)
        {
            foreach (var root in new[] { Registry.CurrentUser, Registry.LocalMachine })
            {
                try
                {
                    using (var k = root.OpenSubKey(@"SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\" + exe))
                        if (k?.GetValue("") is string s && s.Trim('"').Length > 0) return Environment.ExpandEnvironmentVariables(s.Trim('"'));
                }
                catch { }
            }
            return null;
        }

        static string Vlc()
        {
            foreach (var key in new[] { @"SOFTWARE\VideoLAN\VLC", @"SOFTWARE\WOW6432Node\VideoLAN\VLC" })
            {
                try { using (var k = Registry.LocalMachine.OpenSubKey(key)) if (k?.GetValue("") is string s && s.Length > 0) return s; } catch { }
            }
            var pf = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "VideoLAN", "VLC", "vlc.exe");
            return File.Exists(pf) ? pf : null;
        }

        /// <summary>Starts the player with the file's local address. Returns an error to show, or "".</summary>
        public static string Open(string exe, string loc, string name, string session)
        {
            var allowed = ResolveAllowedExe(exe);
            if (allowed == null) return "That program is not an allowed player. Choose it with Browse first.";
            if (string.IsNullOrEmpty(session)) return "Not signed in in this window.";
            try
            {
                TcpListener l;
                lock (gate)
                {
                    if (listener == null)
                    {
                        l = new TcpListener(IPAddress.Loopback, 0);
                        l.Start(64);
                        listener = l;
                        Task.Run(async () => { while (true) { TcpClient c; try { c = await l.AcceptTcpClientAsync(); } catch { return; } var _ = Task.Run(() => Serve(c)); } });
                    }
                    else l = listener;
                    if (pruneTimer == null)
                        pruneTimer = new Timer(_ => PruneExpired(), null, TimeSpan.FromMinutes(15), TimeSpan.FromMinutes(15));
                }
                PruneExpired();
                foreach (var kv in routes)
                    if (kv.Value.Session != session) routes.TryRemove(kv.Key, out _);
                var b = new byte[16];
                using (var rng = RandomNumberGenerator.Create()) rng.GetBytes(b);
                var id = string.Concat(b.Select(x => x.ToString("x2")));
                routes[id] = new Route(loc, session);
                var url = $"http://127.0.0.1:{((IPEndPoint)l.LocalEndpoint).Port}/{id}/{Uri.EscapeDataString(name)}";
                try { Process.Start(new ProcessStartInfo(allowed, "\"" + url + "\"") { UseShellExecute = false }); }
                catch { routes.TryRemove(id, out _); throw; }
                return "";
            }
            catch (Exception e) { return e.Message; }
        }

        static void Serve(TcpClient c)
        {
            using (c)
            {
                try
                {
                    c.ReceiveTimeout = 15000;
                    var s = c.GetStream();
                    // the request line and headers (up to 16 KB)
                    var hdrBuf = new byte[16384];
                    int total = 0, hdrEnd = -1;
                    while (total < hdrBuf.Length)
                    {
                        int got = s.Read(hdrBuf, total, hdrBuf.Length - total);
                        if (got <= 0) break;
                        int scan = Math.Max(0, total - 3);
                        total += got;
                        for (int i = scan; i <= total - 4; i++)
                        {
                            if (hdrBuf[i] == '\r' && hdrBuf[i + 1] == '\n' && hdrBuf[i + 2] == '\r' && hdrBuf[i + 3] == '\n')
                            {
                                hdrEnd = i;
                                break;
                            }
                        }
                        if (hdrEnd >= 0) break;
                    }
                    if (hdrEnd < 0) return;
                    var lines = Encoding.ASCII.GetString(hdrBuf, 0, hdrEnd).Split(new[] { "\r\n" }, StringSplitOptions.None);
                    var first = lines[0].Split(' ');
                    if (first.Length < 2) return;
                    var parts = first[1].TrimStart('/').Split('/');
                    PruneExpired();
                    if (!routes.TryGetValue(parts[0], out var r)) { Write(s, "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"); return; }
                    var now = DateTime.UtcNow.Ticks;
                    if (now - Interlocked.Read(ref r.LastUsedTicks) > RouteIdleTimeout.Ticks)
                    {
                        routes.TryRemove(parts[0], out _);
                        Write(s, "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
                        return;
                    }
                    Interlocked.Exchange(ref r.LastUsedTicks, now);
                    string range = lines.Skip(1).FirstOrDefault(x => x.StartsWith("range:", StringComparison.OrdinalIgnoreCase));
                    var req = (HttpWebRequest)WebRequest.Create($"https://127.0.0.1:{Program.Port}/api/fs/read?preview=1&loc={Uri.EscapeDataString(r.Loc)}");
                    req.Method = first[0] == "HEAD" ? "HEAD" : "GET";
                    req.Headers["Cookie"] = "at_session=" + r.Session;
                    req.Headers["X-AT"] = "1";
                    req.Timeout = 30000; req.ReadWriteTimeout = 60000; req.Proxy = null; req.AllowAutoRedirect = false;
                    req.ServerCertificateValidationCallback = (o, cert, chain, err) => cert != null && Program.PinnedFingerprint() != "" && Program.Sha256Hex(cert.GetRawCertData()) == Program.PinnedFingerprint();
                    if (range != null)
                    {
                        var m = System.Text.RegularExpressions.Regex.Match(range, @"bytes=(\d*)-(\d*)");
                        if (m.Success)
                        {
                            var g1 = m.Groups[1].Value;
                            var g2 = m.Groups[2].Value;
                            if (g1.Length > 0 && g2.Length > 0)
                            {
                                if (long.TryParse(g1, out var from) && long.TryParse(g2, out var to) && to >= from) req.AddRange(from, to);
                            }
                            else if (g1.Length > 0)
                            {
                                if (long.TryParse(g1, out var from)) req.AddRange(from);
                            }
                            else if (g2.Length > 0)
                            {
                                if (long.TryParse(g2, out var suffix) && suffix > 0) req.AddRange(-suffix);
                            }
                        }
                    }
                    HttpWebResponse resp;
                    try { resp = (HttpWebResponse)req.GetResponse(); }
                    catch (WebException we) when (we.Response is HttpWebResponse wr) { resp = wr; }
                    using (resp)
                    {
                        if (resp.StatusCode == HttpStatusCode.Unauthorized) RemoveSession(r.Session);
                        var h = new StringBuilder($"HTTP/1.1 {(int)resp.StatusCode} {resp.StatusDescription}\r\n");
                        foreach (var k in new[] { "Content-Type", "Content-Length", "Content-Range", "Last-Modified" }) if (!string.IsNullOrEmpty(resp.Headers[k])) h.Append(k + ": " + resp.Headers[k] + "\r\n");
                        h.Append("Accept-Ranges: bytes\r\nConnection: close\r\n\r\n");
                        Write(s, h.ToString());
                        if (req.Method != "HEAD") using (var body = resp.GetResponseStream()) body.CopyTo(s, 256 << 10);
                    }
                }
                catch { }
            }
        }

        static void Write(Stream s, string t) { var b = Encoding.ASCII.GetBytes(t); s.Write(b, 0, b.Length); }
    }
}

namespace ActionTunnel.Desktop
{
    /// <summary>0.8.2: the new copy of the tray app waits for the old one and its browser processes to end.</summary>
    internal static class Relaunch
    {
        public static void WaitFor(int pid)
        {
            try { using (var p = System.Diagnostics.Process.GetProcessById(pid)) p.WaitForExit(15000); } catch { }
            // the app's browser (msedgewebview2.exe with the app's profile folder) can outlive it for a moment;
            // a new window would join it and keep the old video settings
            var deadline = DateTime.UtcNow.AddSeconds(10);
            while (DateTime.UtcNow < deadline)
            {
                bool any = false;
                try
                {
                    using (var q = new System.Management.ManagementObjectSearcher("SELECT CommandLine FROM Win32_Process WHERE Name='msedgewebview2.exe'"))
                        foreach (System.Management.ManagementObject o in q.Get())
                            using (o) if ((o["CommandLine"] as string ?? "").IndexOf(@"ActionTunnel\WebView2", StringComparison.OrdinalIgnoreCase) >= 0) any = true;
                }
                catch { return; }
                if (!any) return;
                System.Threading.Thread.Sleep(300);
            }
        }
    }
}
