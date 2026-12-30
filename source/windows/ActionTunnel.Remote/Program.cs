using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Runtime.CompilerServices;
using System.Runtime.InteropServices;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;

namespace ActionTunnel.Remote
{
    internal static class Program
    {
        [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
        static extern bool SetDllDirectory(string path);

        [DllImport("user32.dll")]
        static extern bool SetProcessDPIAware();

        static readonly string Temp = Path.Combine(Path.GetTempPath(), "ActionTunnelRemote");

        [STAThread]
        static void Main(string[] args)
        {
            Unpack();
            Run(args);
        }

        // The WebView2 libraries travel inside the .exe; this must run before any code that
        // names their types is compiled.
        static void Unpack()
        {
            AppDomain.CurrentDomain.AssemblyResolve += (s, e) =>
            {
                var name = new AssemblyName(e.Name).Name;
                if (name != "Microsoft.Web.WebView2.Core" && name != "Microsoft.Web.WebView2.WinForms") return null;
                using (var stream = Assembly.GetExecutingAssembly().GetManifestResourceStream("embed." + name + ".dll"))
                using (var copy = new MemoryStream())
                {
                    if (stream == null) return null;
                    stream.CopyTo(copy);
                    return Assembly.Load(copy.ToArray());
                }
            };
            try
            {
                var dir = Path.Combine(Temp, "native", Assembly.GetExecutingAssembly().GetName().Version.ToString());
                var loader = Path.Combine(dir, "WebView2Loader.dll");
                if (!File.Exists(loader))
                {
                    Directory.CreateDirectory(dir);
                    using (var stream = Assembly.GetExecutingAssembly().GetManifestResourceStream("embed.WebView2Loader.dll"))
                    using (var fs = File.Create(loader))
                        stream.CopyTo(fs);
                }
                SetDllDirectory(dir);
            }
            catch { /* falls back to a WebView2Loader.dll next to the .exe */ }
        }

        [MethodImpl(MethodImplOptions.NoInlining)]
        static void Run(string[] args)
        {
            SetProcessDPIAware();
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);
            Application.Run(new StartForm(args.Length > 0 ? args[0] : null));
        }

        /// <summary>A fresh place for one connection's browser data; older ones that could not be
        /// removed at their end are removed here.</summary>
        internal static string NewDataDir()
        {
            var root = Path.Combine(Temp, "data");
            Directory.CreateDirectory(root);
            foreach (var old in Directory.GetDirectories(root)) Delete(old);
            var dir = Path.Combine(root, Guid.NewGuid().ToString("N"));
            Directory.CreateDirectory(dir);
            return dir;
        }

        internal static bool Delete(string dir)
        {
            try
            {
                // a connection that is still open holds this lock, and is left alone
                var held = Path.Combine(dir, "in-use");
                if (File.Exists(held)) File.Delete(held);
                Directory.Delete(dir, true);
                return true;
            }
            catch { return false; }
        }
    }

    internal sealed class StartForm : Form
    {
        readonly TextBox address = new TextBox();
        readonly TextBox user = new TextBox();
        readonly CheckBox remember = new CheckBox { Text = "Remember this connection", Checked = true, AutoSize = true };
        readonly ListBox recent = new ListBox { IntegralHeight = false };
        readonly Button connect = new Button { Text = "Connect" };
        readonly Button remove = new Button { Text = "Delete", Enabled = false };
        readonly string first;
        List<Profile> list = new List<Profile>();

        public StartForm(string firstAddress)
        {
            first = firstAddress;
            Text = "Action Tunnel Remote Desktop";
            Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
            Font = new Font("Segoe UI", 9.5f);
            AutoScaleMode = AutoScaleMode.Dpi;
            FormBorderStyle = FormBorderStyle.FixedDialog;
            MaximizeBox = false;
            StartPosition = FormStartPosition.CenterScreen;
            var g = CreateGraphics();
            var s = g.DpiX / 96f;
            g.Dispose();
            Rectangle R(int x, int y, int w, int h) => new Rectangle((int)(x * s), (int)(y * s), (int)(w * s), (int)(h * s));
            ClientSize = new Size((int)(420 * s), (int)(390 * s));
            var a = new Label { Text = "Action Tunnel address, or a remote desktop link", Bounds = R(16, 12, 390, 20) };
            address.Bounds = R(16, 34, 388, 26);
            var u = new Label { Text = "User name (not needed for a link)", Bounds = R(16, 68, 390, 20) };
            user.Bounds = R(16, 90, 388, 26);
            remember.Location = R(16, 126, 0, 0).Location;
            connect.Bounds = R(304, 122, 100, 30);
            var r = new Label { Text = "Recent connections", Bounds = R(16, 170, 390, 20) };
            recent.Bounds = R(16, 192, 388, 146);
            remove.Bounds = R(304, 346, 100, 30);
            Controls.AddRange(new Control[] { a, address, u, user, remember, connect, r, recent, remove });
            AcceptButton = connect;

            connect.Click += async (o, e) => await Connect();
            recent.SelectedIndexChanged += (o, e) =>
            {
                var p = recent.SelectedItem as Profile;
                remove.Enabled = p != null;
                if (p == null) return;
                address.Text = p.Address;
                user.Text = p.User;
                remember.Checked = true;
            };
            recent.DoubleClick += async (o, e) => { if (recent.SelectedItem != null) await Connect(); };
            remove.Click += (o, e) =>
            {
                if (!(recent.SelectedItem is Profile p)) return;
                Profiles.Remove(p);
                address.Text = user.Text = "";
                Fill();
            };
            Fill();
            Shown += async (o, e) =>
            {
                if (string.IsNullOrWhiteSpace(first))
                {
                    // a link just copied is ready to open
                    try { var copied = Parse(Clipboard.GetText()); if (IsLink(copied)) address.Text = copied.AbsoluteUri; } catch { }
                    return;
                }
                address.Text = first;
                if (IsLink(Parse(first))) await Connect();
            };
        }

        void Fill()
        {
            list = Profiles.Load();
            recent.Items.Clear();
            recent.Items.AddRange(list.Cast<object>().ToArray());
            remove.Enabled = false;
        }

        // An address without a scheme is https; plain http is not used.
        static Uri Parse(string text)
        {
            text = (text ?? "").Trim();
            if (text.Length == 0) return null;
            if (!text.Contains("://")) text = "https://" + text;
            return Uri.TryCreate(text, UriKind.Absolute, out var uri) && uri.Scheme == Uri.UriSchemeHttps ? uri : null;
        }

        // a link names a guest page; the address of an Action Tunnel does not
        static bool IsLink(Uri u) => u != null && u.AbsolutePath.StartsWith("/guest/", StringComparison.OrdinalIgnoreCase);

        async Task Connect()
        {
            var uri = Parse(address.Text);
            if (uri == null) { Warn("Enter an https address, for example mypc.example.com:47110."); return; }
            var link = IsLink(uri);
            var name = user.Text.Trim();
            if (!link && name.Length == 0) { Warn("Enter your Action Tunnel user name."); user.Focus(); return; }

            Profile profile;
            if (link)
                profile = new Profile { Address = uri.AbsoluteUri, User = "" };
            else
            {
                uri = new Uri(uri.GetLeftPart(UriPartial.Authority) + "/");
                profile = new Profile { Address = uri.AbsoluteUri, User = name };
                profile.CertSha256 = list.FirstOrDefault(p => p.Same(profile))?.CertSha256;
            }

            var conn = new Connection { Start = uri, Link = link, Profile = profile, Remember = remember.Checked };
            FileStream held = null;
            connect.Enabled = false;
            try
            {
                conn.DataDir = Program.NewDataDir();
                held = new FileStream(Path.Combine(conn.DataDir, "in-use"), FileMode.Create, FileAccess.Write, FileShare.None);
                conn.Env = await CoreWebView2Environment.CreateAsync(null, conn.DataDir);
                var window = new SessionForm(conn, true);
                window.FormClosed += (o, e) => { _ = Ended(conn, held); };
                Hide();
                window.Show();
                await window.Start();
            }
            catch (WebView2RuntimeNotFoundException)
            {
                held?.Dispose();
                Show();
                Warn("This computer is missing the Microsoft Edge WebView2 Runtime. Install it from https://go.microsoft.com/fwlink/p/?LinkId=2124703 and try again.");
            }
            catch (Exception ex)
            {
                foreach (var f in Application.OpenForms.OfType<SessionForm>().ToArray()) f.Close();
                held?.Dispose();
                Show();
                Warn("Could not connect: " + ex.Message);
            }
            finally { connect.Enabled = true; }
        }

        async Task Ended(Connection conn, FileStream held)
        {
            // the other windows of this connection go with it
            foreach (var f in Application.OpenForms.OfType<SessionForm>().ToArray()) f.Close();
            Fill();
            Show();
            held.Dispose();
            // the browser needs a moment to let go of its files
            for (var i = 0; i < 10 && !Program.Delete(conn.DataDir); i++) await Task.Delay(500);
        }

        void Warn(string text) => MessageBox.Show(this, text, Text, MessageBoxButtons.OK, MessageBoxIcon.Information);
    }
}
