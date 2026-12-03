using System;
using System.Collections.Generic;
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

        static readonly Xbox360Button[] Buttons =
        {
            Xbox360Button.A, Xbox360Button.B, Xbox360Button.X, Xbox360Button.Y, Xbox360Button.LeftShoulder, Xbox360Button.RightShoulder,
            null, null, Xbox360Button.Back, Xbox360Button.Start, Xbox360Button.LeftThumb, Xbox360Button.RightThumb,
            Xbox360Button.Up, Xbox360Button.Down, Xbox360Button.Left, Xbox360Button.Right, Xbox360Button.Guide,
        };

        /// <summary>One controller's state, in the browser's standard layout: buttons 0…1, axes -1…1.</summary>
        public bool Set(int index, double[] b, double[] a)
        {
            try
            {
                if (client == null) client = new ViGEmClient();
            }
            catch (Exception e)
            {
                Error = e.GetType().Name.Contains("BusNotFound") || e.GetType().Name.Contains("BusVersion")
                    ? "Controllers need the free ViGEmBus driver on this PC (github.com/nefarius/ViGEmBus/releases). Install it once, then reconnect."
                    : "The controller could not be added here: " + e.Message;
                return false;
            }
            if (!pads.TryGetValue(index, out var p))
            {
                if (pads.Count >= 4) return false;
                p = client.CreateXbox360Controller();
                p.AutoSubmitReport = false;
                p.Connect();
                pads[index] = p;
            }
            for (int i = 0; i < Buttons.Length && i < b.Length; i++) if (Buttons[i] != null) p.SetButtonState(Buttons[i], b[i] > 0.5);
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

        public void Remove(int index)
        {
            if (pads.TryGetValue(index, out var p)) { try { p.Disconnect(); } catch { } pads.Remove(index); }
        }

        static double Clamp(double v, double lo, double hi) => v < lo ? lo : v > hi ? hi : v;

        public void Dispose()
        {
            foreach (var p in pads.Values) try { p.Disconnect(); } catch { }
            pads.Clear();
            try { client?.Dispose(); } catch { }
            client = null;
        }
    }
}
