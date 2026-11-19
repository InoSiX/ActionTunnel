using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;
using Microsoft.Win32;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace ActionTunnel.Desktop
{
    internal static class Settings
    {
        const string Key = @"Software\ActionTunnel\Desktop";
        public static bool Get(string name, bool def)
        {
            using (var k = Registry.CurrentUser.OpenSubKey(Key))
            {
                var v = k?.GetValue(name);
                return v == null ? def : Convert.ToInt32(v) != 0;
            }
        }
        public static void Set(string name, bool v)
        {
            using (var k = Registry.CurrentUser.CreateSubKey(Key)) k.SetValue(name, v ? 1 : 0, RegistryValueKind.DWord);
        }
    }

    internal static class Native
    {
        [DllImport("user32.dll")] public static extern bool LockWorkStation();
        [DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr h, int msg, IntPtr w, IntPtr l);
        [DllImport("user32.dll")] public static extern bool ReleaseCapture();
        [DllImport("dwmapi.dll")] public static extern int DwmSetWindowAttribute(IntPtr h, int attr, ref int value, int size);
        [DllImport("dwmapi.dll")] public static extern int DwmExtendFrameIntoClientArea(IntPtr h, ref Margins m);
        [StructLayout(LayoutKind.Sequential)] public struct Margins { public int L, R, T, B; }
        public static void DisplayOff() => SendMessage((IntPtr)0xFFFF, 0x0112, (IntPtr)0xF170, (IntPtr)2);
    }

    internal static class Program
    {
        public static int Port = 47110;
        public static string Fingerprint = "";

        [STAThread]
        static void Main(string[] args)
        {
            bool tray = args.Contains("--tray");
            for (int i = 0; i < args.Length - 1; i++) if (args[i] == "--port") int.TryParse(args[i + 1], out Port);
            if (tray && Settings.Get("NoAutostart", false)) return;
            using (var m = new Mutex(true, @"Local\ActionTunnelDesktop", out bool first))
            {
                if (!first)
                {
                    // already running in this session: ask it to show its window
                    using (var ev = EventWaitHandle.OpenExisting(@"Local\ActionTunnelDesktopShow")) ev.Set();
                    return;
                }
                ServicePointManager.SecurityProtocol = SecurityProtocolType.Tls12;
                Application.EnableVisualStyles();
                Application.SetCompatibleTextRenderingDefault(false);
                Application.Run(new TrayContext(tray && Settings.Get("StartMinimised", true)));
            }
        }

        /// <summary>The service publishes its certificate fingerprint in HKLM, which only administrators can write.</summary>
        public static string PinnedFingerprint()
        {
            using (var k = Registry.LocalMachine.OpenSubKey(@"SOFTWARE\ActionTunnel"))
                return (k?.GetValue("CertFP") as string ?? "").Trim().ToLowerInvariant();
        }

        public static string Sha256Hex(byte[] raw)
        {
            using (var h = SHA256.Create()) return string.Concat(h.ComputeHash(raw).Select(b => b.ToString("x2")));
        }
    }

    internal sealed class TrayContext : ApplicationContext
    {
        readonly NotifyIcon icon;
        readonly ToolStripMenuItem status, autostart, minimised;
        MainForm form;
        readonly Helper helper;
        readonly EventWaitHandle showEvent = new EventWaitHandle(false, EventResetMode.AutoReset, @"Local\ActionTunnelDesktopShow");
        public static Icon AppIcon;

        public TrayContext(bool startHidden)
        {
            using (var s = typeof(TrayContext).Assembly.GetManifestResourceStream("ActionTunnel.Desktop.icon.ico"))
                AppIcon = s != null ? new Icon(s) : SystemIcons.Application;
            status = new ToolStripMenuItem("Connecting…") { Enabled = false };
            autostart = new ToolStripMenuItem("Start at sign-in", null, (o, e) => { Settings.Set("NoAutostart", autostart.Checked); autostart.Checked = !autostart.Checked; });
            autostart.Checked = !Settings.Get("NoAutostart", false);
            minimised = new ToolStripMenuItem("Start minimised to the tray", null, (o, e) => { minimised.Checked = !minimised.Checked; Settings.Set("StartMinimised", minimised.Checked); });
            minimised.Checked = Settings.Get("StartMinimised", true);
            var menu = new ContextMenuStrip();
            menu.Items.Add(new ToolStripMenuItem("Open Action Tunnel", null, (o, e) => ShowWindow()) { Font = new Font(SystemFonts.MenuFont, FontStyle.Bold) });
            menu.Items.Add(new ToolStripMenuItem("Open in my browser", null, (o, e) => OpenBrowser()));
            menu.Items.Add(new ToolStripMenuItem("Show setup code (administrator)…", null, (o, e) => ShowSetupCode()));
            menu.Items.Add(new ToolStripSeparator());
            menu.Items.Add(status);
            menu.Items.Add(new ToolStripSeparator());
            menu.Items.Add(autostart);
            menu.Items.Add(minimised);
            menu.Items.Add(new ToolStripSeparator());
            menu.Items.Add(new ToolStripMenuItem("Close the tray app", null, (o, e) => Quit()));
            icon = new NotifyIcon { Icon = AppIcon, Text = "Action Tunnel", ContextMenuStrip = menu, Visible = true };
            icon.DoubleClick += (o, e) => ShowWindow();
            // The marshalling control must get its window handle here, on the UI thread.
            // Created lazily from the helper thread, it belonged to a thread without a
            // message loop: the power countdown opened there and showed "Not Responding".
            marshal.CreateControl();
            var _ = marshal.Handle;
            helper = new Helper(this);
            helper.Start();
            new Thread(() => { while (true) { showEvent.WaitOne(); Ui(ShowWindow); } }) { IsBackground = true }.Start();
            if (!startHidden) ShowWindow();
        }

        readonly Control marshal = new Control();
        public void Ui(Action a)
        {
            if (marshal.InvokeRequired) marshal.BeginInvoke(a); else a();
        }

        public void SetStatus(string s, string tooltip)
        {
            Ui(() =>
            {
                status.Text = s;
                icon.Text = tooltip.Length > 63 ? tooltip.Substring(0, 63) : tooltip;
            });
        }

        public void Toast(string title, string text, ToolTipIcon kind = ToolTipIcon.Info) =>
            Ui(() => icon.ShowBalloonTip(6000, title, text, kind));

        public void ShowWindow()
        {
            if (form == null || form.IsDisposed) form = new MainForm();
            form.Show();
            if (form.WindowState == FormWindowState.Minimized) form.WindowState = FormWindowState.Normal;
            form.Activate();
        }

        static void ShowSetupCode()
        {
            // the code is only readable by administrators; ask Windows for elevation
            try
            {
                var exe = Path.Combine(Path.GetDirectoryName(Application.ExecutablePath) ?? "", "ActionTunnel.exe");
                Process.Start(new ProcessStartInfo(exe, "-show-code") { UseShellExecute = true, Verb = "runas" });
            }
            catch { }
        }

        void OpenBrowser()
        {
            try { Process.Start(new ProcessStartInfo($"https://localhost:{Program.Port}/") { UseShellExecute = true }); } catch { }
        }

        void Quit()
        {
            var r = MessageBox.Show("Close the Action Tunnel tray app?\n\nThe Action Tunnel service keeps running. Until the tray app starts again, remote lock, display off, shut-down countdowns and scripts that run as you are not available.",
                "Action Tunnel", MessageBoxButtons.OKCancel, MessageBoxIcon.Question);
            if (r != DialogResult.OK) return;
            icon.Visible = false;
            helper.Stop();
            Application.Exit();
        }
    }

    internal sealed class MainForm : Form
    {
        readonly WebView2 web = new WebView2 { Dock = DockStyle.Fill };

        public MainForm()
        {
            Text = "Action Tunnel";
            Icon = TrayContext.AppIcon;
            Width = 1360; Height = 900;
            MinimumSize = new Size(420, 560);
            StartPosition = FormStartPosition.CenterScreen;
            BackColor = Color.FromArgb(15, 18, 21);
            // No Windows title bar: the page draws its own (move, minimise, maximise,
            // close). The window keeps a resizable frame, so snapping and resizing work.
            Padding = new Padding(Edge);
            // Shown at once, before the embedded browser exists, so opening the window
            // never shows a blank black frame. It names each step while the window starts.
            splash = new Label
            {
                Dock = DockStyle.Fill, TextAlign = ContentAlignment.MiddleCenter, ForeColor = Color.FromArgb(169, 182, 194),
                BackColor = BackColor, Font = new Font("Segoe UI", 12f), Text = "Action Tunnel\n\nStarting…",
            };
            splash.MouseDown += (o, e) => { if (e.Button == MouseButtons.Left) { Native.ReleaseCapture(); Native.SendMessage(Handle, WM_NCLBUTTONDOWN, (IntPtr)HTCAPTION, IntPtr.Zero); } };
            web.DefaultBackgroundColor = BackColor;
            web.Visible = false;
            Controls.Add(web);
            Controls.Add(splash);
            Load += async (o, e) => await InitAsync();
        }

        readonly Label splash;
        void Step(string text) { if (!splash.IsDisposed) splash.Text = "Action Tunnel\n\n" + text; }

        // ShowPage swaps the splash for the browser once the first page has drawn.
        void ShowPage()
        {
            if (web.Visible) return;
            web.Visible = true;
            splash.Visible = false;
        }

        // A small page with a spinner, shown in the browser while the service is looked for.
        static string Busy(string text) =>
            "<!doctype html><html><body style=\"margin:0;background:#0F1215;color:#A9B6C2;font:15px Segoe UI,system-ui,sans-serif;display:flex;flex-direction:column;gap:16px;align-items:center;justify-content:center;height:100vh\">" +
            "<style>@keyframes s{to{transform:rotate(360deg)}}</style><div style=\"width:28px;height:28px;border:3px solid #2A3540;border-top-color:#55D2F1;border-radius:50%;animation:s .8s linear infinite\"></div>" +
            "<div>" + System.Net.WebUtility.HtmlEncode(text) + "</div></body></html>";

        const int Edge = 5;
        const int WM_NCCALCSIZE = 0x83, WM_NCHITTEST = 0x84, WM_NCLBUTTONDOWN = 0xA1, HTCAPTION = 2;

        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            int round = 2, dark = 1; // Windows 11 rounded corners and a dark frame; ignored elsewhere
            Native.DwmSetWindowAttribute(Handle, 33, ref round, 4);
            Native.DwmSetWindowAttribute(Handle, 20, ref dark, 4);
            var m = new Native.Margins { L = 0, R = 0, T = 1, B = 0 }; // keeps the drop shadow
            Native.DwmExtendFrameIntoClientArea(Handle, ref m);
        }

        protected override void WndProc(ref Message m)
        {
            if (m.Msg == WM_NCCALCSIZE && m.WParam != IntPtr.Zero)
            {
                if (WindowState == FormWindowState.Maximized)
                {
                    // a maximised window overhangs the screen by its frame; keep it on the work area
                    var wa = Screen.FromHandle(Handle).WorkingArea;
                    var r = new int[] { wa.Left, wa.Top, wa.Right, wa.Bottom };
                    Marshal.Copy(r, 0, m.LParam, 4);
                }
                m.Result = IntPtr.Zero; // the whole window is client area
                return;
            }
            if (m.Msg == WM_NCHITTEST)
            {
                base.WndProc(ref m);
                var p = PointToClient(new Point(unchecked((short)(long)m.LParam), unchecked((short)((long)m.LParam >> 16))));
                if (WindowState == FormWindowState.Normal)
                {
                    bool l = p.X < Edge, r = p.X >= ClientSize.Width - Edge, t = p.Y < Edge, b = p.Y >= ClientSize.Height - Edge;
                    int hit = t && l ? 13 : t && r ? 14 : b && l ? 16 : b && r ? 17 : l ? 10 : r ? 11 : t ? 12 : b ? 15 : 0;
                    if (hit != 0) { m.Result = (IntPtr)hit; return; }
                }
                return;
            }
            base.WndProc(ref m);
        }

        protected override void OnResize(EventArgs e)
        {
            base.OnResize(e);
            Padding = new Padding(WindowState == FormWindowState.Maximized ? 0 : Edge);
            try { web.CoreWebView2?.PostWebMessageAsString(WindowState == FormWindowState.Maximized ? "win:maximized" : "win:normal"); } catch { }
        }

        // Window commands from the page's own title bar.
        bool WindowCommand(string msg)
        {
            switch (msg)
            {
                case "win:drag":
                    Native.ReleaseCapture();
                    Native.SendMessage(Handle, WM_NCLBUTTONDOWN, (IntPtr)HTCAPTION, IntPtr.Zero);
                    return true;
                case "win:min": WindowState = FormWindowState.Minimized; return true;
                case "win:max": WindowState = WindowState == FormWindowState.Maximized ? FormWindowState.Normal : FormWindowState.Maximized; return true;
                case "win:close": Hide(); return true;
                case "win:quit": Application.Exit(); return true;
            }
            return false;
        }

        async Task InitAsync()
        {
            try
            {
                CoreWebView2Environment.GetAvailableBrowserVersionString();
            }
            catch
            {
                MessageBox.Show("The Microsoft Edge WebView2 Runtime is not installed, so Action Tunnel opens in your browser instead. Install the runtime from microsoft.com/edge/webview2 for the built-in window.",
                    "Action Tunnel", MessageBoxButtons.OK, MessageBoxIcon.Information);
                try { Process.Start(new ProcessStartInfo($"https://localhost:{Program.Port}/") { UseShellExecute = true }); } catch { }
                Close();
                return;
            }
            Step("Preparing the window…");
            var data = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "ActionTunnel", "WebView2");
            var env = await CoreWebView2Environment.CreateAsync(null, data);
            await web.EnsureCoreWebView2Async(env);
            web.CoreWebView2.NavigationCompleted += (s2, e2) => ShowPage();
            web.CoreWebView2.NavigateToString(Busy("Looking for the Action Tunnel service…"));
            // The node's certificate is its own, made at install. Accept it only when it
            // matches the fingerprint the service reported over the local connection.
            web.CoreWebView2.ServerCertificateErrorDetected += (s, e) =>
            {
                try
                {
                    var cert = e.ServerCertificate.ToX509Certificate2();
                    var fp = Program.Sha256Hex(cert.RawData);
                    var host = new Uri(e.RequestUri).Host;
                    e.Action = (host == "localhost" || host == "127.0.0.1") && fp == Program.Fingerprint
                        ? CoreWebView2ServerCertificateErrorAction.AlwaysAllow
                        : CoreWebView2ServerCertificateErrorAction.Cancel;
                }
                catch { e.Action = CoreWebView2ServerCertificateErrorAction.Cancel; }
            };
            web.CoreWebView2.Settings.AreDevToolsEnabled = false;
            web.CoreWebView2.Settings.IsStatusBarEnabled = false;
            web.CoreWebView2.NewWindowRequested += (s, e) =>
            {
                // downloads and previews open in the user's browser
                e.Handled = true;
                try { Process.Start(new ProcessStartInfo(e.Uri) { UseShellExecute = true }); } catch { }
            };
            web.CoreWebView2.WebMessageReceived += (s, e) => OnPageMessage(e.TryGetWebMessageAsString());
            // The fingerprint comes from the running service; there is nothing to wait for
            // when the service is not installed, so the explanation shows at once.
            if (ServiceState() != "NotInstalled")
                for (int i = 0; i < 20 && string.IsNullOrEmpty(Program.Fingerprint); i++) await Task.Delay(250);
            await OpenOrExplainAsync();
        }

        static bool ServiceAnswers()
        {
            try
            {
                using (var c = new System.Net.Sockets.TcpClient())
                    return c.ConnectAsync("127.0.0.1", Program.Port).Wait(1500) && c.Connected;
            }
            catch { return false; }
        }

        static string ServiceState()
        {
            try
            {
                using (var sc = new System.ServiceProcess.ServiceController("ActionTunnel"))
                    return sc.Status.ToString(); // throws when not installed
            }
            catch { return "NotInstalled"; }
        }

        async Task OpenOrExplainAsync()
        {
            if (await Task.Run(() => ServiceAnswers()))
            {
                try { web.CoreWebView2.NavigateToString(Busy("Opening Action Tunnel…")); } catch { }
                if (string.IsNullOrEmpty(Program.Fingerprint)) Program.Fingerprint = Program.PinnedFingerprint();
                web.CoreWebView2.Navigate($"https://localhost:{Program.Port}/");
                return;
            }
            // Explain instead of showing the browser's "refused to connect" page.
            var state = ServiceState();
            var installer = FindInstaller();
            string title, text, button, action;
            if (state == "NotInstalled")
            {
                title = "Action Tunnel is not installed yet";
                text = "This window shows the Action Tunnel service, which runs in the background and starts with Windows. It has not been installed on this PC. Installing needs administrator rights once.";
                button = installer != null ? "Install now (administrator)" : "";
                action = "install";
                if (installer == null) text += " Run Install.cmd (in the folder above \"app\") as administrator.";
            }
            else
            {
                title = "The Action Tunnel service is not running";
                text = $"The service is installed but its state is {state}. Starting it needs administrator rights. If it stops again, the log is in C:\\ProgramData\\ActionTunnel\\actiontunnel.log (administrators only).";
                button = "Start the service (administrator)";
                action = "start";
            }
            var bar = "<div onmousedown=\"if(event.target===this)chrome.webview.postMessage('win:drag')\" style=\"position:fixed;top:0;left:0;right:0;height:36px;display:flex;justify-content:flex-end;align-items:center;gap:2px;padding:0 4px\">" +
                "<button onclick=\"chrome.webview.postMessage('win:min')\" style=\"background:none;border:0;color:#A9B6C2;width:40px;height:30px;font-size:16px\">&#x2013;</button>" +
                "<button onclick=\"chrome.webview.postMessage('win:close')\" style=\"background:none;border:0;color:#A9B6C2;width:40px;height:30px;font-size:16px\">&#x2715;</button></div>";
            var html = "<!doctype html><html><body style=\"margin:0;background:#0F1215;color:#E8EDF2;font:15px Segoe UI,system-ui,sans-serif;display:flex;align-items:center;justify-content:center;height:100vh\">" + bar +
                "<div style=\"max-width:560px;padding:32px;background:#161B20;border:1px solid #2A3540;border-radius:16px\">" +
                $"<h2 style=\"margin:0 0 12px\">{title}</h2><p style=\"color:#A9B6C2;line-height:1.5\">{text}</p>" +
                (button != "" ? $"<button onclick=\"chrome.webview.postMessage('{action}')\" style=\"background:#55D2F1;color:#091F25;border:0;border-radius:10px;padding:12px 18px;font-weight:600;font-size:15px;cursor:pointer\">{button}</button> " : "") +
                "<button onclick=\"chrome.webview.postMessage('retry')\" style=\"background:#202830;color:#E8EDF2;border:1px solid #2A3540;border-radius:10px;padding:12px 18px;font-size:15px;cursor:pointer\">Try again</button>" +
                "</div></body></html>";
            web.CoreWebView2.NavigateToString(html);
        }

        static string FindInstaller()
        {
            var dir = Path.GetDirectoryName(Application.ExecutablePath) ?? "";
            foreach (var p in new[] { Path.Combine(dir, "Install.cmd"), Path.Combine(Path.GetDirectoryName(dir) ?? "", "Install.cmd") })
                if (File.Exists(p)) return p;
            return null;
        }

        async void OnPageMessage(string msg)
        {
            if (msg != null && msg.StartsWith("win:")) { WindowCommand(msg); return; }
            if (msg != null && msg.StartsWith("rdp:"))
            {
                // only local tunnel addresses opened by the service
                var addr = msg.Substring(4);
                if (System.Text.RegularExpressions.Regex.IsMatch(addr, @"^127\.0\.0\.1:\d{1,5}$"))
                    try { Process.Start(new ProcessStartInfo("mstsc.exe", "/v:" + addr) { UseShellExecute = true }); } catch { }
                return;
            }
            try
            {
                if (msg == "install" && FindInstaller() is string inst)
                    Process.Start(new ProcessStartInfo(inst) { UseShellExecute = true, Verb = "runas", WorkingDirectory = Path.GetDirectoryName(inst) });
                else if (msg == "start")
                    Process.Start(new ProcessStartInfo("sc.exe", "start ActionTunnel") { UseShellExecute = true, Verb = "runas", WindowStyle = ProcessWindowStyle.Hidden });
            }
            catch { /* the user declined the administrator prompt */ }
            // give the service a moment, then look again
            try { web.CoreWebView2.NavigateToString(Busy(msg == "install" ? "Waiting for the installer to finish…" : "Waiting for the service to start…")); } catch { }
            for (int i = 0; i < 60 && !await Task.Run(() => ServiceAnswers()); i++) await Task.Delay(1000);
            await OpenOrExplainAsync();
        }

        protected override void OnFormClosing(FormClosingEventArgs e)
        {
            if (e.CloseReason == CloseReason.UserClosing)
            {
                e.Cancel = true; // minimise to the tray
                Hide();
            }
            base.OnFormClosing(e);
        }
    }

    internal sealed class WarnForm : Form
    {
        readonly Label text = new Label { AutoSize = false, Dock = DockStyle.Top, Height = 64, TextAlign = ContentAlignment.MiddleLeft, Font = new Font("Segoe UI", 11f) };
        readonly TextBox note = new TextBox { Dock = DockStyle.Top, Font = new Font("Segoe UI", 10f), MaxLength = 300 };
        readonly Label hint = new Label { Dock = DockStyle.Top, Height = 22, Text = "Message to whoever asked (optional):", Font = new Font("Segoe UI", 9f), ForeColor = SystemColors.GrayText };
        readonly System.Windows.Forms.Timer timer = new System.Windows.Forms.Timer { Interval = 1000 };
        int left;
        readonly string action, by;
        public bool Cancelled;
        /// <summary>What the person typed when cancelling; sent back to the device that asked (0.6.3).</summary>
        public string Message = "";

        public WarnForm(string action, int seconds, string by)
        {
            this.action = action; this.by = by; left = seconds;
            Text = "Action Tunnel";
            Icon = TrayContext.AppIcon;
            FormBorderStyle = FormBorderStyle.FixedDialog;
            MaximizeBox = MinimizeBox = false;
            TopMost = true;
            StartPosition = FormStartPosition.CenterScreen;
            Width = 520; Height = 250;
            Padding = new Padding(18);
            var row = new FlowLayoutPanel { Dock = DockStyle.Bottom, Height = 46, FlowDirection = FlowDirection.RightToLeft, Padding = new Padding(0, 6, 0, 0) };
            var withMsg = new Button { Text = "Cancel with message", AutoSize = true, Height = 36, Font = new Font("Segoe UI", 10f, FontStyle.Bold), Enabled = false };
            var cancel = new Button { Text = "Cancel", AutoSize = true, Height = 36, Font = new Font("Segoe UI", 10f) };
            cancel.Click += (o, e) => { Cancelled = true; Close(); };
            withMsg.Click += (o, e) => { Cancelled = true; Message = note.Text.Trim(); Close(); };
            // typing stops the countdown, so the PC does not act while someone answers
            note.TextChanged += (o, e) => { withMsg.Enabled = note.Text.Trim().Length > 0; if (!Paused) { Paused = true; timer.Stop(); OnPause?.Invoke(); Draw(); } };
            row.Controls.Add(withMsg);
            row.Controls.Add(cancel);
            Controls.Add(note);
            Controls.Add(hint);
            Controls.Add(text);
            Controls.Add(row);
            AcceptButton = withMsg;
            timer.Tick += (o, e) => { if (--left <= 0) { timer.Stop(); Close(); } Draw(); };
            Draw();
            timer.Start();
        }

        void Draw()
        {
            var verb = action == "hibernate" ? "hibernate" : action == "signout" ? "sign you out" : action == "restart" ? "restart" : action == "shutdown" ? "shut down" : "go to sleep";
            text.Text = Paused
                ? $"{by}.\nPaused while you write. Cancel to keep the PC on; close this window to let it {verb} now."
                : $"{by}.\nThis PC will {verb} in {left} second{(left == 1 ? "" : "s")}.";
        }

        /// <summary>Set once typing started: the countdown waits (the service is told, up to 5 minutes).</summary>
        public bool Paused;
        public event Action OnPause;
    }

    // Helper polls the local service for things only the signed-in session can do.
    internal sealed class Helper
    {
        readonly TrayContext tray;
        readonly HttpClient http;
        readonly JavaScriptSerializer json = new JavaScriptSerializer { MaxJsonLength = 16 << 20 };
        volatile bool running = true;
        WarnForm warn;
        string shownCode = "";

        public Helper(TrayContext t)
        {
            tray = t;
            var h = new HttpClientHandler
            {
                // loopback only: take the certificate's fingerprint from the first answer
                ServerCertificateCustomValidationCallback = (msg, cert, chain, err) =>
                {
                    // pinned to the fingerprint the service published in HKLM: a program that
                    // grabs the port while the service restarts is refused
                    if (msg.RequestUri.Host != "127.0.0.1") return false;
                    var pin = Program.PinnedFingerprint();
                    if (string.IsNullOrEmpty(pin)) return false;
                    Program.Fingerprint = pin;
                    return Program.Sha256Hex(cert.RawData) == pin;
                },
                UseProxy = false
            };
            http = new HttpClient(h) { Timeout = TimeSpan.FromSeconds(40) };
        }

        public void Start() => new Thread(Loop) { IsBackground = true, Name = "helper" }.Start();
        public void Stop() => running = false;

        string Base => $"https://127.0.0.1:{Program.Port}";

        void Loop()
        {
            int session = Process.GetCurrentProcess().SessionId;
            bool connectedOnce = false;
            while (running)
            {
                try
                {
                    var s = http.GetStringAsync($"{Base}/api/local/helper?session={session}").Result;
                    var r = json.Deserialize<Dictionary<string, object>>(s);
                    if (r.TryGetValue("node", out var nodeObj) && nodeObj is Dictionary<string, object> node)
                    {
                        var name = node.TryGetValue("name", out var n) ? n?.ToString() : "";
                        var site = node.TryGetValue("site", out var st) ? st?.ToString() : "";
                        bool setup = node.TryGetValue("setup", out var su) && su is bool b && b;
                        if (setup)
                        {
                            tray.SetStatus("Not set up yet · choose Show setup code", "Action Tunnel · not set up yet");
                            if (shownCode != "shown")
                            {
                                shownCode = "shown";
                                tray.Toast("Set up Action Tunnel", "Open Action Tunnel to create a site, or add this PC from a device already in your site. Right-click the tray icon › Show setup code (needs administrator).");
                            }
                        }
                        else tray.SetStatus($"{name} · {site} · running", $"Action Tunnel · {name}");
                    }
                    connectedOnce = true;
                    if (r.TryGetValue("cmds", out var cmdsObj) && cmdsObj is System.Collections.ArrayList cmds)
                        foreach (Dictionary<string, object> cmd in cmds) Handle(cmd);
                }
                catch
                {
                    tray.SetStatus(connectedOnce ? "The Action Tunnel service is not answering" : "Waiting for the Action Tunnel service…", "Action Tunnel · service not reachable");
                    Thread.Sleep(5000);
                }
            }
        }

        static string Str(Dictionary<string, object> d, string k) => d.TryGetValue(k, out var v) && v != null ? v.ToString() : "";

        void Result(string id, string result)
        {
            try
            {
                var body = json.Serialize(new Dictionary<string, string> { { "id", id }, { "result", result } });
                http.PostAsync($"{Base}/api/local/helper", new StringContent(body, Encoding.UTF8, "application/json")).Wait();
            }
            catch { }
        }

        void Handle(Dictionary<string, object> c)
        {
            var id = Str(c, "id");
            switch (Str(c, "type"))
            {
                case "toast":
                    tray.Toast("Action Tunnel", Str(c, "text"));
                    break;
                case "warn":
                    int secs = int.TryParse(Str(c, "seconds"), out var x) ? x : 30;
                    tray.Ui(() =>
                    {
                        warn?.Close();
                        warn = new WarnForm(Str(c, "action"), secs, Str(c, "text"));
                        warn.OnPause += () => Task.Run(() => Result(id, "paused"));
                        warn.FormClosed += (o, e) =>
                        {
                            var f = (WarnForm)o;
                            if (f.Cancelled) { var m = f.Message; Task.Run(() => Result(id, m == "" ? "cancelled" : "cancelled:" + m)); }
                            else if (f.Paused) Task.Run(() => Result(id, "go")); // closed after pausing: go ahead now
                        };
                        warn.Show();
                        warn.Activate();
                    });
                    break;
                case "warn-close": // the PC slept and woke: the countdown is over
                    tray.Ui(() => { warn?.Close(); warn = null; });
                    break;
                case "warn-cancel":
                    tray.Ui(() => { warn?.Close(); warn = null; });
                    tray.Toast("Action Tunnel", "The pending power action was cancelled.");
                    break;
                case "lock":
                    Native.LockWorkStation();
                    break;
                case "displayoff":
                    tray.Ui(Native.DisplayOff);
                    break;
                case "launch":
                    Launch(Str(c, "exe"), Str(c, "cmd"));
                    break;
                case "open":
                    var oid = id;
                    Task.Run(() => Result(oid, OpenFile(Str(c, "exe"))));
                    break;
                case "install-pawnio":
                    Task.Run(() => InstallPawnIO(Str(c, "exe")));
                    break;
                case "script":
                    var sid = id;
                    Task.Run(() => Result(sid, RunScript(Str(c, "shell"), Str(c, "body"), c.TryGetValue("env", out var e) ? e as Dictionary<string, object> : null)));
                    break;
            }
        }

        // Downloads PawnIO's official installer and starts it. Windows shows its
        // administrator prompt with the publisher's name; the person at the PC decides.
        void InstallPawnIO(string url)
        {
            if (!url.StartsWith("https://github.com/namazso/PawnIO.Setup/", StringComparison.Ordinal)) return;
            var file = Path.Combine(Path.GetTempPath(), "PawnIO_setup.exe");
            try
            {
                tray.Toast("Action Tunnel", "Downloading the PawnIO sensor driver installer…");
                using (var h = new HttpClient { Timeout = TimeSpan.FromMinutes(5) })
                {
                    h.DefaultRequestHeaders.UserAgent.ParseAdd("ActionTunnel");
                    var b = h.GetByteArrayAsync(url).Result;
                    File.WriteAllBytes(file, b);
                }
                Process.Start(new ProcessStartInfo(file) { UseShellExecute = true, Verb = "runas" });
            }
            catch (Exception e)
            {
                tray.Toast("Action Tunnel", "PawnIO could not be installed: " + (e.InnerException ?? e).Message + " Download it from pawnio.eu instead.", ToolTipIcon.Warning);
            }
        }

        static void Launch(string exe, string cmd)
        {
            try
            {
                // strip the program from the command line to get the arguments
                var args = cmd.TrimStart();
                if (args.StartsWith("\"")) { int i = args.IndexOf('"', 1); args = i > 0 ? args.Substring(i + 1) : ""; }
                else { int i = args.IndexOf(' '); args = i > 0 ? args.Substring(i + 1) : ""; }
                Process.Start(new ProcessStartInfo(exe, args.Trim()) { UseShellExecute = false, WorkingDirectory = Path.GetDirectoryName(exe) ?? "" });
            }
            catch { }
        }

        [DllImport("shlwapi.dll", CharSet = CharSet.Unicode)]
        static extern int AssocQueryString(int flags, int str, string assoc, string extra, StringBuilder outBuf, ref uint outLen);

        /// <summary>The program Windows opens a file type with (".pdf" → C:\...\Acrobat.exe), or "".</summary>
        static string Handler(string ext)
        {
            uint n = 1024; var sb = new StringBuilder((int)n);
            return AssocQueryString(0x40 /* ASSOCF_NOTRUNCATE */, 2 /* ASSOCSTR_EXECUTABLE */, ext, null, sb, ref n) == 0 ? sb.ToString() : "";
        }

        /// <summary>
        /// Opens a file on this desktop as a double-click would: a document in its app,
        /// a program by starting it (Windows shows its own prompt if it asks for
        /// administrator rights). Answers which process opened, as JSON, so whoever asked
        /// can close it again.
        /// </summary>
        string OpenFile(string path)
        {
            var ser = new JavaScriptSerializer();
            try
            {
                if (!File.Exists(path)) return ser.Serialize(new Dictionary<string, object> { { "error", "the file is not there" } });
                var started = DateTime.Now.AddSeconds(-1);
                var p = Process.Start(new ProcessStartInfo(path) { UseShellExecute = true, WorkingDirectory = Path.GetDirectoryName(path) ?? "" });
                tray.Toast("Action Tunnel", "Opened " + Path.GetFileName(path) + " (asked from another device)");
                Process found = null;
                if (p != null) { try { p.WaitForInputIdle(4000); } catch { } found = p; }
                else
                {
                    // the file went to an app that was already running, or a launcher that
                    // handed it on: the newest process of the file type's program
                    var exe = Handler(Path.GetExtension(path));
                    var name = Path.GetFileNameWithoutExtension(exe);
                    Thread.Sleep(2500);
                    if (name != "")
                        found = Process.GetProcessesByName(name).OrderByDescending(x => { try { return x.StartTime; } catch { return DateTime.MinValue; } }).FirstOrDefault();
                }
                var o = new Dictionary<string, object> { { "file", Path.GetFileName(path) } };
                if (found != null)
                {
                    try { found.Refresh(); } catch { }
                    bool isNew = false; try { isNew = found.StartTime >= started; } catch { }
                    o["pid"] = SafeId(found); o["name"] = SafeName(found); o["new"] = isNew;
                    try { o["title"] = found.MainWindowTitle; } catch { }
                    try { o["exited"] = found.HasExited; } catch { }
                }
                return ser.Serialize(o);
            }
            catch (System.ComponentModel.Win32Exception e) when (e.NativeErrorCode == 1223)
            {
                return ser.Serialize(new Dictionary<string, object> { { "error", "the person at the PC said no to the Windows prompt" } });
            }
            catch (Exception e) { return ser.Serialize(new Dictionary<string, object> { { "error", "could not open it: " + e.Message } }); }
        }

        static int SafeId(Process p) { try { return p.Id; } catch { return 0; } }
        static string SafeName(Process p) { try { return p.ProcessName + ".exe"; } catch { return ""; } }

        static string RunScript(string shell, string body, Dictionary<string, object> env)
        {
            var ext = shell == "cmd" ? ".cmd" : ".ps1";
            var file = Path.Combine(Path.GetTempPath(), "at-script-" + Guid.NewGuid().ToString("N") + ext);
            try
            {
                File.WriteAllText(file, ext == ".ps1" ? "[Console]::OutputEncoding=[Text.Encoding]::UTF8\r\n" + body : body, new UTF8Encoding(ext == ".ps1"));
                var psi = ext == ".ps1"
                    ? new ProcessStartInfo("powershell.exe", $"-NoProfile -NonInteractive -ExecutionPolicy Bypass -File \"{file}\"")
                    : new ProcessStartInfo("cmd.exe", $"/c \"{file}\"");
                psi.UseShellExecute = false; psi.CreateNoWindow = true;
                psi.RedirectStandardOutput = true; psi.RedirectStandardError = true;
                psi.StandardOutputEncoding = Encoding.UTF8;
                if (env != null) foreach (var kv in env) psi.EnvironmentVariables[kv.Key] = kv.Value?.ToString() ?? "";
                using (var p = Process.Start(psi))
                {
                    var outTask = p.StandardOutput.ReadToEndAsync();
                    var errTask = p.StandardError.ReadToEndAsync();
                    if (!p.WaitForExit(30 * 60 * 1000)) { try { p.Kill(); } catch { } return "the script ran too long and was stopped"; }
                    return outTask.Result + errTask.Result;
                }
            }
            catch (Exception e) { return "could not run the script: " + e.Message; }
            finally { try { File.Delete(file); } catch { } }
        }
    }
}
