using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// A remote desktop link's guest controls this PC but not Action Tunnel on it. While one is
    /// connected this app's windows are left out of screen captures, and the guest's clicks and
    /// keys are dropped on any Action Tunnel window (this app's, or a browser showing its pages).
    /// </summary>
    internal static class GuestGuard
    {
        delegate bool EnumProc(IntPtr h, IntPtr l);
        [StructLayout(LayoutKind.Sequential)] struct POINT { public int x, y; }
        [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc p, IntPtr l);
        [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
        [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
        [DllImport("user32.dll")] static extern bool SetWindowDisplayAffinity(IntPtr h, uint affinity);
        [DllImport("user32.dll")] static extern bool GetWindowDisplayAffinity(IntPtr h, out uint affinity);
        [DllImport("user32.dll")] static extern IntPtr WindowFromPoint(POINT p);
        [DllImport("user32.dll")] static extern IntPtr GetAncestor(IntPtr h, uint flags);
        [DllImport("user32.dll")] static extern IntPtr GetForegroundWindow();
        [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int max);

        static readonly object gate = new object();
        static readonly HashSet<IntPtr> hidden = new HashSet<IntPtr>(); // the windows we took out of captures
        static int guests;
        static System.Threading.Timer timer;

        public static void Begin()
        {
            lock (gate)
            {
                if (guests++ == 0) timer = new System.Threading.Timer(_ => Sweep(), null, 200, 200);
            }
            Sweep(); // before the first picture
        }

        public static void End()
        {
            lock (gate)
            {
                if (--guests > 0) return;
                guests = 0;
                timer?.Dispose();
                timer = null;
                foreach (var h in hidden) SetWindowDisplayAffinity(h, 0);
                hidden.Clear();
            }
        }

        /// <summary>Windows opened while a guest is connected are hidden too.</summary>
        static void Sweep()
        {
            lock (gate)
            {
                if (guests == 0) return;
                var me = (uint)Process.GetCurrentProcess().Id;
                EnumWindows((h, l) =>
                {
                    GetWindowThreadProcessId(h, out var pid);
                    // what is left out of captures already stays as it is (and keeps it afterwards)
                    if (pid == me && IsWindowVisible(h) && GetWindowDisplayAffinity(h, out var a) && a == 0
                        && !(Control.FromHandle(h) is PingMark) && SetWindowDisplayAffinity(h, 0x11))
                        hidden.Add(h);
                    return true;
                }, IntPtr.Zero);
            }
        }

        static bool Ours(IntPtr h)
        {
            if (h == IntPtr.Zero) return false;
            foreach (var w in new[] { GetAncestor(h, 2), GetAncestor(h, 3) }) // GA_ROOT, GA_ROOTOWNER
            {
                if (w == IntPtr.Zero) continue;
                GetWindowThreadProcessId(w, out var pid);
                try { using (var p = Process.GetProcessById((int)pid)) if (p.ProcessName.StartsWith("ActionTunnel", StringComparison.OrdinalIgnoreCase)) return true; }
                catch { }
                var t = new StringBuilder(300);
                GetWindowText(w, t, t.Capacity);
                if (t.ToString().IndexOf("Action Tunnel", StringComparison.OrdinalIgnoreCase) >= 0) return true;
            }
            return false;
        }

        public static bool BlockedAt(Point p) => Ours(WindowFromPoint(new POINT { x = p.X, y = p.Y }));
        public static bool BlockedKeys() => Ours(GetForegroundWindow());

        // ---------- "look here" ----------
        static DateTime lastPing;

        /// <summary>Rings around a spot on this PC's screen for a few seconds, with who is pointing.</summary>
        public static void Ping(Point at, string who)
        {
            lock (gate)
            {
                if ((DateTime.UtcNow - lastPing).TotalSeconds < 1) return;
                lastPing = DateTime.UtcNow;
            }
            var th = new Thread(() => { try { Application.Run(new PingMark(at, who)); } catch { } }) { IsBackground = true, Name = "ping" };
            th.SetApartmentState(ApartmentState.STA);
            th.Start();
        }

        sealed class PingMark : Form
        {
            const int Side = 260;
            readonly Rectangle place;
            readonly string who;
            readonly Stopwatch clock = Stopwatch.StartNew();
            readonly System.Windows.Forms.Timer tick = new System.Windows.Forms.Timer { Interval = 30 };

            public PingMark(Point at, string who)
            {
                this.who = who;
                place = new Rectangle(at.X - Side / 2, at.Y - Side / 2, Side, Side);
                AutoScaleMode = AutoScaleMode.None;
                FormBorderStyle = FormBorderStyle.None;
                StartPosition = FormStartPosition.Manual;
                ShowInTaskbar = false;
                TopMost = true;
                DoubleBuffered = true;
                BackColor = Color.Fuchsia;
                TransparencyKey = Color.Fuchsia;
                Bounds = place;
                tick.Tick += (s, e) => { if (clock.ElapsedMilliseconds > 3000) Close(); else Invalidate(); };
                tick.Start();
            }

            protected override bool ShowWithoutActivation => true;

            protected override CreateParams CreateParams
            {
                get
                {
                    var p = base.CreateParams;
                    // click-through, never focused, not in Alt+Tab
                    p.ExStyle |= 0x00000020 | 0x00080000 | 0x08000000 | 0x00000080;
                    return p;
                }
            }

            protected override void OnShown(EventArgs e)
            {
                base.OnShown(e);
                Bounds = place;
            }

            protected override void OnPaint(PaintEventArgs e)
            {
                var g = e.Graphics;
                float c = Side / 2f, t = clock.ElapsedMilliseconds % 1000 / 1000f;
                // no smoothing: a blended edge would show the transparency colour as a fringe
                for (int i = 0; i < 2; i++)
                {
                    float r = 14 + 90 * ((t + i * 0.5f) % 1);
                    using (var dark = new Pen(Color.Black, 9)) g.DrawEllipse(dark, c - r, c - r, 2 * r, 2 * r);
                    using (var light = new Pen(Color.OrangeRed, 5)) g.DrawEllipse(light, c - r, c - r, 2 * r, 2 * r);
                }
                g.FillEllipse(Brushes.OrangeRed, c - 7, c - 7, 14, 14);
                using (var font = new Font("Segoe UI", 13, FontStyle.Bold, GraphicsUnit.Pixel))
                using (var fmt = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center, Trimming = StringTrimming.EllipsisCharacter, FormatFlags = StringFormatFlags.NoWrap })
                {
                    var tag = new RectangleF(20, Side - 26, Side - 40, 22);
                    g.FillRectangle(Brushes.Black, tag);
                    g.DrawString(who, font, Brushes.White, tag, fmt);
                }
            }

            protected override void Dispose(bool disposing)
            {
                if (disposing) tick.Dispose();
                base.Dispose(disposing);
            }
        }
    }
}
