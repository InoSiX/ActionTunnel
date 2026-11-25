using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.IO;
using System.Linq;
using System.Net.WebSockets;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Remote screen over WebRTC (0.6.8), the part in the signed-in session. The service
    /// holds the WebRTC connection to the viewer; this captures the screen (JPEG, only when
    /// the picture changed) and injects the viewer's mouse and keyboard. It talks to the
    /// service over a WebSocket on 127.0.0.1, whose certificate is pinned.
    /// </summary>
    internal sealed class RtcStreamer
    {
        public static readonly ConcurrentDictionary<string, RtcStreamer> Active = new ConcurrentDictionary<string, RtcStreamer>();
        readonly string sid, viewer;
        readonly int port;
        int fps, width, quality, monitor;
        readonly ClientWebSocket ws = new ClientWebSocket();
        readonly CancellationTokenSource stop = new CancellationTokenSource();
        volatile bool force = true;
        Rectangle bounds;

        public RtcStreamer(string sid, int port, string opts, string viewer)
        {
            this.sid = sid; this.port = port; this.viewer = viewer;
            var o = new JavaScriptSerializer().Deserialize<Dictionary<string, object>>(string.IsNullOrEmpty(opts) ? "{}" : opts);
            int I(string k, int d) => o.TryGetValue(k, out var v) && int.TryParse(v?.ToString(), out var x) ? x : d;
            fps = Math.Max(1, Math.Min(30, I("fps", 10)));
            width = Math.Max(640, Math.Min(3840, I("width", 1600)));
            quality = Math.Max(20, Math.Min(95, I("quality", 60)));
            monitor = I("monitor", 0);
        }

        public static int Count => Active.Count;
        public static void StopAll() { foreach (var s in Active.Values.ToList()) s.Stop(); }
        public void Stop() { try { stop.Cancel(); } catch { } }

        public async Task RunAsync(TrayContext tray)
        {
            Active[sid] = this;
            tray.RtcChanged();
            tray.Toast("Action Tunnel", $"{viewer} is viewing and controlling this screen. Right-click the tray icon › Stop screen sharing to end it.", ToolTipIcon.Warning);
            try
            {
                await ws.ConnectAsync(new Uri($"wss://127.0.0.1:{port}/api/local/rtc?sid={Uri.EscapeDataString(sid)}"), stop.Token);
                var recv = Task.Run(ReceiveLoop);
                await CaptureLoop();
                await Task.WhenAny(recv, Task.Delay(1000));
            }
            catch (Exception) { }
            finally
            {
                try { if (ws.State == WebSocketState.Open) await ws.CloseAsync(WebSocketCloseStatus.NormalClosure, "", CancellationToken.None); } catch { }
                Active.TryRemove(sid, out _);
                tray.RtcChanged();
                tray.Toast("Action Tunnel", "Screen sharing has ended.");
            }
        }

        Rectangle PickScreen()
        {
            var all = Screen.AllScreens;
            if (monitor < 0) return SystemInformation.VirtualScreen; // every screen at once
            return (monitor < all.Length ? all[monitor] : Screen.PrimaryScreen).Bounds;
        }

        async Task Note(object o)
        {
            var b = Encoding.UTF8.GetBytes(new JavaScriptSerializer().Serialize(o));
            await ws.SendAsync(new ArraySegment<byte>(b), WebSocketMessageType.Binary, true, stop.Token);
        }

        async Task CaptureLoop()
        {
            var codec = ImageCodecInfo.GetImageEncoders().First(c => c.FormatID == ImageFormat.Jpeg.Guid);
            long lastSum = 0; var lastSent = DateTime.MinValue; Rectangle noted = Rectangle.Empty;
            while (!stop.IsCancellationRequested && ws.State == WebSocketState.Open)
            {
                var t0 = DateTime.UtcNow;
                bounds = PickScreen();
                if (bounds != noted)
                {
                    noted = bounds;
                    await Note(new Dictionary<string, object> { { "screen", new Dictionary<string, object> { { "w", bounds.Width }, { "h", bounds.Height }, { "monitors", Screen.AllScreens.Length }, { "monitor", monitor } } } });
                    force = true;
                }
                byte[] jpeg = null; long sum = 0;
                try
                {
                    double k = Math.Min(1.0, (double)width / bounds.Width);
                    int w = Math.Max(1, (int)(bounds.Width * k)), h = Math.Max(1, (int)(bounds.Height * k));
                    using (var full = new Bitmap(bounds.Width, bounds.Height, PixelFormat.Format32bppRgb))
                    {
                        using (var g = Graphics.FromImage(full))
                        {
                            g.CopyFromScreen(bounds.Location, Point.Empty, bounds.Size, CopyPixelOperation.SourceCopy);
                            var cp = Cursor.Position;
                            if (bounds.Contains(cp)) try { Cursors.Arrow.Draw(g, new Rectangle(cp.X - bounds.X, cp.Y - bounds.Y, 32, 32)); } catch { }
                        }
                        using (var small = k < 1 ? new Bitmap(w, h, PixelFormat.Format32bppRgb) : null)
                        {
                            var img = full;
                            if (small != null)
                            {
                                using (var g2 = Graphics.FromImage(small)) { g2.InterpolationMode = InterpolationMode.Bilinear; g2.DrawImage(full, 0, 0, w, h); }
                                img = small;
                            }
                            sum = Checksum(img);
                            if (sum != lastSum || force || (DateTime.UtcNow - lastSent).TotalSeconds > 3)
                            {
                                using (var ms = new MemoryStream())
                                {
                                    var ep = new EncoderParameters(1);
                                    ep.Param[0] = new EncoderParameter(System.Drawing.Imaging.Encoder.Quality, (long)quality);
                                    img.Save(ms, codec, ep);
                                    jpeg = ms.ToArray();
                                }
                            }
                        }
                    }
                }
                catch { /* the secure desktop (UAC, lock screen) cannot be captured; try again */ }
                if (jpeg != null)
                {
                    force = false; lastSum = sum; lastSent = DateTime.UtcNow;
                    await ws.SendAsync(new ArraySegment<byte>(jpeg), WebSocketMessageType.Binary, true, stop.Token);
                }
                var wait = 1000 / fps - (int)(DateTime.UtcNow - t0).TotalMilliseconds;
                if (wait > 0) try { await Task.Delay(wait, stop.Token); } catch { }
            }
        }

        static unsafe long Checksum(Bitmap b)
        {
            var d = b.LockBits(new Rectangle(0, 0, b.Width, b.Height), ImageLockMode.ReadOnly, PixelFormat.Format32bppRgb);
            try
            {
                long s = 17;
                for (int y = 0; y < b.Height; y += 3)
                {
                    var row = (uint*)((byte*)d.Scan0 + y * d.Stride);
                    for (int x = (y / 3) % 4; x < b.Width; x += 4) s = s * 31 + row[x];
                }
                return s;
            }
            finally { b.UnlockBits(d); }
        }

        async Task ReceiveLoop()
        {
            var buf = new byte[8192];
            var json = new JavaScriptSerializer();
            while (!stop.IsCancellationRequested && ws.State == WebSocketState.Open)
            {
                var sb = new StringBuilder();
                WebSocketReceiveResult r;
                do
                {
                    r = await ws.ReceiveAsync(new ArraySegment<byte>(buf), stop.Token);
                    if (r.MessageType == WebSocketMessageType.Close) { Stop(); return; }
                    sb.Append(Encoding.UTF8.GetString(buf, 0, r.Count));
                } while (!r.EndOfMessage);
                try { Input(json.Deserialize<Dictionary<string, object>>(sb.ToString())); } catch { }
            }
        }

        static double D(Dictionary<string, object> m, string k) => m.TryGetValue(k, out var v) && double.TryParse(Convert.ToString(v, System.Globalization.CultureInfo.InvariantCulture), System.Globalization.NumberStyles.Float, System.Globalization.CultureInfo.InvariantCulture, out var x) ? x : 0;
        static string Str(Dictionary<string, object> m, string k) => m.TryGetValue(k, out var v) ? v?.ToString() ?? "" : "";

        void Input(Dictionary<string, object> m)
        {
            switch (Str(m, "t"))
            {
                case "m": Move(D(m, "x"), D(m, "y")); break;
                case "d":
                case "u":
                    Move(D(m, "x"), D(m, "y"));
                    int b = (int)D(m, "b"); bool down = Str(m, "t") == "d";
                    Mouse(b == 2 ? (down ? 0x0008u : 0x0010u) : b == 1 ? (down ? 0x0020u : 0x0040u) : (down ? 0x0002u : 0x0004u), 0);
                    break;
                case "w": Mouse(0x0800, (int)(-D(m, "dy"))); if (D(m, "dx") != 0) Mouse(0x01000, (int)D(m, "dx")); break;
                case "k": Key(Str(m, "code"), Str(m, "key"), Str(m, "down") == "True"); break;
                case "mon": monitor = (int)D(m, "i"); force = true; break;
                case "q":
                    if (D(m, "fps") > 0) fps = Math.Max(1, Math.Min(30, (int)D(m, "fps")));
                    if (D(m, "width") > 0) width = Math.Max(640, Math.Min(3840, (int)D(m, "width")));
                    if (D(m, "quality") > 0) quality = Math.Max(20, Math.Min(95, (int)D(m, "quality")));
                    force = true; break;
                case "cad": break; // Ctrl+Alt+Del cannot be sent from an app
            }
        }

        // ---------- SendInput ----------
        [StructLayout(LayoutKind.Sequential)] struct MOUSEINPUT { public int dx, dy; public int mouseData; public uint dwFlags, time; public IntPtr extra; }
        [StructLayout(LayoutKind.Sequential)] struct KEYBDINPUT { public ushort wVk, wScan; public uint dwFlags, time; public IntPtr extra; }
        [StructLayout(LayoutKind.Explicit)] struct INPUTU { [FieldOffset(0)] public MOUSEINPUT mi; [FieldOffset(0)] public KEYBDINPUT ki; }
        [StructLayout(LayoutKind.Sequential)] struct INPUT { public uint type; public INPUTU u; }
        [DllImport("user32.dll", SetLastError = true)] static extern uint SendInput(uint n, INPUT[] inputs, int size);

        void Move(double x, double y)
        {
            // x, y are 0…1 across the shared screen; SendInput wants 0…65535 across all screens
            var vs = SystemInformation.VirtualScreen;
            double px = bounds.X + Math.Max(0, Math.Min(1, x)) * (bounds.Width - 1), py = bounds.Y + Math.Max(0, Math.Min(1, y)) * (bounds.Height - 1);
            int ax = (int)Math.Round((px - vs.X) * 65535.0 / Math.Max(1, vs.Width - 1)), ay = (int)Math.Round((py - vs.Y) * 65535.0 / Math.Max(1, vs.Height - 1));
            var i = new INPUT { type = 0 };
            i.u.mi = new MOUSEINPUT { dx = ax, dy = ay, dwFlags = 0x0001 | 0x8000 | 0x4000 }; // MOVE | ABSOLUTE | VIRTUALDESK
            SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT)));
        }

        static void Mouse(uint flags, int data)
        {
            var i = new INPUT { type = 0 };
            i.u.mi = new MOUSEINPUT { dwFlags = flags, mouseData = data };
            SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT)));
        }

        static readonly Dictionary<string, ushort> VK = BuildVK();
        static readonly HashSet<string> Extended = new HashSet<string> { "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Insert", "Delete", "Home", "End", "PageUp", "PageDown", "ControlRight", "AltRight", "MetaLeft", "MetaRight", "NumpadEnter", "NumpadDivide", "ContextMenu", "PrintScreen" };
        static Dictionary<string, ushort> BuildVK()
        {
            var d = new Dictionary<string, ushort>
            {
                { "Enter", 0x0D }, { "NumpadEnter", 0x0D }, { "Escape", 0x1B }, { "Backspace", 0x08 }, { "Tab", 0x09 }, { "Space", 0x20 },
                { "ArrowLeft", 0x25 }, { "ArrowUp", 0x26 }, { "ArrowRight", 0x27 }, { "ArrowDown", 0x28 },
                { "ShiftLeft", 0xA0 }, { "ShiftRight", 0xA1 }, { "ControlLeft", 0xA2 }, { "ControlRight", 0xA3 }, { "AltLeft", 0xA4 }, { "AltRight", 0xA5 },
                { "MetaLeft", 0x5B }, { "MetaRight", 0x5C }, { "ContextMenu", 0x5D }, { "Delete", 0x2E }, { "Insert", 0x2D }, { "Home", 0x24 }, { "End", 0x23 },
                { "PageUp", 0x21 }, { "PageDown", 0x22 }, { "CapsLock", 0x14 }, { "NumLock", 0x90 }, { "ScrollLock", 0x91 }, { "Pause", 0x13 }, { "PrintScreen", 0x2C },
                { "Minus", 0xBD }, { "Equal", 0xBB }, { "BracketLeft", 0xDB }, { "BracketRight", 0xDD }, { "Backslash", 0xDC }, { "IntlBackslash", 0xE2 }, { "Semicolon", 0xBA },
                { "Quote", 0xDE }, { "Backquote", 0xC0 }, { "Comma", 0xBC }, { "Period", 0xBE }, { "Slash", 0xBF },
                { "NumpadMultiply", 0x6A }, { "NumpadAdd", 0x6B }, { "NumpadSubtract", 0x6D }, { "NumpadDecimal", 0x6E }, { "NumpadDivide", 0x6F },
            };
            for (char c = 'A'; c <= 'Z'; c++) d["Key" + c] = c;
            for (int i = 0; i <= 9; i++) { d["Digit" + i] = (ushort)(0x30 + i); d["Numpad" + i] = (ushort)(0x60 + i); }
            for (int i = 1; i <= 24; i++) d["F" + i] = (ushort)(0x6F + i);
            return d;
        }

        static void Key(string code, string key, bool down)
        {
            var i = new INPUT { type = 1 };
            if (VK.TryGetValue(code, out var vk))
                i.u.ki = new KEYBDINPUT { wVk = vk, dwFlags = (down ? 0u : 0x0002u) | (Extended.Contains(code) ? 0x0001u : 0u) };
            else if (key != null && key.Length == 1)
                i.u.ki = new KEYBDINPUT { wScan = key[0], dwFlags = 0x0004u | (down ? 0u : 0x0002u) }; // a character with no key of its own here
            else return;
            SendInput(1, new[] { i }, Marshal.SizeOf(typeof(INPUT)));
        }
    }
}
