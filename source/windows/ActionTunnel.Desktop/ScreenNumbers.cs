using System;
using System.Collections.Generic;
using System.Drawing;
using System.Drawing.Text;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>Every screen shows its number for a few seconds, the number it has wherever a screen
    /// is picked (its place in Screen.AllScreens, from 1). Clicks pass through, and the numbers are
    /// part of the picture, so someone looking from another device reads them too.</summary>
    internal static class ScreenNumbers
    {
        static readonly List<Form> open = new List<Form>();
        static Timer timer;

        /// <summary>Call on a thread with a message loop.</summary>
        public static void Show()
        {
            Close();
            var all = Screen.AllScreens;
            for (int i = 0; i < all.Length; i++)
            {
                var f = new Card(all[i].Bounds, i + 1);
                open.Add(f);
                f.Show();
            }
            timer = new Timer { Interval = 4000 };
            timer.Tick += (s, e) => Close();
            timer.Start();
        }

        static void Close()
        {
            timer?.Dispose();
            timer = null;
            foreach (var f in open) f.Dispose();
            open.Clear();
        }

        sealed class Card : Form
        {
            readonly Rectangle place;
            readonly string number;

            public Card(Rectangle screen, int n)
            {
                int side = Math.Max(160, Math.Min(screen.Width, screen.Height) / 3);
                place = new Rectangle(screen.X + (screen.Width - side) / 2, screen.Y + (screen.Height - side) / 2, side, side);
                number = n.ToString();
                AutoScaleMode = AutoScaleMode.None;
                FormBorderStyle = FormBorderStyle.None;
                StartPosition = FormStartPosition.Manual;
                ShowInTaskbar = false;
                TopMost = true;
                DoubleBuffered = true;
                BackColor = Color.FromArgb(21, 24, 29);
                Opacity = 0.92;
                Bounds = place;
            }

            protected override bool ShowWithoutActivation => true;

            protected override CreateParams CreateParams
            {
                get
                {
                    var p = base.CreateParams;
                    // click-through, never focused, not in Alt+Tab
                    p.ExStyle |= 0x00000020 | 0x00080000 | 0x08000000 | 0x00000080;
                    return p;
                }
            }

            protected override void OnShown(EventArgs e)
            {
                base.OnShown(e);
                Bounds = place; // again: a screen with another scaling may have resized it
                Invalidate();
            }

            protected override void OnPaint(PaintEventArgs e)
            {
                base.OnPaint(e);
                e.Graphics.TextRenderingHint = TextRenderingHint.AntiAliasGridFit;
                using (var font = new Font("Segoe UI", Math.Max(1, ClientSize.Height * 0.6f), FontStyle.Bold, GraphicsUnit.Pixel))
                using (var fmt = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                    e.Graphics.DrawString(number, font, Brushes.White, ClientRectangle, fmt);
            }
        }
    }
}
