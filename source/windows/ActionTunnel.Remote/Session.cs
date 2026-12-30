using System;
using System.Drawing;
using System.IO;
using System.Security.Cryptography;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace ActionTunnel.Remote
{
    /// <summary>What one connection's windows share. Its browser data is thrown away when it ends,
    /// so nothing of the sign-in stays on the computer.</summary>
    internal sealed class Connection
    {
        public Uri Start;
        public bool Link;          // a link made in Action Tunnel: opened as it is, no sign-in of ours
        public Profile Profile;
        public bool Remember;
        public CoreWebView2Environment Env;
        public string DataDir;

        public bool Ours(string url) =>
            Uri.TryCreate(url, UriKind.Absolute, out var u) && Uri.Compare(u, Start, UriComponents.SchemeAndServer, UriFormat.Unescaped, StringComparison.OrdinalIgnoreCase) == 0;
    }

    internal sealed class SessionForm : Form
    {
        readonly Connection conn;
        readonly bool main;
        readonly WebView2 web = new WebView2 { Dock = DockStyle.Fill };
        bool leaving, full;
        FormBorderStyle oldBorder;
        FormWindowState oldState;

        public SessionForm(Connection connection, bool isMain)
        {
            conn = connection;
            main = isMain;
            Text = "Action Tunnel Remote Desktop";
            Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
            StartPosition = isMain ? FormStartPosition.CenterScreen : FormStartPosition.WindowsDefaultLocation;
            var area = Screen.PrimaryScreen.WorkingArea;
            ClientSize = isMain && !connection.Link
                ? new Size(Math.Min(900, area.Width - 40), Math.Min(720, area.Height - 60))
                : new Size(Math.Min(1280, area.Width - 40), Math.Min(800, area.Height - 60));
            BackColor = Color.FromArgb(14, 18, 24);
            Controls.Add(web);
        }

        public async Task<CoreWebView2> Open()
        {
            await web.EnsureCoreWebView2Async(conn.Env);
            var core = web.CoreWebView2;
            core.Settings.IsStatusBarEnabled = false;
            core.Settings.IsPasswordAutosaveEnabled = false;
            core.Settings.IsGeneralAutofillEnabled = false;
            core.DocumentTitleChanged += (s, e) => Text = string.IsNullOrWhiteSpace(core.DocumentTitle) ? "Action Tunnel Remote Desktop" : core.DocumentTitle;
            core.WindowCloseRequested += (s, e) => Close();
            core.ContainsFullScreenElementChanged += (s, e) => FullScreen(core.ContainsFullScreenElement);
            core.ServerCertificateErrorDetected += CertificateError;
            core.NavigationStarting += (s, e) => { if (!conn.Ours(e.Uri) && e.Uri != "about:blank") e.Cancel = true; };
            core.NewWindowRequested += NewWindow;
            core.PermissionRequested += (s, e) =>
            {
                if (e.PermissionKind == CoreWebView2PermissionKind.ClipboardRead && conn.Ours(e.Uri)) e.State = CoreWebView2PermissionState.Allow;
            };
            if (!conn.Link)
            {
                // tells the page to offer the portable tool's sign-in and computers only
                var user = System.Web.HttpUtility.JavaScriptStringEncode(conn.Profile.User);
                var origin = System.Web.HttpUtility.JavaScriptStringEncode(conn.Start.GetLeftPart(UriPartial.Authority));
                await core.AddScriptToExecuteOnDocumentCreatedAsync(
                    "if(location.origin===\"" + origin + "\")window.AT_PORTABLE={user:\"" + user + "\"};");
            }
            return core;
        }

        public async Task Start()
        {
            var core = await Open();
            core.NavigationCompleted += (s, e) =>
            {
                if (!e.IsSuccess && e.WebErrorStatus != CoreWebView2WebErrorStatus.OperationCanceled)
                {
                    MessageBox.Show(this, "Could not reach " + conn.Start.Authority + " (" + e.WebErrorStatus + ").", Text, MessageBoxButtons.OK, MessageBoxIcon.Warning);
                    Close();
                }
                else if (e.IsSuccess && !conn.Link && conn.Remember)
                {
                    Profiles.Put(conn.Profile);
                }
            };
            core.Navigate(conn.Start.AbsoluteUri);
        }

        async void NewWindow(object sender, CoreWebView2NewWindowRequestedEventArgs e)
        {
            e.Handled = true;
            if (!conn.Ours(e.Uri)) return;
            var wait = e.GetDeferral();
            try
            {
                var f = new SessionForm(conn, false);
                f.Show();
                e.NewWindow = await f.Open();
            }
            catch { }
            finally { wait.Complete(); }
        }

        // A cluster's own certificate is self-signed: the person compares its fingerprint once,
        // and a different one later is pointed out.
        void CertificateError(object sender, CoreWebView2ServerCertificateErrorDetectedEventArgs e)
        {
            e.Action = CoreWebView2ServerCertificateErrorAction.Cancel;
            if (!conn.Ours(e.RequestUri)) return;
            var pem = e.ServerCertificate.ToPemEncoding();
            var der = Convert.FromBase64String(pem.Replace("-----BEGIN CERTIFICATE-----", "").Replace("-----END CERTIFICATE-----", "").Trim());
            string print;
            using (var sha = SHA256.Create()) print = BitConverter.ToString(sha.ComputeHash(der)).Replace("-", ":");
            if (print != conn.Profile.CertSha256)
            {
                var changed = conn.Profile.CertSha256 != null;
                var text = (changed
                        ? "The certificate of " + conn.Start.Authority + " is not the one you accepted before. Someone may be in between, unless you know it was renewed."
                        : conn.Start.Authority + " uses a certificate this computer does not know (usual for your own Action Tunnel).")
                    + "\n\nSHA-256:\n" + print + "\n\nConnect?";
                if (MessageBox.Show(this, text, "Certificate", MessageBoxButtons.YesNo, MessageBoxIcon.Warning, MessageBoxDefaultButton.Button2) != DialogResult.Yes)
                    return;
                conn.Profile.CertSha256 = print;
            }
            e.Action = CoreWebView2ServerCertificateErrorAction.AlwaysAllow;
        }

        void FullScreen(bool on)
        {
            if (on == full) return;
            full = on;
            if (on)
            {
                oldBorder = FormBorderStyle;
                oldState = WindowState;
                WindowState = FormWindowState.Normal;
                FormBorderStyle = FormBorderStyle.None;
                Bounds = Screen.FromControl(this).Bounds;
            }
            else
            {
                FormBorderStyle = oldBorder;
                WindowState = oldState;
            }
        }

        // closing the first window signs out before it goes
        protected override async void OnFormClosing(FormClosingEventArgs e)
        {
            base.OnFormClosing(e);
            if (!main || conn.Link || leaving || web.CoreWebView2 == null || e.CloseReason == CloseReason.WindowsShutDown) return;
            e.Cancel = true;
            leaving = true;
            Hide();
            try
            {
                await web.CoreWebView2.ExecuteScriptAsync("fetch('/api/logout',{method:'POST',headers:{'X-AT':'1'},keepalive:true});0");
                await Task.Delay(700);
            }
            catch { }
            Close();
        }
    }
}
