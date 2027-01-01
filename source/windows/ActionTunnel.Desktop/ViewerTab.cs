using System;
using System.Collections.Generic;
using System.Drawing;
using System.Linq;
using System.Runtime.InteropServices;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>One connection to this PC's screen, as the service reports it (/api/local/viewers).</summary>
    internal sealed class ViewerInfo
    {
        public string id { get; set; }
        public string kind { get; set; }
        public string who { get; set; }
        public int seconds { get; set; }
        public string codec { get; set; }
        public int screen { get; set; }
        public bool window { get; set; }
        public bool held { get; set; }
        public bool play { get; set; }
        public bool relay { get; set; }
        public long frames { get; set; }
        public long bytes { get; set; }
    }

    /// <summary>
    /// after 1.0.7: instead of a notification (with Windows' loud sound) when someone views this
    /// screen, a small tab with the app's icon sits at the middle of the right edge while they do.
    /// Click it to pull out who is connected, a few figures, and Stop. It never takes the focus,
    /// and viewers do not see it.
    /// </summary>
    internal sealed class ViewerTab : Form
    {
        [DllImport("user32.dll")] static extern bool SetWindowDisplayAffinity(IntPtr h, uint affinity);

        const int TabW = 30, TabH = 46, LiveTabH = 150, PanelW = 290, RowH = 56, FootH = 38;
        static readonly Color Back = Color.FromArgb(23, 27, 31), Line = Color.FromArgb(48, 58, 68), Ink = Color.FromArgb(232, 238, 243),
            Muted = Color.FromArgb(150, 163, 175), Accent = Color.FromArgb(85, 210, 241), Warn = Color.FromArgb(255, 120, 110);

        readonly Action stopAll;
        readonly Bitmap logo;
        readonly Timer fold = new Timer { Interval = 6000 };
        readonly Font bold = new Font("Segoe UI", 9.75f, FontStyle.Bold), small = new Font("Segoe UI", 8.75f);
        List<ViewerInfo> rows = new List<ViewerInfo>();
        Dictionary<string, ViewerInfo> last = new Dictionary<string, ViewerInfo>();
        readonly Dictionary<string, string> rates = new Dictionary<string, string>();
        DateTime lastAt;
        int hidden;
        bool open;
        Rectangle stopAt;

        string sharing = ""; // what this PC itself sends in voice: "screen", "camera" or ""
        DateTime sharingAt;

        /// <summary>A voice share or camera of this PC: a tall red tab for as long as it runs, pulled
        /// out for a few seconds when it starts.</summary>
        public void SetSharing(string kind)
        {
            if (sharing == kind) return;
            sharing = kind;
            sharingAt = DateTime.UtcNow;
            if (sharing == "" && rows.Count == 0) { open = false; fold.Stop(); if (Visible) Hide(); return; }
            Place();
            if (!Visible) Show();
            if (sharing != "") Fold(true); else Invalidate();
        }

        int ShownRows => Math.Min(rows.Count, 6) + (sharing == "" ? 0 : 1);
        int FoldedH => sharing == "" ? TabH : LiveTabH;

        public ViewerTab(Icon icon, Action stop)
        {
            stopAll = stop;
            logo = new Icon(icon, 32, 32).ToBitmap();
            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            StartPosition = FormStartPosition.Manual;
            BackColor = Back;
            DoubleBuffered = true;
            AutoScaleMode = AutoScaleMode.None;
            Cursor = Cursors.Hand;
            fold.Tick += (s, e) => { if (!Bounds.Contains(Cursor.Position)) Fold(false); };
        }

        protected override bool ShowWithoutActivation => true;
        protected override CreateParams CreateParams
        {
            get
            {
                var p = base.CreateParams;
                p.ExStyle |= 0x80 | 0x08000000 | 0x8; // tool window, never activated, on top
                return p;
            }
        }
        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            LeaveOutOfCaptures();
        }
        protected override void OnVisibleChanged(EventArgs e)
        {
            base.OnVisibleChanged(e);
            if (Visible) LeaveOutOfCaptures();
        }
        /// <summary>Left out of screen captures (Windows 10 2004 on). Set again at every show, off first:
        /// after a hide and show Windows still reports it on, but captures a black box instead.</summary>
        void LeaveOutOfCaptures()
        {
            SetWindowDisplayAffinity(Handle, 0);
            SetWindowDisplayAffinity(Handle, 0x11);
        }

        float K => (DeviceDpi > 0 ? DeviceDpi : 96) / 96f;

        /// <summary>The service's newest list; empty hides the tab.</summary>
        public void Update(List<ViewerInfo> now)
        {
            var at = DateTime.UtcNow;
            double secs = Math.Max(0.5, (at - lastAt).TotalSeconds);
            rates.Clear();
            foreach (var v in now)
            {
                if (!last.TryGetValue(v.id, out var p)) continue;
                var mbit = Math.Max(0, v.bytes - p.bytes) * 8 / secs / 1e6;
                var fps = Math.Max(0, v.frames - p.frames) / secs;
                rates[v.id] = (v.kind == "vnc" ? "" : fps.ToString("0") + " fps · ") + mbit.ToString(mbit < 10 ? "0.0" : "0") + " Mbit/s";
            }
            last = now.ToDictionary(v => v.id);
            lastAt = at;
            hidden = now.Count(v => v.held);
            rows = now.Where(v => !v.held).ToList();
            if (rows.Count == 0) rows = now; // only hidden tabs (between two of them): still listed
            if (now.Count == 0 && sharing == "") { open = false; fold.Stop(); if (Visible) Hide(); return; }
            Place();
            if (!Visible) Show();
            Invalidate();
        }

        void Place()
        {
            var wa = Screen.PrimaryScreen.WorkingArea;
            int w = (int)((open ? PanelW + TabW : TabW) * K), h = (int)((open ? ShownRows * RowH + FootH : FoldedH) * K);
            h = Math.Max(h, (int)(FoldedH * K));
            var b = new Rectangle(wa.Right - w, wa.Top + (wa.Height - h) / 2, w, h);
            if (Bounds != b) Bounds = b;
        }

        void Fold(bool show)
        {
            open = show;
            if (open) fold.Start(); else fold.Stop();
            Place();
            Invalidate();
        }

        protected override void OnMouseUp(MouseEventArgs e)
        {
            if (e.Button != MouseButtons.Left) return;
            if (open && stopAt.Contains(e.Location)) { Fold(false); stopAll(); return; }
            Fold(!open);
        }

        static string Ago(int s) => s < 60 ? s + " s" : s < 3600 ? s / 60 + " min" : s / 3600 + " h " + s / 60 % 60 + " min";

        static string What(ViewerInfo v)
        {
            if (v.kind == "vnc") return "VNC";
            var what = v.window ? "A window" : v.screen < 0 ? "All screens" : "Screen " + (v.screen + 1);
            var c = v.codec == "h265" ? "H.265" : v.codec == "h264" ? "H.264" : string.IsNullOrEmpty(v.codec) ? "JPEG" : v.codec.ToUpperInvariant();
            return what + " · " + c;
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            var g = e.Graphics;
            g.ScaleTransform(K, K);
            float w = Width / K, h = Height / K;
            using (var edge = new Pen(Line)) g.DrawRectangle(edge, 0, 0, w, h - 1);
            g.InterpolationMode = System.Drawing.Drawing2D.InterpolationMode.HighQualityBicubic;
            if (sharing == "") g.DrawImage(logo, 5, h / 2 - 11, 22, 22);
            else
            {
                using (var red = new SolidBrush(Color.FromArgb(196, 43, 34))) g.FillRectangle(red, 0, 0, TabW, h);
                g.DrawImage(logo, 5, 6, 22, 22);
                g.TextRenderingHint = System.Drawing.Text.TextRenderingHint.AntiAliasGridFit;
                var was = g.Save();
                g.TranslateTransform(TabW / 2f, (h + 28) / 2);
                g.RotateTransform(-90);
                using (var mid = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                    g.DrawString(sharing == "camera" ? "CAMERA ON" : "SHARING", bold, Brushes.White, 0, 0, mid);
                g.Restore(was);
            }
            stopAt = Rectangle.Empty;
            if (!open) return;
            g.TextRenderingHint = System.Drawing.Text.TextRenderingHint.ClearTypeGridFit;
            using (var ink = new SolidBrush(Ink))
            using (var muted = new SolidBrush(Muted))
            using (var accent = new SolidBrush(Accent))
            using (var warn = new SolidBrush(Warn))
            using (var edge = new Pen(Line))
            using (var one = new StringFormat { FormatFlags = StringFormatFlags.NoWrap, Trimming = StringTrimming.EllipsisCharacter })
            {
                g.DrawLine(edge, TabW, 0, TabW, h);
                float x = TabW + 10, y = 0, wide = w - x - 8;
                if (sharing != "")
                {
                    g.DrawString(sharing == "camera" ? "Your camera is on" : "You are sharing your screen", bold, warn, new RectangleF(x, y + 5, wide, 18), one);
                    g.DrawString("In a voice channel", small, accent, new RectangleF(x, y + 22, wide, 16), one);
                    g.DrawString("Started " + Ago((int)(DateTime.UtcNow - sharingAt).TotalSeconds) + " ago", small, muted, new RectangleF(x, y + 37, wide, 16), one);
                    y += RowH;
                    g.DrawLine(edge, TabW, y, w, y);
                }
                foreach (var v in rows.Take(6))
                {
                    g.DrawString(v.who + (v.play ? " (Play Together)" : ""), bold, ink, new RectangleF(x, y + 5, wide, 18), one);
                    g.DrawString(What(v) + (rates.TryGetValue(v.id, out var r) ? " · " + r : ""), small, accent, new RectangleF(x, y + 22, wide, 16), one);
                    g.DrawString((v.kind == "vnc" ? "" : v.relay ? "Relayed · " : "Direct · ") + "connected " + Ago(v.seconds), small, muted, new RectangleF(x, y + 37, wide, 16), one);
                    y += RowH;
                    g.DrawLine(edge, TabW, y, w, y);
                }
                if (hidden > 0) g.DrawString("+" + hidden + " hidden tab" + (hidden > 1 ? "s" : ""), small, muted, x, y + 10);
                const string stop = "Stop sharing";
                var sz = g.MeasureString(stop, bold);
                var at = new RectangleF(w - sz.Width - 8, y + 9, sz.Width, sz.Height);
                g.DrawString(stop, bold, warn, at.Location);
                stopAt = Rectangle.Round(new RectangleF(at.X * K, at.Y * K, at.Width * K, at.Height * K));
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing) { fold.Dispose(); bold.Dispose(); small.Dispose(); logo.Dispose(); }
            base.Dispose(disposing);
        }
    }
}
