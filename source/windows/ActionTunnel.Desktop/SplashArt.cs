using System;
using System.Collections.Generic;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.Drawing.Text;
using System.IO;
using System.Runtime.InteropServices;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// The picture of the card shown while a shortcut's remote screen opens: a man carries the
    /// screen from this PC to the one being reached. Drawn in a 660 x 236 space. He walks while the
    /// percentage rises slowly and runs while it rises fast, stands once it has stopped for 100 ms,
    /// and drops the monitor once it has stopped for 1.1 seconds. No window and no clock of its own.
    /// </summary>
    internal sealed class SplashArt : IDisposable
    {
        public const int W = 660, H = 236;
        const double Stand = 100, Drop = 1100;
        // the bar runs between the stands of the two PCs, and he between their screens: what he
        // carries reaches 35 to his right and never covers the PC he arrives at
        const float BarFrom = 150, BarTo = 510, ManFrom = 184, ManTo = 472;
        // the "not moving" step (0 to 9) closest to each step of the walk and the run
        static readonly int[] JoinWalk = { 0, 2, 3, 3, 9, 9, 9, 0, 0, 0, 0, 0, 3, 9, 3, 0, 2, 3, 3, 9, 9, 9, 0, 0, 0, 0, 3, 3, 9, 9 };
        static readonly int[] JoinRun = { 0, 0, 0, 0, 0, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 9, 0, 0 };

        public string From = "", To = "", Text = "", Version = "";
        public string Pose { get; private set; } = "walk"; // walk, run, still or drop
        public int Frame { get; private set; }

        readonly Dictionary<string, Bitmap> pics = new Dictionary<string, Bitmap>();
        readonly PrivateFontCollection fonts = new PrivateFontCollection();
        readonly List<IntPtr> fontData = new List<IntPtr>();
        readonly Func<string, Stream> open;

        double p, last, v, gait, was = -1, moved = -1, endAt = -1;
        bool run, going;
        int joined = -1;

        public SplashArt(Func<string, Stream> open)
        {
            this.open = open;
            foreach (var f in new[] { "SairaSemiCondensed-Regular.ttf", "SairaSemiCondensed-SemiBold.ttf" })
            {
                try
                {
                    using (var s = open(f))
                    using (var m = new MemoryStream())
                    {
                        s.CopyTo(m);
                        var b = m.ToArray();
                        var mem = Marshal.AllocCoTaskMem(b.Length); // must stay for as long as the fonts are used
                        fontData.Add(mem);
                        Marshal.Copy(b, 0, mem, b.Length);
                        fonts.AddMemoryFont(mem, b.Length);
                    }
                }
                catch { } // Segoe UI instead
            }
        }

        Bitmap Pic(string name)
        {
            if (pics.TryGetValue(name, out var b)) return b;
            using (var s = open(name + (name == "bg" ? ".jpg" : ".png")))
            using (var i = Image.FromStream(s))
            {
                b = new Bitmap(i.Width, i.Height, PixelFormat.Format32bppPArgb);
                using (var g = Graphics.FromImage(b)) g.DrawImage(i, new Rectangle(0, 0, i.Width, i.Height));
            }
            return pics[name] = b;
        }

        /// <summary>One moment later: percent 0 to 100, now in milliseconds.</summary>
        public void Step(double percent, double now)
        {
            double dt = was < 0 ? 0 : Math.Min(100, now - was) / 1000;
            was = now;
            if (moved < 0) moved = now;
            double by = Math.Abs(percent - last);
            p = last = percent;
            if (by > 0.005) moved = now;
            if (p >= 100)
            {
                if (endAt < 0) endAt = now;
                Pose = "still"; Frame = Math.Min(8, (int)((now - endAt) / 40)); // he comes to a stand
                return;
            }
            endAt = -1;
            double stop = now - moved;
            if (stop < Stand)
            {
                if (!going) { going = true; v = 0; }
                if (dt > 0) v += (by / dt - v) * (1 - Math.Exp(-dt / 0.2));
                if (v > 16) run = true; else if (v < 11) run = false; // two limits, so he does not flicker between them
                double rate = run ? Math.Min(3.2, 1 + (v - 11) / 28) : 0.6 + v / 9;
                gait = (gait + dt * 10 * rate) % 30;
                Pose = run ? "run" : "walk"; Frame = (int)gait; joined = -1;
                return;
            }
            going = false;
            if (stop < Drop)
            {
                if (joined < 0) joined = (run ? JoinRun : JoinWalk)[(int)gait];
                // "not moving" fitted to the time left, then three in-betweens that lead into "dropped"
                double t = (stop - Stand) / (Drop - Stand);
                Pose = "still";
                Frame = t < .82 ? joined + (int)(t / .82 * (28 - joined)) : 28 + Math.Min(2, (int)((t - .82) / .18 * 3));
                return;
            }
            const int frames = 26, smoke = 16;
            int k = (int)((stop - Drop) / 90);
            Pose = "drop";
            if (k < frames) { Frame = k; return; }
            int L = frames - 1 - smoke, q = (int)((k - frames) / 1.4) % (2 * L); // smoke and sparks, back and forth
            Frame = q < L ? frames - 2 - q : smoke + (q - L) + 1;
        }

        const float Rise = 1.135f; // the card's own font: its top to the line, for each pixel of size
        FontFamily regular, semi, plain;
        FontFamily uiSemi;
        FontFamily SystemFamily(bool bold)
        {
            Family("", false);
            if (!bold) return plain;
            if (uiSemi == null) { try { uiSemi = new FontFamily("Segoe UI Semibold"); } catch (ArgumentException) { uiSemi = plain; } }
            return uiSemi;
        }
        FontFamily Family(string text, bool bold)
        {
            if (plain == null)
            {
                plain = SystemFonts.MessageBoxFont.FontFamily; // Segoe UI
                foreach (var f in fonts.Families)
                    if (f.Name.EndsWith("SemiBold", StringComparison.OrdinalIgnoreCase)) semi = f; else regular = f;
            }
            foreach (var c in text) if (c > 0x24F && c != '…' && c != '’') return plain; // the card's own font has Latin letters only
            return (bold ? semi : regular) ?? regular ?? plain;
        }

        /// <summary>Centred on x, standing on y; smaller until it fits, then cut short with "…". Returns the width.</summary>
        float Write(Graphics g, string s, float x, float y, float room, float size, float least, Color color, bool bold = false, bool system = false)
        {
            if (string.IsNullOrEmpty(s)) return 0;
            using (var sf = new StringFormat(StringFormat.GenericTypographic) { FormatFlags = StringFormatFlags.NoWrap | StringFormatFlags.NoClip | StringFormatFlags.MeasureTrailingSpaces })
            {
                var family = system ? SystemFamily(bold) : Family(s, bold);
                var style = family.IsStyleAvailable(FontStyle.Regular) ? FontStyle.Regular : FontStyle.Bold;
                var f = new Font(family, size, style, GraphicsUnit.Pixel);
                try
                {
                    float Wide(string t) => g.MeasureString(t, f, PointF.Empty, sf).Width;
                    while (size > least && Wide(s) > room) { size -= .5f; f.Dispose(); f = new Font(family, size, style, GraphicsUnit.Pixel); }
                    if (Wide(s) > room)
                    {
                        while (s.Length > 1 && Wide(s + "…") > room) s = s.Substring(0, s.Length - 1);
                        s = s.TrimEnd() + "…";
                    }
                    float w = Wide(s), up = size * (family == plain || system ? family.GetCellAscent(style) / (float)family.GetEmHeight(style) : Rise);
                    using (var b = new SolidBrush(color)) g.DrawString(s, f, b, x - w / 2, y - up, sf);
                    return w;
                }
                finally { f.Dispose(); }
            }
        }

        static void Box(Graphics g, float x, float y, float w, float h, Color c, float r = 0)
        {
            using (var b = new SolidBrush(c))
            {
                if (r <= 0) { g.FillRectangle(b, x, y, w, h); return; }
                using (var q = new GraphicsPath())
                {
                    float d = r * 2;
                    q.AddArc(x, y, d, d, 180, 90); q.AddArc(x + w - d, y, d, d, 270, 90);
                    q.AddArc(x + w - d, y + h - d, d, d, 0, 90); q.AddArc(x, y + h - d, d, d, 90, 90);
                    q.CloseFigure();
                    g.FillPath(b, q);
                }
            }
        }

        static Color Rgb(int v, double a = 1) => Color.FromArgb((int)Math.Round(255 * Math.Max(0, Math.Min(1, a))), v >> 16 & 255, v >> 8 & 255, v & 255);

        static void Pc(Graphics g, float x, double lit)
        {
            const float y = 96;
            using (var b = new SolidBrush(Rgb(0x33465f)))
                g.FillPolygon(b, new[] { new PointF(x + 48, y + 75), new PointF(x + 72, y + 75), new PointF(x + 76, y + 92), new PointF(x + 44, y + 92) });
            Box(g, x + 31, y + 90, 58, 5, Rgb(0x7b90ab), 2);
            Box(g, x, y, 120, 78, Rgb(0x8fa3bd), 5);
            Box(g, x + 5, y + 5, 110, 68, Rgb(0x0a1626), 2);
            if (lit <= 0) return;
            Box(g, x + 5, y + 5, 110, 68, Rgb(0x1d4a42, lit), 2);
            var c = Rgb(0x56d68f, lit);
            Box(g, x + 14, y + 14, 42, 28, c); Box(g, x + 62, y + 14, 44, 5, c); Box(g, x + 62, y + 25, 32, 5, c);
            Box(g, x + 62, y + 36, 38, 5, c); Box(g, x + 14, y + 60, 92, 5, c);
        }

        /// <summary>The whole card, scaled to the given size.</summary>
        public void Draw(Graphics g, int width, int height)
        {
            var state = g.Save();
            g.InterpolationMode = InterpolationMode.HighQualityBilinear;
            g.PixelOffsetMode = PixelOffsetMode.HighQuality;
            g.SmoothingMode = SmoothingMode.AntiAlias;
            g.TextRenderingHint = TextRenderingHint.AntiAlias;
            g.ScaleTransform(width / (float)W, height / (float)H);
            double f = p / 100;
            Color bright = Rgb(0xdfe6f3), soft = Rgb(0x9db3cc);
            g.DrawImage(Pic("bg"), new RectangleF(0, 0, W, H), new RectangleF(0, 0, Pic("bg").Width, Pic("bg").Height), GraphicsUnit.Pixel);
            // the name is centred and the logo sits to its left; both just above his head
            float w = Write(g, "Action Tunnel", 330, 45, 400, 27, 27, bright, true);
            g.DrawImage(Pic("logo"), new RectangleF(330 - w / 2 - 14 - 45, 21, 45, 42.6f));
            Write(g, Version == "" ? "" : "Version " + Version, 330, 62, 300, 13, 10, soft);
            using (var b = new LinearGradientBrush(new RectangleF(0, 185, W, H - 185 + 1), Rgb(0x050b16, 0), Rgb(0x050b16, .9), 90f)) g.FillRectangle(b, 0, 186, W, H - 186); // quiet ground for the names
            Box(g, BarFrom, 188, BarTo - BarFrom, 4, Rgb(0x2b4767), 2);
            Pc(g, 24, 1 - f * .75);
            Pc(g, 516, f >= 1 ? 1 : Math.Max(0, f - .82) * 1.6);
            if (f > 0) Box(g, BarFrom, 188, Math.Max(4, (float)((BarTo - BarFrom) * f)), 4, Rgb(0x56d68f), 2);
            // small text in Windows' own font, fitted to the pixels: the clearest at this size
            g.TextRenderingHint = TextRenderingHint.ClearTypeGridFit;
            Write(g, From, 84, 217, 156, 16, 8, Color.White, true, true);
            Write(g, To, 576, 217, 156, 16, 8, Color.White, true, true);
            Write(g, Text, 330, 217, 312, 16, 8, bright, false, true);
            bool drop = Pose == "drop";
            int cw = drop ? 373 : 200, ch = drop ? 231 : 220, cols = drop ? 5 : Pose == "still" ? 8 : 6;
            const float k = 112 / 330f;
            // his body is 175 into the 300-wide steps and 255 into the 560-wide ones
            g.DrawImage(Pic(Pose), new RectangleF((float)(ManFrom + (ManTo - ManFrom) * f) - (drop ? 255 : 175) * k, 191 - 323 * k, (drop ? 560 : 300) * k, (drop ? 346 : 330) * k),
                new RectangleF(Frame % cols * cw, Frame / cols * ch, cw, ch), GraphicsUnit.Pixel);
            g.Restore(state);
        }

        public void Dispose()
        {
            foreach (var b in pics.Values) b.Dispose();
            pics.Clear();
            fonts.Dispose();
            foreach (var m in fontData) Marshal.FreeCoTaskMem(m);
            fontData.Clear();
        }
    }

    /// <summary>
    /// How far along opening is. Each stage has its share of the way and the time it took on earlier
    /// openings: the percentage moves through it at that pace and stops at its end when the stage
    /// takes longer, so a stop on the card is a real wait.
    /// </summary>
    internal sealed class SplashPace
    {
        // window, browser, page, connecting, waiting for the picture; then done
        static readonly double[] Ends = { 25, 45, 60, 85, 98 };
        static readonly int[] Usual = { 900, 700, 500, 900, 600 };
        readonly double[] took = new double[Ends.Length];
        readonly double[] seen = new double[Ends.Length];
        int stage;
        double since, from, at;

        public SplashPace(string saved, double now)
        {
            var s = (saved ?? "").Split(',');
            for (int i = 0; i < took.Length; i++)
                took[i] = s.Length == took.Length && int.TryParse(s[i], out var v) && v > 0 ? Math.Max(120, Math.Min(8000, v)) : Usual[i];
            since = now;
        }

        public int Stage => stage;

        public void To(int next, double now)
        {
            if (next <= stage) return;
            from = At(now);
            // stages passed together share the time
            for (int i = stage; i < Math.Min(next, Ends.Length); i++) seen[i] = Math.Max(1, (now - since) / (Math.Min(next, Ends.Length) - stage));
            stage = next; since = now;
        }

        public double At(double now)
        {
            double end = stage >= Ends.Length ? 100 : Ends[stage];
            double time = stage >= Ends.Length ? 220 : took[stage] * 1.1; // a little slower than usual: he seldom has to stop
            double v = from + (end - from) * Math.Min(1, (now - since) / time);
            return at = Math.Max(at, v);
        }

        /// <summary>For the next opening: half what was known, half what this one took.</summary>
        public string Save()
        {
            var o = new string[took.Length];
            for (int i = 0; i < o.Length; i++) o[i] = ((int)Math.Max(120, Math.Min(8000, seen[i] > 0 ? (took[i] + seen[i]) / 2 : took[i]))).ToString();
            return string.Join(",", o);
        }
    }
}
