using System;
using System.Runtime.InteropServices;

namespace ActionTunnel.Applet
{
    /// <summary>
    /// While a game is played: asks Windows to keep the Wi-Fi card on its channel. Looking for other
    /// networks in the background takes the card away for tens of milliseconds at a time, which is
    /// heard as gaps or has to be covered by holding sound back. Windows drops both wishes by itself
    /// when the handle closes, also when this program ends unexpectedly.
    /// </summary>
    internal sealed class WifiQuiet : IDisposable
    {
        IntPtr h;
        /// <summary>For the log: how many Wi-Fi cards took it, or what Windows answered.</summary>
        public readonly string Result = "no wifi";

        public WifiQuiet()
        {
            try
            {
                int e = WlanOpenHandle(2, IntPtr.Zero, out _, out h);
                if (e != 0) { h = IntPtr.Zero; Result = "open " + e; return; }
                e = WlanEnumInterfaces(h, IntPtr.Zero, out var list);
                if (e != 0) { Result = "list " + e; return; }
                try
                {
                    int n = Marshal.ReadInt32(list);
                    var r = "";
                    for (int i = 0; i < n; i++)
                    {
                        // WLAN_INTERFACE_INFO: GUID, 256 characters, state
                        var g = (Guid)Marshal.PtrToStructure(list + 8 + i * 532, typeof(Guid));
                        r += (i > 0 ? "; " : "") + "stream " + Set(g, 3 /* media streaming mode */, 1) + " scan " + Set(g, 2 /* background scan */, 0);
                    }
                    if (n > 0) Result = r;
                }
                finally { WlanFreeMemory(list); }
            }
            catch (Exception x) { Result = x.GetType().Name; } // a Windows without Wi-Fi support
        }

        int Set(Guid card, int what, int on) => WlanSetInterface(h, ref card, what, 4, ref on, IntPtr.Zero);

        public void Dispose() { if (h != IntPtr.Zero) WlanCloseHandle(h, IntPtr.Zero); h = IntPtr.Zero; }

        [DllImport("wlanapi.dll")] static extern int WlanOpenHandle(int version, IntPtr reserved, out int negotiated, out IntPtr handle);
        [DllImport("wlanapi.dll")] static extern int WlanCloseHandle(IntPtr handle, IntPtr reserved);
        [DllImport("wlanapi.dll")] static extern int WlanEnumInterfaces(IntPtr handle, IntPtr reserved, out IntPtr list);
        [DllImport("wlanapi.dll")] static extern int WlanSetInterface(IntPtr handle, ref Guid card, int opcode, int size, ref int data, IntPtr reserved);
        [DllImport("wlanapi.dll")] static extern void WlanFreeMemory(IntPtr p);
    }
}
