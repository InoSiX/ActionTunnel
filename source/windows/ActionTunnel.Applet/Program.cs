using System;
using System.Drawing;
using System.IO;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Windows.Forms;
using ActionTunnel.Desktop;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;
using Microsoft.Win32;

namespace ActionTunnel.Applet
{
    internal static class Program
    {
        const string Scheme = "actiontunnel-applet";
        const string LegacyPlayScheme = "actiontunnel-play";

        [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
        static extern bool SetDllDirectory(string path);

        static readonly string AppVer = GetAppVersion();

        static string GetAppVersion()
        {
            var v = Assembly.GetExecutingAssembly().GetName().Version;
            return v == null ? "0.0.0" : $"{v.Major}.{v.Minor}.{v.Build}";
        }

        // Unpack native WebView2Loader.dll and resolve embedded managed WebView2 DLLs
        // before any code referencing WebView2 types is JIT-compiled.
        static void InitEmbeddedRuntime()
        {
            AppDomain.CurrentDomain.AssemblyResolve += (s, e) =>
            {
                var name = new AssemblyName(e.Name).Name;
                if (name != "Microsoft.Web.WebView2.Core" && name != "Microsoft.Web.WebView2.WinForms")
                    return null;
                var asm = Assembly.GetExecutingAssembly();
                using (var stream = asm.GetManifestResourceStream("embed." + name + ".dll"))
                {
                    if (stream == null) return null;
                    var data = new byte[stream.Length];
                    int read = 0;
                    while (read < data.Length)
                    {
                        int n = stream.Read(data, read, data.Length - read);
                        if (n <= 0) break;
                        read += n;
                    }
                    return Assembly.Load(data);
                }
            };

            try
            {
                var nativeDir = Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "ActionTunnelApplet", "native", AppVer);
                var loaderPath = Path.Combine(nativeDir, "WebView2Loader.dll");
                if (!File.Exists(loaderPath))
                {
                    Directory.CreateDirectory(nativeDir);
                    using (var stream = Assembly.GetExecutingAssembly().GetManifestResourceStream("embed.WebView2Loader.dll"))
                    {
                        if (stream != null)
                        {
                            var tmp = loaderPath + ".tmp";
                            using (var fs = File.Create(tmp)) stream.CopyTo(fs);
                            if (File.Exists(loaderPath)) File.Delete(loaderPath);
                            File.Move(tmp, loaderPath);
                        }
                    }
                }
                if (File.Exists(loaderPath)) SetDllDirectory(nativeDir);
            }
            catch { /* falls back to any WebView2Loader.dll next to the exe */ }
        }

        [STAThread]
        static void Main(string[] args)
        {
            InitEmbeddedRuntime();
            Run(args);
        }

        [System.Runtime.CompilerServices.MethodImpl(System.Runtime.CompilerServices.MethodImplOptions.NoInlining)]
        static void Run(string[] args)
        {
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);
#if !TEST265
            RegisterProtocol(Scheme, "URL:Action Tunnel Applet");
            RegisterProtocol(LegacyPlayScheme, "URL:Action Tunnel Play Together");
#endif

            var url = ResolveStartUrl(args);
            if (url == null)
            {
                url = PromptForLink();
                if (url == null) return;
            }
            Application.Run(new AppletForm(url, AppVer));
        }

        /// <summary>
        /// Registers a custom URL scheme for the current user only (HKCU, no admin needed),
        /// so clicking "Open in desktop applet" in a browser launches directly into the room.
        /// </summary>
        static void RegisterProtocol(string scheme, string label)
        {
            try
            {
                var exe = Assembly.GetExecutingAssembly().Location;
                if (string.IsNullOrEmpty(exe)) return;
                using (var root = Registry.CurrentUser.CreateSubKey(@"Software\Classes\" + scheme))
                {
                    if (root == null) return;
                    root.SetValue("", label);
                    root.SetValue("URL Protocol", "");
                    using (var cmd = root.CreateSubKey(@"shell\open\command"))
                        cmd?.SetValue("", "\"" + exe + "\" \"%1\"");
                }
            }
            catch { /* non-fatal: pasting or clipboard pickup still works */ }
        }

        static string ResolveStartUrl(string[] args)
        {
            if (args != null && args.Length > 0)
            {
                var fromArg = ParseAppletUrl(args[0]);
                if (fromArg != null) return fromArg;
            }
            try
            {
                if (Clipboard.ContainsText())
                {
                    var fromClip = ParseAppletUrl(Clipboard.GetText().Trim());
                    if (fromClip != null) return fromClip;
                }
            }
            catch { }
            return null;
        }

        /// <summary>
        /// Accepts actiontunnel-applet://open?url=..., actiontunnel-play://open?url=...,
        /// or a direct http(s) /guest/play, /guest/watch, /guest, or /voice link.
        /// Works identically with direct cluster URLs and zero-account tunnel URLs.
        /// </summary>
        static string ParseAppletUrl(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return null;
            raw = raw.Trim();
            foreach (var scheme in new[] { Scheme, LegacyPlayScheme })
            {
                if (raw.StartsWith(scheme + ":", StringComparison.OrdinalIgnoreCase))
                {
                    if (!Uri.TryCreate(raw, UriKind.Absolute, out var custom)) return null;
                    var q = custom.Query.TrimStart('?').Split('&');
                    foreach (var pair in q)
                    {
                        var kv = pair.Split(new[] { '=' }, 2);
                        if (kv.Length == 2 && string.Equals(kv[0], "url", StringComparison.OrdinalIgnoreCase))
                            return ValidateUrl(Uri.UnescapeDataString(kv[1]));
                    }
                    return null;
                }
            }
            return ValidateUrl(raw);
        }

        static bool IsPlayUrl(string url)
        {
            return Uri.TryCreate(url, UriKind.Absolute, out var uri) &&
                   uri.AbsolutePath.StartsWith("/guest/play", StringComparison.OrdinalIgnoreCase);
        }

        static string ValidateUrl(string raw)
        {
            if (!Uri.TryCreate(raw, UriKind.Absolute, out var uri)) return null;
            if (uri.Scheme != Uri.UriSchemeHttps && uri.Scheme != Uri.UriSchemeHttp) return null;
            var p = uri.AbsolutePath;
            if (p.Equals("/guest", StringComparison.OrdinalIgnoreCase) ||
                p.StartsWith("/guest/", StringComparison.OrdinalIgnoreCase) ||
                p.Equals("/voice", StringComparison.OrdinalIgnoreCase) ||
                p.StartsWith("/voice/", StringComparison.OrdinalIgnoreCase))
                return uri.AbsoluteUri;
            return null;
        }

        static string PromptForLink()
        {
            using (var dlg = new Form
            {
                Text = "Action Tunnel Applet",
                StartPosition = FormStartPosition.CenterScreen,
                FormBorderStyle = FormBorderStyle.FixedDialog,
                MaximizeBox = false,
                MinimizeBox = false,
                ClientSize = new Size(460, 148),
                BackColor = Color.FromArgb(23, 26, 33),
                ForeColor = Color.FromArgb(230, 232, 238),
                Font = new Font("Segoe UI", 9.5f)
            })
            {
                var lbl = new Label
                {
                    Text = "Paste your Voice, Watch Together, or Play Together link:",
                    Left = 16, Top = 16, Width = 428, Height = 32
                };
                var box = new TextBox
                {
                    Left = 16, Top = 52, Width = 428,
                    BackColor = Color.FromArgb(31, 35, 44),
                    ForeColor = Color.FromArgb(230, 232, 238),
                    BorderStyle = BorderStyle.FixedSingle
                };
                var err = new Label
                {
                    Left = 16, Top = 82, Width = 280, Height = 20,
                    ForeColor = Color.FromArgb(240, 82, 82),
                    Font = new Font("Segoe UI", 8.5f)
                };
                var join = new Button
                {
                    Text = "Open", Left = 354, Top = 104, Width = 90, Height = 30,
                    FlatStyle = FlatStyle.Flat,
                    BackColor = Color.FromArgb(91, 140, 255),
                    ForeColor = Color.White
                };
                join.FlatAppearance.BorderSize = 0;
                var cancel = new Button
                {
                    Text = "Cancel", Left = 256, Top = 104, Width = 90, Height = 30,
                    FlatStyle = FlatStyle.Flat,
                    BackColor = Color.FromArgb(31, 35, 44),
                    ForeColor = Color.FromArgb(230, 232, 238),
                    DialogResult = DialogResult.Cancel
                };
                cancel.FlatAppearance.BorderColor = Color.FromArgb(42, 47, 58);

                string picked = null;
                join.Click += (s, e) =>
                {
                    var valid = ParseAppletUrl(box.Text);
                    if (valid == null)
                    {
                        err.Text = "That doesn't look like an Action Tunnel guest link.";
                        return;
                    }
                    picked = valid;
                    dlg.DialogResult = DialogResult.OK;
                    dlg.Close();
                };

                dlg.Controls.AddRange(new Control[] { lbl, box, err, join, cancel });
                dlg.AcceptButton = join;
                dlg.CancelButton = cancel;
                return dlg.ShowDialog() == DialogResult.OK ? picked : null;
            }
        }
    }

    internal sealed class AppletForm : Form
    {
        NativeSound sound;
        bool soundAlone;
        string soundTo = "";
        bool micOpen;
        void Heard(byte[] pcm)
        {
            if (closing || !IsHandleCreated) return;
            BeginInvoke((Action)(() => { try { view.CoreWebView2?.PostWebMessageAsString("ref:" + Convert.ToBase64String(pcm)); } catch { } }));
        }
        readonly WebView2 view = new WebView2 { Dock = DockStyle.Fill };
        readonly string startUrl;
        readonly string appVer;
        readonly bool playMode;
        PadReader pads;
        volatile bool closing;

        // Full screen: no title bar, and the whole monitor, over the taskbar. Asked for by the
        // user (F11 or the title bar's menu) or by the page (its own full screen buttons).
        bool userFull, pageFull, isFull, wasMax;
        Rectangle fullFrom;
        const int FullMenuId = 0x1F10, WM_SYSCOMMAND = 0x112;
        const string FullTitle = " (F11 - Fullscreen)";

        [DllImport("user32.dll")]
        static extern IntPtr GetSystemMenu(IntPtr h, bool revert);
        [DllImport("user32.dll", CharSet = CharSet.Unicode)]
        static extern bool AppendMenu(IntPtr menu, int flags, IntPtr id, string text);

        [ComImport, Guid("602D4995-B13A-429b-A66E-1935E44F4317"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        interface ITaskbarList2 { void HrInit(); void AddTab(IntPtr h); void DeleteTab(IntPtr h); void ActivateTab(IntPtr h); void SetActiveAlt(IntPtr h); void MarkFullscreenWindow(IntPtr h, [MarshalAs(UnmanagedType.Bool)] bool on); }
        [ComImport, Guid("56FDF344-FD6D-11d0-958A-006097C9A090")]
        class TaskbarList { }

        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            var menu = GetSystemMenu(Handle, false);
            AppendMenu(menu, 0x800, IntPtr.Zero, null); // separator
            AppendMenu(menu, 0, (IntPtr)FullMenuId, "Full screen\tF11");
        }

        protected override void WndProc(ref Message m)
        {
            if (m.Msg == WM_SYSCOMMAND && (m.WParam.ToInt64() & 0xFFF0) == FullMenuId)
            {
                ToggleFull();
                return;
            }
            base.WndProc(ref m);
        }

        void ToggleFull()
        {
            var leave = isFull;
            userFull = !leave;
            if (leave && pageFull)
            {
                pageFull = false;
                try { view.CoreWebView2?.ExecuteScriptAsync("document.exitFullscreen&&document.exitFullscreen()"); } catch { }
            }
            ApplyFull();
        }

        void OnViewKeyDown(object sender, KeyEventArgs e)
        {
            if (e.KeyCode == Keys.F11 && e.Modifiers == Keys.None)
            {
                e.Handled = true;
                BeginInvoke((Action)ToggleFull);
            }
            else if (e.KeyCode == Keys.Escape && userFull && !pageFull)
            {
                // not marked handled: the page still gets Esc, to close whatever it has open
                BeginInvoke((Action)ToggleFull);
            }
        }

        void ApplyFull()
        {
            var on = userFull || pageFull;
            if (on == isFull || IsDisposed) return;
            isFull = on;
            if (on)
            {
                wasMax = WindowState == FormWindowState.Maximized;
                // a maximised window keeps to the work area, so restore it first
                if (WindowState != FormWindowState.Normal) WindowState = FormWindowState.Normal;
                fullFrom = Bounds;
                var screen = Screen.FromHandle(Handle).Bounds;
                FormBorderStyle = FormBorderStyle.None;
                Bounds = screen;
                MarkFullScreen(true);
                Activate();
                Hint("Press F11 or Esc to leave full screen");
            }
            else
            {
                MarkFullScreen(false);
                FormBorderStyle = FormBorderStyle.Sizable;
                Bounds = fullFrom;
                if (wasMax) WindowState = FormWindowState.Maximized;
                Hint("Press F11 for full screen");
            }
        }

        // A short note over the page that says how F11 works. It goes inside the element that
        // is full screen, when there is one, or it would not be seen.
        void Hint(string text)
        {
            var js = "(function(){var d=document,o=d.getElementById('atf11');if(o)o.remove();" +
                "var n=d.createElement('div');n.id='atf11';n.textContent='" + text + "';" +
                "n.style.cssText='position:fixed;top:14px;left:50%;transform:translateX(-50%);z-index:2147483647;" +
                "padding:9px 18px;border-radius:999px;background:rgba(23,26,33,.94);border:1px solid #5b8cff;" +
                "color:#fff;font:600 14px Segoe UI,sans-serif;white-space:nowrap;pointer-events:none';" +
                "(d.fullscreenElement||d.body).appendChild(n);setTimeout(function(){n.remove()},5000)})()";
            try { view.CoreWebView2?.ExecuteScriptAsync(js); } catch { }
        }

        // tells the taskbar to stay behind this window
        void MarkFullScreen(bool on)
        {
            try
            {
                var t = (ITaskbarList2)new TaskbarList();
                t.HrInit();
                t.MarkFullscreenWindow(Handle, on);
                Marshal.ReleaseComObject(t);
            }
            catch { }
        }

        public AppletForm(string url, string ver)
        {
            startUrl = url;
            appVer = ver;
            playMode = Uri.TryCreate(url, UriKind.Absolute, out var uri) &&
                       uri.AbsolutePath.StartsWith("/guest/play", StringComparison.OrdinalIgnoreCase);
            Text = (playMode ? "Play Together" : "Action Tunnel") + FullTitle;
            Size = new Size(playMode ? 1280 : 1024, playMode ? 760 : 700);
            MinimumSize = new Size(480, 380);
            StartPosition = FormStartPosition.CenterScreen;
            BackColor = Color.FromArgb(15, 17, 21);
            try { Icon = Icon.ExtractAssociatedIcon(Assembly.GetExecutingAssembly().Location); } catch { }
            Controls.Add(view);
            view.KeyDown += OnViewKeyDown;
            Load += async (s, e) => await InitAsync();
            FormClosed += (s, e) => { sound?.Dispose(); sound = null; };
            FormClosing += (s, e) =>
            {
                closing = true;
                try { pads?.Dispose(); } catch { }
                pads = null;
            };
        }

        async System.Threading.Tasks.Task InitAsync()
        {
            try
            {
                var dataDir = Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "ActionTunnelApplet",
#if TEST265
                    "WebView2-test265");
#else
                    playMode ? "WebView2-play" : "WebView2");
#endif
                Directory.CreateDirectory(dataDir);
                // H.265 is on for Play Together only: its page takes the pictures before WebView2's own
                // player, which crashes on them (picture-tap.js).
                var browserArgs = playMode ? "--enable-features=WebRtcAllowH265Receive --force-fieldtrials=WebRTC-Video-H26xPacketBuffer/Enabled" : "";
#if TEST265
                browserArgs += " --remote-debugging-port=9333";
#endif
                var env = await CoreWebView2Environment.CreateAsync(null, dataDir, new CoreWebView2EnvironmentOptions(browserArgs));
                await view.EnsureCoreWebView2Async(env);
                var core = view.CoreWebView2;
                core.Settings.IsStatusBarEnabled = false;
                core.Settings.AreDefaultContextMenusEnabled = true;

                var flags = $"window.ATApplet=true;window.ATAppletVersion=\"{appVer}\";";
                if (playMode)
                    flags += $"window.ATNativePad=true;window.ATNativePadVersion=\"{appVer}\";window.ATNativeSound=true;window.ATTap265=true;";
                await core.AddScriptToExecuteOnDocumentCreatedAsync(flags);
                core.ContainsFullScreenElementChanged += (s, e) =>
                {
                    try
                    {
                        pageFull = core.ContainsFullScreenElement;
                        ApplyFull();
                    }
                    catch { }
                };

#if TEST265
                var testDir = AppDomain.CurrentDomain.BaseDirectory;
                void Note(string t) { try { File.AppendAllText(Path.Combine(testDir, "test265.log"), DateTime.Now.ToString("HH:mm:ss.fff ") + t + "\r\n"); } catch { } }
                Note("WebView2 " + env.BrowserVersionString);
                core.ProcessFailed += (s, e) => Note($"PROCESS FAILED {e.ProcessFailedKind} {e.Reason} exit {e.ExitCode}");
                foreach (var f in new[] { "*/guest/play*", "*/assets/picture-tap.js*" })
                    core.AddWebResourceRequestedFilter(f, CoreWebView2WebResourceContext.All, CoreWebView2WebResourceRequestSourceKinds.All);
                core.WebResourceRequested += (s, e) =>
                {
                    var path = new Uri(e.Request.Uri).AbsolutePath;
                    var file = path == "/guest/play" ? "play-guest.html" : path == "/assets/picture-tap.js" ? "picture-tap.js" : null;
                    if (file == null) return;
                    Note("served from disk: " + file);
                    e.Response = env.CreateWebResourceResponse(new MemoryStream(File.ReadAllBytes(Path.Combine(testDir, file))), 200, "OK",
                        "Content-Type: " + (file.EndsWith(".js") ? "text/javascript" : "text/html") + "; charset=utf-8\r\nCache-Control: no-store");
                };
#endif

                core.WebMessageReceived += (s, e) =>
                {
                    try
                    {
                        var msg = e.TryGetWebMessageAsString();
                        if (string.IsNullOrEmpty(msg)) return;
                        // the voice chat's microphone is open: it hears the speakers, so the page needs to know what they play
                        if (playMode && (msg == "mic:1" || msg == "mic:0"))
                        {
                            micOpen = msg == "mic:1";
                            if (sound != null) sound.Heard = micOpen ? Heard : (Action<byte[]>)null;
                            return;
                        }
                        // the game's sound, decoded by the page: "snd:" + the page's clock + ":" + 48 kHz stereo 16-bit
                        if (playMode && msg.StartsWith("snd:", StringComparison.Ordinal))
                        {
                            if (msg == "snd:stop") { sound?.Dispose(); sound = null; return; }
                            if (msg == "snd:alone" || msg == "snd:shared")
                            {
                                bool want = msg == "snd:alone";
                                if (want != soundAlone) { sound?.Dispose(); sound = null; } // opened again with the next piece
                                soundAlone = want;
                                return;
                            }
                            if (msg.StartsWith("snd:to:", StringComparison.Ordinal)) // the speakers chosen, by name; empty: the default ones
                            {
                                var to = msg.Substring(7);
                                if (to != soundTo) { sound?.Dispose(); sound = null; }
                                soundTo = to;
                                return;
                            }
                            if (msg.Length > 40000) return;
                            if (sound == null)
                            {
                                sound = new NativeSound(m =>
                                {
                                    if (!closing && IsHandleCreated)
                                        BeginInvoke((Action)(() => { try { view.CoreWebView2?.PostWebMessageAsString("snd:" + m); } catch { } }));
                                }, soundAlone, soundTo);
                                if (micOpen) sound.Heard = Heard;
                                sound.Start();
                            }
                            int at = msg.IndexOf(':', 4);
                            double sent = 0;
                            if (at > 0) double.TryParse(msg.Substring(4, at - 4), System.Globalization.NumberStyles.Float, System.Globalization.CultureInfo.InvariantCulture, out sent);
                            sound.Add(Convert.FromBase64String(msg.Substring(at > 0 ? at + 1 : 4)), sent);
                            return;
                        }
                        // the voice chat's, while the speakers are taken for this program alone
                        if (playMode && msg.StartsWith("voc:", StringComparison.Ordinal))
                        {
                            if (msg.Length < 4000) sound?.AddVoice(Convert.FromBase64String(msg.Substring(4)));
                            return;
                        }
                        if (playMode && msg.StartsWith("xpad:rumble:", StringComparison.Ordinal))
                        {
                            var parts = msg.Split(':');
                            if (parts.Length >= 5 &&
                                uint.TryParse(parts[2], out var idx) &&
                                byte.TryParse(parts[3], out var large) &&
                                byte.TryParse(parts[4], out var small))
                            {
                                PadReader.Rumble(idx, large, small);
                            }
                        }
                    }
                    catch { }
                };
                core.DocumentTitleChanged += (s, e) =>
                {
                    if (!string.IsNullOrWhiteSpace(core.DocumentTitle))
                        Text = core.DocumentTitle + FullTitle;
                };

                // Only poll XInput (250 Hz, unfocused-safe) for Play Together rooms.
                if (playMode)
                {
                    pads = new PadReader(msg =>
                    {
                        if (closing) return;
                        try
                        {
                            BeginInvoke((Action)(() =>
                            {
                                if (!closing && view.CoreWebView2 != null)
                                    try { view.CoreWebView2.PostWebMessageAsString(msg); } catch { }
                            }));
                        }
                        catch { }
                    });
                }

                var hinted = false;
                core.NavigationCompleted += (s, e) =>
                {
                    if (hinted || !e.IsSuccess) return;
                    hinted = true;
                    Hint("Press F11 for full screen");
                };

                core.Navigate(startUrl);
            }
            catch (WebView2RuntimeNotFoundException)
            {
                MessageBox.Show(
                    "This applet needs the Microsoft Edge WebView2 Runtime (already included on most Windows 10/11 PCs).\n\nYou can keep using your regular web browser instead.",
                    "Action Tunnel Applet", MessageBoxButtons.OK, MessageBoxIcon.Information);
                Close();
            }
            catch (Exception ex)
            {
                MessageBox.Show(
                    "Could not open Action Tunnel Applet:\n" + ex.Message,
                    "Action Tunnel Applet", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                Close();
            }
        }
    }
}
