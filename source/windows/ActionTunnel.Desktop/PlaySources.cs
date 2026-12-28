using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Linq;
using System.Runtime.InteropServices;
using System.Text;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Play Together: what can be shared (the screens, and the windows open on them) and where a
    /// chosen window is now. A window is captured by itself (<see cref="WindowCapture"/>); where
    /// Windows cannot do that, the part of its screen it covers is shared instead.
    /// </summary>
    internal static class PlaySources
    {
        delegate bool EnumProc(IntPtr hwnd, IntPtr l);
        [StructLayout(LayoutKind.Sequential)] struct RECT { public int Left, Top, Right, Bottom; }
        [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc f, IntPtr l);
        [DllImport("user32.dll")] static extern bool IsWindow(IntPtr h);
        [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
        [DllImport("user32.dll")] static extern bool IsIconic(IntPtr h);
        [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int max);
        [DllImport("user32.dll")] static extern int GetWindowLong(IntPtr h, int i);
        [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out RECT r);
        [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
        [DllImport("dwmapi.dll")] static extern int DwmGetWindowAttribute(IntPtr h, int attr, out RECT r, int size);
        [DllImport("dwmapi.dll")] static extern int DwmGetWindowAttribute(IntPtr h, int attr, out int v, int size);

        static Rectangle Frame(IntPtr h)
        {
            // DWMWA_EXTENDED_FRAME_BOUNDS: without the invisible resize border
            if (DwmGetWindowAttribute(h, 9, out RECT r, Marshal.SizeOf(typeof(RECT))) != 0 && !GetWindowRect(h, out r)) return Rectangle.Empty;
            return Rectangle.FromLTRB(r.Left, r.Top, r.Right, r.Bottom);
        }

        /// <summary>The process that makes a window's sound, or 0 when it cannot be told.</summary>
        public static int SoundProcess(long hwnd)
        {
            try
            {
                GetWindowThreadProcessId(new IntPtr(hwnd), out uint pid);
                using (var p = Process.GetProcessById((int)pid))
                    // a Store app's window belongs to the frame host, not to the program that plays
                    return p.ProcessName == "ApplicationFrameHost" ? 0 : (int)pid;
            }
            catch { return 0; }
        }

        [DllImport("user32.dll")] static extern bool PrintWindow(IntPtr h, IntPtr hdc, uint flags);
        [DllImport("user32.dll")] static extern bool IsHungAppWindow(IntPtr h);

        /// <summary>One screen, or two together: the rectangle holding both. A pair with another
        /// screen between them would show that one too, so only the first of it is shared.</summary>
        public static Rectangle ScreenSet(int mon, int mon2)
        {
            var all = Screen.AllScreens;
            var a = mon >= 0 && mon < all.Length ? all[mon] : Screen.PrimaryScreen;
            if (mon2 < 0 || mon2 >= all.Length || all[mon2].DeviceName == a.DeviceName) return a.Bounds;
            var u = Rectangle.Union(a.Bounds, all[mon2].Bounds);
            return all.Any(s => s.DeviceName != a.DeviceName && s.DeviceName != all[mon2].DeviceName && s.Bounds.IntersectsWith(u)) ? a.Bounds : u;
        }

        // a small JPEG of a picture, as a data address for the share picker
        static string Small(Bitmap full)
        {
            double k = Math.Min(1.0, Math.Min(256.0 / full.Width, 160.0 / full.Height));
            using (var bm = new Bitmap(Math.Max(1, (int)(full.Width * k)), Math.Max(1, (int)(full.Height * k))))
            {
                using (var g = Graphics.FromImage(bm))
                {
                    g.InterpolationMode = System.Drawing.Drawing2D.InterpolationMode.HighQualityBilinear;
                    g.DrawImage(full, 0, 0, bm.Width, bm.Height);
                }
                using (var ms = new System.IO.MemoryStream())
                {
                    bm.Save(ms, System.Drawing.Imaging.ImageFormat.Jpeg);
                    return "data:image/jpeg;base64," + Convert.ToBase64String(ms.ToArray());
                }
            }
        }

        static string ScreenThumb(Rectangle b)
        {
            try
            {
                using (var full = new Bitmap(b.Width, b.Height))
                {
                    using (var g = Graphics.FromImage(full)) g.CopyFromScreen(b.Location, Point.Empty, b.Size);
                    return Small(full);
                }
            }
            catch { return ""; } // a locked desktop
        }

        static string WindowThumb(IntPtr h)
        {
            try
            {
                if (IsIconic(h) || IsHungAppWindow(h) || !GetWindowRect(h, out RECT r)) return "";
                var outer = Rectangle.FromLTRB(r.Left, r.Top, r.Right, r.Bottom);
                if (outer.Width < 16 || outer.Height < 16 || outer.Width > 8192 || outer.Height > 8192) return "";
                using (var full = new Bitmap(outer.Width, outer.Height))
                {
                    using (var g = Graphics.FromImage(full))
                    {
                        var dc = g.GetHdc();
                        try { if (!PrintWindow(h, dc, 2)) return ""; } // PW_RENDERFULLCONTENT
                        finally { g.ReleaseHdc(dc); }
                    }
                    // without the invisible resize border
                    var vis = Rectangle.Intersect(Frame(h), outer);
                    vis.Offset(-outer.X, -outer.Y);
                    if (vis.Width < 16 || vis.Height < 16) return Small(full);
                    using (var cut = full.Clone(vis, full.PixelFormat)) return Small(cut);
                }
            }
            catch { return ""; }
        }

        /// <summary>The name in the program's file description ("Google Chrome"), else its process name.</summary>
        static string FriendlyName(Process p)
        {
            try { var d = p.MainModule.FileVersionInfo.FileDescription; if (!string.IsNullOrWhiteSpace(d)) return d.Trim(); }
            catch { } // an elevated program does not let us read its file
            return p.ProcessName;
        }

        /// <summary>The screens and windows; with <paramref name="thumbs"/>, a small picture of each.</summary>
        public static object List(bool thumbs = false)
        {
            var screens = Screen.AllScreens.Select((s, i) => new Dictionary<string, object>
                { { "i", i }, { "x", s.Bounds.X }, { "y", s.Bounds.Y }, { "w", s.Bounds.Width }, { "h", s.Bounds.Height }, { "primary", s.Primary },
                  { "img", thumbs ? ScreenThumb(s.Bounds) : "" } }).ToList();
            var windows = new List<Dictionary<string, object>>();
            EnumWindows((h, _) =>
            {
                if (windows.Count >= 60 || !IsWindowVisible(h)) return true;
                if ((GetWindowLong(h, -20) & 0x80) != 0) return true; // WS_EX_TOOLWINDOW
                if (DwmGetWindowAttribute(h, 14, out int cloaked, 4) == 0 && cloaked != 0) return true; // another virtual desktop, a hidden app
                var t = new StringBuilder(200);
                if (GetWindowText(h, t, t.Capacity) == 0 || t.ToString() == "Program Manager") return true;
                var min = IsIconic(h);
                var r = Frame(h);
                if (!min && (r.Width < 200 || r.Height < 150)) return true;
                var app = "";
                var name = "";
                try { GetWindowThreadProcessId(h, out uint pid); using (var p = Process.GetProcessById((int)pid)) { app = p.ProcessName; name = FriendlyName(p); } } catch { }
                windows.Add(new Dictionary<string, object> { { "h", h.ToInt64() }, { "title", t.ToString() }, { "app", app }, { "name", name }, { "min", min }, { "img", thumbs ? WindowThumb(h) : "" } });
                return true;
            }, IntPtr.Zero);
            return new Dictionary<string, object> { { "screens", screens }, { "windows", windows } };
        }

        /// <summary>The programs with a window, one each, for choosing whose sound to share.</summary>
        public static object SoundApps()
        {
            var windows = (List<Dictionary<string, object>>)((Dictionary<string, object>)List())["windows"];
            return windows.Where(w => { var a = (string)w["app"]; return a != "" && a != "ApplicationFrameHost" && a != "ActionTunnel.Desktop"; })
                .GroupBy(w => (string)w["app"]).Select(g => g.First()).OrderBy(w => (string)w["app"]).ToList();
        }

        [DllImport("user32.dll")] static extern bool ShowWindowAsync(IntPtr h, int cmd);
        [DllImport("user32.dll")] static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int cx, int cy, uint flags);
        [DllImport("user32.dll")] static extern bool SetForegroundWindow(IntPtr h);

        /// <summary>A viewer looks at this window: restore it and put it on top, so clicks reach it.</summary>
        public static void Raise(long hwnd)
        {
            var h = new IntPtr(hwnd);
            if (!IsWindow(h)) return;
            if (IsIconic(h)) ShowWindowAsync(h, 9); // SW_RESTORE
            const uint keep = 0x0001 | 0x0002 | 0x4000; // NOSIZE | NOMOVE | ASYNCWINDOWPOS
            SetWindowPos(h, new IntPtr(-1), 0, 0, 0, 0, keep); // topmost and back: above the others even
            SetWindowPos(h, new IntPtr(-2), 0, 0, 0, 0, keep); // when Windows refuses the focus change
            SetForegroundWindow(h);
        }

        /// <summary>Where the window is now, cut to its screen (even sizes); false while it is closed or minimised.</summary>
        public static bool TryRect(long hwnd, out Rectangle rect, out int screen)
        {
            rect = Rectangle.Empty; screen = 0;
            var h = new IntPtr(hwnd);
            if (!IsWindow(h) || !IsWindowVisible(h) || IsIconic(h)) return false;
            var s = Screen.FromHandle(h);
            var all = Screen.AllScreens;
            for (int i = 0; i < all.Length; i++) if (all[i].DeviceName == s.DeviceName) screen = i;
            var r = Rectangle.Intersect(Frame(h), s.Bounds);
            r.Width &= ~1; r.Height &= ~1;
            if (r.Width < 64 || r.Height < 64) return false;
            rect = r;
            return true;
        }
    }
}
