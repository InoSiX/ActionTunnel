using System;
using System.Diagnostics;
using System.Drawing;
using System.Reflection;
using System.Threading;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// The small card on the desktop while a shortcut's remote screen opens (SplashArt draws it).
    /// It has a thread of its own: starting the embedded browser holds the app's own thread up,
    /// and the man would freeze with it. The methods may be called from any thread.
    /// </summary>
    internal sealed class SplashCard : Form
    {
        readonly SplashArt art = new SplashArt(n => Assembly.GetExecutingAssembly().GetManifestResourceStream("ActionTunnel.Desktop.splash." + n));
        readonly Stopwatch clock = Stopwatch.StartNew();
        readonly SplashPace pace;
        readonly string key;
        readonly System.Windows.Forms.Timer tick = new System.Windows.Forms.Timer { Interval = 15 };
        Action done;
        readonly Action closedByPerson;
        double fullAt = -1, raised;
        bool overClose, over;

        SplashCard(string key, string to, Rectangle over, float dpi, Action closedByPerson)
        {
            this.key = key;
            this.closedByPerson = closedByPerson;
            pace = new SplashPace(WinStore.Get(key, "splash"), 0);
            var known = WinStore.Get(key, "splashnames").Split('\n'); // what the page said last time
            art.From = known.Length == 3 ? known[0] : Environment.MachineName;
            art.To = known.Length == 3 ? known[1] : to;
            art.Version = known.Length == 3 ? known[2] : "";
            art.Text = "Opening the window…";
            Text = "Action Tunnel";
            Icon = TrayContext.AppIcon;
            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            StartPosition = FormStartPosition.Manual;
            AutoScaleMode = AutoScaleMode.None;
            DoubleBuffered = true;
            BackColor = Color.FromArgb(12, 26, 45);
            var area = Screen.FromRectangle(over).WorkingArea;
            float k = Math.Min(dpi / 96f, Math.Min(area.Width / (float)SplashArt.W, area.Height / (float)SplashArt.H));
            int w = (int)Math.Round(SplashArt.W * k), h = (int)Math.Round(SplashArt.H * k);
            Bounds = new Rectangle(
                Math.Max(area.Left, Math.Min(over.Left + (over.Width - w) / 2, area.Right - w)),
                Math.Max(area.Top, Math.Min(over.Top + (over.Height - h) / 2, area.Bottom - h)), w, h);
            tick.Tick += (o, e) => Tick();
            KeyDown += (o, e) => { if (e.KeyCode == Keys.Escape) ByPerson(); };
        }

        /// <summary>Shows a card in the middle of the place its window will have.</summary>
        public static SplashCard Open(string key, string to, Rectangle over, float dpi, Action closedByPerson)
        {
            SplashCard card = null;
            using (var ready = new ManualResetEventSlim())
            {
                var t = new Thread(() =>
                {
                    try
                    {
                        card = new SplashCard(key, to, over, dpi, closedByPerson);
                        var _ = card.Handle; // from here on other threads can reach it
                        ready.Set();
                        Application.Run(card);
                    }
                    catch (Exception e) { WebViewDiag.Log("splash card: " + e.Message); }
                    finally { try { ready.Set(); } catch { } }
                }) { IsBackground = true, Name = "splash" };
                t.SetApartmentState(ApartmentState.STA);
                t.Start();
                ready.Wait(2000);
            }
            return card;
        }

        protected override bool ShowWithoutActivation => true; // the window behind it keeps the keyboard
        protected override CreateParams CreateParams
        {
            get
            {
                var c = base.CreateParams;
                c.ExStyle |= 0x80 | 0x8;   // WS_EX_TOOLWINDOW: not in Alt+Tab, its window is; WS_EX_TOPMOST
                c.ClassStyle |= 0x20000;   // CS_DROPSHADOW
                return c;
            }
        }

        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            Window = Handle;
            int round = 2;
            try { Native.DwmSetWindowAttribute(Handle, 33, ref round, 4); } catch { } // rounded corners (Windows 11)
        }
        protected override void OnShown(EventArgs e) { base.OnShown(e); tick.Start(); }

        /// <summary>Its window, for callers on other threads.</summary>
        public IntPtr Window { get; private set; }

        void Post(Action a) { try { if (!IsDisposed && IsHandleCreated) BeginInvoke(a); } catch { } }

        /// <summary>Opening has come to this stage (0 to 4, see SplashPace); text says what is happening.</summary>
        public void Go(int stage, string text) => Post(() =>
        {
            if (done != null || pace.Stage > 4) return; // the picture came first
            pace.To(Math.Min(stage, 4), clock.Elapsed.TotalMilliseconds); if (text != "") art.Text = text;
        });

        public void Names(string from, string to, string version) => Post(() =>
        {
            art.From = from; art.To = to; art.Version = version;
            WinStore.Set(key, "splashnames", from + "\n" + to + "\n" + version);
        });

        /// <summary>The picture is there: he hurries the rest of the way, then "then" is called.</summary>
        public void Finish(Action then) => Post(() =>
        {
            done = then;
            art.Text = "Connected";
            pace.To(5, clock.Elapsed.TotalMilliseconds);
            WinStore.Set(key, "splash", pace.Save());
        });

        public void End() => Post(Close);

        void Tick()
        {
            double now = clock.Elapsed.TotalMilliseconds, p = pace.At(now);
            art.Step(p, now);
            Invalidate();
            // back above other windows that are kept on top and came up since
            if (now - raised > 400) { raised = now; Native.SetWindowPos(Handle, (IntPtr)(-1), 0, 0, 0, 0, 0x0001 | 0x0002 | 0x0010); } // TOPMOST; NOSIZE|NOMOVE|NOACTIVATE
            if (p < 100 || done == null) return;
            if (fullAt < 0) fullAt = now;
            if (now - fullAt < 160) return; // long enough to see the other screen light up
            var d = done; done = null;
            d();
        }

        Rectangle CloseBox { get { int s = Height * 26 / SplashArt.H; return new Rectangle(Width - s, 0, s, s); } }

        protected override void OnPaintBackground(PaintEventArgs e) { } // the picture covers it all
        protected override void OnPaint(PaintEventArgs e)
        {
            try { art.Draw(e.Graphics, ClientSize.Width, ClientSize.Height); }
            catch (Exception x) { tick.Stop(); WebViewDiag.Log("splash card: " + x.Message); e.Graphics.Clear(BackColor); }
            if (!over) return;
            var r = CloseBox; int q = r.Width / 3;
            using (var pen = new Pen(overClose ? Color.White : Color.FromArgb(157, 179, 204), Math.Max(1f, Height / 170f)))
            {
                e.Graphics.SmoothingMode = System.Drawing.Drawing2D.SmoothingMode.AntiAlias;
                e.Graphics.DrawLine(pen, r.Left + q, r.Top + q, r.Right - q, r.Bottom - q);
                e.Graphics.DrawLine(pen, r.Right - q, r.Top + q, r.Left + q, r.Bottom - q);
            }
        }

        void ByPerson() { Close(); closedByPerson(); }

        protected override void OnMouseMove(MouseEventArgs e) { base.OnMouseMove(e); over = true; overClose = CloseBox.Contains(e.Location); }
        protected override void OnMouseLeave(EventArgs e) { base.OnMouseLeave(e); over = overClose = false; }
        protected override void OnMouseDown(MouseEventArgs e)
        {
            base.OnMouseDown(e);
            if (e.Button != MouseButtons.Left) return;
            if (CloseBox.Contains(e.Location)) { ByPerson(); return; }
            Native.ReleaseCapture();
            Native.SendMessage(Handle, 0xA1, (IntPtr)2, IntPtr.Zero); // drag it anywhere
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing) { tick.Dispose(); }
            base.Dispose(disposing);
            if (disposing) art.Dispose();
        }
    }
}
