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

        public static object List()
        {
            var screens = Screen.AllScreens.Select((s, i) => new Dictionary<string, object>
                { { "i", i }, { "w", s.Bounds.Width }, { "h", s.Bounds.Height }, { "primary", s.Primary } }).ToList();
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
                try { GetWindowThreadProcessId(h, out uint pid); using (var p = Process.GetProcessById((int)pid)) app = p.ProcessName; } catch { }
                windows.Add(new Dictionary<string, object> { { "h", h.ToInt64() }, { "title", t.ToString() }, { "app", app }, { "min", min } });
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
