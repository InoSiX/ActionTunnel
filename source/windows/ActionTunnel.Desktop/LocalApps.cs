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
        static TcpListener listener;
        static readonly ConcurrentDictionary<string, Tuple<string, string>> routes = new ConcurrentDictionary<string, Tuple<string, string>>();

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
            if (string.IsNullOrEmpty(exe) || !exe.EndsWith(".exe", StringComparison.OrdinalIgnoreCase) || !File.Exists(exe)) return "That program was not found.";
            if (string.IsNullOrEmpty(session)) return "Not signed in in this window.";
            try
            {
                if (listener == null)
                {
                    var l = new TcpListener(IPAddress.Loopback, 0);
                    l.Start(64);
                    listener = l;
                    Task.Run(async () => { while (true) { TcpClient c; try { c = await l.AcceptTcpClientAsync(); } catch { return; } var _ = Task.Run(() => Serve(c)); } });
                }
                var b = new byte[16];
                using (var rng = RandomNumberGenerator.Create()) rng.GetBytes(b);
                var id = string.Concat(b.Select(x => x.ToString("x2")));
                routes[id] = Tuple.Create(loc, session);
                var url = $"http://127.0.0.1:{((IPEndPoint)listener.LocalEndpoint).Port}/{id}/{Uri.EscapeDataString(name)}";
                Process.Start(new ProcessStartInfo(exe, "\"" + url + "\"") { UseShellExecute = false });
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
                    // the request line and headers
                    var sb = new StringBuilder();
                    int n;
                    while (sb.Length < 16384 && (n = s.ReadByte()) >= 0) { sb.Append((char)n); if (sb.Length >= 4 && sb.ToString(sb.Length - 4, 4) == "\r\n\r\n") break; }
                    var lines = sb.ToString().Split(new[] { "\r\n" }, StringSplitOptions.None);
                    var first = lines[0].Split(' ');
                    if (first.Length < 2) return;
                    var parts = first[1].TrimStart('/').Split('/');
                    if (!routes.TryGetValue(parts[0], out var r)) { Write(s, "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"); return; }
                    string range = lines.Skip(1).FirstOrDefault(x => x.StartsWith("range:", StringComparison.OrdinalIgnoreCase));
                    var req = (HttpWebRequest)WebRequest.Create($"https://127.0.0.1:{Program.Port}/api/fs/read?preview=1&loc={Uri.EscapeDataString(r.Item1)}");
                    req.Method = first[0] == "HEAD" ? "HEAD" : "GET";
                    req.Headers["Cookie"] = "at_session=" + r.Item2;
                    req.Headers["X-AT"] = "1";
                    req.Timeout = 30000; req.ReadWriteTimeout = 60000; req.Proxy = null;
                    req.ServerCertificateValidationCallback = (o, cert, chain, err) => cert != null && Program.PinnedFingerprint() != "" && Program.Sha256Hex(cert.GetRawCertData()) == Program.PinnedFingerprint();
                    if (range != null)
                    {
                        var m = System.Text.RegularExpressions.Regex.Match(range, @"bytes=(\d+)-(\d*)");
                        if (m.Success) { var from = long.Parse(m.Groups[1].Value); if (m.Groups[2].Value.Length > 0) req.AddRange(from, long.Parse(m.Groups[2].Value)); else req.AddRange(from); }
                    }
                    HttpWebResponse resp;
                    try { resp = (HttpWebResponse)req.GetResponse(); }
                    catch (WebException we) when (we.Response is HttpWebResponse wr) { resp = wr; }
                    using (resp)
                    {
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
