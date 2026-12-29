using System;

namespace ActionTunnel.Applet
{
    /// <summary>
    /// Covers a short pause in the sound's arrival: carries on with the last waveform, repeated at its
    /// own pitch and fading away, and blends back into the real sound when it comes.
    /// </summary>
    internal sealed class Conceal
    {
        const int Keep = 40 * 48, Longest = 70 * 48, Blend = 4 * 48;
        readonly float[] last = new float[Keep * 2]; // the newest sound played, stereo
        readonly float[] tail = new float[Blend * 2];
        int period, at; // pairs; how far into the made-up sound
        public bool On { get; private set; }

        /// <summary>Real sound about to be played; blended with the made-up sound when that was on.</summary>
        public void Real(float[] s, int n)
        {
            if (n <= 0) return;
            if (On)
            {
                int b = Math.Min(n, Blend);
                Next(tail, b);
                for (int i = 0; i < b; i++) { float t = (i + 1f) / (b + 1); for (int c = 0; c < 2; c++) s[i * 2 + c] = tail[i * 2 + c] * (1 - t) + s[i * 2 + c] * t; }
                On = false;
            }
            if (n >= Keep) Array.Copy(s, (n - Keep) * 2, last, 0, Keep * 2);
            else { Array.Copy(last, n * 2, last, 0, (Keep - n) * 2); Array.Copy(s, 0, last, (Keep - n) * 2, n * 2); }
        }

        /// <summary>Fills in <paramref name="n"/> pairs from <paramref name="from"/> on.</summary>
        public void Fake(float[] s, int from, int n)
        {
            if (!On) { On = true; at = 0; period = Pitch(); }
            var t = new float[n * 2]; Next(t, n); Array.Copy(t, 0, s, from * 2, n * 2);
        }

        void Next(float[] o, int n)
        {
            int start = Keep - period, x = Math.Min(Blend / 2, period / 4);
            for (int i = 0; i < n; i++, at++)
            {
                float g = at >= Longest ? 0 : 1 - at / (float)Longest;
                int k = at % period;
                for (int c = 0; c < 2; c++)
                {
                    float v = last[(start + k) * 2 + c];
                    // the end of each round runs into what came before its beginning, so the seam is smooth
                    if (k >= period - x) { float t = (k - (period - x) + 1f) / (x + 1); v = v * (1 - t) + last[(start + k - period) * 2 + c] * t; }
                    o[i * 2 + c] = v * g;
                }
            }
        }

        /// <summary>The distance (5 to 18 ms) at which the last sound looks most like itself.</summary>
        int Pitch()
        {
            int best = 10 * 48; double top = 0; const int W = 10 * 48;
            for (int p = 5 * 48; p <= 18 * 48; p += 2)
            {
                double c = 0, e = 1e-9;
                for (int i = Keep - W; i < Keep; i += 2) { float a = last[i * 2] + last[i * 2 + 1], b = last[(i - p) * 2] + last[(i - p) * 2 + 1]; c += a * b; e += b * b; }
                double r = c <= 0 ? 0 : c * c / e;
                if (r > top) { top = r; best = p; }
            }
            return best;
        }
    }
}
