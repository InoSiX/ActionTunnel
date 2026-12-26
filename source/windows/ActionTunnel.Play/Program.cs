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

namespace ActionTunnel.Play
{
    internal static class Program
    {
        const string Scheme = "actiontunnel-play";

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
                    "ActionTunnelPlay", "native", AppVer);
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
            RegisterProtocol();

            var url = ResolveStartUrl(args);
            if (url == null)
            {
                url = PromptForLink();
                if (url == null) return;
            }
            Application.Run(new PlayForm(url, AppVer));
        }

        /// <summary>
        /// Registers actiontunnel-play:// for the current user only (HKCU, no admin needed),
        /// so clicking "Open in desktop app" in a browser launches this app directly into the room.
        /// </summary>
        static void RegisterProtocol()
        {
            try
            {
                var exe = Assembly.GetExecutingAssembly().Location;
                if (string.IsNullOrEmpty(exe)) return;
                using (var root = Registry.CurrentUser.CreateSubKey(@"Software\Classes\" + Scheme))
                {
                    if (root == null) return;
                    root.SetValue("", "URL:Action Tunnel Play Together");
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
                var fromArg = ParsePlayUrl(args[0]);
                if (fromArg != null) return fromArg;
            }
            try
            {
                if (Clipboard.ContainsText())
                {
                    var fromClip = ParsePlayUrl(Clipboard.GetText().Trim());
                    if (fromClip != null) return fromClip;
                }
            }
            catch { }
            return null;
        }

        /// <summary>Accepts actiontunnel-play://open?url=... or a direct http(s) /guest/play link.</summary>
        static string ParsePlayUrl(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return null;
            raw = raw.Trim();
            if (raw.StartsWith(Scheme + ":", StringComparison.OrdinalIgnoreCase))
            {
                if (!Uri.TryCreate(raw, UriKind.Absolute, out var custom)) return null;
                var q = custom.Query.TrimStart('?').Split('&');
                foreach (var pair in q)
                {
                    var kv = pair.Split(new[] { '=' }, 2);
                    if (kv.Length == 2 && string.Equals(kv[0], "url", StringComparison.OrdinalIgnoreCase))
                        return ValidateRoomUrl(Uri.UnescapeDataString(kv[1]));
                }
                return null;
            }
            return ValidateRoomUrl(raw);
        }

        static string ValidateRoomUrl(string raw)
        {
            if (!Uri.TryCreate(raw, UriKind.Absolute, out var uri)) return null;
            if (uri.Scheme != Uri.UriSchemeHttps && uri.Scheme != Uri.UriSchemeHttp) return null;
            if (!uri.AbsolutePath.StartsWith("/guest/play", StringComparison.OrdinalIgnoreCase)) return null;
            return uri.AbsoluteUri;
        }

        static string PromptForLink()
        {
            using (var dlg = new Form
            {
                Text = "Play Together",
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
                    Text = "Paste your Play Together room link to join with fast USB controller support:",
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
                    Text = "Join", Left = 354, Top = 104, Width = 90, Height = 30,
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
                    var valid = ParsePlayUrl(box.Text);
                    if (valid == null)
                    {
                        err.Text = "That doesn't look like a Play Together link.";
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

    internal sealed class PlayForm : Form
    {
        readonly WebView2 view = new WebView2 { Dock = DockStyle.Fill };
        readonly string startUrl;
        readonly string appVer;
        PadReader pads;
        volatile bool closing;

        public PlayForm(string url, string ver)
        {
            startUrl = url;
            appVer = ver;
            Text = "Play Together";
            Size = new Size(1280, 760);
            MinimumSize = new Size(640, 420);
            StartPosition = FormStartPosition.CenterScreen;
            BackColor = Color.FromArgb(15, 17, 21);
            try { Icon = Icon.ExtractAssociatedIcon(Assembly.GetExecutingAssembly().Location); } catch { }
            Controls.Add(view);
            Load += async (s, e) => await InitAsync();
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
                    "ActionTunnelPlay", "WebView2");
                Directory.CreateDirectory(dataDir);
                var env = await CoreWebView2Environment.CreateAsync(null, dataDir);
                await view.EnsureCoreWebView2Async(env);
                var core = view.CoreWebView2;
                core.Settings.IsStatusBarEnabled = false;
                core.Settings.AreDefaultContextMenusEnabled = true;

                // Announce native XInput support and version before play-guest.html executes.
                await core.AddScriptToExecuteOnDocumentCreatedAsync(
                    $"window.ATNativePad=true;window.ATNativePadVersion=\"{appVer}\";");
                core.WebMessageReceived += (s, e) =>
                {
                    try
                    {
                        var msg = e.TryGetWebMessageAsString();
                        if (msg != null && msg.StartsWith("xpad:rumble:", StringComparison.Ordinal))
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
                        Text = core.DocumentTitle;
                };

                // Forward XInput states (250 Hz, unfocused-safe) straight into the page.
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

                core.Navigate(startUrl);
            }
            catch (WebView2RuntimeNotFoundException)
            {
                MessageBox.Show(
                    "This app needs the Microsoft Edge WebView2 Runtime (already included on most Windows 10/11 PCs).\n\nYou can keep playing in your regular web browser instead.",
                    "Play Together", MessageBoxButtons.OK, MessageBoxIcon.Information);
                Close();
            }
            catch (Exception ex)
            {
                MessageBox.Show(
                    "Could not open Play Together:\n" + ex.Message,
                    "Play Together", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                Close();
            }
        }
    }
}
