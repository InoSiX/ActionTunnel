using System;
using System.Collections.Generic;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using Microsoft.Win32.SafeHandles;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// PlayStation controllers on USB (DualShock 4, DualSense), which XInput does not see, read
    /// straight from their HID reports so they keep working while the window is minimised. Given
    /// out in XInput's layout, as controller numbers 4 to 7 (PadReader.cs).
    /// </summary>
    internal sealed class SonyPads : IDisposable
    {
        [StructLayout(LayoutKind.Sequential)]
        struct RawDevice { public IntPtr Handle; public uint Type; }

        [DllImport("user32.dll")] static extern uint GetRawInputDeviceList([Out] RawDevice[] list, ref uint count, uint size);
        [DllImport("user32.dll", CharSet = CharSet.Unicode, EntryPoint = "GetRawInputDeviceInfoW")]
        static extern uint GetRawInputDeviceInfo(IntPtr device, uint command, StringBuilder data, ref uint size);
        [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
        static extern SafeFileHandle CreateFile(string name, uint access, uint share, IntPtr sec, uint mode, uint flags, IntPtr template);

        sealed class Pad
        {
            public string Path;
            public bool DualSense;
            public FileStream File;
            public volatile string State; // "buttons,lt,rt,lx,ly,rx,ry"
            public volatile bool Gone;
        }

        static readonly Pad[] pads = new Pad[4];
        static readonly object gate = new object();

        /// <summary>Looks for newly plugged in controllers (about once a second).</summary>
        public void Scan()
        {
            uint count = 0, size = (uint)Marshal.SizeOf(typeof(RawDevice));
            GetRawInputDeviceList(null, ref count, size);
            var list = new RawDevice[count];
            if (count == 0 || GetRawInputDeviceList(list, ref count, size) == uint.MaxValue) return;
            foreach (var d in list)
            {
                if (d.Type != 2) continue; // HID
                uint len = 512;
                var sb = new StringBuilder((int)len);
                if (GetRawInputDeviceInfo(d.Handle, 0x20000007, sb, ref len) == uint.MaxValue) continue;
                var path = sb.ToString();
                var up = path.ToUpperInvariant();
                if (up.IndexOf("HID#VID_054C&PID_", StringComparison.Ordinal) < 0) continue;
                bool ds4 = up.Contains("PID_05C4") || up.Contains("PID_09CC") || up.Contains("PID_0BA0");
                bool sense = up.Contains("PID_0CE6") || up.Contains("PID_0DF2");
                if (ds4 || sense) Open(path, sense);
            }
        }

        static void Open(string path, bool sense)
        {
            lock (gate)
            {
                int free = -1;
                for (int i = 0; i < pads.Length; i++)
                {
                    if (pads[i] != null && !pads[i].Gone && pads[i].Path == path) return;
                    if (free < 0 && (pads[i] == null || pads[i].Gone)) free = i;
                }
                if (free < 0) return;
                var h = CreateFile(path, 0xC0000000, 3, IntPtr.Zero, 3, 0x40000000, IntPtr.Zero);
                if (h.IsInvalid) return;
                var p = new Pad { Path = path, DualSense = sense, File = new FileStream(h, FileAccess.ReadWrite, 1, true) };
                pads[free] = p;
                new Thread(() => Read(p)) { IsBackground = true, Name = "ps pad" }.Start();
            }
        }

        static void Read(Pad p)
        {
            var r = new byte[128];
            try
            {
                while (!p.Gone)
                {
                    int n = p.File.Read(r, 0, r.Length);
                    if (n >= 11 && r[0] == 1) p.State = Parse(r, p.DualSense);
                }
            }
            catch (Exception) { } // unplugged, or closed by Dispose
            p.Gone = true;
            try { p.File.Dispose(); } catch { }
        }

        static string Parse(byte[] r, bool sense)
        {
            int face = sense ? r[8] : r[5], more = sense ? r[9] : r[6], home = sense ? r[10] : r[7];
            int lt = sense ? r[5] : r[8], rt = sense ? r[6] : r[9];
            int[] hat = { 1, 9, 8, 10, 2, 6, 4, 5 };
            int b = (face & 15) < 8 ? hat[face & 15] : 0;
            if ((face & 0x10) != 0) b |= 0x4000; // square: X
            if ((face & 0x20) != 0) b |= 0x1000; // cross: A
            if ((face & 0x40) != 0) b |= 0x2000; // circle: B
            if ((face & 0x80) != 0) b |= 0x8000; // triangle: Y
            if ((more & 0x01) != 0) b |= 0x0100;
            if ((more & 0x02) != 0) b |= 0x0200;
            if ((more & 0x10) != 0) b |= 0x0020;
            if ((more & 0x20) != 0) b |= 0x0010;
            if ((more & 0x40) != 0) b |= 0x0040;
            if ((more & 0x80) != 0) b |= 0x0080;
            if ((home & 0x01) != 0) b |= 0x0400;
            Func<byte, int> x = v => Math.Max(-32767, Math.Min(32767, (v - 128) * 258));
            return b + "," + lt + "," + rt + "," + x(r[1]) + "," + (-x(r[2])) + "," + x(r[3]) + "," + (-x(r[4]));
        }

        /// <summary>Adds each controller's "[number,…]" to the message PadReader is building.</summary>
        public void Append(StringBuilder sb)
        {
            for (int i = 0; i < pads.Length; i++)
            {
                var p = pads[i];
                var s = p == null || p.Gone ? null : p.State;
                if (s == null) continue;
                if (sb.Length > 6) sb.Append(',');
                sb.Append('[').Append(4 + i).Append(',').Append(s).Append(']');
            }
        }

        public static void Rumble(uint index, byte large, byte small)
        {
            var p = index < pads.Length ? pads[index] : null;
            if (p == null || p.Gone) return;
            var o = new byte[p.DualSense ? 48 : 32];
            if (p.DualSense) { o[0] = 0x02; o[1] = 0x03; o[3] = small; o[4] = large; }
            else { o[0] = 0x05; o[1] = 0x01; o[4] = small; o[5] = large; }
            try { p.File.WriteAsync(o, 0, o.Length); } catch { }
        }

        public void Dispose()
        {
            lock (gate)
            {
                foreach (var p in pads)
                {
                    if (p == null) continue;
                    p.Gone = true;
                    try { p.File.Dispose(); } catch { }
                }
                Array.Clear(pads, 0, pads.Length);
            }
        }
    }
}
