using System;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// The controllers plugged in to this PC, read with XInput for the page that forwards them to
    /// another device (web/views-usb.js). A web view only sees a controller while its page is in
    /// use; XInput answers any program, focused or not. The page decides whether to send what it
    /// gets while its window is in the background.
    /// </summary>
    internal sealed class PadReader : IDisposable
    {
        [StructLayout(LayoutKind.Sequential)]
        struct Gamepad { public ushort Buttons; public byte LT, RT; public short LX, LY, RX, RY; }
        [StructLayout(LayoutKind.Sequential)]
        struct State { public uint Packet; public Gamepad Pad; }
        [StructLayout(LayoutKind.Sequential)]
        struct Vibration { public ushort Left, Right; }

        // #100 is XInputGetState with the Xbox (guide) button included
        [DllImport("xinput1_4.dll", EntryPoint = "#100")] static extern uint GetState(uint index, out State state);
        [DllImport("xinput1_4.dll", EntryPoint = "XInputSetState")] static extern uint SetState(uint index, ref Vibration v);
        [DllImport("winmm.dll")] static extern uint timeBeginPeriod(uint ms);
        [DllImport("winmm.dll")] static extern uint timeEndPeriod(uint ms);

        readonly Action<string> send;
        volatile bool stop;

        public PadReader(Action<string> post)
        {
            send = post;
            new Thread(Run) { IsBackground = true, Name = "pads" }.Start();
        }

        // "xpad:[[index,buttons,lt,rt,lx,ly,rx,ry],…]": on every change, and every 100 ms so the
        // page needs no timer of its own (timers are slowed in a hidden window)
        void Run()
        {
            timeBeginPeriod(1);
            try
            {
                string last = null;
                var at = DateTime.MinValue;
                var there = new bool[4];
                var probe = DateTime.MinValue;
                using (var sony = new SonyPads())
                while (!stop)
                {
                    var sb = new StringBuilder("xpad:[");
                    var look = DateTime.UtcNow - probe > TimeSpan.FromSeconds(1); // asking an empty slot is slow
                    if (look) { probe = DateTime.UtcNow; sony.Scan(); }
                    for (uint i = 0; i < 4; i++)
                    {
                        if (!there[i] && !look) continue;
                        there[i] = GetState(i, out var s) == 0;
                        if (!there[i]) continue;
                        var p = s.Pad;
                        if (sb.Length > 6) sb.Append(',');
                        sb.Append('[').Append(i).Append(',').Append(p.Buttons).Append(',').Append(p.LT).Append(',').Append(p.RT).Append(',')
                          .Append(p.LX).Append(',').Append(p.LY).Append(',').Append(p.RX).Append(',').Append(p.RY).Append(']');
                    }
                    sony.Append(sb);
                    var m = sb.Append(']').ToString();
                    if (m != last || DateTime.UtcNow - at > TimeSpan.FromMilliseconds(100)) { last = m; at = DateTime.UtcNow; send(m); }
                    Thread.Sleep(4);
                }
            }
            catch (Exception e) { send("xpad:error:" + e.Message); }
            finally { timeEndPeriod(1); }
        }

        public static void Rumble(uint index, byte large, byte small)
        {
            var v = new Vibration { Left = (ushort)(large * 257), Right = (ushort)(small * 257) };
            try { SetState(index, ref v); } catch { }
        }

        public void Dispose() => stop = true;
    }
}
