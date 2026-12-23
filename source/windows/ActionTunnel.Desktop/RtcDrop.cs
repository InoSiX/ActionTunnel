using System;
using System.Collections;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Net.Http;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;
using Microsoft.Win32;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Drag and drop on the remote screen, the PC's side (node/rtcdrop.go). It runs in the tray
    /// app, as the signed-in user, never in the SYSTEM screen agent: files are read and written
    /// with that user's rights, and Windows lets their programs drag onto its windows.
    /// </summary>
    internal static class RtcDrop
    {
        static HttpClient http;
        static Func<string> baseUrl;
        static TrayContext tray;
        static readonly JavaScriptSerializer json = new JavaScriptSerializer { MaxJsonLength = 16 << 20 };
        static readonly List<TargetForm> targets = new List<TargetForm>();
        static string viewerName = "";

        public static void Init(TrayContext t, HttpClient h, Func<string> url) { tray = t; http = h; baseUrl = url; }

        static string Str(Dictionary<string, object> d, string k) => d != null && d.TryGetValue(k, out var v) && v != null ? v.ToString() : "";
        static long Num(Dictionary<string, object> d, string k) => long.TryParse(Str(d, k), out var x) ? x : 0;

        static Dictionary<string, object> Post(object body)
        {
            var r = http.PostAsync($"{baseUrl()}/api/local/rtcdrop", new StringContent(json.Serialize(body), Encoding.UTF8, "application/json")).Result;
            var d = json.Deserialize<Dictionary<string, object>>(r.Content.ReadAsStringAsync().Result);
            if (!r.IsSuccessStatusCode) throw new InvalidOperationException(Str(d, "error"));
            return d;
        }

        static string Resource(string name)
        {
            using (var s = typeof(RtcDrop).Assembly.GetManifestResourceStream("ActionTunnel.Desktop." + name))
            using (var r = new StreamReader(s, Encoding.UTF8)) return r.ReadToEnd();
        }

        static async Task<WebView2> Web(Form f, string page, Action<Dictionary<string, object>, CoreWebView2WebMessageReceivedEventArgs> on)
        {
            var web = new WebView2 { Dock = DockStyle.Fill, DefaultBackgroundColor = Color.FromArgb(18, 20, 24) };
            f.Controls.Add(web);
            await web.EnsureCoreWebView2Async(await Program.EnvAsync());
            var st = web.CoreWebView2.Settings;
            st.AreDefaultContextMenusEnabled = false; // the page draws its own right-click menu
            st.AreDevToolsEnabled = false;
            st.IsStatusBarEnabled = false;
            try { st.IsNonClientRegionSupportEnabled = true; } catch { }
            bool loaded = false;
            web.CoreWebView2.NewWindowRequested += (s, e) => e.Handled = true;
            // only our own page is ever shown: a file dropped outside the drop zone must not open
            web.CoreWebView2.NavigationStarting += (s, e) => { if (loaded) e.Cancel = true; };
            web.CoreWebView2.NavigationCompleted += (s, e) => loaded = true;
            web.CoreWebView2.WebMessageReceived += (s, e) =>
            {
                Dictionary<string, object> m = null;
                try { m = json.Deserialize<Dictionary<string, object>>(e.WebMessageAsJson); } catch { }
                if (m != null) on(m, e);
            };
            web.CoreWebView2.NavigateToString(Resource(page));
            return web;
        }

        static void Send(WebView2 w, object o)
        {
            try { if (w?.CoreWebView2 != null) w.CoreWebView2.PostWebMessageAsJson(json.Serialize(o)); } catch { }
        }

        // ---------- files coming in ----------

        sealed class Item { public string Rel; public long Size; public bool Dir; }

        /// <summary>The "rtc-drop" command: ask where the files go, then receive them.</summary>
        public static void Ask(string id, string body)
        {
            var o = json.Deserialize<Dictionary<string, object>>(body);
            var files = new List<Item>();
            if (o.TryGetValue("files", out var fl) && fl is IEnumerable list)
                foreach (Dictionary<string, object> f in list)
                    files.Add(new Item { Rel = Str(f, "rel"), Size = Num(f, "size"), Dir = Str(f, "dir") == "True" });
            var monitor = (int)Num(o, "monitor");
            var screens = Screen.AllScreens;
            var screen = monitor >= 0 && monitor < screens.Length ? screens[monitor] : Screen.PrimaryScreen;
            tray.Ui(() => new SaveForm(id, files, Str(o, "mode"), Str(o, "viewer"), o.TryGetValue("theme", out var t) ? t : null, screen).Show());
        }

        static string Downloads()
        {
            using (var k = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders"))
                return Environment.ExpandEnvironmentVariables(k?.GetValue("{374DE290-123F-4565-9164-39C4925E467B}") as string
                    ?? @"%USERPROFILE%\Downloads");
        }

        static bool NameOk(string n) => !string.IsNullOrWhiteSpace(n) && n != "." && n != ".."
            && n.IndexOfAny(Path.GetInvalidFileNameChars()) < 0 && !n.EndsWith(".") && !n.EndsWith(" ");

        static string Unique(string dir, string name, bool folder)
        {
            string stem = folder ? name : Path.GetFileNameWithoutExtension(name), ext = folder ? "" : Path.GetExtension(name);
            var n = name;
            for (int i = 2; File.Exists(Path.Combine(dir, n)) || Directory.Exists(Path.Combine(dir, n)); i++) n = $"{stem} ({i}){ext}";
            return n;
        }

        static object[] Places()
        {
            var l = new List<object>();
            void Add(string name, string icon, string path) { if (!string.IsNullOrEmpty(path) && Directory.Exists(path)) l.Add(new { name, icon, path }); }
            Add("Desktop", "desktop", Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory));
            Add("Downloads", "download", Downloads());
            Add("Documents", "doc", Environment.GetFolderPath(Environment.SpecialFolder.MyDocuments));
            Add("Pictures", "picture", Environment.GetFolderPath(Environment.SpecialFolder.MyPictures));
            Add("Music", "music", Environment.GetFolderPath(Environment.SpecialFolder.MyMusic));
            Add("Videos", "video", Environment.GetFolderPath(Environment.SpecialFolder.MyVideos));
            return l.ToArray();
        }

        static object[] Drives()
        {
            var l = new List<object>();
            foreach (var d in DriveInfo.GetDrives())
                try
                {
                    if (!d.IsReady) continue;
                    var label = d.VolumeLabel;
                    if (label == "") label = d.DriveType == DriveType.Network ? "Network drive" : d.DriveType == DriveType.Removable ? "USB drive" : "Local Disk";
                    l.Add(new { name = $"{label} ({d.Name.TrimEnd('\\')})", path = d.RootDirectory.FullName, free = d.AvailableFreeSpace, total = d.TotalSize });
                }
                catch { }
            return l.ToArray();
        }

        static object Listing(string path, bool hidden)
        {
            var entries = new List<object>();
            foreach (var e in new DirectoryInfo(path).EnumerateFileSystemInfos())
            {
                try
                {
                    var h = (e.Attributes & (FileAttributes.Hidden | FileAttributes.System)) != 0;
                    if (h && !hidden) continue;
                    var f = e as FileInfo;
                    entries.Add(new { name = e.Name, dir = f == null, size = f?.Length ?? 0, mtime = new DateTimeOffset(e.LastWriteTimeUtc).ToUnixTimeMilliseconds(), hidden = h });
                }
                catch { }
                if (entries.Count >= 5000) break;
            }
            return entries;
        }

        /// <summary>A window with no frame, sizable at its edges; the page draws the title bar.</summary>
        internal class Frameless : Form
        {
            protected Frameless()
            {
                FormBorderStyle = FormBorderStyle.None;
                StartPosition = FormStartPosition.Manual;
                BackColor = Color.FromArgb(70, 76, 88);
                Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
                TopMost = true;
            }
        }

        sealed class SaveForm : Frameless
        {
            readonly string id, mode, viewer;
            readonly List<Item> files;
            readonly object theme;
            WebView2 web;
            bool answered;

            public SaveForm(string id, List<Item> files, string mode, string viewer, object theme, Screen screen)
            {
                this.id = id; this.files = files; this.mode = mode; this.viewer = viewer; this.theme = theme;
                Text = "Save from " + viewer;
                Padding = new Padding(1);
                var k = DeviceDpi / 96.0;
                var area = screen.WorkingArea;
                Size = new Size(Math.Min((int)(860 * k), area.Width - 20), Math.Min((int)(560 * k), area.Height - 20));
                Location = new Point(area.X + (area.Width - Width) / 2, area.Y + (area.Height - Height) / 2);
                MinimumSize = new Size((int)(520 * k), (int)(380 * k));
                Load += async (s, e) =>
                {
                    try { web = await Web(this, "dropsave.html", (m, _) => On(m)); }
                    catch (Exception x) { Refuse("The save dialog could not open on the PC: " + x.Message); Close(); }
                };
                Shown += (s, e) => Activate();
                var check = new System.Windows.Forms.Timer { Interval = 2000 };
                bool checking = false;
                check.Tick += (s, e) =>
                {
                    if (checking) return;
                    checking = true;
                    Task.Run(() =>
                    {
                        var gone = false;
                        try { gone = Str(Post(new { op = "alive", drop = id }), "alive") == "False"; } catch { }
                        tray.Ui(() => { checking = false; if (gone && !IsDisposed) { answered = true; Close(); } });
                    });
                };
                check.Start();
                FormClosed += (s, e) => { check.Dispose(); if (!answered) Refuse(""); };
            }

            protected override void WndProc(ref Message m)
            {
                base.WndProc(ref m);
                const int WM_NCHITTEST = 0x84;
                if (m.Msg != WM_NCHITTEST) return;
                var p = PointToClient(new Point(unchecked((short)(long)m.LParam), unchecked((short)((long)m.LParam >> 16))));
                if (p.X >= Width - 8 && p.Y >= Height - 8) m.Result = (IntPtr)17; // the bottom right corner
                else if (p.X >= Width - 3) m.Result = (IntPtr)11;
                else if (p.Y >= Height - 3) m.Result = (IntPtr)15;
                else if (p.X <= 3) m.Result = (IntPtr)10;
            }

            void Refuse(string why)
            {
                answered = true;
                Task.Run(() => { try { Post(new { op = "picked", drop = id, ok = false, error = why }); } catch { } });
            }

            void Init()
            {
                var top = files.GroupBy(f => f.Rel.Split('/')[0], StringComparer.OrdinalIgnoreCase).Select(g => new
                {
                    name = g.Key,
                    dir = g.Any(f => f.Dir || f.Rel.Contains("/")),
                    size = g.Sum(f => f.Size)
                }).ToArray();
                var start = WinStore.Get("drop", "folder");
                if (start == "" || !Directory.Exists(start)) start = Downloads();
                Send(web, new { op = "init", mode, viewer, items = top, theme, places = Places(), drives = Drives(), start });
            }

            void On(Dictionary<string, object> m)
            {
                var seq = Num(m, "seq");
                var path = Str(m, "path");
                switch (Str(m, "op"))
                {
                    case "ready": Init(); break;
                    case "cancel": Close(); break;
                    case "list":
                        var hidden = Str(m, "hidden") == "True";
                        Task.Run(() =>
                        {
                            object entries = null; string error = null, full = path;
                            try
                            {
                                if (path != "")
                                {
                                    full = Path.GetFullPath(path.EndsWith(":") ? path + "\\" : path);
                                    entries = Listing(full, hidden);
                                }
                            }
                            catch (Exception x) { error = x.Message; }
                            tray.Ui(() => Send(web, new { op = "list", seq, path = full, entries, drives = path == "" ? Drives() : null, error }));
                        });
                        break;
                    case "mkdir":
                    case "rename":
                        {
                            string error = null, name = Str(m, "name").Trim();
                            try
                            {
                                if (!NameOk(name)) throw new IOException("A name can't be empty or contain \\ / : * ? \" < > |");
                                var to = Path.Combine(path, name);
                                if (Str(m, "op") == "mkdir")
                                {
                                    name = Unique(path, name, true);
                                    Directory.CreateDirectory(Path.Combine(path, name));
                                }
                                else
                                {
                                    var from = Path.Combine(path, Str(m, "from"));
                                    if (!NameOk(Str(m, "from"))) throw new IOException("Not found.");
                                    if (Directory.Exists(from)) Directory.Move(from, to); else File.Move(from, to);
                                }
                            }
                            catch (Exception x) { error = x.Message; }
                            Send(web, new { op = "named", seq, name, error });
                        }
                        break;
                    case "pick": Pick(path, Str(m, "name").Trim(), Str(m, "conflict")); break;
                }
            }

            /// <summary>Save was pressed: settle names that are taken, then receive the files.</summary>
            void Pick(string dir, string name, string conflict)
            {
                try
                {
                    if (dir == "" || !Directory.Exists(dir)) throw new IOException("Choose a folder first.");
                    var tops = files.Select(f => f.Rel.Split('/')[0]).Distinct(StringComparer.OrdinalIgnoreCase).ToList();
                    var names = tops.ToDictionary(t => t, t => t, StringComparer.OrdinalIgnoreCase);
                    if (tops.Count == 1 && name != "")
                    {
                        if (!NameOk(name)) throw new IOException("A file name can't contain \\ / : * ? \" < > |");
                        names[tops[0]] = name;
                    }
                    var taken = tops.Where(t => File.Exists(Path.Combine(dir, names[t])) || Directory.Exists(Path.Combine(dir, names[t]))).ToList();
                    if (taken.Count > 0 && conflict != "replace" && conflict != "keep")
                    {
                        Send(web, new { op = "conflict", names = taken.Select(t => names[t]).ToArray() });
                        return;
                    }
                    if (conflict == "keep")
                        foreach (var t in taken) names[t] = Unique(dir, names[t], files.Any(f => f.Rel.StartsWith(t + "/", StringComparison.OrdinalIgnoreCase) || (f.Dir && f.Rel == t)));
                    // a test write, so a folder this user may not write to is refused while the dialog is open
                    var probe = Path.Combine(dir, "~at" + Guid.NewGuid().ToString("N") + ".tmp");
                    File.WriteAllBytes(probe, new byte[0]); File.Delete(probe);
                    var paths = files.Select(f =>
                    {
                        var seg = f.Rel.Split('/');
                        seg[0] = names[seg[0]];
                        var full = Path.GetFullPath(Path.Combine(dir, string.Join("\\", seg)));
                        if (!full.StartsWith(Path.GetFullPath(dir).TrimEnd('\\') + "\\", StringComparison.OrdinalIgnoreCase)) throw new IOException("A file name is not usable.");
                        return full;
                    }).ToList();
                    WinStore.Set("drop", "folder", dir);
                    answered = true;
                    var items = files; var drop = id; var who = viewer;
                    Task.Run(() =>
                    {
                        try
                        {
                            for (int i = 0; i < items.Count; i++) if (items[i].Dir) Directory.CreateDirectory(paths[i]);
                            Post(new { op = "picked", drop, ok = true, folder = dir });
                        }
                        catch (Exception x) { try { Post(new { op = "picked", drop, ok = false, error = x.Message }); } catch { } return; }
                        if (Work(drop, items.Select((f, i) => new Source { Path = paths[i], Size = f.Size }).ToList()))
                            tray.Toast("Action Tunnel", $"{who} saved {(items.Count == 1 ? Path.GetFileName(paths[0]) : items.Count + " items")} to {dir}.");
                    });
                    Close();
                }
                catch (Exception x) { Send(web, new { op = "error", error = x.Message }); }
            }
        }

        // ---------- the work loop: one chunk at a time ----------

        sealed class Source { public string Path; public long Size; }

        /// <summary>Writes or reads the chunks the service passes on; true when a transfer in finished.</summary>
        static bool Work(string drop, List<Source> files)
        {
            string reply = "", error = "";
            byte[] data = new byte[0];
            FileStream part = null; int partFile = -1; string partPath = null;
            void Drop()
            {
                if (part == null) return;
                part.Dispose(); part = null; partFile = -1;
                try { File.Delete(partPath); } catch { }
            }
            var failures = 0;
            try
            {
                while (true)
                {
                    HttpResponseMessage r;
                    try
                    {
                        var req = new HttpRequestMessage(HttpMethod.Post, $"{baseUrl()}/api/local/rtcdrop/next?drop={drop}") { Content = new ByteArrayContent(data) };
                        if (reply != "") req.Headers.Add("X-AT-Reply", reply);
                        if (error != "") req.Headers.Add("X-AT-Error", Uri.EscapeDataString(error));
                        r = http.SendAsync(req).Result;
                        r.EnsureSuccessStatusCode();
                        failures = 0;
                    }
                    catch { if (++failures > 3) return false; Thread.Sleep(2000); continue; }
                    reply = ""; error = ""; data = new byte[0];
                    string H(string k) => r.Headers.TryGetValues(k, out var v) ? v.First() : "";
                    var op = H("X-AT-Op");
                    if (op == "done") return H("X-AT-OK") == "true";
                    if (op != "write" && op != "read") continue;
                    try
                    {
                        int i = int.Parse(H("X-AT-File"));
                        long off = long.Parse(H("X-AT-Off"));
                        var f = files[i];
                        if (op == "read")
                        {
                            var buf = new byte[int.Parse(H("X-AT-Len"))];
                            using (var s = new FileStream(f.Path, FileMode.Open, FileAccess.Read, FileShare.ReadWrite))
                            {
                                s.Position = off;
                                int got = 0, n;
                                while (got < buf.Length && (n = s.Read(buf, got, buf.Length - got)) > 0) got += n;
                                if (got != buf.Length) throw new IOException("The file changed while it was being read.");
                            }
                            data = buf;
                        }
                        else
                        {
                            var chunk = r.Content.ReadAsByteArrayAsync().Result;
                            if (off == 0)
                            {
                                Drop();
                                Directory.CreateDirectory(Path.GetDirectoryName(f.Path));
                                partPath = f.Path + ".atpart";
                                part = new FileStream(partPath, FileMode.Create, FileAccess.Write);
                                partFile = i;
                            }
                            if (part == null || partFile != i || part.Position != off) throw new IOException("The transfer lost its place.");
                            part.Write(chunk, 0, chunk.Length);
                            if (part.Position == f.Size)
                            {
                                part.Dispose(); part = null; partFile = -1;
                                if (File.Exists(f.Path)) File.Delete(f.Path);
                                File.Move(partPath, f.Path);
                            }
                        }
                        reply = "ok";
                    }
                    catch (Exception x) { Drop(); reply = "err"; error = x.Message; }
                }
            }
            finally { Drop(); }
        }

        // ---------- the drop target: files going out ----------

        /// <summary>Shows the target while someone views this screen (never for Play Together guests only).</summary>
        public static void Viewers(string who)
        {
            viewerName = who ?? "";
            if (viewerName == "")
            {
                foreach (var t in targets.ToList()) t.Close();
                targets.Clear();
                return;
            }
            if (targets.Count == 0)
                foreach (var s in Screen.AllScreens) { var t = new TargetForm(s); targets.Add(t); t.Show(); }
            else foreach (var t in targets) t.Init();
        }

        sealed class TargetForm : Frameless
        {
            readonly Screen screen;
            WebView2 web;
            bool open;

            public TargetForm(Screen s)
            {
                screen = s;
                Text = "Transfer to host";
                ShowInTaskbar = false;
                Place(false);
                Load += async (o, e) =>
                {
                    try { web = await Web(this, "droptarget.html", On); }
                    catch { Close(); }
                };
            }

            protected override bool ShowWithoutActivation => true;
            protected override CreateParams CreateParams
            {
                get { var p = base.CreateParams; p.ExStyle |= 0x80; return p; } // WS_EX_TOOLWINDOW: not in Alt+Tab
            }

            void Place(bool show)
            {
                open = show;
                var k = DeviceDpi / 96.0;
                var size = show ? new Size((int)(250 * k), (int)(230 * k)) : new Size((int)(30 * k), (int)(48 * k));
                var a = screen.WorkingArea;
                Bounds = new Rectangle(a.Right - size.Width, a.Y + (a.Height - size.Height) / 2, size.Width, size.Height);
            }

            public void Init() => Send(web, new { op = "init", viewer = viewerName, open });

            void On(Dictionary<string, object> m, CoreWebView2WebMessageReceivedEventArgs e)
            {
                switch (Str(m, "op"))
                {
                    case "ready": Init(); break;
                    case "open": Place(true); Init(); break;
                    case "close": Place(false); Init(); break;
                    case "drop":
                        var paths = new List<string>();
                        try
                        {
                            if (e.AdditionalObjects != null)
                                foreach (var o in e.AdditionalObjects) if (o is CoreWebView2File f && !string.IsNullOrEmpty(f.Path)) paths.Add(f.Path);
                        }
                        catch { }
                        Offer(paths);
                        break;
                }
            }

            void Offer(List<string> paths)
            {
                var w = web;
                Task.Run(() =>
                {
                    string error = null, what = "";
                    try
                    {
                        var rels = new List<object>();
                        var sources = new List<Source>();
                        void Add(string path, string rel, long size, bool dir)
                        {
                            if (sources.Count >= 5000) throw new IOException("More than 5000 files: put them in a zip first.");
                            rels.Add(new { rel, size, dir });
                            sources.Add(new Source { Path = path, Size = size });
                        }
                        void Walk(DirectoryInfo d, string rel)
                        {
                            Add(d.FullName, rel, 0, true);
                            foreach (var f in d.GetFiles()) Add(f.FullName, rel + "/" + f.Name, f.Length, false);
                            foreach (var sub in d.GetDirectories())
                                if ((sub.Attributes & FileAttributes.ReparsePoint) == 0) Walk(sub, rel + "/" + sub.Name);
                        }
                        foreach (var p in paths)
                        {
                            if (Directory.Exists(p)) Walk(new DirectoryInfo(p), new DirectoryInfo(p).Name);
                            else if (File.Exists(p)) Add(p, Path.GetFileName(p), new FileInfo(p).Length, false);
                        }
                        if (sources.Count == 0) throw new IOException("Only files and folders from this PC can be sent.");
                        what = paths.Count == 1 ? Path.GetFileName(paths[0]) : paths.Count + " items";
                        var drop = Str(Post(new { op = "offer", files = rels }), "drop");
                        new Thread(() => Work(drop, sources)) { IsBackground = true, Name = "rtc-drop" }.Start();
                    }
                    catch (Exception x) { error = (x.InnerException ?? x).Message; }
                    tray.Ui(() => Send(w, new { op = "sent", what, error }));
                });
            }
        }
    }
}
