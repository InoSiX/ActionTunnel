using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Threading;
using Nefarius.ViGEm.Client;
using Nefarius.ViGEm.Client.Targets;
using Nefarius.ViGEm.Client.Targets.Xbox360;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Game controllers of the remote-screen viewer (0.7.6): each one appears on this PC as an
    /// Xbox 360 controller, so games take it as their own. Windows has no way to add a
    /// controller without a driver: this uses ViGEmBus (free, widely used by game streaming
    /// tools). Without it the viewer is told once how to get it.
    /// </summary>
    internal sealed class RemotePads : IDisposable
    {
        ViGEmClient client;
        readonly Dictionary<int, IXbox360Controller> pads = new Dictionary<int, IXbox360Controller>();
        public string Error = "";

        // Play Together: Windows numbers controllers as they arrive, so with none of the PC's own a
        // guest's would become the first one, the player at the PC. An idle one is put there first.
        public bool Reserve;
        IXbox360Controller spare;
        static int made; // virtual controllers plugged in by this program

        [StructLayout(LayoutKind.Sequential, Size = 16)] struct XState { public uint Packet; }
        [DllImport("xinput1_4.dll")] static extern uint XInputGetState(uint index, out XState state);

        /// <summary>How many controllers are this PC's own (not made here).</summary>
        public int OwnPads()
        {
            int n = 0;
            try { for (uint i = 0; i < 4; i++) if (XInputGetState(i, out _) == 0) n++; } catch { }
            return Math.Max(0, n - Volatile.Read(ref made));
        }

        IXbox360Controller Plug()
        {
            var p = client.CreateXbox360Controller();
            p.Connect();
            Interlocked.Increment(ref made);
            return p;
        }

        static void Unplug(IXbox360Controller p)
        {
            try { p.Disconnect(); } catch { }
            Interlocked.Decrement(ref made);
        }

        void UnplugAll()
        {
            foreach (var p in pads.Values) Unplug(p);
            pads.Clear();
            if (spare != null) { Unplug(spare); spare = null; }
        }
        // after 1.0.2 (Play Together): the fast path (binary state from its own data channel) is
        // applied on the socket's receive thread, not the desktop thread, so the two can meet
        readonly object gate = new object();
        /// <summary>A game made a controller rumble: (index, large motor, small motor), 0…255.</summary>
        public Action<int, byte, byte> Rumble;

        // the XInput button bits (XUSB_GAMEPAD_*) the fast path carries, in bit order
        static readonly Xbox360Button[] Bits =
        {
            Xbox360Button.Up, Xbox360Button.Down, Xbox360Button.Left, Xbox360Button.Right, Xbox360Button.Start, Xbox360Button.Back,
            Xbox360Button.LeftThumb, Xbox360Button.RightThumb, Xbox360Button.LeftShoulder, Xbox360Button.RightShoulder, Xbox360Button.Guide, null,
            Xbox360Button.A, Xbox360Button.B, Xbox360Button.X, Xbox360Button.Y,
        };

        static readonly Xbox360Button[] Buttons =
        {
            Xbox360Button.A, Xbox360Button.B, Xbox360Button.X, Xbox360Button.Y, Xbox360Button.LeftShoulder, Xbox360Button.RightShoulder,
            null, null, Xbox360Button.Back, Xbox360Button.Start, Xbox360Button.LeftThumb, Xbox360Button.RightThumb,
            Xbox360Button.Up, Xbox360Button.Down, Xbox360Button.Left, Xbox360Button.Right, Xbox360Button.Guide,
        };

        static string DescribeError(Exception e)
        {
            var name = e.GetType().Name;
            if (name.Contains("BusNotFound") || name.Contains("BusVersion"))
                return "Controllers need the free ViGEmBus driver on this PC (github.com/nefarius/ViGEmBus/releases). Install it once, then reconnect.";
            if (name.Contains("NoFreeSlot"))
                return "All 4 Xbox controller slots are already in use on this PC.";
            return "The controller could not be added here: " + e.Message;
        }

        /// <summary>One controller's state, in the browser's standard layout: buttons 0…1, axes -1…1.</summary>
        public bool Set(int index, double[] b, double[] a)
        {
            lock (gate) return SetLocked(index, b, a);
        }

        IXbox360Controller Get(int index)
        {
            if (client == null) client = new ViGEmClient();
            if (pads.TryGetValue(index, out var p)) return p;
            if (pads.Count >= 4)
            {
                Error = "All 4 Xbox controller slots are already in use on this PC.";
                return null;
            }
            if (Reserve && spare == null && pads.Count == 0 && OwnPads() == 0) spare = Plug();
            p = client.CreateXbox360Controller();
            p.AutoSubmitReport = false;
            var at = index;
            p.FeedbackReceived += (s, e) => { try { Rumble?.Invoke(at, e.LargeMotor, e.SmallMotor); } catch { } };
            p.Connect();
            Interlocked.Increment(ref made);
            pads[index] = p;
            return p;
        }

        /// <summary>
        /// After 1.0.2 (Play Together): one controller's whole state as XInput has it (button
        /// bits, triggers 0…255, sticks with up positive), straight from the viewer's packet.
        /// </summary>
        public bool SetRaw(int index, ushort buttons, byte lt, byte rt, short lx, short ly, short rx, short ry)
        {
            lock (gate)
            {
                try
                {
                    var p = Get(index);
                    if (p == null) return false;
                    for (int i = 0; i < Bits.Length; i++)
                        if (Bits[i] != null) p.SetButtonState(Bits[i], (buttons & (1 << i)) != 0);
                    p.SetSliderValue(Xbox360Slider.LeftTrigger, lt);
                    p.SetSliderValue(Xbox360Slider.RightTrigger, rt);
                    p.SetAxisValue(Xbox360Axis.LeftThumbX, lx);
                    p.SetAxisValue(Xbox360Axis.LeftThumbY, ly);
                    p.SetAxisValue(Xbox360Axis.RightThumbX, rx);
                    p.SetAxisValue(Xbox360Axis.RightThumbY, ry);
                    p.SubmitReport();
                    return true;
                }
                catch (Exception e) { Fail(index, e); return false; }
            }
        }

        void Fail(int index, Exception e)
        {
            Error = DescribeError(e);
            if (e.GetType().Name.Contains("Bus"))
            {
                UnplugAll();
                try { client?.Dispose(); } catch { }
                client = null;
            }
            else if (pads.TryGetValue(index, out var broken))
            {
                Unplug(broken);
                pads.Remove(index);
            }
        }

        bool SetLocked(int index, double[] b, double[] a)
        {
            b = b ?? Array.Empty<double>();
            a = a ?? Array.Empty<double>();
            try
            {
                var p = Get(index);
                if (p == null) return false;
                for (int i = 0; i < Buttons.Length && i < b.Length; i++)
                    if (Buttons[i] != null) p.SetButtonState(Buttons[i], !double.IsNaN(b[i]) && !double.IsInfinity(b[i]) && b[i] > 0.5);
                p.SetSliderValue(Xbox360Slider.LeftTrigger, (byte)Math.Round(Clamp(b.Length > 6 ? b[6] : 0, 0, 1) * 255));
                p.SetSliderValue(Xbox360Slider.RightTrigger, (byte)Math.Round(Clamp(b.Length > 7 ? b[7] : 0, 0, 1) * 255));
                short Ax(int i, bool flip) { var v = Clamp(a.Length > i ? a[i] : 0, -1, 1); if (flip) v = -v; return (short)Math.Round(v * 32767); }
                p.SetAxisValue(Xbox360Axis.LeftThumbX, Ax(0, false));
                p.SetAxisValue(Xbox360Axis.LeftThumbY, Ax(1, true)); // browsers: down is positive; Xbox: up is
                p.SetAxisValue(Xbox360Axis.RightThumbX, Ax(2, false));
                p.SetAxisValue(Xbox360Axis.RightThumbY, Ax(3, true));
                p.SubmitReport();
                return true;
            }
            catch (Exception e) { Fail(index, e); return false; }
        }

        public void Remove(int index)
        {
            lock (gate) if (pads.TryGetValue(index, out var p)) { Unplug(p); pads.Remove(index); }
        }

        static double Clamp(double v, double lo, double hi)
        {
            if (double.IsNaN(v) || double.IsInfinity(v)) v = 0;
            return v < lo ? lo : v > hi ? hi : v;
        }

        public void Dispose()
        {
            lock (gate) DisposeLocked();
        }

        void DisposeLocked()
        {
            UnplugAll();
            try { client?.Dispose(); } catch { }
            client = null;
        }
    }
}
