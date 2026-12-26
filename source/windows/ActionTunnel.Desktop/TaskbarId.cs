using System;
using System.Runtime.InteropServices;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// The taskbar groups windows and pins by an application ID. A shortcut's window and its
    /// desktop icon carry their own, so each shortcut has its own taskbar button and pin.
    /// </summary>
    internal static class TaskbarId
    {
        public static string For(string shortcutId) => "ActionTunnel.Screen." + shortcutId;

        /// <summary>The pop-outs without a shortcut, apart from the main window: ".&lt;kind&gt;" follows.</summary>
        public const string PopUps = "ActionTunnel.Pop";

        /// <summary>
        /// The main window and the app's own icons. Without an ID of its own they would go under a pinned shortcut,
        /// which starts the same program.
        /// </summary>
        public const string App = "ActionTunnel.Desktop";

        [DllImport("shell32.dll", CharSet = CharSet.Unicode)] static extern int SetCurrentProcessExplicitAppUserModelID(string appId);
        public static void UseForApp() { try { SetCurrentProcessExplicitAppUserModelID(App); } catch { } }

        [StructLayout(LayoutKind.Sequential, Pack = 4)]
        struct Key { public Guid fmtid; public int pid; }

        [StructLayout(LayoutKind.Sequential)]
        struct Variant { public ushort vt, r1, r2, r3; public IntPtr p, p2; }

        [ComImport, Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        interface IPropertyStore
        {
            [PreserveSig] int GetCount(out int count);
            [PreserveSig] int GetAt(int i, out Key key);
            [PreserveSig] int GetValue(ref Key key, out Variant value);
            [PreserveSig] int SetValue(ref Key key, ref Variant value);
            [PreserveSig] int Commit();
        }

        [DllImport("shell32.dll")] static extern int SHGetPropertyStoreForWindow(IntPtr hwnd, ref Guid iid, out IPropertyStore store);
        [DllImport("shell32.dll", CharSet = CharSet.Unicode)] static extern int SHGetPropertyStoreFromParsingName(string path, IntPtr bind, int flags, ref Guid iid, out IPropertyStore store);

        const int RelaunchCommand = 2, RelaunchIcon = 3, RelaunchName = 4, AppId = 5;

        static void Set(IPropertyStore store, int pid, string value)
        {
            var key = new Key { fmtid = new Guid("9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3"), pid = pid };
            var v = new Variant(); // empty removes the property
            if (value != null) { v.vt = 31; v.p = Marshal.StringToCoTaskMemUni(value); } // VT_LPWSTR
            try { store.SetValue(ref key, ref v); }
            finally { if (v.p != IntPtr.Zero) Marshal.FreeCoTaskMem(v.p); }
        }

        /// <summary>A window's ID, and what a pin of its taskbar button runs and shows.</summary>
        public static void Window(IntPtr hwnd, string appId, string command, string name, string icon)
        {
            try
            {
                var iid = typeof(IPropertyStore).GUID;
                if (SHGetPropertyStoreForWindow(hwnd, ref iid, out var store) != 0) return;
                // the ID last: the taskbar reads the others when it changes
                Set(store, AppId, null);
                Set(store, RelaunchCommand, command);
                Set(store, RelaunchName, name);
                Set(store, RelaunchIcon, icon);
                Set(store, AppId, appId);
                Marshal.ReleaseComObject(store);
            }
            catch { }
        }

        /// <summary>Removes them again, as Windows asks before the window goes.</summary>
        public static void Clear(IntPtr hwnd) => Window(hwnd, null, null, null, null);

        /// <summary>The same ID on a desktop icon, so a pin of the icon and its window are one button.</summary>
        public static void Link(string path, string appId)
        {
            try
            {
                var iid = typeof(IPropertyStore).GUID;
                if (SHGetPropertyStoreFromParsingName(path, IntPtr.Zero, 2 /* GPS_READWRITE */, ref iid, out var store) != 0) return;
                Set(store, AppId, appId);
                store.Commit();
                Marshal.ReleaseComObject(store);
            }
            catch { }
        }
    }
}
