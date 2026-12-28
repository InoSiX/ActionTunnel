using System;
using System.Runtime.InteropServices;
using System.Threading;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// A display that goes off leaves everyone watching a share on a frozen picture. While a
    /// screen is shared the display is held on; should it go off anyway (the monitor's button,
    /// the lock screen), Off says so and the viewers are told.
    /// </summary>
    static class DisplayAwake
    {
        [StructLayout(LayoutKind.Sequential)]
        struct ReasonContext { public uint Version; public uint Flags; [MarshalAs(UnmanagedType.LPWStr)] public string Reason; }

        [DllImport("kernel32.dll", SetLastError = true)] static extern IntPtr PowerCreateRequest(ref ReasonContext context);
        [DllImport("kernel32.dll", SetLastError = true)] static extern bool PowerSetRequest(IntPtr request, int type);
        [DllImport("kernel32.dll", SetLastError = true)] static extern bool PowerClearRequest(IntPtr request, int type);
        const int DisplayRequired = 0;

        delegate int Notify(IntPtr context, int type, IntPtr setting);
        [StructLayout(LayoutKind.Sequential)]
        struct Subscribe { public IntPtr Callback; public IntPtr Context; }
        [DllImport("powrprof.dll")] static extern uint PowerSettingRegisterNotification(ref Guid setting, int flags, IntPtr recipient, out IntPtr registration);

        static readonly object gate = new object();
        static IntPtr request, subscription;
        static Notify notify; // kept: Windows calls it for as long as the program runs
        static int holds;
        static volatile bool off, watching;

        /// <summary>The console's display is off.</summary>
        public static bool Off { get { Watch(); return off; } }

        /// <summary>Holds the display on until the result is disposed.</summary>
        public static IDisposable Hold()
        {
            lock (gate)
            {
                try
                {
                    if (request == IntPtr.Zero)
                    {
                        var why = new ReasonContext { Version = 0, Flags = 1, Reason = "Action Tunnel is sharing this screen" };
                        request = PowerCreateRequest(ref why);
                    }
                    if (holds++ == 0 && request != IntPtr.Zero && request != new IntPtr(-1)) PowerSetRequest(request, DisplayRequired);
                }
                catch (Exception e) { WebViewDiag.Log("keeping the display on: " + e.Message); }
            }
            return new Held();
        }

        sealed class Held : IDisposable
        {
            int done;
            public void Dispose()
            {
                if (Interlocked.Exchange(ref done, 1) != 0) return;
                lock (gate)
                    if (--holds == 0 && request != IntPtr.Zero && request != new IntPtr(-1)) try { PowerClearRequest(request, DisplayRequired); } catch { }
            }
        }

        static void Watch()
        {
            if (watching) return;
            lock (gate)
            {
                if (watching) return;
                try
                {
                    notify = (context, type, setting) =>
                    {
                        // POWERBROADCAST_SETTING: a GUID, the data's length, then 0 off, 1 on, 2 dimmed
                        if (setting != IntPtr.Zero) off = Marshal.ReadByte(setting, 20) == 0;
                        return 0;
                    };
                    var s = new Subscribe { Callback = Marshal.GetFunctionPointerForDelegate(notify) };
                    var p = Marshal.AllocHGlobal(Marshal.SizeOf(typeof(Subscribe))); // lives as long as the registration
                    Marshal.StructureToPtr(s, p, false);
                    var consoleDisplayState = new Guid("6fe69556-704a-47a0-8f24-c28d936fda47");
                    PowerSettingRegisterNotification(ref consoleDisplayState, 2 /* DEVICE_NOTIFY_CALLBACK */, p, out subscription);
                }
                catch (Exception e) { WebViewDiag.Log("watching the display: " + e.Message); }
                watching = true;
            }
        }
    }
}
