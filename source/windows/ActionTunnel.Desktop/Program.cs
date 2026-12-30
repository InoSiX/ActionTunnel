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
        [DllImport("user32.dll")] public static extern bool AllowSetForegroundWindow(int processId);
        [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int cmd);
        [DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr h, int msg, IntPtr w, IntPtr l);
        [DllImport("user32.dll")] public static extern bool ReleaseCapture();
        [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int cx, int cy, uint flags);
        [DllImport("user32.dll")] public static extern bool IsZoomed(IntPtr h);
        [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
        [DllImport("dwmapi.dll")] public static extern int DwmSetWindowAttribute(IntPtr h, int attr, ref int value, int size);
        [DllImport("dwmapi.dll")] public static extern int DwmExtendFrameIntoClientArea(IntPtr h, ref Margins m);
        [StructLayout(LayoutKind.Sequential)] public struct Margins { public int L, R, T, B; }
        // see-through background behind the page (0.6.9): the desktop shows through where the page is transparent
        [StructLayout(LayoutKind.Sequential)] public struct AccentPolicy { public int AccentState, AccentFlags, GradientColor, AnimationId; }
        [StructLayout(LayoutKind.Sequential)] public struct WinCompAttrData { public int Attribute; public IntPtr Data; public int SizeOfData; }
        [DllImport("user32.dll")] public static extern int SetWindowCompositionAttribute(IntPtr h, ref WinCompAttrData d);
        // 0.8.8: tells the taskbar a window is full screen, so it stays out of the way (as browsers do);
        // a window that only covers its monitor is not always taken for full screen and the taskbar stayed on top
        [ComImport, Guid("602D4995-B13A-429b-A66E-1935E44F4317"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        interface ITaskbarList2 { void HrInit(); void AddTab(IntPtr h); void DeleteTab(IntPtr h); void ActivateTab(IntPtr h); void SetActiveAlt(IntPtr h); void MarkFullscreenWindow(IntPtr h, [MarshalAs(UnmanagedType.Bool)] bool on); }
        [ComImport, Guid("56FDF344-FD6D-11d0-958A-006097C9A090")] class TaskbarList { }
        public static void MarkFullScreen(IntPtr h, bool on)
        {
            try { var t = (ITaskbarList2)new TaskbarList(); t.HrInit(); t.MarkFullscreenWindow(h, on); Marshal.ReleaseComObject(t); } catch { }
        }
        [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, int msg, IntPtr w, IntPtr l);
        static NativeWindow displayOffWindow;
        // WM_SYSCOMMAND / SC_MONITORPOWER goes once, to a hidden window of our own. Broadcast to every
        // window it was repeated by each one, and a monitor that woke while entering standby kept flickering.
        // Call on the UI thread.
        public static void DisplayOff()
        {
            if (displayOffWindow == null)
            {
                displayOffWindow = new NativeWindow();
                displayOffWindow.CreateHandle(new CreateParams());
            }
            PostMessage(displayOffWindow.Handle, 0x0112, (IntPtr)0xF170, (IntPtr)2);
        }

        // Authenticode verification (WinVerifyTrust with WINTRUST_ACTION_GENERIC_VERIFY_V2)
        [StructLayout(LayoutKind.Sequential)]
        struct WINTRUST_FILE_INFO
        {
            public uint cbStruct;
            public IntPtr pcwszFilePath;
            public IntPtr hFile;
            public IntPtr pgKnownSubject;
        }
        [StructLayout(LayoutKind.Sequential)]
        struct WINTRUST_DATA
        {
            public uint cbStruct;
            public IntPtr pPolicyCallbackData;
            public IntPtr pSIPClientData;
            public uint dwUIChoice;
            public uint fdwRevocationChecks;
            public uint dwUnionChoice;
            public IntPtr pFile;
            public uint dwStateAction;
            public IntPtr hWVTStateData;
            public IntPtr pwszURLReference;
            public uint dwProvFlags;
            public uint dwUIContext;
        }
        [DllImport("wintrust.dll", ExactSpelling = true, SetLastError = false, CharSet = CharSet.Unicode)]
        static extern uint WinVerifyTrust(IntPtr hwnd, ref Guid pgActionID, ref WINTRUST_DATA pWVTData);

        public static bool VerifyAuthenticode(string filePath)
        {
            var action = new Guid("00AAC56B-CD44-11d0-8CC2-00C04FC295EE"); // WINTRUST_ACTION_GENERIC_VERIFY_V2
            IntPtr pathPtr = IntPtr.Zero, filePtr = IntPtr.Zero;
            var data = new WINTRUST_DATA();
            bool opened = false;
            try
            {
                pathPtr = Marshal.StringToCoTaskMemUni(filePath);
                var fileInfo = new WINTRUST_FILE_INFO
                {
                    cbStruct = (uint)Marshal.SizeOf(typeof(WINTRUST_FILE_INFO)),
                    pcwszFilePath = pathPtr
                };
                filePtr = Marshal.AllocHGlobal(Marshal.SizeOf(typeof(WINTRUST_FILE_INFO)));
                Marshal.StructureToPtr(fileInfo, filePtr, false);
                data = new WINTRUST_DATA
                {
                    cbStruct = (uint)Marshal.SizeOf(typeof(WINTRUST_DATA)),
                    dwUIChoice = 2, // WTD_UI_NONE
                    fdwRevocationChecks = 0, // WTD_REVOKE_NONE
                    dwUnionChoice = 1, // WTD_CHOICE_FILE
                    pFile = filePtr,
                    dwStateAction = 1, // WTD_STATEACTION_VERIFY
                    dwProvFlags = 0,
                    dwUIContext = 0
                };
                uint res = WinVerifyTrust(new IntPtr(-1), ref action, ref data);
                opened = true;
                return res == 0;
            }
            catch { return false; }
            finally
            {
                if (opened)
                {
                    try
                    {
                        data.dwStateAction = 2; // WTD_STATEACTION_CLOSE
                        WinVerifyTrust(new IntPtr(-1), ref action, ref data);
                    }
                    catch { }
                }
                if (filePtr != IntPtr.Zero) Marshal.FreeHGlobal(filePtr);
                if (pathPtr != IntPtr.Zero) Marshal.FreeCoTaskMem(pathPtr);
            }
        }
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
            if (args.Contains("--rtc-agent")) { RunRtcAgent(args); return; }
            if (tray && Settings.Get("NoAutostart", false)) return;
            // 0.8.2: "Restart the app" (after a video decoding change): wait for the old copy and
            // its browser to end, so the new one starts a fresh browser that reads the new setting
            var rl = Array.IndexOf(args, "--relaunch");
            if (rl >= 0 && rl < args.Length - 1 && int.TryParse(args[rl + 1], out var oldPid)) Relaunch.WaitFor(oldPid);
            TaskbarId.UseForApp(); // before any window
            if (args.Contains("--stamp-links")) { DeskShortcuts.StampAppLinks(); return; } // the installer
            var shortcut = DeskShortcuts.FromArgs(args); // a desktop icon: open that screen only
            var from = Cursor.Position; // on the monitor whose icon was just clicked
            using (var m = new Mutex(true, @"Local\ActionTunnelDesktop", out bool first))
            {
                if (!first)
                {
                    if (shortcut != null) { DeskShortcuts.Hand(shortcut, from); return; }
                    // already running in this session: ask it to show its window, and let it come to the
                    // front; without this Windows leaves it behind the pop-outs that are open
                    Native.AllowSetForegroundWindow(-1);
                    using (var ev = EventWaitHandle.OpenExisting(@"Local\ActionTunnelDesktopShow")) ev.Set();
                    return;
                }
                ServicePointManager.SecurityProtocol = SecurityProtocolType.Tls12;
                // the remote-screen WebSocket to this PC's service (0.6.8): pin 127.0.0.1:Port only;
                // normal OS TLS validation for everything else (and never accept an HKCU-trusted cert for the local service)
                ServicePointManager.ServerCertificateValidationCallback = (o, cert, chain, err) =>
                {
                    var req = o as HttpWebRequest;
                    var u = req?.Address ?? req?.RequestUri;
                    if (u == null) return err == System.Net.Security.SslPolicyErrors.None || MatchesPin(cert); // no address known: as before
                    if (IsLocalServiceUri(u)) return MatchesPin(cert);
                    return err == System.Net.Security.SslPolicyErrors.None;
                };
                Application.EnableVisualStyles();
                Application.SetCompatibleTextRenderingDefault(false);
                // 0.8.8: how the app ended, next to its browser's log (webview2.log)
                AppDomain.CurrentDomain.UnhandledException += (o, e) => WebViewDiag.Log("UNHANDLED " + e.ExceptionObject);
                Application.ThreadException += (o, e) => WebViewDiag.Log("UI thread exception " + e.Exception);
                Microsoft.Win32.SystemEvents.SessionEnding += (o, e) => WebViewDiag.Log("Windows session ending: " + e.Reason);
                WebViewDiag.Log("tray app started");
                // the default output back, if the app ended while a viewer listened through VB-CABLE
                System.Threading.Tasks.Task.Run(() => VirtualSpeaker.RestoreLeftover());
                try
                {
                    using (var ctx = new TrayContext(shortcut != null || tray && Settings.Get("StartMinimised", true)))
                    {
                        if (shortcut != null) ctx.OpenPop(DeskShortcuts.Route(shortcut), from);
                        Application.Run(ctx);
                    }
                }
                finally { LocalPlayer.Stop(); }
                WebViewDiag.Log("tray app exiting");
            }
        }

        static bool IsLocalServiceUri(Uri u) => u != null && u.Host == "127.0.0.1" && u.Port == Port;

        static bool MatchesPin(X509Certificate cert)
        {
            if (cert == null) return false;
            var pin = PinnedFingerprint();
            return pin != "" && Sha256Hex(cert.GetRawCertData()) == pin;
        }

        /// <summary>
        /// The remote screen's agent (0.7.0): started by the service as SYSTEM in the console
        /// session for one viewer; captures and controls the screen, including programs run as
        /// administrator and the sign-in screen, and ends with the session. Arguments:
        /// --rtc-agent --sid ID --port N --opts BASE64(JSON) --viewer BASE64(name).
        /// </summary>
        static void RunRtcAgent(string[] args)
        {
            AppDomain.CurrentDomain.UnhandledException += (o, e) => WebViewDiag.Log("UNHANDLED (rtc-agent) " + e.ExceptionObject);
            string A(string k) { var i = Array.IndexOf(args, k); return i >= 0 && i < args.Length - 1 ? args[i + 1] : ""; }
            string B64(string v) { try { return Encoding.UTF8.GetString(Convert.FromBase64String(v)); } catch { return ""; } }
            ServicePointManager.SecurityProtocol = SecurityProtocolType.Tls12;
            ServicePointManager.ServerCertificateValidationCallback = (o, cert, chain, err) =>
            {
                var req = o as HttpWebRequest;
                var u = req?.Address ?? req?.RequestUri;
                return (u == null || IsLocalServiceUri(u)) && MatchesPin(cert);
            };
            var st = new RtcStreamer(A("--sid"), Port, B64(A("--opts")), B64(A("--viewer"))) { Agent = true };
            try { st.RunAsync(null).Wait(); } catch { }
        }

        static readonly object envLock = new object();
        static Task<CoreWebView2Environment> env, envHw;
        /// <summary>The graphics card decodes video unless that was turned off.</summary>
        public static bool HwDecodeOn => WinStore.Get("app", "hwdecode") != "0";
        /// <summary>Browser profile: default (the main window) or isolated WebView2-hw for video pop-outs.</summary>
        public static Task<CoreWebView2Environment> EnvAsync(bool hw = false)
        {
            lock (envLock)
            {
                ref var slot = ref (hw ? ref envHw : ref env);
                if (slot == null || slot.IsFaulted || slot.IsCanceled)
                {
                    var folder = hw ? "WebView2-hw" : "WebView2";
                    var data = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "ActionTunnel", folder);
                    // Leave WebRtcAllowH265Receive off: WebView2 159's page process crashes (access violation) on an
                    // H.265 video track. The remote screen takes H.265 on a data channel instead (rtcDc265 in the web app)
                    var args = hw || HwDecodeOn ? "" : "--disable-accelerated-video-decode";
                    var opts = new CoreWebView2EnvironmentOptions(args);
                    WebViewDiag.Log($"creating environment {folder} (hardware video decoding {(hw ? "on" : "off")})");
                    var task = CoreWebView2Environment.CreateAsync(null, data, opts);
                    slot = task;
                    task.ContinueWith(t =>
                    {
                        if (t.Status == TaskStatus.RanToCompletion) WebViewDiag.Watch(t.Result, args);
                        else
                        {
                            WebViewDiag.Log("environment failed: " + t.Exception?.GetBaseException().Message);
                            lock (envLock) { if (hw && ReferenceEquals(envHw, t)) envHw = null; else if (!hw && ReferenceEquals(env, t)) env = null; }
                        }
                    });
                }
                return slot;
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
        readonly Font boldMenuFont;
        readonly ToolStripMenuItem status, autostart, minimised;
        MainForm form;
        readonly Helper helper;
        ClipWindow clip;
        readonly EventWaitHandle showEvent = new EventWaitHandle(false, EventResetMode.AutoReset, @"Local\ActionTunnelDesktopShow");
        readonly EventWaitHandle openEvent = new EventWaitHandle(false, EventResetMode.AutoReset, DeskShortcuts.OpenEvent);
        public static Icon AppIcon;
        public static TrayContext Current;
        ToolStripMenuItem stopShare;
        ViewerTab viewerTab;
        System.Windows.Forms.Timer viewerTimer;
        /// <summary>Shows "Stop screen sharing" while someone sees this screen.</summary>
        public void RtcChanged() => Ui(() => { ShowStopShare(); RtcDrop.Viewers(RtcStreamer.Controllers()); });

        string sharing = "", tooltip = "Action Tunnel";
        Icon liveIcon;

        void ShowStopShare()
        {
            var n = RtcStreamer.People;
            stopShare.Visible = n > 0 || sharing != "";
            stopShare.Text = sharing == "camera" && n == 0 ? "Stop sending my camera (voice)" : sharing != "" && n == 0 ? "Stop sharing my screen (voice)" : n > 1 ? $"Stop screen sharing ({n} viewers)" : "Stop screen sharing";
        }

        /// <summary>A window's page started or stopped sending the screen or camera in voice: the tray
        /// icon gets a red dot and the tab at the screen's edge shows, window minimised or not.</summary>
        public void ShareChanged() => Ui(() =>
        {
            var kinds = Application.OpenForms.OfType<WebForm>().Where(f => !f.IsDisposed).Select(f => f.Sharing).ToList();
            sharing = kinds.Contains("screen") ? "screen" : kinds.Contains("camera") ? "camera" : "";
            if (liveIcon == null) liveIcon = LiveIcon(AppIcon);
            icon.Icon = sharing == "" ? AppIcon : liveIcon;
            ShowTooltip();
            ShowStopShare();
            viewerTab?.SetSharing(sharing);
        });

        static Icon LiveIcon(Icon from)
        {
            using (var bm = new Bitmap(32, 32))
            {
                using (var g = Graphics.FromImage(bm))
                {
                    g.SmoothingMode = System.Drawing.Drawing2D.SmoothingMode.AntiAlias;
                    using (var small = new Icon(from, 32, 32)) g.DrawIcon(small, new Rectangle(0, 0, 32, 32));
                    g.FillEllipse(Brushes.White, 12, 12, 20, 20);
                    g.FillEllipse(Brushes.Red, 14, 14, 17, 17);
                }
                return Icon.FromHandle(bm.GetHicon()); // made once, lives as long as the app
            }
        }

        void ShowTooltip()
        {
            var t = sharing == "screen" ? "Action Tunnel · SHARING YOUR SCREEN" : sharing == "camera" ? "Action Tunnel · your camera is on" : tooltip;
            icon.Text = t.Length > 63 ? t.Substring(0, 63) : t;
        }

        void StopAllSharing()
        {
            foreach (var f in Application.OpenForms.OfType<WebForm>().ToList()) f.StopSharing();
        }
        public static bool Quitting;
        readonly Dictionary<string, PopForm> pops = new Dictionary<string, PopForm>();
        readonly Dictionary<string, DsmForm> dsms = new Dictionary<string, DsmForm>();
        readonly DateTime startedUtc = DateTime.UtcNow;
        readonly string updateFlagPath = Path.Combine(Path.GetDirectoryName(Application.ExecutablePath) ?? "", "quit-for-update");
        DateTime ignoredFlagUtc = DateTime.MinValue;
        FileSystemWatcher updateWatcher;
        System.Windows.Forms.Timer updateTimer;

        public TrayContext(bool startHidden)
        {
            Current = this;
            using (var s = typeof(TrayContext).Assembly.GetManifestResourceStream("ActionTunnel.Desktop.icon.ico"))
                AppIcon = s != null ? new Icon(s) : SystemIcons.Application;
            status = new ToolStripMenuItem("Connecting…") { Enabled = false };
            autostart = new ToolStripMenuItem("Start at sign-in", null, (o, e) => { Settings.Set("NoAutostart", autostart.Checked); autostart.Checked = !autostart.Checked; });
            autostart.Checked = !Settings.Get("NoAutostart", false);
            minimised = new ToolStripMenuItem("Start minimised to the tray", null, (o, e) => { minimised.Checked = !minimised.Checked; Settings.Set("StartMinimised", minimised.Checked); });
            minimised.Checked = Settings.Get("StartMinimised", true);
            boldMenuFont = new Font(SystemFonts.MenuFont, FontStyle.Bold);
            var menu = new ContextMenuStrip();
            menu.Items.Add(new ToolStripMenuItem("Open Action Tunnel", null, (o, e) => ShowWindow()) { Font = boldMenuFont });
            menu.Items.Add(new ToolStripMenuItem("Open in my browser", null, (o, e) => OpenBrowser()));
            menu.Items.Add(new ToolStripMenuItem("Send clipboard to my devices (Ctrl+Alt+C)", null, (o, e) => clip.SendNow()));
            menu.Items.Add(new ToolStripMenuItem("Show setup code (administrator)…", null, (o, e) => ShowSetupCode()));
            menu.Items.Add(new ToolStripMenuItem("Restart Action Tunnel (administrator)", null, (o, e) => RestartService()));
            stopShare = new ToolStripMenuItem("Stop screen sharing", null, (o, e) => { StopAllSharing(); RtcStreamer.StopAll(); helper?.StopAgents(); }) { Visible = false, ForeColor = Color.Firebrick, Font = boldMenuFont };
            menu.Items.Insert(0, stopShare);
            menu.Items.Add(new ToolStripSeparator());
            menu.Items.Add(status);
            menu.Items.Add(new ToolStripSeparator());
            menu.Items.Add(autostart);
            menu.Items.Add(minimised);
            menu.Items.Add(new ToolStripSeparator());
            menu.Items.Add(new ToolStripMenuItem("Restart the tray app", null, (o, e) => Restart()));
            menu.Items.Add(new ToolStripMenuItem("Close the tray app", null, (o, e) => Quit()));
            icon = new NotifyIcon { Icon = AppIcon, Text = "Action Tunnel", ContextMenuStrip = menu, Visible = true };
            icon.DoubleClick += (o, e) => ShowWindow();
            icon.BalloonTipClicked += (o, e) =>
            {
                if (toastPage == "") return;
                ShowWindow();
                form?.OpenPage(toastPage);
            };
            // The marshalling control must get its window handle here, on the UI thread.
            // Created lazily from the helper thread, it belonged to a thread without a
            // message loop: the power countdown opened there and showed "Not Responding".
            marshal.CreateControl();
            var _ = marshal.Handle;
            helper = new Helper(this);
            clip = new ClipWindow(helper);
            helper.Start();
            // the quiet tab that shows who is viewing this screen (WebRTC and VNC)
            viewerTab = new ViewerTab(AppIcon, async () => { StopAllSharing(); RtcStreamer.StopAll(); helper.StopAgents(); try { await helper.StopViewersAsync(); } catch { } });
            var viewing = false;
            viewerTimer = new System.Windows.Forms.Timer { Interval = 2000 };
            viewerTimer.Tick += async (o, e) =>
            {
                if (viewing) return;
                viewing = true;
                try { viewerTab.Update(await helper.ViewersAsync()); }
                catch { viewerTab.Update(new List<ViewerInfo>()); }
                finally { viewing = false; }
            };
            viewerTimer.Start();
            new Thread(() =>
            {
                try
                {
                    var waits = new WaitHandle[] { showEvent, openEvent };
                    while (!Quitting)
                    {
                        var which = WaitHandle.WaitAny(waits);
                        if (Quitting) break;
                        if (which == 0) Ui(ShowWindow);
                        else foreach (var x in DeskShortcuts.Take()) OpenPop(DeskShortcuts.Route(x.Key), x.Value);
                    }
                }
                catch { }
            }) { IsBackground = true }.Start();
            StartUpdateWatch();
            System.Threading.Tasks.Task.Run(() => { DeskShortcuts.Refresh(); DeskShortcuts.StampAppLinks(); });
            if (!startHidden) ShowWindow();
            // pop-out windows that were open when the app last closed
            foreach (var r in WinStore.Get("pops", "open").Split(new[] { '\n' }, StringSplitOptions.RemoveEmptyEntries)) OpenPop(r);
        }

        /// <summary>Opens (or brings forward) a pop-out such as "monitor/&lt;device&gt;".</summary>
        // OpenMain shows the main window on a page asked for by a pop-out.
        public void OpenMain(string page)
        {
            Ui(() => { ShowWindow(); form?.OpenPage(page); });
        }

        public void OpenPop(string route, Point? from = null)
        {
            route = (route ?? "").Trim();
            if (!System.Text.RegularExpressions.Regex.IsMatch(route, @"^[a-z]+(/[A-Za-z0-9_.\-]+){0,3}$")) return;
            Ui(() =>
            {
                if (pops.TryGetValue(route, out var f) && !f.IsDisposed && !f.Ending) { f.Show(); if (f.WindowState == FormWindowState.Minimized) f.WindowState = FormWindowState.Normal; f.Activate(); return; }
                f = new PopForm(route, from);
                pops[route] = f;
                f.Show();
                SavePops();
            });
        }

        /// <summary>
        /// A pop-out went over to another route. If that route has a window already, it comes
        /// forward and this one closes.
        /// </summary>
        public void MovePop(PopForm form, string to)
        {
            if (!System.Text.RegularExpressions.Regex.IsMatch(to, @"^screen/[A-Za-z0-9_.\-]+/-?\d+$")) return;
            Ui(() =>
            {
                if (pops.TryGetValue(to, out var other) && other != form && !other.IsDisposed && !other.Ending)
                {
                    OpenPop(to);
                    form.Close();
                    return;
                }
                foreach (var k in pops.Where(x => x.Value == form).Select(x => x.Key).ToList()) pops.Remove(k);
                pops[to] = form;
                form.SetRoute(to);
                SavePops();
            });
        }

        public void ReopenPop(string route)
        {
            route = (route ?? "").Trim();
            if (route == "") return;
            Ui(() =>
            {
                if (pops.TryGetValue(route, out var old) && !old.IsDisposed && !old.Ending)
                {
                    pops.Remove(route);
                    old.Close();
                }
                var f = new PopForm(route);
                pops[route] = f;
                f.Show();
                SavePops();
            });
        }

        public CoreWebView2 MainCore => form?.CoreWeb;

        public void SyncHwDec(bool on)
        {
            Ui(async () =>
            {
                try
                {
                    var c = MainCore;
                    if (c != null) await c.ExecuteScriptAsync($"try{{localStorage.setItem('at_hwdec','{(on ? "1" : "0")}')}}catch(e){{}}");
                }
                catch { }
            });
        }

        public void PadChannel(WebForm from, string json) => Ui(() =>
        {
            foreach (var f in Application.OpenForms.OfType<WebForm>().ToList())
                if (f != from && (f is MainForm || f is PopForm)) f.PostPage("padch:" + json);
        });

        public void PopClosed(string route, PopForm form)
        {
            // a window still blanking its page can close after a new one for the same route opened
            if (pops.TryGetValue(route, out var cur) && cur != form) return;
            pops.Remove(route); SavePops();
        }
        void SavePops() => WinStore.Set("pops", "open", string.Join("\n", pops.Keys.Where(k => !k.StartsWith("media/") && !k.StartsWith("site/") && !k.StartsWith("screen/") && !k.StartsWith("shortcut/") && !k.StartsWith("shell/") && !k.StartsWith("watch/") && !k.StartsWith("usbpad/") && k != "dupes" && k != "sharepick"))); // viewers and transient pickers are not reopened at the next start

        /// <summary>The page asks for a DSM window: {"url":…,"title":…,"node":…}.</summary>
        public void OpenDsm(string payload)
        {
            try
            {
                var d = new JavaScriptSerializer().Deserialize<Dictionary<string, object>>(payload);
                var url = d.TryGetValue("url", out var u) ? u?.ToString() ?? "" : "";
                var title = d.TryGetValue("title", out var t) ? t?.ToString() ?? "DSM" : "DSM";
                var node = d.TryGetValue("node", out var n) ? n?.ToString() ?? "dsm" : "dsm";
                // 0.7.6: one window per page, not per device. An addon (the ASUS router) hosted on the
                // NAS had the NAS's key, so opening DSM brought the router's window to the front.
                var key = d.TryGetValue("key", out var k) && !string.IsNullOrEmpty(k?.ToString()) ? k.ToString() : node + "|" + url;
                var insecure = d.TryGetValue("insecure", out var ins) && ins is bool b && b;
                var icon = d.TryGetValue("icon", out var ic) ? PopIcons.Named(ic?.ToString()) : null;
                OpenDsmUrl(url, title, key, insecure, icon);
            }
            catch { }
        }

        public void OpenDsmUrl(string url, string title, string key, bool insecure = false, string icon = null)
        {
            if (!Uri.TryCreate(url, UriKind.Absolute, out var u) || (u.Scheme != "https" && u.Scheme != "http")) return;
            Ui(() =>
            {
                if (dsms.TryGetValue(key, out var f) && !f.IsDisposed && !f.Ending) { f.Show(); if (f.WindowState == FormWindowState.Minimized) f.WindowState = FormWindowState.Normal; f.Activate(); return; }
                f = new DsmForm(url, title, key, insecure, icon);
                dsms[key] = f;
                var mine = f;
                f.FormClosed += (o, e) => { if (dsms.TryGetValue(key, out var cur) && cur == mine) dsms.Remove(key); };
                f.Show();
            });
        }

        /// <summary>Restarts the Windows service (Windows asks for administrator rights), then reloads the windows.</summary>
        void RestartService()
        {
            try
            {
                var p = Process.Start(new ProcessStartInfo("powershell.exe", "-NoProfile -NonInteractive -WindowStyle Hidden -Command \"Restart-Service -Name ActionTunnel -Force\"")
                { UseShellExecute = true, Verb = "runas", WindowStyle = ProcessWindowStyle.Hidden });
                Toast("Action Tunnel", "Restarting the Action Tunnel service…");
                if (form != null && !form.IsDisposed) form.Reconnect();
                Task.Run(async () =>
                {
                    try { p?.WaitForExit(60000); } catch { }
                    for (int i = 0; i < 60 && !ActionTunnel.Desktop.MainForm.ServiceAnswers(); i++) await Task.Delay(1000);
                    Toast("Action Tunnel", ActionTunnel.Desktop.MainForm.ServiceAnswers() ? "The Action Tunnel service has restarted." : "The Action Tunnel service did not come back. Tray › Open Action Tunnel explains what to do.");
                });
            }
            catch { /* the administrator prompt was declined */ }
        }

        readonly Control marshal = new Control();
        public void Ui(Action a)
        {
            if (Quitting || marshal.IsDisposed) return;
            try { if (marshal.InvokeRequired) marshal.BeginInvoke(a); else a(); } catch { }
        }

        public void SetStatus(string s, string tooltip)
        {
            Ui(() =>
            {
                status.Text = s;
                this.tooltip = tooltip;
                ShowTooltip();
            });
        }

        /// <summary>The app page the notification on screen opens when clicked ("" for none).</summary>
        string toastPage = "";

        public void Toast(string title, string text, ToolTipIcon kind = ToolTipIcon.Info, string page = "") =>
            Ui(() => { toastPage = page; icon.ShowBalloonTip(6000, title, text, kind); });

        public void ShowWindow()
        {
            if (form == null || form.IsDisposed) form = new MainForm();
            form.Show();
            // SW_RESTORE: a window minimised while maximised comes back maximised
            if (form.WindowState == FormWindowState.Minimized) Native.ShowWindow(form.Handle, 9);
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
            QuitNow();
        }

        /// <summary>Closes the tray app without asking (the page's own Quit, installer update, or after the question above).</summary>
        public async void QuitNow(string why = "quit")
        {
            if (Quitting) return;
            icon.Visible = false;
            Quitting = true;
            StopUpdateWatch();
            try { helper.Stop(); } catch { }
            await ShutdownAsync(why);
            Application.Exit();
        }

        // Watches for the installer's "quit-for-update" flag in our install folder so an installer
        // running as SYSTEM in session 0 can ask us for an orderly WebView2 shutdown instead of taskkill /f.
        bool CheckUpdateFlag()
        {
            try
            {
                if (!File.Exists(updateFlagPath)) return false;
                var mtime = File.GetLastWriteTimeUtc(updateFlagPath);
                if (ignoredFlagUtc != DateTime.MinValue && mtime <= ignoredFlagUtc) return false;
                if (mtime < startedUtc && (startedUtc - mtime) > TimeSpan.FromMinutes(2))
                {
                    ignoredFlagUtc = mtime;
                    try { File.Delete(updateFlagPath); } catch { }
                    return false;
                }
                return true;
            }
            catch { return false; }
        }

        void StartUpdateWatch()
        {
            if (CheckUpdateFlag())
            {
                marshal.BeginInvoke((Action)(() => QuitNow("update")));
                return;
            }
            var dir = Path.GetDirectoryName(updateFlagPath);
            if (!string.IsNullOrEmpty(dir) && Directory.Exists(dir))
            {
                try
                {
                    updateWatcher = new FileSystemWatcher(dir, "quit-for-update")
                    {
                        NotifyFilter = NotifyFilters.FileName | NotifyFilters.LastWrite | NotifyFilters.CreationTime
                    };
                    FileSystemEventHandler onFlag = (s, e) => Ui(() => { if (!Quitting && CheckUpdateFlag()) QuitNow("update"); });
                    updateWatcher.Created += onFlag;
                    updateWatcher.Changed += onFlag;
                    updateWatcher.Renamed += (s, e) => Ui(() => { if (!Quitting && CheckUpdateFlag()) QuitNow("update"); });
                    updateWatcher.EnableRaisingEvents = true;
                }
                catch { }
            }
            updateTimer = new System.Windows.Forms.Timer { Interval = 2000 };
            updateTimer.Tick += (s, e) => { if (!Quitting && CheckUpdateFlag()) QuitNow("update"); };
            updateTimer.Start();
        }

        void StopUpdateWatch()
        {
            try { updateTimer?.Stop(); updateTimer?.Dispose(); updateTimer = null; } catch { }
            try { if (updateWatcher != null) { updateWatcher.EnableRaisingEvents = false; updateWatcher.Dispose(); updateWatcher = null; } } catch { }
        }

        /// <summary>0.8.2: closes the tray app and its browser completely and opens it again, with its window
        /// (video decoding settings and newly installed Windows video extensions apply only to a new browser).</summary>
        public async void Restart()
        {
            if (Quitting) return;
            try { Process.Start(new ProcessStartInfo(Application.ExecutablePath, "--relaunch " + Process.GetCurrentProcess().Id) { UseShellExecute = false }); }
            catch { return; }
            icon.Visible = false;
            Quitting = true;
            StopUpdateWatch();
            try { helper.Stop(); } catch { }
            await ShutdownAsync("restart");
            Application.Exit();
        }

        /// <summary>
        /// 0.8.8: closes the app in order before it exits, so its browser (msedgewebview2.exe) takes down
        /// its graphics work itself instead of being cut off. Application.Exit alone neither closes nor
        /// disposes the windows: every WebView2 controller was still open, with remote screen video or a
        /// Watch Together film possibly playing, when the process ended, and the browser and its GPU
        /// process then went down together while the graphics driver was busy (a VIDEO_SCHEDULER_INTERNAL_ERROR
        /// blue screen was seen in msedgewebview2.exe as it exited). Steps: stop screen sharing served by
        /// this app, blank every page (stops video, WebRTC and animation), close each WebView2 controller
        /// while its window still exists, then wait for the browser process to end. About 7 s at most.
        /// </summary>
        async Task ShutdownAsync(string why)
        {
            var sw = Stopwatch.StartNew();
            WebViewDiag.Log($"shutdown ({why}): start");
            try { LocalPlayer.Stop(); } catch { }
            try { await RtcStreamer.StopAllAsync(2000); } catch { }
            var forms = Application.OpenForms.OfType<WebForm>().ToList();
            try { await Task.WhenAll(forms.Select(f => f.DrainAsync(1000))); } catch { }
            WebViewDiag.Log($"shutdown: {forms.Count} page(s) blanked after {sw.ElapsedMilliseconds} ms");
            foreach (var f in forms) { try { f.ReleaseWeb(); f.Close(); } catch { } }
            await WebViewDiag.WaitForBrowserExitAsync(4000);
            WebViewDiag.Log($"shutdown ({why}): done after {sw.ElapsedMilliseconds} ms");
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                StopUpdateWatch();
                try { clip?.Dispose(); } catch { }
                try { helper?.Dispose(); } catch { }
                try { icon.Visible = false; icon.ContextMenuStrip?.Dispose(); icon.Dispose(); } catch { }
                try { boldMenuFont?.Dispose(); } catch { }
                try { showEvent?.Dispose(); openEvent?.Dispose(); } catch { }
                try { marshal?.Dispose(); } catch { }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// A window that shows a page in WebView2 (0.6.8). Frameless windows draw their own
    /// title bar in the page: the page marks it with the CSS "app-region: drag", which
    /// WebView2 turns into a real caption (move, snap, double-click to maximise), and the
    /// window keeps the standard resize borders on the left, right and bottom, sized for
    /// the screen's DPI, plus a thin strip along the top.
    /// </summary>
    internal class WebForm : Form
    {
        protected readonly WebView2 web = new WebView2 { Dock = DockStyle.Fill };
        protected readonly bool frameless;
        public string Key = "";
        /// <summary>What this window's page sends in voice: "screen", "camera" or "".</summary>
        public string Sharing { get; private set; } = "";

        IDisposable shareAwake;
        bool awakeWired;

        void SetSharing(string kind)
        {
            if (Sharing == kind) return;
            Sharing = kind;
            // a shared screen's display stays on (a camera needs none)
            shareAwake?.Dispose();
            shareAwake = kind == "screen" ? DisplayAwake.Hold() : null;
            if (shareAwake != null && !awakeWired) { awakeWired = true; FormClosed += (s, e) => shareAwake?.Dispose(); }
            TrayContext.Current?.ShareChanged();
        }

        /// <summary>Stop, chosen outside the page (tray menu, screen-edge tab).</summary>
        public virtual void StopSharing()
        {
            if (Sharing == "") return;
            try { web.CoreWebView2?.PostWebMessageAsString("vshare:stopui"); } catch { }
        }

        /// <summary>The page is gone or replaced: whatever it was sending has ended.</summary>
        protected virtual void ShareLost() => SetSharing("");

        public WebForm(bool frameless)
        {
            this.frameless = frameless;
            Icon = TrayContext.AppIcon;
            BackColor = Color.FromArgb(15, 18, 21);
            web.DefaultBackgroundColor = BackColor;
            Controls.Add(web);
        }

        protected virtual bool EnableBridge => true;
        protected virtual bool AllowLocalExplainMessage(string source, string msg) => false;

        protected static bool IsOwnPage(string uri)
        {
            return Uri.TryCreate(uri, UriKind.Absolute, out var u)
                && string.Equals(u.Scheme, Uri.UriSchemeHttps, StringComparison.OrdinalIgnoreCase)
                && (string.Equals(u.Host, "localhost", StringComparison.OrdinalIgnoreCase) || u.Host == "127.0.0.1")
                && u.Port == Program.Port;
        }

        // 0.7.6: push to talk anywhere. While voice is connected the page names its key; the key's
        // state is read every 30 ms and changes are posted back ("ptt:1" / "ptt:0").
        [System.Runtime.InteropServices.DllImport("user32.dll")] static extern short GetAsyncKeyState(int vk);
        System.Windows.Forms.Timer pttTimer;
        int pttVk; bool pttDown;
        // CF_HTML: a header with byte offsets into the UTF-8 text, then the fragment between markers.
        // Written as raw bytes so .NET Framework does not re-encode it.
        static void ClipRich(string text, string html)
        {
            var d = new DataObject();
            if (text.Length > 0) d.SetData(DataFormats.UnicodeText, text);
            if (html.Length > 0)
            {
                const string hdr = "Version:0.9\r\nStartHTML:{0:D10}\r\nEndHTML:{1:D10}\r\nStartFragment:{2:D10}\r\nEndFragment:{3:D10}\r\n";
                string pre = "<html><head><meta charset=\"utf-8\"></head><body><!--StartFragment-->", post = "<!--EndFragment--></body></html>";
                int hl = Encoding.UTF8.GetByteCount(string.Format(hdr, 0, 0, 0, 0));
                int sf = hl + Encoding.UTF8.GetByteCount(pre), ef = sf + Encoding.UTF8.GetByteCount(html), eh = ef + Encoding.UTF8.GetByteCount(post);
                var all = string.Format(hdr, hl, eh, sf, ef) + pre + html + post;
                d.SetData(DataFormats.Html, new MemoryStream(Encoding.UTF8.GetBytes(all)));
            }
            Clipboard.SetDataObject(d, true);
        }
        void WatchPtt(int vk)
        {
            pttVk = vk;
            if (vk <= 0) { pttTimer?.Stop(); if (pttDown) { pttDown = false; try { web.CoreWebView2?.PostWebMessageAsString("ptt:0"); } catch { } } return; }
            if (pttTimer == null)
            {
                pttTimer = new System.Windows.Forms.Timer { Interval = 30 };
                pttTimer.Tick += (s, e) =>
                {
                    if (pttVk <= 0) return;
                    bool down = (GetAsyncKeyState(pttVk) & 0x8000) != 0;
                    if (down == pttDown) return;
                    pttDown = down;
                    try { web.CoreWebView2?.PostWebMessageAsString(down ? "ptt:1" : "ptt:0"); } catch { }
                };
            }
            pttTimer.Start();
        }

        int Dpi => DeviceDpi > 0 ? DeviceDpi : 96;
        /// <summary>The resize strip along the top, inside the window: 6 px at 100 %.</summary>
        protected int TopEdge => Math.Max(4, (int)Math.Round(6 * Dpi / 96.0));

        /// <summary>
        /// 0.9.5: whether the window really is maximised right now. WinForms' WindowState is only brought up
        /// to date at WM_SIZE, so while Windows restores a window (double-click on the title, Win+Down, a snap
        /// drag) WM_NCCALCSIZE still saw "Maximized" and gave the page the whole work area inside the smaller
        /// restored window: the page stayed maximised-size, cut off and shifted, until the next resize.
        /// </summary>
        protected bool Zoomed => IsHandleCreated ? Native.IsZoomed(Handle) : WindowState == FormWindowState.Maximized;
        bool lastZoomed;
        int zoomedAt = Environment.TickCount - 60000; // when the window last went maximised or back

        const int WM_NCCALCSIZE = 0x83, WM_NCHITTEST = 0x84, WM_NCLBUTTONDOWN = 0xA1, HTCAPTION = 2, HTCLIENT = 1;

        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            if (PopKind != null) PopIcons.Apply(this, PopKind);
            int round = 2, dark = 1; // Windows 11 rounded corners and a dark frame; ignored elsewhere
            Native.DwmSetWindowAttribute(Handle, 33, ref round, 4);
            Native.DwmSetWindowAttribute(Handle, 20, ref dark, 4);
            if (!frameless) return;
            var m = new Native.Margins { L = 0, R = 0, T = 1, B = 0 }; // keeps the drop shadow
            Native.DwmExtendFrameIntoClientArea(Handle, ref m);
            ApplyPadding();
        }

        /// <summary>What kind of pop-out this is, for its icon; null for the main window.</summary>
        protected virtual string PopKind => null;

        protected override void OnHandleDestroyed(EventArgs e)
        {
            if (PopKind != null) TaskbarId.Clear(Handle);
            base.OnHandleDestroyed(e);
        }

        // 0.8.2: full screen from the page (a video's or the media player's full-screen button). Without this the
        // full-screen element only filled the window, and the taskbar stayed. The window loses its caption and
        // sizing frame and covers its whole monitor, over the taskbar; it comes back as it was afterwards.
        bool fullScreen, fullWasMax;
        Rectangle fullFrom;
        const int WS_CAPTION = 0x00C00000, WS_THICKFRAME = 0x00040000;

        protected override CreateParams CreateParams
        {
            get { var cp = base.CreateParams; if (fullScreen || borderless) cp.Style &= ~(WS_CAPTION | WS_THICKFRAME); return cp; }
        }

        void SetFullScreen(bool on)
        {
            if (on == fullScreen || IsDisposed) return;
            if (on)
            {
                fullWasMax = WindowState == FormWindowState.Maximized;
                if (WindowState != FormWindowState.Normal) WindowState = FormWindowState.Normal;
                fullFrom = Bounds;
                var screen = Screen.FromHandle(Handle).Bounds;
                fullScreen = true;
                UpdateStyles();
                ApplyPadding();
                Bounds = screen;
                int square = 1; Native.DwmSetWindowAttribute(Handle, 33, ref square, 4); // no rounded corners
                Native.MarkFullScreen(Handle, true);
                Activate();
                // a window leaving the maximised state can be put back a moment later; make sure it covers the monitor
                BeginInvoke((Action)(() => { if (fullScreen && !IsDisposed && Bounds != screen) { WindowState = FormWindowState.Normal; Bounds = screen; } }));
            }
            else
            {
                fullScreen = false;
                Native.MarkFullScreen(Handle, false);
                int round = borderless ? 1 : 2; Native.DwmSetWindowAttribute(Handle, 33, ref round, 4);
                UpdateStyles();
                ApplyPadding();
                Bounds = fullFrom;
                if (fullWasMax) WindowState = FormWindowState.Maximized;
            }
        }

        protected override void WndProc(ref Message m)
        {
            if (fullScreen && m.Msg == WM_NCCALCSIZE && m.WParam != IntPtr.Zero)
            {
                m.Result = IntPtr.Zero; // the whole window is page: no frame anywhere
                return;
            }
            if (frameless && m.Msg == WM_NCCALCSIZE && m.WParam != IntPtr.Zero)
            {
                bool zoomed = Zoomed;
                if (borderless && !zoomed)
                {
                    m.Result = IntPtr.Zero; // 0.9.3: borderless: the whole window is page (it resizes from its edges, below)
                    return;
                }
                if (zoomed)
                {
                    // a maximised window overhangs the screen by its frame; keep it on the work area
                    // (of the monitor it is being maximised on: the proposed rectangle, not where it was)
                    var pr = new Rectangle(Marshal.ReadInt32(m.LParam, 0), Marshal.ReadInt32(m.LParam, 4), 0, 0);
                    pr.Width = Marshal.ReadInt32(m.LParam, 8) - pr.X; pr.Height = Marshal.ReadInt32(m.LParam, 12) - pr.Y;
                    var wa = Screen.FromRectangle(pr).WorkingArea;
                    Marshal.Copy(new[] { wa.Left, wa.Top, wa.Right, wa.Bottom }, 0, m.LParam, 4);
                    m.Result = IntPtr.Zero;
                    return;
                }
                // Let Windows place the standard frame, then give the caption back to the page:
                // the left, right and bottom borders stay, so they resize as in any window
                // (they are invisible on Windows 10 and 11, outside the visible edge).
                int top = Marshal.ReadInt32(m.LParam, 4);
                base.WndProc(ref m);
                Marshal.WriteInt32(m.LParam, 4, top);
                m.Result = IntPtr.Zero;
                return;
            }
            if (borderless && m.Msg == 0x24) // WM_GETMINMAXINFO: maximised fills the work area, not the whole monitor
            {
                base.WndProc(ref m);
                try
                {
                    var sc = Screen.FromHandle(Handle);
                    var wa = sc.WorkingArea; var mb = sc.Bounds;
                    Marshal.WriteInt32(m.LParam, 8, wa.Width); Marshal.WriteInt32(m.LParam, 12, wa.Height);
                    Marshal.WriteInt32(m.LParam, 16, wa.Left - mb.Left); Marshal.WriteInt32(m.LParam, 20, wa.Top - mb.Top);
                }
                catch { }
                return;
            }
            if (borderless && m.Msg == 0x86) // WM_NCACTIVATE: activate, but paint no caption (-1)
            {
                m.LParam = new IntPtr(-1);
                base.WndProc(ref m);
                m.Result = (IntPtr)1;
                return;
            }
            if (frameless && m.Msg == WM_NCHITTEST)
            {
                base.WndProc(ref m);
                if ((int)m.Result == HTCLIENT && !Zoomed && WindowState != FormWindowState.Minimized && !fullScreen)
                {
                    var p = PointToClient(new Point(unchecked((short)(long)m.LParam), unchecked((short)((long)m.LParam >> 16))));
                    int corner = TopEdge * 3;
                    if (borderless)
                    {
                        // 0.9.3: no frame to grab, so the outermost pixels of the window resize it
                        int e = TopEdge, w = ClientSize.Width, h = ClientSize.Height;
                        bool l = p.X < e, r = p.X >= w - e, t = p.Y < e, b = p.Y >= h - e;
                        bool lc = p.X < corner, rc = p.X >= w - corner, tc = p.Y < corner, bc = p.Y >= h - corner;
                        if ((t && lc) || (l && tc)) m.Result = (IntPtr)13;
                        else if ((t && rc) || (r && tc)) m.Result = (IntPtr)14;
                        else if ((b && lc) || (l && bc)) m.Result = (IntPtr)16;
                        else if ((b && rc) || (r && bc)) m.Result = (IntPtr)17;
                        else if (l) m.Result = (IntPtr)10; else if (r) m.Result = (IntPtr)11;
                        else if (t) m.Result = (IntPtr)12; else if (b) m.Result = (IntPtr)15;
                    }
                    else if (p.Y < TopEdge) m.Result = (IntPtr)(p.X < corner ? 13 : p.X >= ClientSize.Width - corner ? 14 : 12);
                }
                return;
            }
            base.WndProc(ref m);
        }

        void ApplyPadding() => Padding = frameless && !borderless && !fullScreen && !Zoomed ? new Padding(0, TopEdge, 0, 0) : Padding.Empty;

        /// <summary>
        /// 0.9.3: a pop-out with no visible frame at all: no Windows 11 frame line, no drop shadow,
        /// no resize strip above the page. Windows draws no non-client area (DWMWA_NCRENDERING_POLICY:
        /// disabled), the window has no frame (WM_NCCALCSIZE), and it resizes from its outermost
        /// pixels: from the page ("win:size:&lt;hit test&gt;") or, where the page is see-through, here.
        /// </summary>
        protected bool borderless;
        void SetBorderless(bool on)
        {
            if (borderless == on || !frameless || IsDisposed) return;
            borderless = on;
            // 0.9.3b: the window loses its caption and sizing frame styles (as in full screen), so
            // Windows draws no frame, no shadow and no caption buttons at all. (Turning off the
            // non-client rendering instead made Windows paint a classic frame and caption.)
            UpdateStyles();
            try
            {
                int c = on ? unchecked((int)0xFFFFFFFE) : unchecked((int)0xFFFFFFFF); // DWMWA_BORDER_COLOR: none : default
                Native.DwmSetWindowAttribute(Handle, 34, ref c, 4);
                int round = on ? 1 : 2; // DWMWA_WINDOW_CORNER_PREFERENCE: square (nothing to outline) : round
                Native.DwmSetWindowAttribute(Handle, 33, ref round, 4);
                var mg = new Native.Margins { L = 0, R = 0, T = on ? 0 : 1, B = 0 };
                Native.DwmExtendFrameIntoClientArea(Handle, ref mg);
            }
            catch { }
            ApplyPadding();
            Native.SetWindowPos(Handle, IntPtr.Zero, 0, 0, 0, 0, 0x0001 | 0x0002 | 0x0004 | 0x0010 | 0x0020); // NOSIZE|NOMOVE|NOZORDER|NOACTIVATE|FRAMECHANGED
            Invalidate(true);
        }

        // 0.9.3: the page moves the window from any empty space: "win:grab" while the left button is
        // held. The window follows the pointer (the page keeps its grabbing-hand cursor meanwhile).
        System.Windows.Forms.Timer grabTimer;
        Point grabOff, grabFrom;
        void StartGrab()
        {
            if (WindowState != FormWindowState.Normal || fullScreen || (Control.MouseButtons & MouseButtons.Left) == 0) return;
            var c = Cursor.Position;
            grabOff = new Point(c.X - Left, c.Y - Top);
            grabFrom = Location;
            if (grabTimer == null)
            {
                grabTimer = new System.Windows.Forms.Timer { Interval = 10 };
                grabTimer.Tick += (s, e) =>
                {
                    if (IsDisposed || (Control.MouseButtons & MouseButtons.Left) == 0 || WindowState != FormWindowState.Normal) { EndGrab(); return; }
                    var p = Cursor.Position;
                    var to = new Point(p.X - grabOff.X, p.Y - grabOff.Y);
                    if (to != Location) Location = to;
                };
            }
            grabTimer.Start();
        }

        /// <summary>The drag is over. Let go at the top of a monitor, the window is maximised, as Windows does
        /// for a drag by the title bar.</summary>
        void EndGrab()
        {
            if (grabTimer == null || !grabTimer.Enabled) return;
            grabTimer.Stop();
            if (IsDisposed || mini || fullScreen || !MaximizeBox || WindowState != FormWindowState.Normal || Location == grabFrom) return;
            var c = Cursor.Position;
            if (c.Y > Screen.FromPoint(c).Bounds.Top + 1) return;
            var screen = Screen.FromPoint(c).WorkingArea;
            // restoring brings it back to where the drag began, on the monitor it was dropped on
            var back = Screen.FromPoint(grabFrom).WorkingArea;
            Location = new Point(screen.Left + Math.Max(0, grabFrom.X - back.Left), screen.Top + Math.Max(0, grabFrom.Y - back.Top));
            WindowState = FormWindowState.Maximized;
        }

        // Resizing a borderless window from the page works like moving it (above): the window follows
        // the pointer itself while the button is held. Handing the drag to Windows (WM_NCLBUTTONDOWN)
        // did not resize: the press belongs to WebView2's own process.
        System.Windows.Forms.Timer sizeTimer;
        int sizeEdge;
        Point sizeAt;
        Rectangle sizeFrom;
        static bool PrimaryDown() => (GetAsyncKeyState(SystemInformation.MouseButtonsSwapped ? 2 : 1) & 0x8000) != 0;
        void StartSize(int ht)
        {
            if (!borderless || WindowState != FormWindowState.Normal || fullScreen || !PrimaryDown()) return;
            grabTimer?.Stop();
            sizeEdge = ht; sizeAt = Cursor.Position; sizeFrom = Bounds;
            if (sizeTimer == null)
            {
                sizeTimer = new System.Windows.Forms.Timer { Interval = 15 };
                sizeTimer.Tick += (s, e) =>
                {
                    if (IsDisposed || !PrimaryDown() || WindowState != FormWindowState.Normal || fullScreen) { sizeTimer.Stop(); return; }
                    var p = Cursor.Position;
                    int dx = p.X - sizeAt.X, dy = p.Y - sizeAt.Y;
                    var r = sizeFrom;
                    // WM_NCHITTEST codes: 10 left, 11 right, 12 top, 13 top left, 14 top right, 15 bottom, 16 bottom left, 17 bottom right
                    if (sizeEdge == 11 || sizeEdge == 14 || sizeEdge == 17) r.Width = Math.Max(MinimumSize.Width, sizeFrom.Width + dx);
                    if (sizeEdge == 10 || sizeEdge == 13 || sizeEdge == 16) { r.Width = Math.Max(MinimumSize.Width, sizeFrom.Width - dx); r.X = sizeFrom.Right - r.Width; }
                    if (sizeEdge == 15 || sizeEdge == 16 || sizeEdge == 17) r.Height = Math.Max(MinimumSize.Height, sizeFrom.Height + dy);
                    if (sizeEdge == 12 || sizeEdge == 13 || sizeEdge == 14) { r.Height = Math.Max(MinimumSize.Height, sizeFrom.Height - dy); r.Y = sizeFrom.Bottom - r.Height; }
                    if (r != Bounds) Bounds = r;
                };
            }
            sizeTimer.Start();
        }

        protected override void OnDpiChanged(DpiChangedEventArgs e) { base.OnDpiChanged(e); ApplyPadding(); }

        protected override void OnResize(EventArgs e)
        {
            base.OnResize(e);
            ApplyPadding();
            bool z = Zoomed;
            if (frameless && IsHandleCreated && z != lastZoomed && !fullScreen)
            {
                // 0.9.5: maximised <-> normal: have Windows work the page area out again with the state now known
                // (the frame and the page's size were set while the change was half done), then let the page lay out
                lastZoomed = z;
                zoomedAt = Environment.TickCount;
                BeginInvoke((Action)(() =>
                {
                    if (IsDisposed) return;
                    Native.SetWindowPos(Handle, IntPtr.Zero, 0, 0, 0, 0, 0x0001 | 0x0002 | 0x0004 | 0x0010 | 0x0020); // NOSIZE|NOMOVE|NOZORDER|NOACTIVATE|FRAMECHANGED
                    ApplyPadding();
                    PerformLayout();
                    try { web.CoreWebView2?.ExecuteScriptAsync("window.dispatchEvent(new Event('resize'))"); } catch { }
                }));
            }
            if (EnableBridge) try { web.CoreWebView2?.PostWebMessageAsString(z ? "win:maximized" : "win:normal"); } catch { }
            SaveBounds();
        }

        protected override void OnMove(EventArgs e) { base.OnMove(e); SaveBounds(); }

        /// <summary>Pop-out windows come back where they were (HKCU).</summary>
        void SaveBounds()
        {
            if (Key == "" || WindowState != FormWindowState.Normal || Zoomed || !Visible || fullScreen || mini) return;
            WinStore.Set(Key, "bounds", $"{Left},{Top},{Width},{Height}");
        }

        protected void PlaceWindow(int w, int h)
        {
            var b = Key == "" ? "" : WinStore.Get(Key, "bounds");
            var p = b.Split(',').Select(x => int.TryParse(x, out var v) ? v : int.MinValue).ToArray();
            if (p.Length == 4 && p.All(v => v != int.MinValue) && p[2] >= MinimumSize.Width && p[3] >= MinimumSize.Height)
            {
                var r = new Rectangle(p[0], p[1], p[2], p[3]);
                if (Screen.AllScreens.Any(sc => sc.WorkingArea.IntersectsWith(new Rectangle(r.X + 40, r.Y + 10, Math.Max(1, r.Width - 80), 40))))
                {
                    // still the unscaled starting size of before, so never resized by hand: scale it now
                    if (r.Width == w && r.Height == h)
                    {
                        var wa = Screen.FromRectangle(r).WorkingArea;
                        r.Size = Scaled(w, h, wa);
                        r.X = Math.Max(wa.Left, Math.Min(r.X, wa.Right - r.Width));
                        r.Y = Math.Max(wa.Top, Math.Min(r.Y, wa.Bottom - r.Height));
                    }
                    StartPosition = FormStartPosition.Manual;
                    Bounds = r;
                    return;
                }
            }
            var full = Scaled(w, h, Screen.FromPoint(Cursor.Position).WorkingArea);
            Width = full.Width; Height = full.Height;
            StartPosition = FormStartPosition.CenterScreen;
        }

        /// <summary>Moves the window's starting place to that monitor, to the same part of it; it stays put if it is there already.</summary>
        protected void PlaceOn(Screen to)
        {
            var wa = to.WorkingArea;
            if (StartPosition != FormStartPosition.Manual)
            {
                int w = Math.Min(Width, wa.Width), h = Math.Min(Height, wa.Height);
                StartPosition = FormStartPosition.Manual;
                Bounds = new Rectangle(wa.Left + (wa.Width - w) / 2, wa.Top + (wa.Height - h) / 2, w, h);
                return;
            }
            var at = Screen.FromRectangle(Bounds);
            if (at.DeviceName == to.DeviceName) return;
            var was = at.WorkingArea;
            int ww = Math.Min(Width, wa.Width), hh = Math.Min(Height, wa.Height);
            // how far along the free space it stood, 0 to 1
            double Part(int off, int free) => free <= 0 ? 0.5 : Math.Max(0, Math.Min(1, off / (double)free));
            double fx = Part(Left - was.Left, was.Width - Width), fy = Part(Top - was.Top, was.Height - Height);
            Bounds = new Rectangle(wa.Left + (int)(fx * (wa.Width - ww)), wa.Top + (int)(fy * (wa.Height - hh)), ww, hh);
        }

        /// <summary>A starting size is in page pixels: larger on a scaled display, never larger than the screen.</summary>
        Size Scaled(int w, int h, Rectangle screen)
        {
            double k = (DeviceDpi > 0 ? DeviceDpi : 96) / 96.0;
            return new Size(Math.Min(screen.Width, (int)Math.Round(w * k)), Math.Min(screen.Height, (int)Math.Round(h * k)));
        }

        // The mini player ("win:mini:W:H" in page pixels, "win:mini:0" to go back): the window
        // shrinks into the screen's bottom right corner and stays on top, then returns as it was.
        bool mini, miniWasTop, miniWasMax;
        Rectangle miniFrom;
        Size miniMinimum;
        protected void SetMini(string arg)
        {
            var p = arg.Split(':');
            if (p.Length == 2 && int.TryParse(p[0], out var w) && int.TryParse(p[1], out var h) && w >= 200 && w <= 1200 && h >= 100 && h <= 1200)
            {
                if (fullScreen) return;
                if (!mini)
                {
                    mini = true; // before the window changes, so its remembered place stays the full one
                    miniWasMax = WindowState == FormWindowState.Maximized; miniWasTop = TopMost; miniMinimum = MinimumSize;
                    WindowState = FormWindowState.Normal;
                    miniFrom = Bounds;
                }
                double k = (DeviceDpi > 0 ? DeviceDpi : 96) / 96.0;
                MinimumSize = new Size((int)(220 * k), (int)(160 * k));
                var wa = Screen.FromControl(this).WorkingArea;
                int ww = Math.Min(wa.Width, (int)Math.Round(w * k) + (Width - ClientSize.Width));
                int hh = Math.Min(wa.Height, (int)Math.Round(h * k) + (Height - ClientSize.Height));
                int gap = (int)(16 * k);
                Bounds = new Rectangle(Math.Max(wa.Left, wa.Right - ww - gap), Math.Max(wa.Top, wa.Bottom - hh - gap), ww, hh);
                TopMost = true;
            }
            else if (arg == "0" && mini)
            {
                WindowState = FormWindowState.Normal;
                Bounds = miniFrom;
                MinimumSize = miniMinimum;
                if (TopMost != miniWasTop) TopMost = miniWasTop;
                mini = false;
                if (miniWasMax) WindowState = FormWindowState.Maximized;
            }
        }

        /// <summary>Only pop-outs follow the page's size request (see PopForm).</summary>
        protected virtual void FitTo(string wh) { }

        /// <summary>Resizes the window so its page area is w × h page pixels, centred where it was and kept on its screen.</summary>
        protected void ResizeClient(int w, int h)
        {
            double k = (DeviceDpi > 0 ? DeviceDpi : 96) / 96.0;
            var wa = Screen.FromControl(this).WorkingArea;
            int ww = Math.Min(wa.Width, Math.Max(MinimumSize.Width, (int)Math.Round(w * k) + (Width - ClientSize.Width)));
            int hh = Math.Min(wa.Height, Math.Max(MinimumSize.Height, (int)Math.Round(h * k) + (Height - ClientSize.Height)));
            var c = new Point(Left + Width / 2, Top + Height / 2);
            int x = Math.Max(wa.Left, Math.Min(wa.Right - ww, c.X - ww / 2)), y = Math.Max(wa.Top, Math.Min(wa.Bottom - hh, c.Y - hh / 2));
            if (WindowState != FormWindowState.Normal || fullScreen) return;
            Bounds = new Rectangle(x, y, ww, hh);
        }

        /// <summary>Makes the page area h page pixels tall; width and place kept, moved up if it would leave the screen.</summary>
        protected void ResizeHeight(int h)
        {
            if (WindowState != FormWindowState.Normal || fullScreen) return;
            double k = (DeviceDpi > 0 ? DeviceDpi : 96) / 96.0;
            var wa = Screen.FromControl(this).WorkingArea;
            int hh = Math.Min(wa.Height, Math.Max(MinimumSize.Height, (int)Math.Round(h * k) + (Height - ClientSize.Height)));
            Bounds = new Rectangle(Left, Math.Max(wa.Top, Math.Min(Top, wa.Bottom - hh)), Width, hh);
        }

        /// <summary>Makes the browser; video pop-outs can use the isolated hardware-decoding environment.</summary>
        public void PostPage(string m)
        {
            try { if (!IsDisposed && !web.IsDisposed) web.CoreWebView2?.PostWebMessageAsString(m); } catch { }
        }

        protected async Task<bool> InitWebAsync(bool hwDecode = false)
        {
            try { CoreWebView2Environment.GetAvailableBrowserVersionString(); }
            catch { return false; }
            var env = await Program.EnvAsync(hwDecode);
            if (IsDisposed || web.IsDisposed) return false;
            await web.EnsureCoreWebView2Async(env);
            if (IsDisposed || web.IsDisposed || web.CoreWebView2 == null) return false;
            if (hwDecode)
            {
                try
                {
                    var mainCore = TrayContext.Current?.MainCore;
                    var lsJson = "";
                    if (mainCore != null)
                    {
                        var origin = $"https://localhost:{Program.Port}";
                        var cookies = await mainCore.CookieManager.GetCookiesAsync(origin);
                        foreach (var ck in cookies)
                            web.CoreWebView2.CookieManager.AddOrUpdateCookie(web.CoreWebView2.CookieManager.CreateCookieWithSystemNetCookie(ck.ToSystemNetCookie()));
                        // what earlier pop-outs saved goes in first, so the copy has it
                        await PopSettings.FlushAsync(mainCore);
                        if (PopSettings.OnApp(mainCore))
                            lsJson = await mainCore.ExecuteScriptAsync("JSON.stringify(localStorage)");
                    }
                    var copy = string.IsNullOrEmpty(lsJson) || lsJson == "null" ? "" : $"var d=JSON.parse({lsJson});for(var k in d)localStorage.setItem(k,d[k]);";
                    await web.CoreWebView2.AddScriptToExecuteOnDocumentCreatedAsync(
                        $"try{{if(!sessionStorage.getItem('at_hw_sync')){{sessionStorage.setItem('at_hw_sync','1');{copy}{PopSettings.Overlay()}}}}}catch(e){{}}");
                    // after the copy: from here on, what this window saves goes back to the main one
                    await web.CoreWebView2.AddScriptToExecuteOnDocumentCreatedAsync(PopSettings.Report);
                }
                catch { }
            }
            WebViewDiag.Attach(web.CoreWebView2, Describe());
            web.CoreWebView2.ProcessFailed += OnProcessFailed;
            web.CoreWebView2.ContentLoading += (s, e) => ShareLost(); // a new document (not a page change inside it)
            var st = web.CoreWebView2.Settings;
            st.AreDevToolsEnabled = false;
            st.IsStatusBarEnabled = false;
            st.IsWebMessageEnabled = EnableBridge;
            // "app-region: drag" in the page becomes the window's caption (WebView2 1.0.2420+)
            try { if (frameless) st.IsNonClientRegionSupportEnabled = true; } catch { }
            web.CoreWebView2.ServerCertificateErrorDetected += OnCertError;
            web.CoreWebView2.NewWindowRequested += (s, e) => { e.Handled = true; OnNewWindow(e.Uri); };
            if (EnableBridge)
            {
                web.CoreWebView2.WebMessageReceived += (s, e) =>
                {
                    string msg = null; try { msg = e.TryGetWebMessageAsString(); } catch { }
                    if (msg == null) return;
                    bool own = IsOwnPage(e.Source);
                    if (!own && !AllowLocalExplainMessage(e.Source, msg)) return;
                    // a hardware-decoding pop-out saved a setting (see PopSettings)
                    // the controller popup in another window talks to the window that sends the controller
                    if (own && msg.StartsWith("win:padch:")) { TrayContext.Current?.PadChannel(this, msg.Substring(10)); return; }
                    if (own && msg.StartsWith("win:ls:")) { _ = PopSettings.ChangedAsync(msg.Substring(7), TrayContext.Current?.MainCore); return; }
                    // 0.7.6: files dropped on Files: where they are on this computer (for Move)
                    if (own && msg.StartsWith("win:paths:"))
                    {
                        var paths = new List<string>();
                        try
                        {
                            if (e.AdditionalObjects != null)
                                foreach (var o in e.AdditionalObjects) if (o is Microsoft.Web.WebView2.Core.CoreWebView2File f && !string.IsNullOrEmpty(f.Path)) paths.Add(f.Path);
                        }
                        catch { }
                        try { web.CoreWebView2.PostWebMessageAsString("clip:" + msg.Substring(10) + ":" + new JavaScriptSerializer().Serialize(paths)); } catch { }
                        return;
                    }
                    // a folder sent from a remote screen: Windows' folder window, then the page gets that folder
                    if (own && msg.StartsWith("win:savedir:")) { PickSaveDir(msg.Substring(12)); return; }
                    if (own && msg.StartsWith("win:dropwrite:")) { DropWrite(msg.Substring(14)); return; }
                    // 1.0.3: right-click in a saved website: the original address of the picture under it
                    if (own && msg.StartsWith("win:ctxsrc:")) { ctxSrc = msg.Substring(11); return; }
                    if (msg != null && msg.StartsWith("splash:")) CardMessage(msg.Substring(7)); else OnPageMessage(msg);
                };
                // clear LocalPlayer relay routes (which hold at_session) when the user signs out
                web.CoreWebView2.WebResourceResponseReceived += (s, e) =>
                {
                    try
                    {
                        if (!IsOwnPage(e.Request.Uri)) return;
                        var path = new Uri(e.Request.Uri).AbsolutePath;
                        if (string.Equals(path, "/api/logout", StringComparison.OrdinalIgnoreCase)) LocalPlayer.ClearRoutes();
                    }
                    catch { }
                };
            }
            web.CoreWebView2.DocumentTitleChanged += (s, e) => { var t = web.CoreWebView2.DocumentTitle; if (!string.IsNullOrWhiteSpace(t) && !frameless) Text = t; };
            web.CoreWebView2.ContextMenuRequested += OnContextMenu;
            web.CoreWebView2.ContainsFullScreenElementChanged += (s, e) => { try { SetFullScreen(web.CoreWebView2.ContainsFullScreenElement); } catch { } };
            // our own pages may use the clipboard without WebView2 asking (0.7.5)
            web.CoreWebView2.PermissionRequested += (s, e) =>
            {
                if (!EnableBridge || !IsOwnPage(e.Uri)) return;
                if (e.PermissionKind == CoreWebView2PermissionKind.ClipboardRead) e.State = CoreWebView2PermissionState.Allow;
                // 0.7.6: voice chat in our own pages uses the microphone without asking every time
                if (e.PermissionKind == CoreWebView2PermissionKind.Microphone) e.State = CoreWebView2PermissionState.Allow;
                // 1.0.3: and the camera, only after "Camera" was clicked in Voice
                if (e.PermissionKind == CoreWebView2PermissionKind.Camera) e.State = CoreWebView2PermissionState.Allow;
            };
            return true;
        }

        void PickSaveDir(string id)
        {
            if (id.Length > 20 || !long.TryParse(id, out _)) return;
            try { web.CoreWebView2.PostWebMessageAsString("savedir:" + id); } catch { return; }
            // not inside the message handler: a modal window there stops the page's messages
            BeginInvoke((Action)(() =>
            {
                string path = null, error = null;
                using (var d = new FolderBrowserDialog { Description = "Choose where to save", ShowNewFolderButton = true })
                {
                    var last = WinStore.Get("drop", "saveto");
                    if (last != "" && System.IO.Directory.Exists(last)) d.SelectedPath = last;
                    if (d.ShowDialog(this) == DialogResult.OK) path = d.SelectedPath;
                }
                var handles = new List<object>();
                try
                {
                    if (path != null)
                    {
                        dropRoot = path;
                        handles.Add(web.CoreWebView2.Environment.CreateWebFileSystemDirectoryHandle(path, Microsoft.Web.WebView2.Core.CoreWebView2FileSystemHandlePermission.ReadWrite));
                        WinStore.Set("drop", "saveto", path);
                    }
                }
                catch (Exception x) { error = "That folder cannot be used: " + x.Message; }
                try { web.CoreWebView2.PostWebMessageAsJson(new JavaScriptSerializer().Serialize(new { savedir = id, error }), handles); }
                catch (Exception x) { WebViewDiag.Log(Describe() + ": save folder: " + x.Message); }
            }));
        }

        // the folder the person last chose here for files from a remote screen
        string dropRoot;

        /// <summary>
        /// A file the browser engine will not create (.lnk, desktop.ini and such), written under the
        /// folder chosen in PickSaveDir. The page sends a name relative to it, piece by piece; a new
        /// file never replaces one that is there.
        /// </summary>
        void DropWrite(string json)
        {
            var id = ""; var rel = ""; var error = "";
            try
            {
                var j = new JavaScriptSerializer { MaxJsonLength = 64 << 20 }.Deserialize<Dictionary<string, object>>(json);
                id = Convert.ToString(j["id"]);
                rel = Convert.ToString(j["rel"]);
                bool first = Convert.ToBoolean(j["first"]);
                var bytes = Convert.FromBase64String(Convert.ToString(j["data"]));
                if (dropRoot == null) throw new InvalidOperationException("no folder was chosen");
                var parts = rel.Split('/');
                if (parts.Any(x => x == "" || x == "." || x == ".." || x.IndexOfAny(System.IO.Path.GetInvalidFileNameChars()) >= 0))
                    throw new InvalidOperationException("that name cannot be used");
                var full = System.IO.Path.Combine(new[] { dropRoot }.Concat(parts).ToArray());
                System.IO.Directory.CreateDirectory(System.IO.Path.GetDirectoryName(full));
                if (first)
                {
                    var stem = System.IO.Path.GetFileNameWithoutExtension(full); var ext = System.IO.Path.GetExtension(full);
                    var dir = System.IO.Path.GetDirectoryName(full);
                    for (int k = 2; System.IO.File.Exists(full) || System.IO.Directory.Exists(full); k++)
                        full = System.IO.Path.Combine(dir, stem + " (" + k + ")" + ext);
                    parts[parts.Length - 1] = System.IO.Path.GetFileName(full);
                    rel = string.Join("/", parts);
                }
                using (var f = new System.IO.FileStream(full, first ? System.IO.FileMode.CreateNew : System.IO.FileMode.Append))
                    f.Write(bytes, 0, bytes.Length);
            }
            catch (Exception x) { error = x.Message; }
            try { web.CoreWebView2.PostWebMessageAsJson(new JavaScriptSerializer().Serialize(new { dropwrote = id, rel, error })); } catch { }
        }

        protected string Describe() => GetType().Name + (Key != "" ? " " + Key : "");

        /// <summary>
        /// 0.8.8: what the browser reports when one of its processes fails. Everything is logged
        /// (webview2.log). The GPU process is restarted by WebView2 itself; a page whose renderer
        /// ended is reloaded once it can be (at most every 10 s, so a page that crashes at once does
        /// not loop); when the browser process itself is gone this window's browser cannot recover,
        /// and the tray app says so (Restart the tray app).
        /// </summary>
        DateTime lastRecover = DateTime.MinValue;
        void OnProcessFailed(object s, CoreWebView2ProcessFailedEventArgs e)
        {
            if (IsDisposed || releasing) return;
            if (e.ProcessFailedKind == CoreWebView2ProcessFailedKind.RenderProcessExited || e.ProcessFailedKind == CoreWebView2ProcessFailedKind.BrowserProcessExited) ShareLost();
            switch (e.ProcessFailedKind)
            {
                case CoreWebView2ProcessFailedKind.RenderProcessExited:
                    if (DateTime.UtcNow - lastRecover < TimeSpan.FromSeconds(10)) { WebViewDiag.Log(Describe() + ": renderer failed again within 10 s; not reloading"); return; }
                    lastRecover = DateTime.UtcNow;
                    BeginInvoke((Action)(async () => { await Task.Delay(500); if (!IsDisposed && !releasing) try { web.CoreWebView2?.Reload(); WebViewDiag.Log(Describe() + ": reloaded after renderer failure"); } catch { } }));
                    break;
                case CoreWebView2ProcessFailedKind.BrowserProcessExited:
                    TrayContext.Current?.Toast("Action Tunnel", "The app's browser stopped unexpectedly. Right-click the tray icon › Restart the tray app.", ToolTipIcon.Warning);
                    break;
            }
        }

        // 0.8.8: an orderly end for this window's browser. Closing a window first blanks its page
        // (video, WebRTC, WebGL and animations stop and let go of the graphics card), then closes
        // its WebView2 controller while the window still exists, instead of leaving the controller
        // to be torn down with the window or with the process.
        bool drained, releasing;
        /// <summary>True from the moment the window started closing: it is not shown again.</summary>
        public bool Ending => drained || releasing;

        /// <summary>Navigates to about:blank and waits for it (at most ms), so the page's media and GPU work stop.</summary>
        public async Task DrainAsync(int ms)
        {
            var core = web.CoreWebView2;
            if (core == null || drained) return;
            drained = true;
            var done = new TaskCompletionSource<bool>();
            EventHandler<CoreWebView2NavigationCompletedEventArgs> h = (o, a) => done.TrySetResult(true);
            try
            {
                core.NavigationCompleted += h;
                core.Navigate("about:blank");
                await Task.WhenAny(done.Task, Task.Delay(ms));
            }
            catch { }
            finally { try { core.NavigationCompleted -= h; } catch { } }
        }

        /// <summary>Closes this window's WebView2 controller (WebView2.Dispose) while the window handle is alive. Once.</summary>
        public void ReleaseWeb()
        {
            if (releasing) return;
            releasing = true;
            try { pttTimer?.Stop(); pttTimer?.Dispose(); pttTimer = null; } catch { }
            padReader?.Dispose(); padReader = null;
            try { grabTimer?.Stop(); grabTimer?.Dispose(); grabTimer = null; } catch { }
            var had = web.CoreWebView2 != null;
            try { web.Dispose(); } catch (Exception e) { WebViewDiag.Log(Describe() + ": closing the browser failed: " + e.Message); }
            if (had) WebViewDiag.Log(Describe() + ": browser closed");
        }

        protected override void OnFormClosing(FormClosingEventArgs e)
        {
            base.OnFormClosing(e);
            DropCard();
            // a window the person closes: hide it, blank its page, then close it for real.
            // Not when Windows or the app is ending (the app's own shutdown blanks every page first).
            if (e.Cancel || drained || web.CoreWebView2 == null || e.CloseReason != CloseReason.UserClosing || TrayContext.Quitting) return;
            e.Cancel = true;
            Hide();
            BeginInvoke((Action)(async () => { await DrainAsync(1000); if (!IsDisposed) Close(); }));
        }

        protected override void OnFormClosed(FormClosedEventArgs e)
        {
            ShareLost();
            DropCard();
            cardWatch?.Dispose();
            ReleaseWeb();
            base.OnFormClosed(e);
        }

        /// <summary>
        /// 0.7.1: the right-click menu of an app, not of a browser. Text editing, copying links
        /// and pictures and spelling suggestions stay; Back, Save as, Print, Share, Inspect and
        /// the like go, and "Reload" is added. Where the page has a menu of its own (Files), the
        /// page shows that one instead.
        /// </summary>
        static readonly HashSet<string> KeepMenu = new HashSet<string>(StringComparer.OrdinalIgnoreCase)
        {
            "undo", "redo", "cut", "copy", "paste", "pasteAndMatchStyle", "selectAll", "copyLinkLocation", "copyImage", "copyImageLocation",
            "emoji", "spellCheck", "spellCheckSuggestion", "spellCheckAddToDictionary", "spellCheckIgnore", "spellCheckLanguage", "other"
        };

        protected static string VncArgs(string exe, string host, string port)
        {
            var n = Path.GetFileName(exe).ToLowerInvariant();
            var p = exe.ToLowerInvariant();
            return (p.Contains("tigervnc") || n.Contains("tvnviewer") || n.StartsWith("vncviewer64")) ? host + "::" + port : host + ":" + port;
        }

        // 0.8.9: userAuth: the server signs in only with a user name and password (a Raspberry
        // Pi's wayvnc: RSA-AES / VeNCrypt). TightVNC Viewer and UltraVNC can't, so only TigerVNC
        // and RealVNC Viewer are tried, before a registered vnc:// handler.
        // after 1.0.4: VNC servers that sit next to viewers and look like one in a file picker
        // (SiX-PC had TigerVNC's winvnc4.exe saved as its viewer: Connect started the server,
        // reported "Opening VNC" and nothing appeared). Never started or saved as the viewer.
        protected static bool IsVncServerExe(string exe)
        {
            var n = Path.GetFileName(exe ?? "").ToLowerInvariant();
            return n == "winvnc4.exe" || n == "winvnc.exe" || n == "tvnserver.exe" || n == "vncserver.exe" || n == "vncconfig.exe"
                || n == "x0vncserver.exe" || n == "vncserver-x11.exe" || n.StartsWith("unins");
        }

        protected static bool OpenVnc(string addr, bool userAuth = false)
        {
            var host = addr.Split(':')[0]; var port = addr.Split(':')[1];
            var saved = WinStore.Get("app", "vncviewer");
            if (!string.IsNullOrEmpty(saved) && IsVncServerExe(saved)) { WinStore.Set("app", "vncviewer", null); saved = ""; }
            if (!string.IsNullOrEmpty(saved) && File.Exists(saved))
            {
                try { Process.Start(new ProcessStartInfo(saved, VncArgs(saved, host, port)) { UseShellExecute = false }); return true; } catch { }
            }
            var pf = new[] {
                Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles),
                Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Programs"),
            };
            var known = new (string path, string args, bool user)[]
            {
                (@"TightVNC\tvnviewer.exe", host + "::" + port, false),
                (@"TigerVNC\vncviewer.exe", host + "::" + port, true),
                (@"TigerVNC Viewer\vncviewer.exe", host + "::" + port, true),
                (@"TigerVNC\vncviewer64.exe", host + "::" + port, true),
                (@"TigerVNC Viewer\vncviewer64.exe", host + "::" + port, true),
                (@"TigerVNC server\vncviewer.exe", host + "::" + port, true),
                (@"RealVNC\VNC Viewer\vncviewer.exe", host + ":" + port, true),
                (@"uvnc bvba\UltraVNC\vncviewer.exe", host + ":" + port, false),
                (@"UltraVNC\vncviewer.exe", host + ":" + port, false),
            };
            foreach (var dir in pf.Where(d => !string.IsNullOrEmpty(d)).Distinct())
                foreach (var k in known)
                {
                    if (userAuth && !k.user) continue;
                    var exe = Path.Combine(dir, k.path);
                    if (!File.Exists(exe)) continue;
                    try { Process.Start(new ProcessStartInfo(exe, k.args) { UseShellExecute = false }); return true; } catch { }
                }
            foreach (var dir in (Environment.GetEnvironmentVariable("PATH") ?? "").Split(Path.PathSeparator).Where(d => !string.IsNullOrEmpty(d)))
            {
                foreach (var bin in userAuth ? new[] { "vncviewer.exe", "vncviewer64.exe" } : new[] { "vncviewer.exe", "vncviewer64.exe", "tvnviewer.exe" })
                {
                    var exe = Path.Combine(dir.Trim(), bin);
                    if (!File.Exists(exe)) continue;
                    try { Process.Start(new ProcessStartInfo(exe, VncArgs(exe, host, port)) { UseShellExecute = false }); return true; } catch { }
                }
            }
            // a viewer registered for vnc:// links
            try
            {
                using (var key = Registry.ClassesRoot.OpenSubKey(@"vnc\shell\open\command"))
                    if (key != null) { Process.Start(new ProcessStartInfo("vnc://" + addr) { UseShellExecute = true }); return true; }
            }
            catch { }
            return false;
        }

        string ctxSrc = "";
        void OnContextMenu(object s, CoreWebView2ContextMenuRequestedEventArgs e)
        {
            try
            {
                var items = e.MenuItems;
                for (int i = items.Count - 1; i >= 0; i--)
                {
                    var it = items[i];
                    bool keep = it.Kind == CoreWebView2ContextMenuItemKind.Separator || KeepMenu.Contains(it.Name ?? "") || (it.Name ?? "").StartsWith("spellCheck", StringComparison.OrdinalIgnoreCase);
                    if (!keep) items.RemoveAt(i);
                }
                // 1.0.3: in a saved website "Copy image link" gives the picture's address on the
                // internet, not the one inside this device (links are handled by the page)
                if ((e.ContextMenuTarget.SourceUri ?? "").Contains("/webcopy/"))
                    for (int i = 0; i < items.Count; i++)
                    {
                        if (!string.Equals(items[i].Name, "copyImageLocation", StringComparison.OrdinalIgnoreCase)) continue;
                        var own = web.CoreWebView2.Environment.CreateContextMenuItem("Copy image link", null, CoreWebView2ContextMenuItemKind.Command);
                        own.CustomItemSelected += (o, a) => { try { if (ctxSrc.StartsWith("http", StringComparison.OrdinalIgnoreCase)) Clipboard.SetText(ctxSrc); } catch { } };
                        items.RemoveAt(i);
                        items.Insert(i, own);
                    }
                // no separators at the start, the end, or twice in a row
                for (int i = items.Count - 1; i >= 0; i--)
                    if (items[i].Kind == CoreWebView2ContextMenuItemKind.Separator && (i == 0 || i == items.Count - 1 || items[i - 1].Kind == CoreWebView2ContextMenuItemKind.Separator)) items.RemoveAt(i);
                if (!e.ContextMenuTarget.IsEditable && !e.ContextMenuTarget.HasSelection)
                {
                    var env = web.CoreWebView2.Environment;
                    if (items.Count > 0) items.Add(env.CreateContextMenuItem("", null, CoreWebView2ContextMenuItemKind.Separator));
                    var reload = env.CreateContextMenuItem("Reload", null, CoreWebView2ContextMenuItemKind.Command);
                    reload.CustomItemSelected += (o, a) => { try { web.CoreWebView2.Reload(); } catch { } };
                    items.Add(reload);
                }
                if (items.Count == 0) e.Handled = true;
            }
            catch { }
        }

        /// <summary>
        /// Certificates: this PC's own service is accepted only with the fingerprint it published.
        /// Anything else (a DSM with its own certificate, 0.6.8) is shown to the person, who can
        /// accept it once or always; "always" remembers that exact certificate for that address.
        /// </summary>
        protected virtual void OnCertError(object s, CoreWebView2ServerCertificateErrorDetectedEventArgs e)
        {
            try
            {
                string fp, subject;
                using (var cert = e.ServerCertificate.ToX509Certificate2())
                {
                    fp = Program.Sha256Hex(cert.RawData);
                    subject = cert.Subject;
                }
                var u = new Uri(e.RequestUri);
                bool local = string.Equals(u.Host, "localhost", StringComparison.OrdinalIgnoreCase) || u.Host == "127.0.0.1";
                if (local)
                {
                    var pin = Program.PinnedFingerprint();
                    if (pin != "") Program.Fingerprint = pin;
                    e.Action = u.Port == Program.Port && pin != "" && fp == pin
                        ? CoreWebView2ServerCertificateErrorAction.AlwaysAllow
                        : CoreWebView2ServerCertificateErrorAction.Cancel;
                    return;
                }
                var hp = u.Host + ":" + u.Port;
                if (WinStore.Get("certs", hp) == fp) { e.Action = CoreWebView2ServerCertificateErrorAction.AlwaysAllow; return; }
                var d = e.GetDeferral();
                try
                {
                    BeginInvoke((Action)(() =>
                    {
                        try
                        {
                            if (IsDisposed) { e.Action = CoreWebView2ServerCertificateErrorAction.Cancel; return; }
                            var r = MessageBox.Show(this,
                                $"{u.Host} shows a certificate Windows does not trust ({e.ErrorStatus}).\n\nIssued to: {subject}\nSHA-256: {fp.Substring(0, 32)}…\n\n" +
                                "A Synology or other device on your own network usually has a certificate of its own, so this is expected there.\n\n" +
                                "Yes: accept it and remember it for this address.\nNo: accept it this time only.\nCancel: do not connect.",
                                "Untrusted certificate", MessageBoxButtons.YesNoCancel, MessageBoxIcon.Warning, MessageBoxDefaultButton.Button3);
                            if (r == DialogResult.Yes) WinStore.Set("certs", hp, fp);
                            e.Action = r == DialogResult.Cancel ? CoreWebView2ServerCertificateErrorAction.Cancel : CoreWebView2ServerCertificateErrorAction.AlwaysAllow;
                        }
                        catch { e.Action = CoreWebView2ServerCertificateErrorAction.Cancel; }
                        finally { d.Complete(); }
                    }));
                }
                catch { e.Action = CoreWebView2ServerCertificateErrorAction.Cancel; d.Complete(); }
            }
            catch { e.Action = CoreWebView2ServerCertificateErrorAction.Cancel; }
        }

        bool glass;
        /// <summary>
        /// Pop-out windows (0.6.9): with "background transparency" the page paints its
        /// background see-through and the window lets the desktop show behind it, while the
        /// text and controls stay solid. The page's transparent pixels need a window that
        /// composes with what is behind it (Windows' accent policy), and WebView2 with a
        /// transparent default background.
        /// </summary>
        void SetGlass(bool on)
        {
            if (glass == on) return;
            glass = on;
            try
            {
                if (on) { BackColor = Color.Black; web.DefaultBackgroundColor = Color.Transparent; }
                else { BackColor = Color.FromArgb(15, 18, 21); web.DefaultBackgroundColor = BackColor; }
                var acc = new Native.AccentPolicy { AccentState = on ? 2 : 0, AccentFlags = on ? 2 : 0, GradientColor = 0 }; // 2: transparent gradient
                int size = Marshal.SizeOf(acc);
                IntPtr ptr = Marshal.AllocHGlobal(size);
                try
                {
                    Marshal.StructureToPtr(acc, ptr, false);
                    var d = new Native.WinCompAttrData { Attribute = 19, Data = ptr, SizeOfData = size }; // WCA_ACCENT_POLICY
                    Native.SetWindowCompositionAttribute(Handle, ref d);
                }
                finally { Marshal.FreeHGlobal(ptr); }
            }
            catch { }
        }

        public CoreWebView2 CoreWeb => !IsDisposed && !web.IsDisposed ? web.CoreWebView2 : null;
        protected virtual void ReopenSelf() { }
        /// <summary>Downloads and previews open in the person's browser.</summary>
        protected virtual void OnNewWindow(string uri)
        {
            if (!Uri.TryCreate(uri, UriKind.Absolute, out var u)) return;
            if (!string.Equals(u.Scheme, Uri.UriSchemeHttp, StringComparison.OrdinalIgnoreCase) &&
                !string.Equals(u.Scheme, Uri.UriSchemeHttps, StringComparison.OrdinalIgnoreCase)) return;
            try { Process.Start(new ProcessStartInfo(u.AbsoluteUri) { UseShellExecute = true }); } catch { }
        }

        // this PC's controllers, read for the page while it forwards them (PadReader.cs)
        PadReader padReader;
        void WatchPads(bool on)
        {
            padReader?.Dispose();
            padReader = null;
            if (!on) return;
            padReader = new PadReader(m =>
            {
                try { if (!IsDisposed && IsHandleCreated) BeginInvoke((Action)(() => { try { web.CoreWebView2?.PostWebMessageAsString(m); } catch { } })); }
                catch { }
            });
        }

        // The splash card of a remote screen (WebRTC or VNC). A window made for one screen opens
        // unseen behind its card; a window that is there already gets one over it when the page
        // asks ("splash:open:KEY\nTO"). The page says how far connecting is ("splash:go:STAGE:TEXT",
        // "splash:names:FROM\nTO\nVERSION"), that the picture is there ("splash:done"), or that
        // it has something to tell or ask ("splash:end").
        protected SplashCard card;
        protected bool unseen; // this window must not show yet
        string heldGesture;
        double pageOpacity = 1;
        int cardHeard, cardLimit;
        System.Windows.Forms.Timer cardWatch;
        protected void StartCard(string key, string to)
        {
            Action cancel = () =>
            {
                try { BeginInvoke((Action)(() => { if (unseen) Close(); else { DropCard(); PostPage("splash:cancel"); } })); } catch { }
            };
            try { card = SplashCard.Open(key, to, Bounds, DeviceDpi > 0 ? DeviceDpi : 96, cancel); }
            catch (Exception x) { WebViewDiag.Log("splash card: " + x.Message); }
            CardHeard(30000);
            if (card == null) { EndCard(); return; }
            if (cardWatch == null)
            {
                cardWatch = new System.Windows.Forms.Timer { Interval = 250 };
                cardWatch.Tick += (o, e) => { if (card != null && Environment.TickCount - cardHeard > cardLimit) EndCard(); }; // never left up
            }
            cardWatch.Start();
        }
        void CardHeard(int limit) { cardHeard = Environment.TickCount; cardLimit = limit; }
        /// <summary>Takes the card away and nothing else.</summary>
        protected void DropCard()
        {
            cardWatch?.Stop();
            card?.End();
            card = null;
        }
        /// <summary>The card goes, and a window that waited behind it shows.</summary>
        protected void EndCard()
        {
            if (!unseen) { DropCard(); return; }
            unseen = false;
            // only when the person is still here, not when they went on in another program
            bool front = card == null || ContainsFocus || Form.ActiveForm == this || Native.GetForegroundWindow() == Handle || Native.GetForegroundWindow() == card.Window;
            Opacity = pageOpacity;
            DropCard();
            if (front) { Activate(); if (!web.IsDisposed && web.Visible) web.Focus(); }
            var g = heldGesture; heldGesture = null;
            if (g != null) Gesture(g);
        }
        void CardMessage(string m)
        {
            if (m.StartsWith("open:"))
            {
                var o = m.Substring(5).Split('\n');
                if (card == null && !unseen && Visible && o.Length == 2 && System.Text.RegularExpressions.Regex.IsMatch(o[0], @"^[a-z]+-[A-Za-z0-9_.\-]{1,80}$")) StartCard(o[0], o[1]);
                return;
            }
            var c = card;
            if (c == null) return;
            if (m == "end") { EndCard(); return; }
            if (m == "done") { CardHeard(3000); c.Finish(() => { try { BeginInvoke((Action)(() => { if (card == c) EndCard(); })); } catch { } }); return; }
            if (m.StartsWith("names:"))
            {
                var n = m.Substring(6).Split('\n');
                if (n.Length == 3) c.Names(n[0], n[1], n[2]);
                return;
            }
            var p = m.Split(new[] { ':' }, 3);
            if (p.Length == 3 && p[0] == "go" && int.TryParse(p[1], out var stage)) { c.Go(stage, p[2]); CardHeard(stage == 4 ? 6000 : 30000); }
        }

        protected virtual void OnPageMessage(string msg)
        {
            if (msg != null && msg.StartsWith("win:")) WindowCommand(msg);
        }

        /// <summary>Window commands from the page.</summary>
        protected virtual bool WindowCommand(string msg)
        {
            switch (msg)
            {
                case "win:drag": // older pages, and runtimes without app-region support
                    if (Control.MouseButtons != MouseButtons.Left) return true;
                    Native.ReleaseCapture();
                    Native.SendMessage(Handle, WM_NCLBUTTONDOWN, (IntPtr)HTCAPTION, IntPtr.Zero);
                    return true;
                case "win:grab": StartGrab(); return true;
                case "win:grabend": EndGrab(); return true;
                case "win:min": WindowState = FormWindowState.Minimized; return true;
                case "win:max":
                    // a double-click can arrive twice (Windows from the title, the page from its bar):
                    // the second would undo the first
                    if (Environment.TickCount - zoomedAt >= 0 && Environment.TickCount - zoomedAt < SystemInformation.DoubleClickTime) return true;
                    zoomedAt = Environment.TickCount;
                    WindowState = Zoomed ? FormWindowState.Normal : FormWindowState.Maximized; return true;
                case "win:close": Close(); return true;
                case "win:quit": // 0.8.8: the same orderly close as the tray's "Close the tray app"
                    if (TrayContext.Current != null) BeginInvoke((Action)(() => TrayContext.Current.QuitNow())); else Application.Exit();
                    return true;
            }
            if (msg.StartsWith("win:share:")) { var k = msg.Substring(10); SetSharing(k == "screen" || k == "camera" ? k : ""); return true; }
            if (msg.StartsWith("win:pads:")) { WatchPads(msg.EndsWith("1")); return true; }
            if (msg.StartsWith("win:padrumble:"))
            {
                var p = msg.Substring(14).Split(':');
                if (p.Length == 3 && uint.TryParse(p[0], out var i) && byte.TryParse(p[1], out var large) && byte.TryParse(p[2], out var small) && i < 8) { if (i < 4) PadReader.Rumble(i, large, small); else SonyPads.Rumble(i - 4, large, small); }
                return true;
            }
            if (msg.StartsWith("win:glass:")) { SetGlass(msg.EndsWith("1")); return true; }
            if (msg.StartsWith("win:frame:")) { SetBorderless(msg.EndsWith("0")); return true; }
            // 0.9.3: the page asks to resize from an edge of a borderless window (a WM_NCHITTEST code)
            if (msg.StartsWith("win:size:"))
            {
                if (int.TryParse(msg.Substring(9), out var ht) && ht >= 10 && ht <= 17) StartSize(ht);
                return true;
            }
            if (msg.StartsWith("win:bg:") && glass) return true;
            if (msg.StartsWith("win:bg:"))
            {
                // the page's title-bar colour, so the resize strip above it matches
                try { BackColor = ColorTranslator.FromHtml(msg.Substring(7)); web.DefaultBackgroundColor = BackColor; } catch { }
                return true;
            }
            if (msg.StartsWith("win:opacity:"))
            {
                if (double.TryParse(msg.Substring(12), System.Globalization.NumberStyles.Float, System.Globalization.CultureInfo.InvariantCulture, out var o))
                {
                    // 0.9.2: only on a change. Setting Opacity or TopMost again re-applies the window's
                    // styles and place in the stack: setting TopMost (even to off) lifts the window
                    // over every other one, which the page did each time the pointer crossed it.
                    var v = Math.Max(0.25, Math.Min(1, o));
                    if (unseen) { pageOpacity = v; return true; } // still behind its splash card
                    if (Math.Abs(Opacity - v) > 0.001) Opacity = v;
                }
                return true;
            }
            if (msg.StartsWith("win:top:")) { var t = msg.EndsWith("1"); if (TopMost != t) TopMost = t; return true; }
            // 0.9.2: the Windows 11 frame line, hidden while the window is see-through (DWMWA_BORDER_COLOR:
            // DWMWA_COLOR_NONE, or DWMWA_COLOR_DEFAULT to bring it back). Ignored before Windows 11.
            if (msg.StartsWith("win:border:"))
            {
                int c = msg.EndsWith("1") ? unchecked((int)0xFFFFFFFF) : unchecked((int)0xFFFFFFFE);
                try { Native.DwmSetWindowAttribute(Handle, 34, ref c, 4); } catch { }
                return true;
            }
            // 0.7.7: the page asks for the size its controls need ("win:fit:W:H", in page pixels)
            if (msg.StartsWith("win:fit:")) { FitTo(msg.Substring(8)); return true; }
            if (msg.StartsWith("win:mini:")) { SetMini(msg.Substring(9)); return true; }
            if (msg.StartsWith("win:shortcut:")) { DeskShortcut(msg.Substring(13)); return true; }
            if (msg.StartsWith("win:gesture:")) { Gesture(msg.Substring(12)); return true; }
            if (msg.StartsWith("win:pop:")) { TrayContext.Current?.OpenPop(msg.Substring(8), Cursor.Position); return true; }
            // the window now shows another computer (the title bar's list)
            if (msg.StartsWith("win:route:")) { if (this is PopForm moved) TrayContext.Current?.MovePop(moved, msg.Substring(10)); return true; }
            if (msg.StartsWith("win:main:")) { TrayContext.Current?.OpenMain(msg.Substring(9)); return true; }
            if (msg.StartsWith("win:icon:")) { (this as PopForm)?.SetAddonIcon(msg.Substring(9)); return true; }
            if (msg.StartsWith("win:dsm:")) { TrayContext.Current?.OpenDsm(msg.Substring(8)); return true; }
            // 0.7.5: the page's clipboard, read and written here (see clipRead in core.js)
            if (msg.StartsWith("win:clipread:"))
            {
                string t = ""; try { t = Clipboard.ContainsText() ? Clipboard.GetText() : ""; } catch { }
                try { web.CoreWebView2.PostWebMessageAsString("clip:" + msg.Substring(13) + ":" + t); } catch { }
                return true;
            }
            // 0.7.6: Move from this computer: the originals go to the Recycle Bin after the upload
            if (msg.StartsWith("win:recycle:"))
            {
                try
                {
                    var list = new JavaScriptSerializer().Deserialize<List<string>>(msg.Substring(12));
                    foreach (var p in list ?? new List<string>())
                    {
                        try
                        {
                            if (File.Exists(p)) Microsoft.VisualBasic.FileIO.FileSystem.DeleteFile(p, Microsoft.VisualBasic.FileIO.UIOption.OnlyErrorDialogs, Microsoft.VisualBasic.FileIO.RecycleOption.SendToRecycleBin);
                            else if (Directory.Exists(p)) Microsoft.VisualBasic.FileIO.FileSystem.DeleteDirectory(p, Microsoft.VisualBasic.FileIO.UIOption.OnlyErrorDialogs, Microsoft.VisualBasic.FileIO.RecycleOption.SendToRecycleBin);
                        }
                        catch { }
                    }
                }
                catch { }
                return true;
            }
            // 0.7.6: push to talk in every program while voice is connected (0 = stop watching)
            if (msg.StartsWith("win:ptt:")) { int.TryParse(msg.Substring(8), out var vk); WatchPtt(vk); return true; }
            if (msg.StartsWith("win:hwdecode:")) { var on = msg.EndsWith("1"); WinStore.Set("app", "hwdecode", on ? "1" : "0"); TrayContext.Current?.SyncHwDec(on); return true; }
            if (msg == "win:reopen") { ReopenSelf(); return true; }
            if (msg.StartsWith("win:clipwrite:")) { try { var t = msg.Substring(14); if (t.Length > 0) Clipboard.SetText(t); } catch { } return true; }
            // 1.0: text for Notepad and an HTML table for Excel/Word on the clipboard together
            if (msg.StartsWith("win:cliprich:")) { try { var d = new JavaScriptSerializer().Deserialize<Dictionary<string, string>>(msg.Substring(13)); ClipRich(d.ContainsKey("t") ? d["t"] : "", d.ContainsKey("h") ? d["h"] : ""); } catch { } return true; }
            // 0.8.2: HEVC Video Extensions (installed? open the Store page)
            if (msg.StartsWith("win:hevc:")) { Reply("hevc:" + msg.Substring(9) + ":" + (Hevc.Installed() ? "1" : "0")); return true; }
            if (msg.StartsWith("win:hevcstore")) { Hevc.OpenStore(msg.EndsWith(":paid")); return true; }
            // 0.8.2: open a Files video in a player on this PC
            if (msg.StartsWith("win:players:"))
            {
                var list = LocalPlayer.Players().Select(p => new Dictionary<string, string> { { "name", p.Key }, { "exe", p.Value } }).ToList();
                Reply("players:" + msg.Substring(12) + ":" + new JavaScriptSerializer().Serialize(list));
                return true;
            }
            if (msg.StartsWith("win:pickvnc:"))
            {
                var parts = msg.Split(new[] { ':' }, 4);
                if (parts.Length == 4 && System.Text.RegularExpressions.Regex.IsMatch(parts[3], @"^127\.0\.0\.1:\d{1,5}$"))
                {
                    var rid = parts[2]; var vaddr = parts[3];
                    var hp = vaddr.Split(':');
                    BeginInvoke((Action)(() =>
                    {
                        bool ok = false;
                        using (var d = new OpenFileDialog { Title = "Choose a VNC viewer", Filter = "VNC viewers (*.exe)|*.exe", InitialDirectory = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles) })
                            if (d.ShowDialog(this) == DialogResult.OK && File.Exists(d.FileName))
                            {
                                if (IsVncServerExe(d.FileName))
                                {
                                    MessageBox.Show(this, Path.GetFileName(d.FileName) + " is a VNC server, not a viewer. Choose the viewer instead (for example TightVNC Viewer, tvnviewer.exe, or TigerVNC Viewer, vncviewer.exe).", "Choose a VNC viewer", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                                    Reply("clip:" + rid + ":none");
                                    return;
                                }
                                WinStore.Set("app", "vncviewer", d.FileName);
                                try { Process.Start(new ProcessStartInfo(d.FileName, VncArgs(d.FileName, hp[0], hp[1])) { UseShellExecute = false }); ok = true; } catch { }
                            }
                        Reply("clip:" + rid + ":" + (ok ? "ok" : "none"));
                    }));
                }
                return true;
            }
            if (msg.StartsWith("win:pickexe:"))
            {
                var id = msg.Substring(12);
                BeginInvoke((Action)(() =>
                {
                    string path = "";
                    using (var d = new OpenFileDialog { Title = "Choose a player", Filter = "Programs (*.exe)|*.exe", InitialDirectory = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles) })
                        if (d.ShowDialog(this) == DialogResult.OK)
                        {
                            path = d.FileName;
                            LocalPlayer.AllowPicked(path);
                        }
                    Reply("pickexe:" + id + ":" + path);
                }));
                return true;
            }
            if (msg.StartsWith("win:openwith:")) { OpenWith(msg.Substring(13)); return true; }
            if (msg == "win:relaunch") { BeginInvoke((Action)(() => TrayContext.Current?.Restart())); return true; }
            return false;
        }

        /// <summary>The page asks about this computer's desktop icons: {"a":…,"id":…,"name":…}.</summary>
        void DeskShortcut(string payload)
        {
            try
            {
                var d = new JavaScriptSerializer().Deserialize<Dictionary<string, string>>(payload);
                string V(string k) => d.TryGetValue(k, out var v) ? v : "";
                Reply("shortcuts:" + new JavaScriptSerializer().Serialize(DeskShortcuts.Do(V("a"), V("id"), V("name"))));
            }
            catch (Exception e) { Reply("shortcuterr:" + e.Message); }
        }

        /// <summary>
        /// A shortcut that opens in full screen or game mode: both need a click, so the window's
        /// own button is pressed as the person ("f" full screen, "g" game mode).
        /// </summary>
        protected async void Gesture(string what)
        {
            if (unseen) { heldGesture = what; return; } // its splash card is still up
            try
            {
                foreach (var button in new[] { what.Contains("f") ? "full" : null, what.Contains("g") ? "game" : null })
                {
                    if (button == null || IsDisposed || web.CoreWebView2 == null) continue;
                    var script = "document.querySelector('[data-rw=" + button + "]')?.click()";
                    await web.CoreWebView2.CallDevToolsProtocolMethodAsync("Runtime.evaluate",
                        new JavaScriptSerializer().Serialize(new Dictionary<string, object> { { "expression", script }, { "userGesture", true } }));
                }
            }
            catch { }
        }

        void Reply(string m) { try { web.CoreWebView2?.PostWebMessageAsString(m); } catch { } }

        async void OpenWith(string json)
        {
            if (IsDisposed || web.IsDisposed || web.CoreWebView2 == null) return;
            string id = "", err;
            try
            {
                var o = new JavaScriptSerializer().Deserialize<Dictionary<string, string>>(json);
                o.TryGetValue("id", out id);
                var cookies = await web.CoreWebView2.CookieManager.GetCookiesAsync($"https://localhost:{Program.Port}/");
                if (IsDisposed || web.IsDisposed) return;
                var sess = cookies.FirstOrDefault(c => c.Name == "at_session")?.Value ?? "";
                var exe = o["exe"]; var loc = o["loc"]; var name = o.ContainsKey("name") ? o["name"] : "video";
                err = await Task.Run(() => LocalPlayer.Open(exe, loc, name, sess));
            }
            catch (Exception e) { err = e.Message; }
            if (!IsDisposed && !web.IsDisposed) Reply("openwith:" + id + ":" + err);
        }
    }

    /// <summary>Per-window settings in HKCU (positions, remembered certificates, open pop-outs).</summary>
    internal static class WinStore
    {
        const string Root = @"Software\ActionTunnel\Desktop\Windows\";
        static string Clean(string k) => new string(k.Select(c => char.IsLetterOrDigit(c) || c == '-' || c == '_' ? c : '_').ToArray());
        public static string Get(string key, string name)
        {
            try { using (var k = Registry.CurrentUser.OpenSubKey(Root + Clean(key))) return k?.GetValue(name) as string ?? ""; } catch { return ""; }
        }
        public static void Set(string key, string name, string v)
        {
            try { using (var k = Registry.CurrentUser.CreateSubKey(Root + Clean(key))) { if (v == null) k.DeleteValue(name, false); else k.SetValue(name, v); } } catch { }
        }
    }

    internal sealed class MainForm : WebForm
    {
        public MainForm() : base(true)
        {
            Text = "Action Tunnel";
            MinimumSize = new Size(420, 560);
            Key = "main";
            PlaceWindow(1360, 900);
            // Shown at once, before the embedded browser exists, so opening the window
            // never shows a blank black frame. It names each step while the window starts.
            splashFont = new Font("Segoe UI", 12f);
            splash = new Label
            {
                Dock = DockStyle.Fill, TextAlign = ContentAlignment.MiddleCenter, ForeColor = Color.FromArgb(169, 182, 194),
                BackColor = BackColor, Font = splashFont, Text = "Action Tunnel\n\nStarting…",
            };
            splash.MouseDown += (o, e) => { if (e.Button == MouseButtons.Left) { Native.ReleaseCapture(); Native.SendMessage(Handle, 0xA1, (IntPtr)2, IntPtr.Zero); } };
            web.Visible = false;
            Controls.Add(splash);
            Load += async (o, e) => { try { await InitAsync(); } catch { } };
        }

        readonly Font splashFont;
        readonly Label splash;
        bool showingExplain;
        VoiceNativeShare voiceShare;

        void EndNativeShare()
        {
            var vs = voiceShare; voiceShare = null;
            if (vs != null) _ = Task.Run(() => vs.Dispose());
        }

        public override void StopSharing()
        {
            base.StopSharing();
            EndNativeShare(); // also when the page no longer answers
        }

        protected override void ShareLost()
        {
            EndNativeShare();
            base.ShareLost();
        }
        LoopbackAudio voiceSound;

        void StopVoiceSound()
        {
            var a = voiceSound; voiceSound = null;
            if (a != null) _ = Task.Run(() => a.Dispose());
        }

        void PostPage(string s)
        {
            if (IsDisposed || web == null || web.IsDisposed) return;
            try { BeginInvoke((Action)(() => { if (!IsDisposed && web != null && !web.IsDisposed) try { web.CoreWebView2?.PostWebMessageAsString(s); } catch { } })); }
            catch { }
        }

        /// <summary>
        /// The sound of a Voice screen share, captured here and not by the browser, so the voice chat
        /// (which plays in this app's own pages) is never part of it. "vsound:start:0" is everything
        /// but this app; a window handle instead is that program alone.
        /// </summary>
        void VoiceSound(string msg)
        {
            if (msg == "vsound:list")
            {
                PostPage("vsound:list:" + new JavaScriptSerializer().Serialize(PlaySources.SoundApps()));
                return;
            }
            StopVoiceSound();
            if (!msg.StartsWith("vsound:start:") || !long.TryParse(msg.Substring(13), out var hwnd)) return;
            LoopbackAudio a = null;
            int pending = 0; bool told = false;
            a = new LoopbackAudio(pkt =>
            {
                if (voiceSound != a) return;
                if (!told && a.Error != "") { told = true; PostPage("vsound:err:" + a.Error); }
                // at most 200 ms waiting for the UI thread: sound is dropped rather than late
                if (Interlocked.Increment(ref pending) > 10) { Interlocked.Decrement(ref pending); return; }
                var s = "vsound:f:" + Convert.ToBase64String(pkt);
                try { BeginInvoke((Action)(() => { Interlocked.Decrement(ref pending); if (voiceSound == a) try { web.CoreWebView2?.PostWebMessageAsString(s); } catch { } })); }
                catch { Interlocked.Decrement(ref pending); }
            }) { Strict = true, KeepSpeakers = true, Bitrate = 96000 };
            if (hwnd > 0)
            {
                a.OnlyProcess = PlaySources.SoundProcess(hwnd);
                if (a.OnlyProcess == 0) { PostPage("vsound:err:that program has closed"); return; }
            }
            else a.LeaveOutApp = (int)web.CoreWebView2.BrowserProcessId; // where this app's pages, and the voice chat, play
            voiceSound = a;
            a.Start();
        }
        void Step(string text) { if (!splash.IsDisposed) splash.Text = "Action Tunnel\n\n" + text; }

        protected override bool AllowLocalExplainMessage(string source, string msg) =>
            showingExplain && string.Equals(source, "about:blank", StringComparison.OrdinalIgnoreCase) &&
            (msg == "win:min" || msg == "win:close" || msg == "install" || msg == "start" || msg == "retry");

        string pendingPage = ""; // asked for before the app's page was there

        // OpenPage goes to a page of the app, e.g. "tools/wol?node=…" (only our own routes).
        public void OpenPage(string page)
        {
            if (!System.Text.RegularExpressions.Regex.IsMatch(page, @"^[A-Za-z0-9/?=&%._-]+$")) return;
            var core = web.IsDisposed ? null : web.CoreWebView2;
            if (core != null && core.Source.StartsWith($"https://localhost:{Program.Port}/", StringComparison.OrdinalIgnoreCase))
                _ = core.ExecuteScriptAsync($"location.hash='#/{page}'");
            else pendingPage = page;
        }

        // ShowPage swaps the splash for the browser once the first page has drawn.
        void ShowPage()
        {
            if (web.Visible) return;
            web.Visible = true;
            splash.Visible = false;
        }

        // A small page with a spinner, shown in the browser while the service is looked for.
        static string Busy(string text) =>
            "<!doctype html><html><body style=\"margin:0;background:#0F1215;color:#A9B6C2;font:15px Segoe UI,system-ui,sans-serif;display:flex;flex-direction:column;gap:16px;align-items:center;justify-content:center;height:100vh;app-region:drag\">" +
            "<style>@keyframes s{to{transform:rotate(360deg)}}</style><div style=\"width:28px;height:28px;border:3px solid #2A3540;border-top-color:#55D2F1;border-radius:50%;animation:s .8s linear infinite\"></div>" +
            "<div>" + System.Net.WebUtility.HtmlEncode(text) + "</div></body></html>";

        async Task InitAsync()
        {
            Step("Preparing the window…");
            if (!await InitWebAsync())
            {
                if (IsDisposed || web.IsDisposed) return;
                MessageBox.Show("The Microsoft Edge WebView2 Runtime is not installed, so Action Tunnel opens in your browser instead. Install the runtime from microsoft.com/edge/webview2 for the built-in window.",
                    "Action Tunnel", MessageBoxButtons.OK, MessageBoxIcon.Information);
                try { Process.Start(new ProcessStartInfo($"https://localhost:{Program.Port}/") { UseShellExecute = true }); } catch { }
                Close();
                return;
            }
            if (IsDisposed || web.IsDisposed || web.CoreWebView2 == null) return;
            web.CoreWebView2.NavigationStarting += (s2, e2) =>
            {
                if (Uri.TryCreate(e2.Uri, UriKind.Absolute, out var nu) &&
                    (string.Equals(nu.Scheme, Uri.UriSchemeHttp, StringComparison.OrdinalIgnoreCase) ||
                     string.Equals(nu.Scheme, Uri.UriSchemeHttps, StringComparison.OrdinalIgnoreCase)))
                    showingExplain = false;
            };
            web.CoreWebView2.NavigationCompleted += (s2, e2) => ShowPage();
            // settings pop-outs saved while this window had no page yet
            web.CoreWebView2.NavigationCompleted += (s2, e2) => _ = PopSettings.FlushAsync(web.CoreWebView2);
            showingExplain = false;
            web.CoreWebView2.NavigateToString(Busy("Looking for the Action Tunnel service…"));
            // The fingerprint comes from the running service; there is nothing to wait for
            // when the service is not installed, so the explanation shows at once.
            if (ServiceState() != "NotInstalled")
                for (int i = 0; i < 20 && string.IsNullOrEmpty(Program.Fingerprint); i++)
                {
                    await Task.Delay(250);
                    if (IsDisposed || web.IsDisposed) return;
                }
            if (IsDisposed || web.IsDisposed) return;
            await OpenOrExplainAsync();
        }

        /// <summary>After the service restarted (tray › Restart Action Tunnel): wait for it, then reload.</summary>
        public async void Reconnect()
        {
            if (IsDisposed || web.IsDisposed || web.CoreWebView2 == null) return;
            showingExplain = false;
            try { web.CoreWebView2.NavigateToString(Busy("Restarting the Action Tunnel service…")); } catch { }
            await Task.Delay(3000);
            if (IsDisposed || web.IsDisposed) return;
            for (int i = 0; i < 60 && !await Task.Run(() => ServiceAnswers()); i++)
            {
                if (IsDisposed || web.IsDisposed) return;
                await Task.Delay(1000);
                if (IsDisposed || web.IsDisposed) return;
            }
            if (IsDisposed || web.IsDisposed) return;
            await OpenOrExplainAsync();
        }

        public static bool ServiceAnswers()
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
            if (IsDisposed || web.IsDisposed) return;
            if (await Task.Run(() => ServiceAnswers()))
            {
                if (IsDisposed || web.IsDisposed || web.CoreWebView2 == null) return;
                showingExplain = false;
                try { web.CoreWebView2.NavigateToString(Busy("Opening Action Tunnel…")); } catch { }
                if (string.IsNullOrEmpty(Program.Fingerprint)) Program.Fingerprint = Program.PinnedFingerprint();
                var at = pendingPage == "" ? "" : "#/" + pendingPage;
                pendingPage = "";
                try { web.CoreWebView2.Navigate($"https://localhost:{Program.Port}/{at}"); } catch { }
                return;
            }
            if (IsDisposed || web.IsDisposed || web.CoreWebView2 == null) return;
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
            var bar = "<div style=\"position:fixed;top:0;left:0;right:0;height:36px;display:flex;justify-content:flex-end;align-items:center;gap:2px;padding:0 4px;app-region:drag\">" +
                "<button onclick=\"chrome.webview.postMessage('win:min')\" style=\"app-region:no-drag;background:none;border:0;color:#A9B6C2;width:40px;height:30px;font-size:16px\">&#x2013;</button>" +
                "<button onclick=\"chrome.webview.postMessage('win:close')\" style=\"app-region:no-drag;background:none;border:0;color:#A9B6C2;width:40px;height:30px;font-size:16px\">&#x2715;</button></div>";
            var html = "<!doctype html><html><body style=\"margin:0;background:#0F1215;color:#E8EDF2;font:15px Segoe UI,system-ui,sans-serif;display:flex;align-items:center;justify-content:center;height:100vh\">" + bar +
                "<div style=\"max-width:560px;padding:32px;background:#161B20;border:1px solid #2A3540;border-radius:16px\">" +
                $"<h2 style=\"margin:0 0 12px\">{title}</h2><p style=\"color:#A9B6C2;line-height:1.5\">{text}</p>" +
                (button != "" ? $"<button onclick=\"chrome.webview.postMessage('{action}')\" style=\"background:#55D2F1;color:#091F25;border:0;border-radius:10px;padding:12px 18px;font-weight:600;font-size:15px;cursor:pointer\">{button}</button> " : "") +
                "<button onclick=\"chrome.webview.postMessage('retry')\" style=\"background:#202830;color:#E8EDF2;border:1px solid #2A3540;border-radius:10px;padding:12px 18px;font-size:15px;cursor:pointer\">Try again</button>" +
                "</div></body></html>";
            showingExplain = true;
            try { web.CoreWebView2.NavigateToString(html); } catch { }
        }

        static string FindInstaller()
        {
            var dir = Path.GetDirectoryName(Application.ExecutablePath) ?? "";
            foreach (var p in new[] { Path.Combine(dir, "Install.cmd"), Path.Combine(Path.GetDirectoryName(dir) ?? "", "Install.cmd") })
                if (File.Exists(p)) return p;
            return null;
        }

        protected override bool WindowCommand(string msg)
        {
            if (msg == "win:close") { Hide(); return true; } // the main window goes to the tray
            return base.WindowCommand(msg);
        }

        protected override async void OnPageMessage(string msg)
        {
            if (msg != null && msg.StartsWith("win:")) { WindowCommand(msg); return; }
            // 0.7.9: VNC opens in a VNC viewer found on this PC (TightVNC, TigerVNC, RealVNC,
            // UltraVNC), else in whatever handles vnc:// links; "none" when neither is there
            if (msg != null && msg.StartsWith("vnc:"))
            {
                var parts = msg.Split(new[] { ':' }, 3);
                // 0.8.9: a trailing ":u" asks for a viewer that signs in with user name + password
                var userAuth = parts.Length == 3 && parts[2].EndsWith(":u");
                if (userAuth) parts[2] = parts[2].Substring(0, parts[2].Length - 2);
                if (parts.Length == 3 && System.Text.RegularExpressions.Regex.IsMatch(parts[2], @"^127\.0\.0\.1:\d{1,5}$"))
                {
                    var rid = parts[1]; var vaddr = parts[2];
                    var ok = await Task.Run(() => OpenVnc(vaddr, userAuth));
                    if (!IsDisposed && !web.IsDisposed) try { web.CoreWebView2?.PostWebMessageAsString("clip:" + rid + ":" + (ok ? "ok" : "none")); } catch { }
                }
                return;
            }
            if (msg != null && msg.StartsWith("vsound:")) { VoiceSound(msg); return; }
            // after 1.0.9: the screens and windows, with small pictures, for the share picker
            if (msg == "vsrc:identify") { ScreenNumbers.Show(); return; }
            if (msg == "vsrc:list")
            {
                _ = Task.Run(() => PostPage("vsrc:list:" + new JavaScriptSerializer { MaxJsonLength = 8 << 20 }.Serialize(PlaySources.List(true))));
                return;
            }
            if (msg != null && msg.StartsWith("vshare:"))
            {
                if (msg == "vshare:stop")
                {
                    var vs = voiceShare; voiceShare = null;
                    if (vs != null) _ = Task.Run(() => vs.Dispose());
                    return;
                }
                if (msg.StartsWith("vshare:hevc:")) { voiceShare?.SetHevc(msg.EndsWith("1")); return; }
                if (msg.StartsWith("vshare:twin:")) { voiceShare?.SetTwin(msg.EndsWith("1")); return; }
                if (msg.StartsWith("vshare:pause:")) { voiceShare?.SetPaused(msg.EndsWith("1")); return; }
                if (msg == "vshare:key")
                {
                    voiceShare?.KeyFrame();
                    return;
                }
                // after 1.0.9: another screen, window or picture setting while sharing
                if (msg.StartsWith("vshare:set:")) { voiceShare?.Change(VoiceNativeShare.Settings.Parse(msg.Substring(11).Split(':'))); return; }
                if (msg.StartsWith("vshare:start:"))
                {
                    var old = voiceShare; voiceShare = null;
                    if (old != null) _ = Task.Run(() => old.Dispose());
                    int uiPending = 0;
                    Action<string> post = s =>
                    {
                        if (IsDisposed || web == null || web.IsDisposed) return;
                        try
                        {
                            BeginInvoke((Action)(() =>
                            {
                                if (!IsDisposed && web != null && !web.IsDisposed)
                                    try { web.CoreWebView2?.PostWebMessageAsString(s); } catch { }
                            }));
                        }
                        catch { }
                    };
                    Func<string, bool> postFrame = s =>
                    {
                        if (IsDisposed || web == null || web.IsDisposed) return false;
                        // Cap queued video frames at 8 so brief WinForms UI hiccups don't drop 60 fps frames
                        // while still bounding latency (dropped frames trigger a keyframe gate).
                        if (Interlocked.Increment(ref uiPending) > 8)
                        {
                            Interlocked.Decrement(ref uiPending);
                            return false;
                        }
                        try
                        {
                            BeginInvoke((Action)(() =>
                            {
                                try
                                {
                                    if (!IsDisposed && web != null && !web.IsDisposed)
                                        try { web.CoreWebView2?.PostWebMessageAsString(s); } catch { }
                                }
                                finally { Interlocked.Decrement(ref uiPending); }
                            }));
                            return true;
                        }
                        catch
                        {
                            Interlocked.Decrement(ref uiPending);
                            return false;
                        }
                    };
                    var ns = new VoiceNativeShare(post, postFrame, VoiceNativeShare.Settings.Parse(msg.Substring(13).Split(':')));
                    voiceShare = ns;
                    ns.Start();
                    return;
                }
                return;
            }
            if (msg != null && msg.StartsWith("rdp:"))
            {
                // only local tunnel addresses opened by the service
                var addr = msg.Substring(4);
                if (System.Text.RegularExpressions.Regex.IsMatch(addr, @"^127\.0\.0\.1:\d{1,5}$"))
                    try { Process.Start(new ProcessStartInfo("mstsc.exe", "/v:" + addr) { UseShellExecute = true }); } catch { }
                return;
            }
            if (msg != "install" && msg != "start" && msg != "retry") return;
            try
            {
                if (msg == "install" && FindInstaller() is string inst)
                    Process.Start(new ProcessStartInfo(inst) { UseShellExecute = true, Verb = "runas", WorkingDirectory = Path.GetDirectoryName(inst) });
                else if (msg == "start")
                    Process.Start(new ProcessStartInfo("sc.exe", "start ActionTunnel") { UseShellExecute = true, Verb = "runas", WindowStyle = ProcessWindowStyle.Hidden });
            }
            catch { /* the user declined the administrator prompt */ }
            if (IsDisposed || web.IsDisposed) return;
            // give the service a moment, then look again
            showingExplain = false;
            try { web.CoreWebView2?.NavigateToString(Busy(msg == "install" ? "Waiting for the installer to finish…" : "Waiting for the service to start…")); } catch { }
            for (int i = 0; i < 60 && !await Task.Run(() => ServiceAnswers()); i++)
            {
                if (IsDisposed || web.IsDisposed) return;
                await Task.Delay(1000);
                if (IsDisposed || web.IsDisposed) return;
            }
            if (IsDisposed || web.IsDisposed) return;
            await OpenOrExplainAsync();
        }

        protected override void OnFormClosing(FormClosingEventArgs e)
        {
            if (e.CloseReason == CloseReason.UserClosing && !TrayContext.Quitting)
            {
                e.Cancel = true; // minimise to the tray
                Hide();
            }
            base.OnFormClosing(e);
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing) { try { voiceShare?.Dispose(); } catch { } voiceShare = null; try { voiceSound?.Dispose(); } catch { } voiceSound = null; }
            base.Dispose(disposing);
            if (disposing) { splashFont?.Dispose(); }
        }
    }

    /// <summary>
    /// A part of Action Tunnel in a window of its own (0.6.8), such as one device's Monitor:
    /// it moves, resizes, stays on top if asked, and has its own theme and transparency
    /// (the gear in its title bar). Pop-outs open again where they were when the app starts.
    /// </summary>
    internal sealed class PopForm : WebForm
    {
        string route;
        static bool IsVideoRoute(string r) => r.StartsWith("screen/") || r.StartsWith("shortcut/") || r.StartsWith("phone/") || r.StartsWith("media/") || r.StartsWith("watch/");
        protected override void ReopenSelf() => TrayContext.Current?.ReopenPop(route);
        string addonKind; // the addon's type, told by the page once it has it
        protected override string PopKind => addonKind ?? PopIcons.Kind(route);
        public void SetAddonIcon(string name)
        {
            var kind = route.StartsWith("addon/") ? PopIcons.Named(name) : null;
            if (kind == null || kind == addonKind) return;
            addonKind = kind;
            if (IsHandleCreated) PopIcons.Apply(this, PopKind);
        }
        /// <param name="from">Where a shortcut was opened from: its window opens on that monitor.</param>
        public PopForm(string route, Point? from = null) : base(true)
        {
            this.route = route;
            Text = "Action Tunnel";
            Key = "pop-" + route;
            MinimumSize = new Size(300, 220);
            saved = WinStore.Get(Key, "bounds") != "";
            // voice opens at the size its controls need (0.7.7), the others at a fixed default
            if (route.StartsWith("voice")) PlaceWindow(780, 600); else if (route == "xfer" || route == "dupes") PlaceWindow(1240, 780); else if (route == "folder") PlaceWindow(980, 700); else if (route == "sharepick") PlaceWindow(540, 780); else if (route.StartsWith("usbpad/")) PlaceWindow(480, 720); else if (route.StartsWith("playhost/")) PlaceRoom(); else PlaceWindow(760, 620);
            ShowInTaskbar = true;
            if (route.StartsWith("shortcut/"))
            {
                shortcutId = route.Substring(9);
                if (from != null) PlaceOn(Screen.FromPoint(from.Value));
                TextChanged += (o, e) => OwnButton(); // the pin takes the shortcut's name
            }
            if (route.StartsWith("shortcut/") || route.StartsWith("screen/") || route.StartsWith("phone/"))
            {
                unseen = true;
                Opacity = 0; // there, but not to be seen until the picture is: the splash card shows meanwhile
            }
            // Shown at once: starting the embedded browser can take seconds, and a blank window
            // looks like nothing happened.
            if (IsVideoRoute(route))
            {
                splashFont = new Font("Segoe UI", 12f);
                splash = new Label
                {
                    Dock = DockStyle.Fill, TextAlign = ContentAlignment.MiddleCenter, ForeColor = Color.FromArgb(169, 182, 194),
                    BackColor = BackColor, Font = splashFont, Text = "Opening…",
                };
                splash.MouseDown += (o, e) => { if (e.Button == MouseButtons.Left) { Native.ReleaseCapture(); Native.SendMessage(Handle, 0xA1, (IntPtr)2, IntPtr.Zero); } };
                web.Visible = false;
                Controls.Add(splash);
                // the keys go to the page as soon as the window is the active one, with no click first
                Activated += (o, e) => { if (!web.IsDisposed && web.Visible) web.Focus(); };
            }
            Shown += async (o, e) =>
            {
                if (unseen) StartCard(Key, route.StartsWith("phone/") ? "Phone" : "Remote PC");
                Refresh(); // paint before the browser work starts
                try
                {
                    var useHw = IsVideoRoute(route) && Program.HwDecodeOn;
                    if (!await InitWebAsync(useHw)) { if (!IsDisposed) Close(); return; }
                    if (IsDisposed || web.IsDisposed || web.CoreWebView2 == null) return;
                    web.CoreWebView2.DocumentTitleChanged += (s, a) => { if (!IsDisposed) Text = web.CoreWebView2.DocumentTitle; };
                    // a page that loads again hears the pointer and focus again
                    web.CoreWebView2.NavigationCompleted += (s, a) => { lastHover = -1; lastFocus = -1; SetMini("0"); };
                    web.CoreWebView2.NavigationCompleted += (s, a) => { Reveal(); if (!a.IsSuccess) EndCard(); };
                    card?.Go(1, "Opening the window…");
                    web.CoreWebView2.Navigate($"https://localhost:{Program.Port}/#/pop/{route}");
                    hover.Tick += (s, a) => SendHover();
                    hover.Start();
                }
                catch { Reveal(); EndCard(); }
            };
        }

        string shortcutId;
        /// <summary>A shortcut's window that moves to another computer is an ordinary window again.</summary>
        public void SetRoute(string to)
        {
            route = to;
            Key = "pop-" + to;
            if (shortcutId == null) return;
            shortcutId = null;
            if (IsHandleCreated) PopIcons.Apply(this, PopKind);
        }
        void OwnButton()
        {
            if (shortcutId == null || !IsHandleCreated) return;
            TaskbarId.Window(Handle, TaskbarId.For(shortcutId), DeskShortcuts.Command(shortcutId), Text, DeskShortcuts.IconFile());
        }
        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            OwnButton();
        }
        readonly Label splash;
        readonly Font splashFont;
        void Reveal()
        {
            if (splash == null || splash.IsDisposed || IsDisposed || web.IsDisposed) return;
            web.Visible = true;
            Controls.Remove(splash);
            splash.Dispose();
            splashFont.Dispose();
            // a browser that was hidden has no keyboard focus, and without it the page is refused full screen
            if (ContainsFocus || Form.ActiveForm == this) web.Focus();
        }

        /// <summary>The Play Together room opens at the size the last one had, so it does not change size as its page appears.</summary>
        void PlaceRoom()
        {
            var p = WinStore.Get("playroom", "size").Split(',');
            if (p.Length != 2 || !int.TryParse(p[0], out var w) || !int.TryParse(p[1], out var h) || w < 300 || h < 300 || w > 4000 || h > 6000) { w = 500; h = 760; }
            PlaceWindow(w, h);
            if (!saved) { roomWidth = w; roomStart = new Size(w, h); }
        }
        Size roomStart;
        protected override void OnLoad(EventArgs e)
        {
            // the page's size, without the frame: only known exactly once the window exists
            if (!roomStart.IsEmpty) ResizeClient(roomStart.Width, roomStart.Height);
            base.OnLoad(e);
        }

        readonly bool saved;
        bool fitted;
        int roomWidth = 500; // the width the Play Together room's page last asked for
        /// <summary>
        /// 0.7.7: the voice window always opens at the size its page asks for (every control
        /// visible, no scroll bars), keeping its place; another pop-out only when it has no
        /// remembered size yet. Once per window, except the Play Together room, which follows its
        /// contents every time the page asks: the height, and the width when the page changes
        /// between one column and two (else a width the person chose is kept).
        /// </summary>
        protected override void FitTo(string wh)
        {
            bool room = route.StartsWith("playhost/"), first = !fitted;
            if (!first && !room) return;
            fitted = true;
            if (saved && !room && !route.StartsWith("voice")) return;
            var p = wh.Split(':');
            if (p.Length != 2 || !int.TryParse(p[0], out var w) || !int.TryParse(p[1], out var h) || w <= 200 || h <= 150 || w >= 4000 || h >= 6000) return;
            if (room && first) WinStore.Set("playroom", "size", w + "," + h);
            bool sameWidth = w == roomWidth;
            roomWidth = w;
            if (room && sameWidth) ResizeHeight(h); else ResizeClient(w, h);
        }

        // 0.7.2: whether the pointer is over the window, from its bounds. The page's own
        // mouseenter/mouseleave fire as the pointer passes over see-through pixels (they are
        // click-through), which made a transparent window blink between solid and clear.
        readonly System.Windows.Forms.Timer hover = new System.Windows.Forms.Timer { Interval = 120 };
        int lastHover = -1, lastFocus = -1;
        void SendHover()
        {
            if (IsDisposed || web == null || web.IsDisposed || web.CoreWebView2 == null) return;
            int on = Bounds.Contains(Cursor.Position) && WindowState != FormWindowState.Minimized ? 1 : 0;
            // 0.9.3: and whether this is the active window: it turns solid only with both
            int f = Form.ActiveForm == this ? 1 : 0;
            if (f != lastFocus) { lastFocus = f; try { web.CoreWebView2.PostWebMessageAsString("win:focus:" + f); } catch { } }
            if (on == lastHover) return;
            lastHover = on;
            try { web.CoreWebView2.PostWebMessageAsString("win:hover:" + on); } catch { }
        }

        protected override void OnPageMessage(string msg)
        {
            if (msg == "vsrc:identify") { ScreenNumbers.Show(); return; }
            if (msg == "vsrc:list")
            {
                _ = Task.Run(() => PostThreadSafe("vsrc:list:" + new JavaScriptSerializer { MaxJsonLength = 8 << 20 }.Serialize(PlaySources.List(true))));
                return;
            }
            if (msg == "vsound:list")
            {
                _ = Task.Run(() => PostThreadSafe("vsound:list:" + new JavaScriptSerializer().Serialize(PlaySources.SoundApps())));
                return;
            }
            base.OnPageMessage(msg);
        }

        void PostThreadSafe(string s)
        {
            if (IsDisposed || web == null || web.IsDisposed) return;
            try
            {
                BeginInvoke((Action)(() =>
                {
                    if (!IsDisposed && web != null && !web.IsDisposed)
                        try { web.CoreWebView2?.PostWebMessageAsString(s); } catch { }
                }));
            }
            catch { }
        }

        protected override void OnFormClosing(FormClosingEventArgs e)
        {
            hover.Stop();
            base.OnFormClosing(e);
        }

        protected override void OnFormClosed(FormClosedEventArgs e)
        {
            base.OnFormClosed(e);
            // closed by the person: it does not come back at the next start
            if (!TrayContext.Quitting) TrayContext.Current?.PopClosed(route, this);
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing) { hover.Stop(); hover.Dispose(); }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// A Synology's DSM in an Action Tunnel window (0.6.8). DSM 7.2 refuses to be shown inside
    /// another site's page ("Do not allow DSM to be embedded with iFrame", on by default),
    /// so the app gives it a window of its own: a page in its own window is not a frame,
    /// and DSM works as in a browser tab. It has the normal Windows title bar.
    /// </summary>
    internal sealed class DsmForm : WebForm
    {
        readonly string home, title, key, icon;
        readonly bool insecure;

        protected override bool EnableBridge => false;

        /// <summary>
        /// "Accept its certificate when self-signed or expired" (0.6.9, chosen per device):
        /// the DSM's own certificate is accepted without asking, for its own address only.
        /// </summary>
        protected override void OnCertError(object s, CoreWebView2ServerCertificateErrorDetectedEventArgs e)
        {
            if (insecure && Uri.TryCreate(e.RequestUri, UriKind.Absolute, out var u) && Uri.TryCreate(home, UriKind.Absolute, out var b0) && u.Host == b0.Host && u.Port == b0.Port)
            {
                e.Action = CoreWebView2ServerCertificateErrorAction.AlwaysAllow;
                return;
            }
            base.OnCertError(s, e);
        }

        // DSM opens some of its tools in new windows: they open in DSM windows too
        protected override void OnNewWindow(string uri)
        {
            if (Uri.TryCreate(uri, UriKind.Absolute, out var u) && Uri.TryCreate(home, UriKind.Absolute, out var b0) && u.Host == b0.Host && u.Port == b0.Port)
                TrayContext.Current?.OpenDsmUrl(uri, title, key + "-" + Guid.NewGuid().ToString("N").Substring(0, 6), insecure, icon);
            else base.OnNewWindow(uri);
        }

        // "addon:<id>" for an addon's page, otherwise a device's DSM or web interface
        protected override string PopKind => icon ?? (Key.StartsWith("dsm-addon:") ? "addon" : "dsm");

        public DsmForm(string url, string title, string key, bool insecure = false, string icon = null) : base(false)
        {
            home = url; this.title = title; this.key = key; this.insecure = insecure; this.icon = icon;
            Text = title;
            Key = "dsm-" + key;
            MinimumSize = new Size(640, 420);
            PlaceWindow(1280, 820);
            Load += async (o, e) =>
            {
                try
                {
                    if (!await InitWebAsync()) { if (!IsDisposed) Close(); return; }
                    if (IsDisposed || web.IsDisposed || web.CoreWebView2 == null) return;
                    web.CoreWebView2.Navigate(url);
                }
                catch { }
            };
        }
    }

    internal sealed class WarnForm : Form
    {
        readonly Font font11 = new Font("Segoe UI", 11f);
        readonly Font font10 = new Font("Segoe UI", 10f);
        readonly Font font10Bold = new Font("Segoe UI", 10f, FontStyle.Bold);
        readonly Font font9 = new Font("Segoe UI", 9f);
        readonly Label text;
        readonly TextBox note;
        readonly Label hint;
        readonly System.Windows.Forms.Timer timer = new System.Windows.Forms.Timer { Interval = 1000 };
        int left;
        readonly string action, by;
        public bool Cancelled;
        /// <summary>What the person typed when cancelling; sent back to the device that asked (0.6.3).</summary>
        public string Message = "";

        public WarnForm(string action, int seconds, string by)
        {
            this.action = action; this.by = by; left = seconds;
            text = new Label { AutoSize = false, Dock = DockStyle.Top, Height = 64, TextAlign = ContentAlignment.MiddleLeft, Font = font11 };
            note = new TextBox { Dock = DockStyle.Top, Font = font10, MaxLength = 300 };
            hint = new Label { Dock = DockStyle.Top, Height = 22, Text = "Message to whoever asked (optional):", Font = font9, ForeColor = SystemColors.GrayText };
            Text = "Action Tunnel";
            Icon = TrayContext.AppIcon;
            FormBorderStyle = FormBorderStyle.FixedDialog;
            MaximizeBox = MinimizeBox = false;
            TopMost = true;
            StartPosition = FormStartPosition.CenterScreen;
            Width = 520; Height = 250;
            Padding = new Padding(18);
            var row = new FlowLayoutPanel { Dock = DockStyle.Bottom, Height = 46, FlowDirection = FlowDirection.RightToLeft, Padding = new Padding(0, 6, 0, 0) };
            var withMsg = new Button { Text = "Cancel with message", AutoSize = true, Height = 36, Font = font10Bold, Enabled = false };
            var cancel = new Button { Text = "Cancel", AutoSize = true, Height = 36, Font = font10 };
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
            timer.Tick += (o, e) => { if (--left <= 0) { timer.Stop(); Close(); return; } Draw(); };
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

        protected override void Dispose(bool disposing)
        {
            if (disposing) { timer.Stop(); timer.Dispose(); }
            base.Dispose(disposing);
            if (disposing)
            {
                font11.Dispose();
                font10.Dispose();
                font10Bold.Dispose();
                font9.Dispose();
            }
        }
    }

    // Helper polls the local service for things only the signed-in session can do.
    internal sealed class Helper : IDisposable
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
                    if (msg.RequestUri.Host != "127.0.0.1" || msg.RequestUri.Port != Program.Port) return false;
                    var pin = Program.PinnedFingerprint();
                    if (string.IsNullOrEmpty(pin)) return false;
                    Program.Fingerprint = pin;
                    return Program.Sha256Hex(cert.RawData) == pin;
                },
                UseProxy = false
            };
            http = new HttpClient(h) { Timeout = TimeSpan.FromSeconds(40) };
            RtcDrop.Init(t, http, () => Base);
        }

        public void Start() => new Thread(Loop) { IsBackground = true, Name = "helper" }.Start();

        /// <summary>Ends the screen sessions the service's agent runs on this desktop.</summary>
        public void StopAgents()
        {
            foreach (var k in RtcStreamer.AgentSessions.Keys.ToList()) Task.Run(() => Result(k, "rtc-stop"));
        }
        public void Stop() => running = false;
        public void Dispose() { running = false; try { http.Dispose(); } catch { } }

        string Base => $"https://127.0.0.1:{Program.Port}";

        /// <summary>Who views this screen now, for the tab at the screen's edge.</summary>
        public async Task<List<ViewerInfo>> ViewersAsync()
        {
            using (var limit = new CancellationTokenSource(3000))
            using (var r = await http.GetAsync($"{Base}/api/local/viewers", limit.Token))
            {
                r.EnsureSuccessStatusCode();
                var d = json.Deserialize<Dictionary<string, List<ViewerInfo>>>(await r.Content.ReadAsStringAsync());
                return d != null && d.TryGetValue("viewers", out var l) && l != null ? l : new List<ViewerInfo>();
            }
        }

        public async Task StopViewersAsync()
        {
            var m = new HttpRequestMessage(HttpMethod.Post, $"{Base}/api/local/viewers/stop") { Content = new StringContent("{}", Encoding.UTF8, "application/json") };
            m.Headers.Add("X-AT-Tray", "1");
            using (await http.SendAsync(m)) { }
        }

        void Loop()
        {
            int session = Process.GetCurrentProcess().SessionId;
            bool connectedOnce = false;
            while (running)
            {
                try
                {
                    // the monitor count goes along, for the Remote Desktop page's button per screen
                    var s = http.GetStringAsync($"{Base}/api/local/helper?session={session}&monitors={Screen.AllScreens.Length}").Result;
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
                                tray.Toast("Set up Action Tunnel", "Open Action Tunnel to create a cluster, or add this PC from a device already in your cluster. Right-click the tray icon › Show setup code (needs administrator).");
                            }
                        }
                        else tray.SetStatus($"{name} · {site} · running", $"Action Tunnel · {name}");
                        ClipUser = node.TryGetValue("clipUser", out var cu) ? cu?.ToString() ?? "" : "";
                        ClipAuto = node.TryGetValue("clipAuto", out var ca) && ca is bool cab && cab;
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

        // ---- universal clipboard (0.7.4) ----
        public volatile string ClipUser = "";
        public volatile bool ClipAuto;
        /// <summary>Sends text to the account's clipboard history through the service.</summary>
        public void SendClip(string text, bool quiet)
        {
            Task.Run(async () =>
            {
                try
                {
                    var body = json.Serialize(new Dictionary<string, string> { { "text", text } });
                    var r = await http.PostAsync($"{Base}/api/local/clip", new StringContent(body, Encoding.UTF8, "application/json"));
                    var s = await r.Content.ReadAsStringAsync();
                    if (r.IsSuccessStatusCode) { if (!quiet) tray.Toast("Universal clipboard", "Sent to your devices."); }
                    else if (!quiet) tray.Toast("Universal clipboard", json.Deserialize<Dictionary<string, object>>(s).TryGetValue("error", out var e) ? e?.ToString() : "Not sent.", ToolTipIcon.Warning);
                }
                catch (Exception e) { if (!quiet) tray.Toast("Universal clipboard", "Not sent: " + e.Message, ToolTipIcon.Warning); }
            });
        }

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
                case "clip-set": // 0.7.4: something arrived in the universal clipboard
                    tray.Ui(() => ClipWindow.Current?.Apply(Str(c, "text")));
                    return;
                case "toast":
                    tray.Toast("Action Tunnel", Str(c, "text"), page: Str(c, "action"));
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
                case "identify": // every screen shows its number
                    tray.Ui(ScreenNumbers.Show);
                    break;
                case "launch":
                    Launch(Str(c, "exe"), Str(c, "cmd"));
                    break;
                case "open":
                    var oid = id;
                    Task.Run(() => Result(oid, OpenFile(Str(c, "exe"))));
                    break;
                case "rtc-start": // remote screen over WebRTC (0.6.8)
                    {
                        var st = new RtcStreamer(Str(c, "text"), int.TryParse(Str(c, "action"), out var rp) ? rp : Program.Port, Str(c, "cmd"), Str(c, "body"));
                        Task.Run(() => st.RunAsync(tray));
                    }
                    break;
                case "rtc-drop": // drag and drop on the remote screen: ask where the files go
                    RtcDrop.Ask(Str(c, "text"), Str(c, "body"));
                    break;
                case "rtc-notice": // 0.7.0: the service's agent shows this screen; the tray only tells the person and offers Stop
                    {
                        var rsid = Str(c, "text");
                        if (Str(c, "action") == "end") { RtcStreamer.AgentSessions.TryRemove(rsid, out _); tray.RtcChanged(); }
                        else
                        {
                            RtcStreamer.AgentSessions[rsid] = Str(c, "body");
                            tray.RtcChanged();
                        }
                    }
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

        static bool ValidPawnIOUrl(string url, out Uri uri)
        {
            uri = null;
            if (!Uri.TryCreate(url, UriKind.Absolute, out var u)) return false;
            if (!string.Equals(u.Scheme, Uri.UriSchemeHttps, StringComparison.OrdinalIgnoreCase)) return false;
            if (!string.Equals(u.Host, "github.com", StringComparison.OrdinalIgnoreCase) || !u.IsDefaultPort) return false;
            if (!string.IsNullOrEmpty(u.UserInfo)) return false;
            var rawPath = u.AbsolutePath;
            string unescaped = rawPath;
            for (int i = 0; i < 3; i++)
            {
                var next = Uri.UnescapeDataString(unescaped);
                if (next == unescaped) break;
                unescaped = next;
            }
            if (unescaped.IndexOf('\\') >= 0 || unescaped.IndexOf('\0') >= 0) return false;
            if (!rawPath.StartsWith("/namazso/PawnIO.Setup/", StringComparison.Ordinal) ||
                !unescaped.StartsWith("/namazso/PawnIO.Setup/", StringComparison.Ordinal)) return false;
            foreach (var seg in unescaped.Split('/'))
                if (seg == "..") return false;
            var origPath = u.GetComponents(UriComponents.Path, UriFormat.Unescaped);
            if (origPath.IndexOf('\\') >= 0) return false;
            foreach (var seg in origPath.Split('/'))
                if (seg == "..") return false;
            uri = u;
            return true;
        }

        // Downloads PawnIO's official installer and starts it. Windows shows its
        // administrator prompt with the publisher's name; the person at the PC decides.
        void InstallPawnIO(string url)
        {
            if (!ValidPawnIOUrl(url, out var uri)) return;
            var dir = Path.Combine(Path.GetTempPath(), "at-pawnio-" + Guid.NewGuid().ToString("N"));
            var file = Path.Combine(dir, "PawnIO-" + Guid.NewGuid().ToString("N") + ".exe");
            bool started = false;
            try
            {
                Directory.CreateDirectory(dir);
                tray.Toast("Action Tunnel", "Downloading the PawnIO sensor driver installer…");
                using (var h = new HttpClient { Timeout = TimeSpan.FromMinutes(5) })
                {
                    h.DefaultRequestHeaders.UserAgent.ParseAdd("ActionTunnel");
                    var b = h.GetByteArrayAsync(uri).Result;
                    File.WriteAllBytes(file, b);
                }
                if (!Native.VerifyAuthenticode(file))
                    throw new InvalidOperationException("the installer's digital signature could not be verified.");
                Process.Start(new ProcessStartInfo(file) { UseShellExecute = true, Verb = "runas" });
                started = true;
            }
            catch (Exception e)
            {
                tray.Toast("Action Tunnel", "PawnIO could not be installed: " + (e.InnerException ?? e).Message + " Download it from pawnio.eu instead.", ToolTipIcon.Warning);
            }
            finally
            {
                if (!started) { try { Directory.Delete(dir, true); } catch { } }
            }
        }

        static void Launch(string exe, string cmd)
        {
            try
            {
                // strip the program from the command line to get the arguments
                var args = (cmd ?? "").TrimStart();
                if (args.StartsWith("\"")) { int i = args.IndexOf('"', 1); args = i > 0 ? args.Substring(i + 1) : ""; }
                else if (!string.IsNullOrEmpty(exe) && args.StartsWith(exe, StringComparison.OrdinalIgnoreCase) &&
                         (args.Length == exe.Length || char.IsWhiteSpace(args[exe.Length])))
                {
                    args = args.Substring(exe.Length);
                }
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

        [StructLayout(LayoutKind.Sequential)]
        struct JOBOBJECT_BASIC_LIMIT_INFORMATION
        {
            public long PerProcessUserTimeLimit, PerJobUserTimeLimit;
            public uint LimitFlags;
            public UIntPtr MinimumWorkingSetSize, MaximumWorkingSetSize;
            public uint ActiveProcessLimit;
            public UIntPtr Affinity;
            public uint PriorityClass, SchedulingClass;
        }
        [StructLayout(LayoutKind.Sequential)]
        struct IO_COUNTERS
        {
            public ulong ReadOperationCount, WriteOperationCount, OtherOperationCount;
            public ulong ReadTransferCount, WriteTransferCount, OtherTransferCount;
        }
        [StructLayout(LayoutKind.Sequential)]
        struct JOBOBJECT_EXTENDED_LIMIT_INFORMATION
        {
            public JOBOBJECT_BASIC_LIMIT_INFORMATION BasicLimitInformation;
            public IO_COUNTERS IoInfo;
            public UIntPtr ProcessMemoryLimit, JobMemoryLimit, PeakProcessMemoryUsed, PeakJobMemoryUsed;
        }
        [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)] static extern IntPtr CreateJobObject(IntPtr lpJobAttributes, string lpName);
        [DllImport("kernel32.dll", SetLastError = true)] static extern bool SetInformationJobObject(IntPtr hJob, int infoClass, IntPtr lpInfo, uint cbInfo);
        [DllImport("kernel32.dll", SetLastError = true)] static extern bool AssignProcessToJobObject(IntPtr hJob, IntPtr hProcess);
        [DllImport("kernel32.dll", SetLastError = true)] static extern bool TerminateJobObject(IntPtr hJob, uint exitCode);
        [DllImport("kernel32.dll", SetLastError = true)] static extern bool CloseHandle(IntPtr hObject);

        static IntPtr CreateKillOnCloseJob()
        {
            var job = CreateJobObject(IntPtr.Zero, null);
            if (job == IntPtr.Zero) return IntPtr.Zero;
            var info = new JOBOBJECT_EXTENDED_LIMIT_INFORMATION
            {
                BasicLimitInformation = new JOBOBJECT_BASIC_LIMIT_INFORMATION { LimitFlags = 0x2000 } // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
            };
            int len = Marshal.SizeOf(typeof(JOBOBJECT_EXTENDED_LIMIT_INFORMATION));
            IntPtr ptr = Marshal.AllocHGlobal(len);
            try
            {
                Marshal.StructureToPtr(info, ptr, false);
                if (!SetInformationJobObject(job, 9, ptr, (uint)len)) { CloseHandle(job); return IntPtr.Zero; }
                return job;
            }
            finally { Marshal.FreeHGlobal(ptr); }
        }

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
                psi.StandardErrorEncoding = Encoding.UTF8;
                if (env != null) foreach (var kv in env) psi.EnvironmentVariables[kv.Key] = kv.Value?.ToString() ?? "";
                IntPtr job = CreateKillOnCloseJob();
                try
                {
                    using (var p = Process.Start(psi))
                    {
                        if (job != IntPtr.Zero) AssignProcessToJobObject(job, p.Handle);
                        var outTask = p.StandardOutput.ReadToEndAsync();
                        var errTask = p.StandardError.ReadToEndAsync();
                        if (!p.WaitForExit(30 * 60 * 1000))
                        {
                            if (job != IntPtr.Zero) try { TerminateJobObject(job, 1); } catch { }
                            try { p.Kill(); } catch { }
                            return "the script ran too long and was stopped";
                        }
                        return outTask.Result + errTask.Result;
                    }
                }
                finally { if (job != IntPtr.Zero) CloseHandle(job); }
            }
            catch (Exception e) { return "could not run the script: " + e.Message; }
            finally { try { File.Delete(file); } catch { } }
        }
    }

    /// <summary>
    /// Universal clipboard on this PC (0.7.4): Ctrl+Alt+C sends what is on the clipboard; with
    /// "send by itself" on, every copy is sent; what arrives is put on the clipboard. A hidden
    /// message-only window receives the hot key and WM_CLIPBOARDUPDATE.
    /// </summary>
    internal sealed class ClipWindow : NativeWindow, IDisposable
    {
        [DllImport("user32.dll")] static extern bool RegisterHotKey(IntPtr h, int id, uint mods, uint vk);
        [DllImport("user32.dll")] static extern bool UnregisterHotKey(IntPtr h, int id);
        [DllImport("user32.dll")] static extern bool AddClipboardFormatListener(IntPtr h);
        [DllImport("user32.dll")] static extern bool RemoveClipboardFormatListener(IntPtr h);
        const int WM_DESTROY = 0x0002, WM_HOTKEY = 0x0312, WM_CLIPBOARDUPDATE = 0x031D;
        public static ClipWindow Current;
        readonly Helper helper;
        bool hotKeyRegistered, clipListening;
        string applied = "", lastSent = "";
        DateTime appliedAt;

        public ClipWindow(Helper h)
        {
            helper = h; Current = this;
            CreateHandle(new CreateParams { Parent = new IntPtr(-3) }); // HWND_MESSAGE
            hotKeyRegistered = RegisterHotKey(Handle, 1, 0x0001 | 0x0002 | 0x4000, (uint)Keys.C); // Alt+Ctrl, no repeat
            clipListening = AddClipboardFormatListener(Handle);
        }

        void Unregister()
        {
            var h = Handle;
            if (h == IntPtr.Zero) return;
            if (hotKeyRegistered) { hotKeyRegistered = false; try { UnregisterHotKey(h, 1); } catch { } }
            if (clipListening) { clipListening = false; try { RemoveClipboardFormatListener(h); } catch { } }
        }

        public void Dispose()
        {
            Unregister();
            if (Handle != IntPtr.Zero) { try { DestroyHandle(); } catch { } }
            if (ReferenceEquals(Current, this)) Current = null;
        }

        static string Read() { try { return Clipboard.ContainsText() ? Clipboard.GetText() : ""; } catch { return ""; } }

        // 0.7.6: password managers mark what they copy as private; such copies are never sent by themselves
        static bool Private()
        {
            try
            {
                var d = Clipboard.GetDataObject();
                if (d == null) return false;
                if (d.GetDataPresent("ExcludeClipboardContentFromMonitorProcessing") || d.GetDataPresent("Clipboard Viewer Ignore")) return true;
                foreach (var f in new[] { "CanIncludeInClipboardHistory", "CanUploadToCloudClipboard" })
                    if (d.GetDataPresent(f) && d.GetData(f) is System.IO.MemoryStream ms && ms.Length >= 4) { var b = ms.ToArray(); if (BitConverter.ToInt32(b, 0) == 0) return true; }
            }
            catch { }
            return false;
        }

        public void SendNow()
        {
            var t = Read();
            if (string.IsNullOrWhiteSpace(t)) { TrayContext.Current?.Toast("Universal clipboard", "The clipboard holds no text."); return; }
            if (helper.ClipUser == "") { TrayContext.Current?.Toast("Universal clipboard", "Turn it on first: Action Tunnel › Settings › General › Universal clipboard."); return; }
            lastSent = t; helper.SendClip(t, false);
        }

        public void Apply(string text)
        {
            if (string.IsNullOrEmpty(text) || text == Read()) return;
            try { Clipboard.SetText(text); applied = text; appliedAt = DateTime.UtcNow; } catch { }
        }

        protected override void WndProc(ref Message m)
        {
            if (m.Msg == WM_DESTROY) Unregister();
            else if (m.Msg == WM_HOTKEY) SendNow();
            else if (m.Msg == WM_CLIPBOARDUPDATE && helper.ClipAuto && helper.ClipUser != "")
            {
                var t = Read();
                // not what just arrived from another device, not the same text twice, not huge
                if (!string.IsNullOrWhiteSpace(t) && t != lastSent && !(t == applied && (DateTime.UtcNow - appliedAt).TotalSeconds < 30) && t.Length < 256 * 1024 && !Private())
                { lastSent = t; helper.SendClip(t, true); }
            }
            base.WndProc(ref m);
        }
    }
}
